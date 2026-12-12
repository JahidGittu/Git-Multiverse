import { useEffect, useState } from 'react';
import { Copy, Shield, Terminal, Trash2, X } from 'lucide-react';
import type { AuditLog, OutputLogEntry } from '../api/types';

interface ActivityDrawerProps {
  open: boolean;
  onClose: () => void;
  onClear?: () => void;
  logs: OutputLogEntry[];
  audits: AuditLog[];
}

export default function ActivityDrawer({ open, onClose, onClear, logs, audits }: ActivityDrawerProps) {
  const [tab, setTab] = useState<'output' | 'audit'>('output');
  const [levelFilter, setLevelFilter] = useState<'all' | 'err' | 'warn' | 'ok'>('all');

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !document.querySelector('[role="dialog"][aria-modal="true"]')) {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;

  const visibleLogs = levelFilter === 'all' ? logs : logs.filter((l) => l.level === levelFilter);

  const handleCopy = () => {
    const text =
      tab === 'output'
        ? visibleLogs.map((l) => `${l.ts} [${l.source}] ${l.message}`).join('\n')
        : audits
            .slice(0, 40)
            .map((a) => `${new Date(a.created_at).toLocaleString()} [${a.resource_type}] ${a.action}`)
            .join('\n');
    void navigator.clipboard?.writeText(text || 'No entries');
  };

  return (
    <section
      aria-label="Activity Log"
      className="h-48 shrink-0 bg-app-chrome border-t border-app-border flex flex-col"
    >
      <div className="h-8 px-3 border-b border-app-border flex items-center justify-between gap-2 bg-app-chrome select-none shrink-0">
        <div className="flex items-center gap-4">
          <button
            type="button"
            onClick={() => setTab('output')}
            className={`h-8 px-1 text-xs font-medium flex items-center gap-1.5 border-b-2 transition-colors ${
              tab === 'output'
                ? 'border-app-accent text-app-text'
                : 'border-transparent text-app-dim hover:text-app-muted'
            }`}
          >
            <Terminal className="w-3.5 h-3.5 text-app-accent-soft" />
            <span>Activity Log</span>
            <span className="font-mono text-[11px] text-app-dim">({logs.length})</span>
          </button>

          <button
            type="button"
            onClick={() => setTab('audit')}
            className={`h-8 px-1 text-xs font-medium flex items-center gap-1.5 border-b-2 transition-colors ${
              tab === 'audit'
                ? 'border-app-accent text-app-text'
                : 'border-transparent text-app-dim hover:text-app-muted'
            }`}
          >
            <Shield className="w-3.5 h-3.5 text-app-ok" />
            <span>Saved History</span>
            <span className="font-mono text-[11px] text-app-dim">({audits.length})</span>
          </button>
        </div>

        <div className="flex items-center gap-1.5">
          {tab === 'output' && (
            <div className="hidden sm:flex items-center gap-1 bg-app-input rounded p-0.5 border border-app-border">
              {(['all', 'err', 'warn', 'ok'] as const).map((lvl) => (
                <button
                  key={lvl}
                  type="button"
                  onClick={() => setLevelFilter(lvl)}
                  className={`px-1.5 py-0.5 rounded text-[11px] font-medium transition-colors ${
                    levelFilter === lvl ? 'bg-app-surface text-app-text' : 'text-app-dim hover:text-app-muted'
                  }`}
                >
                  {lvl === 'all' ? 'All' : lvl === 'err' ? 'Errors' : lvl === 'warn' ? 'Warns' : 'OK'}
                </button>
              ))}
            </div>
          )}
          <button
            type="button"
            onClick={handleCopy}
            aria-label="Copy activity log"
            title="Copy visible entries"
            className="btn-ghost px-1.5 py-1 text-[11px]"
          >
            <Copy className="w-3 h-3" />
          </button>
          {tab === 'output' && onClear && logs.length > 0 && (
            <button
              type="button"
              onClick={onClear}
              aria-label="Clear activity log"
              title="Clear session log"
              className="btn-ghost px-1.5 py-1 text-[11px]"
            >
              <Trash2 className="w-3 h-3" />
            </button>
          )}
          <button
            type="button"
            onClick={onClose}
            aria-label="Close Activity Log"
            className="btn-ghost p-1"
            title="Close Activity Log (Ctrl+J)"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto px-4 py-2 font-mono text-xs bg-app-input space-y-1">
        {tab === 'output' ? (
          visibleLogs.length === 0 ? (
            <div className="py-8 text-center text-app-dim">No matching entries in this session yet.</div>
          ) : (
            visibleLogs.map((l) => (
              <div key={l.id} className="flex items-start gap-2.5 py-0.5 border-b border-app-border/40">
                <span className="text-app-dim shrink-0 text-[11px]">{l.ts}</span>
                <span
                  className={`shrink-0 text-[11px] ${
                    l.level === 'ok'
                      ? 'text-app-ok'
                      : l.level === 'err'
                      ? 'text-app-err'
                      : l.level === 'warn'
                      ? 'text-app-warn'
                      : 'text-app-accent-soft'
                  }`}
                >
                  [{l.source}]
                </span>
                <span className="text-app-text break-words text-[11px]">{l.message}</span>
              </div>
            ))
          )
        ) : audits.length === 0 ? (
          <div className="py-8 text-center text-app-dim">No saved history yet.</div>
        ) : (
          audits.slice(0, 40).map((a) => (
            <div
              key={a.id}
              className="flex items-center justify-between gap-2 py-0.5 text-app-muted border-b border-app-border/40 text-[11px]"
            >
              <span className="truncate">
                <span className="text-app-accent-soft">[{a.resource_type}]</span> {a.action}
              </span>
              <span className="text-app-dim shrink-0">{new Date(a.created_at).toLocaleString()}</span>
            </div>
          ))
        )}
      </div>
    </section>
  );
}
