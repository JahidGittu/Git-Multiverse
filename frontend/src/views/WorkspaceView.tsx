import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Edit3,
  FolderOpen,
  GitCommitHorizontal,
  KeyRound,
  Lock,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Trash2,
  UserCheck,
  UserCog,
  Wrench,
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  bulkReauthor,
  findMismatchedCommits,
  fixMismatchedCommits,
  installHook,
  listCommits,
  openInFileExplorer,
  reauthorCommit,
  removeHook,
  rewordCommit,
} from '../api';
import type {
  Account,
  CommitInfo,
  DashboardStats,
  DirectoryRule,
  MismatchedCommit,
  RepoConfigInspection,
} from '../api/types';
import { useToast } from '../components/Toast';

export type NavPage =
  | 'overview'
  | 'workspace'
  | 'accounts'
  | 'repos'
  | 'rules'
  | 'guard'
  | 'system';

interface WorkspaceViewProps {
  repoPath: string;
  stats: DashboardStats | null;
  accounts: Account[];
  rules: DirectoryRule[];
  inspection: RepoConfigInspection | null;
  loading: boolean;
  showInstaller: boolean;
  onNavigate: (page: NavPage) => void;
  onBrowseRepo: () => void;
  onRefresh: () => void;
  onSwitchProfile: (accountName: string, scope: 'local' | 'global' | 'dir') => Promise<void>;
  onAnalyzeError: (errText: string) => Promise<void>;
  onApplyFix: (fixID: string, params?: Record<string, string>) => Promise<void>;
  onUnsetKey: (scope: string, key: string) => Promise<void>;
  onRunQuickSetup: () => Promise<void>;
  onImportAccounts: () => Promise<void>;
}

