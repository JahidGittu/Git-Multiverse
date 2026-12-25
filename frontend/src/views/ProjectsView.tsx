import { useMemo, useState } from 'react';
import {
  AlertTriangle,
  Bookmark,
  CheckCircle2,
  Code2,
  FolderGit2,
  FolderOpen,
  FolderPlus,
  GitBranch,
  Layers,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Terminal,
  Trash2,
} from 'lucide-react';
import Modal from '../components/Modal';
import StatusPill from '../components/StatusPill';
import {
  deleteLocalRepositoryDir,
  inspectRepoConfig,
  openInEditor,
  openInFileExplorer,
  openInTerminal,
  selectDirectory,
} from '../api';
import type {
  Account,
  ProjectGroup,
  RepoConfigInspection,
  RepoScanResult,
} from '../api/types';
import { useToast } from '../components/Toast';
import { repoBelongsToAccount } from './OverviewView';

interface ProjectsViewProps {
  repos: RepoScanResult[];
  accounts: Account[];
  pinnedRepos: string[];
  projectGroups: ProjectGroup[];
  activeRepoPath: string;
  scanning: boolean;
  filterMode?: ProjectFilterMode;
  onFilterModeChange?: (mode: ProjectFilterMode) => void;
  onTogglePin: (repoPath: string) => void;
  onUpdateProjectGroups: (next: ProjectGroup[]) => void;
  onRelinkRepoPath?: (oldPath: string, newPath: string) => void;
  onInspectRepo: (repoPath: string) => Promise<void>;
  onScanRepos: () => Promise<void>;
  onOpenCloneModal: () => void;
}

export type ProjectFilterMode = 'all' | 'pinned' | 'protected' | 'attention' | 'external';

