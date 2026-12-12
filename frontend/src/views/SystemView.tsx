import { useEffect, useRef, useState } from 'react';
import {
  Copy,
  LogOut,
  Moon,
  RefreshCw,
  Sun,
  Terminal,
} from 'lucide-react';
import {
  getInstallProgress,
  getSystemInfo,
  launchUninstallerAndQuit,
  runInstallation,
} from '../api';
import type { InstallProgress, SystemInfo } from '../api/types';
import { useToast } from '../components/Toast';

interface SystemViewProps {
  theme: 'dark' | 'light';
  onThemeChange: (t: 'dark' | 'light') => void;
  zoomLevel: number;
  onZoomIn: () => void;
  onZoomOut: () => void;
  onZoomReset: () => void;
  onRefresh: () => Promise<void>;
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
  { group: 'Fix Push Errors', cmd: 'gitm rescue move-up', desc: 'Move .git out of a subfolder up to the main project folder' },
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
}: SystemViewProps) {
  const { toast } = useToast();
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [installProg, setInstallProg] = useState<InstallProgress | null>(null);
  const [installing, setInstalling] = useState(false);
  const pollTimerRef = useRef<number | null>(null);

  const loadInfo = async () => {
    const info = await getSystemInfo().catch(() => null);
    setSysInfo(info);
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
