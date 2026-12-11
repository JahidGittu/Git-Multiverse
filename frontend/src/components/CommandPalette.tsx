import { useEffect, useMemo, useRef, useState } from 'react';
import { Search, ArrowRight, UserCheck, FolderGit2, ShieldAlert, Terminal } from 'lucide-react';

export interface CommandItem {
  id: string;
  group: string;
  label: string;
  detail?: string;
  kind: 'view' | 'switch' | 'repo' | 'rescue';
  run: () => void;
}

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  items: CommandItem[];
}

export default function CommandPalette({ open, onClose, items }: CommandPaletteProps) {
  const [query, setQuery] = useState('');
  const [idx, setIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setQuery('');
      setIdx(0);
      setTimeout(() => inputRef.current?.focus(), 15);
    }
  }, [open]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (i) =>
        i.label.toLowerCase().includes(q) ||
        i.group.toLowerCase().includes(q) ||
        (i.detail && i.detail.toLowerCase().includes(q))
    );
  }, [items, query]);

  useEffect(() => {
    setIdx(0);
  }, [query]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        setIdx((i) => Math.min(Math.max(0, filtered.length - 1), i + 1));
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setIdx((i) => Math.max(0, i - 1));
      } else if (e.key === 'Enter' && filtered[idx]) {
        e.preventDefault();
        filtered[idx].run();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, filtered, idx, onClose]);

  if (!open) return null;

  const iconFor = (k: CommandItem['kind']) => {
    if (k === 'switch') return <UserCheck className="w-4 h-4 text-emerald-500 shrink-0" />;
    if (k === 'repo') return <FolderGit2 className="w-4 h-4 text-sky-500 shrink-0" />;
    if (k === 'rescue') return <ShieldAlert className="w-4 h-4 text-amber-500 shrink-0" />;
    return <Terminal className="w-4 h-4 text-app-accent-soft shrink-0" />;
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center pt-16 bg-black/60 backdrop-blur-[2px]"
      onClick={onClose}
    >
      <div
        className="w-full max-w-lg bg-app-surface border border-app-border-strong rounded-xl shadow-2xl overflow-hidden mx-4"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2.5 px-4 py-3 border-b border-app-border">
          <Search className="w-4 h-4 text-app-muted shrink-0" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Switch identity, open repository, toggle theme..."
            className="flex-1 bg-transparent text-xs text-app-text placeholder:text-app-dim focus:outline-none"
          />
          <span className="kbd">ESC</span>
        </div>

        <div className="max-h-80 overflow-y-auto p-1.5">
          {filtered.length === 0 ? (
            <div className="py-8 text-center text-xs text-app-dim">No matching action</div>
          ) : (
            filtered.map((item, i) => (
              <button
                key={item.id}
                onMouseEnter={() => setIdx(i)}
                onClick={() => {
                  item.run();
                  onClose();
                }}
                className={`w-full px-3 py-2 rounded-md flex items-center justify-between text-left transition-colors ${
                  i === idx ? 'bg-app-selected text-app-selected-text' : 'text-app-muted hover:bg-app-hover'
                }`}
              >
                <div className="flex items-center gap-3 min-w-0">
                  {iconFor(item.kind)}
                  <div className="min-w-0">
                    <div className={`text-xs font-medium truncate ${i === idx ? 'text-app-selected-text' : 'text-app-text'}`}>
                      {item.label}
                    </div>
                    {item.detail && (
                      <div className={`text-[11px] font-mono truncate ${i === idx ? 'text-app-selected-text/80' : 'text-app-dim'}`}>
                        {item.detail}
                      </div>
                    )}
                  </div>
                </div>
                <div className="flex items-center gap-2 shrink-0 ml-2">
                  <span className={`text-[10px] font-mono ${i === idx ? 'text-app-selected-text/80' : 'text-app-dim'}`}>
                    {item.group}
                  </span>
                  {i === idx && <ArrowRight className="w-3.5 h-3.5 text-app-selected-text" />}
                </div>
              </button>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
