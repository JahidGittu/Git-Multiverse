import { useState, useEffect, useCallback } from 'react';
import { runInstallation, getInstallProgress, importGitAccounts, discoverSSHKeys } from '../api';
import type { SSHKey, InstallProgress } from '../api/types';
import { useToast } from '../components/Toast';

type Step = 'welcome' | 'license' | 'location' | 'import' | 'installing' | 'finish';

const STEPS: Step[] = ['welcome', 'license', 'location', 'import', 'installing', 'finish'];

const LICENSE_TEXT = `GitMultiverse License Agreement

Copyright (c) 2024 GitMultiverse Team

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
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.

By proceeding with the installation, you accept these terms.`;

export default function InstallerWizard() {
  const [step, setStep] = useState<Step>('welcome');
  const [accepted, setAccepted] = useState(false);
  const [installPath, setInstallPath] = useState('C:\\Program Files\\GitMultiverse');
  const [importedAccounts, setImportedAccounts] = useState(0);
  const [discoveredKeys, setDiscoveredKeys] = useState<SSHKey[]>([]);
  const [progress, setProgress] = useState<InstallProgress | null>(null);
  const { toast } = useToast();

  const stepIdx = STEPS.indexOf(step);

  const next = () => {
    if (stepIdx < STEPS.length - 1) setStep(STEPS[stepIdx + 1]);
  };

  const back = () => {
    if (stepIdx > 0) setStep(STEPS[stepIdx - 1]);
  };

  return (
    <div className="h-screen flex bg-brand-bg">
      {/* Left Banner */}
      <div className="w-[280px] min-w-[280px] bg-gradient-to-b from-brand-accent via-indigo-600 to-purple-700 flex flex-col justify-between p-8">
        <div>
          <div className="w-12 h-12 rounded-xl bg-white/20 flex items-center justify-center mb-6">
            <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="white" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
              <circle cx="12" cy="12" r="3"/>
              <path d="M12 3v6m0 6v6"/>
              <path d="M5.6 5.6l4.3 4.3m4.2 4.2l4.3 4.3"/>
              <path d="M18.4 5.6l-4.3 4.3m-4.2 4.2L5.6 18.4"/>
            </svg>
          </div>
          <h1 className="text-2xl font-bold text-white">GitMultiverse</h1>
          <p className="text-white/70 text-sm mt-2">Setup Wizard</p>

          <div className="mt-10 space-y-3">
            {STEPS.map((s, i) => (
              <div key={s} className={`flex items-center gap-3 ${i <= stepIdx ? 'text-white' : 'text-white/40'}`}>
                <div className={`w-6 h-6 rounded-full flex items-center justify-center text-xs font-bold border ${
                  i < stepIdx ? 'bg-white/20 border-white/40' :
                  i === stepIdx ? 'bg-white text-brand-accent border-white' :
                  'border-white/30'
                }`}>
                  {i < stepIdx ? (
                    <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3"><polyline points="20 6 9 17 4 12"/></svg>
                  ) : i + 1}
                </div>
                <span className="text-sm font-medium capitalize">{s === 'installing' ? 'Install' : s}</span>
              </div>
            ))}
          </div>
        </div>

        <p className="text-white/40 text-xs">v1.1.0</p>
      </div>

      {/* Content */}
      <div className="flex-1 flex flex-col">
        <div className="flex-1 flex items-center justify-center p-10">
          <div className="w-full max-w-xl fade-in">
            {step === 'welcome' && <WelcomeStep />}
            {step === 'license' && <LicenseStep accepted={accepted} onAccept={setAccepted} />}
            {step === 'location' && <LocationStep path={installPath} onPathChange={setInstallPath} />}
            {step === 'import' && <ImportStep onImported={setImportedAccounts} onKeysDiscovered={setDiscoveredKeys} importedCount={importedAccounts} discoveredKeys={discoveredKeys} />}
            {step === 'installing' && <InstallingStep targetDir={installPath} progress={progress} setProgress={setProgress} onDone={next} />}
            {step === 'finish' && <FinishStep importedCount={importedAccounts} keysCount={discoveredKeys.length} />}
          </div>
        </div>

        {/* Bottom Navigation */}
        <div className="px-10 py-6 border-t border-brand-border flex items-center justify-between">
          <button
            className="btn-ghost"
            onClick={() => { if (step === 'welcome') window.close?.(); else back(); }}
            disabled={step === 'installing' || step === 'finish'}
          >
            {step === 'welcome' ? 'Cancel' : 'Back'}
          </button>

          {step !== 'finish' && step !== 'installing' && (
            <button
              className="btn-primary px-8"
              onClick={() => {
                if (step === 'license' && !accepted) { toast('Accept the license to continue', 'warning'); return; }
                if (step === 'import') {
                  setStep('installing');
                  return;
                }
                next();
              }}
            >
              {step === 'import' ? 'Install' : 'Next'}
            </button>
          )}

          {step === 'finish' && (
            <button className="btn-primary px-8" onClick={() => { window.location.href = '/'; }}>
              Launch GitMultiverse
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

function WelcomeStep() {
  return (
    <div className="text-center">
      <div className="w-20 h-20 mx-auto rounded-2xl bg-brand-accent/10 flex items-center justify-center mb-6">
        <svg width="36" height="36" viewBox="0 0 24 24" fill="none" stroke="#6366F1" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="12" cy="12" r="3"/>
          <path d="M12 3v6m0 6v6"/>
          <path d="M5.6 5.6l4.3 4.3m4.2 4.2l4.3 4.3"/>
          <path d="M18.4 5.6l-4.3 4.3m-4.2 4.2L5.6 18.4"/>
        </svg>
      </div>
      <h2 className="text-2xl font-bold text-brand-text-primary">Welcome to GitMultiverse</h2>
      <p className="text-brand-text-secondary mt-3 max-w-md mx-auto">
        The ultimate multi-account Git identity manager. This wizard will import your Git accounts, set up the CLI, configure your environment, and install all features.
      </p>
      <div className="mt-8 grid grid-cols-2 gap-3 text-left max-w-md mx-auto">
        {['Import existing Git accounts', 'CLI + shell prompt setup', 'Default identity configured', 'SSH keys & environment ready'].map((f) => (
          <div key={f} className="flex items-center gap-2 text-sm text-brand-text-secondary">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="#10B981" strokeWidth="2.5"><polyline points="20 6 9 17 4 12"/></svg>
            {f}
          </div>
        ))}
      </div>
    </div>
  );
}

function LicenseStep({ accepted, onAccept }: { accepted: boolean; onAccept: (v: boolean) => void }) {
  return (
    <div>
      <h2 className="text-xl font-bold text-brand-text-primary mb-4">License Agreement</h2>
      <div className="bg-brand-bg border border-brand-border rounded-lg p-4 h-64 overflow-y-auto">
        <pre className="text-xs text-brand-text-secondary whitespace-pre-wrap font-sans">{LICENSE_TEXT}</pre>
      </div>
      <label className="flex items-center gap-3 mt-4 cursor-pointer">
        <input type="checkbox" checked={accepted} onChange={(e) => onAccept(e.target.checked)} className="w-4 h-4 rounded border-brand-border" />
        <span className="text-sm text-brand-text-primary">I accept the terms of the license agreement</span>
      </label>
    </div>
  );
}

function LocationStep({ path, onPathChange }: { path: string; onPathChange: (v: string) => void }) {
  return (
    <div>
      <h2 className="text-xl font-bold text-brand-text-primary mb-4">Installation Location</h2>
      <p className="text-sm text-brand-text-secondary mb-4">Choose where GitMultiverse will be installed.</p>
      <div>
        <label className="label">Install Directory</label>
        <input className="input" value={path} onChange={(e) => onPathChange(e.target.value)} />
      </div>
      <div className="mt-4 p-3 rounded-lg bg-brand-accent/5 border border-brand-accent/20">
        <p className="text-xs text-brand-text-secondary">
          Components to be installed:
        </p>
        <ul className="mt-2 space-y-1 text-xs text-brand-text-primary">
          <li>GitMultiverse.exe (main application)</li>
          <li>gitm.exe (CLI tool, added to PATH)</li>
          <li>gitmultiverse-server.exe (background service)</li>
          <li>git-interceptor.exe (smart Git wrapper)</li>
        </ul>
      </div>
    </div>
  );
}

function ImportStep({ onImported, onKeysDiscovered, importedCount, discoveredKeys }: {
  onImported: (n: number) => void;
  onKeysDiscovered: (k: SSHKey[]) => void;
  importedCount: number;
  discoveredKeys: SSHKey[];
}) {
  const [scanning, setScanning] = useState(false);
  const [scanned, setScanned] = useState(false);
  const { toast } = useToast();

  const handleScan = async () => {
    setScanning(true);
    try {
      const [count, keys] = await Promise.all([importGitAccounts(), discoverSSHKeys()]);
      onImported(count);
      onKeysDiscovered(keys || []);
      setScanned(true);
      toast('Scan complete', 'success');
    } catch { toast('Scan failed', 'error'); }
    setScanning(false);
  };

  // Auto-scan when step is shown (preview what will be imported during install)
  useEffect(() => {
    let cancelled = false;
    const doScan = async () => {
      setScanning(true);
      try {
        const [count, keys] = await Promise.all([importGitAccounts(), discoverSSHKeys()]);
        if (!cancelled) {
          onImported(count);
          onKeysDiscovered(keys || []);
          setScanned(true);
          toast('Scan complete', 'success');
        }
      } catch {
        if (!cancelled) toast('Scan failed', 'error');
      }
      if (!cancelled) setScanning(false);
    };
    doScan();
    return () => { cancelled = true; };
  }, []);

  return (
    <div>
      <h2 className="text-xl font-bold text-brand-text-primary mb-4">Import Existing Configuration</h2>
      <p className="text-sm text-brand-text-secondary mb-6">
        Your system is being scanned for existing Git accounts and SSH keys. These will be imported during installation.
      </p>

      {!scanned ? (
        <div className="flex flex-col items-center gap-4 py-6">
          <span className="w-8 h-8 border-2 border-brand-accent/30 border-t-brand-accent rounded-full animate-spin" />
          <p className="text-sm text-brand-text-secondary">Scanning system...</p>
        </div>
      ) : (
        <div className="space-y-4 slide-up">
          <div className="grid grid-cols-2 gap-3">
            <div className="p-4 rounded-lg bg-brand-success/5 border border-brand-success/20">
              <p className="text-2xl font-bold text-brand-success">{importedCount}</p>
              <p className="text-xs text-brand-text-secondary mt-1">Git accounts to import</p>
            </div>
            <div className="p-4 rounded-lg bg-brand-accent/5 border border-brand-accent/20">
              <p className="text-2xl font-bold text-brand-accent">{discoveredKeys.length}</p>
              <p className="text-xs text-brand-text-secondary mt-1">SSH keys to import</p>
            </div>
          </div>
          {discoveredKeys.length > 0 && (
            <div className="space-y-1">
              {discoveredKeys.map((k, i) => (
                <div key={i} className="flex items-center gap-2 p-2 rounded bg-brand-bg text-xs">
                  <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="#10B981" strokeWidth="2.5"><polyline points="20 6 9 17 4 12"/></svg>
                  <span className="text-brand-text-primary">{k.name}</span>
                  <span className="text-brand-text-secondary font-mono">{k.key_type}</span>
                </div>
              ))}
            </div>
          )}
          <button className="btn-ghost text-sm mt-2" onClick={handleScan} disabled={scanning}>
            Rescan
          </button>
        </div>
      )}
    </div>
  );
}

function InstallingStep({ targetDir, progress, setProgress, onDone }: {
  targetDir: string;
  progress: InstallProgress | null;
  setProgress: (p: InstallProgress | null) => void;
  onDone: () => void;
}) {
  const [started, setStarted] = useState(false);

  const pollProgress = useCallback(async () => {
    try {
      const p = await getInstallProgress();
      if (p) {
        setProgress(p);
        if (p.done) { onDone(); return; }
        if (p.error) return;
      }
      setTimeout(pollProgress, 300);
    } catch {
      setTimeout(pollProgress, 500);
    }
  }, [setProgress, onDone]);

  useEffect(() => {
    if (!started) {
      setStarted(true);
      runInstallation(targetDir).catch(() => {});
      setTimeout(pollProgress, 500);
    }
  }, [started, targetDir, pollProgress]);

  const steps = [
    'Detecting Git installation',
    'Creating directories',
    'Installing CLI (gitm.exe)',
    'Installing background server',
    'Installing Git interceptor',
    'Importing Git accounts',
    'Importing SSH keys',
    'Setting default Git identity',
    'Configuring PATH & shortcuts',
    'Installing shell prompt integration',
    'Refreshing environment',
    'Complete',
  ];

  return (
    <div>
      <h2 className="text-xl font-bold text-brand-text-primary mb-6">Installing GitMultiverse</h2>

      <div className="mb-6">
        <div className="flex justify-between text-xs text-brand-text-secondary mb-2">
          <span>{progress?.message || 'Starting...'}</span>
          <span>{progress?.percent ?? 0}%</span>
        </div>
        <div className="w-full h-2 bg-brand-border rounded-full overflow-hidden">
          <div
            className="h-full bg-brand-accent rounded-full transition-all duration-500 ease-out"
            style={{ width: `${progress?.percent ?? 0}%` }}
          />
        </div>
      </div>

      {progress?.error && (
        <div className="p-4 rounded-lg bg-brand-error/10 border border-brand-error/30 text-brand-error text-sm">
          {progress.error}
        </div>
      )}

      <div className="space-y-2">
        {steps.map((s, i) => {
          const stepNum = i + 1;
          const currentStep = progress?.step ?? 0;
          const done = stepNum < currentStep;
          const active = stepNum === currentStep;

          return (
            <div key={i} className={`flex items-center gap-3 p-2 rounded-lg text-sm ${active ? 'bg-brand-accent/5' : ''}`}>
              {done ? (
                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="#10B981" strokeWidth="2.5"><polyline points="20 6 9 17 4 12"/></svg>
              ) : active ? (
                <span className="w-4 h-4 border-2 border-brand-accent border-t-transparent rounded-full animate-spin" />
              ) : (
                <span className="w-4 h-4 rounded-full border border-brand-border" />
              )}
              <span className={done ? 'text-brand-text-secondary' : active ? 'text-brand-text-primary font-medium' : 'text-brand-text-secondary/50'}>
                {s}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

function FinishStep({ importedCount, keysCount }: { importedCount: number; keysCount: number }) {
  return (
    <div className="text-center">
      <div className="w-20 h-20 mx-auto rounded-full bg-brand-success/10 flex items-center justify-center mb-6">
        <svg width="36" height="36" viewBox="0 0 24 24" fill="none" stroke="#10B981" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
          <polyline points="20 6 9 17 4 12"/>
        </svg>
      </div>
      <h2 className="text-2xl font-bold text-brand-text-primary">Installation Complete!</h2>
      <p className="text-brand-text-secondary mt-3">GitMultiverse has been installed successfully.</p>

      <div className="mt-8 max-w-sm mx-auto space-y-2 text-left">
        {[
          'GitMultiverse GUI installed',
          'gitm CLI added to PATH',
          'Background server & Git interceptor ready',
          `${importedCount} Git account(s) imported`,
          `${keysCount} SSH key(s) imported`,
          'Default Git identity configured',
          'PowerShell prompt integration installed',
          'Desktop shortcut created',
          'Environment refreshed (restart terminal to use CLI)',
        ].map((item) => (
          <div key={item} className="flex items-center gap-2 text-sm text-brand-text-primary">
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="#10B981" strokeWidth="2.5"><polyline points="20 6 9 17 4 12"/></svg>
            {item}
          </div>
        ))}
      </div>
    </div>
  );
}
