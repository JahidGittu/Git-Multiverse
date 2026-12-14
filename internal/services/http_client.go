package services

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// NewSecureHTTPClient builds an HTTP client honoring corporate proxy environment variables
// (HTTPS_PROXY / HTTP_PROXY / NO_PROXY) and custom CA bundles (SSL_CERT_FILE / GIT_SSL_CAINFO) (P1-5).
func NewSecureHTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyFromEnvironment
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}

	if pool, err := loadSystemAndCustomCertPool(); err == nil && pool != nil {
		tlsCfg.RootCAs = pool
	}
	transport.TLSClientConfig = tlsCfg
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

func loadSystemAndCustomCertPool() (*x509.CertPool, error) {
	caFiles := []string{
		strings.TrimSpace(os.Getenv("SSL_CERT_FILE")),
		strings.TrimSpace(os.Getenv("GIT_SSL_CAINFO")),
	}
	var validFiles []string
	for _, f := range caFiles {
		if f != "" {
			validFiles = append(validFiles, f)
		}
	}
	if len(validFiles) == 0 {
		return nil, nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	for _, f := range validFiles {
		if pemBytes, rErr := os.ReadFile(f); rErr == nil {
			pool.AppendCertsFromPEM(pemBytes)
		}
	}
	return pool, nil
}

// DetectProxyAndCAStatus inspects HTTPS_PROXY/NO_PROXY and SSL_CERT_FILE/GIT_SSL_CAINFO for `gitm doctor`.
func DetectProxyAndCAStatus() (summary string, warning string) {
	var parts []string
	for _, env := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			parts = append(parts, fmt.Sprintf("%s=%s", env, sanitizeProxyDisplay(v)))
			break
		}
	}
	if np := strings.TrimSpace(os.Getenv("NO_PROXY")); np != "" {
		parts = append(parts, "NO_PROXY="+np)
	}
	for _, env := range []string{"SSL_CERT_FILE", "GIT_SSL_CAINFO"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			if _, err := os.Stat(v); err != nil {
				return "", fmt.Sprintf("%s points to missing CA bundle: %s", env, v)
			}
			parts = append(parts, fmt.Sprintf("%s=%s", env, v))
		}
	}
	if len(parts) == 0 {
		return "Direct internet / system CA bundle (no corporate proxy or custom CA env set)", ""
	}
	return strings.Join(parts, " | "), ""
}

func sanitizeProxyDisplay(raw string) string {
	// Never leak proxy username:password credentials in doctor output
	if at := strings.IndexByte(raw, '@'); at >= 0 {
		if scheme := strings.Index(raw, "://"); scheme >= 0 && scheme < at {
			return raw[:scheme+3] + "[REDACTED]@" + raw[at+1:]
		}
		return "[REDACTED]@" + raw[at+1:]
	}
	return raw
}
