package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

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

	authURL := fmt.Sprintf("%s?client_id=%s&redirect_uri=%s&scope=%s&response_type=code&state=gitm",
		cfg.AuthURL, cfg.ClientID, url.QueryEscape(redirectURI), url.QueryEscape(strings.Join(cfg.Scopes, " ")))

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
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
	defer resp.Body.Close()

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
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
