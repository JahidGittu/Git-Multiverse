package handlers

import (
	"net/http"
)

const telemetryDashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<link rel="icon" href="data:," />
<title>GitMultiverse Enterprise Telemetry &amp; Bug Triage</title>
<style>
  :root {
    --bg: #0f172a; --card: #172235; --card2: #111b2d; --border: #28354d;
    --text: #e2e8f0; --muted: #94a3b8; --accent: #6366f1; --ok: #10b981;
    --warn: #f59e0b; --err: #ef4444;
  }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: Inter, Segoe UI, system-ui, sans-serif; background: var(--bg); color: var(--text); font-size: 13px; }
  .wrap { max-width: 1240px; margin: 0 auto; padding: 24px 20px; }
  header { display: flex; justify-content: space-between; align-items: center; gap: 16px; flex-wrap: wrap; margin-bottom: 20px; }
  h1 { margin: 0; font-size: 20px; font-weight: 700; }
  .sub { color: var(--muted); font-size: 12px; margin-top: 3px; }
  .card { background: var(--card); border: 1px solid var(--border); border-radius: 10px; padding: 16px; }
  .grid4 { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 12px; margin-bottom: 16px; }
  .kpi-label { font-size: 11px; text-transform: uppercase; letter-spacing: .06em; color: var(--muted); }
  .kpi-val { font-size: 26px; font-weight: 700; margin-top: 4px; font-variant-numeric: tabular-nums; }
  .row { display: flex; gap: 10px; flex-wrap: wrap; align-items: center; }
  input, select, button { font: inherit; border-radius: 7px; border: 1px solid var(--border); background: var(--card2); color: var(--text); padding: 7px 11px; }
  button { cursor: pointer; background: #1e293b; }
  button:hover { border-color: var(--accent); }
  button.primary { background: var(--accent); border-color: var(--accent); color: #fff; font-weight: 600; }
  .pill { display: inline-block; padding: 2px 8px; border-radius: 999px; font-size: 11px; font-weight: 600; border: 1px solid var(--border); }
  .pill.open { color: #fca5a5; border-color: rgba(239,68,68,.4); background: rgba(239,68,68,.12); }
  .pill.acknowledged { color: #fcd34d; border-color: rgba(245,158,11,.4); background: rgba(245,158,11,.12); }
  .pill.resolved { color: #6ee7b7; border-color: rgba(16,185,129,.4); background: rgba(16,185,129,.12); }
  .issue { border-top: 1px solid var(--border); padding: 14px 0; }
  .issue:first-child { border-top: 0; }
  .mono { font-family: ui-monospace, SFMono-Regular, Consolas, monospace; font-size: 12px; }
  pre { background: var(--card2); border: 1px solid var(--border); border-radius: 8px; padding: 10px; overflow-x: auto; white-space: pre-wrap; margin: 8px 0 0; }
  .crumbs { margin-top: 8px; display: flex; flex-direction: column; gap: 4px; border-left: 2px solid var(--accent); padding-left: 10px; }
  .crumb-item { font-size: 11px; color: var(--muted); }
  .crumb-cat { color: #a5b4fc; font-weight: 600; }
  .hidden { display: none; }
</style>
</head>
<body>
<div class="wrap">
  <header>
    <div>
      <h1>GitMultiverse Enterprise Telemetry &amp; Bug Triage</h1>
      <div class="sub">Secret-redacted errors, crashes &amp; user action breadcrumbs across CLI, Desktop &amp; Installer</div>
    </div>
    <div class="row">
      <button id="refreshBtn" class="hidden" type="button">Refresh</button>
      <button id="logoutBtn" class="hidden" type="button">Sign Out</button>
    </div>
  </header>

  <section id="loginCard" class="card" style="max-width:440px;margin:40px auto;">
    <h2 style="margin:0 0 6px;font-size:15px;">Sign In to Triage Console</h2>
    <p class="sub" style="margin-bottom:14px;">Requires authenticated administrator JWT or API key configured on <code>cmd/backend</code>.</p>
    <form id="loginForm" style="display:flex;flex-direction:column;gap:10px;">
      <input id="emailInput" type="email" placeholder="Admin email (for JWT login)" autocomplete="username" />
      <input id="passInput" type="password" placeholder="Password" autocomplete="current-password" />
      <div class="sub" style="text-align:center;">— or —</div>
      <input id="apiKeyInput" type="password" placeholder="Static API Key (optional)" autocomplete="off" />
      <button class="primary" type="submit">Authenticate &amp; Open Dashboard</button>
      <div id="loginErr" class="sub" style="color:#fca5a5;"></div>
    </form>
  </section>

  <section id="dashSection" class="hidden">
    <div class="grid4">
      <div class="card"><div class="kpi-label">Total Occurrences</div><div id="kTotal" class="kpi-val">0</div></div>
      <div class="card"><div class="kpi-label">Unique Fingerprints</div><div id="kUnique" class="kpi-val">0</div></div>
      <div class="card"><div class="kpi-label">Open Bugs</div><div id="kOpen" class="kpi-val" style="color:#fca5a5;">0</div></div>
      <div class="card"><div class="kpi-label">Resolved Bugs</div><div id="kResolved" class="kpi-val" style="color:#6ee7b7;">0</div></div>
    </div>

    <div class="card" style="margin-bottom:16px;">
      <div class="row">
        <select id="fSurface">
          <option value="">All Surfaces</option>
          <option value="desktop">Desktop</option>
          <option value="cli">CLI (gitm)</option>
          <option value="installer">Installer</option>
          <option value="backend">Backend</option>
        </select>
        <select id="fStatus">
          <option value="">All Statuses</option>
          <option value="open">Open</option>
          <option value="acknowledged">Acknowledged</option>
          <option value="resolved">Resolved</option>
        </select>
        <input id="fSearch" type="search" placeholder="Search error message, RPC, command, or fingerprint..." style="flex:1;min-width:220px;" />
        <button id="applyFilterBtn" class="primary" type="button">Filter</button>
      </div>
    </div>

    <div class="card">
      <h2 style="margin:0 0 8px;font-size:14px;">Reported Issues &amp; Reproduction Breadcrumbs</h2>
      <div id="issuesList" class="sub">Loading...</div>
    </div>
  </section>
</div>

<script>
(() => {
  const tokKey = 'gitm_triage_token';
  const $ = (id) => document.getElementById(id);
  let token = sessionStorage.getItem(tokKey) || '';

  function setAuthUI(authed) {
    $('loginCard').classList.toggle('hidden', authed);
    $('dashSection').classList.toggle('hidden', !authed);
    $('refreshBtn').classList.toggle('hidden', !authed);
    $('logoutBtn').classList.toggle('hidden', !authed);
  }

  async function apiFetch(path, opts = {}) {
    const res = await fetch(path, {
      ...opts,
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer ' + token,
        ...(opts.headers || {}),
      },
    });
    const raw = await res.text();
    let body = {};
    try {
      body = raw ? JSON.parse(raw) : {};
    } catch {
      body = { error: raw || ('HTTP ' + res.status) };
    }
    if (res.status === 401) {
      sessionStorage.removeItem(tokKey);
      token = '';
      setAuthUI(false);
      throw new Error(body.error || 'Unauthorized');
    }
    if (!res.ok || body.success === false) {
      throw new Error(body.error || 'Request failed (' + res.status + ')');
    }
    return body.data;
  }

  async function updateStatus(fingerprint, status) {
    await apiFetch('/api/v1/telemetry/reports/status', {
      method: 'PATCH',
      body: JSON.stringify({ fingerprint, status }),
    });
    await loadDashboard();
  }

  function renderIssues(list) {
    const root = $('issuesList');
    root.textContent = '';
    if (!Array.isArray(list) || list.length === 0) {
      root.textContent = 'No matching telemetry issues recorded yet.';
      return;
    }
    for (const ev of list) {
      const box = document.createElement('div');
      box.className = 'issue';

      const top = document.createElement('div');
      top.className = 'row';
      top.style.justifyContent = 'space-between';

      const left = document.createElement('div');
      left.className = 'row';

      const pill = document.createElement('span');
      pill.className = 'pill ' + (ev.status || 'open');
      pill.textContent = (ev.status || 'open').toUpperCase();
      left.appendChild(pill);

      const meta = document.createElement('span');
      meta.className = 'mono';
      meta.textContent = '[' + (ev.surface || 'cli') + '] ' + (ev.error_code || 'APP_ERROR') + ' · ' + (ev.command_or_view || 'unknown');
      left.appendChild(meta);

      const ver = document.createElement('span');
      ver.className = 'sub';
      ver.textContent = 'v' + (ev.app_version || '?') + ' · ' + (ev.os || '?') + '/' + (ev.arch || '?') + ' · seen ' + (ev.occurrences || 1) + 'x';
      left.appendChild(ver);

      const actions = document.createElement('div');
      actions.className = 'row';
      for (const st of ['acknowledged', 'resolved', 'open']) {
        if (ev.status === st) continue;
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.textContent = st === 'acknowledged' ? 'Acknowledge' : st === 'resolved' ? 'Mark Resolved' : 'Reopen';
        btn.addEventListener('click', () => updateStatus(ev.fingerprint, st));
        actions.appendChild(btn);
      }

      top.appendChild(left);
      top.appendChild(actions);
      box.appendChild(top);

      const msg = document.createElement('pre');
      msg.className = 'mono';
      msg.textContent = ev.message || '';
      box.appendChild(msg);

      const crumbs = ev.context && Array.isArray(ev.context.breadcrumbs) ? ev.context.breadcrumbs : [];
      if (crumbs.length > 0) {
        const cWrap = document.createElement('div');
        cWrap.className = 'crumbs';
        for (const bc of crumbs) {
          const item = document.createElement('div');
          item.className = 'crumb-item mono';
          const cat = document.createElement('span');
          cat.className = 'crumb-cat';
          cat.textContent = (bc.category || 'step') + ' ';
          item.appendChild(cat);
          item.appendChild(document.createTextNode((bc.target || '') + (bc.detail ? ' (' + bc.detail + ')' : '')));
          cWrap.appendChild(item);
        }
        box.appendChild(cWrap);
      }

      if (ev.stack_trace) {
        const det = document.createElement('details');
        det.style.marginTop = '8px';
        const sum = document.createElement('summary');
        sum.className = 'sub';
        sum.style.cursor = 'pointer';
        sum.textContent = 'Sanitized stack trace';
        const stPre = document.createElement('pre');
        stPre.className = 'mono';
        stPre.textContent = ev.stack_trace;
        det.appendChild(sum);
        det.appendChild(stPre);
        box.appendChild(det);
      }

      root.appendChild(box);
    }
  }

  async function loadDashboard() {
    const q = new URLSearchParams();
    if ($('fSurface').value) q.set('surface', $('fSurface').value);
    if ($('fStatus').value) q.set('status', $('fStatus').value);
    if ($('fSearch').value.trim()) q.set('q', $('fSearch').value.trim());

    const [sum, list] = await Promise.all([
      apiFetch('/api/v1/telemetry/summary'),
      apiFetch('/api/v1/telemetry/reports?' + q.toString()),
    ]);
    $('kTotal').textContent = String(sum.totalOccurrences || 0);
    $('kUnique').textContent = String(sum.uniqueIssues || 0);
    $('kOpen').textContent = String(sum.openIssues || 0);
    $('kResolved').textContent = String(sum.resolvedIssues || 0);
    renderIssues(list);
  }

  $('loginForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    $('loginErr').textContent = '';
    const apiKey = $('apiKeyInput').value.trim();
    if (apiKey) {
      token = apiKey;
      try {
        await loadDashboard();
        sessionStorage.setItem(tokKey, token);
        setAuthUI(true);
      } catch (err) {
        $('loginErr').textContent = String(err.message || err);
      }
      return;
    }
    try {
      const res = await fetch('/api/v1/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          email: $('emailInput').value.trim(),
          password: $('passInput').value,
        }),
      });
      const raw = await res.text();
      let body = {};
      try {
        body = raw ? JSON.parse(raw) : {};
      } catch {
        body = { error: raw || ('HTTP ' + res.status) };
      }
      if (!res.ok || !body.data?.token) {
        throw new Error(body.error || 'Authentication failed');
      }
      token = body.data.token;
      sessionStorage.setItem(tokKey, token);
      setAuthUI(true);
      await loadDashboard();
    } catch (err) {
      $('loginErr').textContent = String(err.message || err);
    }
  });

  $('refreshBtn').addEventListener('click', () => loadDashboard().catch(() => {}));
  $('applyFilterBtn').addEventListener('click', () => loadDashboard().catch(() => {}));
  $('logoutBtn').addEventListener('click', () => {
    sessionStorage.removeItem(tokKey);
    token = '';
    setAuthUI(false);
  });

  if (token) {
    setAuthUI(true);
    loadDashboard().catch(() => {});
  }
})();
</script>
</body>
</html>`

// ServeTelemetryDashboard renders the authentication-gated enterprise triage web dashboard at /admin/telemetry.
func (h *Handlers) ServeTelemetryDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		Error(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data:")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(telemetryDashboardHTML))
}
