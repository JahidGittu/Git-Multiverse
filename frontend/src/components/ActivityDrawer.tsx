import { useState } from 'react';
import { X, Terminal, Shield } from 'lucide-react';
import type { AuditLog, OutputLogEntry } from '../api/types';

interface ActivityDrawerProps {
  open: boolean;
  onClose: () => void;
  logs: OutputLogEntry[];
  audits: AuditLog[];
}

export default function ActivityDrawer({ open, onClose, logs, audits }: ActivityDrawerProps) {
  const [tab, setTab] = useState<'output' | 'audit'>('output');

  if (!open) return null;

  return (
    <section className="h-48 shrink-0 bg-[#181818] border-t border-app-border flex flex-col">
      <div className="h-8 px-3 border-b border-app-border flex items-center justify-between bg-[#181818] select-none shrink-0">
        <div className="flex items-center gap-4">
          <button
            type="button"
            onClick={() => setTab('output')}
            className={`h-8 px-1 text-[11px] font-medium uppercase tracking-wide flex items-center gap-1.5 border-b-2 transition-colors ${
              tab === 'output'
                ? 'border-[#3794FF] text-app-text'
                : 'border-transparent text-app-dim hover:text-app-muted'
            }`}
          >
            <Terminal className="w-3 h-3 text-[#3794FF]" />
            <span>Output</span>
            <span className="font-mono text-[10px] text-app-dim">({logs.length})</span>
          </button>

          <button
            type="button"
            onClick={() => setTab('audit')}
            className={`h-8 px-1 text-[11px] font-medium uppercase tracking-wide flex items-center gap-1.5 border-b-2 transition-colors ${
              tab === 'audit'
                ? 'border-[#3794FF] text-app-text'
                : 'border-transparent text-app-dim hover:text-app-muted'
            }`}
          >
            <Shield className="w-3 h-3 text-emerald-400" />
            <span>Audit Trail</span>
            <span className="font-mono text-[10px] text-app-dim">({audits.length})</span>
          </button>
        </div>

        <button
          type="button"
          onClick={onClose}
          className="p-1 rounded hover:bg-app-hover text-app-muted hover:text-app-text transition-colors"
          title="Close Output Panel (Ctrl+J)"
        >
          <X className="w-3.5 h-3.5" />
        </button>
      </div>

      <div className="flex-1 overflow-y-auto px-4 py-2 font-mono text-[11px] bg-[#141416] space-y-1">
        {tab === 'output' ? (
          logs.length === 0 ? (
            <div className="py-8 text-center text-app-dim">
              No operations recorded in this session yet.
            </div>
          ) : (
            logs.map((l) => (
              <div key={l.id} className="flex items-start gap-2.5 py-0.5 border-b border-app-border/30">
                <span className="text-app-dim shrink-0">{l.ts}</span>
                <span
                  className={`shrink-0 ${
                    l.level === 'ok'
                      ? 'text-emerald-400'
                      : l.level === 'err'
                      ? 'text-red-400'
                      : l.level === 'warn'
                      ? 'text-amber-400'
                      : 'text-[#75BEFF]'
                  }`}
                >
                  [{l.source}]
                </span>
                <span className="text-app-text break-words">{l.message}</span>
              </div>
            ))
          )
        ) : audits.length === 0 ? (
          <div className="py-8 text-center text-app-dim">No persistent audit entries yet.</div>
        ) : (
          audits.slice(0, 20).map((a) => (
            <div
              key={a.id}
              className="flex items-center justify-between py-0.5 text-app-muted border-b border-app-border/30"
            >
              <span>
                <span className="text-[#75BEFF]">[{a.resource_type}]</span> {a.action}
              </span>
              <span className="text-app-dim">{new Date(a.created_at).toLocaleTimeString()}</span>
            </div>
          ))
        )}
      </div>
    </section>
  );
}
