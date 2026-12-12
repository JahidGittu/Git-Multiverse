import { useEffect, useMemo, useRef, useState } from 'react';
import {
  FolderOpen,
  GitBranch,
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
  isWailsRuntime,
  launchInstalledAppAndQuit,
  runInstallationConfigured,
  selectDirectory,
  windowClose,
  windowMinimize,
} from '../api';
import type { Account, InstallProgress, SetupAccountSelection } from '../api/types';
import { useToast } from '../components/Toast';

interface SetupWizardViewProps {
  onEnterWorkbench: () => void;
}

type WizardStep = 1 | 2 | 3 | 4 | 5;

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

  const [accounts, setAccounts] = useState<SetupAccountSelection[]>([]);
  const [scanning, setScanning] = useState(true);
  const [targetDir, setTargetDir] = useState('');
  const [enableCredIsolation, setEnableCredIsolation] = useState(true);
  const [enableCommitGuard, setEnableCommitGuard] = useState(true);

  const [showAddForm, setShowAddForm] = useState(false);
  const [manualName, setManualName] = useState('');
  const [manualEmail, setManualEmail] = useState('');
  const [manualUsername, setManualUsername] = useState('');
  const [manualProvider, setManualProvider] = useState('github');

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
    scanIdentities();
    getDefaultInstallDir()
      .then((dir) => {
        if (dir) setTargetDir(dir);
      })
      .catch(() => {});

    return () => stopPolling();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (logBoxRef.current) {
      logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
    }
  }, [logs]);

  const selectedCount = useMemo(() => accounts.filter((a) => a.selected).length, [accounts]);
  const isInstallingActively = step === 4 && !progress.error && !progress.done;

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
        isDefault: prev.length === 0,
        selected: true,
      },
    ]);
    setManualName('');
    setManualEmail('');
    setManualUsername('');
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
    setStep(4);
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
      setProgress((p) => ({ ...p, error: msg, message: 'Installation failed to start' }));
      setLogs((prev) => [...prev, `[ERROR] ${msg}`]);
      return;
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
            stopPolling();
            return;
          }
          if (update.done) {
            stopPolling();
            setStep(5);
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
    if (step === 1) {
      setStep(2);
      return;
    }
    if (step === 2 && licenseAccepted) {
      setStep(3);
      return;
    }
    if (step === 3 && !scanning && targetDir.trim()) {
      startInstall();
    }
  };

  const handleBack = () => {
    if (step === 2) setStep(1);
    else if (step === 3) setStep(2);
    else if (step === 4 && progress.error) setStep(3);
  };

  const handleCancel = () => {
    if (isInstallingActively) return;
    if (wails) windowClose();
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
      title: 'License Agreement',
      subtitle: 'Please read the following important information before continuing.',
    },
    3: {
      title: 'Choose Install Folder & Accounts',
      subtitle: 'Pick where to install GitMultiverse and confirm your Git accounts.',
    },
    4: {
      title: 'Installing',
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
          <GitBranch className="w-3.5 h-3.5 text-[#0067C0] shrink-0" />
          <span className="text-[12px] text-[#1A1A1A] truncate">Setup - GitMultiverse</span>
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
        {(step === 1 || step === 5) ? (
          <div className="flex-1 flex min-h-0 bg-white">
            {/* Left Vertical Brand Panel */}
            <div className="w-[164px] shrink-0 bg-[#1B2230] border-r border-[#D9D9D9] p-5 flex flex-col justify-between text-white">
              <div className="w-10 h-10 rounded-[4px] bg-white/10 border border-white/15 flex items-center justify-center">
                <GitBranch className="w-5 h-5 text-white" />
              </div>
              <div className="space-y-0.5 text-[11px] text-slate-400">
                <div className="font-medium text-slate-200">GitMultiverse</div>
                <div>Version 2.1.0</div>
              </div>
            </div>

            {/* Pure White Content Pane */}
            {step === 1 ? (
              <div className="flex-1 px-7 py-6 flex flex-col justify-between">
                <div>
                  <h1 className="text-[17px] font-semibold text-[#1A1A1A] leading-snug">
                    Welcome to the GitMultiverse Setup Wizard
                  </h1>
                  <p className="text-[12px] text-[#333333] leading-[1.6] mt-4">
                    This will install GitMultiverse 2.1.0 on your computer.
                  </p>
                  <p className="text-[12px] text-[#333333] leading-[1.6] mt-3">
                    Setup installs the GitMultiverse Desktop app, the{' '}
                    <code className="font-mono text-[11px] text-[#111111]">gitm</code> terminal tool, and
                    automatic multi-account Git helpers.
                  </p>
                </div>

                <p className="text-[12px] text-[#333333]">
                  Click Next to continue, or Cancel to exit Setup.
                </p>
              </div>
            ) : (
              <div className="flex-1 px-7 py-6 flex flex-col justify-between">
                <div>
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
            <div className="h-[58px] shrink-0 bg-white border-b border-[#D9D9D9] px-6 flex items-center justify-between">
              <div className="min-w-0">
                <h1 className="text-[12px] font-semibold text-[#1A1A1A] truncate">
                  {innerHeader[step]?.title}
                </h1>
                <p className="text-[12px] text-[#444444] mt-0.5 pl-2 truncate">
                  {innerHeader[step]?.subtitle}
                </p>
              </div>
              <div className="w-8 h-8 rounded-[3px] bg-[#1B2230] flex items-center justify-center shrink-0">
                <GitBranch className="w-4 h-4 text-white" />
              </div>
            </div>

            {/* Inner Step Body */}
            <div className="flex-1 min-h-0 px-6 py-4 overflow-y-auto">
              {/* STEP 2: LICENSE AGREEMENT */}
              {step === 2 && (
                <div className="flex flex-col h-full">
                  <p className="text-[12px] text-[#1A1A1A] mb-2.5">
                    Please read the following License Agreement. You must accept the terms of this
                    agreement before continuing with the installation.
                  </p>
                  <pre className="flex-1 min-h-[155px] overflow-y-auto bg-white border border-[#ADADAD] p-3 font-mono text-[11px] leading-relaxed text-[#222222] whitespace-pre-wrap select-text">
                    {MIT_LICENSE_TEXT}
                  </pre>
                  <div className="mt-3 space-y-1.5 text-[12px] text-[#1A1A1A]">
                    <label className="flex items-center gap-2 cursor-pointer w-fit">
                      <input
                        type="radio"
                        name="license-choice"
                        checked={licenseAccepted}
                        onChange={() => setLicenseAccepted(true)}
                        className="accent-[#0067C0] cursor-pointer"
                      />
                      <span>I accept the agreement</span>
                    </label>
                    <label className="flex items-center gap-2 cursor-pointer w-fit">
                      <input
                        type="radio"
                        name="license-choice"
                        checked={!licenseAccepted}
                        onChange={() => setLicenseAccepted(false)}
                        className="accent-[#0067C0] cursor-pointer"
                      />
                      <span>I do not accept the agreement</span>
                    </label>
                  </div>
                </div>
              )}

              {/* STEP 3: DESTINATION & ACCOUNTS */}
              {step === 3 && (
                <div className="space-y-3.5">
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
                    <div className="flex items-center justify-between mb-1.5">
                      <span className="text-[12px] text-[#1A1A1A]">
                        {scanning
                          ? 'Searching this PC for saved Git accounts...'
                          : `Git accounts found on this PC (${selectedCount} of ${accounts.length} selected):`}
                      </span>
                      <div className="flex items-center gap-1.5">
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
                      <div className="bg-white border border-[#ADADAD] p-2 mb-2 space-y-1.5">
                        <div className="grid grid-cols-12 gap-1.5">
                          <input
                            className={`${flatInput} col-span-4`}
                            placeholder="Username"
                            value={manualUsername}
                            onChange={(e) => setManualUsername(e.target.value)}
                          />
                          <input
                            className={`${flatInput} col-span-5`}
                            placeholder="Email"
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
                        <div className="flex items-center gap-1.5">
                          <input
                            className={`${flatInput} flex-1`}
                            placeholder="Display Name (optional)"
                            value={manualName}
                            onChange={(e) => setManualName(e.target.value)}
                          />
                          <button
                            type="button"
                            onClick={() => setShowAddForm(false)}
                            className="h-[24px] px-2.5 rounded-[2px] border border-[#ADADAD] bg-[#FDFDFD] text-[11px]"
                          >
                            Cancel
                          </button>
                          <button
                            type="button"
                            onClick={handleAddManual}
                            className="h-[24px] px-2.5 rounded-[2px] border border-[#005A9E] bg-[#0067C0] text-white text-[11px] inline-flex items-center gap-1"
                          >
                            <Plus className="w-3 h-3" />
                            <span>Add</span>
                          </button>
                        </div>
                      </div>
                    )}

                    <div className="bg-white border border-[#ADADAD] overflow-y-auto divide-y divide-[#ECECEC] max-h-[110px]">
                      {scanning ? (
                        <div className="py-10 text-center text-[11px] text-[#555555]">
                          Discovering existing Git identities...
                        </div>
                      ) : accounts.length === 0 ? (
                        <div className="py-8 px-4 text-center text-[11px] text-[#555555]">
                          No local identities found. Click <strong>Add Account</strong> or continue
                          to configure accounts later.
                        </div>
                      ) : (
                        accounts.map((acc, idx) => (
                          <div
                            key={`${acc.email}-${idx}`}
                            className={`px-2.5 py-1.5 flex items-center justify-between gap-2 ${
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
                                  <span className="font-mono text-[11px] text-[#666666]">
                                    &lt;{acc.email}&gt;
                                  </span>
                                </div>
                              </div>
                            </label>

                            <div className="flex items-center gap-2 shrink-0 text-[11px]">
                              <span className="text-[#666666]">
                                {SOURCE_LABELS[acc.source || 'global-git'] || acc.source}
                              </span>
                              <button
                                type="button"
                                onClick={() => markDefault(idx)}
                                className={`p-0.5 rounded hover:bg-[#EAEAEA] ${
                                  acc.isDefault ? 'text-[#C27803]' : 'text-[#AAAAAA] hover:text-[#555555]'
                                }`}
                                title={acc.isDefault ? 'Default profile' : 'Set as default profile'}
                              >
                                <Star className={`w-3.5 h-3.5 ${acc.isDefault ? 'fill-current' : ''}`} />
                              </button>
                              {acc.source === 'manual' && (
                                <button
                                  type="button"
                                  onClick={() => setAccounts((prev) => prev.filter((_, i) => i !== idx))}
                                  className="p-0.5 rounded text-[#888888] hover:text-[#C42B1C]"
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

                    <div className="mt-2.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-[#1A1A1A]">
                      <label className="flex items-center gap-1.5 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={enableCredIsolation}
                          onChange={(e) => setEnableCredIsolation(e.target.checked)}
                          className="w-3.5 h-3.5 accent-[#0067C0] cursor-pointer"
                        />
                        <span>Separate HTTPS push logins (prevent HTTP 403)</span>
                      </label>
                      <label className="flex items-center gap-1.5 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={enableCommitGuard}
                          onChange={(e) => setEnableCommitGuard(e.target.checked)}
                          className="w-3.5 h-3.5 accent-[#0067C0] cursor-pointer"
                        />
                        <span>Enable wrong-email commit blocker</span>
                      </label>
                    </div>
                  </div>
                </div>
              )}

              {/* STEP 4: INSTALLING */}
              {step === 4 && (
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
        {(step === 2 || step === 3 || (step === 4 && Boolean(progress.error))) && (
          <button type="button" onClick={handleBack} className={btnSecondary}>
            &lt; Back
          </button>
        )}

        {step === 1 && (
          <button type="button" onClick={handleNext} className={btnPrimary}>
            Next &gt;
          </button>
        )}

        {step === 2 && (
          <button
            type="button"
            disabled={!licenseAccepted}
            onClick={handleNext}
            className={btnPrimary}
          >
            Next &gt;
          </button>
        )}

        {step === 3 && (
          <button
            type="button"
            disabled={scanning || !targetDir.trim()}
            onClick={handleNext}
            className={btnPrimary}
          >
            Install
          </button>
        )}

        {step === 4 && progress.error && (
          <button type="button" onClick={startInstall} className={btnPrimary}>
            Retry
          </button>
        )}

        {step === 5 && (
          <button type="button" disabled={finishing} onClick={handleFinish} className={btnPrimary}>
            Finish
          </button>
        )}

        {step < 5 && (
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
