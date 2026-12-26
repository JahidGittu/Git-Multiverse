import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowDown,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FileText,
  FolderOpen,
  KeyRound,
  Minus,
  Plus,
  RefreshCw,
  ShieldCheck,
  Star,
  Trash2,
  UserPlus,
  X,
} from 'lucide-react';
import {
  discoverSetupAccounts,
  getDefaultInstallDir,
  getInstallProgress,
  getTelemetrySettings,
  isWailsRuntime,
  launchInstalledAppAndQuit,
  reportDesktopError,
  runInstallationConfigured,
  saveTelemetrySettings,
  selectDirectory,
  windowClose,
  windowMinimize,
} from '../api';
import type { Account, InstallProgress, SetupAccountSelection } from '../api/types';
import { useToast } from '../components/Toast';
import BrandMark from '../components/BrandMark';

interface SetupWizardViewProps {
  onEnterWorkbench: () => void;
}

type WizardStep = 1 | 2 | 3 | 4;

const SOURCE_LABELS: Record<string, string> = {
  'global-git': 'Global Git',
  'git-include': 'IncludeIf',
  'local-repo': 'Local Repo',
  'ssh-key': 'SSH Key',
  'git-credentials': 'Git Creds',
  'github-cli': 'GitHub CLI',
  'os-credential': 'OS Cred',
  'saved-vault': 'Saved',
  manual: 'Manual',
};

const MIT_LICENSE_TEXT = `MIT License

Copyright (c) 2026 GitMultiverse

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.`;

function toSelection(acc: Account): SetupAccountSelection {
  const srcRaw =
    acc.settings && typeof acc.settings.source === 'string' ? acc.settings.source : 'global-git';
  return {
    name: acc.name || acc.username || 'git-account',
    displayName: acc.display_name || acc.name || acc.username,
    username: acc.username || acc.name,
    email: acc.email,
    provider: acc.provider || 'github',
    accountType: acc.account_type || 'personal',
    source: srcRaw,
    isDefault: Boolean(acc.is_default),
    selected: true,
  };
}

