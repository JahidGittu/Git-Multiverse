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
import ConfirmModal from '../components/ConfirmModal';
import {
  approveVaultAccessLease,
  approveWorkspaceVaultDevice,
  bindWorkspaceRole,
  createWorkspace,
  createWorkspaceProject,
  createWorkspaceSignerKey,
  createWorkspaceTeam,
  enrollLocalDeviceToWorkspace,
  evaluateWorkspaceAuthz,
  executeWorkspaceCleanup,
  getVaultGovernance,
  getWorkspaceActivityInsights,
  getWorkspaceGovernance,
  getWorkspaceSyncPolicy,
  grantWorkspaceProjectAccess,
  inspectWorkspaceProjectHealth,
  issueSignedWorkspaceManifest,
  listSyncTransferSessions,
  listWorkspaces,
  lockProjectEnvVaultV3,
  previewWorkspaceCleanup,
  refreshWorkspaceTrust,
  requestVaultAccessLease,
  revokeVaultAccessLease,
  revokeWorkspaceSignerKey,
  revokeWorkspaceVaultDevice,
  rotateWorkspaceVaultAfterOffboard,
  selectDirectory,
  upsertWorkspaceSyncPolicy,
  verifyWorkspaceManifest,
} from '../api';
import type {
  Account,
  AuthzDecision,
  SyncTransferSession,
  VaultGovernanceSnapshot,
  WorkspaceActivitySummary,
  WorkspaceCleanPreview,
  WorkspaceGovernanceSnapshot,
  WorkspaceProjectHealthReport,
  WorkspaceSummary,
  WorkspaceSyncPolicySummary,
  WorkspaceTrustRefreshResult,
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
  const [authzLeaseReq, setAuthzLeaseReq] = useState(false);
  const [authzEnvTier, setAuthzEnvTier] = useState('production');
  const [authzResult, setAuthzResult] = useState<AuthzDecision | null>(null);

  const [signerLabel, setSignerLabel] = useState('');
  const [signerRole, setSignerRole] = useState<'root' | 'governance' | 'recovery'>('governance');
  const [manifestThresh, setManifestThresh] = useState(1);

  const [vaultGov, setVaultGov] = useState<VaultGovernanceSnapshot | null>(null);
  const [v3Tier, setV3Tier] = useState<'development' | 'staging' | 'production'>('production');
  const [leasePerm, setLeasePerm] = useState('vault.secret.decrypt');
  const [leaseTier, setLeaseTier] = useState<'development' | 'staging' | 'production'>('production');
  const [leaseDuration, setLeaseDuration] = useState(60);
  const [leaseReason, setLeaseReason] = useState('');

  const [syncPolicy, setSyncPolicy] = useState<WorkspaceSyncPolicySummary | null>(null);
  const [syncDests, setSyncDests] = useState<string[]>(['lan-direct', 'github-vault']);
  const [syncAcctsCSV, setSyncAcctsCSV] = useState('');
  const [syncFoldersCSV, setSyncFoldersCSV] = useState('');
  const [syncAllowEnv, setSyncAllowEnv] = useState(false);
  const [syncFreshManifest, setSyncFreshManifest] = useState(false);
  const [trustRefreshRes, setTrustRefreshRes] = useState<WorkspaceTrustRefreshResult | null>(null);
  const [syncTransfers, setSyncTransfers] = useState<SyncTransferSession[]>([]);

  const [activitySummary, setActivitySummary] = useState<WorkspaceActivitySummary | null>(null);
  const [healthReport, setHealthReport] = useState<WorkspaceProjectHealthReport | null>(null);
  const [cleanPreview, setCleanPreview] = useState<WorkspaceCleanPreview | null>(null);
  const [govTab, setGovTab] = useState<'teams' | 'access' | 'vaults' | 'sync' | 'health'>('teams');
  const [confirmAction, setConfirmAction] = useState<{
    title: string;
    description: string;
    confirmLabel: string;
    onConfirm: () => Promise<void>;
  } | null>(null);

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
        const [snap, vSnap, spSnap, txList, actSnap] = await Promise.all([
          getWorkspaceGovernance(slug),
          getVaultGovernance(slug).catch(() => null),
          getWorkspaceSyncPolicy(slug).catch(() => null),
          listSyncTransferSessions(slug, '').catch(() => []),
          getWorkspaceActivityInsights(slug).catch(() => null),
        ]);
        setGov(snap);
        setVaultGov(vSnap);
        setSyncPolicy(spSnap);
        setSyncTransfers(txList);
        setActivitySummary(actSnap);
        setHealthReport(null);
        setCleanPreview(null);
        if (spSnap) {
          setSyncDests(spSnap.allowedDestinations || []);
          setSyncAcctsCSV((spSnap.allowedGitHubAccounts || []).join(', '));
          setSyncFoldersCSV((spSnap.allowedSyncFolders || []).join(', '));
          setSyncAllowEnv(Boolean(spSnap.allowEnvInHandoff));
          setSyncFreshManifest(Boolean(spSnap.requireFreshManifest));
        }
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
          <button
            type="button"
            onClick={() => void reloadAll()}
            aria-label="Refresh workspaces"
            title="Refresh workspaces"
            className="btn-secondary"
          >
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
              <label htmlFor="ws-name-input" className="field-label">Workspace Name *</label>
              <input
                id="ws-name-input"
                required
                value={wsName}
                onChange={(e) => setWsName(e.target.value)}
                placeholder="Client Alpha"
                className="input"
              />
            </div>
            <div>
              <label htmlFor="ws-kind-select" className="field-label">Type</label>
              <select
                id="ws-kind-select"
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
              <label htmlFor="ws-sync-select" className="field-label">Sync Protection</label>
              <select
                id="ws-sync-select"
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
              <label htmlFor="ws-acct-select" className="field-label">Default Account Profile (Optional)</label>
              <select id="ws-acct-select" value={wsAcct} onChange={(e) => setWsAcct(e.target.value)} className="select">
                <option value="">None (Assign per repo)</option>
                {accounts.map((a) => (
                  <option key={a.id} value={a.name}>
                    {a.name} &lt;{a.email}&gt;
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label htmlFor="ws-root-input" className="field-label">Boundary Root Folder (Optional)</label>
              <div className="flex gap-1.5">
                <input
                  id="ws-root-input"
                  value={wsRoot}
                  onChange={(e) => setWsRoot(e.target.value)}
                  placeholder="D:\Work\ClientAlpha"
                  className="input font-mono flex-1"
                />
                <button
                  type="button"
                  aria-label="Browse workspace boundary folder"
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
                  <StatusPill
                    tone={w.kind === 'personal' ? 'muted' : 'info'}
                    withIcon={false}
                    label={w.kind === 'personal' ? 'Personal' : w.kind === 'organization' ? 'Organization' : 'Client'}
                  />
                  <StatusPill
                    tone={w.syncPolicyHint === 'paused' ? 'warn' : w.syncPolicyHint === 'isolated' ? 'ok' : 'muted'}
                    withIcon={false}
                    label={w.syncPolicyHint === 'paused' ? 'Paused' : w.syncPolicyHint === 'isolated' ? 'Isolated' : 'Inherit'}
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

      {/* Advanced Governance Section (Clean Segmented Sub-Tabs for Workspace Heads) */}
      {advancedMode && activeWs && (
        <div className="space-y-4 pt-1">
          <div className="flex items-center gap-1 border-b border-app-border pb-2 overflow-x-auto text-xs">
            {(
              [
                ['teams', 'Teams & Grants'],
                ['access', 'Roles & Evaluator'],
                ['vaults', 'Manifests & Vaults'],
                ['sync', 'Sync Routes'],
                ['health', 'Health & Cleaner'],
              ] as const
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                onClick={() => setGovTab(id)}
                className={`px-3 py-1.5 rounded-[7px] font-medium whitespace-nowrap transition-colors ${
                  govTab === id
                    ? 'bg-app-accent text-white shadow-sm'
                    : 'text-app-muted hover:text-app-text hover:bg-app-hover'
                }`}
              >
                {label}
              </button>
            ))}
          </div>

          {govTab === 'teams' && (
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
                <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-12 gap-2">
                  <select
                    aria-label="Project to grant access to"
                    value={grantProjSlug}
                    onChange={(e) => setGrantProjSlug(e.target.value)}
                    className="select lg:col-span-2"
                  >
                    {(gov?.projects || []).map((p) => (
                      <option key={p.id} value={p.slug}>{p.name}</option>
                    ))}
                  </select>
                  <select
                    aria-label="Grant subject type"
                    value={grantSubjType}
                    onChange={(e) => setGrantSubjType(e.target.value as 'user' | 'team' | 'workspace')}
                    className="select lg:col-span-2"
                  >
                    <option value="team">Team</option>
                    <option value="workspace">Partner Workspace</option>
                    <option value="user">User Email / ID</option>
                  </select>
                  <input
                    value={grantSubj}
                    onChange={(e) => setGrantSubj(e.target.value)}
                    placeholder="slug, email, or UUID"
                    className="input lg:col-span-3"
                  />
                  <input
                    value={grantPerms}
                    onChange={(e) => setGrantPerms(e.target.value)}
                    placeholder="project.read,repository.push"
                    className="input font-mono lg:col-span-3"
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
                    className="btn-secondary lg:col-span-2"
                  >
                    Grant Access
                  </button>
                </div>
              </div>
            )}
          </div>
          )}

          {/* Scoped Role Bindings + Live Authorization Evaluator */}
          {govTab === 'access' && (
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
                {(gov?.roleBindings || []).map((rb) => (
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
                      const d = await evaluateWorkspaceAuthz(
                        activeWs.id,
                        authzAction,
                        authzResType,
                        authzResID.trim(),
                        authzFresh,
                        authzLeaseReq,
                        authzLeaseReq ? authzEnvTier : '',
                      );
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
              <div className="flex flex-wrap items-center gap-4 text-xs text-app-muted">
                <label className="inline-flex items-center gap-2 cursor-pointer">
                  <input type="checkbox" checked={authzFresh} onChange={(e) => setAuthzFresh(e.target.checked)} />
                  Require verified non-expired Signed Workspace Manifest
                </label>
                <label className="inline-flex items-center gap-2 cursor-pointer">
                  <input type="checkbox" checked={authzLeaseReq} onChange={(e) => setAuthzLeaseReq(e.target.checked)} />
                  Require Break-Glass Access Lease ({authzEnvTier})
                </label>
                {authzLeaseReq && (
                  <select
                    value={authzEnvTier}
                    onChange={(e) => setAuthzEnvTier(e.target.value)}
                    className="select py-0.5 w-28 text-xs"
                  >
                    <option value="production">production</option>
                    <option value="staging">staging</option>
                    <option value="development">development</option>
                  </select>
                )}
              </div>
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
          )}

          {/* Signed Workspace Manifests & Bound Vaults */}
          {govTab === 'vaults' && (
          <div className="space-y-4">
          <div className="surface p-4 space-y-4">
            <div className="flex items-center justify-between gap-2 border-b border-app-border pb-2.5">
              <div className="flex items-center gap-2">
                <KeyRound className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">
                  Signed Workspace Manifest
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
                {(gov?.signerKeys || []).map((sk) => (
                  <div key={sk.id} className="px-3 py-1.5 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <code className="font-mono text-app-text">{sk.key_id}</code>
                      <span className="text-app-muted truncate">{sk.label}</span>
                      <StatusPill tone={sk.is_revoked ? 'critical' : 'muted'} withIcon={false} label={sk.is_revoked ? 'revoked' : sk.role} />
                    </div>
                    {!sk.is_revoked && (
                      <button
                        type="button"
                        onClick={() =>
                          setConfirmAction({
                            title: `Revoke Signer Key ${sk.key_id}`,
                            description: `Revoking '${sk.label}' prevents future manifests signed with this key from passing verification.`,
                            confirmLabel: 'Revoke Signer Key',
                            onConfirm: async () => {
                              await revokeWorkspaceSignerKey(activeWs.slug, sk.key_id);
                              await loadGovernance(activeWs.slug);
                              toast(`Revoked signer ${sk.key_id}`, 'info');
                            },
                          })
                        }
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

          {/* Team Vault Devices, Bound v3 Tiers & Break-Glass Access Leases */}
          <div className="surface p-4 space-y-4">
            <div className="flex items-center justify-between gap-2 border-b border-app-border pb-2.5 flex-wrap">
              <div className="flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-app-accent-soft" />
                <span className="text-xs font-semibold text-app-text">
                  Team Vault Devices, Bound Tiers &amp; Temporary Access Leases
                </span>
              </div>
              <button
                type="button"
                disabled={busy === 'enroll-dev'}
                onClick={async () => {
                  setBusy('enroll-dev');
                  try {
                    const dev = await enrollLocalDeviceToWorkspace(activeWs.slug);
                    await loadGovernance(activeWs.slug);
                    toast(`Enrolled PQ encryption device ${dev.device_id}`, 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy('');
                  }
                }}
                className="btn-secondary py-1 text-xs"
              >
                Enroll This Device (PQ Key)
              </button>
            </div>

            <div className="text-[11px] text-app-muted">
              Device PQ encryption keys (<code className="font-mono">age1pq...</code>) stay isolated from Git SSH authentication keys.
            </div>

            {(vaultGov?.enrolledDevices?.length || 0) > 0 && (
              <div className="space-y-1">
                {(vaultGov?.enrolledDevices || []).map((dev) => (
                  <div key={dev.id} className="px-3 py-1.5 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <code className="font-mono text-app-text">{dev.device_id}</code>
                      <span className="text-app-muted truncate">{dev.device_name}</span>
                      <StatusPill
                        tone={dev.status === 'trusted' ? 'ok' : dev.status === 'revoked' ? 'critical' : 'warn'}
                        withIcon={false}
                        label={`${dev.status} · epoch ${dev.key_epoch}`}
                      />
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      {dev.status === 'pending' && (
                        <button
                          type="button"
                          onClick={async () => {
                            await approveWorkspaceVaultDevice(activeWs.slug, dev.device_id);
                            await loadGovernance(activeWs.slug);
                            toast(`Approved ${dev.device_id}`, 'success');
                          }}
                          className="btn-secondary py-0.5 text-[11px]"
                        >
                          Approve
                        </button>
                      )}
                      {dev.status !== 'revoked' && (
                        <button
                          type="button"
                          onClick={() =>
                            setConfirmAction({
                              title: `Revoke Vault Device ${dev.device_id}`,
                              description: `Revoke '${dev.device_name}' from this workspace vault? Rotate existing encrypted .env vaults afterward to drop its key slot.`,
                              confirmLabel: 'Revoke Device',
                              onConfirm: async () => {
                                await revokeWorkspaceVaultDevice(activeWs.slug, dev.device_id);
                                await loadGovernance(activeWs.slug);
                                toast(`Revoked ${dev.device_id} — rotate vaults to drop its DEK slot`, 'info');
                              },
                            })
                          }
                          className="btn-ghost text-app-err py-0.5 text-[11px]"
                        >
                          Revoke
                        </button>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}

            {/* Tracked Vaults + Lock v3 + Offboarding Rotation */}
            <div className="pt-2 border-t border-app-border space-y-2">
              <div className="flex items-center justify-between gap-2 flex-wrap">
                <span className="text-xs font-semibold text-app-text">
                  Tracked Metadata-Bound Vaults ({vaultGov?.trackedVaults?.length || 0})
                </span>
                {activeRepoPath && (
                  <div className="flex items-center gap-2">
                    <select
                      value={v3Tier}
                      onChange={(e) => setV3Tier(e.target.value as 'development' | 'staging' | 'production')}
                      className="select py-1 w-32 text-xs"
                    >
                      <option value="development">development</option>
                      <option value="staging">staging</option>
                      <option value="production">production</option>
                    </select>
                    <button
                      type="button"
                      disabled={busy === 'lock-v3'}
                      onClick={async () => {
                        setBusy('lock-v3');
                        try {
                          const r = await lockProjectEnvVaultV3(activeWs.slug, grantProjSlug || '', activeRepoPath, '.env', v3Tier, true);
                          await loadGovernance(activeWs.slug);
                          toast(`Locked v3 vault (${r.vaultMetadata?.classification || v3Tier}, sec#${r.vaultMetadata?.secretVersion || 1})`, 'success');
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusy('');
                        }
                      }}
                      className="btn-secondary py-1 text-xs"
                    >
                      Lock Repo .env as v3
                    </button>
                  </div>
                )}
              </div>

              {(vaultGov?.trackedVaults?.length || 0) > 0 && (
                <div className="space-y-1.5">
                  {(vaultGov?.trackedVaults || []).map((v) => (
                    <div key={v.id} className="px-3 py-2 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2 flex-wrap">
                      <div className="flex items-center gap-2 min-w-0">
                        <code className="font-mono text-app-text">{v.vault_file_name}</code>
                        <StatusPill tone={v.classification === 'production' ? 'critical' : 'info'} withIcon={false} label={v.classification} />
                        <span className="text-[11px] font-mono text-app-muted">sec#{v.secret_version} · epoch {v.key_epoch}</span>
                        {v.offboarding_rotate_needed && (
                          <StatusPill tone="warn" label="Rotation Needed (Offboarded Key)" />
                        )}
                      </div>
                      <button
                        type="button"
                        disabled={busy === `rot-${v.id}`}
                        onClick={async () => {
                          setBusy(`rot-${v.id}`);
                          try {
                            const res = await rotateWorkspaceVaultAfterOffboard(activeWs.slug, v.repo_canonical_path, v.vault_file_name);
                            await loadGovernance(activeWs.slug);
                            toast(res.offboardingNote || 'Rotated DEK & key epoch cleanly', 'info');
                          } catch (err) {
                            toast(String(err), 'error');
                          } finally {
                            setBusy('');
                          }
                        }}
                        className="btn-secondary py-1 text-[11px]"
                      >
                        Rotate DEK &amp; Epoch
                      </button>
                    </div>
                  ))}
                </div>
              )}
              {vaultGov?.offboardingAdvisory && (vaultGov?.trackedVaults?.some((v) => v.offboarding_rotate_needed)) && (
                <p className="text-[11px] text-app-warn">{vaultGov.offboardingAdvisory}</p>
              )}
            </div>

            {/* Break-Glass Access Requests & Leases */}
            <div className="pt-2 border-t border-app-border space-y-2.5">
              <div className="text-xs font-semibold text-app-text">
                Break-Glass Access Requests &amp; Active Leases
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-5 gap-2">
                <select value={leasePerm} onChange={(e) => setLeasePerm(e.target.value)} className="select font-mono">
                  <option value="vault.secret.decrypt">vault.secret.decrypt</option>
                  <option value="vault.secret.rotate">vault.secret.rotate</option>
                  <option value="repository.push">repository.push</option>
                </select>
                <select value={leaseTier} onChange={(e) => setLeaseTier(e.target.value as 'development' | 'staging' | 'production')} className="select">
                  <option value="production">production</option>
                  <option value="staging">staging</option>
                  <option value="development">development</option>
                </select>
                <input
                  type="number"
                  min={5}
                  max={10080}
                  value={leaseDuration}
                  onChange={(e) => setLeaseDuration(Math.max(5, Number(e.target.value) || 60))}
                  placeholder="Minutes"
                  className="input"
                />
                <input
                  value={leaseReason}
                  onChange={(e) => setLeaseReason(e.target.value)}
                  placeholder="Incident / deploy ticket reason"
                  className="input"
                />
                <button
                  type="button"
                  disabled={busy === 'req-lease'}
                  onClick={async () => {
                    setBusy('req-lease');
                    try {
                      await requestVaultAccessLease(activeWs.slug, grantProjSlug || '', '*', leaseTier, leasePerm, leaseReason.trim() || 'break-glass incident', leaseDuration);
                      setLeaseReason('');
                      await loadGovernance(activeWs.slug);
                      toast('Submitted Access Request', 'success');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-secondary"
                >
                  Request Lease
                </button>
              </div>

              {(vaultGov?.accessRequests?.filter((r) => r.status === 'pending').length || 0) > 0 && (
                <div className="space-y-1">
                  {(vaultGov?.accessRequests || []).filter((r) => r.status === 'pending').map((r) => (
                    <div key={r.id} className="px-3 py-1.5 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2 min-w-0">
                        <StatusPill tone="warn" withIcon={false} label="PENDING REQUEST" />
                        <code className="font-mono text-app-text">{r.permission}</code>
                        <span className="text-app-muted truncate">{r.environment_tier} · {r.duration_minutes}m · {r.reason}</span>
                      </div>
                      <button
                        type="button"
                        onClick={async () => {
                          try {
                            await approveVaultAccessLease(activeWs.slug, r.id, 'Approved in workbench');
                            await loadGovernance(activeWs.slug);
                            toast('Approved temporary Access Lease', 'success');
                          } catch (err) {
                            toast(String(err), 'error');
                          }
                        }}
                        className="btn-primary py-0.5 text-[11px]"
                      >
                        Approve Lease
                      </button>
                    </div>
                  ))}
                </div>
              )}

              {(vaultGov?.accessLeases?.length || 0) > 0 && (
                <div className="space-y-1">
                  {(vaultGov?.accessLeases || []).map((l) => (
                    <div key={l.id} className="px-3 py-1.5 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2 min-w-0">
                        <StatusPill
                          tone={l.status === 'active' ? 'ok' : l.status === 'revoked' ? 'critical' : 'muted'}
                          withIcon={false}
                          label={l.status.toUpperCase()}
                        />
                        <code className="font-mono text-app-text">{l.permission}</code>
                        <span className="text-app-muted truncate">{l.environment_tier} · expires {new Date(l.expires_at).toLocaleString()}</span>
                      </div>
                      {l.status === 'active' && (
                        <button
                          type="button"
                          onClick={() =>
                            setConfirmAction({
                              title: 'Revoke Break-Glass Access Lease',
                              description: `Immediately revoke '${l.permission}' access (${l.environment_tier}) before its scheduled expiration?`,
                              confirmLabel: 'Revoke Lease',
                              onConfirm: async () => {
                                await revokeVaultAccessLease(activeWs.slug, l.id);
                                await loadGovernance(activeWs.slug);
                                toast('Revoked Access Lease', 'info');
                              },
                            })
                          }
                          className="btn-ghost text-app-err py-0.5 text-[11px]"
                        >
                          Revoke
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
          </div>
          )}

          {/* Per-Workspace Sync Destination Allowlists, Offline Trust Refresh & Transfer Audit */}
          {govTab === 'sync' && (
          <div className="surface p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <ShieldCheck className="w-4 h-4 text-app-ok" />
                <h3 className="text-sm font-semibold text-app-text">
                  Sync Routes, Destination Allowlists &amp; Trust Refresh
                </h3>
                {syncPolicy && (
                  <StatusPill
                    tone={syncPolicy.isCustomPolicy ? 'ok' : 'info'}
                    withIcon={false}
                    label={`policy v${syncPolicy.policyVersion} · ${syncPolicy.isCustomPolicy ? 'custom' : 'default'}`}
                  />
                )}
              </div>
              <button
                type="button"
                disabled={busy === 'refresh-trust'}
                onClick={async () => {
                  setBusy('refresh-trust');
                  try {
                    const tr = await refreshWorkspaceTrust(activeWs.slug, activeRepoPath);
                    setTrustRefreshRes(tr);
                    toast(`Trust refreshed (${tr.trustedDeviceCount} trusted device(s))`, 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy('');
                  }
                }}
                className="btn-secondary"
              >
                <RefreshCw className="w-3.5 h-3.5" /> Refresh Trust &amp; Manifest
              </button>
            </div>

            {trustRefreshRes && (
              <div className="p-2.5 rounded bg-app-input border border-app-border text-xs flex flex-wrap items-center gap-2">
                <StatusPill
                  tone={trustRefreshRes.manifestValid || !trustRefreshRes.hasManifest ? 'ok' : 'critical'}
                  withIcon={false}
                  label={
                    trustRefreshRes.hasManifest
                      ? trustRefreshRes.manifestValid
                        ? `MANIFEST #${trustRefreshRes.manifestSequence} VALID`
                        : 'MANIFEST INVALID'
                      : 'NO MANIFEST'
                  }
                />
                <span className="text-app-muted">
                  Trusted devices: {trustRefreshRes.trustedDeviceCount} · Revoked: {trustRefreshRes.revokedDeviceCount}
                </span>
                {trustRefreshRes.manifestError && <span className="text-app-err">{trustRefreshRes.manifestError}</span>}
              </div>
            )}

            <div className="flex flex-wrap items-center gap-3 text-xs">
              {(['lan-direct', 'github-vault', 'sync-folder'] as const).map((route) => {
                const checked = syncDests.includes(route);
                return (
                  <label key={route} className="flex items-center gap-1.5 cursor-pointer text-app-text font-mono">
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={(e) => {
                        setSyncDests((prev) =>
                          e.target.checked ? [...prev, route] : prev.filter((item) => item !== route),
                        );
                      }}
                    />
                    {route}
                  </label>
                );
              })}
              <label className="flex items-center gap-1.5 cursor-pointer text-app-muted">
                <input type="checkbox" checked={syncAllowEnv} onChange={(e) => setSyncAllowEnv(e.target.checked)} />
                Allow .env inside snapshots
              </label>
              <label className="flex items-center gap-1.5 cursor-pointer text-app-muted">
                <input type="checkbox" checked={syncFreshManifest} onChange={(e) => setSyncFreshManifest(e.target.checked)} />
                Require Valid Signed Manifest Before Sync
              </label>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <input
                value={syncAcctsCSV}
                onChange={(e) => setSyncAcctsCSV(e.target.value)}
                placeholder="Allowed GitHub accounts (CSV)"
                className="input font-mono text-xs"
              />
              <input
                value={syncFoldersCSV}
                onChange={(e) => setSyncFoldersCSV(e.target.value)}
                placeholder="Allowed Sync Folders (CSV paths)"
                className="input font-mono text-xs"
              />
              <button
                type="button"
                disabled={busy === 'save-sync-policy'}
                onClick={async () => {
                  setBusy('save-sync-policy');
                  try {
                    const updated = await upsertWorkspaceSyncPolicy(activeWs.slug, {
                      allowedDestinations: syncDests,
                      allowedGitHubAccounts: syncAcctsCSV.split(',').map((s) => s.trim()).filter(Boolean),
                      allowedSyncFolders: syncFoldersCSV.split(',').map((s) => s.trim()).filter(Boolean),
                      allowProRelay: Boolean(syncPolicy?.allowProRelay),
                      allowEnvInHandoff: syncAllowEnv,
                      requireFreshManifest: syncFreshManifest,
                    });
                    setSyncPolicy(updated);
                    toast(`Saved sync destination policy v${updated.policyVersion}`, 'success');
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy('');
                  }
                }}
                className="btn-primary"
              >
                Save Sync Route Policy
              </button>
            </div>

            {syncTransfers.length > 0 && (
              <div className="space-y-1 pt-2 border-t border-app-border">
                <div className="text-[11px] font-semibold text-app-muted">
                  Recent Governed Transfer Sessions ({syncTransfers.length})
                </div>
                {syncTransfers.slice(0, 5).map((tx) => (
                  <div key={tx.id} className="px-3 py-1.5 rounded bg-app-input border border-app-border text-xs flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2 min-w-0">
                      <StatusPill
                        tone={tx.status === 'completed' ? 'ok' : tx.status === 'conflicted' ? 'warn' : 'critical'}
                        withIcon={false}
                        label={tx.status.toUpperCase()}
                      />
                      <code className="font-mono text-app-text">{tx.destination_route}</code>
                      <span className="text-app-muted truncate">{tx.snapshot_id} · {tx.confirmed_bytes}/{tx.total_bytes} B</span>
                    </div>
                    <span className="text-[11px] text-app-dim shrink-0">{tx.direction}</span>
                  </div>
                ))}
              </div>
            )}
          </div>
          )}

          {/* Activity Insights, Project Health & Safe Artifact Cleaner */}
          {govTab === 'health' && (
          <div className="surface p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <CheckCircle2 className="w-4 h-4 text-app-ok" />
                <h3 className="text-sm font-semibold text-app-text">
                  Activity Insights, Project Health &amp; Temp Cleaner
                </h3>
                {healthReport && (
                  <StatusPill
                    tone={healthReport.averageScore >= 85 ? 'ok' : healthReport.averageScore >= 60 ? 'warn' : 'critical'}
                    withIcon={false}
                    label={`avg health ${healthReport.averageScore}/100`}
                  />
                )}
              </div>
              <div className="flex items-center gap-2 flex-wrap">
                <button
                  type="button"
                  disabled={busy === 'inspect-health'}
                  onClick={async () => {
                    setBusy('inspect-health');
                    try {
                      const extra = activeRepoPath ? [activeRepoPath] : [];
                      const [rep, prev] = await Promise.all([
                        inspectWorkspaceProjectHealth(activeWs.slug, extra),
                        previewWorkspaceCleanup(activeWs.slug, extra, 0),
                      ]);
                      setHealthReport(rep);
                      setCleanPreview(prev);
                      toast(`Audited ${rep.projects.length} repo(s) (avg ${rep.averageScore}/100)`, 'info');
                    } catch (err) {
                      toast(String(err), 'error');
                    } finally {
                      setBusy('');
                    }
                  }}
                  className="btn-secondary"
                >
                  <RefreshCw className="w-3.5 h-3.5" /> Scan Health &amp; Cleaner
                </button>
                {cleanPreview && cleanPreview.artifactCount > 0 && (
                  <button
                    type="button"
                    disabled={busy === 'exec-clean'}
                    onClick={() =>
                      setConfirmAction({
                        title: `Clean ${cleanPreview.artifactCount} Temp Artifact(s)`,
                        description: `Remove ${cleanPreview.artifactCount} removable conflict/.gmshelf temp files (${(cleanPreview.totalBytes / 1024).toFixed(1)} KB)? Your source code and encrypted vaults are never touched.`,
                        confirmLabel: 'Remove Temp Artifacts',
                        onConfirm: async () => {
                          setBusy('exec-clean');
                          try {
                            const extra = activeRepoPath ? [activeRepoPath] : [];
                            const paths = cleanPreview.cleanableItems.map((i) => i.path);
                            const res = await executeWorkspaceCleanup(activeWs.slug, extra, paths);
                            toast(`Cleaned ${res.removedCount} artifact(s) (${(res.bytesReclaimed / 1024).toFixed(1)} KB)`, 'success');
                            const [nextRep, nextPrev, act] = await Promise.all([
                              inspectWorkspaceProjectHealth(activeWs.slug, extra),
                              previewWorkspaceCleanup(activeWs.slug, extra, 0),
                              getWorkspaceActivityInsights(activeWs.slug),
                            ]);
                            setHealthReport(nextRep);
                            setCleanPreview(nextPrev);
                            setActivitySummary(act);
                          } finally {
                            setBusy('');
                          }
                        },
                      })
                    }
                    className="btn-primary"
                  >
                    Clean {cleanPreview.artifactCount} Temp Artifact(s)
                  </button>
                )}
              </div>
            </div>

            {activitySummary && (
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 text-xs">
                <div className="p-2 rounded bg-app-input border border-app-border">
                  Audit events: <strong className="text-app-text">{activitySummary.totalAuditEvents}</strong>
                </div>
                <div className="p-2 rounded bg-app-input border border-app-border">
                  Transfers: <strong className="text-app-text">{activitySummary.transferCompleted}/{activitySummary.transferTotal}</strong>
                </div>
                <div className="p-2 rounded bg-app-input border border-app-border">
                  Active leases: <strong className="text-app-text">{activitySummary.activeLeases}</strong>
                </div>
                <div className="p-2 rounded bg-app-input border border-app-border">
                  Rotation due: <strong className="text-app-text">{activitySummary.vaultsNeedingRotation}</strong>
                </div>
              </div>
            )}

            {healthReport && healthReport.projects.length > 0 && (
              <div className="space-y-1.5">
                {healthReport.projects.map((p) => (
                  <div key={p.repoDir} className="px-3 py-2 rounded bg-app-input border border-app-border text-xs space-y-1">
                    <div className="flex items-center justify-between gap-2 flex-wrap">
                      <div className="flex items-center gap-2">
                        <span className="font-mono font-semibold text-app-text">{p.repoName}</span>
                        <StatusPill
                          tone={p.status === 'healthy' ? 'ok' : p.status === 'warning' ? 'warn' : 'critical'}
                          withIcon={false}
                          label={`${p.healthScore}/100`}
                        />
                        {p.accountName && <span className="text-app-muted">account: {p.accountName}</span>}
                      </div>
                      <span className="text-[11px] font-mono text-app-dim truncate">{p.repoDir}</span>
                    </div>
                    {p.issues?.length > 0 && (
                      <div className="text-[11px] text-app-warn">{p.issues.join(' · ')}</div>
                    )}
                  </div>
                ))}
              </div>
            )}

            {cleanPreview && (
              <div className="p-2.5 rounded bg-app-input border border-app-border text-[11px] text-app-muted">
                Cleaner dry-run across {cleanPreview.repoCount} repo(s): <strong className="text-app-text">{cleanPreview.artifactCount}</strong> removable conflict/.gmshelf artifact(s) ({(cleanPreview.totalBytes / 1024).toFixed(1)} KB). {cleanPreview.advisory}
              </div>
            )}

            {(activitySummary?.recentEvents?.length || 0) > 0 && (
              <div className="space-y-1 pt-2 border-t border-app-border">
                <div className="text-[11px] font-semibold text-app-muted">Recent Redacted Activity</div>
                {(activitySummary?.recentEvents || []).slice(0, 6).map((ev) => (
                  <div key={ev.id} className="px-2.5 py-1 rounded bg-app-input border border-app-border text-[11px] flex items-center justify-between gap-2">
                    <span className="truncate text-app-text">
                      <code className="font-mono text-app-muted">[{ev.category}]</code> {ev.summary}
                    </span>
                    <StatusPill tone={ev.status === 'success' || ev.status === 'completed' || ev.status === 'active' ? 'ok' : 'warn'} withIcon={false} label={ev.status} />
                  </div>
                ))}
              </div>
            )}
          </div>
          )}
        </div>
      )}

      <ConfirmModal
        open={Boolean(confirmAction)}
        onClose={() => setConfirmAction(null)}
        danger
        busy={busy === 'confirm-modal'}
        title={confirmAction?.title || ''}
        description={confirmAction?.description || ''}
        confirmLabel={confirmAction?.confirmLabel || 'Confirm'}
        onConfirm={async () => {
          if (!confirmAction) return;
          setBusy('confirm-modal');
          try {
            await confirmAction.onConfirm();
            setConfirmAction(null);
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusy('');
          }
        }}
      />
    </div>
  );
}
