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

const SOURCE_LABELS: Record<string, { label: string; tone: string }> = {
  'global-git': { label: 'Global Git', tone: 'pill-accent' },
  'git-include': { label: 'IncludeIf', tone: 'pill-accent' },
  'local-repo': { label: 'Local Repo', tone: 'pill-ok' },
  'ssh-key': { label: 'SSH Key', tone: 'pill-muted' },
  'git-credentials': { label: 'Git Creds', tone: 'pill-warn' },
  'github-cli': { label: 'GitHub CLI', tone: 'pill-ok' },
  'os-credential': { label: 'OS Cred', tone: 'pill-warn' },
  'saved-vault': { label: 'Saved', tone: 'pill-ok' },
  manual: { label: 'Manual', tone: 'pill-muted' },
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

  return (
    <div className="h-screen w-screen flex flex-col bg-app-bg text-app-text select-none overflow-hidden border border-app-border">
      {/* Compact Installer Dialog Titlebar (No Maximize button -> pure Wizard dialog chrome) */}
      <header className="h-8 shrink-0 bg-app-sidebar border-b border-app-border px-3 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <div className="w-4 h-4 rounded bg-app-accent/20 border border-app-accent/40 flex items-center justify-center shrink-0">
            <GitBranch className="w-2.5 h-2.5 text-app-accent-hover" />
          </div>
          <span className="text-[11px] font-medium text-app-text">GitMultiverse Setup</span>
        </div>

        {wails && (
          <div className="flex items-center gap-0.5 wails-no-drag">
            <button
              type="button"
              onClick={() => windowMinimize()}
              className="w-7 h-6 flex items-center justify-center rounded text-app-muted hover:text-app-text hover:bg-white/5"
              title="Minimize"
            >
              <Minus className="w-3 h-3" />
            </button>
            <button
              type="button"
              disabled={isInstallingActively}
              onClick={handleCancel}
              className="w-7 h-6 flex items-center justify-center rounded text-app-muted hover:text-white hover:bg-red-600 disabled:opacity-40"
              title="Close"
            >
              <X className="w-3 h-3" />
            </button>
          </div>
        )}
      </header>

      {/* Top Wizard Banner + Horizontal Stepper */}
      <div className="shrink-0 bg-app-sidebar/80 border-b border-app-border px-6 py-3.5 space-y-2.5">
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0">
            <h1 className="text-sm font-semibold text-app-text tracking-tight">
              {currentMeta.heading}
            </h1>
            <p className="text-[11px] text-app-muted mt-0.5 truncate">
              {currentMeta.description}
            </p>
          </div>
          <span className="text-[10px] font-mono text-app-dim bg-app-input border border-app-border rounded px-2 py-0.5 shrink-0">
            v2.0.0
          </span>
        </div>

        {/* 5-Step Horizontal Progress Track */}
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
                        ? 'bg-emerald-500/20 border-emerald-500/50 text-emerald-400'
                        : isActive
                        ? 'bg-app-accent border-app-accent text-white'
                        : 'bg-app-input border-app-border text-app-dim'
                    }`}
                  >
                    {isDone ? <Check className="w-2.5 h-2.5" /> : item.id}
                  </div>
                  <span
                    className={`text-[11px] truncate ${
                      isActive
                        ? 'font-medium text-app-text'
                        : isDone
                        ? 'text-app-muted'
                        : 'text-app-dim'
                    }`}
                  >
                    {item.shortLabel}
                  </span>
                </div>
                {idx < STEPS.length - 1 && (
                  <div
                    className={`h-px flex-1 mx-2 ${
                      step > item.id ? 'bg-emerald-500/40' : 'bg-app-border'
                    }`}
                  />
                )}
              </div>
            );
          })}
        </div>
      </div>

      {/* Main Wizard Dialog Body */}
      <main className="flex-1 overflow-y-auto px-6 py-4 bg-app-bg">
        {/* STEP 1: WELCOME */}
        {step === 1 && (
          <div className="space-y-4">
            <div className="surface p-4 flex items-start gap-3.5">
              <div className="w-10 h-10 rounded-lg bg-app-accent/15 border border-app-accent/35 flex items-center justify-center shrink-0">
                <GitBranch className="w-5 h-5 text-app-accent-hover" />
              </div>
              <div>
                <div className="text-xs font-semibold text-app-text">
                  GitMultiverse Desktop &amp; CLI Installer
                </div>
                <p className="text-xs text-app-muted mt-1 leading-relaxed">
                  This wizard will guide you through installing the GitMultiverse Desktop Workbench, the{' '}
                  <code className="font-mono text-[11px] text-app-text">gitm</code> command-line tool, and your multi-account Git identity rules.
                </p>
              </div>
            </div>

            <div className="surface p-4 space-y-2.5">
              <div className="text-[11px] font-semibold uppercase tracking-wider text-app-dim">
                Included Components
              </div>
              <ul className="space-y-2 text-xs text-app-muted">
                <li className="flex items-center gap-2">
                  <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
                  <span>Native Desktop App &amp; System PATH integration (<code className="font-mono text-[11px]">gitm</code> CLI)</span>
                </li>
                <li className="flex items-center gap-2">
                  <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
                  <span>Automatic detection across Git config, SSH keys, GitHub CLI (<code className="font-mono text-[11px]">gh</code>) &amp; OS Credentials</span>
                </li>
                <li className="flex items-center gap-2">
                  <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
                  <span>Full Windows Add/Remove Programs uninstaller removing hooks, PATH &amp; shortcuts cleanly</span>
                </li>
              </ul>
            </div>

            <p className="text-[11px] text-app-dim">
              Click <strong>Next</strong> to review the license agreement and select accounts to import.
            </p>
          </div>
        )}

        {/* STEP 2: LICENSE */}
        {step === 2 && (
          <div className="space-y-3">
            <pre className="h-[205px] overflow-y-auto bg-app-input border border-app-border rounded-md p-3.5 font-mono text-[11px] leading-relaxed text-app-muted whitespace-pre-wrap select-text">
              {MIT_LICENSE_TEXT}
            </pre>

            <label
              className={`flex items-center gap-2.5 px-3 py-2.5 rounded-md border cursor-pointer transition-colors ${
                licenseAccepted
                  ? 'bg-app-accent/10 border-app-accent/40'
                  : licenseWarn
                  ? 'bg-red-500/10 border-red-500/50'
                  : 'bg-app-surface border-app-border hover:border-app-border-strong'
              }`}
            >
              <input
                type="checkbox"
                checked={licenseAccepted}
                onChange={(e) => {
                  setLicenseAccepted(e.target.checked);
                  if (e.target.checked) setLicenseWarn(false);
                }}
                className="w-4 h-4 accent-indigo-500 rounded cursor-pointer shrink-0"
              />
              <span className="text-xs font-medium text-app-text">
                I accept the terms in the License Agreement
              </span>
            </label>

            {licenseWarn && (
              <div className="flex items-center gap-1.5 text-[11px] text-red-400">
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
              <span className="text-xs font-medium text-app-text">
                {scanning
                  ? 'Scanning system sources...'
                  : `${accounts.length} identity(s) found · ${selectedCount} selected`}
              </span>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={scanIdentities}
                  disabled={scanning}
                  className="btn-secondary text-[11px] py-1 px-2.5"
                >
                  <RefreshCw className={`w-3 h-3 ${scanning ? 'animate-spin' : ''}`} />
                  Re-scan
                </button>
                <button
                  type="button"
                  onClick={() => setShowAddForm((v) => !v)}
                  className="btn-secondary text-[11px] py-1 px-2.5"
                >
                  <UserPlus className="w-3 h-3" />
                  Add Account
                </button>
              </div>
            </div>

            {showAddForm && (
              <div className="surface p-2.5 space-y-2 border-app-accent/35">
                <div className="grid grid-cols-12 gap-2">
                  <input
                    className="input col-span-4 text-xs py-1"
                    placeholder="Username (e.g. takepcssoftware)"
                    value={manualUsername}
                    onChange={(e) => setManualUsername(e.target.value)}
                  />
                  <input
                    className="input col-span-5 text-xs py-1"
                    placeholder="Email (e.g. user@example.com)"
                    value={manualEmail}
                    onChange={(e) => setManualEmail(e.target.value)}
                  />
                  <select
                    className="select col-span-3 text-xs py-1"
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
                    className="input text-xs py-1 flex-1"
                    placeholder="Display Name (optional)"
                    value={manualName}
                    onChange={(e) => setManualName(e.target.value)}
                  />
                  <button
                    type="button"
                    onClick={() => setShowAddForm(false)}
                    className="btn-ghost text-[11px] py-1 px-2"
                  >
                    Cancel
                  </button>
                  <button type="button" onClick={handleAddManual} className="btn-primary text-[11px] py-1 px-2.5">
                    <Plus className="w-3 h-3" />
                    Add
                  </button>
                </div>
              </div>
            )}

            <div className="surface overflow-hidden">
              {scanning ? (
                <div className="h-[145px] flex items-center justify-center gap-2 text-xs text-app-muted">
                  <Loader2 className="w-4 h-4 animate-spin text-app-accent" />
                  <span>Inspecting Git config, GitHub CLI, SSH keys &amp; OS credentials...</span>
                </div>
              ) : accounts.length === 0 ? (
                <div className="h-[145px] flex items-center justify-center px-6 text-center text-xs text-app-muted">
                  No local accounts found. Click Add Account above or continue to configure them in Workbench.
                </div>
              ) : (
                <div
                  className={`divide-y divide-app-border overflow-y-auto ${
                    showAddForm ? 'max-h-[104px]' : 'max-h-[175px]'
                  }`}
                >
                  {accounts.map((acc, idx) => {
                    const srcInfo = SOURCE_LABELS[acc.source || 'global-git'] || {
                      label: acc.source || 'Git Config',
                      tone: 'pill-muted',
                    };
                    return (
                      <div
                        key={`${acc.email}-${idx}`}
                        className={`px-3 py-2 flex items-center justify-between gap-2 ${
                          acc.selected ? 'bg-app-surface' : 'bg-app-bg/40 opacity-60'
                        }`}
                      >
                        <label className="flex items-center gap-2.5 min-w-0 flex-1 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={acc.selected}
                            onChange={() => toggleSelected(idx)}
                            className="w-3.5 h-3.5 accent-indigo-500 rounded cursor-pointer shrink-0"
                          />
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-1.5 flex-wrap">
                              <span className="text-xs font-medium text-app-text truncate">
                                {acc.displayName || acc.username}
                              </span>
                              <span className="text-[11px] font-mono text-app-muted">
                                @{acc.username}
                              </span>
                              <span className={srcInfo.tone}>{srcInfo.label}</span>
                              {acc.isDefault && <span className="pill-ok">default</span>}
                            </div>
                            <div className="text-[11px] font-mono text-app-dim truncate">
                              {acc.email}
                            </div>
                          </div>
                        </label>

                        <div className="flex items-center gap-0.5 shrink-0">
                          <button
                            type="button"
                            onClick={() => markDefault(idx)}
                            className={`p-1 rounded hover:bg-app-hover ${
                              acc.isDefault ? 'text-amber-400' : 'text-app-dim hover:text-app-text'
                            }`}
                            title="Set default"
                          >
                            <Star className={`w-3.5 h-3.5 ${acc.isDefault ? 'fill-current' : ''}`} />
                          </button>
                          {acc.source === 'manual' && (
                            <button
                              type="button"
                              onClick={() => setAccounts((prev) => prev.filter((_, i) => i !== idx))}
                              className="p-1 rounded text-app-dim hover:text-red-400 hover:bg-app-hover"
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
              <label className="field-label">Destination Folder</label>
              <div className="flex items-center gap-2">
                <input
                  className="input font-mono text-[11px] py-1.5 flex-1"
                  value={targetDir}
                  onChange={(e) => setTargetDir(e.target.value)}
                  placeholder="Loading default path..."
                />
                <button
                  type="button"
                  onClick={handleBrowseDir}
                  className="btn-secondary text-xs py-1.5 px-3 shrink-0"
                >
                  <FolderOpen className="w-3.5 h-3.5" />
                  Browse...
                </button>
              </div>
            </div>
          </div>
        )}

        {/* STEP 4: INSTALLING */}
        {step === 4 && (
          <div className="space-y-3.5">
            <div className="flex items-center justify-between text-xs">
              <div className="flex items-center gap-2 font-medium text-app-text truncate">
                {progress.error ? (
                  <AlertCircle className="w-4 h-4 text-red-400 shrink-0" />
                ) : (
                  <Loader2 className="w-4 h-4 text-app-accent animate-spin shrink-0" />
                )}
                <span className="truncate">{progress.error || progress.message}</span>
              </div>
              <span className="font-mono text-app-muted shrink-0">{progress.percent}%</span>
            </div>

            <div className="w-full h-2 rounded-full bg-app-input border border-app-border overflow-hidden">
              <div
                className={`h-full transition-all duration-300 ${
                  progress.error ? 'bg-red-500' : 'bg-app-accent'
                }`}
                style={{ width: `${Math.min(100, Math.max(4, progress.percent))}%` }}
              />
            </div>

            <div className="bg-app-input border border-app-border rounded-md p-3 h-[205px] overflow-y-auto font-mono text-[11px] space-y-1 select-text">
              {logs.map((line, i) => (
                <div
                  key={`${line}-${i}`}
                  className={line.startsWith('[ERROR]') ? 'text-red-400' : 'text-app-muted'}
                >
                  <span className="text-app-dim mr-2">&gt;</span>
                  {line}
                </div>
              ))}
            </div>
          </div>
        )}

        {/* STEP 5: FINISH */}
        {step === 5 && (
          <div className="space-y-4">
            <div className="surface p-4 flex items-start gap-3.5">
              <div className="w-10 h-10 rounded-lg bg-emerald-500/15 border border-emerald-500/35 flex items-center justify-center shrink-0">
                <CheckCircle2 className="w-5 h-5 text-emerald-400" />
              </div>
              <div className="min-w-0">
                <div className="text-xs font-semibold text-app-text">
                  GitMultiverse has been installed successfully
                </div>
                <div className="text-[11px] font-mono text-app-muted mt-1 break-all">
                  {targetDir}
                </div>
                <div className="text-[11px] text-app-dim mt-1">
                  {selectedCount} Git identity(s) configured · CLI <code className="font-mono text-app-text">gitm</code> &amp; shortcuts registered
                </div>
              </div>
            </div>

            <label className="flex items-center gap-2.5 px-3 py-2.5 surface cursor-pointer hover:border-app-border-strong">
              <input
                type="checkbox"
                checked={launchOnFinish}
                onChange={(e) => setLaunchOnFinish(e.target.checked)}
                className="w-4 h-4 accent-indigo-500 rounded cursor-pointer shrink-0"
              />
              <span className="text-xs font-medium text-app-text">
                Launch GitMultiverse Desktop after setup closes
              </span>
            </label>

            <p className="text-[11px] text-app-dim">
              Click <strong>Finish</strong> to exit the setup wizard.
            </p>
          </div>
        )}
      </main>

      {/* Classic Installer Bottom Footer */}
      <footer className="h-[52px] shrink-0 bg-app-sidebar border-t border-app-border px-6 flex items-center justify-between">
        <span className="text-[11px] text-app-dim">Step {step} of 5</span>

        <div className="flex items-center gap-2">
          {(step === 2 || step === 3 || (step === 4 && Boolean(progress.error))) && (
            <button type="button" onClick={handleBack} className="btn-secondary text-xs py-1.5 px-3">
              <ChevronLeft className="w-3.5 h-3.5" />
              Back
            </button>
          )}

          {step <= 2 && (
            <button type="button" onClick={handleNext} className="btn-primary text-xs py-1.5 px-4">
              Next
              <ChevronRight className="w-3.5 h-3.5" />
            </button>
          )}

          {step === 3 && (
            <button
              type="button"
              disabled={scanning || !targetDir.trim()}
              onClick={handleNext}
              className="btn-primary text-xs py-1.5 px-4"
            >
              Install
              <ChevronRight className="w-3.5 h-3.5" />
            </button>
          )}

          {step === 4 && progress.error && (
            <button type="button" onClick={startInstall} className="btn-primary text-xs py-1.5 px-4">
              Retry
            </button>
          )}

          {step === 5 && (
            <button
              type="button"
              disabled={finishing}
              onClick={handleFinish}
              className="btn-primary text-xs py-1.5 px-5"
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
              className="btn-ghost text-xs py-1.5 px-3"
            >
              Cancel
            </button>
          )}
        </div>
      </footer>
    </div>
  );
}
