import { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  FolderGit2,
  FolderOpen,
  Laptop,
  Loader2,
  PackageOpen,
  Radio,
  RefreshCw,
  Send,
  ShieldAlert,
  Wifi,
  WifiOff,
} from 'lucide-react';
import ConfirmModal from '../components/ConfirmModal';
import StatusPill from '../components/StatusPill';
import { ProjectSelectionPanel, normalizeRepoPathKey } from '../components/SyncScopePickerModal';
import {
  approveTrustedDevice,
  autoSyncAllDevices,
  exportRepoShelfBundle,
  getSyncConfig,
  importRepoShelfBundle,
  importRepoShelfBundleWithStrategy,
  listDeviceTrustRecords,
  listGitHubVaultSnapshots,
  listSyncFolderSnapshots,
  pairLANDevice,
  pullGitHubVaultSnapshot,
  pullGitHubVaultSnapshotWithStrategy,
  revokeTrustedDevice,
  saveFileDialog,
  saveSyncConfig,
  selectDirectory,
  selectFile,
  sendOneOffTransfer,
  sendSmartSync,
  startLANReceiveSession,
  stopLANReceiveSession,
  syncGitHubDeviceRing,
} from '../api';
import type {
  DeviceTrustRecord,
  FolderSnapshotSummary,
  GitHubVaultSnapshotSummary,
  LANReceiveStatus,
  RepoScanResult,
  ShelfImportResult,
  SyncConfig,
  SyncRoutingPolicy,
} from '../api/types';
import { useToast } from '../components/Toast';

interface DevicesSyncViewProps {
  activeRepoPath: string;
  seedRepos: RepoScanResult[];
  onImportedRepo: (repoDir: string) => Promise<void>;
  onRefreshShell?: () => Promise<void>;
}

type DevicesSubTab = 'sync' | 'devices' | 'transfers';

const SYNC_METHOD_OPTIONS: {
  id: Exclude<SyncRoutingPolicy, 'paused'>;
  title: string;
  summary: string;
  badge?: string;
}[] = [
  {
    id: 'auto',
    title: 'Automatic (Recommended)',
    summary: 'Uses the best available encrypted route across your approved devices.',
  },
  {
    id: 'github-vault',
    title: 'GitHub Private Vault',
    summary: 'Stores encrypted snapshots in your private gitmultiverse-sync-vault repository.',
  },
  {
    id: 'folder',
    title: 'Sync Folder',
    summary: 'Writes encrypted bundles into OneDrive, Google Drive, Dropbox, or Syncthing.',
  },
  {
    id: 'lan-only',
    title: 'Local Network Only',
    summary: 'Direct device-to-device transfer with zero cloud or folder fallback.',
    badge: 'Experimental',
  },
];

