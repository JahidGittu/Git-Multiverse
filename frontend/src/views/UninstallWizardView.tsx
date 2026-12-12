import { useEffect, useRef, useState } from 'react';
import { GitBranch, Minus, X } from 'lucide-react';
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

export default function UninstallWizardView() {
  const { toast } = useToast();
  const wails = isWailsRuntime();

  const [step, setStep] = useState<UninstallStep>(1);
  const [summary, setSummary] = useState<UninstallSummary>({ installDir: '', configDir: '' });
  const [loadingSummary, setLoadingSummary] = useState(true);
  const [finishing, setFinishing] = useState(false);

  const [progress, setProgress] = useState<UninstallProgress>({
    step: 0,
    totalSteps: 6,
    message: 'Preparing to uninstall...',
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

  const isRemovingActively = step === 2 && !progress.error && !progress.done;
  const remainingPaths = Array.isArray(progress.remainingPaths) ? progress.remainingPaths : [];

  const startUninstall = async () => {
    stopPolling();
    setStep(2);
    setProgress({
      step: 1,
      totalSteps: 6,
      message: 'Starting GitMultiverse removal...',
      percent: 5,
      done: false,
      remainingPaths: [],
      error: '',
    });
    setLogs(['Preparing to remove GitMultiverse...']);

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
        toast('Preview: Uninstaller finished cleanly.', 'success');
        setFinishing(false);
      }
    } catch (err) {
      toast(String(err), 'error');
      setFinishing(false);
    }
  };

  const headerMeta: Record<UninstallStep, { title: string; subtitle: string }> = {
    1: {
      title: 'Uninstall GitMultiverse',
      subtitle: 'Removes GitMultiverse binaries, integrations, and local config.',
    },
    2: {
      title: 'Uninstalling',
      subtitle: 'Please wait while GitMultiverse is removed from your computer.',
    },
    3: {
      title: 'Uninstallation Complete',
      subtitle:
        remainingPaths.length === 0
          ? 'GitMultiverse was successfully removed from your computer.'
          : 'Removal finished with items scheduled for cleanup after exit.',
    },
  };

  const btnSecondary =
    'min-w-[78px] h-[25px] px-3 inline-flex items-center justify-center rounded-[2px] border border-[#ADADAD] bg-[#FDFDFD] text-[12px] text-[#1A1A1A] hover:bg-[#E5F1FB] hover:border-[#0078D4] active:bg-[#CCE4F7] disabled:opacity-45 disabled:pointer-events-none cursor-pointer';
  const btnPrimary =
    'min-w-[78px] h-[25px] px-3.5 inline-flex items-center justify-center rounded-[2px] border border-[#005A9E] bg-[#0067C0] text-[12px] font-medium text-white hover:bg-[#005A9E] active:bg-[#004578] disabled:bg-[#CCCCCC] disabled:border-[#BFBFBF] disabled:text-[#767676] disabled:pointer-events-none cursor-pointer';

  return (
    <div className="h-screen w-screen flex flex-col bg-[#F0F0F0] text-[#1A1A1A] select-none overflow-hidden border border-[#C6C6C6]">
      {/* Authentic Windows Light Dialog Titlebar */}
      <header className="h-[30px] shrink-0 bg-white border-b border-[#E5E5E5] pl-3 pr-0 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <GitBranch className="w-3.5 h-3.5 text-[#0067C0] shrink-0" />
          <span className="text-[12px] text-[#1A1A1A] truncate">Uninstall - GitMultiverse</span>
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
              disabled={isRemovingActively}
              onClick={handleCancel}
              className="w-10 flex items-center justify-center text-[#1A1A1A] hover:bg-[#C42B1C] hover:text-white disabled:opacity-40 transition-colors"
              title="Close"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        )}
      </header>

      {/* Crisp White Header Strip */}
      <div className="h-[58px] shrink-0 bg-white border-b border-[#D9D9D9] px-6 flex items-center justify-between">
        <div className="min-w-0">
          <h1 className="text-[12px] font-semibold text-[#1A1A1A] truncate">
            {headerMeta[step].title}
          </h1>
          <p className="text-[12px] text-[#444444] mt-0.5 pl-2 truncate">
            {headerMeta[step].subtitle}
          </p>
        </div>
        <div className="w-8 h-8 rounded-[3px] bg-[#1B2230] flex items-center justify-center shrink-0">
          <GitBranch className="w-4 h-4 text-white" />
        </div>
      </div>

      {/* Standard #F0F0F0 Dialog Body */}
      <main className="flex-1 min-h-0 px-6 py-4 bg-[#F0F0F0] overflow-y-auto">
        {step === 1 && (
          <div className="space-y-3">
            <p className="text-[12px] text-[#1A1A1A]">
              Are you sure you want to completely remove GitMultiverse and all of its components?
            </p>

            <div className="bg-white border border-[#ADADAD] p-3 space-y-2 text-[11px] text-[#333333]">
              <div className="grid grid-cols-[110px_1fr] gap-2">
                <span className="font-medium text-[#1A1A1A]">Program folder:</span>
                <span className="font-mono break-all text-[#222222]">
                  {loadingSummary ? 'Detecting...' : summary.installDir || 'Standard install folder'}
                </span>
              </div>
              <div className="grid grid-cols-[110px_1fr] gap-2">
                <span className="font-medium text-[#1A1A1A]">Vault &amp; config:</span>
                <span className="font-mono break-all text-[#222222]">
                  {loadingSummary ? 'Detecting...' : summary.configDir || '~/.config/gitmultiverse'}
                </span>
              </div>
              <div className="grid grid-cols-[110px_1fr] gap-2">
                <span className="font-medium text-[#1A1A1A]">Also removes:</span>
                <span className="text-[#444444]">
                  Shortcuts, terminal command (PATH), Apps &amp; Features entry, and Git helpers
                </span>
              </div>
            </div>

            <p className="text-[11px] text-[#555555]">
              Your Git repositories, source code folders, SSH key files, and personal{' '}
              <code className="font-mono text-[#222222]">.gitconfig</code> will not be modified.
            </p>
          </div>
        )}

        {step === 2 && (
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
                  key={`${i}-${line}`}
                  className={line.startsWith('[ERROR]') ? 'text-[#C42B1C]' : 'text-[#333333]'}
                >
                  {line}
                </div>
              ))}
            </div>
          </div>
        )}

        {step === 3 && (
          <div className="space-y-3">
            {remainingPaths.length === 0 ? (
              <p className="text-[12px] text-[#1A1A1A] leading-relaxed">
                GitMultiverse has been removed from your computer, including shortcuts, PATH entries,
                credential helpers, and local vault data.
              </p>
            ) : (
              <div className="space-y-2">
                <p className="text-[12px] text-[#1A1A1A]">
                  Uninstall finished. Remaining files will be cleaned up automatically after you click Finish:
                </p>
                <div className="bg-white border border-[#ADADAD] p-2.5 font-mono text-[11px] text-[#333333] space-y-1 break-all">
                  {remainingPaths.map((p) => (
                    <div key={p}>{p}</div>
                  ))}
                </div>
              </div>
            )}

            <p className="text-[11px] text-[#555555]">
              Click Finish to close Uninstall and finish self-cleanup.
            </p>
          </div>
        )}
      </main>

      {/* Authentic Classic Windows Footer */}
      <footer className="h-[46px] shrink-0 bg-[#F0F0F0] border-t border-[#D9D9D9] px-5 flex items-center justify-end gap-2">
        {step === 1 && (
          <button type="button" onClick={startUninstall} className={btnPrimary}>
            Uninstall
          </button>
        )}

        {step === 2 && progress.error && (
          <button type="button" onClick={startUninstall} className={btnPrimary}>
            Retry
          </button>
        )}

        {step < 3 ? (
          <button
            type="button"
            disabled={isRemovingActively}
            onClick={handleCancel}
            className={btnSecondary}
          >
            Cancel
          </button>
        ) : (
          <button type="button" disabled={finishing} onClick={handleFinish} className={btnPrimary}>
            Finish
          </button>
        )}
      </footer>
    </div>
  );
}
