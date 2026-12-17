import { useEffect, useMemo, useState } from 'react';
import {
  CheckSquare,
  FolderGit2,
  FolderOpen,
  HardDrive,
  Loader2,
  ShieldCheck,
  Sparkles,
  Square,
} from 'lucide-react';
import Modal from './Modal';
import StatusPill from './StatusPill';
import { discoverGitRepos, listScanDrives, selectDirectory } from '../api';
import type { RepoScanResult } from '../api/types';
import { useToast } from './Toast';

export function normalizeRepoPathKey(p: string): string {
  const trimmed = p.trim().replace(/[\\/]+$/, '');
  if (!trimmed) return '';
  const looksWindows = /^[a-zA-Z]:/.test(trimmed) || trimmed.includes('\\');
  return looksWindows ? trimmed.toLowerCase() : trimmed;
}

export function isVerifiedOwnedRepo(r: RepoScanResult): boolean {
  if (r.originOwnership) {
    return (
      r.originOwnership === 'bound' ||
      r.originOwnership === 'account-match' ||
      r.originOwnership === 'fork'
    );
  }
  return Boolean(!r.isExternalOrigin && (r.ownerAccount || r.accountName));
}

export interface ProjectSelectionPanelProps {
  active?: boolean;
  initialWatchedRepos: string[];
  initialAutoWatchNewRepos: boolean;
  seedRepos?: RepoScanResult[];
  onCancel: () => void;
  onSaveSelection: (watchedRepos: string[], autoWatchNewRepos: boolean) => Promise<void>;
}

