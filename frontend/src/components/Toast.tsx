import { useEffect, useState, createContext, useContext, useCallback } from 'react';
import { CheckCircle2, XCircle, AlertTriangle, Info, X } from 'lucide-react';
import { humanizeError } from '../utils/errorMessages';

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
    setToasts((prev) => [...prev.slice(-3), { id, message: formatted, type }]);
  }, []);

  const remove = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  return (
    <ToastContext.Provider value={{ toast }}>
      {children}
      <div className="fixed bottom-10 right-5 z-[100] flex flex-col gap-2 pointer-events-none max-w-sm">
        {toasts.map((t) => (
          <ToastNotification key={t.id} item={t} onDone={() => remove(t.id)} />
        ))}
      </div>
    </ToastContext.Provider>
  );
}

function ToastNotification({ item, onDone }: { item: ToastItem; onDone: () => void }) {
  const [leaving, setLeaving] = useState(false);

  useEffect(() => {
    const timer = setTimeout(() => setLeaving(true), 3500);
    const removeTimer = setTimeout(onDone, 3850);
    return () => {
      clearTimeout(timer);
      clearTimeout(removeTimer);
    };
  }, [onDone]);

  const styles = {
    success: 'border-emerald-500/40 bg-app-surface text-emerald-500',
    error: 'border-red-500/40 bg-app-surface text-red-500',
    warning: 'border-amber-500/40 bg-app-surface text-amber-500',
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
      className={`pointer-events-auto flex items-start gap-2.5 px-3.5 py-2.5 rounded-lg border shadow-2xl transition-all duration-200 ${
        styles[item.type]
      } ${leaving ? 'opacity-0 translate-y-2' : 'opacity-100 translate-y-0'}`}
    >
      <Icon className="w-4 h-4 shrink-0 mt-0.5" />
      <span className="text-xs leading-relaxed text-app-text flex-1">{item.message}</span>
      <button onClick={onDone} className="text-app-dim hover:text-app-text ml-1">
        <X className="w-3.5 h-3.5" />
      </button>
    </div>
  );
}
