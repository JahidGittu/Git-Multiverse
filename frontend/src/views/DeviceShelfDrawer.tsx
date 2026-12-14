import { useCallback, useEffect, useState } from 'react';
import {
  Download,
  FolderOpen,
  Laptop,
  Loader2,
  PackageOpen,
  Radio,
  RefreshCw,
  Send,
  Shield,
  Wifi,
  WifiOff,
} from 'lucide-react';
import Modal from '../components/Modal';
import StatusPill from '../components/StatusPill';
import {
  exportRepoShelfBundle,
  getSyncConfig,
  importRepoShelfBundle,
  listPairedDevices,
  listSyncFolderSnapshots,
  pairLANDevice,
  saveFileDialog,
  saveSyncConfig,
  selectDirectory,
  selectFile,
  sendSmartSync,
  startLANReceiveSession,
  stopLANReceiveSession,
} from '../api';
import type {
  FolderSnapshotSummary,
  LANReceiveStatus,
  PairedDevice,
  SyncConfig,
  SyncRoutingPolicy,
} from '../api/types';
import { useToast } from '../components/Toast';

interface DeviceShelfDrawerProps {
  open: boolean;
  onClose: () => void;
  activeRepoPath: string;
  onImportedRepo: (repoDir: string) => Promise<void>;
}

