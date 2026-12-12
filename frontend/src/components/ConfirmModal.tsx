import { AlertTriangle, ShieldAlert } from 'lucide-react';
import Modal from './Modal';

interface ConfirmModalProps {
  open: boolean;
  onClose: () => void;
  onConfirm: () => void | Promise<void>;
  title: string;
  description: string;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
  busy?: boolean;
  children?: React.ReactNode;
}

export default function ConfirmModal({
  open,
  onClose,
  onConfirm,
  title,
  description,
  confirmLabel = 'Confirm',
  cancelLabel = 'Cancel',
  danger = false,
  busy = false,
  children,
}: ConfirmModalProps) {
  return (
    <Modal open={open} onClose={onClose} title={title} width="max-w-md">
      <div className="space-y-4">
        <div className="flex items-start gap-2.5 text-xs text-app-muted leading-relaxed">
          {danger ? (
            <ShieldAlert className="w-4 h-4 text-app-err shrink-0 mt-0.5" />
          ) : (
            <AlertTriangle className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
          )}
          <p>{description}</p>
        </div>
        {children}
        <div className="flex items-center justify-end gap-2 pt-2 border-t border-app-border">
          <button type="button" onClick={onClose} disabled={busy} className="btn-secondary">
            {cancelLabel}
          </button>
          <button
            type="button"
            onClick={() => void onConfirm()}
            disabled={busy}
            className={danger ? 'btn-danger' : 'btn-primary'}
          >
            {busy ? 'Applying...' : confirmLabel}
          </button>
        </div>
      </div>
    </Modal>
  );
}
