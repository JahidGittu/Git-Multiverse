import { useCallback, useEffect, useState } from 'react';
import {
  CheckCircle2,
  FolderOpen,
  KeyRound,
  Layers,
  Lock,
  Plus,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  SlidersHorizontal,
  Users,
} from 'lucide-react';
import StatusPill from '../components/StatusPill';
import {
  bindWorkspaceRole,
  createWorkspace,
  createWorkspaceProject,
  createWorkspaceSignerKey,
  createWorkspaceTeam,
  evaluateWorkspaceAuthz,
  getWorkspaceGovernance,
  grantWorkspaceProjectAccess,
  issueSignedWorkspaceManifest,
  listWorkspaces,
  revokeWorkspaceSignerKey,
  selectDirectory,
  verifyWorkspaceManifest,
} from '../api';
import type {
  Account,
  AuthzDecision,
  WorkspaceGovernanceSnapshot,
  WorkspaceSummary,
} from '../api/types';
import { useToast } from '../components/Toast';

interface WorkspacesPanelProps {
  accounts: Account[];
  activeRepoPath?: string;
}

const ADVANCED_STORAGE_KEY = 'gitm_workspaces_advanced_mode';

export default function WorkspacesPanel({ accounts, activeRepoPath = '' }: WorkspacesPanelProps) {
  const { toast } = useToast();
  const [advancedMode, setAdvancedMode] = useState<boolean>(() => {
    try {
      return localStorage.getItem(ADVANCED_STORAGE_KEY) === '1';
    } catch {
      return false;
    }
  });
  const [workspaces, setWorkspaces] = useState<WorkspaceSummary[]>([]);
  const [selectedSlug, setSelectedSlug] = useState('');
  const [gov, setGov] = useState<WorkspaceGovernanceSnapshot | null>(null);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState('');

  // Simple create workspace form
  const [createOpen, setCreateOpen] = useState(false);
  const [wsName, setWsName] = useState('');
  const [wsKind, setWsKind] = useState<'client' | 'organization' | 'personal'>('client');
  const [wsRoot, setWsRoot] = useState('');
  const [wsAcct, setWsAcct] = useState('');
  const [wsSync, setWsSync] = useState<'isolated' | 'paused' | 'inherit'>('isolated');

  // Advanced forms
  const [teamName, setTeamName] = useState('');
  const [projName, setProjName] = useState('');
  const [projTier, setProjTier] = useState<'development' | 'staging' | 'production'>('development');

  const [grantProjSlug, setGrantProjSlug] = useState('');
  const [grantSubjType, setGrantSubjType] = useState<'user' | 'team' | 'workspace'>('team');
  const [grantSubj, setGrantSubj] = useState('');
  const [grantPerms, setGrantPerms] = useState('project.read,repository.push');

  const [bindRoleName, setBindRoleName] = useState('vault.secret_reader');
  const [bindEffect, setBindEffect] = useState<'allow' | 'deny'>('allow');
  const [bindScopeType, setBindScopeType] = useState<'workspace' | 'project' | 'vault'>('workspace');
  const [bindScopeID, setBindScopeID] = useState('');

  const [authzAction, setAuthzAction] = useState('vault.secret.decrypt');
  const [authzResType, setAuthzResType] = useState('workspace');
  const [authzResID, setAuthzResID] = useState('');
  const [authzFresh, setAuthzFresh] = useState(false);
  const [authzResult, setAuthzResult] = useState<AuthzDecision | null>(null);

  const [signerLabel, setSignerLabel] = useState('');
  const [signerRole, setSignerRole] = useState<'root' | 'governance' | 'recovery'>('governance');
  const [manifestThresh, setManifestThresh] = useState(1);

  const toggleAdvanced = (next: boolean) => {
    setAdvancedMode(next);
    try {
      localStorage.setItem(ADVANCED_STORAGE_KEY, next ? '1' : '0');
    } catch {
      // ignore storage errors
    }
  };

  const loadGovernance = useCallback(
    async (slug: string) => {
      if (!slug) {
        setGov(null);
        return;
      }
      try {
        const snap = await getWorkspaceGovernance(slug);
        setGov(snap);
        if (snap?.projects?.length && !grantProjSlug) {
          setGrantProjSlug(snap.projects[0].slug);
        }
      } catch (err) {
        toast(String(err), 'error');
      }
    },
    [grantProjSlug, toast],
  );

  const reloadAll = useCallback(async () => {
    setLoading(true);
    try {
      const list = await listWorkspaces();
      setWorkspaces(list);
      const nextSlug =
        (selectedSlug && list.some((w) => w.slug === selectedSlug) ? selectedSlug : '') ||
        list.find((w) => !w.isDefaultPersonal)?.slug ||
        list[0]?.slug ||
        '';
      setSelectedSlug(nextSlug);
      if (nextSlug && advancedMode) {
        await loadGovernance(nextSlug);
      }
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setLoading(false);
    }
  }, [advancedMode, loadGovernance, selectedSlug, toast]);

  useEffect(() => {
    void reloadAll();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (advancedMode && selectedSlug) {
      void loadGovernance(selectedSlug);
    }
  }, [advancedMode, selectedSlug, loadGovernance]);

  const handleCreateWorkspace = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!wsName.trim()) return;
    setBusy('create-ws');
    try {
      const created = await createWorkspace({
        name: wsName.trim(),
        kind: wsKind,
        rootPath: wsRoot.trim() || undefined,
        defaultAccountName: wsAcct || undefined,
        syncPolicyHint: wsSync,
      });
      toast(`Created workspace ${created.name}`, 'success');
      setWsName('');
      setWsRoot('');
      setCreateOpen(false);
      setSelectedSlug(created.slug);
      await reloadAll();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy('');
    }
  };

  const activeWs = workspaces.find((w) => w.slug === selectedSlug) || workspaces[0];

  return (
    <div className="space-y-4">
      {/* Top Bar: Simple vs Advanced Mode */}
      <div className="surface p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-semibold text-app-text">Workspaces (Circles) &amp; Policy Boundaries</h2>
            <StatusPill
              tone={advancedMode ? 'info' : 'muted'}
              withIcon={false}
              label={advancedMode ? 'Advanced Governance' : 'Simple Mode'}
            />
          </div>
          <p className="text-xs text-app-muted mt-0.5">
            {advancedMode
              ? 'Manage scoped teams, project grants, RBAC/deny policies, and signed workspace manifests.'
              : 'Isolate Personal, Client, and Company repositories with clear boundaries and zero-leak sync defaults.'}
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0 flex-wrap">
          <div className="inline-flex p-0.5 rounded-md bg-app-input border border-app-border text-xs">
            <button
              type="button"
              onClick={() => toggleAdvanced(false)}
              className={`px-2.5 py-1 rounded font-medium transition-colors ${
                !advancedMode ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted hover:text-app-text'
              }`}
            >
              Simple
            </button>
            <button
              type="button"
              onClick={() => toggleAdvanced(true)}
              className={`px-2.5 py-1 rounded font-medium flex items-center gap-1 transition-colors ${
                advancedMode ? 'bg-app-surface text-app-text shadow-sm' : 'text-app-muted hover:text-app-text'
              }`}
            >
              <SlidersHorizontal className="w-3 h-3" />
              Advanced
            </button>
          </div>
          <button type="button" onClick={() => void reloadAll()} className="btn-secondary">
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
          <button type="button" onClick={() => setCreateOpen((v) => !v)} className="btn-primary">
            <Plus className="w-3.5 h-3.5" /> New Workspace
          </button>
        </div>
      </div>

      {/* Create Workspace Inline Form (Simple Mode Friendly) */}
      {createOpen && (
        <form onSubmit={handleCreateWorkspace} className="surface p-4 space-y-3 border border-app-accent/40">
          <div className="text-xs font-semibold text-app-text">Create Isolated Workspace</div>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div>
              <label className="field-label">Workspace Name *</label>
              <input
                required
                value={wsName}
                onChange={(e) => setWsName(e.target.value)}
                placeholder="Client Alpha"
                className="input"
              />
            </div>
            <div>
              <label className="field-label">Type</label>
              <select
                value={wsKind}
                onChange={(e) => {
                  const k = e.target.value as 'client' | 'organization' | 'personal';
                  setWsKind(k);
                  setWsSync(k === 'personal' ? 'paused' : 'isolated');
                }}
                className="select"
              >
                <option value="client">Client Workspace</option>
                <option value="organization">Organization / Company</option>
                <option value="personal">Personal Space</option>
              </select>
            </div>
            <div>
              <label className="field-label">Sync Protection</label>
              <select
                value={wsSync}
                onChange={(e) => setWsSync(e.target.value as 'isolated' | 'paused' | 'inherit')}
                className="select"
              >
                <option value="isolated">Isolated (Block Personal Fallback)</option>
                <option value="paused">Paused (No Outbound Snapshots)</option>
                <option value="inherit">Inherit Approved Repo Policy</option>
              </select>
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="field-label">Default Account Profile (Optional)</label>
              <select value={wsAcct} onChange={(e) => setWsAcct(e.target.value)} className="select">
                <option value="">None (Assign per repo)</option>
                {accounts.map((a) => (
                  <option key={a.id} value={a.name}>
                    {a.name} &lt;{a.email}&gt;
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="field-label">Boundary Root Folder (Optional)</label>
              <div className="flex gap-1.5">
                <input
                  value={wsRoot}
                  onChange={(e) => setWsRoot(e.target.value)}
                  placeholder="D:\Work\ClientAlpha"
                  className="input font-mono flex-1"
                />
                <button
                  type="button"
                  onClick={async () => {
                    const picked = await selectDirectory('Select Workspace Boundary Folder').catch(() => '');
                    if (picked) setWsRoot(picked);
                  }}
                  className="btn-secondary shrink-0"
                  title="Browse folder"
                >
                  <FolderOpen className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          </div>

          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setCreateOpen(false)} className="btn-secondary">
              Cancel
            </button>
            <button type="submit" disabled={busy === 'create-ws'} className="btn-primary">
              Create Workspace
            </button>
          </div>
        </form>
      )}

      {/* Workspace Cards List */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        {workspaces.map((w) => {
          const isSelected = activeWs?.slug === w.slug;
          return (
            <button
              key={w.id}
              type="button"
              onClick={() => setSelectedSlug(w.slug)}
              className={`surface p-4 text-left space-y-2 transition-colors ${
                isSelected ? 'border-app-accent ring-1 ring-app-accent/30' : 'hover:border-app-border-strong'
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <Layers className="w-4 h-4 text-app-accent-soft shrink-0" />
                  <span className="text-sm font-semibold text-app-text truncate">{w.name}</span>
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <StatusPill tone={w.kind === 'personal' ? 'muted' : 'info'} withIcon={false} label={w.kind} />
                  <StatusPill
                    tone={w.syncPolicyHint === 'paused' ? 'warn' : w.syncPolicyHint === 'isolated' ? 'ok' : 'muted'}
                    withIcon={false}
                    label={w.syncPolicyHint}
                  />
                </div>
              </div>
              <div className="text-xs text-app-muted flex items-center gap-3 flex-wrap">
                <span>Role: <strong className="text-app-text">{w.role}</strong></span>
                <span>Repos: <strong className="text-app-text">{w.boundRepoCount}</strong></span>
                {w.defaultAccountName && (
                  <span>Account: <code className="font-mono text-app-text">{w.defaultAccountName}</code></span>
                )}
              </div>
              {w.rootPath && (
                <div className="text-[11px] font-mono text-app-dim truncate" title={w.rootPath}>
                  Root: {w.rootPath}
                </div>
              )}
              <div className="text-[11px] text-app-muted">
                {w.syncPolicyHint === 'paused'
                  ? 'Outbound device snapshots are paused until enabled per approved project.'
                  : w.syncPolicyHint === 'isolated'
                    ? 'Client/Org isolation prevents Personal GitHub vault sync fallback.'
                    : 'Uses explicit per-project approved sync routing.'}
              </div>
            </button>
          );
        })}
      </div>

      {/* Advanced Governance Section (Progressive Disclosure for Workspace Heads) */}
      {advancedMode && activeWs && (
        <div className="space-y-4 pt-1">
          <div className="surface p-4 space-y-4">
            <div className="flex items-center justify-between gap-2 border-b border-app-border pb-2.5">
              <div className="flex items-center gap-2">
                <Users className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">
                  Teams, Projects &amp; Cross-Workspace Grants — {activeWs.name}
                </span>
              </div>
              <span className="text-[11px] text-app-muted">
                Projects belong to one workspace and collaborate safely via explicit grants.
              </span>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              {/* Teams */}
              <div className="space-y-2.5">
                <div className="text-xs font-semibold text-app-text">Teams ({gov?.teams?.length || 0})</div>
                {activeWs.kind === 'personal' ? (
                  <p className="text-xs text-app-muted">Personal spaces do not host multi-member teams.</p>
                ) : (
                  <div className="flex gap-2">
                    <input
                      value={teamName}
                      onChange={(e) => setTeamName(e.target.value)}
                      placeholder="New team name (e.g. Core API)"
                      className="input flex-1"
                    />
                    <button
                      type="button"
                      disabled={busy === 'team' || !teamName.trim()}
                      onClick={async () => {
                        setBusy('team');
                        try {
                          await createWorkspaceTeam(activeWs.slug, teamName.trim());
                          setTeamName('');
                          await loadGovernance(activeWs.slug);
                          toast('Team created', 'success');
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className="btn-secondary shrink-0"
                    >
                      Add Team
                    </button>
                  </div>
                )}
                <div className="space-y-1">
                  {(gov?.teams || []).map((t) => (
                    <div key={t.id} className="px-2.5 py-1.5 rounded bg-app-input border border-app-border text-xs flex justify-between">
                      <span className="font-medium text-app-text">{t.name}</span>
                      <code className="font-mono text-[11px] text-app-muted">{t.slug}</code>
                    </div>
                  ))}
                </div>
              </div>

              {/* Projects */}
              <div className="space-y-2.5">
                <div className="text-xs font-semibold text-app-text">Projects ({gov?.projects?.length || 0})</div>
                <div className="flex gap-2">
                  <input
                    value={projName}
                    onChange={(e) => setProjName(e.target.value)}
                    placeholder="Project name (e.g. Checkout)"
                    className="input flex-1"
                  />
                  <select
                    value={projTier}
                    onChange={(e) => setProjTier(e.target.value as 'development' | 'staging' | 'production')}
                    className="select w-28"
                  >
                    <option value="development">dev</option>
                    <option value="staging">staging</option>
                    <option value="production">prod</option>
                  </select>
                  <button
                    type="button"
                    disabled={busy === 'proj' || !projName.trim()}
                    onClick={async () => {
                      setBusy('proj');
                      try {
                        const created = await createWorkspaceProject(activeWs.slug, projName.trim(), projTier);
                        setProjName('');
                        setGrantProjSlug(created.slug);
                        await loadGovernance(activeWs.slug);
                        toast('Project created', 'success');
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setBusy('');
                      }
                    }}
                    className="btn-secondary shrink-0"
                  >
                    Add
                  </button>
                </div>
                <div className="space-y-1">
                  {(gov?.projects || []).map((p) => (
                    <div key={p.id} className="px-2.5 py-1.5 rounded bg-app-input border border-app-border text-xs flex justify-between">
                      <span className="font-medium text-app-text">{p.name}</span>
                      <StatusPill tone={p.environment_tier === 'production' ? 'warn' : 'muted'} withIcon={false} label={p.environment_tier} />
                    </div>
                  ))}
                </div>
              </div>
            </div>

            {/* Project Grants */}
            {(gov?.projects?.length || 0) > 0 && (
              <div className="pt-2 border-t border-app-border space-y-2">
                <div className="text-xs font-semibold text-app-text">
                  Explicit Project Grants ({gov?.projectGrants?.length || 0})
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-5 gap-2">
                  <select value={grantProjSlug} onChange={(e) => setGrantProjSlug(e.target.value)} className="select">
                    {(gov?.projects || []).map((p) => (
                      <option key={p.id} value={p.slug}>{p.name}</option>
                    ))}
                  </select>
                  <select value={grantSubjType} onChange={(e) => setGrantSubjType(e.target.value as 'user' | 'team' | 'workspace')} className="select">
                    <option value="team">Team</option>
                    <option value="workspace">Partner Workspace</option>
                    <option value="user">User Email / ID</option>
                  </select>
                  <input
                    value={grantSubj}
                    onChange={(e) => setGrantSubj(e.target.value)}
                    placeholder="slug, email, or UUID"
                    className="input"
                  />
                  <input
                    value={grantPerms}
                    onChange={(e) => setGrantPerms(e.target.value)}
                    placeholder="project.read,repository.push"
                    className="input font-mono"
                  />
                  <button
                    type="button"
                    disabled={busy === 'grant' || !grantProjSlug || !grantSubj.trim()}
                    onClick={async () => {
                      setBusy('grant');
                      try {
                        await grantWorkspaceProjectAccess(activeWs.slug, grantProjSlug, grantSubjType, grantSubj.trim(), grantPerms.trim());
                        setGrantSubj('');
                        await loadGovernance(activeWs.slug);
                        toast('Project grant issued', 'success');
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setBusy('');
                      }
                    }}
                    className="btn-secondary"
                  >
                    Grant Access
                  </button>
                </div>
              </div>
            )}
          </div>

          {/* Scoped Role Bindings + Live Authorization Evaluator */}
          <div className="surface p-4 space-y-4">
            <div className="flex items-center justify-between gap-2 border-b border-app-border pb-2.5">
              <div className="flex items-center gap-2">
                <Lock className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">
                  Scoped Role Bindings &amp; Policy Evaluator
                </span>
              </div>
              <span className="text-[11px] text-app-muted">
                Note: Admin/Owner never implies <code className="font-mono">vault.secret.decrypt</code>; mandatory <code className="font-mono">deny</code> overrides all allows.
              </span>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-5 gap-2">
              <select value={bindRoleName} onChange={(e) => setBindRoleName(e.target.value)} className="select">
                <option value="vault.secret_reader">vault.secret_reader (Decrypt)</option>
                <option value="vault.admin">vault.admin (Rotate + Decrypt)</option>
                <option value="project.maintainer">project.maintainer</option>
                <option value="team.lead">team.lead</option>
                <option value="vault.secret.decrypt">perm: vault.secret.decrypt</option>
                <option value="repository.push">perm: repository.push</option>
              </select>
              <select value={bindEffect} onChange={(e) => setBindEffect(e.target.value as 'allow' | 'deny')} className="select">
                <option value="allow">Allow</option>
                <option value="deny">Mandatory Deny</option>
              </select>
              <select value={bindScopeType} onChange={(e) => setBindScopeType(e.target.value as 'workspace' | 'project' | 'vault')} className="select">
                <option value="workspace">Workspace Scope</option>
                <option value="project">Project Scope</option>
                <option value="vault">Vault Scope</option>
              </select>
              <input
                value={bindScopeID}
                onChange={(e) => setBindScopeID(e.target.value)}
                placeholder="Optional scope ID / slug"
                className="input font-mono"
              />
              <button
                type="button"
                disabled={busy === 'bind'}
                onClick={async () => {
                  setBusy('bind');
                  try {
                    await bindWorkspaceRole(activeWs.slug, 'user', 'self', bindRoleName, bindEffect, bindScopeType, bindScopeID.trim());
                    await loadGovernance(activeWs.slug);
                    toast(`Bound ${bindEffect.toUpperCase()} rule for ${bindRoleName}`, 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy('');
                  }
                }}
                className="btn-secondary"
              >
                Bind to Self
              </button>
            </div>

            {(gov?.roleBindings?.length || 0) > 0 && (
              <div className="space-y-1">
                {gov?.roleBindings.map((rb) => (
                  <div key={rb.id} className="px-3 py-1.5 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <StatusPill tone={rb.effect === 'deny' ? 'critical' : 'ok'} withIcon={false} label={rb.effect.toUpperCase()} />
                      <code className="font-mono text-app-text truncate">{rb.role}</code>
                      <span className="text-app-muted truncate">on {rb.scope_type}</span>
                    </div>
                    <span className="text-[11px] text-app-dim shrink-0">{rb.status}</span>
                  </div>
                ))}
              </div>
            )}

            {/* Live AuthZ Tester */}
            <div className="pt-2 border-t border-app-border space-y-2.5">
              <div className="text-xs font-semibold text-app-text">Check Effective Permission Decision</div>
              <div className="grid grid-cols-1 sm:grid-cols-4 gap-2">
                <select value={authzAction} onChange={(e) => setAuthzAction(e.target.value)} className="select font-mono">
                  <option value="vault.secret.decrypt">vault.secret.decrypt</option>
                  <option value="vault.secret.rotate">vault.secret.rotate</option>
                  <option value="repository.push">repository.push</option>
                  <option value="project.share">project.share</option>
                  <option value="workspace.settings.manage">workspace.settings.manage</option>
                </select>
                <select value={authzResType} onChange={(e) => setAuthzResType(e.target.value)} className="select">
                  <option value="workspace">workspace</option>
                  <option value="project">project</option>
                  <option value="repository">repository</option>
                  <option value="vault">vault</option>
                </select>
                <input
                  value={authzResID}
                  onChange={(e) => setAuthzResID(e.target.value)}
                  placeholder="Optional resource slug/ID"
                  className="input font-mono"
                />
                <button
                  type="button"
                  disabled={busy === 'authz'}
                  onClick={async () => {
                    setBusy('authz');
                    try {
                      const d = await evaluateWorkspaceAuthz(activeWs.id, authzAction, authzResType, authzResID.trim(), authzFresh);
                      setAuthzResult(d);
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-primary"
                >
                  Evaluate Decision
                </button>
              </div>
              <label className="inline-flex items-center gap-2 text-xs text-app-muted cursor-pointer">
                <input type="checkbox" checked={authzFresh} onChange={(e) => setAuthzFresh(e.target.checked)} />
                Require verified non-expired Signed Workspace Manifest
              </label>
              {authzResult && (
                <div
                  className={`p-3 rounded-md border text-xs space-y-1 ${
                    authzResult.allowed
                      ? 'bg-app-ok/10 border-app-ok/30 text-app-text'
                      : 'bg-app-err/10 border-app-err/30 text-app-text'
                  }`}
                >
                  <div className="flex items-center gap-2 font-semibold">
                    {authzResult.allowed ? (
                      <CheckCircle2 className="w-3.5 h-3.5 text-app-ok" />
                    ) : (
                      <ShieldAlert className="w-3.5 h-3.5 text-app-err" />
                    )}
                    <span>{authzResult.decision}</span>
                    <code className="font-mono text-[11px] text-app-muted">({authzResult.reasonCode})</code>
                  </div>
                  <p className="text-app-muted">{authzResult.explanation}</p>
                </div>
              )}
            </div>
          </div>

          {/* Signed Workspace Manifest MVP (ADR-007) */}
          <div className="surface p-4 space-y-4">
            <div className="flex items-center justify-between gap-2 border-b border-app-border pb-2.5">
              <div className="flex items-center gap-2">
                <KeyRound className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">
                  Signed Workspace Manifest (TUF-Inspired Chain)
                </span>
              </div>
              {gov?.latestManifest && (
                <StatusPill
                  tone="ok"
                  label={`Seq #${gov.latestManifest.sequence} (Threshold ${gov.latestManifest.threshold})`}
                />
              )}
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-4 gap-2">
              <input
                value={signerLabel}
                onChange={(e) => setSignerLabel(e.target.value)}
                placeholder="Signer label (e.g. Ops Laptop)"
                className="input sm:col-span-2"
              />
              <select value={signerRole} onChange={(e) => setSignerRole(e.target.value as 'root' | 'governance' | 'recovery')} className="select">
                <option value="governance">governance signer</option>
                <option value="root">root signer</option>
                <option value="recovery">offline recovery signer</option>
              </select>
              <button
                type="button"
                disabled={busy === 'init-signer'}
                onClick={async () => {
                  setBusy('init-signer');
                  try {
                    const sk = await createWorkspaceSignerKey(activeWs.slug, signerLabel.trim(), signerRole);
                    setSignerLabel('');
                    await loadGovernance(activeWs.slug);
                    toast(`Created Ed25519 signer ${sk.key_id}`, 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy('');
                  }
                }}
                className="btn-secondary"
              >
                Create Signer Key
              </button>
            </div>

            {(gov?.signerKeys?.length || 0) > 0 && (
              <div className="space-y-1">
                {gov?.signerKeys.map((sk) => (
                  <div key={sk.id} className="px-3 py-1.5 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <code className="font-mono text-app-text">{sk.key_id}</code>
                      <span className="text-app-muted truncate">{sk.label}</span>
                      <StatusPill tone={sk.is_revoked ? 'critical' : 'muted'} withIcon={false} label={sk.is_revoked ? 'revoked' : sk.role} />
                    </div>
                    {!sk.is_revoked && (
                      <button
                        type="button"
                        onClick={async () => {
                          try {
                            await revokeWorkspaceSignerKey(activeWs.slug, sk.key_id);
                            await loadGovernance(activeWs.slug);
                            toast(`Revoked signer ${sk.key_id}`, 'info');
                          } catch (err) {
                            toast(String(err), 'error');
                          }
                        }}
                        className="btn-ghost text-app-err py-0.5 text-[11px]"
                      >
                        Revoke
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-app-border">
              <div className="flex items-center gap-2 text-xs">
                <span className="text-app-muted">Threshold:</span>
                <input
                  type="number"
                  min={1}
                  max={Math.max(1, gov?.signerKeys?.filter((s) => !s.is_revoked).length || 1)}
                  value={manifestThresh}
                  onChange={(e) => setManifestThresh(Math.max(1, Number(e.target.value) || 1))}
                  className="input w-16 py-1 text-center"
                />
              </div>
              <div className="flex items-center gap-2 flex-wrap">
                {activeRepoPath && (
                  <button
                    type="button"
                    disabled={busy === 'verify-repo'}
                    onClick={async () => {
                      setBusy('verify-repo');
                      try {
                        const res = await verifyWorkspaceManifest(activeRepoPath);
                        toast(`Verified manifest seq #${res.payload.sequence} (${res.signatures.length} sigs)`, 'success');
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setBusy('');
                      }
                    }}
                    className="btn-secondary"
                  >
                    <ShieldCheck className="w-3.5 h-3.5" /> Verify Repo Manifest
                  </button>
                )}
                <button
                  type="button"
                  disabled={busy === 'sign-manifest'}
                  onClick={async () => {
                    setBusy('sign-manifest');
                    try {
                      const env = await issueSignedWorkspaceManifest(activeWs.slug, manifestThresh, 168, activeRepoPath);
                      await loadGovernance(activeWs.slug);
                      toast(`Signed manifest seq #${env.payload.sequence} (${env.signatures.length} sigs)`, 'success');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-primary"
                >
                  Issue Signed Manifest
                </button>
              </div>
            </div>
            {gov?.latestManifest && (
              <div className="text-[11px] font-mono text-app-dim truncate">
                Latest Digest: {gov.latestManifest.payload_hash} · Expires {new Date(gov.latestManifest.expires_at).toLocaleString()}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
