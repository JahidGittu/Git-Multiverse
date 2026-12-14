import { useCallback, useEffect, useState } from 'react';
import {
  Copy,
  Eye,
  EyeOff,
  KeyRound,
  Loader2,
  Lock,
  RefreshCw,
  Send,
  ShieldCheck,
  Unlock,
} from 'lucide-react';
import StatusPill from '../components/StatusPill';
import {
  inspectRepoEnvFiles,
  isAutoShadowEnvEnabled,
  lockRepoEnvFile,
  revealRepoEnvFile,
  rotateRepoEnvFile,
  sealRepoEnvForGitHub,
  setAutoShadowEnvEnabled,
  unlockRepoEnvFile,
} from '../api';
import type { EnvEntry, EnvFileSummary } from '../api/types';
import { useToast } from '../components/Toast';

interface EnvPanelProps {
  repoPath: string;
}

export default function EnvPanel({ repoPath }: EnvPanelProps) {
  const { toast } = useToast();
  const [files, setFiles] = useState<EnvFileSummary[]>([]);
  const [autoShadow, setAutoShadow] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState('');
  const [revealed, setRevealed] = useState<Record<string, EnvEntry[]>>({});
  const [sealFile, setSealFile] = useState<string>('');
  const [sealGitHubUser, setSealGitHubUser] = useState<string>('');
  const [sealedBlock, setSealedBlock] = useState<string>('');

  const loadFiles = useCallback(async () => {
    if (!repoPath) return;
    setLoading(true);
    try {
      const [list, shadowOn] = await Promise.all([
        inspectRepoEnvFiles(repoPath),
        isAutoShadowEnvEnabled(repoPath).catch(() => false),
      ]);
      setFiles(list);
      setAutoShadow(Boolean(shadowOn));
      setRevealed({});
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setLoading(false);
    }
  }, [repoPath, toast]);

  useEffect(() => {
    void loadFiles();
  }, [loadFiles]);

  const toggleReveal = async (fileName: string) => {
    if (revealed[fileName]) {
      setRevealed((prev) => {
        const next = { ...prev };
        delete next[fileName];
        return next;
      });
      return;
    }
    setBusy(`reveal:${fileName}`);
    try {
      const entries = await revealRepoEnvFile(repoPath, fileName);
      setRevealed((prev) => ({ ...prev, [fileName]: entries }));
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy('');
    }
  };

  return (
    <div className="space-y-4">
      <div className="surface p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div className="space-y-1">
          <div className="text-xs font-semibold text-app-text flex items-center gap-2 flex-wrap">
            <ShieldCheck className="w-4 h-4 text-app-accent-soft" />
            Encrypted .env Vault &amp; Zero-Command Auto-Shadow
            <StatusPill
              tone={autoShadow ? 'ok' : 'muted'}
              label={autoShadow ? 'Auto-Encrypt on Commit: ON' : 'Manual Lock'}
            />
          </div>
          <p className="text-xs text-app-muted">
            Values stay masked. When Auto-Encrypt is on, every normal{' '}
            <code className="font-mono text-app-text">git commit</code> automatically updates{' '}
            <code className="font-mono text-app-text">.env.gitm</code> while keeping your disk{' '}
            <code className="font-mono text-app-text">.env</code> gitignored and runnable via{' '}
            <code className="font-mono text-app-text">gitm env run -- &lt;cmd&gt;</code>.
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0 flex-wrap">
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={async () => {
              setBusy('auto-shadow');
              try {
                const next = !autoShadow;
                const r = await setAutoShadowEnvEnabled(repoPath, next);
                setAutoShadow(r.enabled);
                toast(
                  r.enabled
                    ? 'Auto-Shadow enabled: git commit automatically keeps .env.gitm encrypted & updated'
                    : 'Auto-Shadow paused for this repo',
                  'success'
                );
                await loadFiles();
              } catch (err) {
                toast(String(err), 'error');
              } finally {
                setBusy('');
              }
            }}
            className={autoShadow ? 'btn-secondary' : 'btn-primary'}
          >
            <Lock className="w-3.5 h-3.5" />
            {autoShadow ? 'Pause Auto-Shadow' : 'Enable Auto-Shadow'}
          </button>
          <button
            type="button"
            onClick={() => void loadFiles()}
            disabled={loading}
            className="btn-secondary"
          >
            {loading ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <RefreshCw className="w-3.5 h-3.5" />}
            Scan .env Files
          </button>
        </div>
      </div>

      {loading && files.length === 0 ? (
        <div className="surface p-6 text-center text-xs text-app-muted">Scanning project .env files...</div>
      ) : files.length === 0 ? (
        <div className="surface p-6 text-center space-y-1.5">
          <div className="text-xs font-medium text-app-text">No .env or .env.gitm files in this repository</div>
          <p className="text-xs text-app-dim">
            When a `.env` file exists here, you can lock it cleanly into `.env.gitm` without risking plaintext secret leaks.
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {files.map((f) => {
            const revealedVars = revealed[f.name]?.filter((e) => e.kind === 'var') || null;
            const isVault = f.kind === 'vault';
            const isPlain = f.kind === 'plaintext';
            return (
              <div key={f.name} className="surface overflow-hidden">
                <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="text-xs font-mono font-semibold text-app-text">{f.name}</span>
                    <StatusPill
                      tone={isVault || f.kind === 'sealed' ? 'ok' : isPlain ? 'warn' : 'info'}
                      label={isVault ? 'Encrypted Vault (.gitm)' : f.kind === 'sealed' ? 'Sealed Archive (.sealed)' : f.kind === 'template' ? 'Template' : 'Plaintext'}
                    />
                    {isPlain && (
                      <StatusPill
                        tone={f.gitIgnored ? 'ok' : 'critical'}
                        label={f.gitIgnored ? 'Gitignored' : 'NOT in .gitignore'}
                      />
                    )}
                    <span className="text-[11px] text-app-dim">{f.varCount} vars</span>
                  </div>

                  <div className="flex items-center gap-1.5 flex-wrap">
                    {f.varCount > 0 && (
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={() => void toggleReveal(f.name)}
                        className="btn-ghost py-1"
                      >
                        {revealedVars ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                        {revealedVars ? 'Hide' : 'Reveal'}
                      </button>
                    )}

                    {(isPlain || isVault) && (
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={async () => {
                          if (isVault && f.recipients && f.recipients.length > 0) {
                            const ok = window.confirm(
                              `Rotate DEK for ${f.name}?\n\nExisting recipients will be preserved (${f.recipients.length}):\n${f.recipients.join('\n')}`
                            );
                            if (!ok) return;
                          }
                          setBusy(`lock:${f.name}`);
                          try {
                            if (isPlain) {
                              const r = await lockRepoEnvFile(repoPath, f.name);
                              toast(`Encrypted ${r.varCount} vars for ${r.recipientCount} recipient(s) -> ${r.vaultFile.split(/[\\/]/).pop()}`, 'success');
                            } else {
                              const r = await rotateRepoEnvFile(repoPath, f.name);
                              toast(`Rotated key for ${r.varCount} vars (${r.recipientCount} recipient(s) preserved)`, 'success');
                            }
                            await loadFiles();
                          } catch (err) {
                            toast(String(err), 'error');
                          } finally {
                            setBusy('');
                          }
                        }}
                        className="btn-secondary py-1"
                      >
                        <Lock className="w-3.5 h-3.5" />
                        {isPlain ? 'Encrypt (.gitm)' : 'Rotate Key'}
                      </button>
                    )}

                    {isVault && (
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={async () => {
                          setBusy(`unlock:${f.name}`);
                          try {
                            const msg = await unlockRepoEnvFile(repoPath, f.name, true);
                            toast(msg, 'success');
                            await loadFiles();
                          } catch (err) {
                            toast(String(err), 'error');
                          } finally {
                            setBusy('');
                          }
                        }}
                        className="btn-secondary py-1"
                      >
                        <Unlock className="w-3.5 h-3.5" />
                        Unlock Local
                      </button>
                    )}

                    {(isPlain || isVault) && (
                      <button
                        type="button"
                        disabled={Boolean(busy)}
                        onClick={() => {
                          setSealFile(sealFile === f.name ? '' : f.name);
                          setSealedBlock('');
                        }}
                        className="btn-primary py-1"
                      >
                        <Send className="w-3.5 h-3.5" />
                        Seal for Teammate
                      </button>
                    )}
                  </div>
                </div>

                {sealFile === f.name && (
                  <div className="px-4 py-3 bg-app-input border-b border-app-border space-y-2.5">
                    <div className="flex flex-wrap items-center gap-2">
                      <KeyRound className="w-3.5 h-3.5 text-app-accent-soft" />
                      <input
                        type="text"
                        value={sealGitHubUser}
                        onChange={(e) => setSealGitHubUser(e.target.value)}
                        placeholder="Teammate GitHub username (e.g., octocat or github:octocat)"
                        className="input flex-1 min-w-[220px] py-1 text-xs"
                      />
                      <button
                        type="button"
                        disabled={!sealGitHubUser.trim() || Boolean(busy)}
                        onClick={async () => {
                          setBusy(`seal:${f.name}`);
                          try {
                            const armored = await sealRepoEnvForGitHub(repoPath, f.name, sealGitHubUser.trim(), false);
                            setSealedBlock(armored);
                            toast(`Sealed ${f.name} cleanly for ${sealGitHubUser.trim()}`, 'success');
                          } catch (err) {
                            toast(String(err), 'error');
                          } finally {
                            setBusy('');
                          }
                        }}
                        className="btn-primary py-1"
                      >
                        {busy === `seal:${f.name}` && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                        Encrypt to SSH Key
                      </button>
                    </div>
                    {sealedBlock && (
                      <div className="space-y-1.5">
                        <div className="flex items-center justify-between text-[11px] text-app-muted">
                          <span>Safe to send via Slack/Email — recipient decrypts via: gitm env open</span>
                          <button
                            type="button"
                            onClick={() => {
                              void navigator.clipboard?.writeText(sealedBlock);
                              toast('Copied encrypted block to clipboard', 'success');
                            }}
                            className="btn-ghost py-0.5 text-xs"
                          >
                            <Copy className="w-3 h-3" /> Copy
                          </button>
                        </div>
                        <pre className="p-2.5 rounded bg-app-surface border border-app-border text-[11px] font-mono text-app-text max-h-36 overflow-auto whitespace-pre-wrap">
                          {sealedBlock}
                        </pre>
                      </div>
                    )}
                  </div>
                )}

                {f.keys.length > 0 && (
                  <div className="divide-y divide-app-border max-h-60 overflow-y-auto">
                    {(revealedVars
                      ? revealedVars.map((e) => ({ key: e.key || '', display: e.value || '' }))
                      : f.keys.map((k) => ({ key: k.key, display: k.maskedValue }))
                    ).map((row, idx) => (
                      <div key={`${row.key}-${idx}`} className="px-4 py-1.5 flex items-center justify-between gap-3 text-xs font-mono">
                        <span className="text-app-text truncate">{row.key}</span>
                        <span className="text-app-muted truncate">{row.display}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
