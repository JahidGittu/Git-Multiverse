import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  Info,
  Loader2,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Upload,
  Wrench,
  XCircle,
} from 'lucide-react';
import Modal from '../components/Modal';
import ConfigPreviewModal from '../components/ConfigPreviewModal';
import StatusPill from '../components/StatusPill';
import {
  createBackup,
  fixDiagnostic,
  getHookStatus,
  installHook,
  previewConfigAction,
  removeHook,
  removeUserCompletelyWithOptions,
  restoreBackup,
  runDiagnostics,
  saveFileDialog,
  selectFile,
} from '../api';
import type { ConfigPreviewResult, DiagnosticResult, HookStatusResult } from '../api/types';
import { useToast } from '../components/Toast';

export type GuardHealthMode = 'full' | 'security' | 'diagnostics' | 'backup';

interface GuardHealthViewProps {
  activeRepoPath: string;
  onRefresh: () => Promise<void>;
  embedded?: boolean;
  mode?: GuardHealthMode;
}

export default function GuardHealthView({
  activeRepoPath,
  onRefresh,
  embedded = false,
  mode = 'full',
}: GuardHealthViewProps) {
  const { toast } = useToast();
  const [diags, setDiags] = useState<DiagnosticResult[]>([]);
  const [hookStatus, setHookStatus] = useState<HookStatusResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [fixingAll, setFixingAll] = useState(false);

  // Backup Export/Restore Modals (file picked FIRST on restore -> password modal AFTER!)
  const [exportPass, setExportPass] = useState('');
  const [exportIncludeSecrets, setExportIncludeSecrets] = useState(true);
  const [restoreFile, setRestoreFile] = useState('');
  const [restorePass, setRestorePass] = useState('');
  const [busyAction, setBusyAction] = useState('');

  // Clear App Data modal
  const [wipeOpen, setWipeOpen] = useState(false);
  const [wipeConfirm, setWipeConfirm] = useState('');
  const [revertGitConfigOnWipe, setRevertGitConfigOnWipe] = useState(true);

  const [previewReq, setPreviewReq] = useState<{
    preview: ConfigPreviewResult;
    onApply: () => Promise<void>;
  } | null>(null);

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

  const handleToggleGlobalGuard = async () => {
    const turningOn = !hookStatus?.globalInstalled;
    try {
      const preview = await previewConfigAction(
        '',
        'email-guard-global',
        '',
        turningOn ? 'on' : 'off'
      );
      setPreviewReq({
        preview,
        onApply: async () => {
          setBusyAction('guard-global');
          try {
            if (turningOn) {
              await installHook('global', '');
              toast('Global Email Guard enabled', 'success');
            } else {
              await removeHook('global', '');
              toast('Global Email Guard turned off', 'info');
            }
            await loadAll();
            await onRefresh();
          } finally {
            setBusyAction('');
          }
        },
      });
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const handlePickRestoreFile = async () => {
    try {
      const file = await selectFile('Select GitMultiverse Backup (.gmv2)', '*.gmv2;*.json;*.enc');
      if (!file) return;
      setRestorePass('');
      setRestoreFile(file);
    } catch (e) {
      toast(String(e), 'error');
    }
  };

  const handleConfirmRestore = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!restoreFile) return;
    setBusyAction('restore');
    try {
      const res = await restoreBackup(restoreFile, restorePass);
      toast(
        `Restored ${res.accountsCount} account(s), ${res.sshKeysCount} SSH key(s) & ${res.rulesCount} folder rule(s).`,
        'success'
      );
      setRestoreFile('');
      setRestorePass('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction('');
    }
  };

  return (
    <div className={embedded ? 'space-y-4' : 'px-6 py-5 max-w-5xl mx-auto space-y-5'}>
      {!embedded && (
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
          <div>
            <h1 className="text-lg font-semibold text-app-text tracking-tight">
              Health Check &amp; Vault Backup
            </h1>
            <p className="text-xs text-app-muted mt-0.5">
              Enable global commit-email protection, verify environment health, and export or restore your vault.
            </p>
          </div>
          <button type="button" onClick={loadAll} disabled={loading} className="btn-secondary shrink-0">
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            Re-Check Health
          </button>
        </div>
      )}

      {/* Global Email Guard */}
      {(mode === 'full' || mode === 'security') && (
      <div className="surface p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="space-y-1 min-w-0">
          <div className="flex items-center gap-2 flex-wrap">
            <ShieldCheck className="w-4 h-4 text-app-accent-soft shrink-0" />
            <span className="text-xs font-semibold text-app-text">Email Guard (Global)</span>
            <StatusPill
              tone={hookStatus?.globalInstalled ? 'ok' : 'muted'}
              label={hookStatus?.globalInstalled ? 'On' : 'Off'}
            />
          </div>
          <p className="text-xs text-app-muted leading-relaxed">
            Checks <code className="font-mono text-app-text">user.email</code> before every <code className="font-mono text-app-text">git commit</code> across repositories via <code className="font-mono">core.hooksPath</code>.
          </p>
        </div>
        <button
          type="button"
          disabled={busyAction === 'guard-global'}
          onClick={handleToggleGlobalGuard}
          className={hookStatus?.globalInstalled ? 'btn-secondary shrink-0' : 'btn-primary shrink-0'}
        >
          {busyAction === 'guard-global' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
          {hookStatus?.globalInstalled ? 'Turn Off' : 'Turn On'}
        </button>
      </div>
      )}

      {/* Unified System Health Check (gitm doctor) */}
      {(mode === 'full' || mode === 'diagnostics') && (
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 flex-wrap">
            <span className="text-xs font-semibold text-app-text">
              System Health Check ({diags.length})
            </span>
            {loading && diags.length === 0 ? (
              <StatusPill tone="muted" label="Checking..." />
            ) : (
              <StatusPill
                tone={fixable.length === 0 ? 'ok' : 'warn'}
                label={`${passCount} / ${diags.length} Passing`}
              />
            )}
          </div>
          <div className="flex items-center gap-2">
            {fixable.length > 0 && (
              <button
                type="button"
                disabled={loading || fixingAll}
                onClick={handleAutoFixAll}
                className="btn-primary py-1"
              >
                {fixingAll ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Wrench className="w-3.5 h-3.5" />}
                {fixingAll ? 'Fixing...' : `Auto-Fix (${fixable.length})`}
              </button>
            )}
            <button type="button" onClick={loadAll} disabled={loading} className="btn-secondary py-1">
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              Re-Check
            </button>
          </div>
        </div>

        <div className="divide-y divide-app-border">
          {loading && diags.length === 0 ? (
            <div className="p-6 text-center text-xs text-app-muted">Checking Git, PATH, credentials &amp; vault...</div>
          ) : diags.length === 0 ? (
            <div className="p-6 text-center text-xs text-app-dim">No health checks reported.</div>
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
              const tone =
                d.status === 'pass'
                  ? 'ok'
                  : d.status === 'fail'
                  ? 'critical'
                  : d.status === 'warn'
                  ? 'warn'
                  : 'info';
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
                      type="button"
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
                      className="btn-primary py-1 shrink-0"
                    >
                      Auto-Fix
                    </button>
                  ) : (
                    <StatusPill tone={tone} withIcon={false} label={d.status.toUpperCase()} />
                  )}
                </div>
              );
            })
          )}
        </div>
      </div>
      )}

      {/* Encrypted Vault Backup & PC Migration */}
      {(mode === 'full' || mode === 'backup') && (
      <>
      <div className="surface p-5 space-y-4">
        <div className="flex items-center justify-between flex-wrap gap-2">
          <div>
            <h2 className="text-sm font-semibold text-app-text">
              Encrypted Vault Backup &amp; Migration (.gmv2)
            </h2>
            <p className="text-xs text-app-muted mt-0.5">
              Exports profiles, rules, and (when encrypted) PAT tokens + SSH keys. Restoring merges missing entries and expands <code className="font-mono">~/</code> folder rules onto the new PC.
            </p>
          </div>
          <span className="text-[11px] font-mono text-app-dim">gitm backup / restore</span>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 items-end">
          <div className="space-y-2">
            <label className="field-label">Export Encryption Password</label>
            <input
              type="password"
              value={exportPass}
              onChange={(e) => setExportPass(e.target.value)}
              placeholder="Required when including tokens & SSH keys"
              className="input font-mono"
            />
            <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer">
              <input
                type="checkbox"
                checked={exportIncludeSecrets}
                onChange={(e) => setExportIncludeSecrets(e.target.checked)}
              />
              <span>Include encrypted PAT tokens &amp; SSH private keys</span>
            </label>
          </div>

          <div className="flex flex-wrap items-center gap-2 md:justify-end">
            <button
              type="button"
              disabled={busyAction === 'export'}
              onClick={async () => {
                if (exportIncludeSecrets && !exportPass.trim()) {
                  toast('Enter a backup password to encrypt your tokens and SSH keys.', 'warning');
                  return;
                }
                setBusyAction('export');
                try {
                  const out = await saveFileDialog(
                    'Export Vault Backup',
                    exportIncludeSecrets ? 'gitmultiverse-backup.gmv2' : 'gitmultiverse-profiles.json'
                  );
                  if (!out) return;
                  const res = await createBackup(out, exportPass.trim(), exportIncludeSecrets);
                  toast(`Exported backup (${res.accountsCount} accounts) -> ${res.path}`, 'success');
                  setExportPass('');
                } catch (e) {
                  toast(String(e), 'error');
                } finally {
                  setBusyAction('');
                }
              }}
              className="btn-primary"
            >
              {busyAction === 'export' ? (
                <Loader2 className="w-3.5 h-3.5 animate-spin" />
              ) : (
                <Download className="w-3.5 h-3.5" />
              )}
              {busyAction === 'export' ? 'Saving...' : 'Export Vault (.gmv2)'}
            </button>

            <button
              type="button"
              disabled={Boolean(busyAction)}
              onClick={handlePickRestoreFile}
              className="btn-secondary"
            >
              <Upload className="w-3.5 h-3.5" />
              Import Vault (.gmv2)...
            </button>
          </div>
        </div>
      </div>

      {/* Clear App Data */}
      <div className="surface p-5 border-app-err/30 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <div className="text-xs font-semibold text-app-err">Clear All Saved App Data</div>
          <p className="text-xs text-app-muted mt-0.5">
            Clears profiles, tokens, and app keys from GitMultiverse without touching your project folders.
          </p>
        </div>
        <button type="button" onClick={() => setWipeOpen(true)} className="btn-danger shrink-0">
          <Trash2 className="w-3.5 h-3.5" /> Clear App Data
        </button>
      </div>
      </>
      )}

      {/* Unlock Backup File Modal (Opened AFTER selecting file!) */}
      <Modal
        open={Boolean(restoreFile)}
        onClose={() => setRestoreFile('')}
        title="Unlock & Import Backup Vault"
        width="max-w-md"
      >
        <form onSubmit={handleConfirmRestore} className="space-y-3 text-xs">
          <div className="p-2.5 rounded bg-app-input border border-app-border font-mono text-app-text break-all">
            {restoreFile}
          </div>
          <p className="text-app-muted">
            Restores missing accounts, PATs, SSH keys (writes key files to <code className="font-mono">~/.ssh/</code>), and expands portable <code className="font-mono">~/</code> folder rules.
          </p>
          <div>
            <label className="field-label">Backup Password (leave empty only for plaintext JSON)</label>
            <input
              type="password"
              value={restorePass}
              onChange={(e) => setRestorePass(e.target.value)}
              placeholder="Enter backup password"
              className="input font-mono"
            />
          </div>
          <div className="flex justify-end gap-2 pt-2 border-t border-app-border">
            <button type="button" onClick={() => setRestoreFile('')} className="btn-secondary">
              Cancel
            </button>
            <button type="submit" disabled={busyAction === 'restore'} className="btn-primary">
              {busyAction === 'restore' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              {busyAction === 'restore' ? 'Restoring...' : 'Restore Backup'}
            </button>
          </div>
        </form>
      </Modal>

      {/* Clear App Data Modal with Explicit Git/SSH Cleanup Checkbox */}
      <Modal
        open={wipeOpen}
        onClose={() => {
          setWipeOpen(false);
          setWipeConfirm('');
        }}
        title="Confirm Clear App Data"
      >
        <div className="space-y-3 text-xs">
          <p className="text-app-muted leading-relaxed">
            Type <strong className="font-mono text-app-err">DELETE</strong> to wipe all saved accounts and encrypted tokens from GitMultiverse. Your code repositories stay untouched.
          </p>
          <label className="flex items-start gap-2.5 p-2.5 rounded bg-app-input border border-app-border cursor-pointer">
            <input
              type="checkbox"
              checked={revertGitConfigOnWipe}
              onChange={(e) => setRevertGitConfigOnWipe(e.target.checked)}
              className="mt-0.5"
            />
            <div>
              <div className="font-medium text-app-text">Also revert GitMultiverse Git &amp; SSH config changes</div>
              <div className="text-app-dim">Removes global hooks, <code className="font-mono">!gitm credential</code>, managed SSH host blocks, and folder rules.</div>
            </div>
          </label>
          <input
            value={wipeConfirm}
            onChange={(e) => setWipeConfirm(e.target.value)}
            placeholder="Type DELETE"
            className="input font-mono"
          />
          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={() => {
                setWipeOpen(false);
                setWipeConfirm('');
              }}
              className="btn-secondary"
            >
              Cancel
            </button>
            <button
              type="button"
              disabled={wipeConfirm !== 'DELETE' || busyAction === 'wipe'}
              onClick={async () => {
                setBusyAction('wipe');
                try {
                  await removeUserCompletelyWithOptions(revertGitConfigOnWipe);
                  setWipeOpen(false);
                  setWipeConfirm('');
                  toast('Cleared saved GitMultiverse vault data', 'info');
                  await onRefresh();
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusyAction('');
                }
              }}
              className="btn-danger"
            >
              {busyAction === 'wipe' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Delete Saved Data
            </button>
          </div>
        </div>
      </Modal>

      <ConfigPreviewModal
        preview={previewReq?.preview || null}
        busy={busyAction === 'guard-global'}
        onClose={() => setPreviewReq(null)}
        onConfirm={async () => {
          const fn = previewReq?.onApply;
          setPreviewReq(null);
          if (fn) await fn();
        }}
      />
    </div>
  );
}
