import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowDownUp,
  ArrowLeftRight,
  Check,
  CheckCircle2,
  Code2,
  Columns2,
  Copy,
  Edit3,
  ExternalLink,
  FolderOpen,
  GitBranch,
  GitCommitHorizontal,
  GitMerge,
  KeyRound,
  Loader2,
  Lock,
  Minus,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Terminal,
  Trash2,
  Upload,
  UserCheck,
  UserCog,
  Wrench,
} from 'lucide-react';
import Modal from '../components/Modal';
import ConfirmModal from '../components/ConfirmModal';
import ConfigPreviewModal from '../components/ConfigPreviewModal';
import StatusPill from '../components/StatusPill';
import EnvPanel from './EnvPanel';
import {
  addFileToGitignore,
  applyRescueFix,
  assignRepoWorkspace,
  bulkReauthor,
  clearRepoIndexLock,
  createCheckpoint,
  discardRepoFiles,
  findMismatchedCommits,
  fixMismatchedCommits,
  getCommitFullMessage,
  getConflictFileDetail,
  getFileDiff,
  getRepoRemotes,
  getWorkingTree,
  inspectRepoSafety,
  installHook,
  listCheckpoints,
  listCommitGraph,
  listCommits,
  listRepoBranches,
  listWorkspaces,
  openInEditor,
  openInFileExplorer,
  openInTerminal,
  previewConfigAction,
  removeHook,
  reauthorCommit,
  resolveConflictFile,
  resolveRepoContext,
  restoreCheckpoint,
  revertRepoCommit,
  rewordCommit,
  safeCommitRepo,
  safePushRepo,
  safeSyncRepo,
  safeSyncRepoWithStrategy,
  scrubRepoUnpushedFile,
  stageRepoFiles,
  suggestCommitMessage,
  switchOrCreateBranch,
  testRepoAuth,
  toggleRepoSSHSigning,
  undoLastCommitSoft,
  unstageRepoFiles,
} from '../api';
import type {
  Account,
  CheckpointInfo,
  CommitGraphNode,
  CommitInfo,
  ConfigPreviewResult,
  ConflictFileDetail,
  DashboardStats,
  DirectoryRule,
  MismatchedCommit,
  RepoAuthTestResult,
  RepoBranchInfo,
  RepoConfigInspection,
  RepoContextResult,
  RepoRemoteInfo,
  RepoSafetyReport,
  SafePushResult,
  WorkingTreeFile,
  WorkingTreeStatus,
  WorkspaceSummary,
} from '../api/types';
import { useToast } from '../components/Toast';

export type WorkspaceSubTab = 'changes' | 'env' | 'identity' | 'history';

export type NavPage =
  | 'overview'
  | 'projects'
  | 'workspace'
  | 'accounts'
  | 'devices'
  | 'repos'
  | 'rules'
  | 'guard'
  | 'system';

interface WorkspaceViewProps {
  repoPath: string;
  subTab?: WorkspaceSubTab;
  onSubTabChange?: (tab: WorkspaceSubTab) => void;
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
  subTab: controlledSubTab,
  onSubTabChange,
  stats,
  accounts = [],
  rules = [],
  inspection: rawInspection,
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
  const [internalSubTab, setInternalSubTab] = useState<WorkspaceSubTab>('changes');
  const subTab = controlledSubTab ?? internalSubTab;
  const setSubTab = (next: WorkspaceSubTab) => {
    setInternalSubTab(next);
    onSubTabChange?.(next);
  };
  const [changeFilter, setChangeFilter] = useState<'all' | 'staged' | 'modified' | 'untracked'>('all');
  const [historySubPanel, setHistorySubPanel] = useState<'overview' | 'branches' | 'remotes'>('overview');
  const userPickedTabRef = useRef(false);
  const wtSeqRef = useRef(0);
  const commitsSeqRef = useRef(0);
  const ctxSeqRef = useRef(0);
  const [repoContext, setRepoContext] = useState<RepoContextResult | null>(null);
  const [workspaces, setWorkspaces] = useState<WorkspaceSummary[]>([]);
  const [wsAssigning, setWsAssigning] = useState(false);
  const selectSubTab = (next: 'changes' | 'env' | 'identity' | 'history') => {
    userPickedTabRef.current = true;
    setSubTab(next);
  };
  const [checkpoints, setCheckpoints] = useState<CheckpointInfo[]>([]);
  const [checkpointLabel, setCheckpointLabel] = useState('');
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

  // Changes & Ship daily cockpit state
  const [workingTree, setWorkingTree] = useState<WorkingTreeStatus | null>(null);
  const [wtLoading, setWtLoading] = useState(false);
  const [branches, setBranches] = useState<RepoBranchInfo[]>([]);
  const [newBranchOpen, setNewBranchOpen] = useState(false);
  const [newBranchName, setNewBranchName] = useState('');
  const [selectedFile, setSelectedFile] = useState<{ path: string; staged: boolean } | null>(null);
  const [diffText, setDiffText] = useState('');
  const [diffLoading, setDiffLoading] = useState(false);
  const [commitMsg, setCommitMsg] = useState('');
  const [shipAlert, setShipAlert] = useState<{ tone: 'warn' | 'err'; message: string; blockedBy?: string; pushResult?: SafePushResult } | null>(null);
  const [discardTarget, setDiscardTarget] = useState<WorkingTreeFile | null>(null);
  const [confirmUndoOpen, setConfirmUndoOpen] = useState(false);

  // Split Diff, Conflict Resolver, Pull Strategy, Remotes & Commit Graph (Design Parity)
  const [diffViewMode, setDiffViewMode] = useState<'unified' | 'split'>('split');
  const [pullStrategyOpen, setPullStrategyOpen] = useState(false);
  const [conflictModalOpen, setConflictModalOpen] = useState(false);
  const [conflictTargetPath, setConflictTargetPath] = useState('');
  const [conflictDetail, setConflictDetail] = useState<ConflictFileDetail | null>(null);
  const [conflictManualMode, setConflictManualMode] = useState(false);
  const [conflictManualText, setConflictManualText] = useState('');
  const [conflictLoading, setConflictLoading] = useState(false);
  const [historyViewMode, setHistoryViewMode] = useState<'list' | 'graph'>('graph');
  const [commitGraphNodes, setCommitGraphNodes] = useState<CommitGraphNode[]>([]);
  const [detailedRemotes, setDetailedRemotes] = useState<RepoRemoteInfo[]>([]);
  const [revertOpTarget, setRevertOpTarget] = useState<CommitInfo | null>(null);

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

  const effectiveRepo = repoPath || rawInspection?.repoPath || '';
  const inspection = useMemo(() => {
    if (!rawInspection || !effectiveRepo) return null;
    const norm = (p: string) => p.replace(/[\\/]+$/, '').toLowerCase();
    return norm(rawInspection.repoPath) === norm(effectiveRepo) ? rawInspection : null;
  }, [rawInspection, effectiveRepo]);

  const loadWorkingTree = async (target = effectiveRepo, autoPickTab = false) => {
    const seq = ++wtSeqRef.current;
    if (!target.trim()) {
      setWorkingTree(null);
      setBranches([]);
      setDiffText('');
      return;
    }
    setWtLoading(true);
    try {
      const [wt, br] = await Promise.all([
        getWorkingTree(target).catch(() => null),
        listRepoBranches(target).catch(() => []),
      ]);
      if (seq !== wtSeqRef.current) return;
      setWorkingTree(wt);
      setBranches(br);
      if (wt && wt.files.length > 0) {
        const keepCurrent =
          selectedFile && wt.files.find((f) => f.path === selectedFile.path && f.staged === selectedFile.staged);
        const targetFile = keepCurrent || wt.files.find((f) => f.staged) || wt.files[0];
        if (targetFile) {
          setSelectedFile({ path: targetFile.path, staged: targetFile.staged });
          setDiffLoading(true);
          try {
            const diff = await getFileDiff(target, targetFile.path, targetFile.staged);
            if (seq === wtSeqRef.current) {
              setDiffText(diff);
            }
          } catch (e) {
            if (seq === wtSeqRef.current) {
              setDiffText(String(e));
            }
          } finally {
            if (seq === wtSeqRef.current) {
              setDiffLoading(false);
            }
          }
        }
      } else {
        setSelectedFile(null);
        setDiffText('');
      }
      if (autoPickTab && !userPickedTabRef.current) {
        const hasDirtyOrAhead = Boolean(wt && (wt.files.length > 0 || wt.aheadCount > 0));
        const hasIssues = (inspection?.issues?.length || 0) > 0;
        setSubTab(hasDirtyOrAhead ? 'changes' : hasIssues ? 'identity' : 'changes');
      }
    } finally {
      if (seq === wtSeqRef.current) {
        setWtLoading(false);
      }
    }
  };

  const loadRepoContext = async (target = effectiveRepo) => {
    const seq = ++ctxSeqRef.current;
    if (!target.trim()) {
      setRepoContext(null);
      return;
    }
    const [ctxRes, wsList] = await Promise.all([
      resolveRepoContext(target, false).catch(() => null),
      listWorkspaces().catch(() => []),
    ]);
    if (seq !== ctxSeqRef.current) return;
    setRepoContext(ctxRes);
    setWorkspaces(wsList);
  };

