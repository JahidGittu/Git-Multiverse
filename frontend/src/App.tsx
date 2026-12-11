import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  GitBranch,
  LayoutGrid,
  ShieldAlert,
  KeyRound,
  FolderGit2,
  GitCommitHorizontal,
  Sliders,
  Search,
  Minus,
  Square,
  X,
  Terminal,
  ShieldCheck,
  FolderOpen,
} from 'lucide-react';
import { ToastProvider, useToast } from './components/Toast';
import CommandPalette, { type CommandItem } from './components/CommandPalette';
import ActivityDrawer from './components/ActivityDrawer';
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
  getCloneHistory,
  getDashboardStats,
  getDirectoryRules,
  getPatterns,
  getSSHKeys,
  inspectRepoConfig,
  isWailsRuntime,
  runInstallation,
  scanRepositories,
  selectDirectory,
  getBootMode,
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
} from './api/types';

function BootShell() {
  const [bootMode, setBootMode] = useState<'installer' | 'workbench' | null>(null);

  useEffect(() => {
    getBootMode()
      .then((mode) => setBootMode(mode === 'installer' ? 'installer' : 'workbench'))
      .catch(() => setBootMode('workbench'));
  }, []);

  if (bootMode === null) {
    return <div className="h-screen w-screen bg-app-bg" />;
  }
  if (bootMode === 'installer') {
    return <SetupWizardView onEnterWorkbench={() => setBootMode('workbench')} />;
  }
  return <DesktopApp />;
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

function DesktopApp() {
  const { toast } = useToast();
  const [page, setPage] = useState<NavPage>('overview');
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);

  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [sshKeys, setSshKeys] = useState<SSHKey[]>([]);
  const [patterns, setPatterns] = useState<Pattern[]>([]);
  const [rules, setRules] = useState<DirectoryRule[]>([]);
  const [history, setHistory] = useState<CloneEntry[]>([]);
  const [repos, setRepos] = useState<RepoScanResult[]>([]);
  const [audits, setAudits] = useState<AuditLog[]>([]);
  const [showInstaller, setShowInstaller] = useState(false);

  const [activeRepoPath, setActiveRepoPath] = useState('');
  const activeRepoRef = useRef('');
  activeRepoRef.current = activeRepoPath;
  const didInitRef = useRef(false);
  const [inspection, setInspection] = useState<RepoConfigInspection | null>(null);
  const [scanning, setScanning] = useState(false);
  const [inspecting, setInspecting] = useState(false);
  const [logs, setLogs] = useState<OutputLogEntry[]>([]);

  const addLog = useCallback((source: string, message: string, level: OutputLogEntry['level'] = 'info') => {
    setLogs((prev) => [
      {
        id: `${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
        ts: new Date().toLocaleTimeString([], { hour12: false }),
        source,
        message,
        level,
      },
      ...prev,
    ].slice(0, 60));
  }, []);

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
      setAccounts(accs);
      setSshKeys(keys);
      setPatterns(pats);
      setRules(rls);
      setHistory(hist);
      setAudits(auds);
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
        addLog('inspect', `Inspected ${res.repoPath} (${res.issues.length} issue(s))`);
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
      const list = await scanRepositories('');
      setRepos(list || []);
      if (list && list.length > 0 && !activeRepoRef.current) {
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
    inspectRepoConfig('')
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
  }, [refreshAll, scanRepos]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey;
      if (mod && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      } else if (mod && e.key.toLowerCase() === 'j') {
        e.preventDefault();
        setDrawerOpen((v) => !v);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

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
      addLog('rescue', `Diagnosed ${insp.issues.length} issue(s)`, insp.issues.length ? 'warn' : 'ok');
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const handleApplyFix = async (fixID: string, params: Record<string, string> = {}) => {
    try {
      const res = await applyRescueFix(activeRepoPath, fixID, params);
      toast(res.summary || `Applied ${fixID}`, 'success');
      res.actionsTaken.forEach((a) => addLog('rescue', a, 'ok'));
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
      { id: 'nav-repos', group: 'Navigate', label: 'Repositories, Clone & Rules', kind: 'repo', run: () => setPage('repos') },
      { id: 'nav-commits', group: 'Navigate', label: 'Commit Author Control', kind: 'view', run: () => setPage('commits') },
      { id: 'nav-system', group: 'Navigate', label: 'Environment Doctor, Hooks & Backup', kind: 'view', run: () => setPage('system') },
      { id: 'act-open', group: 'Action', label: 'Open Local Repository Folder...', kind: 'repo', run: handleBrowseRepo },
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
  }, [accounts, activeRepoPath]);

  const issueCount = inspection?.issues.length || 0;
  const repoLabel = activeRepoPath ? activeRepoPath.split(/[\\/]/).filter(Boolean).pop() : 'Select Repo';
  const isFramelessDesktop = isWailsRuntime();

  return (
    <div className="h-screen w-screen flex flex-col bg-app-bg text-app-text overflow-hidden">
      {/* Slim 40px Top Window Bar */}
      <header className="h-10 px-3 bg-app-sidebar border-b border-app-border flex items-center justify-between select-none wails-drag shrink-0">
        <div className="flex items-center gap-2.5 wails-no-drag min-w-0">
          <div className="flex items-center gap-2 px-1">
            <GitBranch className="w-4 h-4 text-app-accent-hover shrink-0" />
            <span className="text-xs font-semibold tracking-tight text-app-text">GitMultiverse</span>
          </div>

          <button
            onClick={handleBrowseRepo}
            className="flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-app-surface hover:bg-app-hover border border-app-border text-[11px] text-app-muted hover:text-app-text transition-colors"
          >
            <FolderOpen className="w-3 h-3 text-app-dim" />
            <span className="truncate max-w-[160px] font-mono">{repoLabel}</span>
          </button>
        </div>

        <div className="flex-1 max-w-sm mx-4 wails-no-drag">
          <button
            onClick={() => setPaletteOpen(true)}
            className="w-full h-7 px-3 rounded-md bg-app-input hover:bg-app-surface border border-app-border flex items-center justify-between text-[11px] text-app-dim hover:text-app-muted transition-colors"
          >
            <span className="flex items-center gap-2 truncate">
              <Search className="w-3 h-3 shrink-0" />
              <span>Quick Actions...</span>
            </span>
            <span className="kbd">Ctrl+K</span>
          </button>
        </div>

        <div className="flex items-center gap-0.5 wails-no-drag shrink-0">
          {isFramelessDesktop && (
            <>
              <button onClick={() => windowMinimize()} className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-white/5" title="Minimize">
                <Minus className="w-3.5 h-3.5" />
              </button>
              <button onClick={() => windowToggleMaximize()} className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-white/5" title="Maximize">
                <Square className="w-3 h-3" />
              </button>
              <button onClick={() => windowClose()} className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-white hover:bg-red-600" title="Close">
                <X className="w-3.5 h-3.5" />
              </button>
            </>
          )}
        </div>
      </header>

      {/* Main 2-Zone Body: Clean Nav Sidebar + Spacious Single Canvas */}
      <div className="flex-1 flex min-h-0 overflow-hidden">
        <aside className="w-56 bg-app-sidebar border-r border-app-border flex flex-col justify-between p-3 select-none shrink-0">
          <div className="space-y-4">
            {/* Active Profile Pill */}
            <button
              onClick={() => setPaletteOpen(true)}
              className="w-full p-2.5 rounded-lg bg-app-surface hover:bg-app-hover border border-app-border text-left transition-colors"
              title="Click to switch active identity (Ctrl+K)"
            >
              <div className="flex items-center justify-between">
                <span className="text-[10px] font-medium uppercase tracking-wider text-app-dim">Active Identity</span>
                <span className="w-2 h-2 rounded-full bg-emerald-400" />
              </div>
              <div className="text-xs font-semibold text-app-text truncate mt-1">
                {inspection?.activeAccount || stats?.activeAccount || 'No Active Profile'}
              </div>
              <div className="text-[11px] font-mono text-app-dim truncate">
                {inspection?.effectiveEmail || stats?.activeEmail || 'Click to configure'}
              </div>
            </button>

            {/* Primary Navigation */}
            <nav className="space-y-1">
              {NAV_MAIN.map((item) => {
                const Icon = item.icon;
                const active = page === item.id;
                return (
                  <button
                    key={item.id}
                    onClick={() => setPage(item.id)}
                    className={`w-full px-3 py-2 rounded-md flex items-center justify-between text-xs font-medium transition-colors ${
                      active
                        ? 'bg-app-accent/15 text-app-text border border-app-accent/25'
                        : 'text-app-muted hover:text-app-text hover:bg-white/[0.04] border border-transparent'
                    }`}
                  >
                    <span className="flex items-center gap-2.5">
                      <Icon className={`w-4 h-4 ${active ? 'text-app-accent-hover' : 'text-app-dim'}`} />
                      <span>{item.label}</span>
                    </span>
                    {item.id === 'rescue' && issueCount > 0 && (
                      <span className="px-1.5 py-0.5 rounded-full text-[10px] font-semibold bg-amber-500/20 text-amber-300">
                        {issueCount}
                      </span>
                    )}
                  </button>
                );
              })}
            </nav>
          </div>

          {/* Bottom Utility Nav */}
          <div className="space-y-1 pt-3 border-t border-app-border">
            <button
              onClick={() => setPage('system')}
              className={`w-full px-3 py-2 rounded-md flex items-center gap-2.5 text-xs font-medium transition-colors ${
                page === 'system'
                  ? 'bg-app-accent/15 text-app-text border border-app-accent/25'
                  : 'text-app-muted hover:text-app-text hover:bg-white/[0.04] border border-transparent'
              }`}
            >
              <Sliders className={`w-4 h-4 ${page === 'system' ? 'text-app-accent-hover' : 'text-app-dim'}`} />
              <span>Environment & CLI</span>
            </button>
          </div>
        </aside>

        {/* Generous Primary Canvas */}
        <main className="flex-1 overflow-y-auto bg-app-bg">
          {page === 'overview' && (
            <OverviewView
              stats={stats}
              accounts={accounts}
              repos={repos}
              inspection={inspection}
              showInstaller={showInstaller}
              onNavigate={setPage}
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
            <SystemView activeRepoPath={activeRepoPath} onRefresh={refreshAll} />
          )}
        </main>
      </div>

      {/* Subtle 28px Footer */}
      <footer className="h-7 px-3 bg-app-sidebar border-t border-app-border flex items-center justify-between text-[11px] text-app-dim select-none shrink-0">
        <div className="flex items-center gap-3 min-w-0">
          <span className="font-mono truncate">
            {inspection?.effectiveName ? `${inspection.effectiveName} <${inspection.effectiveEmail}>` : 'Identity unset'}
          </span>
          <span className="flex items-center gap-1">
            {inspection?.credentialHelpers.some((h) => h.includes('gitm credential')) || stats?.credentialHelperActive ? (
              <span className="text-emerald-400 flex items-center gap-1">
                <ShieldCheck className="w-3 h-3" /> !gitm credential
              </span>
            ) : (
              <span className="text-amber-400">!gitm credential off</span>
            )}
          </span>
        </div>

        <button
          onClick={() => setDrawerOpen((v) => !v)}
          className="flex items-center gap-1.5 px-2 py-0.5 rounded hover:bg-white/5 text-app-muted hover:text-app-text transition-colors"
          title="Toggle Activity Log (Ctrl+J)"
        >
          <Terminal className="w-3 h-3" />
          <span>Activity ({logs.length})</span>
        </button>
      </footer>

      <ActivityDrawer
        open={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        logs={logs}
        audits={audits}
      />

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        items={commandItems}
      />
    </div>
  );
}
