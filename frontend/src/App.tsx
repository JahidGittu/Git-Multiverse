import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  Copy,
  FolderGit2,
  FolderOpen,
  HelpCircle,
  KeyRound,
  Laptop,
  LayoutDashboard,
  Minus,
  Moon,
  PanelLeft,
  Plus,
  RefreshCw,
  Search,
  Settings2,
  ShieldCheck,
  Square,
  Sun,
  Terminal,
  UserCheck,
  Wrench,
  X,
} from 'lucide-react';
import { ToastProvider, useToast } from './components/Toast';
import BrandMark from './components/BrandMark';
import SplashOverlay from './components/SplashOverlay';
import CommandPalette, { type CommandItem } from './components/CommandPalette';
import ActivityDrawer from './components/ActivityDrawer';
import ErrorBoundary from './components/ErrorBoundary';
import Modal from './components/Modal';
import DiagnoseErrorModal from './components/DiagnoseErrorModal';
import OverviewView, { repoBelongsToAccount } from './views/OverviewView';
import WorkspaceView, { type NavPage } from './views/WorkspaceView';
import AccountsView from './views/AccountsView';
import { CloneAndNewModal } from './views/RepositoriesView';
import SystemView from './views/SystemView';
import SetupWizardView from './views/SetupWizardView';
import UninstallWizardView from './views/UninstallWizardView';
import AuthPickerView from './views/AuthPickerView';
import DevicesSyncView from './views/DevicesSyncView';

import {
  analyzeError,
  applyRescueFix,
  getAccounts,
  getAuditLogs,
  getBootMode,
  getCloneHistory,
  getDashboardStats,
  getDirectoryRules,
  getInitialRepo,
  getPatterns,
  getSSHKeys,
  getWorkbenchState,
  importGitAccounts,
  inspectRepoConfig,
  isWailsRuntime,
  launchUninstallerAndQuit,
  listGitHubVaultSnapshots,
  runInstallation,
  saveWorkbenchState,
  scanRepositories,
  selectDirectory,
  shouldShowInstaller,
  switchProfile,
  unsetRepoConfig,
  windowClose,
  windowIsMaximized,
  windowMinimize,
  windowToggleMaximize,
} from './api';
import type {
  Account,
  AuditLog,
  CloneEntry,
  DashboardStats,
  DirectoryRule,
  GitHubVaultSnapshotSummary,
  OutputLogEntry,
  Pattern,
  RepoConfigInspection,
  RepoScanResult,
  SSHKey,
  WorkbenchUIState,
} from './api/types';

const DEFAULT_UI_STATE: WorkbenchUIState = {
  windowWidth: 1240,
  windowHeight: 800,
  maximized: false,
  zoomLevel: 1.0,
  theme: 'dark',
  explorerOpen: true,
  outputOpen: false,
  activeTab: 'overview',
  activeRepo: '',
  accountsSub: 'profiles',
  reposSub: 'clone',
  systemSub: 'general',
};

function clampZoom(z: number): number {
  const rounded = Math.round(z * 10) / 10;
  return Math.min(1.5, Math.max(0.7, rounded));
}

function normalizePage(tab?: string): NavPage {
  if (tab === 'workspace' || tab === 'accounts' || tab === 'devices' || tab === 'system') return tab;
  if (tab === 'rules') return 'accounts';
  if (tab === 'guard') return 'system';
  return 'overview';
}

function normalizeAccountsSub(
  tab?: string,
  sub?: string
): 'profiles' | 'ssh' | 'rules' | 'workspaces' | 'oauth' {
  if (tab === 'rules' || sub === 'rules') return 'rules';
  if (sub === 'ssh') return 'ssh';
  if (sub === 'workspaces') return 'workspaces';
  return 'profiles';
}

function normalizeSystemSub(
  tab?: string,
  sub?: string
): 'general' | 'cli' | 'health' | 'backup' {
  if (tab === 'guard' || sub === 'health' || sub === 'backup') return 'health';
  if (sub === 'cli') return 'cli';
  return 'general';
}

function normalizeTheme(t?: string): 'dark' | 'light' {
  return t === 'light' ? 'light' : 'dark';
}

function normalizeReposSub(sub?: string): 'clone' | 'rules' {
  return sub === 'rules' ? 'rules' : 'clone';
}

function BootShell() {
  const [bootMode, setBootMode] = useState<'installer' | 'uninstaller' | 'auth-picker' | 'workbench' | null>(null);
  const [initialState, setInitialState] = useState<WorkbenchUIState | null>(null);

  useEffect(() => {
    let alive = true;
    (async () => {
      const mode = await getBootMode().catch(() => 'workbench' as const);
      if (!alive) return;
      if (mode === 'installer') {
        setBootMode('installer');
        return;
      }
      if (mode === 'uninstaller') {
        setBootMode('uninstaller');
        return;
      }
      if (mode === 'auth-picker') {
        setBootMode('auth-picker');
        return;
      }
      const saved = await getWorkbenchState().catch(() => DEFAULT_UI_STATE);
      if (!alive) return;
      setInitialState({
        ...DEFAULT_UI_STATE,
        ...saved,
        theme: normalizeTheme(saved?.theme),
        activeTab: normalizePage(saved?.activeTab),
        accountsSub: normalizeAccountsSub(saved?.activeTab, saved?.accountsSub),
        reposSub: normalizeReposSub(saved?.reposSub),
        systemSub: normalizeSystemSub(saved?.activeTab, saved?.systemSub),
      });
      setBootMode('workbench');
    })();
    return () => {
      alive = false;
    };
  }, []);

  if (bootMode === null || (bootMode === 'workbench' && initialState === null)) {
    const isCompactPopup =
      typeof window !== 'undefined' && window.innerWidth <= 700 && window.innerHeight <= 520;
    if (isCompactPopup) {
      return <div className="h-screen w-screen bg-app-chrome" />;
    }
    return (
      <SplashOverlay
        visible
        stageText={bootMode === 'workbench' ? 'Restoring workspace layout...' : 'Initializing workspace...'}
        progress={bootMode === 'workbench' ? 38 : 22}
      />
    );
  }
  if (bootMode === 'installer') {
    return (
      <SetupWizardView
        onEnterWorkbench={async () => {
          const saved = await getWorkbenchState().catch(() => DEFAULT_UI_STATE);
          setInitialState({
            ...DEFAULT_UI_STATE,
            ...saved,
            theme: normalizeTheme(saved?.theme),
            activeTab: normalizePage(saved?.activeTab),
            accountsSub: normalizeAccountsSub(saved?.activeTab, saved?.accountsSub),
            reposSub: normalizeReposSub(saved?.reposSub),
            systemSub: normalizeSystemSub(saved?.activeTab, saved?.systemSub),
          });
          setBootMode('workbench');
        }}
      />
    );
  }
  if (bootMode === 'uninstaller') {
    return <UninstallWizardView />;
  }
  if (bootMode === 'auth-picker') {
    return <AuthPickerView />;
  }
  return (
    <ErrorBoundary>
      <DesktopApp initialState={initialState || DEFAULT_UI_STATE} />
    </ErrorBoundary>
  );
}

export default function App() {
  return (
    <ToastProvider>
      <BootShell />
    </ToastProvider>
  );
}

const NAV_ITEMS: { id: 'overview' | 'accounts' | 'devices' | 'system'; label: string; icon: typeof LayoutDashboard }[] = [
  { id: 'overview', label: 'Overview', icon: LayoutDashboard },
  { id: 'accounts', label: 'Accounts & Rules', icon: KeyRound },
  { id: 'devices', label: 'Devices & Sync', icon: Laptop },
  { id: 'system', label: 'Settings & Health', icon: Settings2 },
];

