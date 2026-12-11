import {
  FolderOpen,
  ShieldAlert,
  ShieldCheck,
  UserCheck,
  ArrowRight,
  CheckCircle2,
  KeyRound,
  Sparkles,
} from 'lucide-react';
import type { Account, DashboardStats, RepoConfigInspection, RepoScanResult } from '../api/types';

export type NavPage = 'overview' | 'rescue' | 'accounts' | 'repos' | 'commits' | 'system';

interface OverviewViewProps {
  stats: DashboardStats | null;
  accounts: Account[];
  repos: RepoScanResult[];
  inspection: RepoConfigInspection | null;
  showInstaller: boolean;
  onNavigate: (page: NavPage) => void;
  onSelectRepo: (repoPath: string) => void;
  onBrowseRepo: () => void;
  onSwitchProfile: (accountName: string, scope: 'local' | 'global') => Promise<void>;
  onRunQuickSetup: () => Promise<void>;
}

export default function OverviewView({
  stats,
  accounts,
  repos,
  inspection,
  showInstaller,
  onNavigate,
  onSelectRepo,
  onBrowseRepo,
  onSwitchProfile,
  onRunQuickSetup,
}: OverviewViewProps) {
  const issues = inspection?.issues || [];

  return (
    <div className="px-8 py-7 max-w-4xl mx-auto space-y-7">
      {/* Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-app-text tracking-tight">Workspace Overview</h1>
          <p className="text-xs text-app-muted mt-1">
            Manage active Git identities, HTTPS token isolation, and repository auth in one calm place.
          </p>
        </div>
        <div className="flex items-center gap-2.5 shrink-0">
          <button onClick={onBrowseRepo} className="btn-secondary">
            <FolderOpen className="w-3.5 h-3.5 text-app-muted" />
            Open Repository
          </button>
          <button onClick={() => onNavigate('rescue')} className="btn-primary">
            <ShieldAlert className="w-3.5 h-3.5" />
            403 Rescue{issues.length > 0 ? ` (${issues.length})` : ''}
          </button>
        </div>
      </div>

      {/* Optional Portable Setup Notice */}
      {showInstaller && (
        <div className="surface p-4 border-indigo-500/30 bg-indigo-500/5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start gap-3">
            <Sparkles className="w-4 h-4 text-app-accent-hover shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-app-text">Install `gitm` CLI to PATH & Shortcuts</div>
              <p className="text-xs text-app-muted mt-0.5">
                Configure terminal integration cleanly without Administrator prompts.
              </p>
            </div>
          </div>
          <button onClick={onRunQuickSetup} className="btn-primary shrink-0">
            Complete Setup
          </button>
        </div>
      )}

      {/* Active Workspace Summary Card */}
      <div className="surface p-5 space-y-5">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-4 border-b border-app-border">
          <div className="min-w-0">
            <div className="text-[11px] uppercase tracking-wider text-app-dim font-medium">
              Selected Repository
            </div>
            <div className="text-sm font-mono text-app-text truncate mt-1">
              {inspection?.repoPath || 'No local Git repository selected'}
            </div>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            {issues.length > 0 ? (
              <button onClick={() => onNavigate('rescue')} className="pill-warn cursor-pointer py-1 px-2.5">
                <ShieldAlert className="w-3.5 h-3.5" />
                {issues.length} Auth / Config Issue{issues.length > 1 ? 's' : ''}
              </button>
            ) : (
              <span className="pill-ok py-1 px-2.5">
                <ShieldCheck className="w-3.5 h-3.5" />
                Clean & Isolated
              </span>
            )}
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-5">
          <div>
            <div className="text-[11px] text-app-dim">Effective Commit Author</div>
            <div className="text-xs font-medium text-app-text mt-1 truncate">
              {inspection?.effectiveName || stats?.activeAccount || 'Unset'}
            </div>
            <div className="text-[11px] font-mono text-app-muted truncate mt-0.5">
              {inspection?.effectiveEmail || stats?.activeEmail || '—'}
            </div>
          </div>

          <div>
            <div className="text-[11px] text-app-dim">HTTPS Credential Helper</div>
            <div className="flex items-center gap-1.5 mt-1">
              {stats?.credentialHelperActive ||
              inspection?.credentialHelpers.some((h) => h.includes('gitm credential')) ? (
                <span className="pill-ok">!gitm credential active</span>
              ) : (
                <span className="pill-warn">Default OS cache risk</span>
              )}
            </div>
            <div className="text-[11px] font-mono text-app-dim mt-1 truncate">
              {inspection?.effectiveNamespace || 'No repo namespace'}
            </div>
          </div>

          <div>
            <div className="text-[11px] text-app-dim">Vault Readiness</div>
            <div className="text-xs font-medium text-app-text mt-1">
              {accounts.length} Profile{accounts.length === 1 ? '' : 's'}
            </div>
            <div className="text-[11px] text-app-muted mt-0.5">
              {accounts.filter((a) => a.has_token).length} PAT / OAuth • {stats?.totalSSHKeys ?? 0} SSH keys
            </div>
          </div>
        </div>
      </div>

      {/* Quick Profile Switcher */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-app-muted">
            Switch Active Profile
          </h2>
          <button onClick={() => onNavigate('accounts')} className="text-xs text-app-accent-hover hover:underline">
            Manage Vault & PATs →
          </button>
        </div>

        <div className="surface divide-y divide-app-border">
          {accounts.length === 0 ? (
            <div className="p-6 text-center text-xs text-app-muted">
              No accounts yet. Open <strong className="text-app-text">Accounts</strong> to add your GitHub or GitLab profiles.
            </div>
          ) : (
            accounts.map((acc) => (
              <div
                key={acc.id}
                className="px-4 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3 hover:bg-app-hover/50 transition-colors"
              >
                <div className="flex items-center gap-3 min-w-0">
                  <div className="w-8 h-8 rounded-md bg-app-hover border border-app-border-strong flex items-center justify-center text-xs font-semibold text-app-text shrink-0">
                    {(acc.name[0] || '?').toUpperCase()}
                  </div>
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="text-xs font-semibold text-app-text">{acc.name}</span>
                      <span className="pill-muted">{acc.provider}</span>
                      {acc.has_token ? (
                        <span className="pill-ok">PAT Ready</span>
                      ) : (
                        <span className="pill-muted">No PAT</span>
                      )}
                    </div>
                    <div className="text-[11px] font-mono text-app-muted truncate mt-0.5">
                      {acc.display_name || acc.username} &lt;{acc.email}&gt;
                    </div>
                  </div>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  <button
                    onClick={() => onSwitchProfile(acc.name, 'local')}
                    className="btn-secondary py-1.5"
                  >
                    <UserCheck className="w-3.5 h-3.5 text-emerald-400" />
                    Use in Repo
                  </button>
                  <button
                    onClick={() => onSwitchProfile(acc.name, 'global')}
                    className="btn-ghost"
                  >
                    Set Global
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {/* Recent Repositories */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-app-muted">
            Repositories ({repos.length})
          </h2>
          <button onClick={() => onNavigate('repos')} className="text-xs text-app-accent-hover hover:underline">
            Scan / Clone / Init →
          </button>
        </div>

        <div className="surface divide-y divide-app-border">
          {repos.length === 0 ? (
            <div className="p-6 text-center text-xs text-app-muted">
              Click <strong className="text-app-text">Open Repository</strong> above or visit Repositories to scan projects.
            </div>
          ) : (
            repos.slice(0, 6).map((repo) => (
              <button
                key={repo.path}
                onClick={() => {
                  onSelectRepo(repo.path);
                  onNavigate('rescue');
                }}
                className="w-full px-4 py-3 flex items-center justify-between gap-3 text-left hover:bg-app-hover/50 transition-colors"
              >
                <div className="flex items-center gap-3 min-w-0">
                  {repo.hasIssue ? (
                    <ShieldAlert className="w-4 h-4 text-amber-400 shrink-0" />
                  ) : (
                    <CheckCircle2 className="w-4 h-4 text-emerald-400 shrink-0" />
                  )}
                  <div className="min-w-0">
                    <div className="text-xs font-mono text-app-text truncate">{repo.path}</div>
                    <div className="text-[11px] text-app-muted truncate mt-0.5">
                      {repo.userEmail || 'No identity'} {repo.issueReason ? `• ${repo.issueReason}` : ''}
                    </div>
                  </div>
                </div>
                <ArrowRight className="w-3.5 h-3.5 text-app-dim shrink-0" />
              </button>
            ))
          )}
        </div>
      </div>

      <div className="hidden">
        <KeyRound />
      </div>
    </div>
  );
}
