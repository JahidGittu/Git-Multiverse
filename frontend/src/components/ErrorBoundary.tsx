import React from 'react';
import { AlertTriangle, RotateCcw } from 'lucide-react';
import { humanizeError } from '../utils/errorMessages';

interface ErrorBoundaryProps {
  children: React.ReactNode;
  resetKey?: string;
  onResetHome?: () => void;
}

interface ErrorBoundaryState {
  error: Error | null;
}

export default class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { error: null };
  }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidUpdate(prevProps: ErrorBoundaryProps) {
    if (this.state.error && prevProps.resetKey !== this.props.resetKey) {
      this.setState({ error: null });
    }
  }

  render() {
    if (this.state.error) {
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

            <div className="flex items-center gap-2 justify-end">
              <button
                type="button"
                onClick={() => this.setState({ error: null })}
                className="btn-secondary"
              >
                <RotateCcw className="w-3.5 h-3.5" />
                Retry View
              </button>
              {this.props.onResetHome && (
                <button
                  type="button"
                  onClick={() => {
                    this.setState({ error: null });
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
