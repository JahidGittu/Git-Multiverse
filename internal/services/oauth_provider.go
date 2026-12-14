package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// DefaultGitHubOAuthClientID is GitMultiverse's public GitHub OAuth App Client ID for
// RFC 8628 Device Flow (no client secret is required or embedded). Can be overridden via
// GITM_GITHUB_CLIENT_ID or --client-id.
const DefaultGitHubOAuthClientID = "Ov23lii1ntTCets1NpjO"

// ResolveGitHubDeviceClientID returns the explicit override, GITM_GITHUB_CLIENT_ID env var,
// or GitMultiverse's built-in public OAuth App Client ID.
func ResolveGitHubDeviceClientID(override string) string {
	if s := strings.TrimSpace(override); s != "" {
		return s
	}
	if env := strings.TrimSpace(os.Getenv("GITM_GITHUB_CLIENT_ID")); env != "" {
		return env
	}
	return DefaultGitHubOAuthClientID
}

// CopyTextToClipboard copies text to the OS clipboard on a best-effort basis without external dependencies.
func CopyTextToClipboard(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = HiddenCmd("clip")
	case "darwin":
		cmd = HiddenCmd("pbcopy")
	default:
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd = HiddenCmd("wl-copy")
		} else if _, err := exec.LookPath("xclip"); err == nil {
			cmd = HiddenCmd("xclip", "-selection", "clipboard")
		} else if _, err := exec.LookPath("xsel"); err == nil {
			cmd = HiddenCmd("xsel", "--clipboard", "--input")
		} else {
			return false
		}
	}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run() == nil
}

var oauthHTTPClient = &http.Client{Timeout: 30 * time.Second}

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
		Scopes:   []string{"repo", "workflow", "read:user", "user:email", "read:org", "read:public_key"},
	},
	"gitlab": {
		Provider: "gitlab",
		AuthURL:  "https://gitlab.com/oauth/authorize",
		TokenURL: "https://gitlab.com/oauth/token",
		Scopes:   []string{"read_user", "read_api", "write_repository"},
	},
}

// StartOAuthFlow opens the browser for OAuth authorization (with PKCE S256) and listens
// for the callback on a local loopback port. Returns the access token.
func StartOAuthFlow(provider, clientID, clientSecret string) (*OAuthToken, error) {
	return StartOAuthFlowCtx(context.Background(), provider, clientID, clientSecret)
}

// StartOAuthFlowCtx performs browser OAuth PKCE authorization respecting caller cancellation.
func StartOAuthFlowCtx(ctx context.Context, provider, clientID, clientSecret string) (*OAuthToken, error) {
	if ctx == nil {
		ctx = context.Background()
	}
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
		_ = listener.Close()
		return nil, fmt.Errorf("failed to generate state: %w", err)
	}
	expectedState := hex.EncodeToString(stateBytes)

	verifierRaw := make([]byte, 32)
	if _, err := rand.Read(verifierRaw); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("failed to generate PKCE verifier: %w", err)
	}
	codeVerifier := base64.RawURLEncoding.EncodeToString(verifierRaw)
	sum := sha256.Sum256([]byte(codeVerifier))
	codeChallenge := base64.RawURLEncoding.EncodeToString(sum[:])

	authParams := url.Values{
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {redirectURI},
		"scope":                 {strings.Join(cfg.Scopes, " ")},
		"response_type":         {"code"},
		"state":                 {expectedState},
		"code_challenge":        {codeChallenge},
		"code_challenge_method": {"S256"},
	}
	authURL := cfg.AuthURL + "?" + authParams.Encode()

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		gotState := q.Get("state")
		if subtle.ConstantTimeCompare([]byte(gotState), []byte(expectedState)) != 1 {
			http.Error(w, "Invalid state parameter", http.StatusBadRequest)
			return
		}
		if errParam := q.Get("error"); errParam != "" {
			desc := q.Get("error_description")
			if desc == "" {
				desc = errParam
			}
			select {
			case errCh <- fmt.Errorf("authorization denied: %s", desc):
			default:
			}
			http.Error(w, "Authorization cancelled or denied", http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		if code == "" {
			http.Error(w, "Missing authorization code", http.StatusBadRequest)
			return
		}
		select {
		case codeCh <- code:
		default:
		}
		_, _ = fmt.Fprintf(w, "<html><body><h2>Authorization successful!</h2><p>You can close this window and return to GitMultiverse.</p></body></html>")
	})

	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	shutdownServer := func() {
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if sErr := server.Shutdown(sctx); sErr != nil {
			_ = server.Close()
		}
	}

	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			select {
			case errCh <- err:
			default:
			}
		}
	}()

	_ = openBrowser(authURL)
	fmt.Printf("Opening browser for %s authorization...\n", provider)
	fmt.Printf("If the browser doesn't open, visit:\n  %s\n\n", authURL)

	var code string
	select {
	case code = <-codeCh:
	case err = <-errCh:
		shutdownServer()
		return nil, err
	case <-ctx.Done():
		shutdownServer()
		return nil, ctx.Err()
	case <-time.After(5 * time.Minute):
		shutdownServer()
		return nil, fmt.Errorf("authorization timed out")
	}

	shutdownServer()

	token, err := exchangeCode(cfg, code, redirectURI, codeVerifier)
	if err != nil {
		return nil, fmt.Errorf("token exchange failed: %w", err)
	}

	return token, nil
}

