import { useMemo, useState } from 'react';
import {
  AlertTriangle,
  Archive,
  ArrowRight,
  CheckCircle2,
  FolderGit2,
  FolderPlus,
  GitCommitHorizontal,
  GitFork,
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

export default function OverviewView({
  accounts = [],
  stats,
  rules = [],
  repos = [],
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
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [rescueOpen, setRescueOpen] = useState(false);
  const [rescueRepo, setRescueRepo] = useState(activeRepoPath || repos[0]?.path || '');
  const [rescueErrorText, setRescueErrorText] = useState('');
  const [diagnosis, setDiagnosis] = useState<RepoConfigInspection | null>(null);

  const warnRepos = useMemo(() => repos.filter((r) => r.hasIssue), [repos]);
  const cleanReposCount = Math.max(0, repos.length - warnRepos.length);
  const visibleRepos = queueFilter === 'warn' ? warnRepos : repos;

  const credIsolated = Boolean(stats?.credentialHelperActive);
  const globalHookOn = Boolean(stats?.globalHookInstalled);
  const defaultAccount = accounts.find((a) => a.is_default) || accounts[0];

  const handleGlobalIsolate = async () => {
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

  const handleQuickFixRepo = async (repo: RepoScanResult) => {
    const fixId = repo.fixId || 'bind-account-https';
    setBusyAction(repo.path);
    try {
      const params: Record<string, string> = {};
      if (repo.expectedAccount) {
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
            {warnRepos.length > 0 ? (
              <span className="pill-warn">
                <AlertTriangle className="w-3 h-3" />
                {warnRepos.length} Project{warnRepos.length > 1 ? 's' : ''} Need Attention
              </span>
            ) : (
              <span className="pill-ok">
                <CheckCircle2 className="w-3 h-3" />
                All {repos.length} Projects Healthy
              </span>
            )}
          </div>
          <p className="text-xs text-app-muted max-w-2xl leading-relaxed">
            Isolate multi-account logins to stop HTTP 403 blocks, prevent wrong-email commits, fix subfolder{' '}
            <code className="font-mono text-app-text">git init</code> mistakes, and sync settings with{' '}
            <code className="font-mono text-app-text">gitm</code> CLI.
          </p>
        </div>

        <div className="flex items-center gap-2 flex-wrap shrink-0">
          <button
            onClick={() => {
              setRescueRepo(activeRepoPath || repos[0]?.path || '');
              setDiagnosis(null);
              setRescueOpen(true);
            }}
            className="btn-primary"
          >
            <Wrench className="w-3.5 h-3.5" />
            Rescue 403 Error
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

      {/* Optional CLI Registration Alert */}
      {showInstaller && (
        <div className="surface p-4 border-app-accent/35 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start gap-2.5">
            <Terminal className="w-4 h-4 text-app-accent-soft shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-app-text">
                Register <code className="font-mono">gitm</code> CLI in PATH
              </div>
              <p className="text-xs text-app-muted mt-0.5">
                Install the command-line companion and desktop shortcuts cleanly without Admin prompts.
              </p>
            </div>
          </div>
          <button onClick={onRunQuickSetup} className="btn-primary shrink-0">
            Install / Repair CLI
          </button>
        </div>
      )}

      {/* Band 1: 3 Live System Safeguards (Readable Plain English) */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-3.5">
        {/* Card 1: Multi-Account Vault */}
        <div className="surface p-4 flex flex-col justify-between gap-3">
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <UserCheck className="w-4 h-4 text-app-accent-soft" />
                Saved Profiles ({accounts.length})
              </span>
              <button
                onClick={() => onNavigate('accounts')}
                className="text-[11px] text-app-accent-soft hover:underline"
              >
                Manage →
              </button>
            </div>
            {accounts.length === 0 ? (
              <p className="text-xs text-app-muted leading-relaxed">
                No Git accounts saved yet. Import profiles from Git config, GitHub CLI, and SSH keys in one click.
              </p>
            ) : (
              <div className="flex flex-wrap gap-1.5">
                {accounts.map((acc) => {
                  const isCurrent =
                    stats?.activeAccount?.toLowerCase() === acc.name.toLowerCase() ||
                    stats?.activeEmail?.toLowerCase() === acc.email.toLowerCase();
                  return (
                    <button
                      key={acc.id}
                      onClick={() => onSwitchGlobal(acc.name)}
                      title={`Click to set ${acc.name} <${acc.email}> globally`}
                      className={`px-2 py-1 rounded text-[11px] font-medium border transition-colors ${
                        isCurrent
                          ? 'bg-app-selected border-app-accent/50 text-app-selected-text'
                          : 'bg-app-input border-app-border text-app-muted hover:text-app-text hover:border-app-border-strong'
                      }`}
                    >
                      {acc.name}
                      {acc.is_default ? ' ★' : ''}
                    </button>
                  );
                })}
              </div>
            )}
          </div>
          <div className="text-[11px] text-app-dim">
            {accounts.length > 0
              ? 'Click any profile above to switch your global identity immediately.'
              : 'Supports GitHub, GitLab, Bitbucket & custom remotes.'}
          </div>
        </div>

        {/* Card 2: HTTP 403 Push Auth Protection */}
        <div className="surface p-4 flex flex-col justify-between gap-3">
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <Lock className="w-4 h-4 text-emerald-500" />
                Push Login Isolation
              </span>
              <span className={credIsolated ? 'pill-ok' : 'pill-warn'}>
                {credIsolated ? 'Isolated' : '403 Risk'}
              </span>
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              {credIsolated
                ? 'Active globally via !gitm credential. Each repository receives its own matching token without Windows Credential collisions.'
                : 'Git still uses shared Windows logins across accounts, which causes HTTP 403 Permission Denied when switching repos.'}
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
                {busyAction === 'isolate-global' ? 'Isolating...' : 'Isolate HTTPS Auth'}
              </button>
            ) : (
              <button onClick={() => onNavigate('accounts')} className="btn-secondary">
                Tokens &amp; SSH Keys →
              </button>
            )}
          </div>
        </div>

        {/* Card 3: Pre-Commit Identity Safety Guard */}
        <div className="surface p-4 flex flex-col justify-between gap-3">
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-sky-500" />
                Wrong-Email Commit Guard
              </span>
              <span className={globalHookOn ? 'pill-ok' : 'pill-muted'}>
                {globalHookOn ? 'Active' : 'Off'}
              </span>
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              {globalHookOn
                ? 'Global pre-commit hook checks user.email before every commit to keep GitHub contribution graphs accurate.'
                : 'Pre-commit safety hook is off. Enable it to block commits with wrong or placeholder emails across all repos.'}
            </p>
          </div>
          <div className="flex items-center justify-between gap-2">
            <button
              onClick={handleToggleGlobalHook}
              disabled={busyAction === 'toggle-hook'}
              className={globalHookOn ? 'btn-secondary' : 'btn-primary'}
            >
              {globalHookOn ? 'Disable Global Guard' : 'Enable Global Guard'}
            </button>
            <button onClick={() => onNavigate('guard')} className="btn-ghost text-[11px]">
              Doctor →
            </button>
          </div>
        </div>
      </div>

      {/* Band 2: Action Queue — Cross-Repository Problems with Direct 1-Click Fix */}
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2.5">
            <ShieldAlert className={`w-4 h-4 ${warnRepos.length > 0 ? 'text-amber-500' : 'text-emerald-500'}`} />
            <div>
              <span className="text-xs font-semibold text-app-text">
                {warnRepos.length > 0
                  ? `Repositories Needing Action (${warnRepos.length} of ${repos.length})`
                  : `All ${repos.length} Repositories Checked Clean`}
              </span>
              <span className="text-[11px] text-app-dim ml-2 hidden sm:inline">
                {cleanReposCount} healthy · {rules.length} folder auto-rule(s)
              </span>
            </div>
          </div>

          <div className="inline-flex p-0.5 rounded-md bg-app-input border border-app-border text-[11px]">
            <button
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
              onClick={() => setQueueFilter('all')}
              className={`px-2.5 py-1 rounded transition-colors ${
                queueFilter === 'all'
                  ? 'bg-app-surface text-app-text font-medium shadow-sm'
                  : 'text-app-muted hover:text-app-text'
              }`}
            >
              All Projects ({repos.length})
            </button>
          </div>
        </div>

        <div className="divide-y divide-app-border max-h-80 overflow-y-auto">
          {visibleRepos.length === 0 ? (
            <div className="p-6 text-center space-y-2">
              <CheckCircle2 className="w-6 h-6 text-emerald-500 mx-auto" />
              <div className="text-xs font-medium text-app-text">
                {repos.length === 0
                  ? 'No local repositories scanned yet. Click Rescan above or open any repository.'
                  : 'Every scanned repository is aligned and isolated!'}
              </div>
              {repos.length > 0 && warnRepos.length === 0 && queueFilter === 'warn' && (
                <button onClick={() => setQueueFilter('all')} className="btn-ghost text-app-accent-soft">
                  View all {repos.length} repositories
                </button>
              )}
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
                        <span className="pill-ok">Healthy</span>
                      )}
                      {repo.accountName && (
                        <span className="pill-muted">{repo.accountName}</span>
                      )}
                    </div>
                    <div className="text-xs text-app-muted truncate">
                      {repo.hasIssue
                        ? repo.issueReason
                        : `${repo.userEmail || 'Configured'} · ${repo.remoteUrl || 'Local repository'}`}
                    </div>
                    <div className="text-[10px] font-mono text-app-dim truncate">{repo.path}</div>
                  </div>

                  <div className="flex items-center gap-2 shrink-0">
                    {repo.hasIssue && repo.fixId && (
                      <button
                        onClick={() => handleQuickFixRepo(repo)}
                        disabled={isFixing}
                        className="btn-primary py-1 text-[11px]"
                      >
                        {isFixing ? 'Fixing...' : repo.fixLabel || 'Fix Issue'}
                      </button>
                    )}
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

      {/* Band 3: Complete Developer Capability Guide (6 Interactive Workflows) */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-app-dim">
            Everything GitMultiverse Solves For You
          </h2>
          <span className="text-[11px] text-app-dim">Desktop + CLI share the same encrypted vault</span>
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
                Fix HTTP 403 Push Blocks
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Stop Windows Credential Manager from pushing with the wrong cached account. Paste any 403 error to fix in 1 click.
            </p>
          </button>

          <button
            onClick={() => onNavigate('accounts')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <KeyRound className="w-4 h-4 text-emerald-500" />
                Encrypted PAT &amp; SSH Vault
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Manage work, client, and personal accounts with AES-256 tokens, Ed25519 SSH keys, and GitHub Device OAuth.
            </p>
          </button>

          <button
            onClick={() => onNavigate('repos')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <FolderPlus className="w-4 h-4 text-sky-500" />
                Smart Clone &amp; Subfolder Guard
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Auto-detect account when cloning URLs and warn or move <code className="font-mono">.git</code> out of subfolders like <code className="font-mono">images/</code>.
            </p>
          </button>

          <button
            onClick={() => onNavigate('workspace')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <GitCommitHorizontal className="w-4 h-4 text-app-accent-soft" />
                Fix Commit Author History
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Rewrite wrong emails or placeholder <code className="font-mono">Your Name</code> commits safely before pushing so contribution graphs stay green.
            </p>
          </button>

          <button
            onClick={() => onNavigate('rules')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <GitFork className="w-4 h-4 text-purple-500" />
                Folder &amp; URL Auto-Switch Rules
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Bind folders like <code className="font-mono">~/Work</code> via <code className="font-mono">includeIf</code> and org patterns so Git chooses the right account automatically.
            </p>
          </button>

          <button
            onClick={() => onNavigate('guard')}
            className="surface p-4 text-left hover:border-app-border-strong hover:bg-app-hover/35 transition-colors space-y-1.5 cursor-pointer"
          >
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <Archive className="w-4 h-4 text-emerald-500" />
                PC Migration &amp; Terminal CLI
              </span>
              <ArrowRight className="w-3.5 h-3.5 text-app-dim" />
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Export encrypted <code className="font-mono">.gmv2</code> vault backups for a new PC and run <code className="font-mono">gitm use</code>, <code className="font-mono">whoami</code> &amp; <code className="font-mono">doctor</code> in terminal.
            </p>
          </button>
        </div>
      </div>

      {/* Interactive Modal: Instant 403 Error Diagnosis & Fix */}
      <Modal
        open={rescueOpen}
        onClose={() => setRescueOpen(false)}
        title="403 Push Rescue & Repository Troubleshooter"
      >
        <form onSubmit={handleDiagnoseSubmit} className="space-y-3.5">
          <div>
            <label className="field-label">Target Repository</label>
            <div className="flex gap-2">
              <select
                value={rescueRepo}
                onChange={(e) => setRescueRepo(e.target.value)}
                className="select font-mono flex-1"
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
          </div>

          <div>
            <label className="field-label">Paste Terminal Error Output (Optional — e.g. HTTP 403)</label>
            <textarea
              rows={3}
              value={rescueErrorText}
              onChange={(e) => setRescueErrorText(e.target.value)}
              placeholder="remote: Permission to PTTABD/repo.git denied to other-user. fatal: unable to access ... The requested URL returned error: 403"
              className="input font-mono resize-none"
            />
          </div>

          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setRescueOpen(false)} className="btn-ghost">
              Close
            </button>
            <button type="submit" disabled={busyAction === 'diagnose'} className="btn-primary">
              <FolderGit2 className="w-3.5 h-3.5" />
              {busyAction === 'diagnose' ? 'Analyzing...' : 'Diagnose & Show Fix'}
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
                    <div className="flex justify-end">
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