export default function SetupWizardView({ onEnterWorkbench }: SetupWizardViewProps) {
  const { toast } = useToast();
  const wails = isWailsRuntime();

  const [step, setStep] = useState<WizardStep>(1);
  const [hasScrolledToBottom, setHasScrolledToBottom] = useState(false);
  const [scrollPercent, setScrollPercent] = useState(0);
  const [licenseAccepted, setLicenseAccepted] = useState(false);

  const [accounts, setAccounts] = useState<SetupAccountSelection[]>([]);
  const [scanning, setScanning] = useState(false);
  const [targetDir, setTargetDir] = useState('');
  const [enableCredIsolation, setEnableCredIsolation] = useState(true);
  const [enableCommitGuard, setEnableCommitGuard] = useState(true);
  const [enableTelemetryOptIn, setEnableTelemetryOptIn] = useState(false);
  const [showAdvancedConfig, setShowAdvancedConfig] = useState(false);

  const [showAddForm, setShowAddForm] = useState(false);
  const [manualName, setManualName] = useState('');
  const [manualEmail, setManualEmail] = useState('');
  const [manualUsername, setManualUsername] = useState('');
  const [manualProvider, setManualProvider] = useState('github');
  const [manualToken, setManualToken] = useState('');

  const [progress, setProgress] = useState<InstallProgress>({
    step: 0,
    totalSteps: 10,
    message: 'Preparing to install...',
    percent: 0,
    done: false,
    error: '',
  });
  const [logs, setLogs] = useState<string[]>([]);
  const [launchOnFinish, setLaunchOnFinish] = useState(true);
  const [finishing, setFinishing] = useState(false);

  const hasScannedRef = useRef(false);
  const pollTimerRef = useRef<number | null>(null);
  const logBoxRef = useRef<HTMLDivElement | null>(null);
  const termsScrollRef = useRef<HTMLDivElement | null>(null);

  const stopPolling = () => {
    if (pollTimerRef.current !== null) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = null;
    }
  };

  const evaluateTermsScroll = useCallback(() => {
    const el = termsScrollRef.current;
    if (!el) return;
    const maxScroll = el.scrollHeight - el.clientHeight;
    if (maxScroll <= 6) {
      setScrollPercent(100);
      setHasScrolledToBottom(true);
      return;
    }
    const pct = Math.min(100, Math.max(0, Math.round((el.scrollTop / maxScroll) * 100)));
    setScrollPercent((prev) => Math.max(prev, pct));
    if (el.scrollTop + el.clientHeight >= el.scrollHeight - 10) {
      setScrollPercent(100);
      setHasScrolledToBottom(true);
    }
  }, []);

  useEffect(() => {
    if (step !== 1) return;
    const el = termsScrollRef.current;
    if (!el) return;
    const raf = window.requestAnimationFrame(() => evaluateTermsScroll());
    const ro =
      typeof ResizeObserver !== 'undefined'
        ? new ResizeObserver(() => evaluateTermsScroll())
        : null;
    ro?.observe(el);
    return () => {
      window.cancelAnimationFrame(raf);
      ro?.disconnect();
    };
  }, [step, evaluateTermsScroll]);

  const scanIdentities = async () => {
    setScanning(true);
    try {
      const found = await discoverSetupAccounts();
      const mapped = (found || []).map(toSelection);
      if (mapped.length > 0 && !mapped.some((a) => a.isDefault)) {
        mapped[0].isDefault = true;
      }
      setAccounts(mapped);
    } catch (err) {
      toast(`Account scan notice: ${String(err)}`, 'error');
    } finally {
      setScanning(false);
    }
  };

  useEffect(() => {
    getDefaultInstallDir()
      .then((dir) => {
        if (dir) setTargetDir(dir);
      })
      .catch(() => {});

    return () => stopPolling();
  }, []);

  // Defer local credential & Git identity discovery until the user reviews & accepts terms.
  useEffect(() => {
    if (step === 2 && !hasScannedRef.current) {
      hasScannedRef.current = true;
      scanIdentities();
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [step]);

  useEffect(() => {
    if (logBoxRef.current) {
      logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
    }
  }, [logs]);

  const selectedCount = useMemo(() => accounts.filter((a) => a.selected).length, [accounts]);
  const isInstallingActively = step === 3 && !progress.error && !progress.done;

  const toggleSelected = (idx: number) => {
    setAccounts((prev) =>
      prev.map((item, i) => (i === idx ? { ...item, selected: !item.selected } : item))
    );
  };

  const markDefault = (idx: number) => {
    setAccounts((prev) =>
      prev.map((item, i) => ({
        ...item,
        isDefault: i === idx,
        selected: i === idx ? true : item.selected,
      }))
    );
  };

  const handleAddManual = () => {
    const email = manualEmail.trim();
    const username = manualUsername.trim() || manualName.trim();
    const name = manualName.trim() || username;
    const token = manualToken.trim();
    if (!email || !email.includes('@')) {
      toast('Enter a valid email address.', 'error');
      return;
    }
    if (!username) {
      toast('Enter a username or handle.', 'error');
      return;
    }
    if (accounts.some((a) => a.email.toLowerCase() === email.toLowerCase())) {
      toast('That email is already listed.', 'info');
      return;
    }
    setAccounts((prev) => [
      ...prev,
      {
        name: `${manualProvider}-${username}`,
        displayName: name,
        username,
        email,
        provider: manualProvider,
        accountType: 'personal',
        source: 'manual',
        token: token || undefined,
        isDefault: prev.length === 0,
        selected: true,
      },
    ]);
    setManualName('');
    setManualEmail('');
    setManualUsername('');
    setManualToken('');
    setShowAddForm(false);
  };

  const handleBrowseDir = async () => {
    try {
      const picked = await selectDirectory('Select Destination Folder');
      if (picked) setTargetDir(picked);
    } catch (err) {
      toast(String(err), 'error');
    }
  };

  const startInstall = async () => {
    stopPolling();
    setStep(3);
    setProgress({
      step: 1,
      totalSteps: 10,
      message: 'Starting GitMultiverse installation...',
      percent: 4,
      done: false,
      error: '',
    });
    setLogs(['Preparing installation environment...']);

    try {
      await runInstallationConfigured(targetDir, accounts, enableCredIsolation, enableCommitGuard, true);
    } catch (err) {
      const msg = String(err);
      if (enableTelemetryOptIn) {
        void reportDesktopError(
          'installer',
          'setup/start',
          'INSTALLER_START_FAILED',
          msg,
          '',
          true
        ).catch(() => {});
      }
      setProgress((p) => ({ ...p, error: msg, message: 'Installation failed to start' }));
      setLogs((prev) => [...prev, `[ERROR] ${msg}`]);
      return;
    }

    const curTel = await getTelemetrySettings().catch(() => null);
    await saveTelemetrySettings({
      enabled: enableTelemetryOptIn,
      endpoint: curTel?.endpoint || '',
      environment: curTel?.environment || 'production',
      captureCli: enableTelemetryOptIn,
      captureDesktop: enableTelemetryOptIn,
      capturePanics: enableTelemetryOptIn,
      captureBreadcrumbs: enableTelemetryOptIn,
    }).catch(() => {});

    pollTimerRef.current = window.setInterval(async () => {
      try {
        for (let i = 0; i < 6; i += 1) {
          const update = await getInstallProgress();
          if (!update) break;
          setProgress(update);
          setLogs((prev) =>
            prev[prev.length - 1] === update.message ? prev : [...prev, update.message]
          );
          if (update.error) {
            if (enableTelemetryOptIn) {
              void reportDesktopError(
                'installer',
                `setup/step-${update.step}`,
                'INSTALLER_STEP_FAILED',
                update.error,
                '',
                true
              ).catch(() => {});
            }
            stopPolling();
            return;
          }
          if (update.done) {
            stopPolling();
            setStep(4);
            return;
          }
        }
      } catch (err) {
        stopPolling();
        setProgress((p) => ({ ...p, error: String(err) }));
      }
    }, 150);
  };

  const handleNext = () => {
    if (step === 1 && hasScrolledToBottom && licenseAccepted) {
      setStep(2);
      return;
    }
    if (step === 2 && !scanning && targetDir.trim()) {
      startInstall();
    }
  };

  const handleBack = () => {
    if (step === 2) setStep(1);
    else if (step === 3 && progress.error) setStep(2);
  };

  const handleCancel = () => {
    if (isInstallingActively) return;
    if (wails) windowClose();
    else toast('Setup cancelled in preview mode.', 'info');
  };

  const handleFinish = async () => {
    setFinishing(true);
    try {
      if (!launchOnFinish) {
        if (wails) windowClose();
        else onEnterWorkbench();
        return;
      }
      const switchedInPlace = await launchInstalledAppAndQuit(targetDir);
      if (switchedInPlace) {
        onEnterWorkbench();
      }
    } catch (err) {
      toast(String(err), 'error');
      setFinishing(false);
    }
  };

  const wizardSteps: { id: WizardStep; title: string }[] = [
    { id: 1, title: 'License & Policy' },
    { id: 2, title: 'Install & Accounts' },
    { id: 3, title: 'Installing Files' },
    { id: 4, title: 'Ready to Launch' },
  ];

  const btnSecondary =
    'min-w-[82px] h-[32px] px-3.5 inline-flex items-center justify-center rounded-lg border border-[#CBD5E1] bg-white text-[12px] font-medium text-[#1E293B] hover:bg-[#F8FAFC] hover:border-[#94A3B8] active:bg-[#F1F5F9] disabled:opacity-45 disabled:pointer-events-none cursor-pointer transition-colors';
  const btnPrimary =
    'min-w-[96px] h-[32px] px-4 inline-flex items-center justify-center rounded-lg border border-[#435EE0] bg-[#526FF0] text-[12px] font-semibold text-white hover:bg-[#435EE0] active:bg-[#3A52CC] shadow-xs disabled:bg-[#E2E8F0] disabled:border-[#CBD5E1] disabled:text-[#94A3B8] disabled:shadow-none disabled:pointer-events-none cursor-pointer transition-colors';
  const flatInput =
    'w-full rounded-lg border border-[#CBD5E1] bg-white px-2.5 py-1.5 text-[12px] text-[#0F172A] placeholder:text-[#94A3B8] focus:border-[#526FF0] focus:ring-2 focus:ring-[#526FF0]/15 focus:outline-none transition';

  const footerHint =
    step === 1
      ? !hasScrolledToBottom
        ? 'Scroll to the bottom of the agreement above to unlock Agree & Continue.'
        : !licenseAccepted
        ? 'Check the agreement box to enable installation.'
        : 'Terms reviewed. Click Agree & Continue to scan Git accounts.'
      : step === 2
      ? `${selectedCount} ${selectedCount === 1 ? 'account' : 'accounts'} selected · Telemetry ${
          enableTelemetryOptIn ? 'opt-in enabled' : 'off'
        }`
      : step === 3
      ? progress.error
        ? 'Installation encountered an error.'
        : 'Installing desktop workbench and CLI binaries...'
      : 'Setup complete.';

  return (
    <div className="h-screen w-screen flex flex-col bg-[#F5F7FA] text-[#0F172A] select-none overflow-hidden rounded-[8px] border border-[#DCE3EC]">
      {/* Modern Frameless Light Titlebar */}
      <header className="h-[34px] shrink-0 bg-white border-b border-[#E6EAF0] pl-3.5 pr-0 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <BrandMark className="w-4 h-4 shrink-0" />
          <span className="text-[12px] font-semibold text-[#0F172A] truncate">
            Setup · GitMultiverse
          </span>
          <span className="text-[10.5px] font-medium px-2 py-0.5 rounded-full bg-[#EEF2FF] text-[#4338CA] shrink-0">
            Step {step} of 4
          </span>
        </div>

        {wails && (
          <div className="flex items-stretch h-full wails-no-drag">
            <button
              type="button"
              onClick={() => windowMinimize()}
              className="w-10 flex items-center justify-center text-[#475569] hover:bg-[#F1F5F9] hover:text-[#0F172A] transition-colors"
              title="Minimize"
            >
              <Minus className="w-3.5 h-3.5" />
            </button>
            <button
              type="button"
              disabled={isInstallingActively}
              onClick={handleCancel}
              className="w-10 flex items-center justify-center text-[#475569] hover:bg-[#DC2626] hover:text-white disabled:opacity-40 transition-colors"
              title="Close"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        )}
      </header>

      {/* Main Split Workspace */}
      <main className="flex-1 min-h-0 flex overflow-hidden">
        {/* Sleek Dark Navy Progress Rail matching Workbench */}
        <aside className="hidden sm:flex w-[188px] shrink-0 bg-[#171D2A] border-r border-[#242D3F] p-4 flex-col justify-between text-white">
          <div className="space-y-5">
            <div className="flex items-center gap-2.5">
              <BrandMark className="w-8 h-8 shrink-0" />
              <div className="min-w-0">
                <div className="text-[13px] font-bold tracking-tight text-white leading-tight truncate">
                  GitMultiverse
                </div>
                <div className="text-[10px] text-slate-400 font-medium">Version 3.0.6</div>
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="text-[9.5px] font-bold uppercase tracking-wider text-slate-400 px-1 mb-2">
                Setup Progress
              </div>
              {wizardSteps.map((ws) => {
                const isDone = step > ws.id || (step === 4 && ws.id === 4);
                const isCurrent = step === ws.id && !(step === 4 && ws.id === 4);
                return (
                  <div
                    key={ws.id}
                    className={`flex items-center gap-2.5 px-2.5 py-2 rounded-lg text-[11.5px] transition-colors ${
                      isCurrent
                        ? 'bg-[#526FF0]/20 text-white font-semibold border border-[#526FF0]/45'
                        : isDone
                        ? 'text-emerald-300 font-medium'
                        : 'text-slate-400'
                    }`}
                  >
                    <span
                      className={`w-5 h-5 rounded-full flex items-center justify-center text-[10px] font-bold shrink-0 ${
                        isCurrent
                          ? 'bg-[#526FF0] text-white'
                          : isDone
                          ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-400/40'
                          : 'bg-[#222B3D] text-slate-400'
                      }`}
                    >
                      {isDone ? <Check className="w-3 h-3" /> : ws.id}
                    </span>
                    <span className="truncate">{ws.title}</span>
                  </div>
                );
              })}
            </div>
          </div>

          <div className="rounded-lg bg-[#1F2738] border border-[#2D384F] p-2.5 space-y-1 text-[10.5px]">
            <div className="flex items-center gap-1.5 font-semibold text-slate-200">
              <ShieldCheck className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
              <span>Local-first by default</span>
            </div>
            <p className="text-slate-400 leading-relaxed text-[10px]">
              Keys, PAT tokens &amp; encrypted <code className="font-mono text-slate-300">.env</code>{' '}
              vaults stay strictly on your machine.
            </p>
          </div>
        </aside>

        {/* Right Content Canvas */}
        <section className="flex-1 min-w-0 min-h-0 flex flex-col bg-[#F5F7FA] overflow-hidden">
          {/* STEP 1: MODERN PLAY-STORE-STYLE SCROLL-TO-UNLOCK LICENSE & POLICY */}
          {step === 1 && (
            <div className="flex-1 min-h-0 flex flex-col px-5 py-4 gap-3 overflow-hidden">
              <div className="shrink-0">
                <div className="text-[10.5px] font-semibold text-[#526FF0] uppercase tracking-wider">
                  Step 1 of 4 · License &amp; Data Policy
                </div>
                <h1 className="text-[17px] font-bold text-[#0F172A] leading-snug mt-0.5">
                  Review License &amp; Diagnostics Terms
                </h1>
                <p className="text-[12px] text-[#475569] mt-0.5">
                  Please read to the bottom of the agreement below before accepting.
                </p>
              </div>

              {/* Play-Store-Style Scrollable Agreement Card */}
              <div className="flex-1 min-h-0 flex flex-col bg-white rounded-xl border border-[#DCE3EC] shadow-xs overflow-hidden">
                <div className="px-3.5 py-2 bg-[#F8FAFC] border-b border-[#E6EAF0] flex items-center justify-between gap-2 shrink-0">
                  <div className="flex items-center gap-1.5 min-w-0 text-[11.5px] font-semibold text-[#1E293B]">
                    <FileText className="w-3.5 h-3.5 text-[#526FF0] shrink-0" />
                    <span className="truncate">
                      MIT Open-Source License, Privacy &amp; Diagnostics Policy
                    </span>
                  </div>
                  <span
                    data-testid="setup-scroll-status"
                    className={`inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10.5px] font-semibold border shrink-0 transition-colors ${
                      hasScrolledToBottom
                        ? 'bg-[#ECFDF5] text-[#047857] border-[#A7F3D0]'
                        : 'bg-[#EEF2FF] text-[#4338CA] border-[#C7D2FE]'
                    }`}
                  >
                    {hasScrolledToBottom ? (
                      <>
                        <CheckCircle2 className="w-3 h-3" />
                        <span>Reviewed · Ready to agree</span>
                      </>
                    ) : (
                      <>
                        <ArrowDown className="w-3 h-3" />
                        <span>Scroll to bottom ({scrollPercent}%)</span>
                      </>
                    )}
                  </span>
                </div>

                <div
                  ref={termsScrollRef}
                  data-testid="setup-terms-scrollbox"
                  onScroll={evaluateTermsScroll}
                  className="flex-1 min-h-0 overflow-y-auto px-4 py-3 space-y-3.5 text-[11.5px] leading-[1.6] text-[#334155] select-text"
                >
                  <div>
                    <h2 className="text-[12px] font-bold text-[#0F172A] mb-1">
                      1. Local-First Security &amp; Zero-Secret Guarantee
                    </h2>
                    <p>
                      GitMultiverse runs locally on your computer to isolate Git author identities,
                      HTTPS credentials, SSH keys, and workspace secrets across personal, freelance,
                      and client projects:
                    </p>
                    <ul className="list-disc pl-4 mt-1.5 space-y-1 text-[#475569]">
                      <li>
                        Your <code className="font-mono text-[#0F172A]">.env</code> secrets, Git
                        tokens (PATs), SSH private keys, commit diffs, and source files remain on
                        your local machine and are encrypted locally with <code className="font-mono text-[#0F172A]">age</code> / OS secret storage.
                      </li>
                      <li>
                        Setup discovers existing Git configs only after you proceed to Step 2 and
                        only configures accounts you keep selected.
                      </li>
                      <li>
                        GitMultiverse can be uninstalled cleanly anytime, restoring managed Git config
                        keys without touching your repositories or SSH keys.
                      </li>
                    </ul>
                  </div>

                  <div>
                    <h2 className="text-[12px] font-bold text-[#0F172A] mb-1">
                      2. Enterprise Bug, Crash &amp; Error Diagnostics Policy (Opt-In Only)
                    </h2>
                    <p>
                      To help detect installation failures, Windows UI clipping, account-import bugs,
                      or <code className="font-mono text-[#0F172A]">gitm</code> CLI errors across
                      different devices, GitMultiverse includes an optional diagnostic telemetry
                      system controlled exclusively by your permission:
                    </p>
                    <ul className="list-disc pl-4 mt-1.5 space-y-1 text-[#475569]">
                      <li>
                        <strong>Off unless opted in:</strong> If left unchecked below, zero diagnostic
                        events leave your PC.
                      </li>
                      <li>
                        <strong>What is captured when enabled:</strong> App version, OS/architecture,
                        error code, redacted stack trace, failing CLI subcommand or UI screen name,
                        and recent sanitized navigation breadcrumbs (clicks/views — never typed
                        keystrokes or form contents).
                      </li>
                      <li>
                        <strong>Automatic secret redaction:</strong> Bearer tokens, GitHub/GitLab
                        PATs, private keys, email addresses, passwords, and OS home/username paths are
                        replaced with <code className="font-mono text-[#0F172A]">[REDACTED]</code>{' '}
                        before queuing or transmission.
                      </li>
                      <li>
                        <strong>Full transparency &amp; control:</strong> You can inspect sample
                        payloads, flush or clear queued reports, or disable telemetry anytime under{' '}
                        <strong>Settings &amp; Health &rarr; Security &amp; Guards</strong>.
                      </li>
                    </ul>
                  </div>

                  <div>
                    <h2 className="text-[12px] font-bold text-[#0F172A] mb-1">
                      3. MIT Open-Source Software License
                    </h2>
                    <pre className="bg-[#F8FAFC] border border-[#E2E8F0] rounded-lg p-3 font-mono text-[10px] leading-relaxed text-[#475569] whitespace-pre-wrap">
                      {MIT_LICENSE_TEXT}
                    </pre>
                  </div>

                  <div className="pt-1 pb-0.5 border-t border-[#E6EAF0] text-center text-[10.5px] font-medium text-[#64748B]">
                    &mdash; End of GitMultiverse License &amp; Policy Agreement &mdash;
                  </div>
                </div>

                {/* Live Scroll Progress Bar */}
                <div className="h-[3px] w-full bg-[#E2E8F0] shrink-0">
                  <div
                    className={`h-full transition-all duration-150 ${
                      hasScrolledToBottom ? 'bg-[#10B981]' : 'bg-[#526FF0]'
                    }`}
                    style={{ width: `${Math.max(4, scrollPercent)}%` }}
                  />
                </div>
              </div>

              {/* License Acceptance + Optional Bug Reporting Opt-In */}
              <div className="shrink-0 space-y-2">
                <label
                  htmlFor="setup-accept-terms"
                  className={`flex items-start gap-2.5 rounded-xl border px-3.5 py-2 transition-all ${
                    !hasScrolledToBottom
                      ? 'bg-[#F1F5F9] border-[#DCE3EC] opacity-65 cursor-not-allowed'
                      : licenseAccepted
                      ? 'bg-[#EEF2FF]/60 border-[#526FF0] cursor-pointer'
                      : 'bg-white border-[#CBD5E1] hover:border-[#526FF0] cursor-pointer'
                  }`}
                >
                  <input
                    id="setup-accept-terms"
                    type="checkbox"
                    disabled={!hasScrolledToBottom}
                    checked={licenseAccepted}
                    onChange={(e) => setLicenseAccepted(e.target.checked)}
                    className="w-4 h-4 mt-0.5 accent-[#526FF0] cursor-pointer disabled:cursor-not-allowed shrink-0"
                  />
                  <div className="min-w-0">
                    <div className="text-[12px] font-semibold text-[#0F172A]">
                      I have read and agree to the MIT License and Privacy Policy
                    </div>
                    <div className="text-[10.5px] text-[#64748B]">
                      {hasScrolledToBottom
                        ? 'Terms reviewed. Check above to unlock Agree & Continue.'
                        : 'Scroll to the bottom of the agreement box above to enable acceptance.'}
                    </div>
                  </div>
                </label>

                <label
                  htmlFor="setup-telemetry-optin-step1"
                  className={`flex items-start gap-2.5 rounded-xl border px-3.5 py-2 transition-all ${
                    !hasScrolledToBottom
                      ? 'bg-[#F8FAFC] border-[#E2E8F0] opacity-65 cursor-not-allowed'
                      : enableTelemetryOptIn
                      ? 'bg-[#ECFDF5]/60 border-[#10B981] cursor-pointer'
                      : 'bg-white border-[#DCE3EC] hover:border-[#94A3B8] cursor-pointer'
                  }`}
                >
                  <input
                    id="setup-telemetry-optin-step1"
                    type="checkbox"
                    disabled={!hasScrolledToBottom}
                    checked={enableTelemetryOptIn}
                    onChange={(e) => setEnableTelemetryOptIn(e.target.checked)}
                    className="w-4 h-4 mt-0.5 accent-[#526FF0] cursor-pointer disabled:cursor-not-allowed shrink-0"
                  />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5 flex-wrap">
                      <span className="text-[11.5px] font-semibold text-[#0F172A]">
                        Send secret-free bug, crash &amp; UI error reports
                      </span>
                      <span className="text-[9.5px] font-semibold px-1.5 py-0.5 rounded-full bg-[#EEF2FF] text-[#4338CA] border border-[#C7D2FE]">
                        Optional · Recommended
                      </span>
                    </div>
                    <div className="text-[10.5px] text-[#64748B] leading-snug mt-0.5">
                      Helps us fix install, Git auth, and layout issues faster. Never collects{' '}
                      <code className="font-mono">.env</code> values, tokens, emails, or file paths.
                    </div>
                  </div>
                </label>
              </div>
            </div>
          )}

          {/* STEP 2: DESTINATION & ACCOUNTS */}
          {step === 2 && (
            <div className="flex-1 min-h-0 flex flex-col px-5 py-4 gap-3 overflow-y-auto">
              <div>
                <div className="text-[10.5px] font-semibold text-[#526FF0] uppercase tracking-wider">
                  Step 2 of 4 · Install Folder &amp; Identities
                </div>
                <h1 className="text-[17px] font-bold text-[#0F172A] leading-snug mt-0.5">
                  Configure Location &amp; Git Accounts
                </h1>
              </div>

              <div className="bg-white rounded-xl border border-[#DCE3EC] p-3 space-y-1.5">
                <label
                  htmlFor="setup-install-dir"
                  className="block text-[11.5px] font-semibold text-[#1E293B]"
                >
                  Destination Folder
                </label>
                <div className="flex items-center gap-2">
                  <input
                    id="setup-install-dir"
                    className={`${flatInput} font-mono text-[11px] flex-1`}
                    value={targetDir}
                    onChange={(e) => setTargetDir(e.target.value)}
                    placeholder="Select destination directory..."
                  />
                  <button
                    type="button"
                    onClick={handleBrowseDir}
                    className={`${btnSecondary} shrink-0 gap-1.5`}
                  >
                    <FolderOpen className="w-3.5 h-3.5 text-[#475569]" />
                    <span>Browse...</span>
                  </button>
                </div>
              </div>

              <div className="bg-white rounded-xl border border-[#DCE3EC] p-3 flex flex-col gap-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11.5px] font-semibold text-[#1E293B]">
                    {scanning
                      ? 'Searching this PC for saved Git accounts...'
                      : `Detected Git accounts (${selectedCount} of ${accounts.length} selected)`}
                  </span>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      type="button"
                      onClick={scanIdentities}
                      disabled={scanning}
                      className="h-[26px] px-2.5 rounded-lg border border-[#CBD5E1] bg-[#F8FAFC] text-[11px] font-medium text-[#1E293B] hover:border-[#526FF0] hover:text-[#435EE0] inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                    >
                      <RefreshCw className={`w-3 h-3 ${scanning ? 'animate-spin' : ''}`} />
                      <span>Re-scan</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => setShowAddForm((v) => !v)}
                      className="h-[26px] px-2.5 rounded-lg border border-[#CBD5E1] bg-[#F8FAFC] text-[11px] font-medium text-[#1E293B] hover:border-[#526FF0] hover:text-[#435EE0] inline-flex items-center gap-1 cursor-pointer"
                    >
                      <UserPlus className="w-3 h-3" />
                      <span>Add Account</span>
                    </button>
                  </div>
                </div>

                {showAddForm && (
                  <div className="bg-[#F8FAFC] border border-[#DCE3EC] rounded-lg p-2.5 space-y-1.5">
                    <div className="grid grid-cols-12 gap-1.5">
                      <input
                        className={`${flatInput} col-span-4`}
                        placeholder="Username *"
                        value={manualUsername}
                        onChange={(e) => setManualUsername(e.target.value)}
                      />
                      <input
                        className={`${flatInput} col-span-5`}
                        placeholder="Commit Email *"
                        value={manualEmail}
                        onChange={(e) => setManualEmail(e.target.value)}
                      />
                      <select
                        aria-label="Git Provider"
                        className={`${flatInput} col-span-3 cursor-pointer`}
                        value={manualProvider}
                        onChange={(e) => setManualProvider(e.target.value)}
                      >
                        <option value="github">GitHub</option>
                        <option value="gitlab">GitLab</option>
                        <option value="bitbucket">Bitbucket</option>
                        <option value="custom">Custom</option>
                      </select>
                    </div>
                    <div className="grid grid-cols-12 gap-1.5 items-center">
                      <input
                        className={`${flatInput} col-span-4`}
                        placeholder="Display Name (optional)"
                        value={manualName}
                        onChange={(e) => setManualName(e.target.value)}
                      />
                      <input
                        type="password"
                        className={`${flatInput} col-span-5 font-mono text-[11px]`}
                        placeholder="PAT Token (optional)"
                        value={manualToken}
                        onChange={(e) => setManualToken(e.target.value)}
                      />
                      <div className="col-span-3 flex items-center justify-end gap-1">
                        <button
                          type="button"
                          onClick={() => setShowAddForm(false)}
                          className="h-[28px] px-2 rounded-lg border border-[#CBD5E1] bg-white text-[11px] cursor-pointer hover:bg-[#F8FAFC]"
                        >
                          Cancel
                        </button>
                        <button
                          type="button"
                          onClick={handleAddManual}
                          className="h-[28px] px-2.5 rounded-lg bg-[#526FF0] text-white text-[11px] font-semibold inline-flex items-center gap-1 cursor-pointer hover:bg-[#435EE0]"
                        >
                          <Plus className="w-3 h-3" />
                          <span>Add</span>
                        </button>
                      </div>
                    </div>
                  </div>
                )}

                <div className="rounded-lg border border-[#E2E8F0] overflow-y-auto divide-y divide-[#F1F5F9] min-h-[155px] max-h-[190px]">
                  {scanning ? (
                    <div className="h-[155px] flex items-center justify-center text-[11.5px] text-[#64748B]">
                      Discovering existing Git identities...
                    </div>
                  ) : accounts.length === 0 ? (
                    <div className="h-[155px] flex flex-col items-center justify-center px-6 text-center text-[11.5px] text-[#64748B] gap-1">
                      <div>No local Git identities found yet.</div>
                      <div>
                        Click <strong>Add Account</strong> above or configure accounts after setup.
                      </div>
                    </div>
                  ) : (
                    accounts.map((acc, idx) => (
                      <div
                        key={`${acc.email}-${idx}`}
                        className={`px-3 py-2 flex items-center justify-between gap-2 ${
                          acc.selected ? 'bg-white' : 'bg-[#F8FAFC] text-[#94A3B8]'
                        }`}
                      >
                        <label className="flex items-center gap-2 min-w-0 flex-1 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={acc.selected}
                            onChange={() => toggleSelected(idx)}
                            className="w-3.5 h-3.5 accent-[#526FF0] cursor-pointer shrink-0"
                          />
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-1.5 text-[12px] truncate">
                              <span className="font-semibold text-[#0F172A] truncate">
                                {acc.displayName || acc.username}
                              </span>
                              <span className="font-mono text-[11px] text-[#64748B] truncate">
                                &lt;{acc.email}&gt;
                              </span>
                            </div>
                          </div>
                        </label>

                        <div className="flex items-center gap-2 shrink-0 text-[11px]">
                          {acc.token && (
                            <span
                              className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-md bg-[#ECFDF5] border border-[#A7F3D0] text-[#047857]"
                              title="HTTPS Personal Access Token included"
                            >
                              <KeyRound className="w-2.5 h-2.5" />
                              <span>Token</span>
                            </span>
                          )}
                          <span className="text-[#64748B]">
                            {SOURCE_LABELS[acc.source || 'global-git'] || acc.source}
                          </span>
                          <button
                            type="button"
                            onClick={() => markDefault(idx)}
                            className={`px-2 py-0.5 rounded-md border inline-flex items-center gap-1 cursor-pointer transition-colors ${
                              acc.isDefault
                                ? 'border-[#F59E0B]/50 bg-[#FFFBEB] text-[#B45309] font-semibold'
                                : 'border-[#E2E8F0] bg-[#F8FAFC] text-[#475569] hover:border-[#526FF0] hover:text-[#435EE0]'
                            }`}
                          >
                            <Star className={`w-3 h-3 ${acc.isDefault ? 'fill-current' : ''}`} />
                            <span>{acc.isDefault ? 'Default' : 'Set Default'}</span>
                          </button>
                          {acc.source === 'manual' && (
                            <button
                              type="button"
                              onClick={() => setAccounts((prev) => prev.filter((_, i) => i !== idx))}
                              className="p-1 rounded text-[#94A3B8] hover:text-[#DC2626] cursor-pointer"
                              title="Remove"
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          )}
                        </div>
                      </div>
                    ))
                  )}
                </div>
              </div>

              {/* Safeguards & Synced Diagnostics Toggle */}
              <div className="bg-white rounded-xl border border-[#DCE3EC] p-3 space-y-2">
                <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-[11.5px] text-[#0F172A]">
                  <label className="flex items-center gap-1.5 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={enableCredIsolation}
                      onChange={(e) => setEnableCredIsolation(e.target.checked)}
                      className="w-3.5 h-3.5 accent-[#526FF0] cursor-pointer"
                    />
                    <span className="font-medium">
                      Separate HTTPS push logins (prevent HTTP 403)
                    </span>
                  </label>
                  <label className="flex items-center gap-1.5 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={enableCommitGuard}
                      onChange={(e) => setEnableCommitGuard(e.target.checked)}
                      className="w-3.5 h-3.5 accent-[#526FF0] cursor-pointer"
                    />
                    <span className="font-medium">Enable wrong-email commit blocker</span>
                  </label>
                </div>

                <label
                  htmlFor="setup-telemetry-optin"
                  className="flex items-start gap-2 cursor-pointer text-[11px] text-[#334155] bg-[#F8FAFC] border border-[#E2E8F0] px-2.5 py-1.5 rounded-lg"
                >
                  <input
                    id="setup-telemetry-optin"
                    type="checkbox"
                    checked={enableTelemetryOptIn}
                    onChange={(e) => setEnableTelemetryOptIn(e.target.checked)}
                    className="w-3.5 h-3.5 accent-[#526FF0] cursor-pointer mt-0.5 shrink-0"
                  />
                  <span>
                    <strong className="text-[#0F172A]">Help improve GitMultiverse (Opt-In):</strong>{' '}
                    Share secret-free crash &amp; bug reports (never reads tokens,{' '}
                    <code className="font-mono">.env</code> values, emails, or paths).
                  </span>
                </label>

                <div>
                  <button
                    type="button"
                    onClick={() => setShowAdvancedConfig((v) => !v)}
                    className="inline-flex items-center gap-1 text-[11px] font-medium text-[#526FF0] hover:underline cursor-pointer"
                  >
                    {showAdvancedConfig ? (
                      <ChevronDown className="w-3 h-3" />
                    ) : (
                      <ChevronRight className="w-3 h-3" />
                    )}
                    <span>
                      {showAdvancedConfig
                        ? 'Hide advanced config details'
                        : 'Advanced Git config details'}
                    </span>
                  </button>
                  {showAdvancedConfig && (
                    <div className="mt-1.5 bg-[#F8FAFC] border border-[#E2E8F0] rounded-lg px-2.5 py-2 text-[10.5px] text-[#475569] space-y-0.5">
                      <div className="font-semibold text-[#1E293B]">
                        Global <code className="font-mono">~/.gitconfig</code> updates:
                      </div>
                      <div>
                        &bull; HTTPS push isolation:{' '}
                        {enableCredIsolation ? (
                          <span className="font-mono text-[#0F172A]">
                            credential.helper = !gitm credential, credential.useHttpPath = true
                          </span>
                        ) : (
                          <span className="italic text-[#64748B]">skipped (existing helper kept)</span>
                        )}
                      </div>
                      <div>
                        &bull; Commit email blocker:{' '}
                        {enableCommitGuard ? (
                          <span className="font-mono text-[#0F172A]">
                            core.hooksPath = ~/.config/gitmultiverse/hooks
                          </span>
                        ) : (
                          <span className="italic text-[#64748B]">skipped (no global hook set)</span>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              </div>
            </div>
          )}

          {/* STEP 3: INSTALLING */}
          {step === 3 && (
            <div className="flex-1 min-h-0 flex flex-col px-5 py-4 gap-3 overflow-hidden">
              <div>
                <div className="text-[10.5px] font-semibold text-[#526FF0] uppercase tracking-wider">
                  Step 3 of 4 · Installing
                </div>
                <h1 className="text-[17px] font-bold text-[#0F172A] leading-snug mt-0.5">
                  Installing GitMultiverse on This PC
                </h1>
              </div>

              <div className="flex-1 min-h-0 bg-white rounded-xl border border-[#DCE3EC] p-4 flex flex-col gap-3">
                <div className="flex items-center justify-between text-[12px] font-medium text-[#0F172A]">
                  <span className="truncate">{progress.error || progress.message}</span>
                  <span className="font-mono text-[11px] font-bold text-[#526FF0] ml-2 shrink-0">
                    {progress.percent}%
                  </span>
                </div>

                <div className="w-full h-2.5 rounded-full bg-[#E2E8F0] overflow-hidden shrink-0">
                  <div
                    className={`h-full rounded-full transition-all duration-200 ${
                      progress.error
                        ? 'bg-[#DC2626]'
                        : progress.done
                        ? 'bg-[#10B981]'
                        : 'bg-[#526FF0]'
                    }`}
                    style={{ width: `${Math.min(100, Math.max(4, progress.percent))}%` }}
                  />
                </div>

                <div
                  ref={logBoxRef}
                  className="flex-1 min-h-0 bg-[#F8FAFC] border border-[#E2E8F0] rounded-lg p-3 overflow-y-auto font-mono text-[11px] space-y-1 select-text"
                >
                  {logs.map((line, i) => (
                    <div
                      key={`${line}-${i}`}
                      className={line.startsWith('[ERROR]') ? 'text-[#DC2626]' : 'text-[#334155]'}
                    >
                      {line}
                    </div>
                  ))}
                </div>
              </div>
            </div>
          )}

          {/* STEP 4: COMPLETE */}
          {step === 4 && (
            <div className="flex-1 min-h-0 px-5 py-5 flex flex-col justify-between overflow-y-auto">
              <div className="space-y-4">
                <div>
                  <div className="text-[10.5px] font-semibold text-[#10B981] uppercase tracking-wider">
                    Step 4 of 4 · Complete
                  </div>
                  <h1 className="text-[18px] font-bold text-[#0F172A] leading-snug mt-0.5">
                    GitMultiverse Is Ready to Use
                  </h1>
                </div>

                <div className="bg-white rounded-xl border border-[#DCE3EC] p-4 space-y-3">
                  <div className="flex items-start gap-3">
                    <div className="w-9 h-9 rounded-full bg-[#ECFDF5] border border-[#A7F3D0] flex items-center justify-center text-[#059669] shrink-0">
                      <CheckCircle2 className="w-5 h-5" />
                    </div>
                    <div className="space-y-1 text-[12px] text-[#334155]">
                      <div className="font-semibold text-[#0F172A]">
                        Desktop Workbench, <code className="font-mono">gitm</code> CLI &amp; Git
                        protections installed
                      </div>
                      <p className="text-[#475569] leading-relaxed">
                        Configured {selectedCount} Git{' '}
                        {selectedCount === 1 ? 'account' : 'accounts'} in{' '}
                        <code className="font-mono text-[#0F172A] break-all">{targetDir}</code>.
                        {enableTelemetryOptIn
                          ? ' Secret-free crash & bug reporting is active.'
                          : ' Crash & bug reporting remains off.'}
                      </p>
                    </div>
                  </div>

                  <label className="flex items-center gap-2 pt-2 border-t border-[#F1F5F9] text-[12px] font-medium text-[#0F172A] cursor-pointer w-fit">
                    <input
                      type="checkbox"
                      checked={launchOnFinish}
                      onChange={(e) => setLaunchOnFinish(e.target.checked)}
                      className="w-4 h-4 accent-[#526FF0] cursor-pointer"
                    />
                    <span>Launch GitMultiverse automatically centered on this display</span>
                  </label>
                </div>
              </div>

              <p className="text-[11px] text-[#64748B]">Click Finish to close Setup.</p>
            </div>
          )}
        </section>
      </main>

      {/* Modern Wizard Footer */}
      <footer className="h-[52px] shrink-0 bg-white border-t border-[#E6EAF0] px-5 flex items-center justify-between gap-3">
        <span className="text-[11px] text-[#64748B] truncate">{footerHint}</span>

        <div className="flex items-center gap-2 shrink-0">
          {(step === 2 || (step === 3 && Boolean(progress.error))) && (
            <button type="button" onClick={handleBack} className={btnSecondary}>
              &lt; Back
            </button>
          )}

          {step === 1 && (
            <button
              type="button"
              data-testid="setup-agree-next-btn"
              disabled={!hasScrolledToBottom || !licenseAccepted}
              onClick={handleNext}
              className={btnPrimary}
            >
              Agree &amp; Continue &gt;
            </button>
          )}

          {step === 2 && (
            <button
              type="button"
              disabled={scanning || !targetDir.trim()}
              onClick={handleNext}
              className={btnPrimary}
            >
              Install
            </button>
          )}

          {step === 3 && progress.error && (
            <button type="button" onClick={startInstall} className={btnPrimary}>
              Retry
            </button>
          )}

          {step === 4 && (
            <button type="button" disabled={finishing} onClick={handleFinish} className={btnPrimary}>
              Finish
            </button>
          )}

          {step < 4 && (
            <button
              type="button"
              disabled={isInstallingActively}
              onClick={handleCancel}
              className={btnSecondary}
            >
              Cancel
            </button>
          )}
        </div>
      </footer>
    </div>
  );
}
