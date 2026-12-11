import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Edit3,
  FolderOpen,
  FolderUp,
  GitCommitHorizontal,
  KeyRound,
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
  listCommits,
  reauthorCommit,
  rewordCommit,
} from '../api';
import type {
  Account,
  CommitInfo,
  DashboardStats,
  MismatchedCommit,
  RepoConfigInspection,
} from '../api/types';
import { useToast } from '../components/Toast';

export type NavPage = 'workspace' | 'accounts' | 'repos' | 'system';

interface WorkspaceViewProps {
  repoPath: string;
  stats: DashboardStats | null;
  accounts: Account[];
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
  const [selectedAcct, setSelectedAcct] = useState(accounts[0]?.name || '');
  const [pasteOpen, setPasteOpen] = useState(false);
  const [errText, setErrText] = useState('');
  const [analyzing, setAnalyzing] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);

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

  useEffect(() => {
    if (!selectedAcct && accounts.length > 0) setSelectedAcct(accounts[0].name);
    if (!bulkAcct && accounts.length > 0) setBulkAcct(accounts[0].name);
  }, [accounts, selectedAcct, bulkAcct]);

  const effectiveRepo = inspection?.repoPath || repoPath || '';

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

  const repoTitle = effectiveRepo
    ? effectiveRepo.split(/[\\/]/).filter(Boolean).pop()
    : 'Select a Project';

  const credIsolated = Boolean(
    stats?.credentialHelperActive ||
      credHelpers.some((h) => h.includes('gitm credential')) ||
      remotes.some((r) => r.authMechanism === 'ssh-identities-only')
  );

  const activeAcctChoice =
    selectedAcct || inspection?.matchedAccount || accounts[0]?.name || '';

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

  const fixAllUnpushed = async () => {
    if (!mismatched.length || !effectiveRepo) return;
    setCommitsLoading(true);
    try {
      const n = await fixMismatchedCommits(
        effectiveRepo,
        mismatched[0].expectedName,
        mismatched[0].expectedEmail,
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

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      {/* Project Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-4 border-b border-app-border">
        <div className="min-w-0">
          <div className="flex items-center gap-2.5 flex-wrap">
            <h1 className="text-lg font-semibold text-app-text tracking-tight truncate">
              {repoTitle}
            </h1>
            {issues.length > 0 ? (
              <span className="pill-warn">
                <ShieldAlert className="w-3 h-3" />
                {issues.length} Issue{issues.length > 1 ? 's' : ''} to Fix
              </span>
            ) : (
              <span className="pill-ok">
                <ShieldCheck className="w-3 h-3" />
                Ready
              </span>
            )}
          </div>
          <div className="text-xs font-mono text-app-muted truncate mt-1">
            {effectiveRepo || 'Choose a local Git folder from Explorer or Open Folder'}
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button onClick={onBrowseRepo} className="btn-secondary">
            <FolderOpen className="w-3.5 h-3.5" />
            Open Project
          </button>
          <button onClick={onRefresh} disabled={loading} className="btn-secondary px-2.5" title="Re-inspect">
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Zero-Accounts Friendly Onboarding Strip */}
      {accounts.length === 0 && (
        <div className="surface p-4 border-app-accent/35 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start gap-3">
            <KeyRound className="w-4 h-4 text-app-accent-soft shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-app-text">No Git accounts saved in GitMultiverse yet</div>
              <p className="text-xs text-app-muted mt-0.5">
                Import your existing Git Config, GitHub CLI (<code className="font-mono">gh</code>), and SSH accounts in one click.
              </p>
            </div>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <button onClick={onImportAccounts} className="btn-primary">
              Auto-Import from PC
            </button>
            <button onClick={() => onNavigate('accounts')} className="btn-secondary">
              Add Manually
            </button>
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
                CLI (<code className="font-mono">gitm</code>) is not yet in system PATH
              </div>
              <p className="text-[11px] text-app-muted mt-0.5">
                Install background CLI helpers and shortcuts cleanly with zero Admin prompts.
              </p>
            </div>
          </div>
          <button onClick={onRunQuickSetup} className="btn-primary shrink-0">
            Install CLI
          </button>
        </div>
      )}

      {/* Wrong Asset Subfolder Warning */}
      {inspection?.wrongFolder?.detected && (
        <div className="surface p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-amber-500/40">
          <div className="flex items-start gap-3">
            <FolderUp className="w-4 h-4 text-amber-500 shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-app-text">
                Git Initialized Inside a Subfolder
              </div>
              <p className="text-xs text-app-muted mt-0.5">{inspection.wrongFolder.reason}</p>
            </div>
          </div>
          <button onClick={() => onApplyFix('move-repo-up')} className="btn-primary shrink-0">
            Move .git to Parent
          </button>
        </div>
      )}

      {/* Actionable Issues (Shown ONLY when present!) */}
      {issues.length > 0 && (
        <div className="space-y-2">
          {issues.map((iss) => (
            <div
              key={iss.id}
              className="surface p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
            >
              <div className="space-y-1 min-w-0">
                <div className="flex items-center gap-2">
                  <span className={iss.severity === 'critical' ? 'pill-err' : 'pill-warn'}>
                    {iss.severity.toUpperCase()}
                  </span>
                  <span className="text-xs font-semibold text-app-text">{iss.title}</span>
                </div>
                <p className="text-xs text-app-muted">{iss.explanation}</p>
              </div>
              <button
                onClick={() => onApplyFix(iss.fixId, iss.params)}
                className="btn-primary shrink-0"
              >
                {iss.fixLabel}
              </button>
            </div>
          ))}
        </div>
      )}

      {/* Core 2-Card Developer Control Panel */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Card 1: Commit Author & Account Switcher */}
        <div className="surface p-4 space-y-3.5">
          <div className="flex items-center justify-between">
            <div className="text-xs font-semibold text-app-text flex items-center gap-2">
              <UserCheck className="w-4 h-4 text-app-accent-soft" />
              Commit Identity
            </div>
            <button onClick={() => onNavigate('accounts')} className="text-[11px] text-app-accent-soft hover:underline">
              Manage Accounts →
            </button>
          </div>

          <div className="p-3 rounded-md bg-app-input border border-app-border">
            <div className="text-[11px] text-app-dim">Currently committing as</div>
            <div className="text-xs font-semibold text-app-text mt-0.5 truncate">
              {inspection?.effectiveName || stats?.activeAccount || 'Not configured'}
            </div>
            <div className="text-[11px] font-mono text-app-muted truncate">
              {inspection?.effectiveEmail || stats?.activeEmail || '—'}
            </div>
          </div>

          {accounts.length > 0 && (
            <div className="flex flex-wrap items-center gap-2">
              <select
                value={activeAcctChoice}
                onChange={(e) => setSelectedAcct(e.target.value)}
                className="select flex-1 min-w-[140px]"
              >
                {accounts.map((a) => (
                  <option key={a.id} value={a.name}>
                    {a.name} ({a.email})
                  </option>
                ))}
              </select>
              <button
                onClick={() => activeAcctChoice && onSwitchProfile(activeAcctChoice, 'local')}
                className="btn-primary"
              >
                Use in Project
              </button>
              <button
                onClick={() => activeAcctChoice && onSwitchProfile(activeAcctChoice, 'global')}
                className="btn-secondary"
              >
                Set Global
              </button>
            </div>
          )}
        </div>

        {/* Card 2: Push Authorization & 403 Rescue */}
        <div className="surface p-4 space-y-3.5 flex flex-col justify-between">
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-emerald-500" />
                Push Authorization
              </div>
              <span className={credIsolated ? 'pill-ok' : 'pill-warn'}>
                {credIsolated ? 'Isolated' : 'Shared OS Cache'}
              </span>
            </div>

            <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
              <div className="text-xs font-medium text-app-text">
                {credIsolated
                  ? 'Push credentials are isolated for this project.'
                  : 'Push may hit 403 Permission Denied when switching accounts.'}
              </div>
              <div className="text-[11px] text-app-muted">
                {remotes.length > 0
                  ? `Remote: ${remotes[0].protocol.toUpperCase()} · ${remotes[0].owner ? `@${remotes[0].owner}` : remotes[0].host}`
                  : 'No Git remote configured yet.'}
              </div>
            </div>
          </div>

          <div className="space-y-2">
            <div className="flex items-center gap-2 flex-wrap">
              {!credIsolated && accounts.length > 0 && activeAcctChoice && (
                <button
                  onClick={() =>
                    onApplyFix('bind-account-https', {
                      account: activeAcctChoice,
                      clearCached: 'true',
                    })
                  }
                  className="btn-primary"
                >
                  <Wrench className="w-3.5 h-3.5" />
                  Isolate Push Auth
                </button>
              )}
              <button
                type="button"
                onClick={() => setPasteOpen((v) => !v)}
                className="btn-secondary"
              >
                {pasteOpen ? 'Hide Error Box' : 'Paste 403 Terminal Error'}
              </button>
            </div>

            {pasteOpen && (
              <form onSubmit={handleDiagnose} className="space-y-2 pt-1">
                <textarea
                  rows={2}
                  value={errText}
                  onChange={(e) => setErrText(e.target.value)}
                  placeholder="Paste Git 403 error message here..."
                  className="input font-mono resize-none"
                />
                <div className="flex justify-end">
                  <button type="submit" disabled={analyzing || !errText.trim()} className="btn-primary">
                    {analyzing ? 'Diagnosing...' : 'Diagnose Error'}
                  </button>
                </div>
              </form>
            )}
          </div>
        </div>
      </div>

      {/* Recent Commits Section (No separate Commits tab needed!) */}
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <GitCommitHorizontal className="w-4 h-4 text-app-muted" />
            <span className="text-xs font-semibold text-app-text">Recent Commits</span>
            {mismatched.length > 0 && (
              <span className="pill-warn">{mismatched.length} Author Mismatch</span>
            )}
          </div>
          <div className="flex items-center gap-1.5">
            {mismatched.length > 0 && (
              <button onClick={fixAllUnpushed} disabled={commitsLoading} className="btn-primary py-1 text-[11px]">
                Fix Unpushed Authors
              </button>
            )}
            <button onClick={() => setBulkOpen(true)} className="btn-secondary py-1 text-[11px]">
              <UserCog className="w-3 h-3" />
              Bulk Reauthor
            </button>
          </div>
        </div>

        {commitsLoading ? (
          <div className="p-6 text-center text-xs text-app-muted">Loading commit history...</div>
        ) : commits.length === 0 ? (
          <div className="p-6 text-center text-xs text-app-dim">
            No commits in this directory yet.
          </div>
        ) : (
          <div className="divide-y divide-app-border">
            {commits.map((c) => (
              <div
                key={c.hash}
                className="px-4 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2 hover:bg-app-hover/50 transition-colors"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="pill-accent font-mono">{c.shortHash}</span>
                    <span className="text-xs font-medium text-app-text truncate">{c.subject}</span>
                    {!c.isPushed && <span className="pill-ok">UNPUSHED</span>}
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
                    Reword
                  </button>
                  <button
                    onClick={() => {
                      setReauthorTarget(c);
                      setTargetName(accounts[0]?.display_name || accounts[0]?.name || c.authorName);
                      setTargetEmail(accounts[0]?.email || c.authorEmail);
                    }}
                    className="btn-secondary py-1 px-2.5 text-[11px]"
                  >
                    Reauthor
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Collapsible Technical Details (Progressive Disclosure!) */}
      <div className="surface overflow-hidden">
        <button
          type="button"
          onClick={() => setAdvancedOpen((v) => !v)}
          className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-app-hover/50 transition-colors"
        >
          <div className="flex items-center gap-2 text-xs font-medium text-app-muted">
            {advancedOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronRight className="w-4 h-4" />}
            <span>Technical Details (Git Config Precedence &amp; Remotes)</span>
          </div>
          <span className="text-[11px] font-mono text-app-dim">
            {waterfall.length} rules · {remotes.length} remote(s)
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
                          Switch to SSH Alias
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div className="space-y-2">
              <div className="text-[11px] font-semibold uppercase tracking-wider text-app-dim">
                Git Config Precedence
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
        title={`Reword ${rewordTarget?.shortHash || ''}`}
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!rewordTarget) return;
            await rewordCommit(effectiveRepo, rewordTarget.hash, newMessage.trim());
            setRewordTarget(null);
            await loadCommits(effectiveRepo);
            toast('Commit message updated', 'success');
          }}
          className="space-y-3"
        >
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
        title={`Reauthor ${reauthorTarget?.shortHash || ''}`}
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!reauthorTarget) return;
            await reauthorCommit(effectiveRepo, reauthorTarget.hash, targetName.trim(), targetEmail.trim());
            setReauthorTarget(null);
            await loadCommits(effectiveRepo);
            toast('Commit author updated', 'success');
          }}
          className="space-y-3"
        >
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

      <Modal open={bulkOpen} onClose={() => setBulkOpen(false)} title="Bulk Reauthor Commits">
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            const acc = accounts.find((a) => a.name === bulkAcct) || accounts[0];
            if (!acc) return;
            const res = await bulkReauthor(effectiveRepo, oldEmail.trim(), acc.display_name || acc.name, acc.email, forcePushed);
            toast(`Reauthored ${res.commitsChanged} commit(s)`, 'success');
            setBulkOpen(false);
            await loadCommits(effectiveRepo);
          }}
          className="space-y-3"
        >
          <div>
            <label className="field-label">Old Email Filter (leave empty for all commits)</label>
            <input value={oldEmail} onChange={(e) => setOldEmail(e.target.value)} placeholder="your.email@example.com" className="input font-mono" />
          </div>
          <div>
            <label className="field-label">Target Profile</label>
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
            <span>Include pushed commits (requires force push)</span>
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={() => setBulkOpen(false)} className="btn-ghost">
              Cancel
            </button>
            <button type="submit" className="btn-primary">
              Rewrite Commits
            </button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
