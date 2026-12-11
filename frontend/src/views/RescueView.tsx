import { useState } from 'react';
import {
  FolderOpen,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  Wrench,
  FolderUp,
  ChevronDown,
  ChevronUp,
} from 'lucide-react';
import type { Account, RepoConfigInspection } from '../api/types';

interface RescueViewProps {
  repoPath: string;
  inspection: RepoConfigInspection | null;
  accounts: Account[];
  loading: boolean;
  onBrowseRepo: () => void;
  onRefresh: () => void;
  onAnalyzeError: (errText: string) => Promise<void>;
  onApplyFix: (fixID: string, params?: Record<string, string>) => Promise<void>;
  onUnsetKey: (scope: string, key: string) => Promise<void>;
  onBindAccount: (accountName: string, scope: 'local' | 'dir') => Promise<void>;
}

export default function RescueView({
  repoPath,
  inspection,
  accounts,
  loading,
  onBrowseRepo,
  onRefresh,
  onAnalyzeError,
  onApplyFix,
  onUnsetKey,
  onBindAccount,
}: RescueViewProps) {
  const [pasteOpen, setPasteOpen] = useState(false);
  const [errText, setErrText] = useState('');
  const [bindAcct, setBindAcct] = useState(accounts[0]?.name || '');
  const [analyzing, setAnalyzing] = useState(false);

  const handleDiagnose = async (e: React.FormEvent) => {
    e.preventDefault();
    setAnalyzing(true);
    try {
      await onAnalyzeError(errText);
    } finally {
      setAnalyzing(false);
    }
  };

  return (
    <div className="px-8 py-7 max-w-4xl mx-auto space-y-6">
      {/* Header */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-xl font-semibold text-app-text tracking-tight">403 & Identity Rescue</h1>
          <div className="text-xs font-mono text-app-muted truncate mt-1">
            {inspection?.repoPath || repoPath || 'Select a repository folder'}
          </div>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <button onClick={onBrowseRepo} className="btn-secondary">
            <FolderOpen className="w-3.5 h-3.5" />
            Change Folder
          </button>
          <button onClick={onRefresh} disabled={loading} className="btn-secondary px-2.5" title="Re-inspect">
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* Collapsible Paste Terminal Error Drawer */}
      <div className="surface overflow-hidden">
        <button
          onClick={() => setPasteOpen((v) => !v)}
          className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-app-hover/50 transition-colors"
        >
          <div className="flex items-center gap-2.5">
            <ShieldAlert className="w-4 h-4 text-amber-400" />
            <span className="text-xs font-medium text-app-text">
              Got a Git 403 or Permission error? Paste terminal output to diagnose automatically
            </span>
          </div>
          {pasteOpen ? <ChevronUp className="w-4 h-4 text-app-muted" /> : <ChevronDown className="w-4 h-4 text-app-muted" />}
        </button>

        {pasteOpen && (
          <form onSubmit={handleDiagnose} className="p-4 pt-0 space-y-3 border-t border-app-border">
            <textarea
              rows={3}
              value={errText}
              onChange={(e) => setErrText(e.target.value)}
              placeholder="e.g. remote: Permission to org/repo.git denied to wronguser. fatal: unable to access ... error: 403"
              className="input font-mono mt-3 resize-none"
            />
            <div className="flex justify-between items-center">
              <button
                type="button"
                onClick={() =>
                  setErrText(
                    'remote: Permission to PTTABD/Module-7-part---4-Grid-Responsive-Practice-Resources.git denied to codegittu.\nfatal: unable to access: The requested URL returned error: 403'
                  )
                }
                className="text-xs text-app-accent-hover hover:underline"
              >
                Use 403 Example
              </button>
              <button type="submit" disabled={analyzing} className="btn-primary">
                <Wrench className="w-3.5 h-3.5" />
                {analyzing ? 'Analyzing...' : 'Analyze Error'}
              </button>
            </div>
          </form>
        )}
      </div>

      {/* Wrong-Folder Alert */}
      {inspection?.wrongFolder?.detected && (
        <div className="surface p-4 border-amber-500/35 bg-amber-500/5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
          <div className="flex items-start gap-3">
            <FolderUp className="w-5 h-5 text-amber-400 shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-amber-200">
                Git Initialized Inside Asset Subfolder
              </div>
              <p className="text-xs text-app-muted mt-1">{inspection.wrongFolder.reason}</p>
            </div>
          </div>
          <button onClick={() => onApplyFix('move-repo-up')} className="btn-primary shrink-0">
            Move .git to Parent Folder
          </button>
        </div>
      )}

      {/* Detected Issues */}
      <div className="space-y-3">
        <h2 className="text-xs font-semibold uppercase tracking-wider text-app-muted">
          Diagnosed Issues ({inspection?.issues.length ?? 0})
        </h2>

        {!inspection || inspection.issues.length === 0 ? (
          <div className="surface p-5 flex items-center gap-3 text-xs text-emerald-300">
            <ShieldCheck className="w-4 h-4 text-emerald-400 shrink-0" />
            <span>No transport auth collisions or config precedence overrides detected in this repository.</span>
          </div>
        ) : (
          <div className="space-y-2.5">
            {inspection.issues.map((iss) => (
              <div
                key={iss.id}
                className="surface p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-4"
              >
                <div className="space-y-1 min-w-0">
                  <div className="flex items-center gap-2">
                    <span className={iss.severity === 'critical' ? 'pill-err' : 'pill-warn'}>
                      {iss.severity.toUpperCase()}
                    </span>
                    <span className="text-xs font-semibold text-app-text">{iss.title}</span>
                  </div>
                  <p className="text-xs text-app-muted">{iss.explanation}</p>
                </div>
                <button
                  onClick={() => onApplyFix(iss.fixId, iss.params)}
                  className="btn-primary shrink-0"
                >
                  {iss.fixLabel}
                </button>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Remotes & Transport Isolation */}
      {inspection && inspection.remotes.length > 0 && (
        <div className="space-y-3">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-app-muted">
            Remote Transport & Credentials
          </h2>
          <div className="surface divide-y divide-app-border">
            {inspection.remotes.map((r) => (
              <div key={r.name} className="p-4 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <span className="text-xs font-mono font-semibold text-app-text">{r.name}</span>
                    <span className="pill-muted">{r.protocol.toUpperCase()}</span>
                    <span className="text-xs font-mono text-app-muted truncate">{r.url}</span>
                  </div>
                  <span
                    className={
                      r.authMechanism === 'gitm-credential' || r.authMechanism === 'ssh-identities-only'
                        ? 'pill-ok'
                        : 'pill-warn'
                    }
                  >
                    {r.authMechanism}
                  </span>
                </div>

                {r.conflictingRule && (
                  <p className="text-xs text-amber-300">{r.conflictingRule}</p>
                )}

                {r.protocol === 'https' && (
                  <div className="flex flex-wrap items-center gap-2">
                    <select
                      value={bindAcct || r.expectedAccount || accounts[0]?.name || ''}
                      onChange={(e) => setBindAcct(e.target.value)}
                      className="select w-44"
                    >
                      {accounts.map((a) => (
                        <option key={a.id} value={a.name}>
                          {a.name}
                        </option>
                      ))}
                    </select>
                    <button
                      onClick={() =>
                        onApplyFix('bind-account-https', {
                          account: bindAcct || r.expectedAccount || accounts[0]?.name || '',
                          clearCached: 'true',
                        })
                      }
                      className="btn-primary"
                    >
                      Bind HTTPS (!gitm credential)
                    </button>
                    <button
                      onClick={() =>
                        onApplyFix('switch-remote-ssh', {
                          account: bindAcct || r.expectedAccount || accounts[0]?.name || '',
                          remote: r.name,
                        })
                      }
                      className="btn-secondary"
                    >
                      Switch to Isolated SSH
                    </button>
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Config Precedence Waterfall (Local > includeIf > Global) */}
      <div className="space-y-3">
        <div className="flex items-center justify-between">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-app-muted">
            Config Precedence Waterfall
          </h2>
          <div className="flex items-center gap-2">
            <select
              value={bindAcct || accounts[0]?.name || ''}
              onChange={(e) => setBindAcct(e.target.value)}
              className="select w-40 py-1"
            >
              {accounts.map((a) => (
                <option key={a.id} value={a.name}>
                  {a.name}
                </option>
              ))}
            </select>
            <button
              onClick={() => onBindAccount(bindAcct || accounts[0]?.name || '', 'local')}
              className="btn-secondary py-1.5"
            >
              Bind Locally
            </button>
          </div>
        </div>

        <div className="surface divide-y divide-app-border">
          {!inspection || inspection.waterfall.length === 0 ? (
            <div className="p-5 text-center text-xs text-app-dim">No config entries resolved.</div>
          ) : (
            inspection.waterfall.map((w, i) => (
              <div key={`${w.scope}-${w.key}-${i}`} className="px-4 py-2.5 flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className={w.scope === 'local' ? 'pill-accent' : w.scope === 'includeIf' ? 'pill-ok' : 'pill-muted'}>
                      {w.scope}
                    </span>
                    <span className="text-xs font-mono text-app-text">{w.key}</span>
                    <span className="text-xs font-mono text-app-muted break-all">= {w.value || '""'}</span>
                  </div>
                  <div className="text-[11px] font-mono text-app-dim mt-0.5 truncate">
                    {w.origin} {w.overriddenBy ? `• Shadowed by ${w.overriddenBy}` : ''}
                  </div>
                </div>
                {(w.scope === 'local' || w.scope === 'global') &&
                  (w.key === 'user.name' || w.key === 'user.email') && (
                    <button
                      onClick={() => onUnsetKey(w.scope, w.key)}
                      className="btn-ghost p-1.5 text-red-400 hover:bg-red-500/10 shrink-0"
                      title={`Unset ${w.scope} ${w.key}`}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  )}
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
