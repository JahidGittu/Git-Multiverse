import { useEffect, useState } from 'react';
import {
  CheckCircle2,
  AlertTriangle,
  XCircle,
  Info,
  Copy,
  Download,
  Upload,
  Trash2,
  RefreshCw,
  Sun,
  Moon,
  ChevronDown,
  ChevronRight,
  LogOut,
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  createBackup,
  fixDiagnostic,
  getHookStatus,
  getInstallProgress,
  getSystemInfo,
  installHook,
  launchUninstallerAndQuit,
  removeHook,
  removeUserCompletely,
  restoreBackup,
  runDiagnostics,
  runInstallation,
  saveFileDialog,
  selectFile,
} from '../api';
import type { DiagnosticResult, HookStatusResult, InstallProgress, SystemInfo } from '../api/types';
import { useToast } from '../components/Toast';

interface SystemViewProps {
  activeRepoPath: string;
  theme: 'dark' | 'light';
  onThemeChange: (t: 'dark' | 'light') => void;
  zoomLevel: number;
  onZoomIn: () => void;
  onZoomOut: () => void;
  onZoomReset: () => void;
  subTab?: 'general' | 'backup';
  onSubTabChange?: (tab: 'general' | 'backup') => void;
  onRefresh: () => Promise<void>;
}

const SHELL_SNIPPETS = [
  { name: 'PowerShell ($PROFILE)', code: '(& gitm prompt --install powershell | Out-String) | Invoke-Expression' },
  { name: 'Bash (~/.bashrc)', code: 'eval "$(gitm prompt --install bash)"' },
  { name: 'Zsh (~/.zshrc)', code: 'eval "$(gitm prompt --install zsh)"' },
];

