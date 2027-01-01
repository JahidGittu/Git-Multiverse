import { useEffect, useState } from 'react';
import {
  Archive,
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
  RotateCcw,
  Shield,
  SlidersHorizontal,
  Sun,
  Terminal,
  Trash2,
  Wrench,
} from 'lucide-react';
import ConfirmModal from '../components/ConfirmModal';
import StatusPill from '../components/StatusPill';
import GuardHealthView from './GuardHealthView';
import { setTelemetryCapturePreferences } from '../utils/telemetryBreadcrumbs';
import {
  applySelfUpdate,
  checkForUpdates,
  clearSessionLockPasscode,
  clearTelemetryQueue,
  exportSupportBundle,
  getDashboardStats,
  getDesktopUpdateState,
  getInstallProgress,
  getSampleTelemetryPayload,
  getScanRoots,
  getSessionLockEnabled,
  getSystemInfo,
  getTelemetrySettings,
  installStagedUpdateAndRestart,
  launchUninstallerAndQuit,
  listQueuedTelemetryEvents,
  openExternalURL,
  runInstallation,
  saveTelemetrySettings,
  selectDirectory,
  sendTelemetryQueueNow,
  setScanRoots,
  setSessionLockPasscode,
  startBackgroundUpdate,
} from '../api';
import type {
  DashboardStats,
  DesktopUpdateState,
  InstallProgress,
  SupportBundleResult,
  SystemInfo,
  TelemetryPayloadEvent,
  TelemetrySettingsView,
  UpdateCheckResult,
} from '../api/types';
import { useToast } from '../components/Toast';

