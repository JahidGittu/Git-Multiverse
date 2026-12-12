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
  LogOut,
  Moon,
  Plus,
  RefreshCw,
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
  exportSupportBundle,
  getDashboardStats,
  getInstallProgress,
  getScanRoots,
  getSystemInfo,
  launchUninstallerAndQuit,
  openExternalURL,
  runInstallation,
  selectDirectory,
  setScanRoots,
} from '../api';
import type { InstallProgress, SupportBundleResult, SystemInfo, UpdateCheckResult } from '../api/types';
import { useToast } from '../components/Toast';

interface SystemViewProps {
  theme: 'dark' | 'light';
  onThemeChange: (t: 'dark' | 'light') => void;
  zoomLevel: number;
  onZoomIn: () => void;
  onZoomOut: () => void;
  onZoomReset: () => void;
  subTab?: 'general' | 'cli' | 'health' | 'backup';
  onSubTabChange?: (tab: 'general' | 'cli' | 'health') => void;
  focusRootsSection?: boolean;
  onClearFocusRoots?: () => void;
  onRefresh: () => Promise<void>;
  activeRepoPath?: string;
  onScanRepos?: () => Promise<void>;
}

const SHELL_SNIPPETS = [
  { name: 'PowerShell ($PROFILE)', code: '(& gitm prompt --install powershell | Out-String) | Invoke-Expression' },
  { name: 'Bash (~/.bashrc)', code: 'eval "$(gitm prompt --install bash)"' },
  { name: 'Zsh (~/.zshrc)', code: 'eval "$(gitm prompt --install zsh)"' },
];

const CLI_REFERENCE = [
  { group: 'Switch & Inspect', cmd: 'gitm use work-profile --global', desc: 'Switch active email, token & SSH key globally' },
  { group: 'Switch & Inspect', cmd: 'gitm whoami', desc: 'Show effective email, credential namespace & scope here' },
  { group: 'Fix Errors', cmd: 'gitm rescue', desc: 'Diagnose push blocks and isolate repo logins' },
  { group: 'Fix Errors', cmd: 'gitm repo move-up', desc: 'Move .git out of a subfolder up to the parent folder' },
  { group: 'Auto-Switch', cmd: 'gitm rule add --dir ~/work --account work', desc: 'Bind an account to a parent folder automatically' },
  { group: 'Auto-Switch', cmd: 'gitm detect https://github.com/org/repo.git', desc: 'Preview which account matches a clone URL' },
  { group: 'Clone & Guard', cmd: 'gitm clone https://github.com/org/repo.git', desc: 'Clone with matching account & token automatically' },
  { group: 'Commits & Hook', cmd: 'gitm fix --apply', desc: 'Fix wrong author email on unpushed commits' },
  { group: 'Commits & Hook', cmd: 'gitm hook install --global', desc: 'Enable global pre-commit Email Guard' },
  { group: 'Health & Backup', cmd: 'gitm doctor', desc: 'Run environment & credential health checks' },
  { group: 'Health & Backup', cmd: 'gitm backup && gitm restore', desc: 'Export or import an encrypted .gmv2 vault archive' },
];