  const handleAssignWorkspace = async (value: string) => {
    if (!effectiveRepo || !value || wsAssigning) return;
    setWsAssigning(true);
    try {
      const isExternal = value === '__external__';
      const targetWs = isExternal
        ? workspaces.find((w) => w.isDefaultPersonal)?.slug || 'personal'
        : value;
      await assignRepoWorkspace(
        effectiveRepo,
        targetWs,
        isExternal ? '' : repoContext?.accountName || '',
        isExternal
      );
      await loadRepoContext(effectiveRepo);
      toast(
        isExternal ? 'Marked repository as External / Unassigned' : 'Workspace boundary updated',
        'success'
      );
    } catch (e) {
      toast(String(e), 'error');
    } finally {
      setWsAssigning(false);
    }
  };

  useEffect(() => {
    userPickedTabRef.current = false;
    setSelectedAcct('');
    setAuthTestRes(null);
    setSafetyRes(null);
    setForcePushTip('');
    setShipAlert(null);
    setWorkingTree(null);
    setBranches([]);
    setCommits([]);
    setMismatched([]);
    setCheckpoints([]);
    setSelectedFile(null);
    setDiffText('');
    setNewBranchOpen(false);
    setNewBranchName('');
    setRepoContext(null);
    void loadWorkingTree(effectiveRepo, true);
    void loadRepoContext(effectiveRepo);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [effectiveRepo]);

  useEffect(() => {
    if (!inspection || userPickedTabRef.current || wtLoading) return;
    const hasDirtyOrAhead = Boolean(workingTree && (workingTree.files.length > 0 || workingTree.aheadCount > 0));
    if (!hasDirtyOrAhead && (inspection.issues?.length || 0) > 0) {
      setSubTab('identity');
    }
  }, [inspection, workingTree, wtLoading]);

  useEffect(() => {
    if (!bulkAcct && accounts.length > 0) setBulkAcct(accounts[0].name);
  }, [accounts, bulkAcct]);

  const loadCommits = async (target = effectiveRepo) => {
    const seq = ++commitsSeqRef.current;
    if (!target.trim()) {
      setCommits([]);
      setMismatched([]);
      setCheckpoints([]);
      return;
    }
    setCommitsLoading(true);
    try {
      const [list, ckpts, graphNodes, remList] = await Promise.all([
        listCommits(target, 20),
        listCheckpoints(target).catch(() => []),
        listCommitGraph(target, 30).catch(() => []),
        getRepoRemotes(target).catch(() => []),
      ]);
      if (seq !== commitsSeqRef.current) return;
      setCommits(list);
      setCheckpoints(ckpts);
      setCommitGraphNodes(graphNodes);
      setDetailedRemotes(remList);
      try {
        const mis = await findMismatchedCommits(target, 30);
        if (seq === commitsSeqRef.current) {
          setMismatched(mis);
        }
      } catch {
        if (seq === commitsSeqRef.current) {
          setMismatched([]);
        }
      }
    } catch {
      if (seq === commitsSeqRef.current) {
        setCommits([]);
        setMismatched([]);
      }
    } finally {
      if (seq === commitsSeqRef.current) {
        setCommitsLoading(false);
      }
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
    const low = (em || '').trim().toLowerCase();
    const atIdx = low.lastIndexOf('@');
    const domain = atIdx >= 0 ? low.slice(atIdx + 1) : '';
    return !low || low.startsWith('your.email@') || domain === 'example.com' || domain.endsWith('.example.com');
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
    <div className="p-6 max-w-[1320px] mx-auto space-y-5">
      {/* Design Spec Hero Header (download (3).svg) */}
      <div className="space-y-4">
        <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
          <div className="flex items-start gap-4 min-w-0">
            <div className="w-12 h-12 rounded-[12px] well-indigo flex items-center justify-center shrink-0">
              <GitBranch className="w-6 h-6" />
            </div>
            <div className="min-w-0 space-y-1">
              <div className="flex items-center gap-2.5 flex-wrap">
                <h1 className="text-[22px] font-bold tracking-tight text-app-text truncate">
                  {subTab === 'changes'
                    ? 'Changes & Ship'
                    : subTab === 'env'
                    ? 'Secrets & Environments'
                    : subTab === 'identity'
                    ? 'Identity & Auth'
                    : 'History & Config'}
                </h1>
                <span className="pill-accent font-mono">{repoTitle}</span>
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
                {repoContext?.ambiguous && (
                  <StatusPill
                    tone="critical"
                    label="Ambiguous Context"
                    title={repoContext.ambiguousReason || 'Conflicting workspace or remote hints detected'}
                  />
                )}
                {!repoContext?.ambiguous && repoContext?.isExternal && (
                  <StatusPill
                    tone="muted"
                    withIcon={false}
                    label="External Repo"
                    title="Unassigned external checkout; sync & sensitive pushes are restricted until assigned"
                  />
                )}
                {!repoContext?.ambiguous && !repoContext?.isExternal && repoContext?.workspace && (
                  <StatusPill
                    tone={repoContext.workspace.kind === 'personal' ? 'muted' : 'info'}
                    withIcon={false}
                    label={`Workspace: ${repoContext.workspace.name}`}
                  />
                )}
                {(workspaces.length > 1 || Boolean(repoContext?.isExternal) || Boolean(repoContext?.ambiguous)) && (
                  <select
                    aria-label="Assign repository workspace"
                    title="Switch workspace isolation boundary for this repo"
                    disabled={wsAssigning}
                    value={
                      repoContext?.isExternal
                        ? '__external__'
                        : repoContext?.workspace?.slug || ''
                    }
                    onChange={(e) => {
                      void handleAssignWorkspace(e.target.value);
                    }}
                    className="input py-0.5 px-2 text-[11px] min-h-[26px] w-auto max-w-[165px]"
                  >
                    {!repoContext?.workspace && !repoContext?.isExternal && (
                      <option value="">Workspace...</option>
                    )}
                    {workspaces.map((ws) => (
                      <option key={ws.id} value={ws.slug}>
                        {ws.name} ({ws.kind})
                      </option>
                    ))}
                    <option value="__external__">External / Unassigned</option>
                  </select>
                )}
              </div>
              <div className="flex items-center gap-2 text-xs text-app-muted">
                <span className="truncate font-mono">{effectiveRepo}</span>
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
          </div>

          <div className="flex items-center gap-2 flex-wrap shrink-0">
            <button
              type="button"
              onClick={() => openInEditor(effectiveRepo).catch((err) => toast(String(err), 'error'))}
              className="btn-secondary"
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

        {/* Horizontal Telemetry Strip Matching download (3).svg (BRANCH | LOCAL | REMOTE | IDENTITY) */}
        <div className="surface px-4 py-3 flex flex-wrap items-center justify-between gap-3 text-xs">
          <div className="flex items-center gap-4 flex-wrap">
            <div>
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Branch</div>
              <div className="font-mono font-semibold text-app-text">{workingTree?.currentBranch || 'HEAD'}</div>
            </div>
            <div className="h-6 w-px bg-app-border hidden sm:block" />
            <div>
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Local</div>
              <div className="font-medium text-app-text">
                {workingTree ? `${workingTree.files.length} changed · ↑${workingTree.aheadCount}` : 'Scanning...'}
              </div>
            </div>
            <div className="h-6 w-px bg-app-border hidden sm:block" />
            <div>
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Remote</div>
              <div className="font-medium text-app-text">
                {primaryRemote ? `${primaryRemote.name} (${primaryRemote.protocol.toUpperCase()})` : 'No remote'}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-2 flex-wrap">
            <StatusPill
              tone={isPlaceholderEmail(inspection?.effectiveEmail || '') ? 'warn' : 'ok'}
              label={`Identity assigned · ${inspection?.activeAccount || inspection?.effectiveEmail || 'Unset'}`}
            />
            <div
              role="tablist"
              aria-label="Project sections"
              className="flex items-center gap-1 bg-app-input p-0.5 rounded-[8px] border border-app-border"
            >
              {(
                [
                  ['changes', 'Changes'],
                  ['env', 'Secrets'],
                  ['identity', `Identity${issues.length > 0 ? ` (${issues.length})` : ''}`],
                  ['history', 'History'],
                ] as const
              ).map(([id, label]) => (
                <button
                  key={id}
                  role="tab"
                  aria-selected={subTab === id}
                  type="button"
                  onClick={() => selectSubTab(id)}
                  className={`px-2.5 py-1 rounded-[6px] text-[11px] font-medium whitespace-nowrap transition-colors ${
                    subTab === id
                      ? 'bg-app-surface text-app-text shadow-sm'
                      : 'text-app-muted hover:text-app-text'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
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

      {/* SUB-TAB 1: DAILY WORKING TREE COCKPIT (CHANGES & SHIP) */}
      {subTab === 'changes' && (
        <div className="space-y-4">
          {/* Identity Lock + Branch + Sync/Push/Undo Bar */}
          <div className="surface p-3.5 flex flex-col lg:flex-row lg:items-center justify-between gap-3">
            <div className="flex items-center gap-2 flex-wrap min-w-0">
              <div className="flex items-center gap-1.5 text-xs">
                <Lock className={`w-3.5 h-3.5 shrink-0 ${isPlaceholderEmail(inspection?.effectiveEmail || '') ? 'text-app-warn' : 'text-app-ok'}`} />
                <span className="text-app-muted">Locked Author:</span>
                <span className="font-mono font-medium text-app-text truncate">
                  {inspection?.effectiveName || 'Unset'} &lt;{inspection?.effectiveEmail || 'unset'}&gt;
                </span>
              </div>

              {accounts.length > 0 && (
                <select
                  aria-label="Quick switch locked account"
                  title="Switch locked account for this repo"
                  value={activeAcctChoice}
                  onChange={async (e) => {
                    const next = e.target.value;
                    setSelectedAcct(next);
                    if (next) {
                      await onSwitchProfile(next, 'local');
                      await loadWorkingTree(effectiveRepo);
                    }
                  }}
                  className="input py-1 px-2 text-xs w-auto max-w-[145px]"
                >
                  {accounts.map((a) => (
                    <option key={a.id} value={a.name}>
                      Switch: {a.name}
                    </option>
                  ))}
                </select>
              )}
            </div>

            <div className="flex items-center gap-1.5 flex-wrap shrink-0">
              {/* Branch switcher */}
              <div className="inline-flex items-center gap-1">
                <GitBranch className="w-3.5 h-3.5 text-app-accent-soft" />
                <select
                  aria-label="Active branch"
                  value={workingTree?.currentBranch || ''}
                  onChange={async (e) => {
                    const br = e.target.value;
                    if (!br || br === workingTree?.currentBranch) return;
                    setBusyAction('branch');
                    try {
                      await switchOrCreateBranch(effectiveRepo, br, false);
                      await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo)]);
                      toast(`Switched to branch '${br}'`, 'success');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusyAction('');
                    }
                  }}
                  className="input py-1 px-2 text-xs font-mono w-auto max-w-[160px]"
                >
                  {branches.length === 0 && (
                    <option value={workingTree?.currentBranch || 'main'}>
                      {workingTree?.currentBranch || 'main'}
                    </option>
                  )}
                  {branches.map((b) => (
                    <option key={b.name} value={b.name}>
                      {b.name}{b.ahead > 0 ? ` (↑${b.ahead})` : ''}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  onClick={() => setNewBranchOpen((v) => !v)}
                  className="btn-ghost px-1.5 py-1"
                  title="Create new branch"
                >
                  <Plus className="w-3.5 h-3.5" />
                </button>
              </div>

              <div className="inline-flex items-center rounded-[7px] border border-app-border overflow-hidden">
                <button
                  type="button"
                  disabled={Boolean(busyAction)}
                  onClick={async () => {
                    setBusyAction('sync');
                    setShipAlert(null);
                    try {
                      const res = await safeSyncRepo(effectiveRepo);
                      if (!res.success) {
                        setShipAlert({ tone: 'warn', message: res.summary });
                      } else {
                        toast(res.summary, 'success');
                      }
                      await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusyAction('');
                    }
                  }}
                  className="btn-secondary border-0 rounded-none py-1 px-2.5"
                  title="Safely pull latest changes (pull --rebase --autostash)"
                >
                  {busyAction === 'sync' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <ArrowDownUp className="w-3.5 h-3.5" />}
                  Sync{workingTree && workingTree.behindCount > 0 ? ` (↓${workingTree.behindCount})` : ''}
                </button>
                <button
                  type="button"
                  onClick={() => setPullStrategyOpen(true)}
                  className="btn-secondary border-0 border-l border-app-border rounded-none py-1 px-1.5"
                  title="Choose Merge vs Rebase pull strategy"
                  aria-label="Choose pull strategy"
                >
                  <GitMerge className="w-3.5 h-3.5" />
                </button>
              </div>

              {(workingTree?.conflictedCount || 0) > 0 && (
                <button
                  type="button"
                  onClick={async () => {
                    const firstConflicted = workingTree?.files.find(
                      (f) => f.code.includes('U') || f.status.toLowerCase().includes('conflict')
                    ) || workingTree?.files[0];
                    setConflictModalOpen(true);
                    if (firstConflicted) {
                      setConflictTargetPath(firstConflicted.path);
                      setConflictManualMode(false);
                      setConflictLoading(true);
                      try {
                        const det = await getConflictFileDetail(effectiveRepo, firstConflicted.path);
                        setConflictDetail(det);
                        setConflictManualText(det.rawContent);
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setConflictLoading(false);
                      }
                    }
                  }}
                  className="btn-danger py-1 px-2.5"
                >
                  Resolve Conflicts ({workingTree?.conflictedCount})
                </button>
              )}

              <button
                type="button"
                disabled={Boolean(busyAction)}
                onClick={async () => {
                  setBusyAction('push');
                  setShipAlert(null);
                  try {
                    const res = await safePushRepo(effectiveRepo, false);
                    if (res.success) {
                      toast(res.summary, 'success');
                      await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
                    } else {
                      setShipAlert({ tone: 'err', message: res.summary, blockedBy: res.blockedBy, pushResult: res });
                    }
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusyAction('');
                  }
                }}
                className={workingTree && workingTree.aheadCount > 0 ? 'btn-primary py-1 px-2.5' : 'btn-secondary py-1 px-2.5'}
              >
                {busyAction === 'push' ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Upload className="w-3.5 h-3.5" />}
                Push{workingTree && workingTree.aheadCount > 0 ? ` (${workingTree.aheadCount})` : ''}
              </button>

              {workingTree?.canUndoCommit && (
                <button
                  type="button"
                  disabled={Boolean(busyAction)}
                  onClick={() => setConfirmUndoOpen(true)}
                  className="btn-ghost py-1 px-2"
                  title="Undo last commit safely (keeps all edits staged)"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  Undo Commit
                </button>
              )}

              <button
                type="button"
                disabled={wtLoading}
                onClick={() => void loadWorkingTree(effectiveRepo)}
                className="btn-ghost px-2 py-1"
                title="Refresh working tree"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${wtLoading ? 'animate-spin' : ''}`} />
              </button>
            </div>
          </div>

          {/* Inline New Branch Prompt */}
          {newBranchOpen && (
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                if (!newBranchName.trim()) return;
                setBusyAction('branch');
                try {
                  await switchOrCreateBranch(effectiveRepo, newBranchName.trim(), true);
                  toast(`Created & switched to '${newBranchName.trim()}'`, 'success');
                  setNewBranchOpen(false);
                  setNewBranchName('');
                  await loadWorkingTree(effectiveRepo);
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusyAction('');
                }
              }}
              className="surface p-3 flex items-center gap-2 text-xs"
            >
              <GitBranch className="w-3.5 h-3.5 text-app-accent-soft shrink-0" />
              <input
                value={newBranchName}
                onChange={(e) => setNewBranchName(e.target.value)}
                placeholder="feat/new-branch-name"
                className="input font-mono flex-1"
                autoFocus
              />
              <button type="submit" disabled={!newBranchName.trim() || busyAction === 'branch'} className="btn-primary py-1">
                Create Branch
              </button>
              <button type="button" onClick={() => setNewBranchOpen(false)} className="btn-ghost py-1">
                Cancel
              </button>
            </form>
          )}

          {/* Inline Safety / Push Blocker Remediation Banner */}
          {shipAlert && (
            <div className={`surface p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3 text-xs ${shipAlert.tone === 'err' ? 'border-app-err/50' : 'border-app-warn/50'}`}>
              <div className="space-y-0.5 min-w-0">
                <div className="font-semibold text-app-text flex items-center gap-1.5">
                  <ShieldAlert className={`w-4 h-4 shrink-0 ${shipAlert.tone === 'err' ? 'text-app-err' : 'text-app-warn'}`} />
                  <span>{shipAlert.blockedBy ? `Action Blocked (${shipAlert.blockedBy})` : 'Needs Attention'}</span>
                </div>
                <div className="text-app-muted break-words font-mono text-[11px]">{shipAlert.message}</div>
              </div>
              <div className="flex items-center gap-2 shrink-0 flex-wrap">
                {(shipAlert.blockedBy === 'auth-403' ||
                  shipAlert.blockedBy === 'protected-branch' ||
                  shipAlert.blockedBy === 'push-error') && (
                  <button
                    type="button"
                    onClick={() => {
                      selectSubTab('identity');
                      onOpenDiagnose(shipAlert.message);
                    }}
                    className="btn-primary py-1"
                  >
                    {shipAlert.blockedBy === 'protected-branch' ? 'Diagnose Branch Rule' : 'Fix 403 / Auth'}
                  </button>
                )}
                {shipAlert.blockedBy === 'identity' && (
                  <button type="button" onClick={() => selectSubTab('identity')} className="btn-primary py-1">
                    Open Identity &amp; Auth
                  </button>
                )}
                <button type="button" onClick={() => setShipAlert(null)} className="btn-ghost py-1">
                  Dismiss
                </button>
              </div>
            </div>
          )}

          {/* Modified Working Tree Split Pane (Left: Files | Right: Diff + Commit Box) */}
          {wtLoading && !workingTree ? (
            <div className="surface p-8 text-center text-xs text-app-muted">Inspecting working tree...</div>
          ) : !workingTree || workingTree.clean ? (
            <div className="surface p-7 text-center space-y-3">
              <CheckCircle2 className="w-8 h-8 text-app-ok mx-auto" />
              <div className="space-y-1">
                <div className="text-sm font-semibold text-app-text">
                  Working tree clean on <code className="font-mono text-app-accent-soft">{workingTree?.currentBranch || 'HEAD'}</code>
                </div>
                <p className="text-xs text-app-muted">
                  {workingTree && workingTree.aheadCount > 0
                    ? `${workingTree.aheadCount} local commit(s) ready to push under ${inspection?.effectiveEmail || 'your active profile'}.`
                    : 'No uncommitted changes waiting. Edit files in your IDE or switch branches above.'}
                </p>
              </div>
              <div className="flex items-center justify-center gap-2 flex-wrap">
                {workingTree && workingTree.aheadCount > 0 && (
                  <button
                    type="button"
                    onClick={async () => {
                      setBusyAction('push');
                      try {
                        const res = await safePushRepo(effectiveRepo, false);
                        if (res.success) toast(res.summary, 'success');
                        else setShipAlert({ tone: 'err', message: res.summary, blockedBy: res.blockedBy, pushResult: res });
                        await loadWorkingTree(effectiveRepo);
                      } finally {
                        setBusyAction('');
                      }
                    }}
                    className="btn-primary"
                  >
                    <Upload className="w-3.5 h-3.5" />
                    Push {workingTree.aheadCount} Commit(s)
                  </button>
                )}
                <button type="button" onClick={() => openInEditor(effectiveRepo).catch(() => {})} className="btn-secondary">
                  <Code2 className="w-3.5 h-3.5" /> Open in VS Code
                </button>
                <button type="button" onClick={() => openInTerminal(effectiveRepo).catch(() => {})} className="btn-secondary">
                  <Terminal className="w-3.5 h-3.5" /> Open Terminal
                </button>
              </div>
            </div>
          ) : (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
              {/* Left Pane: Working Tree w/ Change Filters & Extension Badges (Design Spec download (3).svg) */}
              <div className="lg:col-span-5 surface overflow-hidden">
                <div className="px-4 py-3 border-b border-app-border flex items-center justify-between gap-2">
                  <div>
                    <span className="text-sm font-bold text-app-text">
                      Working tree
                    </span>
                    <span className="ml-2 text-xs text-app-dim">({workingTree.files.length})</span>
                  </div>
                  <div className="flex items-center gap-1">
                    <button
                      type="button"
                      disabled={Boolean(busyAction)}
                      onClick={async () => {
                        setBusyAction('stage-all');
                        try {
                          await stageRepoFiles(effectiveRepo, []);
                          await loadWorkingTree(effectiveRepo);
                        } finally {
                          setBusyAction('');
                        }
                      }}
                      className="btn-ghost py-0.5 px-2 text-[11px]"
                    >
                      Stage all
                    </button>
                    {workingTree.stagedCount > 0 && (
                      <button
                        type="button"
                        disabled={Boolean(busyAction)}
                        onClick={async () => {
                          setBusyAction('unstage-all');
                          try {
                            await unstageRepoFiles(effectiveRepo, []);
                            await loadWorkingTree(effectiveRepo);
                          } finally {
                            setBusyAction('');
                          }
                        }}
                        className="btn-ghost py-0.5 px-2 text-[11px]"
                      >
                        Unstage all
                      </button>
                    )}
                  </div>
                </div>

                {/* Filter strip inside Working tree */}
                <div className="px-3.5 py-2 border-b border-app-border bg-app-input/40 flex items-center gap-1.5 flex-wrap text-[11px]">
                  {(
                    [
                      ['all', `All (${workingTree.files.length})`],
                      ['staged', `Staged (${workingTree.files.filter((f) => f.staged).length})`],
                      ['modified', `Modified (${workingTree.files.filter((f) => f.unstaged && f.status !== 'untracked').length})`],
                      ['untracked', `Untracked (${workingTree.files.filter((f) => f.status === 'untracked').length})`],
                    ] as const
                  ).map(([mode, label]) => (
                    <button
                      key={mode}
                      type="button"
                      onClick={() => setChangeFilter(mode)}
                      className={`px-2 py-0.5 rounded-full font-medium transition-colors ${
                        changeFilter === mode ? 'bg-app-selected text-app-selected-text' : 'text-app-muted hover:text-app-text'
                      }`}
                    >
                      {label}
                    </button>
                  ))}
                </div>

                {/* Staged Section */}
                {(changeFilter === 'all' || changeFilter === 'staged') && workingTree.files.some((f) => f.staged) && (
                  <div>
                    <div className="px-3.5 py-1.5 bg-app-input/70 border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-ok flex items-center justify-between">
                      <span>STAGED ({workingTree.files.filter((f) => f.staged).length})</span>
                    </div>
                    <div className="divide-y divide-app-border">
                      {workingTree.files
                        .filter((f) => f.staged)
                        .map((f) => {
                          const isSel = selectedFile?.path === f.path && selectedFile?.staged;
                          const fileBase = f.path.split('/').pop() || f.path;
                          const ext = fileBase.startsWith('.env') ? 'ENV' : (f.path.split('.').pop() || 'FILE').slice(0, 4).toUpperCase();
                          return (
                            <div
                              key={`s:${f.path}`}
                              className={`px-3.5 py-2.5 flex items-center justify-between gap-2 text-xs transition-colors ${
                                isSel ? 'bg-app-selected/45' : 'hover:bg-app-hover/50'
                              }`}
                            >
                              <button
                                type="button"
                                onClick={async () => {
                                  setSelectedFile({ path: f.path, staged: true });
                                  setDiffLoading(true);
                                  try {
                                    setDiffText(await getFileDiff(effectiveRepo, f.path, true));
                                  } finally {
                                    setDiffLoading(false);
                                  }
                                }}
                                className="min-w-0 flex-1 text-left flex items-center gap-2"
                              >
                                <span className="px-1.5 py-0.5 rounded bg-app-ok/15 text-app-ok font-mono text-[10px] font-bold shrink-0">
                                  {ext}
                                </span>
                                <span className="font-mono text-app-text truncate">{f.path}</span>
                                {f.sensitive && <StatusPill tone="critical" label=".env/Secret" />}
                              </button>
                              <div className="flex items-center gap-1 shrink-0">
                                {f.sensitive && (
                                  <button
                                    type="button"
                                    onClick={async () => {
                                      await addFileToGitignore(effectiveRepo, f.path);
                                      toast(`Added ${f.path} to .gitignore & unstaged safely`, 'success');
                                      await loadWorkingTree(effectiveRepo);
                                    }}
                                    className="btn-secondary py-0.5 px-1.5 text-[11px]"
                                    title="Unstage and add to .gitignore without deleting file"
                                  >
                                    Ignore
                                  </button>
                                )}
                                <button
                                  type="button"
                                  onClick={async () => {
                                    await unstageRepoFiles(effectiveRepo, [f.path]);
                                    await loadWorkingTree(effectiveRepo);
                                  }}
                                  className="btn-ghost p-1"
                                  title="Unstage file"
                                >
                                  <Minus className="w-3.5 h-3.5" />
                                </button>
                              </div>
                            </div>
                          );
                        })}
                    </div>
                  </div>
                )}

                {/* Unstaged / Untracked Section */}
                {changeFilter !== 'staged' && workingTree.files.some((f) => f.unstaged) && (
                  <div>
                    <div className="px-3.5 py-1.5 bg-app-input/70 border-y border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                      CHANGES ({workingTree.files.filter((f) => f.unstaged && (changeFilter === 'all' || (changeFilter === 'untracked' ? f.status === 'untracked' : f.status !== 'untracked'))).length})
                    </div>
                    <div className="divide-y divide-app-border">
                      {workingTree.files
                        .filter((f) => f.unstaged && (changeFilter === 'all' || (changeFilter === 'untracked' ? f.status === 'untracked' : f.status !== 'untracked')))
                        .map((f) => {
                          const isSel = selectedFile?.path === f.path && !selectedFile?.staged;
                          const fileBase = f.path.split('/').pop() || f.path;
                          const ext = fileBase.startsWith('.env') ? 'ENV' : (f.path.split('.').pop() || 'FILE').slice(0, 4).toUpperCase();
                          return (
                            <div
                              key={`u:${f.path}`}
                              className={`px-3.5 py-2.5 flex items-center justify-between gap-2 text-xs transition-colors ${
                                isSel ? 'bg-app-selected/45' : 'hover:bg-app-hover/50'
                              }`}
                            >
                              <button
                                type="button"
                                onClick={async () => {
                                  setSelectedFile({ path: f.path, staged: false });
                                  setDiffLoading(true);
                                  try {
                                    setDiffText(await getFileDiff(effectiveRepo, f.path, false));
                                  } finally {
                                    setDiffLoading(false);
                                  }
                                }}
                                className="min-w-0 flex-1 text-left flex items-center gap-2"
                              >
                                <span className={`px-1.5 py-0.5 rounded font-mono text-[10px] font-bold shrink-0 ${f.sensitive ? 'bg-app-warn/20 text-app-warn' : 'well-indigo'}`}>
                                  {ext}
                                </span>
                                <span className="font-mono text-app-text truncate">{f.path}</span>
                                {f.sensitive && <StatusPill tone="warn" label="Secret Risk" />}
                              </button>
                              <div className="flex items-center gap-1 shrink-0">
                                {f.sensitive && (
                                  <button
                                    type="button"
                                    onClick={async () => {
                                      await addFileToGitignore(effectiveRepo, f.path);
                                      toast(`Added ${f.path} to .gitignore cleanly`, 'success');
                                      await loadWorkingTree(effectiveRepo);
                                    }}
                                    className="btn-secondary py-0.5 px-1.5 text-[11px]"
                                    title="Ignore in .gitignore (keeps local disk file)"
                                  >
                                    Ignore
                                  </button>
                                )}
                                <button
                                  type="button"
                                  onClick={async () => {
                                    await stageRepoFiles(effectiveRepo, [f.path]);
                                    await loadWorkingTree(effectiveRepo);
                                  }}
                                  className="btn-ghost p-1"
                                  title="Stage file"
                                >
                                  <Plus className="w-3.5 h-3.5 text-app-ok" />
                                </button>
                                <button
                                  type="button"
                                  onClick={() => setDiscardTarget(f)}
                                  className="btn-ghost p-1 text-app-err"
                                  title="Discard local changes"
                                >
                                  <Trash2 className="w-3 h-3" />
                                </button>
                              </div>
                            </div>
                          );
                        })}
                    </div>
                  </div>
                )}
              </div>

              {/* Right Pane: Diff Preview (Split vs Unified, Design Spec download (71).svg) & File Safety Check */}
              <div className="lg:col-span-7 space-y-3 min-w-0">
                <div className="surface overflow-hidden">
                  <div className="px-4 py-2.5 border-b border-app-border flex items-center justify-between gap-2 text-xs bg-app-input/40">
                    <span className="font-mono text-app-text truncate">
                      {selectedFile
                        ? `${selectedFile.staged ? 'Staged Diff' : 'Working Diff'}: ${selectedFile.path}`
                        : 'Select a modified file to inspect diff'}
                    </span>
                    <div className="inline-flex items-center gap-1 p-0.5 rounded bg-app-surface border border-app-border shrink-0">
                      <button
                        type="button"
                        onClick={() => setDiffViewMode('split')}
                        className={`px-2 py-0.5 rounded text-[11px] font-medium flex items-center gap-1 ${
                          diffViewMode === 'split' ? 'bg-app-selected text-app-selected-text' : 'text-app-muted hover:text-app-text'
                        }`}
                      >
                        <Columns2 className="w-3 h-3" /> Split
                      </button>
                      <button
                        type="button"
                        onClick={() => setDiffViewMode('unified')}
                        className={`px-2 py-0.5 rounded text-[11px] font-medium ${
                          diffViewMode === 'unified' ? 'bg-app-selected text-app-selected-text' : 'text-app-muted hover:text-app-text'
                        }`}
                      >
                        Unified
                      </button>
                    </div>
                  </div>
                  <div className="max-h-72 overflow-y-auto bg-app-input/30 font-mono text-[11px] leading-relaxed select-text">
                    {diffLoading ? (
                      <div className="p-3 text-app-muted">Loading diff...</div>
                    ) : !diffText ? (
                      <div className="p-3 text-app-dim">Select any file on the left to review changes line by line.</div>
                    ) : diffViewMode === 'unified' ? (
                      <div className="p-3">
                        {diffText.split('\n').map((line, i) => {
                          const cls = line.startsWith('+') && !line.startsWith('+++')
                            ? 'text-app-ok bg-app-ok/10 px-1 rounded-xs'
                            : line.startsWith('-') && !line.startsWith('---')
                            ? 'text-app-err bg-app-err/10 px-1 rounded-xs'
                            : line.startsWith('@@')
                            ? 'text-app-accent-soft'
                            : 'text-app-muted';
                          return (
                            <div key={i} className={`whitespace-pre-wrap break-all ${cls}`}>
                              {line || ' '}
                            </div>
                          );
                        })}
                      </div>
                    ) : (() => {
                      const rows: { oldNo: string; oldLine: string; oldCls: string; newNo: string; newLine: string; newCls: string }[] = [];
                      let oldN = 0;
                      let newN = 0;
                      for (const line of diffText.split('\n')) {
                        if (line.startsWith('diff ') || line.startsWith('index ') || line.startsWith('---') || line.startsWith('+++')) {
                          continue;
                        }
                        const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
                        if (hunk) {
                          oldN = Number(hunk[1]);
                          newN = Number(hunk[2]);
                          rows.push({
                            oldNo: '··',
                            oldLine: line,
                            oldCls: 'text-app-accent-soft bg-app-selected/25',
                            newNo: '··',
                            newLine: '',
                            newCls: 'text-app-accent-soft bg-app-selected/25',
                          });
                        } else if (line.startsWith('-')) {
                          rows.push({
                            oldNo: String(oldN++),
                            oldLine: line.slice(1),
                            oldCls: 'text-app-err bg-app-err/10',
                            newNo: '',
                            newLine: '',
                            newCls: 'bg-app-hover/30',
                          });
                        } else if (line.startsWith('+')) {
                          rows.push({
                            oldNo: '',
                            oldLine: '',
                            oldCls: 'bg-app-hover/30',
                            newNo: String(newN++),
                            newLine: line.slice(1),
                            newCls: 'text-app-ok bg-app-ok/10',
                          });
                        } else {
                          const content = line.startsWith(' ') ? line.slice(1) : line;
                          rows.push({
                            oldNo: oldN > 0 ? String(oldN++) : '',
                            oldLine: content,
                            oldCls: 'text-app-muted',
                            newNo: newN > 0 ? String(newN++) : '',
                            newLine: content,
                            newCls: 'text-app-muted',
                          });
                        }
                      }
                      return (
                        <div className="divide-y divide-app-border/40">
                          {rows.map((r, idx) => (
                            <div key={idx} className="grid grid-cols-2 divide-x divide-app-border">
                              <div className={`px-2 py-0.5 flex gap-2 min-w-0 ${r.oldCls}`}>
                                <span className="w-7 text-right text-app-dim shrink-0 select-none">{r.oldNo}</span>
                                <span className="whitespace-pre-wrap break-all">{r.oldLine || ' '}</span>
                              </div>
                              <div className={`px-2 py-0.5 flex gap-2 min-w-0 ${r.newCls}`}>
                                <span className="w-7 text-right text-app-dim shrink-0 select-none">{r.newNo}</span>
                                <span className="whitespace-pre-wrap break-all">{r.newLine || ' '}</span>
                              </div>
                            </div>
                          ))}
                        </div>
                      );
                    })()}
                  </div>
                </div>

                {/* FILE SAFETY CHECK box (Design Spec download (3).svg) */}
                <div className="p-3.5 rounded-[10px] border border-app-border bg-app-surface flex items-center justify-between gap-3 text-xs">
                  <div className="space-y-0.5 min-w-0">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">File Safety Check</div>
                    <div className="text-app-muted">
                      {workingTree.files.some((f) => f.sensitive)
                        ? 'Sensitive .env file detected in working tree — stage guard active.'
                        : 'No raw .env files in staged changes · author email checked before commit.'}
                    </div>
                  </div>
                  <StatusPill
                    tone={workingTree.files.some((f) => f.sensitive) ? 'warn' : 'ok'}
                    label={workingTree.files.some((f) => f.sensitive) ? 'Secret detected' : 'Safe to stage'}
                  />
                </div>
              </div>

              {/* Full-Width Bottom Commit Changes Card (Design Spec download (3).svg) */}
              <form
                onSubmit={async (e) => {
                  e.preventDefault();
                  if (!commitMsg.trim()) return;
                  setBusyAction('commit');
                  setShipAlert(null);
                  try {
                    const stageAllIfNoneStaged = workingTree.stagedCount === 0;
                    const res = await safeCommitRepo(effectiveRepo, commitMsg.trim(), stageAllIfNoneStaged, false);
                    if (!res.success) {
                      setShipAlert({ tone: 'warn', message: res.summary, blockedBy: res.blockedBy });
                      return;
                    }
                    setCommitMsg('');
                    toast(res.summary, 'success');
                    await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusyAction('');
                  }
                }}
                className="lg:col-span-12 surface p-4 grid grid-cols-1 lg:grid-cols-12 gap-4 items-center"
              >
                <div className="lg:col-span-6 space-y-2.5">
                  <div className="flex items-center justify-between">
                    <span className="text-sm font-bold text-app-text">Commit changes</span>
                    <button
                      type="button"
                      disabled={Boolean(busyAction)}
                      onClick={async () => {
                        setBusyAction('suggest');
                        try {
                          const sug = await suggestCommitMessage(effectiveRepo);
                          setCommitMsg(sug.message);
                          toast(
                            `Drafted via ${sug.provider}${sug.timedOut ? ' (timeout fallback)' : ''}`,
                            'info'
                          );
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusyAction('');
                        }
                      }}
                      className="btn-ghost py-0.5 text-xs text-app-accent-soft"
                      title="Draft commit message from scrubbed staged diff"
                    >
                      {busyAction === 'suggest' ? (
                        <Loader2 className="w-3.5 h-3.5 animate-spin" />
                      ) : (
                        <Sparkles className="w-3.5 h-3.5" />
                      )}
                      Suggest message
                    </button>
                  </div>
                  <input
                    value={commitMsg}
                    onChange={(e) => setCommitMsg(e.target.value)}
                    placeholder="Short commit message..."
                    className="input font-mono text-xs"
                  />
                  <div className="px-3 py-1.5 rounded-[8px] bg-app-ok/10 border border-app-ok/30 text-xs text-app-ok flex items-center gap-2">
                    <span className="w-2 h-2 rounded-full bg-app-ok shrink-0" />
                    <span className="truncate">
                      Committing as <strong>{inspection?.effectiveName || 'Unset'}</strong> &lt;{inspection?.effectiveEmail || 'unset'}&gt;
                    </span>
                  </div>
                </div>

                <div className="lg:col-span-3 p-3 rounded-[9px] bg-app-input border border-app-border space-y-1 text-xs">
                  <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Commit summary</div>
                  <div className="flex justify-between gap-2">
                    <span className="text-app-muted">Branch</span>
                    <span className="font-mono text-app-text">{workingTree.currentBranch || 'main'}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-app-muted">Files ready</span>
                    <span className="font-medium text-app-text">
                      {workingTree.stagedCount > 0 ? `${workingTree.stagedCount} staged` : `${workingTree.files.length} working`}
                    </span>
                  </div>
                </div>

                <div className="lg:col-span-3 flex flex-col gap-2">
                  <button
                    type="button"
                    disabled={!commitMsg.trim() || Boolean(busyAction)}
                    onClick={async () => {
                      if (!commitMsg.trim()) return;
                      setBusyAction('commit-push');
                      setShipAlert(null);
                      try {
                        const stageAllIfNoneStaged = workingTree.stagedCount === 0;
                        const cRes = await safeCommitRepo(effectiveRepo, commitMsg.trim(), stageAllIfNoneStaged, false);
                        if (!cRes.success) {
                          setShipAlert({ tone: 'warn', message: cRes.summary, blockedBy: cRes.blockedBy });
                          return;
                        }
                        setCommitMsg('');
                        const pRes = await safePushRepo(effectiveRepo, false);
                        if (!pRes.success) {
                          setShipAlert({ tone: 'err', message: pRes.summary, blockedBy: pRes.blockedBy, pushResult: pRes });
                          toast(`${cRes.summary} — push needs review`, 'warning');
                        } else {
                          toast(`${cRes.summary} & pushed cleanly`, 'success');
                        }
                        await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setBusyAction('');
                      }
                    }}
                    className="btn-primary w-full"
                  >
                    {busyAction === 'commit-push' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    <Upload className="w-3.5 h-3.5" />
                    Commit &amp; Push
                  </button>
                  <div className="flex gap-2">
                    <button
                      type="submit"
                      disabled={!commitMsg.trim() || Boolean(busyAction)}
                      className="btn-secondary flex-1 text-xs"
                    >
                      {workingTree.stagedCount > 0 ? 'Commit Staged' : 'Commit Local'}
                    </button>
                    <button
                      type="button"
                      onClick={() => selectSubTab('identity')}
                      className="btn-ghost text-xs"
                    >
                      Review identity
                    </button>
                  </div>
                </div>
              </form>
            </div>
          )}
        </div>
      )}

      {/* SUB-TAB: .ENV VAULT & TEAMMATE SSH SHARING */}
      {subTab === 'env' && <EnvPanel key={effectiveRepo} repoPath={effectiveRepo} />}

      {/* SUB-TAB 2: IDENTITY & AUTH */}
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
                onClick={() => selectSubTab('history')}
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
                    disabled={Boolean(busyAction) || (!isSSHRemote && !activeAcctObj?.ssh_key_id && !activeAcctObj?.ssh_ready)}
                    title={
                      !isSSHRemote && !activeAcctObj?.ssh_key_id && !activeAcctObj?.ssh_ready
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

      {/* SUB-TAB 3: HISTORY, BRANCHES, REMOTES & CONFIG (Design Specs download (66) & (67)) */}
      {subTab === 'history' && (
        <div className="space-y-4">
          <div className="flex items-center justify-between flex-wrap gap-2">
            <div className="inline-flex p-0.5 rounded-[8px] bg-app-surface border border-app-border text-xs">
              {(
                [
                  ['overview', 'Commits & Checkpoints'],
                  ['branches', `Branches (${branches.length})`],
                  ['remotes', `Remotes (${detailedRemotes.length || remotes.length})`],
                ] as const
              ).map(([panel, label]) => (
                <button
                  key={panel}
                  type="button"
                  onClick={() => setHistorySubPanel(panel)}
                  className={`px-3 py-1.5 rounded-[6px] font-medium transition-colors ${
                    historySubPanel === panel
                      ? 'bg-app-selected text-app-selected-text'
                      : 'text-app-muted hover:text-app-text'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>

          {historySubPanel === 'branches' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
              <div className="lg:col-span-8 surface overflow-hidden">
                <div className="px-4 py-3 border-b border-app-border flex items-center justify-between gap-2">
                  <span className="text-xs font-bold text-app-text">Local branches</span>
                  <button type="button" onClick={() => setNewBranchOpen(true)} className="btn-primary py-1 text-xs">
                    <Plus className="w-3.5 h-3.5" /> Create branch
                  </button>
                </div>
                {branches.length === 0 ? (
                  <div className="p-6 text-xs text-app-muted text-center">No branches detected yet.</div>
                ) : (
                  <table className="w-full text-left border-collapse text-xs">
                    <thead>
                      <tr className="border-b border-app-border text-[10px] font-bold uppercase text-app-dim">
                        <th className="py-2 px-4">Branch</th>
                        <th className="py-2 px-3">Upstream</th>
                        <th className="py-2 px-3">Ahead</th>
                        <th className="py-2 px-4 text-right">Action</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-app-border">
                      {branches.map((b) => (
                        <tr key={b.name} className={b.current ? 'bg-app-selected/25' : 'hover:bg-app-hover/50'}>
                          <td className="py-2.5 px-4 font-mono font-semibold text-app-text flex items-center gap-2">
                            <span>{b.name}</span>
                            {b.current && <span className="pill-accent text-[10px]">CURRENT</span>}
                          </td>
                          <td className="py-2.5 px-3 font-mono text-app-muted">{b.upstream || 'No upstream'}</td>
                          <td className="py-2.5 px-3">
                            <StatusPill tone={b.ahead > 0 ? 'info' : 'ok'} label={b.ahead > 0 ? `Ahead ${b.ahead}` : 'Up to date'} />
                          </td>
                          <td className="py-2.5 px-4 text-right">
                            {!b.current && (
                              <button
                                type="button"
                                onClick={async () => {
                                  await switchOrCreateBranch(effectiveRepo, b.name, false);
                                  await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo)]);
                                  toast(`Switched to '${b.name}'`, 'success');
                                }}
                                className="btn-secondary py-1 text-[11px]"
                              >
                                Checkout
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
              <div className="lg:col-span-4 surface p-4 space-y-3 text-xs">
                <div className="text-xs font-bold text-app-text">Branch details</div>
                <div className="p-3 rounded-[8px] bg-app-input border border-app-border space-y-1">
                  <div className="font-mono font-bold text-app-text">{workingTree?.currentBranch || 'main'}</div>
                  <div className="text-app-muted">Current checked-out branch</div>
                </div>
                <div className="p-3 rounded-[8px] bg-app-input border border-app-border space-y-1">
                  <div className="flex justify-between">
                    <span className="text-app-muted">Ahead</span>
                    <span className="font-mono font-semibold text-app-text">{workingTree?.aheadCount || 0}</span>
                  </div>
                  <div className="flex justify-between">
                    <span className="text-app-muted">Behind</span>
                    <span className="font-mono font-semibold text-app-text">{workingTree?.behindCount || 0}</span>
                  </div>
                </div>
              </div>
            </div>
          )}

          {historySubPanel === 'remotes' && (
            <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
              <div className="lg:col-span-8 surface overflow-hidden">
                <div className="px-4 py-3 border-b border-app-border flex items-center justify-between gap-2">
                  <span className="text-xs font-bold text-app-text">Configured remotes</span>
                  <button type="button" onClick={() => selectSubTab('identity')} className="btn-secondary py-1 text-xs">
                    Manage Auth Mapping →
                  </button>
                </div>
                {(detailedRemotes.length > 0 ? detailedRemotes : remotes).length === 0 ? (
                  <div className="p-6 text-xs text-app-muted text-center">No remotes configured in this repository yet.</div>
                ) : (
                  <table className="w-full text-left border-collapse text-xs">
                    <thead>
                      <tr className="border-b border-app-border text-[10px] font-bold uppercase text-app-dim">
                        <th className="py-2 px-4">Name</th>
                        <th className="py-2 px-3">Protocol</th>
                        <th className="py-2 px-3">Account</th>
                        <th className="py-2 px-4 text-right">Switch Protocol</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-app-border">
                      {remotes.map((r) => {
                        const det = detailedRemotes.find((d) => d.name === r.name);
                        return (
                          <tr key={r.name} className="hover:bg-app-hover/50">
                            <td className="py-3 px-4">
                              <div className="font-mono font-semibold text-app-text">{r.name}</div>
                              <div className="font-mono text-[11px] text-app-dim break-all">{det?.fetchUrl || r.url}</div>
                            </td>
                            <td className="py-3 px-3">
                              <StatusPill tone={r.protocol === 'ssh' ? 'info' : 'muted'} withIcon={false} label={r.protocol.toUpperCase()} />
                            </td>
                            <td className="py-3 px-3 text-app-text">{r.expectedAccount || 'Local'}</td>
                            <td className="py-3 px-4 text-right">
                              {accounts.length > 0 && activeAcctChoice && (
                                <button
                                  type="button"
                                  disabled={r.protocol === 'https' && !activeAcctObj?.ssh_key_id && !activeAcctObj?.ssh_ready}
                                  onClick={() => {
                                    const fixId = r.protocol === 'ssh' ? 'switch-remote-https' : 'switch-remote-ssh';
                                    void previewAndRun(fixId, fixId, activeAcctChoice, '', async () => {
                                      await onApplyFix(fixId, { account: activeAcctChoice, remote: r.name });
                                    });
                                  }}
                                  className="btn-secondary py-1 text-[11px]"
                                >
                                  {r.protocol === 'ssh' ? 'Use HTTPS' : 'Use SSH'}
                                </button>
                              )}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                )}
              </div>
              <div className="lg:col-span-4 surface p-4 space-y-3 text-xs">
                <div className="text-xs font-bold text-app-text">Authentication context</div>
                <div className="p-3 rounded-[8px] bg-app-input border border-app-border space-y-1">
                  <div className="font-semibold text-app-text">{activeAcctChoice || 'Unbound'}</div>
                  <div className="text-app-muted">{isSSHRemote ? 'SSH key authentication' : credIsolated ? 'Per-repo isolated PAT' : 'OS credential cache'}</div>
                </div>
                <button
                  type="button"
                  disabled={authTesting}
                  onClick={async () => {
                    setAuthTesting(true);
                    try {
                      setAuthTestRes(await testRepoAuth(effectiveRepo));
                    } finally {
                      setAuthTesting(false);
                    }
                  }}
                  className="btn-primary w-full"
                >
                  Test Connection
                </button>
              </div>
            </div>
          )}

          {historySubPanel === 'overview' && (
            <>
          {/* Invisible Pre-AI Safety Checkpoints */}
          <div className="surface overflow-hidden">
            <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
              <div className="space-y-0.5">
                <div className="text-xs font-semibold text-app-text flex items-center gap-2">
                  <RotateCcw className="w-3.5 h-3.5 text-app-accent-soft" />
                  Pre-AI Safety Checkpoints ({checkpoints.length}/20)
                </div>
                <p className="text-[11px] text-app-dim">
                  Invisible restore points outside branch history (auto-pruned after 24h; never includes .env).
                </p>
              </div>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  value={checkpointLabel}
                  onChange={(e) => setCheckpointLabel(e.target.value)}
                  placeholder="Optional label (e.g., before refactor)"
                  className="input py-1 text-xs w-64"
                />
                <button
                  type="button"
                  disabled={Boolean(busyAction)}
                  onClick={async () => {
                    setBusyAction('ckpt-save');
                    try {
                      const cp = await createCheckpoint(effectiveRepo, checkpointLabel.trim());
                      setCheckpointLabel('');
                      toast(`Saved checkpoint ${cp.id}`, 'success');
                      await loadCommits(effectiveRepo);
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusyAction('');
                    }
                  }}
                  className="btn-secondary py-1"
                >
                  Save Snapshot
                </button>
              </div>
            </div>
            {checkpoints.length > 0 && (
              <div className="divide-y divide-app-border max-h-44 overflow-y-auto">
                {checkpoints.map((cp) => (
                  <div key={cp.id} className="px-4 py-2 flex items-center justify-between gap-3 text-xs">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="font-mono text-[11px] text-app-accent-soft">{cp.id}</span>
                        <span className="font-medium text-app-text truncate">{cp.message}</span>
                        {cp.beforeRestore && <StatusPill tone="muted" withIcon={false} label="Undo Backup" />}
                      </div>
                      <div className="text-[11px] text-app-dim font-mono">
                        {cp.branch} · {new Date(cp.createdAt).toLocaleString()}
                      </div>
                    </div>
                    <button
                      type="button"
                      disabled={Boolean(busyAction)}
                      onClick={async () => {
                        setBusyAction(`ckpt-restore:${cp.id}`);
                        try {
                          const res = await restoreCheckpoint(effectiveRepo, cp.id);
                          toast(
                            `Restored ${res.restoredRef}${res.safetyUndoRef ? ` (undo backup: ${res.safetyUndoRef})` : ''}`,
                            'success'
                          );
                          await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusyAction('');
                        }
                      }}
                      className="btn-ghost py-1 shrink-0"
                    >
                      Restore
                    </button>
                  </div>
                ))}
              </div>
            )}
          </div>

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
                <div className="inline-flex rounded-[7px] border border-app-border bg-app-input p-0.5 text-[11px]">
                  <button
                    type="button"
                    onClick={() => setHistoryViewMode('graph')}
                    className={`px-2 py-0.5 rounded font-medium ${
                      historyViewMode === 'graph' ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted'
                    }`}
                  >
                    Graph View
                  </button>
                  <button
                    type="button"
                    onClick={() => setHistoryViewMode('list')}
                    className={`px-2 py-0.5 rounded font-medium ${
                      historyViewMode === 'list' ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted'
                    }`}
                  >
                    Author Audit
                  </button>
                </div>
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
            ) : historyViewMode === 'graph' && commitGraphNodes.length > 0 ? (
              <div className="divide-y divide-app-border">
                {commitGraphNodes.map((n, idx) => {
                  const isMerge = (n.parents?.length || 0) > 1;
                  return (
                    <div key={n.hash} className="px-4 py-2.5 flex items-center justify-between gap-3 hover:bg-app-hover/40 text-xs">
                      <div className="flex items-center gap-3 min-w-0">
                        {/* Visual Commit Rail */}
                        <div className="flex items-center gap-1 shrink-0 w-7 justify-center relative">
                          <span
                            className={`w-2.5 h-2.5 rounded-full border-2 ${
                              n.refs?.length
                                ? 'bg-app-accent border-app-accent'
                                : isMerge
                                ? 'bg-app-warn border-app-warn'
                                : 'bg-app-surface border-app-accent-soft'
                            }`}
                          />
                          {idx < commitGraphNodes.length - 1 && (
                            <span className="sr-only">to parent</span>
                          )}
                        </div>
                        <div className="min-w-0">
                          <div className="flex items-center gap-2 flex-wrap">
                            <span className="pill-accent font-mono">{n.shortHash}</span>
                            {n.refs?.map((rf) => (
                              <span key={rf} className="pill-ok font-mono text-[10px]">
                                {rf}
                              </span>
                            ))}
                            <span className="font-medium text-app-text truncate">{n.subject}</span>
                          </div>
                          <div className="text-[11px] font-mono text-app-muted mt-0.5 truncate">
                            {n.authorName} &lt;{n.authorEmail}&gt; · {new Date(n.date).toLocaleDateString()}
                          </div>
                        </div>
                      </div>
                      <button
                        type="button"
                        onClick={() =>
                          setRevertOpTarget({
                            hash: n.hash,
                            shortHash: n.shortHash,
                            authorName: n.authorName,
                            authorEmail: n.authorEmail,
                            committerName: n.authorName,
                            committerEmail: n.authorEmail,
                            subject: n.subject,
                            date: n.date,
                            isPushed: n.isPushed,
                          })
                        }
                        className="btn-secondary py-1 px-2.5 text-[11px] shrink-0"
                      >
                        <RotateCcw className="w-3 h-3" /> Recover / Revert...
                      </button>
                    </div>
                  );
                })}
              </div>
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
                            onClick={() => setRevertOpTarget(c)}
                            className="btn-ghost py-1"
                            title="Revert or soft-reset safely by outcome"
                          >
                            <RotateCcw className="w-3.5 h-3.5" />
                            Recover...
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
          {/* REMOTES & CONFIG SOURCES */}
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
                        disabled={r.protocol === 'https' && !activeAcctObj?.ssh_key_id && !activeAcctObj?.ssh_ready}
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
            </>
          )}
        </div>
      )}

      {/* Confirm Discard Working Tree Changes */}
      <ConfirmModal
        open={Boolean(discardTarget)}
        onClose={() => setDiscardTarget(null)}
        onConfirm={async () => {
          if (!discardTarget) return;
          const target = discardTarget;
          setDiscardTarget(null);
          setBusyAction('discard');
          try {
            await discardRepoFiles(effectiveRepo, [target.path]);
            toast(`Discarded changes in ${target.path}`, 'info');
            await Promise.all([loadWorkingTree(effectiveRepo), onRefresh()]);
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusyAction('');
          }
        }}
        danger
        title={`Discard changes in ${discardTarget?.path || 'file'}?`}
        description={
          discardTarget?.status === 'untracked'
            ? 'This permanently removes the untracked file from disk.'
            : 'This reverts uncommitted edits in this file back to the last commit.'
        }
        confirmLabel="Discard Changes"
      />

      {/* Confirm Soft Undo Last Commit */}
      <ConfirmModal
        open={confirmUndoOpen}
        onClose={() => setConfirmUndoOpen(false)}
        onConfirm={async () => {
          setConfirmUndoOpen(false);
          setBusyAction('undo');
          try {
            const msg = await undoLastCommitSoft(effectiveRepo);
            toast(msg, 'success');
            await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusyAction('');
          }
        }}
        title="Undo Last Commit (Keep Changes Staged)?"
        description="Creates a safety snapshot ref (refs/gitm-undo) and resets HEAD~1 softly. None of your code changes will be lost."
        confirmLabel="Undo Last Commit"
      />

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
              <span>
                This commit is already pushed. Editing it rewrites history and requires{' '}
                <code className="font-mono">git push --force-with-lease</code>.
              </span>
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
              <span>
                This commit is already pushed. Changing author rewrites history and requires{' '}
                <code className="font-mono">git push --force-with-lease</code>.
              </span>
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

      {/* Modal: Pull Integration Strategy (Design Spec download (79).svg) */}
      <Modal
        open={pullStrategyOpen}
        onClose={() => setPullStrategyOpen(false)}
        title="Choose how to integrate remote changes"
      >
        <div className="space-y-3 text-xs">
          <p className="text-app-muted">Select a pull strategy for syncing <code className="font-mono">{effectiveRepo}</code>:</p>
          <div className="space-y-2">
            <button
              type="button"
              disabled={Boolean(busyAction)}
              onClick={async () => {
                setPullStrategyOpen(false);
                setBusyAction('sync');
                try {
                  const res = await safeSyncRepoWithStrategy(effectiveRepo, 'rebase');
                  toast(res.summary, res.success ? 'success' : 'warning');
                  await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
                } finally {
                  setBusyAction('');
                }
              }}
              className="w-full p-3.5 rounded-[10px] border border-app-border hover:border-app-accent text-left bg-app-surface space-y-1 transition-colors"
            >
              <div className="font-semibold text-app-text">Rebase + Auto-Stash (Recommended)</div>
              <div className="text-app-muted">Saves local edits safely, replays your unpushed commits cleanly on top of upstream history.</div>
            </button>
            <button
              type="button"
              disabled={Boolean(busyAction)}
              onClick={async () => {
                setPullStrategyOpen(false);
                setBusyAction('sync');
                try {
                  const res = await safeSyncRepoWithStrategy(effectiveRepo, 'merge');
                  toast(res.summary, res.success ? 'success' : 'warning');
                  await Promise.all([loadWorkingTree(effectiveRepo), loadCommits(effectiveRepo), onRefresh()]);
                } finally {
                  setBusyAction('');
                }
              }}
              className="w-full p-3.5 rounded-[10px] border border-app-border hover:border-app-accent text-left bg-app-surface space-y-1 transition-colors"
            >
              <div className="font-semibold text-app-text">Merge Commit</div>
              <div className="text-app-muted">Preserves both local and remote histories and creates a standard merge commit when needed.</div>
            </button>
          </div>
        </div>
      </Modal>

      {/* Modal: 3-Way Interactive Merge Conflict Editor (Design Spec download (72).svg) */}
      <Modal
        open={conflictModalOpen}
        onClose={() => setConflictModalOpen(false)}
        title={`Merge Conflict Editor — ${conflictTargetPath || 'Conflicted Files'}`}
        width="max-w-3xl"
      >
        <div className="space-y-3 text-xs">
          {workingTree && (
            <div className="flex items-center gap-1.5 flex-wrap">
              {workingTree.files
                .filter((f) => f.code.includes('U') || f.status.toLowerCase().includes('conflict'))
                .map((cf) => (
                  <button
                    key={cf.path}
                    type="button"
                    onClick={async () => {
                      setConflictTargetPath(cf.path);
                      setConflictManualMode(false);
                      setConflictLoading(true);
                      try {
                        const det = await getConflictFileDetail(effectiveRepo, cf.path);
                        setConflictDetail(det);
                        setConflictManualText(det.rawContent);
                      } finally {
                        setConflictLoading(false);
                      }
                    }}
                    className={`px-2.5 py-1 rounded-[7px] font-mono ${
                      conflictTargetPath === cf.path ? 'bg-app-selected text-app-selected-text font-semibold' : 'bg-app-input text-app-muted'
                    }`}
                  >
                    {cf.path}
                  </button>
                ))}
            </div>
          )}

          {conflictLoading ? (
            <div className="py-8 text-center text-app-muted">Parsing conflict markers...</div>
          ) : !conflictDetail ? (
            <div className="surface p-6 text-center text-app-muted">Select a conflicted file above to inspect markers.</div>
          ) : conflictManualMode ? (
            <div className="space-y-2">
              <textarea
                rows={12}
                value={conflictManualText}
                onChange={(e) => setConflictManualText(e.target.value)}
                className="input font-mono text-xs"
              />
              <div className="flex justify-end gap-2">
                <button type="button" onClick={() => setConflictManualMode(false)} className="btn-secondary">
                  Back to Side-by-Side
                </button>
                <button
                  type="button"
                  onClick={async () => {
                    try {
                      await resolveConflictFile(effectiveRepo, conflictDetail.filePath, 'manual', conflictManualText);
                      toast(`Resolved & staged ${conflictDetail.filePath}`, 'success');
                      setConflictModalOpen(false);
                      await loadWorkingTree(effectiveRepo);
                    } catch (err) {
                      toast(String(err), 'error');
                    }
                  }}
                  className="btn-primary"
                >
                  Save Manual Resolution &amp; Stage
                </button>
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              {conflictDetail.hunks.length === 0 ? (
                <div className="p-4 rounded bg-app-input border border-app-border text-app-muted">
                  No standard conflict markers found; switch to Manual Edit if needed.
                </div>
              ) : (
                <div className="space-y-3 max-h-80 overflow-y-auto pr-1">
                  {conflictDetail.hunks.map((h) => (
                    <div key={h.index} className="surface overflow-hidden">
                      <div className="grid grid-cols-2 divide-x divide-app-border border-b border-app-border bg-app-input/70 text-[11px] font-mono">
                        <div className="px-3 py-1.5 text-app-accent-soft font-semibold">CURRENT · {h.currentLabel}</div>
                        <div className="px-3 py-1.5 text-app-ok font-semibold">INCOMING · {h.incomingLabel}</div>
                      </div>
                      <div className="grid grid-cols-2 divide-x divide-app-border font-mono text-[11px]">
                        <pre className="p-3 overflow-x-auto whitespace-pre-wrap text-app-text bg-app-accent/5">{h.currentText || ' '}</pre>
                        <pre className="p-3 overflow-x-auto whitespace-pre-wrap text-app-text bg-app-ok/5">{h.incomingText || ' '}</pre>
                      </div>
                    </div>
                  ))}
                </div>
              )}

              <div className="flex items-center justify-between gap-2 flex-wrap pt-2 border-t border-app-border">
                <span className="text-[11px] text-app-muted">
                  {detailedRemotes.length > 0 ? `Remote: ${detailedRemotes[0].name}` : 'Apply resolution and mark file resolved:'}
                </span>
                <div className="flex items-center gap-2 flex-wrap">
                  {(['current', 'incoming', 'both'] as const).map((strategy) => (
                    <button
                      key={strategy}
                      type="button"
                      onClick={async () => {
                        try {
                          await resolveConflictFile(effectiveRepo, conflictDetail.filePath, strategy);
                          toast(`Resolved '${conflictDetail.filePath}' (${strategy}) & staged`, 'success');
                          setConflictModalOpen(false);
                          await loadWorkingTree(effectiveRepo);
                        } catch (err) {
                          toast(String(err), 'error');
                        }
                      }}
                      className={strategy === 'current' ? 'btn-secondary py-1' : 'btn-primary py-1'}
                    >
                      Accept {strategy}
                    </button>
                  ))}
                  <button
                    type="button"
                    onClick={() => setConflictManualMode(true)}
                    className="btn-ghost py-1"
                  >
                    Edit manually
                  </button>
                </div>
              </div>
            </div>
          )}
        </div>
      </Modal>

      {/* Modal: Outcome-Based History Recovery (Design Spec download (73).svg) */}
      <Modal
        open={Boolean(revertOpTarget)}
        onClose={() => setRevertOpTarget(null)}
        title={`Recover Commit: ${revertOpTarget?.shortHash || ''}`}
      >
        {revertOpTarget && (
          <div className="space-y-3 text-xs">
            <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
              <div className="font-semibold text-app-text">{revertOpTarget.subject}</div>
              <div className="font-mono text-[11px] text-app-muted mt-0.5">
                {revertOpTarget.authorName} &lt;{revertOpTarget.authorEmail}&gt;
              </div>
            </div>
            <button
              type="button"
              disabled={busyAction === 'revert-commit'}
              onClick={async () => {
                setBusyAction('revert-commit');
                try {
                  await revertRepoCommit(effectiveRepo, revertOpTarget.hash);
                  toast(`Created revert commit undoing ${revertOpTarget.shortHash}`, 'success');
                  setRevertOpTarget(null);
                  await Promise.all([loadCommits(effectiveRepo), loadWorkingTree(effectiveRepo)]);
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusyAction('');
                }
              }}
              className="w-full p-3.5 rounded-[10px] border border-app-border hover:border-app-accent text-left bg-app-surface space-y-1 transition-colors"
            >
              <div className="font-semibold text-app-text">Revert commit (Safe on shared branches)</div>
              <div className="text-app-muted">Creates a new commit that cleanly undoes the changes without rewriting existing history.</div>
            </button>
            <button
              type="button"
              disabled={!workingTree?.canUndoCommit}
              onClick={() => {
                setRevertOpTarget(null);
                setConfirmUndoOpen(true);
              }}
              className="w-full p-3.5 rounded-[10px] border border-app-border hover:border-app-accent text-left bg-app-surface space-y-1 transition-colors disabled:opacity-50"
            >
              <div className="font-semibold text-app-text">Soft reset HEAD~1 (Local unpushed work only)</div>
              <div className="text-app-muted">Uncommits the latest local commit while keeping all edited files staged cleanly.</div>
            </button>
          </div>
        )}
      </Modal>
    </div>
  );
}
