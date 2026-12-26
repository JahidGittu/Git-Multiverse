import React from 'react';
import { AlertTriangle, Check, RotateCcw, Send } from 'lucide-react';
import { humanizeError } from '../utils/errorMessages';
import { reportDesktopErrorDetailed } from '../api';
import { getBreadcrumbsSnapshot, sanitizeUiString } from '../utils/telemetryBreadcrumbs';

interface ErrorBoundaryProps {
  children: React.ReactNode;
  resetKey?: string;
  viewName?: string;
  onResetHome?: () => void;
}

interface ErrorBoundaryState {
  error: Error | null;
  queuedNotice: string;
}

export default class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { error: null, queuedNotice: '' };
  }

  static getDerivedStateFromError(error: Error): Partial<ErrorBoundaryState> {
    return { error, queuedNotice: '' };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    const comp = this.props.viewName || this.props.resetKey || 'view';
    const stack = sanitizeUiString(info?.componentStack || error?.stack || '', 3000);
    const msg = sanitizeUiString(error?.message || String(error), 512);
    void reportDesktopErrorDetailed('desktop', comp, 'UI_RENDER_ERROR', msg, stack, getBreadcrumbsSnapshot(), false).catch(
      () => {},
    );
  }

  componentDidUpdate(prevProps: ErrorBoundaryProps) {
    if (this.state.error && prevProps.resetKey !== this.props.resetKey) {
      this.setState({ error: null, queuedNotice: '' });
    }
  }

  render() {
    if (this.state.error) {
      const comp = this.props.viewName || this.props.resetKey || 'view';
      return (
        <div className="h-full w-full flex items-center justify-center p-8 bg-app-bg">
          <div className="surface max-w-lg w-full p-6 space-y-4 border-app-warn/40">
            <div className="flex items-start gap-3">
              <AlertTriangle className="w-5 h-5 text-app-warn shrink-0 mt-0.5" />
              <div className="min-w-0">
                <h2 className="text-sm font-semibold text-app-text">View Rendering Error Prevented</h2>
                <p className="text-xs text-app-muted mt-1">
                  The active view encountered an unexpected runtime error. The rest of your workspace stays intact.
                </p>
              </div>
            </div>

            <pre className="p-3 rounded bg-app-input border border-app-border font-mono text-xs text-app-warn overflow-x-auto select-text whitespace-pre-wrap">
              {humanizeError(this.state.error.message)}
            </pre>

            {this.state.queuedNotice && (
              <div className="p-2.5 rounded bg-app-ok/10 border border-app-ok/30 text-xs text-app-ok flex items-center gap-2">
                <Check className="w-3.5 h-3.5 shrink-0" />
                <span>{this.state.queuedNotice}</span>
              </div>
            )}

            <div className="flex items-center gap-2 justify-end flex-wrap">
              <button
                type="button"
                onClick={async () => {
                  try {
                    const ev = await reportDesktopErrorDetailed(
                      'desktop',
                      comp,
                      'UI_RENDER_ERROR',
                      sanitizeUiString(this.state.error?.message || 'Render error', 512),
                      sanitizeUiString(this.state.error?.stack || '', 3000),
                      getBreadcrumbsSnapshot(),
                      true,
                    );
                    this.setState({
                      queuedNotice: ev
                        ? `Redacted crash report queued cleanly (ID ${ev.fingerprint}). Check Settings -> Security & Privacy.`
                        : 'Redacted crash report queued cleanly.',
                    });
                  } catch {
                    this.setState({ queuedNotice: 'Saved crash details in local diagnostics queue.' });
                  }
                }}
                className="btn-secondary"
              >
                <Send className="w-3.5 h-3.5" />
                Queue Redacted Report
              </button>
              <button
                type="button"
                onClick={() => this.setState({ error: null, queuedNotice: '' })}
                className="btn-secondary"
              >
                <RotateCcw className="w-3.5 h-3.5" />
                Retry View
              </button>
              {this.props.onResetHome && (
                <button
                  type="button"
                  onClick={() => {
                    this.setState({ error: null, queuedNotice: '' });
                    this.props.onResetHome?.();
                  }}
                  className="btn-primary"
                >
                  Back to Overview
                </button>
              )}
            </div>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}
