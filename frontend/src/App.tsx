import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  Bell,
  ChevronRight,
  Copy,
  DownloadCloud,
  FolderGit2,
  HelpCircle,
  KeyRound,
  Laptop,
  LayoutDashboard,
  Loader2,
  Minus,
  Moon,
  PanelLeft,
  Plus,
  RotateCcw,
  Search,
  Settings2,
  Square,
  Sun,
  Terminal,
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
import HelpCenterModal from './components/HelpCenterModal';
import AppLockOverlay from './components/AppLockOverlay';
import OverviewView, { repoBelongsToAccount } from './views/OverviewView';
import ProjectsView, { type ProjectFilterMode } from './views/ProjectsView';
import WorkspaceView, { type NavPage, type WorkspaceSubTab } from './views/WorkspaceView';
import AccountsView from './views/AccountsView';
import { CloneAndNewModal } from './views/RepositoriesView';
import SystemView, { type SystemSubTab } from './views/SystemView';
import SetupWizardView from './views/SetupWizardView';
import UninstallWizardView from './views/UninstallWizardView';
import AuthPickerView from './views/AuthPickerView';
import DevicesSyncView, { type DevicesSubTab } from './views/DevicesSyncView';

import {
  analyzeError,
  applyRescueFix,
  checkForUpdates,
  consumePostUpdateNotice,
  getAccounts,
  getAuditLogs,
  getBootMode,
  getCloneHistory,
  getDashboardStats,
  getDesktopUpdateState,
  getDirectoryRules,
  getInitialRepo,
  getPatterns,
  getSSHKeys,
  getSessionLockEnabled,
  getTelemetrySettings,
  getWorkbenchState,
  importGitAccounts,
  inspectRepoConfig,
  installStagedUpdateAndRestart,
  isWailsRuntime,
  launchUninstallerAndQuit,
  listGitHubVaultSnapshots,
  openExternalURL,
  runInstallation,
  saveWorkbenchState,
  scanRepositories,
  selectDirectory,
  shouldShowInstaller,
  startBackgroundUpdate,
  switchProfile,
  unsetRepoConfig,
  verifySessionLockPasscode,
  windowClose,
  windowIsMaximized,
  windowMinimize,
  windowToggleMaximize,
} from './api';
import type {
  Account,
  AuditLog,
  CloneEntry,
  DesktopUpdateState,
  DashboardStats,
  DirectoryRule,
  GitHubVaultSnapshotSummary,
  OutputLogEntry,
  Pattern,
  ProjectGroup,
  RepoConfigInspection,
  RepoScanResult,
  SSHKey,
  WorkbenchUIState,
} from './api/types';
import {
  captureOptInDesktopError,
  installGlobalTelemetryListeners,
  setTelemetryCapturePreferences,
  setTelemetryCurrentView,
} from './utils/telemetryBreadcrumbs';

const DEFAULT_UI_STATE: WorkbenchUIState = {
  visualSpecVersion: 2,
  windowWidth: 1280,
  windowHeight: 820,
  maximized: false,
  zoomLevel: 1.0,
  theme: 'light',
  density: 'comfortable',
  codeFontSize: 13,
  explorerOpen: true,
  outputOpen: false,
  activeTab: 'overview',
  activeRepo: '',
  accountsSub: 'profiles',
  reposSub: 'clone',
  systemSub: 'overview',
  pinnedRepos: [],
  projectGroups: [],
};

function clampZoom(z: number): number {
  const rounded = Math.round(z * 10) / 10;
  return Math.min(1.5, Math.max(0.7, rounded));
}

function normalizePage(tab?: string): NavPage {
  if (tab === 'projects' || tab === 'workspace' || tab === 'accounts' || tab === 'devices' || tab === 'system') return tab;
  if (tab === 'repos') return 'projects';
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
): SystemSubTab {
  if (tab === 'guard' || sub === 'health') return 'health';
  if (sub === 'backup' || sub === 'cli' || sub === 'appearance' || sub === 'security' || sub === 'general' || sub === 'privacy' || sub === 'help') {
    return sub;
  }
  return 'overview';
}

