import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  Check,
  Code2,
  Copy,
  FolderGit2,
  FolderOpen,
  GitBranch,
  GitCommitHorizontal,
  Loader2,
  Plus,
  RefreshCw,
  ShieldAlert,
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
  ConfigPreviewResult,
  DashboardStats,
  DirectoryRule,
  RepoScanResult,
} from '../api/types';
import { useToast } from '../components/Toast';
import type { NavPage } from './WorkspaceView';

interface OverviewViewProps {
  accounts: Account[];
  stats: DashboardStats | null;
  rules: DirectoryRule[];
  repos: RepoScanResult[];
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
  onRefreshAll: () => Promise<void>;
}

function repoBelongsToAccount(repo: RepoScanResult, acctName: string): boolean {
  if (!acctName || acctName === 'all') return true;
  const owner = (repo.ownerAccount || repo.expectedAccount || repo.accountName || '').trim().toLowerCase();
  return owner === acctName.trim().toLowerCase();
}

export default function OverviewView({
  accounts = [],
  stats,
  rules = [],
  repos = [],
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
  onRefreshAll,
}: OverviewViewProps) {
  const { toast } = useToast();
  const [queueFilter, setQueueFilter] = useState<'warn' | 'unpushed' | 'all'>('warn');
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [inlineAcctChoice, setInlineAcctChoice] = useState<Record<string, string>>({});
  const [copiedPath, setCopiedPath] = useState<string>('');
  const [previewReq, setPreviewReq] = useState<{
    preview: ConfigPreviewResult;
    onApply: () => Promise<void>;
  } | null>(null);
  const [batchModalOpen, setBatchModalOpen] = useState(false);
  const [batchAlsoRebindPush, setBatchAlsoRebindPush] = useState(false);

  const selectedAccountObj = useMemo(
    () =>
      accountFilter === 'all'
        ? undefined
        : accounts.find((a) => a.name.toLowerCase() === accountFilter.toLowerCase()),
    [accounts, accountFilter]
  );

  const scopedRepos = useMemo(
    () => (accountFilter === 'all' ? repos : repos.filter((r) => repoBelongsToAccount(r, accountFilter))),
    [repos, accountFilter]
  );

  const warnRepos = useMemo(() => scopedRepos.filter((r) => r.hasIssue), [scopedRepos]);
  const unpushedRepos = useMemo(
    () => scopedRepos.filter((r) => (r.unpushedCount || 0) > 0),
    [scopedRepos]
  );
  const unpushedMismatchRepos = useMemo(
    () => scopedRepos.filter((r) => (r.unpushedMismatchCount || 0) > 0),
    [scopedRepos]
  );
  const totalUnpushedCommits = useMemo(
    () => scopedRepos.reduce((sum, r) => sum + (r.unpushedCount || 0), 0),
    [scopedRepos]
  );
  const totalUnpushedMismatches = useMemo(
    () => scopedRepos.reduce((sum, r) => sum + (r.unpushedMismatchCount || 0), 0),
    [scopedRepos]
  );
  const dirtyReposCount = useMemo(
    () => scopedRepos.filter((r) => (r.dirtyCount || 0) > 0).length,
    [scopedRepos]
  );
  const allWarnCount = useMemo(() => repos.filter((r) => r.hasIssue).length, [repos]);
  const total403RiskCount = useMemo(
    () => repos.filter((r) => r.status === 'https-403-risk').length,
    [repos]
  );
  const lockedRepos = useMemo(() => repos.filter((r) => r.hasIndexLock), [repos]);
  const stagedSensitiveCount = useMemo(
    () => repos.reduce((sum, r) => sum + (r.stagedSensitiveCount || 0), 0),
    [repos]
  );
  const staleRulesCount = useMemo(() => rules.filter((r) => r.exists === false).length, [rules]);
  const missingTokenHTTPSAccounts = useMemo(
    () => accounts.filter((a) => !a.has_token && !a.ssh_key_id),
    [accounts]
  );

  const accountMismatchRepos = useMemo(() => {
    if (!selectedAccountObj) return [];
    return scopedRepos.filter(
      (r) => r.status === 'remote-mismatch' || r.status === 'no-identity' || r.status === 'unknown-identity'
    );
  }, [scopedRepos, selectedAccountObj]);

  useEffect(() => {
    if (warnRepos.length === 0 && queueFilter === 'warn' && unpushedRepos.length > 0) {
      setQueueFilter('unpushed');
    } else if (warnRepos.length === 0 && unpushedRepos.length === 0 && queueFilter === 'warn') {
      setQueueFilter('all');
    }
  }, [warnRepos.length, unpushedRepos.length, queueFilter]);

  const visibleRepos = useMemo(() => {
    if (queueFilter === 'warn') return warnRepos;
    if (queueFilter === 'unpushed') return unpushedRepos;
    return scopedRepos;
  }, [queueFilter, warnRepos, unpushedRepos, scopedRepos]);

  const credIsolated = Boolean(stats?.credentialHelperActive);
  const defaultAccount = accounts.find((a) => a.is_default) || accounts[0];

  const nextAction = useMemo(() => {
    if (accounts.length === 0) {
      return {
        tone: 'warn' as const,
        title: 'Add or import your Git accounts',
        desc: 'Import identities from local Git config, GitHub CLI, and SSH keys in one preview.',
        cta: 'Add or Import Account',
        action: () => onOpenAccounts(),
      };
    }
    if (stagedSensitiveCount > 0) {
      const firstSens = repos.find((r) => (r.stagedSensitiveCount || 0) > 0);
      return {
        tone: 'warn' as const,
        title: `Secret Alert: ${stagedSensitiveCount} sensitive .env/key file(s) staged`,
        desc: 'Staged secret files risk leaking or hitting GitHub GH013 Push Protection.',
        cta: 'Inspect & Protect',
        action: () => (firstSens ? void onInspectRepo(firstSens.path) : onOpenAccounts()),
      };
    }
    if (lockedRepos.length > 0) {
      return {
        tone: 'warn' as const,
        title: `${lockedRepos.length} project(s) blocked by .git/index.lock`,
        desc: 'A crashed editor or Git command left behind a lock file preventing commits.',
        cta: 'Inspect Locked Repo',
        action: () => void onInspectRepo(lockedRepos[0].path),
      };
    }
    if (totalUnpushedMismatches > 0) {
      return {
        tone: 'warn' as const,
        title: `Pre-push alert: ${totalUnpushedMismatches} unpushed commit(s) use the wrong email`,
        desc: `Across ${unpushedMismatchRepos.length} project(s), commits waiting to be pushed do not match the repository account.`,
        cta: `Fix ${totalUnpushedMismatches} Unpushed`,
        action: () => handleBatchFixAllUnpushed(),
      };
    }
    if (total403RiskCount > 0 && !credIsolated) {
      return {
        tone: 'warn' as const,
        title: `${total403RiskCount} HTTPS project(s) share cached OS login (HTTP 403 risk)`,
        desc: 'Enable per-repo push authentication so each folder sends its own saved token.',
        cta: 'Enable Per-Repo Auth',
        action: () => requestGlobalIsolateWithPreview(),
      };
    }
    if (staleRulesCount > 0) {
      return {
        tone: 'info' as const,
        title: `${staleRulesCount} folder rule(s) point to missing directories`,
        desc: 'Clean up deleted folders so your ~/.gitconfig rule list stays accurate.',
        cta: 'Review & Prune Rules',
        action: () => onOpenRules(),
      };
    }
    if (missingTokenHTTPSAccounts.length > 0) {
      return {
        tone: 'info' as const,
        title: `${missingTokenHTTPSAccounts[0].name} has no Access Token or SSH key yet`,
        desc: 'Save a PAT or link an SSH key so HTTPS/SSH pushes never fall back to the wrong OS login.',
        cta: 'Configure Credentials',
        action: () => onOpenAccounts(),
      };
    }
    return null;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    accounts.length,
    stagedSensitiveCount,
    lockedRepos.length,
    totalUnpushedMismatches,
    unpushedMismatchRepos.length,
    total403RiskCount,
    credIsolated,
    staleRulesCount,
    missingTokenHTTPSAccounts.length,
  ]);

  const requestGlobalIsolateWithPreview = async () => {
    try {
      const p = await previewConfigAction(activeRepoPath || repos[0]?.path || '', 'rebind-push-auth', defaultAccount?.name || '', '');
      setPreviewReq({
        preview: p,
        onApply: async () => {
          setBusyAction('isolate-global');
          try {
            const target = activeRepoPath || repos[0]?.path || '';
            const res = await applyRescueFix(target, 'enable-gitm-credential', { clearCached: 'true' });
            await Promise.all([onRefreshAll(), onScanRepos()]);
            toast(res.summary || 'Enabled per-repo push authentication', 'success');
          } finally {
            setBusyAction(null);
          }
        },
      });
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const handleBatchFixAllUnpushed = async () => {
    const paths = unpushedMismatchRepos.map((r) => r.path);
    if (paths.length === 0) return;
    setBusyAction('batch-unpushed');
    try {
      const fixed = await batchFixUnpushedEmails(paths);
      await Promise.all([onRefreshAll(), onScanRepos()]);
      toast(
        fixed > 0
          ? `Fixed ${fixed} unpushed commit author(s) cleanly.`
          : 'No unpushed mismatched commits left to rewrite.',
        fixed > 0 ? 'success' : 'info'
      );
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction(null);
    }
  };

  const handleQuickFixRepo = async (repo: RepoScanResult, explicitFixId?: string, explicitAccount?: string) => {
    const fixId = explicitFixId || repo.fixId || 'bind-account-https';
    setBusyAction(`${repo.path}:${fixId}`);
    try {
      const params: Record<string, string> = {};
      if (explicitAccount) {
        params.account = explicitAccount;
      } else if (fixId === 'allow-repo-mismatch' && repo.accountName) {
        params.account = repo.accountName;
      } else if (repo.expectedAccount) {
        params.account = repo.expectedAccount;
      } else if (defaultAccount) {
        params.account = defaultAccount.name;
      }
      if (fixId === 'enable-gitm-credential' || fixId === 'bind-account-https') {
        params.clearCached = 'true';
      }
      const res = await applyRescueFix(repo.path, fixId, params);
      await Promise.all([onRefreshAll(), onScanRepos()]);
      toast(res.summary || `Updated ${repo.path.split(/[\\/]/).pop()}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction(null);
    }
  };

  const handleApplyBatchAccount = async () => {
    if (!selectedAccountObj || accountMismatchRepos.length === 0) return;
    setBusyAction('batch-account');
    let fixed = 0;
    let firstErr = '';
    try {
      for (const r of accountMismatchRepos) {
        try {
          if (batchAlsoRebindPush) {
            await applyRescueFix(r.path, 'bind-account-https', {
              account: selectedAccountObj.name,
              clearCached: 'true',
            });
          } else {
            await applyRescueFix(r.path, 'bind-account-https', {
              account: selectedAccountObj.name,
            });
          }
          fixed++;
        } catch (err) {
          if (!firstErr) firstErr = String(err);
        }
      }
      setBatchModalOpen(false);
      await Promise.all([onRefreshAll(), onScanRepos()]);
      if (fixed > 0 && !firstErr) {
        toast(`Applied ${selectedAccountObj.name} to ${fixed} project(s).`, 'success');
      } else if (fixed > 0) {
        toast(`Updated ${fixed}/${accountMismatchRepos.length}; error: ${firstErr}`, 'warning');
      } else if (firstErr) {
        toast(firstErr, 'error');
      }
    } finally {
      setBusyAction(null);
    }
  };

  const handleCopyPath = (path: string) => {
    void navigator.clipboard?.writeText(path);
    setCopiedPath(path);
    window.setTimeout(() => setCopiedPath((c) => (c === path ? '' : c)), 1400);
  };

  const hasMixedProviders = new Set(accounts.map((a) => a.provider)).size > 1;

  return (
    <div className="px-6 py-5 max-w-6xl mx-auto space-y-5">
      {/* Compact Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-4 border-b border-app-border">
        <div className="space-y-1">
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-lg font-semibold text-app-text tracking-tight">Overview</h1>
            {allWarnCount > 0 ? (
              <StatusPill
                tone="warn"
                label={allWarnCount === 1 ? '1 Issue' : `${allWarnCount} Issues`}
              />
            ) : accounts.length === 0 ? (
              <StatusPill tone="muted" label="Setup Needed" />
            ) : repos.length === 0 ? (
              <StatusPill tone="muted" label="No Projects Found" />
            ) : (
              <StatusPill tone="ok" label={`All ${repos.length} Healthy`} />
            )}
          </div>
          <p className="text-xs text-app-muted">
            Launch projects in VS Code or Terminal, catch wrong-email commits before pushing, and resolve 403 errors.
          </p>
        </div>

        <div className="flex items-center gap-2 flex-wrap shrink-0">
          <button type="button" onClick={() => onOpenDiagnose(activeRepoPath)} className="btn-primary">
            <Wrench className="w-3.5 h-3.5" />
            Diagnose Error
          </button>
          <button type="button" onClick={onOpenCloneModal} className="btn-secondary">
            <Plus className="w-3.5 h-3.5" />
            Clone / New
          </button>
          <button
            type="button"
            onClick={onScanRepos}
            disabled={scanning}
            aria-label="Rescan projects"
            className="btn-secondary"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
            {scanning ? 'Scanning...' : 'Rescan'}
          </button>
        </div>
      </div>

      {/* Single Ranked Next-Step Banner */}
      {nextAction && (
        <div
          className={`surface p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 ${
            nextAction.tone === 'warn' ? 'border-app-warn/40' : 'border-app-accent/35'
          }`}
        >
          <div className="flex items-start gap-2.5 min-w-0">
            {nextAction.tone === 'warn' ? (
              <AlertTriangle className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
            ) : (
              <Sparkles className="w-4 h-4 text-app-accent-soft shrink-0 mt-0.5" />
            )}
            <div className="min-w-0">
              <div className="text-xs font-semibold text-app-text">{nextAction.title}</div>
              <div className="text-xs text-app-muted mt-0.5">{nextAction.desc}</div>
            </div>
          </div>
          <button
            type="button"
            disabled={Boolean(busyAction)}
            onClick={() => void nextAction.action()}
            className="btn-primary shrink-0"
          >
            {busyAction === 'batch-unpushed' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            {nextAction.cta}
          </button>
        </div>
      )}

      {/* Weekly Pre-Push & Workspace Digest */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <button
          type="button"
          onClick={() => setQueueFilter('all')}
          className={`surface p-3 text-left transition-colors hover:bg-app-hover/50 ${
            queueFilter === 'all' ? 'border-app-accent/50' : ''
          }`}
        >
          <div className="text-xs text-app-muted flex items-center justify-between">
            <span>Projects</span>
            <FolderGit2 className="w-3.5 h-3.5 text-app-accent-soft" />
          </div>
          <div className="text-lg font-semibold text-app-text mt-1 tabular-nums">{scopedRepos.length}</div>
          <div className="text-[11px] text-app-dim mt-0.5">
            {accounts.length} profile{accounts.length === 1 ? '' : 's'} configured
          </div>
        </button>

        <button
          type="button"
          onClick={() => setQueueFilter('unpushed')}
          className={`surface p-3 text-left transition-colors hover:bg-app-hover/50 ${
            queueFilter === 'unpushed' ? 'border-app-accent/50' : ''
          }`}
        >
          <div className="text-xs text-app-muted flex items-center justify-between">
            <span>Unpushed Commits</span>
            <GitCommitHorizontal className="w-3.5 h-3.5 text-app-accent-soft" />
          </div>
          <div className="text-lg font-semibold text-app-text mt-1 tabular-nums">
            {totalUnpushedCommits}
          </div>
          <div className={`text-[11px] mt-0.5 ${totalUnpushedMismatches > 0 ? 'text-app-warn font-medium' : 'text-app-dim'}`}>
            {totalUnpushedMismatches > 0
              ? `${totalUnpushedMismatches} wrong email`
              : `${unpushedRepos.length} repo(s) ahead`}
          </div>
        </button>

        <button
          type="button"
          onClick={() => setQueueFilter('all')}
          className="surface p-3 text-left transition-colors hover:bg-app-hover/50"
        >
          <div className="text-xs text-app-muted flex items-center justify-between">
            <span>Modified Working Trees</span>
            <GitBranch className="w-3.5 h-3.5 text-app-dim" />
          </div>
          <div className="text-lg font-semibold text-app-text mt-1 tabular-nums">{dirtyReposCount}</div>
          <div className="text-[11px] text-app-dim mt-0.5">Repos with local edits</div>
        </button>

        <button
          type="button"
          onClick={() => setQueueFilter('warn')}
          className={`surface p-3 text-left transition-colors hover:bg-app-hover/50 ${
            queueFilter === 'warn' ? 'border-app-warn/50' : ''
          }`}
        >
          <div className="text-xs text-app-muted flex items-center justify-between">
            <span>Identity / Auth Issues</span>
            <ShieldAlert className={`w-3.5 h-3.5 ${warnRepos.length > 0 ? 'text-app-warn' : 'text-app-ok'}`} />
          </div>
          <div className="text-lg font-semibold text-app-text mt-1 tabular-nums">{warnRepos.length}</div>
          <div className="text-[11px] text-app-dim mt-0.5">
            {credIsolated ? 'Per-repo push auth On' : 'Shared OS login risk'}
          </div>
        </button>
      </div>

      {/* Account Scope Filter Bar (strictly view filter; never sets global fallback silently) */}
      {accounts.length > 0 && (
        <div className="surface p-3.5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-semibold text-app-text flex items-center gap-2">
              <UserCheck className="w-3.5 h-3.5 text-app-accent-soft" />
              Filter Projects by Account ({accounts.length})
            </span>
            <div className="flex items-center gap-3 text-xs">
              <button type="button" onClick={onOpenSettingsFolders} className="text-app-muted hover:text-app-text">
                Watched Folders →
              </button>
              <button type="button" onClick={onOpenAccounts} className="text-app-accent-soft hover:underline">
                Accounts &amp; Rules →
              </button>
            </div>
          </div>

          <div className="flex flex-wrap gap-1.5">
            <button
              type="button"
              onClick={() => onAccountFilterChange('all')}
              className={`px-2.5 py-1 rounded text-xs font-medium border flex items-center gap-1.5 transition-colors ${
                accountFilter === 'all'
                  ? 'bg-app-selected border-app-accent/50 text-app-selected-text'
                  : 'bg-app-input border-app-border text-app-muted hover:text-app-text'
              }`}
            >
              <span>All Accounts</span>
              <span className="font-mono text-[11px] opacity-75">{repos.length}</span>
            </button>

            {accounts.map((acc) => {
              const owned = repos.filter((r) => repoBelongsToAccount(r, acc.name));
              const ownedWarn = owned.filter((r) => r.hasIssue).length;
              const isSelected = accountFilter.toLowerCase() === acc.name.toLowerCase();
              return (
                <button
                  key={acc.id}
                  type="button"
                  onClick={() => onAccountFilterChange(acc.name)}
                  title={`${acc.display_name || acc.name} <${acc.email}> [${acc.provider}]`}
                  className={`px-2.5 py-1 rounded text-xs font-medium border flex items-center gap-1.5 transition-colors ${
                    isSelected
                      ? 'bg-app-selected border-app-accent/50 text-app-selected-text'
                      : 'bg-app-input border-app-border text-app-muted hover:text-app-text'
                  }`}
                >
                  <span>
                    {acc.name}
                    {hasMixedProviders ? ` · ${acc.provider}` : ''}
                    {acc.is_default ? ' (Default)' : ''}
                  </span>
                  <span className="text-[11px] font-mono opacity-75">{owned.length}</span>
                  {ownedWarn > 0 && (
                    <span className="inline-flex items-center">
                      <span className="w-1.5 h-1.5 rounded-full bg-app-warn shrink-0" aria-hidden="true" />
                      <span className="sr-only">{ownedWarn} issues</span>
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          {selectedAccountObj && (
            <div className="p-3 rounded-md bg-app-input border border-app-border flex flex-col lg:flex-row lg:items-center justify-between gap-3">
              <div className="space-y-1 min-w-0">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="text-xs font-semibold text-app-text">
                    {selectedAccountObj.display_name || selectedAccountObj.name}
                  </span>
                  <span className="text-xs font-mono text-app-muted">&lt;{selectedAccountObj.email}&gt;</span>
                  <StatusPill
                    tone={selectedAccountObj.account_type === 'work' ? 'info' : 'muted'}
                    withIcon={false}
                    label={selectedAccountObj.account_type === 'work' ? 'WORK' : 'PERSONAL'}
                  />
                  {selectedAccountObj.has_token ? (
                    <StatusPill tone="ok" label="Token Saved" />
                  ) : selectedAccountObj.ssh_key_id ? (
                    <StatusPill tone="info" label="SSH Auth" />
                  ) : (
                    <StatusPill tone="warn" label="No Credentials" />
                  )}
                </div>
                <div className="text-xs text-app-muted">
                  Showing {scopedRepos.length} project(s)
                  {accountMismatchRepos.length > 0 && ` · ${accountMismatchRepos.length} missing or mismatched`}
                </div>
              </div>

              {accountMismatchRepos.length > 0 && (
                <button
                  type="button"
                  onClick={() => {
                    setBatchAlsoRebindPush(false);
                    setBatchModalOpen(true);
                  }}
                  className="btn-primary shrink-0"
                >
                  <Wrench className="w-3.5 h-3.5" />
                  Apply Account to {accountMismatchRepos.length} Repo(s)...
                </button>
              )}
            </div>
          )}
        </div>
      )}

      {/* Projects Launchpad & Issues Queue */}
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2.5 flex-wrap">
            <span className="text-xs font-semibold text-app-text">
              {selectedAccountObj ? `${selectedAccountObj.name} Projects` : 'Your Projects'} ({scopedRepos.length})
            </span>
            {totalUnpushedMismatches > 0 && (
              <button
                type="button"
                disabled={busyAction === 'batch-unpushed'}
                onClick={handleBatchFixAllUnpushed}
                className="btn-secondary py-1 text-xs text-app-warn border-app-warn/40"
              >
                {busyAction === 'batch-unpushed' && <Loader2 className="w-3 h-3 animate-spin" />}
                Fix {totalUnpushedMismatches} Unpushed Email(s)
              </button>
            )}
          </div>

          <div className="inline-flex p-0.5 rounded-md bg-app-input border border-app-border text-xs">
            <button
              type="button"
              onClick={() => setQueueFilter('warn')}
              className={`px-2.5 py-1 rounded transition-colors ${
                queueFilter === 'warn'
                  ? 'bg-app-surface text-app-text font-medium shadow-sm'
                  : 'text-app-muted hover:text-app-text'
              }`}
            >
              Issues ({warnRepos.length})
            </button>
            <button
              type="button"
              onClick={() => setQueueFilter('unpushed')}
              className={`px-2.5 py-1 rounded transition-colors ${
                queueFilter === 'unpushed'
                  ? 'bg-app-surface text-app-text font-medium shadow-sm'
                  : 'text-app-muted hover:text-app-text'
              }`}
            >
              Unpushed ({unpushedRepos.length})
            </button>
            <button
              type="button"
              onClick={() => setQueueFilter('all')}
              className={`px-2.5 py-1 rounded transition-colors ${
                queueFilter === 'all'
                  ? 'bg-app-surface text-app-text font-medium shadow-sm'
                  : 'text-app-muted hover:text-app-text'
              }`}
            >
              All ({scopedRepos.length})
            </button>
          </div>
        </div>

        <div className="divide-y divide-app-border max-h-[26rem] overflow-y-auto">
          {visibleRepos.length === 0 ? (
            <div className="p-6 text-center space-y-2.5">
              <FolderGit2 className="w-6 h-6 text-app-dim mx-auto" />
              <div className="text-xs font-medium text-app-text">
                {scopedRepos.length === 0
                  ? selectedAccountObj
                    ? `No local .git folders matched ${selectedAccountObj.name} yet.`
                    : 'No projects found in your scanned folders.'
                  : queueFilter === 'warn'
                  ? 'No issues detected in this view.'
                  : 'No repositories with unpushed commits.'}
              </div>
              <div className="flex items-center justify-center gap-2 flex-wrap">
                {scopedRepos.length === 0 && (
                  <>
                    <button type="button" onClick={onOpenCloneModal} className="btn-primary">
                      Clone or Init Repository
                    </button>
                    <button type="button" onClick={onOpenSettingsFolders} className="btn-secondary">
                      Manage Watched Folders
                    </button>
                  </>
                )}
                {scopedRepos.length > 0 && queueFilter !== 'all' && (
                  <button type="button" onClick={() => setQueueFilter('all')} className="btn-ghost text-app-accent-soft">
                    Show all {scopedRepos.length} projects
                  </button>
                )}
              </div>
            </div>
          ) : (
            visibleRepos.map((repo) => {
              const name = repo.path.split(/[\\/]/).filter(Boolean).pop() || repo.path;
              const inlineChoice =
                inlineAcctChoice[repo.path] || repo.expectedAccount || defaultAccount?.name || '';
              return (
                <div
                  key={repo.path}
                  className="px-4 py-3 flex flex-col lg:flex-row lg:items-center justify-between gap-3 hover:bg-app-hover/35 transition-colors"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="text-xs font-semibold text-app-text">{name}</span>
                      {repo.branch && (
                        <span className="pill-muted font-mono">
                          <GitBranch className="w-3 h-3" />
                          {repo.branch}
                        </span>
                      )}
                      {repo.protocol && (
                        <StatusPill
                          tone={repo.protocol === 'ssh' ? 'info' : 'muted'}
                          withIcon={false}
                          label={repo.protocol.toUpperCase()}
                        />
                      )}
                      {repo.hasIssue && (
                        <StatusPill tone="warn" label={repo.issueTag || 'Needs Fix'} />
                      )}
                      {(repo.unpushedCount || 0) > 0 && (
                        <StatusPill
                          tone={(repo.unpushedMismatchCount || 0) > 0 ? 'warn' : 'info'}
                          withIcon={false}
                          label={`${repo.unpushedCount} unpushed${
                            (repo.unpushedMismatchCount || 0) > 0
                              ? ` (${repo.unpushedMismatchCount} wrong email)`
                              : ''
                          }`}
                        />
                      )}
                      {(repo.dirtyCount || 0) > 0 && (
                        <StatusPill tone="muted" withIcon={false} label={`${repo.dirtyCount} edited`} />
                      )}
                      {repo.hasIndexLock && (
                        <StatusPill tone="warn" withIcon={false} label="index.lock" />
                      )}
                      {(repo.stagedSensitiveCount || 0) > 0 && (
                        <StatusPill
                          tone="warn"
                          withIcon={false}
                          label={`${repo.stagedSensitiveCount} secret staged`}
                        />
                      )}
                      {(repo.oversizedCount || 0) > 0 && (
                        <StatusPill
                          tone="warn"
                          withIcon={false}
                          label={`${repo.oversizedCount} >95MB`}
                        />
                      )}
                    </div>

                    <div className="text-xs text-app-muted truncate">
                      {repo.hasIssue
                        ? repo.issueReason
                        : `${repo.accountName || 'Configured'} · ${repo.userEmail || ''}`}
                    </div>

                    <div className="flex items-center gap-2 text-[11px] font-mono text-app-dim">
                      <span className="truncate">{repo.path}</span>
                      <button
                        type="button"
                        aria-label={`Copy path for ${name}`}
                        title="Copy folder path"
                        onClick={() => handleCopyPath(repo.path)}
                        className="text-app-dim hover:text-app-text p-0.5 rounded shrink-0"
                      >
                        {copiedPath === repo.path ? (
                          <Check className="w-3 h-3 text-app-ok" />
                        ) : (
                          <Copy className="w-3 h-3" />
                        )}
                      </button>
                    </div>
                  </div>

                  <div className="flex items-center gap-1.5 flex-wrap shrink-0">
                    {repo.hasIssue && repo.status === 'no-identity' && accounts.length > 0 ? (
                      <div className="flex items-center gap-1.5">
                        <select
                          aria-label={`Choose account for ${name}`}
                          value={inlineChoice}
                          onChange={(e) =>
                            setInlineAcctChoice((prev) => ({ ...prev, [repo.path]: e.target.value }))
                          }
                          className="select py-1 text-xs w-36"
                        >
                          {accounts.map((a) => (
                            <option key={a.id} value={a.name}>
                              {a.name}
                            </option>
                          ))}
                        </select>
                        <button
                          type="button"
                          onClick={() => handleQuickFixRepo(repo, 'bind-account-https', inlineChoice)}
                          disabled={!inlineChoice || busyAction?.startsWith(repo.path)}
                          className="btn-primary py-1"
                        >
                          {busyAction === `${repo.path}:bind-account-https` && (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          )}
                          Apply
                        </button>
                      </div>
                    ) : (
                      repo.hasIssue &&
                      repo.fixId && (
                        <button
                          type="button"
                          onClick={() => handleQuickFixRepo(repo, repo.fixId)}
                          disabled={busyAction?.startsWith(repo.path)}
                          className="btn-primary py-1"
                        >
                          {busyAction === `${repo.path}:${repo.fixId}` && (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          )}
                          {repo.fixId === 'move-repo-up'
                            ? 'Move .git to Parent'
                            : repo.fixLabel || 'Fix'}
                        </button>
                      )
                    )}

                    {repo.hasIssue && repo.secondaryFixId && (
                      <button
                        type="button"
                        onClick={() => handleQuickFixRepo(repo, repo.secondaryFixId, repo.accountName)}
                        disabled={busyAction?.startsWith(repo.path)}
                        className="btn-secondary py-1"
                      >
                        {repo.secondaryFixLabel || 'Keep'}
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => openInEditor(repo.path).catch((err) => toast(String(err), 'error'))}
                      className="btn-secondary py-1 px-2"
                      title={`Open ${name} in VS Code / IDE`}
                    >
                      <Code2 className="w-3.5 h-3.5" />
                      <span className="hidden xl:inline">VS Code</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => openInTerminal(repo.path).catch((err) => toast(String(err), 'error'))}
                      className="btn-secondary py-1 px-2"
                      title={`Open Terminal in ${name}`}
                    >
                      <Terminal className="w-3.5 h-3.5" />
                      <span className="hidden xl:inline">Terminal</span>
                    </button>
                    <button
                      type="button"
                      aria-label={`Open ${name} in File Explorer`}
                      onClick={() => openInFileExplorer(repo.path).catch((err) => toast(String(err), 'error'))}
                      className="btn-ghost px-2 py-1"
                      title={`Open ${name} in File Explorer`}
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => onInspectRepo(repo.path)}
                      className="btn-ghost py-1"
                      title="Open Project Details"
                    >
                      Details <ArrowRight className="w-3 h-3" />
                    </button>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </div>

      {/* Safe Batch Account Modal (Author Only vs Author + Push Login) */}
      <Modal
        open={batchModalOpen}
        onClose={() => setBatchModalOpen(false)}
        title={`Apply ${selectedAccountObj?.name || ''} to ${accountMismatchRepos.length} Repo(s)`}
        width="max-w-md"
      >
        <div className="space-y-4 text-xs">
          <p className="text-app-muted leading-relaxed">
            Sets local <code className="font-mono text-app-text">user.name</code> and{' '}
            <code className="font-mono text-app-text">user.email</code> (&lt;{selectedAccountObj?.email}&gt;) across{' '}
            {accountMismatchRepos.length} mismatched project(s).
          </p>

          <label className="flex items-start gap-2.5 p-3 rounded-md bg-app-input border border-app-border cursor-pointer">
            <input
              type="checkbox"
              checked={batchAlsoRebindPush}
              onChange={(e) => setBatchAlsoRebindPush(e.target.checked)}
              className="mt-0.5 accent-app-accent"
            />
            <div>
              <div className="font-medium text-app-text">Also clear stale cached HTTPS OS login</div>
              <div className="text-app-dim mt-0.5">
                SSH repositories stay on SSH; HTTPS repositories bind to isolated credential namespaces.
              </div>
            </div>
          </label>

          <div className="flex justify-end gap-2 pt-2 border-t border-app-border">
            <button type="button" onClick={() => setBatchModalOpen(false)} className="btn-secondary">
              Cancel
            </button>
            <button
              type="button"
              disabled={busyAction === 'batch-account'}
              onClick={() => void handleApplyBatchAccount()}
              className="btn-primary"
            >
              {busyAction === 'batch-account' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Apply to {accountMismatchRepos.length} Repo(s)
            </button>
          </div>
        </div>
      </Modal>

      <ConfigPreviewModal
        preview={previewReq?.preview || null}
        busy={busyAction === 'isolate-global'}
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
