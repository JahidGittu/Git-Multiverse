import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  FolderGit2,
  FolderOpen,
  FolderPlus,
  HelpCircle,
  Lock,
  Plus,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Trash2,
  UserCheck,
  Wrench,
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  analyzeError,
  applyRescueFix,
  getScanRoots,
  installHook,
  openInFileExplorer,
  removeHook,
  selectDirectory,
  setScanRoots,
} from '../api';
import type {
  Account,
  DashboardStats,
  DirectoryRule,
  RepoConfigInspection,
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
  showInstaller: boolean;
  onNavigate: (page: NavPage) => void;
  onInspectRepo: (repoPath: string) => Promise<void>;
  onScanRepos: () => Promise<void>;
  onImportAccounts: () => Promise<void>;
  onSwitchGlobal: (accountName: string) => Promise<void>;
  onRunQuickSetup: () => Promise<void>;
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
  importingFromPC,
  showInstaller,
  onNavigate,
  onInspectRepo,
  onScanRepos,
  onImportAccounts,
  onSwitchGlobal,
  onRunQuickSetup,
  onRefreshAll,
}: OverviewViewProps) {
  const { toast } = useToast();
  const [queueFilter, setQueueFilter] = useState<'warn' | 'all'>('warn');
  const [guideOpen, setGuideOpen] = useState<boolean>(false);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [rescueOpen, setRescueOpen] = useState(false);
  const [rescueRepo, setRescueRepo] = useState(activeRepoPath || repos[0]?.path || '');
  const [rescueErrorText, setRescueErrorText] = useState('');
  const [diagnosis, setDiagnosis] = useState<RepoConfigInspection | null>(null);
  const [rootsModalOpen, setRootsModalOpen] = useState(false);
  const [scanRootsList, setScanRootsList] = useState<string[]>([]);
  const [newScanRoot, setNewScanRoot] = useState('');

  useEffect(() => {
    getScanRoots()
      .then((list) => setScanRootsList(Array.isArray(list) ? list : []))
      .catch(() => {});
  }, []);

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
  const allWarnCount = useMemo(() => repos.filter((r) => r.hasIssue).length, [repos]);
  const total403RiskCount = useMemo(
    () => repos.filter((r) => r.status === 'https-403-risk').length,
    [repos]
  );

  const accountMismatchRepos = useMemo(() => {
    if (!selectedAccountObj) return [];
    return scopedRepos.filter(
      (r) => r.status === 'remote-mismatch' || r.status === 'no-identity' || r.status === 'unknown-identity'
    );
  }, [scopedRepos, selectedAccountObj]);

  useEffect(() => {
    if (selectedAccountObj) {
      setQueueFilter(warnRepos.length > 0 ? 'warn' : 'all');
    } else if (accountFilter === 'all') {
      setQueueFilter('warn');
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accountFilter]);

  const effectiveQueueFilter = queueFilter;
  const visibleRepos = effectiveQueueFilter === 'warn' ? warnRepos : scopedRepos;

  const credIsolated = Boolean(stats?.credentialHelperActive);
  const globalHookOn = Boolean(stats?.globalHookInstalled);
  const defaultAccount = accounts.find((a) => a.is_default) || accounts[0];

  const handleGlobalIsolate = async () => {
    if (accounts.length === 0) {
      toast('Import or add an account first before enabling Separate Push Logins.', 'warning');
      onNavigate('accounts');
      return;
    }
    setBusyAction('isolate-global');
    try {
      const target = activeRepoPath || repos[0]?.path || '';
      const res = await applyRescueFix(target, 'enable-gitm-credential', { clearCached: 'true' });
      await Promise.all([onRefreshAll(), onScanRepos()]);
      toast(res.summary || 'Enabled isolated push authentication (!gitm credential)', 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction(null);
    }
  };

  const handleToggleGlobalHook = async () => {
    setBusyAction('toggle-hook');
    try {
      const turningOff = globalHookOn;
      if (turningOff) {
        await removeHook('global', '');
      } else {
        await installHook('global', '');
      }
      await onRefreshAll();
      toast(
        turningOff ? 'Disabled global pre-commit identity guard' : 'Enabled global pre-commit identity guard',
        turningOff ? 'info' : 'success'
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

  const handleFixAllForAccount = async () => {
    if (!selectedAccountObj || accountMismatchRepos.length === 0) return;
    setBusyAction('batch-account');
    let fixed = 0;
    let firstErr = '';
    try {
      for (const r of accountMismatchRepos) {
        try {
          await applyRescueFix(r.path, 'bind-account-https', {
            account: selectedAccountObj.name,
            clearCached: 'true',
          });
          fixed++;
        } catch (err) {
          if (!firstErr) firstErr = String(err);
        }
      }
      await Promise.all([onRefreshAll(), onScanRepos()]);
      if (fixed > 0 && !firstErr) {
        toast(`Bound ${fixed} repository(s) to ${selectedAccountObj.name} <${selectedAccountObj.email}>`, 'success');
      } else if (fixed > 0) {
        toast(`Updated ${fixed}/${accountMismatchRepos.length} repo(s); remaining failed: ${firstErr}`, 'warning');
      } else if (firstErr) {
        toast(firstErr, 'error');
      }
    } finally {
      setBusyAction(null);
    }
  };

  const handleDiagnoseSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusyAction('diagnose');
    try {
      const target = rescueRepo || activeRepoPath || repos[0]?.path || '';
      const insp = await analyzeError(target, rescueErrorText.trim());
      setDiagnosis(insp);
      if ((insp.issues || []).length === 0) {
        toast('No transport or config conflicts detected for this path.', 'info');
      }
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction(null);
    }
  };

  const handleApplyDiagnosisFix = async (fixId: string, params: Record<string, string> = {}) => {
    setBusyAction(`diag-${fixId}`);
    try {
      const target = diagnosis?.repoPath || rescueRepo || activeRepoPath || '';
      const res = await applyRescueFix(target, fixId, params);
      if (res.updatedInspection) {
        setDiagnosis(res.updatedInspection);
      }
      await Promise.all([onRefreshAll(), onScanRepos()]);
      toast(res.summary || `Applied ${fixId}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction(null);
    }
  };

  return (
    <div className="px-6 py-5 max-w-6xl mx-auto space-y-5">
      {/* Top Hero Header */}
      <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4 pb-4 border-b border-app-border">
        <div className="space-y-1">
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-xl font-semibold text-app-text tracking-tight">
              GitMultiverse Control Center
            </h1>
            {allWarnCount > 0 ? (
              <span className="pill-warn">
                <AlertTriangle className="w-3 h-3" />
                {allWarnCount === 1 ? '1 Project Needs Attention' : `${allWarnCount} Projects Need Attention`}
              </span>
            ) : accounts.length === 0 ? (
              <span className="pill-muted">
                Setup Needed — Add or Import Accounts
              </span>
            ) : repos.length === 0 ? (
              <span className="pill-muted">
                No Local Projects Found Yet
              </span>
            ) : (
              <span className="pill-ok">
                <CheckCircle2 className="w-3 h-3" />
                All {repos.length} Projects Healthy
              </span>
            )}
          </div>
          <p className="text-xs text-app-muted max-w-2xl leading-relaxed">
            Pick an account below to see only its own project folders, separate shared push logins, and keep commit emails accurate.
          </p>
        </div>

        <div className="flex items-center gap-2 flex-wrap shrink-0">
          <button
            onClick={() => setGuideOpen(true)}
            className="btn-ghost"
            title="How GitMultiverse works (3 simple steps)"
          >
            <HelpCircle className="w-3.5 h-3.5" />
            Guide
          </button>
          <button
            onClick={() => {
              setRescueRepo(activeRepoPath || repos[0]?.path || '');
              setDiagnosis(null);
              setRescueOpen(true);
            }}
            className="btn-primary"
          >
            <Wrench className="w-3.5 h-3.5" />
            Fix a Git Error
          </button>
          <button
            onClick={onImportAccounts}
            disabled={importingFromPC}
            className="btn-secondary"
          >
            <Sparkles className="w-3.5 h-3.5 text-app-accent-soft" />
            {importingFromPC ? 'Scanning PC...' : 'Import PC'}
          </button>
          <button
            onClick={() => setRootsModalOpen(true)}
            className="btn-secondary"
            title="Configure drives or parent folders scanned for Git projects"
          >
            <FolderPlus className="w-3.5 h-3.5" />
            Scan Folders{scanRootsList.length > 0 ? ` (${scanRootsList.length})` : ''}
          </button>
          <button
            onClick={onScanRepos}
            disabled={scanning}
            aria-label="Rescan local Git repositories"
            className="btn-secondary px-2.5"
            title="Rescan local Git repositories"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Band 1: Unified Compact Safeguards Bar (replaces multi-card clutter) */}
      <div className="surface grid grid-cols-1 md:grid-cols-2 divide-y md:divide-y-0 md:divide-x divide-app-border">
        <div className="px-4 py-3 flex items-center justify-between gap-3">
          <div className="min-w-0 space-y-0.5">
            <div className="flex items-center gap-2">
              <Lock className={`w-3.5 h-3.5 shrink-0 ${credIsolated ? 'text-emerald-500' : 'text-amber-500'}`} />
              <span className="text-xs font-semibold text-app-text">Separate Push Logins</span>
              <span className={credIsolated ? 'pill-ok' : 'pill-warn'}>
                {credIsolated ? 'On' : total403RiskCount > 0 ? `${total403RiskCount} Shared` : 'Off'}
              </span>
            </div>
            <p className="text-[11px] text-app-muted truncate">
              {credIsolated
                ? 'Each project uses its own saved token or SSH key.'
                : 'Prevents wrong-account HTTP 403 push blocks in Windows.'}
            </p>
          </div>
          {!credIsolated ? (
            <button
              onClick={handleGlobalIsolate}
              disabled={busyAction === 'isolate-global' || accounts.length === 0}
              className="btn-primary py-1 shrink-0"
            >
              {busyAction === 'isolate-global' ? 'Updating...' : 'Turn On'}
            </button>
          ) : (
            <button onClick={() => onNavigate('accounts')} className="btn-ghost shrink-0">
              Tokens →
            </button>
          )}
        </div>

        <div className="px-4 py-3 flex items-center justify-between gap-3">
          <div className="min-w-0 space-y-0.5">
            <div className="flex items-center gap-2">
              <ShieldCheck className={`w-3.5 h-3.5 shrink-0 ${globalHookOn ? 'text-emerald-500' : 'text-app-dim'}`} />
              <span className="text-xs font-semibold text-app-text">Wrong-Email Commit Blocker</span>
              <span className={globalHookOn ? 'pill-ok' : 'pill-muted'}>
                {globalHookOn ? 'On' : 'Off'}
              </span>
            </div>
            <p className="text-[11px] text-app-muted truncate">
              {globalHookOn
                ? 'Checks author email before every git commit.'
                : 'Blocks accidental commits with the wrong or placeholder email.'}
            </p>
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            <button
              onClick={handleToggleGlobalHook}
              disabled={busyAction === 'toggle-hook'}
              className={globalHookOn ? 'btn-secondary py-1' : 'btn-primary py-1'}
            >
              {globalHookOn ? 'Turn Off' : 'Turn On'}
            </button>
          </div>
        </div>
      </div>

      {/* Band 2: Clean Account Scope Strip */}
      <div className="surface p-3.5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold text-app-text flex items-center gap-2">
            <UserCheck className="w-3.5 h-3.5 text-app-accent-soft" />
            Filter by Account ({accounts.length})
          </span>
          <div className="flex items-center gap-3">
            {showInstaller && (
              <button onClick={onRunQuickSetup} className="text-[11px] text-app-accent-soft hover:underline">
                Install gitm CLI →
              </button>
            )}
            <button onClick={() => onNavigate('accounts')} className="text-[11px] text-app-muted hover:text-app-text">
              Manage Accounts →
            </button>
          </div>
        </div>

        {accounts.length === 0 ? (
          <div className="p-3 rounded-md bg-app-input border border-dashed border-app-border-strong flex items-center justify-between gap-3">
            <span className="text-xs text-app-muted">
              No accounts saved yet. Let GitMultiverse import your existing Git, GitHub CLI (<code className="font-mono">gh</code>), and SSH accounts.
            </span>
            <button onClick={onImportAccounts} disabled={importingFromPC} className="btn-primary shrink-0">
              {importingFromPC ? 'Scanning PC...' : 'Auto-Import from PC'}
            </button>
          </div>
        ) : (
          <div className="flex flex-wrap gap-1.5">
            <button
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
              const isGlobal =
                stats?.activeAccount?.toLowerCase() === acc.name.toLowerCase() ||
                stats?.activeEmail?.toLowerCase() === acc.email.toLowerCase();
              return (
                <button
                  key={acc.id}
                  onClick={() => {
                    onAccountFilterChange(acc.name);
                    setQueueFilter('all');
                  }}
                  title={`${acc.display_name || acc.name} <${acc.email}>${isGlobal ? ' (Active Global)' : ''}`}
                  className={`px-2.5 py-1 rounded text-xs font-medium border flex items-center gap-1.5 transition-colors ${
                    isSelected
                      ? 'bg-app-selected border-app-accent/50 text-app-selected-text'
                      : 'bg-app-input border-app-border text-app-muted hover:text-app-text'
                  }`}
                >
                  <span>
                    {acc.name}
                    {acc.is_default ? ' ★' : ''}
                  </span>
                  <span className="text-[11px] font-mono opacity-75">{owned.length}</span>
                  {ownedWarn > 0 && (
                    <span className="w-1.5 h-1.5 rounded-full bg-amber-400 shrink-0" />
                  )}
                </button>
              );
            })}
          </div>
        )}

        {/* Selected Account Quick Context & Batch Fix Strip */}
        {selectedAccountObj && (
          <div className="p-3.5 rounded-md bg-app-input border border-app-border-strong flex flex-col lg:flex-row lg:items-center justify-between gap-3">
            <div className="space-y-1 min-w-0">
              <div className="flex items-center gap-2 flex-wrap">
                <span className="text-xs font-semibold text-app-text">
                  {selectedAccountObj.display_name || selectedAccountObj.name}
                </span>
                <span className="text-xs font-mono text-app-muted">&lt;{selectedAccountObj.email}&gt;</span>
                <span className={selectedAccountObj.has_token ? 'pill-ok' : 'pill-warn'}>
                  {selectedAccountObj.has_token ? 'Token Saved' : 'No Token'}
                </span>
                {selectedAccountObj.ssh_key_id && <span className="pill-accent">SSH Linked</span>}
              </div>
              <div className="text-[11px] text-app-muted">
                Showing {scopedRepos.length} project(s) belonging to <strong>{selectedAccountObj.name}</strong>
                {accountMismatchRepos.length > 0
                  ? ` · ${accountMismatchRepos.length} currently using a different or missing email`
                  : scopedRepos.length > 0
                  ? ' · all project emails match'
                  : ''}
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2 shrink-0">
              {accountMismatchRepos.length > 0 && (
                <button
                  onClick={handleFixAllForAccount}
                  disabled={busyAction === 'batch-account'}
                  className="btn-primary py-1 text-[11px]"
                >
                  <Wrench className="w-3 h-3" />
                  {busyAction === 'batch-account'
                    ? 'Applying...'
                    : `Switch All ${accountMismatchRepos.length} Repo(s) to ${selectedAccountObj.name}`}
                </button>
              )}
              <button
                onClick={() => onSwitchGlobal(selectedAccountObj.name)}
                className="btn-secondary py-1 text-[11px]"
                title="Sets global git user.name, user.email, and active fallback account across repositories without local/folder rules"
              >
                Set Active Global Account
              </button>
              <button onClick={() => onNavigate('accounts')} className="btn-ghost py-1 text-[11px]">
                Edit / Add Token
              </button>
            </div>
          </div>
        )}
      </div>

      {/* Band 3: Scoped Repositories Queue */}
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2.5 flex-wrap">
            <ShieldAlert className={`w-4 h-4 ${warnRepos.length > 0 ? 'text-amber-500' : 'text-emerald-500'}`} />
            <span className="text-xs font-semibold text-app-text">
              {selectedAccountObj
                ? `${selectedAccountObj.name} Projects (${scopedRepos.length})`
                : warnRepos.length > 0
                ? `Projects Needing Fixes (${warnRepos.length} of ${scopedRepos.length})`
                : `All ${scopedRepos.length} Projects Look Good`}
            </span>
            {selectedAccountObj && (
              <button
                onClick={() => {
                  onAccountFilterChange('all');
                  setQueueFilter('warn');
                }}
                className="text-[11px] text-app-accent-soft hover:underline"
              >
                Show All Accounts ({repos.length}) →
              </button>
            )}
          </div>

          <div className="inline-flex p-0.5 rounded-md bg-app-input border border-app-border text-[11px]">
            <button
              onClick={() => setQueueFilter('warn')}
              className={`px-2.5 py-1 rounded transition-colors ${
                effectiveQueueFilter === 'warn'
                  ? 'bg-app-surface text-app-text font-medium shadow-sm'
                  : 'text-app-muted hover:text-app-text'
              }`}
            >
              Issues ({warnRepos.length})
            </button>
            <button
              onClick={() => setQueueFilter('all')}
              className={`px-2.5 py-1 rounded transition-colors ${
                effectiveQueueFilter === 'all'
                  ? 'bg-app-surface text-app-text font-medium shadow-sm'
                  : 'text-app-muted hover:text-app-text'
              }`}
            >
              {selectedAccountObj ? `All ${selectedAccountObj.name} (${scopedRepos.length})` : `All Projects (${scopedRepos.length})`}
            </button>
          </div>
        </div>

        <div className="divide-y divide-app-border max-h-80 overflow-y-auto">
          {visibleRepos.length === 0 ? (
            <div className="p-6 text-center space-y-2.5">
              <CheckCircle2 className="w-6 h-6 text-emerald-500 mx-auto" />
              <div className="text-xs font-medium text-app-text">
                {scopedRepos.length === 0
                  ? selectedAccountObj
                    ? `No local .git folders matched ${selectedAccountObj.name} yet.`
                    : 'No projects found yet. Click Rescan or open any folder.'
                  : 'All projects in this list look good!'}
              </div>
              <div className="flex items-center justify-center gap-2">
                {scopedRepos.length === 0 && (
                  <button onClick={() => onNavigate('repos')} className="btn-primary py-1 text-[11px]">
                    Clone or Init Repository
                  </button>
                )}
                {scopedRepos.length > 0 && warnRepos.length === 0 && effectiveQueueFilter === 'warn' && (
                  <button onClick={() => setQueueFilter('all')} className="btn-ghost text-app-accent-soft">
                    View all {scopedRepos.length} repositories
                  </button>
                )}
              </div>
            </div>
          ) : (
            visibleRepos.map((repo) => {
              const name = repo.path.split(/[\\/]/).filter(Boolean).pop() || repo.path;
              const isFixing = busyAction === repo.path;
              return (
                <div
                  key={repo.path}
                  className="px-4 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3 hover:bg-app-hover/40 transition-colors"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span
                        className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                          repo.hasIssue ? 'bg-app-warn' : 'bg-app-ok'
                        }`}
                      />
                      <span className="text-xs font-semibold text-app-text">{name}</span>
                      {repo.hasIssue && (
                        <span className="pill-warn">{repo.issueTag || 'Warning'}</span>
                      )}
                    </div>
                    <div className="text-[11px] text-app-muted truncate">
                      {repo.hasIssue
                        ? repo.issueReason
                        : `${repo.accountName || 'Configured'} · ${repo.userEmail || ''}`}
                    </div>
                    <div className="text-[10px] font-mono text-app-dim truncate">{repo.path}</div>
                  </div>

                  <div className="flex items-center gap-1.5 flex-wrap shrink-0">
                    {repo.hasIssue && repo.fixId && (
                      <button
                        onClick={() => handleQuickFixRepo(repo, repo.fixId)}
                        disabled={busyAction?.startsWith(repo.path)}
                        className="btn-primary py-1 text-[11px]"
                      >
                        {busyAction === `${repo.path}:${repo.fixId}` ? 'Fixing...' : repo.fixLabel || 'Fix'}
                      </button>
                    )}
                    {repo.hasIssue && repo.secondaryFixId && (
                      <button
                        onClick={() => handleQuickFixRepo(repo, repo.secondaryFixId, repo.accountName)}
                        disabled={busyAction?.startsWith(repo.path)}
                        className="btn-secondary py-1 text-[11px]"
                        title="Keep your current configuration and dismiss this warning"
                      >
                        {busyAction === `${repo.path}:${repo.secondaryFixId}` ? 'Saving...' : repo.secondaryFixLabel || 'Keep'}
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() =>
                        openInFileExplorer(repo.path).catch((err) => toast(String(err), 'error'))
                      }
                      className="btn-ghost px-2 py-1"
                      title={`Open ${name} in File Explorer`}
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                    </button>
                    <button
                      onClick={() => onInspectRepo(repo.path)}
                      className="btn-ghost py-1 text-[11px]"
                      title="Open Project Details"
                    >
                      Inspect <ArrowRight className="w-3 h-3" />
                    </button>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </div>

      {/* Modal: Multi-Drive / Custom Scan Folders */}
      <Modal
        open={rootsModalOpen}
        onClose={() => setRootsModalOpen(false)}
        title="Folders &amp; Drives to Scan for Projects"
      >
        <div className="space-y-3.5">
          <p className="text-xs text-app-muted leading-relaxed">
            By default, GitMultiverse scans your User Home directory. Add extra drives or folders (for example{' '}
            <code className="font-mono text-app-text">D:\Projects</code> or{' '}
            <code className="font-mono text-app-text">~/workspace</code>) to scan everywhere at once.
          </p>

          <div className="flex gap-2">
            <input
              value={newScanRoot}
              onChange={(e) => setNewScanRoot(e.target.value)}
              placeholder="D:\Projects or ~/work"
              className="input font-mono flex-1"
            />
            <button
              type="button"
              onClick={async () => {
                const picked = await selectDirectory('Add Folder or Drive to Scan');
                if (picked) setNewScanRoot(picked);
              }}
              className="btn-secondary px-2.5"
              title="Browse folder"
            >
              <FolderOpen className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              onClick={async () => {
                const trimmed = newScanRoot.trim();
                if (!trimmed) return;
                const next = Array.from(new Set([...scanRootsList, trimmed]));
                await setScanRoots(next);
                setScanRootsList(next);
                setNewScanRoot('');
                await onScanRepos();
                toast(`Added scan root ${trimmed}`, 'success');
              }}
              className="btn-primary shrink-0"
            >
              <Plus className="w-3.5 h-3.5" /> Add
            </button>
          </div>

          <div className="surface divide-y divide-app-border max-h-48 overflow-y-auto">
            {scanRootsList.length === 0 ? (
              <div className="p-4 text-center text-xs text-app-dim">
                Using default User Home directory (~). Add a custom drive/folder above if your code lives elsewhere.
              </div>
            ) : (
              scanRootsList.map((root) => (
                <div key={root} className="px-3 py-2 flex items-center justify-between gap-2 text-xs">
                  <span className="font-mono text-app-text truncate">{root}</span>
                  <button
                    type="button"
                    aria-label={`Remove scan root ${root}`}
                    onClick={async () => {
                      const next = scanRootsList.filter((r) => r !== root);
                      await setScanRoots(next);
                      setScanRootsList(next);
                      await onScanRepos();
                    }}
                    className="btn-ghost p-1 text-app-err shrink-0"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              ))
            )}
          </div>

          <div className="flex justify-end">
            <button type="button" onClick={() => setRootsModalOpen(false)} className="btn-secondary">
              Done
            </button>
          </div>
        </div>
      </Modal>

      {/* Modal: 3-Step Visual Guide */}
      <Modal open={guideOpen} onClose={() => setGuideOpen(false)} title="How GitMultiverse Works">
        <div className="space-y-3 text-xs text-app-muted">
          <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
            <div className="font-semibold text-app-text">1. Save Your Git Accounts &amp; Logins</div>
            <p>Keep personal, work, and freelance accounts in Accounts &amp; Logins with saved PAT tokens or SSH keys.</p>
          </div>
          <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
            <div className="font-semibold text-app-text">2. Separate Push Logins &amp; Wrong-Email Blocker</div>
            <p>Enable Separate Push Logins so Windows never blocks pushes with HTTP 403, and turn on Commit Blocker to catch wrong emails.</p>
          </div>
          <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
            <div className="font-semibold text-app-text">3. Inspect &amp; Fix Any Project</div>
            <p>Pick any repo from the Explorer sidebar or press <span className="kbd">Ctrl+K</span> to switch accounts or rewrite unpushed commits.</p>
          </div>
          <div className="flex justify-end pt-1">
            <button type="button" onClick={() => setGuideOpen(false)} className="btn-primary">
              Got It
            </button>
          </div>
        </div>
      </Modal>

      {/* Interactive Modal: Plain-English Error Diagnosis & Fix */}
      <Modal
        open={rescueOpen}
        onClose={() => setRescueOpen(false)}
        title="Fix a Git Error"
      >
        <form onSubmit={handleDiagnoseSubmit} className="space-y-3.5">
          <div>
            <label className="field-label">Project Folder</label>
            <select
              value={rescueRepo}
              onChange={(e) => setRescueRepo(e.target.value)}
              className="select font-mono w-full"
            >
              {repos.length === 0 ? (
                <option value={activeRepoPath || ''}>{activeRepoPath || 'Current Directory'}</option>
              ) : (
                repos.map((r) => (
                  <option key={r.path} value={r.path}>
                    {r.path.split(/[\\/]/).pop()} — {r.path}
                  </option>
                ))
              )}
            </select>
          </div>

          <div>
            <label className="field-label">Paste Your Terminal Error Here</label>
            <textarea
              rows={3}
              value={rescueErrorText}
              onChange={(e) => setRescueErrorText(e.target.value)}
              placeholder="Paste the error Git printed (e.g. Permission denied, Authentication failed, SSH key error)..."
              className="input font-mono resize-none"
            />
          </div>

          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setRescueOpen(false)} className="btn-ghost">
              Close
            </button>
            <button type="submit" disabled={busyAction === 'diagnose'} className="btn-primary">
              <FolderGit2 className="w-3.5 h-3.5" />
              {busyAction === 'diagnose' ? 'Checking...' : "Check What's Wrong"}
            </button>
          </div>

          {diagnosis && (
            <div className="pt-3 border-t border-app-border space-y-2 max-h-60 overflow-y-auto">
              {(diagnosis.issues || []).length === 0 ? (
                <div className="p-3 rounded-md bg-app-input border border-app-border text-xs text-emerald-500 flex items-center gap-2">
                  <CheckCircle2 className="w-4 h-4 shrink-0" />
                  No conflicts detected for {diagnosis.repoPath.split(/[\\/]/).pop()}.
                </div>
              ) : (
                diagnosis.issues.map((iss) => (
                  <div key={iss.id} className="p-3 rounded-md bg-app-input border border-amber-500/35 space-y-2">
                    <div className="text-xs font-semibold text-app-text">{iss.title}</div>
                    <p className="text-[11px] text-app-muted">{iss.explanation}</p>
                    <div className="flex justify-end gap-2 flex-wrap">
                      {iss.secondaryFixId && (
                        <button
                          type="button"
                          disabled={busyAction === `diag-${iss.secondaryFixId}`}
                          onClick={() => handleApplyDiagnosisFix(iss.secondaryFixId!, iss.params)}
                          className="btn-secondary py-1 text-[11px]"
                        >
                          {busyAction === `diag-${iss.secondaryFixId}` ? 'Saving...' : iss.secondaryFixLabel || 'Keep Current'}
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={busyAction === `diag-${iss.fixId}`}
                        onClick={() => handleApplyDiagnosisFix(iss.fixId, iss.params)}
                        className="btn-primary py-1 text-[11px]"
                      >
                        {busyAction === `diag-${iss.fixId}` ? 'Applying...' : iss.fixLabel}
                      </button>
                    </div>
                  </div>
                ))
              )}
            </div>
          )}
        </form>
      </Modal>
    </div>
  );
}
