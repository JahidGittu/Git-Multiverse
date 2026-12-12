import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  Archive,
  ArrowRight,
  CheckCircle2,
  FolderGit2,
  FolderOpen,
  FolderPlus,
  GitCommitHorizontal,
  GitFork,
  HelpCircle,
  KeyRound,
  Lock,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Terminal,
  UserCheck,
  Wrench,
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  analyzeError,
  applyRescueFix,
  installHook,
  openInFileExplorer,
  removeHook,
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
  const [guideOpen, setGuideOpen] = useState<boolean>(accounts.length === 0);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [rescueOpen, setRescueOpen] = useState(false);
  const [rescueRepo, setRescueRepo] = useState(activeRepoPath || repos[0]?.path || '');
  const [rescueErrorText, setRescueErrorText] = useState('');
  const [diagnosis, setDiagnosis] = useState<RepoConfigInspection | null>(null);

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
  const hasAnyToken = accounts.some((a) => a.has_token);
  const defaultAccount = accounts.find((a) => a.is_default) || accounts[0];

  const handleGlobalIsolate = async () => {
    if (accounts.length === 0) {
      toast('Import or add an account first before enabling Separate Push Logins.', 'warning');
      onNavigate('accounts');
      return;
    }
    if (!hasAnyToken) {
      toast('Save an access token for at least one account first (Accounts -> Add Token / Import gh token) before enabling Separate Push Logins.', 'warning');
      onNavigate('accounts');
      return;
    }
    setBusyAction('isolate-global');
    try {
      const target = activeRepoPath || repos[0]?.path || '';
      const res = await applyRescueFix(target, 'enable-gitm-credential', { clearCached: 'true' });
      toast(res.summary || 'Enabled isolated push authentication (!gitm credential)', 'success');
      await onRefreshAll();
      await onScanRepos();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction(null);
    }
  };

  const handleToggleGlobalHook = async () => {
    setBusyAction('toggle-hook');
    try {
      if (globalHookOn) {
        await removeHook('global', '');
        toast('Disabled global pre-commit identity guard', 'info');
      } else {
        await installHook('global', '');
        toast('Enabled global pre-commit identity guard', 'success');
      }
      await onRefreshAll();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction(null);
    }
  };

  const handleQuickFixRepo = async (repo: RepoScanResult, explicitFixId?: string, explicitAccount?: string) => {
    const fixId = explicitFixId || repo.fixId || 'bind-account-https';
    if ((fixId === 'enable-gitm-credential' || fixId === 'bind-account-https') && !hasAnyToken) {
      toast('Save an access token for your account first (Accounts -> Add Token / Import gh token) before enabling Separate Push Logins.', 'warning');
      onNavigate('accounts');
      return;
    }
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
      toast(res.summary || `Updated ${repo.path.split(/[\\/]/).pop()}`, 'success');
      await onRefreshAll();
      await onScanRepos();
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
    try {
      for (const r of accountMismatchRepos) {
        await applyRescueFix(r.path, 'bind-account-https', {
          account: selectedAccountObj.name,
          clearCached: 'true',
        });
        fixed++;
      }
      toast(`Bound ${fixed} repository(s) to ${selectedAccountObj.name} <${selectedAccountObj.email}>`, 'success');
      await onRefreshAll();
      await onScanRepos();
    } catch (err) {
      toast(String(err), 'error');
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
      toast(res.summary || `Applied ${fixId}`, 'success');
      if (res.updatedInspection) {
        setDiagnosis(res.updatedInspection);
      }
      await onRefreshAll();
      await onScanRepos();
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
                {allWarnCount} Project{allWarnCount > 1 ? 's' : ''} Need Attention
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
            onClick={() => setGuideOpen((v) => !v)}
            className={`btn-secondary ${guideOpen ? 'border-app-accent text-app-accent-soft' : ''}`}
            title="Show 3-step visual workflow guide"
          >
            <HelpCircle className="w-3.5 h-3.5" />
            {guideOpen ? 'Hide Guide' : 'How It Works'}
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
            {importingFromPC ? 'Scanning PC...' : 'Import PC Accounts'}
          </button>
          <button
            onClick={onScanRepos}
            disabled={scanning}
            className="btn-secondary px-2.5"
            title="Rescan local Git repositories"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Clear 3-Step Visual Workflow Guide (Interactive Onboarding) */}
      {guideOpen && (
        <div className="surface p-4 border-app-accent/35 space-y-3">
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold text-app-text">
              How GitMultiverse Works — Complete Workflow in 3 Steps
            </span>
            <button onClick={() => setGuideOpen(false)} className="text-[11px] text-app-dim hover:text-app-text">
              Dismiss
            </button>
          </div>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <button
              onClick={() => onNavigate('accounts')}
              className="p-3 rounded-md bg-app-input border border-app-border hover:border-app-border-strong text-left transition-colors space-y-1 cursor-pointer"
            >
              <div className="flex items-center justify-between text-xs font-semibold text-app-text">
                <span>1. Save Accounts &amp; Logins</span>
                <span className="pill-accent">Accounts &amp; Logins</span>
              </div>
              <p className="text-[11px] text-app-muted leading-relaxed">
                Keep personal, client &amp; work accounts safe in one place with separate access tokens or SSH keys.
              </p>
            </button>

            <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
              <div className="flex items-center justify-between text-xs font-semibold text-app-text">
                <span>2. Turn On Login &amp; Email Safety</span>
                <span className={credIsolated && globalHookOn ? 'pill-ok' : 'pill-warn'}>
                  {credIsolated && globalHookOn ? 'Protected' : '1-Click Below'}
                </span>
              </div>
              <p className="text-[11px] text-app-muted leading-relaxed">
                Turn on <strong className="text-app-text">Separate Push Logins</strong> to stop wrong-account push blocks and{' '}
                <strong className="text-app-text">Commit Blocker</strong> to stop wrong emails.
              </p>
            </div>

            <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
              <div className="flex items-center justify-between text-xs font-semibold text-app-text">
                <span>3. View &amp; Fix Per Account</span>
                <span className="pill-muted">Below</span>
              </div>
              <p className="text-[11px] text-app-muted leading-relaxed">
                Click any account below to see <strong>only its own project folders</strong>, fix wrong emails together, or edit commits.
              </p>
            </div>
          </div>
        </div>
      )}

      {/* Optional CLI Registration Alert */}
      {showInstaller && (
        <div className="surface p-4 border-app-accent/35 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start gap-2.5">
            <Terminal className="w-4 h-4 text-app-accent-soft shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-app-text">
                Add <code className="font-mono">gitm</code> Command to Terminal
              </div>
              <p className="text-xs text-app-muted mt-0.5">
                Add the terminal command and desktop shortcuts without Admin popups.
              </p>
            </div>
          </div>
          <button onClick={onRunQuickSetup} className="btn-primary shrink-0">
            Install / Repair CLI
          </button>
        </div>
      )}

      {/* Band 1: 2 Global Safeguards */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
        <div className="surface p-4 flex flex-col justify-between gap-3">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <Lock className="w-4 h-4 text-emerald-500" />
                Separate Push Logins
              </span>
              <span className={credIsolated ? 'pill-ok' : 'pill-warn'}>
                {credIsolated ? 'Protected' : total403RiskCount > 0 ? `${total403RiskCount} Shared Logins` : 'Shared Login'}
              </span>
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              {credIsolated
                ? 'Active everywhere. Each Git project uses its own saved login instead of mixing up accounts in Windows Credential Manager.'
                : 'Windows shares one login across accounts, which blocks pushes with a permission error. Separate all projects in one click.'}
            </p>
          </div>
          <div className="flex items-center justify-between gap-2">
            {!credIsolated ? (
              <button
                onClick={handleGlobalIsolate}
                disabled={busyAction === 'isolate-global' || accounts.length === 0}
                className="btn-primary"
              >
                <Wrench className="w-3.5 h-3.5" />
                {busyAction === 'isolate-global'
                  ? 'Updating...'
                  : total403RiskCount > 0
                  ? `Separate All ${total403RiskCount} Logins (1 Click)`
                  : 'Turn On Separate Logins'}
              </button>
            ) : (
              <button onClick={() => onNavigate('accounts')} className="btn-secondary">
                Manage Logins &amp; SSH Keys →
              </button>
            )}
            <span className="text-[11px] font-mono text-app-dim">gitm rescue</span>
          </div>
        </div>

        <div className="surface p-4 flex flex-col justify-between gap-3">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-sky-500" />
                Wrong-Email Commit Blocker
              </span>
              <span className={globalHookOn ? 'pill-ok' : 'pill-muted'}>
                {globalHookOn ? 'Active' : 'Off'}
              </span>
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              {globalHookOn
                ? 'Checks your Git email before every commit so your work and personal projects never get mixed up.'
                : 'Off right now. Turn on to automatically block commits using the wrong or placeholder email inside a project.'}
            </p>
          </div>
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <button
                onClick={handleToggleGlobalHook}
                disabled={busyAction === 'toggle-hook'}
                className={globalHookOn ? 'btn-secondary' : 'btn-primary'}
              >
                {globalHookOn ? 'Turn Off Blocker' : 'Turn On Blocker'}
              </button>
              <button onClick={() => onNavigate('guard')} className="btn-ghost text-[11px]">
                Setup Checkup →
              </button>
            </div>
            <span className="text-[11px] font-mono text-app-dim">gitm hook install</span>
          </div>
        </div>
      </div>

      {/* Band 2: Account Workspace Filter (Click Any Account -> Shows ONLY Its Own .git Projects!) */}
      <div className="surface p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="text-xs font-semibold text-app-text flex items-center gap-2">
              <UserCheck className="w-4 h-4 text-app-accent-soft" />
              Pick an Account ({accounts.length} Saved)
            </div>
            <p className="text-[11px] text-app-muted mt-0.5">
              Click an account to see only the project folders that belong to it (also updates the left sidebar).
            </p>
          </div>
          <button onClick={() => onNavigate('accounts')} className="text-xs text-app-accent-soft hover:underline shrink-0">
            Manage Accounts &amp; Logins →
          </button>
        </div>

        {accounts.length === 0 ? (
          <div className="p-3 rounded-md bg-app-input border border-dashed border-app-border-strong flex items-center justify-between gap-3">
            <span className="text-xs text-app-muted">
              No accounts saved yet. Let GitMultiverse find and import your existing Git, GitHub CLI (<code className="font-mono">gh</code>), and SSH accounts.
            </span>
            <button onClick={onImportAccounts} disabled={importingFromPC} className="btn-primary shrink-0">
              {importingFromPC ? 'Scanning PC...' : 'Auto-Import from PC'}
            </button>
          </div>
        ) : (
          <div className="flex flex-wrap gap-2">
            <button
              onClick={() => onAccountFilterChange('all')}
              className={`px-3 py-1.5 rounded-md text-xs font-medium border flex items-center gap-2 transition-colors ${
                accountFilter === 'all'
                  ? 'bg-app-selected border-app-accent/60 text-app-selected-text shadow-sm'
                  : 'bg-app-input border-app-border text-app-muted hover:text-app-text hover:border-app-border-strong'
              }`}
            >
              <span>All Accounts</span>
              <span className="pill-muted">{repos.length}</span>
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
                  title={`${acc.display_name || acc.name} <${acc.email}> — Click to view this account's ${owned.length} repo(s)`}
                  className={`px-3 py-1.5 rounded-md text-xs font-medium border flex items-center gap-2 transition-colors ${
                    isSelected
                      ? 'bg-app-selected border-app-accent/60 text-app-selected-text shadow-sm'
                      : 'bg-app-input border-app-border text-app-muted hover:text-app-text hover:border-app-border-strong'
                  }`}
                >
                  <span>
                    {acc.name}
                    {acc.is_default ? ' ★' : ''}
                  </span>
                  <span className="text-[11px] font-mono opacity-80">({owned.length})</span>
                  {ownedWarn > 0 && (
                    <span className="w-2 h-2 rounded-full bg-amber-500 shrink-0" title={`${ownedWarn} warning(s)`} />
                  )}
                  {isGlobal && (
                    <span className="text-[9px] uppercase tracking-wider px-1 py-0.5 rounded bg-emerald-500/20 text-emerald-500 font-semibold">
                      Global
                    </span>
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
                        className={`w-2 h-2 rounded-full shrink-0 ${
                          repo.hasIssue ? 'bg-amber-500' : 'bg-emerald-500'
                        }`}
                      />
                      <span className="text-xs font-semibold text-app-text">{name}</span>
                      {repo.hasIssue ? (
                        <span className="pill-warn">{repo.issueTag || 'Warning'}</span>
                      ) : (
                        <span className="pill-ok">Good</span>
                      )}
                      {repo.accountName && (
                        <span className="pill-muted">Active: {repo.accountName}</span>
                      )}
                    </div>
                    <div className="text-xs text-app-muted truncate">
                      {repo.hasIssue
                        ? repo.issueReason
                        : `${repo.userEmail || 'Configured'} · ${repo.remoteUrl || 'Local repository'}`}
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
                        {busyAction === `${repo.path}:${repo.fixId}` ? 'Fixing...' : repo.fixLabel || 'Fix Issue'}
                      </button>
                    )}
                    {repo.hasIssue && repo.secondaryFixId && (
                      <button
                        onClick={() => handleQuickFixRepo(repo, repo.secondaryFixId, repo.accountName)}
                        disabled={busyAction?.startsWith(repo.path)}
                        className="btn-secondary py-1 text-[11px]"
                        title="Keep your current configuration and dismiss this warning for this repository"
                      >
                        {busyAction === `${repo.path}:${repo.secondaryFixId}` ? 'Saving...' : repo.secondaryFixLabel || 'Keep Current'}
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() =>
                        openInFileExplorer(repo.path).catch((err) => toast(String(err), 'error'))
                      }
                      className="btn-secondary py-1 px-2 text-[11px]"
                      title={`Open ${name} in File Explorer`}
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                      <span className="hidden md:inline">Explorer</span>
                    </button>
                    <button
                      onClick={() => onInspectRepo(repo.path)}
                      className="btn-secondary py-1 text-[11px]"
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

      {/* Band 4: Complete Developer Capability Guide (6 Interactive Workflows) */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-app-dim">
            Where To Go &amp; What You Can Do
          </h2>
          <span className="text-[11px] text-app-dim">
            {rules.length} folder auto-rule(s) active · Desktop + CLI share the same vault
          </span>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3">
          <button
            onClick={() => {
              setRescueRepo(activeRepoPath || repos[0]?.path || '');
              setDiagnosis(null);
              setRescueOpen(true);
            }}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <Wrench className="w-4 h-4 text-amber-500" />
                Fix Blocked Pushes &amp; Git Errors
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Paste any Git error (push blocked, login rejected, SSH key error, or pull needed) to see why in simple English and fix it.
            </p>
          </button>

          <button
            onClick={() => onNavigate('accounts')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <KeyRound className="w-4 h-4 text-emerald-500" />
                Saved Accounts, Tokens &amp; SSH Keys
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Keep work, client, and personal accounts organized with saved access tokens, SSH keys, or browser sign-in.
            </p>
          </button>

          <button
            onClick={() => onNavigate('repos')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <FolderPlus className="w-4 h-4 text-sky-500" />
                Clone &amp; Subfolder Warning
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Automatically pick the right account when cloning URLs and warn before creating <code className="font-mono">.git</code> inside subfolders like <code className="font-mono">images/</code>.
            </p>
          </button>

          <button
            onClick={() => onNavigate('workspace')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <GitCommitHorizontal className="w-4 h-4 text-app-accent-soft" />
                Fix Commit Name &amp; Email
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Fix wrong emails or placeholder <code className="font-mono">Your Name</code> commits safely before pushing so your GitHub chart stays accurate.
            </p>
          </button>

          <button
            onClick={() => onNavigate('rules')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <GitFork className="w-4 h-4 text-purple-500" />
                Auto-Switch by Folder or URL
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Connect folders like <code className="font-mono">~/Work</code> and org names so Git chooses the right account automatically.
            </p>
          </button>

          <button
            onClick={() => onNavigate('guard')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <Archive className="w-4 h-4 text-emerald-500" />
                New PC Backup &amp; Terminal CLI
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Save a password-protected backup file for a new PC, or run simple <code className="font-mono">gitm use</code>, <code className="font-mono">whoami</code> &amp; <code className="font-mono">doctor</code> commands in terminal.
            </p>
          </button>
        </div>
      </div>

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
