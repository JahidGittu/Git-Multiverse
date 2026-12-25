import { useEffect, useRef, useState } from 'react';
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  DownloadCloud,
  FileText,
  FolderOpen,
  FolderPlus,
  Loader2,
  Lock,
  LogOut,
  Monitor,
  Moon,
  Plus,
  RefreshCw,
  Shield,
  Sun,
  Terminal,
  Trash2,
} from 'lucide-react';
import ConfirmModal from '../components/ConfirmModal';
import StatusPill from '../components/StatusPill';
import GuardHealthView from './GuardHealthView';
import {
  applySelfUpdate,
  checkForUpdates,
  clearSessionLockPasscode,
  exportSupportBundle,
  getDashboardStats,
  getInstallProgress,
  getScanRoots,
  getSessionLockEnabled,
  getSystemInfo,
  launchUninstallerAndQuit,
  openExternalURL,
  runInstallation,
  selectDirectory,
  setScanRoots,
  setSessionLockPasscode,
} from '../api';
import type { InstallProgress, SupportBundleResult, SystemInfo, UpdateCheckResult } from '../api/types';
import { useToast } from '../components/Toast';

interface SystemViewProps {
  theme: 'dark' | 'light' | 'system';
  onThemeChange: (t: 'dark' | 'light' | 'system') => void;
  density?: 'comfortable' | 'compact';
  onDensityChange?: (d: 'comfortable' | 'compact') => void;
  codeFontSize?: number;
  onCodeFontSizeChange?: (n: number) => void;
  onLockNow?: () => void;
  zoomLevel: number;
  onZoomIn: () => void;
  onZoomOut: () => void;
  onZoomReset: () => void;
  subTab?: string;
  onSubTabChange?: (tab: 'general' | 'appearance' | 'security' | 'cli' | 'health' | 'backup' | 'privacy' | 'help') => void;
  focusRootsSection?: boolean;
  onClearFocusRoots?: () => void;
  onRefresh: () => Promise<void>;
  activeRepoPath?: string;
  onScanRepos?: () => Promise<void>;
  cliAvailable?: boolean | null;
}

const SHELL_SNIPPETS = [
  { name: 'PowerShell ($PROFILE)', code: '(& gitm prompt --install powershell | Out-String) | Invoke-Expression' },
  { name: 'Bash (~/.bashrc)', code: 'eval "$(gitm prompt --install bash)"' },
  { name: 'Zsh (~/.zshrc)', code: 'eval "$(gitm prompt --install zsh)"' },
];

const CLI_REFERENCE = [
  { group: 'Daily Workflow', cmd: 'gitm init', desc: 'Initialize repo in any folder with chosen Git account' },
  { group: 'Daily Workflow', cmd: 'gitm use work-profile', desc: 'Switch active email, token & SSH key for this repo' },
  { group: 'Daily Workflow', cmd: 'gitm commit -am "message"', desc: 'Pre-checked commit (blocks placeholder email & .env secrets)' },
  { group: 'Daily Workflow', cmd: 'gitm push', desc: 'Pre-checked push with 403 auto-diagnosis & live auth picker' },
  { group: 'Daily Workflow', cmd: 'gitm sync', desc: 'Safely stash edits + pull --rebase + restore changes' },
  { group: 'Daily Workflow', cmd: 'gitm undo', desc: 'Ctrl+Z recovery: soft undo, amend, or restore reflog checkpoints' },
  { group: 'Fix & Workbench', cmd: 'gitm rescue', desc: 'Diagnose 403 push blocks, wrong emails & subfolder .git' },
  { group: 'Fix & Workbench', cmd: 'gitm gui', desc: 'Launch GitMultiverse Desktop Cockpit on current repository' },
  { group: 'Setup & Vault', cmd: 'gitm doctor', desc: 'Run environment & credential health checks' },
  { group: 'Setup & Vault', cmd: 'gitm backup && gitm restore', desc: 'Export or import an encrypted .gmv2 vault archive' },
];