function normalizeTheme(t?: string): 'dark' | 'light' | 'system' {
  if (t === 'dark' || t === 'system') return t;
  return 'light';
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
        const savedPickerState = await getWorkbenchState().catch(() => null);
        if (!alive) return;
        const t = normalizeTheme(savedPickerState?.theme || localStorage.getItem('gitm_theme') || 'dark');
        const resolvedPickerTheme =
          t === 'system'
            ? window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches
              ? 'dark'
              : 'light'
            : t;
        document.documentElement.setAttribute('data-theme', resolvedPickerTheme);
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

const WORKSPACE_NAV: { id: 'overview' | 'projects'; label: string; icon: typeof LayoutDashboard }[] = [
  { id: 'overview', label: 'Overview', icon: LayoutDashboard },
  { id: 'projects', label: 'Projects', icon: FolderGit2 },
];

const MANAGE_NAV: { id: 'accounts' | 'devices' | 'system'; label: string; icon: typeof KeyRound }[] = [
  { id: 'accounts', label: 'Accounts & Rules', icon: KeyRound },
  { id: 'devices', label: 'Devices & Sync', icon: Laptop },
  { id: 'system', label: 'Settings & Health', icon: Settings2 },
];

const NAV_ITEMS = [...WORKSPACE_NAV, ...MANAGE_NAV];

function DesktopApp({ initialState }: { initialState: WorkbenchUIState }) {
  const { toast } = useToast();

  const [page, setPage] = useState<NavPage>(() => normalizePage(initialState.activeTab));
  const [workspaceSub, setWorkspaceSub] = useState<WorkspaceSubTab>('changes');
  const [projectsFilter, setProjectsFilter] = useState<ProjectFilterMode>('all');
  const [accountsSub, setAccountsSub] = useState<'profiles' | 'ssh' | 'rules' | 'workspaces' | 'oauth'>(() =>
    normalizeAccountsSub(initialState.activeTab, initialState.accountsSub)
  );
  const [devicesSub, setDevicesSub] = useState<DevicesSubTab>('overview');
  const [systemSub, setSystemSub] = useState<SystemSubTab>(() =>
    normalizeSystemSub(initialState.activeTab, initialState.systemSub)
  );
  const [notifOpen, setNotifOpen] = useState(false);
  const [theme, setTheme] = useState<'dark' | 'light' | 'system'>(() => normalizeTheme(initialState.theme));
  const [density, setDensity] = useState<'comfortable' | 'compact'>(() =>
    initialState.density === 'compact' ? 'compact' : 'comfortable'
  );
  const [codeFontSize, setCodeFontSize] = useState<number>(() =>
    initialState.codeFontSize && initialState.codeFontSize >= 12 && initialState.codeFontSize <= 16
      ? initialState.codeFontSize
      : 13
  );
  const [pinnedRepos, setPinnedRepos] = useState<string[]>(() => initialState.pinnedRepos || []);
  const [projectGroups, setProjectGroups] = useState<ProjectGroup[]>(() => initialState.projectGroups || []);
  const [sessionLocked, setSessionLocked] = useState(false);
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
  const [repoFilter] = useState<'all' | 'warn'>('all');
  const [repoSearch] = useState('');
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
  const notifRef = useRef<HTMLDivElement | null>(null);
  const [inspection, setInspection] = useState<RepoConfigInspection | null>(null);
  const [scanning, setScanning] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [logs, setLogs] = useState<OutputLogEntry[]>([]);
  const [focusRootsSection, setFocusRootsSection] = useState(false);
  const [updateState, setUpdateState] = useState<DesktopUpdateState | null>(null);
  const prevUpdatePhaseRef = useRef<string>('idle');
  const autoInstallWhenReadyRef = useRef<boolean>(false);
  const [bootPhase, setBootPhase] = useState<'core' | 'repos' | 'done'>('core');
  const [splashMounted, setSplashMounted] = useState(
    () => !(typeof window !== 'undefined' && window.innerWidth <= 700 && window.innerHeight <= 520)
  );

  useEffect(() => {
    const applyTheme = () => {
      const resolved =
        theme === 'system'
          ? window.matchMedia?.('(prefers-color-scheme: dark)').matches
            ? 'dark'
            : 'light'
          : theme;
      document.documentElement.setAttribute('data-theme', resolved);
      try {
        localStorage.setItem('gitm_theme', theme);
      } catch {
        // Ignore storage errors
      }
    };
    applyTheme();
    if (theme === 'system' && window.matchMedia) {
      const mq = window.matchMedia('(prefers-color-scheme: dark)');
      const onChange = () => applyTheme();
      mq.addEventListener?.('change', onChange);
      return () => mq.removeEventListener?.('change', onChange);
    }
  }, [theme]);

  useEffect(() => {
    document.documentElement.setAttribute('data-density', density);
    document.documentElement.style.setProperty('--app-code-size', `${codeFontSize}px`);
  }, [density, codeFontSize]);

  useEffect(() => {
    getSessionLockEnabled()
      .then((enabled) => {
        if (enabled) setSessionLocked(true);
      })
      .catch(() => {});
    const onF1 = (e: KeyboardEvent) => {
      if (e.key === 'F1') {
        e.preventDefault();
        setHelpOpen((v) => !v);
      }
    };
    window.addEventListener('keydown', onF1);
    return () => window.removeEventListener('keydown', onF1);
  }, []);

  useEffect(() => {
    if (!notifOpen) return;
    if (paletteOpen || cloneModalOpen || diagnoseOpen || helpOpen || quickAccountOpen || drawerOpen) {
      setNotifOpen(false);
      return;
    }
    const onDown = (e: MouseEvent) => {
      if (notifRef.current && !notifRef.current.contains(e.target as Node)) {
        setNotifOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setNotifOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [notifOpen, paletteOpen, cloneModalOpen, diagnoseOpen, helpOpen, quickAccountOpen, drawerOpen]);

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
    const sub =
      page === 'accounts'
        ? accountsSub
        : page === 'devices'
        ? devicesSub
        : page === 'system'
        ? systemSub
        : page === 'workspace'
        ? workspaceSub
        : '';
    setTelemetryCurrentView(sub ? `${page}/${sub}` : page);
  }, [page, activeRepoPath, workspaceSub, accountsSub, devicesSub, systemSub]);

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
        visualSpecVersion: 2,
        windowWidth: initialState.windowWidth || 1280,
        windowHeight: initialState.windowHeight || 820,
        maximized: initialState.maximized,
        zoomLevel,
        theme,
        density,
        codeFontSize,
        explorerOpen,
        outputOpen: drawerOpen,
        activeTab: page,
        activeRepo: activeRepoPath,
        accountsSub,
        reposSub: 'clone',
        systemSub,
        pinnedRepos,
        projectGroups,
      }).catch(() => {});
    }, 200);
    return () => {
      if (saveTimerRef.current !== null) window.clearTimeout(saveTimerRef.current);
    };
  }, [
    theme,
    density,
    codeFontSize,
    pinnedRepos,
    projectGroups,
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
        void (async () => {
          const updatedTo = await consumePostUpdateNotice().catch(() => '');
          if (updatedTo) {
            toast(`GitMultiverse updated to v${updatedTo}`, 'success');
            addLog('system', `Updated to v${updatedTo} cleanly`);
          }
          const initialUpd = await getDesktopUpdateState().catch(() => null);
          if (initialUpd) {
            prevUpdatePhaseRef.current = initialUpd.state;
            setUpdateState(initialUpd);
          }
          try {
            await checkForUpdates();
            const synced = await getDesktopUpdateState();
            prevUpdatePhaseRef.current = synced.state;
            setUpdateState(synced);
          } catch {
            // Keep offline startup silent if GitHub Releases is unreachable.
          }
        })();
      }
    })();
  }, [addLog, initialBootRepo, refreshAll, scanRepos, toast]);

  const handleCheckForUpdates = useCallback(async (): Promise<DesktopUpdateState | null> => {
    await checkForUpdates();
    const next = await getDesktopUpdateState();
    prevUpdatePhaseRef.current = next.state;
    setUpdateState(next);
    return next;
  }, []);

  const handleRestartToUpdate = useCallback(async () => {
    if (updateState?.state === 'installing') return;
    autoInstallWhenReadyRef.current = false;
    prevUpdatePhaseRef.current = 'installing';
    setUpdateState((prev) =>
      prev
        ? {
            ...prev,
            state: 'installing',
            message: `Installing v${prev.latestVersion} & restarting...`,
          }
        : prev
    );
    try {
      await installStagedUpdateAndRestart();
    } catch (err) {
      const latest = await getDesktopUpdateState().catch(() => null);
      if (latest) {
        prevUpdatePhaseRef.current = latest.state;
        setUpdateState(latest);
      }
      toast(String(err), 'error');
    }
  }, [toast, updateState?.state]);

  const handleStartBackgroundUpdate = useCallback(async () => {
    const cur = updateState;
    if (cur && cur.updateAvailable && !cur.supportsInAppInstall) {
      if (cur.releaseUrl) {
        await openExternalURL(cur.releaseUrl).catch(() => {});
      }
      return;
    }
    try {
      autoInstallWhenReadyRef.current = true;
      const next = await startBackgroundUpdate();
      prevUpdatePhaseRef.current = next.state;
      setUpdateState(next);
      if (next.state === 'error') {
        autoInstallWhenReadyRef.current = false;
        toast(next.errorMessage || 'Update download failed', 'error');
      } else if (next.state === 'ready') {
        autoInstallWhenReadyRef.current = false;
        toast(`Update v${next.latestVersion} verified — installing & restarting...`, 'info');
        await handleRestartToUpdate();
      } else if (next.state === 'downloading') {
        toast(`Downloading v${next.latestVersion} in background — app will auto-restart when verified.`, 'info');
      }
    } catch (err) {
      autoInstallWhenReadyRef.current = false;
      toast(String(err), 'error');
    }
  }, [handleRestartToUpdate, toast, updateState]);

  useEffect(() => {
    if (updateState?.state !== 'downloading' && updateState?.state !== 'installing') {
      return;
    }
    let alive = true;
    const timer = window.setInterval(async () => {
      try {
        const next = await getDesktopUpdateState();
        if (!alive) return;
        const prevPhase = prevUpdatePhaseRef.current;
        prevUpdatePhaseRef.current = next.state;
        setUpdateState(next);
        if (prevPhase === 'downloading' && next.state === 'ready') {
          addLog('system', `Update v${next.latestVersion} staged & SHA-256 verified`);
          if (autoInstallWhenReadyRef.current) {
            autoInstallWhenReadyRef.current = false;
            toast(`v${next.latestVersion} verified — restarting cleanly to apply...`, 'info');
            void handleRestartToUpdate();
          } else {
            toast(`v${next.latestVersion} downloaded & SHA-256 verified. Click Restart to Update.`, 'success');
          }
        } else if (prevPhase === 'downloading' && next.state === 'error') {
          autoInstallWhenReadyRef.current = false;
          toast(next.errorMessage || 'Background update download failed', 'error');
        } else if (!isWailsRuntime() && prevPhase === 'installing' && next.state === 'idle') {
          toast(`Preview simulated update to v${next.currentVersion}`, 'success');
        }
      } catch {
        // Ignore transient poll errors while restarting.
      }
    }, 350);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, [addLog, handleRestartToUpdate, toast, updateState?.state]);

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
    installGlobalTelemetryListeners();
    void getTelemetrySettings()
      .then((tel) => {
        if (tel) {
          setTelemetryCapturePreferences({
            enabled: tel.enabled,
            captureDesktop: tel.captureDesktop,
            captureBreadcrumbs: tel.captureBreadcrumbs,
          });
        }
      })
      .catch(() => {});
    const onGlobalError = (ev: ErrorEvent) => {
      void captureOptInDesktopError('window/runtime', 'UNCAUGHT_ERROR', ev.message || 'Uncaught desktop error', ev.error?.stack || '');
    };
    const onUnhandledRejection = (ev: PromiseRejectionEvent) => {
      const msg = ev.reason instanceof Error ? ev.reason.message : String(ev.reason || 'Unhandled rejection');
      const stack = ev.reason instanceof Error ? ev.reason.stack || '' : '';
      void captureOptInDesktopError('window/promise', 'UNHANDLED_REJECTION', msg, stack);
    };
    window.addEventListener('error', onGlobalError);
    window.addEventListener('unhandledrejection', onUnhandledRejection);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('wheel', onWheel);
      window.removeEventListener('error', onGlobalError);
      window.removeEventListener('unhandledrejection', onUnhandledRejection);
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

  const openSystemTab = useCallback(
    (
      sub: SystemSubTab = 'overview',
      highlightFolders = false
    ) => {
      setSystemSub(sub);
      setFocusRootsSection(highlightFolders);
      setPage('system');
    },
    []
  );

  const openDevicesTab = useCallback((sub: DevicesSubTab = 'overview') => {
    setDevicesSub(sub);
    setPage('devices');
  }, []);

  const togglePinRepo = useCallback((repoPath: string) => {
    const norm = (p: string) => p.replace(/[\\/]+$/, '').toLowerCase();
    const targetKey = norm(repoPath);
    setPinnedRepos((prev) =>
      prev.some((p) => norm(p) === targetKey)
        ? prev.filter((p) => norm(p) !== targetKey)
        : [...prev, repoPath]
    );
  }, []);

  const relinkRepoPath = useCallback((oldPath: string, newPath: string) => {
    const norm = (p: string) => p.replace(/[\\/]+$/, '').toLowerCase();
    const oldKey = norm(oldPath);
    setPinnedRepos((prev) => prev.map((p) => (norm(p) === oldKey ? newPath : p)));
    setProjectGroups((prev) =>
      prev.map((g) => ({
        ...g,
        repoPaths: g.repoPaths.map((p) => (norm(p) === oldKey ? newPath : p)),
      }))
    );
  }, []);

  const commandItems = useMemo<CommandItem[]>(() => {
    const repoBase = activeRepoPath ? activeRepoPath.split(/[\\/]/).filter(Boolean).pop() : '';
    const base: CommandItem[] = [
      { id: 'nav-overview', group: 'Navigate', label: 'Overview (Workspace Dashboard)', keywords: 'home summary dashboard', kind: 'view', run: () => setPage('overview') },
      { id: 'nav-projects', group: 'Navigate', label: 'Projects (All & Grouped Repositories)', keywords: 'repos external protected folder', kind: 'view', run: () => setPage('projects') },
      ...(activeRepoPath
        ? [
            {
              id: 'nav-workspace-env',
              group: 'Navigate',
              label: `Env & Secrets (${repoBase})`,
              detail: 'Encrypt, unlock, or share .env.gitm secrets with your team',
              keywords: 'env dotenv secrets lock vault encrypt team',
              kind: 'view' as const,
              run: () => {
                setWorkspaceSub('env');
                setPage('workspace');
              },
            },
          ]
        : [
            {
              id: 'nav-env-pick',
              group: 'Navigate',
              label: 'Env & Secrets (Select a Project Repository)',
              detail: 'Open Projects to manage .env / .env.gitm encryption and team sharing',
              keywords: 'env dotenv secrets lock vault encrypt team',
              kind: 'view' as const,
              run: () => {
                if (repos.length > 0) {
                  setWorkspaceSub('env');
                  void inspectRepo(repos[0].path, true);
                } else {
                  setPage('projects');
                }
              },
            },
          ]),
      { id: 'nav-accounts', group: 'Navigate', label: 'Accounts & Rules (Profiles, Tokens, Scopes)', keywords: 'oauth pat permissions scopes profiles', kind: 'view', run: () => openAccountsTab('profiles') },
      { id: 'nav-ssh', group: 'Navigate', label: 'SSH Keys (Generate, Import, Upload to GitHub)', keywords: 'ssh ed25519 key fingerprint public', kind: 'view', run: () => openAccountsTab('ssh') },
      { id: 'nav-devices', group: 'Navigate', label: 'Devices & Sync (Paired Devices, Vault, Transfers)', keywords: 'sync gmshelf handoff backup device vault', kind: 'view', run: () => setPage('devices') },
      { id: 'nav-rules', group: 'Navigate', label: 'Auto-Switch Rules (Folders & Clone URLs)', keywords: 'rules simulation match folder pattern', kind: 'repo', run: () => openAccountsTab('rules') },
      { id: 'nav-workspaces', group: 'Navigate', label: 'Workspaces & Circles (Policies, Teams, Manifests)', keywords: 'workspace circle isolation rbac grant manifest', kind: 'view', run: () => openAccountsTab('workspaces') },
      { id: 'nav-system', group: 'Navigate', label: 'Settings & Health (CLI, Doctor, Backup)', keywords: 'doctor health cli theme lock backup recovery', kind: 'view', run: () => openSystemTab('general') },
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
  const activeIdentityScope = activeRepoPath && inspection?.activeAccount ? 'This Repo' : 'Local';
  const isFramelessDesktop = isWailsRuntime();
  const isMacDesktop = isFramelessDesktop && /mac|darwin/i.test(navigator.userAgent);
  const zoomPercent = Math.round(zoomLevel * 100);
  const staleRulesCount = rules.filter((r) => r.exists === false).length;

  const accountsSubLabels: Record<'profiles' | 'ssh' | 'rules' | 'workspaces' | 'oauth', string> = {
    profiles: 'Accounts',
    ssh: 'SSH Keys',
    rules: 'Rules & Policies',
    workspaces: 'Workspaces',
    oauth: 'Authentication',
  };
  const devicesSubLabels: Record<DevicesSubTab, string> = {
    overview: 'Overview',
    devices: 'Devices',
    scope: 'Sync scope',
    transfers: 'Transfers',
    shelf: 'Device shelf',
  };
  const systemSubLabels: Record<SystemSubTab, string> = {
    overview: 'Overview',
    general: 'General',
    appearance: 'Appearance',
    security: 'Security & Guards',
    cli: 'Diagnostics',
    health: 'Recovery',
    backup: 'Backup & Restore',
    privacy: 'Privacy',
    help: 'Help',
  };
  const workspaceSubLabels: Record<WorkspaceSubTab, string> = {
    changes: 'Changes & Ship',
    env: 'Secrets',
    identity: 'Identity & Auth',
    history: 'History & Config',
  };
  const incomingVaultCount = vaultSnapshots.filter((s) => s.fromOtherDevice).length;
  const pinnedReposCount = repos.filter((r) =>
    pinnedRepos.some((p) => p.replace(/[\\/]+$/, '').toLowerCase() === r.path.replace(/[\\/]+$/, '').toLowerCase())
  ).length;
  const protectedReposCount = repos.filter((r) => !r.hasIssue).length;
  const externalReposCount = repos.filter((r) => Boolean(r.isExternalOrigin)).length;
  void visibleRepos;
  void dupBaseCounts;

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
      {/* Two-Pane Design Spec Shell (Dark Navy Sidebar #171D2A + Crisp Main Shell) */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {explorerOpen ? (
          <aside className="w-[242px] bg-sb-bg border-r border-sb-border text-sb-muted flex flex-col min-h-0 overflow-hidden select-none shrink-0">
            {/* Brand Header Lockup (Design Spec downloadll.svg) */}
            <div className="px-4 pt-4 pb-3 flex items-center justify-between gap-2 shrink-0 wails-drag">
              <button
                type="button"
                onClick={() => setPage('overview')}
                className="flex items-center gap-2.5 text-left wails-no-drag"
              >
                <BrandMark className="w-9 h-9 shrink-0" />
                <div className="min-w-0">
                  <div className="text-[15px] font-bold text-sb-text leading-tight truncate">GitMultiverse</div>
                  <div className="text-[9px] font-semibold tracking-[1.3px] text-sb-dim uppercase mt-0.5">
                    Developer Workspace
                  </div>
                </div>
              </button>
            </div>

            {/* Unified Contextual Accordion Navigation (Sub-items nested cleanly directly under parent) */}
            <nav aria-label="Main navigation" className="flex-1 min-h-0 overflow-y-auto px-3 py-2 space-y-4">
              <div className="space-y-1">
                <div className="px-2 pb-1 text-[10px] font-bold tracking-[1.2px] uppercase text-sb-dim">
                  Workspace
                </div>
                {WORKSPACE_NAV.map((item) => {
                  const Icon = item.icon;
                  const active =
                    item.id === 'projects'
                      ? page === 'projects' || page === 'workspace'
                      : page === item.id;
                  return (
                    <div key={item.id} className="space-y-1">
                      <button
                        type="button"
                        onClick={() => setPage(item.id)}
                        className={`relative w-full px-3 py-2 rounded-[9px] flex items-center justify-between gap-2 text-xs transition-colors ${
                          active
                            ? 'bg-sb-active text-sb-text font-semibold'
                            : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                        }`}
                      >
                        {active && (
                          <span className="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-full bg-sb-accent" aria-hidden="true" />
                        )}
                        <span className="flex items-center gap-2.5 min-w-0">
                          <Icon className={`w-4 h-4 shrink-0 ${active ? 'text-sb-accent' : 'text-sb-dim'}`} />
                          <span className="truncate">{item.label}</span>
                        </span>
                        {item.id === 'overview' && allWarnCount > 0 && (
                          <span className="w-2 h-2 rounded-full bg-app-warn shrink-0" title={`${allWarnCount} pending checks`} />
                        )}
                      </button>

                      {item.id === 'projects' && page === 'projects' && (
                        <div className="pt-0.5 pb-1 pl-3 ml-2 border-l border-sb-border/60 space-y-0.5">
                          {(
                            [
                              ['all', 'All repositories', repos.length],
                              ['pinned', 'Pinned', pinnedReposCount],
                              ['external', 'External', externalReposCount],
                            ] as const
                          ).map(([mode, label, count]) => (
                            <button
                              key={mode}
                              type="button"
                              onClick={() => setProjectsFilter(mode)}
                              className={`w-full px-2.5 py-1.5 rounded-[7px] flex items-center justify-between text-xs transition-colors ${
                                projectsFilter === mode
                                  ? 'bg-sb-active text-sb-text font-semibold'
                                  : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                              }`}
                            >
                              <span>{label}</span>
                              <span className="text-[10px] font-mono text-sb-dim">{String(count).padStart(2, '0')}</span>
                            </button>
                          ))}
                          <button
                            type="button"
                            onClick={() => setProjectsFilter(projectsFilter === 'protected' ? 'all' : 'protected')}
                            className={`w-full px-2.5 py-1.5 rounded-[7px] flex items-center justify-between text-xs transition-colors ${
                              projectsFilter === 'protected'
                                ? 'bg-sb-active text-sb-text font-semibold'
                                : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                            }`}
                          >
                            <span className="flex items-center gap-2">
                              <span className="w-2 h-2 rounded-full bg-[#4CC49A]" />
                              Protected
                            </span>
                            <span className="text-[10px] font-mono text-sb-dim">{String(protectedReposCount).padStart(2, '0')}</span>
                          </button>
                          <button
                            type="button"
                            onClick={() => setProjectsFilter(projectsFilter === 'attention' ? 'all' : 'attention')}
                            className={`w-full px-2.5 py-1.5 rounded-[7px] flex items-center justify-between text-xs transition-colors ${
                              projectsFilter === 'attention'
                                ? 'bg-sb-active text-sb-text font-semibold'
                                : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                            }`}
                          >
                            <span className="flex items-center gap-2">
                              <span className="w-2 h-2 rounded-full bg-[#E9A64F]" />
                              Needs attention
                            </span>
                            <span className="text-[10px] font-mono text-sb-dim">{String(allWarnCount).padStart(2, '0')}</span>
                          </button>
                        </div>
                      )}

                      {item.id === 'projects' && page === 'workspace' && (
                        <div className="pt-0.5 pb-1 pl-3 ml-2 border-l border-sb-border/60 space-y-1">
                          {repos.length > 0 ? (
                            <select
                              aria-label="Switch workspace repository"
                              value={activeRepoPath}
                              onChange={(e) => {
                                if (e.target.value) void inspectRepo(e.target.value, true);
                              }}
                              className="w-full px-2 py-1.5 rounded-[7px] bg-sb-card border border-sb-border text-[11px] font-mono text-sb-text focus:outline-none focus:border-sb-accent"
                            >
                              {!activeRepoPath && <option value="">Select repository...</option>}
                              {repos.map((r) => {
                                const nm = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
                                return (
                                  <option key={r.path} value={r.path}>
                                    {nm}
                                  </option>
                                );
                              })}
                            </select>
                          ) : (
                            <div className="px-2 text-[11px] font-mono text-sb-dim truncate">{repoLabel}</div>
                          )}
                          {(
                            [
                              ['changes', 'Changes & Ship'],
                              ['env', 'Secrets'],
                              ['identity', 'Identity & Auth'],
                              ['history', 'History & Config'],
                            ] as const
                          ).map(([id, label]) => (
                            <button
                              key={id}
                              type="button"
                              onClick={() => setWorkspaceSub(id)}
                              className={`w-full px-2.5 py-1.5 rounded-[7px] text-left text-xs transition-colors ${
                                workspaceSub === id
                                  ? 'bg-sb-active text-sb-text font-semibold'
                                  : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                              }`}
                            >
                              {label}
                            </button>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>

              <div className="space-y-1">
                <div className="px-2 pb-1 text-[10px] font-bold tracking-[1.2px] uppercase text-sb-dim">
                  Manage
                </div>
                {MANAGE_NAV.map((item) => {
                  const Icon = item.icon;
                  const active = page === item.id;
                  return (
                    <div key={item.id} className="space-y-1">
                      <button
                        type="button"
                        onClick={() => {
                          if (item.id === 'system') openSystemTab('overview');
                          else if (item.id === 'devices') openDevicesTab('overview');
                          else setPage(item.id);
                        }}
                        className={`relative w-full px-3 py-2 rounded-[9px] flex items-center justify-between gap-2 text-xs transition-colors ${
                          active
                            ? 'bg-sb-active text-sb-text font-semibold'
                            : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                        }`}
                      >
                        {active && (
                          <span className="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-full bg-sb-accent" aria-hidden="true" />
                        )}
                        <span className="flex items-center gap-2.5 min-w-0">
                          <Icon className={`w-4 h-4 shrink-0 ${active ? 'text-sb-accent' : 'text-sb-dim'}`} />
                          <span className="truncate">{item.label}</span>
                        </span>
                        {item.id === 'devices' && incomingVaultCount > 0 && (
                          <span className="text-[10px] font-mono tabular-nums px-1.5 py-0.5 rounded-full bg-sb-card text-sb-dim">
                            {incomingVaultCount}
                          </span>
                        )}
                      </button>

                      {active && item.id === 'accounts' && (
                        <div className="pt-0.5 pb-1 pl-3 ml-2 border-l border-sb-border/60 space-y-0.5">
                          {(
                            [
                              ['profiles', 'Accounts'],
                              ['ssh', 'SSH Keys'],
                              ['rules', 'Rules & Policies'],
                              ['workspaces', 'Workspaces'],
                            ] as const
                          ).map(([sub, label]) => (
                            <button
                              key={sub}
                              type="button"
                              onClick={() => setAccountsSub(sub)}
                              className={`w-full px-2.5 py-1.5 rounded-[7px] text-left text-xs transition-colors ${
                                accountsSub === sub
                                  ? 'bg-sb-active text-sb-text font-semibold'
                                  : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                              }`}
                            >
                              {label}
                            </button>
                          ))}
                        </div>
                      )}

                      {active && item.id === 'devices' && (
                        <div className="pt-0.5 pb-1 pl-3 ml-2 border-l border-sb-border/60 space-y-0.5">
                          {(
                            [
                              ['overview', 'Overview'],
                              ['devices', 'Devices'],
                              ['scope', 'Sync scope'],
                              ['transfers', 'Transfers'],
                              ['shelf', 'Device shelf'],
                            ] as const
                          ).map(([sub, label]) => (
                            <button
                              key={sub}
                              type="button"
                              onClick={() => setDevicesSub(sub)}
                              className={`w-full px-2.5 py-1.5 rounded-[7px] text-left text-xs transition-colors ${
                                devicesSub === sub
                                  ? 'bg-sb-active text-sb-text font-semibold'
                                  : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                              }`}
                            >
                              {label}
                            </button>
                          ))}
                        </div>
                      )}

                      {active && item.id === 'system' && (
                        <div className="pt-0.5 pb-1 pl-3 ml-2 border-l border-sb-border/60 space-y-0.5">
                          {(
                            [
                              ['overview', 'Overview'],
                              ['general', 'General'],
                              ['appearance', 'Appearance'],
                              ['security', 'Security & Guards'],
                              ['cli', 'Diagnostics'],
                              ['backup', 'Backup & Restore'],
                              ['health', 'Recovery'],
                            ] as const
                          ).map(([sub, label]) => (
                            <button
                              key={sub}
                              type="button"
                              onClick={() => openSystemTab(sub)}
                              className={`w-full px-2.5 py-1.5 rounded-[7px] text-left text-xs transition-colors ${
                                systemSub === sub
                                  ? 'bg-sb-active text-sb-text font-semibold'
                                  : 'text-sb-muted hover:bg-sb-hover hover:text-sb-text'
                              }`}
                            >
                              {label}
                            </button>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </nav>

            {/* Bottom Current Device Card (Overview Spec downloadll) + Local Profile Lockup */}
            <div className="p-3 space-y-2.5 border-t border-sb-border shrink-0">
              {page === 'overview' && (
                <button
                  type="button"
                  onClick={() => openDevicesTab('devices')}
                  className="w-full p-2.5 rounded-[9px] bg-sb-card border border-sb-border hover:border-sb-accent/60 text-left flex items-center gap-2.5 transition-colors"
                >
                  <div className="w-8 h-8 rounded-[8px] bg-[#2E3D55] flex items-center justify-center shrink-0">
                    <Laptop className="w-4 h-4 text-[#AAB8D1]" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="text-[11px] font-semibold text-sb-text truncate">This computer</div>
                    <div className="flex items-center gap-1.5 text-[10px] text-[#8FD8BD]">
                      <span className="w-1.5 h-1.5 rounded-full bg-[#4CC49A]" />
                      <span>{credActive ? 'Protected' : 'Local device'}</span>
                    </div>
                  </div>
                </button>
              )}

              <button
                type="button"
                onClick={() => setQuickAccountOpen(true)}
                className="w-full px-1 py-1 rounded-[7px] hover:bg-sb-hover flex items-center justify-between gap-2 text-left transition-colors"
                title="Switch active Git profile"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  <div className="w-8 h-8 rounded-full bg-[#34445E] flex items-center justify-center text-[11px] font-bold text-white shrink-0">
                    {(activeIdentityName.slice(0, 2) || 'GM').toUpperCase()}
                  </div>
                  <div className="min-w-0">
                    <div className="text-[11px] font-semibold text-sb-text truncate">{activeIdentityName}</div>
                    <div className="text-[10px] text-sb-dim truncate">{activeIdentityScope} profile</div>
                  </div>
                </div>
                <ChevronRight className="w-3.5 h-3.5 text-sb-dim shrink-0" />
              </button>
            </div>
          </aside>
        ) : (
          <aside className="w-14 bg-sb-bg border-r border-sb-border flex flex-col items-center justify-between py-3 select-none shrink-0">
            <div className="w-full flex flex-col items-center gap-2">
              <button
                type="button"
                aria-label="Go to Overview"
                onClick={() => setPage('overview')}
                className="mb-2 flex items-center justify-center"
              >
                <BrandMark className="w-8 h-8 shrink-0" />
              </button>
              {NAV_ITEMS.map((item) => {
                const Icon = item.icon;
                const active = page === item.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    aria-label={item.label}
                    onClick={() => setPage(item.id)}
                    title={item.label}
                    className={`w-9 h-9 rounded-[8px] flex items-center justify-center transition-colors ${
                      active ? 'bg-sb-active text-sb-accent' : 'text-sb-dim hover:text-sb-text hover:bg-sb-hover'
                    }`}
                  >
                    <Icon className="w-4 h-4" />
                  </button>
                );
              })}
            </div>
            <button
              type="button"
              aria-label="Expand sidebar"
              onClick={() => setExplorerOpen(true)}
              title="Expand Sidebar (Ctrl+B)"
              className="w-9 h-9 rounded-[8px] flex items-center justify-center text-sb-dim hover:text-sb-text hover:bg-sb-hover"
            >
              <PanelLeft className="w-4 h-4" />
            </button>
          </aside>
        )}

        {/* Right Workspace Column: Clean Top Header + Canvas + Activity Drawer + Footer */}
        <div className="flex-1 flex flex-col min-w-0 bg-app-bg overflow-hidden">
          <header
            onDoubleClick={(e) => {
              if (isFramelessDesktop && (e.target as HTMLElement).closest('.wails-no-drag') === null) {
                windowToggleMaximize()
                  .then(() => windowIsMaximized().then(setIsMaximized).catch(() => {}))
                  .catch(() => {});
              }
            }}
            className="h-[58px] px-5 bg-app-chrome border-b border-app-border flex items-center justify-between gap-4 select-none wails-drag shrink-0"
          >
            {/* Left Breadcrumbs */}
            <div className="flex items-center gap-2 min-w-0 wails-no-drag">
              <button
                type="button"
                aria-label="Toggle sidebar"
                onClick={() => setExplorerOpen((v) => !v)}
                className="p-1.5 rounded-[7px] text-app-muted hover:text-app-text hover:bg-app-hover transition-colors"
                title="Toggle Sidebar (Ctrl+B)"
              >
                <PanelLeft className="w-4 h-4" />
              </button>
              <div className="flex items-center gap-1.5 text-xs min-w-0">
                <button
                  type="button"
                  onClick={() => setPage('overview')}
                  className="text-app-dim hover:text-app-text font-medium shrink-0"
                >
                  {page === 'workspace' ? 'Projects' : page === 'accounts' ? 'Accounts & Rules' : page === 'devices' ? 'Devices & Sync' : page === 'system' ? 'Settings & Health' : 'GitMultiverse'}
                </button>
                <ChevronRight className="w-3.5 h-3.5 text-app-dim shrink-0" />
                {page === 'workspace' ? (
                  <>
                    <button
                      type="button"
                      onClick={() => setPage('projects')}
                      className="text-app-muted hover:text-app-text font-medium truncate"
                    >
                      {repoLabel}
                    </button>
                    <ChevronRight className="w-3.5 h-3.5 text-app-dim shrink-0" />
                    <span className="font-semibold text-app-text truncate">
                      {workspaceSubLabels[workspaceSub]}
                    </span>
                  </>
                ) : (
                  <span className="font-semibold text-app-text truncate">
                    {page === 'overview'
                      ? 'Overview'
                      : page === 'projects'
                      ? 'Projects'
                      : page === 'accounts'
                      ? accountsSubLabels[accountsSub]
                      : page === 'devices'
                      ? devicesSubLabels[devicesSub]
                      : systemSubLabels[systemSub]}
                  </span>
                )}
              </div>
              {activeRepoPath && page === 'workspace' && (
                <button
                  type="button"
                  aria-label="Close active project"
                  onClick={() => {
                    inspectSeqRef.current += 1;
                    activeRepoRef.current = '';
                    setActiveRepoPath('');
                    setInspection(null);
                    setPage('projects');
                  }}
                  className="p-1 rounded hover:bg-app-hover text-app-dim hover:text-app-text"
                  title="Close repository workspace"
                >
                  <X className="w-3.5 h-3.5" />
                </button>
              )}
            </div>

            {/* Center Global Search Pill */}
            <div className="flex-1 max-w-md hidden md:block wails-no-drag">
              <button
                type="button"
                onClick={() => setPaletteOpen(true)}
                className="w-full h-9 px-3.5 rounded-[8px] bg-app-input hover:bg-app-hover border border-app-border flex items-center justify-between gap-2 text-xs text-app-muted transition-colors"
              >
                <span className="flex items-center gap-2 min-w-0 truncate">
                  <Search className="w-3.5 h-3.5 text-app-dim shrink-0" />
                  <span className="truncate">Search anything...</span>
                </span>
                <span className="kbd shrink-0">Ctrl K</span>
              </button>
            </div>

            {/* Right Controls */}
            <div className="flex items-center gap-1.5 wails-no-drag shrink-0">
              {updateState &&
                (updateState.updateAvailable ||
                  updateState.state === 'downloading' ||
                  updateState.state === 'ready' ||
                  updateState.state === 'installing') && (
                  <button
                    type="button"
                    disabled={updateState.state === 'installing'}
                    onClick={() => {
                      if (updateState.state === 'ready') {
                        void handleRestartToUpdate();
                      } else if (updateState.state === 'downloading') {
                        setPage('system');
                        setSystemSub('general');
                      } else {
                        void handleStartBackgroundUpdate();
                      }
                    }}
                    title={
                      updateState.state === 'ready'
                        ? `Restart GitMultiverse to install verified v${updateState.latestVersion}`
                        : updateState.state === 'downloading'
                          ? `Downloading v${updateState.latestVersion} in background (${updateState.percent ?? 0}%) — restarts automatically when ready`
                          : updateState.state === 'installing'
                            ? `Installing v${updateState.latestVersion} & restarting...`
                            : `Download, verify SHA-256, and automatically restart to update to v${updateState.latestVersion}`
                    }
                    className={`h-8 px-2.5 rounded-full text-[11px] font-semibold inline-flex items-center gap-1.5 transition-colors whitespace-nowrap shrink-0 border ${
                      updateState.state === 'ready' || updateState.state === 'installing'
                        ? 'bg-app-ok/15 hover:bg-app-ok/25 text-app-ok border-app-ok/35'
                        : 'bg-app-accent/15 hover:bg-app-accent/25 text-app-accent-soft border-app-accent/35'
                    }`}
                  >
                    {updateState.state === 'ready' ? (
                      <>
                        <RotateCcw className="w-3.5 h-3.5 shrink-0" />
                        <span>Restart to Update</span>
                      </>
                    ) : updateState.state === 'installing' ? (
                      <>
                        <Loader2 className="w-3.5 h-3.5 animate-spin shrink-0" />
                        <span>Restarting...</span>
                      </>
                    ) : updateState.state === 'downloading' ? (
                      <>
                        <Loader2 className="w-3.5 h-3.5 animate-spin shrink-0" />
                        <span className="tabular-nums">Updating {updateState.percent ?? 0}%</span>
                      </>
                    ) : (
                      <>
                        <DownloadCloud className="w-3.5 h-3.5 shrink-0" />
                        <span>
                          {updateState.state === 'error' ? 'Retry' : 'Update'} v{updateState.latestVersion}
                        </span>
                      </>
                    )}
                  </button>
                )}
              <button
                type="button"
                onClick={() => setCloneModalOpen(true)}
                aria-label="Clone or create project"
                title="Clone or New Project"
                className="w-8 h-8 rounded-full bg-app-hover hover:bg-app-selected text-app-muted hover:text-app-accent flex items-center justify-center transition-colors"
              >
                <Plus className="w-4 h-4" />
              </button>
              <div ref={notifRef} className="relative">
                <button
                  type="button"
                  aria-expanded={notifOpen}
                  onClick={() => setNotifOpen((v) => !v)}
                  aria-label="Notifications & Activity"
                  title="Notifications & Alerts"
                  className="relative w-8 h-8 rounded-full bg-app-hover hover:bg-app-selected text-app-muted hover:text-app-text flex items-center justify-center transition-colors"
                >
                  <Bell className="w-4 h-4" />
                  {(allWarnCount > 0 || incomingVaultCount > 0 || staleRulesCount > 0) && (
                    <span className="absolute top-1.5 right-1.5 w-2 h-2 rounded-full bg-[#E9A64F]" />
                  )}
                </button>

                {notifOpen && (
                  <div className="absolute right-0 mt-2 w-80 surface shadow-xl p-3 space-y-2.5 z-50 text-xs">
                    <div className="flex items-center justify-between border-b border-app-border pb-2">
                      <span className="font-bold text-app-text">Notifications</span>
                      <button
                        type="button"
                        onClick={() => {
                          setNotifOpen(false);
                          setDrawerOpen(true);
                        }}
                        className="text-[11px] text-app-accent-soft hover:underline"
                      >
                        Activity log ({logs.length}) →
                      </button>
                    </div>
                    {allWarnCount === 0 && incomingVaultCount === 0 && staleRulesCount === 0 ? (
                      <div className="py-4 text-center text-app-muted">
                        Everything looks healthy across your local workspace.
                      </div>
                    ) : (
                      <div className="space-y-1.5">
                        {allWarnCount > 0 && (
                          <button
                            type="button"
                            onClick={() => {
                              setNotifOpen(false);
                              setProjectsFilter('attention');
                              setPage('projects');
                            }}
                            className="w-full p-2 rounded-[7px] bg-app-warn/10 hover:bg-app-warn/20 text-left flex items-center justify-between gap-2 text-app-warn"
                          >
                            <span className="flex items-center gap-1.5 font-medium">
                              <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                              {allWarnCount} {allWarnCount === 1 ? 'project needs' : 'projects need'} attention
                            </span>
                            <ChevronRight className="w-3.5 h-3.5 shrink-0" />
                          </button>
                        )}
                        {incomingVaultCount > 0 && (
                          <button
                            type="button"
                            onClick={() => {
                              setNotifOpen(false);
                              openDevicesTab('transfers');
                            }}
                            className="w-full p-2 rounded-[7px] bg-app-accent/10 hover:bg-app-accent/20 text-left flex items-center justify-between gap-2 text-app-accent-soft"
                          >
                            <span className="font-medium">
                              {incomingVaultCount} incoming snapshot{incomingVaultCount === 1 ? '' : 's'}
                            </span>
                            <ChevronRight className="w-3.5 h-3.5 shrink-0" />
                          </button>
                        )}
                        {staleRulesCount > 0 && (
                          <button
                            type="button"
                            onClick={() => {
                              setNotifOpen(false);
                              openAccountsTab('rules');
                            }}
                            className="w-full p-2 rounded-[7px] bg-app-hover text-left flex items-center justify-between gap-2 text-app-text"
                          >
                            <span>{staleRulesCount} missing folder rule path(s)</span>
                            <ChevronRight className="w-3.5 h-3.5 shrink-0" />
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>
              <button
                type="button"
                onClick={() => setHelpOpen(true)}
                aria-label="Help Center"
                title="Help Center & Shortcuts (F1)"
                className="w-8 h-8 rounded-full hover:bg-app-hover text-app-muted hover:text-app-text flex items-center justify-center transition-colors"
              >
                <HelpCircle className="w-4 h-4" />
              </button>
              <button
                type="button"
                onClick={() => setTheme((t) => (t === 'light' ? 'dark' : 'light'))}
                aria-label="Toggle Light/Dark theme"
                title="Switch Light / Dark theme"
                className="w-8 h-8 rounded-full hover:bg-app-hover text-app-muted hover:text-app-text flex items-center justify-center transition-colors"
              >
                {theme === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
              </button>

              {/* Profile Quick Switcher Pill (Design Spec downloadll.svg) */}
              <button
                type="button"
                onClick={() => setQuickAccountOpen(true)}
                className="pl-1.5 pr-2.5 py-1 rounded-full hover:bg-app-hover border border-app-border flex items-center gap-2 transition-colors"
                title="Switch Git Profile"
              >
                <span className="w-7 h-7 rounded-full well-indigo text-[10px] font-bold flex items-center justify-center shrink-0">
                  {(activeIdentityName.slice(0, 2) || 'GM').toUpperCase()}
                </span>
                <span className="hidden sm:block text-left leading-tight">
                  <span className="block text-[11px] font-semibold text-app-text max-w-[90px] truncate">{activeIdentityName}</span>
                  <span className="block text-[9px] text-app-dim">{activeIdentityScope} profile</span>
                </span>
              </button>

              {isFramelessDesktop && !isMacDesktop && (
                <div className="flex items-center ml-1 pl-1 border-l border-app-border">
                  <button
                    type="button"
                    aria-label="Minimize window"
                    onClick={() => windowMinimize()}
                    className="w-7 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-app-hover"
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
                    className="w-7 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-app-hover"
                  >
                    {isMaximized ? <Copy className="w-3 h-3" /> : <Square className="w-3 h-3" />}
                  </button>
                  <button
                    type="button"
                    aria-label="Close window"
                    onClick={() => windowClose()}
                    className="w-7 h-7 flex items-center justify-center rounded text-app-muted hover:text-white hover:bg-[#E81123]"
                  >
                    <X className="w-3.5 h-3.5" />
                  </button>
                </div>
              )}
            </div>
          </header>

          <main ref={mainRef} className="flex-1 min-h-0 overflow-y-auto bg-app-bg">
            <ErrorBoundary resetKey={page} viewName={`${page}/${page === 'accounts' ? accountsSub : page === 'devices' ? devicesSub : page === 'system' ? systemSub : workspaceSub}`} onResetHome={() => setPage('overview')}>
              {page === 'overview' && (
                <OverviewView
                  accounts={accounts}
                  stats={stats}
                  rules={rules}
                  repos={repos}
                  vaultSnapshots={vaultSnapshots}
                  audits={audits}
                  pinnedRepos={pinnedRepos}
                  onTogglePin={togglePinRepo}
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
                  onOpenDeviceShelf={() => openDevicesTab('shelf')}
                  onOpenProjects={() => setPage('projects')}
                  onRefreshAll={async () => {
                    await refreshAll();
                    if (activeRepoPath) await inspectRepo(activeRepoPath);
                  }}
                />
              )}

              {page === 'projects' && (
                <ProjectsView
                  repos={repos}
                  accounts={accounts}
                  pinnedRepos={pinnedRepos}
                  projectGroups={projectGroups}
                  activeRepoPath={activeRepoPath}
                  scanning={scanning}
                  filterMode={projectsFilter}
                  onFilterModeChange={setProjectsFilter}
                  onTogglePin={togglePinRepo}
                  onUpdateProjectGroups={setProjectGroups}
                  onRelinkRepoPath={relinkRepoPath}
                  onInspectRepo={async (p) => {
                    setWorkspaceSub('changes');
                    await inspectRepo(p, true);
                  }}
                  onScanRepos={scanRepos}
                  onOpenCloneModal={() => setCloneModalOpen(true)}
                />
              )}

              {page === 'workspace' && (
                <WorkspaceView
                  repoPath={activeRepoPath}
                  subTab={workspaceSub}
                  onSubTabChange={setWorkspaceSub}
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
                  repos={repos}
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
                  subTab={devicesSub}
                  onSubTabChange={setDevicesSub}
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
                  density={density}
                  onDensityChange={setDensity}
                  codeFontSize={codeFontSize}
                  onCodeFontSizeChange={setCodeFontSize}
                  onLockNow={() => setSessionLocked(true)}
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
                  updateState={updateState}
                  onCheckUpdates={handleCheckForUpdates}
                  onStartBackgroundUpdate={handleStartBackgroundUpdate}
                  onRestartToUpdate={handleRestartToUpdate}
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

          {/* Bottom Status Strip (Design Spec downloadll & download (17)) */}
          <footer className="h-7 px-4 bg-app-chrome border-t border-app-border flex items-center justify-between gap-2 text-[11px] text-app-dim select-none shrink-0">
            <div className="flex items-center gap-3 min-w-0 truncate">
              <span className="inline-flex items-center gap-1.5 text-app-muted shrink-0">
                <span className="w-1.5 h-1.5 rounded-full bg-[#39A77E]" />
                Local-first mode
              </span>
              <span className="hidden sm:inline">· This device</span>
              {allWarnCount > 0 && (
                <button
                  type="button"
                  onClick={() => {
                    setProjectsFilter('attention');
                    setPage('projects');
                  }}
                  className="text-app-warn font-medium hover:underline"
                >
                  · {allWarnCount} pending check{allWarnCount > 1 ? 's' : ''}
                </button>
              )}
            </div>
            <div className="flex items-center gap-3 shrink-0">
              {zoomPercent !== 100 && (
                <button
                  type="button"
                  onClick={zoomReset}
                  className="font-mono hover:text-app-text"
                  title="Reset zoom to 100%"
                >
                  {zoomPercent}%
                </button>
              )}
              <button
                type="button"
                onClick={() => setDrawerOpen((v) => !v)}
                className="hover:text-app-text inline-flex items-center gap-1"
              >
                <Terminal className="w-3 h-3" />
                Activity ({logs.length})
              </button>
              <span className="hidden sm:inline text-app-muted">
                · GitMultiverse ·{' '}
                {page === 'overview'
                  ? 'Overview'
                  : page === 'projects'
                  ? 'Projects'
                  : page === 'workspace'
                  ? workspaceSubLabels[workspaceSub]
                  : page === 'accounts'
                  ? accountsSubLabels[accountsSub]
                  : page === 'devices'
                  ? devicesSubLabels[devicesSub]
                  : systemSubLabels[systemSub]}
              </span>
            </div>
          </footer>
        </div>
      </div>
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

      <HelpCenterModal
        open={helpOpen}
        onClose={() => setHelpOpen(false)}
        onOpenDiagnostics={() => openDiagnoseModal(activeRepoPath)}
        onOpenAccounts={() => openAccountsTab('profiles')}
        onOpenDevices={() => setPage('devices')}
      />

      <AppLockOverlay
        locked={sessionLocked}
        onUnlock={async (passcode) => {
          const ok = await verifySessionLockPasscode(passcode);
          if (ok) setSessionLocked(false);
          return ok;
        }}
      />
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
