package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// EnvShareOptions configures bot-proof secret handoff behavior (R12).
type EnvShareOptions struct {
	MaxViews     int
	TTL          time.Duration
	LoopbackOnly bool
	InsecureLAN  bool // Must be explicitly set to allow plain HTTP on non-loopback LAN
	UseTLS       bool // Default true when !LoopbackOnly && !InsecureLAN
}

// EnvShareSession represents an active bot-proof ephemeral secret sharing server.
type EnvShareSession struct {
	URL         string
	SPKIPin     string // sha256/<base64> pin when served over ephemeral HTTPS
	RevealToken string // Per-link X-GitM-Reveal header token
	IsTLS       bool
	ExpiresAt   time.Time
	MaxViews    int32
	ViewsUsed   func() int32
	Close       func() error
	WaitExpired <-chan struct{}
}

// StartBotProofShareServer starts an ephemeral E2E-encrypted secret handoff server.
// Loopback links work immediately over HTTP (localhost is a browser Secure Context for WebCrypto).
// Non-loopback LAN links default to ephemeral self-signed HTTPS with an SPKI pin and require
// GITM_EXPERIMENTAL_LAN=1 unless loopbackOnly=true.
func StartBotProofShareServer(ctx context.Context, envBytes []byte, maxViews int, ttl time.Duration, loopbackOnly bool) (*EnvShareSession, error) {
	return StartBotProofShareServerWithOptions(ctx, envBytes, EnvShareOptions{
		MaxViews:     maxViews,
		TTL:          ttl,
		LoopbackOnly: loopbackOnly,
		UseTLS:       !loopbackOnly,
	})
}

func computeRevealToken(token string) string {
	sum := sha256.Sum256([]byte("gitm-reveal:" + token))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

func isUnfurlerUserAgent(ua string) bool {
	low := strings.ToLower(strings.TrimSpace(ua))
	if low == "" {
		return false
	}
	for _, bot := range []string{
		"slackbot", "discordbot", "whatsapp", "twitterbot", "telegrambot",
		"facebookexternalhit", "linkedinbot", "skypeuripreview", "googlebot",
		"bingbot", "applebot", "embedly", "unfurl", "preview",
	} {
		if strings.Contains(low, bot) {
			return true
		}
	}
	return false
}

func generateEphemeralShareTLSCert(advertiseIP string, ttl time.Duration) (tls.Certificate, string, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	validFor := ttl + 10*time.Minute
	if validFor < time.Hour {
		validFor = time.Hour
	}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if parsedIP := net.ParseIP(advertiseIP); parsedIP != nil {
		ips = append(ips, parsedIP)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "GitMultiverse Ephemeral Share"},
		NotBefore:    time.Now().Add(-2 * time.Minute),
		NotAfter:     time.Now().Add(validFor),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  ips,
		DNSNames:     []string{"localhost"},
	}
	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	spkiBytes, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	spkiHash := sha256.Sum256(spkiBytes)
	pin := "sha256/" + base64.StdEncoding.EncodeToString(spkiHash[:])

	cert := tls.Certificate{
		Certificate: [][]byte{derBytes},
		PrivateKey:  priv,
	}
	return cert, pin, nil
}