export default function SystemView({
  activeRepoPath,
  theme,
  onThemeChange,
  zoomLevel,
  onZoomIn,
  onZoomOut,
  onZoomReset,
  subTab: controlledSubTab,
  onSubTabChange,
  onRefresh,
}: SystemViewProps) {
  const { toast } = useToast();
  const [localSubTab, setLocalSubTab] = useState<'general' | 'backup'>('general');
  const subTab = controlledSubTab || localSubTab;
  const setSubTab = (next: 'general' | 'backup') => {
    setLocalSubTab(next);
    onSubTabChange?.(next);
  };

  const [diags, setDiags] = useState<DiagnosticResult[]>([]);
  const [hookStatus, setHookStatus] = useState<HookStatusResult | null>(null);
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [installProg, setInstallProg] = useState<InstallProgress | null>(null);
  const [diagOpen, setDiagOpen] = useState(false);
  const [backupPass, setBackupPass] = useState('');
  const [wipeOpen, setWipeOpen] = useState(false);
  const [wipeConfirm, setWipeConfirm] = useState('');
  const [busy, setBusy] = useState(false);

  const loadAll = async () => {
    const [d, h, s] = await Promise.all([
      runDiagnostics().catch(() => []),
      getHookStatus(activeRepoPath).catch(() => null),
      getSystemInfo().catch(() => null),
    ]);
    setDiags(d);
    setHookStatus(h);
    setSysInfo(s);
  };

  useEffect(() => {
    loadAll();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeRepoPath]);

  const handleInstallCLI = async () => {
    try {
      await runInstallation('');
      const timer = window.setInterval(async () => {
        const p = await getInstallProgress();
        if (p) {
          setInstallProg(p);
          if (p.done || p.error) {
            window.clearInterval(timer);
            if (p.error) toast(p.error, 'error');
            else toast('CLI & shortcuts updated cleanly', 'success');
            await onRefresh();
            await loadAll();
          }
        }
      }, 300);
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const warnCount = diags.filter((d) => d.status !== 'pass').length;

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-3 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">Settings, Appearance &amp; CLI</h1>
          <p className="text-xs text-app-muted mt-0.5">
            Theme preferences, zoom, CLI &amp; pre-commit hooks, encrypted backups, and uninstaller.
          </p>
        </div>
        <button onClick={loadAll} className="btn-secondary shrink-0">
          <RefreshCw className="w-3.5 h-3.5" /> Refresh Status
        </button>
      </div>

      {/* Clean 2-Tab Switch */}
      <div className="inline-flex p-1 rounded-lg bg-app-chrome border border-app-border">
        {[
          ['general', 'Appearance & CLI'],
          ['backup', 'Backup & Uninstall'],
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

      {subTab === 'general' && (
        <div className="space-y-4">
          {/* Appearance & Zoom Card */}
          <div className="surface p-5 space-y-4">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
              <div className="space-y-2">
                <div className="text-xs font-semibold text-app-text">Color Theme</div>
                <p className="text-[11px] text-app-muted">
                  Switch between Midnight Slate Dark and Clean Daylight Light. Saved automatically.
                </p>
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
                    Midnight Dark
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
                    Clean Light
                  </button>
                </div>
              </div>

              <div className="space-y-2">
                <div className="text-xs font-semibold text-app-text">Interface Zoom</div>
                <p className="text-[11px] text-app-muted">
                  Use <span className="kbd">Ctrl+=</span> / <span className="kbd">Ctrl+-</span> / <span className="kbd">Ctrl+0</span> or adjust below.
                </p>
                <div className="flex items-center gap-2 pt-1">
                  <button type="button" onClick={onZoomOut} className="btn-secondary">
                    Smaller (-)
                  </button>
                  <button type="button" onClick={onZoomReset} className="btn-secondary font-mono min-w-[70px]">
                    {Math.round(zoomLevel * 100)}%
                  </button>
                  <button type="button" onClick={onZoomIn} className="btn-secondary">
                    Larger (+)
                  </button>
                </div>
              </div>
            </div>
          </div>

          {/* Hooks & CLI Setup */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div className="surface p-5 space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-app-text">Global Pre-Commit Guard</span>
                <span className={hookStatus?.globalInstalled ? 'pill-ok' : 'pill-muted'}>
                  {hookStatus?.globalInstalled ? 'Active' : 'Off'}
                </span>
              </div>
              <p className="text-xs text-app-muted">Blocks accidental commits using the wrong email globally.</p>
              <button
                onClick={async () => {
                  if (hookStatus?.globalInstalled) await removeHook('global', '');
                  else await installHook('global', '');
                  await loadAll();
                  await onRefresh();
                }}
                className={hookStatus?.globalInstalled ? 'btn-danger' : 'btn-primary'}
              >
                {hookStatus?.globalInstalled ? 'Disable Global Hook' : 'Enable Global Hook'}
              </button>
            </div>

            <div className="surface p-5 space-y-3">
              <div className="flex items-center justify-between">
                <span className="text-xs font-semibold text-app-text">Install `gitm` CLI &amp; PATH</span>
                <span className="pill-muted">{sysInfo?.os}/{sysInfo?.arch}</span>
              </div>
              <p className="text-xs text-app-muted">Registers <code className="font-mono">gitm</code> in your user PATH &amp; shortcuts cleanly.</p>
              <button onClick={handleInstallCLI} className="btn-secondary">
                Install / Repair CLI
              </button>
              {installProg && (
                <div className="text-[11px] font-mono text-app-muted">
                  {installProg.message} ({installProg.percent}%)
                </div>
              )}
            </div>
          </div>

          {/* Shell Snippets */}
          <div className="surface divide-y divide-app-border">
            {SHELL_SNIPPETS.map((s) => (
              <div key={s.name} className="px-4 py-2.5 flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="text-xs font-medium text-app-text">{s.name}</div>
                  <code className="text-[11px] font-mono text-app-muted truncate block">{s.code}</code>
                </div>
                <button
                  onClick={() => {
                    navigator.clipboard.writeText(s.code);
                    toast(`Copied ${s.name} prompt snippet`, 'success');
                  }}
                  className="btn-ghost shrink-0"
                >
                  <Copy className="w-3.5 h-3.5" /> Copy
                </button>
              </div>
            ))}
          </div>

          {/* Collapsible Advanced Doctor Diagnostics */}
          <div className="surface overflow-hidden">
            <button
              type="button"
              onClick={() => setDiagOpen((v) => !v)}
              className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-app-hover/50 transition-colors"
            >
              <div className="flex items-center gap-2 text-xs font-medium text-app-text">
                {diagOpen ? <ChevronDown className="w-4 h-4 text-app-muted" /> : <ChevronRight className="w-4 h-4 text-app-muted" />}
                <span>System Diagnostics (Doctor)</span>
                {warnCount > 0 && <span className="pill-warn">{warnCount} Items</span>}
              </div>
              <span className="text-[11px] text-app-dim">{diags.length} checks</span>
            </button>

            {diagOpen && (
              <div className="border-t border-app-border divide-y divide-app-border">
                {diags.map((d) => {
                  const Icon =
                    d.status === 'pass' ? CheckCircle2 : d.status === 'fail' ? XCircle : d.status === 'warn' ? AlertTriangle : Info;
                  const cls =
                    d.status === 'pass' ? 'text-emerald-500' : d.status === 'fail' ? 'text-red-500' : d.status === 'warn' ? 'text-amber-500' : 'text-sky-500';
                  return (
                    <div key={d.name} className="px-4 py-2.5 flex items-center justify-between gap-3">
                      <div className="flex items-start gap-2.5 min-w-0">
                        <Icon className={`w-4 h-4 shrink-0 mt-0.5 ${cls}`} />
                        <div className="min-w-0">
                          <div className="text-xs font-mono font-medium text-app-text">{d.name}</div>
                          <div className="text-xs text-app-muted truncate">{d.message}</div>
                        </div>
                      </div>
                      {d.canAutoFix && d.status !== 'pass' && (
                        <button
                          onClick={async () => {
                            await fixDiagnostic(d.name);
                            toast(`Auto-fixed ${d.name}`, 'success');
                            await loadAll();
                            await onRefresh();
                          }}
                          className="btn-primary py-1 text-[11px] shrink-0"
                        >
                          Auto-Fix
                        </button>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      {subTab === 'backup' && (
        <div className="space-y-4">
          <div className="surface p-5 space-y-4">
            <h2 className="text-sm font-semibold text-app-text">Encrypted Vault Backup &amp; Restore</h2>
            <div>
              <label className="field-label">Encryption / Decryption Passphrase</label>
              <input
                type="password"
                value={backupPass}
                onChange={(e) => setBackupPass(e.target.value)}
                placeholder="Passphrase for GMV2 AES-256-GCM archive"
                className="input font-mono"
              />
            </div>
            <div className="flex flex-wrap gap-2">
              <button
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    const out = await saveFileDialog('Save Vault Backup', 'gitmultiverse-backup.gmv2');
                    const res = await createBackup(out || '', backupPass, true);
                    toast(`Exported ${res.accountsCount} accounts -> ${res.path}`, 'success');
                  } catch (e) {
                    toast(String(e), 'error');
                  } finally {
                    setBusy(false);
                  }
                }}
                className="btn-primary"
              >
                <Download className="w-3.5 h-3.5" /> Export Backup
              </button>
              <button
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    const file = await selectFile('Select Backup File', '*.gmv2;*.json;*.enc');
                    if (!file) return;
                    const res = await restoreBackup(file, backupPass);
                    toast(`Restored ${res.accountsCount} accounts & ${res.rulesCount} rules`, 'success');
                    await onRefresh();
                  } catch (e) {
                    toast(String(e), 'error');
                  } finally {
                    setBusy(false);
                  }
                }}
                className="btn-secondary"
              >
                <Upload className="w-3.5 h-3.5" /> Restore Backup
              </button>
            </div>
          </div>

          {sysInfo && (
            <div className="surface p-4 grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs font-mono text-app-muted">
              <div className="truncate">Version: v{sysInfo.appVersion} ({sysInfo.os}/{sysInfo.arch})</div>
              <div className="truncate">{sysInfo.gitVersion}</div>
              <div className="truncate">Config: {sysInfo.configPath}</div>
              <div className="truncate">Vault DB: {sysInfo.databasePath}</div>
            </div>
          )}

          {/* Complete App Uninstaller Card */}
          <div className="surface p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <div className="text-xs font-semibold text-app-text">Uninstall GitMultiverse</div>
              <p className="text-xs text-app-muted mt-0.5">
                Opens the Uninstall Wizard to remove binaries, PATH, hooks, and shortcuts cleanly while keeping your repos safe.
              </p>
            </div>
            <button
              onClick={async () => {
                try {
                  await launchUninstallerAndQuit();
                } catch (e) {
                  toast(String(e), 'error');
                }
              }}
              className="btn-secondary shrink-0"
            >
              <LogOut className="w-3.5 h-3.5" /> Launch Uninstaller
            </button>
          </div>

          <div className="surface p-5 border-red-500/30 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <div className="text-xs font-semibold text-red-500">Wipe GitMultiverse Vault From Device</div>
              <p className="text-xs text-app-muted mt-0.5">
                Deletes accounts, encrypted PATs, SSH keys, and cached OS logins without touching your repositories.
              </p>
            </div>
            <button onClick={() => setWipeOpen(true)} className="btn-danger shrink-0">
              <Trash2 className="w-3.5 h-3.5" /> Wipe Device Vault
            </button>
          </div>
        </div>
      )}

      <Modal open={wipeOpen} onClose={() => setWipeOpen(false)} title="Confirm Device Reset">
        <div className="space-y-3">
          <p className="text-xs text-app-muted">
            Type <strong className="font-mono text-red-500">DELETE</strong> to confirm removing all GitMultiverse vault profiles &amp; cached logins. Local Git repositories remain untouched.
          </p>
          <input value={wipeConfirm} onChange={(e) => setWipeConfirm(e.target.value)} placeholder="Type DELETE" className="input font-mono" />
          <div className="flex justify-end gap-2 pt-2">
            <button onClick={() => setWipeOpen(false)} className="btn-ghost">Cancel</button>
            <button
              disabled={wipeConfirm !== 'DELETE'}
              onClick={async () => {
                await removeUserCompletely();
                setWipeOpen(false);
                setWipeConfirm('');
                toast('Removed all GitMultiverse profiles & credentials', 'info');
                await onRefresh();
              }}
              className="btn-danger"
            >
              Permanently Wipe
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
