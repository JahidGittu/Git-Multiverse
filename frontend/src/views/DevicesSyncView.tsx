import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Cloud,
  Copy,
  Download,
  FolderGit2,
  FolderOpen,
  Laptop,
  Loader2,
  Lock,
  LogOut,
  PackageOpen,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Send,
  ShieldAlert,
  ShieldCheck,
  Upload,
  UserCheck,
  Wifi,
  WifiOff,
  XCircle,
} from 'lucide-react';
import ConfirmModal from '../components/ConfirmModal';
import Modal from '../components/Modal';
import StatusPill from '../components/StatusPill';
import { ProjectSelectionPanel, normalizeRepoPathKey } from '../components/SyncScopePickerModal';
import {
  approveTrustedDevice,
  autoSyncAllDevices,
  disconnectGitHubSyncAccount,
  discoverLANPeers,
  exportRepoShelfBundle,
  getAccounts,
  getSyncConfig,
  importRepoShelfBundle,
  importRepoShelfBundleWithStrategy,
  listDeviceTrustRecords,
  listGitHubVaultSnapshots,
  listSyncFolderSnapshots,
  pairLANDevice,
  pullGitHubVaultSnapshot,
  pullGitHubVaultSnapshotWithStrategy,
  purgeTrustedDevice,
  revokeTrustedDevice,
  saveFileDialog,
  saveSyncConfig,
  selectDirectory,
  selectFile,
  sendOneOffTransfer,
  sendSmartSync,
  setLANEnabled,
  splitQuickLanPairCode,
  startLANReceiveSession,
  stopLANReceiveSession,
  syncGitHubDeviceRing,
} from '../api';
import type {
  Account,
  DeviceTrustRecord,
  FolderSnapshotSummary,
  GitHubVaultSnapshotSummary,
  LANPeerBeacon,
  LANReceiveStatus,
  RepoScanResult,
  ShelfImportResult,
  SyncConfig,
  SyncRoutingPolicy,
} from '../api/types';
import { useToast } from '../components/Toast';

export type DevicesSubTab = 'overview' | 'devices' | 'scope' | 'transfers' | 'shelf';