// StartBotProofShareServerWithOptions starts an ephemeral E2E-encrypted secret handoff server with
// strict WebCrypto secure-context checking, ephemeral HTTPS on LAN, anti-unfurler guards, and race-free view tracking (R12).
func StartBotProofShareServerWithOptions(ctx context.Context, envBytes []byte, opts EnvShareOptions) (*EnvShareSession, error) {
	if len(envBytes) == 0 {
		return nil, errors.New("cannot share empty secret payload")
	}
	if len(envBytes) > maxEnvFileBytes {
		return nil, errors.New("secret payload exceeds 2 MiB share limit")
	}
	if opts.MaxViews <= 0 {
		opts.MaxViews = 1
	}
	if opts.TTL <= 0 {
		opts.TTL = 15 * time.Minute
	}

	if !opts.LoopbackOnly {
		if !IsExperimentalLANEnabled() {
			return nil, errors.New("LAN env share is [experimental] and disabled by default; set GITM_EXPERIMENTAL_LAN=1 (or pass --loopback for localhost)")
		}
		if !opts.UseTLS && !opts.InsecureLAN {
			return nil, errors.New("refusing plain HTTP over LAN (browsers disable WebCrypto on non-HTTPS LAN origins); use default HTTPS or pass --insecure-lan with 'gitm env fetch'")
		}
	}

	aesKey := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, aesKey); err != nil {
		return nil, err
	}
	defer zeroByteSlice(aesKey)

	tokenRaw := make([]byte, 20)
	if _, err := io.ReadFull(rand.Reader, tokenRaw); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(tokenRaw)
	revealToken := computeRevealToken(token)
	keyFrag := base64.RawURLEncoding.EncodeToString(aesKey)

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nonce, envBytes, nil)

	nonceB64 := base64.StdEncoding.EncodeToString(nonce)
	cipherB64 := base64.StdEncoding.EncodeToString(ciphertext)

	bindHost := "127.0.0.1"
	advertiseHost := "127.0.0.1"
	if !opts.LoopbackOnly {
		if lanIP := detectPrimaryLANIPv4(); lanIP != "" {
			bindHost = "0.0.0.0"
			advertiseHost = lanIP
		}
	}

	useTLS := opts.UseTLS
	if !opts.LoopbackOnly && !opts.InsecureLAN {
		useTLS = true
	}

	var tlsCfg *tls.Config
	spkiPin := ""
	if useTLS {
		cert, pin, cErr := generateEphemeralShareTLSCert(advertiseHost, opts.TTL)
		if cErr != nil {
			return nil, fmt.Errorf("generate ephemeral HTTPS cert: %w", cErr)
		}
		spkiPin = pin
		tlsCfg = &tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{cert},
		}
	}

	rawLn, err := net.Listen("tcp", bindHost+":0")
	if err != nil {
		return nil, fmt.Errorf("bind LAN share socket: %w", err)
	}
	tcpAddr, _ := rawLn.Addr().(*net.TCPAddr)
	ln := rawLn
	scheme := "http"
	if useTLS {
		scheme = "https"
		ln = tls.NewListener(rawLn, tlsCfg)
	}
	shareURL := fmt.Sprintf("%s://%s:%d/s/%s#%s", scheme, advertiseHost, tcpAddr.Port, token, keyFrag)

	viewsRemaining := int32(opts.MaxViews)
	var totalViews atomic.Int32
	expiresAt := time.Now().Add(opts.TTL)
	doneCh := make(chan struct{})
	var closeOnce sync.Once
	var mu sync.Mutex

	var srv *http.Server
	shutdownFn := func() error {
		var closeErr error
		closeOnce.Do(func() {
			mu.Lock()
			cipherB64 = ""
			nonceB64 = ""
			for i := range ciphertext {
				ciphertext[i] = 0
			}
			mu.Unlock()
			if srv != nil {
				sCtx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
				defer cancel()
				closeErr = srv.Shutdown(sCtx)
			}
			close(doneCh)
		})
		return closeErr
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/s/"+token, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte("/s/"+token)) != 1 {
			http.NotFound(w, r)
			return
		}
		// Never decrement views on GET so Slack/Teams/Discord unfurl crawlers stay harmless.
		// Read viewsRemaining under mu to guarantee race-free reads under -race (R12).
		mu.Lock()
		rem := int(viewsRemaining)
		mu.Unlock()

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = io.WriteString(w, renderBotProofShareHTML(token, revealToken, rem, expiresAt))
	})

	mux.HandleFunc("/s/"+token+"/reveal", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required (GET crawlers cannot reveal)", http.StatusMethodNotAllowed)
			return
		}
		if isUnfurlerUserAgent(r.UserAgent()) {
			http.Error(w, "Automated link previewers are blocked from revealing secrets", http.StatusForbidden)
			return
		}
		// Require per-link anti-CSRF/anti-bot header unless loopback legacy compat? Always enforce per R12!
		hdrToken := strings.TrimSpace(r.Header.Get("X-GitM-Reveal"))
		if subtle.ConstantTimeCompare([]byte(hdrToken), []byte(revealToken)) != 1 {
			http.Error(w, "Missing or invalid X-GitM-Reveal header", http.StatusForbidden)
			return
		}
		// Same-origin check whenever Origin header is sent by a browser.
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if u, uErr := url.Parse(origin); uErr != nil || !strings.EqualFold(u.Host, r.Host) {
				http.Error(w, "Cross-origin reveal blocked", http.StatusForbidden)
				return
			}
		}
		if time.Now().After(expiresAt) {
			go func() { _ = shutdownFn() }()
			http.Error(w, "Share link expired", http.StatusGone)
			return
		}

		mu.Lock()
		if viewsRemaining <= 0 || cipherB64 == "" {
			mu.Unlock()
			http.Error(w, "Secret already burned after maximum views", http.StatusGone)
			return
		}
		viewsRemaining--
		left := viewsRemaining
		totalViews.Add(1)
		respPayload := struct {
			NonceB64  string `json:"nonce"`
			CipherB64 string `json:"ciphertext"`
			ViewsLeft int32  `json:"viewsLeft"`
		}{
			NonceB64:  nonceB64,
			CipherB64: cipherB64,
			ViewsLeft: left,
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(respPayload)

		if left <= 0 {
			go func() {
				time.Sleep(150 * time.Millisecond)
				_ = shutdownFn()
			}()
		}
	})

	srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		_ = srv.Serve(ln)
	}()

	go func() {
		timer := time.NewTimer(opts.TTL)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			_ = shutdownFn()
		case <-timer.C:
			_ = shutdownFn()
		case <-doneCh:
		}
	}()

	return &EnvShareSession{
		URL:         shareURL,
		SPKIPin:     spkiPin,
		RevealToken: revealToken,
		IsTLS:       useTLS,
		ExpiresAt:   expiresAt,
		MaxViews:    int32(opts.MaxViews),
		ViewsUsed:   totalViews.Load,
		Close:       shutdownFn,
		WaitExpired: doneCh,
	}, nil
}

