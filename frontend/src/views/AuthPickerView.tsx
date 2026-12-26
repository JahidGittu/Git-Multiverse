import { useEffect, useState } from 'react';
import { Check, FolderGit2, KeyRound, Loader2, ShieldAlert, ShieldCheck, X } from 'lucide-react';
import {
  cancelAuthPicker,
  getAccounts,
  getAuthPickerContext,
  submitAuthPickerSelection,
  windowClose,
} from '../api';
import type { Account, AuthPickerContext } from '../api/types';
import { humanizeError } from '../utils/errorMessages';
import BrandMark from '../components/BrandMark';

export default function AuthPickerView() {
  const [ctx, setCtx] = useState<AuthPickerContext>({ repoPath: '', host: '' });
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [selectedAcct, setSelectedAcct] = useState('');
  const [patToken, setPatToken] = useState('');
  const [showPatInput, setShowPatInput] = useState(false);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const [pickerCtx, acctList] = await Promise.all([
          getAuthPickerContext().catch(() => ({ repoPath: '', host: '' })),
          getAccounts().catch(() => [] as Account[]),
        ]);
        if (!alive) return;
        setCtx(pickerCtx);
        setAccounts(acctList);
        const def = acctList.find((a) => a.is_default) || acctList[0];
        if (def) {
          setSelectedAcct(def.name);
          if (!def.has_token) setShowPatInput(true);
        } else {
          setShowPatInput(true);
        }
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
    };
  }, []);

  const repoTitle = ctx.repoPath
    ? ctx.repoPath.split(/[\\/]/).filter(Boolean).pop() || ctx.repoPath
    : 'Remote Operation';

  const activeObj = accounts.find((a) => a.name === selectedAcct);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMsg('');
    if (!selectedAcct && !patToken.trim()) {
      setErrorMsg('Choose an account or paste a Personal Access Token.');
      return;
    }
    setSubmitting(true);
    try {
      await submitAuthPickerSelection(ctx.repoPath, ctx.host, selectedAcct, patToken.trim());
    } catch (err) {
      setErrorMsg(humanizeError(err));
      setSubmitting(false);
    }
  };

  const handleCancel = () => {
    cancelAuthPicker().catch(() => windowClose().catch(() => {}));
  };

  return (
    <div className="h-screen w-screen flex flex-col bg-app-chrome text-app-text overflow-hidden rounded-[8px] border border-app-border select-none">
      {/* Compact Frameless Titlebar */}
      <header className="h-8 shrink-0 bg-app-surface border-b border-app-border pl-3 pr-0 flex items-center justify-between wails-drag">
        <div className="flex items-center gap-2 min-w-0">
          <BrandMark className="w-4 h-4 shrink-0" />
          <span className="text-xs font-medium text-app-text truncate">
            GitMultiverse · Authenticate Push / Pull
          </span>
        </div>
        <button
          type="button"
          onClick={handleCancel}
          className="h-full w-9 flex items-center justify-center text-app-muted hover:bg-[#C42B1C] hover:text-white transition-colors wails-no-drag"
          title="Cancel"
        >
          <X className="w-3.5 h-3.5" />
        </button>
      </header>

      <form onSubmit={handleSubmit} className="flex-1 flex flex-col justify-between p-4 gap-3 overflow-y-auto bg-app-bg">
        <div className="space-y-3">
          <div className="p-2.5 rounded-md bg-app-surface border border-app-border flex items-center justify-between gap-2 text-xs">
            <div className="flex items-center gap-2 min-w-0">
              <FolderGit2 className="w-4 h-4 text-app-accent-soft shrink-0" />
              <div className="min-w-0">
                <div className="font-semibold text-app-text truncate">{repoTitle}</div>
                {ctx.repoPath && (
                  <div className="text-[11px] font-mono text-app-dim truncate">{ctx.repoPath}</div>
                )}
              </div>
            </div>
            <span className="pill-info font-mono shrink-0">{ctx.host || 'https'}</span>
          </div>

          {errorMsg && (
            <div className="banner-warn text-xs">
              <ShieldAlert className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
              <span>{errorMsg}</span>
            </div>
          )}

          {loading ? (
            <div className="py-10 flex items-center justify-center gap-2 text-xs text-app-muted">
              <Loader2 className="w-4 h-4 animate-spin" /> Loading accounts...
            </div>
          ) : (
            <div className="space-y-2">
              {accounts.length > 0 && (
                <div className="space-y-1">
                  <div className="text-[11px] font-medium text-app-muted">Select Git Account</div>
                  <div className="max-h-40 overflow-y-auto divide-y divide-app-border surface">
                    {accounts.map((acc) => {
                      const picked = acc.name === selectedAcct;
                      return (
                        <button
                          key={acc.id}
                          type="button"
                          onClick={() => {
                            setSelectedAcct(acc.name);
                            if (!acc.has_token && !acc.ssh_key_id) {
                              setShowPatInput(true);
                            }
                          }}
                          className={`w-full px-3 py-2 flex items-center justify-between gap-2 text-left text-xs transition-colors ${
                            picked ? 'bg-app-selected text-app-selected-text' : 'hover:bg-app-hover/60'
                          }`}
                        >
                          <div className="min-w-0">
                            <div className="font-medium text-app-text flex items-center gap-1.5">
                              {picked && <Check className="w-3.5 h-3.5 text-app-accent-soft shrink-0" />}
                              <span className="truncate">{acc.name}</span>
                              <span className="pill-muted">{acc.provider}</span>
                            </div>
                            <div className="text-[11px] font-mono text-app-muted truncate">{acc.email}</div>
                          </div>
                          {acc.has_token ? (
                            <span className="pill-ok shrink-0">Token Ready</span>
                          ) : acc.ssh_key_id ? (
                            <span className="pill-info shrink-0">SSH Key</span>
                          ) : (
                            <span className="pill-warn shrink-0">Needs PAT</span>
                          )}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}

              <div className="space-y-1.5">
                {accounts.length > 0 && (
                  <button
                    type="button"
                    onClick={() => setShowPatInput((v) => !v)}
                    className="btn-ghost text-[11px] px-0 text-app-accent-soft"
                  >
                    <KeyRound className="w-3 h-3" />
                    {showPatInput
                      ? 'Hide token input'
                      : activeObj && !activeObj.has_token
                      ? `Save Personal Access Token for ${activeObj.name}`
                      : 'Update / paste a different PAT token'}
                  </button>
                )}

                {(showPatInput || accounts.length === 0) && (
                  <div>
                    <label className="field-label">
                      {selectedAcct
                        ? `Personal Access Token for ${selectedAcct} (saved encrypted)`
                        : 'Personal Access Token (auto-imports GitHub/GitLab profile)'}
                    </label>
                    <input
                      type="password"
                      value={patToken}
                      onChange={(e) => setPatToken(e.target.value)}
                      placeholder="ghp_... / glpat-..."
                      className="input font-mono"
                    />
                  </div>
                )}
              </div>
            </div>
          )}
        </div>

        <div className="flex items-center justify-end gap-2 pt-2 border-t border-app-border">
          <button type="button" onClick={handleCancel} disabled={submitting} className="btn-secondary">
            Cancel
          </button>
          <button type="submit" disabled={loading || submitting} className="btn-primary">
            {submitting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <ShieldCheck className="w-3.5 h-3.5" />}
            {submitting ? 'Binding...' : 'Sign In & Continue'}
          </button>
        </div>
      </form>
    </div>
  );
}
