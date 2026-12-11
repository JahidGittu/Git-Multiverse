import { useEffect, useRef, useState } from 'react';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  FolderMinus,
  GitBranch,
  HardDrive,
  Loader2,
  Minus,
  ShieldCheck,
  Trash2,
  X,
} from 'lucide-react';
import {
  finishUninstallAndQuit,
  getUninstallProgress,
  getUninstallSummary,
  isWailsRuntime,
  runUninstallation,
  windowClose,
  windowMinimize,
} from '../api';
import type { UninstallProgress, UninstallSummary } from '../api/types';
import { useToast } from '../components/Toast';

type UninstallStep = 1 | 2 | 3;

const STEPS: { id: UninstallStep; shortLabel: string; heading: string; description: string }[] = [
  {
    id: 1,
    shortLabel: 'Confirm',
    heading: 'Uninstall GitMultiverse',
    description: 'Removes installed binaries, PATH registration, shortcuts, and local vault data.',
  },
  {
    id: 2,
    shortLabel: 'Removing',
    heading: 'Removing GitMultiverse',
    description: 'Stopping background helpers and cleaning system integrations...',
  },
  {
    id: 3,
    shortLabel: 'Complete',
    heading: 'Uninstallation Complete',
    description: 'GitMultiverse cleanup has finished.',
  },
];

