import { reportDesktopErrorDetailed } from '../api';
import type { TelemetryBreadcrumb } from '../api/types';

const MAX_BREADCRUMBS = 25;
const DEDUP_WINDOW_MS = 5000;

let currentViewLabel = 'overview';
let breadcrumbs: TelemetryBreadcrumb[] = [];
const recentSignatures = new Map<string, number>();

let telemetryCaptureState = {
  enabled: false,
  captureDesktop: true,
  captureBreadcrumbs: true,
};

const SECRET_SNIPPET_RE =
  /(gh[pousr]_[A-Za-z0-9]{10,}|github_pat_[A-Za-z0-9_]{12,}|glpat-[A-Za-z0-9\-_]{10,}|-----BEGIN[^-]*PRIVATE KEY|Bearer\s+\S+|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,})/gi;

export function sanitizeUiString(raw: unknown, maxLen = 96): string {
  const s = String(raw ?? '')
    .replace(/([a-zA-Z][a-zA-Z0-9+.-]*:\/\/)[^@\s/]+@/g, '$1[REDACTED]@')
    .replace(SECRET_SNIPPET_RE, '[REDACTED]')
    .replace(/[A-Za-z]:\\Users\\[^\\\s"'/]+/gi, 'C:\\Users\\[REDACTED]')
    .replace(/\/(?:home|Users)\/[^/\s"':]+/g, '/home/[REDACTED]')
    .replace(/\s+/g, ' ')
    .trim();
  if (!s) return '';
  return s.length > maxLen ? `${s.slice(0, maxLen)}…` : s;
}

export function setTelemetryCapturePreferences(prefs: {
  enabled: boolean;
  captureDesktop?: boolean;
  captureBreadcrumbs?: boolean;
}) {
  telemetryCaptureState = {
    enabled: Boolean(prefs.enabled),
    captureDesktop: prefs.captureDesktop ?? true,
    captureBreadcrumbs: prefs.captureBreadcrumbs ?? true,
  };
}

export function isAutoTelemetryCaptureEnabled(): boolean {
  return telemetryCaptureState.enabled && telemetryCaptureState.captureDesktop;
}

export function setTelemetryCurrentView(viewLabel: string) {
  const clean = sanitizeUiString(viewLabel, 64) || 'overview';
  if (clean === currentViewLabel) return;
  currentViewLabel = clean;
  recordBreadcrumb('ui.nav', clean);
}

export function getTelemetryCurrentView(): string {
  return currentViewLabel;
}

export function recordBreadcrumb(category: string, target: string, detail = '') {
  const cleanTarget = sanitizeUiString(target, 96);
  const cleanDetail = sanitizeUiString(detail, 128);
  if (!cleanTarget && !cleanDetail) return;

  const entry: TelemetryBreadcrumb = {
    at: new Date().toISOString(),
    category: sanitizeUiString(category, 32) || 'ui.step',
    target: cleanTarget,
    ...(cleanDetail ? { detail: cleanDetail } : {}),
  };

  breadcrumbs.push(entry);
  if (breadcrumbs.length > MAX_BREADCRUMBS) {
    breadcrumbs = breadcrumbs.slice(breadcrumbs.length - MAX_BREADCRUMBS);
  }
}

export function getBreadcrumbsSnapshot(): TelemetryBreadcrumb[] {
  return telemetryCaptureState.captureBreadcrumbs ? [...breadcrumbs] : [];
}

function shouldSkipDuplicate(code: string, message: string): boolean {
  const sig = `${code}|${message.slice(0, 120)}`;
  const now = Date.now();
  const prev = recentSignatures.get(sig);
  if (prev && now - prev < DEDUP_WINDOW_MS) {
    return true;
  }
  recentSignatures.set(sig, now);
  if (recentSignatures.size > 60) {
    for (const [k, t] of recentSignatures) {
      if (now - t > DEDUP_WINDOW_MS) recentSignatures.delete(k);
    }
  }
  return false;
}

export function captureOptInDesktopError(
  component: string,
  code: string,
  message: string,
  stack = '',
  forceQueue = false,
) {
  const cleanMsg = sanitizeUiString(message, 512) || 'Unspecified UI error';
  const cleanComp = sanitizeUiString(component || currentViewLabel, 96) || 'desktop';
  if (!forceQueue && !isAutoTelemetryCaptureEnabled()) {
    return Promise.resolve(null);
  }
  if (!forceQueue && shouldSkipDuplicate(code, cleanMsg)) {
    return Promise.resolve(null);
  }
  const crumbs = telemetryCaptureState.captureBreadcrumbs || forceQueue ? [...breadcrumbs] : [];
  return reportDesktopErrorDetailed('desktop', cleanComp, code, cleanMsg, sanitizeUiString(stack, 2000), crumbs, forceQueue).catch(
    () => null,
  );
}

let listenersInstalled = false;

function extractSafeControlTarget(el: HTMLElement | null): string {
  if (!el) return '';
  const actionable = el.closest(
    'button, a, [role="button"], [role="menuitem"], [role="tab"], input[type="checkbox"], input[type="radio"]',
  ) as HTMLElement | null;
  if (!actionable) return '';

  // Never read arbitrary values from text inputs, password fields, or elements marked data-private
  if (actionable.closest('[data-private="true"]')) return 'private-control';
  const tag = actionable.tagName.toLowerCase();
  if (tag === 'input') {
    const label = actionable.getAttribute('aria-label') || actionable.getAttribute('name') || actionable.id || 'toggle';
    return sanitizeUiString(`input:${label}`, 64);
  }

  const explicit = actionable.getAttribute('data-track') || actionable.getAttribute('aria-label');
  if (explicit) return sanitizeUiString(explicit, 72);

  // Use concise visible label text if short and non-sensitive
  const text = (actionable.textContent || '').replace(/\s+/g, ' ').trim();
  if (text) return sanitizeUiString(text, 72);

  return sanitizeUiString(`${tag}${actionable.id ? '#' + actionable.id : ''}`, 64);
}

export function installGlobalTelemetryListeners() {
  if (listenersInstalled || typeof window === 'undefined') return;
  listenersInstalled = true;

  document.addEventListener(
    'click',
    (ev) => {
      const target = ev.target as HTMLElement | null;
      if (target?.closest('input[type="password"], textarea, select')) return;
      const safeTarget = extractSafeControlTarget(target);
      if (safeTarget) {
        recordBreadcrumb('ui.click', safeTarget, currentViewLabel);
      }
    },
    true,
  );
}
