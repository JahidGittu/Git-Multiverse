import {
  FolderOpen,
  ShieldAlert,
  ShieldCheck,
  UserCheck,
  ArrowRight,
  CheckCircle2,
  DownloadCloud,
  GitCommitHorizontal,
  KeyRound,
  Sparkles,
  Wrench,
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
  onOpenClone?: () => void;
  onSelectRepo: (repoPath: string) => void;
  onBrowseRepo: () => void;
  onSwitchProfile: (accountName: string, scope: 'local' | 'global') => Promise<void>;
  onRunQuickSetup: () => Promise<void>;
}

export default function OverviewView({
  stats,
  accounts = [],
  repos = [],
  inspection,
  showInstaller,
  onNavigate,
  onOpenClone,
  onSelectRepo,
  onBrowseRepo,
  onSwitchProfile,
  onRunQuickSetup,
}: OverviewViewProps) {
  const issues = inspection?.issues || [];
  const credActive = Boolean(
    stats?.credentialHelperActive ||
      inspection?.credentialHelpers.some((h) => h.includes('gitm credential'))
  );

  return (
    <div className="px-6 py-5 max-w-6xl mx-auto space-y-5">
      {/* Workbench Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-1 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">Workspace Overview</h1>
          <p className="text-xs text-app-muted mt-0.5 mb-3">
            Active Git identity telemetry, credential isolation status, and quick repository context switching.
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0 pb-3 sm:pb-0">
          <button onClick={onBrowseRepo} className="btn-secondary">
            <FolderOpen className="w-3.5 h-3.5 text-app-muted" />
            Open Folder
          </button>
          <button onClick={() => onNavigate('rescue')} className="btn-primary">
            <ShieldAlert className="w-3.5 h-3.5" />
            403 Rescue{issues.length > 0 ? ` (${issues.length})` : ''}
          </button>
        </div>
      </div>

      {/* Optional Portable Setup Notice */}
      {showInstaller && (
        <div className="surface p-3.5 border-[#3794FF]/40 bg-[#04395E]/35 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start gap-2.5">
            <Sparkles className="w-4 h-4 text-[#75BEFF] shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-app-text">
                Install <code className="font-mono">gitm</code> CLI to PATH &amp; Desktop Shortcuts
              </div>
              <p className="text-[11px] text-app-muted mt-0.5">
                Configure terminal integration and system uninstaller cleanly without Administrator prompts.
              </p>
            </div>
          </div>
          <button onClick={onRunQuickSetup} className="btn-primary shrink-0">
            Complete Setup
          </button>
        </div>
      )}

      {/* Developer Quick Actions Bar */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <button
          onClick={() => (onOpenClone ? onOpenClone() : onNavigate('repos'))}
          className="surface p-3.5 text-left hover:bg-app-hover hover:border-[#3794FF]/50 transition-colors group"
        >
          <div className="flex items-center justify-between">
            <DownloadCloud className="w-4 h-4 text-[#75BEFF]" />
            <ArrowRight className="w-3.5 h-3.5 text-app-dim group-hover:text-app-text" />
          </div>
          <div className="text-xs font-semibold text-app-text mt-2">Smart Clone &amp; Init</div>
          <div className="text-[11px] text-app-muted mt-0.5">Auto-bind right profile &amp; root</div>
        </button>

        <button
          onClick={() => onNavigate('rescue')}
          className="surface p-3.5 text-left hover:bg-app-hover hover:border-amber-400/50 transition-colors group"
        >
          <div className="flex items-center justify-between">
            <ShieldAlert className="w-4 h-4 text-amber-400" />
            <ArrowRight className="w-3.5 h-3.5 text-app-dim group-hover:text-app-text" />
          </div>
          <div className="text-xs font-semibold text-app-text mt-2">403 Push Rescue</div>
          <div className="text-[11px] text-app-muted mt-0.5">Fix denied push &amp; OS cred leaks</div>
        </button>

        <button
          onClick={() => onNavigate('accounts')}
          className="surface p-3.5 text-left hover:bg-app-hover hover:border-emerald-400/50 transition-colors group"
        >
          <div className="flex items-center justify-between">
            <KeyRound className="w-4 h-4 text-emerald-400" />
            <ArrowRight className="w-3.5 h-3.5 text-app-dim group-hover:text-app-text" />
          </div>
          <div className="text-xs font-semibold text-app-text mt-2">Accounts &amp; Tokens</div>
          <div className="text-[11px] text-app-muted mt-0.5">Manage GitHub/GitLab PAT &amp; SSH</div>
        </button>

        <button
          onClick={() => onNavigate('commits')}
          className="surface p-3.5 text-left hover:bg-app-hover hover:border-sky-400/50 transition-colors group"
        >
          <div className="flex items-center justify-between">
            <GitCommitHorizontal className="w-4 h-4 text-sky-400" />
            <ArrowRight className="w-3.5 h-3.5 text-app-dim group-hover:text-app-text" />
          </div>
          <div className="text-xs font-semibold text-app-text mt-2">Fix Commit Authors</div>
          <div className="text-[11px] text-app-muted mt-0.5">Audit &amp; rewrite mismatched emails</div>
        </button>
      </div>

      {/* Active Workspace Summary Card */}
      <div className="surface p-4 space-y-4">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
          <div className="min-w-0">
            <div className="text-[10px] uppercase tracking-wider text-app-dim font-semibold">
              Selected Repository Context
            </div>
            <div className="text-xs font-mono text-app-text truncate mt-1">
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
                Clean &amp; Isolated
              </span>
            )}
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div className="bg-app-input border border-app-border rounded-md p-3">
            <div className="text-[10px] uppercase tracking-wider text-app-dim font-semibold">
              Effective Commit Author
            </div>
            <div className="text-xs font-semibold text-app-text mt-1 truncate">
              {inspection?.effectiveName || stats?.activeAccount || 'Unset'}
            </div>
            <div className="text-[11px] font-mono text-app-muted truncate mt-0.5">
              {inspection?.effectiveEmail || stats?.activeEmail || '—'}
            </div>
          </div>

          <div className="bg-app-input border border-app-border rounded-md p-3">
            <div className="text-[10px] uppercase tracking-wider text-app-dim font-semibold">
              HTTPS Credential Helper
            </div>
            <div className="flex items-center justify-between gap-2 mt-1">
              {credActive ? (
                <span className="pill-ok">!gitm credential active</span>
              ) : (
                <span className="pill-warn">Default OS cache risk</span>
              )}
              {!credActive && (
                <button
                  onClick={() => onNavigate('rescue')}
                  className="text-[11px] text-[#75BEFF] hover:underline flex items-center gap-1 shrink-0"
                >
                  <Wrench className="w-3 h-3" />
                  Inspect
                </button>
              )}
            </div>
            <div className="text-[11px] font-mono text-app-dim mt-1 truncate">
              {inspection?.effectiveNamespace || 'No repo namespace'}
            </div>
          </div>

          <div className="bg-app-input border border-app-border rounded-md p-3">
            <div className="text-[10px] uppercase tracking-wider text-app-dim font-semibold">
              Vault &amp; Auth Readiness
            </div>
            <div className="text-xs font-semibold text-app-text mt-1">
              {accounts.length} Profile{accounts.length === 1 ? '' : 's'} Configured
            </div>
            <div className="text-[11px] text-app-muted mt-0.5">
              {accounts.filter((a) => a.has_token).length} PAT / OAuth • {stats?.totalSSHKeys ?? 0} SSH key(s)
            </div>
          </div>
        </div>
      </div>

      {/* 2-Column Balanced Workbench Split: Profiles + Repositories */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5 items-start">
        {/* Quick Profile Switcher */}
        <div className="space-y-2.5">
          <div className="flex items-center justify-between">
            <h2 className="text-[11px] font-semibold uppercase tracking-wider text-app-muted">
              Switch Active Profile ({accounts.length})
            </h2>
            <button onClick={() => onNavigate('accounts')} className="text-xs text-[#75BEFF] hover:underline">
              Manage Vault →
            </button>
          </div>

          <div className="surface divide-y divide-app-border">
            {accounts.length === 0 ? (
              <div className="p-6 text-center text-xs text-app-muted">
                No accounts yet. Open <strong className="text-app-text">Accounts</strong> to add profiles.
              </div>
            ) : (
              accounts.map((acc) => (
                <div
                  key={acc.id}
                  className="px-3.5 py-2.5 flex items-center justify-between gap-2.5 hover:bg-app-hover transition-colors"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <div className="w-7 h-7 rounded bg-app-input border border-app-border-strong flex items-center justify-center text-xs font-semibold text-[#75BEFF] shrink-0">
                      {(acc.name[0] || '?').toUpperCase()}
                    </div>
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5 flex-wrap">
                        <span className="text-xs font-semibold text-app-text truncate">{acc.name}</span>
                        <span className="pill-muted">{acc.provider}</span>
                        {acc.has_token ? (
                          <span className="pill-ok">PAT</span>
                        ) : (
                          <span className="pill-muted">No PAT</span>
                        )}
                      </div>
                      <div className="text-[11px] font-mono text-app-muted truncate mt-0.5">
                        {acc.display_name || acc.username} &lt;{acc.email}&gt;
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center gap-1 shrink-0">
                    <button
                      onClick={() => onSwitchProfile(acc.name, 'local')}
                      className="btn-secondary py-1 px-2.5 text-[11px]"
                      title="Apply profile to active repository"
                    >
                      <UserCheck className="w-3 h-3 text-emerald-400" />
                      Use Repo
                    </button>
                    <button
                      onClick={() => onSwitchProfile(acc.name, 'global')}
                      className="btn-ghost py-1 px-2 text-[11px]"
                      title="Set as global identity"
                    >
                      Global
                    </button>
                  </div>
                </div>
              ))
            )}
          </div>
        </div>

        {/* Discovered Repositories */}
        <div className="space-y-2.5">
          <div className="flex items-center justify-between">
            <h2 className="text-[11px] font-semibold uppercase tracking-wider text-app-muted">
              Local Repositories ({repos.length})
            </h2>
            <button onClick={() => onNavigate('repos')} className="text-xs text-[#75BEFF] hover:underline">
              Scan / Clone / Init →
            </button>
          </div>

          <div className="surface divide-y divide-app-border">
            {repos.length === 0 ? (
              <div className="p-6 text-center text-xs text-app-muted">
                Click <strong className="text-app-text">Open Folder</strong> or visit Repositories to scan projects.
              </div>
            ) : (
              repos.slice(0, 8).map((repo) => (
                <button
                  key={repo.path}
                  onClick={() => {
                    onSelectRepo(repo.path);
                    onNavigate('rescue');
                  }}
                  className="w-full px-3.5 py-2.5 flex items-center justify-between gap-2.5 text-left hover:bg-app-hover transition-colors"
                >
                  <div className="flex items-center gap-2.5 min-w-0">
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
      </div>
    </div>
  );
}
