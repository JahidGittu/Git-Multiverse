import BrandMark from './BrandMark';

interface SplashOverlayProps {
  visible: boolean;
  stageText: string;
  progress: number;
  version?: string;
}

export default function SplashOverlay({
  visible,
  stageText,
  progress,
  version = '2.6.2',
}: SplashOverlayProps) {
  const clamped = Math.max(8, Math.min(100, progress));

  return (
    <div
      data-testid="splash-overlay"
      aria-hidden={!visible}
      className={`fixed inset-0 z-50 flex flex-col items-center justify-center bg-app-chrome select-none transition-all duration-300 ease-out ${
        visible ? 'opacity-100 scale-100' : 'opacity-0 scale-[1.015] pointer-events-none'
      }`}
    >
      {/* Allow dragging frameless desktop window even during initial startup */}
      <div className="wails-drag fixed top-0 left-0 right-0 h-10" />

      <div className="relative flex flex-col items-center text-center px-6 max-w-md w-full">
        {/* Soft portal aura behind official G-Portal brand mark */}
        <div className="relative mb-5">
          <div
            className="absolute -inset-4 rounded-full bg-app-accent/20 blur-xl animate-pulse"
            aria-hidden="true"
          />
          <BrandMark className="relative w-16 h-16 drop-shadow-lg" />
        </div>

        <div className="flex items-center gap-2 mb-1.5">
          <span className="text-lg font-semibold tracking-tight text-app-text">
            GitMultiverse
          </span>
          <span className="px-1.5 py-0.5 text-[10px] font-mono rounded bg-app-surface border border-app-border text-app-accent-soft">
            v{version}
          </span>
        </div>

        <p className="text-[11px] text-app-muted mb-6">
          Multi-Account Git · Post-Quantum .env Vault · Device Sync
        </p>

        {/* Precision thin loading track reflecting actual startup stage */}
        <div className="w-60 h-[3px] rounded-full bg-app-border/70 overflow-hidden mb-3 relative">
          <div
            className="h-full rounded-full bg-gradient-to-r from-app-accent via-sky-400 to-app-accent transition-[width] duration-300 ease-out"
            style={{ width: `${clamped}%` }}
          />
        </div>

        <div className="text-[11px] font-mono text-app-dim h-4 flex items-center justify-center">
          {stageText}
        </div>
      </div>
    </div>
  );
}
