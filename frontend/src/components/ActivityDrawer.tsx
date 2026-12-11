import { X, Terminal } from 'lucide-react';
import type { AuditLog, OutputLogEntry } from '../api/types';

interface ActivityDrawerProps {
  open: boolean;
  onClose: () => void;
  logs: OutputLogEntry[];
  audits: AuditLog[];
}

export default function ActivityDrawer({ open, onClose, logs, audits }: ActivityDrawerProps) {
  if (!open) return null;

  return (
    <div className="fixed inset-x-0 bottom-7 z-40 mx-auto max-w-4xl px-4">
      <div className="bg-app-surface border border-app-border-strong rounded-t-xl shadow-2xl overflow-hidden">
        <div className="px-4 py-2 border-b border-app-border flex items-center justify-between bg-app-sidebar">
          <div className="flex items-center gap-2 text-xs font-medium text-app-text">
            <Terminal className="w-3.5 h-3.5 text-app-accent-hover" />
            <span>Activity Log</span>
            <span className="text-[11px] font-mono text-app-dim">({logs.length})</span>
          </div>
          <button
            onClick={onClose}
            className="p-1 rounded hover:bg-white/5 text-app-muted hover:text-app-text"
            title="Close Activity Log (Ctrl+J)"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
        <div className="max-h-56 overflow-y-auto p-3 space-y-1 font-mono text-[11px]">
          {logs.length === 0 && audits.length === 0 ? (
            <div className="py-6 text-center text-app-dim">No recent operations recorded in this session.</div>
          ) : (
            <>
              {logs.map((l) => (
                <div key={l.id} className="flex items-start gap-2.5 py-1 border-b border-app-border/40">
                  <span className="text-app-dim shrink-0">{l.ts}</span>
                  <span
                    className={`shrink-0 ${
                      l.level === 'ok'
                        ? 'text-emerald-400'
                        : l.level === 'err'
                        ? 'text-red-400'
                        : l.level === 'warn'
                        ? 'text-amber-400'
                        : 'text-indigo-300'
                    }`}
                  >
                    [{l.source}]
                  </span>
                  <span className="text-app-text break-words">{l.message}</span>
                </div>
              ))}
              {audits.slice(0, 12).map((a) => (
                <div key={a.id} className="flex items-center justify-between py-1 text-app-dim border-b border-app-border/30">
                  <span>
                    {a.action} ({a.resource_type})
                  </span>
                  <span>{new Date(a.created_at).toLocaleTimeString()}</span>
                </div>
              ))}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
