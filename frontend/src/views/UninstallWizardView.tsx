import { useEffect, useRef, useState } from 'react';
import { Check, CheckCircle2, Minus, ShieldAlert, X } from 'lucide-react';
import {
  finishUninstallAndQuit,
  getUninstallProgress,
  getUninstallSummary,
  isWailsRuntime,
  runUninstallationConfigured,
  windowClose,
  windowMinimize,
} from '../api';
import type { UninstallProgress, UninstallSummary } from '../api/types';
import { useToast } from '../components/Toast';
import BrandMark from '../components/BrandMark';

type UninstallStep = 1 | 2 | 3;

export default function UninstallWizardView() {
  const { toast } = useToast();
  const wails = isWailsRuntime();

  const [step, setStep] = useState<UninstallStep>(1);
  const [summary, setSummary] = useState<UninstallSummary>({ installDir: '', configDir: '' });
  const [loadingSummary, setLoadingSummary] = useState(true);
  const [keepVault, setKeepVault] = useState(false);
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
    setLogs([
      keepVault
        ? 'Preparing to remove GitMultiverse binaries and Git integrations (preserving Vault & config)...'
        : 'Preparing to completely remove GitMultiverse...',
    ]);

    try {
      await runUninstallationConfigured(keepVault);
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
      subtitle: keepVault
        ? 'Removes binaries & Git integrations while preserving your Vault.'
        : 'Removes binaries, Git integrations, and local Vault data.',
    },
    2: {
      title: 'Uninstalling',
      subtitle: 'Please wait while GitMultiverse is safely removed.',
    },
    3: {
      title: 'Uninstallation Complete',
      subtitle:
        remainingPaths.length === 0
          ? 'GitMultiverse was removed from your computer.'
          : 'Remaining files are scheduled for self-cleanup after exit.',
    },
  };

  const stepsList: { id: UninstallStep; title: string }[] = [
    { id: 1, title: 'Review Cleanup' },
    { id: 2, title: 'Removing Files' },
    { id: 3, title: 'Complete' },
  ];

  const btnSecondary =
    'min-w-[82px] h-[32px] px-3.5 inline-flex items-center justify-center rounded-lg border border-[#CBD5E1] bg-white text-[12px] font-medium text-[#1E293B] hover:bg-[#F8FAFC] hover:border-[#94A3B8] active:bg-[#F1F5F9] disabled:opacity-45 disabled:pointer-events-none cursor-pointer transition-colors';
  const btnPrimary =
    'min-w-[90px] h-[32px] px-4 inline-flex items-center justify-center rounded-lg border border-[#435EE0] bg-[#526FF0] text-[12px] font-semibold text-white hover:bg-[#435EE0] active:bg-[#3A52CC] disabled:bg-[#E2E8F0] disabled:text-[#94A3B8] disabled:pointer-events-none cursor-pointer transition-colors';
  const btnDanger =
    'min-w-[96px] h-[32px] px-4 inline-flex items-center justify-center rounded-lg border border-[#B91C1C] bg-[#DC2626] text-[12px] font-semibold text-white hover:bg-[#B91C1C] active:bg-[#991B1B] disabled:opacity-45 disabled:pointer-events-none cursor-pointer transition-colors';

  return (
    <div className="h-screen w-screen flex flex-col bg-[#F5F7FA] text-[#0F172A] select-none overflow-hidden rounded-[8px] border border-[#DCE3EC]">
      {/* Modern Frameless Light Titlebar */}
      <header className="h-[34px] shrink-0 bg-white border-b border-[#E6EAF0] pl-3.5 pr-0 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <BrandMark className="w-4 h-4 shrink-0" />
          <span className="text-[12px] font-semibold text-[#0F172A] truncate">
            Uninstall · GitMultiverse
          </span>
          <span className="text-[10.5px] font-medium px-2 py-0.5 rounded-full bg-[#FEF2F2] text-[#B91C1C] shrink-0">
            Step {step} of 3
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
              disabled={isRemovingActively}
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
        <aside className="hidden sm:flex w-[166px] shrink-0 bg-[#171D2A] border-r border-[#242D3F] p-4 flex-col justify-between text-white">
          <div className="space-y-5">
            <div className="flex items-center gap-2">
              <BrandMark className="w-7 h-7 shrink-0" />
              <div className="text-[12.5px] font-bold tracking-tight text-white truncate">
                GitMultiverse
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="text-[9.5px] font-bold uppercase tracking-wider text-slate-400 px-1 mb-2">
                Removal Steps
              </div>
              {stepsList.map((ws) => {
                const isDone = step > ws.id || (step === 3 && ws.id === 3);
                const isCurrent = step === ws.id && !(step === 3 && ws.id === 3);
                return (
                  <div
                    key={ws.id}
                    className={`flex items-center gap-2 px-2.5 py-2 rounded-lg text-[11px] transition-colors ${
                      isCurrent
                        ? 'bg-[#DC2626]/20 text-white font-semibold border border-[#DC2626]/45'
                        : isDone
                        ? 'text-emerald-300 font-medium'
                        : 'text-slate-400'
                    }`}
                  >
                    <span
                      className={`w-5 h-5 rounded-full flex items-center justify-center text-[10px] font-bold shrink-0 ${
                        isCurrent
                          ? 'bg-[#DC2626] text-white'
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

          <div className="rounded-lg bg-[#1F2738] border border-[#2D384F] p-2.5 text-[10px] text-slate-400 leading-relaxed">
            Your Git repositories, SSH private keys, and personal <code className="font-mono text-slate-300">[user]</code> config are never touched.
          </div>
        </aside>

        <section className="flex-1 min-w-0 min-h-0 px-5 py-4 bg-[#F5F7FA] overflow-y-auto flex flex-col">
          <div className="mb-3 shrink-0">
            <h1 className="text-[16px] font-bold text-[#0F172A] truncate">
              {headerMeta[step].title}
            </h1>
            <p className="text-[11.5px] text-[#475569] mt-0.5 truncate">
              {headerMeta[step].subtitle}
            </p>
          </div>

          {step === 1 && (
            <div className="space-y-3">
              <div className="bg-white rounded-xl border border-[#DCE3EC] p-3 space-y-2 text-[11px] text-[#334155]">
                <div className="grid grid-cols-[100px_1fr] gap-2">
                  <span className="font-semibold text-[#0F172A]">Program folder:</span>
                  <span className="font-mono break-all text-[#1E293B]">
                    {loadingSummary ? 'Detecting...' : summary.installDir || 'Standard install folder'}
                  </span>
                </div>
                <div className="grid grid-cols-[100px_1fr] gap-2">
                  <span className="font-semibold text-[#0F172A]">Vault &amp; config:</span>
                  <span className="font-mono break-all text-[#1E293B]">
                    {loadingSummary
                      ? 'Detecting...'
                      : `${summary.configDir || '~/.config/gitmultiverse'}${
                          keepVault ? ' (Preserved for reinstall)' : ''
                        }`}
                  </span>
                </div>
                <div className="grid grid-cols-[100px_1fr] gap-2">
                  <span className="font-semibold text-[#0F172A]">Also removes:</span>
                  <span className="text-[#475569]">
                    Shortcuts, terminal PATH entry, Apps &amp; Features entry, and GitMultiverse hooks
                  </span>
                </div>
              </div>

              <div className="bg-white rounded-xl border border-[#E2E8F0] p-3 text-[11px] text-[#334155] space-y-1">
                <div className="flex items-center gap-1.5 font-semibold text-[#0F172A]">
                  <ShieldAlert className="w-3.5 h-3.5 text-[#526FF0]" />
                  <span>
                    How <code className="font-mono">~/.gitconfig</code> is cleaned safely:
                  </span>
                </div>
                <p className="text-[#475569] leading-relaxed">
                  Removes <strong>only</strong> GitMultiverse-managed entries (
                  <code className="font-mono">credential.helper = !gitm credential</code>,{' '}
                  <code className="font-mono">credential.useHttpPath</code>,{' '}
                  <code className="font-mono">core.hooksPath</code>, and{' '}
                  <code className="font-mono">includeIf</code> links). Repositories and SSH keys
                  remain intact.
                </p>
              </div>

              <label className="flex items-start gap-2.5 bg-white rounded-xl border border-[#DCE3EC] px-3 py-2.5 text-[11.5px] text-[#0F172A] cursor-pointer hover:border-[#526FF0] transition-colors">
                <input
                  type="checkbox"
                  checked={keepVault}
                  onChange={(e) => setKeepVault(e.target.checked)}
                  className="w-4 h-4 mt-0.5 accent-[#526FF0] cursor-pointer shrink-0"
                />
                <div>
                  <div className="font-semibold">
                    Keep saved accounts, encrypted tokens &amp; workspace rules
                  </div>
                  <div className="text-[10.5px] text-[#64748B]">
                    Check this if you plan to reinstall GitMultiverse soon.
                  </div>
                </div>
              </label>
            </div>
          )}

          {step === 2 && (
            <div className="flex-1 min-h-0 flex flex-col bg-white rounded-xl border border-[#DCE3EC] p-3.5 gap-2.5">
              <div className="flex items-center justify-between text-[12px] font-medium text-[#0F172A]">
                <span className="truncate">{progress.error || progress.message}</span>
                <span className="font-mono text-[11px] font-bold text-[#DC2626] ml-2 shrink-0">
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
                className="flex-1 min-h-0 bg-[#F8FAFC] border border-[#E2E8F0] rounded-lg p-2.5 overflow-y-auto font-mono text-[11px] space-y-0.5 select-text"
              >
                {logs.map((line, i) => (
                  <div
                    key={`${i}-${line}`}
                    className={line.startsWith('[ERROR]') ? 'text-[#DC2626]' : 'text-[#334155]'}
                  >
                    {line}
                  </div>
                ))}
              </div>
            </div>
          )}

          {step === 3 && (
            <div className="bg-white rounded-xl border border-[#DCE3EC] p-4 space-y-3">
              <div className="flex items-start gap-3">
                <div className="w-8 h-8 rounded-full bg-[#ECFDF5] border border-[#A7F3D0] flex items-center justify-center text-[#059669] shrink-0">
                  <CheckCircle2 className="w-4 h-4" />
                </div>
                {remainingPaths.length === 0 ? (
                  <p className="text-[12px] text-[#334155] leading-relaxed">
                    {keepVault
                      ? 'GitMultiverse binaries, shortcuts, PATH entries, and Git integrations have been removed. Your Vault & config folder was preserved.'
                      : 'GitMultiverse has been removed from your computer cleanly.'}
                  </p>
                ) : (
                  <div className="space-y-2 flex-1 min-w-0">
                    <p className="text-[12px] text-[#0F172A] font-medium">
                      Remaining files will self-clean automatically after clicking Finish:
                    </p>
                    <div className="bg-[#F8FAFC] border border-[#E2E8F0] rounded-lg p-2 font-mono text-[10.5px] text-[#334155] space-y-1 break-all">
                      {remainingPaths.map((p) => (
                        <div key={p}>{p}</div>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            </div>
          )}
        </section>
      </main>

      {/* Modern Footer */}
      <footer className="h-[52px] shrink-0 bg-white border-t border-[#E6EAF0] px-5 flex items-center justify-end gap-2">
        {step === 1 && (
          <button type="button" onClick={startUninstall} className={btnDanger}>
            Uninstall
          </button>
        )}

        {step === 2 && progress.error && (
          <button type="button" onClick={startUninstall} className={btnDanger}>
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
