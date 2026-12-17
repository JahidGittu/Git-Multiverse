import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  Check,
  Code2,
  Copy,
  FolderGit2,
  FolderOpen,
  GitBranch,
  Laptop,
  Loader2,
  Plus,
  RefreshCw,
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
  onRefreshAll: () => Promise<void>;
}

export function repoBelongsToAccount(repo: RepoScanResult, acctName: string): boolean {
  if (!acctName || acctName === 'all') return true;
  if (acctName === '__external__') return Boolean(repo.isExternalOrigin);
  if (repo.isExternalOrigin) return false;
  const owner = (repo.ownerAccount || repo.expectedAccount || repo.accountName || '').trim().toLowerCase();
  return owner === acctName.trim().toLowerCase();
}

export default function OverviewView({
  accounts = [],
  stats,
  rules = [],
  repos = [],
  vaultSnapshots = [],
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
  onRefreshAll,
}: OverviewViewProps) {
  const { toast } = useToast();
  const [queueFilter, setQueueFilter] = useState<'active' | 'warn' | 'all'>('active');
  const listScrollRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (listScrollRef.current) {
      listScrollRef.current.scrollTop = 0;
    }
  }, [accountFilter, queueFilter]);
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
      accountFilter === 'all' || accountFilter === '__external__'
        ? undefined
        : accounts.find((a) => a.name.toLowerCase() === accountFilter.toLowerCase()),
    [accounts, accountFilter]
  );

  const externalRepos = useMemo(() => repos.filter((r) => Boolean(r.isExternalOrigin)), [repos]);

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
  const activeRepos = useMemo(
    () => scopedRepos.filter((r) => r.hasIssue || (r.dirtyCount || 0) > 0 || (r.unpushedCount || 0) > 0),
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
    () => accounts.filter((a) => !a.has_token && !a.ssh_key_id && !a.ssh_ready && a.auth_summary !== 'gh CLI Ready'),
    [accounts]
  );

  const remoteDeviceSnapshots = useMemo(
    () => (vaultSnapshots || []).filter((s) => s.fromOtherDevice),
    [vaultSnapshots]
  );

  const accountMismatchRepos = useMemo(() => {
    if (!selectedAccountObj) return [];
    return scopedRepos.filter(
      (r) => r.status === 'remote-mismatch' || r.status === 'no-identity' || r.status === 'unknown-identity'
    );
  }, [scopedRepos, selectedAccountObj]);

  useEffect(() => {
    if (activeRepos.length === 0 && queueFilter === 'active') {
      setQueueFilter('all');
    } else if (warnRepos.length === 0 && queueFilter === 'warn') {
      setQueueFilter(activeRepos.length > 0 ? 'active' : 'all');
    }
  }, [activeRepos.length, warnRepos.length, queueFilter]);

  const visibleRepos = useMemo(() => {
    if (queueFilter === 'active') return activeRepos;
    if (queueFilter === 'warn') return warnRepos;
    return scopedRepos;
  }, [queueFilter, activeRepos, warnRepos, scopedRepos]);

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
    <div className="h-full min-h-[540px] px-6 py-5 max-w-6xl mx-auto flex flex-col gap-4">
      {/* Compact Header */}
      <div className="shrink-0 flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-4 border-b border-app-border">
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
            {totalUnpushedCommits > 0 && unpushedMismatchRepos.length === 0 && (
              <span className="text-xs text-app-muted">
                · {totalUnpushedCommits} unpushed across {unpushedRepos.length} repo(s)
              </span>
            )}
          </div>
          <p className="text-xs text-app-muted">
            Review modified files, ship commits under the locked account identity, and fix 403 / email issues.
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
          className={`shrink-0 surface p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 ${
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

      {/* Compact Account Filter Strip (zero KPI bloat or duplicated cards) */}
      {accounts.length > 0 && (
        <div className="shrink-0 surface p-3.5 space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-semibold text-app-text flex items-center gap-2">
              <UserCheck className="w-3.5 h-3.5 text-app-accent-soft" />
              Account Filter ({accounts.length})
              {selectedAccountObj && accountMismatchRepos.length > 0 && (
                <button
                  type="button"
                  onClick={() => {
                    setBatchAlsoRebindPush(false);
                    setBatchModalOpen(true);
                  }}
                  className="btn-secondary py-0.5 px-2 text-[11px] ml-1"
                >
                  <Wrench className="w-3 h-3" />
                  Apply {selectedAccountObj.name} to {accountMismatchRepos.length} Repo(s)
                </button>
              )}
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

            {externalRepos.length > 0 && (
              <button
                type="button"
                onClick={() => onAccountFilterChange('__external__')}
                title="Third-party repositories cloned with plain git clone (inherited global config without explicit ownership)"
                className={`px-2.5 py-1 rounded text-xs font-medium border flex items-center gap-1.5 transition-colors ${
                  accountFilter === '__external__'
                    ? 'bg-app-selected border-app-accent/50 text-app-selected-text'
                    : 'bg-app-input border-app-border text-app-muted hover:text-app-text'
                }`}
              >
                <span>External / Cloned</span>
                <span className="text-[11px] font-mono opacity-75">{externalRepos.length}</span>
              </button>
            )}
          </div>
        </div>
      )}

      {/* Auto-Synced Work Waiting From Other Devices */}
      {remoteDeviceSnapshots.length > 0 && onOpenDeviceShelf && (
        <div className="shrink-0 surface p-3.5 border-l-2 border-l-app-accent flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="min-w-0 space-y-0.5">
            <div className="text-xs font-semibold text-app-text flex items-center gap-2 flex-wrap">
              <Laptop className="w-3.5 h-3.5 text-app-accent-soft shrink-0" />
              <span>
                Ready From {remoteDeviceSnapshots[0].manifest.deviceName}: {remoteDeviceSnapshots[0].manifest.repoName}
              </span>
              <span className="font-mono text-[11px] text-app-muted">
                ({remoteDeviceSnapshots[0].manifest.branch})
              </span>
            </div>
            <p className="text-[11px] text-app-muted truncate">
              {remoteDeviceSnapshots[0].localMatchPath
                ? `Matched local checkout: ${remoteDeviceSnapshots[0].localMatchPath} · `
                : 'Encrypted in private gitmultiverse-sync-vault · '}
              {remoteDeviceSnapshots.length} project snapshot(s) ready to resume
            </p>
          </div>
          <button type="button" onClick={onOpenDeviceShelf} className="btn-primary py-1.5 shrink-0">
            Resume Here
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
        </div>
      )}

      {/* Projects Cockpit Queue (Sticky Header + Internal Scrollable List) */}
      <div className="surface flex-1 min-h-[240px] flex flex-col overflow-hidden">
        <div className="shrink-0 px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2.5 flex-wrap">
            <span className="text-xs font-semibold text-app-text">
              {accountFilter === '__external__'
                ? 'External / 3rd-Party Clones'
                : selectedAccountObj
                  ? `${selectedAccountObj.name} Projects`
                  : 'Your Projects'}{' '}
              ({scopedRepos.length})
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
              onClick={() => setQueueFilter('active')}
              className={`px-2.5 py-1 rounded transition-colors ${
                queueFilter === 'active'
                  ? 'bg-app-surface text-app-text font-medium shadow-sm'
                  : 'text-app-muted hover:text-app-text'
              }`}
            >
              Active Work ({activeRepos.length})
            </button>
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

        <div
          ref={listScrollRef}
          data-testid="overview-project-list"
          className="flex-1 min-h-0 overflow-y-auto divide-y divide-app-border"
        >
          {visibleRepos.length === 0 ? (
            <div className="p-6 text-center space-y-2.5">
              <FolderGit2 className="w-6 h-6 text-app-dim mx-auto" />
              <div className="text-xs font-medium text-app-text">
                {scopedRepos.length === 0
                  ? selectedAccountObj
                    ? `No local .git folders matched ${selectedAccountObj.name} yet.`
                    : 'No projects found in your watched folders.'
                  : queueFilter === 'warn'
                  ? 'No issues detected in this view.'
                  : 'No dirty edits or unpushed commits right now.'}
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
                      {repo.isExternalOrigin && (
                        <StatusPill
                          tone="muted"
                          withIcon={false}
                          label={`External${repo.remoteOwner ? ` · @${repo.remoteOwner}` : ''}`}
                        />
                      )}
                      {repo.protocol && (
                        <StatusPill
                          tone={repo.protocol === 'ssh' ? 'info' : 'muted'}
                          withIcon={false}
                          label={repo.protocol.toUpperCase()}
                        />
                      )}
                      {(repo.envDriftCount || 0) > 0 && (
                        <StatusPill
                          tone="warn"
                          withIcon={false}
                          label={`.env Outdated (${repo.envDriftCount})`}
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

                    {repo.isExternalOrigin ? (
                      <div className="space-y-0.5 text-xs">
                        {repo.hasIssue && (
                          <div className="text-app-warn">{repo.issueReason}</div>
                        )}
                        {(repo.repoAuthorName || repo.repoAuthorEmail) && (
                          <div className="text-app-muted flex items-center gap-1.5 flex-wrap">
                            <span className="text-app-dim">Repo Author:</span>
                            <span className="text-app-text font-medium">
                              {repo.repoAuthorName || repo.remoteOwner || 'Unknown'}
                            </span>
                            {repo.repoAuthorEmail && (
                              <span className="font-mono text-[11px] text-app-muted">
                                &lt;{repo.repoAuthorEmail}&gt;
                              </span>
                            )}
                          </div>
                        )}
                        <div className="text-app-muted flex items-center gap-1.5 flex-wrap">
                          <span className="text-app-dim">Local Author:</span>
                          <span className="text-app-text">
                            {repo.userName || repo.inheritedAccount || repo.accountName || 'Unset'}
                          </span>
                          {repo.userEmail && (
                            <span className="font-mono text-[11px] text-app-muted">
                              &lt;{repo.userEmail}&gt;
                            </span>
                          )}
                          <span className="text-[11px] text-app-dim">
                            (
                            {repo.identitySource === 'global' || !repo.identitySource
                              ? `inherited${repo.inheritedAccount ? `: ${repo.inheritedAccount}` : ' global'}`
                              : repo.identitySource === 'none'
                                ? 'unassigned'
                                : repo.identitySource}
                            )
                          </span>
                        </div>
                      </div>
                    ) : (
                      <div className="text-xs text-app-muted truncate">
                        {repo.hasIssue
                          ? repo.issueReason
                          : `${
                              repo.userName &&
                              repo.accountName &&
                              repo.userName.toLowerCase() !== repo.accountName.toLowerCase()
                                ? `${repo.accountName} (${repo.userName})`
                                : repo.accountName || repo.userName || 'Configured'
                            } · ${repo.userEmail || ''}`}
                      </div>
                    )}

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
                    {((repo.hasIssue && repo.status === 'no-identity') || (!repo.hasIssue && repo.isExternalOrigin)) && accounts.length > 0 ? (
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
                          className={repo.isExternalOrigin ? 'btn-secondary py-1' : 'btn-primary py-1'}
                        >
                          {busyAction === `${repo.path}:bind-account-https` && (
                            <Loader2 className="w-3 h-3 animate-spin" />
                          )}
                          {repo.isExternalOrigin ? 'Bind Account' : 'Apply'}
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
                      title="Open Repository Cockpit"
                    >
                      {repo.hasIssue
                        ? 'Fix Issue'
                        : (repo.dirtyCount || 0) > 0 || (repo.unpushedCount || 0) > 0
                        ? 'Review & Ship'
                        : 'Open'}{' '}
                      <ArrowRight className="w-3 h-3" />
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
