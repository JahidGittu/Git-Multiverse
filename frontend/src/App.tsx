import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  ChevronRight,
  FolderGit2,
  FolderOpen,
  GitBranch,
  GitCommitHorizontal,
  KeyRound,
  LayoutGrid,
  Minus,
  PanelBottom,
  PanelLeft,
  Plus,
  Search,
  ShieldAlert,
  ShieldCheck,
  Sliders,
  Square,
  Terminal,
  X,
} from 'lucide-react';
import { ToastProvider, useToast } from './components/Toast';
import CommandPalette, { type CommandItem } from './components/CommandPalette';
import ActivityDrawer from './components/ActivityDrawer';
import ErrorBoundary from './components/ErrorBoundary';
import OverviewView, { type NavPage } from './views/OverviewView';
import RescueView from './views/RescueView';
import AccountsView from './views/AccountsView';
import RepositoriesView from './views/RepositoriesView';
import CommitsView from './views/CommitsView';
import SystemView from './views/SystemView';
import SetupWizardView from './views/SetupWizardView';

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
  inspectRepoConfig,
  isWailsRuntime,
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
  explorerOpen: true,
  outputOpen: false,
  activeTab: 'overview',
  activeRepo: '',
  accountsSub: 'profiles',
  reposSub: 'scan',
  systemSub: 'doctor',
};

const VALID_PAGES = new Set<NavPage>(['overview', 'rescue', 'accounts', 'repos', 'commits', 'system']);

function clampZoom(z: number): number {
  const rounded = Math.round(z * 10) / 10;
  return Math.min(1.5, Math.max(0.7, rounded));
}

function BootShell() {
  const [bootMode, setBootMode] = useState<'installer' | 'workbench' | null>(null);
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
      const saved = await getWorkbenchState().catch(() => DEFAULT_UI_STATE);
      if (!alive) return;
      setInitialState({ ...DEFAULT_UI_STATE, ...saved });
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
          setInitialState({ ...DEFAULT_UI_STATE, ...saved });
          setBootMode('workbench');
        }}
      />
    );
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

const NAV_MAIN: { id: NavPage; label: string; icon: typeof LayoutGrid }[] = [
  { id: 'overview', label: 'Overview', icon: LayoutGrid },
  { id: 'rescue', label: '403 Rescue', icon: ShieldAlert },
  { id: 'accounts', label: 'Accounts & Vault', icon: KeyRound },
  { id: 'repos', label: 'Repositories', icon: FolderGit2 },
  { id: 'commits', label: 'Commits', icon: GitCommitHorizontal },
];

const NAV_TABS: { id: NavPage; label: string; icon: typeof LayoutGrid }[] = [
  ...NAV_MAIN,
  { id: 'system', label: 'Environment & CLI', icon: Sliders },
];

