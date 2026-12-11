import { useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  FolderOpen,
  GitBranch,
  KeyRound,
  Loader2,
  Minus,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Square,
  Star,
  Terminal,
  Trash2,
  UserPlus,
  X,
  AlertCircle,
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
  windowToggleMaximize,
} from '../api';
import type { Account, InstallProgress, SetupAccountSelection } from '../api/types';
import { useToast } from '../components/Toast';

interface SetupWizardViewProps {
  onEnterWorkbench: () => void;
}

type WizardStep = 1 | 2 | 3 | 4 | 5;

const STEPS: { id: WizardStep; title: string; subtitle: string }[] = [
  { id: 1, title: 'Welcome', subtitle: 'Overview & architecture' },
  { id: 2, title: 'License', subtitle: 'MIT open-source terms' },
  { id: 3, title: 'Discovery', subtitle: 'Accounts & install path' },
  { id: 4, title: 'Installing', subtitle: 'CLI, PATH & vault' },
  { id: 5, title: 'Complete', subtitle: 'Ready for launch' },
];

const SOURCE_LABELS: Record<string, { label: string; tone: string }> = {
  'global-git': { label: 'Global Git', tone: 'pill-accent' },
  'git-include': { label: 'IncludeIf Profile', tone: 'pill-accent' },
  'local-repo': { label: 'Local Repo', tone: 'pill-ok' },
  'ssh-key': { label: 'SSH Key', tone: 'pill-muted' },
  'git-credentials': { label: 'Git Credentials', tone: 'pill-warn' },
  'github-cli': { label: 'GitHub CLI (gh)', tone: 'pill-ok' },
  'os-credential': { label: 'OS Credential', tone: 'pill-warn' },
  'saved-vault': { label: 'Saved Vault', tone: 'pill-ok' },
  manual: { label: 'Manual Entry', tone: 'pill-muted' },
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
  const [manualType, setManualType] = useState('personal');

  const [progress, setProgress] = useState<InstallProgress>({
    step: 0,
    totalSteps: 10,
    message: 'Preparing installer...',
    percent: 0,
    done: false,
    error: '',
  });
  const [logs, setLogs] = useState<string[]>([]);
  const [launching, setLaunching] = useState(false);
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
      toast('Enter a valid email address for the Git identity.', 'error');
      return;
    }
    if (!username) {
      toast('Enter a username or handle for this account.', 'error');
      return;
    }
    const exists = accounts.some((a) => a.email.toLowerCase() === email.toLowerCase());
    if (exists) {
      toast('An account with that email is already in your setup list.', 'info');
      return;
    }
    const nextItem: SetupAccountSelection = {
      name: `${manualProvider}-${username}`,
      displayName: name,
      username,
      email,
      provider: manualProvider,
      accountType: manualType,
      source: 'manual',
      isDefault: accounts.length === 0,
      selected: true,
    };
    setAccounts((prev) => [...prev, nextItem]);
    setManualName('');
    setManualEmail('');
    setManualUsername('');
    setShowAddForm(false);
    toast(`Added ${name} (${email}) to setup queue`, 'success');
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
    setLogs(['Starting GitMultiverse installation pipeline...']);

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

  const handleLaunchWorkbench = async () => {
    setLaunching(true);
    try {
      const switchedInPlace = await launchInstalledAppAndQuit(targetDir);
      if (switchedInPlace) {
        onEnterWorkbench();
      }
    } catch (err) {
      toast(String(err), 'error');
      setLaunching(false);
    }
  };

  return (
    <div className="h-screen w-screen flex flex-col bg-app-bg text-app-text select-none overflow-hidden">
      {/* Frameless Enterprise Titlebar */}
      <header className="h-9 shrink-0 bg-app-sidebar border-b border-app-border px-3 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2.5 min-w-0">
          <div className="w-5 h-5 rounded bg-app-accent/20 border border-app-accent/40 flex items-center justify-center shrink-0">
            <GitBranch className="w-3.5 h-3.5 text-app-accent-hover" />
          </div>
          <span className="text-xs font-semibold tracking-tight text-app-text">GitMultiverse</span>
          <span className="pill-accent">Setup Assistant</span>
          <span className="text-[11px] font-mono text-app-dim">v2.0.0</span>
        </div>

        {wails && (
          <div className="flex items-center gap-0.5 wails-no-drag">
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
              className="w-8 h-7 flex items-center justify-center rounded text-app-muted hover:text-white hover:bg-red-600"
              title="Close"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        )}
      </header>

      {/* Main 2-Zone Installer Shell */}
      <div className="flex-1 flex min-h-0">
        {/* Left Navigation Sidebar */}
        <aside className="w-64 shrink-0 bg-app-sidebar border-r border-app-border p-5 flex flex-col justify-between">
          <div>
            <div className="text-[10px] font-semibold uppercase tracking-widest text-app-dim mb-4 px-2">
              Setup Steps
            </div>
            <nav className="space-y-1.5">
              {STEPS.map((item) => {
                const isDone = step > item.id;
                const isActive = step === item.id;
                const canJump = step <= 3 && item.id <= 3 && (item.id < step || (item.id === 2 && step === 1));
                return (
                  <button
                    key={item.id}
                    type="button"
                    disabled={!canJump && !isActive}
                    onClick={() => {
                      if (canJump) setStep(item.id);
                    }}
                    className={`w-full flex items-center gap-3 px-2.5 py-2.5 rounded-lg text-left transition-colors ${
                      isActive
                        ? 'bg-app-accent/15 border border-app-accent/35 text-app-text'
                        : isDone
                        ? 'text-app-text hover:bg-app-hover/70 border border-transparent'
                        : 'text-app-dim border border-transparent cursor-default'
                    }`}
                  >
                    <div
                      className={`w-6 h-6 rounded-full flex items-center justify-center text-[11px] font-semibold shrink-0 border ${
                        isDone
                          ? 'bg-emerald-500/15 border-emerald-500/40 text-emerald-400'
                          : isActive
                          ? 'bg-app-accent text-white border-app-accent'
                          : 'bg-app-input border-app-border text-app-dim'
                      }`}
                    >
                      {isDone ? <CheckCircle2 className="w-3.5 h-3.5" /> : item.id}
                    </div>
                    <div className="min-w-0">
                      <div className="text-xs font-medium leading-tight truncate">{item.title}</div>
                      <div className="text-[11px] text-app-dim truncate mt-0.5">{item.subtitle}</div>
                    </div>
                  </button>
                );
              })}
            </nav>
          </div>

          <div className="surface p-3.5 space-y-2">
            <div className="flex items-center gap-2 text-xs font-medium text-app-text">
              <ShieldCheck className="w-4 h-4 text-emerald-400 shrink-0" />
              <span>Clean Lifecycle Guarantee</span>
            </div>
            <p className="text-[11px] text-app-muted leading-relaxed">
              Every shortcut, PATH entry, Git hook, and registry uninstall key is cleanly tracked and removed on uninstall.
            </p>
          </div>
        </aside>

        {/* Right Canvas + Action Bar */}
        <main className="flex-1 flex flex-col min-w-0 bg-app-bg">
          <div className="flex-1 overflow-y-auto px-10 py-8">
            <div className="max-w-3xl mx-auto">
              {/* STEP 1: WELCOME */}
              {step === 1 && (
                <div className="space-y-6">
                  <div>
                    <div className="pill-accent mb-3">Enterprise Git Identity &amp; Credential Workbench</div>
                    <h1 className="text-2xl font-semibold text-app-text tracking-tight">
                      Welcome to GitMultiverse Setup
                    </h1>
                    <p className="text-sm text-app-muted mt-2 leading-relaxed max-w-2xl">
                      Install the native GitMultiverse Desktop Workbench and <code className="text-xs font-mono bg-app-surface px-1.5 py-0.5 rounded border border-app-border text-app-text">gitm</code> CLI toolchain. Eliminate <code className="text-xs font-mono text-amber-300">403 Permission Denied</code> push errors and manage multiple GitHub, GitLab, Bitbucket, and custom Git identities effortlessly.
                    </p>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                    <div className="surface p-4 space-y-2">
                      <div className="w-8 h-8 rounded-lg bg-app-accent/15 border border-app-accent/30 flex items-center justify-center">
                        <Sparkles className="w-4 h-4 text-app-accent-hover" />
                      </div>
                      <h3 className="text-sm font-medium text-app-text">403 Rescue Inspector</h3>
                      <p className="text-xs text-app-muted leading-relaxed">
                        Inspects local, includeIf, global, OS credential helpers, and SSH aliases to isolate and resolve push blocks.
                      </p>
                    </div>

                    <div className="surface p-4 space-y-2">
                      <div className="w-8 h-8 rounded-lg bg-emerald-500/15 border border-emerald-500/30 flex items-center justify-center">
                        <KeyRound className="w-4 h-4 text-emerald-400" />
                      </div>
                      <h3 className="text-sm font-medium text-app-text">Isolated Auth &amp; PAT Vault</h3>
                      <p className="text-xs text-app-muted leading-relaxed">
                        Per-account HTTPS credential helper (<code className="font-mono text-[11px]">gitm credential</code>) and dedicated SSH key routing.
                      </p>
                    </div>

                    <div className="surface p-4 space-y-2">
                      <div className="w-8 h-8 rounded-lg bg-sky-500/15 border border-sky-500/30 flex items-center justify-center">
                        <Terminal className="w-4 h-4 text-sky-400" />
                      </div>
                      <h3 className="text-sm font-medium text-app-text">Unified Desktop + CLI</h3>
                      <p className="text-xs text-app-muted leading-relaxed">
                        Zero background console popups, instant <code className="font-mono text-[11px]">gitm switch</code> commands, and clean OS uninstallation.
                      </p>
                    </div>
                  </div>
                </div>
              )}

              {/* STEP 2: LICENSE AGREEMENT */}
              {step === 2 && (
                <div className="space-y-5">
                  <div>
                    <h1 className="text-xl font-semibold text-app-text tracking-tight">
                      License Agreement
                    </h1>
                    <p className="text-xs text-app-muted mt-1">
                      Review the MIT open-source license terms before selecting accounts and installation path.
                    </p>
                  </div>

                  <pre className="h-64 overflow-y-auto bg-app-input border border-app-border rounded-lg p-4 font-mono text-xs leading-relaxed text-app-muted whitespace-pre-wrap select-text">
                    {MIT_LICENSE_TEXT}
                  </pre>

                  <label
                    className={`flex items-start gap-3 p-3.5 rounded-lg border cursor-pointer transition-colors ${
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
                      className="mt-0.5 w-4 h-4 accent-indigo-500 rounded cursor-pointer"
                    />
                    <div>
                      <div className="text-xs font-medium text-app-text">
                        I accept the terms of the MIT License agreement
                      </div>
                      <div className="text-[11px] text-app-dim mt-0.5">
                        Required to install binaries, PATH hooks, and local identity profiles.
                      </div>
                    </div>
                  </label>

                  {licenseWarn && (
                    <div className="flex items-center gap-2 text-xs text-red-400">
                      <AlertCircle className="w-4 h-4 shrink-0" />
                      <span>Please check the license acceptance box above to continue.</span>
                    </div>
                  )}
                </div>
              )}

              {/* STEP 3: DISCOVERY & DESTINATION */}
              {step === 3 && (
                <div className="space-y-5">
                  <div className="flex items-start justify-between gap-4">
                    <div>
                      <h1 className="text-xl font-semibold text-app-text tracking-tight">
                        Discovered Git Identities &amp; Install Path
                      </h1>
                      <p className="text-xs text-app-muted mt-1">
                        Scanned Global Git, <code className="font-mono text-[11px]">includeIf</code> profiles, local repos, SSH keys, <code className="font-mono text-[11px]">.git-credentials</code>, GitHub CLI (<code className="font-mono text-[11px]">gh</code>), and OS Credential Manager.
                      </p>
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      <button
                        type="button"
                        onClick={scanIdentities}
                        disabled={scanning}
                        className="btn-secondary text-xs"
                      >
                        <RefreshCw className={`w-3.5 h-3.5 ${scanning ? 'animate-spin' : ''}`} />
                        Re-scan
                      </button>
                      <button
                        type="button"
                        onClick={() => setShowAddForm((v) => !v)}
                        className="btn-secondary text-xs"
                      >
                        <UserPlus className="w-3.5 h-3.5" />
                        Add Account
                      </button>
                    </div>
                  </div>

                  {/* Manual Add Account Panel */}
                  {showAddForm && (
                    <div className="surface p-4 space-y-3 border-app-accent/35">
                      <div className="flex items-center justify-between">
                        <span className="text-xs font-semibold text-app-text">Add Missing Account Manually</span>
                        <button
                          type="button"
                          onClick={() => setShowAddForm(false)}
                          className="text-xs text-app-muted hover:text-app-text"
                        >
                          Cancel
                        </button>
                      </div>
                      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                        <div>
                          <label className="field-label">Git Username / Handle</label>
                          <input
                            className="input"
                            placeholder="e.g. takepcssoftware"
                            value={manualUsername}
                            onChange={(e) => setManualUsername(e.target.value)}
                          />
                        </div>
                        <div>
                          <label className="field-label">Commit Email</label>
                          <input
                            className="input"
                            placeholder="e.g. user@example.com"
                            value={manualEmail}
                            onChange={(e) => setManualEmail(e.target.value)}
                          />
                        </div>
                        <div>
                          <label className="field-label">Display Name</label>
                          <input
                            className="input"
                            placeholder="Optional (defaults to username)"
                            value={manualName}
                            onChange={(e) => setManualName(e.target.value)}
                          />
                        </div>
                        <div className="grid grid-cols-2 gap-2">
                          <div>
                            <label className="field-label">Provider</label>
                            <select
                              className="select"
                              value={manualProvider}
                              onChange={(e) => setManualProvider(e.target.value)}
                            >
                              <option value="github">GitHub</option>
                              <option value="gitlab">GitLab</option>
                              <option value="bitbucket">Bitbucket</option>
                              <option value="gitea">Gitea</option>
                              <option value="custom">Custom</option>
                            </select>
                          </div>
                          <div>
                            <label className="field-label">Scope Type</label>
                            <select
                              className="select"
                              value={manualType}
                              onChange={(e) => setManualType(e.target.value)}
                            >
                              <option value="personal">Personal</option>
                              <option value="work">Work</option>
                              <option value="shared">Shared</option>
                            </select>
                          </div>
                        </div>
                      </div>
                      <div className="flex justify-end">
                        <button type="button" onClick={handleAddManual} className="btn-primary text-xs">
                          <Plus className="w-3.5 h-3.5" />
                          Add to Setup List
                        </button>
                      </div>
                    </div>
                  )}

                  {/* Discovered Accounts List */}
                  <div className="surface overflow-hidden">
                    <div className="px-4 py-2.5 border-b border-app-border flex items-center justify-between bg-app-sidebar/50">
                      <span className="text-xs font-medium text-app-text">
                        {scanning
                          ? 'Scanning system sources...'
                          : `${accounts.length} account(s) detected · ${selectedCount} selected to import`}
                      </span>
                      <span className="text-[11px] text-app-dim">Click star to mark default identity</span>
                    </div>

                    {scanning ? (
                      <div className="p-8 flex items-center justify-center gap-2.5 text-xs text-app-muted">
                        <Loader2 className="w-4 h-4 animate-spin text-app-accent" />
                        <span>Inspecting Git configs, CLI auth hosts, SSH keys, and OS credentials...</span>
                      </div>
                    ) : accounts.length === 0 ? (
                      <div className="p-6 text-center space-y-2">
                        <p className="text-xs text-app-muted">
                          No existing Git accounts were discovered automatically. Click <strong>Add Account</strong> above to configure one now, or continue to set up later in the Workbench.
                        </p>
                      </div>
                    ) : (
                      <div className="divide-y divide-app-border max-h-64 overflow-y-auto">
                        {accounts.map((acc, idx) => {
                          const srcInfo = SOURCE_LABELS[acc.source || 'global-git'] || {
                            label: acc.source || 'Git Config',
                            tone: 'pill-muted',
                          };
                          return (
                            <div
                              key={`${acc.email}-${idx}`}
                              className={`px-4 py-3 flex items-center justify-between gap-3 transition-colors ${
                                acc.selected ? 'bg-app-surface' : 'bg-app-bg/40 opacity-60'
                              }`}
                            >
                              <label className="flex items-center gap-3 min-w-0 flex-1 cursor-pointer">
                                <input
                                  type="checkbox"
                                  checked={acc.selected}
                                  onChange={() => toggleSelected(idx)}
                                  className="w-4 h-4 accent-indigo-500 rounded cursor-pointer shrink-0"
                                />
                                <div className="min-w-0">
                                  <div className="flex items-center gap-2 flex-wrap">
                                    <span className="text-xs font-semibold text-app-text truncate">
                                      {acc.displayName || acc.username || acc.name}
                                    </span>
                                    <span className="text-[11px] font-mono text-app-muted">
                                      @{acc.username}
                                    </span>
                                    <span className={srcInfo.tone}>{srcInfo.label}</span>
                                    {acc.isDefault && <span className="pill-ok">default</span>}
                                  </div>
                                  <div className="text-[11px] font-mono text-app-dim truncate mt-0.5">
                                    {acc.email} · {acc.provider}
                                  </div>
                                </div>
                              </label>

                              <div className="flex items-center gap-1 shrink-0">
                                <button
                                  type="button"
                                  onClick={() => markDefault(idx)}
                                  className={`p-1.5 rounded hover:bg-app-hover ${
                                    acc.isDefault ? 'text-amber-400' : 'text-app-dim hover:text-app-text'
                                  }`}
                                  title="Set as default account"
                                >
                                  <Star className={`w-3.5 h-3.5 ${acc.isDefault ? 'fill-current' : ''}`} />
                                </button>
                                {acc.source === 'manual' && (
                                  <button
                                    type="button"
                                    onClick={() =>
                                      setAccounts((prev) => prev.filter((_, i) => i !== idx))
                                    }
                                    className="p-1.5 rounded text-app-dim hover:text-red-400 hover:bg-app-hover"
                                    title="Remove manual entry"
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

                  {/* Destination Path */}
                  <div className="surface p-4 space-y-2">
                    <label className="field-label">Installation Directory</label>
                    <div className="flex items-center gap-2">
                      <input
                        className="input font-mono text-xs flex-1"
                        value={targetDir}
                        onChange={(e) => setTargetDir(e.target.value)}
                        placeholder="Loading default install directory..."
                      />
                      <button type="button" onClick={handleBrowseDir} className="btn-secondary text-xs shrink-0">
                        <FolderOpen className="w-3.5 h-3.5" />
                        Browse...
                      </button>
                    </div>
                  </div>
                </div>
              )}

              {/* STEP 4: INSTALLING */}
              {step === 4 && (
                <div className="space-y-6">
                  <div>
                    <h1 className="text-xl font-semibold text-app-text tracking-tight">
                      {progress.error ? 'Installation Interrupted' : 'Installing GitMultiverse'}
                    </h1>
                    <p className="text-xs text-app-muted mt-1 font-mono truncate">{targetDir}</p>
                  </div>

                  <div className="surface p-5 space-y-4">
                    <div className="flex items-center justify-between text-xs">
                      <div className="flex items-center gap-2 font-medium text-app-text">
                        {progress.error ? (
                          <AlertCircle className="w-4 h-4 text-red-400 shrink-0" />
                        ) : (
                          <Loader2 className="w-4 h-4 text-app-accent animate-spin shrink-0" />
                        )}
                        <span>{progress.error || progress.message}</span>
                      </div>
                      <span className="font-mono text-app-muted">{progress.percent}%</span>
                    </div>

                    <div className="w-full h-2 rounded-full bg-app-input border border-app-border overflow-hidden">
                      <div
                        className={`h-full transition-all duration-300 ${
                          progress.error ? 'bg-red-500' : 'bg-app-accent'
                        }`}
                        style={{ width: `${Math.min(100, Math.max(4, progress.percent))}%` }}
                      />
                    </div>

                    <div className="bg-app-input border border-app-border rounded-lg p-3.5 h-52 overflow-y-auto font-mono text-[11px] space-y-1.5 select-text">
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
                </div>
              )}

              {/* STEP 5: COMPLETE */}
              {step === 5 && (
                <div className="space-y-6">
                  <div className="flex items-start gap-4">
                    <div className="w-11 h-11 rounded-xl bg-emerald-500/15 border border-emerald-500/35 flex items-center justify-center shrink-0">
                      <CheckCircle2 className="w-6 h-6 text-emerald-400" />
                    </div>
                    <div>
                      <div className="pill-ok mb-2">Installation Succeeded</div>
                      <h1 className="text-2xl font-semibold text-app-text tracking-tight">
                        GitMultiverse is Ready
                      </h1>
                      <p className="text-xs text-app-muted mt-1 leading-relaxed">
                        Installed desktop executable, <code className="font-mono text-app-text">gitm</code> CLI, background interceptor, Start Menu &amp; Desktop shortcuts, and uninstaller metadata.
                      </p>
                    </div>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                    <div className="surface p-4 space-y-1.5">
                      <div className="text-[11px] uppercase tracking-wider text-app-dim font-semibold">
                        Install Location
                      </div>
                      <div className="text-xs font-mono text-app-text break-all">{targetDir}</div>
                    </div>
                    <div className="surface p-4 space-y-1.5">
                      <div className="text-[11px] uppercase tracking-wider text-app-dim font-semibold">
                        Configured Profiles
                      </div>
                      <div className="text-xs text-app-text">
                        {selectedCount} Git account(s) queued &amp; SSH keys scanned
                      </div>
                    </div>
                  </div>

                  <div className="surface p-4 space-y-2">
                    <div className="text-xs font-medium text-app-text">Quick CLI Verification Commands</div>
                    <div className="bg-app-input border border-app-border rounded-md p-3 font-mono text-xs text-app-muted space-y-1 select-text">
                      <div>$ gitm status</div>
                      <div>$ gitm account list</div>
                      <div>$ gitm doctor</div>
                    </div>
                  </div>
                </div>
              )}
            </div>
          </div>

          {/* Fixed Bottom Navigation Footer */}
          <footer className="h-14 shrink-0 bg-app-sidebar border-t border-app-border px-10 flex items-center justify-between">
            <div className="text-xs text-app-dim">
              {step <= 3 && `Step ${step} of 5`}
              {step === 4 && (progress.error ? 'Setup encountered an error' : 'Applying installation steps...')}
              {step === 5 && 'Ready to launch'}
            </div>

            <div className="flex items-center gap-2.5">
              {(step === 2 || step === 3 || (step === 4 && Boolean(progress.error))) && (
                <button type="button" onClick={handleBack} className="btn-secondary">
                  <ChevronLeft className="w-4 h-4" />
                  Back
                </button>
              )}

              {step === 1 && (
                <button type="button" onClick={handleNext} className="btn-primary">
                  Next
                  <ChevronRight className="w-4 h-4" />
                </button>
              )}

              {step === 2 && (
                <button type="button" onClick={handleNext} className="btn-primary">
                  Next
                  <ChevronRight className="w-4 h-4" />
                </button>
              )}

              {step === 3 && (
                <button
                  type="button"
                  disabled={scanning || !targetDir.trim()}
                  onClick={handleNext}
                  className="btn-primary"
                >
                  Install GitMultiverse
                  <ChevronRight className="w-4 h-4" />
                </button>
              )}

              {step === 4 && progress.error && (
                <button type="button" onClick={startInstall} className="btn-primary">
                  Retry Install
                </button>
              )}

              {step === 5 && (
                <button
                  type="button"
                  disabled={launching}
                  onClick={handleLaunchWorkbench}
                  className="btn-primary"
                >
                  {launching ? (
                    <Loader2 className="w-4 h-4 animate-spin" />
                  ) : (
                    <GitBranch className="w-4 h-4" />
                  )}
                  Launch GitMultiverse Workbench
                </button>
              )}
            </div>
          </footer>
        </main>
      </div>
    </div>
  );
}
