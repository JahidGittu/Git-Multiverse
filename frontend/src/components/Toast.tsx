import { useEffect, useState, createContext, useContext, useCallback } from 'react';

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
    setToasts((prev) => [...prev, { id, message, type }]);
  }, []);

  const remove = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  return (
    <ToastContext.Provider value={{ toast }}>
      {children}
      <div className="fixed top-4 right-4 z-[100] flex flex-col gap-2 pointer-events-none">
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
    const removeTimer = setTimeout(onDone, 4000);
    return () => {
      clearTimeout(timer);
      clearTimeout(removeTimer);
    };
  }, [onDone]);

  const colors = {
    success: 'border-brand-success bg-brand-success/10 text-brand-success',
    error: 'border-brand-error bg-brand-error/10 text-brand-error',
    warning: 'border-brand-warning bg-brand-warning/10 text-brand-warning',
    info: 'border-brand-info bg-brand-info/10 text-brand-info',
  };

  const icons = {
    success: 'M9 12l2 2 4-4',
    error: 'M18 6L6 18M6 6l12 12',
    warning: 'M12 9v4m0 4h.01',
    info: 'M12 16v-4m0-4h.01',
  };

  return (
    <div
      className={`pointer-events-auto flex items-center gap-3 px-4 py-3 rounded-lg border
        ${colors[item.type]}
        ${leaving ? 'opacity-0 translate-x-4' : 'opacity-100 translate-x-0'}
        transition-all duration-300 slide-right shadow-lg min-w-[280px]`}
    >
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
        <path d={icons[item.type]} />
      </svg>
      <span className="text-sm font-medium">{item.message}</span>
    </div>
  );
}
