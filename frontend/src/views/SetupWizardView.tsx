import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  FolderOpen,
  KeyRound,
  Minus,
  Plus,
  RefreshCw,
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
  const srcRaw = acc.settings && typeof acc.settings.source === 'string' ? acc.settings.source : 'global-git';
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
  const [licenseAccepted, setLicenseAccepted] = useState(false);
  const [showLicenseText, setShowLicenseText] = useState(false);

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

  const stopPolling = () => {
    if (pollTimerRef.current !== null) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = null;
    }
  };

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

  // Defer local credential & Git identity discovery until the user accepts terms and enters Step 2.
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
        void reportDesktopError('installer', 'setup/start', 'INSTALLER_START_FAILED', msg, '', true).catch(() => {});
      }
      setProgress((p) => ({ ...p, error: msg, message: 'Installation failed to start' }));
      setLogs((prev) => [...prev, `[ERROR] ${msg}`]);
      return;
    }

    if (enableTelemetryOptIn) {
      const curTel = await getTelemetrySettings().catch(() => null);
      await saveTelemetrySettings({
        enabled: true,
        endpoint: curTel?.endpoint || '',
        environment: curTel?.environment || 'production',
        captureCli: true,
        captureDesktop: true,
        capturePanics: true,
        captureBreadcrumbs: true,
      }).catch(() => {});
    }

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
              void reportDesktopError('installer', `setup/step-${update.step}`, 'INSTALLER_STEP_FAILED', update.error, '', true).catch(() => {});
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
    if (step === 1 && licenseAccepted) {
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

  const innerHeader: Record<number, { title: string; subtitle: string }> = {
    2: {
      title: 'Choose Install Folder & Accounts',
      subtitle: 'Pick where to install GitMultiverse, confirm accounts, and review Git options.',
    },
    3: {
      title: 'Installing GitMultiverse',
      subtitle: 'Please wait while Setup installs GitMultiverse on your computer.',
    },
  };

  const btnSecondary =
    'min-w-[78px] h-[25px] px-3 inline-flex items-center justify-center rounded-[2px] border border-[#ADADAD] bg-[#FDFDFD] text-[12px] text-[#1A1A1A] hover:bg-[#E5F1FB] hover:border-[#0078D4] active:bg-[#CCE4F7] disabled:opacity-45 disabled:pointer-events-none cursor-pointer';
  const btnPrimary =
    'min-w-[78px] h-[25px] px-3.5 inline-flex items-center justify-center rounded-[2px] border border-[#005A9E] bg-[#0067C0] text-[12px] font-medium text-white hover:bg-[#005A9E] active:bg-[#004578] disabled:bg-[#CCCCCC] disabled:border-[#BFBFBF] disabled:text-[#767676] disabled:pointer-events-none cursor-pointer';
  const flatInput =
    'w-full rounded-[2px] border border-[#ADADAD] bg-white px-2 py-1 text-[12px] text-[#1A1A1A] placeholder:text-[#767676] focus:border-[#0078D4] focus:outline-none';

  return (
    <div className="h-screen w-screen flex flex-col bg-[#F0F0F0] text-[#1A1A1A] select-none overflow-hidden border border-[#C6C6C6]">
      {/* Authentic Windows Light Dialog Titlebar */}
      <header className="h-[30px] shrink-0 bg-white border-b border-[#E5E5E5] pl-3 pr-0 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <BrandMark className="w-4 h-4 shrink-0" />
          <span className="text-[12px] text-[#1A1A1A] truncate">
            Setup - GitMultiverse · Step {step} of 4
          </span>
        </div>

        {wails && (
          <div className="flex items-stretch h-full wails-no-drag">
            <button
              type="button"
              onClick={() => windowMinimize()}
              className="w-10 flex items-center justify-center text-[#1A1A1A] hover:bg-[#E5E5E5] transition-colors"
              title="Minimize"
            >
              <Minus className="w-3 h-3" />
            </button>
            <button
              type="button"
              disabled={isInstallingActively}
              onClick={handleCancel}
              className="w-10 flex items-center justify-center text-[#1A1A1A] hover:bg-[#C42B1C] hover:text-white disabled:opacity-40 transition-colors"
              title="Close"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        )}
      </header>

      {/* Body Area: Classic Split on Welcome/Finish OR White Header + #F0F0F0 Body on Inner Steps */}
      <main className="flex-1 min-h-0 flex flex-col overflow-hidden">
        {step === 1 || step === 4 ? (
          <div className="flex-1 flex min-h-0 bg-white">
            {/* Left Vertical Brand Panel */}
            <div className="w-[164px] shrink-0 bg-[#1B2230] border-r border-[#D9D9D9] p-5 flex flex-col justify-between text-white">
              <BrandMark className="w-11 h-11 shrink-0" />
              <div className="space-y-1 text-[11px] text-slate-400">
                <div className="font-medium text-slate-200">GitMultiverse</div>
                <div>Version 3.0.5</div>
                <div className="text-slate-300 font-medium pt-1">Step {step} of 4</div>
              </div>
            </div>

            {/* Pure White Content Pane */}
            {step === 1 ? (
              <div className="flex-1 px-7 py-5 flex flex-col justify-between overflow-y-auto">
                <div>
                  <div className="text-[11px] font-medium text-[#0067C0] uppercase tracking-wider mb-1">
                    Step 1 of 4 · Welcome &amp; License
                  </div>
                  <h1 className="text-[17px] font-semibold text-[#1A1A1A] leading-snug">
                    Welcome to the GitMultiverse Setup Wizard
                  </h1>
                  <p className="text-[12px] text-[#333333] leading-[1.6] mt-3">
                    Setup installs the GitMultiverse Desktop control center, the{' '}
                    <code className="font-mono text-[11px] text-[#111111]">gitm</code> CLI, and optional
                    per-repository identity &amp; push protections for multi-account Git workflows.
                  </p>
                  <ul className="mt-3 space-y-1 text-[11px] text-[#444444] list-disc pl-4">
                    <li>Keep work, freelance, and personal Git logins cleanly separated (prevent HTTP 403).</li>
                    <li>Warn before committing with the wrong email or from nested subfolders.</li>
                    <li>Uninstall cleanly anytime — GitMultiverse restores managed entries and removes app files.</li>
                  </ul>

                  <div className="mt-4 pt-3 border-t border-[#E5E5E5] space-y-2">
                    <label className="flex items-start gap-2 text-[12px] text-[#1A1A1A] cursor-pointer w-fit">
                      <input
                        type="checkbox"
                        checked={licenseAccepted}
                        onChange={(e) => setLicenseAccepted(e.target.checked)}
                        className="w-3.5 h-3.5 mt-0.5 accent-[#0067C0] cursor-pointer shrink-0"
                      />
                      <span>
                        I accept the{' '}
                        <span className="font-medium">MIT License</span> terms (free, open-source software).
                      </span>
                    </label>

                    <div>
                      <button
                        type="button"
                        onClick={() => setShowLicenseText((v) => !v)}
                        className="inline-flex items-center gap-1 text-[11px] text-[#0067C0] hover:underline cursor-pointer"
                      >
                        {showLicenseText ? (
                          <ChevronDown className="w-3 h-3" />
                        ) : (
                          <ChevronRight className="w-3 h-3" />
                        )}
                        <span>{showLicenseText ? 'Hide MIT License text' : 'View MIT License text'}</span>
                      </button>

                      {showLicenseText && (
                        <pre className="mt-1.5 max-h-[125px] overflow-y-auto bg-[#FAFAFA] border border-[#CCCCCC] p-2.5 font-mono text-[10px] leading-relaxed text-[#333333] whitespace-pre-wrap select-text">
                          {MIT_LICENSE_TEXT}
                        </pre>
                      )}
                    </div>
                  </div>
                </div>

                <p className="text-[11px] text-[#555555] pt-3">
                  Local account discovery starts only after you accept terms and click Next.
                </p>
              </div>
            ) : (
              <div className="flex-1 px-7 py-6 flex flex-col justify-between">
                <div>
                  <div className="text-[11px] font-medium text-[#0067C0] uppercase tracking-wider mb-1">
                    Step 4 of 4 · Complete
                  </div>
                  <h1 className="text-[17px] font-semibold text-[#1A1A1A] leading-snug">
                    Completing the GitMultiverse Setup Wizard
                  </h1>
                  <p className="text-[12px] text-[#333333] leading-[1.6] mt-4">
                    Setup has finished installing GitMultiverse on your computer. The{' '}
                    <code className="font-mono text-[11px] text-[#111111]">gitm</code> CLI and{' '}
                    {selectedCount} Git account(s) have been configured.
                  </p>

                  <label className="flex items-center gap-2 mt-5 text-[12px] text-[#1A1A1A] cursor-pointer">
                    <input
                      type="checkbox"
                      checked={launchOnFinish}
                      onChange={(e) => setLaunchOnFinish(e.target.checked)}
                      className="w-3.5 h-3.5 accent-[#0067C0] cursor-pointer"
                    />
                    <span>Launch GitMultiverse</span>
                  </label>
                </div>

                <p className="text-[12px] text-[#333333]">Click Finish to exit Setup.</p>
              </div>
            )}
          </div>
        ) : (
          <div className="flex-1 flex flex-col min-h-0 bg-[#F0F0F0]">
            {/* Classic Crisp White Header Strip */}
            <div className="h-[58px] shrink-0 bg-white border-b border-[#D9D9D9] px-6 flex items-center justify-between gap-3">
              <div className="min-w-0">
                <h1 className="text-[12px] font-semibold text-[#1A1A1A] truncate">
                  {innerHeader[step]?.title}
                </h1>
                <p className="text-[12px] text-[#444444] mt-0.5 pl-2 truncate">
                  {innerHeader[step]?.subtitle}
                </p>
              </div>
              <div className="flex items-center gap-2.5 shrink-0">
                <span className="text-[11px] font-medium text-[#555555]">
                  Step {step} of 4
                </span>
                <BrandMark className="w-8 h-8 shrink-0" />
              </div>
            </div>

            {/* Inner Step Body */}
            <div className="flex-1 min-h-0 px-6 py-3.5 overflow-y-auto">
              {/* STEP 2: DESTINATION & ACCOUNTS */}
              {step === 2 && (
                <div className="space-y-3">
                  <div>
                    <label className="block text-[12px] text-[#1A1A1A] mb-1">
                      Setup will install GitMultiverse into the following folder:
                    </label>
                    <div className="flex items-center gap-2">
                      <input
                        className={`${flatInput} font-mono text-[11px] flex-1`}
                        value={targetDir}
                        onChange={(e) => setTargetDir(e.target.value)}
                        placeholder="Select destination directory..."
                      />
                      <button
                        type="button"
                        onClick={handleBrowseDir}
                        className={`${btnSecondary} shrink-0 gap-1`}
                      >
                        <FolderOpen className="w-3 h-3 text-[#444444]" />
                        <span>Browse...</span>
                      </button>
                    </div>
                  </div>

                  <div>
                    <div className="flex items-center justify-between mb-1.5 gap-2">
                      <span className="text-[12px] text-[#1A1A1A]">
                        {scanning
                          ? 'Searching this PC for saved Git accounts...'
                          : `Git accounts found on this PC (${selectedCount} of ${accounts.length} selected):`}
                      </span>
                      <div className="flex items-center gap-1.5 shrink-0">
                        <button
                          type="button"
                          onClick={scanIdentities}
                          disabled={scanning}
                          className="h-[22px] px-2 rounded-[2px] border border-[#ADADAD] bg-[#FDFDFD] text-[11px] text-[#1A1A1A] hover:bg-[#E5F1FB] hover:border-[#0078D4] inline-flex items-center gap-1 cursor-pointer disabled:opacity-50"
                        >
                          <RefreshCw className={`w-3 h-3 ${scanning ? 'animate-spin' : ''}`} />
                          <span>Re-scan</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => setShowAddForm((v) => !v)}
                          className="h-[22px] px-2 rounded-[2px] border border-[#ADADAD] bg-[#FDFDFD] text-[11px] text-[#1A1A1A] hover:bg-[#E5F1FB] hover:border-[#0078D4] inline-flex items-center gap-1 cursor-pointer"
                        >
                          <UserPlus className="w-3 h-3" />
                          <span>Add Account</span>
                        </button>
                      </div>
                    </div>

                    {showAddForm && (
                      <div className="bg-white border border-[#ADADAD] p-2.5 mb-2 space-y-1.5">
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
                            placeholder="PAT Token (optional — HTTPS push)"
                            value={manualToken}
                            onChange={(e) => setManualToken(e.target.value)}
                          />
                          <div className="col-span-3 flex items-center justify-end gap-1">
                            <button
                              type="button"
                              onClick={() => setShowAddForm(false)}
                              className="h-[24px] px-2 rounded-[2px] border border-[#ADADAD] bg-[#FDFDFD] text-[11px] cursor-pointer hover:bg-[#E5F1FB]"
                            >
                              Cancel
                            </button>
                            <button
                              type="button"
                              onClick={handleAddManual}
                              className="h-[24px] px-2.5 rounded-[2px] border border-[#005A9E] bg-[#0067C0] text-white text-[11px] inline-flex items-center gap-1 cursor-pointer hover:bg-[#005A9E]"
                            >
                              <Plus className="w-3 h-3" />
                              <span>Add</span>
                            </button>
                          </div>
                        </div>
                      </div>
                    )}

                    <div className="bg-white border border-[#ADADAD] overflow-y-auto divide-y divide-[#ECECEC] min-h-[210px] max-h-[240px]">
                      {scanning ? (
                        <div className="h-[210px] flex items-center justify-center text-[11px] text-[#555555]">
                          Discovering existing Git identities...
                        </div>
                      ) : accounts.length === 0 ? (
                        <div className="h-[210px] flex flex-col items-center justify-center px-6 text-center text-[11px] text-[#555555] gap-1">
                          <div>No local Git identities found yet.</div>
                          <div>
                            Click <strong>Add Account</strong> above or continue and configure accounts later.
                          </div>
                        </div>
                      ) : (
                        accounts.map((acc, idx) => (
                          <div
                            key={`${acc.email}-${idx}`}
                            className={`px-2.5 py-2 flex items-center justify-between gap-2 ${
                              acc.selected ? 'bg-white' : 'bg-[#F7F7F7] text-[#777777]'
                            }`}
                          >
                            <label className="flex items-center gap-2 min-w-0 flex-1 cursor-pointer">
                              <input
                                type="checkbox"
                                checked={acc.selected}
                                onChange={() => toggleSelected(idx)}
                                className="w-3.5 h-3.5 accent-[#0067C0] cursor-pointer shrink-0"
                              />
                              <div className="min-w-0 flex-1">
                                <div className="flex items-center gap-1.5 text-[12px] truncate">
                                  <span className="font-medium text-[#1A1A1A] truncate">
                                    {acc.displayName || acc.username}
                                  </span>
                                  <span className="font-mono text-[11px] text-[#666666] truncate">
                                    &lt;{acc.email}&gt;
                                  </span>
                                </div>
                              </div>
                            </label>

                            <div className="flex items-center gap-2 shrink-0 text-[11px]">
                              {acc.token && (
                                <span
                                  className="inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-[2px] bg-[#EBF7EE] border border-[#B7DFC1] text-[#17692C]"
                                  title="HTTPS Personal Access Token included"
                                >
                                  <KeyRound className="w-2.5 h-2.5" />
                                  <span>Token</span>
                                </span>
                              )}
                              <span className="text-[#666666]">
                                {SOURCE_LABELS[acc.source || 'global-git'] || acc.source}
                              </span>
                              <button
                                type="button"
                                onClick={() => markDefault(idx)}
                                className={`px-2 py-0.5 rounded-[2px] border inline-flex items-center gap-1 cursor-pointer transition-colors ${
                                  acc.isDefault
                                    ? 'border-[#D99B26] bg-[#FFF8E6] text-[#8A5300] font-medium'
                                    : 'border-[#CCCCCC] bg-[#FAFAFA] text-[#555555] hover:border-[#0078D4] hover:text-[#0067C0]'
                                }`}
                                title={
                                  acc.isDefault
                                    ? 'Default fallback Git profile'
                                    : 'Make this the default Git profile'
                                }
                              >
                                <Star className={`w-3 h-3 ${acc.isDefault ? 'fill-current' : ''}`} />
                                <span>{acc.isDefault ? 'Default' : 'Set Default'}</span>
                              </button>
                              {acc.source === 'manual' && (
                                <button
                                  type="button"
                                  onClick={() => setAccounts((prev) => prev.filter((_, i) => i !== idx))}
                                  className="p-0.5 rounded text-[#888888] hover:text-[#C42B1C] cursor-pointer"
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

                    <div className="mt-2.5 space-y-2">
                      <div className="flex flex-wrap items-center gap-x-5 gap-y-1 text-[11px] text-[#1A1A1A]">
                        <label className="flex items-center gap-1.5 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={enableCredIsolation}
                            onChange={(e) => setEnableCredIsolation(e.target.checked)}
                            className="w-3.5 h-3.5 accent-[#0067C0] cursor-pointer"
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
                            className="w-3.5 h-3.5 accent-[#0067C0] cursor-pointer"
                          />
                          <span className="font-medium">Enable wrong-email commit blocker</span>
                        </label>
                      </div>

                      <label
                        htmlFor="setup-telemetry-optin"
                        className="flex items-start gap-1.5 cursor-pointer text-[11px] text-[#333333] bg-[#F7F9FC] border border-[#D9E2EE] px-2.5 py-1.5 rounded-[2px]"
                      >
                        <input
                          id="setup-telemetry-optin"
                          type="checkbox"
                          checked={enableTelemetryOptIn}
                          onChange={(e) => setEnableTelemetryOptIn(e.target.checked)}
                          className="w-3.5 h-3.5 accent-[#0067C0] cursor-pointer mt-0.5 shrink-0"
                        />
                        <span>
                          <strong className="text-[#1A1A1A]">Help improve GitMultiverse (Opt-In):</strong>{' '}
                          Save &amp; report secret-free crash/bug diagnostics (never reads tokens, <code className="font-mono">.env</code> values, emails, or paths; off by default).
                        </span>
                      </label>

                      <div className="pt-0.5">
                        <button
                          type="button"
                          onClick={() => setShowAdvancedConfig((v) => !v)}
                          className="inline-flex items-center gap-1 text-[11px] text-[#0067C0] hover:underline cursor-pointer"
                        >
                          {showAdvancedConfig ? (
                            <ChevronDown className="w-3 h-3" />
                          ) : (
                            <ChevronRight className="w-3 h-3" />
                          )}
                          <span>{showAdvancedConfig ? 'Hide advanced config details' : 'Advanced config details'}</span>
                        </button>
                        {showAdvancedConfig && (
                          <div className="mt-1.5 bg-[#FAFAFA] border border-[#D4D4D4] px-2.5 py-2 text-[10.5px] text-[#444444] space-y-0.5">
                            <div className="font-medium text-[#222222]">
                              Global <code className="font-mono">~/.gitconfig</code> updates:
                            </div>
                            <div>
                              • HTTPS push isolation:{' '}
                              {enableCredIsolation ? (
                                <span className="font-mono text-[#1A1A1A]">
                                  credential.helper = !gitm credential, credential.useHttpPath = true
                                </span>
                              ) : (
                                <span className="italic text-[#666666]">skipped (existing helper kept)</span>
                              )}
                            </div>
                            <div>
                              • Commit email blocker:{' '}
                              {enableCommitGuard ? (
                                <span className="font-mono text-[#1A1A1A]">
                                  core.hooksPath = ~/.config/gitmultiverse/hooks
                                </span>
                              ) : (
                                <span className="italic text-[#666666]">skipped (no global hook set)</span>
                              )}
                            </div>
                          </div>
                        )}
                      </div>
                    </div>
                  </div>
                </div>
              )}

              {/* STEP 3: INSTALLING */}
              {step === 3 && (
                <div className="flex flex-col h-full">
                  <div className="flex items-center justify-between text-[12px] text-[#1A1A1A] mb-1.5">
                    <span className="truncate">{progress.error || progress.message}</span>
                    <span className="font-mono text-[11px] text-[#444444] ml-2 shrink-0">
                      {progress.percent}%
                    </span>
                  </div>

                  <div className="w-full h-[16px] bg-[#E6E6E6] border border-[#BCBCBC] overflow-hidden shrink-0">
                    <div
                      className={`h-full transition-all duration-200 ${
                        progress.error ? 'bg-[#C42B1C]' : 'bg-[#06B025]'
                      }`}
                      style={{ width: `${Math.min(100, Math.max(4, progress.percent))}%` }}
                    />
                  </div>

                  <div
                    ref={logBoxRef}
                    className="flex-1 min-h-0 mt-3 bg-white border border-[#ADADAD] p-2.5 overflow-y-auto font-mono text-[11px] space-y-0.5 select-text"
                  >
                    {logs.map((line, i) => (
                      <div
                        key={`${line}-${i}`}
                        className={line.startsWith('[ERROR]') ? 'text-[#C42B1C]' : 'text-[#333333]'}
                      >
                        {line}
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>
        )}
      </main>

      {/* Authentic Classic Windows Wizard Footer */}
      <footer className="h-[46px] shrink-0 bg-[#F0F0F0] border-t border-[#D9D9D9] px-5 flex items-center justify-end gap-2">
        {(step === 2 || (step === 3 && Boolean(progress.error))) && (
          <button type="button" onClick={handleBack} className={btnSecondary}>
            &lt; Back
          </button>
        )}

        {step === 1 && (
          <button
            type="button"
            disabled={!licenseAccepted}
            onClick={handleNext}
            className={btnPrimary}
          >
            Next &gt;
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
      </footer>
    </div>
  );
}
