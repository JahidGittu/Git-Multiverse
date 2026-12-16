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

interface SyncScopePickerModalProps {
  open: boolean;
  onClose: () => void;
  initialWatchedRepos: string[];
  initialAutoWatchNewRepos: boolean;
  onSaveSelection: (watchedRepos: string[], autoWatchNewRepos: boolean) => Promise<void>;
}

function normalizePathKey(p: string): string {
  return p.trim().replace(/[\\/]+$/, '').toLowerCase();
}

export default function SyncScopePickerModal({
  open,
  onClose,
  initialWatchedRepos,
  initialAutoWatchNewRepos,
  onSaveSelection,
}: SyncScopePickerModalProps) {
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
    if (!open) return;
    setAutoWatchNew(initialAutoWatchNewRepos);
    const seed: Record<string, boolean> = {};
    for (const p of initialWatchedRepos) {
      if (p.trim()) seed[normalizePathKey(p)] = true;
    }
    setSelectedMap(seed);
    void listScanDrives()
      .then((d) => setDrives(d))
      .catch(() => setDrives([]));

    // Quick initial discovery from default workspace folders so user immediately sees existing .git repos
    if (discovered.length === 0) {
      setScanningMode('folder');
      setScanLabel('Workspace folders');
      void discoverGitRepos([], false)
        .then((res) => {
          setDiscovered(res);
          // Pre-check only initialWatchedRepos (never pre-select unapproved repos automatically)
        })
        .catch(() => {})
        .finally(() => setScanningMode(''));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const mergeDiscoveredRepos = (incoming: RepoScanResult[]) => {
    setDiscovered((prev) => {
      const byKey = new Map<string, RepoScanResult>();
      for (const item of prev) byKey.set(normalizePathKey(item.path), item);
      for (const item of incoming) byKey.set(normalizePathKey(item.path), item);
      return Array.from(byKey.values()).sort((a, b) => a.path.localeCompare(b.path));
    });
  };

  const handleScanWholePC = async () => {
    setScanningMode('pc');
    setScanLabel(drives.length > 0 ? `Whole PC (${drives.join(' ')})` : 'Whole PC');
    try {
      const res = await discoverGitRepos([], true);
      mergeDiscoveredRepos(res);
      toast(`Discovered ${res.length} .git project(s) across local drives`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setScanningMode('');
    }
  };

  const handleScanFolder = async () => {
    const dir = await selectDirectory('Select Folder to Discover .git Projects');
    if (!dir) return;
    setScanningMode('folder');
    setScanLabel(dir);
    try {
      const res = await discoverGitRepos([dir], false);
      mergeDiscoveredRepos(res);
      toast(`Found ${res.length} .git project(s) inside ${dir}`, res.length > 0 ? 'success' : 'info');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setScanningMode('');
    }
  };

  const visibleList = useMemo(() => {
    const q = filterText.trim().toLowerCase();
    const list = discovered.filter((r) => {
      if (!q) return true;
      return (
        r.path.toLowerCase().includes(q) ||
        (r.ownerAccount || '').toLowerCase().includes(q) ||
        (r.remoteOwner || '').toLowerCase().includes(q)
      );
    });
    return list;
  }, [discovered, filterText]);

  const allSelectedPaths = useMemo(() => {
    const out: string[] = [];
    const seen = new Set<string>();
    for (const r of discovered) {
      const k = normalizePathKey(r.path);
      if (selectedMap[k] && !seen.has(k)) {
        seen.add(k);
        out.push(r.path);
      }
    }
    for (const orig of initialWatchedRepos) {
      const k = normalizePathKey(orig);
      if (selectedMap[k] && !seen.has(k)) {
        seen.add(k);
        out.push(orig);
      }
    }
    return out;
  }, [discovered, initialWatchedRepos, selectedMap]);

  const togglePath = (path: string) => {
    const k = normalizePathKey(path);
    setSelectedMap((prev) => ({ ...prev, [k]: !prev[k] }));
  };

  const selectMineOnly = () => {
    const next: Record<string, boolean> = {};
    for (const r of discovered) {
      if (!r.isExternalOrigin) {
        next[normalizePathKey(r.path)] = true;
      }
    }
    setSelectedMap(next);
  };

  const selectAllVisible = () => {
    setSelectedMap((prev) => {
      const next = { ...prev };
      for (const r of visibleList) next[normalizePathKey(r.path)] = true;
      return next;
    });
  };

  const clearAll = () => {
    setSelectedMap({});
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Choose .git Projects Permitted for Multi-Device Sync"
      width="max-w-3xl"
    >
      <div className="space-y-3 text-xs">
        <div className="p-3 rounded bg-app-input border border-app-border flex flex-wrap items-center justify-between gap-2">
          <div className="space-y-0.5">
            <div className="font-semibold text-app-text flex items-center gap-1.5">
              <ShieldCheck className="w-3.5 h-3.5 text-app-accent-soft" />
              Zero Unauthorized Uploads (.git Projects Only)
            </div>
            <p className="text-[11px] text-app-muted">
              Only the <code className="font-mono text-app-text">.git</code> projects you check below can sync across devices. Third-party external clones are excluded by default.
            </p>
          </div>
          <div className="flex items-center gap-2 shrink-0 flex-wrap">
            <button
              type="button"
              disabled={Boolean(scanningMode) || saving}
              onClick={() => void handleScanWholePC()}
              className="btn-primary py-1.5"
            >
              {scanningMode === 'pc' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <HardDrive className="w-3.5 h-3.5" />}
              Scan Whole PC {drives.length > 0 ? `(${drives.length} Drive${drives.length > 1 ? 's' : ''})` : ''}
            </button>
            <button
              type="button"
              disabled={Boolean(scanningMode) || saving}
              onClick={() => void handleScanFolder()}
              className="btn-secondary py-1.5"
            >
              {scanningMode === 'folder' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <FolderOpen className="w-3.5 h-3.5" />}
              Scan Specific Folder...
            </button>
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5 flex-wrap">
            <button
              type="button"
              disabled={discovered.length === 0 || Boolean(scanningMode)}
              onClick={selectMineOnly}
              className="btn-secondary py-1 text-[11px]"
              title="Select only repositories owned by your accounts (skips third-party clones)"
            >
              <Sparkles className="w-3 h-3 text-app-accent-soft" />
              Select My Repos Only
            </button>
            <button
              type="button"
              disabled={visibleList.length === 0 || Boolean(scanningMode)}
              onClick={selectAllVisible}
              className="btn-ghost py-1 text-[11px]"
            >
              Select All
            </button>
            <button
              type="button"
              disabled={allSelectedPaths.length === 0 || Boolean(scanningMode)}
              onClick={clearAll}
              className="btn-ghost py-1 text-[11px]"
            >
              Clear All
            </button>
            {scanLabel && (
              <span className="text-[11px] text-app-dim font-mono ml-1">
                {scanningMode ? `Scanning ${scanLabel}...` : `${discovered.length} .git repo(s) loaded`}
              </span>
            )}
          </div>
          <input
            type="text"
            value={filterText}
            onChange={(e) => setFilterText(e.target.value)}
            placeholder="Filter by repo, account, or path..."
            className="input py-1 text-xs w-56"
          />
        </div>

        <div className="border border-app-border rounded-md bg-app-input/40 max-h-72 overflow-y-auto divide-y divide-app-border">
          {scanningMode && discovered.length === 0 ? (
            <div className="p-6 text-center text-app-muted flex items-center justify-center gap-2">
              <Loader2 className="w-4 h-4 animate-spin text-app-accent-soft" />
              Scanning {scanLabel} for valid .git repositories...
            </div>
          ) : visibleList.length === 0 ? (
            <div className="p-6 text-center space-y-2">
              <FolderGit2 className="w-6 h-6 text-app-dim mx-auto" />
              <div className="text-app-muted">
                No .git projects shown yet. Click <strong>Scan Whole PC</strong> or <strong>Scan Specific Folder...</strong> above.
              </div>
            </div>
          ) : (
            visibleList.map((r) => {
              const k = normalizePathKey(r.path);
              const checked = Boolean(selectedMap[k]);
              const repoName = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
              return (
                <button
                  key={r.path}
                  type="button"
                  onClick={() => togglePath(r.path)}
                  className={`w-full px-3 py-2 flex items-center justify-between gap-3 text-left transition-colors ${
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
                        {r.isExternalOrigin ? (
                          <StatusPill
                            tone="muted"
                            withIcon={false}
                            label={`External${r.remoteOwner ? ` · @${r.remoteOwner}` : ''}`}
                          />
                        ) : (
                          <StatusPill
                            tone="info"
                            withIcon={false}
                            label={r.ownerAccount || r.accountName || 'Local Repo'}
                          />
                        )}
                        {(r.unpushedCount || 0) > 0 && (
                          <StatusPill tone="warn" withIcon={false} label={`${r.unpushedCount} unpushed`} />
                        )}
                        {r.hasEnvVault && (
                          <StatusPill tone="ok" withIcon={false} label=".env.gitm" />
                        )}
                      </div>
                      <div className="font-mono text-[11px] text-app-dim truncate">{r.path}</div>
                    </div>
                  </div>
                </button>
              );
            })
          )}
        </div>

        <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer pt-1">
          <input
            type="checkbox"
            checked={autoWatchNew}
            onChange={(e) => setAutoWatchNew(e.target.checked)}
            className="rounded border-app-border"
          />
          Automatically allow newly <code className="font-mono text-app-text">gitm init</code> /{' '}
          <code className="font-mono text-app-text">gitm clone</code> projects to sync
        </label>

        <div className="flex items-center justify-between pt-2 border-t border-app-border">
          <span className="text-[11px] text-app-muted">
            Selected: <strong className="text-app-text">{allSelectedPaths.length}</strong> .git repository(ies)
          </span>
          <div className="flex items-center gap-2">
            <button type="button" onClick={onClose} disabled={saving} className="btn-secondary">
              Cancel
            </button>
            <button
              type="button"
              disabled={saving}
              onClick={async () => {
                setSaving(true);
                try {
                  await onSaveSelection(allSelectedPaths, autoWatchNew);
                  onClose();
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setSaving(false);
                }
              }}
              className="btn-primary"
            >
              {saving && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Save Sync Permissions ({allSelectedPaths.length})
            </button>
          </div>
        </div>
      </div>
    </Modal>
  );
}
