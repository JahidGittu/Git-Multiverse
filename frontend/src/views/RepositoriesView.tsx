import { useEffect, useRef, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  DownloadCloud,
  FolderOpen,
  FolderPlus,
} from 'lucide-react';
import {
  cloneRepository,
  detectAccount,
  initRepository,
  selectDirectory,
} from '../api';
import type {
  Account,
  CloneEntry,
  DetectResult,
} from '../api/types';
import { useToast } from '../components/Toast';

interface RepositoriesViewProps {
  accounts: Account[];
  history: CloneEntry[];
  onSelectRepo: (repoPath: string) => void;
  onRefresh: () => Promise<void>;
  onScan: () => Promise<void>;
  onOpenRules?: () => void;
}

const ASSET_NAMES = new Set([
  'images',
  'img',
  'assets',
  'css',
  'styles',
  'js',
  'scripts',
  'fonts',
  'media',
  'icons',
  'static',
]);

export default function RepositoriesView({
  accounts = [],
  history = [],
  onSelectRepo,
  onRefresh,
  onScan,
  onOpenRules,
}: RepositoriesViewProps) {
  const { toast } = useToast();
  const [cloneURL, setCloneURL] = useState('');
  const [cloneDir, setCloneDir] = useState('');
  const [cloneAcct, setCloneAcct] = useState('');
  const [acctManuallyChosen, setAcctManuallyChosen] = useState(false);
  const [detectPreview, setDetectPreview] = useState<DetectResult | null>(null);
  const [initDir, setInitDir] = useState('');
  const [initAcct, setInitAcct] = useState(accounts[0]?.name || '');
  const [busy, setBusy] = useState(false);
  const detectTimerRef = useRef<number | null>(null);

  useEffect(() => {
    if (!initAcct && accounts.length > 0) {
      setInitAcct(accounts[0].name);
    }
  }, [accounts, initAcct]);

  useEffect(() => {
    return () => {
      if (detectTimerRef.current !== null) {
        window.clearTimeout(detectTimerRef.current);
      }
    };
  }, []);

  const runURLDetection = (rawUrl: string) => {
    const trimmed = rawUrl.trim();
    if (detectTimerRef.current !== null) {
      window.clearTimeout(detectTimerRef.current);
      detectTimerRef.current = null;
    }
    if (!trimmed) {
      setDetectPreview(null);
      if (!acctManuallyChosen) setCloneAcct('');
      return;
    }
    detectTimerRef.current = window.setTimeout(async () => {
      try {
        const res = await detectAccount(trimmed);
        setDetectPreview(res);
        if (!acctManuallyChosen) setCloneAcct(res.account.name);
      } catch {
        setDetectPreview(null);
      }
    }, 220);
  };

  const handleURLChange = (url: string) => {
    setCloneURL(url);
    runURLDetection(url);
  };

  const handleClone = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!cloneURL.trim()) return;
    setBusy(true);
    try {
      const msg = await cloneRepository(cloneURL.trim(), cloneDir.trim(), cloneAcct);
      toast(msg || 'Repository cloned cleanly', 'success');
      await onRefresh();
      await onScan();
      const clonedMatch = /Cloned into (.+?) \(/i.exec(msg || '');
      const target = clonedMatch?.[1]?.trim() || cloneDir.trim() || '';
      if (target) onSelectRepo(target);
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

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">Clone &amp; New Project</h1>
          <p className="text-xs text-app-muted mt-0.5">
            Automatically picks the right account for any URL and warns you before running <code className="font-mono">git init</code> inside a subfolder.
          </p>
        </div>
        {onOpenRules && (
          <button onClick={onOpenRules} className="btn-secondary shrink-0">
            Auto-Switch Rules →
          </button>
        )}
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        <form onSubmit={handleClone} className="surface p-5 space-y-3.5">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-xs font-semibold text-app-text">
              <DownloadCloud className="w-4 h-4 text-app-accent-soft" />
              Clone a Repository
            </div>
            <span className="text-[10px] font-mono text-app-dim">gitm clone</span>
          </div>
          <div>
            <label className="field-label">Repository URL</label>
            <input
              required
              value={cloneURL}
              onChange={(e) => handleURLChange(e.target.value)}
              placeholder="https://github.com/org/repo.git"
              className="input font-mono"
            />
          </div>
          {detectPreview && (
            <div className="text-xs text-emerald-500 flex items-center gap-1.5">
              <CheckCircle2 className="w-3.5 h-3.5" />
              Auto-matched {detectPreview.account.name} ({(detectPreview.confidence * 100).toFixed(0)}%)
            </div>
          )}
          <div>
            <label className="field-label">Destination Folder</label>
            <div className="flex gap-2">
              <input
                value={cloneDir}
                onChange={(e) => setCloneDir(e.target.value)}
                placeholder="Optional folder path"
                className="input font-mono flex-1"
              />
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
            <label className="field-label">Account to Use</label>
            <select
              value={cloneAcct}
              onChange={(e) => {
                const v = e.target.value;
                setCloneAcct(v);
                setAcctManuallyChosen(v !== '');
              }}
              className="select"
            >
              <option value="">Auto-detect from URL</option>
              {accounts.map((a) => (
                <option key={a.id} value={a.name}>
                  {a.name} ({a.email})
                </option>
              ))}
            </select>
          </div>
          <button type="submit" disabled={busy} className="btn-primary w-full">
            Clone Repository
          </button>
        </form>

        <div className="surface p-5 space-y-3.5 flex flex-col justify-between">
          <div className="space-y-3.5">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-xs font-semibold text-app-text">
                <FolderPlus className="w-4 h-4 text-sky-500" />
                Start a New Git Repo
              </div>
              <span className="text-[10px] font-mono text-app-dim">gitm init</span>
            </div>
            <div>
              <label className="field-label">Main Project Folder</label>
              <div className="flex gap-2">
                <input
                  value={initDir}
                  onChange={(e) => setInitDir(e.target.value)}
                  placeholder="C:\Users\...\Desktop\Project"
                  className="input font-mono flex-1"
                />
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
              <div className="banner-warn flex-col gap-2">
                <div className="flex items-start gap-2">
                  <AlertTriangle className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
                  <span>
                    <code className="font-mono">{initBase}/</code> looks like a subfolder inside a project. Do you want to use the main folder{' '}
                    <code className="font-mono">{parentSuggestion}</code> instead?
                  </span>
                </div>
                <button type="button" onClick={() => setInitDir(parentSuggestion)} className="btn-secondary py-1">
                  Use Parent Folder
                </button>
              </div>
            )}
            <div>
              <label className="field-label">Account for This Project</label>
              <select
                value={initAcct || accounts[0]?.name || ''}
                onChange={(e) => setInitAcct(e.target.value)}
                className="select"
              >
                {accounts.length === 0 ? (
                  <option value="">Import or add an account first</option>
                ) : (
                  accounts.map((a) => (
                    <option key={a.id} value={a.name}>
                      {a.name} — {a.email}
                    </option>
                  ))
                )}
              </select>
            </div>
          </div>
          <button type="button" disabled={busy || !initDir.trim()} onClick={handleInit} className="btn-primary w-full">
            Create Repo &amp; Set Account
          </button>
        </div>
      </div>

      {history.length > 0 && (
        <div className="surface divide-y divide-app-border">
          <div className="px-4 py-2.5 text-[11px] font-semibold uppercase tracking-wider text-app-dim">
            Recent Clones (click to reuse URL or open folder)
          </div>
          {history.slice(0, 5).map((h) => (
            <button
              key={h.id}
              type="button"
              onClick={() => {
                if (h.localPath) {
                  onSelectRepo(h.localPath);
                } else {
                  setAcctManuallyChosen(false);
                  handleURLChange(h.url);
                }
              }}
              className="w-full text-left px-4 py-2.5 flex items-center justify-between gap-2 text-xs hover:bg-app-hover/50 transition-colors cursor-pointer"
            >
              <div className="min-w-0">
                <div className="font-mono text-app-text truncate">{h.url}</div>
                {h.localPath && <div className="text-[10px] font-mono text-app-dim truncate">{h.localPath}</div>}
              </div>
              <span className="pill-muted shrink-0">{h.accountName || 'Auto'}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
