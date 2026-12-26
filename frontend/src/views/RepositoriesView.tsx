import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  Code2,
  DownloadCloud,
  FolderOpen,
  FolderPlus,
  Loader2,
  RotateCcw,
  Terminal,
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  cloneRepository,
  detectAccount,
  initRepository,
  openInEditor,
  openInFileExplorer,
  openInTerminal,
  selectDirectory,
} from '../api';
import type { Account, CloneEntry, DetectResult } from '../api/types';
import { useToast } from '../components/Toast';

interface CloneAndNewContentProps {
  accounts: Account[];
  history: CloneEntry[];
  onSelectRepo: (repoPath: string) => void;
  onRefresh: () => Promise<void>;
  onScan: () => Promise<void>;
  onOpenAccounts: () => void;
  onClose?: () => void;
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

function extractRepoSlug(url: string): string {
  const cleaned = url.trim().replace(/\.git$/i, '').replace(/\/+$/, '');
  if (!cleaned) return '';
  const seg = cleaned.split(/[/:]/).filter(Boolean).pop() || '';
  return seg;
}

export function CloneAndNewContent({
  accounts = [],
  history = [],
  onSelectRepo,
  onRefresh,
  onScan,
  onOpenAccounts,
  onClose,
}: CloneAndNewContentProps) {
  const { toast } = useToast();
  const [cloneURL, setCloneURL] = useState('');
  const [cloneDir, setCloneDir] = useState('');
  const [cloneAcct, setCloneAcct] = useState('');
  const [acctManuallyChosen, setAcctManuallyChosen] = useState(false);
  const [detectPreview, setDetectPreview] = useState<DetectResult | null>(null);
  const [initDir, setInitDir] = useState('');
  const [initAcct, setInitAcct] = useState(accounts[0]?.name || '');
  const [busyMode, setBusyMode] = useState<'clone' | 'init' | null>(null);
  const [completedRepoPath, setCompletedRepoPath] = useState('');
  const [completedLabel, setCompletedLabel] = useState('');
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
        if (!acctManuallyChosen) {
          setCloneAcct(res.isFallbackOnly && res.remoteOwner ? '__external__' : res.account.name);
        }
      } catch {
        setDetectPreview(null);
      }
    }, 220);
  };

  const handleURLChange = (url: string) => {
    setCloneURL(url);
    setCompletedRepoPath('');
    runURLDetection(url);
  };

  const resolvedCloneTargetPreview = useMemo(() => {
    const slug = extractRepoSlug(cloneURL);
    if (!slug && !cloneDir.trim()) return '~/Projects/<repo-name>';
    if (cloneDir.trim()) {
      const cleanDir = cloneDir.trim().replace(/[\\/]+$/, '');
      if (!slug) return cleanDir;
      const base = cleanDir.split(/[\\/]/).filter(Boolean).pop()?.toLowerCase() || '';
      const sep = cleanDir.includes('\\') ? '\\' : '/';
      return base === slug.toLowerCase() ? cleanDir : `${cleanDir}${sep}${slug}`;
    }
    return `~/Projects/${slug || '<repo>'}`;
  }, [cloneURL, cloneDir]);

  const handleClone = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!cloneURL.trim()) return;
    setBusyMode('clone');
    try {
      const msg = await cloneRepository(cloneURL.trim(), cloneDir.trim(), cloneAcct);
      toast(msg || 'Repository cloned cleanly', 'success');
      await Promise.all([onRefresh(), onScan()]);
      const clonedMatch = /Cloned into (.+?) \(/i.exec(msg || '');
      const target = clonedMatch?.[1]?.trim() || cloneDir.trim() || '';
      if (target) {
        setCompletedRepoPath(target);
        setCompletedLabel(`Cloned into ${target}`);
      }
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyMode(null);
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
    if (accounts.length === 0) {
      toast('Add or import an account first', 'warning');
      onOpenAccounts();
      return;
    }
    setBusyMode('init');
    try {
      const status = await initRepository(initDir.trim(), initAcct || accounts[0]?.name || '');
      toast(`Initialized repo & bound ${status.account || status.email}`, 'success');
      await Promise.all([onRefresh(), onScan()]);
      setCompletedRepoPath(initDir.trim());
      setCompletedLabel(`Initialized ${initDir.trim()}`);
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyMode(null);
    }
  };

  const isExternalAutoDefault =
    Boolean(detectPreview?.isFallbackOnly) && Boolean(detectPreview?.remoteOwner);
  const isOverridingAutoMatch =
    Boolean(detectPreview) &&
    !isExternalAutoDefault &&
    Boolean(cloneAcct) &&
    cloneAcct !== '__external__' &&
    detectPreview!.account.name.toLowerCase() !== cloneAcct.toLowerCase();

  return (
    <div className="space-y-4">
      {completedRepoPath && (
        <div className="rounded-lg border border-app-ok/40 bg-app-ok/5 p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="text-xs font-semibold text-app-ok flex items-center gap-1.5">
              <CheckCircle2 className="w-4 h-4 shrink-0" />
              <span>Ready to Code</span>
            </div>
            <div className="text-xs font-mono text-app-text truncate mt-0.5">{completedLabel}</div>
          </div>
          <div className="flex flex-wrap items-center gap-1.5 shrink-0">
            <button
              type="button"
              onClick={() => openInEditor(completedRepoPath).catch((err) => toast(String(err), 'error'))}
              className="btn-primary py-1"
            >
              <Code2 className="w-3.5 h-3.5" />
              VS Code
            </button>
            <button
              type="button"
              onClick={() => openInTerminal(completedRepoPath).catch((err) => toast(String(err), 'error'))}
              className="btn-secondary py-1"
            >
              <Terminal className="w-3.5 h-3.5" />
              Terminal
            </button>
            <button
              type="button"
              onClick={() => openInFileExplorer(completedRepoPath).catch((err) => toast(String(err), 'error'))}
              className="btn-secondary py-1"
            >
              <FolderOpen className="w-3.5 h-3.5" />
              Folder
            </button>
            <button
              type="button"
              onClick={() => {
                onSelectRepo(completedRepoPath);
                onClose?.();
              }}
              className="btn-ghost py-1 text-app-accent-soft"
            >
              Project Details <ArrowRight className="w-3 h-3" />
            </button>
          </div>
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        <form onSubmit={handleClone} className="surface p-4 space-y-3">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2 text-xs font-semibold text-app-text">
              <DownloadCloud className="w-4 h-4 text-app-accent-soft" />
              Clone a Repository
            </div>
            <span className="text-[11px] font-mono text-app-dim">gitm clone</span>
          </div>

          <div>
            <label htmlFor="clone-url-input" className="field-label">Repository URL</label>
            <input
              id="clone-url-input"
              required
              value={cloneURL}
              onChange={(e) => handleURLChange(e.target.value)}
              placeholder="https://github.com/org/repo.git or git@..."
              className="input font-mono"
            />
          </div>

          {detectPreview && (
            <div
              className={`text-xs flex items-center gap-1.5 ${
                cloneAcct === '__external__'
                  ? 'text-app-muted'
                  : isOverridingAutoMatch || isExternalAutoDefault
                    ? 'text-app-warn'
                    : 'text-app-ok'
              }`}
            >
              <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
              <span>
                {cloneAcct === '__external__'
                  ? isExternalAutoDefault
                    ? `External owner '@${detectPreview.remoteOwner}' doesn't match your accounts — cloning Unassigned (no account lock).`
                    : 'Cloning as External / Unassigned (no account will be locked).'
                  : isExternalAutoDefault
                    ? `Manual binding '${cloneAcct}' on external repo (@${detectPreview.remoteOwner}).`
                    : isOverridingAutoMatch
                      ? `Manual override: ${cloneAcct} (URL matched ${detectPreview.account.name})`
                      : `Auto-matched ${detectPreview.account.name} (${(detectPreview.confidence * 100).toFixed(0)}%)`}
              </span>
            </div>
          )}

          <div>
            <label htmlFor="clone-dir-input" className="field-label">Parent or Destination Folder</label>
            <div className="flex gap-2">
              <input
                id="clone-dir-input"
                value={cloneDir}
                onChange={(e) => setCloneDir(e.target.value)}
                placeholder="Default: ~/Projects"
                className="input font-mono flex-1"
              />
              <button
                type="button"
                aria-label="Browse destination folder"
                onClick={async () => {
                  const d = await selectDirectory('Choose Clone Destination');
                  if (d) setCloneDir(d);
                }}
                className="btn-secondary px-2.5 shrink-0"
              >
                <FolderOpen className="w-3.5 h-3.5" />
                Browse
              </button>
            </div>
            <div className="text-[11px] font-mono text-app-dim mt-1 truncate">
              Target: {resolvedCloneTargetPreview}
            </div>
          </div>

          <div>
            <label htmlFor="clone-acct-select" className="field-label">Account to Use</label>
            <select
              id="clone-acct-select"
              value={cloneAcct}
              onChange={(e) => {
                const v = e.target.value;
                setCloneAcct(v);
                setAcctManuallyChosen(v !== '');
              }}
              className="select"
            >
              <option value="">Auto-detect from URL</option>
              <option value="__external__">External / Unassigned (no account lock)</option>
              {accounts.map((a) => (
                <option key={a.id} value={a.name}>
                  {a.name} ({a.email}) [{a.provider}]
                </option>
              ))}
            </select>
          </div>

          <button type="submit" disabled={busyMode !== null || !cloneURL.trim()} className="btn-primary w-full">
            {busyMode === 'clone' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            {busyMode === 'clone' ? 'Cloning...' : 'Clone Repository'}
          </button>
        </form>

        <div className="surface p-4 space-y-3 flex flex-col justify-between">
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-xs font-semibold text-app-text">
                <FolderPlus className="w-4 h-4 text-app-accent-soft" />
                Start a New Git Repo
              </div>
              <span className="text-[11px] font-mono text-app-dim">gitm init</span>
            </div>

            <div>
              <label htmlFor="init-dir-input" className="field-label">Main Project Folder</label>
              <div className="flex gap-2">
                <input
                  id="init-dir-input"
                  value={initDir}
                  onChange={(e) => setInitDir(e.target.value)}
                  placeholder="C:\Users\...\Desktop\Project"
                  className="input font-mono flex-1"
                />
                <button
                  type="button"
                  aria-label="Browse new project folder"
                  onClick={async () => {
                    const d = await selectDirectory('Select Project Root Folder');
                    if (d) setInitDir(d);
                  }}
                  className="btn-secondary px-2.5 shrink-0"
                >
                  <FolderOpen className="w-3.5 h-3.5" />
                  Browse
                </button>
              </div>
            </div>

            {isAssetDir && parentSuggestion && (
              <div className="banner-warn flex-col gap-2">
                <div className="flex items-start gap-2">
                  <AlertTriangle className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
                  <span>
                    <code className="font-mono">{initBase}/</code> looks like an asset subfolder. Use parent folder{' '}
                    <code className="font-mono">{parentSuggestion}</code> instead?
                  </span>
                </div>
                <button type="button" onClick={() => setInitDir(parentSuggestion)} className="btn-secondary py-1">
                  Use Parent Folder
                </button>
              </div>
            )}

            <div>
              <label htmlFor="init-acct-select" className="field-label">Account for This Project</label>
              {accounts.length === 0 ? (
                <div className="p-2.5 rounded-md bg-app-input border border-dashed border-app-border-strong flex items-center justify-between gap-2 text-xs">
                  <span className="text-app-muted">No saved account yet.</span>
                  <button
                    type="button"
                    onClick={() => {
                      onClose?.();
                      onOpenAccounts();
                    }}
                    className="text-app-accent-soft hover:underline font-medium shrink-0"
                  >
                    Add Account →
                  </button>
                </div>
              ) : (
                <select
                  id="init-acct-select"
                  value={initAcct || accounts[0]?.name || ''}
                  onChange={(e) => setInitAcct(e.target.value)}
                  className="select"
                >
                  {accounts.map((a) => (
                    <option key={a.id} value={a.name}>
                      {a.name} — {a.email} [{a.provider}]
                    </option>
                  ))}
                </select>
              )}
            </div>
          </div>

          <button
            type="button"
            disabled={busyMode !== null || !initDir.trim() || accounts.length === 0}
            onClick={handleInit}
            className="btn-primary w-full"
          >
            {busyMode === 'init' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            {busyMode === 'init' ? 'Creating...' : 'Create Repo & Set Account'}
          </button>
        </div>
      </div>

      {history.length > 0 && (
        <div className="surface divide-y divide-app-border">
          <div className="px-4 py-2 text-[11px] font-semibold uppercase tracking-wider text-app-dim">
            Recent Clones
          </div>
          {history.slice(0, 5).map((h) => (
            <div
              key={h.id}
              className="px-4 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2 text-xs"
            >
              <div className="min-w-0">
                <div className="font-mono text-app-text truncate">{h.url}</div>
                {h.localPath && <div className="text-[11px] font-mono text-app-dim truncate">{h.localPath}</div>}
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                <span className="pill-muted">{h.accountName || 'Auto'}</span>
                <button
                  type="button"
                  onClick={() => {
                    setAcctManuallyChosen(false);
                    handleURLChange(h.url);
                  }}
                  className="btn-ghost py-1 text-[11px]"
                  title="Fill this repository URL into the clone box"
                >
                  <RotateCcw className="w-3 h-3" />
                  Reuse URL
                </button>
                {h.localPath && (
                  <button
                    type="button"
                    onClick={() => {
                      onSelectRepo(h.localPath!);
                      onClose?.();
                    }}
                    className="btn-secondary py-1 text-[11px]"
                  >
                    Inspect
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

interface CloneModalProps extends Omit<CloneAndNewContentProps, 'onClose'> {
  open: boolean;
  onClose: () => void;
}

export function CloneAndNewModal({ open, onClose, ...rest }: CloneModalProps) {
  return (
    <Modal open={open} onClose={onClose} title="Clone or Create Repository" width="max-w-3xl">
      <CloneAndNewContent {...rest} onClose={onClose} />
    </Modal>
  );
}

export default function RepositoriesView(props: {
  accounts: Account[];
  history: CloneEntry[];
  onSelectRepo: (repoPath: string) => void;
  onRefresh: () => Promise<void>;
  onScan: () => Promise<void>;
  onOpenAccounts?: () => void;
  onOpenRules?: () => void;
}) {
  return (
    <div className="px-6 py-5 max-w-5xl mx-auto">
      <CloneAndNewContent
        accounts={props.accounts}
        history={props.history}
        onSelectRepo={props.onSelectRepo}
        onRefresh={props.onRefresh}
        onScan={props.onScan}
        onOpenAccounts={props.onOpenAccounts || props.onOpenRules || (() => {})}
      />
    </div>
  );
}
