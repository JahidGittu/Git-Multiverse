import { useCallback, useEffect, useState } from 'react';
import {
  CheckSquare,
  Columns2,
  Copy,
  Edit3,
  Eye,
  EyeOff,
  FilePlus2,
  KeyRound,
  Loader2,
  Lock,
  Plus,
  RefreshCw,
  Send,
  ShieldCheck,
  Square,
  Unlock,
  Users,
} from 'lucide-react';
import Modal from '../components/Modal';
import ConfirmModal from '../components/ConfirmModal';
import StatusPill from '../components/StatusPill';
import {
  compareRepoEnvironments,
  createRepoEnvProfile,
  discoverRepoTeammates,
  inspectRepoEnvFiles,
  isAutoShadowEnvEnabled,
  lockRepoEnvFile,
  revealRepoEnvFile,
  rotateRepoEnvFile,
  saveRepoEnvVariable,
  sealRepoEnvForGitHub,
  setAutoShadowEnvEnabled,
  unlockRepoEnvFile,
  updateRepoEnvTeamSharing,
} from '../api';
import type { EnvCompareReport, EnvEntry, EnvFileSummary, RepoTeammateKey, RepoTeammatesDiscovery } from '../api/types';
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
  const [teamFile, setTeamFile] = useState<string>('');
  const [teamLoading, setTeamLoading] = useState(false);
  const [teamData, setTeamData] = useState<RepoTeammatesDiscovery | null>(null);
  const [teamChecked, setTeamChecked] = useState<Record<string, boolean>>({});
  const [teamCustomInput, setTeamCustomInput] = useState('');
  const [teamCustomList, setTeamCustomList] = useState<string[]>([]);
  const [expandedDetails, setExpandedDetails] = useState<Record<string, boolean>>({});
  const [confirmRotateFile, setConfirmRotateFile] = useState<EnvFileSummary | null>(null);
  const [confirmTeamAction, setConfirmTeamAction] = useState<{
    fileName: string;
    recipients: string[];
    selectedTeammates: RepoTeammateKey[];
    removedNames: string[];
  } | null>(null);

  // Compare Environments Matrix + Profile Creator + Variable Editor w/ Unsaved Guard
  const [compareOpen, setCompareOpen] = useState(false);
  const [compareLoading, setCompareLoading] = useState(false);
  const [compareReport, setCompareReport] = useState<EnvCompareReport | null>(null);
  const [newProfOpen, setNewProfOpen] = useState(false);
  const [newProfName, setNewProfName] = useState('.env.staging');
  const [newProfInitKey, setNewProfInitKey] = useState('');
  const [newProfInitVal, setNewProfInitVal] = useState('');
  const [editVarFile, setEditVarFile] = useState('');
  const [editVarKey, setEditVarKey] = useState('');
  const [editVarVal, setEditVarVal] = useState('');
  const [editDirty, setEditDirty] = useState(false);
  const [unsavedPromptOpen, setUnsavedPromptOpen] = useState(false);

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

  const openTeamPanelForFile = async (fileName: string) => {
    if (teamFile === fileName) {
      setTeamFile('');
      return;
    }
    setTeamFile(fileName);
    setSealFile('');
    setTeamLoading(true);
    try {
      const disc = await discoverRepoTeammates(repoPath, false);
      setTeamData(disc);
      const initChecked: Record<string, boolean> = {};
      for (const t of disc.teammates || []) {
        if (!t.isSelf && t.ready && t.alreadyIn) {
          initChecked[t.username.toLowerCase()] = true;
        }
      }
      setTeamChecked(initChecked);
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setTeamLoading(false);
    }
  };

  return (
    <div className="space-y-4">
      {/* Environment Profiles Overview Strip (Design Spec download (85).svg) */}
      <div className="surface p-5 space-y-3">
        <div className="flex items-center justify-between gap-2 flex-wrap">
          <div>
            <h2 className="text-sm font-bold text-app-text">Environment profiles</h2>
            <p className="text-xs text-app-muted mt-0.5">
              {repoPath.split(/[\\/]/).pop() || 'Repository'} · Separate configuration sets for different environments
            </p>
          </div>
          <button
            type="button"
            onClick={() => {
              setNewProfName('.env.staging');
              setNewProfInitKey('');
              setNewProfInitVal('');
              setNewProfOpen(true);
            }}
            className="btn-primary"
          >
            <Plus className="w-3.5 h-3.5" /> Add profile
          </button>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-3 gap-2.5">
          {files.slice(0, 6).map((f) => {
            const lower = f.name.toLowerCase();
            const isProd = lower.includes('prod');
            const isStg = lower.includes('stag');
            const badgeChar = isProd ? 'P' : isStg ? 'S' : lower.includes('local') ? 'L' : 'D';
            const badgeTone = isProd ? 'bg-app-err/15 text-app-err' : isStg ? 'well-warn' : 'well-indigo';
            return (
              <div
                key={`prof-${f.name}`}
                className="p-3 rounded-[9px] bg-app-input border border-app-border flex items-center justify-between gap-2"
              >
                <div className="flex items-center gap-2.5 min-w-0">
                  <div className={`w-8 h-8 rounded-[8px] font-bold text-xs flex items-center justify-center shrink-0 ${badgeTone}`}>
                    {badgeChar}
                  </div>
                  <div className="min-w-0">
                    <div className="text-xs font-semibold text-app-text truncate font-mono">{f.name}</div>
                    <div className="text-[11px] text-app-muted">
                      {f.varCount} {f.varCount === 1 ? 'variable' : 'variables'}
                    </div>
                  </div>
                </div>
                <StatusPill
                  tone={f.kind === 'vault' || f.kind === 'sealed' ? 'ok' : f.kind === 'plaintext' ? 'warn' : 'muted'}
                  withIcon={false}
                  label={f.kind === 'vault' ? 'Encrypted' : f.kind === 'sealed' ? 'Sealed' : f.kind === 'plaintext' ? 'Local' : 'Template'}
                />
              </div>
            );
          })}
        </div>
      </div>

      <div className="surface p-4 space-y-3">
        <div className="space-y-1">
          <div className="text-xs font-semibold text-app-text flex items-center gap-2 flex-wrap">
            <ShieldCheck className="w-4 h-4 text-app-accent-soft" />
            Encrypted .env Vault &amp; Zero-Command Auto-Shadow
            <StatusPill
              tone={autoShadow ? 'ok' : 'muted'}
              label={autoShadow ? 'Auto-Encrypt on Commit: ON' : 'Manual Lock'}
            />
          </div>
          <p className="text-xs text-app-muted leading-relaxed">
            Values stay masked. When Auto-Encrypt is on, every normal{' '}
            <code className="font-mono text-app-text">git commit</code> automatically updates{' '}
            <code className="font-mono text-app-text">.env.gitm</code> while keeping your disk{' '}
            <code className="font-mono text-app-text">.env</code> gitignored and runnable via{' '}
            <code className="font-mono text-app-text">gitm env run -- &lt;cmd&gt;</code>.
          </p>
        </div>
        <div className="flex items-center gap-2 flex-wrap">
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
            onClick={async () => {
              setCompareOpen(true);
              setCompareLoading(true);
              try {
                setCompareReport(await compareRepoEnvironments(repoPath));
              } catch (err) {
                toast(String(err), 'error');
              } finally {
                setCompareLoading(false);
              }
            }}
            className="btn-secondary"
          >
            <Columns2 className="w-3.5 h-3.5" />
            Compare Profiles
          </button>
          <button
            type="button"
            onClick={() => {
              setNewProfName('.env.staging');
              setNewProfInitKey('');
              setNewProfInitVal('');
              setNewProfOpen(true);
            }}
            className="btn-secondary"
          >
            <FilePlus2 className="w-3.5 h-3.5" />
            New Profile
          </button>
          <button
            type="button"
            onClick={() => {
              const firstPlain = files.find((item) => item.kind === 'plaintext' || item.kind === 'template');
              setEditVarFile(firstPlain?.name || '.env');
              setEditVarKey('');
              setEditVarVal('');
              setEditDirty(false);
            }}
            className="btn-secondary"
          >
            <Edit3 className="w-3.5 h-3.5" />
            Edit Var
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
            When a <code className="font-mono">.env</code> file exists here, you can lock it cleanly into{' '}
            <code className="font-mono">.env.gitm</code> without risking plaintext secret leaks.
          </p>
        </div>
      ) : (
        <div className="space-y-3">
          {files.map((f) => {
            const revealedVars = revealed[f.name]?.filter((e) => e.kind === 'var') || null;
            const isVault = f.kind === 'vault';
            const isPlain = f.kind === 'plaintext';
            const cryptoMode = f.cryptoMode ?? 'unknown';
            const cryptoModeLabel =
              cryptoMode === 'pq-only' ? 'PQ recipient metadata' :
              cryptoMode === 'mixed-pq-non-pq' ? 'Mixed: PQ + non-PQ' :
              cryptoMode === 'non-pq-only' ? 'Non-PQ recipient metadata' :
              'Protection mode unknown';
            const cryptoModeTone = cryptoMode === 'pq-only' ? 'info' :
              cryptoMode === 'unknown' ? 'muted' : 'warn';
            return (
              <div key={f.name} className="surface overflow-hidden">
                <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="text-xs font-mono font-semibold text-app-text">{f.name}</span>
                    <StatusPill
                      tone={isVault || f.kind === 'sealed' ? 'ok' : isPlain ? 'warn' : 'info'}
                      label={isVault ? 'Protected Vault (.gitm)' : f.kind === 'sealed' ? 'Sealed Archive (.sealed)' : f.kind === 'template' ? 'Template' : 'Plaintext'}
                    />
                    {isPlain && (
                      <StatusPill
                        tone={f.gitIgnored ? 'ok' : 'critical'}
                        label={f.gitIgnored ? 'Gitignored' : 'NOT in .gitignore'}
                      />
                    )}
                    {f.driftFromPlaintext && (
                      <StatusPill tone="warn" label="Unsynced Changes vs .env.gitm" />
                    )}
                    {isVault && f.vaultMetadata && (
                      <StatusPill
                        tone={
                          f.vaultMetadata.classification === 'production'
                            ? 'critical'
                            : f.vaultMetadata.classification === 'staging'
                              ? 'warn'
                              : 'info'
                        }
                        withIcon={false}
                        label={`v3 · ${f.vaultMetadata.classification} · sec#${f.vaultMetadata.secretVersion}`}
                        title="Scan-time metadata (cryptographically verified against AAD & MAC on unlock)"
                      />
                    )}
                    <span className="text-xs text-app-dim">{f.varCount} {f.varCount === 1 ? 'var' : 'vars'}</span>
                    {isVault && (
                      <button
                        type="button"
                        onClick={() =>
                          setExpandedDetails((prev) => ({ ...prev, [f.name]: !prev[f.name] }))
                        }
                        className="text-xs text-app-accent-soft hover:underline"
                      >
                        {expandedDetails[f.name] ? 'Hide Technical Details' : 'Details'}
                      </button>
                    )}
                  </div>
                  {isVault && expandedDetails[f.name] && (
                    <div className="basis-full p-2.5 rounded bg-app-input/70 border border-app-border text-xs text-app-muted space-y-1">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="font-medium text-app-text">Encryption metadata (unverified until unlock):</span>
                        <StatusPill tone={cryptoModeTone} label={cryptoModeLabel} />
                      </div>
                      <p>
                        {cryptoMode === 'pq-only'
                          ? 'Recipient headers indicate hybrid post-quantum keys. Unlock the vault to verify the V2 whole-file integrity MAC.'
                          : cryptoMode === 'mixed-pq-non-pq'
                            ? 'Both PQ and classical SSH recipient paths are present; a classical recipient can unlock the shared DEK.'
                            : cryptoMode === 'non-pq-only'
                              ? 'Recipient headers indicate classical SSH keys only.'
                              : 'Recipient metadata is missing or unrecognized from scan.'}
                      </p>
                      {f.vaultMetadata && (
                        <div className="font-mono text-[11px] text-app-dim">
                          Bound Metadata (unverified until unlock): vault={f.vaultMetadata.vaultId} · tier={f.vaultMetadata.classification} · sec#={f.vaultMetadata.secretVersion} · epoch={f.vaultMetadata.keyEpoch}
                        </div>
                      )}
                      {f.recipients && f.recipients.length > 0 && (
                        <div className="font-mono text-[11px] text-app-dim">
                          Recipients ({f.recipients.length}): {f.recipients.join(', ')}
                        </div>
                      )}
                    </div>
                  )}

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
                          if (isVault) {
                            setConfirmRotateFile(f);
                            return;
                          }
                          setBusy(`lock:${f.name}`);
                          try {
                            const r = await lockRepoEnvFile(repoPath, f.name);
                            toast(`Encrypted ${r.varCount} vars for ${r.recipientCount} recipient(s) -> ${r.vaultFile.split(/[\\/]/).pop()}`, 'success');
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
                      <>
                        <button
                          type="button"
                          disabled={Boolean(busy)}
                          onClick={() => void openTeamPanelForFile(f.name)}
                          className={teamFile === f.name ? 'btn-primary py-1' : 'btn-secondary py-1'}
                        >
                          <Users className="w-3.5 h-3.5" />
                          Share with Team
                        </button>
                        <button
                          type="button"
                          disabled={Boolean(busy)}
                          onClick={() => {
                            setTeamFile('');
                            setSealFile(sealFile === f.name ? '' : f.name);
                            setSealedBlock('');
                          }}
                          className="btn-primary py-1"
                        >
                          <Send className="w-3.5 h-3.5" />
                          Seal 1-Off
                        </button>
                      </>
                    )}
                  </div>
                </div>

                {teamFile === f.name && (() => {
                  const teammates: RepoTeammateKey[] = (teamData?.teammates || []).filter((t) => !t.isSelf);
                  const readyTeammates = teammates.filter((t) => t.ready);
                  const removedExisting = teammates.some(
                    (t) => t.alreadyIn && !teamChecked[t.username.toLowerCase()]
                  );
                  const selectedHandles = teammates
                    .filter((t) => t.ready && teamChecked[t.username.toLowerCase()])
                    .flatMap((t) => (t.sshKeys && t.sshKeys.length > 0 ? t.sshKeys : [`github:${t.username}`]));
                  const finalRecipients = [...selectedHandles, ...teamCustomList];
                  return (
                    <div className="px-4 py-3 bg-app-input/70 border-b border-app-border space-y-2.5 text-xs">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <div className="font-semibold text-app-text flex items-center gap-1.5">
                            <Users className="w-3.5 h-3.5 text-app-accent-soft" />
                            <span>
                              Team <code className="font-mono">.env.gitm</code> Encryption Recipients
                            </span>
                          </div>
                          <p className="text-[11px] text-app-muted">
                            {teamData?.sourceNote || 'Select all ready collaborators or pick specific teammates. Your local PQ key is always included.'}
                          </p>
                        </div>
                        <div className="flex items-center gap-1.5 flex-wrap">
                          <button
                            type="button"
                            disabled={teamLoading || readyTeammates.length === 0}
                            onClick={() => {
                              const next: Record<string, boolean> = {};
                              for (const t of readyTeammates) next[t.username.toLowerCase()] = true;
                              setTeamChecked(next);
                              setConfirmTeamAction({
                                fileName: f.name,
                                recipients: readyTeammates.flatMap((t) =>
                                  t.sshKeys && t.sshKeys.length > 0 ? t.sshKeys : [`github:${t.username}`]
                                ),
                                selectedTeammates: readyTeammates,
                                removedNames: [],
                              });
                            }}
                            className="btn-secondary py-1"
                          >
                            Review &amp; Share All ({readyTeammates.length})
                          </button>
                          <button
                            type="button"
                            disabled={teamLoading}
                            onClick={() => {
                              setTeamChecked({});
                              setTeamCustomList([]);
                            }}
                            className="btn-ghost py-1 text-[11px]"
                          >
                            Only Me
                          </button>
                        </div>
                      </div>

                      {teamLoading ? (
                        <div className="py-3 text-app-muted flex items-center gap-2">
                          <Loader2 className="w-3.5 h-3.5 animate-spin text-app-accent-soft" />
                          Discovering repository collaborators &amp; GitHub SSH Ed25519 keys...
                        </div>
                      ) : teammates.length === 0 ? (
                        <div className="py-2 text-[11px] text-app-muted">
                          No GitHub collaborators detected for this repo yet — add a teammate manually below using <code className="font-mono">github:username</code>.
                        </div>
                      ) : (
                        <div className="divide-y divide-app-border border border-app-border rounded bg-app-surface max-h-48 overflow-y-auto">
                          {teammates.map((t) => {
                            const key = t.username.toLowerCase();
                            const checked = Boolean(teamChecked[key]);
                            return (
                              <button
                                key={t.username}
                                type="button"
                                disabled={!t.ready}
                                onClick={() =>
                                  setTeamChecked((prev) => ({ ...prev, [key]: !prev[key] }))
                                }
                                className={`w-full px-3 py-2 flex items-center justify-between gap-2 text-left transition-colors ${
                                  !t.ready
                                    ? 'opacity-60 cursor-not-allowed'
                                    : checked
                                      ? 'bg-app-selected/40'
                                      : 'hover:bg-app-hover/50'
                                }`}
                              >
                                <div className="flex items-center gap-2 min-w-0">
                                  <span className="text-app-accent-soft shrink-0">
                                    {checked ? <CheckSquare className="w-3.5 h-3.5" /> : <Square className="w-3.5 h-3.5 text-app-dim" />}
                                  </span>
                                  <span className="font-mono font-medium text-app-text">@{t.username}</span>
                                  {t.role && <span className="pill-muted">{t.role}</span>}
                                  {t.alreadyIn && <StatusPill tone="ok" withIcon={false} label="Shared" />}
                                </div>
                                <span className="text-[11px] text-app-dim truncate">
                                  {t.ready
                                    ? `Public key found (${t.keyTypes?.join(', ') || 'ssh'}${t.fingerprints?.[0] ? ` · ${t.fingerprints[0].slice(0, 18)}…` : ''} · GitHub key)`
                                    : t.reason || 'No SSH key'}
                                </span>
                              </button>
                            );
                          })}
                        </div>
                      )}

                      <div className="flex flex-wrap items-center gap-2">
                        <input
                          type="text"
                          value={teamCustomInput}
                          onChange={(e) => setTeamCustomInput(e.target.value)}
                          placeholder="Add teammate manually: github:alice, ssh-ed25519..., or age1..."
                          className="input flex-1 min-w-[220px] py-1 text-xs font-mono"
                        />
                        <button
                          type="button"
                          disabled={!teamCustomInput.trim()}
                          onClick={() => {
                            const v = teamCustomInput.trim();
                            if (!v) return;
                            const spec = v.startsWith('ssh-') || v.startsWith('age1') || v.startsWith('github:') ? v : `github:${v.replace(/^@/, '')}`;
                            setTeamCustomList((prev) => (prev.includes(spec) ? prev : [...prev, spec]));
                            setTeamCustomInput('');
                          }}
                          className="btn-secondary py-1"
                        >
                          <Plus className="w-3.5 h-3.5" /> Add
                        </button>
                      </div>

                      {teamCustomList.length > 0 && (
                        <div className="flex flex-wrap gap-1.5">
                          {teamCustomList.map((spec) => (
                            <button
                              key={spec}
                              type="button"
                              onClick={() => setTeamCustomList((prev) => prev.filter((x) => x !== spec))}
                              className="pill-muted hover:text-app-err"
                              title="Click to remove"
                            >
                              {spec} ×
                            </button>
                          ))}
                        </div>
                      )}

                      {removedExisting && (
                        <div className="p-2 rounded bg-app-warn/10 border border-app-warn/30 text-[11px] text-app-warn">
                          Removing an existing teammate rotates <code className="font-mono">.env.gitm</code> keys for future commits. Remember to also rotate any upstream API/DB secrets they already read.
                        </div>
                      )}

                      <div className="flex items-center justify-end gap-2 pt-1">
                        <button type="button" onClick={() => setTeamFile('')} className="btn-ghost py-1">
                          Cancel
                        </button>
                        <button
                          type="button"
                          disabled={Boolean(busy) || teamLoading}
                          onClick={() => {
                            const selectedTms = teammates.filter(
                              (t) => t.ready && teamChecked[t.username.toLowerCase()]
                            );
                            const removed = teammates
                              .filter((t) => t.alreadyIn && !teamChecked[t.username.toLowerCase()])
                              .map((t) => `@${t.username}`);
                            setConfirmTeamAction({
                              fileName: f.name,
                              recipients: finalRecipients,
                              selectedTeammates: selectedTms,
                              removedNames: removed,
                            });
                          }}
                          className="btn-primary py-1"
                        >
                          Review &amp; Encrypt Access
                        </button>
                      </div>
                    </div>
                  );
                })()}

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

      {/* Accessible Confirm Rotate Key Modal */}
      <ConfirmModal
        open={Boolean(confirmRotateFile)}
        onClose={() => setConfirmRotateFile(null)}
        busy={busy === `lock:${confirmRotateFile?.name}`}
        title={`Rotate Encryption Key for ${confirmRotateFile?.name || ''}?`}
        description="Generates a fresh DEK and re-encrypts values. Note: previously decrypted values already saved elsewhere cannot be revoked remotely — rotate upstream API keys/passwords if someone lost access."
        confirmLabel="Rotate Key"
        onConfirm={async () => {
          if (!confirmRotateFile) return;
          const fname = confirmRotateFile.name;
          setBusy(`lock:${fname}`);
          try {
            const r = await rotateRepoEnvFile(repoPath, fname);
            toast(`Rotated key for ${r.varCount} vars (${r.recipientCount} recipient(s) preserved)`, 'success');
            setConfirmRotateFile(null);
            await loadFiles();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusy('');
          }
        }}
      >
        {confirmRotateFile?.recipients && confirmRotateFile.recipients.length > 0 && (
          <div className="p-2.5 rounded bg-app-input border border-app-border text-xs font-mono text-app-muted max-h-28 overflow-y-auto">
            {confirmRotateFile.recipients.join('\n')}
          </div>
        )}
      </ConfirmModal>

      {/* Team Access Preview & Consent Confirmation Modal */}
      <ConfirmModal
        open={Boolean(confirmTeamAction)}
        onClose={() => setConfirmTeamAction(null)}
        busy={busy === `team:${confirmTeamAction?.fileName}`}
        title="Confirm Collaborator Encryption Access"
        description={
          confirmTeamAction && confirmTeamAction.selectedTeammates.length === 0 && teamCustomList.length === 0
            ? 'Encrypting for your own local key only. Collaborators without access will no longer decrypt future changes.'
            : 'GitHub public SSH keys are collaborator keys fetched from GitHub (not independently verified GitMultiverse devices). Confirm recipients before wrapping secrets:'
        }
        confirmLabel="Encrypt & Save Access"
        onConfirm={async () => {
          if (!confirmTeamAction) return;
          const { fileName, recipients } = confirmTeamAction;
          setBusy(`team:${fileName}`);
          try {
            const r = await updateRepoEnvTeamSharing(repoPath, fileName, recipients, true);
            toast(`Encrypted ${r.vaultFile.split(/[\\/]/).pop()} for ${r.recipientCount} recipient key(s)`, 'success');
            setConfirmTeamAction(null);
            setTeamFile('');
            await loadFiles();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusy('');
          }
        }}
      >
        {confirmTeamAction && (
          <div className="space-y-2 text-xs">
            {confirmTeamAction.selectedTeammates.length > 0 && (
              <div className="p-2.5 rounded bg-app-input border border-app-border space-y-1 max-h-36 overflow-y-auto">
                {confirmTeamAction.selectedTeammates.map((t) => (
                  <div key={t.username} className="flex items-center justify-between gap-2 font-mono">
                    <span className="text-app-text">@{t.username}</span>
                    <span className="text-app-dim">
                      {t.keyTypes?.join(', ') || 'ssh'} · {t.fingerprints?.[0] ? `${t.fingerprints[0].slice(0, 18)}…` : 'key'}
                    </span>
                  </div>
                ))}
              </div>
            )}
            {confirmTeamAction.removedNames.length > 0 && (
              <div className="p-2 rounded bg-app-warn/10 border border-app-warn/30 text-app-warn">
                Removing access for {confirmTeamAction.removedNames.join(', ')} protects future edits only — rotate any upstream API/DB secrets they previously viewed.
              </div>
            )}
          </div>
        )}
      </ConfirmModal>

      {/* Modal: Compare Environments Masked Matrix (Design Spec download (87).svg) */}
      <Modal
        open={compareOpen}
        onClose={() => setCompareOpen(false)}
        title="Compare Environment Profiles (Values Masked)"
        width="max-w-3xl"
      >
        <div className="space-y-3 text-xs">
          <p className="text-app-muted">
            Compares variable keys &amp; cryptographic hashes across local <code className="font-mono">.env*</code> profiles. Raw values never leave disk.
          </p>
          {compareLoading ? (
            <div className="py-8 flex items-center justify-center gap-2 text-app-muted">
              <Loader2 className="w-4 h-4 animate-spin" /> Comparing environment profiles...
            </div>
          ) : !compareReport || compareReport.profiles.length === 0 ? (
            <div className="surface p-6 text-center text-app-muted">
              No <code className="font-mono">.env*</code> profiles detected in this repository yet.
            </div>
          ) : compareReport.rows.length === 0 ? (
            <div className="surface p-6 text-center text-app-muted">
              Found {compareReport.profiles.length} profile(s), with zero variables defined yet.
            </div>
          ) : (
            <div className="surface overflow-x-auto max-h-96 overflow-y-auto">
              <table className="w-full text-left border-collapse">
                <thead>
                  <tr className="border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                    <th className="py-2.5 px-3">Variable Key</th>
                    <th className="py-2.5 px-3">Status</th>
                    {compareReport.profiles.map((p) => (
                      <th key={p} className="py-2.5 px-3 font-mono">
                        {p}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-app-border">
                  {compareReport.rows.map((row) => (
                    <tr key={row.key} className="hover:bg-app-hover/50">
                      <td className="py-2 px-3 font-mono font-semibold text-app-text">{row.key}</td>
                      <td className="py-2 px-3">
                        <StatusPill
                          tone={
                            row.rowStatus === 'same'
                              ? 'ok'
                              : row.rowStatus === 'different'
                              ? 'warn'
                              : row.rowStatus === 'partial'
                              ? 'critical'
                              : 'info'
                          }
                          withIcon={false}
                          label={row.rowStatus}
                        />
                      </td>
                      {row.cells.map((c) => (
                        <td key={c.profile} className="py-2 px-3">
                          {c.state === 'missing' ? (
                            <span className="pill-err">Missing</span>
                          ) : c.state === 'encrypted' ? (
                            <span className="pill-accent">Encrypted</span>
                          ) : c.state === 'empty' ? (
                            <span className="pill-warn">Empty</span>
                          ) : (
                            <span className="pill-muted font-mono">
                              Present{c.digest ? ` · ${c.digest.slice(0, 6)}` : ''}
                            </span>
                          )}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </Modal>

      {/* Modal: Create Environment Profile (Design Spec download (88).svg) */}
      <Modal
        open={newProfOpen}
        onClose={() => setNewProfOpen(false)}
        title="Create Environment Profile"
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            setBusy('create-prof');
            try {
              const initVars: Record<string, string> = {};
              if (newProfInitKey.trim()) initVars[newProfInitKey.trim()] = newProfInitVal;
              await createRepoEnvProfile(repoPath, newProfName.trim(), initVars);
              toast(`Created ${newProfName.trim()} (automatically gitignored if secret)`, 'success');
              setNewProfOpen(false);
              await loadFiles();
            } catch (err) {
              toast(String(err), 'error');
            } finally {
              setBusy('');
            }
          }}
          className="space-y-4 text-xs"
        >
          <div>
            <label className="field-label">Profile File Name *</label>
            <input
              required
              value={newProfName}
              onChange={(e) => setNewProfName(e.target.value)}
              placeholder=".env.staging"
              className="input font-mono"
            />
            <div className="flex gap-1.5 flex-wrap pt-1.5">
              {['.env', '.env.development', '.env.staging', '.env.production'].map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => setNewProfName(preset)}
                  className="pill-muted hover:border-app-accent cursor-pointer font-mono"
                >
                  {preset}
                </button>
              ))}
            </div>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="field-label">Optional Initial Key</label>
              <input
                value={newProfInitKey}
                onChange={(e) => setNewProfInitKey(e.target.value)}
                placeholder="APP_ENV"
                className="input font-mono"
              />
            </div>
            <div>
              <label className="field-label">Initial Value</label>
              <input
                value={newProfInitVal}
                onChange={(e) => setNewProfInitVal(e.target.value)}
                placeholder="staging"
                className="input font-mono"
              />
            </div>
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setNewProfOpen(false)} className="btn-secondary">
              Cancel
            </button>
            <button type="submit" disabled={busy === 'create-prof'} className="btn-primary">
              Create Profile
            </button>
          </div>
        </form>
      </Modal>

      {/* Modal: Edit / Upsert Env Variable w/ Unsaved Changes Guard (...484.svg) */}
      <Modal
        open={Boolean(editVarFile)}
        onClose={() => {
          if (editDirty) setUnsavedPromptOpen(true);
          else setEditVarFile('');
        }}
        title={`Edit Environment Variable: ${editVarFile}`}
      >
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            setBusy('save-env-var');
            try {
              await saveRepoEnvVariable(repoPath, editVarFile, editVarKey.trim(), editVarVal);
              toast(`Saved ${editVarKey.trim()} in ${editVarFile}`, 'success');
              setEditDirty(false);
              setEditVarFile('');
              await loadFiles();
            } catch (err) {
              toast(String(err), 'error');
            } finally {
              setBusy('');
            }
          }}
          className="space-y-4 text-xs"
        >
          <div>
            <label className="field-label">Target Profile</label>
            <input
              value={editVarFile}
              onChange={(e) => {
                setEditVarFile(e.target.value);
                setEditDirty(true);
              }}
              className="input font-mono"
            />
          </div>
          <div>
            <label className="field-label">Variable Name *</label>
            <input
              required
              value={editVarKey}
              onChange={(e) => {
                setEditVarKey(e.target.value);
                setEditDirty(true);
              }}
              placeholder="PAYMENT_API_SECRET"
              className="input font-mono"
            />
          </div>
          <div>
            <label className="field-label">Value</label>
            <input
              type="password"
              value={editVarVal}
              onChange={(e) => {
                setEditVarVal(e.target.value);
                setEditDirty(true);
              }}
              placeholder="Enter secret value..."
              className="input font-mono"
            />
          </div>
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => {
                if (editDirty) setUnsavedPromptOpen(true);
                else setEditVarFile('');
              }}
              className="btn-secondary"
            >
              Cancel
            </button>
            <button type="submit" disabled={!editVarKey.trim() || busy === 'save-env-var'} className="btn-primary">
              Save Variable
            </button>
          </div>
        </form>
      </Modal>

      <ConfirmModal
        open={unsavedPromptOpen}
        onClose={() => setUnsavedPromptOpen(false)}
        danger
        title="Unsaved environment changes"
        description={`You edited variables for ${editVarFile} that have not been saved. Discard changes or stay to save?`}
        confirmLabel="Discard Changes"
        onConfirm={() => {
          setUnsavedPromptOpen(false);
          setEditDirty(false);
          setEditVarFile('');
        }}
      />
    </div>
  );
}
