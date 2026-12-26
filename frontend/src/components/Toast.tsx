import { useEffect, useState, createContext, useContext, useCallback, useRef } from 'react';
import { CheckCircle2, XCircle, AlertTriangle, Info, X, Copy, Send, Check } from 'lucide-react';
import { humanizeError } from '../utils/errorMessages';
import { captureOptInDesktopError, getTelemetryCurrentView, recordBreadcrumb } from '../utils/telemetryBreadcrumbs';

interface ToastItem {
  id: number;
  message: string;
  type: 'success' | 'error' | 'warning' | 'info';
}

interface ToastContextType {
  toast: (message: string, type?: ToastItem['type']) => void;
}

const ToastContext = createContext<ToastContextType>({ toast: () => {} });

export function useToast() {
  return useContext(ToastContext);
}

let nextId = 0;

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [toasts, setToasts] = useState<ToastItem[]>([]);

  const toast = useCallback((message: string, type: ToastItem['type'] = 'info') => {
    const id = nextId++;
    const formatted = type === 'error' ? humanizeError(message) : message;
    if (type === 'error' || type === 'warning') {
      recordBreadcrumb('ui.toast', type, formatted);
    }
    if (type === 'error') {
      void captureOptInDesktopError(`toast/${getTelemetryCurrentView()}`, 'TOAST_ERROR', formatted);
    }
    setToasts((prev) => [...prev.slice(-3), { id, message: formatted, type }]);
  }, []);

  const remove = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  return (
    <ToastContext.Provider value={{ toast }}>
      {children}
      <div
        aria-live="polite"
        aria-atomic="false"
        className="fixed bottom-10 right-5 z-[100] flex flex-col gap-2 pointer-events-none max-w-sm"
      >
        {toasts.map((t) => (
          <ToastNotification key={t.id} item={t} onDone={() => remove(t.id)} />
        ))}
      </div>
    </ToastContext.Provider>
  );
}

function ToastNotification({ item, onDone }: { item: ToastItem; onDone: () => void }) {
  const [leaving, setLeaving] = useState(false);
  const [paused, setPaused] = useState(false);
  const [reported, setReported] = useState(false);
  const onDoneRef = useRef(onDone);
  onDoneRef.current = onDone;

  useEffect(() => {
    if (paused) return;
    const leaveDelay = item.type === 'error' ? 11000 : 4000;
    const timer = window.setTimeout(() => setLeaving(true), leaveDelay);
    const removeTimer = window.setTimeout(() => onDoneRef.current(), leaveDelay + 350);
    return () => {
      window.clearTimeout(timer);
      window.clearTimeout(removeTimer);
    };
  }, [paused, item.type]);

  const styles = {
    success: 'border-app-ok/40 bg-app-surface text-app-ok',
    error: 'border-app-err/40 bg-app-surface text-app-err',
    warning: 'border-app-warn/40 bg-app-surface text-app-warn',
    info: 'border-app-accent/40 bg-app-surface text-app-accent-soft',
  };

  const Icon =
    item.type === 'success'
      ? CheckCircle2
      : item.type === 'error'
      ? XCircle
      : item.type === 'warning'
      ? AlertTriangle
      : Info;

  return (
    <div
      role={item.type === 'error' ? 'alert' : 'status'}
      onMouseEnter={() => {
        setPaused(true);
        setLeaving(false);
      }}
      onMouseLeave={() => setPaused(false)}
      className={`pointer-events-auto flex items-start gap-2.5 px-3.5 py-2.5 rounded-lg border shadow-2xl transition-all duration-200 ${
        styles[item.type]
      } ${leaving ? 'opacity-0 translate-y-2' : 'opacity-100 translate-y-0'}`}
    >
      <Icon className="w-4 h-4 shrink-0 mt-0.5" />
      <span className="text-xs leading-relaxed text-app-text flex-1 select-text">{item.message}</span>
      {item.type === 'error' && (
        <>
          <button
            type="button"
            disabled={reported}
            aria-label={reported ? 'Bug report queued' : 'Queue redacted bug report'}
            title={reported ? 'Queued redacted bug report' : 'Queue redacted bug report (with recent UI steps)'}
            onClick={() => {
              setReported(true);
              void captureOptInDesktopError(
                `toast/${getTelemetryCurrentView()}`,
                'USER_REPORTED_ERROR',
                item.message,
                '',
                true,
              );
            }}
            className="text-app-dim hover:text-app-accent-soft p-0.5 rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-accent/50"
          >
            {reported ? <Check className="w-3.5 h-3.5 text-app-ok" /> : <Send className="w-3.5 h-3.5" />}
          </button>
          <button
            type="button"
            aria-label="Copy error message"
            title="Copy error message"
            onClick={() => void navigator.clipboard?.writeText(item.message)}
            className="text-app-dim hover:text-app-text p-0.5 rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-accent/50"
          >
            <Copy className="w-3.5 h-3.5" />
          </button>
        </>
      )}
      <button
        type="button"
        aria-label="Dismiss notification"
        onClick={onDone}
        className="text-app-dim hover:text-app-text ml-0.5 p-0.5 rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-accent/50"
      >
        <X className="w-3.5 h-3.5" />
      </button>
    </div>
  );
}