func exchangeCode(cfg OAuthConfig, code, redirectURI, codeVerifier string) (*OAuthToken, error) {
	data := url.Values{
		"client_id":     {cfg.ClientID},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {codeVerifier},
	}
	if cfg.ClientSecret != "" {
		data.Set("client_secret", cfg.ClientSecret)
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

	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("OAuth server returned status %d", resp.StatusCode)
	}

	var token OAuthToken
	if err := json.Unmarshal(body, &token); err != nil {
		return nil, fmt.Errorf("failed to parse token response: %w", err)
	}

	if token.AccessToken == "" {
		return nil, fmt.Errorf("empty access token returned by provider")
	}

	return &token, nil
}

// OpenBrowserURL safely launches an HTTP(S) URL in the OS default browser.
func OpenBrowserURL(rawURL string) error {
	return openBrowser(rawURL)
}

func openBrowser(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return fmt.Errorf("refusing to open non-HTTP(S) URL: %q", rawURL)
	}
	switch runtime.GOOS {
	case "windows":
		return HiddenCmd("rundll32", "url.dll,FileProtocolHandler", parsed.String()).Start()
	case "darwin":
		return HiddenCmd("open", parsed.String()).Start()
	default:
		return HiddenCmd("xdg-open", parsed.String()).Start()
	}
}

// StartGitHubDeviceFlow initiates GitHub's OAuth 2.0 Device Authorization Grant (no client secret required)
// and launches the verification page in the default browser.
func StartGitHubDeviceFlow(clientID string, scopes []string) (*DeviceCodeResponse, error) {
	res, err := StartGitHubDeviceFlowCodeOnly(clientID, scopes)
	if err != nil {
		return nil, err
	}
	_ = openBrowser(res.VerificationURI)
	return res, nil
}

// StartGitHubDeviceFlowCodeOnly initiates GitHub's OAuth 2.0 Device Authorization Grant without
// immediately opening the browser so callers can print/copy the one-time code first.
func StartGitHubDeviceFlowCodeOnly(clientID string, scopes []string) (*DeviceCodeResponse, error) {
	clientID = ResolveGitHubDeviceClientID(clientID)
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

	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("device flow start failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var res DeviceCodeResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, err
	}
	if res.Interval <= 0 {
		res.Interval = 5
	}
	if res.ExpiresIn <= 0 {
		res.ExpiresIn = 900
	}
	return &res, nil
}

// PollGitHubDeviceToken polls GitHub until the user completes device code verification or it expires.
func PollGitHubDeviceToken(ctx context.Context, clientID string, deviceResp *DeviceCodeResponse) (*OAuthToken, error) {
	clientID = ResolveGitHubDeviceClientID(clientID)
	if deviceResp == nil || deviceResp.DeviceCode == "" {
		return nil, fmt.Errorf("invalid device code response")
	}
	secInterval := deviceResp.Interval
	if secInterval <= 0 {
		secInterval = 5
	}
	exp := deviceResp.ExpiresIn
	if exp <= 0 {
		exp = 900
	}
	interval := time.Duration(secInterval) * time.Second
	deadline := time.Now().Add(time.Duration(exp) * time.Second)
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
		resp, err := oauthHTTPClient.Do(req)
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
			ErrorDesc   string `json:"error_description"`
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
		case "":
			continue
		default:
			if parsed.ErrorDesc != "" {
				return nil, fmt.Errorf("device authorization %s: %s", parsed.Error, parsed.ErrorDesc)
			}
			return nil, fmt.Errorf("device authorization %s", parsed.Error)
		}
	}
	return nil, fmt.Errorf("device authorization timed out")
}
