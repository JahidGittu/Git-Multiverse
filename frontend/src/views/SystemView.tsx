import { useEffect, useRef, useState } from 'react';
import {
  CheckCircle2,
  Copy,
  DownloadCloud,
  FileText,
  FolderOpen,
  FolderPlus,
  LogOut,
  Moon,
  Plus,
  RefreshCw,
  Sun,
  Terminal,
  Trash2,
} from 'lucide-react';
import {
  applySelfUpdate,
  checkForUpdates,
  exportSupportBundle,
  getInstallProgress,
  getScanRoots,
  getSystemInfo,
  launchUninstallerAndQuit,
  openExternalURL,
  runInstallation,
  selectDirectory,
  setScanRoots,
} from '../api';
import type { InstallProgress, SupportBundleResult, SystemInfo, UpdateCheckResult } from '../api/types';
import { useToast } from '../components/Toast';

interface SystemViewProps {
  theme: 'dark' | 'light';
  onThemeChange: (t: 'dark' | 'light') => void;
  zoomLevel: number;
  onZoomIn: () => void;
  onZoomOut: () => void;
  onZoomReset: () => void;
  onRefresh: () => Promise<void>;
  activeRepoPath?: string;
  onScanRepos?: () => Promise<void>;
}

const SHELL_SNIPPETS = [
  { name: 'PowerShell ($PROFILE)', code: '(& gitm prompt --install powershell | Out-String) | Invoke-Expression' },
  { name: 'Bash (~/.bashrc)', code: 'eval "$(gitm prompt --install bash)"' },
  { name: 'Zsh (~/.zshrc)', code: 'eval "$(gitm prompt --install zsh)"' },
];

const CLI_REFERENCE = [
  { group: 'Switch & Check', cmd: 'gitm use <account> --global', desc: 'Switch active email, login token & SSH key everywhere' },
  { group: 'Switch & Check', cmd: 'gitm whoami', desc: 'Show which email, token & scope this folder uses' },
  { group: 'Fix Push Errors', cmd: 'gitm rescue', desc: 'Find why a push was blocked and separate repo logins' },
  { group: 'Fix Push Errors', cmd: 'gitm repo move-up', desc: 'Move .git out of a subfolder up to the main project folder' },
  { group: 'Auto-Switch', cmd: 'gitm rule add --dir ~/work --account work', desc: 'Always use the right account inside a specific folder' },
  { group: 'Auto-Switch', cmd: 'gitm clone <url>', desc: 'Clone a project using the matching account automatically' },
  { group: 'Commits & Safety', cmd: 'gitm fix --apply', desc: 'Fix wrong email on commits you have not pushed yet' },
  { group: 'Commits & Safety', cmd: 'gitm hook install --global', desc: 'Block commits automatically when the email does not match' },
  { group: 'Checkup & Backup', cmd: 'gitm doctor', desc: 'Check Git, push logins, SSH keys & saved accounts' },
  { group: 'Checkup & Backup', cmd: 'gitm backup', desc: 'Save a password-protected backup for a new PC' },
];

