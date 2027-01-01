import { useCallback, useEffect, useState } from 'react';
import {
  CheckSquare,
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
import SyncScopePickerModal from '../components/SyncScopePickerModal';
import {
  autoSyncAllDevices,
  exportRepoShelfBundle,
  getSyncConfig,
  importRepoShelfBundle,
  listGitHubVaultSnapshots,
  listPairedDevices,
  listSyncFolderSnapshots,
  pairLANDevice,
  pullGitHubVaultSnapshot,
  saveFileDialog,
  saveSyncConfig,
  selectDirectory,
  selectFile,
  sendSmartSync,
  splitQuickLanPairCode,
  startLANReceiveSession,
  stopLANReceiveSession,
} from '../api';
import type {
  FolderSnapshotSummary,
  GitHubVaultSnapshotSummary,
  LANReceiveStatus,
  PairedDevice,
  RepoScanResult,
  ShelfImportResult,
  SyncConfig,
  SyncRoutingPolicy,
} from '../api/types';
import { useToast } from '../components/Toast';

interface DeviceShelfDrawerProps {
  open: boolean;
  onClose: () => void;
  activeRepoPath: string;
  seedRepos?: RepoScanResult[];
  onImportedRepo: (repoDir: string) => Promise<void>;
}

export default function DeviceShelfDrawer({
  open,
  onClose,
  activeRepoPath,
  seedRepos,
  onImportedRepo,
}: DeviceShelfDrawerProps) {
  const { toast } = useToast();
  const [syncCfg, setSyncCfg] = useState<SyncConfig>({ policy: 'paused', syncFolder: '' });
  const [devices, setDevices] = useState<PairedDevice[]>([]);
  const [inbox, setInbox] = useState<FolderSnapshotSummary[]>([]);
  const [vaultInbox, setVaultInbox] = useState<GitHubVaultSnapshotSummary[]>([]);
  const [lanStatus, setLanStatus] = useState<LANReceiveStatus | null>(null);
  const [passphrase, setPassphrase] = useState('');
  const [includeEnv, setIncludeEnv] = useState(true);
  const [pairAddr, setPairAddr] = useState('');
  const [pairPin, setPairPin] = useState('');
  const [busy, setBusy] = useState('');
  const [scopePickerOpen, setScopePickerOpen] = useState(false);
  const [pendingActivationPolicy, setPendingActivationPolicy] = useState<SyncRoutingPolicy | null>(null);
  const [pendingPreview, setPendingPreview] = useState<{
    file?: string;
    githubItem?: GitHubVaultSnapshotSummary;
    dest: string;
    result: ShelfImportResult;
  } | null>(null);

  const loadAll = useCallback(async () => {
    try {
      const [cfg, devs, snaps, ghSnaps] = await Promise.all([
        getSyncConfig(),
        listPairedDevices(),
        listSyncFolderSnapshots().catch(() => []),
        listGitHubVaultSnapshots().catch(() => []),
      ]);
      setSyncCfg(cfg);
      if (cfg.autoIncludeEnv !== undefined) {
        setIncludeEnv(Boolean(cfg.autoIncludeEnv));
      }
      setDevices(devs);
      setInbox(snaps);
      setVaultInbox(ghSnaps);
    } catch {
      // ignore offline preview errors
    }
  }, []);

  useEffect(() => {
    if (open) {
      void loadAll();
    } else {
      setScopePickerOpen(false);
      setPendingActivationPolicy(null);
      setPendingPreview(null);
    }
  }, [open, loadAll]);

  const updatePolicy = async (
    policy: SyncRoutingPolicy,
    folder = syncCfg.syncFolder || '',
    extra?: Partial<SyncConfig>
  ) => {
    setBusy('policy');
    try {
      const next: SyncConfig = { ...syncCfg, policy, syncFolder: folder, ...extra };
      await saveSyncConfig(next);
      setSyncCfg(next);
      const [snaps, ghSnaps] = await Promise.all([
        listSyncFolderSnapshots().catch(() => []),
        listGitHubVaultSnapshots().catch(() => []),
      ]);
      setInbox(snaps);
      setVaultInbox(ghSnaps);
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
                  : syncCfg.policy === 'lan-only' || syncCfg.policy === 'auto' || syncCfg.policy === 'github-vault'
                    ? 'ok'
                    : 'info'
              }
              label={
                syncCfg.policy === 'lan-only'
                  ? 'Strict NDA (LAN Only)'
                  : syncCfg.policy === 'auto'
                    ? 'Auto (LAN -> GitHub Vault)'
                    : syncCfg.policy === 'github-vault'
                      ? 'GitHub Private Vault'
                      : syncCfg.policy
              }
            />
          </div>
          <p className="text-[11px] text-app-dim">
            Zero-server E2E sync uses your private{' '}
            <code className="font-mono text-app-text">gitmultiverse-sync-vault</code> GitHub repository or a local Sync Folder encrypted with hybrid &amp; device-approved keys (private keys never leave devices).{' '}
            {!syncCfg.experimentalLanEnabled && 'Enable Same-Network Wi-Fi LAN in Devices if you want direct P2P.'}
          </p>
          <div className="grid grid-cols-2 sm:grid-cols-5 gap-1.5">
            {(
              [
                ['paused', 'Paused'],
                ['auto', 'Auto (Smart)'],
                ['github-vault', 'GitHub Vault'],
                ['lan-only', 'LAN Only (Exp)'],
                ['folder', 'Sync Folder'],
              ] as const
            ).map(([val, lbl]) => (
              <button
                key={val}
                type="button"
                disabled={Boolean(busy) || (val === 'lan-only' && !syncCfg.experimentalLanEnabled)}
                onClick={() => {
                  const hasSelectedScope =
                    syncCfg.syncScope === 'selected' && (syncCfg.watchedRepos?.length ?? 0) > 0;
                  if (val !== 'paused' && !hasSelectedScope) {
                    setPendingActivationPolicy(val);
                    setScopePickerOpen(true);
                    return;
                  }
                  void updatePolicy(val);
                }}
                title={
                  val === 'lan-only' && !syncCfg.experimentalLanEnabled
                    ? 'Enable Same-Network LAN under Devices or set GITM_EXPERIMENTAL_LAN=1'
                    : undefined
                }
                className={`px-2 py-1.5 rounded border text-[11px] font-medium transition-colors disabled:opacity-45 disabled:cursor-not-allowed ${
                  syncCfg.policy === val
                    ? 'bg-app-selected text-app-selected-text border-app-accent/60'
                    : 'bg-app-input text-app-muted border-app-border hover:text-app-text'
                }`}
              >
                {lbl}
              </button>
            ))}
          </div>

          {/* Permitted .git Sync Scope Bar */}
          <div className="p-2.5 rounded bg-app-input/70 border border-app-border flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0 space-y-0.5">
              <div className="font-medium text-app-text flex items-center gap-1.5">
                <CheckSquare className="w-3.5 h-3.5 text-app-accent-soft shrink-0" />
                <span>
                  {syncCfg.syncScope === 'selected'
                    ? `Watching ${syncCfg.watchedRepos?.length ?? 0} selected .git project(s)`
                    : 'No individual .git projects selected yet (Paused until you approve)'}
                </span>
              </div>
              <div className="text-[11px] text-app-dim">
                Scan Whole PC drives or pick specific folders — third-party clones stay excluded unless checked.
              </div>
            </div>
            <button
              type="button"
              disabled={Boolean(busy)}
              onClick={() => {
                setPendingActivationPolicy(null);
                setScopePickerOpen(true);
              }}
              className="btn-secondary py-1 shrink-0"
            >
              Choose .git Projects...
            </button>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <div className="flex flex-wrap items-center gap-3">
              <label className="inline-flex items-center gap-1.5 text-[11px] text-app-muted cursor-pointer">
                <input
                  type="checkbox"
                  checked={Boolean(syncCfg.autoIncludeEnv)}
                  onChange={(e) => {
                    const v = e.target.checked;
                    setIncludeEnv(v);
                    void updatePolicy(syncCfg.policy, syncCfg.syncFolder || '', {
                      autoIncludeEnv: v,
                    });
                  }}
                  className="rounded border-app-border"
                />
                Auto-sync encrypted .env
              </label>
              <label className="inline-flex items-center gap-1.5 text-[11px] text-app-muted cursor-pointer">
                <input
                  type="checkbox"
                  checked={Boolean(syncCfg.autoOnCommit)}
                  onChange={(e) =>
                    void updatePolicy(syncCfg.policy, syncCfg.syncFolder || '', {
                      autoOnCommit: e.target.checked,
                    })
                  }
                  className="rounded border-app-border"
                />
                Sync after commits
              </label>
            </div>
            <button
              type="button"
              disabled={Boolean(busy) || syncCfg.policy === 'paused'}
              onClick={async () => {
                setBusy('sync-all');
                try {
                  const s = await autoSyncAllDevices(false);
                  const synced = s.syncedRepos?.length ?? 0;
                  const errs = s.errors?.length ?? 0;
                  if (errs > 0) {
                    toast(`Synced ${synced} repo(s); ${errs} skipped/err: ${s.errors?.[0]}`, 'warning');
                  } else {
                    toast(
                      synced > 0
                        ? `Synced ${synced} repo(s) (${s.deviceCount} device key(s) registered)`
                        : `All active repos up to date across ${s.deviceCount} device key(s)`,
                      'success'
                    );
                  }
                  await loadAll();
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusy('');
                }
              }}
              className="btn-secondary py-1 shrink-0"
            >
              {busy === 'sync-all' ? <Loader2 className="w-3 h-3 animate-spin" /> : <RefreshCw className="w-3 h-3" />}
              Sync All Now
            </button>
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
                if (dir) await updatePolicy(syncCfg.policy, dir);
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
                Encrypted <code className="font-mono">.gmshelf</code> transfers exclude raw{' '}
                <code className="font-mono">.env</code> unless &ldquo;Encrypted .env pocket&rdquo; is enabled.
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
                    const { file, githubItem, dest } = pendingPreview;
                    setBusy('apply-import');
                    try {
                      const res = githubItem
                        ? await pullGitHubVaultSnapshot(githubItem.accountName, githubItem.snapshotPath, dest, passphrase, true, false)
                        : await importRepoShelfBundle(file || '', dest, passphrase, true);
                      toast(
                        res.hasConflict
                          ? `Diverged safely at ${res.importedRef} — no local files overwritten`
                          : `Resumed ${res.manifest.repoName} (${res.filesRestored} files, ${res.envRestored} .env)`,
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
                disabled={Boolean(busy) || !syncCfg.experimentalLanEnabled}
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
                className="btn-secondary py-1 disabled:opacity-45 disabled:cursor-not-allowed"
              >
                <Radio className="w-3.5 h-3.5" /> Receive on LAN
              </button>
            )}
          </div>

          {!syncCfg.experimentalLanEnabled && (
            <div className="p-2 rounded bg-app-input/70 border border-app-border text-[11px] text-app-muted">
              Disabled by default (turn on <strong className="text-app-text">Same-Network Wi-Fi LAN</strong> inside Devices or set <code className="font-mono text-app-text">GITM_EXPERIMENTAL_LAN=1</code>). Private GitHub Vault and Sync Folder work out of the box.
            </div>
          )}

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
              onChange={(e) => {
                const v = e.target.value;
                const parsed = splitQuickLanPairCode(v);
                if (parsed && parsed.pin.length >= 6) {
                  setPairAddr(parsed.address);
                  setPairPin(parsed.pin);
                  return;
                }
                setPairAddr(v);
              }}
              placeholder="Peer LAN address or gitm-lan://... code"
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
              disabled={(!pairAddr.trim() || (!pairPin.trim() && !splitQuickLanPairCode(pairAddr))) || Boolean(busy) || !syncCfg.experimentalLanEnabled}
              onClick={async () => {
                setBusy('pair');
                try {
                  const parsed = splitQuickLanPairCode(pairAddr);
                  const resolvedAddr = parsed ? parsed.address : pairAddr.trim();
                  const resolvedPin = parsed && !pairPin.trim() ? parsed.pin : pairPin.trim();
                  const peer = await pairLANDevice(resolvedAddr, resolvedPin);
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

        {/* Cross-Device GitHub Private Vault Inbox */}
        {vaultInbox.length > 0 && (
          <div className="surface p-3.5 space-y-2">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-app-text">
                Multi-Device Private Vault ({vaultInbox.length})
              </span>
              <button type="button" onClick={() => void loadAll()} className="btn-ghost py-0.5">
                <RefreshCw className="w-3 h-3" />
              </button>
            </div>
            <div className="divide-y divide-app-border max-h-44 overflow-y-auto">
              {vaultInbox.map((item) => (
                <div key={item.snapshotPath} className="py-2 flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="font-mono text-app-text truncate flex items-center gap-1.5">
                      <span>{item.manifest.repoName}</span>
                      <span className="text-app-dim">·</span>
                      <span className="text-app-accent-soft">{item.manifest.deviceName}</span>
                      {!item.fromOtherDevice && <span className="text-[10px] text-app-dim">(this device)</span>}
                    </div>
                    <div className="text-[11px] text-app-dim truncate">
                      branch <span className="font-mono">{item.manifest.branch}</span> · @{item.accountUsername} · {(item.sizeBytes / 1024).toFixed(1)} KB
                      {item.localMatchPath ? ` · local: ${item.localMatchPath}` : ''}
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    {item.localMatchPath && (
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={async () => {
                          const dest = item.localMatchPath || '';
                          if (!dest) return;
                          setBusy(`ghpull-fast:${item.snapshotPath}`);
                          try {
                            const preview = await pullGitHubVaultSnapshot(
                              item.accountName,
                              item.snapshotPath,
                              dest,
                              passphrase,
                              false,
                              false
                            );
                            setPendingPreview({ githubItem: item, dest, result: preview });
                            toast(`Preview ready in ${dest.split(/[\\/]/).pop()} — click Apply Snapshot`, 'info');
                          } catch (err) {
                            toast(String(err), 'error');
                          } finally {
                            setBusy('');
                          }
                        }}
                        className="btn-primary py-1 shrink-0"
                        title={`1-Click Resume directly into matched folder ${item.localMatchPath}`}
                      >
                        {busy === `ghpull-fast:${item.snapshotPath}` ? <Loader2 className="w-3 h-3 animate-spin" /> : '1-Click Resume'}
                      </button>
                    )}
                    <button
                      type="button"
                      disabled={Boolean(busy)}
                      onClick={async () => {
                        const dest = await selectDirectory(`Resume ${item.manifest.repoName} into Folder`);
                        if (!dest) return;
                        setBusy(`ghpull:${item.snapshotPath}`);
                        try {
                          const preview = await pullGitHubVaultSnapshot(
                            item.accountName,
                            item.snapshotPath,
                            dest,
                            passphrase,
                            false,
                            false
                          );
                          setPendingPreview({ githubItem: item, dest, result: preview });
                          toast(`Preview ready for ${preview.manifest.repoName} — click Apply Snapshot to resume`, 'info');
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className={item.localMatchPath ? 'btn-secondary py-1 shrink-0' : 'btn-primary py-1 shrink-0'}
                    >
                      {busy === `ghpull:${item.snapshotPath}` ? <Loader2 className="w-3 h-3 animate-spin" /> : item.localMatchPath ? 'Other Folder...' : 'Resume Here'}
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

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

      <SyncScopePickerModal
        open={scopePickerOpen}
        onClose={() => {
          setScopePickerOpen(false);
          setPendingActivationPolicy(null);
        }}
        initialWatchedRepos={syncCfg.watchedRepos || []}
        initialAutoWatchNewRepos={syncCfg.autoWatchNewRepos ?? true}
        seedRepos={seedRepos}
        onSaveSelection={async (watchedRepos, autoWatchNewRepos) => {
          const targetPolicy = pendingActivationPolicy || (watchedRepos.length === 0 ? 'paused' : syncCfg.policy);
          await updatePolicy(targetPolicy, syncCfg.syncFolder || '', {
            syncScope: 'selected',
            watchedRepos,
            autoWatchNewRepos,
          });
          setPendingActivationPolicy(null);
        }}
      />
    </Modal>
  );
}