export default function WorkspaceView({
  repoPath,
  stats,
  accounts = [],
  rules = [],
  inspection,
  loading,
  showInstaller,
  onNavigate,
  onBrowseRepo,
  onRefresh,
  onSwitchProfile,
  onAnalyzeError,
  onApplyFix,
  onUnsetKey,
  onRunQuickSetup,
  onImportAccounts,
}: WorkspaceViewProps) {
  const { toast } = useToast();
  const [selectedAcct, setSelectedAcct] = useState('');
  const [pasteOpen, setPasteOpen] = useState(false);
  const [errText, setErrText] = useState('');
  const [analyzing, setAnalyzing] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [hookBusy, setHookBusy] = useState(false);

  // Commits state
  const [commits, setCommits] = useState<CommitInfo[]>([]);
  const [mismatched, setMismatched] = useState<MismatchedCommit[]>([]);
  const [commitsLoading, setCommitsLoading] = useState(false);
  const [rewordTarget, setRewordTarget] = useState<CommitInfo | null>(null);
  const [newMessage, setNewMessage] = useState('');
  const [reauthorTarget, setReauthorTarget] = useState<CommitInfo | null>(null);
  const [targetName, setTargetName] = useState('');
  const [targetEmail, setTargetEmail] = useState('');
  const [bulkOpen, setBulkOpen] = useState(false);
  const [oldEmail, setOldEmail] = useState('');
  const [bulkAcct, setBulkAcct] = useState(accounts[0]?.name || '');
  const [forcePushed, setForcePushed] = useState(false);

  const effectiveRepo = inspection?.repoPath || repoPath || '';

  useEffect(() => {
    setSelectedAcct('');
  }, [effectiveRepo]);

  useEffect(() => {
    if (!bulkAcct && accounts.length > 0) setBulkAcct(accounts[0].name);
  }, [accounts, bulkAcct]);

  const loadCommits = async (target = effectiveRepo) => {
    if (!target.trim()) {
      setCommits([]);
      setMismatched([]);
      return;
    }
    setCommitsLoading(true);
    try {
      const list = await listCommits(target, 12);
      setCommits(list);
      try {
        setMismatched(await findMismatchedCommits(target, 20));
      } catch {
        setMismatched([]);
      }
    } catch {
      setCommits([]);
      setMismatched([]);
    } finally {
      setCommitsLoading(false);
    }
  };

  useEffect(() => {
    loadCommits(effectiveRepo);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [effectiveRepo]);

  const issues = inspection?.issues || [];
  const remotes = inspection?.remotes || [];
  const waterfall = inspection?.waterfall || [];
  const credHelpers = inspection?.credentialHelpers || [];
  const osCached = inspection?.osCachedCredentials || [];

  const repoTitle = effectiveRepo
    ? effectiveRepo.split(/[\\/]/).filter(Boolean).pop()
    : 'Select a Project';

  const credIsolated = Boolean(
    stats?.credentialHelperActive ||
      credHelpers.some((h) => h.includes('gitm credential')) ||
      remotes.some((r) => r.authMechanism === 'ssh-identities-only')
  );
  const hasAnyToken = accounts.some((a) => a.has_token);

  const globalHookOn = Boolean(inspection?.globalHookInstalled || stats?.globalHookInstalled);
  const repoHookOn = Boolean(inspection?.hooksInstalled);
  const hookProtected = globalHookOn || repoHookOn;

  const matchedDirRule = useMemo(() => {
    if (!effectiveRepo) return undefined;
    const norm = effectiveRepo.toLowerCase().replace(/\\/g, '/');
    return rules.find((r) => {
      const rd = r.directory.toLowerCase().replace(/\\/g, '/').replace(/\/+$/, '');
      return norm === rd || norm.startsWith(`${rd}/`);
    });
  }, [effectiveRepo, rules]);

  const unpushedMismatched = useMemo(
    () => mismatched.filter((m) => !m.isPushed),
    [mismatched]
  );

  const mismatchedByHash = useMemo(() => {
    const map = new Map<string, MismatchedCommit>();
    unpushedMismatched.forEach((m) => map.set(m.hash, m));
    return map;
  }, [unpushedMismatched]);

  const emailScopeLabel = useMemo(() => {
    const entries = waterfall.filter((w) => w.key.toLowerCase() === 'user.email');
    const activeEntry = entries.find((w) => !w.overriddenBy) || entries[entries.length - 1];
    return activeEntry?.scope || 'global';
  }, [waterfall]);

  const isPlaceholderEmail = (em: string) => {
    const low = (em || '').toLowerCase();
    return !low || low.includes('your.email@') || low.includes('example.com');
  };

  const alertCommitCount = useMemo(() => {
    const flagged = new Set<string>(unpushedMismatched.map((m) => m.hash));
    commits.forEach((c) => {
      if (!c.isPushed && isPlaceholderEmail(c.authorEmail)) flagged.add(c.hash);
    });
    return flagged.size;
  }, [commits, unpushedMismatched]);

  const activeAcctChoice =
    selectedAcct || inspection?.matchedAccount || accounts[0]?.name || '';

  const remoteMismatchIssue = issues.find((i) => i.id === 'remote-account-mismatch');
  const expectedRemoteAcct = remotes.find((r) => r.expectedAccount)?.expectedAccount || inspection?.matchedAccount || '';

  const showProtectionChecklist = accounts.length === 0 || !credIsolated || !globalHookOn;

  const handleDiagnose = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!errText.trim()) return;
    setAnalyzing(true);
    try {
      await onAnalyzeError(errText);
    } finally {
      setAnalyzing(false);
    }
  };

  const handleToggleRepoOrGlobalHook = async () => {
    setHookBusy(true);
    try {
      if (repoHookOn) {
        await removeHook('local', effectiveRepo);
        toast('Removed repo pre-commit hook', 'info');
      } else if (effectiveRepo && inspection?.isGitRepo) {
        await installHook('local', effectiveRepo);
        toast('Installed repo Pre-Commit Identity Guard', 'success');
      } else if (globalHookOn) {
        await removeHook('global', '');
        toast('Disabled global pre-commit hook', 'info');
      } else {
        await installHook('global', '');
        toast('Enabled Global Pre-Commit Identity Guard', 'success');
      }
      onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setHookBusy(false);
    }
  };

  const fixAllUnpushed = async () => {
    if (!unpushedMismatched.length || !effectiveRepo) return;
    setCommitsLoading(true);
    try {
      const expectedAcct = expectedRemoteAcct
        ? accounts.find((a) => a.name.toLowerCase() === expectedRemoteAcct.toLowerCase())
        : undefined;
      const targetFixName = expectedAcct ? (expectedAcct.display_name || expectedAcct.name) : unpushedMismatched[0].expectedName;
      const targetFixEmail = expectedAcct ? expectedAcct.email : unpushedMismatched[0].expectedEmail;
      const n = await fixMismatchedCommits(
        effectiveRepo,
        targetFixName,
        targetFixEmail,
        25
      );
      toast(`Fixed author on ${n} unpushed commit(s)`, 'success');
      await loadCommits(effectiveRepo);
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setCommitsLoading(false);
    }
  };

  if (!effectiveRepo) {
    return (
      <div className="px-6 py-12 max-w-3xl mx-auto">
        <div className="surface p-8 text-center space-y-4">
          <FolderOpen className="w-10 h-10 text-app-accent-soft mx-auto" />
          <div className="space-y-1">
            <h1 className="text-base font-semibold text-app-text">No Project Selected Yet</h1>
            <p className="text-xs text-app-muted max-w-md mx-auto leading-relaxed">
              Click any project from the Explorer sidebar on the left, browse for an existing Git repository, or clone/start a new project.
            </p>
          </div>
          <div className="flex items-center justify-center gap-2.5 flex-wrap">
            <button type="button" onClick={onBrowseRepo} className="btn-primary">
              <FolderOpen className="w-3.5 h-3.5" /> Open Project Folder
            </button>
            <button type="button" onClick={() => onNavigate('repos')} className="btn-secondary">
              Clone or Init Repository
            </button>
            <button type="button" onClick={() => onNavigate('overview')} className="btn-ghost">
              ← Control Center
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      {/* Project Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
        <div className="min-w-0">
          <button
            type="button"
            onClick={() => onNavigate('overview')}
            className="text-[11px] font-medium text-app-accent-soft hover:underline mb-1 inline-block"
          >
            ← Back to Control Center
          </button>
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-lg font-semibold text-app-text tracking-tight truncate">
              {repoTitle}
            </h1>
            {issues.length > 0 ? (
              <span className="pill-warn">
                <ShieldAlert className="w-3 h-3" />
                {issues.length} Need{issues.length > 1 ? '' : 's'} Attention
              </span>
            ) : (
              <span className="pill-ok">
                <ShieldCheck className="w-3 h-3" />
                Ready
              </span>
            )}
            {matchedDirRule && (
              <span className="pill-accent" title={`Auto-rule: ${matchedDirRule.directory}`}>
                Folder Rule: {matchedDirRule.accountName}
              </span>
            )}
          </div>
          <div className="text-xs font-mono text-app-muted truncate mt-1">
            {effectiveRepo || 'Choose a local Git folder from Explorer or Open Project'}
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          {effectiveRepo && (
            <button
              type="button"
              onClick={() =>
                openInFileExplorer(effectiveRepo).catch((err) => toast(String(err), 'error'))
              }
              className="btn-secondary"
              title="Open folder in File Explorer"
            >
              <FolderOpen className="w-3.5 h-3.5" />
              File Explorer
            </button>
          )}
          <button onClick={onBrowseRepo} className="btn-secondary">
            <FolderOpen className="w-3.5 h-3.5" />
            Switch Folder
          </button>
          <button onClick={onRefresh} disabled={loading} className="btn-secondary px-2.5" title="Re-inspect repository">
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Actionable Fixes First (Single clear card per real problem, zero duplicate banner) */}
      {issues.length > 0 && (
        <div className="space-y-2">
          {issues.map((iss) => (
            <div
              key={iss.id}
              className="surface p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-amber-500/40"
            >
              <div className="space-y-0.5 min-w-0">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className={iss.severity === 'critical' ? 'pill-err' : 'pill-warn'}>
                    {iss.severity === 'critical' ? 'FIX NEEDED' : 'WARNING'}
                  </span>
                  <span className="text-xs font-semibold text-app-text">{iss.title}</span>
                </div>
                <p className="text-xs text-app-muted">{iss.explanation}</p>
              </div>
              <div className="flex items-center gap-2 shrink-0 flex-wrap">
                {iss.secondaryFixId && (
                  <button
                    onClick={() => onApplyFix(iss.secondaryFixId!, iss.params)}
                    className="btn-secondary py-1 text-[11px]"
                    title="Keep current configuration and mark as intentional"
                  >
                    {iss.secondaryFixLabel || 'Keep Current'}
                  </button>
                )}
                <button
                  onClick={() => onApplyFix(iss.fixId, iss.params)}
                  className="btn-primary shrink-0"
                >
                  {iss.fixLabel}
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Progressive Setup Strip: Shown when repo has no urgent blockers and global setup is incomplete */}
      {issues.length === 0 && showProtectionChecklist && (
        <div className="surface p-4 border-app-accent/35 space-y-3">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
            <div>
              <div className="text-xs font-semibold text-app-text">
                Finish Safety Setup
              </div>
              <p className="text-[11px] text-app-muted mt-0.5">
                Turn on these 3 steps so wrong commit emails and blocked pushes never happen again.
              </p>
            </div>
            <button onClick={() => onNavigate('guard')} className="text-[11px] text-app-accent-soft hover:underline shrink-0">
              Open Safety &amp; Backup →
            </button>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-2.5">
            <div className="p-2.5 rounded-md bg-app-input border border-app-border flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="text-[11px] font-medium text-app-text truncate">1. Saved Accounts</div>
                <div className="text-[10px] text-app-dim truncate">
                  {accounts.length > 0 ? `${accounts.length} account(s) ready` : 'Import from PC / GitHub / SSH'}
                </div>
              </div>
              {accounts.length > 0 ? (
                <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0" />
              ) : (
                <button onClick={onImportAccounts} className="btn-primary py-1 px-2.5 text-[11px] shrink-0">
                  Import
                </button>
              )}
            </div>

            <div className="p-2.5 rounded-md bg-app-input border border-app-border flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="text-[11px] font-medium text-app-text truncate">2. Separate Push Logins</div>
                <div className="text-[10px] text-app-dim truncate">
                  {credIsolated ? 'Separate login helper on' : 'Stop wrong-account push blocks'}
                </div>
              </div>
              {credIsolated ? (
                <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0" />
              ) : (
                <button
                  onClick={() =>
                    activeAcctChoice
                      ? onApplyFix('bind-account-https', { account: activeAcctChoice, clearCached: 'true' })
                      : onNavigate('accounts')
                  }
                  className="btn-secondary py-1 px-2.5 text-[11px] shrink-0"
                >
                  {activeAcctChoice ? 'Turn On' : 'Add Acct'}
                </button>
              )}
            </div>

            <div className="p-2.5 rounded-md bg-app-input border border-app-border flex items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="text-[11px] font-medium text-app-text truncate">3. Wrong-Email Blocker</div>
                <div className="text-[10px] text-app-dim truncate">
                  {globalHookOn ? 'Checks email before every commit' : 'Stop wrong-email commits'}
                </div>
              </div>
              {globalHookOn ? (
                <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0" />
              ) : (
                <button
                  disabled={hookBusy}
                  onClick={async () => {
                    setHookBusy(true);
                    try {
                      await installHook('global', '');
                      toast('Turned on Wrong-Email Commit Blocker', 'success');
                      onRefresh();
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setHookBusy(false);
                    }
                  }}
                  className="btn-secondary py-1 px-2.5 text-[11px] shrink-0"
                >
                  Turn On
                </button>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Optional CLI Setup Banner */}
      {showInstaller && (
        <div className="surface p-3.5 border-app-accent/35 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start gap-2.5">
            <Sparkles className="w-4 h-4 text-app-accent-soft shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-app-text">
                Add <code className="font-mono">gitm</code> command to your terminal
              </div>
              <p className="text-[11px] text-app-muted mt-0.5">
                Add <code className="font-mono">gitm</code> and shortcuts cleanly with zero Admin popups.
              </p>
            </div>
          </div>
          <button onClick={onRunQuickSetup} className="btn-primary shrink-0">
            Install CLI
          </button>
        </div>
      )}

      {/* 4-Tile Live Protection Matrix: Every key safeguard visible in plain English */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div className="surface p-3 space-y-1.5">
          <div className="flex items-center justify-between text-[11px] text-app-dim">
            <span>Commit Author</span>
            <span className="pill-muted">{emailScopeLabel}</span>
          </div>
          <div className="text-xs font-semibold text-app-text truncate">
            {inspection?.effectiveName || stats?.activeAccount || 'Not set'}
          </div>
          <div className="text-[11px] font-mono text-app-muted truncate">
            {inspection?.effectiveEmail || stats?.activeEmail || 'Pick a profile below'}
          </div>
        </div>

        <div className="surface p-3 space-y-1.5">
          <div className="flex items-center justify-between text-[11px] text-app-dim">
            <span>Push Login Safety</span>
            <span className={credIsolated ? 'pill-ok' : 'pill-warn'}>
              {credIsolated ? 'Protected' : 'Shared Login'}
            </span>
          </div>
          <div className="text-xs font-semibold text-app-text truncate">
            {remotes[0]?.protocol === 'ssh'
              ? 'Separate SSH Key'
              : credIsolated
              ? 'Separate Repo Login'
              : 'Shared Windows Login'}
          </div>
          <div className="text-[11px] text-app-muted truncate">
            {credIsolated ? 'Safe from account mix-ups' : 'Click Fix Push Login below'}
          </div>
        </div>

        <button
          type="button"
          disabled={hookBusy}
          onClick={handleToggleRepoOrGlobalHook}
          className="surface p-3 space-y-1.5 text-left hover:border-app-border-strong transition-colors cursor-pointer"
          title="Click to turn the Wrong-Email Blocker on or off"
        >
          <div className="flex items-center justify-between text-[11px] text-app-dim">
            <span>Commit Blocker</span>
            <span className={hookProtected ? 'pill-ok' : 'pill-muted'}>
              {hookProtected ? 'On' : 'Off'}
            </span>
          </div>
          <div className="text-xs font-semibold text-app-text truncate">
            {repoHookOn ? 'On for This Repo' : globalHookOn ? 'On Everywhere' : 'Click to Turn On'}
          </div>
          <div className="text-[11px] text-app-muted truncate">
            {hookProtected ? 'Blocks wrong commit emails' : 'Protect against wrong emails'}
          </div>
        </button>

        <div className="surface p-3 space-y-1.5">
          <div className="flex items-center justify-between text-[11px] text-app-dim">
            <span>Recent Commits</span>
            {alertCommitCount > 0 ? (
              <span className="pill-warn">{alertCommitCount} Need Fix</span>
            ) : remoteMismatchIssue ? (
              <span className="pill-warn">Wrong Account</span>
            ) : (
              <span className="pill-ok">Good</span>
            )}
          </div>
          <div className="text-xs font-semibold text-app-text truncate">
            {alertCommitCount > 0
              ? `${alertCommitCount} Unpushed Fix Needed`
              : remoteMismatchIssue && expectedRemoteAcct
              ? `Repo expects ${expectedRemoteAcct}`
              : `${commits.length} Commit${commits.length === 1 ? '' : 's'} Clean`}
          </div>
          <div className="text-[11px] text-app-muted truncate">
            {remoteMismatchIssue ? 'Current email does not match repo' : 'Edit message or fix author before push'}
          </div>
        </div>
      </div>

      {/* Core 2-Card Developer Control Panel */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Card 1: Identity & Scope Switcher */}
        <div className="surface p-4 space-y-3.5 flex flex-col justify-between">
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                <UserCheck className="w-4 h-4 text-app-accent-soft" />
                Switch Commit Account
              </div>
              <button onClick={() => onNavigate('accounts')} className="text-[11px] text-app-accent-soft hover:underline">
                Manage Accounts →
              </button>
            </div>

            <div className="p-3 rounded-md bg-app-input border border-app-border">
              <div className="flex items-center justify-between text-[11px] text-app-dim">
                <span>Currently committing as</span>
                <span>{emailScopeLabel} rule</span>
              </div>
              <div className="text-xs font-semibold text-app-text mt-1 truncate">
                {inspection?.effectiveName || stats?.activeAccount || 'Not configured'}
              </div>
              <div className="text-[11px] font-mono text-app-muted truncate">
                {inspection?.effectiveEmail || stats?.activeEmail || '—'}
              </div>
            </div>
          </div>

          {accounts.length > 0 ? (
            <div className="space-y-2.5">
              <select
                value={activeAcctChoice}
                onChange={(e) => setSelectedAcct(e.target.value)}
                className="select w-full"
              >
                {accounts.map((a) => (
                  <option key={a.id} value={a.name}>
                    {a.name} ({a.email})
                  </option>
                ))}
              </select>
              <div className="flex flex-wrap items-center gap-2">
                <button
                  onClick={() => activeAcctChoice && onSwitchProfile(activeAcctChoice, 'local')}
                  className="btn-primary"
                >
                  Use in This Project
                </button>
                <button
                  onClick={() => activeAcctChoice && onSwitchProfile(activeAcctChoice, 'global')}
                  className="btn-secondary"
                >
                  Use Everywhere
                </button>
                <button
                  onClick={() => activeAcctChoice && onSwitchProfile(activeAcctChoice, 'dir')}
                  className="btn-secondary"
                  title="Always use this account for all projects inside this parent folder"
                >
                  Always for This Folder
                </button>
              </div>
            </div>
          ) : (
            <div className="flex items-center gap-2">
              <button onClick={onImportAccounts} className="btn-primary">
                <KeyRound className="w-3.5 h-3.5" /> Auto-Import from PC
              </button>
              <button onClick={() => onNavigate('accounts')} className="btn-secondary">
                Add Manually
              </button>
            </div>
          )}
        </div>

        {/* Card 2: 403 Push Rescue & Credential Isolation */}
        <div className="surface p-4 space-y-3.5 flex flex-col justify-between">
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                <Lock className="w-4 h-4 text-emerald-500" />
                Push Login &amp; Error Fix
              </div>
              <span className="text-[10px] font-mono text-app-dim">gitm rescue</span>
            </div>

            <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
              <div className="text-xs font-medium text-app-text">
                {credIsolated
                  ? 'Separate push logins are set up for this project.'
                  : 'Push may fail if Windows holds a saved login from another account.'}
              </div>
              <div className="text-[11px] text-app-muted">
                {remotes.length > 0
                  ? `Remote: ${remotes[0].protocol.toUpperCase()} · ${remotes[0].owner ? `@${remotes[0].owner}` : remotes[0].host}`
                  : 'No remote URL set yet.'}
                {osCached.length > 0 ? ` · ${osCached.length} saved Windows login(s)` : ''}
              </div>
            </div>
          </div>

          <div className="space-y-2">
            <div className="flex items-center gap-2 flex-wrap">
              {!credIsolated && accounts.length > 0 && activeAcctChoice && (
                <button
                  onClick={() => {
                    if (!hasAnyToken) {
                      toast('Save an access token for your account first in Accounts -> Add Token / Import gh token.', 'warning');
                      onNavigate('accounts');
                      return;
                    }
                    onApplyFix('bind-account-https', {
                      account: activeAcctChoice,
                      clearCached: 'true',
                    });
                  }}
                  className="btn-primary"
                >
                  <Wrench className="w-3.5 h-3.5" />
                  Fix Push Login
                </button>
              )}
              <button
                type="button"
                onClick={() => setPasteOpen((v) => !v)}
                className="btn-secondary"
              >
                {pasteOpen ? 'Hide Error Box' : 'Fix Git Error'}
              </button>
              <button
                type="button"
                onClick={() => onNavigate('rules')}
                className="btn-ghost text-app-accent-soft"
              >
                Auto-Switch Rules →
              </button>
            </div>

            {pasteOpen && (
              <form onSubmit={handleDiagnose} className="space-y-2 pt-1">
                <textarea
                  rows={2}
                  value={errText}
                  onChange={(e) => setErrText(e.target.value)}
                  placeholder="Paste the error printed in terminal (e.g. Permission denied, Authentication failed, SSH error)..."
                  className="input font-mono resize-none"
                />
                <div className="flex justify-end">
                  <button type="submit" disabled={analyzing || !errText.trim()} className="btn-primary">
                    {analyzing ? 'Checking...' : "Check What's Wrong"}
                  </button>
                </div>
              </form>
            )}
          </div>
        </div>
      </div>

      {/* Recent Commits + Live Author Integrity Audit */}
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <GitCommitHorizontal className="w-4 h-4 text-app-muted" />
            <span className="text-xs font-semibold text-app-text">Recent Commits &amp; Email Check</span>
            {alertCommitCount > 0 ? (
              <span className="pill-warn">{alertCommitCount} Unpushed Issue{alertCommitCount > 1 ? 's' : ''}</span>
            ) : remoteMismatchIssue && expectedRemoteAcct ? (
              <span className="pill-warn">Repo expects {expectedRemoteAcct}</span>
            ) : (
              commits.length > 0 && <span className="pill-ok">Emails Match</span>
            )}
          </div>
          <div className="flex items-center gap-1.5">
            {unpushedMismatched.length > 0 && (
              <button onClick={fixAllUnpushed} disabled={commitsLoading} className="btn-primary py-1 text-[11px]">
                Fix Unpushed Emails
              </button>
            )}
            <button onClick={() => setBulkOpen(true)} className="btn-secondary py-1 text-[11px]">
              <UserCog className="w-3 h-3" />
              Fix Multiple Commits
            </button>
          </div>
        </div>

        {commitsLoading ? (
          <div className="p-6 text-center text-xs text-app-muted">Scanning commit history...</div>
        ) : commits.length === 0 ? (
          <div className="p-6 text-center text-xs text-app-dim">
            No commits in this repository yet.
          </div>
        ) : (
          <div className="divide-y divide-app-border">
            {commits.map((c) => {
              const mismatch = mismatchedByHash.get(c.hash);
              return (
                <div
                  key={c.hash}
                  className="px-4 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2 hover:bg-app-hover/50 transition-colors"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="pill-accent font-mono">{c.shortHash}</span>
                      <span className="text-xs font-medium text-app-text truncate">{c.subject}</span>
                      {c.isPushed ? (
                        <span className="pill-muted" title="Already pushed to a remote branch">PUSHED</span>
                      ) : (
                        <span className="pill-ok">UNPUSHED</span>
                      )}
                      {mismatch && (
                        <span className="pill-warn" title={`Expected ${mismatch.expectedEmail}`}>
                          <AlertTriangle className="w-2.5 h-2.5" />
                          Mismatch
                        </span>
                      )}
                      {!mismatch && !c.isPushed && isPlaceholderEmail(c.authorEmail) && (
                        <span className="pill-warn" title="Placeholder commit author email">
                          <AlertTriangle className="w-2.5 h-2.5" />
                          Placeholder
                        </span>
                      )}
                    </div>
                    <div className="text-[11px] font-mono text-app-muted mt-0.5 truncate">
                      {c.authorName} &lt;{c.authorEmail}&gt;
                    </div>
                  </div>
                  <div className="flex items-center gap-1 shrink-0">
                    <button
                      onClick={() => {
                        setRewordTarget(c);
                        setNewMessage(c.subject);
                      }}
                      className="btn-ghost py-1 text-[11px]"
                    >
                      <Edit3 className="w-3 h-3" />
                      Edit Message
                    </button>
                    <button
                      onClick={() => {
                        const targetAcc = accounts.find((a) => a.name.toLowerCase() === activeAcctChoice.toLowerCase()) || accounts[0];
                        setReauthorTarget(c);
                        setTargetName(targetAcc?.display_name || targetAcc?.name || c.authorName);
                        setTargetEmail(targetAcc?.email || c.authorEmail);
                      }}
                      className="btn-secondary py-1 px-2.5 text-[11px]"
                    >
                      Change Author
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Git Config Precedence Waterfall & Remotes */}
      <div className="surface overflow-hidden">
        <button
          type="button"
          onClick={() => setAdvancedOpen((v) => !v)}
          className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-app-hover/50 transition-colors"
        >
          <div className="flex items-center gap-2 text-xs font-medium text-app-text">
            {advancedOpen ? <ChevronDown className="w-4 h-4 text-app-muted" /> : <ChevronRight className="w-4 h-4 text-app-muted" />}
            <span>Technical Details: Remotes &amp; Git Settings Order</span>
            <span className="text-[11px] font-normal text-app-dim hidden sm:inline">
              (this folder → folder rule → global)
            </span>
          </div>
          <span className="text-[11px] font-mono text-app-dim shrink-0">
            {waterfall.length} entries · {remotes.length} remote(s)
          </span>
        </button>

        {advancedOpen && (
          <div className="border-t border-app-border p-4 space-y-4">
            {remotes.length > 0 && (
              <div className="space-y-2">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-app-dim">
                  Remotes
                </div>
                <div className="divide-y divide-app-border border border-app-border rounded-md">
                  {remotes.map((r) => (
                    <div key={r.name} className="px-3 py-2.5 flex flex-wrap items-center justify-between gap-2">
                      <div className="min-w-0">
                        <div className="text-xs font-mono text-app-text">
                          {r.name} ({r.protocol.toUpperCase()}) · {r.url}
                        </div>
                      </div>
                      {r.protocol === 'https' && activeAcctChoice && (
                        <button
                          onClick={() =>
                            onApplyFix('switch-remote-ssh', {
                              account: activeAcctChoice,
                              remote: r.name,
                            })
                          }
                          className="btn-secondary py-1 text-[11px]"
                        >
                          Switch Remote to SSH
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div className="space-y-2">
              <div className="text-[11px] font-semibold uppercase tracking-wider text-app-dim">
                Active Git Settings (In Priority Order)
              </div>
              <div className="divide-y divide-app-border border border-app-border rounded-md">
                {waterfall.length === 0 ? (
                  <div className="p-4 text-center text-xs text-app-dim">No config entries found.</div>
                ) : (
                  waterfall.map((w, i) => (
                    <div key={`${w.scope}-${w.key}-${i}`} className="px-3 py-2 flex items-center justify-between gap-2">
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className={w.scope === 'local' ? 'pill-accent' : w.scope === 'includeIf' ? 'pill-ok' : 'pill-muted'}>
                            {w.scope}
                          </span>
                          <span className="text-xs font-mono text-app-text">{w.key}</span>
                          <span className="text-xs font-mono text-app-muted break-all">= {w.value || '""'}</span>
                        </div>
                        <div className="text-[11px] font-mono text-app-dim truncate mt-0.5">
                          {w.origin} {w.overriddenBy ? `• Shadowed by ${w.overriddenBy}` : ''}
                        </div>
                      </div>
                      {(w.scope === 'local' || w.scope === 'global') &&
                        (w.key === 'user.name' || w.key === 'user.email') && (
                          <button
                            onClick={() => onUnsetKey(w.scope, w.key)}
                            className="btn-ghost p-1.5 text-red-500 shrink-0"
                            title={`Unset ${w.scope} ${w.key}`}
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        )}
                    </div>
                  ))
                )}
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Modals for Commits */}
      <Modal
        open={Boolean(rewordTarget)}
        onClose={() => setRewordTarget(null)}
        title={`Edit Commit Message (${rewordTarget?.shortHash || ''})`}
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!rewordTarget) return;
            try {
              await rewordCommit(effectiveRepo, rewordTarget.hash, newMessage.trim());
              setRewordTarget(null);
              await loadCommits(effectiveRepo);
              toast('Commit message updated', 'success');
            } catch (err) {
              toast(String(err), 'error');
            }
          }}
          className="space-y-3"
        >
          {rewordTarget?.isPushed && (
            <div className="p-2.5 rounded-md bg-amber-500/10 border border-amber-500/35 text-[11px] text-amber-300 flex items-start gap-2">
              <AlertTriangle className="w-4 h-4 text-amber-500 shrink-0 mt-0.5" />
              <span>This commit is already pushed. Editing its message rewrites Git history and requires a force push to shared remotes.</span>
            </div>
          )}
          <textarea
            required
            rows={3}
            value={newMessage}
            onChange={(e) => setNewMessage(e.target.value)}
            className="input font-mono"
          />
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setRewordTarget(null)} className="btn-ghost">
              Cancel
            </button>
            <button type="submit" className="btn-primary">
              Save
            </button>
          </div>
        </form>
      </Modal>

      <Modal
        open={Boolean(reauthorTarget)}
        onClose={() => setReauthorTarget(null)}
        title={`Change Commit Author (${reauthorTarget?.shortHash || ''})`}
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!reauthorTarget) return;
            try {
              await reauthorCommit(effectiveRepo, reauthorTarget.hash, targetName.trim(), targetEmail.trim());
              setReauthorTarget(null);
              await loadCommits(effectiveRepo);
              toast('Commit author updated', 'success');
            } catch (err) {
              toast(String(err), 'error');
            }
          }}
          className="space-y-3"
        >
          {reauthorTarget?.isPushed && (
            <div className="p-2.5 rounded-md bg-amber-500/10 border border-amber-500/35 text-[11px] text-amber-300 flex items-start gap-2">
              <AlertTriangle className="w-4 h-4 text-amber-500 shrink-0 mt-0.5" />
              <span>This commit is already pushed. Changing its author rewrites Git history and requires a force push to update the remote.</span>
            </div>
          )}
          <div>
            <label className="field-label">Author Name</label>
            <input required value={targetName} onChange={(e) => setTargetName(e.target.value)} className="input" />
          </div>
          <div>
            <label className="field-label">Author Email</label>
            <input required type="email" value={targetEmail} onChange={(e) => setTargetEmail(e.target.value)} className="input" />
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setReauthorTarget(null)} className="btn-ghost">
              Cancel
            </button>
            <button type="submit" className="btn-primary">
              Apply
            </button>
          </div>
        </form>
      </Modal>

      <Modal open={bulkOpen} onClose={() => setBulkOpen(false)} title="Fix Multiple Commits at Once">
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            const acc = accounts.find((a) => a.name === bulkAcct) || accounts[0];
            if (!acc) return;
            try {
              const res = await bulkReauthor(effectiveRepo, oldEmail.trim(), acc.display_name || acc.name, acc.email, forcePushed);
              toast(`Updated ${res.commitsChanged} commit(s)`, 'success');
              setBulkOpen(false);
              await loadCommits(effectiveRepo);
            } catch (err) {
              toast(String(err), 'error');
            }
          }}
          className="space-y-3"
        >
          <div>
            <label className="field-label">Only Fix This Old Email (leave empty for all commits)</label>
            <input value={oldEmail} onChange={(e) => setOldEmail(e.target.value)} placeholder="your.email@example.com" className="input font-mono" />
          </div>
          <div>
            <label className="field-label">Update To This Account</label>
            <select value={bulkAcct} onChange={(e) => setBulkAcct(e.target.value)} className="select">
              {accounts.map((a) => (
                <option key={a.id} value={a.name}>
                  {a.display_name || a.name} &lt;{a.email}&gt;
                </option>
              ))}
            </select>
          </div>
          <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer">
            <input type="checkbox" checked={forcePushed} onChange={(e) => setForcePushed(e.target.checked)} />
            <span>Also update commits already pushed (requires force push)</span>
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={() => setBulkOpen(false)} className="btn-ghost">
              Cancel
            </button>
            <button type="submit" className="btn-primary">
              Update Commits
            </button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