export default function SystemView({
  theme,
  onThemeChange,
  zoomLevel,
  onZoomIn,
  onZoomOut,
  onZoomReset,
  onRefresh,
  activeRepoPath = '',
  onScanRepos,
}: SystemViewProps) {
  const { toast } = useToast();
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [installProg, setInstallProg] = useState<InstallProgress | null>(null);
  const [installing, setInstalling] = useState(false);
  const [scanRootsList, setScanRootsList] = useState<string[]>([]);
  const [newScanRoot, setNewScanRoot] = useState('');
  const [updateInfo, setUpdateInfo] = useState<UpdateCheckResult | null>(null);
  const [checkingUpdate, setCheckingUpdate] = useState(false);
  const [updatingSelf, setUpdatingSelf] = useState(false);
  const [bundle, setBundle] = useState<SupportBundleResult | null>(null);
  const [exportingBundle, setExportingBundle] = useState(false);
  const pollTimerRef = useRef<number | null>(null);

  const loadInfo = async () => {
    const [info, roots] = await Promise.all([
      getSystemInfo().catch(() => null),
      getScanRoots().catch(() => []),
    ]);
    setSysInfo(info);
    setScanRootsList(Array.isArray(roots) ? roots : []);
  };

  useEffect(() => {
    loadInfo();
    return () => {
      if (pollTimerRef.current !== null) {
        window.clearInterval(pollTimerRef.current);
      }
    };
  }, []);

  const handleInstallCLI = async () => {
    if (installing) return;
    setInstalling(true);
    try {
      await runInstallation('');
      if (pollTimerRef.current !== null) {
        window.clearInterval(pollTimerRef.current);
      }
      pollTimerRef.current = window.setInterval(async () => {
        try {
          const p = await getInstallProgress();
          if (p) {
            setInstallProg(p);
            if (p.done || p.error) {
              if (pollTimerRef.current !== null) {
                window.clearInterval(pollTimerRef.current);
                pollTimerRef.current = null;
              }
              setInstalling(false);
              if (p.error) toast(p.error, 'error');
              else toast('CLI, PATH & shortcuts updated cleanly', 'success');
              await onRefresh();
              await loadInfo();
            }
          }
        } catch (err) {
          if (pollTimerRef.current !== null) {
            window.clearInterval(pollTimerRef.current);
            pollTimerRef.current = null;
          }
          setInstalling(false);
          toast(String(err), 'error');
        }
      }, 300);
    } catch (err) {
      setInstalling(false);
      toast(String(err), 'error');
    }
  };

  const copyCmd = async (cmd: string, label = 'command') => {
    try {
      await navigator.clipboard.writeText(cmd);
      toast(`Copied ${label}: ${cmd}`, 'success');
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">
            Settings, Terminal &amp; <code className="font-mono text-app-accent-soft">gitm</code> CLI
          </h1>
          <p className="text-xs text-app-muted mt-0.5">
            Switch light or dark theme, adjust text size, add <code className="font-mono">gitm</code> to your terminal, and view commands.
          </p>
        </div>
        <button onClick={loadInfo} className="btn-secondary shrink-0">
          <RefreshCw className="w-3.5 h-3.5" /> Refresh Info
        </button>
      </div>

      {/* Appearance & Zoom */}
      <div className="surface p-5">
        <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
          <div className="space-y-2">
            <div className="text-xs font-semibold text-app-text">Color Theme</div>
            <p className="text-[11px] text-app-muted">
              Switch between Dark and Light mode. Saved automatically.
            </p>
            <div className="flex gap-2 pt-1">
              <button
                type="button"
                onClick={() => onThemeChange('dark')}
                className={`flex-1 px-3 py-2 rounded-md border text-xs font-medium flex items-center justify-center gap-2 transition-colors ${
                  theme === 'dark'
                    ? 'bg-app-selected border-app-accent text-app-selected-text'
                    : 'bg-app-input border-app-border-strong text-app-muted hover:text-app-text'
                }`}
              >
                <Moon className="w-3.5 h-3.5" />
                Dark Mode
              </button>
              <button
                type="button"
                onClick={() => onThemeChange('light')}
                className={`flex-1 px-3 py-2 rounded-md border text-xs font-medium flex items-center justify-center gap-2 transition-colors ${
                  theme === 'light'
                    ? 'bg-app-selected border-app-accent text-app-selected-text'
                    : 'bg-app-input border-app-border-strong text-app-muted hover:text-app-text'
                }`}
              >
                <Sun className="w-3.5 h-3.5" />
                Light Mode
              </button>
            </div>
          </div>

          <div className="space-y-2">
            <div className="text-xs font-semibold text-app-text">Text &amp; Window Zoom</div>
            <p className="text-[11px] text-app-muted">
              Use <span className="kbd">Ctrl+=</span> / <span className="kbd">Ctrl+-</span> / <span className="kbd">Ctrl+0</span> or adjust below.
            </p>
            <div className="flex items-center gap-2 pt-1">
              <button type="button" onClick={onZoomOut} className="btn-secondary">
                Smaller (-)
              </button>
              <button type="button" onClick={onZoomReset} className="btn-secondary font-mono min-w-[70px]">
                {Math.round(zoomLevel * 100)}%
              </button>
              <button type="button" onClick={onZoomIn} className="btn-secondary">
                Larger (+)
              </button>
            </div>
          </div>
        </div>
      </div>

      {/* Register CLI + Shell Prompt */}
      <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
        <div className="surface p-5 space-y-3 flex flex-col justify-between">
          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text">
                Add <code className="font-mono">gitm</code> Command to Terminal
              </span>
              {sysInfo && <span className="pill-muted">{sysInfo.os}/{sysInfo.arch}</span>}
            </div>
            <p className="text-xs text-app-muted leading-relaxed">
              Adds <code className="font-mono">gitm</code> so you can run it from any terminal, and repairs desktop shortcuts.
            </p>
          </div>
          <div className="space-y-2">
            <button onClick={handleInstallCLI} disabled={installing} className="btn-primary w-full">
              {installing ? 'Installing CLI...' : 'Install / Repair CLI'}
            </button>
            {installProg && (
              <div className="text-[11px] font-mono text-app-muted truncate">
                {installProg.message} ({installProg.percent}%)
              </div>
            )}
          </div>
        </div>

        <div className="surface lg:col-span-2 divide-y divide-app-border">
          <div className="px-4 py-2.5 text-[11px] font-semibold uppercase tracking-wider text-app-dim">
            Show Active Account in Terminal Prompt (Optional)
          </div>
          {SHELL_SNIPPETS.map((s) => (
            <div key={s.name} className="px-4 py-2.5 flex items-center justify-between gap-3">
              <div className="min-w-0">
                <div className="text-xs font-medium text-app-text">{s.name}</div>
                <code className="text-[11px] font-mono text-app-muted truncate block">{s.code}</code>
              </div>
              <button
                onClick={() => copyCmd(s.code, s.name)}
                className="btn-ghost shrink-0"
              >
                <Copy className="w-3.5 h-3.5" /> Copy
              </button>
            </div>
          ))}
        </div>
      </div>

      {/* Complete Interactive gitm CLI Reference */}
      <div className="surface overflow-hidden">
        <div className="px-4 py-3 border-b border-app-border flex items-center justify-between">
          <div className="flex items-center gap-2 text-xs font-semibold text-app-text">
            <Terminal className="w-4 h-4 text-app-accent-soft" />
            <span>
              <code className="font-mono">gitm</code> Terminal Commands
            </span>
          </div>
          <span className="text-[11px] text-app-dim">Click Copy to run in any terminal</span>
        </div>
        <div className="divide-y divide-app-border">
          {CLI_REFERENCE.map((item) => (
            <div key={item.cmd} className="px-4 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2">
              <div className="min-w-0">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="pill-muted">{item.group}</span>
                  <code className="text-xs font-mono font-medium text-app-text">{item.cmd}</code>
                </div>
                <div className="text-[11px] text-app-muted mt-0.5">{item.desc}</div>
              </div>
              <button onClick={() => copyCmd(item.cmd)} className="btn-ghost py-1 shrink-0">
                <Copy className="w-3 h-3" /> Copy
              </button>
            </div>
          ))}
        </div>
      </div>

      {/* Multi-Drive / Folder Scan Roots */}
      <div className="surface p-5 space-y-3">
        <div className="flex items-center justify-between flex-wrap gap-2">
          <div>
            <div className="text-xs font-semibold text-app-text flex items-center gap-2">
              <FolderPlus className="w-4 h-4 text-app-accent-soft" />
              Project Scan Folders (Multi-Drive Support)
            </div>
            <p className="text-[11px] text-app-muted mt-0.5">
              Defaults to your User Home folder. Add extra drives or directories (such as <code className="font-mono">D:\Projects</code>) so all repos appear in Explorer.
            </p>
          </div>
          <span className="pill-muted">{scanRootsList.length > 0 ? `${scanRootsList.length} custom` : 'Default: ~'}</span>
        </div>

        <div className="flex gap-2">
          <input
            value={newScanRoot}
            onChange={(e) => setNewScanRoot(e.target.value)}
            placeholder="D:\Projects or ~/workspace"
            className="input font-mono flex-1"
          />
          <button
            type="button"
            onClick={async () => {
              const d = await selectDirectory('Add Folder or Drive to Scan');
              if (d) setNewScanRoot(d);
            }}
            className="btn-secondary px-2.5"
            title="Browse folder"
          >
            <FolderOpen className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={async () => {
              const trimmed = newScanRoot.trim();
              if (!trimmed) return;
              const next = Array.from(new Set([...scanRootsList, trimmed]));
              await setScanRoots(next);
              setScanRootsList(next);
              setNewScanRoot('');
              await onScanRepos?.();
              toast(`Added scan root ${trimmed}`, 'success');
            }}
            className="btn-primary shrink-0"
          >
            <Plus className="w-3.5 h-3.5" /> Add Folder
          </button>
        </div>

        {scanRootsList.length > 0 && (
          <div className="divide-y divide-app-border border border-app-border rounded-md bg-app-input/40">
            {scanRootsList.map((r) => (
              <div key={r} className="px-3 py-2 flex items-center justify-between gap-2 text-xs">
                <span className="font-mono text-app-text truncate">{r}</span>
                <button
                  type="button"
                  aria-label={`Remove scan root ${r}`}
                  onClick={async () => {
                    const next = scanRootsList.filter((item) => item !== r);
                    await setScanRoots(next);
                    setScanRootsList(next);
                    await onScanRepos?.();
                  }}
                  className="btn-ghost p-1 text-app-err shrink-0"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Software Updates + Redacted Support Bundle */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div className="surface p-5 space-y-3 flex flex-col justify-between">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <DownloadCloud className="w-4 h-4 text-app-accent-soft" />
                Software Updates
              </span>
              {updateInfo && (
                <span className={updateInfo.updateAvailable ? 'pill-accent' : 'pill-ok'}>
                  {updateInfo.updateAvailable ? `v${updateInfo.latestVersion} available` : 'Up to date'}
                </span>
              )}
            </div>
            <p className="text-[11px] text-app-muted leading-relaxed">
              Check GitHub Releases for newer GitMultiverse releases with SHA-256 verification.
            </p>
            {updateInfo && !updateInfo.updateAvailable && (
              <div className="text-[11px] text-app-ok flex items-center gap-1.5 pt-1">
                <CheckCircle2 className="w-3.5 h-3.5" />
                Running latest release (v{updateInfo.currentVersion})
              </div>
            )}
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              disabled={checkingUpdate}
              onClick={async () => {
                setCheckingUpdate(true);
                try {
                  const res = await checkForUpdates();
                  setUpdateInfo(res);
                  toast(
                    res.updateAvailable
                      ? `Update available: v${res.latestVersion}`
                      : `Up to date (v${res.currentVersion})`,
                    res.updateAvailable ? 'info' : 'success'
                  );
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setCheckingUpdate(false);
                }
              }}
              className="btn-secondary"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${checkingUpdate ? 'animate-spin' : ''}`} />
              {checkingUpdate ? 'Checking...' : 'Check for Updates'}
            </button>
            {updateInfo?.updateAvailable && (
              <button
                type="button"
                disabled={updatingSelf}
                onClick={async () => {
                  setUpdatingSelf(true);
                  try {
                    const res = await applySelfUpdate();
                    toast(res.message, 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                    if (updateInfo.releaseUrl) {
                      openExternalURL(updateInfo.releaseUrl).catch(() => {});
                    }
                  } finally {
                    setUpdatingSelf(false);
                  }
                }}
                className="btn-primary"
              >
                {updatingSelf ? 'Installing Update...' : `Install v${updateInfo.latestVersion}`}
              </button>
            )}
          </div>
        </div>

        <div className="surface p-5 space-y-3 flex flex-col justify-between">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text flex items-center gap-2">
                <FileText className="w-4 h-4 text-app-accent-soft" />
                Redacted Support Diagnostics
              </span>
              <span className="pill-ok">Secrets stripped</span>
            </div>
            <p className="text-[11px] text-app-muted leading-relaxed">
              Generate a clean system and Git health summary with tokens, credentials, and home usernames redacted for bug reports.
            </p>
          </div>
          <div className="space-y-2">
            <div className="flex flex-wrap gap-2">
              <button
                type="button"
                disabled={exportingBundle}
                onClick={async () => {
                  setExportingBundle(true);
                  try {
                    const res = await exportSupportBundle(activeRepoPath);
                    setBundle(res);
                    await navigator.clipboard.writeText(res.summaryText).catch(() => {});
                    toast('Copied redacted diagnostic report to clipboard', 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setExportingBundle(false);
                  }
                }}
                className="btn-secondary"
              >
                <Copy className="w-3.5 h-3.5" />
                {exportingBundle ? 'Generating...' : 'Copy Diagnostic Report'}
              </button>
            </div>
            {bundle && (
              <pre className="p-2.5 rounded bg-app-input border border-app-border font-mono text-[10px] text-app-muted max-h-28 overflow-y-auto whitespace-pre-wrap select-text">
                {bundle.summaryText}
              </pre>
            )}
          </div>
        </div>
      </div>

      {/* System Info + Uninstaller */}
      <div className="surface p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <div className="text-xs font-semibold text-app-text">Uninstall GitMultiverse</div>
          <p className="text-xs text-app-muted">
            {sysInfo
              ? `Version v${sysInfo.appVersion} · ${sysInfo.gitVersion} · Settings folder: ${sysInfo.configPath}`
              : 'Opens the Uninstaller to cleanly remove the app, shortcuts, and helpers without touching your projects.'}
          </p>
        </div>
        <button
          onClick={async () => {
            try {
              await launchUninstallerAndQuit();
            } catch (e) {
              toast(String(e), 'error');
            }
          }}
          className="btn-secondary shrink-0"
        >
          <LogOut className="w-3.5 h-3.5" /> Launch Uninstaller
        </button>
      </div>
    </div>
  );
}