export function ProjectSelectionPanel({
  active = true,
  initialWatchedRepos,
  initialAutoWatchNewRepos,
  seedRepos,
  onCancel,
  onSaveSelection,
}: ProjectSelectionPanelProps) {
  const { toast } = useToast();
  const [drives, setDrives] = useState<string[]>([]);
  const [discovered, setDiscovered] = useState<RepoScanResult[]>([]);
  const [selectedMap, setSelectedMap] = useState<Record<string, boolean>>({});
  const [autoWatchNew, setAutoWatchNew] = useState<boolean>(initialAutoWatchNewRepos);
  const [scanningMode, setScanningMode] = useState<'' | 'pc' | 'folder'>('');
  const [saving, setSaving] = useState(false);
  const [filterText, setFilterText] = useState('');
  const [scanLabel, setScanLabel] = useState('');

  useEffect(() => {
    if (!active) return;
    setAutoWatchNew(Boolean(initialAutoWatchNewRepos));
    const seed: Record<string, boolean> = {};
    for (const p of initialWatchedRepos) {
      const k = normalizeRepoPathKey(p);
      if (k) seed[k] = true;
    }
    setSelectedMap(seed);
    void listScanDrives()
      .then((d) => setDrives(d))
      .catch(() => setDrives([]));

    if (discovered.length === 0) {
      if (seedRepos && seedRepos.length > 0) {
        setDiscovered(seedRepos);
      } else {
        setScanningMode('folder');
        setScanLabel('Workspace folders');
        void discoverGitRepos([], false)
          .then((res) => setDiscovered(res))
          .catch(() => {})
          .finally(() => setScanningMode(''));
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active]);

  const mergeDiscoveredRepos = (incoming: RepoScanResult[]) => {
    setDiscovered((prev) => {
      const byKey = new Map<string, RepoScanResult>();
      for (const item of prev) byKey.set(normalizeRepoPathKey(item.path), item);
      for (const item of incoming) byKey.set(normalizeRepoPathKey(item.path), item);
      return Array.from(byKey.values()).sort((a, b) => a.path.localeCompare(b.path));
    });
  };

  const handleFindCommonProjects = async () => {
    setScanningMode('folder');
    setScanLabel('Common developer folders');
    try {
      const res = await discoverGitRepos([], false);
      mergeDiscoveredRepos(res);
      toast(`Found ${res.length} project(s) in common developer folders`, res.length > 0 ? 'success' : 'info');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setScanningMode('');
    }
  };

  const handleScanFolder = async () => {
    const dir = await selectDirectory('Choose Folder to Search for Repositories');
    if (!dir) return;
    setScanningMode('folder');
    setScanLabel(dir);
    try {
      const res = await discoverGitRepos([dir], false);
      mergeDiscoveredRepos(res);
      toast(`Found ${res.length} project(s) inside ${dir}`, res.length > 0 ? 'success' : 'info');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setScanningMode('');
    }
  };

  const handleScanWholePC = async () => {
    setScanningMode('pc');
    setScanLabel(drives.length > 0 ? `All drives (${drives.join(' ')})` : 'All local drives');
    try {
      const res = await discoverGitRepos([], true);
      mergeDiscoveredRepos(res);
      toast(`Discovered ${res.length} repository(ies) across local drives`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setScanningMode('');
    }
  };

  const visibleList = useMemo(() => {
    const q = filterText.trim().toLowerCase();
    return discovered.filter((r) => {
      if (!q) return true;
      return (
        r.path.toLowerCase().includes(q) ||
        (r.ownerAccount || '').toLowerCase().includes(q) ||
        (r.remoteOwner || '').toLowerCase().includes(q) ||
        (r.originOwnership || '').toLowerCase().includes(q)
      );
    });
  }, [discovered, filterText]);

  const ownedVisible = useMemo(() => visibleList.filter(isVerifiedOwnedRepo), [visibleList]);
  const reviewVisible = useMemo(() => visibleList.filter((r) => !isVerifiedOwnedRepo(r)), [visibleList]);

  const allSelectedPaths = useMemo(() => {
    const out: string[] = [];
    const seen = new Set<string>();
    for (const r of discovered) {
      const k = normalizeRepoPathKey(r.path);
      if (selectedMap[k] && !seen.has(k)) {
        seen.add(k);
        out.push(r.path);
      }
    }
    for (const orig of initialWatchedRepos) {
      const k = normalizeRepoPathKey(orig);
      if (selectedMap[k] && !seen.has(k)) {
        seen.add(k);
        out.push(orig);
      }
    }
    return out;
  }, [discovered, initialWatchedRepos, selectedMap]);

  const togglePath = (path: string) => {
    const k = normalizeRepoPathKey(path);
    setSelectedMap((prev) => ({ ...prev, [k]: !prev[k] }));
  };

  const selectMineOnly = () => {
    const next: Record<string, boolean> = {};
    for (const r of discovered) {
      if (isVerifiedOwnedRepo(r)) {
        next[normalizeRepoPathKey(r.path)] = true;
      }
    }
    setSelectedMap(next);
  };

  const selectAllVisible = () => {
    setSelectedMap((prev) => {
      const next = { ...prev };
      for (const r of visibleList) next[normalizeRepoPathKey(r.path)] = true;
      return next;
    });
  };

  const clearAll = () => setSelectedMap({});

  const renderRepoRow = (r: RepoScanResult) => {
    const k = normalizeRepoPathKey(r.path);
    const checked = Boolean(selectedMap[k]);
    const repoName = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
    const isOwned = isVerifiedOwnedRepo(r);
    const ownershipLabel = r.isExternalOrigin
      ? `External${r.remoteOwner ? ` · @${r.remoteOwner}` : ''} (Review)`
      : isOwned
        ? `${r.ownerAccount || r.accountName || 'Owned'} · ${r.originOwnership || 'verified'}`
        : `${r.originOwnership === 'local-only' ? 'Local-only' : 'Unbound'} · Review before allowing`;

    return (
      <button
        key={r.path}
        type="button"
        onClick={() => togglePath(r.path)}
        className={`w-full px-3.5 py-2.5 flex items-center justify-between gap-3 text-left transition-colors ${
          checked ? 'bg-app-selected/45' : 'hover:bg-app-hover/50'
        }`}
      >
        <div className="flex items-start gap-2.5 min-w-0">
          <span className="mt-0.5 text-app-accent-soft shrink-0">
            {checked ? <CheckSquare className="w-4 h-4" /> : <Square className="w-4 h-4 text-app-dim" />}
          </span>
          <div className="min-w-0 space-y-0.5">
            <div className="flex items-center gap-1.5 flex-wrap">
              <span className="font-semibold text-app-text">{repoName}</span>
              <StatusPill
                tone={isOwned ? 'info' : 'muted'}
                withIcon={false}
                label={ownershipLabel}
              />
              {(r.unpushedCount || 0) > 0 && (
                <StatusPill tone="warn" withIcon={false} label={`${r.unpushedCount} unpushed`} />
              )}
              {r.hasEnvVault && <StatusPill tone="ok" withIcon={false} label=".env.gitm" />}
            </div>
            <div className="font-mono text-xs text-app-dim truncate">{r.path}</div>
          </div>
        </div>
      </button>
    );
  };

  return (
    <div className="space-y-3.5 text-xs">
      <div className="p-3.5 rounded-lg bg-app-input border border-app-border flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-0.5">
          <div className="font-semibold text-app-text flex items-center gap-1.5">
            <ShieldCheck className="w-4 h-4 text-app-accent-soft" />
            Only selected projects can sync across devices
          </div>
          <p className="text-xs text-app-muted">
            External clones and unbound local folders are excluded by default unless you check them.
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0 flex-wrap">
          <button
            type="button"
            disabled={Boolean(scanningMode) || saving}
            onClick={() => void handleFindCommonProjects()}
            className="btn-primary"
          >
            {scanningMode === 'folder' && !scanLabel.includes('\\') && !scanLabel.includes('/') ? (
              <Loader2 className="w-3.5 h-3.5 animate-spin" />
            ) : (
              <FolderGit2 className="w-3.5 h-3.5" />
            )}
            Find Projects
          </button>
          <button
            type="button"
            disabled={Boolean(scanningMode) || saving}
            onClick={() => void handleScanFolder()}
            className="btn-secondary"
          >
            <FolderOpen className="w-3.5 h-3.5" />
            Choose Folder...
          </button>
          <button
            type="button"
            disabled={Boolean(scanningMode) || saving}
            onClick={() => void handleScanWholePC()}
            className="btn-ghost"
            title="Advanced: search across all local drives"
          >
            {scanningMode === 'pc' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <HardDrive className="w-3.5 h-3.5" />}
            Scan All Drives {drives.length > 0 ? `(${drives.length})` : ''}
          </button>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 flex-wrap">
          <button
            type="button"
            disabled={discovered.length === 0 || Boolean(scanningMode)}
            onClick={selectMineOnly}
            className="btn-secondary py-1"
            title="Select only repositories verified under your own accounts"
          >
            <Sparkles className="w-3.5 h-3.5 text-app-accent-soft" />
            Select My Verified Repos
          </button>
          <button
            type="button"
            disabled={visibleList.length === 0 || Boolean(scanningMode)}
            onClick={selectAllVisible}
            className="btn-ghost py-1"
          >
            Select All
          </button>
          <button
            type="button"
            disabled={allSelectedPaths.length === 0 || Boolean(scanningMode)}
            onClick={clearAll}
            className="btn-ghost py-1"
          >
            Clear All
          </button>
          {scanLabel && (
            <span className="text-xs text-app-dim font-mono ml-1">
              {scanningMode ? `Searching ${scanLabel}...` : `${discovered.length} loaded`}
            </span>
          )}
        </div>
        <input
          type="text"
          value={filterText}
          onChange={(e) => setFilterText(e.target.value)}
          placeholder="Search projects or folders..."
          className="input w-64"
        />
      </div>

      <div className="border border-app-border rounded-lg bg-app-input/40 max-h-80 overflow-y-auto divide-y divide-app-border">
        {scanningMode && discovered.length === 0 ? (
          <div className="p-6 text-center text-app-muted flex items-center justify-center gap-2">
            <Loader2 className="w-4 h-4 animate-spin text-app-accent-soft" />
            Searching {scanLabel} for Git repositories...
          </div>
        ) : visibleList.length === 0 ? (
          <div className="p-6 text-center space-y-2">
            <FolderGit2 className="w-6 h-6 text-app-dim mx-auto" />
            <div className="text-app-muted">
              No repositories listed yet. Click <strong>Find Projects</strong> or <strong>Choose Folder...</strong> above.
            </div>
          </div>
        ) : (
          <>
            {ownedVisible.length > 0 && (
              <div>
                <div className="px-3.5 py-1.5 bg-app-surface/70 text-[11px] font-semibold uppercase tracking-wider text-app-dim border-b border-app-border">
                  Your Projects ({ownedVisible.length})
                </div>
                <div className="divide-y divide-app-border">{ownedVisible.map(renderRepoRow)}</div>
              </div>
            )}
            {reviewVisible.length > 0 && (
              <div>
                <div className="px-3.5 py-1.5 bg-app-surface/70 text-[11px] font-semibold uppercase tracking-wider text-app-dim border-b border-app-border">
                  Other Repositories — Review Before Allowing ({reviewVisible.length})
                </div>
                <div className="divide-y divide-app-border">{reviewVisible.map(renderRepoRow)}</div>
              </div>
            )}
          </>
        )}
      </div>

      <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer pt-1">
        <input
          type="checkbox"
          checked={autoWatchNew}
          onChange={(e) => setAutoWatchNew(e.target.checked)}
          className="rounded border-app-border"
        />
        Automatically allow newly initialized or cloned (<code className="font-mono text-app-text">gitm init</code> /{' '}
        <code className="font-mono text-app-text">gitm clone</code>) projects to sync (opt-in)
      </label>

      <div className="flex items-center justify-between pt-2.5 border-t border-app-border">
        <span className="text-xs text-app-muted">
          <strong className="text-app-text">{allSelectedPaths.length}</strong> project(s) selected
        </span>
        <div className="flex items-center gap-2">
          <button type="button" onClick={onCancel} disabled={saving} className="btn-secondary">
            Cancel
          </button>
          <button
            type="button"
            disabled={saving}
            onClick={async () => {
              setSaving(true);
              try {
                await onSaveSelection(allSelectedPaths, autoWatchNew);
                onCancel();
              } catch (err) {
                toast(String(err), 'error');
              } finally {
                setSaving(false);
              }
            }}
            className="btn-primary"
          >
            {saving && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            Save Permissions ({allSelectedPaths.length})
          </button>
        </div>
      </div>
    </div>
  );
}

interface SyncScopePickerModalProps {
  open: boolean;
  onClose: () => void;
  initialWatchedRepos: string[];
  initialAutoWatchNewRepos: boolean;
  seedRepos?: RepoScanResult[];
  onSaveSelection: (watchedRepos: string[], autoWatchNewRepos: boolean) => Promise<void>;
}

export default function SyncScopePickerModal({
  open,
  onClose,
  initialWatchedRepos,
  initialAutoWatchNewRepos,
  seedRepos,
  onSaveSelection,
}: SyncScopePickerModalProps) {
  return (
    <Modal open={open} onClose={onClose} title="Choose Projects Permitted to Sync" width="max-w-3xl">
      <ProjectSelectionPanel
        active={open}
        initialWatchedRepos={initialWatchedRepos}
        initialAutoWatchNewRepos={initialAutoWatchNewRepos}
        seedRepos={seedRepos}
        onCancel={onClose}
        onSaveSelection={onSaveSelection}
      />
    </Modal>
  );
}
