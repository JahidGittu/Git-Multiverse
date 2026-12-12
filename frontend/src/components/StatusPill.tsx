import { AlertCircle, AlertTriangle, CheckCircle2, Info, Circle } from 'lucide-react';
import type { UnifiedSeverity } from '../api/types';

interface StatusPillProps {
  tone: UnifiedSeverity;
  label: string;
  withIcon?: boolean;
  className?: string;
  title?: string;
}

export default function StatusPill({
  tone,
  label,
  withIcon = true,
  className = '',
  title,
}: StatusPillProps) {
  const pillClass =
    tone === 'ok'
      ? 'pill-ok'
      : tone === 'warn'
      ? 'pill-warn'
      : tone === 'critical'
      ? 'pill-err'
      : tone === 'info'
      ? 'pill-accent'
      : 'pill-muted';

  const Icon =
    tone === 'ok'
      ? CheckCircle2
      : tone === 'warn'
      ? AlertTriangle
      : tone === 'critical'
      ? AlertCircle
      : tone === 'info'
      ? Info
      : Circle;

  return (
    <span className={`${pillClass} ${className}`} title={title}>
      {withIcon && <Icon className="w-3 h-3 shrink-0" aria-hidden="true" />}
      <span>{label}</span>
    </span>
  );
}