function DesktopApp({ initialState }: { initialState: WorkbenchUIState }) {
  const { toast } = useToast();
  const initialPage: NavPage = VALID_PAGES.has(initialState.activeTab as NavPage)
    ? (initialState.activeTab as NavPage)
    : 'overview';

  const [page, setPage] = useState<NavPage>(initialPage);
  const [accountsSub, setAccountsSub] = useState<'profiles' | 'ssh' | 'oauth'>(
    initialState.accountsSub || 'profiles'
  );
  const [reposSub, setReposSub] = useState<'scan' | 'clone' | 'rules'>(
    initialState.reposSub || 'scan'
  );
  const [systemSub, setSystemSub] = useState<'doctor' | 'hooks' | 'backup'>(
    initialState.systemSub || 'doctor'
  );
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

  const [activeRepoPath, setActiveRepoPath] = useState(initialState.activeRepo || '');
  const activeRepoRef = useRef(initialState.activeRepo || '');
  activeRepoRef.current = activeRepoPath;
  const didInitRef = useRef(false);
  const saveTimerRef = useRef<number | null>(null);
  const [inspection, setInspection] = useState<RepoConfigInspection | null>(null);
  const [scanning, setScanning] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [logs, setLogs] = useState<OutputLogEntry[]>([]);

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

  // Persist workspace settings cleanly (zoom, active tab, active repo, sidebar/output state, subtabs)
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
      setPage('rescue');
    }
  };

  const handleSwitchProfile = async (accountName: string, scope: 'local' | 'global' | 'dir') => {
    try {
      const res = await switchProfile(accountName, scope, activeRepoPath);
      toast(`Switched (${res.scope}) to ${res.account} <${res.email}>`, 'success');
      addLog('switch', `Switched ${res.scope} -> ${res.account} <${res.email}>`, 'ok');
      await refreshAll();
      if (activeRepoPath) await inspectRepo(activeRepoPath);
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
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const commandItems = useMemo<CommandItem[]>(() => {
    const base: CommandItem[] = [
      { id: 'nav-overview', group: 'Navigate', label: 'Overview', kind: 'view', run: () => setPage('overview') },
      { id: 'nav-rescue', group: 'Navigate', label: '403 & Identity Rescue', kind: 'rescue', run: () => setPage('rescue') },
      { id: 'nav-accounts', group: 'Navigate', label: 'Accounts & PAT Vault', kind: 'view', run: () => setPage('accounts') },
      {
        id: 'nav-repos',
        group: 'Navigate',
        label: 'Repositories, Clone & Rules',
        kind: 'repo',
        run: () => setPage('repos'),
      },
      {
        id: 'act-clone',
        group: 'Action',
        label: 'Smart Clone or Guarded Init...',
        kind: 'repo',
        run: () => {
          setReposSub('clone');
          setPage('repos');
        },
      },
      { id: 'nav-commits', group: 'Navigate', label: 'Commit Author Control', kind: 'view', run: () => setPage('commits') },
      { id: 'nav-system', group: 'Navigate', label: 'Environment Doctor, Hooks & Backup', kind: 'view', run: () => setPage('system') },
      { id: 'act-open', group: 'Action', label: 'Open Local Repository Folder...', kind: 'repo', run: handleBrowseRepo },
      { id: 'view-zoom-in', group: 'View', label: 'Zoom In (Ctrl + =)', kind: 'view', run: zoomIn },
      { id: 'view-zoom-out', group: 'View', label: 'Zoom Out (Ctrl + -)', kind: 'view', run: zoomOut },
      { id: 'view-zoom-reset', group: 'View', label: 'Reset Zoom to 100% (Ctrl + 0)', kind: 'view', run: zoomReset },
      { id: 'view-sidebar', group: 'View', label: 'Toggle Explorer Sidebar (Ctrl + B)', kind: 'view', run: () => setExplorerOpen((v) => !v) },
      { id: 'view-output', group: 'View', label: 'Toggle Output Panel (Ctrl + J)', kind: 'view', run: () => setDrawerOpen((v) => !v) },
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
  }, [accounts, activeRepoPath, zoomIn, zoomOut, zoomReset]);

  const issueCount = inspection?.issues?.length || 0;
  const repoLabel = activeRepoPath ? activeRepoPath.split(/[\\/]/).filter(Boolean).pop() : 'Select Repo';
  const activeTabMeta = NAV_TABS.find((t) => t.id === page) || NAV_TABS[0];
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
      {/* 1. Slim 36px VS Code Titlebar + Command Center */}
      <header className="h-9 px-2.5 bg-app-chrome border-b border-app-border flex items-center justify-between select-none wails-drag shrink-0">
        <div className="flex items-center gap-2 wails-no-drag min-w-0">
          <div className="flex items-center gap-2 px-1.5">
            <div className="w-5 h-5 rounded bg-[#0E639C]/35 border border-[#3794FF]/50 flex items-center justify-center shrink-0">
              <GitBranch className="w-3 h-3 text-[#75BEFF]" />
            </div>
            <span className="text-xs font-semibold tracking-tight text-app-text">GitMultiverse</span>
          </div>

          <button
            onClick={handleBrowseRepo}
            className="flex items-center gap-1.5 px-2.5 py-1 rounded bg-app-surface hover:bg-app-hover border border-app-border-strong text-[11px] text-app-muted hover:text-app-text transition-colors"
            title="Open Repository Folder"
          >
            <FolderOpen className="w-3 h-3 text-[#75BEFF]" />
            <span className="truncate max-w-[160px] font-mono">{repoLabel}</span>
          </button>
        </div>

        {/* VS Code / Antigravity Command Center Bar */}
        <div className="flex-1 max-w-md mx-4 wails-no-drag">
          <button
            onClick={() => setPaletteOpen(true)}
            className="w-full h-6 px-3 rounded bg-[#252527] hover:bg-[#2C2C30] border border-[#3A3A3F] flex items-center justify-between text-[11px] text-app-muted hover:text-app-text transition-colors"
          >
            <span className="flex items-center gap-2 truncate">
              <Search className="w-3 h-3 text-[#75BEFF] shrink-0" />
              <span className="truncate">GitMultiverse — Search actions, profiles, repos...</span>
            </span>
            <span className="kbd ml-2 shrink-0">Ctrl+K</span>
          </button>
        </div>

        {/* Layout Toggles + Native Window Controls */}
        <div className="flex items-center gap-0.5 wails-no-drag shrink-0">
          <button
            onClick={() => setExplorerOpen((v) => !v)}
            className={`w-7 h-7 flex items-center justify-center rounded transition-colors ${
              explorerOpen ? 'text-app-text bg-white/5' : 'text-app-muted hover:text-app-text hover:bg-white/5'
            }`}
            title="Toggle Workspace Explorer (Ctrl+B)"
          >
            <PanelLeft className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={() => setDrawerOpen((v) => !v)}
            className={`w-7 h-7 flex items-center justify-center rounded transition-colors mr-1.5 ${
              drawerOpen ? 'text-[#75BEFF] bg-white/5' : 'text-app-muted hover:text-app-text hover:bg-white/5'
            }`}
            title="Toggle Output Panel (Ctrl+J)"
          >
            <PanelBottom className="w-3.5 h-3.5" />
          </button>

          {isFramelessDesktop && (
            <>
              <button
                onClick={() => windowMinimize()}
                className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-white/5"
                title="Minimize"
              >
                <Minus className="w-3.5 h-3.5" />
              </button>
              <button
                onClick={() => windowToggleMaximize()}
                className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-white/5"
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

      {/* Main IDE Area */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {/* 2. Far-Left 48px VS Code Activity Bar */}
        <aside className="w-12 bg-app-chrome border-r border-app-border flex flex-col items-center justify-between py-1 select-none shrink-0">
          <div className="w-full flex flex-col items-center">
            {NAV_MAIN.map((item) => {
              const Icon = item.icon;
              const active = page === item.id;
              return (
                <button
                  key={item.id}
                  onClick={() => setPage(item.id)}
                  title={item.label}
                  className={`relative w-full h-11 flex items-center justify-center border-l-2 transition-colors ${
                    active
                      ? 'border-l-[#3794FF] text-white bg-[#232326]'
                      : 'border-l-transparent text-[#858585] hover:text-white'
                  }`}
                >
                  <Icon className="w-5 h-5" />
                  {item.id === 'rescue' && issueCount > 0 && (
                    <span className="absolute top-1.5 right-1.5 min-w-[15px] h-[15px] px-1 rounded-full bg-amber-500 text-[#111] text-[9px] font-bold flex items-center justify-center">
                      {issueCount}
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          <div className="w-full flex flex-col items-center pb-1 border-t border-app-border pt-1">
            <button
              onClick={() => setDrawerOpen((v) => !v)}
              title="Output & Audit Log (Ctrl+J)"
              className={`relative w-full h-10 flex items-center justify-center border-l-2 transition-colors ${
                drawerOpen
                  ? 'border-l-[#3794FF] text-white'
                  : 'border-l-transparent text-[#858585] hover:text-white'
              }`}
            >
              <Terminal className="w-4 h-4" />
            </button>
            <button
              onClick={() => setPage('system')}
              title="Environment & CLI"
              className={`relative w-full h-10 flex items-center justify-center border-l-2 transition-colors ${
                page === 'system'
                  ? 'border-l-[#3794FF] text-white bg-[#232326]'
                  : 'border-l-transparent text-[#858585] hover:text-white'
              }`}
            >
              <Sliders className="w-4 h-4" />
            </button>
          </div>
        </aside>

        {/* 3. Collapsible 240px Explorer Side Panel */}
        {explorerOpen && (
          <aside className="w-60 bg-[#181818] border-r border-app-border flex flex-col min-h-0 select-none shrink-0">
            <div className="h-9 px-3 border-b border-app-border flex items-center justify-between shrink-0">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-app-muted">
                Explorer
              </span>
              <button
                onClick={() => setPaletteOpen(true)}
                className="text-[10px] text-[#75BEFF] hover:underline"
                title="Open Quick Actions (Ctrl+K)"
              >
                Switch
              </button>
            </div>

            <div className="flex-1 overflow-y-auto divide-y divide-app-border">
              {/* Active Context Block */}
              <div className="p-3 space-y-2">
                <div className="text-[10px] font-semibold uppercase tracking-wider text-app-dim">
                  Active Identity
                </div>
                <button
                  onClick={() => setPaletteOpen(true)}
                  className="w-full p-2.5 rounded bg-app-surface hover:bg-app-hover border border-app-border-strong text-left transition-colors"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-semibold text-app-text truncate">
                      {activeIdentityName}
                    </span>
                    <span
                      className={`w-2 h-2 rounded-full shrink-0 ${
                        credActive ? 'bg-emerald-400' : 'bg-amber-400'
                      }`}
                    />
                  </div>
                  <div className="text-[11px] font-mono text-app-muted truncate mt-0.5">
                    {inspection?.effectiveEmail || stats?.activeEmail || 'Click to configure'}
                  </div>
                </button>
              </div>

              {/* Profiles Quick Tree */}
              <div className="py-2">
                <div className="px-3 py-1 flex items-center justify-between">
                  <span className="text-[10px] font-semibold uppercase tracking-wider text-app-dim">
                    Profiles ({accounts.length})
                  </span>
                  <button
                    onClick={() => setPage('accounts')}
                    className="text-[10px] text-app-muted hover:text-app-text"
                  >
                    Manage
                  </button>
                </div>
                <div className="mt-1 space-y-0.5 px-1.5">
                  {accounts.map((acc) => {
                    const isActive =
                      activeIdentityName.toLowerCase() === acc.name.toLowerCase() ||
                      (inspection?.effectiveEmail &&
                        inspection.effectiveEmail.toLowerCase() === acc.email.toLowerCase());
                    return (
                      <button
                        key={acc.id}
                        onClick={() =>
                          handleSwitchProfile(acc.name, activeRepoPath ? 'local' : 'global')
                        }
                        title={`Switch active repo to ${acc.name} (${acc.email})`}
                        className={`w-full px-2 py-1.5 rounded flex items-center justify-between gap-2 text-left text-xs transition-colors ${
                          isActive
                            ? 'bg-app-selected text-white'
                            : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                        }`}
                      >
                        <span className="truncate font-medium">{acc.name}</span>
                        <span className="text-[10px] font-mono opacity-75 shrink-0">
                          {acc.provider}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>

              {/* Repositories Tree */}
              <div className="py-2">
                <div className="px-3 py-1 flex items-center justify-between">
                  <span className="text-[10px] font-semibold uppercase tracking-wider text-app-dim">
                    Repositories ({repos.length})
                  </span>
                  <button
                    onClick={() => scanRepos()}
                    className="text-[10px] text-app-muted hover:text-app-text"
                  >
                    {scanning ? '...' : 'Scan'}
                  </button>
                </div>
                <div className="mt-1 space-y-0.5 px-1.5">
                  {repos.length === 0 ? (
                    <div className="px-2 py-2 text-[11px] text-app-dim">No repos scanned yet</div>
                  ) : (
                    repos.map((repo) => {
                      const base = repo.path.split(/[\\/]/).filter(Boolean).pop() || repo.path;
                      const selected =
                        activeRepoPath &&
                        activeRepoPath.toLowerCase() === repo.path.toLowerCase();
                      return (
                        <button
                          key={repo.path}
                          onClick={() => inspectRepo(repo.path)}
                          title={repo.path}
                          className={`w-full px-2 py-1.5 rounded flex items-center gap-2 text-left text-xs transition-colors ${
                            selected
                              ? 'bg-app-selected text-white'
                              : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                          }`}
                        >
                          {repo.hasIssue ? (
                            <AlertTriangle className="w-3.5 h-3.5 text-amber-400 shrink-0" />
                          ) : (
                            <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
                          )}
                          <span className="truncate font-mono text-[11px]">{base}</span>
                        </button>
                      );
                    })
                  )}
                </div>
              </div>
            </div>
          </aside>
        )}

        {/* 4. Full-Width Tabbed Editor Workspace + Docked Output */}
        <div className="flex-1 flex flex-col min-w-0 bg-app-bg overflow-hidden">
          {/* Open Editor Tabs Strip */}
          <div className="h-9 bg-app-chrome border-b border-app-border flex items-stretch overflow-x-auto select-none shrink-0">
            {NAV_TABS.map((t) => {
              const Icon = t.icon;
              const active = page === t.id;
              return (
                <button
                  key={t.id}
                  onClick={() => setPage(t.id)}
                  className={`px-3.5 flex items-center gap-2 text-xs border-r border-app-border border-t-2 transition-colors whitespace-nowrap shrink-0 ${
                    active
                      ? 'bg-app-bg border-t-[#3794FF] text-white font-medium'
                      : 'bg-app-chrome border-t-transparent text-[#969696] hover:bg-[#222225] hover:text-app-text'
                  }`}
                >
                  <Icon className={`w-3.5 h-3.5 ${active ? 'text-[#75BEFF]' : 'text-app-dim'}`} />
                  <span>{t.label}</span>
                  {t.id === 'rescue' && issueCount > 0 && (
                    <span className="px-1.5 py-0.2 rounded-full text-[10px] font-semibold bg-amber-500/20 text-amber-300">
                      {issueCount}
                    </span>
                  )}
                </button>
              );
            })}
          </div>

          {/* Breadcrumb Context Bar */}
          <div className="h-7 px-5 bg-app-bg border-b border-app-border flex items-center justify-between text-[11px] text-app-dim select-none shrink-0">
            <div className="flex items-center gap-1 min-w-0 truncate">
              <span className="text-app-muted">GitMultiverse</span>
              <ChevronRight className="w-3 h-3 shrink-0" />
              <span className="text-app-text">{activeTabMeta.label}</span>
              {activeRepoPath && (
                <>
                  <ChevronRight className="w-3 h-3 shrink-0" />
                  <span className="font-mono text-app-muted truncate">{activeRepoPath}</span>
                </>
              )}
            </div>

            <button
              onClick={() => setPage('rescue')}
              className="flex items-center gap-1.5 hover:underline shrink-0 ml-3"
              title="Open 403 & Config Rescue"
            >
              {issueCount > 0 ? (
                <span className="text-amber-400 flex items-center gap-1 font-medium">
                  <AlertTriangle className="w-3 h-3" /> {issueCount} Issue{issueCount > 1 ? 's' : ''}
                </span>
              ) : (
                <span className="text-emerald-400 flex items-center gap-1 font-medium">
                  <CheckCircle2 className="w-3 h-3" /> Clean
                </span>
              )}
            </button>
          </div>

          {/* Primary Content Canvas Protected by ErrorBoundary */}
          <main className="flex-1 overflow-y-auto bg-app-bg">
            <ErrorBoundary resetKey={page} onResetHome={() => setPage('overview')}>
              {page === 'overview' && (
                <OverviewView
                  stats={stats}
                  accounts={accounts}
                  repos={repos}
                  inspection={inspection}
                  showInstaller={showInstaller}
                  onNavigate={setPage}
                  onOpenClone={() => {
                    setReposSub('clone');
                    setPage('repos');
                  }}
                  onSelectRepo={(p) => inspectRepo(p)}
                  onBrowseRepo={handleBrowseRepo}
                  onSwitchProfile={handleSwitchProfile}
                  onRunQuickSetup={async () => {
                    await runInstallation('');
                    setPage('system');
                  }}
                />
              )}

              {page === 'rescue' && (
                <RescueView
                  repoPath={activeRepoPath}
                  inspection={inspection}
                  accounts={accounts}
                  loading={inspecting}
                  onBrowseRepo={handleBrowseRepo}
                  onRefresh={() => inspectRepo(activeRepoPath)}
                  onAnalyzeError={handleAnalyzeError}
                  onApplyFix={handleApplyFix}
                  onUnsetKey={handleUnsetKey}
                  onBindAccount={handleSwitchProfile}
                />
              )}

              {page === 'accounts' && (
                <AccountsView
                  accounts={accounts}
                  sshKeys={sshKeys}
                  subTab={accountsSub}
                  onSubTabChange={setAccountsSub}
                  onRefresh={refreshAll}
                  onSwitchAccount={handleSwitchProfile}
                />
              )}

              {page === 'repos' && (
                <RepositoriesView
                  accounts={accounts}
                  repos={repos}
                  rules={rules}
                  patterns={patterns}
                  history={history}
                  scanning={scanning}
                  subTab={reposSub}
                  onSubTabChange={setReposSub}
                  onScan={scanRepos}
                  onSelectRepo={(p) => {
                    inspectRepo(p);
                    setPage('rescue');
                  }}
                  onRefresh={refreshAll}
                />
              )}

              {page === 'commits' && (
                <CommitsView defaultRepoPath={activeRepoPath} accounts={accounts} />
              )}

              {page === 'system' && (
                <SystemView
                  activeRepoPath={activeRepoPath}
                  subTab={systemSub}
                  onSubTabChange={setSystemSub}
                  onRefresh={refreshAll}
                />
              )}
            </ErrorBoundary>
          </main>

          {/* Docked VS Code Output / Audit Panel */}
          <ActivityDrawer
            open={drawerOpen}
            onClose={() => setDrawerOpen(false)}
            logs={logs}
            audits={audits}
          />
        </div>
      </div>

      {/* 5. Iconic 24px Bottom VS Code Status Bar + Interactive Zoom Controls */}
      <footer className="h-6 bg-app-chrome border-t border-app-border flex items-center justify-between text-[11px] select-none shrink-0">
        <div className="flex items-center h-full min-w-0">
          <button
            onClick={() => setPaletteOpen(true)}
            className="h-full px-2.5 bg-[#007ACC] hover:bg-[#1184D6] text-white flex items-center gap-1.5 font-medium transition-colors shrink-0"
            title="Switch Active Profile (Ctrl+K)"
          >
            <GitBranch className="w-3 h-3" />
            <span className="truncate max-w-[160px]">{activeIdentityName}</span>
          </button>

          <button
            onClick={() => setPage('rescue')}
            className="h-full px-2.5 hover:bg-white/5 flex items-center gap-1.5 text-app-muted hover:text-app-text transition-colors shrink-0"
            title="Inspect Repository Problems"
          >
            {issueCount > 0 ? (
              <span className="text-amber-400 flex items-center gap-1">
                <AlertTriangle className="w-3 h-3" /> {issueCount} Warning{issueCount > 1 ? 's' : ''}
              </span>
            ) : (
              <span className="text-app-muted flex items-center gap-1">
                <CheckCircle2 className="w-3 h-3 text-emerald-400" /> 0 Issues
              </span>
            )}
          </button>

          <button
            onClick={() => setPage('rescue')}
            className="h-full px-2.5 hover:bg-white/5 flex items-center gap-1 transition-colors shrink-0"
            title="Credential Helper Isolation Status"
          >
            {credActive ? (
              <span className="text-emerald-400 flex items-center gap-1">
                <ShieldCheck className="w-3 h-3" /> !gitm credential
              </span>
            ) : (
              <span className="text-amber-400">!gitm credential off</span>
            )}
          </button>

          {inspection?.effectiveEmail && (
            <span className="hidden md:inline-block px-2 font-mono text-[10px] text-app-dim truncate">
              {inspection.effectiveName} &lt;{inspection.effectiveEmail}&gt;
            </span>
          )}
        </div>

        <div className="flex items-center h-full shrink-0 pr-1">
          {/* Interactive Zoom Indicator (Ctrl + / Ctrl - / Ctrl 0) */}
          <div
            className="flex items-center h-full border-r border-app-border pr-1 mr-1"
            title="UI Zoom (Ctrl+=, Ctrl+-, Ctrl+0)"
          >
            <button
              onClick={zoomOut}
              className="h-full px-1.5 hover:bg-white/5 text-app-muted hover:text-app-text"
              title="Zoom Out (Ctrl+-)"
            >
              <Minus className="w-2.5 h-2.5" />
            </button>
            <button
              onClick={zoomReset}
              className="h-full px-1.5 hover:bg-white/5 font-mono text-[10px] text-app-muted hover:text-app-text"
              title="Reset Zoom to 100% (Ctrl+0)"
            >
              {zoomPercent}%
            </button>
            <button
              onClick={zoomIn}
              className="h-full px-1.5 hover:bg-white/5 text-app-muted hover:text-app-text"
              title="Zoom In (Ctrl+=)"
            >
              <Plus className="w-2.5 h-2.5" />
            </button>
          </div>

          <button
            onClick={() => setExplorerOpen((v) => !v)}
            className="h-full px-2 hover:bg-white/5 text-app-muted hover:text-app-text transition-colors"
            title="Toggle Explorer (Ctrl+B)"
          >
            Sidebar
          </button>
          <button
            onClick={() => setDrawerOpen((v) => !v)}
            className="h-full px-2 hover:bg-white/5 flex items-center gap-1 text-app-muted hover:text-app-text transition-colors"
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