export type SystemSubTab =
  | 'overview'
  | 'general'
  | 'appearance'
  | 'security'
  | 'cli'
  | 'health'
  | 'backup'
  | 'privacy'
  | 'help';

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
  subTab?: SystemSubTab;
  onSubTabChange?: (tab: SystemSubTab) => void;
  focusRootsSection?: boolean;
  onClearFocusRoots?: () => void;
  onRefresh: () => Promise<void>;
  activeRepoPath?: string;
  onScanRepos?: () => Promise<void>;
  cliAvailable?: boolean | null;
  updateState?: DesktopUpdateState | null;
  onCheckUpdates?: () => Promise<DesktopUpdateState | null>;
  onStartBackgroundUpdate?: () => Promise<void>;
  onRestartToUpdate?: () => Promise<void>;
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
  subTab: controlledSub = 'overview',
  onSubTabChange,
  focusRootsSection = false,
  onClearFocusRoots,
  onRefresh,
  activeRepoPath = '',
  onScanRepos,
  cliAvailable,
  updateState: sharedUpdateState = null,
  onCheckUpdates,
  onStartBackgroundUpdate,
  onRestartToUpdate,
}: SystemViewProps) {
  const { toast } = useToast();
  const [internalSub, setInternalSub] = useState<SystemSubTab>('overview');
  const activeSub: SystemSubTab = controlledSub || internalSub;
  const goSub = (next: SystemSubTab) => {
    setInternalSub(next);
    onSubTabChange?.(next);
  };

  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [dashStats, setDashStats] = useState<DashboardStats | null>(null);
  const [cliInPath, setCliInPath] = useState<boolean | null>(cliAvailable ?? null);
  const [installProg, setInstallProg] = useState<InstallProgress | null>(null);
  const [installing, setInstalling] = useState(false);
  const [scanRootsList, setScanRootsList] = useState<string[]>([]);
  const [rootsLoaded, setRootsLoaded] = useState(false);
  const [newScanRoot, setNewScanRoot] = useState('');
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);
  const [localUpdateState, setLocalUpdateState] = useState<DesktopUpdateState | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updatingSelf, setUpdatingSelf] = useState(false);
  const activeUpdateState = sharedUpdateState ?? localUpdateState;
  const [bundle, setBundle] = useState<SupportBundleResult | null>(null);
  const [exportingBundle, setExportingBundle] = useState(false);
  const [cliRefOpen, setCliRefOpen] = useState(false);
  const [confirmUninstallOpen, setConfirmUninstallOpen] = useState(false);
  const [lockEnabled, setLockEnabled] = useState(false);
  const [newLockPass, setNewLockPass] = useState('');
  const [clearLockPass, setClearLockPass] = useState('');
  const [lockBusy, setLockBusy] = useState(false);

  const [telSettings, setTelSettings] = useState<TelemetrySettingsView | null>(null);
  const [telEndpoint, setTelEndpoint] = useState('');
  const [telApiKey, setTelApiKey] = useState('');
  const [telBusy, setTelBusy] = useState(false);
  const [telPreviewOpen, setTelPreviewOpen] = useState(false);
  const [telPreviewEvents, setTelPreviewEvents] = useState<TelemetryPayloadEvent[]>([]);
  const [telSample, setTelSample] = useState<TelemetryPayloadEvent | null>(null);

  const loadInfo = async () => {
    try {
      const [info, roots, stats, locked, tel] = await Promise.all([
        getSystemInfo().catch(() => null),
        getScanRoots().catch(() => []),
        getDashboardStats().catch(() => null),
        getSessionLockEnabled().catch(() => false),
        getTelemetrySettings().catch(() => null),
      ]);
      setSysInfo(info);
      setDashStats(stats);
      setScanRootsList(Array.isArray(roots) ? roots : []);
      if (stats) setCliInPath(Boolean(stats.cliAvailable));
      setLockEnabled(Boolean(locked));
      if (tel) {
        setTelSettings(tel);
        setTelEndpoint(tel.endpoint || '');
        setTelemetryCapturePreferences({
          enabled: tel.enabled,
          captureDesktop: tel.captureDesktop,
          captureBreadcrumbs: tel.captureBreadcrumbs,
        });
      }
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
    void loadInfo();
  }, []);

  useEffect(() => {
    if (focusRootsSection) {
      goSub('general');
      onClearFocusRoots?.();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusRootsSection]);

  const handleInstallCLI = async () => {
    if (installing) return;
    setInstalling(true);
    try {
      await runInstallation('');
      const timer = window.setInterval(async () => {
        try {
          const p = await getInstallProgress();
          if (p) {
            setInstallProg(p);
            if (p.done || p.error) {
              window.clearInterval(timer);
              setInstalling(false);
              if (p.error) toast(p.error, 'error');
              else toast('CLI installed to PATH cleanly', 'success');
              await onRefresh();
              await loadInfo();
            }
          }
        } catch (err) {
          window.clearInterval(timer);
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
    <div className="p-6 max-w-[1320px] mx-auto space-y-5">
      {/* SUB-VIEW: OVERVIEW HUB (Design Spec download (20).svg) */}
      {activeSub === 'overview' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">Settings &amp; Health</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Manage application preferences, security guards, backups and system diagnostics.
              </p>
            </div>
            <button type="button" onClick={loadInfo} className="btn-secondary shrink-0">
              <RefreshCw className="w-3.5 h-3.5" /> Check environment
            </button>
          </div>

          <div className="surface p-4 flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-3 min-w-0">
              <div className="w-10 h-10 rounded-[9px] well-indigo flex items-center justify-center shrink-0">
                <Monitor className="w-5 h-5" />
              </div>
              <div className="min-w-0">
                <div className="text-sm font-bold text-app-text truncate">
                  This device · GitMultiverse Desktop
                </div>
                <div className="text-xs text-app-muted truncate">
                  v{sysInfo?.appVersion || '3.0.13'} · {sysInfo ? `${sysInfo.os}/${sysInfo.arch}` : 'Local workspace'}
                </div>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <StatusPill tone="ok" label="Local-first" />
              <StatusPill tone={cliInPath ? 'ok' : 'warn'} label={cliInPath ? 'CLI Ready' : 'CLI Pending'} />
            </div>
          </div>

          {/* Configuration 3x1 Cards */}
          <section className="space-y-2.5">
            <h2 className="text-xs font-bold uppercase tracking-wider text-app-dim">Configuration</h2>
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              <button
                type="button"
                onClick={() => goSub('general')}
                className="surface p-4 text-left flex items-start justify-between gap-3 hover:border-app-accent/50 transition-colors group"
              >
                <div className="flex items-start gap-3">
                  <div className="w-9 h-9 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                    <SlidersHorizontal className="w-4 h-4" />
                  </div>
                  <div>
                    <div className="text-xs font-bold text-app-text">General</div>
                    <div className="text-[11px] text-app-muted mt-0.5">Watched folders, scan roots &amp; app updates</div>
                  </div>
                </div>
                <ChevronRight className="w-4 h-4 text-app-dim group-hover:text-app-accent shrink-0 mt-1" />
              </button>

              <button
                type="button"
                onClick={() => goSub('appearance')}
                className="surface p-4 text-left flex items-start justify-between gap-3 hover:border-app-accent/50 transition-colors group"
              >
                <div className="flex items-start gap-3">
                  <div className="w-9 h-9 rounded-[8px] well-slate flex items-center justify-center shrink-0">
                    <Sun className="w-4 h-4" />
                  </div>
                  <div>
                    <div className="text-xs font-bold text-app-text">Appearance</div>
                    <div className="text-[11px] text-app-muted mt-0.5">Light/Dark theme, density, code size &amp; zoom</div>
                  </div>
                </div>
                <ChevronRight className="w-4 h-4 text-app-dim group-hover:text-app-accent shrink-0 mt-1" />
              </button>

              <button
                type="button"
                onClick={() => goSub('security')}
                className="surface p-4 text-left flex items-start justify-between gap-3 hover:border-app-accent/50 transition-colors group"
              >
                <div className="flex items-start gap-3">
                  <div className="w-9 h-9 rounded-[8px] well-ok flex items-center justify-center shrink-0">
                    <Shield className="w-4 h-4" />
                  </div>
                  <div>
                    <div className="text-xs font-bold text-app-text">Security &amp; Guards</div>
                    <div className="text-[11px] text-app-muted mt-0.5">Email guard, Session App Lock &amp; privacy</div>
                  </div>
                </div>
                <ChevronRight className="w-4 h-4 text-app-dim group-hover:text-app-accent shrink-0 mt-1" />
              </button>
            </div>
          </section>

          {/* System Health 3x1 Cards */}
          <section className="space-y-2.5">
            <h2 className="text-xs font-bold uppercase tracking-wider text-app-dim">System health</h2>
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              <button
                type="button"
                onClick={() => goSub('cli')}
                className="surface p-4 text-left flex items-start justify-between gap-3 hover:border-app-accent/50 transition-colors group"
              >
                <div className="flex items-start gap-3">
                  <div className="w-9 h-9 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                    <Wrench className="w-4 h-4" />
                  </div>
                  <div>
                    <div className="text-xs font-bold text-app-text">Diagnostics</div>
                    <div className="text-[11px] text-app-muted mt-0.5">Health doctor, CLI PATH setup &amp; debug report</div>
                  </div>
                </div>
                <ChevronRight className="w-4 h-4 text-app-dim group-hover:text-app-accent shrink-0 mt-1" />
              </button>

              <button
                type="button"
                onClick={() => goSub('backup')}
                className="surface p-4 text-left flex items-start justify-between gap-3 hover:border-app-accent/50 transition-colors group"
              >
                <div className="flex items-start gap-3">
                  <div className="w-9 h-9 rounded-[8px] well-ok flex items-center justify-center shrink-0">
                    <Archive className="w-4 h-4" />
                  </div>
                  <div>
                    <div className="text-xs font-bold text-app-text">Backup &amp; Restore</div>
                    <div className="text-[11px] text-app-muted mt-0.5">Encrypted <code className="font-mono">.gmv2</code> vault archives &amp; PC migration</div>
                  </div>
                </div>
                <ChevronRight className="w-4 h-4 text-app-dim group-hover:text-app-accent shrink-0 mt-1" />
              </button>

              <button
                type="button"
                onClick={() => goSub('health')}
                className="surface p-4 text-left flex items-start justify-between gap-3 hover:border-app-accent/50 transition-colors group"
              >
                <div className="flex items-start gap-3">
                  <div className="w-9 h-9 rounded-[8px] well-warn flex items-center justify-center shrink-0">
                    <RotateCcw className="w-4 h-4" />
                  </div>
                  <div>
                    <div className="text-xs font-bold text-app-text">Rescue Center</div>
                    <div className="text-[11px] text-app-muted mt-0.5">Inspect system recovery &amp; repair options</div>
                  </div>
                </div>
                <ChevronRight className="w-4 h-4 text-app-dim group-hover:text-app-accent shrink-0 mt-1" />
              </button>
            </div>
          </section>

          {/* Installed Components Table (download (20).svg) */}
          <section className="surface overflow-hidden">
            <div className="px-5 py-4 border-b border-app-border flex items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-bold text-app-text">Installed components</h2>
                <p className="text-[11px] text-app-muted">Runtime services verified directly on this device.</p>
              </div>
              <button type="button" onClick={() => goSub('cli')} className="text-xs font-semibold text-app-accent-soft hover:underline">
                Open diagnostics →
              </button>
            </div>
            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse text-xs">
                <thead>
                  <tr className="border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                    <th className="py-2.5 px-5">Component</th>
                    <th className="py-2.5 px-3">Detail</th>
                    <th className="py-2.5 px-5 text-right">Status</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-app-border">
                  <tr>
                    <td className="py-3 px-5 font-semibold text-app-text">Git CLI</td>
                    <td className="py-3 px-3 font-mono text-app-muted">{dashStats?.gitVersion || 'Detecting...'}</td>
                    <td className="py-3 px-5 text-right">
                      <StatusPill tone={dashStats?.gitVersion ? 'ok' : 'warn'} label={dashStats?.gitVersion ? 'Ready' : 'Not detected'} />
                    </td>
                  </tr>
                  <tr>
                    <td className="py-3 px-5 font-semibold text-app-text"><code className="font-mono">gitm</code> Command</td>
                    <td className="py-3 px-3 font-mono text-app-muted">{sysInfo?.cliPath || sysInfo?.configPath || 'Local user config'}</td>
                    <td className="py-3 px-5 text-right">
                      <StatusPill tone={cliInPath ? 'ok' : 'warn'} label={cliInPath ? 'In PATH' : 'Not in PATH'} />
                    </td>
                  </tr>
                  <tr>
                    <td className="py-3 px-5 font-semibold text-app-text">Credential Isolation</td>
                    <td className="py-3 px-3 text-app-muted">Prevents OS cache account collisions on push</td>
                    <td className="py-3 px-5 text-right">
                      <StatusPill tone={dashStats?.credentialHelperActive ? 'ok' : 'muted'} label={dashStats?.credentialHelperActive ? 'Active' : 'Inactive'} />
                    </td>
                  </tr>
                  <tr>
                    <td className="py-3 px-5 font-semibold text-app-text">Session App Lock</td>
                    <td className="py-3 px-3 text-app-muted">Salted UI lock screen protection</td>
                    <td className="py-3 px-5 text-right">
                      <StatusPill tone={lockEnabled ? 'ok' : 'muted'} withIcon={false} label={lockEnabled ? 'Enabled' : 'Off'} />
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </div>
      )}

      {/* SUB-VIEW: GENERAL */}
      {activeSub === 'general' && (
        <div className="space-y-5">
          <div>
            <h1 className="text-[24px] font-bold tracking-tight text-app-text">General</h1>
            <p className="text-xs text-app-muted mt-0.5">Configure watched developer folders and check application releases.</p>
          </div>

          <div className="surface p-5 space-y-3">
            <div className="flex items-center justify-between flex-wrap gap-2">
              <div>
                <div className="text-sm font-bold text-app-text flex items-center gap-2">
                  <FolderPlus className="w-4 h-4 text-app-accent" />
                  Watched Folders
                </div>
                <p className="text-xs text-app-muted mt-0.5">
                  Folders scanned automatically for Git projects. Defaults to Projects, Desktop, and Documents.
                </p>
              </div>
              <StatusPill tone="muted" withIcon={false} label={rootsLoaded ? `${scanRootsList.length} Root(s)` : 'Loading...'} />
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
                className="btn-secondary shrink-0"
              >
                <FolderOpen className="w-3.5 h-3.5" /> Browse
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

            <div className="divide-y divide-app-border border border-app-border rounded-[8px] bg-app-input/40">
              {scanRootsList.length === 0 ? (
                <div className="px-3.5 py-2.5 flex items-center justify-between text-xs text-app-muted">
                  <span className="font-mono">Developer Folders (~/Projects, ~/Desktop, ~/Documents)</span>
                  <span className="pill-muted">Default</span>
                </div>
              ) : (
                scanRootsList.map((r) => (
                  <div key={r} className="px-3.5 py-2.5 flex items-center justify-between gap-2 text-xs">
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

          <div className="surface p-5 space-y-3">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div className="space-y-1">
                <div className="flex items-center gap-2 flex-wrap">
                  <DownloadCloud className="w-4 h-4 text-app-accent-soft" />
                  <span className="text-sm font-bold text-app-text">Software Updates</span>
                  {activeUpdateState?.state === 'ready' ? (
                    <StatusPill tone="ok" label={`v${activeUpdateState.latestVersion} Ready to Restart`} />
                  ) : activeUpdateState?.state === 'downloading' ? (
                    <StatusPill tone="info" label={`Downloading ${activeUpdateState.percent ?? 0}%`} />
                  ) : activeUpdateState?.state === 'installing' ? (
                    <StatusPill tone="info" label="Restarting..." />
                  ) : activeUpdateState?.updateAvailable || updateInfo?.updateAvailable ? (
                    <StatusPill
                      tone="info"
                      label={`v${activeUpdateState?.latestVersion || updateInfo?.latestVersion} Available`}
                    />
                  ) : activeUpdateState || updateInfo ? (
                    <StatusPill tone="ok" label="Up to Date" />
                  ) : null}
                </div>
                <p className="text-xs text-app-muted">
                  Downloads verified GitHub Releases in the background and restarts cleanly to apply. Current version:{' '}
                  <code className="font-mono text-app-text">v{sysInfo?.appVersion || activeUpdateState?.currentVersion || '3.0.13'}</code>
                </p>
                {activeUpdateState?.state === 'ready' ? (
                  <div className="text-xs text-app-ok flex items-center gap-1.5">
                    <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                    SHA-256 verified and staged. Click Restart to Update whenever you are ready.
                  </div>
                ) : activeUpdateState?.state === 'error' && activeUpdateState.errorMessage ? (
                  <div className="text-xs text-app-err">{activeUpdateState.errorMessage}</div>
                ) : (activeUpdateState && !activeUpdateState.updateAvailable) ||
                  (updateInfo && !updateInfo.updateAvailable) ? (
                  <div className="text-xs text-app-ok flex items-center gap-1.5">
                    <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                    Running latest release (v{activeUpdateState?.currentVersion || updateInfo?.currentVersion})
                  </div>
                ) : null}
              </div>
              <div className="flex flex-wrap gap-2 shrink-0">
                <button
                  type="button"
                  disabled={checkingUpdate || activeUpdateState?.state === 'downloading' || activeUpdateState?.state === 'installing'}
                  onClick={async () => {
                    setCheckingUpdate(true);
                    try {
                      if (onCheckUpdates) {
                        const synced = await onCheckUpdates();
                        if (synced) {
                          toast(
                            synced.updateAvailable
                              ? `Update available: v${synced.latestVersion}`
                              : `Up to date (v${synced.currentVersion})`,
                            synced.updateAvailable ? 'info' : 'success'
                          );
                        }
                      } else {
                        const res = await checkForUpdates();
                        setUpdateInfo(res);
                        const st = await getDesktopUpdateState().catch(() => null);
                        if (st) setLocalUpdateState(st);
                        toast(
                          res.updateAvailable ? `Update available: v${res.latestVersion}` : `Up to date (v${res.currentVersion})`,
                          res.updateAvailable ? 'info' : 'success'
                        );
                      }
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
                {activeUpdateState?.state === 'ready' ? (
                  <button
                    type="button"
                    onClick={async () => {
                      if (onRestartToUpdate) {
                        await onRestartToUpdate();
                      } else {
                        await installStagedUpdateAndRestart();
                      }
                    }}
                    className="btn-primary"
                  >
                    <RotateCcw className="w-3.5 h-3.5" />
                    Restart to Update v{activeUpdateState.latestVersion}
                  </button>
                ) : activeUpdateState?.state === 'downloading' ? (
                  <button type="button" disabled className="btn-secondary opacity-80">
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    Downloading {activeUpdateState.percent ?? 0}%
                  </button>
                ) : (activeUpdateState?.updateAvailable || updateInfo?.updateAvailable) && (
                  <button
                    type="button"
                    disabled={updatingSelf || activeUpdateState?.state === 'installing'}
                    onClick={async () => {
                      if (activeUpdateState?.supportsInAppInstall && onStartBackgroundUpdate) {
                        await onStartBackgroundUpdate();
                        return;
                      }
                      if (activeUpdateState?.supportsInAppInstall) {
                        const st = await startBackgroundUpdate();
                        setLocalUpdateState(st);
                        return;
                      }
                      setUpdatingSelf(true);
                      try {
                        const res = await applySelfUpdate();
                        toast(res.message, 'success');
                      } catch (err) {
                        toast(String(err), 'error');
                        const relUrl = activeUpdateState?.releaseUrl || updateInfo?.releaseUrl;
                        if (relUrl) openExternalURL(relUrl).catch(() => {});
                      } finally {
                        setUpdatingSelf(false);
                      }
                    }}
                    className="btn-primary"
                  >
                    {(updatingSelf || activeUpdateState?.state === 'installing') && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    {activeUpdateState?.supportsInAppInstall
                      ? activeUpdateState.state === 'error'
                        ? `Retry Update v${activeUpdateState.latestVersion}`
                        : `Download Update v${activeUpdateState.latestVersion}`
                      : `Install v${activeUpdateState?.latestVersion || updateInfo?.latestVersion}`}
                  </button>
                )}
              </div>
            </div>
            {activeUpdateState?.state === 'downloading' && (
              <div className="space-y-1 pt-1">
                <div className="w-full h-1.5 rounded-full bg-app-hover overflow-hidden border border-app-border">
                  <div
                    className="h-full bg-app-accent transition-all duration-300"
                    style={{ width: `${Math.min(100, Math.max(5, activeUpdateState.percent ?? 5))}%` }}
                  />
                </div>
                <div className="flex items-center justify-between text-[11px] text-app-muted tabular-nums">
                  <span>{activeUpdateState.message || `Downloading v${activeUpdateState.latestVersion} in background...`}</span>
                  <span>
                    {activeUpdateState.bytesDownloaded && activeUpdateState.totalBytes
                      ? `${(activeUpdateState.bytesDownloaded / (1024 * 1024)).toFixed(1)} / ${(activeUpdateState.totalBytes / (1024 * 1024)).toFixed(1)} MB`
                      : `${activeUpdateState.percent ?? 0}%`}
                  </span>
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* SUB-VIEW: APPEARANCE (Design Spec ...518.svg) */}
      {activeSub === 'appearance' && (
        <div className="space-y-5">
          <div>
            <h1 className="text-[24px] font-bold tracking-tight text-app-text">Appearance</h1>
            <p className="text-xs text-app-muted mt-0.5">Personalize theme mode, density, code readability, and zoom scale.</p>
          </div>
          <div className="surface p-5 space-y-5">
            <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
              {(
                [
                  ['light', 'Light (Signature Hybrid)', 'Dark navy sidebar + clean canvas', Sun],
                  ['dark', 'Dark (Slate Indigo)', 'Layered cool-slate & indigo workspace', Moon],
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

            <div className="grid grid-cols-1 md:grid-cols-3 gap-4 pt-3 border-t border-app-border">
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
        </div>
      )}

      {/* SUB-VIEW: SECURITY & GUARDS (Design Spec ...519.svg) */}
      {(activeSub === 'security' || activeSub === 'privacy') && (
        <div className="space-y-5">
          <div>
            <h1 className="text-[24px] font-bold tracking-tight text-app-text">Security &amp; Guards</h1>
            <p className="text-xs text-app-muted mt-0.5">Manage global commit protection, session lock passcode, and uninstall.</p>
          </div>

          <GuardHealthView embedded mode="security" activeRepoPath={activeRepoPath} onRefresh={onRefresh} />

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
                Protects this desktop UI session with a salted SHA-256 passcode.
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
                    type="password"
                    value={newLockPass}
                    onChange={(e) => setNewLockPass(e.target.value)}
                    placeholder="Set passcode (4+ chars)..."
                    className="input flex-1"
                  />
                  <button type="submit" disabled={newLockPass.trim().length < 4 || lockBusy} className="btn-primary shrink-0">
                    Enable Lock
                  </button>
                </form>
              ) : (
                <div className="space-y-2">
                  {onLockNow && (
                    <button type="button" onClick={onLockNow} className="btn-primary py-1">
                      <Lock className="w-3.5 h-3.5" /> Lock Screen Now
                    </button>
                  )}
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
                      type="password"
                      value={clearLockPass}
                      onChange={(e) => setClearLockPass(e.target.value)}
                      placeholder="Current passcode to remove..."
                      className="input flex-1"
                    />
                    <button type="submit" disabled={!clearLockPass || lockBusy} className="btn-secondary shrink-0">
                      Remove Lock
                    </button>
                  </form>
                </div>
              )}
            </div>

            <div className="surface p-5 space-y-3 text-xs">
              <div className="font-bold text-app-text flex items-center gap-2">
                <Shield className="w-4 h-4 text-app-ok" />
                Privacy &amp; Installed Build
              </div>
              <p className="text-app-muted">
                Local-first by default: credentials, identity rules, and <code className="font-mono">.env.gitm</code> vaults remain strictly on this machine unless explicitly pushed.
              </p>
              <div className="pt-1 flex justify-end">
                <button type="button" onClick={() => setConfirmUninstallOpen(true)} className="btn-danger">
                  <LogOut className="w-3.5 h-3.5" /> Uninstall GitMultiverse...
                </button>
              </div>
            </div>
          </div>

          {/* Enterprise Opt-In Redacted Crash & Bug Telemetry */}
          <div className="surface p-5 space-y-4 text-xs">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="font-bold text-app-text">Enterprise Error &amp; Crash Reporting (Opt-In)</span>
                  <StatusPill
                    tone={telSettings?.enabled ? 'ok' : 'muted'}
                    withIcon={false}
                    label={telSettings?.enabled ? 'Enabled' : 'Disabled (Local Only)'}
                  />
                  <span className="pill-muted font-mono">
                    {telSettings?.queuedCount || 0} queued
                  </span>
                </div>
                <p className="text-app-muted mt-1">
                  {telSettings?.privacyNotice || 'Strictly opt-in. Tokens, .env secrets, emails, usernames, and home paths are scrubbed before spooling or sending.'}
                </p>
              </div>
              <label htmlFor="telemetry-opt-in-toggle" className="inline-flex items-center gap-2 cursor-pointer shrink-0 font-semibold text-app-text">
                <input
                  id="telemetry-opt-in-toggle"
                  name="telemetryOptIn"
                  type="checkbox"
                  checked={Boolean(telSettings?.enabled)}
                  disabled={telBusy || !telSettings}
                  onChange={async (e) => {
                    if (!telSettings) return;
                    setTelBusy(true);
                    try {
                      const updated = await saveTelemetrySettings({
                        enabled: e.target.checked,
                        endpoint: telEndpoint.trim(),
                        apiKey: telApiKey.trim() || undefined,
                        environment: telSettings.environment || 'production',
                        captureCli: telSettings.captureCli,
                        captureDesktop: telSettings.captureDesktop,
                        capturePanics: telSettings.capturePanics,
                        captureBreadcrumbs: telSettings.captureBreadcrumbs,
                      });
                      setTelSettings(updated);
                      setTelemetryCapturePreferences({
                        enabled: updated.enabled,
                        captureDesktop: updated.captureDesktop,
                        captureBreadcrumbs: updated.captureBreadcrumbs,
                      });
                      toast(updated.enabled ? 'Opt-in redacted bug reporting enabled' : 'Telemetry reporting disabled', 'info');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setTelBusy(false);
                    }
                  }}
                />
                <span>{telSettings?.enabled ? 'Enabled' : 'Enable reporting'}</span>
              </label>
            </div>

            <form
              onSubmit={async (e) => {
                e.preventDefault();
                if (!telSettings || telBusy) return;
                setTelBusy(true);
                try {
                  const updated = await saveTelemetrySettings({
                    enabled: telSettings.enabled,
                    endpoint: telEndpoint.trim(),
                    apiKey: telApiKey.trim() || undefined,
                    environment: telSettings.environment || 'production',
                    captureCli: telSettings.captureCli,
                    captureDesktop: telSettings.captureDesktop,
                    capturePanics: telSettings.capturePanics,
                    captureBreadcrumbs: telSettings.captureBreadcrumbs,
                  });
                  setTelSettings(updated);
                  setTelemetryCapturePreferences({
                    enabled: updated.enabled,
                    captureDesktop: updated.captureDesktop,
                    captureBreadcrumbs: updated.captureBreadcrumbs,
                  });
                  setTelApiKey('');
                  toast('Saved telemetry collector configuration', 'success');
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setTelBusy(false);
                }
              }}
              className="grid grid-cols-1 sm:grid-cols-12 gap-3 items-end"
            >
              <div className="sm:col-span-6">
                <label htmlFor="telemetry-endpoint-input" className="field-label">
                  Collector Server URL (<code className="font-mono">cmd/backend</code> or custom HTTPS)
                </label>
                <input
                  id="telemetry-endpoint-input"
                  name="telemetryEndpoint"
                  value={telEndpoint}
                  onChange={(e) => setTelEndpoint(e.target.value)}
                  placeholder="https://telemetry.company.internal (blank = local queue)"
                  className="input font-mono"
                />
              </div>
              <div className="sm:col-span-4">
                <label htmlFor="telemetry-apikey-input" className="field-label">
                  Optional Collector API Key
                </label>
                <input
                  id="telemetry-apikey-input"
                  name="telemetryApiKey"
                  autoComplete="off"
                  type="password"
                  value={telApiKey}
                  onChange={(e) => setTelApiKey(e.target.value)}
                  placeholder={telSettings?.hasApiKey ? `Saved (${telSettings.apiKeyMasked || '••••'}) — leave blank to keep` : 'Optional ingest bearer token'}
                  className="input font-mono"
                />
              </div>
              <div className="sm:col-span-2 flex justify-end">
                <button type="submit" disabled={telBusy || !telSettings} className="btn-secondary w-full justify-center">
                  Save URL
                </button>
              </div>
            </form>

            <div className="flex flex-wrap items-center justify-between gap-4 pt-0.5 text-[11px] text-app-muted">
              <label htmlFor="telemetry-breadcrumbs-toggle" className="inline-flex items-center gap-2 cursor-pointer">
                <input
                  id="telemetry-breadcrumbs-toggle"
                  type="checkbox"
                  checked={Boolean(telSettings?.captureBreadcrumbs ?? true)}
                  disabled={telBusy || !telSettings}
                  onChange={async (e) => {
                    if (!telSettings) return;
                    setTelBusy(true);
                    try {
                      const updated = await saveTelemetrySettings({
                        enabled: telSettings.enabled,
                        endpoint: telEndpoint.trim(),
                        environment: telSettings.environment || 'production',
                        captureCli: telSettings.captureCli,
                        captureDesktop: telSettings.captureDesktop,
                        capturePanics: telSettings.capturePanics,
                        captureBreadcrumbs: e.target.checked,
                      });
                      setTelSettings(updated);
                      setTelemetryCapturePreferences({
                        enabled: updated.enabled,
                        captureDesktop: updated.captureDesktop,
                        captureBreadcrumbs: updated.captureBreadcrumbs,
                      });
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setTelBusy(false);
                    }
                  }}
                />
                <span>Attach last 25 privacy-safe click/nav/RPC breadcrumbs on error (never captures typed inputs)</span>
              </label>
              <span className="font-mono text-app-dim">Admin Console: &lt;collector&gt;/admin/telemetry</span>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 pt-1 border-t border-app-border">
              <div className="text-[11px] text-app-dim font-mono truncate">
                Install ID: {telSettings?.installId || 'not initialized until enabled'}
                {telSettings?.lastUploadError ? ` · Last upload issue: ${telSettings.lastUploadError}` : ''}
              </div>
              <div className="flex items-center gap-2 flex-wrap">
                <button
                  type="button"
                  disabled={telBusy}
                  onClick={async () => {
                    const next = !telPreviewOpen;
                    setTelPreviewOpen(next);
                    if (next) {
                      const [q, s] = await Promise.all([
                        listQueuedTelemetryEvents().catch(() => []),
                        getSampleTelemetryPayload().catch(() => null),
                      ]);
                      setTelPreviewEvents(q);
                      setTelSample(s);
                    }
                  }}
                  className="btn-ghost py-1"
                >
                  {telPreviewOpen ? 'Hide Payload Preview' : 'Preview Redacted Payloads'}
                </button>
                {(telSettings?.queuedCount || 0) > 0 && (
                  <button
                    type="button"
                    disabled={telBusy}
                    onClick={async () => {
                      await clearTelemetryQueue();
                      setTelPreviewEvents([]);
                      await loadInfo();
                      toast('Cleared local telemetry queue', 'info');
                    }}
                    className="btn-ghost py-1 text-app-warn"
                  >
                    Clear Queue
                  </button>
                )}
                <button
                  type="button"
                  disabled={telBusy || !telSettings?.enabled || !telSettings?.endpoint}
                  onClick={async () => {
                    setTelBusy(true);
                    try {
                      const res = await sendTelemetryQueueNow();
                      await loadInfo();
                      if (telPreviewOpen) {
                        setTelPreviewEvents(await listQueuedTelemetryEvents().catch(() => []));
                      }
                      toast(res.message, 'success');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setTelBusy(false);
                    }
                  }}
                  className="btn-primary py-1"
                >
                  Send Queued Now
                </button>
              </div>
            </div>

            {telPreviewOpen && (
              <pre className="p-3 rounded bg-app-input border border-app-border font-mono text-[11px] text-app-muted max-h-52 overflow-y-auto whitespace-pre-wrap select-text">
                {JSON.stringify(
                  telPreviewEvents.length > 0 ? { queuedEvents: telPreviewEvents } : { sampleRedactedPayload: telSample },
                  null,
                  2,
                )}
              </pre>
            )}
          </div>
        </div>
      )}

      {/* SUB-VIEW: DIAGNOSTICS & CLI SETUP */}
      {(activeSub === 'cli' || activeSub === 'help') && (
        <div className="space-y-5">
          <div>
            <h1 className="text-[24px] font-bold tracking-tight text-app-text">Diagnostics &amp; CLI</h1>
            <p className="text-xs text-app-muted mt-0.5">Verify system environment checks, install <code className="font-mono">gitm</code> to PATH, and copy redacted support logs.</p>
          </div>

          <GuardHealthView embedded mode="diagnostics" activeRepoPath={activeRepoPath} onRefresh={onRefresh} />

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
              <p className="text-xs text-app-muted">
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
              {installing ? 'Installing...' : cliInPath ? 'Repair CLI & Shortcuts' : 'Install CLI to PATH'}
            </button>
          </div>

          <div className="surface overflow-hidden divide-y divide-app-border">
            <div className="px-4 py-3">
              <div className="text-xs font-semibold text-app-text">Terminal Prompt Badge (Optional)</div>
              <div className="text-xs text-app-muted">Shows active Git profile inside PowerShell, Bash, or Zsh prompts.</div>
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

          <div className="surface p-5 space-y-3">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
              <div>
                <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                  <FileText className="w-4 h-4 text-app-accent-soft" />
                  Safe Debug Report
                  <StatusPill tone="ok" label="Secrets Redacted" />
                </div>
                <p className="text-xs text-app-muted mt-0.5">
                  Strips access tokens, private keys, and OS usernames for safe issue reports.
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
                Copy Debug Report
              </button>
            </div>
            {bundle && (
              <pre className="p-3 rounded bg-app-input border border-app-border font-mono text-xs text-app-muted max-h-40 overflow-y-auto whitespace-pre-wrap select-text">
                {bundle.summaryText}
              </pre>
            )}
          </div>
        </div>
      )}

      {/* SUB-VIEW: BACKUP & RESTORE (Design Spec download (19).svg) */}
      {activeSub === 'backup' && (
        <div className="space-y-5">
          <div>
            <h1 className="text-[24px] font-bold tracking-tight text-app-text">Backup &amp; Restore</h1>
            <p className="text-xs text-app-muted mt-0.5">
              Create encrypted recovery archives and restore profiles, SSH keys, and folder rules safely across machines.
            </p>
          </div>

          <div className="surface p-4 flex items-center justify-between gap-3 border-app-ok/35 text-xs">
            <div className="flex items-center gap-3">
              <div className="w-9 h-9 rounded-[8px] well-ok flex items-center justify-center shrink-0">
                <Archive className="w-4 h-4" />
              </div>
              <div>
                <div className="font-bold text-app-text">Protect your local configuration and credentials</div>
                <div className="text-app-muted">Encrypted <code className="font-mono">.gmv2</code> archives include AES-256-GCM encrypted PATs &amp; portable <code className="font-mono">~/</code> rules.</div>
              </div>
            </div>
          </div>

          <GuardHealthView embedded mode="backup" activeRepoPath={activeRepoPath} onRefresh={onRefresh} />
        </div>
      )}

      {/* SUB-VIEW: RECOVERY / RESCUE CENTER (Design Spec download (70).svg) */}
      {activeSub === 'health' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">Rescue Center</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Inspect environment diagnostics, repair broken Git configs, and recover safely without overwriting work.
              </p>
            </div>
            <button type="button" onClick={() => goSub('backup')} className="btn-secondary shrink-0">
              <Archive className="w-3.5 h-3.5" /> Vault Backup &amp; Restore
            </button>
          </div>

          <div className="surface p-4 flex items-center justify-between gap-3 border-app-accent/35 text-xs">
            <div className="flex items-center gap-3">
              <div className="w-9 h-9 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                <RotateCcw className="w-4 h-4" />
              </div>
              <div>
                <div className="font-bold text-app-text">Recover work without overwriting your current project</div>
                <div className="text-app-muted">Inspect candidates and run auto-fix checks before making any repository changes.</div>
              </div>
            </div>
            <span className="text-xs font-medium text-app-accent-soft hidden sm:inline">Safe diagnostics &amp; repair</span>
          </div>

          <GuardHealthView embedded mode="diagnostics" activeRepoPath={activeRepoPath} onRefresh={onRefresh} />
          <GuardHealthView embedded mode="backup" activeRepoPath={activeRepoPath} onRefresh={onRefresh} />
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
