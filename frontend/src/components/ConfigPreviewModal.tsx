import { ArrowRight, FileCode2, Info } from 'lucide-react';
import Modal from './Modal';
import type { ConfigPreviewResult } from '../api/types';

interface ConfigPreviewModalProps {
  preview: ConfigPreviewResult | null;
  busy?: boolean;
  onClose: () => void;
  onConfirm: () => void | Promise<void>;
}

export default function ConfigPreviewModal({
  preview,
  busy = false,
  onClose,
  onConfirm,
}: ConfigPreviewModalProps) {
  if (!preview) return null;

  return (
    <Modal
      open={Boolean(preview)}
      onClose={onClose}
      title={preview.actionTitle || 'Preview Configuration Changes'}
      width="max-w-xl"
    >
      <div className="space-y-4">
        <p className="text-xs text-app-muted leading-relaxed">{preview.summary}</p>

        <div className="rounded-lg border border-app-border overflow-hidden divide-y divide-app-border bg-app-input">
          {preview.changes.map((c, idx) => (
            <div key={`${c.targetFile}-${c.key}-${idx}`} className="p-3 space-y-1.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-app-accent-soft truncate">
                  <FileCode2 className="w-3.5 h-3.5 shrink-0" />
                  <span className="truncate">{c.targetFile}</span>
                </span>
                <span className="font-mono text-[11px] font-semibold text-app-text shrink-0">{c.key}</span>
              </div>
              <div className="flex flex-wrap items-center gap-2 font-mono text-[11px]">
                <span className="px-2 py-0.5 rounded bg-app-surface border border-app-border text-app-dim line-through max-w-full truncate">
                  {c.before}
                </span>
                <ArrowRight className="w-3.5 h-3.5 text-app-muted shrink-0" />
                <span className="px-2 py-0.5 rounded bg-app-surface border border-app-ok/40 text-app-ok max-w-full truncate">
                  {c.after}
                </span>
              </div>
            </div>
          ))}
        </div>

        {preview.undoNote && (
          <div className="flex items-start gap-2 text-xs text-app-dim">
            <Info className="w-3.5 h-3.5 shrink-0 mt-0.5 text-app-accent-soft" />
            <span>{preview.undoNote}</span>
          </div>
        )}

        <div className="flex items-center justify-end gap-2 pt-2 border-t border-app-border">
          <button type="button" onClick={onClose} disabled={busy} className="btn-secondary">
            Cancel
          </button>
          <button
            type="button"
            onClick={() => void onConfirm()}
            disabled={busy}
            className="btn-primary"
          >
            {busy ? 'Applying...' : 'Apply Changes'}
          </button>
        </div>
      </div>
    </Modal>
  );
}
