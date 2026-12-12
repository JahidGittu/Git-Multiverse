import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  Copy,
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
  { id: 'workspace', label: 'Project Details', icon: GitBranch },
  { id: 'accounts', label: 'Accounts & Logins', icon: KeyRound },
  { id: 'repos', label: 'Clone & New Project', icon: FolderPlus },
  { id: 'rules', label: 'Auto-Switch Rules', icon: GitFork },
  { id: 'guard', label: 'Safety & Backup', icon: ShieldCheck },
  { id: 'system', label: 'Settings & CLI', icon: Terminal },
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
  const [repoSearch, setRepoSearch] = useState('');
  const [accountFilter, setAccountFilter] = useState<string>('all');
  const [isMaximized, setIsMaximized] = useState(Boolean(initialState.maximized));

  const [activeRepoPath, setActiveRepoPath] = useState(initialState.activeRepo || '');
  const activeRepoRef = useRef(initialState.activeRepo || '');
  activeRepoRef.current = activeRepoPath;
  const inspectSeqRef = useRef(0);
  const didInitRef = useRef(false);
  const saveTimerRef = useRef<number | null>(null);
  const [inspection, setInspection] = useState<RepoConfigInspection | null>(null);
  const [scanning, setScanning] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [logs, setLogs] = useState<OutputLogEntry[]>([]);

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme);
  }, [theme]);

  useEffect(() => {
    const px = Math.round(13 * zoomLevel * 10) / 10;
    document.documentElement.style.fontSize = `${px}px`;
    return () => {
      document.documentElement.style.fontSize = '';
    };
  }, [zoomLevel]);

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
  }, [addLog]);

  const inspectRepo = useCallback(
    async (targetPath: string) => {
      if (!targetPath) return;
      const seq = ++inspectSeqRef.current;
      setInspecting(true);
      try {
        const res = await inspectRepoConfig(targetPath);
        if (seq !== inspectSeqRef.current) return;
        setInspection(res);
        setActiveRepoPath(res.repoPath || targetPath);
        addLog('inspect', `Inspected ${res.repoPath} (${(res.issues || []).length} issue(s))`);
      } catch (err) {
        if (seq === inspectSeqRef.current) {
          toast(String(err), 'error');
          addLog('inspect', String(err), 'err');
        }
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
      if (list.length > 0 && !activeRepoRef.current) {
        const pick = list.find((r) => r.hasIssue) || list[0];
        activeRepoRef.current = pick.path;
        setActiveRepoPath(pick.path);
        const insp = await inspectRepoConfig(pick.path).catch(() => null);
        if (insp) setInspection(insp);
      }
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
      addLog('import', `Auto-import scanned PC: ${n} new profile(s)`, n > 0 ? 'ok' : 'info');
      await Promise.all([
        refreshAll(),
        activeRepoPath ? inspectRepo(activeRepoPath) : Promise.resolve(),
        scanRepos(),
      ]);
      toast(
        n > 0
          ? `Imported ${n} Git identity(s) from your PC.`
          : 'All discovered Git identities are already in your vault.',
        n > 0 ? 'success' : 'info'
      );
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
      addLog('switch', `Switched ${res.scope} -> ${res.account} <${res.email}>`, 'ok');
      await Promise.all([
        refreshAll(),
        activeRepoPath ? inspectRepo(activeRepoPath) : Promise.resolve(),
        scanRepos(),
      ]);
      toast(`Switched (${res.scope}) to ${res.account} <${res.email}>`, 'success');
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
      (res.actionsTaken || []).forEach((a) => addLog('rescue', a, 'ok'));
      if (res.updatedInspection) {
        setInspection(res.updatedInspection);
        if (res.updatedInspection.repoPath) setActiveRepoPath(res.updatedInspection.repoPath);
      }
      await Promise.all([refreshAll(), scanRepos()]);
      toast(res.summary || `Applied ${fixID}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
      addLog('rescue', String(err), 'err');
    }
  };

  const handleUnsetKey = async (scope: string, key: string) => {
    try {
      const updated = await unsetRepoConfig(activeRepoPath, scope, key);
      setInspection(updated);
      await Promise.all([refreshAll(), scanRepos()]);
      toast(`Unset ${scope} ${key}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const commandItems = useMemo<CommandItem[]>(() => {
    const base: CommandItem[] = [
      { id: 'nav-overview', group: 'Navigate', label: 'Control Center (Overview & Quick Fixes)', kind: 'view', run: () => setPage('overview') },
      { id: 'nav-workspace', group: 'Navigate', label: 'Project Details (Email, Login & Commits)', kind: 'view', run: () => setPage('workspace') },
      { id: 'nav-accounts', group: 'Navigate', label: 'Accounts, Tokens & SSH Keys', kind: 'view', run: () => setPage('accounts') },
      { id: 'nav-repos', group: 'Navigate', label: 'Clone & Create New Project', kind: 'repo', run: () => setPage('repos') },
      { id: 'nav-rules', group: 'Navigate', label: 'Auto-Switch Rules (By Folder & URL)', kind: 'repo', run: () => setPage('rules') },
      { id: 'nav-guard', group: 'Navigate', label: 'Commit Blocker, Checkup & Backup', kind: 'rescue', run: () => setPage('guard') },
      { id: 'nav-system', group: 'Navigate', label: 'Settings, Theme & Terminal Commands', kind: 'view', run: () => setPage('system') },
      { id: 'act-open', group: 'Action', label: 'Open Project Folder...', kind: 'repo', run: handleBrowseRepo },
      { id: 'act-import', group: 'Action', label: 'Find & Import Accounts from PC', kind: 'switch', run: handleImportFromPC },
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
      { id: 'view-sidebar', group: 'View', label: 'Show / Hide Left Sidebar (Ctrl + B)', kind: 'view', run: () => setExplorerOpen((v) => !v) },
      { id: 'view-output', group: 'View', label: 'Show / Hide Activity Panel (Ctrl + J)', kind: 'view', run: () => setDrawerOpen((v) => !v) },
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
    const repoCommands: CommandItem[] = repos.slice(0, 60).map((r) => {
      const base = r.path.split(/[\\/]/).filter(Boolean).pop() || r.path;
      return {
        id: `repo-${r.path}`,
        group: r.hasIssue ? 'Project (Warning)' : 'Open Project',
        label: base,
        detail: r.path,
        kind: r.hasIssue ? 'rescue' : 'repo',
        run: () => {
          inspectRepo(r.path);
          setPage('workspace');
        },
      };
    });
    return [...base, ...switches, ...repoCommands];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accounts, repos, activeRepoPath, theme, zoomIn, zoomOut, zoomReset]);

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
  const visibleRepos = useMemo(() => {
    let list = repoFilter === 'warn' && warnRepoCount > 0 ? scopedRepos.filter((r) => r.hasIssue) : scopedRepos;
    const q = repoSearch.trim().toLowerCase();
    if (q) {
      list = list.filter((r) => r.path.toLowerCase().includes(q) || (r.accountName || '').toLowerCase().includes(q));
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
  const isFramelessDesktop = isWailsRuntime();
  const isMacDesktop = isFramelessDesktop && /mac|darwin/i.test(navigator.userAgent);
  const zoomPercent = Math.round(zoomLevel * 100);

  return (
    <div className="h-screen w-screen flex flex-col bg-app-chrome text-app-text overflow-hidden">
      {/* 1. Clean 40px Workbench Header + Quick Command Search */}
      <header
        onDoubleClick={(e) => {
          if (isFramelessDesktop && (e.target as HTMLElement).closest('.wails-no-drag') === null) {
            windowToggleMaximize()
              .then(() => windowIsMaximized().then(setIsMaximized).catch(() => {}))
              .catch(() => {});
          }
        }}
        className={`h-10 pr-3 ${isMacDesktop ? 'pl-20' : 'pl-3'} bg-app-chrome border-b border-app-border flex items-center justify-between gap-2 select-none wails-drag shrink-0`}
      >
        <div className="flex items-center gap-2 wails-no-drag shrink-0">
          <button
            onClick={() => setPage('overview')}
            className="flex items-center gap-2 px-1.5 py-1 rounded hover:bg-app-hover transition-colors shrink-0"
            title="Go to Control Center"
          >
            <div className="w-5 h-5 rounded bg-app-accent/15 border border-app-accent/40 flex items-center justify-center shrink-0">
              <GitBranch className="w-3 h-3 text-app-accent-soft" />
            </div>
            <span className="text-xs font-semibold tracking-tight text-app-text">GitMultiverse</span>
          </button>

          <button
            onClick={handleBrowseRepo}
            className="flex items-center gap-1.5 px-2.5 py-1 rounded bg-app-surface hover:bg-app-hover border border-app-border-strong text-[11px] text-app-muted hover:text-app-text transition-colors max-w-[140px] sm:max-w-[170px]"
            title="Open Repository Folder"
          >
            <FolderOpen className="w-3 h-3 text-app-accent-soft shrink-0" />
            <span className="truncate font-mono">{repoLabel}</span>
          </button>
        </div>

        {/* Unified Command Center Bar */}
        <div className="flex-1 min-w-0 max-w-md mx-2 wails-no-drag">
          <button
            onClick={() => setPaletteOpen(true)}
            className="w-full h-7 px-3 rounded-md bg-app-input hover:bg-app-hover border border-app-border-strong flex items-center justify-between gap-2 text-[11px] text-app-muted hover:text-app-text transition-colors min-w-0"
          >
            <span className="flex items-center gap-2 min-w-0 truncate">
              <Search className="w-3 h-3 text-app-accent-soft shrink-0" />
              <span className="truncate">Search repos, switch account, jump to fixes...</span>
            </span>
            <span className="kbd shrink-0">Ctrl+K</span>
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

      {/* Main Two-Pane Antigravity Shell (NO duplicate icon bar + tab bar + breadcrumb!) */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        {explorerOpen ? (
          <aside className="w-60 bg-app-chrome border-r border-app-border flex flex-col min-h-0 overflow-y-auto overflow-x-hidden select-none shrink-0">
            {/* Primary Clean Navigation (compact so Projects always gets generous room) */}
            <nav className="p-1.5 space-y-0.5 border-b border-app-border shrink-0">
              <div className="px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-app-dim">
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
                    className={`w-full px-2.5 py-1 rounded-md flex items-center justify-between gap-2 text-xs transition-colors ${
                      active
                        ? 'bg-app-selected text-app-selected-text font-medium'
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
                        className={`text-[11px] font-mono tabular-nums shrink-0 ${
                          badgeWarn ? 'text-amber-500 font-semibold' : 'text-app-dim'
                        }`}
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
                <span>Current Account</span>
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
                      title={credActive ? 'Separate push logins are on' : 'Using shared Windows login (may block pushes)'}
                    />
                  </div>
                  <div className="text-[11px] font-mono text-app-muted truncate">
                    {inspection?.effectiveEmail || stats?.activeEmail || 'Not configured'}
                  </div>
                </button>
              )}
            </div>

            {/* Scoped Projects List (minimum height preserved even under 150% zoom) */}
            <div className="flex-1 min-h-[150px] flex flex-col py-1.5">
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
                    aria-label="Filter projects by Git account"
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

              {scopedRepos.length > 5 && (
                <div className="px-2 pt-1 pb-0.5 shrink-0">
                  <input
                    aria-label="Filter projects"
                    value={repoSearch}
                    onChange={(e) => setRepoSearch(e.target.value)}
                    placeholder="Filter projects..."
                    className="w-full px-2 py-1 rounded bg-app-input border border-app-border text-[11px] text-app-text placeholder:text-app-dim focus:outline-none focus:border-app-accent"
                  />
                </div>
              )}

              <div className="flex-1 min-h-0 overflow-y-auto mt-1 space-y-0.5 px-2">
                {visibleRepos.length === 0 ? (
                  <div className="px-2 py-2 text-[11px] text-app-dim">
                    {repoFilter === 'warn' ? 'No warnings found' : repoSearch.trim() ? 'No matching projects' : 'No project repos found'}
                  </div>
                ) : (
                  visibleRepos.map((repo) => {
                    const segs = repo.path.split(/[\\/]/).filter(Boolean);
                    const base = segs[segs.length - 1] || repo.path;
                    const parent = segs.length > 1 ? segs[segs.length - 2] : '';
                    const isDup = (dupBaseCounts.get(base.toLowerCase()) || 0) > 1;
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
                        title={`${repo.path}${repo.hasIssue ? ` — ${repo.issueTag || 'Warning'}: ${repo.issueReason || 'Needs attention'}` : ' — Healthy'}`}
                        className={`w-full px-2 py-1.5 rounded flex items-center justify-between gap-2 text-left text-xs transition-colors ${
                          selected
                            ? page === 'workspace'
                              ? 'bg-app-selected text-app-selected-text font-medium'
                              : 'bg-app-selected/55 text-app-text font-medium'
                            : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                        }`}
                      >
                        <span className="flex items-center gap-2 min-w-0">
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              repo.hasIssue ? 'bg-app-warn' : 'bg-app-ok'
                            }`}
                          />
                          <span className="truncate font-mono text-[11.5px]">
                            {isDup && parent ? `${parent}/${base}` : base}
                          </span>
                        </span>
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
                  onRefresh={async () => {
                    await Promise.all([
                      inspectRepo(activeRepoPath),
                      refreshAll(),
                      scanRepos(),
                    ]);
                  }}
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
                  activeRepoPath={activeRepoPath}
                  onScanRepos={scanRepos}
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
      <footer className="h-6 bg-app-chrome border-t border-app-border flex items-center justify-between gap-2 text-[11px] select-none shrink-0 overflow-hidden">
        <div className="flex items-center h-full min-w-0 flex-1 overflow-hidden">
          <button
            onClick={() => setPaletteOpen(true)}
            className="h-full px-2.5 bg-app-accent hover:bg-app-accent-hover text-white flex items-center gap-1.5 font-medium transition-colors shrink-0"
            title="Switch Active Profile (Ctrl+K)"
          >
            <GitBranch className="w-3 h-3" />
            <span className="truncate max-w-[140px]">{activeIdentityName}</span>
          </button>

          <button
            onClick={() => setPage(allWarnCount > 0 ? 'overview' : 'workspace')}
            className="h-full px-2 hover:bg-app-hover flex items-center gap-1.5 text-app-muted hover:text-app-text transition-colors shrink-0"
            title="View Project Health Across All Repositories"
          >
            {allWarnCount > 0 ? (
              <span className="flex items-center gap-1.5 text-app-muted">
                <span className="w-1.5 h-1.5 rounded-full bg-app-warn" />
                {allWarnCount} Warning{allWarnCount > 1 ? 's' : ''}
              </span>
            ) : (
              <span className="text-app-muted flex items-center gap-1">
                <CheckCircle2 className="w-3 h-3 text-app-ok" /> All Clean
              </span>
            )}
          </button>

          <button
            onClick={() => setPage('overview')}
            className="h-full px-2 hover:bg-app-hover hidden sm:flex items-center gap-1.5 text-app-muted hover:text-app-text transition-colors min-w-0 truncate"
            title="HTTPS Push Login Protection"
          >
            {credActive ? (
              <span className="flex items-center gap-1 text-app-muted truncate">
                <ShieldCheck className="w-3 h-3 text-app-ok shrink-0" />
                <span className="truncate">Push Logins Isolated</span>
              </span>
            ) : (
              <span className="flex items-center gap-1.5 text-app-muted truncate">
                <span className="w-1.5 h-1.5 rounded-full bg-app-warn shrink-0" />
                <span className="truncate">Shared Login</span>
              </span>
            )}
          </button>

          {inspection?.effectiveEmail && (
            <span className="hidden xl:inline-block px-2 font-mono text-[10px] text-app-dim truncate">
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
            title={theme === 'dark' ? 'Switch to Light Mode' : 'Switch to Dark Mode'}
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
          <span className="px-2 text-[10px] font-mono text-app-dim">v2.1.0</span>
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
