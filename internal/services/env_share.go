package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// EnvShareSession represents an active bot-proof ephemeral secret sharing server.
type EnvShareSession struct {
	URL         string
	ExpiresAt   time.Time
	MaxViews    int32
	ViewsUsed   func() int32
	Close       func() error
	WaitExpired <-chan struct{}
}

// StartBotProofShareServer starts an ephemeral E2E-encrypted secret handoff server where:
//   - The AES-256-GCM decryption key stays strictly inside the URL #fragment (never sent to server).
//   - `GET /s/<token>` always renders an inert landing page (preventing Slack/Discord/WhatsApp
//     link-preview bots from burning view #1).
//   - `POST /s/<token>/reveal` atomically consumes a view and returns the base64 ciphertext + nonce.
func StartBotProofShareServer(ctx context.Context, envBytes []byte, maxViews int, ttl time.Duration, loopbackOnly bool) (*EnvShareSession, error) {
	if len(envBytes) == 0 {
		return nil, errors.New("cannot share empty secret payload")
	}
	if len(envBytes) > maxEnvFileBytes {
		return nil, errors.New("secret payload exceeds 2 MiB share limit")
	}
	if maxViews <= 0 {
		maxViews = 1
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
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
	if !loopbackOnly {
		if lanIP := detectPrimaryLANIPv4(); lanIP != "" {
			bindHost = "0.0.0.0"
			advertiseHost = lanIP
		}
	}

	ln, err := net.Listen("tcp", bindHost+":0")
	if err != nil {
		return nil, fmt.Errorf("bind LAN share socket: %w", err)
	}
	tcpAddr, _ := ln.Addr().(*net.TCPAddr)
	shareURL := fmt.Sprintf("http://%s:%d/s/%s#%s", advertiseHost, tcpAddr.Port, token, keyFrag)

	viewsRemaining := int32(maxViews)
	var totalViews atomic.Int32
	expiresAt := time.Now().Add(ttl)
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
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = io.WriteString(w, renderBotProofShareHTML(token, int(atomic.LoadInt32(&viewsRemaining)), expiresAt))
	})

	mux.HandleFunc("/s/"+token+"/reveal", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required (GET crawlers cannot reveal)", http.StatusMethodNotAllowed)
			return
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
			NonceB64   string `json:"nonce"`
			CipherB64  string `json:"ciphertext"`
			ViewsLeft  int32  `json:"viewsLeft"`
		}{
			NonceB64:   nonceB64,
			CipherB64:  cipherB64,
			ViewsLeft:  left,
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
		timer := time.NewTimer(ttl)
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
		ExpiresAt:   expiresAt,
		MaxViews:    int32(maxViews),
		ViewsUsed:   totalViews.Load,
		Close:       shutdownFn,
		WaitExpired: doneCh,
	}, nil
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

func renderBotProofShareHTML(token string, viewsLeft int, expiresAt time.Time) string {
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
  <h1>Encrypted .env Handoff (Zero-Knowledge LAN Share)</h1>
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
btn.addEventListener('click', async () => {
  errEl.textContent = '';
  const frag = (window.location.hash || '').slice(1);
  if (!frag) { errEl.textContent = 'Missing #fragment decryption key in URL.'; return; }
  btn.disabled = true;
  try {
    const resp = await fetch('/s/%s/reveal', { method: 'POST' });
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
</html>`, viewsLeft, expiresAt.Format(time.Kitchen), token)
}
