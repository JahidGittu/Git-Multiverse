import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  FolderOpen,
  FolderPlus,
  GitBranch,
  GitFork,
  KeyRound,
  LayoutDashboard,
  Minus,
  Moon,
  PanelBottom,
  PanelLeft,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  Square,
  Sun,
  Terminal,
  X,
} from 'lucide-react';
import { ToastProvider, useToast } from './components/Toast';
import CommandPalette, { type CommandItem } from './components/CommandPalette';
import ActivityDrawer from './components/ActivityDrawer';
import ErrorBoundary from './components/ErrorBoundary';
import OverviewView from './views/OverviewView';
import WorkspaceView, { type NavPage } from './views/WorkspaceView';
import AccountsView from './views/AccountsView';
import RepositoriesView from './views/RepositoriesView';
import AutoRulesView from './views/AutoRulesView';
import GuardHealthView from './views/GuardHealthView';
import SystemView from './views/SystemView';
import SetupWizardView from './views/SetupWizardView';
import UninstallWizardView from './views/UninstallWizardView';

import {
  analyzeError,
  applyRescueFix,
  getAccounts,
  getAuditLogs,
  getBootMode,
  getCloneHistory,
  getDashboardStats,
  getDirectoryRules,
  getPatterns,
  getSSHKeys,
  getWorkbenchState,
  importGitAccounts,
  inspectRepoConfig,
  isWailsRuntime,
  launchUninstallerAndQuit,
  runInstallation,
  saveWorkbenchState,
  scanRepositories,
  selectDirectory,
  shouldShowInstaller,
  switchProfile,
  unsetRepoConfig,
  windowClose,
  windowMinimize,
  windowToggleMaximize,
} from './api';
import type {
  Account,
  AuditLog,
  CloneEntry,
  DashboardStats,
  DirectoryRule,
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

function repoMatchesAccount(repo: RepoScanResult, accountName: string): boolean {
  if (!accountName || accountName === 'all') return true;
  const owner = (repo.ownerAccount || repo.expectedAccount || repo.accountName || '').trim().toLowerCase();
  return owner === accountName.trim().toLowerCase();
}

function clampZoom(z: number): number {
  const rounded = Math.round(z * 10) / 10;
  return Math.min(1.5, Math.max(0.7, rounded));
}

function normalizePage(tab?: string): NavPage {
  if (
    tab === 'workspace' ||
    tab === 'accounts' ||
    tab === 'repos' ||
    tab === 'rules' ||
    tab === 'guard' ||
    tab === 'system'
  ) {
    return tab;
  }
  return 'overview';
}

function normalizeTheme(t?: string): 'dark' | 'light' {
  return t === 'light' ? 'light' : 'dark';
}

function normalizeReposSub(sub?: string): 'clone' | 'rules' {
  return sub === 'rules' ? 'rules' : 'clone';
}

function normalizeSystemSub(sub?: string): 'general' | 'backup' {
  return sub === 'backup' ? 'backup' : 'general';
}

function BootShell() {
  const [bootMode, setBootMode] = useState<'installer' | 'uninstaller' | 'workbench' | null>(null);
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
      const saved = await getWorkbenchState().catch(() => DEFAULT_UI_STATE);
      if (!alive) return;
      setInitialState({
        ...DEFAULT_UI_STATE,
        ...saved,
        theme: normalizeTheme(saved?.theme),
        activeTab: normalizePage(saved?.activeTab),
        reposSub: normalizeReposSub(saved?.reposSub),
        systemSub: normalizeSystemSub(saved?.systemSub),
      });
      setBootMode('workbench');
    })();
    return () => {
      alive = false;
    };
  }, []);

  if (bootMode === null || (bootMode === 'workbench' && initialState === null)) {
    return <div className="h-screen w-screen bg-app-chrome" />;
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
            reposSub: normalizeReposSub(saved?.reposSub),
            systemSub: normalizeSystemSub(saved?.systemSub),
          });
          setBootMode('workbench');
        }}
      />
    );
  }
  if (bootMode === 'uninstaller') {
    return <UninstallWizardView />;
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

const NAV_ITEMS: { id: NavPage; label: string; icon: typeof LayoutDashboard }[] = [
  { id: 'overview', label: 'Control Center', icon: LayoutDashboard },
  { id: 'workspace', label: 'Project Inspector', icon: GitBranch },
  { id: 'accounts', label: 'Accounts & SSH', icon: KeyRound },
  { id: 'repos', label: 'Clone & Safe Init', icon: FolderPlus },
  { id: 'rules', label: 'Auto-Rules', icon: GitFork },
  { id: 'guard', label: 'Guard & Backup', icon: ShieldCheck },
  { id: 'system', label: 'CLI & Settings', icon: Terminal },
];

function DesktopApp({ initialState }: { initialState: WorkbenchUIState }) {
  const { toast } = useToast();

  const [page, setPage] = useState<NavPage>(() => normalizePage(initialState.activeTab));
  const [accountsSub, setAccountsSub] = useState<'profiles' | 'ssh' | 'oauth'>(
    initialState.accountsSub || 'profiles'
  );
  const [reposSub, setReposSub] = useState<'clone' | 'rules'>(() =>
    normalizeReposSub(initialState.reposSub)
  );
  const [systemSub, setSystemSub] = useState<'general' | 'backup'>(() =>
    normalizeSystemSub(initialState.systemSub)
  );
  const [theme, setTheme] = useState<'dark' | 'light'>(() => normalizeTheme(initialState.theme));
  const [zoomLevel, setZoomLevel] = useState<number>(clampZoom(initialState.zoomLevel || 1.0));
  const [paletteOpen, setPaletteOpen] = useState(false);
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
  const [audits, setAudits] = useState<AuditLog[]>([]);
  const [showInstaller, setShowInstaller] = useState(false);
  const [importingFromPC, setImportingFromPC] = useState(false);
  const [repoFilter, setRepoFilter] = useState<'all' | 'warn'>('all');
  const [accountFilter, setAccountFilter] = useState<string>('all');

  const [activeRepoPath, setActiveRepoPath] = useState(initialState.activeRepo || '');
  const activeRepoRef = useRef(initialState.activeRepo || '');
  activeRepoRef.current = activeRepoPath;
  const didInitRef = useRef(false);
  const saveTimerRef = useRef<number | null>(null);
  const [inspection, setInspection] = useState<RepoConfigInspection | null>(null);
  const [scanning, setScanning] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [logs, setLogs] = useState<OutputLogEntry[]>([]);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
  }, [theme]);

  const addLog = useCallback((source: string, message: string, level: OutputLogEntry['level'] = 'info') => {
    setLogs((prev) =>
      [
        {
          id: `${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
          ts: new Date().toLocaleTimeString([], { hour12: false }),
          source,
          message,
          level,
        },
        ...prev,
      ].slice(0, 60)
    );
  }, []);

  // Persist workspace settings cleanly (theme, zoom, active tab, active repo, sidebar/output state, subtabs)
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
        reposSub,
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
    reposSub,
    systemSub,
    initialState.windowWidth,
    initialState.windowHeight,
    initialState.maximized,
  ]);

  const refreshAll = useCallback(async () => {
    try {
      const [st, accs, keys, pats, rls, hist, auds, needInstall] = await Promise.all([
        getDashboardStats().catch(() => null),
        getAccounts().catch(() => []),
        getSSHKeys().catch(() => []),
        getPatterns().catch(() => []),
        getDirectoryRules().catch(() => []),
        getCloneHistory().catch(() => []),
        getAuditLogs().catch(() => []),
        shouldShowInstaller().catch(() => false),
      ]);
      if (st) setStats(st);
      setAccounts(Array.isArray(accs) ? accs : []);
      setSshKeys(Array.isArray(keys) ? keys : []);
      setPatterns(Array.isArray(pats) ? pats : []);
      setRules(Array.isArray(rls) ? rls : []);
      setHistory(Array.isArray(hist) ? hist : []);
      setAudits(Array.isArray(auds) ? auds : []);
      setShowInstaller(Boolean(needInstall));
    } catch {
      // handled individually
    }
  }, []);

  const inspectRepo = useCallback(
    async (targetPath: string) => {
      if (!targetPath) return;
      setInspecting(true);
      try {
        const res = await inspectRepoConfig(targetPath);
        setInspection(res);
        setActiveRepoPath(res.repoPath || targetPath);
        addLog('inspect', `Inspected ${res.repoPath} (${(res.issues || []).length} issue(s))`);
      } catch (err) {
        toast(String(err), 'error');
      } finally {
        setInspecting(false);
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
      if (list.length > 0 && !activeRepoRef.current) {
        const pick = list.find((r) => r.hasIssue) || list[0];
        activeRepoRef.current = pick.path;
        setActiveRepoPath(pick.path);
        const insp = await inspectRepoConfig(pick.path).catch(() => null);
        if (insp) setInspection(insp);
      }
    } finally {
      setScanning(false);
    }
  }, []);

  useEffect(() => {
    if (didInitRef.current) return;
    didInitRef.current = true;
    refreshAll();
    inspectRepoConfig(initialState.activeRepo || '')
      .then((res) => {
        if (res && res.repoPath) {
          activeRepoRef.current = res.repoPath;
          setInspection((p) => p || res);
          setActiveRepoPath((p) => p || res.repoPath);
        }
      })
      .catch(() => {})
      .finally(() => {
        scanRepos();
      });
  }, [initialState.activeRepo, refreshAll, scanRepos]);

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
  }, [zoomIn, zoomOut, zoomReset]);

  const handleBrowseRepo = async () => {
    const dir = await selectDirectory('Select Repository Folder');
    if (dir) {
      await inspectRepo(dir);
      setPage('workspace');
    }
  };

  const handleImportFromPC = async () => {
    setImportingFromPC(true);
    try {
      const n = await importGitAccounts();
      toast(
        n > 0
          ? `Imported ${n} Git identity(s) from your PC.`
          : 'All discovered Git identities are already in your vault.',
        n > 0 ? 'success' : 'info'
      );
      addLog('import', `Auto-import scanned PC: ${n} new profile(s)`, n > 0 ? 'ok' : 'info');
      await refreshAll();
      if (activeRepoPath) await inspectRepo(activeRepoPath);
      await scanRepos();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setImportingFromPC(false);
    }
  };

  const handleSwitchProfile = async (accountName: string, scope: 'local' | 'global' | 'dir') => {
    const resolvedScope = scope === 'local' && !activeRepoPath ? 'global' : scope;
    try {
      const res = await switchProfile(accountName, resolvedScope, activeRepoPath);
      toast(`Switched (${res.scope}) to ${res.account} <${res.email}>`, 'success');
      addLog('switch', `Switched ${res.scope} -> ${res.account} <${res.email}>`, 'ok');
      await refreshAll();
      if (activeRepoPath) await inspectRepo(activeRepoPath);
      await scanRepos();
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const handleAnalyzeError = async (errText: string) => {
    try {
      const insp = await analyzeError(activeRepoPath, errText);
      setInspection(insp);
      addLog('rescue', `Diagnosed ${(insp.issues || []).length} issue(s)`, insp.issues.length ? 'warn' : 'ok');
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const handleApplyFix = async (fixID: string, params: Record<string, string> = {}) => {
    try {
      const res = await applyRescueFix(activeRepoPath, fixID, params);
      toast(res.summary || `Applied ${fixID}`, 'success');
      (res.actionsTaken || []).forEach((a) => addLog('rescue', a, 'ok'));
      if (res.updatedInspection) {
        setInspection(res.updatedInspection);
        if (res.updatedInspection.repoPath) setActiveRepoPath(res.updatedInspection.repoPath);
      }
      await refreshAll();
      await scanRepos();
    } catch (err) {
      toast(String(err), 'error');
      addLog('rescue', String(err), 'err');
    }
  };

  const handleUnsetKey = async (scope: string, key: string) => {
    try {
      const updated = await unsetRepoConfig(activeRepoPath, scope, key);
      setInspection(updated);
      toast(`Unset ${scope} ${key}`, 'success');
      await refreshAll();
      await scanRepos();
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const commandItems = useMemo<CommandItem[]>(() => {
    const base: CommandItem[] = [
      { id: 'nav-overview', group: 'Navigate', label: 'Control Center (PC Health, Warnings & Tools)', kind: 'view', run: () => setPage('overview') },
      { id: 'nav-workspace', group: 'Navigate', label: 'Project Inspector (Identity, 403 & Commits)', kind: 'view', run: () => setPage('workspace') },
      { id: 'nav-accounts', group: 'Navigate', label: 'Accounts, SSH Keys & OAuth', kind: 'view', run: () => setPage('accounts') },
      { id: 'nav-repos', group: 'Navigate', label: 'Smart Clone & Safe Git Init', kind: 'repo', run: () => setPage('repos') },
      { id: 'nav-rules', group: 'Navigate', label: 'Auto-Rules (Folder includeIf & URL Matching)', kind: 'repo', run: () => setPage('rules') },
      { id: 'nav-guard', group: 'Navigate', label: 'Guard, System Doctor & Vault Backup', kind: 'rescue', run: () => setPage('guard') },
      { id: 'nav-system', group: 'Navigate', label: 'Settings, Theme & gitm CLI Reference', kind: 'view', run: () => setPage('system') },
      { id: 'act-open', group: 'Action', label: 'Open Local Repository Folder...', kind: 'repo', run: handleBrowseRepo },
      { id: 'act-import', group: 'Action', label: 'Auto-Import Git Accounts from PC', kind: 'switch', run: handleImportFromPC },
      {
        id: 'view-theme',
        group: 'Appearance',
        label: theme === 'dark' ? 'Switch to Clean Daylight (Light Theme)' : 'Switch to Midnight Slate (Dark Theme)',
        kind: 'view',
        run: () => setTheme((t) => (t === 'dark' ? 'light' : 'dark')),
      },
      { id: 'view-zoom-in', group: 'View', label: 'Zoom In (Ctrl + =)', kind: 'view', run: zoomIn },
      { id: 'view-zoom-out', group: 'View', label: 'Zoom Out (Ctrl + -)', kind: 'view', run: zoomOut },
      { id: 'view-zoom-reset', group: 'View', label: 'Reset Zoom to 100% (Ctrl + 0)', kind: 'view', run: zoomReset },
      { id: 'view-sidebar', group: 'View', label: 'Toggle Explorer Sidebar (Ctrl + B)', kind: 'view', run: () => setExplorerOpen((v) => !v) },
      { id: 'view-output', group: 'View', label: 'Toggle Output Panel (Ctrl + J)', kind: 'view', run: () => setDrawerOpen((v) => !v) },
      {
        id: 'act-uninstall',
        group: 'Maintenance',
        label: 'Launch Uninstaller...',
        kind: 'rescue',
        run: () => launchUninstallerAndQuit().catch((err) => toast(String(err), 'error')),
      },
    ];
    const switches: CommandItem[] = accounts.map((a) => ({
      id: `sw-${a.id}`,
      group: 'Switch Profile',
      label: `Switch active repo to ${a.name}`,
      detail: `${a.display_name || a.username} <${a.email}>`,
      kind: 'switch',
      run: () => handleSwitchProfile(a.name, activeRepoPath ? 'local' : 'global'),
    }));
    return [...base, ...switches];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accounts, activeRepoPath, theme, zoomIn, zoomOut, zoomReset]);

  useEffect(() => {
    if (
      accountFilter !== 'all' &&
      accounts.length > 0 &&
      !accounts.some((a) => a.name.toLowerCase() === accountFilter.toLowerCase())
    ) {
      setAccountFilter('all');
    }
  }, [accounts, accountFilter]);

  const issueCount = inspection?.issues?.length || 0;
  const allWarnCount = repos.filter((r) => r.hasIssue).length;
  const scopedRepos = useMemo(
    () => (accountFilter === 'all' ? repos : repos.filter((r) => repoMatchesAccount(r, accountFilter))),
    [repos, accountFilter]
  );
  const warnRepoCount = scopedRepos.filter((r) => r.hasIssue).length;
  const visibleRepos = repoFilter === 'warn' && warnRepoCount > 0 ? scopedRepos.filter((r) => r.hasIssue) : scopedRepos;
  const repoLabel = activeRepoPath ? activeRepoPath.split(/[\\/]/).filter(Boolean).pop() : 'Open Project';
  const credActive = Boolean(
    inspection?.credentialHelpers?.some((h) => h.includes('gitm credential')) ||
      stats?.credentialHelperActive
  );
  const activeIdentityName =
    inspection?.activeAccount || stats?.activeAccount || 'No Active Profile';
  const isFramelessDesktop = isWailsRuntime();
  const zoomPercent = Math.round(zoomLevel * 100);

  return (
    <div
      className="flex flex-col bg-app-chrome text-app-text overflow-hidden"
      style={
        {
          zoom: zoomLevel,
          width: `${100 / zoomLevel}vw`,
          height: `${100 / zoomLevel}vh`,
        } as React.CSSProperties
      }
    >
      {/* 1. Clean 40px Workbench Header + Quick Command Search */}
      <header className="h-10 px-3 bg-app-chrome border-b border-app-border flex items-center justify-between select-none wails-drag shrink-0">
        <div className="flex items-center gap-2 wails-no-drag min-w-0">
          <button
            onClick={() => setPage('overview')}
            className="flex items-center gap-2 px-1.5 py-1 rounded hover:bg-app-hover transition-colors"
            title="Go to Control Center"
          >
            <div className="w-5 h-5 rounded bg-app-accent/15 border border-app-accent/40 flex items-center justify-center shrink-0">
              <GitBranch className="w-3 h-3 text-app-accent-soft" />
            </div>
            <span className="text-xs font-semibold tracking-tight text-app-text">GitMultiverse</span>
          </button>

          <button
            onClick={handleBrowseRepo}
            className="flex items-center gap-1.5 px-2.5 py-1 rounded bg-app-surface hover:bg-app-hover border border-app-border-strong text-[11px] text-app-muted hover:text-app-text transition-colors"
            title="Open Repository Folder"
          >
            <FolderOpen className="w-3 h-3 text-app-accent-soft" />
            <span className="truncate max-w-[160px] font-mono">{repoLabel}</span>
          </button>
        </div>

        {/* Unified Command Center Bar */}
        <div className="flex-1 max-w-md mx-4 wails-no-drag">
          <button
            onClick={() => setPaletteOpen(true)}
            className="w-full h-7 px-3 rounded-md bg-app-input hover:bg-app-hover border border-app-border-strong flex items-center justify-between text-[11px] text-app-muted hover:text-app-text transition-colors"
          >
            <span className="flex items-center gap-2 truncate">
              <Search className="w-3 h-3 text-app-accent-soft shrink-0" />
              <span className="truncate">Search repos, switch account, jump to fixes...</span>
            </span>
            <span className="kbd ml-2 shrink-0">Ctrl+K</span>
          </button>
        </div>

        {/* Theme Toggle + Layout Toggles + Native Window Controls */}
        <div className="flex items-center gap-1 wails-no-drag shrink-0">
          <button
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
            className="h-7 px-2 flex items-center gap-1.5 rounded text-[11px] text-app-muted hover:text-app-text hover:bg-app-hover transition-colors"
            title={theme === 'dark' ? 'Switch to Clean Light Theme' : 'Switch to Antigravity Dark Theme'}
          >
            {theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
            <span className="hidden sm:inline">{theme === 'dark' ? 'Light' : 'Dark'}</span>
          </button>
          <button
            onClick={() => setExplorerOpen((v) => !v)}
            className={`w-7 h-7 flex items-center justify-center rounded transition-colors ${
              explorerOpen ? 'text-app-text bg-app-hover' : 'text-app-muted hover:text-app-text hover:bg-app-hover'
            }`}
            title="Toggle Navigation Sidebar (Ctrl+B)"
          >
            <PanelLeft className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={() => setDrawerOpen((v) => !v)}
            className={`w-7 h-7 flex items-center justify-center rounded transition-colors mr-1 ${
              drawerOpen ? 'text-app-accent-soft bg-app-hover' : 'text-app-muted hover:text-app-text hover:bg-app-hover'
            }`}
            title="Toggle Activity Log (Ctrl+J)"
          >
            <PanelBottom className="w-3.5 h-3.5" />
          </button>

          {isFramelessDesktop && (
            <>
              <button
                onClick={() => windowMinimize()}
                className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-app-hover"
                title="Minimize"
              >
                <Minus className="w-3.5 h-3.5" />
              </button>
              <button
                onClick={() => windowToggleMaximize()}
                className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-app-hover"
                title="Maximize"
              >
                <Square className="w-3 h-3" />
              </button>
              <button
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

      {/* Main Two-Pane Antigravity Shell (NO duplicate icon bar + tab bar + breadcrumb!) */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {explorerOpen ? (
          <aside className="w-64 bg-app-chrome border-r border-app-border flex flex-col min-h-0 overflow-hidden select-none shrink-0">
            {/* Primary Clear Labeled Navigation */}
            <nav className="p-2 space-y-0.5 border-b border-app-border shrink-0">
              <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-app-dim">
                Navigation
              </div>
              {NAV_ITEMS.map((item) => {
                const Icon = item.icon;
                const active = page === item.id;
                let badgeText = '';
                let badgeWarn = false;
                if (item.id === 'overview' && allWarnCount > 0) {
                  badgeText = String(allWarnCount);
                  badgeWarn = true;
                } else if (item.id === 'workspace' && issueCount > 0) {
                  badgeText = String(issueCount);
                  badgeWarn = true;
                } else if (item.id === 'accounts' && accounts.length > 0) {
                  badgeText = String(accounts.length);
                } else if (item.id === 'rules' && rules.length > 0) {
                  badgeText = String(rules.length);
                }
                return (
                  <button
                    key={item.id}
                    onClick={() => setPage(item.id)}
                    className={`w-full px-2.5 py-1.5 rounded-md flex items-center justify-between gap-2 text-xs transition-colors ${
                      active
                        ? 'bg-app-selected text-app-selected-text font-medium shadow-sm'
                        : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                    }`}
                  >
                    <span className="flex items-center gap-2.5 min-w-0">
                      <Icon
                        className={`w-4 h-4 shrink-0 ${
                          active ? 'text-app-accent-soft' : 'text-app-dim'
                        }`}
                      />
                      <span className="truncate">{item.label}</span>
                    </span>
                    {badgeText && (
                      <span
                        className={
                          badgeWarn
                            ? 'pill-warn !text-[10px] !font-semibold !py-0.5 !px-1.5'
                            : 'pill-muted !text-[10px] !font-semibold !py-0.5 !px-1.5'
                        }
                      >
                        {badgeText}
                      </span>
                    )}
                  </button>
                );
              })}
            </nav>

            {/* Compact Current Identity Strip */}
            <div className="px-3 py-2 border-b border-app-border shrink-0">
              <div className="flex items-center justify-between text-[10px] uppercase tracking-wider font-semibold text-app-dim mb-1">
                <span>Active Identity</span>
                <button
                  onClick={() => setPaletteOpen(true)}
                  className="text-app-accent-soft hover:underline normal-case font-medium"
                >
                  Switch
                </button>
              </div>
              {accounts.length === 0 ? (
                <button
                  onClick={handleImportFromPC}
                  disabled={importingFromPC}
                  className="w-full px-2.5 py-1.5 rounded-md border border-dashed border-app-border-strong text-left text-[11px] text-app-accent-soft hover:bg-app-hover flex items-center gap-1.5 transition-colors disabled:opacity-50"
                >
                  <Sparkles className="w-3.5 h-3.5 shrink-0" />
                  <span>{importingFromPC ? 'Scanning PC...' : 'Import Accounts from PC'}</span>
                </button>
              ) : (
                <button
                  onClick={() => setPaletteOpen(true)}
                  className="w-full px-2.5 py-1.5 rounded-md bg-app-surface hover:bg-app-hover border border-app-border text-left transition-colors"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-medium text-app-text truncate">{activeIdentityName}</span>
                    <span
                      className={`w-2 h-2 rounded-full shrink-0 ${
                        credActive ? 'bg-emerald-500' : 'bg-amber-500'
                      }`}
                      title={credActive ? 'Push auth isolated' : 'Push auth using shared OS login'}
                    />
                  </div>
                  <div className="text-[11px] font-mono text-app-muted truncate">
                    {inspection?.effectiveEmail || stats?.activeEmail || 'Not configured'}
                  </div>
                </button>
              )}
            </div>

            {/* Scoped Projects List (Strictly ONLY this list scrolls) */}
            <div className="flex-1 min-h-0 flex flex-col py-2">
              <div className="px-3 py-1 flex items-center justify-between gap-1 shrink-0">
                <span className="text-[10px] font-semibold uppercase tracking-wider text-app-dim truncate">
                  {accountFilter === 'all' ? `Projects (${scopedRepos.length})` : `${accountFilter} (${scopedRepos.length})`}
                </span>
                <div className="flex items-center gap-1.5 shrink-0">
                  {accountFilter !== 'all' && (
                    <button
                      onClick={() => setAccountFilter('all')}
                      className="text-[10px] text-app-accent-soft hover:underline"
                      title="Show all accounts' projects"
                    >
                      All
                    </button>
                  )}
                  {warnRepoCount > 0 && (
                    <button
                      onClick={() => setRepoFilter((f) => (f === 'warn' ? 'all' : 'warn'))}
                      className={`px-1.5 py-0.5 rounded text-[10px] font-medium transition-colors ${
                        repoFilter === 'warn'
                          ? 'bg-amber-500 text-white'
                          : 'text-amber-500 hover:bg-app-hover'
                      }`}
                      title="Show only projects with warnings"
                    >
                      {warnRepoCount} Warn
                    </button>
                  )}
                  <button
                    onClick={() => scanRepos()}
                    className="text-app-muted hover:text-app-text p-0.5 rounded hover:bg-app-hover"
                    title="Rescan local projects"
                  >
                    <RefreshCw className={`w-3 h-3 ${scanning ? 'animate-spin' : ''}`} />
                  </button>
                </div>
              </div>

              {accounts.length > 0 && (
                <div className="px-2 pt-1 pb-0.5 shrink-0">
                  <select
                    value={accountFilter}
                    onChange={(e) => setAccountFilter(e.target.value)}
                    className="w-full px-2 py-1 rounded bg-app-input border border-app-border text-[11px] text-app-text focus:outline-none focus:border-app-accent cursor-pointer"
                    title="Filter projects by Git account"
                  >
                    <option value="all">All Accounts ({repos.length})</option>
                    {accounts.map((acc) => {
                      const count = repos.filter((r) => repoMatchesAccount(r, acc.name)).length;
                      return (
                        <option key={acc.id} value={acc.name}>
                          {acc.name} ({count})
                        </option>
                      );
                    })}
                  </select>
                </div>
              )}

              <div className="flex-1 min-h-0 overflow-y-auto mt-1 space-y-0.5 px-2">
                {visibleRepos.length === 0 ? (
                  <div className="px-2 py-2 text-[11px] text-app-dim">
                    {repoFilter === 'warn' ? 'No warnings found' : 'No project repos found'}
                  </div>
                ) : (
                  visibleRepos.map((repo) => {
                    const base = repo.path.split(/[\\/]/).filter(Boolean).pop() || repo.path;
                    const selected =
                      activeRepoPath &&
                      activeRepoPath.toLowerCase() === repo.path.toLowerCase();
                    return (
                      <button
                        key={repo.path}
                        onClick={() => {
                          inspectRepo(repo.path);
                          setPage('workspace');
                        }}
                        title={`${repo.path}${repo.hasIssue ? ` — ${repo.issueReason || 'Needs attention'}` : ''}`}
                        className={`w-full px-2 py-1.5 rounded-md flex items-center justify-between gap-2 text-left text-xs transition-colors ${
                          selected && page === 'workspace'
                            ? 'bg-app-selected text-app-selected-text font-medium'
                            : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                        }`}
                      >
                        <span className="flex items-center gap-2 min-w-0">
                          <span
                            className={`w-2 h-2 rounded-full shrink-0 ${
                              repo.hasIssue ? 'bg-amber-500' : 'bg-emerald-500'
                            }`}
                          />
                          <span className="truncate font-mono text-[11px]">{base}</span>
                        </span>
                        {repo.hasIssue && repo.issueTag && (
                          <span className="pill-warn !text-[9px] !py-0.5 !px-1.5 !rounded shrink-0">
                            {repo.issueTag}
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
          <aside className="w-12 bg-app-chrome border-r border-app-border flex flex-col items-center justify-between py-1.5 select-none shrink-0">
            <div className="w-full flex flex-col items-center gap-0.5">
              {NAV_ITEMS.map((item) => {
                const Icon = item.icon;
                const active = page === item.id;
                return (
                  <button
                    key={item.id}
                    onClick={() => setPage(item.id)}
                    title={item.label}
                    className={`w-9 h-9 rounded-md flex items-center justify-center transition-colors ${
                      active
                        ? 'bg-app-selected text-app-accent-soft'
                        : 'text-app-dim hover:text-app-text hover:bg-app-hover'
                    }`}
                  >
                    <Icon className="w-4 h-4" />
                  </button>
                );
              })}
            </div>
            <button
              onClick={() => setExplorerOpen(true)}
              title="Expand Sidebar (Ctrl+B)"
              className="w-9 h-9 rounded-md flex items-center justify-center text-app-dim hover:text-app-text hover:bg-app-hover"
            >
              <PanelLeft className="w-4 h-4" />
            </button>
          </aside>
        )}

        {/* Primary Content Canvas + Docked Output */}
        <div className="flex-1 flex flex-col min-w-0 bg-app-bg overflow-hidden">
          <main className="flex-1 overflow-y-auto bg-app-bg">
            <ErrorBoundary resetKey={page} onResetHome={() => setPage('overview')}>
              {page === 'overview' && (
                <OverviewView
                  accounts={accounts}
                  stats={stats}
                  rules={rules}
                  repos={repos}
                  accountFilter={accountFilter}
                  onAccountFilterChange={setAccountFilter}
                  activeRepoPath={activeRepoPath}
                  scanning={scanning}
                  importingFromPC={importingFromPC}
                  showInstaller={showInstaller}
                  onNavigate={setPage}
                  onInspectRepo={async (p) => {
                    await inspectRepo(p);
                    setPage('workspace');
                  }}
                  onScanRepos={scanRepos}
                  onImportAccounts={handleImportFromPC}
                  onSwitchGlobal={(acctName) => handleSwitchProfile(acctName, 'global')}
                  onRunQuickSetup={async () => {
                    try {
                      await runInstallation('');
                      setPage('system');
                    } catch (err) {
                      toast(String(err), 'error');
                    }
                  }}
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
                  onBrowseRepo={handleBrowseRepo}
                  onRefresh={() => inspectRepo(activeRepoPath)}
                  onSwitchProfile={handleSwitchProfile}
                  onAnalyzeError={handleAnalyzeError}
                  onApplyFix={handleApplyFix}
                  onUnsetKey={handleUnsetKey}
                  onRunQuickSetup={async () => {
                    try {
                      await runInstallation('');
                      setPage('system');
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
                  hasActiveRepo={Boolean(activeRepoPath)}
                  subTab={accountsSub}
                  onSubTabChange={setAccountsSub}
                  onRefresh={refreshAll}
                  onSwitchAccount={handleSwitchProfile}
                />
              )}

              {page === 'repos' && (
                <RepositoriesView
                  accounts={accounts}
                  history={history}
                  onSelectRepo={(p) => {
                    inspectRepo(p);
                    setPage('workspace');
                  }}
                  onRefresh={refreshAll}
                  onScan={scanRepos}
                  onOpenRules={() => setPage('rules')}
                />
              )}

              {page === 'rules' && (
                <AutoRulesView
                  accounts={accounts}
                  rules={rules}
                  patterns={patterns}
                  onRefresh={refreshAll}
                  onNavigateAccounts={() => setPage('accounts')}
                />
              )}

              {page === 'guard' && (
                <GuardHealthView
                  activeRepoPath={activeRepoPath}
                  onRefresh={refreshAll}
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
                  onRefresh={refreshAll}
                />
              )}
            </ErrorBoundary>
          </main>

          {/* Docked Output / Audit Panel */}
          <ActivityDrawer
            open={drawerOpen}
            onClose={() => setDrawerOpen(false)}
            logs={logs}
            audits={audits}
          />
        </div>
      </div>

      {/* 5. Calm 24px Status Bar + Theme & Zoom Controls */}
      <footer className="h-6 bg-app-chrome border-t border-app-border flex items-center justify-between text-[11px] select-none shrink-0">
        <div className="flex items-center h-full min-w-0">
          <button
            onClick={() => setPaletteOpen(true)}
            className="h-full px-2.5 bg-app-accent hover:bg-app-accent-hover text-white flex items-center gap-1.5 font-medium transition-colors shrink-0"
            title="Switch Active Profile (Ctrl+K)"
          >
            <GitBranch className="w-3 h-3" />
            <span className="truncate max-w-[160px]">{activeIdentityName}</span>
          </button>

          <button
            onClick={() => setPage(allWarnCount > 0 ? 'overview' : 'workspace')}
            className="h-full px-2.5 hover:bg-app-hover flex items-center gap-1.5 text-app-muted hover:text-app-text transition-colors shrink-0"
            title="View Project Health Across All Repositories"
          >
            {allWarnCount > 0 ? (
              <span className="flex items-center gap-1 font-medium" style={{ color: 'var(--pill-warn-text)' }}>
                <AlertTriangle className="w-3 h-3" /> {allWarnCount} Project Warning{allWarnCount > 1 ? 's' : ''}
              </span>
            ) : (
              <span className="text-app-muted flex items-center gap-1">
                <CheckCircle2 className="w-3 h-3 text-emerald-500" /> All Clean
              </span>
            )}
          </button>

          <button
            onClick={() => setPage('overview')}
            className="h-full px-2.5 hover:bg-app-hover flex items-center gap-1 transition-colors shrink-0"
            title="HTTPS Push Authentication Protection"
          >
            {credActive ? (
              <span className="flex items-center gap-1 font-medium" style={{ color: 'var(--pill-ok-text)' }}>
                <ShieldCheck className="w-3 h-3" /> 403 Protection Active
              </span>
            ) : (
              <span className="font-medium" style={{ color: 'var(--pill-warn-text)' }}>
                Shared Login (403 Risk)
              </span>
            )}
          </button>

          {inspection?.effectiveEmail && (
            <span className="hidden md:inline-block px-2 font-mono text-[10px] text-app-dim truncate">
              {inspection.effectiveName} &lt;{inspection.effectiveEmail}&gt;
            </span>
          )}
        </div>

        <div className="flex items-center h-full shrink-0 pr-1">
          {/* Interactive Zoom Indicator (Ctrl+= / Ctrl+- / Ctrl+0) */}
          <div
            className="flex items-center h-full border-r border-app-border pr-1 mr-1"
            title="UI Zoom (Ctrl+=, Ctrl+-, Ctrl+0)"
          >
            <button
              onClick={zoomOut}
              className="h-full px-1.5 hover:bg-app-hover text-app-muted hover:text-app-text"
              title="Zoom Out (Ctrl+-)"
            >
              <Minus className="w-2.5 h-2.5" />
            </button>
            <button
              onClick={zoomReset}
              className="h-full px-1.5 hover:bg-app-hover font-mono text-[10px] text-app-muted hover:text-app-text"
              title="Reset Zoom to 100% (Ctrl+0)"
            >
              {zoomPercent}%
            </button>
            <button
              onClick={zoomIn}
              className="h-full px-1.5 hover:bg-app-hover text-app-muted hover:text-app-text"
              title="Zoom In (Ctrl+=)"
            >
              <Plus className="w-2.5 h-2.5" />
            </button>
          </div>

          <button
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
            className="h-full px-2 hover:bg-app-hover flex items-center gap-1 text-app-muted hover:text-app-text transition-colors"
            title={theme === 'dark' ? 'Switch to Clean Light Theme' : 'Switch to Midnight Dark Theme'}
          >
            {theme === 'dark' ? <Moon className="w-3 h-3" /> : <Sun className="w-3 h-3" />}
            <span>{theme === 'dark' ? 'Dark' : 'Light'}</span>
          </button>

          <button
            onClick={() => setExplorerOpen((v) => !v)}
            className="h-full px-2 hover:bg-app-hover text-app-muted hover:text-app-text transition-colors"
            title="Toggle Explorer (Ctrl+B)"
          >
            Sidebar
          </button>
          <button
            onClick={() => setDrawerOpen((v) => !v)}
            className="h-full px-2 hover:bg-app-hover flex items-center gap-1 text-app-muted hover:text-app-text transition-colors"
            title="Toggle Output Panel (Ctrl+J)"
          >
            <Terminal className="w-3 h-3" />
            <span>Output ({logs.length})</span>
          </button>
          <span className="px-2 text-[10px] font-mono text-app-dim">v2.0.0</span>
        </div>
      </footer>

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        items={commandItems}
      />
    </div>
  );
}
