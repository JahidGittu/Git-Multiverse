import { useEffect, useState } from 'react';
import { CheckCircle2, ClipboardPaste, Loader2, ShieldAlert, Wrench } from 'lucide-react';
import Modal from './Modal';
import StatusPill from './StatusPill';
import { useToast } from './Toast';
import { getClipboardErrorText, testRepoAuth } from '../api';
import type { RepoAuthTestResult, RepoConfigInspection } from '../api/types';

interface DiagnoseErrorModalProps {
  open: boolean;
  onClose: () => void;
  activeRepoPath: string;
  initialErrorText?: string;
  onAnalyze: (repoPath: string, errorText: string) => Promise<RepoConfigInspection>;
  onApplyFix: (repoPath: string, fixId: string, params?: Record<string, string>) => Promise<void>;
}

const SAMPLE_ISSUES = [
  {
    label: '403 Push Blocked',
    sample:
      "remote: Permission to org/repo.git denied to wrong-account.\nfatal: unable to access 'https://github.com/org/repo.git/': The requested URL returned error: 403",
  },
  {
    label: 'Wrong Commit Email',
    sample: 'Author identity unknown / Please tell me who you are',
  },
  {
    label: 'SSH Key Rejected',
    sample: 'git@github.com: Permission denied (publickey). fatal: Could not read from remote repository.',
  },
];

export default function DiagnoseErrorModal({
  open,
  onClose,
  activeRepoPath,
  initialErrorText = '',
  onAnalyze,
  onApplyFix,
}: DiagnoseErrorModalProps) {
  const { toast } = useToast();
  const [errorInput, setErrorInput] = useState(initialErrorText);
  const [diagnosing, setDiagnosing] = useState(false);
  const [applyingFixId, setApplyingFixId] = useState('');
  const [result, setResult] = useState<RepoConfigInspection | null>(null);
  const [retestResult, setRetestResult] = useState<RepoAuthTestResult | null>(null);

  useEffect(() => {
    if (!open) return;
    setResult(null);
    setRetestResult(null);
    if (initialErrorText.trim()) {
      setErrorInput(initialErrorText);
      return;
    }
    void (async () => {
      try {
        const clip = await getClipboardErrorText();
        if (clip && !errorInput.trim()) {
          setErrorInput(clip);
        }
      } catch {
        // optional clipboard read
      }
    })();
  }, [open, initialErrorText]);

  const handleDiagnose = async (overrideText?: string) => {
    const text = (overrideText ?? errorInput).trim();
    setDiagnosing(true);
    setRetestResult(null);
    try {
      const insp = await onAnalyze(activeRepoPath || '', text);
      setResult(insp);
    } catch (e) {
      toast(String(e), 'error');
    } finally {
      setDiagnosing(false);
    }
  };

  const handleApplyAndRetest = async (fixId: string, params?: Record<string, string>) => {
    setApplyingFixId(fixId);
    try {
      await onApplyFix(activeRepoPath || '', fixId, params);
      const updated = await onAnalyze(activeRepoPath || '', errorInput.trim());
      setResult(updated);
      if (activeRepoPath) {
        try {
          const testRes = await testRepoAuth(activeRepoPath);
          setRetestResult(testRes);
        } catch {
          // best effort re-test
        }
      }
    } catch (e) {
      toast(String(e), 'error');
    } finally {
      setApplyingFixId('');
    }
  };

  return (
    <Modal open={open} onClose={onClose} title="Diagnose & Fix Git Error" width="max-w-xl">
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-app-muted">
          <span className="truncate">
            Project:{' '}
            <strong className="text-app-text font-mono">
              {activeRepoPath || 'Global (~/.gitconfig)'}
            </strong>
          </span>
          <div className="flex flex-wrap items-center gap-1.5">
            {SAMPLE_ISSUES.map((s) => (
              <button
                key={s.label}
                type="button"
                onClick={() => {
                  setErrorInput(s.sample);
                  void handleDiagnose(s.sample);
                }}
                className="btn-ghost text-[11px] px-2 py-1 border border-app-border"
              >
                <ClipboardPaste className="w-3 h-3" />
                {s.label}
              </button>
            ))}
          </div>
        </div>

        <textarea
          rows={3}
          value={errorInput}
          onChange={(e) => setErrorInput(e.target.value)}
          placeholder="Paste terminal error here (e.g. remote: Permission to org/repo.git denied to user — 403), or click Diagnose to scan this project directly..."
          className="input font-mono text-xs"
        />

        <div className="flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={() => void handleDiagnose()}
            disabled={diagnosing}
            className="btn-primary"
          >
            {diagnosing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Wrench className="w-3.5 h-3.5" />}
            {diagnosing ? 'Checking...' : 'Diagnose Error'}
          </button>
        </div>

        {retestResult && (
          <div
            className={`rounded-lg border p-3 flex items-center gap-2.5 text-xs ${
              retestResult.success
                ? 'border-app-ok/40 bg-app-ok/5 text-app-ok'
                : 'border-app-warn/40 bg-app-warn/5 text-app-warn'
            }`}
          >
            <CheckCircle2 className="w-4 h-4 shrink-0" />
            <span>
              <strong>Live Push Retest:</strong> {retestResult.message}
            </span>
          </div>
        )}

        {result && (
          <div className="space-y-2.5 pt-3 border-t border-app-border max-h-72 overflow-y-auto pr-1">
            {result.issues.length === 0 ? (
              <div className="rounded-lg border border-app-ok/40 bg-app-surface p-3.5 flex items-center gap-2.5 text-xs text-app-ok">
                <CheckCircle2 className="w-4 h-4 shrink-0" />
                <span>No identity or credential conflicts found for this repository.</span>
              </div>
            ) : (
              result.issues.map((iss) => (
                <div key={iss.id} className="surface p-3.5 space-y-2">
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex items-start gap-2 min-w-0">
                      <ShieldAlert className="w-4 h-4 text-app-warn shrink-0 mt-0.5" />
                      <div className="min-w-0">
                        <div className="text-xs font-semibold text-app-text">{iss.title}</div>
                        <p className="text-xs text-app-muted mt-0.5">{iss.rootCause}</p>
                        {iss.explanation && (
                          <p className="text-xs text-app-dim mt-1">{iss.explanation}</p>
                        )}
                      </div>
                    </div>
                    <StatusPill
                      tone={iss.severity === 'critical' ? 'critical' : 'warn'}
                      label={iss.severity === 'critical' ? 'Critical' : 'Warning'}
                    />
                  </div>
                  <div className="flex flex-wrap items-center gap-2 pt-1">
                    {iss.fixId && (
                      <button
                        type="button"
                        disabled={Boolean(applyingFixId)}
                        onClick={() => void handleApplyAndRetest(iss.fixId, iss.params)}
                        className="btn-primary"
                      >
                        {applyingFixId === iss.fixId && (
                          <Loader2 className="w-3.5 h-3.5 animate-spin" />
                        )}
                        {iss.fixLabel || 'Apply Fix & Test'}
                      </button>
                    )}
                    {iss.secondaryFixId && (
                      <button
                        type="button"
                        disabled={Boolean(applyingFixId)}
                        onClick={() => void handleApplyAndRetest(iss.secondaryFixId!, iss.params)}
                        className="btn-secondary"
                      >
                        {iss.secondaryFixLabel}
                      </button>
                    )}
                  </div>
                </div>
              ))
            )}
          </div>
        )}
      </div>
    </Modal>
  );
}