export default function UninstallWizardView() {
  const { toast } = useToast();
  const wails = isWailsRuntime();

  const [step, setStep] = useState<UninstallStep>(1);
  const [summary, setSummary] = useState<UninstallSummary>({ installDir: '', configDir: '' });
  const [loadingSummary, setLoadingSummary] = useState(true);
  const [finishing, setFinishing] = useState(false);

  const [progress, setProgress] = useState<UninstallProgress>({
    step: 0,
    totalSteps: 7,
    message: 'Preparing to remove GitMultiverse...',
    percent: 0,
    done: false,
    remainingPaths: [],
    error: '',
  });
  const [logs, setLogs] = useState<string[]>([]);
  const pollRef = useRef<number | null>(null);
  const logBoxRef = useRef<HTMLDivElement | null>(null);

  const stopPolling = () => {
    if (pollRef.current !== null) {
      window.clearInterval(pollRef.current);
      pollRef.current = null;
    }
  };

  useEffect(() => {
    getUninstallSummary()
      .then((res) => {
        if (res) setSummary(res);
      })
      .catch(() => {})
      .finally(() => setLoadingSummary(false));

    return () => stopPolling();
  }, []);

  useEffect(() => {
    if (logBoxRef.current) {
      logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight;
    }
  }, [logs]);

  const currentMeta = STEPS[step - 1];
  const isRemovingActively = step === 2 && !progress.error && !progress.done;

  const startUninstall = async () => {
    stopPolling();
    setStep(2);
    setProgress({
      step: 1,
      totalSteps: 7,
      message: 'Starting GitMultiverse removal...',
      percent: 5,
      done: false,
      remainingPaths: [],
      error: '',
    });
    setLogs(['Starting GitMultiverse removal...']);

    try {
      await runUninstallation();
    } catch (err) {
      const msg = String(err);
      setProgress((p) => ({ ...p, error: msg, message: 'Uninstallation failed to start' }));
      setLogs((prev) => [...prev, `[ERROR] ${msg}`]);
      return;
    }

    pollRef.current = window.setInterval(async () => {
      try {
        for (let i = 0; i < 6; i += 1) {
          const update = await getUninstallProgress();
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
            setStep(3);
            return;
          }
        }
      } catch (err) {
        stopPolling();
        setProgress((p) => ({ ...p, error: String(err) }));
      }
    }, 150);
  };

  const handleCancel = () => {
    if (isRemovingActively) return;
    if (wails) windowClose();
    else toast('Uninstaller cancelled in preview mode.', 'info');
  };

  const handleFinish = async () => {
    setFinishing(true);
    try {
      await finishUninstallAndQuit();
      if (!wails) {
        toast('Preview: Uninstaller finished and cleaned up.', 'success');
        setFinishing(false);
      }
    } catch (err) {
      toast(String(err), 'error');
      setFinishing(false);
    }
  };

  const secondaryBtn =
    'inline-flex items-center justify-center gap-1.5 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 shadow-sm transition-colors hover:bg-slate-50 hover:text-slate-900 disabled:opacity-50 cursor-pointer';
  const dangerBtn =
    'inline-flex items-center justify-center gap-1.5 rounded-md bg-red-600 px-4 py-1.5 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-red-500 disabled:opacity-50 cursor-pointer';
  const primaryBtn =
    'inline-flex items-center justify-center gap-1.5 rounded-md bg-indigo-600 px-4 py-1.5 text-xs font-semibold text-white shadow-sm transition-colors hover:bg-indigo-500 disabled:opacity-50 cursor-pointer';

  const remainingPaths = Array.isArray(progress.remainingPaths) ? progress.remainingPaths : [];

  return (
    <div className="h-screen w-screen flex flex-col bg-[#F3F5F9] text-slate-900 select-none overflow-hidden border border-slate-300">
      {/* Compact Branded Dialog Titlebar */}
      <header className="h-8 shrink-0 bg-[#161B26] border-b border-slate-800 px-3 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <div className="w-4 h-4 rounded bg-red-500/20 border border-red-400/45 flex items-center justify-center shrink-0">
            <GitBranch className="w-2.5 h-2.5 text-red-300" />
          </div>
          <span className="text-[11px] font-semibold text-slate-100">GitMultiverse Uninstaller</span>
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
              disabled={isRemovingActively}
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
            <h1 className="text-sm font-semibold text-white tracking-tight">{currentMeta.heading}</h1>
            <p className="text-[11px] text-slate-300 mt-0.5 truncate">{currentMeta.description}</p>
          </div>
          <span className="text-[10px] font-mono text-slate-300 bg-white/10 border border-white/15 rounded px-2 py-0.5 shrink-0">
            Removal
          </span>
        </div>

        {/* 3-Step Horizontal Progress Track */}
        <div className="flex items-center gap-2">
          {STEPS.map((item, idx) => {
            const isDone = step > item.id || (step === 3 && item.id === 3);
            const isActive = step === item.id && step !== 3;
            return (
              <div key={item.id} className="flex items-center flex-1 min-w-0 last:flex-none">
                <div className="flex items-center gap-1.5 min-w-0">
                  <div
                    className={`w-4 h-4 rounded-full flex items-center justify-center text-[10px] font-semibold shrink-0 border ${
                      isDone
                        ? 'bg-emerald-500 border-emerald-400 text-white'
                        : isActive
                        ? 'bg-red-500 border-red-300 text-white ring-2 ring-red-400/35'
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

      {/* Main Content Area */}
      <main className="flex-1 min-h-0 overflow-y-auto px-6 py-5 bg-[#F3F5F9]">
        {/* STEP 1: CONFIRM */}
        {step === 1 && (
          <div className="space-y-3.5">
            <div className="bg-white border border-slate-200 rounded-lg p-4 shadow-sm space-y-3">
              <div className="flex items-center gap-2 text-xs font-semibold text-slate-900">
                <FolderMinus className="w-4 h-4 text-red-600 shrink-0" />
                <span>The following items will be completely removed</span>
              </div>

              <div className="space-y-2 text-[11px] text-slate-600">
                <div className="flex items-start gap-2.5">
                  <HardDrive className="w-3.5 h-3.5 text-slate-400 shrink-0 mt-0.5" />
                  <div className="min-w-0">
                    <span className="font-medium text-slate-800">Program binaries &amp; desktop app:</span>
                    <div className="font-mono text-[10px] text-slate-700 bg-slate-100 border border-slate-200 rounded px-2 py-0.5 mt-0.5 break-all">
                      {loadingSummary ? 'Detecting location...' : summary.installDir || 'Standard install folder'}
                    </div>
                  </div>
                </div>

                <div className="flex items-start gap-2.5">
                  <Trash2 className="w-3.5 h-3.5 text-slate-400 shrink-0 mt-0.5" />
                  <div className="min-w-0">
                    <span className="font-medium text-slate-800">Local vault database, rules &amp; config:</span>
                    <div className="font-mono text-[10px] text-slate-700 bg-slate-100 border border-slate-200 rounded px-2 py-0.5 mt-0.5 break-all">
                      {loadingSummary ? 'Detecting location...' : summary.configDir || '~/.config/gitmultiverse'}
                    </div>
                  </div>
                </div>

                <div className="pt-1 border-t border-slate-100 text-[11px] text-slate-600 leading-relaxed">
                  Also removes Desktop &amp; Start Menu shortcuts, PATH entries, uninstall registry entry,
                  global pre-commit hooks, and the <code className="font-mono text-slate-800">!gitm credential</code> helper.
                </div>
              </div>
            </div>

            <div className="bg-emerald-50 border border-emerald-200 rounded-lg p-3.5 flex items-start gap-2.5">
              <ShieldCheck className="w-4 h-4 text-emerald-700 shrink-0 mt-0.5" />
              <div className="text-[11px] text-emerald-900 leading-relaxed">
                <strong className="font-semibold">Your Git code is safe:</strong> Project repositories,
                source code folders, SSH keys on disk, and personal <code className="font-mono">.gitconfig</code> settings are untouched.
              </div>
            </div>
          </div>
        )}

        {/* STEP 2: REMOVING */}
        {step === 2 && (
          <div className="space-y-3 h-full flex flex-col">
            <div className="bg-white border border-slate-200 rounded-lg p-4 shadow-sm space-y-2.5 shrink-0">
              <div className="flex items-center justify-between text-xs">
                <span className="font-medium text-slate-900 flex items-center gap-2 min-w-0 truncate">
                  {!progress.error ? (
                    <Loader2 className="w-3.5 h-3.5 text-red-600 animate-spin shrink-0" />
                  ) : (
                    <AlertTriangle className="w-3.5 h-3.5 text-red-600 shrink-0" />
                  )}
                  <span className="truncate">{progress.message}</span>
                </span>
                <span className="font-mono font-semibold text-slate-700 shrink-0 ml-2">
                  {progress.percent}%
                </span>
              </div>

              <div className="w-full h-2 bg-slate-200 rounded-full overflow-hidden">
                <div
                  className={`h-full transition-all duration-300 rounded-full ${
                    progress.error ? 'bg-red-600' : progress.done ? 'bg-emerald-600' : 'bg-red-500'
                  }`}
                  style={{ width: `${Math.max(progress.percent, 4)}%` }}
                />
              </div>

              {progress.error && (
                <div className="p-2.5 rounded bg-red-50 border border-red-200 text-[11px] text-red-700">
                  {progress.error}
                </div>
              )}
            </div>

            <div
              ref={logBoxRef}
              className="flex-1 min-h-0 bg-white border border-slate-200 rounded-lg p-3 overflow-y-auto font-mono text-[11px] space-y-1 shadow-inner"
            >
              {logs.map((line, i) => (
                <div
                  key={`${i}-${line}`}
                  className={line.startsWith('[ERROR]') ? 'text-red-600 font-medium' : 'text-slate-700'}
                >
                  <span className="text-slate-400 mr-2">&gt;</span>
                  {line}
                </div>
              ))}
            </div>
          </div>
        )}

        {/* STEP 3: COMPLETE */}
        {step === 3 && (
          <div className="space-y-3.5">
            {remainingPaths.length === 0 ? (
              <div className="bg-white border border-slate-200 rounded-lg p-4 shadow-sm flex items-start gap-3.5">
                <div className="w-10 h-10 rounded-lg bg-emerald-50 border border-emerald-200 flex items-center justify-center shrink-0">
                  <CheckCircle2 className="w-5 h-5 text-emerald-600" />
                </div>
                <div className="min-w-0 space-y-1">
                  <div className="text-xs font-semibold text-slate-900">
                    GitMultiverse has been removed from your computer
                  </div>
                  <p className="text-[11px] text-slate-600 leading-relaxed">
                    All shortcuts, PATH entries, credential helpers, shell prompt integrations, and local
                    database configuration have been cleaned up.
                  </p>
                </div>
              </div>
            ) : (
              <div className="bg-white border border-amber-300 rounded-lg p-4 shadow-sm space-y-2.5">
                <div className="flex items-start gap-2.5">
                  <AlertTriangle className="w-5 h-5 text-amber-600 shrink-0 mt-0.5" />
                  <div className="min-w-0">
                    <div className="text-xs font-semibold text-slate-900">
                      Uninstalled with leftover paths still present
                    </div>
                    <p className="text-[11px] text-slate-600 mt-0.5">
                      Some files were still locked by the running process or required elevation and are scheduled for cleanup after exit:
                    </p>
                  </div>
                </div>
                <div className="bg-amber-50 border border-amber-200 rounded p-2.5 space-y-1 font-mono text-[10px] text-amber-900 break-all">
                  {remainingPaths.map((p) => (
                    <div key={p}>{p}</div>
                  ))}
                </div>
              </div>
            )}

            <p className="text-[11px] text-slate-500">
              Click <strong className="text-slate-800">Finish</strong> to close this window and complete final binary cleanup.
            </p>
          </div>
        )}
      </main>

      {/* Classic Footer */}
      <footer className="h-[52px] shrink-0 bg-[#E8ECF2] border-t border-slate-300 px-6 flex items-center justify-between">
        <span className="text-[11px] font-medium text-slate-500">Step {step} of 3</span>

        <div className="flex items-center gap-2">
          {step === 1 && (
            <button type="button" onClick={startUninstall} className={dangerBtn}>
              <Trash2 className="w-3.5 h-3.5" />
              Uninstall
            </button>
          )}

          {step === 2 && progress.error && (
            <button type="button" onClick={startUninstall} className={primaryBtn}>
              Retry
            </button>
          )}

          {step < 3 ? (
            <button
              type="button"
              disabled={isRemovingActively}
              onClick={handleCancel}
              className={secondaryBtn}
            >
              Cancel
            </button>
          ) : (
            <button
              type="button"
              disabled={finishing}
              onClick={handleFinish}
              className={`${primaryBtn} px-5`}
            >
              {finishing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : null}
              Finish
            </button>
          )}
        </div>
      </footer>
    </div>
  );
}