export default function DeviceShelfDrawer({
  open,
  onClose,
  activeRepoPath,
  onImportedRepo,
}: DeviceShelfDrawerProps) {
  const { toast } = useToast();
  const [syncCfg, setSyncCfg] = useState<SyncConfig>({ policy: 'paused', syncFolder: '' });
  const [devices, setDevices] = useState<PairedDevice[]>([]);
  const [inbox, setInbox] = useState<FolderSnapshotSummary[]>([]);
  const [lanStatus, setLanStatus] = useState<LANReceiveStatus | null>(null);
  const [passphrase, setPassphrase] = useState('');
  const [includeEnv, setIncludeEnv] = useState(false);
  const [pairAddr, setPairAddr] = useState('');
  const [pairPin, setPairPin] = useState('');
  const [busy, setBusy] = useState('');
  const [pendingPreview, setPendingPreview] = useState<{
    file: string;
    dest: string;
    result: import('../api/types').ShelfImportResult;
  } | null>(null);

  const loadAll = useCallback(async () => {
    try {
      const [cfg, devs, snaps] = await Promise.all([
        getSyncConfig(),
        listPairedDevices(),
        listSyncFolderSnapshots().catch(() => []),
      ]);
      setSyncCfg(cfg);
      setDevices(devs);
      setInbox(snaps);
    } catch {
      // ignore offline preview errors
    }
  }, []);

  useEffect(() => {
    if (open) void loadAll();
  }, [open, loadAll]);

  const updatePolicy = async (policy: SyncRoutingPolicy, folder = syncCfg.syncFolder || '') => {
    setBusy('policy');
    try {
      const next = { policy, syncFolder: folder };
      await saveSyncConfig(next);
      setSyncCfg(next);
      setInbox(await listSyncFolderSnapshots().catch(() => []));
      toast(`Sync policy set to ${policy}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy('');
    }
  };

  return (
    <Modal open={open} onClose={onClose} title="Device Shelf & Smart Handoff (.git Only)" width="max-w-2xl">
      <div className="space-y-4 text-xs">
        {/* Adaptive Routing Policy */}
        <div className="surface p-3.5 space-y-2.5">
          <div className="flex items-center justify-between gap-2">
            <span className="font-semibold text-app-text flex items-center gap-2">
              <Shield className="w-3.5 h-3.5 text-app-accent-soft" />
              Adaptive Sync Policy
            </span>
            <StatusPill
              tone={
                syncCfg.policy === 'paused'
                  ? 'muted'
                  : syncCfg.policy === 'lan-only'
                    ? 'ok'
                    : 'info'
              }
              label={syncCfg.policy === 'lan-only' ? 'Strict NDA (LAN Only)' : syncCfg.policy}
            />
          </div>
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-1.5">
            {(
              [
                ['paused', 'Paused (Manual)'],
                ['auto', 'Auto (LAN First)'],
                ['lan-only', 'LAN Only (NDA)'],
                ['folder', 'Sync Folder'],
              ] as const
            ).map(([val, lbl]) => (
              <button
                key={val}
                type="button"
                disabled={Boolean(busy)}
                onClick={() => void updatePolicy(val)}
                className={`px-2.5 py-1.5 rounded border text-xs font-medium transition-colors ${
                  syncCfg.policy === val
                    ? 'bg-app-selected text-app-selected-text border-app-accent/60'
                    : 'bg-app-input text-app-muted border-app-border hover:text-app-text'
                }`}
              >
                {lbl}
              </button>
            ))}
          </div>

          <div className="flex items-center gap-2 pt-1">
            <input
              type="text"
              readOnly
              value={syncCfg.syncFolder || ''}
              placeholder="Optional cloud sync folder (OneDrive / Google Drive / Syncthing)"
              className="input flex-1 py-1 font-mono text-xs"
            />
            <button
              type="button"
              disabled={Boolean(busy)}
              onClick={async () => {
                const dir = await selectDirectory('Choose Local Cloud Sync Folder');
                if (dir) await updatePolicy(syncCfg.policy === 'paused' ? 'auto' : syncCfg.policy, dir);
              }}
              className="btn-secondary py-1 shrink-0"
            >
              <FolderOpen className="w-3.5 h-3.5" />
              Browse
            </button>
          </div>
        </div>

        {/* Manual & Smart Actions for Active Repo */}
        <div className="surface p-3.5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="font-semibold text-app-text">
                {activeRepoPath ? `Selected Repo: ${activeRepoPath.split(/[\\/]/).pop()}` : 'Import / Receive Ready'}
              </div>
              <p className="text-[11px] text-app-dim">
                Encrypted `.gmshelf` transfers exclude raw `.env` unless &ldquo;Encrypted .env pocket&rdquo; is enabled.
              </p>
            </div>
            <label className="inline-flex items-center gap-1.5 text-[11px] text-app-muted cursor-pointer">
              <input
                type="checkbox"
                checked={includeEnv}
                onChange={(e) => setIncludeEnv(e.target.checked)}
                className="rounded border-app-border"
              />
              Include encrypted .env pocket
            </label>
          </div>

          <input
            type="password"
            value={passphrase}
            onChange={(e) => setPassphrase(e.target.value)}
            placeholder="Optional portable sync passphrase (recommended when moving across unpaired devices)"
            className="input py-1.5 text-xs"
          />

          <div className="flex flex-wrap items-center gap-2">
            {activeRepoPath && (
              <>
                <button
                  type="button"
                  disabled={Boolean(busy)}
                  onClick={async () => {
                    const out = await saveFileDialog(
                      'Export Encrypted Shelf Bundle',
                      `${activeRepoPath.split(/[\\/]/).pop() || 'repo'}.gmshelf`
                    );
                    if (!out) return;
                    setBusy('export');
                    try {
                      const res = await exportRepoShelfBundle(activeRepoPath, out, passphrase, includeEnv);
                      toast(`Exported ${res.manifest.repoName} -> ${res.outPath.split(/[\\/]/).pop()}`, 'success');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-secondary py-1.5"
                >
                  {busy === 'export' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <PackageOpen className="w-3.5 h-3.5" />}
                  Export .gmshelf
                </button>

                <button
                  type="button"
                  disabled={Boolean(busy) || syncCfg.policy === 'paused'}
                  onClick={async () => {
                    setBusy('smart-send');
                    try {
                      const r = await sendSmartSync(activeRepoPath, passphrase, '', includeEnv);
                      toast(`Synced via ${r.routeUsed}: ${r.detail}`, 'success');
                      await loadAll();
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-primary py-1.5"
                  title="Sends over LAN first if peer is awake, or falls back safely per policy"
                >
                  {busy === 'smart-send' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Send className="w-3.5 h-3.5" />}
                  Smart Sync Now
                </button>
              </>
            )}

            <button
              type="button"
              disabled={Boolean(busy)}
              onClick={async () => {
                const file = await selectFile('Select .gmshelf Snapshot File', '*.gmshelf');
                if (!file) return;
                const dest = await selectDirectory('Select Target Git Destination Folder');
                if (!dest) return;
                setBusy('import');
                try {
                  // T2-A: Always run safe dry-run preview (apply=false) first!
                  const preview = await importRepoShelfBundle(file, dest, passphrase, false);
                  setPendingPreview({ file, dest, result: preview });
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusy('');
                }
              }}
              className="btn-secondary py-1.5"
            >
              <Download className="w-3.5 h-3.5" />
              Import .gmshelf (Preview)...
            </button>
          </div>

          {pendingPreview && (
            <div className="p-3 rounded border border-app-accent/40 bg-app-input/70 space-y-2 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-app-text">
                  Dry-Run Preview: {pendingPreview.result.manifest.repoName} → {pendingPreview.result.targetRepoDir}
                </span>
                <button
                  type="button"
                  className="btn-ghost py-0.5 text-[11px]"
                  onClick={() => setPendingPreview(null)}
                >
                  Cancel
                </button>
              </div>
              <div className="text-app-muted space-y-0.5">
                <div>Files to add: <strong>{pendingPreview.result.previewAdded?.length ?? 0}</strong> · Files to overwrite: <strong>{pendingPreview.result.previewChanged?.length ?? 0}</strong></div>
                {(pendingPreview.result.previewEnvFiles?.length ?? 0) > 0 && (
                  <div>Encrypted .env files: <span className="font-mono">{pendingPreview.result.previewEnvFiles?.join(', ')}</span></div>
                )}
                {pendingPreview.result.conflictDetail && (
                  <div className="text-app-warn">{pendingPreview.result.conflictDetail}</div>
                )}
              </div>
              <div className="flex items-center gap-2 pt-1">
                <button
                  type="button"
                  disabled={Boolean(busy) || pendingPreview.result.hasConflict}
                  onClick={async () => {
                    const { file, dest } = pendingPreview;
                    setBusy('apply-import');
                    try {
                      const res = await importRepoShelfBundle(file, dest, passphrase, true);
                      toast(
                        res.hasConflict
                          ? `Diverged safely at ${res.importedRef} — no local files overwritten`
                          : `Imported ${res.manifest.repoName} (${res.filesRestored} files, ${res.envRestored} .env)`,
                        res.hasConflict ? 'warning' : 'success'
                      );
                      setPendingPreview(null);
                      await onImportedRepo(res.targetRepoDir);
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-primary py-1"
                >
                  Apply Snapshot
                </button>
              </div>
            </div>
          )}
        </div>

        {/* LAN Direct Pairing ([experimental] — gated behind GITM_EXPERIMENTAL_LAN=1) */}
        <div className="surface p-3.5 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <span className="font-semibold text-app-text flex items-center gap-2">
              <Wifi className="w-3.5 h-3.5 text-app-accent-soft" />
              Direct Office / Home LAN Pairing ({devices.length} paired)
              <span className="px-1.5 py-0.5 text-[10px] font-mono uppercase rounded bg-app-warn/15 text-app-warn border border-app-warn/30">
                experimental
              </span>
            </span>
            {lanStatus?.active ? (
              <button
                type="button"
                onClick={async () => {
                  await stopLANReceiveSession();
                  setLanStatus(null);
                }}
                className="btn-ghost py-1 text-app-warn"
              >
                <WifiOff className="w-3.5 h-3.5" /> Stop Receiver
              </button>
            ) : (
              <button
                type="button"
                disabled={Boolean(busy)}
                onClick={async () => {
                  setBusy('lan-listen');
                  try {
                    const st = await startLANReceiveSession('', passphrase);
                    setLanStatus(st);
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy('');
                  }
                }}
                className="btn-secondary py-1"
              >
                <Radio className="w-3.5 h-3.5" /> Receive on LAN
              </button>
            )}
          </div>

          {lanStatus?.active && (
            <div className="p-2.5 rounded bg-app-input border border-app-accent/40 flex flex-wrap items-center justify-between gap-2 font-mono text-xs">
              <span>Address: <strong>{lanStatus.address}</strong></span>
              <span>Single-Use PIN: <strong className="text-app-accent-soft">{lanStatus.pairingPin}</strong></span>
            </div>
          )}

          <div className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              value={pairAddr}
              onChange={(e) => setPairAddr(e.target.value)}
              placeholder="Peer LAN address (e.g., 192.168.1.24:51234)"
              className="input flex-1 min-w-[180px] py-1 font-mono text-xs"
            />
            <input
              type="text"
              value={pairPin}
              onChange={(e) => setPairPin(e.target.value)}
              placeholder="6-digit PIN"
              maxLength={6}
              className="input w-28 py-1 font-mono text-xs"
            />
            <button
              type="button"
              disabled={!pairAddr.trim() || !pairPin.trim() || Boolean(busy)}
              onClick={async () => {
                setBusy('pair');
                try {
                  const peer = await pairLANDevice(pairAddr.trim(), pairPin.trim());
                  toast(`Paired cleanly with ${peer.deviceName}`, 'success');
                  setPairPin('');
                  await loadAll();
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusy('');
                }
              }}
              className="btn-secondary py-1"
            >
              Pair Device
            </button>
          </div>

          {devices.length > 0 && (
            <div className="divide-y divide-app-border border border-app-border rounded overflow-hidden">
              {devices.map((d) => (
                <div key={d.deviceId} className="px-3 py-1.5 flex items-center justify-between gap-2">
                  <span className="flex items-center gap-2 font-medium text-app-text">
                    <Laptop className="w-3.5 h-3.5 text-app-muted" />
                    {d.deviceName}
                  </span>
                  <span className="font-mono text-[11px] text-app-muted">{d.lastAddr || 'paired'}</span>
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Sync Folder Inbox */}
        {inbox.length > 0 && (
          <div className="surface p-3.5 space-y-2">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-app-text">Sync Folder Snapshots ({inbox.length})</span>
              <button type="button" onClick={() => void loadAll()} className="btn-ghost py-0.5">
                <RefreshCw className="w-3 h-3" />
              </button>
            </div>
            <div className="divide-y divide-app-border max-h-40 overflow-y-auto">
              {inbox.map((item) => (
                <div key={item.path} className="py-1.5 flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="font-mono text-app-text truncate">{item.repoName} · #{item.snapshotId}</div>
                    <div className="text-[11px] text-app-dim">{(item.sizeBytes / 1024).toFixed(1)} KB</div>
                  </div>
                  <button
                    type="button"
                    disabled={Boolean(busy)}
                    onClick={async () => {
                      const dest = await selectDirectory(`Pull ${item.repoName} into Folder`);
                      if (!dest) return;
                      setBusy(`pull:${item.snapshotId}`);
                      try {
                        // T2-A: Dry-run preview first before applying sync-folder snapshot!
                        const preview = await importRepoShelfBundle(item.path, dest, passphrase, false);
                        setPendingPreview({ file: item.path, dest, result: preview });
                        toast(`Preview ready for ${preview.manifest.repoName} — click Apply Snapshot to extract`, 'info');
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setBusy('');
                      }
                    }}
                    className="btn-secondary py-1 shrink-0"
                  >
                    Pull Here
                  </button>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}