interface DevicesSyncViewProps {
  activeRepoPath: string;
  seedRepos: RepoScanResult[];
  subTab?: DevicesSubTab;
  onSubTabChange?: (tab: DevicesSubTab) => void;
  onImportedRepo: (repoDir: string) => Promise<void>;
  onRefreshShell?: () => Promise<void>;
}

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
  subTab: controlledSub,
  onSubTabChange,
  onImportedRepo,
  onRefreshShell,
}: DevicesSyncViewProps) {
  const { toast } = useToast();
  const [internalSub, setInternalSub] = useState<DevicesSubTab>('overview');
  const subTab = controlledSub ?? internalSub;
  const setSubTab = (next: DevicesSubTab) => {
    setInternalSub(next);
    onSubTabChange?.(next);
  };

  const [syncCfg, setSyncCfg] = useState<SyncConfig>({ policy: 'paused', syncFolder: '', githubAccount: '' });
  const [preferredMethod, setPreferredMethod] = useState<Exclude<SyncRoutingPolicy, 'paused'>>('auto');
  const [accounts, setAccounts] = useState<Account[]>([]);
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
  const [showLANAdvanced, setShowLANAdvanced] = useState(false);
  const [copiedId, setCopiedId] = useState('');
  const [revokeTarget, setRevokeTarget] = useState<DeviceTrustRecord | null>(null);
  const [syncAccountModalOpen, setSyncAccountModalOpen] = useState(false);
  const [pendingSyncIntent, setPendingSyncIntent] = useState<
    | null
    | { type: 'enable'; method: Exclude<SyncRoutingPolicy, 'paused'> }
    | { type: 'check' }
    | { type: 'switch' }
  >(null);
  const [selectedSyncAccountCandidate, setSelectedSyncAccountCandidate] = useState('');
  const [disconnectModalOpen, setDisconnectModalOpen] = useState(false);
  const [removeSelfOnDisconnect, setRemoveSelfOnDisconnect] = useState(false);
  const [deleteFromVaultChecked, setDeleteFromVaultChecked] = useState(true);
  const [oneOffConfirmOpen, setOneOffConfirmOpen] = useState(false);
  const [discoveredPeers, setDiscoveredPeers] = useState<LANPeerBeacon[]>([]);
  const [deviceFilter, setDeviceFilter] = useState<'trusted' | 'all' | 'pending' | 'revoked'>('trusted');
  const [pendingPreview, setPendingPreview] = useState<{
    file?: string;
    githubItem?: GitHubVaultSnapshotSummary;
    dest: string;
    result: ShelfImportResult;
  } | null>(null);

  // Design spec UI states
  const [deviceSearch, setDeviceSearch] = useState('');
  const [selectedDeviceId, setSelectedDeviceId] = useState<string>('');
  const [transferFilter, setTransferFilter] = useState<'all' | 'vault' | 'folder'>('all');
  const [transferSearch, setTransferSearch] = useState('');
  const [shelfSearch, setShelfSearch] = useState('');
  const [selectedShelfKey, setSelectedShelfKey] = useState<string>('');

  const loadAll = useCallback(async () => {
    try {
      const [cfg, devs, snaps, acctList] = await Promise.all([
        getSyncConfig(),
        listDeviceTrustRecords().catch(() => []),
        listSyncFolderSnapshots().catch(() => []),
        getAccounts().catch(() => []),
      ]);
      setSyncCfg(cfg);
      setAccounts(acctList);
      if (cfg.policy !== 'paused') {
        setPreferredMethod(cfg.policy);
      }
      setDevices(devs);
      setInbox(snaps);
      if (cfg.policy === 'auto' || cfg.policy === 'github-vault') {
        void listGitHubVaultSnapshots()
          .then(async (ghSnaps) => {
            setVaultInbox(ghSnaps);
            const refreshedDevs = await listDeviceTrustRecords().catch(() => null);
            if (refreshedDevs) {
              setDevices(refreshedDevs);
            }
          })
          .catch(() => {});
      } else {
        setVaultInbox([]);
      }
    } catch {
      // Keep page resilient when offline
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const approvedRepos = syncCfg.syncScope === 'selected' ? syncCfg.watchedRepos || [] : [];
  const syncEnabled = syncCfg.policy !== 'paused';
  const githubSyncAccounts = useMemo(
    () => accounts.filter((a) => a.provider.toLowerCase() === 'github' && a.has_token),
    [accounts]
  );
  const connectedSyncAccountName = (syncCfg.githubAccount || '').trim();
  const connectedSyncAccount = useMemo(
    () =>
      accounts.find((a) => a.name.toLowerCase() === connectedSyncAccountName.toLowerCase()) || null,
    [accounts, connectedSyncAccountName]
  );
  const connectedSyncHandle = connectedSyncAccount?.username || connectedSyncAccountName;
  const activeRouteUsesCloud = (syncEnabled ? syncCfg.policy : preferredMethod) === 'auto' ||
    (syncEnabled ? syncCfg.policy : preferredMethod) === 'github-vault';
  const activeRepoIsApproved =
    Boolean(activeRepoPath) &&
    approvedRepos.some((p) => normalizeRepoPathKey(p) === normalizeRepoPathKey(activeRepoPath));

  const pendingDevices = useMemo(
    () => devices.filter((d) => !d.isSelf && d.trustStatus === 'pending'),
    [devices]
  );
  const tamperDevices = useMemo(
    () => pendingDevices.filter((d) => Boolean(d.tamperAlert && d.tamperAlert.trim())),
    [pendingDevices]
  );
  const trustedDevices = useMemo(
    () => devices.filter((d) => d.isSelf || d.trustStatus === 'trusted'),
    [devices]
  );
  const revokedDevices = useMemo(
    () => devices.filter((d) => !d.isSelf && d.trustStatus === 'revoked'),
    [devices]
  );
  const selfDevice = useMemo(
    () => devices.find((d) => d.isSelf) || devices[0] || null,
    [devices]
  );
  const selectedDevice = useMemo(
    () => devices.find((d) => d.deviceId === selectedDeviceId) || trustedDevices[0] || devices[0] || null,
    [devices, selectedDeviceId, trustedDevices]
  );
  const filteredDevices = useMemo(() => {
    let base: DeviceTrustRecord[];
    switch (deviceFilter) {
      case 'trusted':
        base = trustedDevices;
        break;
      case 'pending':
        base = pendingDevices;
        break;
      case 'revoked':
        base = revokedDevices;
        break;
      default:
        base = [...trustedDevices, ...pendingDevices, ...revokedDevices];
        break;
    }
    const q = deviceSearch.trim().toLowerCase();
    if (!q) return base;
    return base.filter(
      (d) =>
        (d.deviceName || '').toLowerCase().includes(q) ||
        d.deviceId.toLowerCase().includes(q) ||
        d.source.toLowerCase().includes(q)
    );
  }, [deviceFilter, deviceSearch, pendingDevices, revokedDevices, trustedDevices]);

  const combinedShelfPackages = useMemo(() => {
    const list: {
      key: string;
      kind: 'vault' | 'folder';
      title: string;
      subtitle: string;
      branch: string;
      sizeLabel: string;
      statusLabel: string;
      rawVault?: GitHubVaultSnapshotSummary;
      rawFolder?: FolderSnapshotSummary;
    }[] = [];
    for (const v of vaultInbox) {
      list.push({
        key: `v:${v.snapshotPath}`,
        kind: 'vault',
        title: v.manifest.repoName,
        subtitle: `From ${v.manifest.deviceName} · ${v.accountName}`,
        branch: v.manifest.branch || 'main',
        sizeLabel: `${(v.sizeBytes / 1024).toFixed(1)} KB`,
        statusLabel: v.localMatchPath ? 'Ready to resume' : 'Review required',
        rawVault: v,
      });
    }
    for (const f of inbox) {
      list.push({
        key: `f:${f.path}`,
        kind: 'folder',
        title: f.repoName,
        subtitle: `Sync Folder · #${f.snapshotId}`,
        branch: 'snapshot',
        sizeLabel: `${(f.sizeBytes / 1024).toFixed(1)} KB`,
        statusLabel: 'Saved locally',
        rawFolder: f,
      });
    }
    return list;
  }, [vaultInbox, inbox]);

  const filteredShelf = useMemo(() => {
    const q = shelfSearch.trim().toLowerCase();
    if (!q) return combinedShelfPackages;
    return combinedShelfPackages.filter(
      (p) => p.title.toLowerCase().includes(q) || p.subtitle.toLowerCase().includes(q) || p.branch.toLowerCase().includes(q)
    );
  }, [combinedShelfPackages, shelfSearch]);

  const selectedPackage = useMemo(
    () => combinedShelfPackages.find((p) => p.key === selectedShelfKey) || combinedShelfPackages[0] || null,
    [combinedShelfPackages, selectedShelfKey]
  );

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

  const openConnectSyncModal = (
    intent:
      | { type: 'enable'; method: Exclude<SyncRoutingPolicy, 'paused'> }
      | { type: 'check' }
      | { type: 'switch' }
  ) => {
    const existing = connectedSyncAccountName;
    const defaultTokenAcct =
      githubSyncAccounts.find((a) => a.name.toLowerCase() === existing.toLowerCase()) ||
      githubSyncAccounts.find((a) => a.is_default) ||
      githubSyncAccounts[0] ||
      null;
    setSelectedSyncAccountCandidate(defaultTokenAcct?.name || existing || '');
    setPendingSyncIntent(intent);
    setSyncAccountModalOpen(true);
  };

  const confirmConnectSyncAccount = async () => {
    const chosen = selectedSyncAccountCandidate.trim();
    if (!chosen) return;
    const intent = pendingSyncIntent;
    const chosenAcct = githubSyncAccounts.find((a) => a.name.toLowerCase() === chosen.toLowerCase());
    const chosenLabel = chosenAcct?.username ? `@${chosenAcct.username}` : chosen;

    if (intent?.type === 'enable') {
      if (approvedRepos.length === 0) {
        const ok = await persistConfig(
          { ...syncCfg, githubAccount: chosen },
          `Connected sync account ${chosenLabel} — now select at least 1 project to enable sync`
        );
        if (ok) {
          setSyncAccountModalOpen(false);
          setPendingSyncIntent(null);
          setSubTab('scope');
          setEditingProjects(true);
          await loadAll();
        }
        return;
      }
      const ok = await persistConfig(
        {
          ...syncCfg,
          githubAccount: chosen,
          policy: intent.method,
          syncScope: 'selected',
          watchedRepos: approvedRepos,
        },
        `Connected ${chosenLabel} & enabled sync for ${approvedRepos.length} project(s)`
      );
      if (ok) {
        setSyncAccountModalOpen(false);
        setPendingSyncIntent(null);
        setBusy('refresh');
        try {
          await syncGitHubDeviceRing().catch(() => 0);
          await loadAll();
        } finally {
          setBusy('');
        }
      }
      return;
    }

    const ok = await persistConfig(
      { ...syncCfg, githubAccount: chosen },
      intent?.type === 'check'
        ? `Connected ${chosenLabel} — checking your Private Sync Vault...`
        : `Switched cloud sync account to ${chosenLabel}`
    );
    if (ok) {
      setSyncAccountModalOpen(false);
      setPendingSyncIntent(null);
      setBusy('refresh');
      try {
        await syncGitHubDeviceRing().catch(() => 0);
        await loadAll();
      } finally {
        setBusy('');
      }
    }
  };

  const handleToggleSyncEnabled = async () => {
    if (syncEnabled) {
      await persistConfig({ ...syncCfg, policy: 'paused' }, 'Sync paused — nothing will upload automatically');
      return;
    }
    const targetMethod = preferredMethod;
    if (targetMethod === 'lan-only' && !syncCfg.experimentalLanEnabled) {
      toast('Enable Direct Wi-Fi LAN pairing under Devices before selecting Local Network Only', 'warning');
      return;
    }
    if (targetMethod === 'folder' && !syncCfg.syncFolder?.trim()) {
      setSubTab('scope');
      toast('Choose a Sync Folder destination before enabling Sync Folder mode', 'warning');
      return;
    }
    if ((targetMethod === 'auto' || targetMethod === 'github-vault') && !connectedSyncAccountName) {
      openConnectSyncModal({ type: 'enable', method: targetMethod });
      return;
    }
    if (approvedRepos.length === 0) {
      setSubTab('scope');
      setEditingProjects(true);
      toast('Select at least one approved project before enabling sync', 'info');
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

  const openRemoveDeviceModal = (d: DeviceTrustRecord) => {
    setDeleteFromVaultChecked(d.source === 'github-vault');
    setRevokeTarget(d);
  };

  const handleToggleLAN = async () => {
    setBusy('toggle-lan');
    try {
      const next = await setLANEnabled(!syncCfg.experimentalLanEnabled);
      setSyncCfg(next);
      if (!next.experimentalLanEnabled && lanStatus?.active) {
        await stopLANReceiveSession().catch(() => {});
        setLanStatus(null);
      }
      if (next.experimentalLanEnabled) {
        toast('Same-Network Wi-Fi LAN enabled on this PC', 'success');
      } else {
        toast('Same-Network Wi-Fi LAN disabled', 'info');
      }
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy('');
    }
  };

  const handleScanLAN = async () => {
    setBusy('scan-lan');
    try {
      const peers = await discoverLANPeers();
      setDiscoveredPeers(peers);
      if (peers.length === 0) {
        toast('No active GitMultiverse LAN receivers detected on this Wi-Fi right now.', 'info');
      } else {
        toast(`Found ${peers.length} active receiver(s) on your Wi-Fi`, 'success');
      }
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy('');
    }
  };

  const refreshRing = async () => {
    const effectiveRoute = syncEnabled ? syncCfg.policy : preferredMethod;
    if ((effectiveRoute === 'auto' || effectiveRoute === 'github-vault') && !connectedSyncAccountName) {
      openConnectSyncModal({ type: 'check' });
      return;
    }
    setBusy('refresh');
    try {
      if (effectiveRoute === 'auto' || effectiveRoute === 'github-vault') {
        await syncGitHubDeviceRing().catch(() => 0);
      }
      await loadAll();
    } finally {
      setBusy('');
    }
  };

  const exportActiveRepoShelf = async () => {
    if (!activeRepoPath) {
      toast('Open a project in Projects first to package its uncommitted work.', 'info');
      return;
    }
    const out = await saveFileDialog(
      'Export Encrypted Project Snapshot',
      `${activeRepoPath.split(/[\\/]/).pop() || 'repo'}.gmshelf`
    );
    if (!out) return;
    setBusy('export');
    try {
      const res = await exportRepoShelfBundle(activeRepoPath, out, passphrase, includeEnv);
      toast(`Exported ${res.manifest.repoName} cleanly`, 'success');
      await loadAll();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy('');
    }
  };

  return (
    <div className="p-6 max-w-[1320px] mx-auto space-y-5">
      {/* SUB-VIEW 1: OVERVIEW (Design Spec download (14).svg) */}
      {subTab === 'overview' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">Devices &amp; Sync</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Connect trusted computers, control sync scope and transfer work safely across devices.
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0 flex-wrap">
              <button type="button" onClick={refreshRing} disabled={Boolean(busy)} className="btn-secondary">
                <RefreshCw className={`w-3.5 h-3.5 ${busy === 'refresh' ? 'animate-spin' : ''}`} />
                Check sync
              </button>
              <button type="button" onClick={() => setSubTab('devices')} className="btn-primary">
                <Plus className="w-3.5 h-3.5" /> Manage devices
              </button>
            </div>
          </div>

          {tamperDevices.length > 0 && (
            <div className="surface p-4 border-app-err/60 bg-app-err/5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs">
              <div className="flex items-start gap-2.5">
                <ShieldAlert className="w-4 h-4 text-app-err shrink-0 mt-0.5" />
                <div>
                  <div className="font-bold text-app-err">
                    Security Alert: Remote Device Key Changed ({tamperDevices.length})
                  </div>
                  <div className="text-app-muted mt-0.5">
                    {tamperDevices[0].deviceName || tamperDevices[0].deviceId}: {tamperDevices[0].tamperAlert}
                  </div>
                </div>
              </div>
              <button type="button" onClick={() => setSubTab('devices')} className="btn-danger py-1 text-xs shrink-0">
                Inspect &amp; Verify →
              </button>
            </div>
          )}

          {pendingDevices.length > tamperDevices.length && (
            <div className="banner-warn items-center justify-between">
              <div className="flex items-center gap-2">
                <AlertTriangle className="w-4 h-4 shrink-0" />
                <span>
                  <strong>
                    {pendingDevices.length - tamperDevices.length}{' '}
                    {pendingDevices.length - tamperDevices.length === 1 ? 'computer' : 'computers'}
                  </strong>{' '}
                  using your connected Sync Vault (
                  <code className="font-mono">{connectedSyncHandle ? `@${connectedSyncHandle}` : 'private vault'}</code>
                  ){' '}
                  {pendingDevices.length - tamperDevices.length === 1 ? 'wants' : 'want'} to sync.
                </span>
              </div>
              <button type="button" onClick={() => setSubTab('devices')} className="btn-secondary py-1 text-xs">
                Review {pendingDevices.length - tamperDevices.length === 1 ? 'Computer' : 'Computers'} →
              </button>
            </div>
          )}

          {/* 4 KPI Cards (download (14).svg) */}
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
            <button type="button" onClick={() => setSubTab('devices')} className="surface p-4 text-left space-y-2 hover:border-app-accent/50 transition-colors">
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Trusted devices</div>
              <div className="flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums text-app-text">{String(trustedDevices.length).padStart(2, '0')}</span>
                <span className="text-xs text-app-muted">connected locally</span>
              </div>
            </button>
            <button type="button" onClick={() => setSubTab('scope')} className="surface p-4 text-left space-y-2 hover:border-app-accent/50 transition-colors">
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Sync status</div>
              <div className="mt-1">
                <StatusPill tone={syncEnabled ? 'ok' : 'muted'} label={syncEnabled ? `Active · ${syncCfg.policy}` : 'Paused'} />
              </div>
              <div className="text-[11px] text-app-muted">
                {syncEnabled ? 'Auto-sync enabled for allowlist' : 'Manual encrypted transfers only'}
              </div>
            </button>
            <button type="button" onClick={() => setSubTab('scope')} className="surface p-4 text-left space-y-2 hover:border-app-accent/50 transition-colors">
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Approved projects</div>
              <div className="flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums text-app-text">{String(approvedRepos.length).padStart(2, '0')}</span>
                <span className="text-xs text-app-muted">in sync allowlist</span>
              </div>
            </button>
            <button type="button" onClick={() => setSubTab('transfers')} className="surface p-4 text-left space-y-2 hover:border-app-accent/50 transition-colors">
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Incoming packages</div>
              <div className="flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums text-app-text">{String(combinedShelfPackages.length).padStart(2, '0')}</span>
                <span className="text-xs text-app-muted">ready to inspect</span>
              </div>
            </button>
          </div>

          {/* 2x2 Summary Grid Matching download (14).svg */}
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <section className="surface p-5 space-y-3">
              <div className="flex items-center justify-between">
                <div>
                  <h2 className="text-sm font-bold text-app-text">Your devices</h2>
                  <p className="text-[11px] text-app-muted">
                    {connectedSyncAccountName
                      ? `Synced via private vault @${connectedSyncHandle}.`
                      : 'Local Git accounts stay isolated until you connect a Sync Account.'}
                  </p>
                </div>
                <button type="button" onClick={() => setSubTab('devices')} className="text-xs font-semibold text-app-accent-soft hover:underline">
                  Manage all →
                </button>
              </div>
              <div className="divide-y divide-app-border border border-app-border rounded-[9px]">
                {devices.length === 0 ? (
                  <div className="p-4 text-xs text-app-muted">This local computer is active.</div>
                ) : (
                  devices.slice(0, 3).map((d) => (
                    <div key={d.deviceId} className="px-3.5 py-2.5 flex items-center justify-between gap-2 text-xs">
                      <div className="flex items-center gap-2.5 min-w-0">
                        <Laptop className="w-4 h-4 text-app-accent shrink-0" />
                        <div className="min-w-0">
                          <div className="font-semibold text-app-text truncate">{d.deviceName || d.deviceId}</div>
                          <div className="text-[11px] font-mono text-app-dim truncate">{d.fingerprint || d.source}</div>
                        </div>
                      </div>
                      <StatusPill
                        tone={
                          d.tamperAlert
                            ? 'critical'
                            : d.isSelf || d.trustStatus === 'trusted'
                              ? 'ok'
                              : d.trustStatus === 'pending'
                                ? 'warn'
                                : 'muted'
                        }
                        label={
                          d.tamperAlert
                            ? 'Key Changed'
                            : d.isSelf
                              ? 'This device'
                              : d.trustStatus === 'trusted'
                                ? 'Trusted'
                                : d.trustStatus
                        }
                      />
                    </div>
                  ))
                )}
              </div>
            </section>

            <section className="surface p-5 space-y-3">
              <div className="flex items-center justify-between">
                <div>
                  <h2 className="text-sm font-bold text-app-text">Sync overview</h2>
                  <p className="text-[11px] text-app-muted">Fail-closed per-project synchronization boundary.</p>
                </div>
                <button type="button" onClick={() => setSubTab('scope')} className="text-xs font-semibold text-app-accent-soft hover:underline">
                  Edit scope →
                </button>
              </div>
              <div className="p-4 rounded-[9px] bg-app-input border border-app-border space-y-2.5">
                <div className="flex items-center justify-between gap-3">
                  <div className="space-y-0.5 text-xs">
                    <div className="font-semibold text-app-text">
                      {syncEnabled ? `Active via ${syncCfg.policy}` : 'Sync is paused on this device'}
                    </div>
                    <div className="text-app-muted">
                      {approvedRepos.length} {approvedRepos.length === 1 ? 'approved repository' : 'approved repositories'}
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={Boolean(busy)}
                    onClick={() => void handleToggleSyncEnabled()}
                    className={syncEnabled ? 'btn-secondary' : 'btn-primary'}
                  >
                    {syncEnabled ? 'Pause Sync' : 'Enable Sync'}
                  </button>
                </div>
                {connectedSyncAccountName ? (
                  <div className="pt-2 border-t border-app-border flex flex-wrap items-center justify-between gap-2 text-[11px]">
                    <div className="flex items-center gap-1.5 text-app-muted min-w-0">
                      <Cloud className="w-3.5 h-3.5 text-app-accent shrink-0" />
                      <span className="truncate">
                        Private Sync Vault:{' '}
                        <strong className="text-app-text">@{connectedSyncHandle}</strong>
                      </span>
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      <button
                        type="button"
                        onClick={() => openConnectSyncModal({ type: 'switch' })}
                        className="text-app-accent-soft hover:underline font-medium"
                      >
                        Switch
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          setRemoveSelfOnDisconnect(false);
                          setDisconnectModalOpen(true);
                        }}
                        className="text-app-err hover:underline font-medium"
                      >
                        Disconnect
                      </button>
                    </div>
                  </div>
                ) : (
                  <div className="pt-2 border-t border-app-border flex items-center justify-between gap-2 text-[11px] text-app-muted">
                    <span>Local-only mode: zero GitHub Vault contact until you choose one Sync Account.</span>
                    {activeRouteUsesCloud && (
                      <button
                        type="button"
                        onClick={() => openConnectSyncModal({ type: 'switch' })}
                        className="text-app-accent-soft hover:underline font-medium shrink-0"
                      >
                        Choose Account
                      </button>
                    )}
                  </div>
                )}
              </div>
            </section>

            <section className="surface p-5 space-y-3">
              <div className="flex items-center justify-between">
                <div>
                  <h2 className="text-sm font-bold text-app-text">Recent transfers</h2>
                  <p className="text-[11px] text-app-muted">Encrypted <code className="font-mono">.gmshelf</code> snapshots waiting on Vault or Folder.</p>
                </div>
                <button type="button" onClick={() => setSubTab('transfers')} className="text-xs font-semibold text-app-accent-soft hover:underline">
                  Transfer center →
                </button>
              </div>
              {combinedShelfPackages.length === 0 ? (
                <div className="p-4 rounded-[9px] bg-app-input border border-app-border text-xs text-app-muted">
                  No incoming encrypted snapshots queued yet.
                </div>
              ) : (
                <div className="divide-y divide-app-border border border-app-border rounded-[9px]">
                  {combinedShelfPackages.slice(0, 3).map((p) => (
                    <div key={p.key} className="px-3.5 py-2.5 flex items-center justify-between gap-2 text-xs">
                      <div className="min-w-0">
                        <div className="font-mono font-semibold text-app-text truncate">{p.title}</div>
                        <div className="text-[11px] text-app-muted truncate">{p.subtitle}</div>
                      </div>
                      <StatusPill tone="info" withIcon={false} label={p.sizeLabel} />
                    </div>
                  ))}
                </div>
              )}
            </section>

            <section className="surface p-5 space-y-3">
              <div className="flex items-center justify-between">
                <div>
                  <h2 className="text-sm font-bold text-app-text">Device safety</h2>
                  <p className="text-[11px] text-app-muted">Strict end-to-end recipient verification &amp; dry-run preview.</p>
                </div>
                <ShieldCheck className="w-4 h-4 text-app-ok" />
              </div>
              <div className="p-3.5 rounded-[9px] bg-app-input border border-app-border space-y-1.5 text-xs text-app-muted">
                <div className="flex items-center gap-2 text-app-text font-medium">
                  <CheckCircle2 className="w-3.5 h-3.5 text-app-ok shrink-0" /> Plaintext <code className="font-mono">.env</code> files are never transferred raw
                </div>
                <div className="flex items-center gap-2 text-app-text font-medium">
                  <CheckCircle2 className="w-3.5 h-3.5 text-app-ok shrink-0" /> Unapproved devices cannot decrypt future keys
                </div>
                <div className="flex items-center gap-2 text-app-text font-medium">
                  <CheckCircle2 className="w-3.5 h-3.5 text-app-ok shrink-0" /> Incoming imports always preview diff before merge
                </div>
              </div>
            </section>
          </div>
        </div>
      )}

      {/* SUB-VIEW 2: DEVICES & TRUST REGISTRY (Design Spec download (15).svg) */}
      {subTab === 'devices' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">Devices</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Manage registered computers and review their cryptographic trust status.
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <button type="button" onClick={refreshRing} disabled={Boolean(busy)} className="btn-secondary">
                <RefreshCw className={`w-3.5 h-3.5 ${busy === 'refresh' ? 'animate-spin' : ''}`} />
                {connectedSyncAccountName ? 'Sync Device Ring' : 'Connect Sync Account'}
              </button>
              <button type="button" onClick={() => setShowLANAdvanced((v) => !v)} className="btn-primary">
                <Wifi className="w-3.5 h-3.5" /> LAN Pairing
              </button>
            </div>
          </div>

          {connectedSyncAccountName ? (
            <div className="surface p-3.5 flex flex-wrap items-center justify-between gap-3 text-xs border-app-accent/35">
              <div className="flex items-center gap-2.5 min-w-0">
                <div className="w-8 h-8 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                  <Cloud className="w-4 h-4" />
                </div>
                <div className="min-w-0">
                  <div className="font-semibold text-app-text truncate">
                    Private Sync Vault: <code className="font-mono">@{connectedSyncHandle}/gitmultiverse-sync-vault</code>
                  </div>
                  <div className="text-[11px] text-app-muted truncate">
                    Only computers explicitly signed into @{connectedSyncHandle} appear here. Other local Git accounts remain separate.
                  </div>
                </div>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => openConnectSyncModal({ type: 'switch' })}
                  className="btn-secondary py-1 text-xs"
                >
                  Switch Account
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setRemoveSelfOnDisconnect(false);
                    setDisconnectModalOpen(true);
                  }}
                  className="btn-ghost py-1 text-xs text-app-err"
                >
                  <LogOut className="w-3.5 h-3.5" /> Disconnect
                </button>
              </div>
            </div>
          ) : (
            <div className="surface p-3.5 flex flex-wrap items-center justify-between gap-3 text-xs">
              <div className="flex items-center gap-2.5 min-w-0">
                <div className="w-8 h-8 rounded-[8px] bg-app-input border border-app-border flex items-center justify-center shrink-0 text-app-muted">
                  <Cloud className="w-4 h-4" />
                </div>
                <div className="min-w-0">
                  <div className="font-semibold text-app-text">Cloud Sync Disconnected (Local-Only)</div>
                  <div className="text-[11px] text-app-muted">
                    GitMultiverse keeps your local Git push/commit accounts strictly isolated until you connect one Sync Account.
                  </div>
                </div>
              </div>
              <button
                type="button"
                onClick={() => openConnectSyncModal({ type: 'switch' })}
                className="btn-secondary py-1 text-xs shrink-0"
              >
                <UserCheck className="w-3.5 h-3.5" /> Connect Sync Account
              </button>
            </div>
          )}

          {selfDevice && (
            <div className="surface p-4 flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-3 min-w-0">
                <div className="w-10 h-10 rounded-[9px] well-indigo flex items-center justify-center shrink-0">
                  <Laptop className="w-5 h-5" />
                </div>
                <div className="min-w-0">
                  <div className="text-sm font-bold text-app-text truncate">
                    Current device · {selfDevice.deviceName || 'This computer'}
                  </div>
                  <div className="text-xs font-mono text-app-muted truncate">{selfDevice.fingerprint}</div>
                </div>
              </div>
              <StatusPill tone="ok" label="This device is active locally" />
            </div>
          )}

          {pendingDevices.length > 0 && (
            <div className={`surface p-4 space-y-3 ${tamperDevices.length > 0 ? 'border-app-err/60 bg-app-err/5' : 'border-app-warn/50'}`}>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className={`flex items-center gap-2 text-xs font-semibold ${tamperDevices.length > 0 ? 'text-app-err' : 'text-app-warn'}`}>
                  {tamperDevices.length > 0 ? (
                    <ShieldAlert className="w-4 h-4 shrink-0" />
                  ) : (
                    <AlertTriangle className="w-4 h-4 shrink-0" />
                  )}
                  <span>
                    {tamperDevices.length > 0
                      ? `Security Quarantine & Pending Approval (${pendingDevices.length})`
                      : `Allow ${pendingDevices.length === 1 ? (pendingDevices[0].deviceName || 'Computer') : `${pendingDevices.length} Computers`} to Sync?`}
                  </span>
                </div>
              </div>
              <div className="divide-y divide-app-border border border-app-border rounded-md bg-app-input/40">
                {pendingDevices.map((d) => (
                    <div key={d.deviceId} className="p-3 flex flex-wrap items-center justify-between gap-3 text-xs">
                      <div className="space-y-1 min-w-0 flex-1">
                        <div className="font-semibold text-app-text flex items-center gap-2 flex-wrap">
                          <span>{d.deviceName || d.deviceId}</span>
                          {d.tamperAlert ? (
                            <StatusPill tone="critical" label="Key Changed — Quarantined" />
                          ) : (
                            <StatusPill tone="warn" withIcon={false} label="Waiting for Approval" />
                          )}
                        </div>
                        <div className="text-[11px] text-app-muted">
                          Requested via <code className="font-mono">@{connectedSyncHandle || 'private-vault'}</code>{' '}
                          · Fingerprint: <code className="font-mono text-app-dim">{d.fingerprint}</code>
                        </div>
                        {d.tamperAlert && (
                          <div className="p-2 rounded bg-app-err/10 border border-app-err/40 text-app-err text-[11px] font-medium">
                            {d.tamperAlert}
                          </div>
                        )}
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
                          <CheckCircle2 className="w-3.5 h-3.5" /> {d.tamperAlert ? 'Re-Approve Key' : 'Allow Computer'}
                        </button>
                        <button type="button" onClick={() => openRemoveDeviceModal(d)} className="btn-danger py-1">
                          Remove
                        </button>
                      </div>
                    </div>
                ))}
              </div>
            </div>
          )}

          {/* Registered Devices Table + Selected Inspector (Design Spec) */}
          <div className="surface overflow-hidden">
            <div className="px-5 py-4 border-b border-app-border flex flex-col lg:flex-row lg:items-center justify-between gap-3">
              <div>
                <h2 className="text-sm font-bold text-app-text">
                  {deviceFilter === 'trusted'
                    ? `Trusted devices (${filteredDevices.length})`
                    : deviceFilter === 'pending'
                      ? `Pending devices (${filteredDevices.length})`
                      : deviceFilter === 'revoked'
                        ? `Revoked devices (${filteredDevices.length})`
                        : `All registered devices (${filteredDevices.length})`}
                </h2>
                <p className="text-[11px] text-app-muted">Device identity and cryptographic trust are managed per machine key.</p>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <div className="inline-flex rounded-md border border-app-border bg-app-input p-0.5 text-[11px]">
                  {(
                    [
                      ['trusted', `Trusted (${trustedDevices.length})`],
                      ['pending', `Pending (${pendingDevices.length})`],
                      ['all', `All (${trustedDevices.length + pendingDevices.length + revokedDevices.length})`],
                      ...(revokedDevices.length > 0 ? [['revoked', `Revoked (${revokedDevices.length})`] as const] : []),
                    ] as const
                  ).map(([val, lbl]) => (
                    <button
                      key={val}
                      type="button"
                      onClick={() => setDeviceFilter(val)}
                      className={`px-2.5 py-1 rounded font-medium transition-colors ${
                        deviceFilter === val
                          ? 'bg-app-accent text-white'
                          : 'text-app-muted hover:text-app-text'
                      }`}
                    >
                      {lbl}
                    </button>
                  ))}
                </div>
                <div className="relative min-w-[190px]">
                  <Search className="w-3.5 h-3.5 text-app-dim absolute left-2.5 top-1/2 -translate-y-1/2" />
                  <input
                    value={deviceSearch}
                    onChange={(e) => setDeviceSearch(e.target.value)}
                    placeholder="Search devices..."
                    className="input pl-8 py-1 text-xs min-h-[32px]"
                  />
                </div>
              </div>
            </div>

            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse text-xs">
                <thead>
                  <tr className="border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                    <th className="py-2.5 px-5">Device</th>
                    <th className="py-2.5 px-3">Source</th>
                    <th className="py-2.5 px-3">Registration</th>
                    <th className="py-2.5 px-3">Trust</th>
                    <th className="py-2.5 px-5 text-right">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-app-border">
                  {filteredDevices.map((d) => {
                    const isSel = selectedDevice?.deviceId === d.deviceId;
                    return (
                      <tr
                        key={d.deviceId}
                        onClick={() => setSelectedDeviceId(d.deviceId)}
                        className={`cursor-pointer transition-colors ${isSel ? 'bg-app-selected/35' : 'hover:bg-app-hover/50'}`}
                      >
                        <td className="py-3.5 px-5">
                          <div className="font-semibold text-app-text">{d.deviceName || d.deviceId}</div>
                          <div className="font-mono text-[11px] text-app-dim">{d.deviceId}</div>
                        </td>
                        <td className="py-3.5 px-3 text-app-muted capitalize">{d.source}</td>
                        <td className="py-3.5 px-3">
                          <span className="pill-accent">{d.isSelf ? 'Local' : 'Registered'}</span>
                        </td>
                        <td className="py-3.5 px-3">
                          <StatusPill
                            tone={
                              d.tamperAlert
                                ? 'critical'
                                : d.isSelf || d.trustStatus === 'trusted'
                                  ? 'ok'
                                  : d.trustStatus === 'pending'
                                    ? 'warn'
                                    : 'muted'
                            }
                            label={
                              d.tamperAlert
                                ? 'Key Changed'
                                : d.isSelf
                                  ? 'Trusted (Self)'
                                  : d.trustStatus === 'trusted'
                                    ? 'Verified'
                                    : d.trustStatus
                            }
                          />
                        </td>
                        <td className="py-3.5 px-5 text-right" onClick={(e) => e.stopPropagation()}>
                          {!d.isSelf && (
                            <button type="button" onClick={() => openRemoveDeviceModal(d)} className="btn-danger py-1 px-2.5 min-h-[28px] text-[11px]">
                              {d.trustStatus === 'trusted' ? 'Revoke' : 'Remove'}
                            </button>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            {selectedDevice && (
              <div className="m-4 p-4 rounded-[9px] bg-app-input border border-app-border space-y-3 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="font-bold text-app-text">
                    Selected device: {selectedDevice.deviceName || selectedDevice.deviceId}
                  </div>
                  <div className="flex items-center gap-2">
                    {selectedDevice.fingerprint && (
                      <button
                        type="button"
                        onClick={() => {
                          void navigator.clipboard?.writeText(selectedDevice.fingerprint || '');
                          setCopiedId(selectedDevice.deviceId);
                          window.setTimeout(() => setCopiedId(''), 1400);
                        }}
                        className="btn-secondary py-1 text-[11px]"
                      >
                        {copiedId === selectedDevice.deviceId ? <Check className="w-3 h-3 text-app-ok" /> : <Copy className="w-3 h-3" />}
                        Copy Fingerprint
                      </button>
                    )}
                    {!selectedDevice.isSelf && selectedDevice.trustStatus === 'pending' && (
                      <button
                        type="button"
                        onClick={async () => {
                          await approveTrustedDevice(selectedDevice.deviceId);
                          toast(`Allowed ${selectedDevice.deviceName} to sync`, 'success');
                          await loadAll();
                        }}
                        className="btn-primary py-1 text-[11px]"
                      >
                        Allow Computer
                      </button>
                    )}
                    {!selectedDevice.isSelf && (
                      <button type="button" onClick={() => openRemoveDeviceModal(selectedDevice)} className="btn-danger py-1 text-[11px]">
                        {selectedDevice.trustStatus === 'trusted' ? 'Revoke device' : 'Remove from Vault'}
                      </button>
                    )}
                  </div>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 text-[11px]">
                  <div>
                    <div className="uppercase text-app-dim font-bold">Identifier</div>
                    <div className="font-mono text-app-text mt-0.5 truncate">{selectedDevice.deviceId}</div>
                  </div>
                  <div>
                    <div className="uppercase text-app-dim font-bold">Public Key Fingerprint</div>
                    <div className="font-mono text-app-text mt-0.5 truncate">{selectedDevice.fingerprint || 'Not recorded'}</div>
                  </div>
                  <div>
                    <div className="uppercase text-app-dim font-bold">Access Policy</div>
                    <div className="text-app-text mt-0.5">
                      {selectedDevice.isSelf ? 'Primary host session' : 'Explicit revocation required to remove future keys'}
                    </div>
                  </div>
                </div>
                {selectedDevice.tamperAlert && (
                  <div className="p-2.5 rounded bg-app-err/10 border border-app-err/40 text-app-err flex items-start gap-2 text-[11px] font-medium">
                    <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" />
                    <span>{selectedDevice.tamperAlert}</span>
                  </div>
                )}
              </div>
            )}
          </div>

          {revokedDevices.length > 0 && (
            <div className="text-xs text-app-dim">
              Revoked devices ({revokedDevices.length}): {revokedDevices.map((d) => `${d.deviceName} (${d.fingerprint})`).join(', ')}
            </div>
          )}

          {/* Direct LAN Pairing Disclosure (Same Wi-Fi Opt-In + Zero-Config Discovery) */}
          <div className="surface overflow-hidden">
            <button
              type="button"
              onClick={() => setShowLANAdvanced((v) => !v)}
              className="w-full px-5 py-3.5 flex items-center justify-between text-left hover:bg-app-hover/40 transition-colors"
            >
              <div className="flex items-center gap-2">
                {showLANAdvanced ? <ChevronDown className="w-4 h-4 text-app-muted" /> : <ChevronRight className="w-4 h-4 text-app-muted" />}
                <Wifi className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">Direct Local Network Connection (Same Wi-Fi)</span>
                <StatusPill
                  tone={syncCfg.experimentalLanEnabled ? 'ok' : 'info'}
                  withIcon={false}
                  label={syncCfg.experimentalLanEnabled ? 'Wi-Fi LAN On' : 'Optional · Local Only'}
                />
              </div>
              <span className="text-xs text-app-dim">
                {syncCfg.experimentalLanEnabled ? 'Zero-cloud direct transfer ready' : 'Using GitHub Private Vault across internet'}
              </span>
            </button>
            {showLANAdvanced && (
              <div className="px-5 py-4 border-t border-app-border space-y-3 text-xs">
                <div className="p-3 rounded bg-app-input border border-app-border flex flex-wrap items-center justify-between gap-3">
                  <div className="text-app-muted space-y-0.5 flex-1 min-w-[220px]">
                    <div className="font-semibold text-app-text">
                      {syncCfg.experimentalLanEnabled
                        ? 'Same-Network Wi-Fi LAN is enabled'
                        : 'GitHub Private Vault already syncs over any internet connection'}
                    </div>
                    <div>
                      Turn on Direct Wi-Fi LAN only when both PCs are on the same Wi-Fi and you want fast zero-cloud transfers.
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={Boolean(busy)}
                    onClick={() => void handleToggleLAN()}
                    className={syncCfg.experimentalLanEnabled ? 'btn-secondary' : 'btn-primary'}
                  >
                    {syncCfg.experimentalLanEnabled ? 'Disable Wi-Fi LAN' : 'Enable Wi-Fi LAN'}
                  </button>
                </div>

                {syncCfg.experimentalLanEnabled && (
                  <>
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
                          disabled={Boolean(busy)}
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
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={() => void handleScanLAN()}
                        className="btn-secondary"
                      >
                        <RefreshCw className={`w-3.5 h-3.5 ${busy === 'scan-lan' ? 'animate-spin' : ''}`} />
                        Scan Same Wi-Fi
                      </button>
                    </div>

                    {lanStatus?.active && (
                      <div className="p-3 rounded bg-app-input border border-app-accent/40 space-y-2 text-xs">
                        <div className="flex flex-wrap items-center justify-between gap-2 font-mono">
                          <span>Address: <strong>{lanStatus.address}</strong></span>
                          <span>One-Time PIN: <strong className="text-app-accent-soft">{lanStatus.pairingPin}</strong></span>
                        </div>
                        {lanStatus.pairCode && (
                          <div className="flex items-center justify-between gap-2 pt-2 border-t border-app-border">
                            <span className="font-mono text-[11px] text-app-muted truncate">Quick Pair Code: {lanStatus.pairCode}</span>
                            <button
                              type="button"
                              onClick={() => {
                                void navigator.clipboard?.writeText(lanStatus.pairCode || '');
                                toast('Copied quick pair code', 'success');
                              }}
                              className="btn-secondary py-1 text-[11px] shrink-0"
                            >
                              <Copy className="w-3 h-3" /> Copy Code
                            </button>
                          </div>
                        )}
                      </div>
                    )}

                    {discoveredPeers.length > 0 && (
                      <div className="p-2.5 rounded bg-app-input border border-app-border space-y-1.5">
                        <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">
                          Nearby GitMultiverse Receivers ({discoveredPeers.length})
                        </div>
                        {discoveredPeers.map((p) => (
                          <div key={p.deviceId} className="flex items-center justify-between gap-2 py-1">
                            <div className="min-w-0">
                              <div className="font-semibold text-app-text truncate">{p.deviceName}</div>
                              <div className="font-mono text-[11px] text-app-dim truncate">{p.address} · SPKI:{p.spkiShort}</div>
                            </div>
                            <button
                              type="button"
                              onClick={() => setPairAddr(p.address)}
                              className="btn-secondary py-1 text-[11px] shrink-0"
                            >
                              Select Peer
                            </button>
                          </div>
                        ))}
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
                        placeholder="Address (e.g. 192.168.1.24:51234) or paste gitm-lan://... code"
                        className="input flex-1 min-w-[220px] font-mono"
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
                        disabled={(!pairAddr.trim() || (!pairPin.trim() && !splitQuickLanPairCode(pairAddr))) || Boolean(busy)}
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
                        className="btn-primary"
                      >
                        Pair New Device
                      </button>
                    </div>
                  </>
                )}
              </div>
            )}
          </div>
        </div>
      )}

      {/* SUB-VIEW 3: SYNC SCOPE (Design Spec download (16).svg) */}
      {subTab === 'scope' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">Sync scope</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Choose which repositories and categories may enter encrypted work transfers.
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              {syncEnabled && (
                <button
                  type="button"
                  disabled={Boolean(busy)}
                  onClick={async () => {
                    setBusy('sync-all');
                    try {
                      const s = await autoSyncAllDevices(false);
                      const synced = s.syncedRepos?.length ?? 0;
                      toast(synced > 0 ? `Synced ${synced} approved project(s)` : 'Approved projects already up to date', 'success');
                      await loadAll();
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-secondary"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${busy === 'sync-all' ? 'animate-spin' : ''}`} />
                  Sync Approved Now
                </button>
              )}
              <button type="button" disabled={Boolean(busy)} onClick={() => void handleToggleSyncEnabled()} className={syncEnabled ? 'btn-secondary' : 'btn-primary'}>
                {syncEnabled ? 'Pause Sync' : 'Enable Sync'}
              </button>
            </div>
          </div>

          <div className="surface p-4 flex items-center justify-between gap-3 text-xs border-app-accent/35">
            <div className="flex items-center gap-3">
              <div className="w-9 h-9 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                <ShieldCheck className="w-4 h-4" />
              </div>
              <div>
                <div className="font-bold text-app-text">Choose data deliberately</div>
                <div className="text-app-muted">Sync scope strictly allows only explicit repositories; excluded secret categories stay blocked.</div>
              </div>
            </div>
            <StatusPill tone="info" withIcon={false} label="Local-first configuration" />
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
            {/* Left 7: Approved Projects + Data Categories + Route */}
            <div className="lg:col-span-7 space-y-4">
              <div className="surface p-5 space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <h2 className="text-sm font-bold text-app-text flex items-center gap-2">
                      <FolderGit2 className="w-4 h-4 text-app-accent" />
                      Approved Projects ({approvedRepos.length})
                    </h2>
                    <p className="text-[11px] text-app-muted">Only repositories listed here may sync across devices.</p>
                  </div>
                  <button type="button" onClick={() => setEditingProjects((v) => !v)} className="btn-secondary py-1 text-xs">
                    {editingProjects ? 'Hide Picker' : 'Manage Projects'}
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
                        const nextPolicy: SyncRoutingPolicy = watchedRepos.length === 0 ? 'paused' : syncCfg.policy;
                        await persistConfig(
                          { ...syncCfg, policy: nextPolicy, syncScope: 'selected', watchedRepos, autoWatchNewRepos },
                          watchedRepos.length > 0 ? `Saved ${watchedRepos.length} approved project(s)` : 'Cleared allowlist — sync paused'
                        );
                        setEditingProjects(false);
                      }}
                    />
                  </div>
                ) : approvedRepos.length === 0 ? (
                  <div className="p-3.5 rounded-[8px] bg-app-input border border-app-border text-xs text-app-muted">
                    No repositories selected yet. Click <strong>Manage Projects</strong> to build your allowlist.
                  </div>
                ) : (
                  <div className="divide-y divide-app-border border border-app-border rounded-[8px] max-h-44 overflow-y-auto">
                    {approvedRepos.map((rp) => (
                      <div key={rp} className="px-3.5 py-2 flex items-center justify-between gap-2 text-xs">
                        <span className="font-semibold text-app-text">{rp.split(/[\\/]/).filter(Boolean).pop()}</span>
                        <span className="font-mono text-app-dim truncate">{rp}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <div className="surface p-5 space-y-3">
                <h2 className="text-sm font-bold text-app-text">Sync method &amp; encrypted rules</h2>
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
                              toast('Choose a Sync Folder below first', 'warning');
                              return;
                            }
                            if ((opt.id === 'auto' || opt.id === 'github-vault') && !connectedSyncAccountName) {
                              openConnectSyncModal({ type: 'enable', method: opt.id });
                              return;
                            }
                            await persistConfig({ ...syncCfg, policy: opt.id }, `Sync method set to ${opt.title}`);
                          }
                        }}
                        className={`p-3 rounded-[9px] border text-left space-y-1 transition-colors disabled:opacity-45 ${
                          selected ? 'bg-app-selected/45 border-app-accent' : 'bg-app-input border-app-border hover:bg-app-hover'
                        }`}
                      >
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-xs font-semibold text-app-text">{opt.title}</span>
                          {opt.badge && <StatusPill tone="warn" withIcon={false} label={opt.badge} />}
                        </div>
                        <p className="text-[11px] text-app-muted leading-snug">{opt.summary}</p>
                      </button>
                    );
                  })}
                </div>
                {(preferredMethod === 'auto' || preferredMethod === 'github-vault') && (
                  <div className="p-3 rounded-[9px] bg-app-input border border-app-border flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="min-w-0">
                      <div className="font-semibold text-app-text">
                        {connectedSyncAccountName
                          ? `Connected Cloud Sync Account: @${connectedSyncHandle}`
                          : 'Cloud Sync Account: Not connected'}
                      </div>
                      <div className="text-[11px] text-app-muted">
                        {connectedSyncAccountName
                          ? `${connectedSyncHandle}/gitmultiverse-sync-vault · Private to your selected account`
                          : 'Select one GitHub account when ready; other PC Git accounts stay untouched.'}
                      </div>
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      <button
                        type="button"
                        onClick={() => openConnectSyncModal({ type: 'switch' })}
                        className="btn-secondary py-1 text-[11px]"
                      >
                        {connectedSyncAccountName ? 'Switch Account' : 'Choose Sync Account'}
                      </button>
                      {connectedSyncAccountName && (
                        <button
                          type="button"
                          onClick={() => {
                            setRemoveSelfOnDisconnect(false);
                            setDisconnectModalOpen(true);
                          }}
                          className="btn-ghost py-1 text-[11px] text-app-err"
                        >
                          Disconnect
                        </button>
                      )}
                    </div>
                  </div>
                )}
                <div className="flex gap-2">
                  <input
                    readOnly
                    value={syncCfg.syncFolder || ''}
                    placeholder="Optional local sync folder (OneDrive / Google Drive / Dropbox)"
                    className="input font-mono flex-1"
                  />
                  <button
                    type="button"
                    onClick={async () => {
                      const dir = await selectDirectory('Choose Sync Folder');
                      if (dir) await persistConfig({ ...syncCfg, syncFolder: dir }, 'Updated sync folder path');
                    }}
                    className="btn-secondary shrink-0"
                  >
                    <FolderOpen className="w-3.5 h-3.5" /> Browse
                  </button>
                </div>
                <div className="pt-2 space-y-2 text-xs">
                  <label className="flex items-center gap-2 text-app-text cursor-pointer">
                    <input
                      type="checkbox"
                      checked={Boolean(syncCfg.autoIncludeEnv)}
                      onChange={(e) => void persistConfig({ ...syncCfg, autoIncludeEnv: e.target.checked })}
                    />
                    <span>Include encrypted <code className="font-mono">.env.gitm</code> vaults (never plaintext)</span>
                  </label>
                  <label className="flex items-center gap-2 text-app-text cursor-pointer">
                    <input
                      type="checkbox"
                      checked={Boolean(syncCfg.autoOnCommit)}
                      onChange={(e) => void persistConfig({ ...syncCfg, autoOnCommit: e.target.checked })}
                    />
                    <span>Auto-sync approved projects right after commits</span>
                  </label>
                </div>
              </div>
            </div>

            {/* Right 5: Always Excluded Safety Column + Preview Summary (download (16).svg) */}
            <div className="lg:col-span-5 space-y-4">
              <div className="surface p-5 space-y-3">
                <div>
                  <h2 className="text-sm font-bold text-app-text">Always excluded</h2>
                  <p className="text-[11px] text-app-muted">These sensitive items are blocked by policy and never transferred unencrypted.</p>
                </div>
                <div className="space-y-2 text-xs">
                  {[
                    ['Private key files', 'SSH keys (~/.ssh) and master signing keys'],
                    ['Raw environment secrets', 'Unprotected plaintext .env and secret files'],
                    ['Tokens and credential stores', 'Cached provider credentials and local DB'],
                    ['Ignored build and cache output', 'node_modules, build artifacts, temp files'],
                  ].map(([title, sub]) => (
                    <div key={title} className="p-3 rounded-[8px] border border-app-err/25 bg-app-err/5 flex items-start gap-2.5">
                      <XCircle className="w-4 h-4 text-app-err shrink-0 mt-0.5" />
                      <div>
                        <div className="font-semibold text-app-text">{title}</div>
                        <div className="text-[11px] text-app-muted">{sub}</div>
                      </div>
                    </div>
                  ))}
                </div>
              </div>

              <div className="surface p-5 space-y-3 text-xs">
                <div className="text-sm font-bold text-app-text">Transfer preview</div>
                <div className="flex justify-between">
                  <span className="text-app-muted">Approved repositories</span>
                  <span className="font-semibold text-app-text">{approvedRepos.length} selected</span>
                </div>
                <div className="flex justify-between">
                  <span className="text-app-muted">Sensitive exclusions</span>
                  <span className="font-semibold text-app-text">4 protected classes</span>
                </div>
                <button type="button" onClick={() => setSubTab('transfers')} className="btn-primary w-full">
                  Open Transfer Center <ArrowRight className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* SUB-VIEW 4: TRANSFER CENTER (Design Spec download (17).svg + download (99).svg) */}
      {subTab === 'transfers' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">Transfer center</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Prepare, send and receive encrypted development work packages safely.
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0 flex-wrap">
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
                <Download className="w-3.5 h-3.5" /> Receive .gmshelf...
              </button>
              {activeRepoPath && (
                <button
                  type="button"
                  disabled={Boolean(busy)}
                  onClick={exportActiveRepoShelf}
                  className="btn-primary"
                >
                  <Upload className="w-3.5 h-3.5" /> Export {activeRepoPath.split(/[\\/]/).pop()}
                </button>
              )}
            </div>
          </div>

          {/* Active Send Options + Passphrase + Active Repo Direct Sync */}
          <div className="surface p-4 flex flex-col lg:flex-row lg:items-center justify-between gap-3 text-xs">
            <div className="flex items-center gap-4 flex-wrap">
              <label className="flex items-center gap-2 cursor-pointer text-app-text">
                <input type="checkbox" checked={includeEnv} onChange={(e) => setIncludeEnv(e.target.checked)} />
                <span>Include encrypted <code className="font-mono">.env</code> vaults</span>
              </label>
              <button type="button" onClick={() => setShowPassphrase((v) => !v)} className="text-app-accent-soft hover:underline">
                {showPassphrase ? 'Hide passphrase' : '+ Optional transfer passphrase'}
              </button>
              {showPassphrase && (
                <input
                  type="password"
                  value={passphrase}
                  onChange={(e) => setPassphrase(e.target.value)}
                  placeholder="Optional unlock passphrase..."
                  className="input w-56 font-mono py-1 min-h-[30px]"
                />
              )}
            </div>
            {activeRepoPath && (
              <button
                type="button"
                disabled={Boolean(busy)}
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
                className="btn-secondary shrink-0"
              >
                <Send className="w-3.5 h-3.5" /> Send Active Project via {syncCfg.policy === 'paused' ? 'One-Off' : syncCfg.policy}
              </button>
            )}
          </div>

          {/* Active Progress Step Tracker (download (99).svg) shown during live export/import */}
          {(busy === 'export' || busy === 'import' || busy === 'smart-send' || busy.startsWith('ghpull:')) && (
            <div className="surface p-5 border-app-accent/50 space-y-3">
              <div className="flex items-center justify-between text-xs">
                <div>
                  <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Current operation</div>
                  <div className="text-sm font-bold text-app-text mt-0.5">
                    {busy === 'export' ? 'Packaging & encrypting .gmshelf bundle...' : 'Verifying encrypted recipient envelope & previewing delta...'}
                  </div>
                </div>
                <Loader2 className="w-5 h-5 text-app-accent animate-spin" />
              </div>
              <div className="h-2 w-full rounded-full bg-app-input overflow-hidden">
                <div className="h-full bg-app-accent rounded-full w-3/5 animate-pulse" />
              </div>
            </div>
          )}

          {/* Dry-Run Preview Before Restoring */}
          {pendingPreview && (
            <div className="surface p-5 border-app-accent/50 space-y-3 text-xs">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <div className="text-sm font-bold text-app-text">
                    Import Preview: {pendingPreview.result.manifest.repoName} → {pendingPreview.result.targetRepoDir}
                  </div>
                  <div className="text-app-ok">Nothing changed yet. Review files below before applying.</div>
                </div>
                <button type="button" onClick={() => setPendingPreview(null)} className="btn-ghost">
                  Cancel
                </button>
              </div>
              <div className="grid grid-cols-3 gap-3">
                <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                  Files to add: <strong>{pendingPreview.result.previewAdded?.length ?? 0}</strong>
                </div>
                <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                  Files to update: <strong>{pendingPreview.result.previewChanged?.length ?? 0}</strong>
                </div>
                <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                  Encrypted env files: <strong>{pendingPreview.result.previewEnvFiles?.length ?? 0}</strong>
                </div>
              </div>
              {pendingPreview.result.conflictDetail && (
                <div className="p-3 rounded bg-app-warn/10 border border-app-warn/40 text-app-warn space-y-1">
                  <div className="flex items-start gap-2">
                    <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" />
                    <span>{pendingPreview.result.conflictDetail}</span>
                  </div>
                  {pendingPreview.result.conflictFiles && pendingPreview.result.conflictFiles.length > 0 && (
                    <div className="pl-6 font-mono text-[11px]">Colliding edits: {pendingPreview.result.conflictFiles.join(', ')}</div>
                  )}
                </div>
              )}
              <div className="flex justify-end gap-2">
                {pendingPreview.result.conflictFiles && pendingPreview.result.conflictFiles.length > 0 && (
                  <button
                    type="button"
                    disabled={Boolean(busy)}
                    onClick={async () => {
                      const { file, githubItem, dest } = pendingPreview;
                      setBusy('apply-keep-both');
                      try {
                        const res = githubItem
                          ? await pullGitHubVaultSnapshotWithStrategy(githubItem.accountName, githubItem.snapshotPath, dest, passphrase, true, true, 'keep-both')
                          : await importRepoShelfBundleWithStrategy(file || '', dest, passphrase, true, true, 'keep-both');
                        toast(res.savedConflictDir ? `Kept local edits & saved conflicts in ${res.savedConflictDir}` : `Applied ${res.manifest.repoName}`, 'info');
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
                      toast(res.hasConflict ? `Saved safely on separate branch (${res.importedRef})` : `Applied ${res.manifest.repoName}`, res.hasConflict ? 'warning' : 'success');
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
                  Apply Changes
                </button>
              </div>
            </div>
          )}

          {/* Filter Pills + Search */}
          <div className="surface p-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div className="flex items-center gap-1.5 text-xs">
              {(
                [
                  ['all', `All (${combinedShelfPackages.length})`],
                  ['vault', `GitHub Vault (${vaultInbox.length})`],
                  ['folder', `Sync Folder (${inbox.length})`],
                ] as const
              ).map(([tid, tlabel]) => (
                <button
                  key={tid}
                  type="button"
                  onClick={() => setTransferFilter(tid)}
                  className={`px-3 py-1 rounded-[7px] font-medium transition-colors ${
                    transferFilter === tid ? 'bg-app-selected text-app-selected-text' : 'text-app-muted hover:bg-app-hover'
                  }`}
                >
                  {tlabel}
                </button>
              ))}
            </div>
            <div className="relative min-w-[200px]">
              <Search className="w-3.5 h-3.5 text-app-dim absolute left-2.5 top-1/2 -translate-y-1/2" />
              <input
                value={transferSearch}
                onChange={(e) => setTransferSearch(e.target.value)}
                placeholder="Search transfers..."
                className="input pl-8 py-1 text-xs min-h-[32px]"
              />
            </div>
          </div>

          <div className="surface overflow-hidden">
            <div className="px-5 py-4 border-b border-app-border">
              <h2 className="text-sm font-bold text-app-text">Transfer activity</h2>
              <p className="text-[11px] text-app-muted">Each encrypted snapshot previews changes safely before overwriting working tree files.</p>
            </div>
            {combinedShelfPackages.length === 0 ? (
              <div className="p-8 text-center text-xs text-app-muted">
                No queued snapshots yet. Click <strong>Receive .gmshelf...</strong> or <strong>Export</strong> above.
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left border-collapse text-xs">
                  <thead>
                    <tr className="border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                      <th className="py-2.5 px-5">Package</th>
                      <th className="py-2.5 px-3">Source</th>
                      <th className="py-2.5 px-3">Size</th>
                      <th className="py-2.5 px-3">State</th>
                      <th className="py-2.5 px-5 text-right">Action</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-app-border">
                    {combinedShelfPackages
                      .filter((p) => transferFilter === 'all' || p.kind === transferFilter)
                      .filter((p) => !transferSearch.trim() || p.title.toLowerCase().includes(transferSearch.toLowerCase()) || p.subtitle.toLowerCase().includes(transferSearch.toLowerCase()))
                      .map((p) => (
                        <tr key={p.key} className="hover:bg-app-hover/50">
                          <td className="py-3 px-5">
                            <div className="font-mono font-semibold text-app-text">{p.title}</div>
                            <div className="text-[11px] text-app-muted">{p.subtitle} · {p.branch}</div>
                          </td>
                          <td className="py-3 px-3 capitalize text-app-muted">{p.kind === 'vault' ? 'GitHub Vault' : 'Sync Folder'}</td>
                          <td className="py-3 px-3 font-mono text-app-muted">{p.sizeLabel}</td>
                          <td className="py-3 px-3">
                            <StatusPill tone={p.kind === 'vault' ? 'info' : 'ok'} withIcon={false} label={p.statusLabel} />
                          </td>
                          <td className="py-3 px-5 text-right">
                            <button
                              type="button"
                              disabled={Boolean(busy)}
                              onClick={async () => {
                                if (p.rawVault) {
                                  const dest = p.rawVault.localMatchPath || (await selectDirectory(`Resume ${p.title} into Folder`));
                                  if (!dest) return;
                                  setBusy(`ghpull:${p.rawVault.snapshotPath}`);
                                  try {
                                    const preview = await pullGitHubVaultSnapshot(p.rawVault.accountName, p.rawVault.snapshotPath, dest, passphrase, false, false);
                                    setPendingPreview({ githubItem: p.rawVault, dest, result: preview });
                                  } catch (err) {
                                    toast(String(err), 'error');
                                  } finally {
                                    setBusy('');
                                  }
                                } else if (p.rawFolder) {
                                  const dest = await selectDirectory(`Pull ${p.title} into Folder`);
                                  if (!dest) return;
                                  setBusy(`pull:${p.rawFolder.snapshotId}`);
                                  try {
                                    const preview = await importRepoShelfBundle(p.rawFolder.path, dest, passphrase, false);
                                    setPendingPreview({ file: p.rawFolder.path, dest, result: preview });
                                  } catch (err) {
                                    toast(String(err), 'error');
                                  } finally {
                                    setBusy('');
                                  }
                                }
                              }}
                              className="btn-primary py-1 px-2.5 min-h-[28px] text-[11px]"
                            >
                              Preview &amp; Review →
                            </button>
                          </td>
                        </tr>
                      ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
      )}

      {/* SUB-VIEW 5: DEVICE SHELF (Design Spec download (18).svg) */}
      {subTab === 'shelf' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">Device shelf</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Keep unfinished work packages organized and ready to resume on any computer.
              </p>
            </div>
            <button type="button" disabled={Boolean(busy)} onClick={exportActiveRepoShelf} className="btn-primary shrink-0">
              <PackageOpen className="w-3.5 h-3.5" /> Save unfinished work
            </button>
          </div>

          <div className="surface p-4 flex items-center justify-between gap-3 text-xs border-app-accent/35">
            <div className="flex items-center gap-3">
              <div className="w-9 h-9 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                <Lock className="w-4 h-4" />
              </div>
              <div>
                <div className="font-bold text-app-text">Your work, safely on hold</div>
                <div className="text-app-muted">Packages store uncommitted edits with branch context in encrypted <code className="font-mono">.gmshelf</code> format.</div>
              </div>
            </div>
            <span className="text-xs font-medium text-app-accent-soft hidden sm:inline">Local shelf · Transfer separately</span>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
            <div className="lg:col-span-7 surface overflow-hidden">
              <div className="px-5 py-4 border-b border-app-border flex items-center justify-between gap-2">
                <div>
                  <h2 className="text-sm font-bold text-app-text">Saved work packages ({filteredShelf.length})</h2>
                  <p className="text-[11px] text-app-muted">Select an item to inspect or restore into a repository.</p>
                </div>
                <div className="relative w-48">
                  <Search className="w-3.5 h-3.5 text-app-dim absolute left-2.5 top-1/2 -translate-y-1/2" />
                  <input
                    value={shelfSearch}
                    onChange={(e) => setShelfSearch(e.target.value)}
                    placeholder="Find package..."
                    className="input pl-8 py-1 text-xs min-h-[30px]"
                  />
                </div>
              </div>
              {filteredShelf.length === 0 ? (
                <div className="p-8 text-center text-xs text-app-muted">
                  No shelved packages detected yet. Save unfinished work from an active repository above.
                </div>
              ) : (
                <div className="divide-y divide-app-border">
                  {filteredShelf.map((item) => {
                    const selected = selectedPackage?.key === item.key;
                    return (
                      <button
                        key={item.key}
                        type="button"
                        onClick={() => setSelectedShelfKey(item.key)}
                        className={`w-full px-5 py-3.5 flex items-center justify-between gap-3 text-left transition-colors ${
                          selected ? 'bg-app-selected/40' : 'hover:bg-app-hover/50'
                        }`}
                      >
                        <div className="min-w-0">
                          <div className="font-semibold text-xs text-app-text">{item.title}</div>
                          <div className="text-[11px] text-app-muted truncate mt-0.5">{item.subtitle} · {item.branch}</div>
                          <div className="mt-1">
                            <StatusPill tone={item.kind === 'vault' ? 'ok' : 'info'} withIcon={false} label={item.statusLabel} />
                          </div>
                        </div>
                        <span className="font-mono text-[11px] text-app-dim shrink-0">{item.sizeLabel}</span>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            <div className="lg:col-span-5 surface p-5 space-y-4 text-xs">
              <div>
                <h2 className="text-sm font-bold text-app-text">Selected package</h2>
                <p className="text-[11px] text-app-muted">
                  {selectedPackage ? selectedPackage.title : 'Choose a package on the left to inspect'}
                </p>
              </div>
              {selectedPackage ? (
                <>
                  <div className="p-3.5 rounded-[9px] bg-app-input border border-app-border space-y-1">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Project Context</div>
                    <div className="font-mono font-bold text-app-text">{selectedPackage.title}</div>
                    <div className="text-[11px] text-app-muted">{selectedPackage.branch} · {selectedPackage.sizeLabel}</div>
                  </div>
                  <div className="space-y-1.5">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Package Contents</div>
                    <div className="flex items-center gap-2 text-app-text">
                      <span className="w-2 h-2 rounded-full bg-app-ok" /> Working tree delta &amp; untracked changes
                    </div>
                    <div className="flex items-center gap-2 text-app-text">
                      <span className="w-2 h-2 rounded-full bg-app-ok" /> Branch context metadata
                    </div>
                    <div className="flex items-center gap-2 text-app-muted">
                      <span className="w-2 h-2 rounded-full bg-app-dim" /> Raw private keys always excluded
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={() => setSubTab('transfers')}
                    className="btn-primary w-full"
                  >
                    Open in Transfer Center to Preview &amp; Restore →
                  </button>
                </>
              ) : (
                <div className="p-4 rounded-[9px] bg-app-input border border-app-border text-app-muted">
                  You can also pick any <code className="font-mono">.gmshelf</code> archive directly in the Transfer Center.
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Revoke / Remove Device Confirmation */}
      <ConfirmModal
        open={Boolean(revokeTarget)}
        onClose={() => setRevokeTarget(null)}
        danger
        busy={Boolean(revokeTarget && busy === `revoke:${revokeTarget.deviceId}`)}
        title={`Remove ${revokeTarget?.deviceName || 'Device'}?`}
        description="Removes this device key so future snapshots and .env vaults are not encrypted for it."
        confirmLabel={deleteFromVaultChecked ? 'Delete from Vault & Registry' : 'Revoke Locally Only'}
        onConfirm={async () => {
          if (!revokeTarget) return;
          setBusy(`revoke:${revokeTarget.deviceId}`);
          try {
            if (deleteFromVaultChecked) {
              await purgeTrustedDevice(revokeTarget.deviceId, true);
              toast(`Removed ${revokeTarget.deviceName} from Vault & Registry`, 'success');
            } else {
              await revokeTrustedDevice(revokeTarget.deviceId);
              toast(`Revoked local trust for ${revokeTarget.deviceName}`, 'success');
            }
            setRevokeTarget(null);
            await loadAll();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusy('');
          }
        }}
      >
        {revokeTarget?.source === 'github-vault' && (
          <label className="flex items-start gap-2 text-xs text-app-text cursor-pointer select-none p-2.5 rounded bg-app-input border border-app-border">
            <input
              type="checkbox"
              checked={deleteFromVaultChecked}
              onChange={(e) => setDeleteFromVaultChecked(e.target.checked)}
              className="mt-0.5 rounded border-app-border"
            />
            <span>
              Also delete <code className="font-mono text-[11px]">devices/{revokeTarget.deviceId.slice(0, 8)}...json</code> from my private GitHub Vault (stops old reinstalls reappearing on new PCs).
            </span>
          </label>
        )}
      </ConfirmModal>

      {/* Explicit Confirmation for One-Time Transfer Outside Approved Allowlist */}
      <ConfirmModal
        open={oneOffConfirmOpen}
        onClose={() => setOneOffConfirmOpen(false)}
        busy={busy === 'oneoff'}
        title="Project Not in Approved Sync List"
        description={`${activeRepoPath.split(/[\\/]/).pop()} is outside your approved projects list. Send a one-time encrypted transfer via ${syncCfg.policy} without adding it permanently?`}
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

      {/* Explicit Single-Account Cloud Sync Picker Modal */}
      <Modal
        open={syncAccountModalOpen}
        onClose={() => {
          setSyncAccountModalOpen(false);
          setPendingSyncIntent(null);
        }}
        title="Choose One GitHub Sync Account"
        width="max-w-xl"
      >
        <div className="space-y-4 text-xs">
          <p className="text-app-muted leading-relaxed">
            Your imported Git accounts stay strictly separate for commits and pushes. Choose{' '}
            <strong className="text-app-text">one</strong> personal GitHub account below to host your private{' '}
            <code className="font-mono whitespace-nowrap">gitmultiverse-sync-vault</code> across your own computers.
          </p>

          {githubSyncAccounts.length === 0 ? (
            <div className="p-4 rounded-[9px] bg-app-input border border-app-border space-y-3">
              <div className="font-semibold text-app-text">No token-authorized GitHub account found</div>
              <p className="text-app-muted leading-relaxed">
                Add or connect a GitHub personal token under <strong className="text-app-text">Accounts &amp; Rules</strong>{' '}
                first, or keep everything local with <strong className="text-app-text">Sync Folder</strong> (OneDrive,
                Google Drive, Dropbox) or <strong className="text-app-text">LAN Pairing</strong>.
              </p>
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={() => {
                    setPreferredMethod('folder');
                    setSyncAccountModalOpen(false);
                    setPendingSyncIntent(null);
                    setSubTab('scope');
                  }}
                  className="btn-secondary py-1 text-xs"
                >
                  Use Sync Folder Instead
                </button>
              </div>
            </div>
          ) : (
            <div className="space-y-2 max-h-60 overflow-y-auto pr-1">
              {githubSyncAccounts.map((acc) => {
                const isSelected = selectedSyncAccountCandidate.toLowerCase() === acc.name.toLowerCase();
                return (
                  <button
                    key={acc.id}
                    type="button"
                    onClick={() => setSelectedSyncAccountCandidate(acc.name)}
                    className={`w-full p-3 rounded-[9px] border text-left flex items-center justify-between gap-3 transition-colors ${
                      isSelected
                        ? 'bg-app-selected/45 border-app-accent'
                        : 'bg-app-input border-app-border hover:bg-app-hover'
                    }`}
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="font-semibold text-app-text flex items-center gap-2 flex-wrap">
                        <span>@{acc.username || acc.name}</span>
                        <span className="text-[11px] font-normal text-app-muted">({acc.name})</span>
                        {acc.is_default && <StatusPill tone="info" withIcon={false} label="Default" />}
                      </div>
                      <div className="text-[11px] text-app-muted break-words">
                        {acc.email || acc.display_name} · Private repo{' '}
                        <code className="font-mono whitespace-nowrap">{acc.username || acc.name}/gitmultiverse-sync-vault</code>
                      </div>
                    </div>
                    <span
                      className={`w-4 h-4 rounded-full border flex items-center justify-center shrink-0 ${
                        isSelected ? 'border-app-accent bg-app-accent text-white' : 'border-app-border'
                      }`}
                    >
                      {isSelected && <Check className="w-2.5 h-2.5" />}
                    </span>
                  </button>
                );
              })}
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-2 border-t border-app-border">
            <button
              type="button"
              onClick={() => {
                setSyncAccountModalOpen(false);
                setPendingSyncIntent(null);
              }}
              className="btn-secondary"
            >
              Cancel
            </button>
            <button
              type="button"
              disabled={!selectedSyncAccountCandidate.trim() || Boolean(busy)}
              onClick={() => void confirmConnectSyncAccount()}
              className="btn-primary"
            >
              <Cloud className="w-3.5 h-3.5" />
              {pendingSyncIntent?.type === 'enable' ? 'Connect & Continue' : 'Connect Sync Account'}
            </button>
          </div>
        </div>
      </Modal>

      {/* Disconnect Cloud Sync Account Confirmation */}
      <ConfirmModal
        open={disconnectModalOpen}
        onClose={() => setDisconnectModalOpen(false)}
        busy={busy === 'disconnect'}
        title="Disconnect Cloud Sync Account?"
        description={`Stops multi-device cloud sync with @${connectedSyncHandle || 'your account'} and pauses cloud uploads on this computer. Your local Git push/commit accounts stay intact.`}
        confirmLabel="Disconnect Sync"
        onConfirm={async () => {
          setBusy('disconnect');
          try {
            await disconnectGitHubSyncAccount(removeSelfOnDisconnect);
            toast('Disconnected cloud sync cleanly — back to local-only mode', 'success');
            setDisconnectModalOpen(false);
            await loadAll();
            if (onRefreshShell) await onRefreshShell();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusy('');
          }
        }}
      >
        <label className="flex items-start gap-2 text-xs text-app-text cursor-pointer select-none p-2.5 rounded bg-app-input border border-app-border">
          <input
            type="checkbox"
            checked={removeSelfOnDisconnect}
            onChange={(e) => setRemoveSelfOnDisconnect(e.target.checked)}
            className="mt-0.5 rounded border-app-border"
          />
          <span>
            Also remove this computer from <code className="font-mono text-[11px]">gitmultiverse-sync-vault</code> on GitHub.
          </span>
        </label>
      </ConfirmModal>
    </div>
  );
}