export default function DevicesSyncView({
  activeRepoPath,
  seedRepos,
  onImportedRepo,
  onRefreshShell,
}: DevicesSyncViewProps) {
  const { toast } = useToast();
  const [subTab, setSubTab] = useState<DevicesSubTab>('sync');
  const [syncCfg, setSyncCfg] = useState<SyncConfig>({ policy: 'paused', syncFolder: '' });
  const [preferredMethod, setPreferredMethod] = useState<Exclude<SyncRoutingPolicy, 'paused'>>('auto');
  const [devices, setDevices] = useState<DeviceTrustRecord[]>([]);
  const [inbox, setInbox] = useState<FolderSnapshotSummary[]>([]);
  const [vaultInbox, setVaultInbox] = useState<GitHubVaultSnapshotSummary[]>([]);
  const [lanStatus, setLanStatus] = useState<LANReceiveStatus | null>(null);
  const [passphrase, setPassphrase] = useState('');
  const [showPassphrase, setShowPassphrase] = useState(false);
  const [includeEnv, setIncludeEnv] = useState(false);
  const [pairAddr, setPairAddr] = useState('');
  const [pairPin, setPairPin] = useState('');
  const [busy, setBusy] = useState('');
  const [editingProjects, setEditingProjects] = useState(false);
  const [showAdvancedSync, setShowAdvancedSync] = useState(false);
  const [showLANAdvanced, setShowLANAdvanced] = useState(false);
  const [copiedId, setCopiedId] = useState('');
  const [revokeTarget, setRevokeTarget] = useState<DeviceTrustRecord | null>(null);
  const [oneOffConfirmOpen, setOneOffConfirmOpen] = useState(false);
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
        listDeviceTrustRecords().catch(() => []),
        listSyncFolderSnapshots().catch(() => []),
        listGitHubVaultSnapshots().catch(() => []),
      ]);
      setSyncCfg(cfg);
      if (cfg.policy !== 'paused') {
        setPreferredMethod(cfg.policy);
      }
      setDevices(devs);
      setInbox(snaps);
      setVaultInbox(ghSnaps);
    } catch {
      // Keep page resilient when offline
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const approvedRepos = syncCfg.syncScope === 'selected' ? syncCfg.watchedRepos || [] : [];
  const syncEnabled = syncCfg.policy !== 'paused';
  const activeRepoIsApproved =
    Boolean(activeRepoPath) &&
    approvedRepos.some((p) => normalizeRepoPathKey(p) === normalizeRepoPathKey(activeRepoPath));

  const persistConfig = async (
    nextCfg: SyncConfig,
    successMsg?: string
  ): Promise<boolean> => {
    setBusy('save-cfg');
    try {
      await saveSyncConfig(nextCfg);
      setSyncCfg(nextCfg);
      if (nextCfg.policy !== 'paused') {
        setPreferredMethod(nextCfg.policy);
      }
      if (successMsg) toast(successMsg, 'success');
      if (onRefreshShell) await onRefreshShell();
      return true;
    } catch (err) {
      toast(String(err), 'error');
      return false;
    } finally {
      setBusy('');
    }
  };

  const handleToggleSyncEnabled = async () => {
    if (syncEnabled) {
      await persistConfig({ ...syncCfg, policy: 'paused' }, 'Sync paused — nothing will upload automatically');
      return;
    }
    if (approvedRepos.length === 0) {
      setEditingProjects(true);
      toast('Select at least one project before enabling sync', 'info');
      return;
    }
    const targetMethod = preferredMethod;
    if (targetMethod === 'folder' && !syncCfg.syncFolder?.trim()) {
      toast('Choose a Sync Folder destination before enabling Sync Folder mode', 'warning');
      return;
    }
    if (targetMethod === 'lan-only' && !syncCfg.experimentalLanEnabled) {
      toast('Local Network Only requires GITM_EXPERIMENTAL_LAN=1', 'warning');
      return;
    }
    await persistConfig(
      {
        ...syncCfg,
        policy: targetMethod,
        syncScope: 'selected',
        watchedRepos: approvedRepos,
      },
      `Sync enabled (${approvedRepos.length} project(s) · ${targetMethod})`
    );
  };

  const handleTabKeyDown = (e: React.KeyboardEvent, idx: number) => {
    const order: DevicesSubTab[] = ['sync', 'devices', 'transfers'];
    if (e.key === 'ArrowRight') {
      e.preventDefault();
      setSubTab(order[(idx + 1) % order.length]);
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault();
      setSubTab(order[(idx - 1 + order.length) % order.length]);
    }
  };

  const pendingDevices = devices.filter((d) => !d.isSelf && d.trustStatus === 'pending');
  const trustedDevices = devices.filter((d) => d.isSelf || d.trustStatus === 'trusted');
  const revokedDevices = devices.filter((d) => !d.isSelf && d.trustStatus === 'revoked');

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      {/* Page Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
        <div className="space-y-1">
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-lg font-semibold text-app-text tracking-tight">Devices &amp; Sync</h1>
            <StatusPill
              tone={syncEnabled ? 'ok' : 'muted'}
              label={syncEnabled ? `Active · ${syncCfg.policy}` : 'Paused'}
            />
            {pendingDevices.length > 0 && (
              <StatusPill tone="warn" label={`${pendingDevices.length} Device Pending Approval`} />
            )}
          </div>
          <p className="text-xs text-app-muted">
            Choose approved projects, manage trusted devices, and transfer encrypted work cleanly.
          </p>
        </div>

        <button
          type="button"
          onClick={async () => {
            setBusy('refresh');
            try {
              await syncGitHubDeviceRing().catch(() => 0);
              await loadAll();
            } finally {
              setBusy('');
            }
          }}
          disabled={Boolean(busy)}
          className="btn-secondary shrink-0"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${busy === 'refresh' ? 'animate-spin' : ''}`} />
          Refresh Status
        </button>
      </div>

      {/* 3 Accessible Top-Level Sections (Zero nested modals or tab rows) */}
      <div
        role="tablist"
        aria-label="Devices and sync sections"
        className="inline-flex p-1 rounded-lg bg-app-surface border border-app-border"
      >
        {(
          [
            ['sync', 'Sync & Permissions'],
            ['devices', `Devices (${trustedDevices.length}${pendingDevices.length > 0 ? ` · ${pendingDevices.length} pending` : ''})`],
            ['transfers', `Transfers${vaultInbox.length + inbox.length > 0 ? ` (${vaultInbox.length + inbox.length})` : ''}`],
          ] as const
        ).map(([id, label], idx) => (
          <button
            key={id}
            role="tab"
            type="button"
            aria-selected={subTab === id}
            onKeyDown={(e) => handleTabKeyDown(e, idx)}
            onClick={() => setSubTab(id)}
            className={`px-3.5 py-1.5 rounded-md text-xs font-medium transition-colors ${
              subTab === id
                ? 'bg-app-selected text-app-selected-text'
                : 'text-app-muted hover:text-app-text'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {/* TAB 1: SYNC & PERMISSIONS */}
      {subTab === 'sync' && (
        <div className="space-y-4">
          {/* Primary Sync Status Control */}
          <div className="surface p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div className="space-y-1">
              <div className="text-sm font-semibold text-app-text">
                {syncEnabled ? 'Sync across devices is On' : 'Sync is currently Off (Paused)'}
              </div>
              <p className="text-xs text-app-muted">
                {syncEnabled
                  ? `Syncing ${approvedRepos.length} approved project(s) via ${syncCfg.policy}.`
                  : 'Nothing leaves this device automatically. Choose approved projects and a destination before turning sync on.'}
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0 flex-wrap">
              {syncEnabled && (
                <button
                  type="button"
                  disabled={Boolean(busy)}
                  onClick={async () => {
                    setBusy('sync-all');
                    try {
                      const s = await autoSyncAllDevices(false);
                      const synced = s.syncedRepos?.length ?? 0;
                      const errs = s.errors?.length ?? 0;
                      if (errs > 0) {
                        toast(`Synced ${synced} repo(s); ${s.errors?.[0]}`, 'warning');
                      } else {
                        toast(
                          synced > 0
                            ? `Synced ${synced} approved project(s)`
                            : 'All approved projects are already up to date',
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
                  className="btn-primary"
                >
                  {busy === 'sync-all' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <RefreshCw className="w-3.5 h-3.5" />}
                  Sync Approved Projects
                </button>
              )}
              <button
                type="button"
                disabled={Boolean(busy)}
                onClick={() => void handleToggleSyncEnabled()}
                className={syncEnabled ? 'btn-secondary' : 'btn-primary'}
              >
                {syncEnabled ? 'Pause Sync' : 'Enable Sync'}
              </button>
            </div>
          </div>

          {/* Step 1: Approved Projects (Inline drill-in — zero nested modal) */}
          <div className="surface p-5 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="space-y-0.5">
                <div className="text-sm font-semibold text-app-text flex items-center gap-2">
                  <FolderGit2 className="w-4 h-4 text-app-accent-soft" />
                  1. Approved Projects ({approvedRepos.length})
                </div>
                <p className="text-xs text-app-muted">
                  Only the repositories listed below are permitted to sync automatically or on commit.
                </p>
              </div>
              <button
                type="button"
                disabled={Boolean(busy)}
                onClick={() => setEditingProjects((v) => !v)}
                className="btn-secondary shrink-0"
              >
                {editingProjects ? 'Hide Project Picker' : approvedRepos.length > 0 ? 'Manage Projects' : 'Choose Projects'}
              </button>
            </div>

            {editingProjects ? (
              <div className="pt-2 border-t border-app-border">
                <ProjectSelectionPanel
                  active={editingProjects}
                  initialWatchedRepos={approvedRepos}
                  initialAutoWatchNewRepos={Boolean(syncCfg.autoWatchNewRepos)}
                  seedRepos={seedRepos}
                  onCancel={() => setEditingProjects(false)}
                  onSaveSelection={async (watchedRepos, autoWatchNewRepos) => {
                    const nextPolicy: SyncRoutingPolicy =
                      watchedRepos.length === 0 ? 'paused' : syncCfg.policy;
                    await persistConfig(
                      {
                        ...syncCfg,
                        policy: nextPolicy,
                        syncScope: 'selected',
                        watchedRepos,
                        autoWatchNewRepos,
                      },
                      watchedRepos.length > 0
                        ? `Saved ${watchedRepos.length} approved project(s)`
                        : 'Cleared approved project list — sync paused cleanly'
                    );
                  }}
                />
              </div>
            ) : approvedRepos.length === 0 ? (
              <div className="p-3 rounded-md bg-app-input/70 border border-app-border text-xs text-app-muted">
                No projects selected yet. Click <strong>Choose Projects</strong> to pick which repositories may sync.
              </div>
            ) : (
              <div className="divide-y divide-app-border border border-app-border rounded-md bg-app-input/40 max-h-44 overflow-y-auto">
                {approvedRepos.map((repoPath) => {
                  const name = repoPath.split(/[\\/]/).filter(Boolean).pop() || repoPath;
                  return (
                    <div key={repoPath} className="px-3.5 py-2 flex items-center justify-between gap-2 text-xs">
                      <span className="font-medium text-app-text">{name}</span>
                      <span className="font-mono text-app-dim truncate">{repoPath}</span>
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          {/* Step 2: Sync Method & Destination (Preferences NEVER flip Paused -> Auto) */}
          <div className="surface p-5 space-y-4">
            <div className="space-y-0.5">
              <div className="text-sm font-semibold text-app-text">2. Sync Method &amp; Destination</div>
              <p className="text-xs text-app-muted">
                Choose where encrypted snapshots should be stored. Changing destination keeps sync paused until you enable it.
              </p>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              {SYNC_METHOD_OPTIONS.map((opt) => {
                const disabled = opt.id === 'lan-only' && !syncCfg.experimentalLanEnabled;
                const selected = preferredMethod === opt.id;
                return (
                  <button
                    key={opt.id}
                    type="button"
                    disabled={Boolean(busy) || disabled}
                    onClick={async () => {
                      setPreferredMethod(opt.id);
                      if (syncEnabled) {
                        if (opt.id === 'folder' && !syncCfg.syncFolder?.trim()) {
                          toast('Choose a Sync Folder path below before switching to Sync Folder mode', 'warning');
                          return;
                        }
                        await persistConfig({ ...syncCfg, policy: opt.id }, `Sync method set to ${opt.title}`);
                      }
                    }}
                    className={`p-3 rounded-lg border text-left space-y-1 transition-colors disabled:opacity-45 disabled:cursor-not-allowed ${
                      selected
                        ? 'bg-app-selected/45 border-app-accent text-app-text'
                        : 'bg-app-input border-app-border text-app-muted hover:text-app-text'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-semibold text-app-text">{opt.title}</span>
                      {opt.badge && <StatusPill tone="warn" withIcon={false} label={opt.badge} />}
                    </div>
                    <p className="text-xs text-app-muted leading-snug">{opt.summary}</p>
                  </button>
                );
              })}
            </div>

            <div className="flex flex-wrap items-center gap-2 pt-1">
              <input
                type="text"
                readOnly
                value={syncCfg.syncFolder || ''}
                placeholder="Optional local sync folder (OneDrive / Google Drive / Dropbox)"
                className="input flex-1 font-mono"
              />
              <button
                type="button"
                disabled={Boolean(busy)}
                onClick={async () => {
                  const dir = await selectDirectory('Choose Sync Folder');
                  if (!dir) return;
                  await persistConfig(
                    { ...syncCfg, syncFolder: dir },
                    'Updated sync folder path (policy state preserved)'
                  );
                }}
                className="btn-secondary shrink-0"
              >
                <FolderOpen className="w-3.5 h-3.5" />
                Choose Sync Folder
              </button>
            </div>
          </div>

          {/* Step 3: Advanced Preferences (Isolated — strictly never mutates policy!) */}
          <div className="surface overflow-hidden">
            <button
              type="button"
              onClick={() => setShowAdvancedSync((v) => !v)}
              className="w-full px-5 py-3.5 flex items-center justify-between text-left hover:bg-app-hover/40 transition-colors"
            >
              <div className="flex items-center gap-2">
                {showAdvancedSync ? <ChevronDown className="w-4 h-4 text-app-muted" /> : <ChevronRight className="w-4 h-4 text-app-muted" />}
                <span className="text-xs font-semibold text-app-text">Advanced Sync Options</span>
              </div>
              <span className="text-xs text-app-dim">Commit triggers, `.env` vault inclusion &amp; current project transfer</span>
            </button>
            {showAdvancedSync && (
              <div className="px-5 py-4 border-t border-app-border space-y-3 text-xs">
                <label className="flex items-center gap-2.5 text-app-text cursor-pointer">
                  <input
                    type="checkbox"
                    checked={Boolean(syncCfg.autoIncludeEnv)}
                    disabled={Boolean(busy)}
                    onChange={(e) => {
                      const next = e.target.checked;
                      void persistConfig(
                        { ...syncCfg, autoIncludeEnv: next },
                        next ? 'Encrypted environment vaults will be included in sync' : 'Excluded environment files from sync'
                      );
                    }}
                    className="rounded border-app-border"
                  />
                  <span>Include encrypted <code className="font-mono">.env</code> vaults during automatic sync (never plaintexts)</span>
                </label>

                <label className="flex items-center gap-2.5 text-app-text cursor-pointer">
                  <input
                    type="checkbox"
                    checked={Boolean(syncCfg.autoOnCommit)}
                    disabled={Boolean(busy)}
                    onChange={(e) => {
                      const next = e.target.checked;
                      void persistConfig(
                        { ...syncCfg, autoOnCommit: next },
                        next ? 'Approved projects will sync automatically after commits' : 'Automatic post-commit sync disabled'
                      );
                    }}
                    className="rounded border-app-border"
                  />
                  <span>Automatically sync approved projects after local commits (when sync is On)</span>
                </label>

                {activeRepoPath && (
                  <div className="pt-2 border-t border-app-border flex flex-wrap items-center justify-between gap-2">
                    <div className="text-app-muted">
                      Active Project: <strong className="text-app-text font-mono">{activeRepoPath.split(/[\\/]/).pop()}</strong>{' '}
                      ({activeRepoIsApproved ? 'Approved' : 'Not in approved allowlist'})
                    </div>
                    <button
                      type="button"
                      disabled={Boolean(busy) || !syncEnabled}
                      onClick={async () => {
                        if (!activeRepoIsApproved) {
                          setOneOffConfirmOpen(true);
                          return;
                        }
                        setBusy('smart-send');
                        try {
                          const r = await sendSmartSync(activeRepoPath, passphrase, '', Boolean(syncCfg.autoIncludeEnv));
                          toast(`Synced via ${r.routeUsed}: ${r.detail}`, 'success');
                          await loadAll();
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className="btn-secondary"
                    >
                      <Send className="w-3.5 h-3.5" />
                      Sync Current Project
                    </button>
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      )}

      {/* TAB 2: DEVICES & TRUST REGISTRY */}
      {subTab === 'devices' && (
        <div className="space-y-4">
          {pendingDevices.length > 0 && (
            <div className="surface p-4 border-app-warn/50 space-y-3">
              <div className="flex items-center gap-2 text-xs font-semibold text-app-warn">
                <AlertTriangle className="w-4 h-4 shrink-0" />
                Devices Waiting for Your Approval ({pendingDevices.length})
              </div>
              <p className="text-xs text-app-muted">
                Newly discovered devices from your GitHub Vault cannot decrypt future snapshots or `.env` vaults until you verify their key fingerprint and click Approve.
              </p>
              <div className="divide-y divide-app-border border border-app-border rounded-md bg-app-input/40">
                {pendingDevices.map((d) => (
                  <div key={d.deviceId} className="p-3 flex flex-wrap items-center justify-between gap-3 text-xs">
                    <div className="space-y-0.5 min-w-0">
                      <div className="font-semibold text-app-text flex items-center gap-2">
                        <Laptop className="w-3.5 h-3.5 text-app-warn shrink-0" />
                        <span>{d.deviceName || d.deviceId}</span>
                        <StatusPill tone="warn" withIcon={false} label="Pending Approval" />
                      </div>
                      <div className="font-mono text-[11px] text-app-dim">Fingerprint: {d.fingerprint}</div>
                      {d.tamperAlert && <div className="text-app-err">{d.tamperAlert}</div>}
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={async () => {
                          setBusy(`approve:${d.deviceId}`);
                          try {
                            await approveTrustedDevice(d.deviceId);
                            toast(`Approved ${d.deviceName} cleanly`, 'success');
                            await loadAll();
                          } catch (err) {
                            toast(String(err), 'error');
                          } finally {
                            setBusy('');
                          }
                        }}
                        className="btn-primary py-1"
                      >
                        <CheckCircle2 className="w-3.5 h-3.5" />
                        Approve Device
                      </button>
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={() => setRevokeTarget(d)}
                        className="btn-danger py-1"
                      >
                        Reject &amp; Revoke
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Trusted Devices List */}
          <div className="surface p-5 space-y-3">
            <div className="flex items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-semibold text-app-text">Trusted Devices ({trustedDevices.length})</h2>
                <p className="text-xs text-app-muted">
                  Only trusted devices below receive encrypted snapshot keys. Revoking stops future access (previously decrypted copies stay on that machine).
                </p>
              </div>
            </div>

            <div className="divide-y divide-app-border border border-app-border rounded-md">
              {trustedDevices.map((d) => (
                <div key={d.deviceId} className="px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs">
                  <div className="space-y-0.5 min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <Laptop className="w-4 h-4 text-app-accent-soft shrink-0" />
                      <span className="font-semibold text-app-text">{d.deviceName || d.deviceId}</span>
                      {d.isSelf ? (
                        <StatusPill tone="ok" label="This Device" />
                      ) : (
                        <StatusPill tone="ok" label={`Trusted · ${d.source}`} />
                      )}
                    </div>
                    <div className="flex items-center gap-2 font-mono text-[11px] text-app-dim">
                      <span>{d.fingerprint}</span>
                      {d.fingerprint && (
                        <button
                          type="button"
                          onClick={() => {
                            void navigator.clipboard?.writeText(d.fingerprint || '');
                            setCopiedId(d.deviceId);
                            window.setTimeout(() => setCopiedId(''), 1400);
                          }}
                          className="text-app-dim hover:text-app-text"
                          title="Copy key fingerprint"
                        >
                          {copiedId === d.deviceId ? <Check className="w-3 h-3 text-app-ok" /> : <Copy className="w-3 h-3" />}
                        </button>
                      )}
                    </div>
                  </div>
                  {!d.isSelf && (
                    <button
                      type="button"
                      disabled={Boolean(busy)}
                      onClick={() => setRevokeTarget(d)}
                      className="btn-danger py-1"
                    >
                      Remove Access
                    </button>
                  )}
                </div>
              ))}
            </div>

            {revokedDevices.length > 0 && (
              <div className="pt-2 text-xs text-app-dim">
                Revoked devices ({revokedDevices.length}): {revokedDevices.map((d) => `${d.deviceName} (${d.fingerprint})`).join(', ')}
              </div>
            )}
          </div>

          {/* Direct LAN Connection (Experimental — tucked cleanly under disclosure) */}
          <div className="surface overflow-hidden">
            <button
              type="button"
              onClick={() => setShowLANAdvanced((v) => !v)}
              className="w-full px-5 py-3.5 flex items-center justify-between text-left hover:bg-app-hover/40 transition-colors"
            >
              <div className="flex items-center gap-2">
                {showLANAdvanced ? <ChevronDown className="w-4 h-4 text-app-muted" /> : <ChevronRight className="w-4 h-4 text-app-muted" />}
                <Wifi className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">Direct Local Network Connection</span>
                <StatusPill tone="warn" withIcon={false} label="Experimental" />
              </div>
              <span className="text-xs text-app-dim">
                {syncCfg.experimentalLanEnabled ? 'Enabled in this session' : 'Disabled by default'}
              </span>
            </button>
            {showLANAdvanced && (
              <div className="px-5 py-4 border-t border-app-border space-y-3 text-xs">
                {!syncCfg.experimentalLanEnabled && (
                  <div className="p-3 rounded bg-app-input border border-app-border text-app-muted">
                    Direct LAN listener &amp; peer pairing is experimental and disabled by default. Launch with{' '}
                    <code className="font-mono text-app-text">GITM_EXPERIMENTAL_LAN=1</code> to enable direct same-Wi-Fi transfers without cloud/folder storage.
                  </div>
                )}

                <div className="flex flex-wrap items-center gap-2">
                  {lanStatus?.active ? (
                    <button
                      type="button"
                      onClick={async () => {
                        await stopLANReceiveSession();
                        setLanStatus(null);
                      }}
                      className="btn-secondary text-app-warn"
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
                          setLanStatus(await startLANReceiveSession('', passphrase));
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className="btn-secondary"
                    >
                      <Radio className="w-3.5 h-3.5" /> Receive on Local Network
                    </button>
                  )}
                </div>

                {lanStatus?.active && (
                  <div className="p-3 rounded bg-app-input border border-app-accent/40 flex flex-wrap items-center justify-between gap-2 font-mono">
                    <span>Address: <strong>{lanStatus.address}</strong></span>
                    <span>One-Time PIN: <strong className="text-app-accent-soft">{lanStatus.pairingPin}</strong></span>
                  </div>
                )}

                <div className="flex flex-wrap items-center gap-2">
                  <input
                    type="text"
                    value={pairAddr}
                    onChange={(e) => setPairAddr(e.target.value)}
                    placeholder="Peer LAN address (e.g., 192.168.1.24:51234)"
                    className="input flex-1 min-w-[200px] font-mono"
                  />
                  <input
                    type="text"
                    value={pairPin}
                    onChange={(e) => setPairPin(e.target.value)}
                    placeholder="6-digit PIN"
                    maxLength={6}
                    className="input w-32 font-mono"
                  />
                  <button
                    type="button"
                    disabled={!pairAddr.trim() || !pairPin.trim() || Boolean(busy) || !syncCfg.experimentalLanEnabled}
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
                    className="btn-primary"
                  >
                    Pair New Device
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* TAB 3: TRANSFERS & WORK HANDOFF */}
      {subTab === 'transfers' && (
        <div className="space-y-4">
          <div className="surface p-5 space-y-4">
            <div className="space-y-0.5">
              <h2 className="text-sm font-semibold text-app-text">Move Unfinished Work Safely</h2>
              <p className="text-xs text-app-muted">
                Create an encrypted <code className="font-mono">.gmshelf</code> snapshot to continue uncommitted changes on another laptop, or review an existing snapshot before applying it.
              </p>
            </div>

            <div className="p-3 rounded-md bg-app-input/70 border border-app-border space-y-2.5 text-xs">
              <label className="flex items-start gap-2.5 cursor-pointer">
                <input
                  type="checkbox"
                  checked={includeEnv}
                  onChange={(e) => setIncludeEnv(e.target.checked)}
                  className="mt-0.5 rounded border-app-border"
                />
                <div>
                  <div className="font-medium text-app-text">Include encrypted environment files</div>
                  <div className="text-app-muted">
                    Off by default. Adds protected environment vault files to the transfer — raw plaintext <code className="font-mono">.env</code> files are never attached.
                  </div>
                </div>
              </label>

              <div>
                <button
                  type="button"
                  onClick={() => setShowPassphrase((v) => !v)}
                  className="text-app-accent-soft hover:underline text-xs"
                >
                  {showPassphrase ? 'Hide transfer passphrase' : '+ Add optional transfer passphrase (for unpaired devices)'}
                </button>
                {showPassphrase && (
                  <input
                    type="password"
                    value={passphrase}
                    onChange={(e) => setPassphrase(e.target.value)}
                    placeholder="Optional password to unlock this snapshot on any unpaired computer"
                    className="input mt-2"
                  />
                )}
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2.5">
              {activeRepoPath && (
                <button
                  type="button"
                  disabled={Boolean(busy)}
                  onClick={async () => {
                    const out = await saveFileDialog(
                      'Export Encrypted Project Snapshot',
                      `${activeRepoPath.split(/[\\/]/).pop() || 'repo'}.gmshelf`
                    );
                    if (!out) return;
                    setBusy('export');
                    try {
                      const res = await exportRepoShelfBundle(activeRepoPath, out, passphrase, includeEnv);
                      toast(`Exported ${res.manifest.repoName} cleanly`, 'success');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-primary"
                >
                  {busy === 'export' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <PackageOpen className="w-3.5 h-3.5" />}
                  Export Project ({activeRepoPath.split(/[\\/]/).pop()})
                </button>
              )}

              <button
                type="button"
                disabled={Boolean(busy)}
                onClick={async () => {
                  const file = await selectFile('Choose Snapshot File (.gmshelf)', '*.gmshelf');
                  if (!file) return;
                  const dest = await selectDirectory('Choose Target Repository Folder');
                  if (!dest) return;
                  setBusy('import');
                  try {
                    const preview = await importRepoShelfBundle(file, dest, passphrase, false);
                    setPendingPreview({ file, dest, result: preview });
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy('');
                  }
                }}
                className="btn-secondary"
              >
                <Download className="w-3.5 h-3.5" />
                Choose Snapshot to Import...
              </button>
            </div>

            {/* Dry-Run Preview Before Restoring */}
            {pendingPreview && (
              <div className="p-4 rounded-lg border border-app-accent/50 bg-app-input space-y-3 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <div className="font-semibold text-app-text">
                      Import Preview: {pendingPreview.result.manifest.repoName} → {pendingPreview.result.targetRepoDir}
                    </div>
                    <div className="text-app-ok">Nothing has been changed yet. Review files below before applying.</div>
                  </div>
                  <button type="button" onClick={() => setPendingPreview(null)} className="btn-ghost">
                    Cancel
                  </button>
                </div>

                <div className="grid grid-cols-2 sm:grid-cols-3 gap-2 text-xs">
                  <div className="p-2 rounded bg-app-surface border border-app-border">
                    Files to add: <strong className="text-app-text">{pendingPreview.result.previewAdded?.length ?? 0}</strong>
                  </div>
                  <div className="p-2 rounded bg-app-surface border border-app-border">
                    Files to update: <strong className="text-app-text">{pendingPreview.result.previewChanged?.length ?? 0}</strong>
                  </div>
                  <div className="p-2 rounded bg-app-surface border border-app-border">
                    Encrypted env files: <strong className="text-app-text">{pendingPreview.result.previewEnvFiles?.length ?? 0}</strong>
                  </div>
                </div>

                {pendingPreview.result.conflictDetail && (
                  <div className="p-2.5 rounded bg-app-warn/10 border border-app-warn/40 text-app-warn space-y-1.5">
                    <div className="flex items-start gap-2">
                      <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" />
                      <span>{pendingPreview.result.conflictDetail}</span>
                    </div>
                    {pendingPreview.result.conflictFiles && pendingPreview.result.conflictFiles.length > 0 && (
                      <div className="pl-6 text-[11px] font-mono">
                        Colliding edits: {pendingPreview.result.conflictFiles.join(', ')}
                      </div>
                    )}
                  </div>
                )}

                <div className="flex flex-wrap justify-end gap-2">
                  {pendingPreview.result.conflictFiles && pendingPreview.result.conflictFiles.length > 0 && (
                    <button
                      type="button"
                      disabled={Boolean(busy)}
                      onClick={async () => {
                        const { file, githubItem, dest } = pendingPreview;
                        setBusy('apply-keep-both');
                        try {
                          const res = githubItem
                            ? await pullGitHubVaultSnapshotWithStrategy(
                                githubItem.accountName,
                                githubItem.snapshotPath,
                                dest,
                                passphrase,
                                true,
                                true,
                                'keep-both',
                              )
                            : await importRepoShelfBundleWithStrategy(file || '', dest, passphrase, true, true, 'keep-both');
                          toast(
                            res.savedConflictDir
                              ? `Kept local edits untouched & saved incoming conflicts in ${res.savedConflictDir}`
                              : `Applied ${res.manifest.repoName} safely`,
                            'info',
                          );
                          setPendingPreview(null);
                          await onImportedRepo(res.targetRepoDir);
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className="btn-secondary"
                    >
                      {busy === 'apply-keep-both' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                      Keep Both Safely
                    </button>
                  )}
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
                            ? `Saved safely on separate branch (${res.importedRef})`
                            : `Applied ${res.manifest.repoName} (${res.filesRestored} file(s), ${res.envRestored} env file(s))`,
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
                    className="btn-primary"
                  >
                    {busy === 'apply-import' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    Apply Changes
                  </button>
                </div>
              </div>
            )}
          </div>

          {/* Incoming Snapshots (Vault + Folder) */}
          {(vaultInbox.length > 0 || inbox.length > 0) && (
            <div className="surface p-5 space-y-3">
              <h3 className="text-sm font-semibold text-app-text">
                Incoming Snapshots ({vaultInbox.length + inbox.length})
              </h3>
              <div className="divide-y divide-app-border border border-app-border rounded-md">
                {vaultInbox.map((item) => (
                  <div key={item.snapshotPath} className="p-3 flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="min-w-0">
                      <div className="font-semibold text-app-text flex items-center gap-1.5">
                        <span className="font-mono">{item.manifest.repoName}</span>
                        <span className="text-app-dim">from {item.manifest.deviceName}</span>
                      </div>
                      <div className="text-app-muted truncate">
                        branch <code className="font-mono">{item.manifest.branch}</code> · {(item.sizeBytes / 1024).toFixed(1)} KB
                        {item.localMatchPath ? ` · matched ${item.localMatchPath}` : ''}
                      </div>
                    </div>
                    <button
                      type="button"
                      disabled={Boolean(busy)}
                      onClick={async () => {
                        const dest = item.localMatchPath || (await selectDirectory(`Resume ${item.manifest.repoName} into Folder`));
                        if (!dest) return;
                        setBusy(`ghpull:${item.snapshotPath}`);
                        try {
                          const preview = await pullGitHubVaultSnapshot(item.accountName, item.snapshotPath, dest, passphrase, false, false);
                          setPendingPreview({ githubItem: item, dest, result: preview });
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className="btn-primary py-1"
                    >
                      Preview &amp; Resume
                    </button>
                  </div>
                ))}

                {inbox.map((item) => (
                  <div key={item.path} className="p-3 flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="min-w-0">
                      <div className="font-mono font-semibold text-app-text">{item.repoName} · #{item.snapshotId}</div>
                      <div className="text-app-muted">Sync Folder · {(item.sizeBytes / 1024).toFixed(1)} KB</div>
                    </div>
                    <button
                      type="button"
                      disabled={Boolean(busy)}
                      onClick={async () => {
                        const dest = await selectDirectory(`Pull ${item.repoName} into Folder`);
                        if (!dest) return;
                        setBusy(`pull:${item.snapshotId}`);
                        try {
                          const preview = await importRepoShelfBundle(item.path, dest, passphrase, false);
                          setPendingPreview({ file: item.path, dest, result: preview });
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className="btn-secondary py-1"
                    >
                      Preview Snapshot
                    </button>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      {/* Revoke Device Access Confirmation */}
      <ConfirmModal
        open={Boolean(revokeTarget)}
        onClose={() => setRevokeTarget(null)}
        danger
        busy={busy === `revoke:${revokeTarget?.deviceId}`}
        title={`Remove Access for ${revokeTarget?.deviceName || 'Device'}?`}
        description="Removes this device from your trusted recipient registry so future snapshots and .env vaults are no longer encrypted for it. Note: copies already decrypted earlier on that computer cannot be erased remotely."
        confirmLabel="Remove Device Access"
        onConfirm={async () => {
          if (!revokeTarget) return;
          setBusy(`revoke:${revokeTarget.deviceId}`);
          try {
            await revokeTrustedDevice(revokeTarget.deviceId);
            toast(`Revoked trust for ${revokeTarget.deviceName}`, 'success');
            setRevokeTarget(null);
            await loadAll();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusy('');
          }
        }}
      />

      {/* Explicit Confirmation for One-Time Transfer Outside Approved Allowlist */}
      <ConfirmModal
        open={oneOffConfirmOpen}
        onClose={() => setOneOffConfirmOpen(false)}
        busy={busy === 'oneoff'}
        title="Project Not in Approved Sync List"
        description={`${activeRepoPath.split(/[\\/]/).pop()} is currently outside your approved projects list. Send a one-time encrypted transfer to ${syncCfg.policy} without adding it permanently?`}
        confirmLabel="Send One-Time Transfer"
        onConfirm={async () => {
          if (!activeRepoPath) return;
          setBusy('oneoff');
          try {
            const r = await sendOneOffTransfer(activeRepoPath, passphrase, '', Boolean(syncCfg.autoIncludeEnv));
            toast(`Sent one-time transfer via ${r.routeUsed}`, 'success');
            setOneOffConfirmOpen(false);
            await loadAll();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusy('');
          }
        }}
      />
    </div>
  );
}
