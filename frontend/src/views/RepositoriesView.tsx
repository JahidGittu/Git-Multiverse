import { useState } from 'react';
import {
  FolderOpen,
  RefreshCw,
  CheckCircle2,
  ShieldAlert,
  DownloadCloud,
  FolderPlus,
  AlertTriangle,
  Plus,
  Trash2,
} from 'lucide-react';
import {
  addDirectoryRule,
  cloneRepository,
  createPattern,
  deletePattern,
  detectAccount,
  initRepository,
  removeDirectoryRule,
  selectDirectory,
} from '../api';
import type {
  Account,
  CloneEntry,
  DetectResult,
  DirectoryRule,
  Pattern,
  RepoScanResult,
} from '../api/types';
import { useToast } from '../components/Toast';

interface RepositoriesViewProps {
  accounts: Account[];
  repos: RepoScanResult[];
  rules: DirectoryRule[];
  patterns: Pattern[];
  history: CloneEntry[];
  scanning: boolean;
  subTab?: 'scan' | 'clone' | 'rules';
  onSubTabChange?: (tab: 'scan' | 'clone' | 'rules') => void;
  onScan: () => Promise<void>;
  onSelectRepo: (repoPath: string) => void;
  onRefresh: () => Promise<void>;
}

const ASSET_NAMES = new Set(['images', 'img', 'assets', 'css', 'styles', 'js', 'scripts', 'fonts', 'media', 'icons', 'static']);