export default function SystemView({
  theme,
  onThemeChange,
  density = 'comfortable',
  onDensityChange,
  codeFontSize = 13,
  onCodeFontSizeChange,
  onLockNow,
  zoomLevel,
  onZoomIn,
  onZoomOut,
  onZoomReset,
  subTab: controlledSub,
  onSubTabChange: _onSubTabChange,
  focusRootsSection = false,
  onClearFocusRoots,
  onRefresh,
  activeRepoPath = '',
  onScanRepos,
  cliAvailable,
}: SystemViewProps) {
  const { toast } = useToast();
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [cliInPath, setCliInPath] = useState<boolean | null>(cliAvailable ?? null);
  const [installProg, setInstallProg] = useState<InstallProgress | null>(null);
  const [installing, setInstalling] = useState(false);
  const [scanRootsList, setScanRootsList] = useState<string[]>([]);
  const [rootsLoaded, setRootsLoaded] = useState(false);
  const [newScanRoot, setNewScanRoot] = useState('');
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updatingSelf, setUpdatingSelf] = useState(false);
  const [bundle, setBundle] = useState<SupportBundleResult | null>(null);
  const [exportingBundle, setExportingBundle] = useState(false);
  const [cliRefOpen, setCliRefOpen] = useState(false);
  const [confirmUninstallOpen, setConfirmUninstallOpen] = useState(false);
  const [lockEnabled, setLockEnabled] = useState(false);
  const [newLockPass, setNewLockPass] = useState('');
  const [clearLockPass, setClearLockPass] = useState('');
  const [lockBusy, setLockBusy] = useState(false);
  const pollTimerRef = useRef<number | null>(null);
  const rootsRef = useRef<HTMLDivElement>(null);
  const cliRef = useRef<HTMLDivElement>(null);
  const healthRef = useRef<HTMLDivElement>(null);

  const loadInfo = async () => {
    try {
      const [info, roots, stats, locked] = await Promise.all([
        getSystemInfo().catch(() => null),
        getScanRoots().catch(() => []),
        getDashboardStats().catch(() => null),
        getSessionLockEnabled().catch(() => false),
      ]);
      setSysInfo(info);
      setScanRootsList(Array.isArray(roots) ? roots : []);
      if (stats) setCliInPath(Boolean(stats.cliAvailable));
      setLockEnabled(Boolean(locked));
    } finally {
      setRootsLoaded(true);
    }
  };

  useEffect(() => {
    if (cliAvailable !== undefined && cliAvailable !== null) {
      setCliInPath(cliAvailable);
    }
  }, [cliAvailable]);

  useEffect(() => {
    loadInfo();
    return () => {
      if (pollTimerRef.current !== null) {
        window.clearInterval(pollTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (focusRootsSection) {
      rootsRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      onClearFocusRoots?.();
    } else if (controlledSub === 'cli') {
      cliRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    } else if (controlledSub === 'health' || controlledSub === 'backup') {
      healthRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  }, [focusRootsSection, controlledSub, onClearFocusRoots]);

  const handleInstallCLI = async () => {
    if (installing) return;
    setInstalling(true);
    try {
      await runInstallation('');
      if (pollTimerRef.current !== null) {
        window.clearInterval(pollTimerRef.current);
      }
      pollTimerRef.current = window.setInterval(async () => {
        try {
          const p = await getInstallProgress();
          if (p) {
            setInstallProg(p);
            if (p.done || p.error) {
              if (pollTimerRef.current !== null) {
                window.clearInterval(pollTimerRef.current);
                pollTimerRef.current = null;
              }
              setInstalling(false);
              if (p.error) toast(p.error, 'error');
              else toast('CLI installed to PATH cleanly', 'success');
              await onRefresh();
              await loadInfo();
            }
          }
        } catch (err) {
          if (pollTimerRef.current !== null) {
            window.clearInterval(pollTimerRef.current);
            pollTimerRef.current = null;
          }
          setInstalling(false);
          toast(String(err), 'error');
        }
      }, 300);
    } catch (err) {
      setInstalling(false);
      toast(String(err), 'error');
    }
  };

  const addRootImmediate = async (rawRoot: string) => {
    const trimmed = rawRoot.trim();
    if (!trimmed) return;
    const next = Array.from(new Set([...scanRootsList, trimmed]));
    await setScanRoots(next);
    setScanRootsList(next);
    setNewScanRoot('');
    await onScanRepos?.();
    toast(`Added watched folder ${trimmed}`, 'success');
  };

  const copyCmd = async (cmd: string, label = 'command') => {
    try {
      await navigator.clipboard.writeText(cmd);
      toast(`Copied ${label}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">Settings &amp; Health</h1>
          <p className="text-xs text-app-muted mt-0.5">
            Theme, zoom, watched folders, CLI setup, diagnostics, encrypted backup, and uninstall.
          </p>
        </div>
        <button type="button" onClick={loadInfo} className="btn-secondary shrink-0">
          <RefreshCw className="w-3.5 h-3.5" /> Refresh Info
        </button>
      </div>

      {/* Appearance (Design Spec ...518.svg: Dark / Light / System + Density + Code Font) */}
      <div className="space-y-4">
        <div className="surface p-5 space-y-5">
          <div>
            <div className="text-sm font-bold text-app-text">Appearance</div>
            <p className="text-xs text-app-muted mt-0.5">Personalize the workspace without changing its information hierarchy.</p>
          </div>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            {(
              [
                ['light', 'Light (Signature Hybrid)', 'Dark navy sidebar + clean canvas', Sun],
                ['dark', 'Dark (Midnight Indigo)', 'Full midnight developer workspace', Moon],
                ['system', 'System', 'Follow OS preference', Monitor],
              ] as const
            ).map(([mode, title, sub, Icon]) => {
              const active = theme === mode;
              return (
                <button
                  key={mode}
                  type="button"
                  onClick={() => onThemeChange(mode)}
                  className={`p-3.5 rounded-[10px] border text-left transition-colors ${
                    active
                      ? 'bg-app-selected/50 border-app-accent ring-1 ring-app-accent'
                      : 'bg-app-input border-app-border hover:border-app-border-strong'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="flex items-center gap-2 text-xs font-semibold text-app-text">
                      <Icon className="w-4 h-4 text-app-accent" />
                      {title}
                    </span>
                    {active && <span className="pill-accent">Selected</span>}
                  </div>
                  <div className="text-[11px] text-app-muted mt-1">{sub}</div>
                </button>
              );
            })}
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-4 pt-2 border-t border-app-border">
            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-app-text">Interface Density</div>
              <div className="grid grid-cols-2 gap-1 p-1 rounded-[8px] bg-app-input border border-app-border text-xs">
                {(['comfortable', 'compact'] as const).map((d) => (
                  <button
                    key={d}
                    type="button"
                    onClick={() => onDensityChange?.(d)}
                    className={`py-1 px-2 rounded font-medium capitalize transition-colors ${
                      density === d ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted hover:text-app-text'
                    }`}
                  >
                    {d}
                  </button>
                ))}
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-app-text">Code Font Size</div>
              <div className="flex items-center gap-2">
                {[12, 13, 14, 15].map((sz) => (
                  <button
                    key={sz}
                    type="button"
                    onClick={() => onCodeFontSizeChange?.(sz)}
                    className={`px-2.5 py-1.5 rounded-[7px] border font-mono text-xs transition-colors ${
                      codeFontSize === sz
                        ? 'bg-app-selected border-app-accent text-app-selected-text font-semibold'
                        : 'bg-app-input border-app-border text-app-muted hover:text-app-text'
                    }`}
                  >
                    {sz}px
                  </button>
                ))}
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="text-xs font-semibold text-app-text">Window &amp; UI Zoom</div>
              <div className="flex items-center gap-2">
                <button type="button" onClick={onZoomOut} className="btn-secondary py-1 min-h-[30px]">-</button>
                <span className="px-2.5 py-1 rounded bg-app-input border border-app-border font-mono text-xs text-app-text">
                  {Math.round(zoomLevel * 100)}%
                </span>
                <button type="button" onClick={onZoomIn} className="btn-secondary py-1 min-h-[30px]">+</button>
                <button type="button" onClick={onZoomReset} className="btn-ghost py-1 min-h-[30px]">Reset</button>
              </div>
            </div>
          </div>
        </div>

        {/* Session App Lock & Privacy (Design Specs ...519.svg, ...521.svg, ...523.svg) */}
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="surface p-5 space-y-3 text-xs">
            <div className="flex items-center justify-between gap-2">
              <div className="font-bold text-app-text flex items-center gap-2">
                <Lock className="w-4 h-4 text-app-accent" />
                Session App Lock
              </div>
              <StatusPill tone={lockEnabled ? 'ok' : 'muted'} withIcon={false} label={lockEnabled ? 'Passcode Active' : 'Off'} />
            </div>
            <p className="text-app-muted">
              Protects this desktop UI session only with a salted SHA-256 passcode. OS filesystem &amp; device security remain OS responsibilities.
            </p>
            {!lockEnabled ? (
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (newLockPass.trim().length < 4 || lockBusy) return;
                  setLockBusy(true);
                  try {
                    await setSessionLockPasscode(newLockPass);
                    setNewLockPass('');
                    setLockEnabled(true);
                    toast('Session lock enabled', 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setLockBusy(false);
                  }
                }}
                className="flex gap-2"
              >
                <input
                  id="session-lock-new-pass"
                  name="newSessionPasscode"
                  autoComplete="new-password"
                  type="password"
                  value={newLockPass}
                  onChange={(e) => setNewLockPass(e.target.value)}
                  placeholder="Set passcode (4+ chars)..."
                  className="input flex-1"
                />
                <button
                  type="submit"
                  disabled={newLockPass.trim().length < 4 || lockBusy}
                  className="btn-primary shrink-0"
                >
                  Enable Lock
                </button>
              </form>
            ) : (
              <div className="space-y-2">
                <div className="flex gap-2 flex-wrap">
                  {onLockNow && (
                    <button type="button" onClick={onLockNow} className="btn-primary py-1">
                      <Lock className="w-3.5 h-3.5" /> Lock Screen Now
                    </button>
                  )}
                </div>
                <form
                  onSubmit={async (e) => {
                    e.preventDefault();
                    if (!clearLockPass || lockBusy) return;
                    setLockBusy(true);
                    try {
                      await clearSessionLockPasscode(clearLockPass);
                      setClearLockPass('');
                      setLockEnabled(false);
                      toast('Session lock disabled', 'info');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setLockBusy(false);
                    }
                  }}
                  className="flex gap-2 pt-1"
                >
                  <input
                    id="session-lock-clear-pass"
                    name="currentSessionPasscode"
                    autoComplete="current-password"
                    type="password"
                    value={clearLockPass}
                    onChange={(e) => setClearLockPass(e.target.value)}
                    placeholder="Current passcode to remove..."
                    className="input flex-1"
                  />
                  <button
                    type="submit"
                    disabled={!clearLockPass || lockBusy}
                    className="btn-secondary shrink-0"
                  >
                    Remove Lock
                  </button>
                </form>
              </div>
            )}
          </div>

          <div className="surface p-5 space-y-2.5 text-xs">
            <div className="font-bold text-app-text flex items-center gap-2">
              <Shield className="w-4 h-4 text-app-ok" />
              Privacy &amp; Installed Build
            </div>
            <p className="text-app-muted">
              Local-first by default: credentials, identity rules, and <code className="font-mono">.env.gitm</code> vaults remain strictly on this machine unless explicitly pushed or synced.
            </p>
            <div className="grid grid-cols-2 gap-2 pt-1 text-[11px]">
              <div className="p-2 rounded bg-app-input border border-app-border">
                <div className="text-app-dim">Application Version</div>
                <div className="font-mono font-semibold text-app-text">{sysInfo?.appVersion || 'v3.0.0'}</div>
              </div>
              <div className="p-2 rounded bg-app-input border border-app-border">
                <div className="text-app-dim">License &amp; Source</div>
                <div className="font-mono font-semibold text-app-text">MIT · JahidGittu</div>
              </div>
            </div>
          </div>
        </div>

          {/* Canonical Watched Folders */}
          <div ref={rootsRef} className="surface p-5 space-y-3">
            <div className="flex items-center justify-between flex-wrap gap-2">
              <div>
                <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                  <FolderPlus className="w-4 h-4 text-app-accent-soft" />
                  Watched Folders
                </div>
                <p className="text-xs text-app-muted mt-0.5">
                  Workspace folders scanned for Git projects. Defaults to your developer folders (<code className="font-mono">Projects</code>, <code className="font-mono">Desktop</code>, <code className="font-mono">Documents</code>).
                </p>
              </div>
              <StatusPill
                tone="muted"
                withIcon={false}
                label={rootsLoaded ? `${scanRootsList.length} Active Root(s)` : 'Loading roots...'}
              />
            </div>

            <div className="flex gap-2">
              <input
                value={newScanRoot}
                onChange={(e) => setNewScanRoot(e.target.value)}
                placeholder="D:\Projects or ~/workspace"
                className="input font-mono flex-1"
              />
              <button
                type="button"
                aria-label="Browse watched folder"
                onClick={async () => {
                  const d = await selectDirectory('Add Watched Folder or Drive');
                  if (d) await addRootImmediate(d);
                }}
                className="btn-secondary px-2.5 shrink-0"
              >
                <FolderOpen className="w-3.5 h-3.5" />
                Browse &amp; Add
              </button>
              <button
                type="button"
                disabled={!newScanRoot.trim()}
                onClick={() => void addRootImmediate(newScanRoot)}
                className="btn-primary shrink-0"
              >
                <Plus className="w-3.5 h-3.5" /> Add
              </button>
            </div>

            <div className="divide-y divide-app-border border border-app-border rounded-md bg-app-input/40">
              {!rootsLoaded && scanRootsList.length === 0 ? (
                <div className="px-3 py-2.5 flex items-center gap-2 text-xs text-app-muted">
                  <Loader2 className="w-3.5 h-3.5 animate-spin text-app-accent-soft" />
                  <span>Loading watched folders...</span>
                </div>
              ) : scanRootsList.length === 0 ? (
                <div className="px-3 py-2.5 flex items-center justify-between text-xs text-app-muted">
                  <span className="font-mono">Developer Folders (~/Projects, ~/Desktop, ~/Documents)</span>
                  <span className="pill-muted">Default</span>
                </div>
              ) : (
                scanRootsList.map((r) => (
                  <div key={r} className="px-3 py-2 flex items-center justify-between gap-2 text-xs">
                    <span className="font-mono text-app-text truncate">{r}</span>
                    <button
                      type="button"
                      aria-label={`Remove watched folder ${r}`}
                      onClick={async () => {
                        const next = scanRootsList.filter((item) => item !== r);
                        await setScanRoots(next);
                        setScanRootsList(next);
                        await onScanRepos?.();
                      }}
                      className="btn-ghost p-1 text-app-err shrink-0"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                ))
              )}
            </div>
          </div>

          {/* Software Updates */}
          <div className="surface p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div className="space-y-1">
              <div className="flex items-center gap-2">
                <DownloadCloud className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">Software Updates</span>
                {updateInfo && (
                  <StatusPill
                    tone={updateInfo.updateAvailable ? 'info' : 'ok'}
                    label={updateInfo.updateAvailable ? `v${updateInfo.latestVersion} Available` : 'Up to Date'}
                  />
                )}
              </div>
              <p className="text-xs text-app-muted">
                Checks GitHub Releases with SHA-256 checksum verification. Current version:{' '}
                <code className="font-mono text-app-text">v{sysInfo?.appVersion || '3.0.0'}</code>
              </p>
              {updateInfo && !updateInfo.updateAvailable && (
                <div className="text-xs text-app-ok flex items-center gap-1.5">
                  <CheckCircle2 className="w-3.5 h-3.5" />
                  Running latest release (v{updateInfo.currentVersion})
                </div>
              )}
            </div>

            <div className="flex flex-wrap gap-2 shrink-0">
              <button
                type="button"
                disabled={checkingUpdate}
                onClick={async () => {
                  setCheckingUpdate(true);
                  try {
                    const res = await checkForUpdates();
                    setUpdateInfo(res);
                    toast(
                      res.updateAvailable
                        ? `Update available: v${res.latestVersion}`
                        : `Up to date (v${res.currentVersion})`,
                      res.updateAvailable ? 'info' : 'success'
                    );
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setCheckingUpdate(false);
                  }
                }}
                className="btn-secondary"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${checkingUpdate ? 'animate-spin' : ''}`} />
                {checkingUpdate ? 'Checking...' : 'Check for Updates'}
              </button>
              {updateInfo?.updateAvailable && (
                <button
                  type="button"
                  disabled={updatingSelf}
                  onClick={async () => {
                    setUpdatingSelf(true);
                    try {
                      const res = await applySelfUpdate();
                      toast(res.message, 'success');
                    } catch (err) {
                      toast(String(err), 'error');
                      if (updateInfo.releaseUrl) {
                        openExternalURL(updateInfo.releaseUrl).catch(() => {});
                      }
                    } finally {
                      setUpdatingSelf(false);
                    }
                  }}
                  className="btn-primary"
                >
                  {updatingSelf && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                  {updatingSelf ? 'Installing...' : `Install v${updateInfo.latestVersion}`}
                </button>
              )}
            </div>
          </div>
        {/* CLI & PROMPT SECTION */}
        <div ref={cliRef} className="space-y-4">
          <div className="surface p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div className="space-y-1 min-w-0">
              <div className="flex items-center gap-2 flex-wrap">
                <Terminal className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">
                  <code className="font-mono">gitm</code> Terminal Command
                </span>
                <StatusPill
                  tone={cliInPath === null ? 'muted' : cliInPath ? 'ok' : 'warn'}
                  label={cliInPath === null ? 'Checking PATH...' : cliInPath ? 'Installed in PATH' : 'Not in PATH Yet'}
                />
                {sysInfo && <span className="pill-muted">{sysInfo.os}/{sysInfo.arch}</span>}
              </div>
              <p className="text-xs text-app-muted leading-relaxed">
                Copies <code className="font-mono">gitm</code> into your app bin directory and updates user PATH so terminal commands work everywhere.
              </p>
              {installProg && (
                <div className="text-xs font-mono text-app-accent-soft">
                  {installProg.message} ({installProg.percent}%)
                </div>
              )}
            </div>
            <button type="button" onClick={handleInstallCLI} disabled={installing || cliInPath === null} className="btn-primary shrink-0">
              {installing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              {installing ? 'Installing...' : cliInPath === null ? 'Checking...' : cliInPath ? 'Repair CLI & Shortcuts' : 'Install CLI to PATH'}
            </button>
          </div>

          {/* Shell Prompt Snippets with Preview */}
          <div className="surface overflow-hidden divide-y divide-app-border">
            <div className="px-4 py-3 flex flex-wrap items-center justify-between gap-2">
              <div>
                <div className="text-xs font-semibold text-app-text">Terminal Prompt Badge (Optional)</div>
                <div className="text-xs text-app-muted">
                  Shows <code className="font-mono text-app-ok">[work-profile]</code> inside your shell prompt (requires CLI). Add one line to your shell profile:
                </div>
              </div>
            </div>
            {SHELL_SNIPPETS.map((s) => (
              <div key={s.name} className="px-4 py-2.5 flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-app-text">{s.name}</div>
                  <code className="text-xs font-mono text-app-muted truncate block">{s.code}</code>
                </div>
                <button type="button" onClick={() => copyCmd(s.code, s.name)} className="btn-ghost shrink-0">
                  <Copy className="w-3.5 h-3.5" /> Copy
                </button>
              </div>
            ))}
          </div>

          {/* Collapsible CLI Reference */}
          <div className="surface overflow-hidden">
            <button
              type="button"
              onClick={() => setCliRefOpen((v) => !v)}
              className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-app-hover/40"
            >
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                {cliRefOpen ? <ChevronDown className="w-4 h-4 text-app-muted" /> : <ChevronRight className="w-4 h-4 text-app-muted" />}
                <code className="font-mono">gitm</code> Command Cheatsheet ({CLI_REFERENCE.length} commands)
              </span>
              <span className="text-xs text-app-dim">Terminal quick reference</span>
            </button>

            {cliRefOpen && (
              <div className="divide-y divide-app-border border-t border-app-border">
                {CLI_REFERENCE.map((item) => (
                  <div key={item.cmd} className="px-4 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="pill-muted">{item.group}</span>
                        <code className="text-xs font-mono font-medium text-app-text">{item.cmd}</code>
                      </div>
                      <div className="text-xs text-app-muted mt-0.5">{item.desc}</div>
                    </div>
                    <button type="button" onClick={() => copyCmd(item.cmd)} className="btn-ghost py-1 shrink-0">
                      <Copy className="w-3.5 h-3.5" /> Copy
                    </button>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>

        {/* HEALTH, PRE-COMMIT BLOCKER, BACKUP & DANGER */}
        <div ref={healthRef} className="space-y-4">
          <GuardHealthView embedded activeRepoPath={activeRepoPath} onRefresh={onRefresh} />

          {/* Safe Debug Report */}
          <div className="surface p-5 space-y-3">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
              <div>
                <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                  <FileText className="w-4 h-4 text-app-accent-soft" />
                  Safe Debug Report
                  <StatusPill tone="ok" label="Secrets Redacted" />
                </div>
                <p className="text-xs text-app-muted mt-0.5">
                  Strips access tokens, private keys, and OS usernames for safe sharing in GitHub issues.
                </p>
              </div>
              <button
                type="button"
                disabled={exportingBundle}
                onClick={async () => {
                  setExportingBundle(true);
                  try {
                    const res = await exportSupportBundle(activeRepoPath);
                    setBundle(res);
                    await navigator.clipboard.writeText(res.summaryText).catch(() => {});
                    toast('Copied Safe Debug Report to clipboard', 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setExportingBundle(false);
                  }
                }}
                className="btn-secondary shrink-0"
              >
                {exportingBundle ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Copy className="w-3.5 h-3.5" />}
                {exportingBundle ? 'Generating...' : 'Copy Debug Report'}
              </button>
            </div>
            {bundle && (
              <pre className="p-3 rounded bg-app-input border border-app-border font-mono text-xs text-app-muted max-h-40 overflow-y-auto whitespace-pre-wrap select-text">
                {bundle.summaryText}
              </pre>
            )}
          </div>

          {/* Confirmed Uninstall in Danger Section */}
          <div className="surface p-5 border-app-err/30 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div className="min-w-0 space-y-1">
              <div className="text-xs font-semibold text-app-text">Uninstall GitMultiverse</div>
              <p className="text-xs text-app-muted">
                {sysInfo
                  ? `Closes GitMultiverse and opens the Uninstaller (Config: ${sysInfo.configPath}).`
                  : 'Closes GitMultiverse and opens the step-by-step Uninstaller.'}
              </p>
            </div>
            <button
              type="button"
              onClick={() => setConfirmUninstallOpen(true)}
              className="btn-danger shrink-0"
            >
              <LogOut className="w-3.5 h-3.5" /> Uninstall GitMultiverse...
            </button>
          </div>
        </div>
      </div>

      <ConfirmModal
        open={confirmUninstallOpen}
        onClose={() => setConfirmUninstallOpen(false)}
        danger
        title="Open GitMultiverse Uninstaller?"
        description="This closes the workbench and launches the uninstaller wizard, where you can choose whether to keep or wipe saved vault profiles."
        confirmLabel="Launch Uninstaller"
        onConfirm={async () => {
          setConfirmUninstallOpen(false);
          try {
            await launchUninstallerAndQuit();
          } catch (e) {
            toast(String(e), 'error');
          }
        }}
      />
    </div>
  );
}
