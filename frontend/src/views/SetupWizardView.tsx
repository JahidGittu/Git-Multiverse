import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Check,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  FolderOpen,
  GitBranch,
  Loader2,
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
  runInstallationWithAccounts,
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

const STEPS: { id: WizardStep; shortLabel: string; heading: string; description: string }[] = [
  {
    id: 1,
    shortLabel: 'Welcome',
    heading: 'Welcome to GitMultiverse Setup',
    description: 'Installs GitMultiverse Desktop, gitm CLI, and multi-account credential helpers.',
  },
  {
    id: 2,
    shortLabel: 'License',
    heading: 'License Agreement',
    description: 'Please review and accept the MIT license terms before continuing.',
  },
  {
    id: 3,
    shortLabel: 'Accounts',
    heading: 'Accounts & Install Folder',
    description: 'Confirm discovered Git identities and choose the installation directory.',
  },
  {
    id: 4,
    shortLabel: 'Installing',
    heading: 'Installing GitMultiverse',
    description: 'Copying binaries, registering CLI commands, and configuring profiles...',
  },
  {
    id: 5,
    shortLabel: 'Finish',
    heading: 'Completing GitMultiverse Setup',
    description: 'GitMultiverse has been installed on your computer.',
  },
];

const SOURCE_LABELS: Record<string, { label: string; badgeClass: string }> = {
  'global-git': {
    label: 'Global Git',
    badgeClass: 'bg-indigo-50 text-indigo-700 border-indigo-200',
  },
  'git-include': {
    label: 'IncludeIf',
    badgeClass: 'bg-indigo-50 text-indigo-700 border-indigo-200',
  },
  'local-repo': {
    label: 'Local Repo',
    badgeClass: 'bg-emerald-50 text-emerald-700 border-emerald-200',
  },
  'ssh-key': {
    label: 'SSH Key',
    badgeClass: 'bg-slate-100 text-slate-700 border-slate-300',
  },
  'git-credentials': {
    label: 'Git Creds',
    badgeClass: 'bg-amber-50 text-amber-800 border-amber-200',
  },
  'github-cli': {
    label: 'GitHub CLI',
    badgeClass: 'bg-emerald-50 text-emerald-700 border-emerald-200',
  },
  'os-credential': {
    label: 'OS Cred',
    badgeClass: 'bg-amber-50 text-amber-800 border-amber-200',
  },
  'saved-vault': {
    label: 'Saved',
    badgeClass: 'bg-sky-50 text-sky-700 border-sky-200',
  },
  manual: {
    label: 'Manual',
    badgeClass: 'bg-slate-100 text-slate-700 border-slate-300',
  },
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
  const [licenseAccepted, setLicenseAccepted] = useState(true);
  const [licenseWarn, setLicenseWarn] = useState(false);

  const [accounts, setAccounts] = useState<SetupAccountSelection[]>([]);
  const [scanning, setScanning] = useState(true);
  const [targetDir, setTargetDir] = useState('');

  const [showAddForm, setShowAddForm] = useState(false);
  const [manualName, setManualName] = useState('');
  const [manualEmail, setManualEmail] = useState('');
  const [manualUsername, setManualUsername] = useState('');
  const [manualProvider, setManualProvider] = useState('github');

  const [progress, setProgress] = useState<InstallProgress>({
    step: 0,
    totalSteps: 10,
    message: 'Preparing installer...',
    percent: 0,
    done: false,
    error: '',
  });
  const [logs, setLogs] = useState<string[]>([]);
  const [launchOnFinish, setLaunchOnFinish] = useState(true);
  const [finishing, setFinishing] = useState(false);
  const pollTimerRef = useRef<number | null>(null);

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

  const selectedCount = useMemo(() => accounts.filter((a) => a.selected).length, [accounts]);
  const currentMeta = STEPS[step - 1];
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
    const exists = accounts.some((a) => a.email.toLowerCase() === email.toLowerCase());
    if (exists) {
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
      const picked = await selectDirectory('Choose GitMultiverse Installation Folder');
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
      message: 'Starting GitMultiverse setup...',
      percent: 4,
      done: false,
      error: '',
    });
    setLogs(['Starting GitMultiverse setup...']);

    try {
      await runInstallationWithAccounts(targetDir, accounts);
    } catch (err) {
      const msg = String(err);
      setProgress((p) => ({ ...p, error: msg, message: 'Setup failed to start' }));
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
    if (step === 2) {
      if (!licenseAccepted) {
        setLicenseWarn(true);
        return;
      }
      setLicenseWarn(false);
      setStep(3);
      return;
    }
    if (step === 3) {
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

  const wizardSecondaryBtn =
    'inline-flex items-center justify-center gap-1.5 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 shadow-sm transition-colors hover:bg-slate-50 hover:text-slate-900 disabled:opacity-50 cursor-pointer';
  const wizardPrimaryBtn =
    'inline-flex items-center justify-center gap-1.5 rounded-md bg-indigo-600 px-4 py-1.5 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-indigo-500 disabled:opacity-50 cursor-pointer';
  const wizardInput =
    'w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 placeholder:text-slate-400 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/20';

  return (
    <div className="h-screen w-screen flex flex-col bg-[#F3F5F9] text-slate-900 select-none overflow-hidden border border-slate-300">
      {/* Compact Branded Dialog Titlebar */}
      <header className="h-8 shrink-0 bg-[#161B26] border-b border-slate-800 px-3 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <div className="w-4 h-4 rounded bg-indigo-500/25 border border-indigo-400/50 flex items-center justify-center shrink-0">
            <GitBranch className="w-2.5 h-2.5 text-indigo-300" />
          </div>
          <span className="text-[11px] font-semibold text-slate-100">GitMultiverse Setup</span>
        </div>

        {wails && (
          <div className="flex items-center gap-0.5 wails-no-drag">
            <button
              type="button"
              onClick={() => windowMinimize()}
              className="w-7 h-6 flex items-center justify-center rounded text-slate-300 hover:text-white hover:bg-white/10"
              title="Minimize"
            >
              <Minus className="w-3 h-3" />
            </button>
            <button
              type="button"
              disabled={isInstallingActively}
              onClick={handleCancel}
              className="w-7 h-6 flex items-center justify-center rounded text-slate-300 hover:text-white hover:bg-red-600 disabled:opacity-40"
              title="Close"
            >
              <X className="w-3 h-3" />
            </button>
          </div>
        )}
      </header>

      {/* Branded Wizard Step Banner */}
      <div className="shrink-0 bg-[#1D2434] border-b border-slate-700/80 px-6 py-3.5 space-y-2.5 text-white">
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0">
            <h1 className="text-sm font-semibold text-white tracking-tight">
              {currentMeta.heading}
            </h1>
            <p className="text-[11px] text-slate-300 mt-0.5 truncate">
              {currentMeta.description}
            </p>
          </div>
          <span className="text-[10px] font-mono text-indigo-200 bg-indigo-500/20 border border-indigo-400/40 rounded px-2 py-0.5 shrink-0">
            v2.0.0
          </span>
        </div>

        {/* High-Contrast 5-Step Horizontal Progress Track */}
        <div className="flex items-center gap-1.5">
          {STEPS.map((item, idx) => {
            const isDone = step > item.id;
            const isActive = step === item.id;
            return (
              <div key={item.id} className="flex items-center flex-1 min-w-0 last:flex-none">
                <div className="flex items-center gap-1.5 min-w-0">
                  <div
                    className={`w-4 h-4 rounded-full flex items-center justify-center text-[10px] font-semibold shrink-0 border ${
                      isDone
                        ? 'bg-emerald-500 border-emerald-400 text-white'
                        : isActive
                        ? 'bg-indigo-500 border-indigo-300 text-white ring-2 ring-indigo-400/35'
                        : 'bg-slate-800 border-slate-600 text-slate-400'
                    }`}
                  >
                    {isDone ? <Check className="w-2.5 h-2.5" /> : item.id}
                  </div>
                  <span
                    className={`text-[11px] truncate ${
                      isActive
                        ? 'font-semibold text-white'
                        : isDone
                        ? 'font-medium text-emerald-300'
                        : 'text-slate-400'
                    }`}
                  >
                    {item.shortLabel}
                  </span>
                </div>
                {idx < STEPS.length - 1 && (
                  <div
                    className={`h-px flex-1 mx-2 ${
                      step > item.id ? 'bg-emerald-400/70' : 'bg-slate-700'
                    }`}
                  />
                )}
              </div>
            );
          })}
        </div>
      </div>

      {/* Crisp High-Contrast Light Wizard Canvas */}
      <main className="flex-1 overflow-y-auto px-6 py-4 bg-[#F3F5F9]">
        {/* STEP 1: WELCOME */}
        {step === 1 && (
          <div className="space-y-3.5">
            <div className="bg-white border border-slate-200 rounded-lg p-4 shadow-sm flex items-start gap-3.5">
              <div className="w-10 h-10 rounded-lg bg-indigo-50 border border-indigo-200 flex items-center justify-center shrink-0">
                <GitBranch className="w-5 h-5 text-indigo-600" />
              </div>
              <div>
                <div className="text-xs font-semibold text-slate-900">
                  GitMultiverse Desktop &amp; CLI Installer
                </div>
                <p className="text-xs text-slate-600 mt-1 leading-relaxed">
                  This wizard installs the GitMultiverse Desktop Workbench, the{' '}
                  <code className="font-mono text-[11px] bg-slate-100 border border-slate-200 px-1 py-0.5 rounded text-slate-800">
                    gitm
                  </code>{' '}
                  command-line tool, and isolated multi-account Git identity rules.
                </p>
              </div>
            </div>

            <div className="bg-white border border-slate-200 rounded-lg p-4 shadow-sm space-y-2.5">
              <div className="text-[11px] font-semibold uppercase tracking-wider text-slate-500">
                Included Components
              </div>
              <ul className="space-y-2 text-xs text-slate-700">
                <li className="flex items-center gap-2">
                  <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0" />
                  <span>
                    Native Desktop App &amp; System PATH integration (<code className="font-mono text-[11px] text-slate-900">gitm</code> CLI)
                  </span>
                </li>
                <li className="flex items-center gap-2">
                  <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0" />
                  <span>
                    Automatic discovery across Git config, SSH keys, GitHub CLI (<code className="font-mono text-[11px] text-slate-900">gh</code>) &amp; OS Credentials
                  </span>
                </li>
                <li className="flex items-center gap-2">
                  <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0" />
                  <span>
                    Full Windows Add/Remove Programs uninstaller clearing hooks, PATH &amp; shortcuts
                  </span>
                </li>
              </ul>
            </div>

            <p className="text-[11px] text-slate-500">
              Click <strong className="text-slate-800">Next</strong> to review the license agreement and select accounts to import.
            </p>
          </div>
        )}

        {/* STEP 2: LICENSE */}
        {step === 2 && (
          <div className="space-y-3">
            <pre className="h-[205px] overflow-y-auto bg-white border border-slate-300 rounded-md p-3.5 font-mono text-[11px] leading-relaxed text-slate-700 shadow-inner whitespace-pre-wrap select-text">
              {MIT_LICENSE_TEXT}
            </pre>

            <label
              className={`flex items-center gap-2.5 px-3.5 py-2.5 rounded-md border cursor-pointer transition-colors shadow-sm ${
                licenseAccepted
                  ? 'bg-indigo-50/70 border-indigo-400'
                  : licenseWarn
                  ? 'bg-red-50 border-red-400'
                  : 'bg-white border-slate-300 hover:border-slate-400'
              }`}
            >
              <input
                type="checkbox"
                checked={licenseAccepted}
                onChange={(e) => {
                  setLicenseAccepted(e.target.checked);
                  if (e.target.checked) setLicenseWarn(false);
                }}
                className="w-4 h-4 accent-indigo-600 rounded cursor-pointer shrink-0"
              />
              <span className="text-xs font-medium text-slate-900">
                I accept the terms in the License Agreement
              </span>
            </label>

            {licenseWarn && (
              <div className="flex items-center gap-1.5 text-[11px] font-medium text-red-600">
                <AlertCircle className="w-3.5 h-3.5 shrink-0" />
                <span>Please check the license agreement box above to proceed.</span>
              </div>
            )}
          </div>
        )}

        {/* STEP 3: DISCOVERY & INSTALL PATH */}
        {step === 3 && (
          <div className="space-y-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold text-slate-800">
                {scanning
                  ? 'Scanning system sources...'
                  : `${accounts.length} identity(s) found · ${selectedCount} selected`}
              </span>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={scanIdentities}
                  disabled={scanning}
                  className={`${wizardSecondaryBtn} text-[11px] py-1 px-2.5`}
                >
                  <RefreshCw className={`w-3 h-3 ${scanning ? 'animate-spin' : ''}`} />
                  Re-scan
                </button>
                <button
                  type="button"
                  onClick={() => setShowAddForm((v) => !v)}
                  className={`${wizardSecondaryBtn} text-[11px] py-1 px-2.5`}
                >
                  <UserPlus className="w-3 h-3" />
                  Add Account
                </button>
              </div>
            </div>

            {showAddForm && (
              <div className="bg-white border border-indigo-300 rounded-lg p-2.5 space-y-2 shadow-sm">
                <div className="grid grid-cols-12 gap-2">
                  <input
                    className={`${wizardInput} col-span-4 py-1`}
                    placeholder="Username (e.g. takepcssoftware)"
                    value={manualUsername}
                    onChange={(e) => setManualUsername(e.target.value)}
                  />
                  <input
                    className={`${wizardInput} col-span-5 py-1`}
                    placeholder="Email (e.g. user@example.com)"
                    value={manualEmail}
                    onChange={(e) => setManualEmail(e.target.value)}
                  />
                  <select
                    className={`${wizardInput} col-span-3 py-1 cursor-pointer`}
                    value={manualProvider}
                    onChange={(e) => setManualProvider(e.target.value)}
                  >
                    <option value="github">GitHub</option>
                    <option value="gitlab">GitLab</option>
                    <option value="bitbucket">Bitbucket</option>
                    <option value="custom">Custom</option>
                  </select>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <input
                    className={`${wizardInput} py-1 flex-1`}
                    placeholder="Display Name (optional)"
                    value={manualName}
                    onChange={(e) => setManualName(e.target.value)}
                  />
                  <button
                    type="button"
                    onClick={() => setShowAddForm(false)}
                    className="px-2.5 py-1 rounded text-[11px] font-medium text-slate-600 hover:bg-slate-100"
                  >
                    Cancel
                  </button>
                  <button type="button" onClick={handleAddManual} className={`${wizardPrimaryBtn} text-[11px] py-1 px-2.5`}>
                    <Plus className="w-3 h-3" />
                    Add
                  </button>
                </div>
              </div>
            )}

            <div className="bg-white border border-slate-300 rounded-lg overflow-hidden shadow-sm">
              {scanning ? (
                <div className="h-[145px] flex items-center justify-center gap-2 text-xs text-slate-600">
                  <Loader2 className="w-4 h-4 animate-spin text-indigo-600" />
                  <span>Inspecting Git config, GitHub CLI, SSH keys &amp; OS credentials...</span>
                </div>
              ) : accounts.length === 0 ? (
                <div className="h-[145px] flex items-center justify-center px-6 text-center text-xs text-slate-600">
                  No local accounts found. Click <strong>Add Account</strong> above or continue to configure them in Workbench.
                </div>
              ) : (
                <div
                  className={`divide-y divide-slate-200 overflow-y-auto ${
                    showAddForm ? 'max-h-[104px]' : 'max-h-[175px]'
                  }`}
                >
                  {accounts.map((acc, idx) => {
                    const srcInfo = SOURCE_LABELS[acc.source || 'global-git'] || {
                      label: acc.source || 'Git Config',
                      badgeClass: 'bg-slate-100 text-slate-700 border-slate-300',
                    };
                    return (
                      <div
                        key={`${acc.email}-${idx}`}
                        className={`px-3 py-2 flex items-center justify-between gap-2 transition-colors ${
                          acc.selected ? 'bg-white hover:bg-slate-50' : 'bg-slate-100/70 opacity-65'
                        }`}
                      >
                        <label className="flex items-center gap-2.5 min-w-0 flex-1 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={acc.selected}
                            onChange={() => toggleSelected(idx)}
                            className="w-4 h-4 accent-indigo-600 rounded cursor-pointer shrink-0"
                          />
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-1.5 flex-wrap">
                              <span className="text-xs font-semibold text-slate-900 truncate">
                                {acc.displayName || acc.username}
                              </span>
                              <span className="text-[11px] font-mono text-slate-500">
                                @{acc.username}
                              </span>
                              <span
                                className={`inline-flex items-center px-1.5 py-0.5 rounded-full border text-[10px] font-medium leading-none ${srcInfo.badgeClass}`}
                              >
                                {srcInfo.label}
                              </span>
                              {acc.isDefault && (
                                <span className="inline-flex items-center px-1.5 py-0.5 rounded-full border bg-emerald-50 text-emerald-700 border-emerald-200 text-[10px] font-semibold leading-none">
                                  default
                                </span>
                              )}
                            </div>
                            <div className="text-[11px] font-mono text-slate-600 truncate">
                              {acc.email}
                            </div>
                          </div>
                        </label>

                        <div className="flex items-center gap-0.5 shrink-0">
                          <button
                            type="button"
                            onClick={() => markDefault(idx)}
                            className={`p-1 rounded hover:bg-slate-100 ${
                              acc.isDefault ? 'text-amber-500' : 'text-slate-400 hover:text-slate-700'
                            }`}
                            title="Set default"
                          >
                            <Star className={`w-3.5 h-3.5 ${acc.isDefault ? 'fill-current' : ''}`} />
                          </button>
                          {acc.source === 'manual' && (
                            <button
                              type="button"
                              onClick={() => setAccounts((prev) => prev.filter((_, i) => i !== idx))}
                              className="p-1 rounded text-slate-400 hover:text-red-600 hover:bg-red-50"
                              title="Remove"
                            >
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>

            {/* Destination Folder Bar */}
            <div className="space-y-1">
              <label className="block text-[11px] font-semibold text-slate-700">
                Destination Folder
              </label>
              <div className="flex items-center gap-2">
                <input
                  className={`${wizardInput} font-mono text-[11px] flex-1`}
                  value={targetDir}
                  onChange={(e) => setTargetDir(e.target.value)}
                  placeholder="Loading default path..."
                />
                <button
                  type="button"
                  onClick={handleBrowseDir}
                  className={`${wizardSecondaryBtn} shrink-0`}
                >
                  <FolderOpen className="w-3.5 h-3.5 text-slate-600" />
                  Browse...
                </button>
              </div>
            </div>
          </div>
        )}

        {/* STEP 4: INSTALLING */}
        {step === 4 && (
          <div className="space-y-3.5">
            <div className="bg-white border border-slate-200 rounded-lg p-3.5 shadow-sm space-y-2.5">
              <div className="flex items-center justify-between text-xs">
                <div className="flex items-center gap-2 font-semibold text-slate-900 truncate">
                  {progress.error ? (
                    <AlertCircle className="w-4 h-4 text-red-600 shrink-0" />
                  ) : (
                    <Loader2 className="w-4 h-4 text-indigo-600 animate-spin shrink-0" />
                  )}
                  <span className="truncate">{progress.error || progress.message}</span>
                </div>
                <span className="font-mono font-semibold text-indigo-700 shrink-0">
                  {progress.percent}%
                </span>
              </div>

              <div className="w-full h-2.5 rounded-full bg-slate-200 border border-slate-300 overflow-hidden">
                <div
                  className={`h-full transition-all duration-300 ${
                    progress.error ? 'bg-red-500' : 'bg-indigo-600'
                  }`}
                  style={{ width: `${Math.min(100, Math.max(4, progress.percent))}%` }}
                />
              </div>
            </div>

            <div className="bg-white border border-slate-300 rounded-md p-3 h-[178px] overflow-y-auto font-mono text-[11px] space-y-1 shadow-inner select-text">
              {logs.map((line, i) => (
                <div
                  key={`${line}-${i}`}
                  className={line.startsWith('[ERROR]') ? 'text-red-600 font-medium' : 'text-slate-700'}
                >
                  <span className="text-slate-400 mr-2">&gt;</span>
                  {line}
                </div>
              ))}
            </div>
          </div>
        )}

        {/* STEP 5: FINISH */}
        {step === 5 && (
          <div className="space-y-4">
            <div className="bg-white border border-slate-200 rounded-lg p-4 shadow-sm flex items-start gap-3.5">
              <div className="w-10 h-10 rounded-lg bg-emerald-50 border border-emerald-200 flex items-center justify-center shrink-0">
                <CheckCircle2 className="w-5 h-5 text-emerald-600" />
              </div>
              <div className="min-w-0">
                <div className="text-xs font-semibold text-slate-900">
                  GitMultiverse has been installed successfully
                </div>
                <div className="text-[11px] font-mono text-slate-700 bg-slate-100 border border-slate-200 rounded px-2 py-1 mt-1.5 break-all">
                  {targetDir}
                </div>
                <div className="text-[11px] text-slate-600 mt-1.5">
                  {selectedCount} Git identity(s) configured · CLI <code className="font-mono text-slate-900 font-semibold">gitm</code> &amp; shortcuts registered
                </div>
              </div>
            </div>

            <label className="flex items-center gap-2.5 px-3.5 py-2.5 bg-white border border-slate-300 rounded-lg shadow-sm cursor-pointer hover:border-slate-400">
              <input
                type="checkbox"
                checked={launchOnFinish}
                onChange={(e) => setLaunchOnFinish(e.target.checked)}
                className="w-4 h-4 accent-indigo-600 rounded cursor-pointer shrink-0"
              />
              <span className="text-xs font-medium text-slate-900">
                Launch GitMultiverse Desktop after setup closes
              </span>
            </label>

            <p className="text-[11px] text-slate-500">
              Click <strong className="text-slate-800">Finish</strong> to exit the setup wizard.
            </p>
          </div>
        )}
      </main>

      {/* Classic Elevated Silver Wizard Footer */}
      <footer className="h-[52px] shrink-0 bg-[#E8ECF2] border-t border-slate-300 px-6 flex items-center justify-between">
        <span className="text-[11px] font-medium text-slate-500">Step {step} of 5</span>

        <div className="flex items-center gap-2">
          {(step === 2 || step === 3 || (step === 4 && Boolean(progress.error))) && (
            <button type="button" onClick={handleBack} className={wizardSecondaryBtn}>
              <ChevronLeft className="w-3.5 h-3.5" />
              Back
            </button>
          )}

          {step <= 2 && (
            <button type="button" onClick={handleNext} className={wizardPrimaryBtn}>
              Next
              <ChevronRight className="w-3.5 h-3.5" />
            </button>
          )}

          {step === 3 && (
            <button
              type="button"
              disabled={scanning || !targetDir.trim()}
              onClick={handleNext}
              className={wizardPrimaryBtn}
            >
              Install
              <ChevronRight className="w-3.5 h-3.5" />
            </button>
          )}

          {step === 4 && progress.error && (
            <button type="button" onClick={startInstall} className={wizardPrimaryBtn}>
              Retry
            </button>
          )}

          {step === 5 && (
            <button
              type="button"
              disabled={finishing}
              onClick={handleFinish}
              className={`${wizardPrimaryBtn} px-5`}
            >
              {finishing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : null}
              Finish
            </button>
          )}

          {step < 5 && (
            <button
              type="button"
              disabled={isInstallingActively}
              onClick={handleCancel}
              className="inline-flex items-center justify-center rounded-md border border-slate-300 bg-white/70 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-white disabled:opacity-40 cursor-pointer"
            >
              Cancel
            </button>
          )}
        </div>
      </footer>
    </div>
  );
}