// FetchBotProofShareURL retrieves and decrypts a GitMultiverse share URL directly in the CLI,
// keeping the #fragment AES key strictly local and verifying the TLS SPKI pin on HTTPS links (R12).
func FetchBotProofShareURL(ctx context.Context, rawShareURL, expectedSPKIPin string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(rawShareURL))
	if err != nil {
		return nil, fmt.Errorf("invalid share URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported share URL scheme %q (expected http or https)", u.Scheme)
	}
	frag := strings.TrimSpace(u.Fragment)
	if frag == "" {
		return nil, errors.New("share URL is missing the #fragment decryption key")
	}
	aesKey, err := base64.RawURLEncoding.DecodeString(frag)
	if err != nil || len(aesKey) != 32 {
		return nil, errors.New("invalid #fragment AES-256 key in share URL")
	}
	defer zeroByteSlice(aesKey)

	if !strings.HasPrefix(u.Path, "/s/") {
		return nil, fmt.Errorf("unexpected share URL path %q", u.Path)
	}
	token := strings.TrimPrefix(u.Path, "/s/")
	token = strings.TrimSuffix(token, "/")
	if token == "" || strings.Contains(token, "/") {
		return nil, errors.New("invalid share token in URL path")
	}
	revealToken := computeRevealToken(token)

	// Strip fragment before making HTTP request so key NEVER leaves this process.
	u.Fragment = ""
	revealURL := strings.TrimRight(u.String(), "/") + "/reveal"

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if u.Scheme == "https" {
		pin := strings.TrimSpace(expectedSPKIPin)
		if pin == "" {
			return nil, errors.New("HTTPS ephemeral share requires --pin <sha256/...> printed by the sender to prevent MITM")
		}
		transport.TLSClientConfig = &tls.Config{
			MinVersion:         tls.VersionTLS13,
			InsecureSkipVerify: true, // Verified strictly via VerifyPeerCertificate SPKI pin check below!
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return errors.New("server presented no TLS certificate")
				}
				cert, pErr := x509.ParseCertificate(rawCerts[0])
				if pErr != nil {
					return pErr
				}
				now := time.Now()
				if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
					return errors.New("ephemeral share TLS certificate expired or not yet valid")
				}
				spki, mErr := x509.MarshalPKIXPublicKey(cert.PublicKey)
				if mErr != nil {
					return mErr
				}
				sum := sha256.Sum256(spki)
				gotPin := "sha256/" + base64.StdEncoding.EncodeToString(sum[:])
				if subtle.ConstantTimeCompare([]byte(gotPin), []byte(pin)) != 1 {
					return fmt.Errorf("TLS SPKI pin mismatch: got %s, expected %s", gotPin, pin)
				}
				return nil
			},
		}
	}

	client := &http.Client{Transport: transport, Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, revealURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-GitM-Reveal", revealToken)
	req.Header.Set("User-Agent", "gitm-cli/2.6.1")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch share link: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxEnvFileBytes*2))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("share server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload struct {
		NonceB64  string `json:"nonce"`
		CipherB64 string `json:"ciphertext"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse share payload: %w", err)
	}
	nonce, err := base64.StdEncoding.DecodeString(payload.NonceB64)
	if err != nil {
		return nil, fmt.Errorf("decode nonce: %w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(payload.CipherB64)
	if err != nil {
		return nil, fmt.Errorf("decode ciphertext: %w", err)
	}
	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt share payload (wrong #fragment key or tampered data): %w", err)
	}
	return plain, nil
}

func detectPrimaryLANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, aErr := iface.Addrs()
		if aErr != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
				continue
			}
			return v4.String()
		}
	}
	return ""
}

func renderBotProofShareHTML(token, revealToken string, viewsLeft int, expiresAt time.Time) string {
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="robots" content="noindex,nofollow" />
<title>GitMultiverse Encrypted .env Share</title>
<style>
  body { font-family: system-ui, -apple-system, sans-serif; background: #181a1f; color: #e2e8f0; margin: 0; padding: 32px; display: flex; justify-content: center; }
  .card { max-width: 680px; width: 100%%; background: #1e2127; border: 1px solid #30363d; border-radius: 10px; padding: 24px; }
  h1 { margin: 0 0 8px; font-size: 18px; }
  .meta { color: #94a3b8; font-size: 13px; margin-bottom: 18px; }
  button { background: #2563eb; color: #fff; border: 0; border-radius: 6px; padding: 10px 16px; font-size: 14px; font-weight: 600; cursor: pointer; }
  button:disabled { opacity: 0.5; cursor: not-allowed; }
  pre { background: #0f1115; border: 1px solid #30363d; border-radius: 6px; padding: 14px; overflow-x: auto; font-size: 12px; display: none; white-space: pre-wrap; }
  .err { color: #f87171; font-size: 13px; margin-top: 12px; }
</style>
</head>
<body>
<div class="card">
  <h1>Encrypted .env Handoff (Zero-Knowledge Share)</h1>
  <div class="meta">Remaining views: %d · Expires at %s · Decrypted only in your browser from URL #fragment.</div>
  <button id="btn">Reveal Encrypted Secrets (Burns 1 View)</button>
  <button id="copy" style="display:none;margin-left:8px;background:#334155">Copy</button>
  <div id="status" class="meta" style="margin-top:12px;"></div>
  <pre id="out"></pre>
  <div id="err" class="err"></div>
</div>
<script>
const btn = document.getElementById('btn');
const copyBtn = document.getElementById('copy');
const out = document.getElementById('out');
const errEl = document.getElementById('err');
const statusEl = document.getElementById('status');
const revealToken = %q;
function b64uToBytes(s) {
  s = s.replace(/-/g, '+').replace(/_/g, '/');
  while (s.length %% 4) s += '=';
  const bin = atob(s);
  return Uint8Array.from(bin, c => c.charCodeAt(0));
}
function b64ToBytes(s) {
  const bin = atob(s);
  return Uint8Array.from(bin, c => c.charCodeAt(0));
}
if (!window.crypto || !window.crypto.subtle) {
  btn.disabled = true;
  errEl.textContent = 'WebCrypto (crypto.subtle) requires HTTPS or localhost. No view was burned. Decrypt from the terminal instead: gitm env fetch "<full-url-with-#fragment>"';
}
btn.addEventListener('click', async () => {
  errEl.textContent = '';
  if (!window.crypto || !window.crypto.subtle) {
    errEl.textContent = 'WebCrypto unavailable in this insecure context; view NOT burned. Run: gitm env fetch "<url>"';
    return;
  }
  const frag = (window.location.hash || '').slice(1);
  if (!frag) { errEl.textContent = 'Missing #fragment decryption key in URL (view NOT burned).'; return; }
  btn.disabled = true;
  try {
    const resp = await fetch('/s/%s/reveal', {
      method: 'POST',
      headers: { 'X-GitM-Reveal': revealToken }
    });
    if (!resp.ok) throw new Error(await resp.text());
    const data = await resp.json();
    const rawKey = b64uToBytes(frag);
    const key = await crypto.subtle.importKey('raw', rawKey, { name: 'AES-GCM' }, false, ['decrypt']);
    const pt = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: b64ToBytes(data.nonce) }, key, b64ToBytes(data.ciphertext));
    const text = new TextDecoder().decode(pt);
    out.textContent = text;
    out.style.display = 'block';
    copyBtn.style.display = 'inline-block';
    statusEl.textContent = 'Decrypted locally. Views left: ' + data.viewsLeft;
    copyBtn.onclick = () => navigator.clipboard.writeText(text);
  } catch (e) {
    errEl.textContent = 'Failed: ' + (e && e.message ? e.message : e);
  }
});
</script>
</body>
</html>`, viewsLeft, expiresAt.Format(time.Kitchen), revealToken, token)
}
