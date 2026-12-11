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
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  createBackup,
  fixDiagnostic,
  getHookStatus,
  getInstallProgress,
  getSystemInfo,
  installHook,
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
  subTab?: 'doctor' | 'hooks' | 'backup';
  onSubTabChange?: (tab: 'doctor' | 'hooks' | 'backup') => void;
  onRefresh: () => Promise<void>;
}

const SHELL_SNIPPETS = [
  { name: 'PowerShell', code: 'gitm prompt --install powershell | Invoke-Expression' },
  { name: 'Bash (~/.bashrc)', code: 'eval "$(gitm prompt --install bash)"' },
  { name: 'Zsh (~/.zshrc)', code: 'eval "$(gitm prompt --install zsh)"' },
];

export default function SystemView({
  activeRepoPath,
  subTab: controlledSubTab,
  onSubTabChange,
  onRefresh,
}: SystemViewProps) {
  const { toast } = useToast();
  const [localSubTab, setLocalSubTab] = useState<'doctor' | 'hooks' | 'backup'>('doctor');
  const subTab = controlledSubTab || localSubTab;
  const setSubTab = (next: 'doctor' | 'hooks' | 'backup') => {
    setLocalSubTab(next);
    onSubTabChange?.(next);
  };

  const [diags, setDiags] = useState<DiagnosticResult[]>([]);
  const [hookStatus, setHookStatus] = useState<HookStatusResult | null>(null);
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [installProg, setInstallProg] = useState<InstallProgress | null>(null);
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
            else toast('CLI setup completed cleanly', 'success');
            await onRefresh();
            await loadAll();
          }
        }
      }, 300);
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  return (
    <div className="px-6 py-5 max-w-6xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-app-text tracking-tight">Environment, CLI & Backup</h1>
          <p className="text-xs text-app-muted mt-1">
            Health diagnostics, pre-commit guards, PATH/CLI setup, and PBKDF2 encrypted vault backups.
          </p>
        </div>
        <button onClick={loadAll} className="btn-secondary shrink-0">
          <RefreshCw className="w-3.5 h-3.5" /> Re-check System
        </button>
      </div>

      {/* Segmented Switch */}
      <div className="inline-flex p-1 rounded-lg bg-app-sidebar border border-app-border">
        {[
          ['doctor', 'Environment Doctor'],
          ['hooks', 'Hooks & CLI Setup'],
          ['backup', 'Backup & Device Reset'],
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

      {subTab === 'doctor' && (
        <div className="surface divide-y divide-app-border">
          {diags.map((d) => {
            const Icon =
              d.status === 'pass' ? CheckCircle2 : d.status === 'fail' ? XCircle : d.status === 'warn' ? AlertTriangle : Info;
            const cls =
              d.status === 'pass' ? 'text-emerald-400' : d.status === 'fail' ? 'text-red-400' : d.status === 'warn' ? 'text-amber-400' : 'text-sky-400';
            return (
              <div key={d.name} className="px-4 py-3 flex items-center justify-between gap-3">
                <div className="flex items-start gap-3 min-w-0">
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
                    className="btn-primary py-1.5 shrink-0"
                  >
                    Auto-Fix
                  </button>
                )}
              </div>
            );
          })}
        </div>
      )}

      {subTab === 'hooks' && (
        <div className="space-y-5">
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
                <span className="text-xs font-semibold text-app-text">Install `gitm` CLI & PATH</span>
                <span className="pill-muted">{sysInfo?.os}/{sysInfo?.arch}</span>
              </div>
              <p className="text-xs text-app-muted">Adds CLI binaries into user space without UAC or `git.exe` hijacking.</p>
              <button onClick={handleInstallCLI} className="btn-secondary">
                Run Environment Setup
              </button>
              {installProg && (
                <div className="text-[11px] font-mono text-app-muted">
                  {installProg.message} ({installProg.percent}%)
                </div>
              )}
            </div>
          </div>

          <div className="surface divide-y divide-app-border">
            {SHELL_SNIPPETS.map((s) => (
              <div key={s.name} className="px-4 py-3 flex items-center justify-between gap-3">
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
        </div>
      )}

      {subTab === 'backup' && (
        <div className="space-y-5">
          <div className="surface p-5 space-y-4">
            <h2 className="text-sm font-semibold text-app-text">Encrypted Vault Backup & Restore</h2>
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

          <div className="surface p-5 border-red-500/25 bg-red-500/5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <div className="text-xs font-semibold text-red-300">Wipe GitMultiverse Vault From Device</div>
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
            Type <strong className="font-mono text-red-300">DELETE</strong> to confirm removing all GitMultiverse vault profiles & cached logins. Local Git repositories remain untouched.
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
