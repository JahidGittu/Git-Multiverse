import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  Info,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Upload,
  Wrench,
  XCircle,
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  createBackup,
  fixDiagnostic,
  getHookStatus,
  installHook,
  removeHook,
  removeUserCompletely,
  restoreBackup,
  runDiagnostics,
  saveFileDialog,
  selectFile,
} from '../api';
import type { DiagnosticResult, HookStatusResult } from '../api/types';
import { useToast } from '../components/Toast';

interface GuardHealthViewProps {
  activeRepoPath: string;
  onRefresh: () => Promise<void>;
}

export default function GuardHealthView({ activeRepoPath, onRefresh }: GuardHealthViewProps) {
  const { toast } = useToast();
  const [diags, setDiags] = useState<DiagnosticResult[]>([]);
  const [hookStatus, setHookStatus] = useState<HookStatusResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [fixingAll, setFixingAll] = useState(false);
  const [backupPass, setBackupPass] = useState('');
  const [busy, setBusy] = useState(false);
  const [wipeOpen, setWipeOpen] = useState(false);
  const [wipeConfirm, setWipeConfirm] = useState('');

  const loadAll = async () => {
    setLoading(true);
    try {
      const [d, h] = await Promise.all([
        runDiagnostics().catch(() => []),
        getHookStatus(activeRepoPath).catch(() => null),
      ]);
      setDiags(d);
      setHookStatus(h);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadAll();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeRepoPath]);

  const passCount = diags.filter((d) => d.status === 'pass').length;
  const fixable = diags.filter((d) => d.canAutoFix && d.status !== 'pass');

  const handleAutoFixAll = async () => {
    if (fixable.length === 0) return;
    setFixingAll(true);
    try {
      let fixed = 0;
      const errors: string[] = [];
      for (const item of fixable) {
        try {
          await fixDiagnostic(item.name);
          fixed += 1;
        } catch (err) {
          errors.push(`${item.name}: ${String(err)}`);
        }
      }
      if (errors.length === 0) {
        toast(`Fixed ${fixed} environment item(s)`, 'success');
      } else if (fixed > 0) {
        toast(`Fixed ${fixed} item(s); skipped: ${errors[0]}`, 'warning');
      } else {
        toast(errors[0], 'error');
      }
      await loadAll();
      await onRefresh();
    } finally {
      setFixingAll(false);
    }
  };

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">
            Commit Blocker, Health Check &amp; Backup
          </h1>
          <p className="text-xs text-app-muted mt-0.5">
            Block wrong-email commits everywhere, check your setup health, and save a backup for moving to a new computer.
          </p>
        </div>
        <button onClick={loadAll} disabled={loading} className="btn-secondary shrink-0">
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          Re-Check Health
        </button>
      </div>

      {/* Top Safeguards Row */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div className="surface p-5 space-y-3 flex flex-col justify-between">
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-app-accent-soft" />
                Wrong-Email Commit Blocker
              </span>
              <span className={hookStatus?.globalInstalled ? 'pill-ok' : 'pill-warn'}>
                {hookStatus?.globalInstalled ? 'Active' : 'Off'}
              </span>
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Automatically checks <code className="font-mono">user.email</code> before every Git commit across all your projects and stops commits with the wrong email.
            </p>
          </div>
          <div className="flex items-center justify-between gap-2 pt-1">
            <button
              onClick={async () => {
                try {
                  if (hookStatus?.globalInstalled) await removeHook('global', '');
                  else await installHook('global', '');
                  toast(
                    hookStatus?.globalInstalled
                      ? 'Wrong-email commit blocker turned off'
                      : 'Wrong-email commit blocker turned on',
                    'success'
                  );
                  await loadAll();
                  await onRefresh();
                } catch (err) {
                  toast(String(err), 'error');
                }
              }}
              className={hookStatus?.globalInstalled ? 'btn-danger' : 'btn-primary'}
            >
              {hookStatus?.globalInstalled ? 'Turn Off Blocker' : 'Turn On Blocker'}
            </button>
            <span className="text-[10px] font-mono text-app-dim">gitm hook install --global</span>
          </div>
        </div>

        <div className="surface p-5 space-y-3 flex flex-col justify-between">
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text">Setup Checkup</span>
              {loading && diags.length === 0 ? (
                <span className="pill-muted">Checking...</span>
              ) : (
                <span className={fixable.length === 0 ? 'pill-ok' : 'pill-warn'}>
                  {passCount} / {diags.length} Passing
                </span>
              )}
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              {loading && diags.length === 0
                ? 'Checking Git, separate push logins, terminal commands, and saved data...'
                : fixable.length === 0
                ? 'Git, separate push logins, terminal command, and saved data all look good.'
                : `${fixable.length} item(s) can be fixed automatically with one click.`}
            </p>
          </div>
          <div className="flex items-center justify-between gap-2 pt-1">
            <button
              disabled={loading || fixingAll || fixable.length === 0}
              onClick={handleAutoFixAll}
              className="btn-primary"
            >
              <Wrench className="w-3.5 h-3.5" />
              {fixingAll
                ? 'Fixing...'
                : loading && diags.length === 0
                ? 'Checking...'
                : fixable.length > 0
                ? `Auto-Fix (${fixable.length})`
                : 'All Healthy'}
            </button>
            <span className="text-[10px] font-mono text-app-dim">gitm doctor</span>
          </div>
        </div>
      </div>

      {/* Live Diagnostics List */}
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex items-center justify-between">
          <span className="text-xs font-semibold text-app-text">
            Setup Checks ({diags.length})
          </span>
          <span className="text-[11px] font-mono text-app-dim">gitm doctor</span>
        </div>

        <div className="divide-y divide-app-border">
          {diags.length === 0 ? (
            <div className="p-6 text-center text-xs text-app-dim">Checking your setup...</div>
          ) : (
            diags.map((d) => {
              const Icon =
                d.status === 'pass'
                  ? CheckCircle2
                  : d.status === 'fail'
                  ? XCircle
                  : d.status === 'warn'
                  ? AlertTriangle
                  : Info;
              const cls =
                d.status === 'pass'
                  ? 'text-app-ok'
                  : d.status === 'fail'
                  ? 'text-app-err'
                  : d.status === 'warn'
                  ? 'text-app-warn'
                  : 'text-app-accent-soft';
              return (
                <div key={d.name} className="px-4 py-2.5 flex items-center justify-between gap-3">
                  <div className="flex items-start gap-2.5 min-w-0">
                    <Icon className={`w-4 h-4 shrink-0 mt-0.5 ${cls}`} />
                    <div className="min-w-0">
                      <div className="text-xs font-mono font-medium text-app-text">{d.name}</div>
                      <div className="text-xs text-app-muted break-words">{d.message}</div>
                    </div>
                  </div>
                  {d.canAutoFix && d.status !== 'pass' ? (
                    <button
                      onClick={async () => {
                        try {
                          await fixDiagnostic(d.name);
                          toast(`Auto-fixed ${d.name}`, 'success');
                          await loadAll();
                          await onRefresh();
                        } catch (err) {
                          toast(String(err), 'error');
                        }
                      }}
                      className="btn-primary py-1 text-[11px] shrink-0"
                    >
                      Auto-Fix
                    </button>
                  ) : (
                    <span className={d.status === 'pass' ? 'pill-ok' : 'pill-muted'}>
                      {d.status}
                    </span>
                  )}
                </div>
              );
            })
          )}
        </div>
      </div>

      {/* Encrypted Vault Backup & PC Migration */}
      <div className="surface p-5 space-y-4">
        <div className="flex items-center justify-between flex-wrap gap-2">
          <div>
            <h2 className="text-sm font-semibold text-app-text">
              Save &amp; Restore Backup (New PC)
            </h2>
            <p className="text-xs text-app-muted mt-0.5">
              Save your accounts, access tokens, SSH keys, and folder rules into one password-protected backup file for moving to another computer.
            </p>
          </div>
          <span className="text-[10px] font-mono text-app-dim">gitm backup / restore</span>
        </div>

        <div>
          <label className="field-label">Backup Password (required to protect tokens &amp; SSH keys)</label>
          <input
            type="password"
            value={backupPass}
            onChange={(e) => setBackupPass(e.target.value)}
            placeholder="Strong password to lock/unlock your .gmv2 backup file"
            className="input font-mono"
          />
        </div>

        <div className="flex flex-wrap gap-2">
          <button
            disabled={busy}
            onClick={async () => {
              if (!backupPass.trim()) {
                toast('Enter a backup password first so your tokens and SSH keys stay encrypted.', 'warning');
                return;
              }
              setBusy(true);
              try {
                const out = await saveFileDialog('Save Vault Backup', 'gitmultiverse-backup.gmv2');
                if (!out) return;
                const includeSecrets = Boolean(backupPass.trim());
                const res = await createBackup(out, backupPass.trim(), includeSecrets);
                toast(
                  includeSecrets
                    ? `Exported encrypted backup (${res.accountsCount} account(s)) -> ${res.path}`
                    : `Exported ${res.accountsCount} profile(s) & rules (add a password to also include tokens/SSH keys) -> ${res.path}`,
                  'success'
                );
              } catch (e) {
                toast(String(e), 'error');
              } finally {
                setBusy(false);
              }
            }}
            className="btn-primary"
          >
            <Download className="w-3.5 h-3.5" /> Save Backup File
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

      {/* Wipe Device Vault */}
      <div className="surface p-5 border-app-err/30 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <div className="text-xs font-semibold text-app-err">Clear All Saved App Data</div>
          <p className="text-xs text-app-muted mt-0.5">
            Removes saved accounts, tokens, SSH entries, and cached Windows logins from this app without touching your projects or code.
          </p>
        </div>
        <button onClick={() => setWipeOpen(true)} className="btn-danger shrink-0">
          <Trash2 className="w-3.5 h-3.5" /> Clear App Data
        </button>
      </div>

      <Modal open={wipeOpen} onClose={() => setWipeOpen(false)} title="Confirm Clear App Data">
        <div className="space-y-3">
          <p className="text-xs text-app-muted">
            Type <strong className="font-mono text-app-err">DELETE</strong> to confirm removing all saved accounts and logins from GitMultiverse. Your code and project folders will stay untouched.
          </p>
          <input value={wipeConfirm} onChange={(e) => setWipeConfirm(e.target.value)} placeholder="Type DELETE" className="input font-mono" />
          <div className="flex justify-end gap-2 pt-2">
            <button onClick={() => setWipeOpen(false)} className="btn-ghost">Cancel</button>
            <button
              disabled={wipeConfirm !== 'DELETE'}
              onClick={async () => {
                try {
                  await removeUserCompletely();
                  setWipeOpen(false);
                  setWipeConfirm('');
                  toast('Removed all GitMultiverse profiles & credentials', 'info');
                  await onRefresh();
                } catch (err) {
                  toast(String(err), 'error');
                }
              }}
              className="btn-danger"
            >
              Delete Everything Saved
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
