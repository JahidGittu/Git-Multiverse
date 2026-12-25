import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  Bookmark,
  Check,
  CheckCircle2,
  Code2,
  Copy,
  FolderGit2,
  FolderOpen,
  GitBranch,
  Laptop,
  Loader2,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Terminal,
  UserCheck,
  Wrench,
} from 'lucide-react';
import Modal from '../components/Modal';
import StatusPill from '../components/StatusPill';
import ConfigPreviewModal from '../components/ConfigPreviewModal';
import {
  applyRescueFix,
  batchFixUnpushedEmails,
  openInEditor,
  openInFileExplorer,
  openInTerminal,
  previewConfigAction,
} from '../api';
import type {
  Account,
  AuditLog,
  ConfigPreviewResult,
  DashboardStats,
  DirectoryRule,
  GitHubVaultSnapshotSummary,
  RepoScanResult,
} from '../api/types';
import { useToast } from '../components/Toast';
import type { NavPage } from './WorkspaceView';

interface OverviewViewProps {
  accounts: Account[];
  stats: DashboardStats | null;
  rules: DirectoryRule[];
  repos: RepoScanResult[];
  vaultSnapshots?: GitHubVaultSnapshotSummary[];
  audits?: AuditLog[];
  pinnedRepos?: string[];
  onTogglePin?: (repoPath: string) => void;
  accountFilter: string;
  onAccountFilterChange: (acct: string) => void;
  activeRepoPath: string;
  scanning: boolean;
  importingFromPC: boolean;
  onNavigate: (page: NavPage) => void;
  onInspectRepo: (repoPath: string) => Promise<void>;
  onScanRepos: () => Promise<void>;
  onOpenAccounts: () => void;
  onOpenRules: () => void;
  onOpenCloneModal: () => void;
  onOpenDiagnose: (repoPath?: string) => void;
  onOpenSettingsFolders: () => void;
  onOpenDeviceShelf?: () => void;
  onOpenProjects?: () => void;
  onCreateCheckpointQuick?: () => void;
  onRefreshAll: () => Promise<void>;
}

export function repoBelongsToAccount(repo: RepoScanResult, acctName: string): boolean {
  if (!acctName || acctName === 'all') return true;
  if (acctName === '__external__') return Boolean(repo.isExternalOrigin);
  if (repo.isExternalOrigin) return false;
  const owner = (repo.ownerAccount || repo.expectedAccount || repo.accountName || '').trim().toLowerCase();
  return owner === acctName.trim().toLowerCase();
}

function getGreeting(): string {
  const hr = new Date().getHours();
  if (hr < 12) return 'Good morning';
  if (hr < 17) return 'Good afternoon';
  return 'Good evening';
}

