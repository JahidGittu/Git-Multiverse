import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArrowLeftRight,
  Check,
  Code2,
  Copy,
  Edit3,
  ExternalLink,
  FolderOpen,
  GitCommitHorizontal,
  KeyRound,
  Loader2,
  Lock,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Terminal,
  Trash2,
  UserCheck,
  UserCog,
  Wrench,
} from 'lucide-react';
import Modal from '../components/Modal';
import ConfirmModal from '../components/ConfirmModal';
import ConfigPreviewModal from '../components/ConfigPreviewModal';
import StatusPill from '../components/StatusPill';
import {
  applyRescueFix,
  bulkReauthor,
  clearRepoIndexLock,
  findMismatchedCommits,
  fixMismatchedCommits,
  getCommitFullMessage,
  inspectRepoSafety,
  installHook,
  listCommits,
  openInEditor,
  openInFileExplorer,
  openInTerminal,
  previewConfigAction,
  removeHook,
  reauthorCommit,
  rewordCommit,
  scrubRepoUnpushedFile,
  testRepoAuth,
  toggleRepoSSHSigning,
} from '../api';
import type {
  Account,
  CommitInfo,
  ConfigPreviewResult,
  DashboardStats,
  DirectoryRule,
  MismatchedCommit,
  RepoAuthTestResult,
  RepoConfigInspection,
  RepoSafetyReport,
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
  onOpenAccounts: () => void;
  onOpenRules: () => void;
  onOpenCloneModal: () => void;
  onOpenDiagnose: (errText?: string) => void;
  onBrowseRepo: () => void;
  onRefresh: () => void;
  onSwitchProfile: (accountName: string, scope: 'local' | 'global' | 'dir') => Promise<void>;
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
  onNavigate,
  onOpenAccounts,
  onOpenRules,
  onOpenCloneModal,
  onOpenDiagnose,
  onBrowseRepo,
  onRefresh,
  onSwitchProfile,
  onApplyFix,
  onUnsetKey,
  onImportAccounts,
}: WorkspaceViewProps) {
  const { toast } = useToast();
  const [subTab, setSubTab] = useState<'identity' | 'commits' | 'config'>('identity');
  const [selectedAcct, setSelectedAcct] = useState('');
  const [copiedPath, setCopiedPath] = useState(false);
  const [busyAction, setBusyAction] = useState('');
  const [authTesting, setAuthTesting] = useState(false);
  const [authTestRes, setAuthTestRes] = useState<RepoAuthTestResult | null>(null);
  const [safetyTesting, setSafetyTesting] = useState(false);
  const [safetyRes, setSafetyRes] = useState<RepoSafetyReport | null>(null);
  const [previewReq, setPreviewReq] = useState<{
    preview: ConfigPreviewResult;
    onApply: () => Promise<void>;
  } | null>(null);
  const [confirmUnset, setConfirmUnset] = useState<{ scope: string; key: string } | null>(null);
  const [confirmUnpushedOpen, setConfirmUnpushedOpen] = useState(false);

  // Commits state
  const [commits, setCommits] = useState<CommitInfo[]>([]);
  const [mismatched, setMismatched] = useState<MismatchedCommit[]>([]);
  const [commitsLoading, setCommitsLoading] = useState(false);
  const [showPushedHistoryTools, setShowPushedHistoryTools] = useState(false);
  const [rewordTarget, setRewordTarget] = useState<CommitInfo | null>(null);
  const [newMessage, setNewMessage] = useState('');
  const [reauthorTarget, setReauthorTarget] = useState<CommitInfo | null>(null);
  const [targetName, setTargetName] = useState('');
  const [targetEmail, setTargetEmail] = useState('');
  const [bulkOpen, setBulkOpen] = useState(false);
  const [oldEmail, setOldEmail] = useState('');
  const [rewriteAllAuthors, setRewriteAllAuthors] = useState(false);
  const [bulkAcct, setBulkAcct] = useState(accounts[0]?.name || '');
  const [forcePushed, setForcePushed] = useState(false);
  const [forcePushTip, setForcePushTip] = useState('');

  const effectiveRepo = inspection?.repoPath || repoPath || '';

  useEffect(() => {
    setSelectedAcct('');
    setAuthTestRes(null);
    setSafetyRes(null);
    setForcePushTip('');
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
      const list = await listCommits(target, 20);
      setCommits(list);
      try {
        setMismatched(await findMismatchedCommits(target, 30));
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

  const primaryRemote = remotes[0];
  const isSSHRemote = primaryRemote?.protocol === 'ssh';
  const credIsolated = Boolean(
    stats?.credentialHelperActive ||
      credHelpers.some((h) => h.includes('gitm credential')) ||
      remotes.some((r) => r.authMechanism === 'ssh-identities-only')
  );
  const pushAuthReady = credIsolated || isSSHRemote;

  const globalHookOn = Boolean(inspection?.globalHookInstalled || stats?.globalHookInstalled);
  const repoHookOn = Boolean(inspection?.hooksInstalled);
  const sshSigningOn = useMemo(() => {
    const gpgSign = waterfall.find((w) => w.key.toLowerCase() === 'commit.gpgsign' && !w.overriddenBy);
    const gpgFmt = waterfall.find((w) => w.key.toLowerCase() === 'gpg.format' && !w.overriddenBy);
    return (
      gpgSign?.value?.toLowerCase() === 'true' &&
      gpgFmt?.value?.toLowerCase() === 'ssh'
    );
  }, [waterfall]);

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
    if (!activeEntry) return 'Global';
    if (activeEntry.scope === 'local') return 'This Repo';
    if (activeEntry.scope === 'includeIf') return 'Folder Rule';
    return 'Global';
  }, [waterfall]);

  const overriddenEntries = useMemo(
    () => waterfall.filter((w) => Boolean(w.overriddenBy)),
    [waterfall]
  );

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
    selectedAcct || inspection?.activeAccount || inspection?.matchedAccount || accounts[0]?.name || '';
  const activeAcctObj = accounts.find(
    (a) => a.name.toLowerCase() === activeAcctChoice.toLowerCase()
  );

  const expectedRemoteAcct =
    remotes.find((r) => r.expectedAccount)?.expectedAccount || inspection?.matchedAccount || '';

  const previewAndRun = async (
    actionKey: string,
    kind: string,
    acctName: string,
    scope: string,
    execFn: () => Promise<void>
  ) => {
    setBusyAction(actionKey);
    try {
      const p = await previewConfigAction(effectiveRepo, kind, acctName, scope);
      setPreviewReq({ preview: p, onApply: execFn });
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyAction('');
    }
  };

  const fixAllUnpushed = async () => {
    if (!unpushedMismatched.length || !effectiveRepo) return;
    setCommitsLoading(true);
    try {
      const expectedAcct = expectedRemoteAcct
        ? accounts.find((a) => a.name.toLowerCase() === expectedRemoteAcct.toLowerCase())
        : undefined;
      const targetFixName = expectedAcct
        ? expectedAcct.display_name || expectedAcct.name
        : unpushedMismatched[0].expectedName;
      const targetFixEmail = expectedAcct ? expectedAcct.email : unpushedMismatched[0].expectedEmail;
      const n = await fixMismatchedCommits(effectiveRepo, targetFixName, targetFixEmail, 30);
      setConfirmUnpushedOpen(false);
      await loadCommits(effectiveRepo);
      toast(`Fixed author on ${n} unpushed commit(s)`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setCommitsLoading(false);
    }
  };

  const closeBulkModal = () => {
    setBulkOpen(false);
    setForcePushed(false);
    setRewriteAllAuthors(false);
    setOldEmail('');
  };

  const bulkTargetEmailMatchedCount = useMemo(() => {
    if (rewriteAllAuthors) return commits.length;
    const oe = oldEmail.trim().toLowerCase();
    if (!oe) return 0;
    return commits.filter((c) => c.authorEmail.toLowerCase() === oe).length;
  }, [commits, oldEmail, rewriteAllAuthors]);

  if (!effectiveRepo) {
    return (
      <div className="px-6 py-12 max-w-3xl mx-auto">
        <div className="surface p-8 text-center space-y-4">
          <FolderOpen className="w-10 h-10 text-app-accent-soft mx-auto" />
          <div className="space-y-1">
            <h1 className="text-base font-semibold text-app-text">No Project Selected</h1>
            <p className="text-xs text-app-muted max-w-md mx-auto leading-relaxed">
              Click any project in the Projects sidebar on the left, browse for a folder, or clone a new repository.
            </p>
          </div>
          <div className="flex items-center justify-center gap-2.5 flex-wrap">
            <button type="button" onClick={onBrowseRepo} className="btn-primary">
              <FolderOpen className="w-3.5 h-3.5" /> Open Project Folder
            </button>
            <button type="button" onClick={onOpenCloneModal} className="btn-secondary">
              Clone or Init Repository
            </button>
            <button type="button" onClick={() => onNavigate('overview')} className="btn-ghost">
              ← Overview
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      {/* Contextual Header + Developer Bridges */}
      <div className="space-y-3 pb-3.5 border-b border-app-border">
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
          <div className="min-w-0 space-y-1">
            <button
              type="button"
              onClick={() => onNavigate('overview')}
              className="text-xs font-medium text-app-accent-soft hover:underline inline-block"
            >
              ← Back to Overview
            </button>
            <div className="flex items-center gap-2 flex-wrap">
              <h1 className="text-lg font-semibold text-app-text tracking-tight truncate">
                {repoTitle}
              </h1>
              {issues.length > 0 ? (
                <StatusPill
                  tone="warn"
                  label={`${issues.length} Issue${issues.length > 1 ? 's' : ''}`}
                />
              ) : (
                <StatusPill tone="ok" label="Healthy" />
              )}
              {matchedDirRule && (
                <StatusPill
                  tone="info"
                  withIcon={false}
                  label={`Folder Rule: ${matchedDirRule.accountName}`}
                  title={matchedDirRule.directory}
                />
              )}
            </div>
            <div className="flex items-center gap-2 text-xs font-mono text-app-muted">
              <span className="truncate">{effectiveRepo}</span>
              <button
                type="button"
                aria-label="Copy repository path"
                title="Copy path"
                onClick={() => {
                  void navigator.clipboard?.writeText(effectiveRepo);
                  setCopiedPath(true);
                  window.setTimeout(() => setCopiedPath(false), 1400);
                }}
                className="text-app-dim hover:text-app-text p-0.5 rounded shrink-0"
              >
                {copiedPath ? <Check className="w-3.5 h-3.5 text-app-ok" /> : <Copy className="w-3.5 h-3.5" />}
              </button>
            </div>
          </div>

          <div className="flex items-center gap-1.5 flex-wrap shrink-0">
            <button
              type="button"
              onClick={() => openInEditor(effectiveRepo).catch((err) => toast(String(err), 'error'))}
              className="btn-primary"
              title="Open project in VS Code / IDE"
            >
              <Code2 className="w-3.5 h-3.5" />
              VS Code
            </button>
            <button
              type="button"
              onClick={() => openInTerminal(effectiveRepo).catch((err) => toast(String(err), 'error'))}
              className="btn-secondary"
              title="Open interactive Terminal in this folder"
            >
              <Terminal className="w-3.5 h-3.5" />
              Terminal
            </button>
            <button
              type="button"
              onClick={() =>
                openInFileExplorer(effectiveRepo).catch((err) => toast(String(err), 'error'))
              }
              className="btn-secondary"
              title="Open folder externally in OS File Explorer"
            >
              <ExternalLink className="w-3.5 h-3.5" />
              Open Folder
            </button>
            <button type="button" onClick={onBrowseRepo} className="btn-ghost" title="Inspect a different project">
              Switch
            </button>
            <button
              type="button"
              aria-label="Re-inspect repository"
              onClick={onRefresh}
              disabled={loading}
              className="btn-secondary px-2.5"
              title="Re-inspect repository"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </div>

        {/* 3-Layer Mental Model Strip + Sub-Tabs (kept strictly single-line at desktop widths) */}
        <div className="flex flex-col gap-2 pt-1">
          <div className="flex items-center gap-1 bg-app-surface p-1 rounded-lg border border-app-border w-fit overflow-x-auto max-w-full">
            {(
              [
                ['identity', 'Identity & Auth'],
                ['commits', `Commit History${alertCommitCount > 0 ? ` (${alertCommitCount})` : ''}`],
                ['config', `Remotes & Config (${waterfall.length})`],
              ] as const
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                onClick={() => setSubTab(id)}
                className={`px-3 py-1 rounded text-xs font-medium whitespace-nowrap transition-colors ${
                  subTab === id
                    ? 'bg-app-selected text-app-selected-text'
                    : 'text-app-muted hover:text-app-text'
                }`}
              >
                {label}
              </button>
            ))}
          </div>

          <div className="flex items-center gap-1.5 flex-wrap text-xs">
            <StatusPill
              tone="muted"
              withIcon={false}
              label={`Author: ${inspection?.effectiveEmail || 'Unset'}`}
            />
            <StatusPill
              tone={pushAuthReady ? 'ok' : 'warn'}
              withIcon={false}
              label={`Push: ${isSSHRemote ? 'SSH' : credIsolated ? 'Per-Repo PAT' : 'OS Cached'}`}
            />
            <StatusPill tone="info" withIcon={false} label={`Scope: ${emailScopeLabel}`} />
          </div>
        </div>
      </div>

      {/* Actionable Problem Cards */}
      {issues.length > 0 && (
        <div className="space-y-2">
          {issues.map((iss) => (
            <div
              key={iss.id}
              className="surface p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-app-warn/40"
            >
              <div className="space-y-0.5 min-w-0">
                <div className="flex items-center gap-2 flex-wrap">
                  <StatusPill
                    tone={iss.severity === 'critical' ? 'critical' : 'warn'}
                    label={iss.severity === 'critical' ? 'Critical' : 'Warning'}
                  />
                  <span className="text-xs font-semibold text-app-text">{iss.title}</span>
                </div>
                <p className="text-xs text-app-muted">{iss.explanation}</p>
              </div>
              <div className="flex items-center gap-2 shrink-0 flex-wrap">
                {iss.secondaryFixId && (
                  <button
                    type="button"
                    onClick={() => onApplyFix(iss.secondaryFixId!, iss.params)}
                    className="btn-secondary py-1"
                  >
                    {iss.secondaryFixLabel || 'Keep Current'}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => onApplyFix(iss.fixId, iss.params)}
                  className="btn-primary shrink-0"
                >
                  {iss.fixId === 'move-repo-up' ? 'Move .git to Parent' : iss.fixLabel}
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {/* SUB-TAB 1: IDENTITY & AUTH */}
      {subTab === 'identity' && (
        <div className="space-y-4">
          {overriddenEntries.length > 0 && (
            <div className="banner-warn items-center justify-between gap-2">
              <div className="flex items-start gap-2">
                <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                <span>
                  A setting in <code className="font-mono">.git/config</code> or a folder rule overrides lower layers (
                  <code className="font-mono">{overriddenEntries[0].key}</code> overridden by{' '}
                  <strong>{overriddenEntries[0].overriddenBy}</strong>).
                </span>
              </div>
              <button
                type="button"
                onClick={() => setSubTab('config')}
                className="btn-secondary py-1 shrink-0"
              >
                Inspect Settings
              </button>
            </div>
          )}

          <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
            {/* Card 1: Commit Author & Folder Binding (NO Use Everywhere trap) */}
            <div className="surface p-4 space-y-3.5 flex flex-col justify-between">
              <div className="space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                    <UserCheck className="w-4 h-4 text-app-accent-soft" />
                    Commit Author &amp; Email Guard
                  </div>
                  <button type="button" onClick={onOpenRules} className="text-xs text-app-accent-soft hover:underline">
                    Folder Rules →
                  </button>
                </div>

                <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
                  <div className="flex items-center justify-between text-xs text-app-dim">
                    <span>Currently committing as</span>
                    <StatusPill tone="info" withIcon={false} label={emailScopeLabel} />
                  </div>
                  <div className="text-xs font-semibold text-app-text truncate">
                    {inspection?.effectiveName || stats?.activeAccount || 'Not set'}
                  </div>
                  <div className="text-xs font-mono text-app-muted truncate">
                    {inspection?.effectiveEmail || stats?.activeEmail || '—'}
                  </div>
                </div>

                {/* Explicit Repo-Scoped Email Guard Toggle */}
                <div className="p-3 rounded-md bg-app-input border border-app-border flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-app-text flex items-center gap-2">
                      <span>Email Guard (This Repo)</span>
                      <StatusPill
                        tone={repoHookOn ? 'ok' : globalHookOn ? 'info' : 'muted'}
                        label={repoHookOn ? 'On' : globalHookOn ? 'Protected Globally' : 'Off'}
                      />
                    </div>
                    <p className="text-[11px] text-app-dim mt-0.5">
                      Blocks commits here if the email disagrees with this repository.
                    </p>
                  </div>
                  <button
                    type="button"
                    disabled={Boolean(busyAction)}
                    onClick={() =>
                      previewAndRun(
                        'guard-repo',
                        'email-guard-repo',
                        '',
                        repoHookOn ? 'off' : 'on',
                        async () => {
                          if (repoHookOn) {
                            await removeHook('local', effectiveRepo);
                            toast('Removed repo Email Guard hook', 'info');
                          } else {
                            await installHook('local', effectiveRepo);
                            toast('Installed repo Email Guard hook', 'success');
                          }
                          await Promise.resolve(onRefresh());
                        }
                      )
                    }
                    className="btn-secondary py-1 shrink-0"
                  >
                    {repoHookOn ? 'Turn Off' : 'Turn On'}
                  </button>
                </div>

                {/* Explicit SSH Commit Signing Toggle */}
                <div className="p-3 rounded-md bg-app-input border border-app-border flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="text-xs font-medium text-app-text flex items-center gap-2">
                      <span>SSH Commit Signing</span>
                      <StatusPill tone={sshSigningOn ? 'ok' : 'muted'} label={sshSigningOn ? 'Verified On' : 'Off'} />
                    </div>
                    <p className="text-[11px] text-app-dim mt-0.5">
                      Signs commits with your account SSH key for GitHub Verified badges.
                    </p>
                  </div>
                  <button
                    type="button"
                    disabled={Boolean(busyAction)}
                    onClick={() =>
                      previewAndRun(
                        'ssh-signing',
                        sshSigningOn ? 'disable-ssh-signing' : 'enable-ssh-signing',
                        activeAcctChoice,
                        '',
                        async () => {
                          const res = await toggleRepoSSHSigning(effectiveRepo, !sshSigningOn, activeAcctChoice);
                          toast(res.summary || 'Updated SSH commit signing', 'success');
                          await Promise.resolve(onRefresh());
                        }
                      )
                    }
                    className="btn-secondary py-1 shrink-0"
                  >
                    {sshSigningOn ? 'Turn Off' : 'Turn On'}
                  </button>
                </div>
              </div>

              {accounts.length > 0 ? (
                <div className="space-y-2.5">
                  <select
                    aria-label="Choose account for this project"
                    value={activeAcctChoice}
                    onChange={(e) => setSelectedAcct(e.target.value)}
                    className="select w-full"
                  >
                    {accounts.map((a) => (
                      <option key={a.id} value={a.name}>
                        {a.name} ({a.email}) [{a.provider}]
                      </option>
                    ))}
                  </select>
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      disabled={Boolean(busyAction) || !activeAcctChoice}
                      onClick={() =>
                        previewAndRun('sw-repo', 'switch-repo', activeAcctChoice, 'local', () =>
                          onSwitchProfile(activeAcctChoice, 'local')
                        )
                      }
                      className="btn-primary"
                    >
                      Use in This Repo
                    </button>
                    <button
                      type="button"
                      disabled={Boolean(busyAction) || !activeAcctChoice}
                      onClick={() =>
                        previewAndRun('sw-folder', 'switch-folder', activeAcctChoice, 'dir', () =>
                          onSwitchProfile(activeAcctChoice, 'dir')
                        )
                      }
                      className="btn-secondary"
                      title="Bind parent folder via includeIf so sibling repos match automatically"
                    >
                      Always for This Folder
                    </button>
                    <button type="button" onClick={onOpenAccounts} className="btn-ghost">
                      Manage Accounts
                    </button>
                  </div>
                </div>
              ) : (
                <div className="flex items-center gap-2">
                  <button type="button" onClick={onImportAccounts} className="btn-primary">
                    <KeyRound className="w-3.5 h-3.5" /> Import from PC
                  </button>
                  <button type="button" onClick={onOpenAccounts} className="btn-secondary">
                    Add Account
                  </button>
                </div>
              )}
            </div>

            {/* Card 2: Push Login & Protocol Control */}
            <div className="surface p-4 space-y-3.5 flex flex-col justify-between">
              <div className="space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                    <Lock className={`w-4 h-4 ${pushAuthReady ? 'text-app-ok' : 'text-app-warn'}`} />
                    Push Login &amp; Remote Protocol
                  </div>
                  <StatusPill
                    tone={pushAuthReady ? 'ok' : 'warn'}
                    label={isSSHRemote ? 'SSH Auth' : credIsolated ? 'Per-Repo PAT' : 'OS-Cached Risk'}
                  />
                </div>

                <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1.5">
                  <div className="text-xs font-medium text-app-text">
                    {isSSHRemote
                      ? 'Remote uses SSH key authentication.'
                      : credIsolated
                      ? 'GitMultiverse isolates HTTPS login tokens per repository.'
                      : 'Windows/OS credential cache may send the wrong account (HTTP 403).'}
                  </div>
                  <div className="text-xs text-app-muted font-mono truncate">
                    {primaryRemote
                      ? `${primaryRemote.protocol.toUpperCase()} · ${primaryRemote.url}`
                      : 'No remote URL configured yet.'}
                  </div>
                  {!isSSHRemote && osCached.length > 0 && (
                    <div className="text-[11px] text-app-warn">
                      {osCached.length} cached OS credential entry found
                    </div>
                  )}

                  {authTestRes && (
                    <div
                      className={`mt-2 p-2.5 rounded border text-xs space-y-1.5 ${
                        authTestRes.success
                          ? 'border-app-ok/40 bg-app-surface text-app-ok'
                          : 'border-app-err/40 bg-app-surface text-app-err'
                      }`}
                    >
                      <div className="font-medium">{authTestRes.message}</div>
                      {authTestRes.rawDetail && !authTestRes.success && (
                        <div className="font-mono text-[11px] text-app-muted break-words">
                          {authTestRes.rawDetail}
                        </div>
                      )}
                      {!authTestRes.success && (
                        <button
                          type="button"
                          onClick={() => onOpenDiagnose(authTestRes.rawDetail || authTestRes.message)}
                          className="btn-primary py-1 text-xs"
                        >
                          Diagnose &amp; Fix Error →
                        </button>
                      )}
                    </div>
                  )}

                  {safetyRes && (
                    <div
                      className={`mt-2 p-2.5 rounded border text-xs space-y-1.5 ${
                        (safetyRes.envFiles?.length || 0) === 0 &&
                        (safetyRes.largeFiles?.length || 0) === 0 &&
                        (safetyRes.secretFindings?.length || 0) === 0 &&
                        !safetyRes.indexLocked &&
                        !safetyRes.detachedHead
                          ? 'border-app-ok/40 bg-app-surface text-app-ok'
                          : 'border-app-warn/40 bg-app-surface text-app-warn'
                      }`}
                    >
                      {(safetyRes.envFiles?.length || 0) === 0 &&
                      (safetyRes.largeFiles?.length || 0) === 0 &&
                      (safetyRes.secretFindings?.length || 0) === 0 &&
                      !safetyRes.indexLocked &&
                      !safetyRes.detachedHead ? (
                        <div className="font-medium">
                          Safe to push — no staged secrets, &gt;95 MB blobs, locks, or detached HEAD found.
                        </div>
                      ) : (
                        <>
                          {safetyRes.indexLocked && (
                            <div className="flex items-center justify-between gap-2">
                              <span>.git/index.lock is blocking commits</span>
                              <button
                                type="button"
                                onClick={async () => {
                                  try {
                                    await clearRepoIndexLock(effectiveRepo);
                                    toast('Cleared stale .git/index.lock', 'success');
                                    setSafetyRes(await inspectRepoSafety(effectiveRepo));
                                    await Promise.resolve(onRefresh());
                                  } catch (err) {
                                    toast(String(err), 'error');
                                  }
                                }}
                                className="btn-secondary py-0.5 text-[11px]"
                              >
                                Clear index.lock
                              </button>
                            </div>
                          )}
                          {safetyRes.detachedHead && (
                            <div className="flex items-center justify-between gap-2">
                              <span>Repository is in Detached HEAD state</span>
                              <button
                                type="button"
                                onClick={() => onApplyFix('reattach-head', {})}
                                className="btn-secondary py-0.5 text-[11px]"
                              >
                                Save Onto Branch
                              </button>
                            </div>
                          )}
                          {(safetyRes.envFiles || []).map((f) => (
                            <div key={f} className="flex items-center justify-between gap-2">
                              <span className="font-mono truncate">Sensitive file: {f}</span>
                              <button
                                type="button"
                                onClick={async () => {
                                  try {
                                    const res = await scrubRepoUnpushedFile(effectiveRepo, f);
                                    toast(res.summary || `Scrubbed ${f}`, 'success');
                                    setSafetyRes(await inspectRepoSafety(effectiveRepo));
                                    await Promise.resolve(onRefresh());
                                  } catch (err) {
                                    toast(String(err), 'error');
                                  }
                                }}
                                className="btn-primary py-0.5 text-[11px] shrink-0"
                              >
                                Scrub Unpushed
                              </button>
                            </div>
                          ))}
                          {(safetyRes.largeFiles || []).map((l) => (
                            <div key={l.file} className="font-mono truncate">
                              Oversized (&gt;95 MB): {l.file}
                            </div>
                          ))}
                          {(safetyRes.secretFindings || []).map((s, idx) => (
                            <div key={`${s.file}-${idx}`} className="font-mono truncate">
                              {s.ruleName} in {s.file}:{s.lineNum} ({s.snippet})
                            </div>
                          ))}
                        </>
                      )}
                    </div>
                  )}
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                {accounts.length > 0 && activeAcctChoice && !isSSHRemote && (
                  <button
                    type="button"
                    disabled={Boolean(busyAction)}
                    onClick={() =>
                      previewAndRun(
                        'rebind-push',
                        'rebind-push-auth',
                        activeAcctChoice,
                        '',
                        async () => {
                          await onApplyFix('bind-account-https', {
                            account: activeAcctChoice,
                            clearCached: 'true',
                            forceHelper: 'true',
                          });
                        }
                      )
                    }
                    className="btn-primary"
                  >
                    <Wrench className="w-3.5 h-3.5" />
                    Rebind Push Login / Fix 403
                  </button>
                )}

                {remotes.length > 0 && (
                  <button
                    type="button"
                    disabled={authTesting}
                    onClick={async () => {
                      setAuthTesting(true);
                      try {
                        const res = await testRepoAuth(effectiveRepo);
                        setAuthTestRes(res);
                        toast(res.message, res.success ? 'success' : 'error');
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setAuthTesting(false);
                      }
                    }}
                    className="btn-secondary"
                  >
                    {authTesting ? (
                      <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    ) : (
                      <ShieldCheck className="w-3.5 h-3.5" />
                    )}
                    {authTesting ? 'Testing...' : 'Test Push Login'}
                  </button>
                )}

                {primaryRemote && accounts.length > 0 && activeAcctChoice && (
                  <button
                    type="button"
                    disabled={Boolean(busyAction) || (!isSSHRemote && !activeAcctObj?.ssh_key_id)}
                    title={
                      !isSSHRemote && !activeAcctObj?.ssh_key_id
                        ? `Link an SSH key to ${activeAcctChoice} under Accounts & Rules first`
                        : undefined
                    }
                    onClick={() => {
                      const targetFix = isSSHRemote ? 'switch-remote-https' : 'switch-remote-ssh';
                      void previewAndRun(targetFix, targetFix, activeAcctChoice, '', async () => {
                        await onApplyFix(targetFix, {
                          account: activeAcctChoice,
                          remote: primaryRemote.name,
                        });
                      });
                    }}
                    className="btn-secondary"
                  >
                    <ArrowLeftRight className="w-3.5 h-3.5" />
                    {isSSHRemote ? 'Switch to HTTPS' : 'Switch to SSH'}
                  </button>
                )}

                <button
                  type="button"
                  disabled={safetyTesting}
                  onClick={async () => {
                    setSafetyTesting(true);
                    try {
                      const rep = await inspectRepoSafety(effectiveRepo);
                      setSafetyRes(rep);
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setSafetyTesting(false);
                    }
                  }}
                  className="btn-secondary"
                >
                  {safetyTesting ? (
                    <Loader2 className="w-3.5 h-3.5 animate-spin" />
                  ) : (
                    <ShieldAlert className="w-3.5 h-3.5" />
                  )}
                  {safetyTesting ? 'Scanning...' : 'Pre-Push Safety Scan'}
                </button>

                <button
                  type="button"
                  onClick={() => onOpenDiagnose('')}
                  className="btn-ghost text-app-accent-soft"
                >
                  Diagnose 403
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* SUB-TAB 2: COMMIT HISTORY */}
      {subTab === 'commits' && (
        <div className="space-y-4">
          {forcePushTip && (
            <div className="surface p-3.5 border-app-warn/40 flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs">
              <div className="space-y-0.5">
                <div className="font-semibold text-app-warn">History rewritten — push safely when ready:</div>
                <code className="font-mono text-app-text block">{forcePushTip}</code>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard?.writeText(forcePushTip);
                    toast('Copied git push --force-with-lease command', 'success');
                  }}
                  className="btn-secondary py-1"
                >
                  <Copy className="w-3.5 h-3.5" /> Copy Command
                </button>
                <button type="button" onClick={() => setForcePushTip('')} className="btn-ghost py-1">
                  Dismiss
                </button>
              </div>
            </div>
          )}

          <div className="surface overflow-hidden">
            <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2 flex-wrap">
                <GitCommitHorizontal className="w-4 h-4 text-app-muted" />
                <span className="text-xs font-semibold text-app-text">Recent Commits &amp; Author Check</span>
                {alertCommitCount > 0 ? (
                  <StatusPill tone="warn" label={`${alertCommitCount} Unpushed Mismatch`} />
                ) : (
                  commits.length > 0 && <StatusPill tone="ok" label="All Authors Clean" />
                )}
              </div>

              <div className="flex items-center gap-2 flex-wrap">
                {unpushedMismatched.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setConfirmUnpushedOpen(true)}
                    disabled={commitsLoading}
                    className="btn-primary py-1"
                  >
                    Fix {unpushedMismatched.length} Unpushed Email(s)
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => setShowPushedHistoryTools((v) => !v)}
                  className="btn-ghost py-1"
                >
                  {showPushedHistoryTools ? 'Hide Advanced History Tools' : 'Rewrite Pushed History (Advanced)'}
                </button>
              </div>
            </div>

            {showPushedHistoryTools && (
              <div className="px-4 py-2.5 bg-app-input border-b border-app-border flex flex-wrap items-center justify-between gap-2 text-xs">
                <span className="text-app-warn flex items-center gap-1.5">
                  <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                  Advanced tools can rewrite already-pushed commits (requires force-push).
                </span>
                <button
                  type="button"
                  disabled={accounts.length === 0}
                  onClick={() => setBulkOpen(true)}
                  className="btn-danger py-1"
                >
                  <UserCog className="w-3.5 h-3.5" />
                  Rewrite Multiple Commits...
                </button>
              </div>
            )}

            {commitsLoading ? (
              <div className="p-6 text-center text-xs text-app-muted">Scanning commits...</div>
            ) : commits.length === 0 ? (
              <div className="p-6 text-center text-xs text-app-dim">No commits in this repository yet.</div>
            ) : (
              <div className="divide-y divide-app-border">
                {commits.map((c) => {
                  const mismatch = mismatchedByHash.get(c.hash);
                  const allowEditRow = !c.isPushed || showPushedHistoryTools;
                  return (
                    <div
                      key={c.hash}
                      className="px-4 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2 hover:bg-app-hover/40"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className="pill-accent font-mono">{c.shortHash}</span>
                          <span className="text-xs font-medium text-app-text truncate">{c.subject}</span>
                          {c.isPushed ? (
                            <StatusPill tone="muted" withIcon={false} label="PUSHED" />
                          ) : (
                            <StatusPill tone="info" withIcon={false} label="UNPUSHED" />
                          )}
                          {mismatch && (
                            <StatusPill
                              tone="warn"
                              label="Mismatch"
                              title={`Expected ${mismatch.expectedEmail}`}
                            />
                          )}
                          {!mismatch && !c.isPushed && isPlaceholderEmail(c.authorEmail) && (
                            <StatusPill tone="warn" label="Placeholder Email" />
                          )}
                        </div>
                        <div className="text-xs font-mono text-app-muted mt-0.5 truncate">
                          {c.authorName} &lt;{c.authorEmail}&gt;
                        </div>
                      </div>

                      {allowEditRow && (
                        <div className="flex items-center gap-1.5 shrink-0">
                          <button
                            type="button"
                            onClick={async () => {
                              setRewordTarget(c);
                              setNewMessage(c.subject);
                              try {
                                const fullMsg = await getCommitFullMessage(effectiveRepo, c.hash);
                                if (fullMsg) setNewMessage(fullMsg);
                              } catch {
                                // fallback keeps subject
                              }
                            }}
                            className="btn-ghost py-1"
                          >
                            <Edit3 className="w-3.5 h-3.5" />
                            Edit Message
                          </button>
                          <button
                            type="button"
                            onClick={() => {
                              const targetAcc =
                                accounts.find((a) => a.name.toLowerCase() === activeAcctChoice.toLowerCase()) ||
                                accounts[0];
                              setReauthorTarget(c);
                              setTargetName(targetAcc?.display_name || targetAcc?.name || c.authorName);
                              setTargetEmail(targetAcc?.email || c.authorEmail);
                            }}
                            className={c.isPushed ? 'btn-danger py-1' : 'btn-secondary py-1'}
                          >
                            {c.isPushed ? 'Rewrite Author' : 'Change Author'}
                          </button>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      {/* SUB-TAB 3: REMOTES & CONFIG PRECEDENCE WATERFALL */}
      {subTab === 'config' && (
        <div className="space-y-4">
          {remotes.length > 0 && (
            <div className="surface overflow-hidden">
              <div className="px-4 py-2.5 border-b border-app-border text-xs font-semibold text-app-text">
                Configured Remotes ({remotes.length})
              </div>
              <div className="divide-y divide-app-border">
                {remotes.map((r) => (
                  <div key={r.name} className="px-4 py-3 flex flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="min-w-0">
                      <div className="font-mono text-app-text flex items-center gap-2 flex-wrap">
                        <span className="font-semibold">{r.name}</span>
                        <StatusPill tone={r.protocol === 'ssh' ? 'info' : 'muted'} withIcon={false} label={r.protocol.toUpperCase()} />
                        <span className="break-all text-app-muted">{r.url}</span>
                      </div>
                      {r.conflictingRule && (
                        <div className="text-xs text-app-warn mt-1">{r.conflictingRule}</div>
                      )}
                    </div>
                    {accounts.length > 0 && activeAcctChoice && (
                      <button
                        type="button"
                        disabled={r.protocol === 'https' && !activeAcctObj?.ssh_key_id}
                        onClick={() => {
                          const fixId = r.protocol === 'ssh' ? 'switch-remote-https' : 'switch-remote-ssh';
                          void previewAndRun(fixId, fixId, activeAcctChoice, '', async () => {
                            await onApplyFix(fixId, { account: activeAcctChoice, remote: r.name });
                          });
                        }}
                        className="btn-secondary py-1 shrink-0"
                      >
                        <ArrowLeftRight className="w-3.5 h-3.5" />
                        {r.protocol === 'ssh' ? 'Switch to HTTPS' : 'Switch to SSH'}
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="surface overflow-hidden">
            <div className="px-4 py-2.5 border-b border-app-border flex flex-wrap items-center justify-between gap-2 text-xs">
              <span className="font-semibold text-app-text">Active Git Settings (This Repo → Folder Rule → Global)</span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() =>
                    void previewAndRun('longpaths-crlf', 'enable-longpaths-crlf-fix', '', '', async () => {
                      await onApplyFix('enable-longpaths-crlf-fix', {});
                    })
                  }
                  className="btn-ghost py-0.5 text-xs text-app-accent-soft"
                  title="Enable core.longpaths=true and core.filemode=false to prevent Windows path errors and phantom diffs"
                >
                  Fix Ghost Diffs
                </button>
                <span className="font-mono text-app-dim">{waterfall.length} entries</span>
              </div>
            </div>
            <div className="divide-y divide-app-border">
              {waterfall.length === 0 ? (
                <div className="p-6 text-center text-xs text-app-dim">No config entries found.</div>
              ) : (
                waterfall.map((w, i) => {
                  const scopeLabel =
                    w.scope === 'local'
                      ? 'This Repo'
                      : w.scope === 'includeIf'
                      ? 'Folder Rule'
                      : w.scope === 'global'
                      ? 'Global'
                      : w.scope;
                  return (
                    <div key={`${w.scope}-${w.key}-${i}`} className="px-4 py-2.5 flex items-center justify-between gap-2">
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 flex-wrap">
                          <span className={w.scope === 'local' ? 'pill-accent' : w.scope === 'includeIf' ? 'pill-ok' : 'pill-muted'}>
                            {scopeLabel}
                          </span>
                          <span className="text-xs font-mono text-app-text">{w.key}</span>
                          <span className="text-xs font-mono text-app-muted break-all">= {w.value || '""'}</span>
                        </div>
                        <div className="text-[11px] font-mono text-app-dim truncate mt-0.5">
                          {w.origin} {w.overriddenBy ? `• Overridden by ${w.overriddenBy}` : ''}
                        </div>
                      </div>
                      {(w.scope === 'local' || w.scope === 'global') &&
                        (w.key === 'user.name' || w.key === 'user.email') && (
                          <button
                            type="button"
                            aria-label={`Clear ${scopeLabel} ${w.key}`}
                            onClick={() => setConfirmUnset({ scope: w.scope, key: w.key })}
                            className="btn-ghost p-1.5 text-app-err shrink-0"
                            title={`Clear ${scopeLabel} ${w.key}`}
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        )}
                    </div>
                  );
                })
              )}
            </div>
          </div>
        </div>
      )}

      {/* Config Change Preview Modal */}
      <ConfigPreviewModal
        preview={previewReq?.preview || null}
        busy={Boolean(busyAction)}
        onClose={() => setPreviewReq(null)}
        onConfirm={async () => {
          const fn = previewReq?.onApply;
          setPreviewReq(null);
          if (fn) await fn();
        }}
      />

      {/* Confirm Fix Unpushed Mismatched Commits */}
      <ConfirmModal
        open={confirmUnpushedOpen}
        onClose={() => setConfirmUnpushedOpen(false)}
        onConfirm={fixAllUnpushed}
        busy={commitsLoading}
        title="Fix Unpushed Wrong-Email Commits"
        description={`Safely re-author ${unpushedMismatched.length} unpushed commit(s) to match ${
          expectedRemoteAcct || inspection?.effectiveEmail || 'the expected account'
        }. Pushed history is untouched and no force-push is required.`}
        confirmLabel={`Fix ${unpushedMismatched.length} Unpushed`}
      />

      {/* Confirm Clear Config Key */}
      <ConfirmModal
        open={Boolean(confirmUnset)}
        onClose={() => setConfirmUnset(null)}
        onConfirm={async () => {
          if (!confirmUnset) return;
          const target = confirmUnset;
          setConfirmUnset(null);
          await onUnsetKey(target.scope, target.key);
        }}
        danger
        title={`Clear ${confirmUnset?.key || 'Setting'}`}
        description={`Remove '${confirmUnset?.key}' from ${
          confirmUnset?.scope === 'global' ? '~/.gitconfig (global)' : '.git/config (this project)'
        }? Lower layers will take effect instead.`}
        confirmLabel="Clear Setting"
      />

      {/* Single Commit Reword Modal */}
      <Modal
        open={Boolean(rewordTarget)}
        onClose={() => setRewordTarget(null)}
        title={`Edit Commit Message (${rewordTarget?.shortHash || ''})`}
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!rewordTarget) return;
            setBusyAction('reword');
            try {
              await rewordCommit(effectiveRepo, rewordTarget.hash, newMessage.trim());
              const wasPushed = rewordTarget.isPushed;
              setRewordTarget(null);
              await loadCommits(effectiveRepo);
              if (wasPushed) setForcePushTip('git push --force-with-lease');
              toast('Commit message updated', 'success');
            } catch (err) {
              toast(String(err), 'error');
            } finally {
              setBusyAction('');
            }
          }}
          className="space-y-3"
        >
          {rewordTarget?.isPushed && (
            <div className="banner-warn">
              <AlertTriangle className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
              <span>This commit is already pushed. Editing it rewrites history and requires `git push --force-with-lease`.</span>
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
            <button type="button" onClick={() => setRewordTarget(null)} className="btn-secondary">
              Cancel
            </button>
            <button
              type="submit"
              disabled={busyAction === 'reword'}
              className={rewordTarget?.isPushed ? 'btn-danger' : 'btn-primary'}
            >
              {busyAction === 'reword' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              {rewordTarget?.isPushed ? 'Rewrite History' : 'Save Message'}
            </button>
          </div>
        </form>
      </Modal>

      {/* Single Commit Reauthor Modal */}
      <Modal
        open={Boolean(reauthorTarget)}
        onClose={() => setReauthorTarget(null)}
        title={`Change Commit Author (${reauthorTarget?.shortHash || ''})`}
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!reauthorTarget) return;
            setBusyAction('reauthor');
            try {
              await reauthorCommit(effectiveRepo, reauthorTarget.hash, targetName.trim(), targetEmail.trim());
              const wasPushed = reauthorTarget.isPushed;
              setReauthorTarget(null);
              await loadCommits(effectiveRepo);
              if (wasPushed) setForcePushTip('git push --force-with-lease');
              toast('Commit author updated', 'success');
            } catch (err) {
              toast(String(err), 'error');
            } finally {
              setBusyAction('');
            }
          }}
          className="space-y-3"
        >
          {reauthorTarget?.isPushed && (
            <div className="banner-warn">
              <AlertTriangle className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
              <span>This commit is already pushed. Changing author rewrites history and requires `git push --force-with-lease`.</span>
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
            <button type="button" onClick={() => setReauthorTarget(null)} className="btn-secondary">
              Cancel
            </button>
            <button
              type="submit"
              disabled={busyAction === 'reauthor'}
              className={reauthorTarget?.isPushed ? 'btn-danger' : 'btn-primary'}
            >
              {busyAction === 'reauthor' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              {reauthorTarget?.isPushed ? 'Rewrite History' : 'Save Author'}
            </button>
          </div>
        </form>
      </Modal>

      {/* Guarded Bulk History Rewrite Modal */}
      <Modal open={bulkOpen} onClose={closeBulkModal} title="Rewrite Multiple Commits (Advanced)">
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            const acc = accounts.find((a) => a.name === bulkAcct) || accounts[0];
            if (!acc) return;
            if (!rewriteAllAuthors && !oldEmail.trim()) {
              toast('Enter the old wrong email to target, or explicitly check "Rewrite all authors".', 'warning');
              return;
            }
            setBusyAction('bulk');
            try {
              const res = await bulkReauthor(
                effectiveRepo,
                rewriteAllAuthors ? '' : oldEmail.trim(),
                acc.display_name || acc.name,
                acc.email,
                forcePushed
              );
              toast(`Rewrote ${res.commitsChanged} commit(s)`, 'success');
              if (res.forcePushHint || forcePushed) {
                setForcePushTip('git push --force-with-lease');
              }
              closeBulkModal();
              await loadCommits(effectiveRepo);
            } catch (err) {
              toast(String(err), 'error');
            } finally {
              setBusyAction('');
            }
          }}
          className="space-y-3"
        >
          <div className="banner-warn">
            <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
            <span>
              Rewrites commit history hashes. For shared branches, prefer matching a specific wrong email instead of rewriting teammates&apos; commits.
            </span>
          </div>

          <div>
            <label className="field-label">Target Old Email to Replace</label>
            <input
              disabled={rewriteAllAuthors}
              value={oldEmail}
              onChange={(e) => setOldEmail(e.target.value)}
              placeholder="wrong.email@example.com"
              className="input font-mono disabled:opacity-50"
            />
          </div>

          <label className="flex items-center gap-2 text-xs text-app-warn cursor-pointer">
            <input
              type="checkbox"
              checked={rewriteAllAuthors}
              onChange={(e) => setRewriteAllAuthors(e.target.checked)}
            />
            <span>Rewrite ALL authors (dangerous on shared team repos)</span>
          </label>

          <div>
            <label className="field-label">New Author Identity</label>
            <select value={bulkAcct} onChange={(e) => setBulkAcct(e.target.value)} className="select">
              {accounts.map((a) => (
                <option key={a.id} value={a.name}>
                  {a.display_name || a.name} &lt;{a.email}&gt; [{a.provider}]
                </option>
              ))}
            </select>
          </div>

          <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer">
            <input type="checkbox" checked={forcePushed} onChange={(e) => setForcePushed(e.target.checked)} />
            <span>Also rewrite already-pushed commits (requires force-push)</span>
          </label>

          <div className="text-xs text-app-dim">
            Preview: {bulkTargetEmailMatchedCount} recent commit(s) match this filter.
          </div>

          <div className="flex justify-end gap-2 pt-2 border-t border-app-border">
            <button type="button" onClick={closeBulkModal} className="btn-secondary">
              Cancel
            </button>
            <button
              type="submit"
              disabled={busyAction === 'bulk' || (!rewriteAllAuthors && !oldEmail.trim())}
              className="btn-danger"
            >
              {busyAction === 'bulk' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Rewrite History
            </button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
