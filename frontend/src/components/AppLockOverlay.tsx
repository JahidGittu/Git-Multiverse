import { useState } from 'react';
import { Lock, Loader2, ShieldAlert } from 'lucide-react';
import BrandMark from './BrandMark';

interface AppLockOverlayProps {
  locked: boolean;
  onUnlock: (passcode: string) => Promise<boolean>;
}

export default function AppLockOverlay({ locked, onUnlock }: AppLockOverlayProps) {
  const [passcode, setPasscode] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  if (!locked) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!passcode.trim() || busy) return;
    setBusy(true);
    setError('');
    try {
      const ok = await onUnlock(passcode);
      if (ok) {
        setPasscode('');
      } else {
        setError('Incorrect session passcode. Try again.');
      }
    } catch (err) {
      setError(String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Unlock GitMultiverse session"
      className="fixed inset-0 z-[120] bg-sb-bg/95 backdrop-blur-sm flex items-center justify-center p-4"
    >
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-md rounded-[14px] bg-app-surface border border-app-border-strong p-6 shadow-2xl space-y-4"
      >
        <div className="flex items-center gap-3">
          <div className="w-10 h-10 rounded-[10px] well-indigo flex items-center justify-center shrink-0">
            <Lock className="w-5 h-5" />
          </div>
          <div>
            <h2 className="text-base font-bold text-app-text flex items-center gap-2">
              GitMultiverse is locked
            </h2>
            <p className="text-xs text-app-muted">Unlock to continue working in this desktop session.</p>
          </div>
        </div>

        <div className="space-y-1.5">
          <label htmlFor="session-unlock-passcode" className="field-label">
            Enter app password
          </label>
          <input
            id="session-unlock-passcode"
            name="sessionPasscode"
            type="password"
            autoFocus
            value={passcode}
            onChange={(e) => setPasscode(e.target.value)}
            placeholder="Enter session passcode..."
            className="input"
          />
          {error && (
            <div className="text-xs text-app-err flex items-center gap-1.5 pt-1">
              <ShieldAlert className="w-3.5 h-3.5 shrink-0" />
              <span>{error}</span>
            </div>
          )}
        </div>

        <div className="p-2.5 rounded-[8px] bg-app-input border border-app-border text-[11px] text-app-muted leading-relaxed">
          App lock protects this UI session only. Device, filesystem, and disk security remain OS responsibilities.
        </div>

        <div className="flex items-center justify-between pt-1">
          <span className="flex items-center gap-1.5 text-[11px] text-app-dim">
            <BrandMark className="w-4 h-4" /> GitMultiverse Session Guard
          </span>
          <button type="submit" disabled={busy || !passcode.trim()} className="btn-primary">
            {busy && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
            Unlock app
          </button>
        </div>
      </form>
    </div>
  );
}
