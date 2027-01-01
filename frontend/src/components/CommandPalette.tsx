import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Search, ArrowRight, UserCheck, FolderGit2, ShieldAlert, Terminal } from 'lucide-react';
import { registerModal, unregisterModal } from './Modal';

export interface CommandItem {
  id: string;
  group: string;
  label: string;
  detail?: string;
  keywords?: string;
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
  const dialogRef = useRef<HTMLDivElement>(null);
  const overlayRef = useRef<HTMLDivElement>(null);
  const mouseDownOnBackdropRef = useRef(false);
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const listboxId = useId();

  const paletteIdRef = useRef<symbol | null>(null);
  if (!paletteIdRef.current) {
    paletteIdRef.current = Symbol('command-palette');
  }

  useEffect(() => {
    const id = paletteIdRef.current!;
    if (!open) {
      unregisterModal(id);
      return;
    }
    const prevFocus = document.activeElement as HTMLElement | null;
    registerModal(id, 50);
    setQuery('');
    setIdx(0);
    const t = window.setTimeout(() => inputRef.current?.focus(), 15);
    return () => {
      window.clearTimeout(t);
      unregisterModal(id);
      if (prevFocus && typeof prevFocus.focus === 'function') {
        prevFocus.focus();
      }
    };
  }, [open]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return items;
    return items.filter(
      (i) =>
        i.label.toLowerCase().includes(q) ||
        i.group.toLowerCase().includes(q) ||
        (i.detail && i.detail.toLowerCase().includes(q)) ||
        (i.keywords && i.keywords.toLowerCase().includes(q))
    );
  }, [items, query]);

  useEffect(() => {
    setIdx(0);
  }, [query]);

  useEffect(() => {
    const el = itemRefs.current[idx];
    if (el) {
      el.scrollIntoView({ block: 'nearest' });
    }
  }, [idx, filtered.length]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      } else if (e.key === 'Tab' && dialogRef.current) {
        const nodes = Array.from(
          dialogRef.current.querySelectorAll<HTMLElement>(
            'button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])'
          )
        );
        if (nodes.length === 0) return;
        const first = nodes[0];
        const last = nodes[nodes.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first.focus();
        }
      } else if (e.key === 'ArrowDown' || (e.ctrlKey && e.key.toLowerCase() === 'n')) {
        e.preventDefault();
        setIdx((i) => Math.min(Math.max(0, filtered.length - 1), i + 1));
      } else if (e.key === 'ArrowUp' || (e.ctrlKey && e.key.toLowerCase() === 'p')) {
        e.preventDefault();
        setIdx((i) => Math.max(0, i - 1));
      } else if (e.key === 'Enter' && filtered[idx]) {
        e.preventDefault();
        filtered[idx].run();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [open, filtered, idx, onClose]);

  if (!open) return null;

  const iconFor = (k: CommandItem['kind']) => {
    if (k === 'switch') return <UserCheck className="w-4 h-4 text-app-ok shrink-0" />;
    if (k === 'repo') return <FolderGit2 className="w-4 h-4 text-app-accent-soft shrink-0" />;
    if (k === 'rescue') return <ShieldAlert className="w-4 h-4 text-app-warn shrink-0" />;
    return <Terminal className="w-4 h-4 text-app-accent-soft shrink-0" />;
  };

  return createPortal(
    <div
      ref={overlayRef}
      className="!m-0 fixed inset-0 z-[80] flex items-start justify-center pt-16 bg-[#0F172A]/55 backdrop-blur-[2px] wails-no-drag"
      onMouseDown={(e) => {
        mouseDownOnBackdropRef.current = e.target === overlayRef.current;
      }}
      onClick={(e) => {
        if (mouseDownOnBackdropRef.current && e.target === overlayRef.current) {
          onClose();
        }
        mouseDownOnBackdropRef.current = false;
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Command palette"
        className="w-full max-w-lg bg-app-surface border border-app-border-strong rounded-xl shadow-2xl overflow-hidden mx-4"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2.5 px-4 py-3 border-b border-app-border">
          <Search className="w-4 h-4 text-app-muted shrink-0" />
          <input
            ref={inputRef}
            role="combobox"
            aria-expanded="true"
            aria-controls={listboxId}
            aria-activedescendant={filtered[idx] ? `${listboxId}-opt-${idx}` : undefined}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Switch account, open project, diagnose error..."
            className="flex-1 bg-transparent text-xs text-app-text placeholder:text-app-dim focus:outline-none"
          />
          <button
            type="button"
            onClick={onClose}
            aria-label="Close command palette"
            className="kbd hover:text-app-text cursor-pointer"
            title="Close (Esc)"
          >
            ESC
          </button>
        </div>

        <div id={listboxId} role="listbox" className="max-h-80 overflow-y-auto p-1.5">
          {filtered.length === 0 ? (
            <div className="py-8 px-4 text-center space-y-1">
              <div className="text-xs font-medium text-app-muted">
                No matching commands or repositories{query.trim() ? ` for "${query.trim()}"` : ''}
              </div>
              <div className="text-[11px] text-app-dim">
                Try searching accounts, sync, rules, env, ssh, or a repository name.
              </div>
            </div>
          ) : (
            filtered.map((item, i) => (
              <button
                key={item.id}
                ref={(el) => {
                  itemRefs.current[i] = el;
                }}
                id={`${listboxId}-opt-${i}`}
                role="option"
                aria-selected={i === idx}
                type="button"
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
    </div>,
    document.body
  );
}