export default function RepositoriesView({
  accounts = [],
  repos = [],
  rules = [],
  patterns = [],
  history = [],
  scanning,
  subTab: controlledSubTab,
  onSubTabChange,
  onScan,
  onSelectRepo,
  onRefresh,
}: RepositoriesViewProps) {
  const { toast } = useToast();
  const [localSubTab, setLocalSubTab] = useState<'scan' | 'clone' | 'rules'>('scan');
  const subTab = controlledSubTab || localSubTab;
  const setSubTab = (next: 'scan' | 'clone' | 'rules') => {
    setLocalSubTab(next);
    onSubTabChange?.(next);
  };

  // Clone & Safe Init
  const [cloneURL, setCloneURL] = useState('');
  const [cloneDir, setCloneDir] = useState('');
  const [cloneAcct, setCloneAcct] = useState('');
  const [detectPreview, setDetectPreview] = useState<DetectResult | null>(null);
  const [initDir, setInitDir] = useState('');
  const [initAcct, setInitAcct] = useState(accounts[0]?.name || '');
  const [busy, setBusy] = useState(false);

  // Rules & Patterns
  const [ruleDir, setRuleDir] = useState('');
  const [ruleAcct, setRuleAcct] = useState(accounts[0]?.name || '');
  const [patAcctID, setPatAcctID] = useState(accounts[0]?.id || '');
  const [patType, setPatType] = useState('org');
  const [patValue, setPatValue] = useState('');

  const handleURLChange = async (url: string) => {
    setCloneURL(url);
    if (!url.trim()) {
      setDetectPreview(null);
      return;
    }
    try {
      const res = await detectAccount(url.trim());
      setDetectPreview(res);
      if (!cloneAcct) setCloneAcct(res.account.name);
    } catch {
      setDetectPreview(null);
    }
  };

  const handleClone = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!cloneURL.trim()) return;
    setBusy(true);
    try {
      const msg = await cloneRepository(cloneURL.trim(), cloneDir.trim(), cloneAcct);
      toast(msg || 'Repository cloned', 'success');
      await onRefresh();
      await onScan();
      if (cloneDir.trim()) onSelectRepo(cloneDir.trim());
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const initBase = initDir.trim().split(/[\\/]/).filter(Boolean).pop()?.toLowerCase() || '';
  const isAssetDir = ASSET_NAMES.has(initBase);
  const parentSuggestion = initDir.trim().replace(/[\\/][^\\/]+[\\/]?$/, '');

  const handleInit = async () => {
    if (!initDir.trim()) {
      toast('Choose a project directory first', 'warning');
      return;
    }
    setBusy(true);
    try {
      const status = await initRepository(initDir.trim(), initAcct || accounts[0]?.name || '');
      toast(`Initialized repo & bound ${status.account || status.email}`, 'success');
      await onRefresh();
      await onScan();
      onSelectRepo(initDir.trim());
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault();
    const target = ruleAcct || accounts[0]?.name;
    if (!ruleDir.trim() || !target) return;
    setBusy(true);
    try {
      await addDirectoryRule(ruleDir.trim(), target);
      toast(`Added includeIf rule for ${ruleDir}`, 'success');
      setRuleDir('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleAddPattern = async (e: React.FormEvent) => {
    e.preventDefault();
    const aid = patAcctID || accounts[0]?.id;
    if (!aid || !patValue.trim()) return;
    setBusy(true);
    try {
      await createPattern({
        account_id: aid,
        pattern_type: patType,
        pattern: patValue.trim(),
        priority: 8,
        is_enabled: true,
      });
      toast(`Added ${patType} pattern '${patValue}'`, 'success');
      setPatValue('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const acctName = (id: string) => accounts.find((a) => a.id === id)?.name || id.slice(0, 8);

  return (
    <div className="px-6 py-5 max-w-6xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-app-text tracking-tight">Repositories & Rules</h1>
          <p className="text-xs text-app-muted mt-1">
            Audit local Git folders, clone with identity binding, initialize safely, and configure <code className="font-mono">includeIf</code> rules.
          </p>
        </div>
        <button onClick={() => onScan()} disabled={scanning} className="btn-secondary shrink-0">
          <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
          Rescan Repos
        </button>
      </div>

      {/* Segmented Switch */}
      <div className="inline-flex p-1 rounded-lg bg-app-sidebar border border-app-border">
        {[
          ['scan', `Discovered Repos (${repos.length})`],
          ['clone', 'Smart Clone & Safe Init'],
          ['rules', `Folder Rules & Patterns (${rules.length + patterns.length})`],
        ].map(([id, label]) => (
          <button
            key={id}
            onClick={() => setSubTab(id as typeof subTab)}
            className={`px-3.5 py-1.5 rounded-md text-xs font-medium transition-colors ${
              subTab === id ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted hover:text-app-text'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {subTab === 'scan' && (
        <div className="surface divide-y divide-app-border">
          {repos.length === 0 ? (
            <div className="p-8 text-center text-xs text-app-muted">
              No repositories scanned yet. Click <strong className="text-app-text">Rescan Repos</strong>.
            </div>
          ) : (
            repos.map((r) => (
              <div key={r.path} className="p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2">
                    {r.hasIssue ? (
                      <ShieldAlert className="w-4 h-4 text-amber-400 shrink-0" />
                    ) : (
                      <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0" />
                    )}
                    <span className="text-xs font-mono font-medium text-app-text truncate">{r.path}</span>
                  </div>
                  <div className="text-[11px] font-mono text-app-muted truncate pl-6">
                    {r.userName || '(unset)'} &lt;{r.userEmail || 'unset'}&gt; {r.remoteUrl ? `• ${r.remoteUrl}` : ''}
                  </div>
                  {r.issueReason && <div className="text-[11px] text-amber-300 pl-6">{r.issueReason}</div>}
                </div>
                <button onClick={() => onSelectRepo(r.path)} className="btn-secondary py-1.5 shrink-0">
                  Inspect / Fix
                </button>
              </div>
            ))
          )}
        </div>
      )}

      {subTab === 'clone' && (
        <div className="space-y-6">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <form onSubmit={handleClone} className="surface p-5 space-y-3.5">
              <div className="flex items-center gap-2 text-xs font-semibold text-app-text">
                <DownloadCloud className="w-4 h-4 text-app-accent-hover" />
                Smart Clone
              </div>
              <div>
                <label className="field-label">Repository URL</label>
                <input required value={cloneURL} onChange={(e) => handleURLChange(e.target.value)} placeholder="https://github.com/PTTABD/repo.git" className="input font-mono" />
              </div>
              {detectPreview && (
                <div className="text-xs text-emerald-400 flex items-center gap-1.5">
                  <CheckCircle2 className="w-3.5 h-3.5" />
                  Matched {detectPreview.account.name} ({(detectPreview.confidence * 100).toFixed(0)}%)
                </div>
              )}
              <div>
                <label className="field-label">Destination Folder</label>
                <div className="flex gap-2">
                  <input value={cloneDir} onChange={(e) => setCloneDir(e.target.value)} placeholder="Optional folder path" className="input font-mono flex-1" />
                  <button
                    type="button"
                    onClick={async () => {
                      const d = await selectDirectory('Choose Clone Destination');
                      if (d) setCloneDir(d);
                    }}
                    className="btn-secondary px-2.5"
                  >
                    <FolderOpen className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
              <div>
                <label className="field-label">Account Profile</label>
                <select value={cloneAcct} onChange={(e) => setCloneAcct(e.target.value)} className="select">
                  <option value="">Auto-detect</option>
                  {accounts.map((a) => (
                    <option key={a.id} value={a.name}>{a.name} ({a.email})</option>
                  ))}
                </select>
              </div>
              <button type="submit" disabled={busy} className="btn-primary w-full">Clone Repository</button>
            </form>

            <div className="surface p-5 space-y-3.5 flex flex-col justify-between">
              <div className="space-y-3.5">
                <div className="flex items-center gap-2 text-xs font-semibold text-app-text">
                  <FolderPlus className="w-4 h-4 text-sky-400" />
                  Guarded Git Init
                </div>
                <div>
                  <label className="field-label">Project Root Folder</label>
                  <div className="flex gap-2">
                    <input value={initDir} onChange={(e) => setInitDir(e.target.value)} placeholder="C:\Users\...\Desktop\Project" className="input font-mono flex-1" />
                    <button
                      type="button"
                      onClick={async () => {
                        const d = await selectDirectory('Select Project Root Folder');
                        if (d) setInitDir(d);
                      }}
                      className="btn-secondary px-2.5"
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
                {isAssetDir && parentSuggestion && (
                  <div className="p-3 rounded-md bg-amber-500/10 border border-amber-500/25 space-y-2 text-xs text-amber-200">
                    <div className="flex items-start gap-2">
                      <AlertTriangle className="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
                      <span><code className="font-mono">{initBase}/</code> looks like a subfolder. Use parent <code className="font-mono">{parentSuggestion}</code>?</span>
                    </div>
                    <button type="button" onClick={() => setInitDir(parentSuggestion)} className="btn-secondary py-1">Use Parent Folder</button>
                  </div>
                )}
                <div>
                  <label className="field-label">Bind Identity Profile</label>
                  <select value={initAcct || accounts[0]?.name || ''} onChange={(e) => setInitAcct(e.target.value)} className="select">
                    {accounts.map((a) => (
                      <option key={a.id} value={a.name}>{a.name} — {a.email}</option>
                    ))}
                  </select>
                </div>
              </div>
              <button type="button" disabled={busy} onClick={handleInit} className="btn-primary w-full">Initialize & Bind</button>
            </div>
          </div>

          {history.length > 0 && (
            <div className="surface divide-y divide-app-border">
              {history.slice(0, 5).map((h) => (
                <div key={h.id} className="px-4 py-2.5 flex items-center justify-between gap-2 text-xs">
                  <span className="font-mono text-app-text truncate">{h.url}</span>
                  <span className="pill-muted shrink-0">{h.accountName || 'Auto'}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {subTab === 'rules' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="surface overflow-hidden">
            <div className="px-4 py-3 border-b border-app-border text-xs font-semibold text-app-text">
              Directory Rules (includeIf)
            </div>
            <form onSubmit={handleAddRule} className="p-3.5 border-b border-app-border space-y-2">
              <div className="flex gap-2">
                <input value={ruleDir} onChange={(e) => setRuleDir(e.target.value)} placeholder="C:\Projects\Work" className="input font-mono flex-1" />
                <button type="button" onClick={async () => { const d = await selectDirectory('Select Base Folder'); if (d) setRuleDir(d); }} className="btn-secondary px-2.5">
                  <FolderOpen className="w-3.5 h-3.5" />
                </button>
              </div>
              <div className="flex gap-2">
                <select value={ruleAcct || accounts[0]?.name || ''} onChange={(e) => setRuleAcct(e.target.value)} className="select flex-1">
                  {accounts.map((a) => <option key={a.id} value={a.name}>{a.name}</option>)}
                </select>
                <button type="submit" disabled={busy} className="btn-primary"><Plus className="w-3.5 h-3.5" /> Add</button>
              </div>
            </form>
            <div className="divide-y divide-app-border">
              {rules.length === 0 ? (
                <div className="p-5 text-center text-xs text-app-dim">No directory rules configured.</div>
              ) : (
                rules.map((r) => (
                  <div key={r.directory} className="px-4 py-2.5 flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="text-xs font-mono text-app-text truncate">{r.directory}</div>
                      <div className="text-[11px] text-app-muted">{r.accountName} &lt;{r.email}&gt;</div>
                    </div>
                    <button onClick={async () => { await removeDirectoryRule(r.directory); await onRefresh(); }} className="btn-ghost text-red-400 p-1.5">
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))
              )}
            </div>
          </div>

          <div className="surface overflow-hidden">
            <div className="px-4 py-3 border-b border-app-border text-xs font-semibold text-app-text">
              URL Detection Patterns
            </div>
            <form onSubmit={handleAddPattern} className="p-3.5 border-b border-app-border space-y-2">
              <div className="grid grid-cols-2 gap-2">
                <select value={patAcctID || accounts[0]?.id || ''} onChange={(e) => setPatAcctID(e.target.value)} className="select">
                  {accounts.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
                </select>
                <select value={patType} onChange={(e) => setPatType(e.target.value)} className="select">
                  <option value="org">org</option>
                  <option value="domain">domain</option>
                  <option value="url_regex">url_regex</option>
                  <option value="path">path</option>
                </select>
              </div>
              <div className="flex gap-2">
                <input value={patValue} onChange={(e) => setPatValue(e.target.value)} placeholder="e.g. pttabd" className="input font-mono flex-1" />
                <button type="submit" disabled={busy} className="btn-primary"><Plus className="w-3.5 h-3.5" /> Add</button>
              </div>
            </form>
            <div className="divide-y divide-app-border">
              {patterns.length === 0 ? (
                <div className="p-5 text-center text-xs text-app-dim">No URL patterns defined.</div>
              ) : (
                patterns.map((p) => (
                  <div key={p.id} className="px-4 py-2.5 flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="pill-accent">{p.pattern_type}</span>
                        <span className="text-xs font-mono text-app-text truncate">{p.pattern}</span>
                      </div>
                      <div className="text-[11px] text-app-muted mt-0.5">{acctName(p.account_id)}</div>
                    </div>
                    <button onClick={async () => { await deletePattern(p.id); await onRefresh(); }} className="btn-ghost text-red-400 p-1.5">
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