export default function SystemView({
  theme,
  onThemeChange,
  zoomLevel,
  onZoomIn,
  onZoomOut,
  onZoomReset,
  subTab: controlledSub,
  onSubTabChange,
  focusRootsSection = false,
  onClearFocusRoots,
  onRefresh,
  activeRepoPath = '',
  onScanRepos,
}: SystemViewProps) {
  const { toast } = useToast();
  const [localSub, setLocalSub] = useState<'general' | 'cli' | 'health'>('general');
  const activeSub: 'general' | 'cli' | 'health' =
    controlledSub === 'cli'
      ? 'cli'
      : controlledSub === 'health' || controlledSub === 'backup'
      ? 'health'
      : controlledSub === 'general'
      ? 'general'
      : localSub;

  const setSubTab = (next: 'general' | 'cli' | 'health') => {
    setLocalSub(next);
    onSubTabChange?.(next);
  };

  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [cliInPath, setCliInPath] = useState<boolean | null>(null);
  const [installProg, setInstallProg] = useState<InstallProgress | null>(null);
  const [installing, setInstalling] = useState(false);
  const [scanRootsList, setScanRootsList] = useState<string[]>([]);
  const [newScanRoot, setNewScanRoot] = useState('');
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updatingSelf, setUpdatingSelf] = useState(false);
  const [bundle, setBundle] = useState<SupportBundleResult | null>(null);
  const [exportingBundle, setExportingBundle] = useState(false);
  const [cliRefOpen, setCliRefOpen] = useState(false);
  const [confirmUninstallOpen, setConfirmUninstallOpen] = useState(false);
  const pollTimerRef = useRef<number | null>(null);
  const rootsRef = useRef<HTMLDivElement>(null);

  const loadInfo = async () => {
    const [info, roots, stats] = await Promise.all([
      getSystemInfo().catch(() => null),
      getScanRoots().catch(() => []),
      getDashboardStats().catch(() => null),
    ]);
    setSysInfo(info);
    setScanRootsList(Array.isArray(roots) ? roots : []);
    if (stats) setCliInPath(Boolean(stats.cliAvailable));
  };

  useEffect(() => {
    loadInfo();
    return () => {
      if (pollTimerRef.current !== null) {
        window.clearInterval(pollTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (focusRootsSection && activeSub === 'general') {
      rootsRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      onClearFocusRoots?.();
    }
  }, [focusRootsSection, activeSub, onClearFocusRoots]);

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

      {/* Clean 3 Sub-Tabs */}
      <div className="inline-flex p-1 rounded-lg bg-app-surface border border-app-border">
        {(
          [
            ['general', 'General'],
            ['cli', 'CLI & Prompt'],
            ['health', 'Health, Backup & Danger'],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => setSubTab(id)}
            className={`px-3.5 py-1.5 rounded-md text-xs font-medium transition-colors ${
              activeSub === id
                ? 'bg-app-selected text-app-selected-text'
                : 'text-app-muted hover:text-app-text'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {/* SUB-TAB 1: GENERAL */}
      {activeSub === 'general' && (
        <div className="space-y-4">
          <div className="surface p-5">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
              <div className="space-y-2">
                <div className="text-xs font-semibold text-app-text">Color Theme</div>
                <p className="text-xs text-app-muted">Saved automatically across restarts.</p>
                <div className="flex gap-2 pt-1">
                  <button
                    type="button"
                    onClick={() => onThemeChange('dark')}
                    className={`flex-1 px-3 py-2 rounded-md border text-xs font-medium flex items-center justify-center gap-2 transition-colors ${
                      theme === 'dark'
                        ? 'bg-app-selected border-app-accent text-app-selected-text'
                        : 'bg-app-input border-app-border-strong text-app-muted hover:text-app-text'
                    }`}
                  >
                    <Moon className="w-3.5 h-3.5" />
                    Dark Mode
                  </button>
                  <button
                    type="button"
                    onClick={() => onThemeChange('light')}
                    className={`flex-1 px-3 py-2 rounded-md border text-xs font-medium flex items-center justify-center gap-2 transition-colors ${
                      theme === 'light'
                        ? 'bg-app-selected border-app-accent text-app-selected-text'
                        : 'bg-app-input border-app-border-strong text-app-muted hover:text-app-text'
                    }`}
                  >
                    <Sun className="w-3.5 h-3.5" />
                    Light Mode
                  </button>
                </div>
              </div>

              <div className="space-y-2">
                <div className="text-xs font-semibold text-app-text">Window &amp; UI Zoom</div>
                <p className="text-xs text-app-muted">
                  Shortcuts: <span className="kbd">Ctrl+=</span> / <span className="kbd">Ctrl+-</span> / <span className="kbd">Ctrl+0</span>
                </p>
                <div className="flex items-center gap-2 pt-1">
                  <button type="button" onClick={onZoomOut} className="btn-secondary">
                    Smaller (-)
                  </button>
                  <span className="px-3 py-1.5 rounded bg-app-input border border-app-border font-mono text-xs text-app-text">
                    {Math.round(zoomLevel * 100)}%
                  </span>
                  <button type="button" onClick={onZoomIn} className="btn-secondary">
                    Larger (+)
                  </button>
                  <button type="button" onClick={onZoomReset} className="btn-ghost">
                    Reset
                  </button>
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
                  Directories scanned for projects. Defaults to your User Home (<code className="font-mono">~</code>) unless custom roots override it.
                </p>
              </div>
              <StatusPill
                tone="muted"
                withIcon={false}
                label={scanRootsList.length > 0 ? `${scanRootsList.length} Custom Root(s)` : 'Default: ~ (Home)'}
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
              {scanRootsList.length === 0 ? (
                <div className="px-3 py-2.5 flex items-center justify-between text-xs text-app-muted">
                  <span className="font-mono">~ (User Home Directory — Active Default)</span>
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
                <code className="font-mono text-app-text">v{sysInfo?.appVersion || '2.2.0'}</code>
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
        </div>
      )}

      {/* SUB-TAB 2: CLI & PROMPT */}
      {activeSub === 'cli' && (
        <div className="space-y-4">
          <div className="surface p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div className="space-y-1 min-w-0">
              <div className="flex items-center gap-2 flex-wrap">
                <Terminal className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">
                  <code className="font-mono">gitm</code> Terminal Command
                </span>
                <StatusPill
                  tone={cliInPath ? 'ok' : 'warn'}
                  label={cliInPath ? 'Installed in PATH' : 'Not in PATH Yet'}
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
            <button type="button" onClick={handleInstallCLI} disabled={installing} className="btn-primary shrink-0">
              {installing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              {installing ? 'Installing...' : cliInPath ? 'Repair CLI & Shortcuts' : 'Install CLI to PATH'}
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
      )}

      {/* SUB-TAB 3: HEALTH, BACKUP & DANGER */}
      {activeSub === 'health' && (
        <div className="space-y-4">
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
      )}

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
