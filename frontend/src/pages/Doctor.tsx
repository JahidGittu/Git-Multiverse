import { useState } from 'react';
import { runDiagnostics, fixDiagnostic } from '../api';
import type { DiagnosticResult } from '../api/types';
import { useToast } from '../components/Toast';

export default function Doctor() {
  const [results, setResults] = useState<DiagnosticResult[]>([]);
  const [loading, setLoading] = useState(false);
  const [ran, setRan] = useState(false);
  const { toast } = useToast();

  const handleRun = async () => {
    setLoading(true);
    try {
      const res = await runDiagnostics();
      setResults(res || []);
      setRan(true);
      const issues = (res || []).filter((r) => r.status !== 'pass');
      if (issues.length === 0) toast('All checks passed!', 'success');
      else toast(`${issues.length} issue(s) found`, 'warning');
    } catch { toast('Diagnostics failed', 'error'); }
    setLoading(false);
  };

  const handleFix = async (name: string) => {
    try {
      await fixDiagnostic(name);
      toast(`Fixed: ${name}`, 'success');
      handleRun();
    } catch { toast(`Could not fix: ${name}`, 'error'); }
  };

  const passes = results.filter((r) => r.status === 'pass');
  const issues = results.filter((r) => r.status !== 'pass');

  return (
    <div className="fade-in space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="page-title">Configuration Doctor</h1>
          <p className="text-sm text-brand-text-secondary mt-1">Diagnose and fix Git configuration issues</p>
        </div>
        <button className="btn-primary" onClick={handleRun} disabled={loading}>
          {loading ? (
            <span className="flex items-center gap-2">
              <span className="w-4 h-4 border-2 border-white/30 border-t-white rounded-full animate-spin" />
              Running...
            </span>
          ) : ran ? 'Re-run Diagnostics' : 'Run Diagnostics'}
        </button>
      </div>

      {ran && (
        <>
          <div className="grid grid-cols-3 gap-4">
            <div className="card">
              <p className="text-xs text-brand-text-secondary uppercase tracking-wider font-semibold">Total Checks</p>
              <p className="text-2xl font-bold text-brand-text-primary mt-1">{results.length}</p>
            </div>
            <div className="card">
              <p className="text-xs text-brand-text-secondary uppercase tracking-wider font-semibold">Passed</p>
              <p className="text-2xl font-bold text-brand-success mt-1">{passes.length}</p>
            </div>
            <div className="card">
              <p className="text-xs text-brand-text-secondary uppercase tracking-wider font-semibold">Issues</p>
              <p className="text-2xl font-bold text-brand-error mt-1">{issues.length}</p>
            </div>
          </div>

          {issues.length > 0 && (
            <div className="card border-brand-warning/30 space-y-2">
              <h2 className="section-title text-brand-warning mb-2">Issues Found</h2>
              {issues.map((r) => (
                <DiagnosticRow key={r.name} result={r} onFix={handleFix} />
              ))}
            </div>
          )}

          <div className="card space-y-2">
            <h2 className="section-title mb-2">All Checks</h2>
            {results.map((r) => (
              <DiagnosticRow key={r.name} result={r} onFix={handleFix} />
            ))}
          </div>
        </>
      )}

      {!ran && !loading && (
        <div className="card text-center py-16">
          <div className="w-16 h-16 mx-auto rounded-full bg-brand-success/10 flex items-center justify-center mb-4">
            <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="#10B981" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
              <path d="M9 12h6m-3-3v6"/>
              <circle cx="12" cy="12" r="10"/>
            </svg>
          </div>
          <p className="text-brand-text-primary font-semibold text-lg">Run Configuration Doctor</p>
          <p className="text-sm text-brand-text-secondary mt-2 max-w-md mx-auto">
            Check your Git installation, SSH keys, PATH configuration, database health, and more. Auto-fix available for common issues.
          </p>
        </div>
      )}
    </div>
  );
}

function DiagnosticRow({ result, onFix }: { result: DiagnosticResult; onFix: (name: string) => void }) {
  const statusColors: Record<string, string> = {
    pass: 'bg-brand-success',
    fail: 'bg-brand-error',
    warn: 'bg-brand-warning',
    info: 'bg-brand-info',
  };
  const severityBadge: Record<string, string> = {
    critical: 'badge-error',
    warning: 'badge-warning',
    info: 'badge-info',
  };

  return (
    <div className="flex items-center gap-3 p-3 rounded-lg bg-brand-bg">
      <span className={`w-2.5 h-2.5 rounded-full shrink-0 ${statusColors[result.status] || 'bg-brand-text-secondary'}`} />
      <div className="flex-1 min-w-0">
        <p className="text-sm font-medium text-brand-text-primary">{result.name.replace(/-/g, ' ').replace(/\b\w/g, (l) => l.toUpperCase())}</p>
        <p className="text-xs text-brand-text-secondary truncate">{result.message}</p>
      </div>
      <span className={severityBadge[result.severity] || 'badge-info'}>{result.severity}</span>
      {result.canAutoFix && result.status !== 'pass' && (
        <button className="btn-secondary text-xs py-1 px-2" onClick={() => onFix(result.name)}>Auto Fix</button>
      )}
    </div>
  );
}
