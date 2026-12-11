package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// DeviceCodeResponse holds the response from GitHub's OAuth device flow initiation.
type DeviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

type OAuthConfig struct {
	Provider     string
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
	Scopes       []string
}

type OAuthToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Scope       string `json:"scope"`
}

var defaultOAuthConfigs = map[string]OAuthConfig{
	"github": {
		Provider: "github",
		AuthURL:  "https://github.com/login/oauth/authorize",
		TokenURL: "https://github.com/login/oauth/access_token",
		Scopes:   []string{"read:user", "user:email", "read:org", "read:ssh_signing_key"},
	},
	"gitlab": {
		Provider: "gitlab",
		AuthURL:  "https://gitlab.com/oauth/authorize",
		TokenURL: "https://gitlab.com/oauth/token",
		Scopes:   []string{"read_user", "read_api"},
	},
}

// StartOAuthFlow opens the browser for OAuth authorization and listens
// for the callback on a local port. Returns the access token.
func StartOAuthFlow(provider, clientID, clientSecret string) (*OAuthToken, error) {
	cfg, ok := defaultOAuthConfigs[provider]
	if !ok {
		return nil, fmt.Errorf("unsupported provider: %s (use github or gitlab)", provider)
	}
	cfg.ClientID = clientID
	cfg.ClientSecret = clientSecret

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to start local server: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return nil, fmt.Errorf("failed to generate state: %w", err)
	}
	expectedState := hex.EncodeToString(stateBytes)

	authURL := fmt.Sprintf("%s?client_id=%s&redirect_uri=%s&scope=%s&response_type=code&state=%s",
		cfg.AuthURL, cfg.ClientID, url.QueryEscape(redirectURI), url.QueryEscape(strings.Join(cfg.Scopes, " ")), expectedState)

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != expectedState {
			errCh <- fmt.Errorf("invalid OAuth state parameter")
			http.Error(w, "Invalid state", http.StatusBadRequest)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			errCh <- fmt.Errorf("no authorization code received")
			_, _ = fmt.Fprintf(w, "<html><body><h2>Authorization failed</h2><p>No code received. You can close this window.</p></body></html>")
			return
		}
		codeCh <- code
		_, _ = fmt.Fprintf(w, "<html><body><h2>Authorization successful!</h2><p>You can close this window and return to the terminal.</p></body></html>")
	})

	server := &http.Server{Handler: mux}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	_ = openBrowser(authURL)
	fmt.Printf("Opening browser for %s authorization...\n", provider)
	fmt.Printf("If the browser doesn't open, visit:\n  %s\n\n", authURL)

	var code string
	select {
	case code = <-codeCh:
	case err = <-errCh:
		_ = server.Shutdown(context.Background())
		return nil, err
	case <-time.After(5 * time.Minute):
		_ = server.Shutdown(context.Background())
		return nil, fmt.Errorf("authorization timed out")
	}

	_ = server.Shutdown(context.Background())

	token, err := exchangeCode(cfg, code, redirectURI)
	if err != nil {
		return nil, fmt.Errorf("token exchange failed: %w", err)
	}

	return token, nil
}

func exchangeCode(cfg OAuthConfig, code, redirectURI string) (*OAuthToken, error) {
	data := url.Values{
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
	}

	if cfg.Provider == "gitlab" {
		data.Set("grant_type", "authorization_code")
	}

	req, err := http.NewRequest("POST", cfg.TokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(resp.Body)

	var token OAuthToken
	if err := json.Unmarshal(body, &token); err != nil {
		return nil, fmt.Errorf("failed to parse token response: %s", string(body))
	}

	if token.AccessToken == "" {
		return nil, fmt.Errorf("empty access token: %s", string(body))
	}

	return &token, nil
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return HiddenCmd("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return HiddenCmd("open", url).Start()
	default:
		return HiddenCmd("xdg-open", url).Start()
	}
}

// StartGitHubDeviceFlow initiates GitHub's OAuth 2.0 Device Authorization Grant (no client secret required).
func StartGitHubDeviceFlow(clientID string, scopes []string) (*DeviceCodeResponse, error) {
	if clientID == "" {
		return nil, fmt.Errorf("GitHub OAuth client_id is required for device flow")
	}
	if len(scopes) == 0 {
		scopes = []string{"repo", "read:user", "user:email", "read:org"}
	}
	data := url.Values{
		"client_id": {clientID},
		"scope":     {strings.Join(scopes, " ")},
	}
	req, err := http.NewRequest("POST", "https://github.com/login/device/code", strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("device flow start failed (%d): %s", resp.StatusCode, string(body))
	}
	var res DeviceCodeResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	if res.Interval <= 0 {
		res.Interval = 5
	}
	_ = openBrowser(res.VerificationURI)
	return &res, nil
}

// PollGitHubDeviceToken polls GitHub until the user completes device code verification or it expires.
func PollGitHubDeviceToken(ctx context.Context, clientID string, deviceResp *DeviceCodeResponse) (*OAuthToken, error) {
	interval := time.Duration(deviceResp.Interval) * time.Second
	deadline := time.Now().Add(time.Duration(deviceResp.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
		data := url.Values{
			"client_id":   {clientID},
			"device_code": {deviceResp.DeviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}
		req, err := http.NewRequestWithContext(ctx, "POST", "https://github.com/login/oauth/access_token", strings.NewReader(data.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		var parsed struct {
			AccessToken string `json:"access_token"`
			TokenType   string `json:"token_type"`
			Scope       string `json:"scope"`
			Error       string `json:"error"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			continue
		}
		if parsed.AccessToken != "" {
			return &OAuthToken{AccessToken: parsed.AccessToken, TokenType: parsed.TokenType, Scope: parsed.Scope}, nil
		}
		switch parsed.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
		case "expired_token", "access_denied":
			return nil, fmt.Errorf("device authorization %s", parsed.Error)
		}
	}
	return nil, fmt.Errorf("device authorization timed out")
}