function DesktopApp({ initialState }: { initialState: WorkbenchUIState }) {
  const { toast } = useToast();

  const [page, setPage] = useState<NavPage>(() => normalizePage(initialState.activeTab));
  const [accountsSub, setAccountsSub] = useState<'profiles' | 'ssh' | 'rules' | 'workspaces' | 'oauth'>(() =>
    normalizeAccountsSub(initialState.activeTab, initialState.accountsSub)
  );
  const [systemSub, setSystemSub] = useState<'general' | 'cli' | 'health' | 'backup'>(() =>
    normalizeSystemSub(initialState.activeTab, initialState.systemSub)
  );
  const [theme, setTheme] = useState<'dark' | 'light'>(() => normalizeTheme(initialState.theme));
  const [zoomLevel, setZoomLevel] = useState<number>(clampZoom(initialState.zoomLevel || 1.0));
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [cloneModalOpen, setCloneModalOpen] = useState(initialState.activeTab === 'repos');
  const [diagnoseOpen, setDiagnoseOpen] = useState(false);
  const [diagnoseRepoPath, setDiagnoseRepoPath] = useState('');
  const [diagnoseInitialErr, setDiagnoseInitialErr] = useState('');
  const [helpOpen, setHelpOpen] = useState(false);
  const [quickAccountOpen, setQuickAccountOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(Boolean(initialState.outputOpen));
  const [explorerOpen, setExplorerOpen] = useState(
    initialState.explorerOpen !== undefined ? Boolean(initialState.explorerOpen) : true
  );

  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [sshKeys, setSshKeys] = useState<SSHKey[]>([]);
  const [patterns, setPatterns] = useState<Pattern[]>([]);
  const [rules, setRules] = useState<DirectoryRule[]>([]);
  const [history, setHistory] = useState<CloneEntry[]>([]);
  const [repos, setRepos] = useState<RepoScanResult[]>([]);
  const [vaultSnapshots, setVaultSnapshots] = useState<GitHubVaultSnapshotSummary[]>([]);
  const [audits, setAudits] = useState<AuditLog[]>([]);
  const [showInstaller, setShowInstaller] = useState(false);
  const [importingFromPC, setImportingFromPC] = useState(false);
  const [repoFilter, setRepoFilter] = useState<'all' | 'warn'>('all');
  const [repoSearch, setRepoSearch] = useState('');
  const [accountFilter, setAccountFilter] = useState<string>('all');
  const [isMaximized, setIsMaximized] = useState(Boolean(initialState.maximized));

  const initialBootRepo = normalizePage(initialState.activeTab) === 'workspace' ? initialState.activeRepo || '' : '';
  const [activeRepoPath, setActiveRepoPath] = useState(initialBootRepo);
  const activeRepoRef = useRef(initialBootRepo);
  activeRepoRef.current = activeRepoPath;
  const isMaximizedRef = useRef(isMaximized);
  isMaximizedRef.current = isMaximized;
  const inspectSeqRef = useRef(0);
  const didInitRef = useRef(false);
  const saveTimerRef = useRef<number | null>(null);
  const mainRef = useRef<HTMLElement | null>(null);
  const [inspection, setInspection] = useState<RepoConfigInspection | null>(null);
  const [scanning, setScanning] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [logs, setLogs] = useState<OutputLogEntry[]>([]);
  const [focusRootsSection, setFocusRootsSection] = useState(false);
  const [bootPhase, setBootPhase] = useState<'core' | 'repos' | 'done'>('core');
  const [splashMounted, setSplashMounted] = useState(
    () => !(typeof window !== 'undefined' && window.innerWidth <= 700 && window.innerHeight <= 520)
  );

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
    try {
      localStorage.setItem('gitm_theme', theme);
    } catch {
      // Ignore storage access errors in restricted webviews.
    }
  }, [theme]);

  useEffect(() => {
    if (bootPhase !== 'done') return;
    const timer = window.setTimeout(() => setSplashMounted(false), 320);
    return () => window.clearTimeout(timer);
  }, [bootPhase]);

  useEffect(() => {
    if (bootPhase === 'done') return;
    const timer = window.setTimeout(() => setBootPhase('done'), 2200);
    return () => window.clearTimeout(timer);
  }, [bootPhase]);

  useEffect(() => {
    document.documentElement.style.zoom = String(zoomLevel);
    return () => {
      document.documentElement.style.zoom = '1';
    };
  }, [zoomLevel]);

  useEffect(() => {
    if (accountFilter === 'all') return;
    if (accountFilter === '__external__') {
      if (repos.length > 0 && !repos.some((r) => Boolean(r.isExternalOrigin))) {
        setAccountFilter('all');
      }
      return;
    }
    if (
      accounts.length > 0 &&
      !accounts.some((a) => a.name.toLowerCase() === accountFilter.toLowerCase())
    ) {
      setAccountFilter('all');
    }
  }, [accounts, repos, accountFilter]);

  useEffect(() => {
    mainRef.current?.scrollTo({ top: 0 });
  }, [page, activeRepoPath, accountsSub, systemSub]);

  const addLog = useCallback((source: string, message: string, level: OutputLogEntry['level'] = 'info') => {
    const rand = new Uint32Array(1);
    globalThis.crypto.getRandomValues(rand);
    setLogs((prev) =>
      [
        {
          id: `${Date.now()}-${rand[0].toString(36)}`,
          ts: new Date().toLocaleTimeString([], { hour12: false }),
          source,
          message,
          level,
        },
        ...prev,
      ].slice(0, 80)
    );
  }, []);

  useEffect(() => {
    if (saveTimerRef.current !== null) {
      window.clearTimeout(saveTimerRef.current);
    }
    saveTimerRef.current = window.setTimeout(() => {
      saveWorkbenchState({
        windowWidth: initialState.windowWidth || 1240,
        windowHeight: initialState.windowHeight || 800,
        maximized: initialState.maximized,
        zoomLevel,
        theme,
        explorerOpen,
        outputOpen: drawerOpen,
        activeTab: page,
        activeRepo: activeRepoPath,
        accountsSub,
        reposSub: 'clone',
        systemSub,
      }).catch(() => {});
    }, 200);
    return () => {
      if (saveTimerRef.current !== null) window.clearTimeout(saveTimerRef.current);
    };
  }, [
    theme,
    zoomLevel,
    explorerOpen,
    drawerOpen,
    page,
    activeRepoPath,
    accountsSub,
    systemSub,
    initialState.windowWidth,
    initialState.windowHeight,
    initialState.maximized,
  ]);

  const refreshAll = useCallback(async () => {
    const logErr = (label: string) => (err: unknown) => {
      addLog(label, String(err), 'err');
      return null;
    };
    const [st, accs, keys, pats, rls, hist, auds, needInstall] = await Promise.all([
      getDashboardStats().catch(logErr('stats')),
      getAccounts().catch(logErr('accounts')),
      getSSHKeys().catch(logErr('ssh')),
      getPatterns().catch(logErr('patterns')),
      getDirectoryRules().catch(logErr('rules')),
      getCloneHistory().catch(logErr('history')),
      getAuditLogs().catch(logErr('audit')),
      shouldShowInstaller().catch(() => false),
    ]);
    if (st) setStats(st);
    if (Array.isArray(accs)) setAccounts(accs);
    if (Array.isArray(keys)) setSshKeys(keys);
    if (Array.isArray(pats)) setPatterns(pats);
    if (Array.isArray(rls)) setRules(rls);
    if (Array.isArray(hist)) setHistory(hist);
    if (Array.isArray(auds)) setAudits(auds);
    setShowInstaller(Boolean(needInstall));

    // Fetch remote GitHub vault snapshots asynchronously so initial splash & local DB refresh never stall on network latency.
    void listGitHubVaultSnapshots()
      .then((ghSnaps) => {
        if (Array.isArray(ghSnaps)) setVaultSnapshots(ghSnaps);
      })
      .catch(() => {});
  }, [addLog]);

  const inspectRepo = useCallback(
    async (targetPath: string, openWorkspace = false): Promise<boolean> => {
      if (!targetPath) return false;
      const seq = ++inspectSeqRef.current;
      const norm = (p: string) => p.replace(/[\\/]+$/, '').toLowerCase();
      setInspecting(true);
      if (openWorkspace) {
        setInspection((prev) => (prev && norm(prev.repoPath) === norm(targetPath) ? prev : null));
        setActiveRepoPath(targetPath);
        setPage('workspace');
      }
      try {
        const res = await inspectRepoConfig(targetPath);
        if (seq !== inspectSeqRef.current) return false;
        if (!res || !res.isGitRepo || !res.repoPath) {
          if (openWorkspace) {
            setActiveRepoPath((cur) => (norm(cur) === norm(targetPath) ? '' : cur));
          }
          toast('Selected folder is not a valid Git repository (.git required).', 'warning');
          addLog('inspect', `Ignored non-Git folder: ${targetPath}`, 'err');
          return false;
        }
        setInspection(res);
        setActiveRepoPath(res.repoPath);
        if (openWorkspace) {
          setPage('workspace');
        }
        addLog('inspect', `Inspected ${res.repoPath} (${(res.issues || []).length} issue(s))`);
        return true;
      } catch (err) {
        if (seq === inspectSeqRef.current) {
          toast(String(err), 'error');
          addLog('inspect', String(err), 'err');
        }
        return false;
      } finally {
        if (seq === inspectSeqRef.current) {
          setInspecting(false);
        }
      }
    },
    [addLog, toast]
  );

  const scanRepos = useCallback(async () => {
    setScanning(true);
    try {
      const raw = await scanRepositories('');
      const list = Array.isArray(raw) ? raw : [];
      setRepos(list);
    } catch (err) {
      addLog('scan', String(err), 'err');
      toast(String(err), 'error');
    } finally {
      setScanning(false);
    }
  }, [addLog, toast]);

  useEffect(() => {
    if (didInitRef.current) return;
    didInitRef.current = true;
    (async () => {
      try {
        await refreshAll();
        setBootPhase((prev) => (prev === 'core' ? 'repos' : prev));
        const initRepo = await getInitialRepo().catch(() => '');
        const target = initRepo || initialBootRepo;
        if (initRepo) {
          setPage('workspace');
        }
        try {
          if (target) {
            const res = await inspectRepoConfig(target);
            if (res && res.repoPath && res.isGitRepo) {
              activeRepoRef.current = res.repoPath;
              setInspection((p) => p || res);
              setActiveRepoPath((p) => p || res.repoPath);
            } else {
              activeRepoRef.current = '';
              setActiveRepoPath('');
            }
          }
        } catch {
          activeRepoRef.current = '';
          setActiveRepoPath('');
        }
        await scanRepos();
      } finally {
        setBootPhase('done');
      }
    })();
  }, [initialBootRepo, refreshAll, scanRepos]);

  useEffect(() => {
    const rt = (window as { runtime?: { EventsOn?: (event: string, cb: (data: string) => void) => () => void } }).runtime;
    if (!rt?.EventsOn) return;
    const unsub = rt.EventsOn('open-repo', (repoDir: string) => {
      if (repoDir) {
        void inspectRepo(repoDir, true);
      }
    });
    return () => {
      if (typeof unsub === 'function') unsub();
    };
  }, [inspectRepo]);

  const zoomIn = useCallback(() => setZoomLevel((z) => clampZoom(z + 0.1)), []);
  const zoomOut = useCallback(() => setZoomLevel((z) => clampZoom(z - 0.1)), []);
  const zoomReset = useCallback(() => setZoomLevel(1.0), []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey;
      if (!mod) return;
      const lower = e.key.toLowerCase();
      if (lower === 'k') {
        e.preventDefault();
        if (!paletteOpen && document.querySelector('[role="dialog"][aria-modal="true"]')) {
          return;
        }
        setPaletteOpen((v) => !v);
      } else if (lower === 'j') {
        e.preventDefault();
        setDrawerOpen((v) => !v);
      } else if (lower === 'b') {
        e.preventDefault();
        setExplorerOpen((v) => !v);
      } else if (e.key === '=' || e.key === '+' || e.code === 'NumpadAdd') {
        e.preventDefault();
        zoomIn();
      } else if (e.key === '-' || e.key === '_' || e.code === 'NumpadSubtract') {
        e.preventDefault();
        zoomOut();
      } else if (e.key === '0' || e.code === 'Numpad0') {
        e.preventDefault();
        zoomReset();
      }
    };

    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey) return;
      e.preventDefault();
      if (e.deltaY < 0) zoomIn();
      else if (e.deltaY > 0) zoomOut();
    };

    window.addEventListener('keydown', onKey);
    window.addEventListener('wheel', onWheel, { passive: false });
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('wheel', onWheel);
    };
  }, [paletteOpen, zoomIn, zoomOut, zoomReset]);

  const handleBrowseRepo = async () => {
    const dir = await selectDirectory('Select Project Folder');
    if (dir) {
      await inspectRepo(dir, true);
    }
  };

  const handleImportFromPC = async () => {
    setImportingFromPC(true);
    try {
      const n = await importGitAccounts();
      addLog('import', `Scanned PC: ${n} new profile(s)`, n > 0 ? 'ok' : 'info');
      await Promise.all([
        refreshAll(),
        activeRepoPath ? inspectRepo(activeRepoPath) : Promise.resolve(),
        scanRepos(),
      ]);
      toast(
        n > 0
          ? `Imported ${n} Git identity(s) from your PC.`
          : 'All discovered Git identities are already saved.',
        n > 0 ? 'success' : 'info'
      );
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setImportingFromPC(false);
    }
  };

  const handleSwitchProfile = async (
    accountName: string,
    scope: 'local' | 'global' | 'dir',
    overrideDir = ''
  ) => {
    const targetDir = overrideDir || activeRepoPath;
    const resolvedScope = scope === 'local' && !targetDir ? 'global' : scope;
    try {
      const res = await switchProfile(accountName, resolvedScope, targetDir);
      addLog('switch', `Switched ${res.scope} -> ${res.account} <${res.email}>`, 'ok');
      await Promise.all([
        refreshAll(),
        targetDir ? inspectRepo(targetDir) : Promise.resolve(),
        scanRepos(),
      ]);
      toast(`Applied ${res.account} <${res.email}> (${res.scope})`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const handleAnalyzeError = async (repoPath: string, errText: string) => {
    const target = repoPath || activeRepoPath;
    const insp = await analyzeError(target, errText);
    if (!repoPath || repoPath === activeRepoPath) {
      setInspection(insp);
    }
    addLog('diagnose', `Diagnosed ${(insp.issues || []).length} issue(s)`, insp.issues.length ? 'warn' : 'ok');
    return insp;
  };

  const handleApplyFix = async (repoPath: string, fixID: string, params: Record<string, string> = {}) => {
    const target = repoPath || activeRepoPath;
    const res = await applyRescueFix(target, fixID, params);
    (res.actionsTaken || []).forEach((a) => addLog('fix', a, 'ok'));
    if (res.updatedInspection && (!target || target === activeRepoPath || res.updatedInspection.repoPath)) {
      setInspection(res.updatedInspection);
      if (res.updatedInspection.repoPath && target === activeRepoPath) {
        setActiveRepoPath(res.updatedInspection.repoPath);
      }
    }
    await Promise.all([refreshAll(), scanRepos()]);
    toast(res.summary || `Applied ${fixID}`, 'success');
  };

  const handleUnsetKey = async (scope: string, key: string) => {
    try {
      const updated = await unsetRepoConfig(activeRepoPath, scope, key);
      setInspection(updated);
      await Promise.all([refreshAll(), scanRepos()]);
      toast(`Cleared ${scope} ${key}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const openDiagnoseModal = useCallback(
    (repoPath?: string, errText = '') => {
      setDiagnoseRepoPath(repoPath ?? activeRepoPath);
      setDiagnoseInitialErr(errText);
      setDiagnoseOpen(true);
    },
    [activeRepoPath]
  );

  const openAccountsTab = useCallback((sub: 'profiles' | 'ssh' | 'rules' | 'workspaces' = 'profiles') => {
    setAccountsSub(sub);
    setPage('accounts');
  }, []);

  const openSystemTab = useCallback((sub: 'general' | 'cli' | 'health' = 'general', highlightFolders = false) => {
    setSystemSub(sub);
    setFocusRootsSection(highlightFolders);
    setPage('system');
  }, []);

  const commandItems = useMemo<CommandItem[]>(() => {
    const repoBase = activeRepoPath ? activeRepoPath.split(/[\\/]/).filter(Boolean).pop() : '';
    const base: CommandItem[] = [
      { id: 'nav-overview', group: 'Navigate', label: 'Overview (Projects & Pre-Push Digest)', kind: 'view', run: () => setPage('overview') },
      { id: 'nav-accounts', group: 'Navigate', label: 'Accounts & Rules (Profiles, Tokens, SSH)', kind: 'view', run: () => openAccountsTab('profiles') },
      { id: 'nav-devices', group: 'Navigate', label: 'Devices & Sync (Projects, Devices, Transfers)', kind: 'view', run: () => setPage('devices') },
      { id: 'nav-rules', group: 'Navigate', label: 'Auto-Switch Rules (Folders & Clone URLs)', kind: 'repo', run: () => openAccountsTab('rules') },
      { id: 'nav-workspaces', group: 'Navigate', label: 'Workspaces & Circles (Policies, Teams, Manifests)', kind: 'view', run: () => openAccountsTab('workspaces') },
      { id: 'nav-system', group: 'Navigate', label: 'Settings & Health (CLI, Doctor, Backup)', kind: 'view', run: () => openSystemTab('general') },
      { id: 'act-clone', group: 'Action', label: 'Clone or New Project...', kind: 'repo', run: () => setCloneModalOpen(true) },
      { id: 'act-diagnose', group: 'Action', label: 'Diagnose & Fix Git Error...', kind: 'rescue', run: () => openDiagnoseModal(activeRepoPath) },
      { id: 'act-open', group: 'Action', label: 'Open Project Folder...', kind: 'repo', run: handleBrowseRepo },
      ...(activeRepoPath
        ? [
            {
              id: 'act-sync',
              group: 'Action',
              label: `Sync Active Repo (${repoBase})`,
              kind: 'repo' as const,
              run: () => handleApplyFix(activeRepoPath, 'sync-divergent').catch((e) => toast(String(e), 'error')),
            },
            {
              id: 'act-unlock',
              group: 'Action',
              label: `Clear Stale .git/index.lock (${repoBase})`,
              kind: 'rescue' as const,
              run: () => handleApplyFix(activeRepoPath, 'clear-index-lock').catch((e) => toast(String(e), 'error')),
            },
          ]
        : []),
      {
        id: 'act-longpaths',
        group: 'Action',
        label: 'Fix Ghost Diffs & Windows Long Paths',
        kind: 'rescue',
        run: () => handleApplyFix(activeRepoPath, 'enable-longpaths-crlf-fix').catch((e) => toast(String(e), 'error')),
      },
      {
        id: 'view-theme',
        group: 'Appearance',
        label: theme === 'dark' ? 'Switch to Light Mode' : 'Switch to Dark Mode',
        kind: 'view',
        run: () => setTheme((t) => (t === 'dark' ? 'light' : 'dark')),
      },
      { id: 'view-zoom-in', group: 'View', label: 'Zoom In (Ctrl + =)', kind: 'view', run: zoomIn },
      { id: 'view-zoom-out', group: 'View', label: 'Zoom Out (Ctrl + -)', kind: 'view', run: zoomOut },
      { id: 'view-zoom-reset', group: 'View', label: 'Reset Zoom to 100% (Ctrl + 0)', kind: 'view', run: zoomReset },
      { id: 'view-sidebar', group: 'View', label: 'Show / Hide Projects Sidebar (Ctrl + B)', kind: 'view', run: () => setExplorerOpen((v) => !v) },
      { id: 'view-output', group: 'View', label: 'Show / Hide Activity Log (Ctrl + J)', kind: 'view', run: () => setDrawerOpen((v) => !v) },
      {
        id: 'act-uninstall',
        group: 'Maintenance',
        label: 'Uninstall GitMultiverse...',
        kind: 'rescue',
        run: () => launchUninstallerAndQuit().catch((err) => toast(String(err), 'error')),
      },
    ];

    const switches: CommandItem[] = accounts.map((a) => ({
      id: `sw-${a.id}`,
      group: activeRepoPath ? `Switch Repo "${repoBase}"` : 'Set Global Fallback',
      label: activeRepoPath ? `Use ${a.name} in ${repoBase}` : `Set global fallback to ${a.name}`,
      detail: `${a.display_name || a.username} <${a.email}> [${a.provider}]`,
      kind: 'switch',
      run: () => handleSwitchProfile(a.name, activeRepoPath ? 'local' : 'global'),
    }));

    const repoCommands: CommandItem[] = repos.slice(0, 60).map((r) => {
      const b = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
      return {
        id: `repo-${r.path}`,
        group: r.hasIssue ? 'Projects (Issue)' : 'Open Project',
        label: b,
        detail: r.path,
        kind: r.hasIssue ? 'rescue' : 'repo',
        run: () => {
          void inspectRepo(r.path, true);
        },
      };
    });
    return [...base, ...switches, ...repoCommands];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accounts, repos, activeRepoPath, theme, zoomIn, zoomOut, zoomReset]);

  const allWarnCount = repos.filter((r) => r.hasIssue).length;
  const scopedRepos = useMemo(
    () => (accountFilter === 'all' ? repos : repos.filter((r) => repoBelongsToAccount(r, accountFilter))),
    [repos, accountFilter]
  );
  const warnRepoCount = scopedRepos.filter((r) => r.hasIssue).length;
  const visibleRepos = useMemo(() => {
    let list = repoFilter === 'warn' && warnRepoCount > 0 ? scopedRepos.filter((r) => r.hasIssue) : scopedRepos;
    const q = repoSearch.trim().toLowerCase();
    if (q) {
      list = list.filter(
        (r) =>
          r.path.toLowerCase().includes(q) ||
          (r.accountName || '').toLowerCase().includes(q) ||
          (r.userName || '').toLowerCase().includes(q) ||
          (r.userEmail || '').toLowerCase().includes(q) ||
          (r.repoAuthorName || '').toLowerCase().includes(q) ||
          (r.repoAuthorEmail || '').toLowerCase().includes(q) ||
          (r.remoteOwner || '').toLowerCase().includes(q)
      );
    }
    return list;
  }, [scopedRepos, repoFilter, warnRepoCount, repoSearch]);

  const dupBaseCounts = useMemo(() => {
    const counts = new Map<string, number>();
    visibleRepos.forEach((r) => {
      const base = (r.path.split(/[\\/]/).filter(Boolean).pop() || r.path).toLowerCase();
      counts.set(base, (counts.get(base) || 0) + 1);
    });
    return counts;
  }, [visibleRepos]);

  const repoLabel = activeRepoPath ? activeRepoPath.split(/[\\/]/).filter(Boolean).pop() : 'Open Project';
  const credActive = Boolean(
    inspection?.credentialHelpers?.some((h) => h.includes('gitm credential')) ||
      stats?.credentialHelperActive
  );
  const activeIdentityName =
    inspection?.activeAccount || stats?.activeAccount || 'No Active Profile';
  const activeIdentityScope = activeRepoPath && inspection?.activeAccount ? 'This Repo' : 'Global';
  const isFramelessDesktop = isWailsRuntime();
  const isMacDesktop = isFramelessDesktop && /mac|darwin/i.test(navigator.userAgent);
  const zoomPercent = Math.round(zoomLevel * 100);
  const staleRulesCount = rules.filter((r) => r.exists === false).length;

  useEffect(() => {
    if (!isFramelessDesktop || isMacDesktop) return;
    type WailsWindowExt = {
      wails?: {
        flags?: {
          enableResize?: boolean;
          resizeEdge?: string;
          borderThickness?: number;
        };
      };
    };

    const applyMaxGuard = (max: boolean) => {
      isMaximizedRef.current = max;
      setIsMaximized(max);
      const wFlags = (window as WailsWindowExt).wails?.flags;
      if (wFlags) {
        wFlags.enableResize = !max;
        if (max) {
          wFlags.resizeEdge = undefined;
        }
      }
      if (max && document.documentElement.style.cursor.includes('resize')) {
        document.documentElement.style.cursor = '';
      }
    };

    const syncMax = () => {
      windowIsMaximized()
        .then((max) => applyMaxGuard(Boolean(max)))
        .catch(() => {});
    };

    syncMax();
    const t1 = window.setTimeout(syncMax, 150);
    const t2 = window.setTimeout(syncMax, 500);
    let resizeTimer: number | null = null;
    const onResize = () => {
      if (resizeTimer !== null) window.clearTimeout(resizeTimer);
      resizeTimer = window.setTimeout(syncMax, 45);
    };

    const onMouseMoveCapture = (e: MouseEvent) => {
      const wFlags = (window as WailsWindowExt).wails?.flags;
      if (!wFlags) return;
      if (isMaximizedRef.current) {
        if (wFlags.enableResize) wFlags.enableResize = false;
        if (wFlags.resizeEdge) wFlags.resizeEdge = undefined;
        if (document.documentElement.style.cursor.includes('resize')) {
          document.documentElement.style.cursor = '';
        }
        return;
      }
      // On restored windows, compute border hits in viewport CSS pixels so CSS zoom never breaks edges.
      const pad = Math.max(4, Math.round((wFlags.borderThickness || 6) / zoomLevel));
      const right = window.innerWidth - e.clientX < pad;
      const left = e.clientX < pad;
      const top = e.clientY < pad;
      const bottom = window.innerHeight - e.clientY < pad;
      let edge: string | undefined;
      if (right && bottom) edge = 'se-resize';
      else if (left && bottom) edge = 'sw-resize';
      else if (left && top) edge = 'nw-resize';
      else if (top && right) edge = 'ne-resize';
      else if (left) edge = 'w-resize';
      else if (top) edge = 'n-resize';
      else if (bottom) edge = 's-resize';
      else if (right) edge = 'e-resize';

      // Defer to native Wails runtime only when zoom is 100%; otherwise manage edge cursor directly.
      if (Math.abs(zoomLevel - 1) < 0.01) {
        wFlags.enableResize = true;
      } else {
        wFlags.enableResize = false;
        wFlags.resizeEdge = edge;
        if (edge) {
          document.documentElement.style.cursor = edge;
        } else if (document.documentElement.style.cursor.includes('resize')) {
          document.documentElement.style.cursor = '';
        }
      }
    };

    window.addEventListener('resize', onResize);
    window.addEventListener('focus', syncMax);
    document.addEventListener('mousemove', onMouseMoveCapture, true);
    return () => {
      window.clearTimeout(t1);
      window.clearTimeout(t2);
      if (resizeTimer !== null) window.clearTimeout(resizeTimer);
      window.removeEventListener('resize', onResize);
      window.removeEventListener('focus', syncMax);
      document.removeEventListener('mousemove', onMouseMoveCapture, true);
    };
  }, [isFramelessDesktop, isMacDesktop, zoomLevel]);

  useEffect(() => {
    if (!isFramelessDesktop || isMacDesktop) return;
    const wFlags = (window as { wails?: { flags?: { enableResize?: boolean; resizeEdge?: string } } }).wails?.flags;
    if (wFlags) {
      wFlags.enableResize = !isMaximized && Math.abs(zoomLevel - 1) < 0.01;
      if (isMaximized) {
        wFlags.resizeEdge = undefined;
      }
    }
    if (isMaximized && document.documentElement.style.cursor.includes('resize')) {
      document.documentElement.style.cursor = '';
    }
  }, [isFramelessDesktop, isMacDesktop, isMaximized, zoomLevel]);

  return (
    <div className="h-full w-full flex flex-col bg-app-chrome text-app-text overflow-hidden">
      <div id="app-shell" className="h-full w-full flex flex-col min-h-0 overflow-hidden">
      {/* Top Workbench Header */}
      <header
        onDoubleClick={(e) => {
          if (isFramelessDesktop && (e.target as HTMLElement).closest('.wails-no-drag') === null) {
            windowToggleMaximize()
              .then(() => windowIsMaximized().then(setIsMaximized).catch(() => {}))
              .catch(() => {});
          }
        }}
        className={`h-10 pr-2 ${isMacDesktop ? 'pl-20' : 'pl-3'} bg-app-chrome border-b border-app-border flex items-center justify-between gap-2 select-none wails-drag shrink-0`}
      >
        <div className="flex items-center gap-2 wails-no-drag shrink-0">
          <button
            type="button"
            onClick={() => setPage('overview')}
            className="flex items-center gap-2 px-1.5 py-1 rounded hover:bg-app-hover transition-colors shrink-0"
            title="Go to Overview"
          >
            <BrandMark className="w-5 h-5 shrink-0" />
            <span className="text-xs font-semibold tracking-tight text-app-text">GitMultiverse</span>
          </button>

          {activeRepoPath ? (
            <div className="flex items-center rounded bg-app-surface border border-app-border-strong max-w-[175px] overflow-hidden">
              <button
                type="button"
                onClick={() => setPage('workspace')}
                className="flex items-center gap-1.5 pl-2.5 pr-1.5 py-1 hover:bg-app-hover text-xs text-app-text transition-colors min-w-0"
                title={`Active project: ${activeRepoPath}`}
              >
                <FolderOpen className="w-3.5 h-3.5 text-app-accent-soft shrink-0" />
                <span className="truncate font-mono">{repoLabel}</span>
              </button>
              <button
                type="button"
                aria-label="Clear selected project"
                onClick={() => {
                  inspectSeqRef.current += 1;
                  activeRepoRef.current = '';
                  setActiveRepoPath('');
                  setInspection(null);
                  if (page === 'workspace') setPage('overview');
                }}
                className="px-1.5 py-1 text-app-dim hover:text-app-text hover:bg-app-hover transition-colors border-l border-app-border shrink-0"
                title="Close active project"
              >
                <X className="w-3 h-3" />
              </button>
            </div>
          ) : (
            <button
              type="button"
              onClick={handleBrowseRepo}
              className="flex items-center gap-1.5 px-2.5 py-1 rounded bg-app-surface hover:bg-app-hover border border-app-border-strong text-xs text-app-muted hover:text-app-text transition-colors max-w-[155px]"
              title="Open Project Folder"
            >
              <FolderOpen className="w-3.5 h-3.5 text-app-accent-soft shrink-0" />
              <span className="truncate font-mono">Open Project</span>
            </button>
          )}
        </div>

        <div className="flex-1 min-w-0 max-w-md mx-1 wails-no-drag">
          <button
            type="button"
            onClick={() => setPaletteOpen(true)}
            className="w-full h-7 px-3 rounded-md bg-app-input hover:bg-app-hover border border-app-border-strong flex items-center justify-between gap-2 text-xs text-app-muted hover:text-app-text transition-colors min-w-0"
          >
            <span className="flex items-center gap-2 min-w-0 truncate">
              <Search className="w-3.5 h-3.5 text-app-accent-soft shrink-0" />
              <span className="truncate">Search projects, switch account, run fix...</span>
            </span>
            <span className="kbd shrink-0">Ctrl+K</span>
          </button>
        </div>

        <div className="flex items-center gap-1 wails-no-drag shrink-0">
          <button
            type="button"
            onClick={() => setCloneModalOpen(true)}
            className="btn-secondary h-7 px-2.5 hidden sm:inline-flex"
            title="Clone or Start New Repository"
          >
            <Plus className="w-3.5 h-3.5" />
            <span className="hidden md:inline">Clone / New</span>
          </button>
          <button
            type="button"
            onClick={() => openDiagnoseModal(activeRepoPath)}
            className="btn-ghost h-7 px-2 hidden lg:inline-flex text-app-accent-soft"
            title="Diagnose & Fix Git Error"
          >
            <Wrench className="w-3.5 h-3.5" />
            <span>Diagnose</span>
          </button>
          <button
            type="button"
            onClick={() => setPage('devices')}
            className={`btn-ghost h-7 px-2 hidden sm:inline-flex ${
              page === 'devices' ? 'bg-app-hover text-app-text' : 'text-app-muted hover:text-app-text'
            }`}
            title="Devices & Sync (Projects, Trusted Devices & Transfers)"
          >
            <Laptop className="w-3.5 h-3.5 text-app-accent-soft" />
            <span className="hidden md:inline">Devices</span>
          </button>
          <button
            type="button"
            aria-label={theme === 'dark' ? 'Switch to Light theme' : 'Switch to Dark theme'}
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
            className="h-7 px-2 flex items-center gap-1.5 rounded text-xs text-app-muted hover:text-app-text hover:bg-app-hover transition-colors"
            title={theme === 'dark' ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
          >
            {theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
            <span className="hidden xl:inline">{theme === 'dark' ? 'Light' : 'Dark'}</span>
          </button>
          <button
            type="button"
            aria-label="Toggle Projects sidebar"
            onClick={() => setExplorerOpen((v) => !v)}
            className={`w-7 h-7 flex items-center justify-center rounded transition-colors ${
              explorerOpen ? 'text-app-text bg-app-hover' : 'text-app-muted hover:text-app-text hover:bg-app-hover'
            }`}
            title="Toggle Projects Sidebar (Ctrl+B)"
          >
            <PanelLeft className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            aria-label="How GitMultiverse works and shortcuts"
            onClick={() => setHelpOpen(true)}
            className="w-7 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-app-hover transition-colors mr-0.5"
            title="Guide & Shortcuts"
          >
            <HelpCircle className="w-3.5 h-3.5" />
          </button>

          {isFramelessDesktop && !isMacDesktop && (
            <>
              <button
                type="button"
                aria-label="Minimize window"
                onClick={() => windowMinimize()}
                className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-app-hover"
                title="Minimize"
              >
                <Minus className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                aria-label={isMaximized ? 'Restore window' : 'Maximize window'}
                onClick={() =>
                  windowToggleMaximize()
                    .then(() => windowIsMaximized().then(setIsMaximized).catch(() => {}))
                    .catch(() => {})
                }
                className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-app-hover"
                title={isMaximized ? 'Restore' : 'Maximize'}
              >
                {isMaximized ? <Copy className="w-3 h-3" /> : <Square className="w-3 h-3" />}
              </button>
              <button
                type="button"
                aria-label="Close window"
                onClick={() => windowClose()}
                className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-white hover:bg-[#E81123]"
                title="Close"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </>
          )}
        </div>
      </header>

      {/* Main Two-Pane Shell */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {explorerOpen ? (
          <aside className="w-60 bg-app-chrome border-r border-app-border flex flex-col min-h-0 overflow-hidden select-none shrink-0">
            {/* Clean 3 Global Nav Tabs */}
            <nav aria-label="Main navigation" className="p-2 space-y-0.5 border-b border-app-border shrink-0">
              {NAV_ITEMS.map((item) => {
                const Icon = item.icon;
                const active = page === item.id;
                let badgeText = '';
                let badgeWarn = false;
                if (item.id === 'overview' && allWarnCount > 0) {
                  badgeText = String(allWarnCount);
                  badgeWarn = true;
                } else if (item.id === 'accounts' && (accounts.length > 0 || staleRulesCount > 0)) {
                  badgeText = String(accounts.length);
                  badgeWarn = staleRulesCount > 0;
                } else if (item.id === 'devices') {
                  const incomingCount = vaultSnapshots.filter((s) => s.fromOtherDevice).length;
                  if (incomingCount > 0) badgeText = String(incomingCount);
                }
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setPage(item.id)}
                    className={`w-full px-2.5 py-1.5 rounded-md flex items-center justify-between gap-2 text-xs transition-colors ${
                      active
                        ? 'bg-app-selected text-app-selected-text font-medium'
                        : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                    }`}
                  >
                    <span className="flex items-center gap-2.5 min-w-0">
                      <Icon className={`w-4 h-4 shrink-0 ${active ? 'text-app-accent-soft' : 'text-app-dim'}`} />
                      <span className="truncate">{item.label}</span>
                    </span>
                    {badgeText && (
                      <span
                        className={`text-[11px] font-mono tabular-nums shrink-0 ${
                          badgeWarn ? 'text-app-warn font-semibold' : 'text-app-dim'
                        }`}
                      >
                        {badgeText}
                      </span>
                    )}
                  </button>
                );
              })}
            </nav>

            {/* Dedicated Projects Sidebar List */}
            <div className="flex-1 min-h-0 flex flex-col py-2">
              <div className="px-3 py-1 flex items-center justify-between gap-1 shrink-0">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-app-dim truncate">
                  {accountFilter === 'all'
                    ? `Projects (${scopedRepos.length})`
                    : accountFilter === '__external__'
                      ? `External / Cloned (${scopedRepos.length})`
                      : `${accountFilter} (${scopedRepos.length})`}
                </span>
                <div className="flex items-center gap-1 shrink-0">
                  {warnRepoCount > 0 && (
                    <button
                      type="button"
                      onClick={() => setRepoFilter((f) => (f === 'warn' ? 'all' : 'warn'))}
                      className={`px-1.5 py-0.5 rounded text-[11px] font-medium transition-colors ${
                        repoFilter === 'warn'
                          ? 'bg-app-warn text-black font-semibold'
                          : 'text-app-warn hover:bg-app-hover'
                      }`}
                      title="Show only projects with issues"
                    >
                      {warnRepoCount} Warn
                    </button>
                  )}
                  <button
                    type="button"
                    aria-label="Open project folder"
                    onClick={handleBrowseRepo}
                    className="text-app-muted hover:text-app-text p-1 rounded hover:bg-app-hover"
                    title="Browse for another project folder"
                  >
                    <FolderOpen className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    aria-label="Rescan projects"
                    onClick={() => scanRepos()}
                    className="text-app-muted hover:text-app-text p-1 rounded hover:bg-app-hover"
                    title="Rescan local projects"
                  >
                    <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
                  </button>
                </div>
              </div>

              {scopedRepos.length > 5 && (
                <div className="px-2.5 pt-1 pb-1 shrink-0">
                  <input
                    aria-label="Filter projects"
                    value={repoSearch}
                    onChange={(e) => setRepoSearch(e.target.value)}
                    placeholder="Filter projects..."
                    className="input py-1 text-xs"
                  />
                </div>
              )}

              <div className="flex-1 min-h-0 overflow-y-auto space-y-0.5 px-2">
                {visibleRepos.length === 0 ? (
                  <div className="px-2 py-3 text-xs text-app-dim space-y-2">
                    <div>
                      {repoFilter === 'warn'
                        ? 'No issues in this list'
                        : repoSearch.trim()
                        ? 'No matching projects'
                        : 'No local .git folders found'}
                    </div>
                    {scopedRepos.length === 0 && (
                      <button
                        type="button"
                        onClick={() => openSystemTab('general', true)}
                        className="text-app-accent-soft hover:underline block"
                      >
                        Manage Watched Folders →
                      </button>
                    )}
                  </div>
                ) : (
                  visibleRepos.map((repo) => {
                    const segs = repo.path.split(/[\\/]/).filter(Boolean);
                    const base = segs[segs.length - 1] || repo.path;
                    const parent = segs.length > 1 ? segs[segs.length - 2] : '';
                    const isDup = (dupBaseCounts.get(base.toLowerCase()) || 0) > 1;
                    const selected =
                      activeRepoPath && activeRepoPath.toLowerCase() === repo.path.toLowerCase();
                    return (
                      <button
                        key={repo.path}
                        type="button"
                        onClick={() => {
                          void inspectRepo(repo.path, true);
                        }}
                        title={`${repo.path}${repo.hasIssue ? ` — ${repo.issueTag || 'Warning'}` : ' — Healthy'}`}
                        className={`w-full px-2.5 py-1.5 rounded flex items-center justify-between gap-2 text-left text-xs transition-colors ${
                          selected
                            ? page === 'workspace'
                              ? 'bg-app-selected text-app-selected-text font-medium'
                              : 'bg-app-selected/50 text-app-text font-medium'
                            : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                        }`}
                      >
                        <span className="flex items-center gap-2 min-w-0">
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              repo.hasIssue ? 'bg-app-warn' : 'bg-app-ok'
                            }`}
                            aria-hidden="true"
                          />
                          <span className="sr-only">{repo.hasIssue ? 'Issue:' : 'Healthy:'}</span>
                          <span className="truncate font-mono text-xs">
                            {isDup && parent ? `${parent}/${base}` : base}
                          </span>
                        </span>
                        {(repo.unpushedCount || 0) > 0 && (
                          <span
                            className={`text-[10px] font-mono shrink-0 ${
                              (repo.unpushedMismatchCount || 0) > 0 ? 'text-app-warn' : 'text-app-dim'
                            }`}
                            title={`${repo.unpushedCount} unpushed commit(s)`}
                          >
                            ↑{repo.unpushedCount}
                          </span>
                        )}
                      </button>
                    );
                  })
                )}
              </div>
            </div>
          </aside>
        ) : (
          <aside className="w-12 bg-app-chrome border-r border-app-border flex flex-col items-center justify-between py-2 select-none shrink-0">
            <div className="w-full flex flex-col items-center gap-1">
              {NAV_ITEMS.map((item) => {
                const Icon = item.icon;
                const active = page === item.id;
                const hasBadge = item.id === 'overview' && allWarnCount > 0;
                return (
                  <button
                    key={item.id}
                    type="button"
                    aria-label={item.label}
                    onClick={() => setPage(item.id)}
                    title={item.label}
                    className={`relative w-9 h-9 rounded-md flex items-center justify-center transition-colors ${
                      active
                        ? 'bg-app-selected text-app-accent-soft'
                        : 'text-app-dim hover:text-app-text hover:bg-app-hover'
                    }`}
                  >
                    <Icon className="w-4 h-4" />
                    {hasBadge && (
                      <span
                        className="absolute top-1.5 right-1.5 w-2 h-2 rounded-full bg-app-warn"
                        aria-hidden="true"
                      />
                    )}
                  </button>
                );
              })}
              {activeRepoPath && (
                <button
                  type="button"
                  aria-label="Project Details"
                  onClick={() => setPage('workspace')}
                  title={`Project Details: ${repoLabel}`}
                  className={`relative w-9 h-9 rounded-md flex items-center justify-center transition-colors ${
                    page === 'workspace'
                      ? 'bg-app-selected text-app-accent-soft'
                      : 'text-app-dim hover:text-app-text hover:bg-app-hover'
                  }`}
                >
                  <FolderGit2 className="w-4 h-4" />
                </button>
              )}
            </div>
            <button
              type="button"
              aria-label="Expand sidebar"
              onClick={() => setExplorerOpen(true)}
              title="Expand Projects Sidebar (Ctrl+B)"
              className="w-9 h-9 rounded-md flex items-center justify-center text-app-dim hover:text-app-text hover:bg-app-hover"
            >
              <PanelLeft className="w-4 h-4" />
            </button>
          </aside>
        )}

        {/* Primary Canvas + Docked Activity Log */}
        <div className="flex-1 flex flex-col min-w-0 bg-app-bg overflow-hidden">
          <main ref={mainRef} className="flex-1 min-h-0 overflow-y-auto bg-app-bg">
            <ErrorBoundary resetKey={page} onResetHome={() => setPage('overview')}>
              {page === 'overview' && (
                <OverviewView
                  accounts={accounts}
                  stats={stats}
                  rules={rules}
                  repos={repos}
                  vaultSnapshots={vaultSnapshots}
                  accountFilter={accountFilter}
                  onAccountFilterChange={setAccountFilter}
                  activeRepoPath={activeRepoPath}
                  scanning={scanning}
                  importingFromPC={importingFromPC}
                  onNavigate={setPage}
                  onInspectRepo={async (p) => {
                    await inspectRepo(p, true);
                  }}
                  onScanRepos={scanRepos}
                  onOpenAccounts={() => openAccountsTab('profiles')}
                  onOpenRules={() => openAccountsTab('rules')}
                  onOpenCloneModal={() => setCloneModalOpen(true)}
                  onOpenDiagnose={(rp) => openDiagnoseModal(rp)}
                  onOpenSettingsFolders={() => openSystemTab('general', true)}
                  onOpenDeviceShelf={() => setPage('devices')}
                  onRefreshAll={async () => {
                    await refreshAll();
                    if (activeRepoPath) await inspectRepo(activeRepoPath);
                  }}
                />
              )}

              {page === 'workspace' && (
                <WorkspaceView
                  repoPath={activeRepoPath}
                  stats={stats}
                  accounts={accounts}
                  rules={rules}
                  inspection={inspection}
                  loading={inspecting}
                  showInstaller={showInstaller}
                  onNavigate={setPage}
                  onOpenAccounts={() => openAccountsTab('profiles')}
                  onOpenRules={() => openAccountsTab('rules')}
                  onOpenCloneModal={() => setCloneModalOpen(true)}
                  onOpenDiagnose={(errText) => openDiagnoseModal(activeRepoPath, errText)}
                  onBrowseRepo={handleBrowseRepo}
                  onRefresh={async () => {
                    await Promise.all([inspectRepo(activeRepoPath), refreshAll(), scanRepos()]);
                  }}
                  onSwitchProfile={handleSwitchProfile}
                  onApplyFix={(fixId, params) => handleApplyFix(activeRepoPath, fixId, params)}
                  onUnsetKey={handleUnsetKey}
                  onRunQuickSetup={async () => {
                    try {
                      await runInstallation('');
                      openSystemTab('cli');
                    } catch (err) {
                      toast(String(err), 'error');
                    }
                  }}
                  onImportAccounts={handleImportFromPC}
                />
              )}

              {page === 'accounts' && (
                <AccountsView
                  accounts={accounts}
                  sshKeys={sshKeys}
                  rules={rules}
                  patterns={patterns}
                  hasActiveRepo={Boolean(activeRepoPath)}
                  activeRepoPath={activeRepoPath}
                  subTab={accountsSub}
                  onSubTabChange={setAccountsSub}
                  onRefresh={async () => {
                    await Promise.all([refreshAll(), scanRepos()]);
                  }}
                  onSwitchAccount={handleSwitchProfile}
                />
              )}

              {page === 'devices' && (
                <DevicesSyncView
                  activeRepoPath={activeRepoPath}
                  seedRepos={repos}
                  onImportedRepo={async (repoDir) => {
                    await scanRepos();
                    await inspectRepo(repoDir, true);
                  }}
                  onRefreshShell={refreshAll}
                />
              )}

              {page === 'system' && (
                <SystemView
                  theme={theme}
                  onThemeChange={setTheme}
                  zoomLevel={zoomLevel}
                  onZoomIn={zoomIn}
                  onZoomOut={zoomOut}
                  onZoomReset={zoomReset}
                  subTab={systemSub}
                  onSubTabChange={setSystemSub}
                  focusRootsSection={focusRootsSection}
                  onClearFocusRoots={() => setFocusRootsSection(false)}
                  onRefresh={refreshAll}
                  activeRepoPath={activeRepoPath}
                  onScanRepos={scanRepos}
                  cliAvailable={stats?.cliAvailable}
                />
              )}
            </ErrorBoundary>
          </main>

          <ActivityDrawer
            open={drawerOpen}
            onClose={() => setDrawerOpen(false)}
            onClear={() => setLogs([])}
            logs={logs}
            audits={audits}
          />
        </div>
      </div>

      {/* Status Bar (No duplicate Theme/Sidebar toggles!) */}
      <footer className="h-6 bg-app-chrome border-t border-app-border flex items-center justify-between gap-2 text-[11px] select-none shrink-0 overflow-hidden">
        <div className="flex items-center h-full min-w-0 flex-1 overflow-hidden">
          <button
            type="button"
            onClick={() => setQuickAccountOpen(true)}
            className="h-full px-2.5 bg-app-accent hover:bg-app-accent-hover text-white flex items-center gap-1.5 font-medium transition-colors shrink-0"
            title="Switch account for this project or global fallback"
          >
            <UserCheck className="w-3 h-3 shrink-0" />
            <span className="truncate max-w-[165px]">
              {activeIdentityName} · {activeIdentityScope}
            </span>
          </button>

          <button
            type="button"
            onClick={() => setPage(allWarnCount > 0 ? 'overview' : 'workspace')}
            className="h-full px-2 hover:bg-app-hover flex items-center gap-1.5 text-app-muted hover:text-app-text transition-colors shrink-0"
            title="Project health summary"
          >
            {allWarnCount > 0 ? (
              <span className="flex items-center gap-1.5 text-app-muted">
                <span className="w-1.5 h-1.5 rounded-full bg-app-warn" aria-hidden="true" />
                {allWarnCount} Issue{allWarnCount > 1 ? 's' : ''}
              </span>
            ) : (
              <span className="text-app-muted flex items-center gap-1">
                <CheckCircle2 className="w-3 h-3 text-app-ok" /> All Clean
              </span>
            )}
          </button>

          <button
            type="button"
            onClick={() => openSystemTab('health')}
            className="h-full px-2 hover:bg-app-hover hidden sm:flex items-center gap-1.5 text-app-muted hover:text-app-text transition-colors min-w-0 truncate"
            title="Push login isolation status"
          >
            {credActive ? (
              <span className="flex items-center gap-1 text-app-muted truncate">
                <ShieldCheck className="w-3 h-3 text-app-ok shrink-0" />
                <span className="truncate">Per-Repo Push Auth</span>
              </span>
            ) : (
              <span className="flex items-center gap-1.5 text-app-muted truncate">
                <span className="w-1.5 h-1.5 rounded-full bg-app-warn shrink-0" aria-hidden="true" />
                <span className="truncate">OS-Cached Login</span>
              </span>
            )}
          </button>

          {inspection?.effectiveEmail && (
            <span className="hidden xl:inline-block px-2 font-mono text-[11px] text-app-dim truncate">
              {inspection.effectiveName} &lt;{inspection.effectiveEmail}&gt;
            </span>
          )}
        </div>

        <div className="flex items-center h-full shrink-0 pr-1">
          <div
            className="flex items-center h-full border-r border-app-border pr-1 mr-1"
            title="UI Zoom (Ctrl+=, Ctrl+-, Ctrl+0)"
          >
            <button
              type="button"
              aria-label="Zoom out"
              onClick={zoomOut}
              className="h-full px-1.5 hover:bg-app-hover text-app-muted hover:text-app-text"
              title="Zoom Out (Ctrl+-)"
            >
              <Minus className="w-2.5 h-2.5" />
            </button>
            <button
              type="button"
              aria-label="Reset zoom to 100%"
              onClick={zoomReset}
              className="h-full px-1.5 hover:bg-app-hover font-mono text-[11px] text-app-muted hover:text-app-text"
              title="Reset Zoom to 100% (Ctrl+0)"
            >
              {zoomPercent}%
            </button>
            <button
              type="button"
              aria-label="Zoom in"
              onClick={zoomIn}
              className="h-full px-1.5 hover:bg-app-hover text-app-muted hover:text-app-text"
              title="Zoom In (Ctrl+=)"
            >
              <Plus className="w-2.5 h-2.5" />
            </button>
          </div>

          <button
            type="button"
            onClick={() => setDrawerOpen((v) => !v)}
            className="h-full px-2 hover:bg-app-hover flex items-center gap-1.5 text-app-muted hover:text-app-text transition-colors"
            title="Toggle Activity Log (Ctrl+J)"
          >
            <Terminal className="w-3 h-3" />
            <span>Activity Log ({logs.length})</span>
          </button>
          <span className="px-2 text-[11px] font-mono text-app-dim">v2.6.4</span>
        </div>
      </footer>
      </div>

      <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} items={commandItems} />

      <CloneAndNewModal
        open={cloneModalOpen}
        onClose={() => setCloneModalOpen(false)}
        accounts={accounts}
        history={history}
        onSelectRepo={(p) => {
          void inspectRepo(p, true);
        }}
        onRefresh={refreshAll}
        onScan={scanRepos}
        onOpenAccounts={() => {
          setCloneModalOpen(false);
          openAccountsTab('profiles');
        }}
      />

      <DiagnoseErrorModal
        open={diagnoseOpen}
        onClose={() => setDiagnoseOpen(false)}
        activeRepoPath={diagnoseRepoPath}
        initialErrorText={diagnoseInitialErr}
        onAnalyze={handleAnalyzeError}
        onApplyFix={handleApplyFix}
      />

      {/* Focused Quick Profile Switch Popover Modal */}
      <Modal
        open={quickAccountOpen}
        onClose={() => setQuickAccountOpen(false)}
        title={activeRepoPath ? `Switch Account: ${repoLabel}` : 'Set Global Fallback Account'}
        width="max-w-md"
      >
        <div className="space-y-3 text-xs">
          <p className="text-app-muted">
            {activeRepoPath
              ? `Applies commit email & credential namespace inside ${repoLabel} only (.git/config).`
              : 'Updates ~/.gitconfig fallback for folders without a local or folder rule.'}
          </p>
          {accounts.length === 0 ? (
            <button
              type="button"
              onClick={() => {
                setQuickAccountOpen(false);
                openAccountsTab('profiles');
              }}
              className="btn-primary w-full"
            >
              Add or Import Account First →
            </button>
          ) : (
            <div className="divide-y divide-app-border surface max-h-72 overflow-y-auto">
              {accounts.map((acc) => {
                const isCurrent = acc.name.toLowerCase() === activeIdentityName.toLowerCase();
                return (
                  <button
                    key={acc.id}
                    type="button"
                    onClick={async () => {
                      await handleSwitchProfile(acc.name, activeRepoPath ? 'local' : 'global');
                      setQuickAccountOpen(false);
                    }}
                    className="w-full px-3.5 py-2.5 flex items-center justify-between gap-2 text-left hover:bg-app-hover transition-colors"
                  >
                    <div className="min-w-0">
                      <div className="font-semibold text-app-text flex items-center gap-2">
                        <span>{acc.name}</span>
                        <span className="pill-muted">{acc.provider}</span>
                        {isCurrent && <span className="pill-ok">Active</span>}
                      </div>
                      <div className="font-mono text-[11px] text-app-muted truncate">{acc.email}</div>
                    </div>
                    <span className="text-app-accent-soft shrink-0">
                      {activeRepoPath ? 'Apply Repo' : 'Set Global'}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
          <div className="flex justify-between items-center pt-1">
            <button
              type="button"
              onClick={() => {
                setQuickAccountOpen(false);
                openAccountsTab('profiles');
              }}
              className="btn-ghost text-app-accent-soft"
            >
              Manage All Accounts →
            </button>
            <button type="button" onClick={() => setQuickAccountOpen(false)} className="btn-secondary">
              Close
            </button>
          </div>
        </div>
      </Modal>

      {/* Guide & Shortcuts Modal */}
      <Modal open={helpOpen} onClose={() => setHelpOpen(false)} title="How GitMultiverse Works & Shortcuts">
        <div className="space-y-3 text-xs text-app-muted">
          <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
            <div className="font-semibold text-app-text">1. Save Accounts &amp; Credentials</div>
            <p>Store Personal, Work, and Client profiles with Access Tokens or SSH keys in Accounts &amp; Rules.</p>
          </div>
          <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
            <div className="font-semibold text-app-text">2. Separate Logins &amp; Auto-Switch by Folder</div>
            <p>Per-Repo Push Auth stops HTTP 403 collisions; Folder Rules (`includeIf`) bind whole directories automatically.</p>
          </div>
          <div className="p-3 rounded-md bg-app-input border border-app-border space-y-1">
            <div className="font-semibold text-app-text">3. Daily Launchpad &amp; Pre-Push Safety</div>
            <p>Catch wrong-email unpushed commits before pushing, diagnose 403 errors in 2 clicks, and jump straight into VS Code or Terminal.</p>
          </div>
          <div className="p-3 rounded-md bg-app-input border border-app-border flex flex-wrap gap-3 text-[11px]">
            <span><span className="kbd">Ctrl+K</span> Quick Switch / Search</span>
            <span><span className="kbd">Ctrl+B</span> Toggle Sidebar</span>
            <span><span className="kbd">Ctrl+J</span> Toggle Activity Log</span>
            <span><span className="kbd">Ctrl + / - / 0</span> Zoom</span>
          </div>
          <div className="flex justify-end pt-1">
            <button type="button" onClick={() => setHelpOpen(false)} className="btn-primary">
              Got It
            </button>
          </div>
        </div>
      </Modal>
      {splashMounted && (
        <SplashOverlay
          visible={bootPhase !== 'done'}
          stageText={
            bootPhase === 'core'
              ? 'Loading encrypted vault & Git accounts...'
              : bootPhase === 'repos'
                ? 'Scanning local repositories...'
                : 'Workspace ready'
          }
          progress={bootPhase === 'core' ? 55 : bootPhase === 'repos' ? 84 : 100}
        />
      )}
    </div>
  );
}