export default function ProjectsView({
  repos = [],
  accounts = [],
  pinnedRepos = [],
  projectGroups = [],
  activeRepoPath,
  scanning,
  filterMode: controlledFilter,
  onFilterModeChange,
  onTogglePin,
  onUpdateProjectGroups,
  onRelinkRepoPath,
  onInspectRepo,
  onScanRepos,
  onOpenCloneModal,
}: ProjectsViewProps) {
  const { toast } = useToast();
  const [internalFilter, setInternalFilter] = useState<ProjectFilterMode>('all');
  const filterMode = controlledFilter ?? internalFilter;
  const setFilterMode = (mode: ProjectFilterMode) => {
    setInternalFilter(mode);
    onFilterModeChange?.(mode);
  };
  const [viewLayout, setViewLayout] = useState<'table' | 'cards'>('table');
  const [acctFilter, setAcctFilter] = useState<string>('all');
  const [activeGroupId, setActiveGroupId] = useState<string>('');
  const [search, setSearch] = useState('');
  const [sortBy, setSortBy] = useState<'issues' | 'name' | 'edits'>('issues');

  // Review Existing Repo Modal (Design Spec ...504.svg)
  const [reviewOpen, setReviewOpen] = useState(false);
  const [reviewPath, setReviewPath] = useState('');
  const [reviewInsp, setReviewInsp] = useState<RepoConfigInspection | null>(null);
  const [reviewLoading, setReviewLoading] = useState(false);

  // Relink Missing Repo Modal (Design Spec ...505.svg)
  const [relinkTarget, setRelinkTarget] = useState<string | null>(null);
  const [relinkNewPath, setRelinkNewPath] = useState('');

  // Create Project Group Modal (Design Spec ...507.svg)
  const [groupModalOpen, setGroupModalOpen] = useState(false);
  const [groupName, setGroupName] = useState('');
  const [groupDesc, setGroupDesc] = useState('');
  const [groupSelectedPaths, setGroupSelectedPaths] = useState<string[]>([]);

  // Delete Local Repository Confirm Modal (Design Spec download.svg)
  const [deleteRepo, setDeleteRepo] = useState<RepoScanResult | null>(null);
  const [deleteTypedName, setDeleteTypedName] = useState('');
  const [busyKey, setBusyKey] = useState('');

  const normKey = (p: string) => p.replace(/[\\/]+$/, '').toLowerCase();
  const pinnedSet = useMemo(() => new Set(pinnedRepos.map(normKey)), [pinnedRepos]);
  const repoMap = useMemo(() => {
    const m = new Map<string, RepoScanResult>();
    repos.forEach((r) => m.set(normKey(r.path), r));
    return m;
  }, [repos]);

  const missingPinnedPaths = useMemo(
    () => pinnedRepos.filter((p) => !repoMap.has(normKey(p))),
    [pinnedRepos, repoMap]
  );

  const activeGroup = projectGroups.find((g) => g.id === activeGroupId) || null;

  const filteredRepos = useMemo(() => {
    let list = [...repos];
    if (activeGroup) {
      const grpSet = new Set(activeGroup.repoPaths.map(normKey));
      list = list.filter((r) => grpSet.has(normKey(r.path)));
    }
    if (acctFilter !== 'all') {
      list = list.filter((r) => repoBelongsToAccount(r, acctFilter));
    }
    if (filterMode === 'pinned') {
      list = list.filter((r) => pinnedSet.has(normKey(r.path)));
    } else if (filterMode === 'protected') {
      list = list.filter((r) => !r.hasIssue);
    } else if (filterMode === 'attention') {
      list = list.filter((r) => Boolean(r.hasIssue));
    } else if (filterMode === 'external') {
      list = list.filter((r) => Boolean(r.isExternalOrigin));
    }
    const q = search.trim().toLowerCase();
    if (q) {
      list = list.filter(
        (r) =>
          r.path.toLowerCase().includes(q) ||
          (r.branch || '').toLowerCase().includes(q) ||
          (r.accountName || '').toLowerCase().includes(q) ||
          (r.userEmail || '').toLowerCase().includes(q) ||
          (r.remoteOwner || '').toLowerCase().includes(q)
      );
    }
    list.sort((a, b) => {
      if (sortBy === 'name') {
        const na = a.path.split(/[\\/]/).pop() || a.path;
        const nb = b.path.split(/[\\/]/).pop() || b.path;
        return na.localeCompare(nb);
      }
      if (sortBy === 'edits') {
        return (b.unpushedCount || 0) - (a.unpushedCount || 0);
      }
      if (Boolean(a.hasIssue) !== Boolean(b.hasIssue)) return a.hasIssue ? -1 : 1;
      const aPin = pinnedSet.has(normKey(a.path)) ? 1 : 0;
      const bPin = pinnedSet.has(normKey(b.path)) ? 1 : 0;
      if (aPin !== bPin) return bPin - aPin;
      return (b.unpushedCount || 0) - (a.unpushedCount || 0);
    });
    return list;
  }, [repos, activeGroup, acctFilter, filterMode, pinnedSet, search, sortBy]);

  const pinnedList = useMemo(
    () => repos.filter((r) => pinnedSet.has(normKey(r.path))),
    [repos, pinnedSet]
  );

  const handleBrowseAndReview = async () => {
    try {
      const picked = await selectDirectory('Select Local Git Repository Folder');
      if (!picked) return;
      setReviewPath(picked);
      setReviewInsp(null);
      setReviewOpen(true);
      setReviewLoading(true);
      try {
        const insp = await inspectRepoConfig(picked);
        setReviewInsp(insp);
      } finally {
        setReviewLoading(false);
      }
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const handleCreateGroup = (e: React.FormEvent) => {
    e.preventDefault();
    if (!groupName.trim()) return;
    const next: ProjectGroup = {
      id: `grp-${Date.now().toString(36)}`,
      name: groupName.trim(),
      description: groupDesc.trim() || undefined,
      repoPaths: groupSelectedPaths,
    };
    onUpdateProjectGroups([...projectGroups, next]);
    setGroupModalOpen(false);
    setGroupName('');
    setGroupDesc('');
    setGroupSelectedPaths([]);
    toast(`Created project group '${next.name}'`, 'success');
  };

  const handleRelink = async () => {
    if (!relinkTarget || !relinkNewPath.trim()) return;
    setBusyKey('relink');
    try {
      const insp = await inspectRepoConfig(relinkNewPath.trim());
      if (!insp || !insp.isGitRepo) {
        toast('Selected folder is not a valid Git repository (.git required).', 'warning');
        return;
      }
      onRelinkRepoPath?.(relinkTarget, insp.repoPath);
      setRelinkTarget(null);
      setRelinkNewPath('');
      await onScanRepos();
      await onInspectRepo(insp.repoPath);
      toast('Repository location verified and updated', 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  const handleConfirmDeleteRepo = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!deleteRepo) return;
    const baseName = deleteRepo.path.split(/[\\/]/).filter(Boolean).pop() || '';
    if (deleteTypedName.trim() !== baseName) {
      toast(`Type exact folder name '${baseName}' to confirm.`, 'warning');
      return;
    }
    setBusyKey('del-repo');
    try {
      await deleteLocalRepositoryDir(deleteRepo.path, deleteTypedName.trim());
      toast(`Deleted local folder '${baseName}'`, 'info');
      setDeleteRepo(null);
      setDeleteTypedName('');
      await onScanRepos();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  return (
    <div className="p-6 max-w-[1320px] mx-auto space-y-5">
      {/* Header (Design Spec download (1).svg) */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-[24px] font-bold tracking-tight text-app-text">Projects</h1>
          <p className="text-xs text-app-muted mt-0.5">
            {repos.length} repositories tracked locally · {pinnedList.length} pinned ·{' '}
            {repos.filter((r) => !r.hasIssue).length} protected
          </p>
        </div>
        <div className="flex items-center gap-2 flex-wrap">
          <button
            type="button"
            onClick={() => {
              setGroupName('');
              setGroupDesc('');
              setGroupSelectedPaths([]);
              setGroupModalOpen(true);
            }}
            className="btn-secondary"
          >
            <Layers className="w-3.5 h-3.5" /> Group Project
          </button>
          <button type="button" onClick={handleBrowseAndReview} className="btn-secondary">
            <FolderOpen className="w-3.5 h-3.5" /> Add existing
          </button>
          <button type="button" onClick={onOpenCloneModal} className="btn-primary">
            <Plus className="w-3.5 h-3.5" /> Clone repository
          </button>
        </div>
      </div>

      {/* Missing Pinned Folder Banner (Design Spec ...505.svg) */}
      {missingPinnedPaths.length > 0 && (
        <div className="banner-warn items-center justify-between">
          <div className="flex items-center gap-2 min-w-0">
            <AlertTriangle className="w-4 h-4 shrink-0" />
            <span className="truncate">
              Repository location changed: <code className="font-mono">{missingPinnedPaths[0]}</code> was not found in scanned roots.
            </span>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <button
              type="button"
              onClick={() => {
                setRelinkTarget(missingPinnedPaths[0]);
                setRelinkNewPath('');
              }}
              className="btn-secondary py-1 text-xs"
            >
              Locate Folder...
            </button>
            <button
              type="button"
              onClick={() => onTogglePin(missingPinnedPaths[0])}
              className="btn-ghost py-1 text-xs"
            >
              Unpin
            </button>
          </div>
        </div>
      )}

      {/* Multi-Repo Project Groups Row (Design Spec ...507.svg) */}
      {projectGroups.length > 0 && (
        <section className="space-y-2.5">
          <div className="flex items-center justify-between">
            <h2 className="text-xs font-bold uppercase tracking-wider text-app-dim">Project Workspaces</h2>
            {activeGroup && (
              <button type="button" onClick={() => setActiveGroupId('')} className="text-xs text-app-accent-soft hover:underline">
                Show all repositories
              </button>
            )}
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
            {projectGroups.map((g) => {
              const selected = activeGroupId === g.id;
              return (
                <div
                  key={g.id}
                  className={`surface p-4 flex flex-col justify-between gap-3 transition-colors ${
                    selected ? 'border-app-accent bg-app-selected/40' : ''
                  }`}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="text-sm font-bold text-app-text">{g.name}</div>
                      <div className="text-[11px] text-app-muted mt-0.5">
                        {g.description || `${g.repoPaths.length} linked repositor${g.repoPaths.length === 1 ? 'y' : 'ies'}`}
                      </div>
                    </div>
                    <button
                      type="button"
                      aria-label={`Delete project group ${g.name}`}
                      onClick={() => {
                        onUpdateProjectGroups(projectGroups.filter((item) => item.id !== g.id));
                        if (activeGroupId === g.id) setActiveGroupId('');
                      }}
                      className="btn-ghost p-1 text-app-dim hover:text-app-err"
                      title="Remove group (keeps repositories intact)"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex flex-wrap gap-1">
                      {g.repoPaths.slice(0, 3).map((rp) => (
                        <span key={rp} className="pill-muted font-mono">
                          {rp.split(/[\\/]/).pop()}
                        </span>
                      ))}
                      {g.repoPaths.length > 3 && <span className="pill-muted">+{g.repoPaths.length - 3}</span>}
                    </div>
                    <button
                      type="button"
                      onClick={() => setActiveGroupId(selected ? '' : g.id)}
                      className="text-xs font-semibold text-app-accent-soft hover:underline shrink-0"
                    >
                      {selected ? 'Clear filter' : 'Open project →'}
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* Pinned Projects Strip (Design Spec download (1).svg) */}
      {pinnedList.length > 0 && !activeGroup && filterMode === 'all' && !search.trim() && (
        <section className="space-y-2.5">
          <div className="flex items-center justify-between">
            <h2 className="text-xs font-bold uppercase tracking-wider text-app-dim">Pinned projects ({pinnedList.length})</h2>
          </div>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {pinnedList.slice(0, 4).map((r) => {
              const base = r.path.split(/[\\/]/).pop() || r.path;
              return (
                <div
                  key={r.path}
                  className="surface p-4 space-y-3 hover:border-app-accent/50 transition-colors"
                >
                  <div className="flex items-start justify-between gap-2">
                    <button
                      type="button"
                      onClick={() => void onInspectRepo(r.path)}
                      className="flex items-center gap-2.5 min-w-0 text-left"
                    >
                      <div className={`w-9 h-9 rounded-[8px] flex items-center justify-center shrink-0 ${r.hasIssue ? 'well-warn' : 'well-indigo'}`}>
                        <FolderGit2 className="w-4 h-4" />
                      </div>
                      <div className="min-w-0">
                        <div className="text-sm font-bold text-app-text truncate">{base}</div>
                        <div className="text-[11px] text-app-muted truncate">
                          {r.accountName || r.expectedAccount || 'Local'} {r.branch ? `· ${r.branch}` : ''}
                        </div>
                      </div>
                    </button>
                    <button
                      type="button"
                      onClick={() => onTogglePin(r.path)}
                      className="btn-ghost p-1 text-app-accent"
                      title="Unpin"
                    >
                      <Bookmark className="w-3.5 h-3.5 fill-current" />
                    </button>
                  </div>
                  <div className="text-[11px] font-mono text-app-dim truncate">{r.path}</div>
                  <div className="flex items-center justify-between gap-2">
                    <StatusPill tone={r.hasIssue ? 'warn' : 'ok'} label={r.hasIssue ? r.issueTag || 'Attention' : 'Protected'} />
                    <button
                      type="button"
                      onClick={() => void onInspectRepo(r.path)}
                      className="text-xs font-semibold text-app-accent-soft hover:underline"
                    >
                      Open workspace →
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* Search, Filter & Sort Toolbar */}
      <div className="surface p-3 flex flex-col lg:flex-row lg:items-center justify-between gap-3">
        <div className="flex items-center gap-1.5 flex-wrap text-xs">
          {(
            [
              ['all', `All repositories (${repos.length})`],
              ['pinned', `Pinned (${pinnedList.length})`],
              ['protected', `Protected (${repos.filter((r) => !r.hasIssue).length})`],
              ['attention', `Needs attention (${repos.filter((r) => r.hasIssue).length})`],
              ['external', `External (${repos.filter((r) => r.isExternalOrigin).length})`],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              onClick={() => setFilterMode(id)}
              className={`px-2.5 py-1 rounded-[7px] font-medium transition-colors ${
                filterMode === id ? 'bg-app-selected text-app-selected-text' : 'text-app-muted hover:bg-app-hover'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-2 flex-wrap">
          <div className="relative min-w-[200px] flex-1 sm:flex-initial">
            <Search className="w-3.5 h-3.5 text-app-dim absolute left-2.5 top-1/2 -translate-y-1/2" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Find a repository, branch, path..."
              className="input pl-8 py-1 text-xs min-h-[32px]"
            />
          </div>
          {accounts.length > 0 && (
            <select
              aria-label="Filter by account"
              value={acctFilter}
              onChange={(e) => setAcctFilter(e.target.value)}
              className="select py-1 text-xs min-h-[32px] w-auto"
            >
              <option value="all">All accounts</option>
              {accounts.map((a) => (
                <option key={a.id} value={a.name}>
                  {a.name}
                </option>
              ))}
            </select>
          )}
          <select
            aria-label="Sort repositories"
            value={sortBy}
            onChange={(e) => setSortBy(e.target.value as typeof sortBy)}
            className="select py-1 text-xs min-h-[32px] w-auto"
          >
            <option value="issues">Sort: Attention first</option>
            <option value="edits">Sort: Active edits</option>
            <option value="name">Sort: Name</option>
          </select>
          <div className="inline-flex p-0.5 rounded-[7px] bg-app-input border border-app-border text-[11px]">
            <button
              type="button"
              onClick={() => setViewLayout('cards')}
              className={`px-2 py-0.5 rounded-[5px] font-medium ${viewLayout === 'cards' ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted'}`}
            >
              Cards
            </button>
            <button
              type="button"
              onClick={() => setViewLayout('table')}
              className={`px-2 py-0.5 rounded-[5px] font-medium ${viewLayout === 'table' ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted'}`}
            >
              Table
            </button>
          </div>
          <button
            type="button"
            onClick={() => onScanRepos()}
            disabled={scanning}
            className="btn-secondary py-1 min-h-[32px] text-xs"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Repository Table / Cards / Empty & Zero-Result States */}
      {repos.length === 0 ? (
        <div className="surface p-12 text-center space-y-3">
          <FolderPlus className="w-9 h-9 text-app-accent mx-auto opacity-80" />
          <div className="text-sm font-semibold text-app-text">No projects yet</div>
          <p className="text-xs text-app-muted max-w-md mx-auto">
            Add an existing Git folder or clone a repository to track identity policies, protect .env files, and manage branches.
          </p>
          <div className="flex justify-center gap-2 pt-1">
            <button type="button" onClick={handleBrowseAndReview} className="btn-secondary">
              Add existing folder
            </button>
            <button type="button" onClick={onOpenCloneModal} className="btn-primary">
              Clone repository
            </button>
          </div>
        </div>
      ) : filteredRepos.length === 0 ? (
        <div className="surface p-10 text-center space-y-3">
          <div className="text-sm font-semibold text-app-text">No matching results</div>
          <p className="text-xs text-app-muted">Try a different search or remove one of the active filters.</p>
          <button
            type="button"
            onClick={() => {
              setFilterMode('all');
              setAcctFilter('all');
              setActiveGroupId('');
              setSearch('');
            }}
            className="btn-secondary"
          >
            Clear all filters
          </button>
        </div>
      ) : viewLayout === 'cards' ? (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3.5">
          {filteredRepos.map((r) => {
            const name = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
            const isPinned = pinnedSet.has(normKey(r.path));
            return (
              <div key={r.path} className="surface p-4 space-y-3 hover:border-app-accent/50 transition-colors">
                <div className="flex items-start justify-between gap-2">
                  <button
                    type="button"
                    onClick={() => void onInspectRepo(r.path)}
                    className="flex items-center gap-2.5 min-w-0 text-left"
                  >
                    <div className={`w-9 h-9 rounded-[8px] flex items-center justify-center shrink-0 ${r.hasIssue ? 'well-warn' : 'well-indigo'}`}>
                      <FolderGit2 className="w-4 h-4" />
                    </div>
                    <div className="min-w-0">
                      <div className="text-xs font-bold text-app-text truncate">{name}</div>
                      <div className="text-[11px] text-app-muted truncate">
                        {r.accountName || r.expectedAccount || 'Local'} {r.branch ? `· ${r.branch}` : ''}
                      </div>
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={() => onTogglePin(r.path)}
                    className={`btn-ghost p-1 ${isPinned ? 'text-app-accent' : 'text-app-dim'}`}
                    title={isPinned ? 'Unpin' : 'Pin'}
                  >
                    <Bookmark className={`w-3.5 h-3.5 ${isPinned ? 'fill-current' : ''}`} />
                  </button>
                </div>
                <div className="text-[11px] font-mono text-app-dim truncate">{r.path}</div>
                <div className="flex items-center justify-between gap-2 pt-1 border-t border-app-border/60">
                  <StatusPill tone={r.hasIssue ? 'warn' : 'ok'} label={r.hasIssue ? r.issueTag || 'Attention' : 'Protected'} />
                  <button
                    type="button"
                    onClick={() => void onInspectRepo(r.path)}
                    className="text-xs font-semibold text-app-accent-soft hover:underline"
                  >
                    Open →
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        <div className="surface overflow-x-auto">
          <table className="w-full text-left border-collapse text-xs">
            <thead>
              <tr className="border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                <th className="py-2.5 px-4">Repository</th>
                <th className="py-2.5 px-3">Location</th>
                <th className="py-2.5 px-3">Identity &amp; Branch</th>
                <th className="py-2.5 px-3">Status</th>
                <th className="py-2.5 px-4 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-app-border">
              {filteredRepos.map((r) => {
                const name = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
                const isPinned = pinnedSet.has(normKey(r.path));
                const isSelected = activeRepoPath && normKey(activeRepoPath) === normKey(r.path);
                return (
                  <tr
                    key={r.path}
                    className={`hover:bg-app-hover/60 transition-colors ${isSelected ? 'bg-app-selected/30' : ''}`}
                  >
                    <td className="py-3 px-4">
                      <button
                        type="button"
                        onClick={() => void onInspectRepo(r.path)}
                        className="flex items-center gap-2.5 text-left font-semibold text-app-text hover:text-app-accent-soft"
                      >
                        <FolderGit2 className="w-4 h-4 text-app-accent shrink-0" />
                        <span>{name}</span>
                        {(r.unpushedCount || 0) > 0 && (
                          <span className="pill-accent font-mono">↑{r.unpushedCount}</span>
                        )}
                      </button>
                    </td>
                    <td className="py-3 px-3 font-mono text-[11px] text-app-muted max-w-[280px] truncate" title={r.path}>
                      {r.path}
                    </td>
                    <td className="py-3 px-3">
                      <div className="flex items-center gap-1.5 flex-wrap">
                        <span className="pill-muted">
                          {r.isExternalOrigin ? `External (@${r.remoteOwner || 'remote'})` : r.accountName || r.expectedAccount || 'Local'}
                        </span>
                        {r.branch && (
                          <span className="font-mono text-[11px] text-app-dim inline-flex items-center gap-0.5">
                            <GitBranch className="w-3 h-3" /> {r.branch}
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="py-3 px-3">
                      <StatusPill
                        tone={r.hasIssue ? 'warn' : 'ok'}
                        label={r.hasIssue ? r.issueTag || 'Needs attention' : 'Protected'}
                      />
                    </td>
                    <td className="py-3 px-4">
                      <div className="flex items-center justify-end gap-1">
                        <button
                          type="button"
                          onClick={() => void onInspectRepo(r.path)}
                          className="btn-secondary py-1 px-2.5 min-h-[28px] text-[11px]"
                        >
                          Open
                        </button>
                        <button
                          type="button"
                          onClick={() => onTogglePin(r.path)}
                          className={`btn-ghost p-1 min-h-[28px] ${isPinned ? 'text-app-accent' : 'text-app-dim'}`}
                          title={isPinned ? 'Unpin' : 'Pin'}
                        >
                          <Bookmark className={`w-3.5 h-3.5 ${isPinned ? 'fill-current' : ''}`} />
                        </button>
                        <button
                          type="button"
                          onClick={() => openInEditor(r.path).catch(() => {})}
                          className="btn-ghost p-1 min-h-[28px]"
                          title="Open in VS Code"
                        >
                          <Code2 className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => openInTerminal(r.path).catch(() => {})}
                          className="btn-ghost p-1 min-h-[28px]"
                          title="Open Terminal"
                        >
                          <Terminal className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => openInFileExplorer(r.path).catch(() => {})}
                          className="btn-ghost p-1 min-h-[28px]"
                          title="Show in Explorer"
                        >
                          <FolderOpen className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => {
                            setDeleteRepo(r);
                            setDeleteTypedName('');
                          }}
                          className="btn-ghost p-1 min-h-[28px] text-app-dim hover:text-app-err"
                          title="Delete local repository..."
                        >
                          <Trash2 className="w-3.5 h-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {/* Modal: Review Existing Repository (Design Spec ...504.svg) */}
      <Modal
        open={reviewOpen}
        onClose={() => setReviewOpen(false)}
        title="Review repository before adding"
        width="max-w-lg"
      >
        <div className="space-y-4 text-xs">
          <div className="p-3 rounded-[8px] bg-app-input border border-app-border space-y-1">
            <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Repository path</div>
            <div className="font-mono text-app-text break-all">{reviewPath}</div>
          </div>
          {reviewLoading ? (
            <div className="py-6 flex items-center justify-center gap-2 text-app-muted">
              <Loader2 className="w-4 h-4 animate-spin" /> Inspecting Git metadata (read-only)...
            </div>
          ) : reviewInsp && reviewInsp.isGitRepo ? (
            <div className="p-3.5 rounded-[8px] bg-app-surface border border-app-border space-y-2">
              <div className="flex items-center gap-2 text-app-ok font-semibold">
                <CheckCircle2 className="w-4 h-4" /> Git repository detected safely
              </div>
              <div className="grid grid-cols-2 gap-2 text-[11px]">
                <div><span className="text-app-dim">Author:</span> <span className="font-mono text-app-text">{reviewInsp.effectiveName || 'Unset'}</span></div>
                <div><span className="text-app-dim">Email:</span> <span className="font-mono text-app-text">{reviewInsp.effectiveEmail || 'Unset'}</span></div>
                <div><span className="text-app-dim">Matched profile:</span> <span className="text-app-text font-medium">{reviewInsp.activeAccount || 'None'}</span></div>
                <div><span className="text-app-dim">Issues:</span> <span className="text-app-text">{reviewInsp.issues?.length || 0}</span></div>
              </div>
              <div className="text-[11px] text-app-muted pt-1">
                Unknown Git hooks and scripts were not executed during this review.
              </div>
            </div>
          ) : (
            <div className="p-3 rounded-[8px] bg-app-err/10 border border-app-err/30 text-app-err">
              This folder is not a Git repository (no <code className="font-mono">.git</code> folder detected).
            </div>
          )}
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setReviewOpen(false)} className="btn-secondary">
              Cancel
            </button>
            <button
              type="button"
              disabled={!reviewInsp?.isGitRepo}
              onClick={async () => {
                if (!reviewInsp?.repoPath) return;
                setReviewOpen(false);
                await onInspectRepo(reviewInsp.repoPath);
              }}
              className="btn-primary"
            >
              Open Workspace
            </button>
          </div>
        </div>
      </Modal>

      {/* Modal: Relink Moved Repo (...505.svg) */}
      <Modal
        open={Boolean(relinkTarget)}
        onClose={() => setRelinkTarget(null)}
        title="Repository location changed"
      >
        <div className="space-y-4 text-xs">
          <div className="p-3 rounded-[8px] bg-app-warn/10 border border-app-warn/30 space-y-1">
            <div className="text-[10px] font-bold uppercase text-app-warn">Previous path · Not found</div>
            <div className="font-mono text-app-text break-all">{relinkTarget}</div>
          </div>
          <div className="space-y-1.5">
            <label className="field-label">Select verified new folder</label>
            <div className="flex gap-2">
              <input
                value={relinkNewPath}
                onChange={(e) => setRelinkNewPath(e.target.value)}
                placeholder="Choose new Git folder..."
                className="input font-mono flex-1"
              />
              <button
                type="button"
                onClick={async () => {
                  const p = await selectDirectory('Locate Moved Git Repository');
                  if (p) setRelinkNewPath(p);
                }}
                className="btn-secondary shrink-0"
              >
                Browse
              </button>
            </div>
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setRelinkTarget(null)} className="btn-secondary">
              Cancel
            </button>
            <button
              type="button"
              disabled={!relinkNewPath.trim() || busyKey === 'relink'}
              onClick={() => void handleRelink()}
              className="btn-primary"
            >
              Verify &amp; Relink
            </button>
          </div>
        </div>
      </Modal>

      {/* Modal: Group Project Workspaces (...507.svg) */}
      <Modal
        open={groupModalOpen}
        onClose={() => setGroupModalOpen(false)}
        title="Group repositories into a Project"
        width="max-w-lg"
      >
        <form onSubmit={handleCreateGroup} className="space-y-4 text-xs">
          <div>
            <label className="field-label">Project Name *</label>
            <input
              required
              value={groupName}
              onChange={(e) => setGroupName(e.target.value)}
              placeholder="e.g., Dokani SaaS or Client Portal"
              className="input"
            />
          </div>
          <div>
            <label className="field-label">Short Description</label>
            <input
              value={groupDesc}
              onChange={(e) => setGroupDesc(e.target.value)}
              placeholder="API, Web frontend & worker services"
              className="input"
            />
          </div>
          <div className="space-y-1.5">
            <label className="field-label">Include repositories ({groupSelectedPaths.length} selected)</label>
            <div className="surface max-h-56 overflow-y-auto divide-y divide-app-border">
              {repos.map((r) => {
                const name = r.path.split(/[\\/]/).pop() || r.path;
                const checked = groupSelectedPaths.includes(r.path);
                return (
                  <label key={r.path} className="px-3 py-2 flex items-center gap-2.5 cursor-pointer hover:bg-app-hover">
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() =>
                        setGroupSelectedPaths((prev) =>
                          prev.includes(r.path) ? prev.filter((x) => x !== r.path) : [...prev, r.path]
                        )
                      }
                    />
                    <div className="min-w-0 flex-1">
                      <div className="font-semibold text-app-text">{name}</div>
                      <div className="text-[11px] font-mono text-app-dim truncate">{r.path}</div>
                    </div>
                  </label>
                );
              })}
            </div>
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setGroupModalOpen(false)} className="btn-secondary">
              Cancel
            </button>
            <button type="submit" disabled={!groupName.trim()} className="btn-primary">
              Create Project Group
            </button>
          </div>
        </form>
      </Modal>

      {/* Modal: Delete Local Repository Guard (download.svg) */}
      <Modal
        open={Boolean(deleteRepo)}
        onClose={() => setDeleteRepo(null)}
        title="Delete this repository?"
      >
        {deleteRepo && (() => {
          const base = deleteRepo.path.split(/[\\/]/).filter(Boolean).pop() || deleteRepo.path;
          return (
            <form onSubmit={handleConfirmDeleteRepo} className="space-y-4 text-xs">
              <div className="p-3 rounded-[8px] bg-app-err/10 border border-app-err/30 text-app-err space-y-1">
                <div className="font-semibold">This action permanently deletes the local folder from disk.</div>
                <div className="text-[11px]">Remote repositories on GitHub/GitLab are untouched.</div>
              </div>
              <div className="p-3 rounded-[8px] bg-app-input border border-app-border font-mono text-app-text break-all">
                {deleteRepo.path}
              </div>
              <div>
                <label className="field-label">
                  Type exact folder name <code className="font-mono font-bold text-app-text">{base}</code> to confirm:
                </label>
                <input
                  required
                  value={deleteTypedName}
                  onChange={(e) => setDeleteTypedName(e.target.value)}
                  placeholder={base}
                  className="input font-mono"
                />
              </div>
              <div className="flex justify-end gap-2">
                <button type="button" onClick={() => setDeleteRepo(null)} className="btn-secondary">
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={deleteTypedName.trim() !== base || busyKey === 'del-repo'}
                  className="btn-danger"
                >
                  {busyKey === 'del-repo' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                  Delete Permanently
                </button>
              </div>
            </form>
          );
        })()}
      </Modal>
    </div>
  );
}