export default function OverviewView({
  accounts = [],
  stats,
  rules = [],
  repos = [],
  vaultSnapshots = [],
  audits = [],
  pinnedRepos = [],
  onTogglePin,
  accountFilter = 'all',
  onAccountFilterChange,
  activeRepoPath,
  scanning,
  onNavigate,
  onInspectRepo,
  onScanRepos,
  onOpenAccounts,
  onOpenRules,
  onOpenCloneModal,
  onOpenDiagnose,
  onOpenSettingsFolders,
  onOpenDeviceShelf,
  onOpenProjects,
  onCreateCheckpointQuick,
  onRefreshAll,
}: OverviewViewProps) {
  const { toast } = useToast();
  const [busyKey, setBusyKey] = useState('');
  const [inspectBanner, setInspectBanner] = useState('');
  const [fixListOpen, setFixListOpen] = useState(false);
  const [syncGuideOpen, setSyncGuideOpen] = useState(false);
  const [copiedKey, setCopiedKey] = useState('');
  const [previewReq, setPreviewReq] = useState<{
    preview: ConfigPreviewResult;
    onApply: () => Promise<void>;
  } | null>(null);

  const pinnedSet = useMemo(() => new Set(pinnedRepos.map((p) => p.toLowerCase())), [pinnedRepos]);
  const staleRules = rules.filter((r) => r.exists === false);
  const issueReposAll = useMemo(() => repos.filter((r) => r.hasIssue), [repos]);

  const scopedRepos = useMemo(
    () => (accountFilter === 'all' ? repos : repos.filter((r) => repoBelongsToAccount(r, accountFilter))),
    [repos, accountFilter]
  );

  const sortedProjects = useMemo(() => {
    const arr = [...scopedRepos];
    arr.sort((a, b) => {
      const aPin = pinnedSet.has(a.path.toLowerCase()) ? 1 : 0;
      const bPin = pinnedSet.has(b.path.toLowerCase()) ? 1 : 0;
      if (aPin !== bPin) return bPin - aPin;
      if (Boolean(a.hasIssue) !== Boolean(b.hasIssue)) return a.hasIssue ? -1 : 1;
      return (b.unpushedCount || 0) - (a.unpushedCount || 0);
    });
    return arr.slice(0, 5);
  }, [scopedRepos, pinnedSet]);

  const protectedEnvCount = useMemo(
    () => repos.filter((r) => Boolean(r.accountName) || Boolean(r.expectedAccount)).length,
    [repos]
  );
  const devicesCount = useMemo(() => {
    const names = new Set<string>();
    vaultSnapshots.forEach((s) => {
      if (s.manifest?.deviceName) names.add(s.manifest.deviceName);
    });
    return Math.max(1, names.size);
  }, [vaultSnapshots]);

  const remoteIncomingCount = vaultSnapshots.filter((s) => s.fromOtherDevice).length;
  const externalCount = repos.filter((r) => Boolean(r.isExternalOrigin)).length;

  useEffect(() => {
    if (!inspectBanner) return;
    const t = window.setTimeout(() => setInspectBanner(''), 3000);
    return () => window.clearTimeout(t);
  }, [inspectBanner]);

  const copyText = (key: string, text: string, label: string) => {
    navigator.clipboard
      .writeText(text)
      .then(() => {
        setCopiedKey(key);
        toast(`Copied ${label}`, 'success');
        setTimeout(() => setCopiedKey(''), 1500);
      })
      .catch(() => {});
  };

  const handleBindRepo = async (repo: RepoScanResult, accountName: string) => {
    setBusyKey(`bind:${repo.path}`);
    try {
      const preview = await previewConfigAction(repo.path, 'bind-account', accountName, 'local');
      setPreviewReq({
        preview,
        onApply: async () => {
          setBusyKey(`bind:${repo.path}`);
          try {
            const res = await applyRescueFix(repo.path, 'bind-account-https', { account: accountName });
            toast(res.summary, res.success ? 'success' : 'error');
            setPreviewReq(null);
            await onRefreshAll();
            await onScanRepos();
          } finally {
            setBusyKey('');
          }
        },
      });
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  const handleBatchFixEmails = async () => {
    setBusyKey('batch-emails');
    try {
      const fixed = await batchFixUnpushedEmails(issueReposAll.map((r) => r.path));
      toast(
        fixed > 0 ? `Updated commit emails across ${fixed} repo(s).` : 'No unpushed wrong emails found.',
        fixed > 0 ? 'success' : 'info'
      );
      await onScanRepos();
      await onRefreshAll();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  return (
    <div className="p-6 max-w-[1320px] mx-auto space-y-5">
      {/* Design Spec Hero Greeting Header (downloadll.svg) */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-[24px] font-bold tracking-tight text-app-text">{getGreeting()}</h1>
          <p className="text-xs text-app-muted mt-0.5">Your development workspace at a glance.</p>
        </div>
        <div className="flex items-center gap-2.5 flex-wrap">
          <button type="button" onClick={onOpenAccounts} className="btn-secondary">
            <Plus className="w-3.5 h-3.5 text-app-muted" />
            Add account
          </button>
          <button type="button" onClick={onOpenCloneModal} className="btn-primary">
            <Plus className="w-3.5 h-3.5" />
            New project
          </button>
        </div>
      </div>

      {/* Attention Banner when actionable alerts exist */}
      {remoteIncomingCount > 0 && (
        <div className="banner-warn items-center justify-between">
          <div className="flex items-center gap-2 min-w-0">
            <Laptop className="w-4 h-4 shrink-0" />
            <span>
              <strong>
                {remoteIncomingCount} saved work snapshot{remoteIncomingCount > 1 ? 's' : ''}
              </strong>{' '}
              waiting from another device in Devices &amp; Sync.
            </span>
          </div>
          <button
            type="button"
            onClick={() => (onOpenDeviceShelf ? onOpenDeviceShelf() : onNavigate('devices'))}
            className="btn-secondary py-1 text-xs shrink-0"
          >
            Review Sync →
          </button>
        </div>
      )}

      {/* Row 1: 4 Design-Matched KPI Summary Cards (downloadll.svg) */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
        <button
          type="button"
          onClick={() => (onOpenProjects ? onOpenProjects() : onScanRepos())}
          className="surface p-4 text-left hover:border-app-accent/50 transition-colors group"
        >
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-3">
              <div className="w-9 h-9 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                <FolderGit2 className="w-4 h-4" />
              </div>
              <span className="text-xs font-medium text-app-muted">Repositories</span>
            </div>
            <ArrowRight className="w-3.5 h-3.5 text-app-dim group-hover:text-app-accent transition-colors" />
          </div>
          <div className="mt-4 flex items-baseline gap-2">
            <span className="text-2xl font-bold tabular-nums text-app-text">{String(repos.length).padStart(2, '0')}</span>
            <span className="text-[11px] text-app-dim">tracked locally</span>
          </div>
          <div className="text-[11px] text-app-muted mt-1">
            {repos.filter((r) => (r.unpushedCount || 0) > 0).length} with active edits · {accounts.length} profile{accounts.length === 1 ? '' : 's'}
          </div>
        </button>

        <button
          type="button"
          onClick={() => {
            if (activeRepoPath) onNavigate('workspace');
            else if (repos[0]) void onInspectRepo(repos[0].path);
            else onOpenAccounts();
          }}
          className="surface p-4 text-left hover:border-app-ok/50 transition-colors group"
        >
          <div className="flex items-center gap-3">
            <div className="w-9 h-9 rounded-[8px] well-ok flex items-center justify-center shrink-0">
              <ShieldCheck className="w-4 h-4" />
            </div>
            <span className="text-xs font-medium text-app-muted">Protected environments</span>
          </div>
          <div className="mt-4 flex items-baseline gap-2">
            <span className="text-2xl font-bold tabular-nums text-app-text">{String(protectedEnvCount).padStart(2, '0')}</span>
            <span className="text-[11px] text-app-dim">configured</span>
          </div>
          <div className="text-[11px] text-app-ok mt-1">
            {stats?.credentialHelperActive || stats?.globalHookInstalled ? 'Protection is enabled' : 'Enable guard in Settings'}
          </div>
        </button>

        <button
          type="button"
          onClick={() => onNavigate('devices')}
          className="surface p-4 text-left hover:border-app-border-strong transition-colors group"
        >
          <div className="flex items-center gap-3">
            <div className="w-9 h-9 rounded-[8px] well-slate flex items-center justify-center shrink-0">
              <Laptop className="w-4 h-4" />
            </div>
            <span className="text-xs font-medium text-app-muted">Devices</span>
          </div>
          <div className="mt-4 flex items-baseline gap-2">
            <span className="text-2xl font-bold tabular-nums text-app-text">{String(devicesCount).padStart(2, '0')}</span>
            <span className="text-[11px] text-app-dim">known device{devicesCount === 1 ? '' : 's'}</span>
          </div>
          <div className="text-[11px] text-app-muted mt-1">
            1 current · {Math.max(0, devicesCount - 1)} synced peer{devicesCount - 1 === 1 ? '' : 's'}
          </div>
        </button>

        <button
          type="button"
          onClick={() => (issueReposAll.length > 0 ? setFixListOpen(true) : onOpenDiagnose(activeRepoPath))}
          className="surface p-4 text-left hover:border-app-warn/50 transition-colors group"
        >
          <div className="flex items-center gap-3">
            <div className={`w-9 h-9 rounded-[8px] flex items-center justify-center shrink-0 ${issueReposAll.length > 0 ? 'well-warn' : 'well-ok'}`}>
              {issueReposAll.length > 0 ? <AlertTriangle className="w-4 h-4" /> : <CheckCircle2 className="w-4 h-4" />}
            </div>
            <span className="text-xs font-medium text-app-muted">Needs attention</span>
          </div>
          <div className="mt-4 flex items-baseline gap-2">
            <span className="text-2xl font-bold tabular-nums text-app-text">
              {String(issueReposAll.length + staleRules.length).padStart(2, '0')}
            </span>
            <span className="text-[11px] text-app-dim">pending check{issueReposAll.length + staleRules.length === 1 ? '' : 's'}</span>
          </div>
          <div className={`text-[11px] mt-1 ${issueReposAll.length > 0 ? 'text-app-warn' : 'text-app-ok'}`}>
            {issueReposAll.length > 0 ? 'Review recommended' : 'All checks clean'}
          </div>
        </button>
      </div>

      {/* Row 2: Left Your Projects (7/12) + Right System Health (5/12) */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
        {/* Your projects card */}
        <section className="lg:col-span-7 surface overflow-hidden">
          <div className="px-5 py-4 border-b border-app-border flex flex-col sm:flex-row sm:items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-bold text-app-text">Your projects</h2>
              <p className="text-[11px] text-app-muted">Pick up where you left off.</p>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => onScanRepos()}
                disabled={scanning}
                className="btn-ghost py-1 px-2 text-xs"
                title="Rescan local projects"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
                {scanning ? 'Scanning' : 'Rescan'}
              </button>
              <button
                type="button"
                onClick={() => (onOpenProjects ? onOpenProjects() : onNavigate('projects'))}
                className="text-xs font-semibold text-app-accent-soft hover:underline"
              >
                View all projects →
              </button>
            </div>
          </div>

          {/* Account Filter Pills when multiple accounts or external repos exist */}
          {(accounts.length > 1 || externalCount > 0) && (
            <div className="px-5 py-2 border-b border-app-border bg-app-hover/50 flex items-center gap-1.5 flex-wrap text-[11px]">
              <button
                type="button"
                onClick={() => onAccountFilterChange('all')}
                className={`px-2 py-0.5 rounded-full font-medium transition-colors ${
                  accountFilter === 'all' ? 'bg-app-accent text-white' : 'text-app-muted hover:bg-app-hover'
                }`}
              >
                All ({repos.length})
              </button>
              {accounts.map((a) => {
                const cnt = repos.filter((r) => repoBelongsToAccount(r, a.name)).length;
                const active = accountFilter.toLowerCase() === a.name.toLowerCase();
                return (
                  <button
                    key={a.id}
                    type="button"
                    onClick={() => onAccountFilterChange(a.name)}
                    className={`px-2 py-0.5 rounded-full font-medium transition-colors ${
                      active ? 'bg-app-accent text-white' : 'text-app-muted hover:bg-app-hover'
                    }`}
                  >
                    {a.name} ({cnt})
                  </button>
                );
              })}
              {externalCount > 0 && (
                <button
                  type="button"
                  onClick={() => onAccountFilterChange('__external__')}
                  className={`px-2 py-0.5 rounded-full font-medium transition-colors ${
                    accountFilter === '__external__' ? 'bg-app-accent text-white' : 'text-app-muted hover:bg-app-hover'
                  }`}
                >
                  External ({externalCount})
                </button>
              )}
            </div>
          )}

          {repos.length === 0 ? (
            <div className="p-8 text-center space-y-3">
              <p className="text-xs text-app-muted">
                No Git repositories found inside watched folders yet.
              </p>
              <div className="flex items-center justify-center gap-2 flex-wrap">
                <button type="button" onClick={onOpenSettingsFolders} className="btn-secondary">
                  Add Watched Folders
                </button>
                <button type="button" onClick={onOpenCloneModal} className="btn-primary">
                  Clone / New Repo
                </button>
              </div>
            </div>
          ) : (
            <div className="divide-y divide-app-border">
              {sortedProjects.map((r) => {
                const segs = r.path.split(/[\\/]/).filter(Boolean);
                const folderName = segs[segs.length - 1] || r.path;
                const isPinned = pinnedSet.has(r.path.toLowerCase());
                const ownerLabel = r.isExternalOrigin
                  ? `External${r.remoteOwner ? ` (@${r.remoteOwner})` : ''}`
                  : r.accountName || r.expectedAccount || 'Local';
                const rowBusy = busyKey === `bind:${r.path}`;

                return (
                  <div
                    key={r.path}
                    className="px-5 py-3 flex items-center justify-between gap-3 hover:bg-app-hover/60 transition-colors"
                  >
                    <button
                      type="button"
                      onClick={() => void onInspectRepo(r.path)}
                      className="flex items-center gap-3 min-w-0 flex-1 text-left"
                    >
                      <div className={`w-9 h-9 rounded-[8px] flex items-center justify-center shrink-0 ${r.hasIssue ? 'well-warn' : 'well-indigo'}`}>
                        <FolderGit2 className="w-4 h-4" />
                      </div>
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="text-xs font-semibold text-app-text truncate">{folderName}</span>
                          <span className="pill-muted">{ownerLabel}</span>
                          {r.branch && (
                            <span className="text-[11px] font-mono text-app-dim inline-flex items-center gap-0.5">
                              <GitBranch className="w-3 h-3" /> {r.branch}
                            </span>
                          )}
                          {(r.unpushedCount || 0) > 0 && (
                            <span className="pill-accent font-mono">↑{r.unpushedCount}</span>
                          )}
                        </div>
                        <div className="text-[11px] font-mono text-app-dim truncate mt-0.5">{r.path}</div>
                      </div>
                    </button>

                    <div className="flex items-center gap-1.5 shrink-0">
                      <StatusPill
                        tone={r.hasIssue ? 'warn' : 'ok'}
                        label={r.hasIssue ? r.issueTag || 'Attention' : 'Protected'}
                      />
                      {r.hasIssue && r.expectedAccount && (
                        <button
                          type="button"
                          disabled={rowBusy}
                          onClick={() => void handleBindRepo(r, r.expectedAccount!)}
                          className="btn-primary py-1 px-2.5 text-[11px] min-h-[28px]"
                        >
                          {rowBusy ? <Loader2 className="w-3 h-3 animate-spin" /> : `Bind ${r.expectedAccount}`}
                        </button>
                      )}
                      {onTogglePin && (
                        <button
                          type="button"
                          aria-label={isPinned ? `Unpin ${folderName}` : `Pin ${folderName}`}
                          onClick={() => onTogglePin(r.path)}
                          className={`btn-ghost px-1.5 py-1 min-h-[28px] ${isPinned ? 'text-app-accent' : 'text-app-dim'}`}
                          title={isPinned ? 'Unpin project' : 'Pin project'}
                        >
                          <Bookmark className={`w-3.5 h-3.5 ${isPinned ? 'fill-current' : ''}`} />
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => openInEditor(r.path).catch((e) => toast(String(e), 'error'))}
                        className="btn-ghost px-1.5 py-1 min-h-[28px]"
                        title="Open in VS Code"
                      >
                        <Code2 className="w-3.5 h-3.5" />
                      </button>
                      <button
                        type="button"
                        onClick={() => openInTerminal(r.path).catch((e) => toast(String(e), 'error'))}
                        className="btn-ghost px-1.5 py-1 min-h-[28px]"
                        title="Open Terminal"
                      >
                        <Terminal className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        {/* Right: System health card */}
        <section className="lg:col-span-5 surface overflow-hidden">
          <div className="px-5 py-4 border-b border-app-border flex items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-bold text-app-text">System health</h2>
              <p className="text-[11px] text-app-muted">Local components and protection checks.</p>
            </div>
            <button
              type="button"
              onClick={() => onOpenDiagnose(activeRepoPath)}
              className="btn-ghost py-1 px-2 text-xs text-app-accent-soft"
            >
              Diagnose →
            </button>
          </div>
          <div className="divide-y divide-app-border text-xs">
            <div className="px-5 py-3 flex items-center justify-between gap-2">
              <div>
                <div className="font-semibold text-app-text">Git integration</div>
                <div className="text-[11px] text-app-muted">{stats?.gitVersion || 'Installed and responding'}</div>
              </div>
              <StatusPill tone={stats?.gitVersion ? 'ok' : 'warn'} label={stats?.gitVersion ? 'Ready' : 'Check'} />
            </div>
            <div className="px-5 py-3 flex items-center justify-between gap-2">
              <div>
                <div className="font-semibold text-app-text">CLI connection</div>
                <div className="text-[11px] text-app-muted">gitm binary on local system</div>
              </div>
              <StatusPill tone={stats?.cliAvailable ? 'ok' : 'warn'} label={stats?.cliAvailable ? 'Ready' : 'Setup'} />
            </div>
            <div className="px-5 py-3 flex items-center justify-between gap-2">
              <div>
                <div className="font-semibold text-app-text">Credential integration</div>
                <div className="text-[11px] text-app-muted">Per-repo isolated push helper</div>
              </div>
              <StatusPill tone={stats?.credentialHelperActive ? 'ok' : 'warn'} label={stats?.credentialHelperActive ? 'Ready' : 'Inactive'} />
            </div>
            <div className="px-5 py-3 flex items-center justify-between gap-2">
              <div>
                <div className="font-semibold text-app-text">Sync &amp; hooks guard</div>
                <div className="text-[11px] text-app-muted">
                  {remoteIncomingCount > 0 ? `${remoteIncomingCount} remote snapshot(s) ready` : 'Global pre-commit protection'}
                </div>
              </div>
              <StatusPill
                tone={stats?.globalHookInstalled ? 'ok' : 'muted'}
                withIcon={false}
                label={stats?.globalHookInstalled ? 'Enabled' : 'Optional'}
              />
            </div>
          </div>
        </section>
      </div>

      {/* Row 3: Recent Activity (7/12) + Quick Actions 2x2 Grid (5/12) */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
        <section className="lg:col-span-7 surface overflow-hidden">
          <div className="px-5 py-4 border-b border-app-border flex items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-bold text-app-text">Recent activity</h2>
              <p className="text-[11px] text-app-muted">A timeline of recent local identity &amp; vault operations.</p>
            </div>
            {audits.length > 0 && (
              <span className="pill-muted">{audits.length} recorded</span>
            )}
          </div>
          {audits.length === 0 ? (
            <div className="p-6 text-xs text-app-muted text-center">
              Local audit events appear here as you switch accounts, clone, or encrypt .env vaults.
            </div>
          ) : (
            <div className="divide-y divide-app-border">
              {audits.slice(0, 5).map((a) => (
                <div key={a.id} className="px-5 py-2.5 flex items-center justify-between gap-3 text-xs">
                  <div className="flex items-center gap-2.5 min-w-0">
                    <span className="w-2 h-2 rounded-full bg-app-accent shrink-0" />
                    <div className="min-w-0">
                      <div className="font-medium text-app-text truncate">
                        {a.action} <span className="text-app-muted font-normal">· {a.resource_type}</span>
                      </div>
                    </div>
                  </div>
                  <span className="text-[11px] text-app-dim shrink-0">
                    {new Date(a.created_at).toLocaleDateString()}
                  </span>
                </div>
              ))}
            </div>
          )}
        </section>

        <section className="lg:col-span-5 surface overflow-hidden">
          <div className="px-5 py-4 border-b border-app-border">
            <h2 className="text-sm font-bold text-app-text">Quick actions</h2>
            <p className="text-[11px] text-app-muted">Common tasks, right when you need them.</p>
          </div>
          <div className="p-4 grid grid-cols-2 gap-3">
            <button
              type="button"
              onClick={onOpenCloneModal}
              className="p-3 rounded-[8px] bg-app-hover/70 hover:bg-app-hover border border-app-border text-left flex items-center gap-2.5 transition-colors"
            >
              <div className="w-8 h-8 rounded-[7px] well-indigo flex items-center justify-center shrink-0">
                <FolderGit2 className="w-4 h-4" />
              </div>
              <div className="min-w-0">
                <div className="text-xs font-semibold text-app-text truncate">Clone repo</div>
                <div className="text-[10px] text-app-muted truncate">Bring a project in</div>
              </div>
            </button>

            <button
              type="button"
              onClick={onOpenAccounts}
              className="p-3 rounded-[8px] bg-app-hover/70 hover:bg-app-hover border border-app-border text-left flex items-center gap-2.5 transition-colors"
            >
              <div className="w-8 h-8 rounded-[7px] well-ok flex items-center justify-center shrink-0">
                <UserCheck className="w-4 h-4" />
              </div>
              <div className="min-w-0">
                <div className="text-xs font-semibold text-app-text truncate">Add account</div>
                <div className="text-[10px] text-app-muted truncate">Connect an identity</div>
              </div>
            </button>

            <button
              type="button"
              onClick={() => (onCreateCheckpointQuick ? onCreateCheckpointQuick() : activeRepoPath ? onNavigate('workspace') : onOpenCloneModal())}
              className="p-3 rounded-[8px] bg-app-hover/70 hover:bg-app-hover border border-app-border text-left flex items-center gap-2.5 transition-colors"
            >
              <div className="w-8 h-8 rounded-[7px] well-slate flex items-center justify-center shrink-0">
                <Sparkles className="w-4 h-4" />
              </div>
              <div className="min-w-0">
                <div className="text-xs font-semibold text-app-text truncate">Create checkpoint</div>
                <div className="text-[10px] text-app-muted truncate">Save unfinished work</div>
              </div>
            </button>

            <button
              type="button"
              onClick={() => onOpenDiagnose(activeRepoPath)}
              className="p-3 rounded-[8px] bg-app-hover/70 hover:bg-app-hover border border-app-border text-left flex items-center gap-2.5 transition-colors"
            >
              <div className="w-8 h-8 rounded-[7px] well-warn flex items-center justify-center shrink-0">
                <Wrench className="w-4 h-4" />
              </div>
              <div className="min-w-0">
                <div className="text-xs font-semibold text-app-text truncate">Run diagnostics</div>
                <div className="text-[10px] text-app-muted truncate">Check app health</div>
              </div>
            </button>
          </div>
        </section>
      </div>

      {/* Modals Preserved */}
      <Modal
        open={fixListOpen}
        onClose={() => setFixListOpen(false)}
        title={`Repositories Needing Attention (${issueReposAll.length})`}
        width="max-w-2xl"
      >
        <div className="space-y-3 text-xs">
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <span className="text-app-muted">Review wrong emails, missing credentials, or unbound projects.</span>
            <div className="flex gap-2">
              {issueReposAll.length > 0 && (
                <button
                  type="button"
                  disabled={busyKey === 'batch-emails'}
                  onClick={handleBatchFixEmails}
                  className="btn-primary py-1"
                >
                  {busyKey === 'batch-emails' && <Loader2 className="w-3 h-3 animate-spin" />}
                  Fix All Unpushed Emails
                </button>
              )}
              {staleRules.length > 0 && (
                <button
                  type="button"
                  onClick={() => {
                    setFixListOpen(false);
                    onOpenRules();
                  }}
                  className="btn-secondary py-1"
                >
                  Prune {staleRules.length} Missing Rule(s)
                </button>
              )}
            </div>
          </div>

          <div className="surface divide-y divide-app-border max-h-96 overflow-y-auto">
            {issueReposAll.length === 0 ? (
              <div className="p-6 text-center text-app-muted">All scanned repositories are clean.</div>
            ) : (
              issueReposAll.map((r) => {
                const folderName = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
                return (
                  <div key={r.path} className="p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="font-semibold text-app-text">{folderName}</span>
                        <StatusPill tone="warn" label={r.issueTag || 'Attention'} />
                      </div>
                      <div className="text-[11px] font-mono text-app-muted truncate">{r.path}</div>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      <button
                        type="button"
                        onClick={() => {
                          setFixListOpen(false);
                          void onInspectRepo(r.path);
                        }}
                        className="btn-secondary py-1 text-xs"
                      >
                        Inspect
                      </button>
                      <button
                        type="button"
                        onClick={() => openInFileExplorer(r.path).catch(() => {})}
                        className="btn-ghost py-1 px-2"
                        title="Show folder"
                      >
                        <FolderOpen className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </div>
      </Modal>

      <Modal open={syncGuideOpen} onClose={() => setSyncGuideOpen(false)} title="Move Work to Another PC">
        <div className="space-y-3 text-xs text-app-muted">
          <div className="p-3 rounded-lg bg-app-input border border-app-border space-y-2">
            <div className="font-semibold text-app-text">Encrypted .gmshelf Handoff</div>
            <div className="flex items-center justify-between gap-2">
              <code className="font-mono text-app-text">gitm shelf push -a</code>
              <button
                type="button"
                onClick={() => copyText('push', 'gitm shelf push -a', 'command')}
                className="btn-ghost px-2 py-1"
              >
                {copiedKey === 'push' ? <Check className="w-3.5 h-3.5 text-app-ok" /> : <Copy className="w-3.5 h-3.5" />}
              </button>
            </div>
          </div>
        </div>
      </Modal>

      <ConfigPreviewModal
        onClose={() => setPreviewReq(null)}
        preview={previewReq?.preview || null}
        busy={Boolean(busyKey)}
        onConfirm={() => {
          if (previewReq) void previewReq.onApply();
        }}
      />
    </div>
  );
}
