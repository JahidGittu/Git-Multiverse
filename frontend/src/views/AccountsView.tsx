import { useEffect, useState } from 'react';
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  ExternalLink,
  KeyRound,
  Loader2,
  MoreHorizontal,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Star,
  Trash2,
} from 'lucide-react';
import Modal from '../components/Modal';
import ConfirmModal from '../components/ConfirmModal';
import StatusPill from '../components/StatusPill';
import AutoRulesView from './AutoRulesView';
import WorkspacesPanel from './WorkspacesPanel';
import {
  authGitHub,
  authGitLab,
  checkAccountTokenHealth,
  completeGitHubDeviceFlow,
  createAccount,
  deleteAccountCredential,
  deleteSSHKey,
  discoverSetupAccounts,
  discoverSSHKeys,
  generateSSHKey,
  importGHTokenForAccount,
  importSelectedAccounts,
  openExternalURL,
  removeAccountCompletely,
  setDefaultAccount,
  startGitHubDeviceFlow,
  buildGHRefreshCLIHint,
  buildGitHubPATPermissionURL,
  getAccountPermissionStatus,
  getGitHubScopeCatalog,
  refreshAccountPermissionsWithDeviceFlow,
  refreshAccountPermissionsWithPAT,
  startGitHubDeviceFlowWithScopes,
  storeAccountCredential,
  updateAccount,
  uploadSSHKeyToAccountGitHub,
} from '../api';
import type {
  Account,
  AccountPermissionStatus,
  DeviceCodeResponse,
  DirectoryRule,
  GitHubScopeInfo,
  Pattern,
  SetupAccountSelection,
  SSHKey,
  TokenHealthResult,
  TokenPermissionRefreshResult,
} from '../api/types';
import { useToast } from '../components/Toast';

interface AccountsViewProps {
  accounts: Account[];
  sshKeys: SSHKey[];
  rules?: DirectoryRule[];
  patterns?: Pattern[];
  hasActiveRepo?: boolean;
  activeRepoPath?: string;
  subTab?: 'profiles' | 'ssh' | 'rules' | 'workspaces' | 'oauth';
  onSubTabChange?: (tab: 'profiles' | 'ssh' | 'rules' | 'workspaces' | 'oauth') => void;
  onRefresh: () => Promise<void>;
  onSwitchAccount: (accountName: string, scope: 'local' | 'global') => Promise<void>;
}

const TOKEN_PLACEHOLDERS: Record<string, string> = {
  github: 'ghp_... or github_pat_...',
  gitlab: 'glpat-...',
  bitbucket: 'ATBB... (Bitbucket App Password / Token)',
  gitea: 'Personal Access Token from Gitea',
};

export default function AccountsView({
  accounts = [],
  sshKeys = [],
  rules = [],
  patterns = [],
  hasActiveRepo = false,
  activeRepoPath = '',
  subTab: controlledSubTab,
  onSubTabChange,
  onRefresh,
  onSwitchAccount,
}: AccountsViewProps) {
  const { toast } = useToast();
  const [localSubTab, setLocalSubTab] = useState<'profiles' | 'ssh' | 'rules' | 'workspaces'>('profiles');
  const effectiveSub: 'profiles' | 'ssh' | 'rules' | 'workspaces' = controlledSubTab
    ? controlledSubTab === 'oauth'
      ? 'profiles'
      : controlledSubTab
    : localSubTab;

  const setSubTab = (next: 'profiles' | 'ssh' | 'rules' | 'workspaces') => {
    setLocalSubTab(next);
    onSubTabChange?.(next);
  };

  // Unified Add/Edit Modal
  const [acctModalOpen, setAcctModalOpen] = useState(controlledSubTab === 'oauth');
  useEffect(() => {
    if (controlledSubTab === 'oauth') {
      setAcctModalOpen(true);
      setAddMode('pat');
    }
  }, [controlledSubTab]);
  const [addMode, setAddMode] = useState<'pat' | 'import' | 'manual'>('pat');
  const [editing, setEditing] = useState<Account | null>(null);
  const [advancedOAuthOpen, setAdvancedOAuthOpen] = useState(false);

  // Manual Form
  const [form, setForm] = useState({
    name: '',
    display_name: '',
    email: '',
    username: '',
    provider: 'github',
    instanceHost: '',
    account_type: 'personal',
    ssh_key_id: '',
    gpg_key_id: '',
    is_default: false,
    token: '',
  });

  // PAT Quick Import Form
  const [patProvider, setPatProvider] = useState<'github' | 'gitlab' | 'bitbucket' | 'gitea'>('github');
  const [patInstanceHost, setPatInstanceHost] = useState('');
  const [importPAT, setImportPAT] = useState('');

  // Pre-Import Discovery Checklist
  const [scanLoading, setScanLoading] = useState(false);
  const [discoveredRows, setDiscoveredRows] = useState<SetupAccountSelection[]>([]);

  // Optional OAuth Device Flow
  const [clientID, setClientID] = useState('');
  const [deviceResp, setDeviceResp] = useState<DeviceCodeResponse | null>(null);

  // Token Modal
  const [patAccount, setPatAccount] = useState<Account | null>(null);
  const [patToken, setPatToken] = useState('');

  // SSH Keys
  const [sshName, setSshName] = useState('id_ed25519_work');
  const [sshType, setSshType] = useState<'ed25519' | 'rsa'>('ed25519');
  const [uploadAcctByKey, setUploadAcctByKey] = useState<Record<string, string>>({});
  const [uploadingKeyId, setUploadingKeyId] = useState('');

  // Row Overflow & Confirmations
  const [openMenuId, setOpenMenuId] = useState<string | null>(null);
  const [confirmRemoveTokenAcct, setConfirmRemoveTokenAcct] = useState<Account | null>(null);
  const [confirmDeleteAccount, setConfirmDeleteAccount] = useState<Account | null>(null);
  const [confirmDeleteSSHKey, setConfirmDeleteSSHKey] = useState<SSHKey | null>(null);

  const [busyKey, setBusyKey] = useState('');
  const [tokenHealthMap, setTokenHealthMap] = useState<Record<string, TokenHealthResult>>({});
  const [checkingTokenId, setCheckingTokenId] = useState<string | null>(null);

  // GitHub Permission & Scope Manager
  const [scopeCatalog, setScopeCatalog] = useState<GitHubScopeInfo[]>([]);
  const [permStatusMap, setPermStatusMap] = useState<Record<string, AccountPermissionStatus>>({});
  const [permAccount, setPermAccount] = useState<Account | null>(null);
  const [permLoading, setPermLoading] = useState(false);
  const [permSelectedScopes, setPermSelectedScopes] = useState<string[]>([]);
  const [permSensitiveAck, setPermSensitiveAck] = useState(false);
  const [permClientID, setPermClientID] = useState('');
  const [permShowCustomClient, setPermShowCustomClient] = useState(false);
  const [permDeviceResp, setPermDeviceResp] = useState<DeviceCodeResponse | null>(null);
  const [permPAT, setPermPAT] = useState('');
  const [permPATSectionOpen, setPermPATSectionOpen] = useState(false);
  const [permGHHint, setPermGHHint] = useState('');
  const [permLastResult, setPermLastResult] = useState<TokenPermissionRefreshResult | null>(null);
  const [sshPermFixNeeded, setSshPermFixNeeded] = useState<{ accountId: string; message: string } | null>(null);

  useEffect(() => {
    let cancelled = false;
    const ghTokenAccounts = accounts.filter((a) => a.provider === 'github' && a.has_token);
    getGitHubScopeCatalog()
      .then((cat) => {
        if (!cancelled) setScopeCatalog(cat);
      })
      .catch(() => {});

    if (ghTokenAccounts.length > 0) {
      Promise.all(
        ghTokenAccounts.map((acc) =>
          getAccountPermissionStatus(acc.id, false)
            .then((st) => [acc.id, st] as const)
            .catch(() => null),
        ),
      ).then((entries) => {
        if (cancelled) return;
        setPermStatusMap((prev) => {
          const next = { ...prev };
          for (const item of entries) {
            if (item) next[item[0]] = item[1];
          }
          return next;
        });
      });
    }
    return () => {
      cancelled = true;
    };
  }, [accounts]);

  const DEFAULT_SAFE_SCOPES = ['repo', 'read:user', 'user:email', 'read:org'];

  const openPermissionsModal = async (acc: Account, presetExtraScopes: string[] = []) => {
    setOpenMenuId(null);
    setPermAccount(acc);
    setPermDeviceResp(null);
    setPermPAT('');
    setPermPATSectionOpen(false);
    setPermSensitiveAck(false);
    setPermLastResult(null);
    setPermShowCustomClient(false);

    let catalog = scopeCatalog;
    if (catalog.length === 0) {
      try {
        catalog = await getGitHubScopeCatalog();
        setScopeCatalog(catalog);
      } catch {
        // fallback handled gracefully below
      }
    }

    const baseFromCache = permStatusMap[acc.id]?.effectiveScopes || [];
    const initial = Array.from(
      new Set([
        ...(baseFromCache.length > 0 ? baseFromCache : DEFAULT_SAFE_SCOPES),
        ...presetExtraScopes,
      ]),
    );
    setPermSelectedScopes(initial);

    if (acc.has_token) {
      setPermLoading(true);
      try {
        const liveStatus = await getAccountPermissionStatus(acc.id, false);
        setPermStatusMap((prev) => ({ ...prev, [acc.id]: liveStatus }));
        const current = liveStatus.effectiveScopes || [];
        if (current.length > 0 || presetExtraScopes.length > 0) {
          setPermSelectedScopes(
            Array.from(
              new Set([
                ...(current.length > 0 ? current : DEFAULT_SAFE_SCOPES),
                ...presetExtraScopes,
              ]),
            ),
          );
        }
      } catch {
        // non-blocking
      } finally {
        setPermLoading(false);
      }
    }
  };

  useEffect(() => {
    if (!permAccount || permSelectedScopes.length === 0) {
      setPermGHHint('');
      return;
    }
    let cancelled = false;
    buildGHRefreshCLIHint(permSelectedScopes)
      .then((cmd) => {
        if (!cancelled) setPermGHHint(cmd);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [permAccount, permSelectedScopes]);

  const githubPATAccounts = accounts.filter((a) => a.provider === 'github' && a.has_token);

  const loadLocalDiscovery = async () => {
    setScanLoading(true);
    try {
      const [found] = await Promise.all([
        discoverSetupAccounts(),
        discoverSSHKeys().catch(() => []),
      ]);
      const sels: SetupAccountSelection[] = found
        .filter((a) => !a.settings?.alreadySaved)
        .map((a, idx) => ({
          name: a.name,
          displayName: a.display_name || a.name,
          username: a.username || a.name,
          email: a.email,
          provider: a.provider || 'github',
          accountType: a.account_type || 'personal',
          source: String(a.settings?.source || 'local'),
          isDefault: accounts.length === 0 && idx === 0,
          selected: true,
        }));
      setDiscoveredRows(sels);
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setScanLoading(false);
    }
  };

  const openUnifiedAdd = (initialMode: 'pat' | 'import' | 'manual' = 'pat') => {
    setEditing(null);
    setAddMode(initialMode);
    setAdvancedOAuthOpen(false);
    setForm({
      name: '',
      display_name: '',
      email: '',
      username: '',
      provider: 'github',
      instanceHost: '',
      account_type: 'personal',
      ssh_key_id: '',
      gpg_key_id: '',
      is_default: accounts.length === 0,
      token: '',
    });
    setImportPAT('');
    setPatInstanceHost('');
    setAcctModalOpen(true);
    if (initialMode === 'import') {
      void loadLocalDiscovery();
    }
  };

  const openEdit = (acc: Account) => {
    setEditing(acc);
    setForm({
      name: acc.name,
      display_name: acc.display_name || acc.name,
      email: acc.email,
      username: acc.username,
      provider: acc.provider,
      instanceHost: String(acc.settings?.instanceHost || ''),
      account_type: acc.account_type,
      ssh_key_id: acc.ssh_key_id || '',
      gpg_key_id: acc.gpg_key_id || '',
      is_default: acc.is_default,
      token: '',
    });
    setOpenMenuId(null);
    setAcctModalOpen(true);
  };

  const handlePATImport = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!importPAT.trim()) return;
    setBusyKey('pat-import');
    try {
      if (patProvider === 'github' && !patInstanceHost.trim()) {
        const res = await authGitHub(importPAT.trim());
        toast(`Imported ${res.accountsCreated} GitHub profile(s) & encrypted token`, 'success');
      } else if (patProvider === 'gitlab' && !patInstanceHost.trim()) {
        const res = await authGitLab(importPAT.trim());
        toast(`Imported ${res.accountsCreated} GitLab profile(s) & encrypted token`, 'success');
      } else {
        // Bitbucket, Gitea, or custom self-hosted Enterprise instance: drop straight to clean manual details pre-selected with token!
        setForm((prev) => ({
          ...prev,
          provider: patProvider,
          instanceHost: patInstanceHost.trim(),
          token: importPAT.trim(),
        }));
        setAddMode('manual');
        toast('Enter your profile email & username to store this encrypted token cleanly.', 'info');
        setBusyKey('');
        return;
      }
      setImportPAT('');
      setAcctModalOpen(false);
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  const handleImportChecklist = async () => {
    const selectedCount = discoveredRows.filter((r) => r.selected).length;
    if (selectedCount === 0) {
      toast('Select at least one discovered account to import.', 'warning');
      return;
    }
    setBusyKey('import-selected');
    try {
      const n = await importSelectedAccounts(discoveredRows);
      toast(`Imported ${n} account(s) & discovered local SSH keys.`, 'success');
      setAcctModalOpen(false);
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  const saveManualAccount = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusyKey('save-acct');
    try {
      const settingsObj: Record<string, unknown> = {
        displayName: form.display_name || form.name,
      };
      if (form.instanceHost.trim()) {
        settingsObj.instanceHost = form.instanceHost.trim();
      }
      if (editing) {
        await updateAccount(editing.id, {
          name: form.name,
          display_name: form.display_name || form.name,
          email: form.email,
          username: form.username,
          provider: form.provider,
          account_type: form.account_type,
          ssh_key_id: form.ssh_key_id,
          gpg_key_id: form.gpg_key_id,
          is_default: form.is_default,
        });
        toast(`Updated ${form.name}`, 'success');
      } else {
        const created = await createAccount({
          name: form.name,
          display_name: form.display_name || form.name,
          email: form.email,
          username: form.username,
          provider: form.provider,
          account_type: form.account_type,
          ssh_key_id: form.ssh_key_id || undefined,
          gpg_key_id: form.gpg_key_id || undefined,
          is_default: form.is_default,
          settings: settingsObj,
        });
        if (form.token.trim()) {
          await storeAccountCredential(created.id, form.token.trim(), 'pat');
        }
        toast(`Saved account ${created.name}`, 'success');
      }
      setAcctModalOpen(false);
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  const savePAT = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!patAccount || !patToken.trim()) return;
    setBusyKey('save-pat');
    try {
      const masked = await storeAccountCredential(patAccount.id, patToken.trim(), 'pat');
      toast(`Encrypted token saved for ${patAccount.name} (${masked})`, 'success');
      setPatAccount(null);
      setPatToken('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  const handleGenerateSSH = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusyKey('gen-ssh');
    try {
      const key = await generateSSHKey(sshName.trim(), sshType);
      toast(`Generated ${key.key_type} key ${key.name} in ~/.ssh`, 'success');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusyKey('');
    }
  };

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">Accounts &amp; Rules</h1>
          <p className="text-xs text-app-muted mt-0.5">
            Manage Git profiles, encrypted tokens, SSH keys, and folder/URL auto-switch rules.
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={() => openUnifiedAdd('import')}
            className="btn-secondary"
          >
            <Sparkles className="w-3.5 h-3.5 text-app-accent-soft" />
            Import Local Accounts
          </button>
          <button type="button" onClick={() => openUnifiedAdd('pat')} className="btn-primary">
            <Plus className="w-3.5 h-3.5" /> Add Account
          </button>
        </div>
      </div>

      {/* Clean 3 Sub-Tabs */}
      <div
        role="tablist"
        aria-label="Accounts and rules sections"
        className="inline-flex p-1 rounded-lg bg-app-surface border border-app-border"
      >
        {(
          [
            ['profiles', `Saved Accounts (${accounts.length})`],
            ['ssh', `SSH Keys (${sshKeys.length})`],
            ['rules', `Auto-Switch Rules (${rules.length + patterns.length})`],
            ['workspaces', 'Workspaces'],
          ] as const
        ).map(([id, label], idx, arr) => (
          <button
            key={id}
            role="tab"
            aria-selected={effectiveSub === id}
            type="button"
            onKeyDown={(e) => {
              if (e.key === 'ArrowRight') {
                e.preventDefault();
                setSubTab(arr[(idx + 1) % arr.length][0]);
              } else if (e.key === 'ArrowLeft') {
                e.preventDefault();
                setSubTab(arr[(idx - 1 + arr.length) % arr.length][0]);
              }
            }}
            onClick={() => setSubTab(id)}
            className={`px-3.5 py-1.5 rounded-md text-xs font-medium transition-colors ${
              effectiveSub === id
                ? 'bg-app-selected text-app-selected-text'
                : 'text-app-muted hover:text-app-text'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {/* SUB-TAB 1: SAVED ACCOUNTS */}
      {effectiveSub === 'profiles' && (
        <div className="surface divide-y divide-app-border">
          {accounts.length === 0 ? (
            <div className="p-8 text-center space-y-3">
              <p className="text-xs text-app-muted">
                No Git profiles saved yet. Import local accounts or paste an access token.
              </p>
              <div className="flex justify-center gap-2">
                <button type="button" onClick={() => openUnifiedAdd('import')} className="btn-primary">
                  Import Local Accounts
                </button>
                <button type="button" onClick={() => openUnifiedAdd('pat')} className="btn-secondary">
                  Add with Token
                </button>
              </div>
            </div>
          ) : (
            accounts.map((acc) => {
              const linkedKey = sshKeys.find((k) => k.id === acc.ssh_key_id);
              const menuOpen = openMenuId === acc.id;
              return (
                <div
                  key={acc.id}
                  className="p-4 flex flex-col md:flex-row md:items-center justify-between gap-3 relative"
                >
                  <div className="space-y-1 min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      {acc.is_default && (
                        <Star className="w-3.5 h-3.5 text-app-warn fill-current shrink-0" aria-label="Default account" />
                      )}
                      <span className="text-sm font-semibold text-app-text">{acc.name}</span>
                      <span className="pill-muted">{acc.provider}</span>
                      <StatusPill
                        tone={acc.account_type === 'work' ? 'info' : 'muted'}
                        withIcon={false}
                        label={acc.account_type === 'work' ? 'WORK' : acc.account_type === 'shared' ? 'SHARED' : 'PERSONAL'}
                      />
                      {acc.has_token && (acc.ssh_ready || linkedKey) ? (
                        <StatusPill tone="ok" label={`Token + SSH (${acc.ssh_key_name || linkedKey?.name || 'key'})`} />
                      ) : acc.has_token ? (
                        <StatusPill tone="ok" label="Token Saved" />
                      ) : acc.ssh_ready || linkedKey ? (
                        <StatusPill tone="ok" label={`SSH Ready (${acc.ssh_key_name || linkedKey?.name || 'key'})`} />
                      ) : acc.auth_summary === 'gh CLI Ready' ? (
                        <StatusPill tone="info" label="gh CLI Ready" />
                      ) : (
                        <StatusPill tone="muted" withIcon={false} label="Add PAT or SSH" />
                      )}
                      {tokenHealthMap[acc.id] && (
                        <StatusPill
                          tone={tokenHealthMap[acc.id].valid ? 'ok' : 'critical'}
                          label={tokenHealthMap[acc.id].message}
                        />
                      )}
                      {acc.provider === 'github' && permStatusMap[acc.id] && (
                        permStatusMap[acc.id].fineGrained ? (
                          <span className="pill-muted">Fine-grained PAT</span>
                        ) : permStatusMap[acc.id].effectiveScopes.length > 0 ? (
                          <span
                            className={`pill-muted font-mono ${
                              permStatusMap[acc.id].sensitiveGranted?.length ? 'border-app-warn/40 text-app-warn' : ''
                            }`}
                            title={`Scopes (${permStatusMap[acc.id].liveChecked ? 'live verified' : 'cached'}): ${permStatusMap[acc.id].effectiveScopes.join(', ')}`}
                          >
                            Scopes: {permStatusMap[acc.id].effectiveScopes.join(', ')}
                          </span>
                        ) : null
                      )}
                    </div>
                    <div className="text-xs font-mono text-app-muted truncate">
                      {acc.display_name || acc.username} &lt;{acc.email}&gt; · @{acc.username}
                      {acc.gpg_key_id ? ` · GPG: ${acc.gpg_key_id}` : ''}
                    </div>
                  </div>

                  {/* Clean Max-2 Actions + Overflow Menu (no 7-button row spam!) */}
                  <div className="flex items-center gap-2 shrink-0">
                    <button
                      type="button"
                      onClick={() => onSwitchAccount(acc.name, hasActiveRepo ? 'local' : 'global')}
                      className="btn-secondary py-1.5"
                    >
                      {hasActiveRepo ? 'Use in Active Repo' : 'Set Global Fallback'}
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setPatAccount(acc);
                        setPatToken('');
                      }}
                      className="btn-secondary py-1.5"
                    >
                      <KeyRound className="w-3.5 h-3.5 text-app-ok" />
                      {acc.has_token ? 'Token' : 'Add Token'}
                    </button>

                    <div className="relative">
                      <button
                        type="button"
                        aria-label={`More actions for ${acc.name}`}
                        aria-expanded={menuOpen}
                        onClick={() => setOpenMenuId((cur) => (cur === acc.id ? null : acc.id))}
                        className="btn-ghost px-2 py-1.5 border border-app-border"
                      >
                        <MoreHorizontal className="w-4 h-4" />
                      </button>

                      {menuOpen && (
                        <div className="absolute right-0 top-9 z-40 w-48 bg-app-surface border border-app-border-strong rounded-lg shadow-xl py-1 text-xs">
                          <button
                            type="button"
                            onClick={() => {
                              setOpenMenuId(null);
                              void onSwitchAccount(acc.name, 'global');
                            }}
                            className="w-full px-3 py-1.5 text-left text-app-text hover:bg-app-hover"
                          >
                            Set Global Fallback
                          </button>
                          {!acc.is_default && (
                            <button
                              type="button"
                              onClick={async () => {
                                setOpenMenuId(null);
                                try {
                                  await setDefaultAccount(acc.id);
                                  await onRefresh();
                                  toast(`${acc.name} is now your default account`, 'success');
                                } catch (err) {
                                  toast(String(err), 'error');
                                }
                              }}
                              className="w-full px-3 py-1.5 text-left text-app-text hover:bg-app-hover"
                            >
                              Make App Default
                            </button>
                          )}
                          {acc.provider === 'github' && (
                            <button
                              type="button"
                              onClick={() => void openPermissionsModal(acc)}
                              className="w-full px-3 py-1.5 text-left text-app-accent-soft hover:bg-app-hover font-medium"
                            >
                              Permissions &amp; Scopes...
                            </button>
                          )}
                          {acc.has_token && (
                            <button
                              type="button"
                              disabled={checkingTokenId === acc.id}
                              onClick={async () => {
                                setOpenMenuId(null);
                                setCheckingTokenId(acc.id);
                                try {
                                  const [res, permRes] = await Promise.all([
                                    checkAccountTokenHealth(acc.id),
                                    acc.provider === 'github'
                                      ? getAccountPermissionStatus(acc.id, true).catch(() => null)
                                      : Promise.resolve(null),
                                  ]);
                                  setTokenHealthMap((prev) => ({ ...prev, [acc.id]: res }));
                                  if (permRes) {
                                    setPermStatusMap((prev) => ({ ...prev, [acc.id]: permRes }));
                                  }
                                  toast(res.message, res.valid ? 'success' : 'warning');
                                } catch (err) {
                                  toast(String(err), 'error');
                                } finally {
                                  setCheckingTokenId(null);
                                }
                              }}
                              className="w-full px-3 py-1.5 text-left text-app-text hover:bg-app-hover"
                            >
                              Verify Token Live
                            </button>
                          )}
                          {acc.has_token && (
                            <button
                              type="button"
                              onClick={() => {
                                setOpenMenuId(null);
                                setConfirmRemoveTokenAcct(acc);
                              }}
                              className="w-full px-3 py-1.5 text-left text-app-warn hover:bg-app-hover"
                            >
                              Remove Token...
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => openEdit(acc)}
                            className="w-full px-3 py-1.5 text-left text-app-text hover:bg-app-hover"
                          >
                            Edit Profile &amp; Keys...
                          </button>
                          <div className="my-1 border-t border-app-border" />
                          <button
                            type="button"
                            onClick={() => {
                              setOpenMenuId(null);
                              setConfirmDeleteAccount(acc);
                            }}
                            className="w-full px-3 py-1.5 text-left text-app-err hover:bg-app-hover"
                          >
                            Remove Account...
                          </button>
                        </div>
                      )}
                    </div>
                  </div>
                </div>
              );
            })
          )}
        </div>
      )}

      {/* SUB-TAB 2: SSH KEYS */}
      {effectiveSub === 'ssh' && (
        <div className="space-y-4">
          <form onSubmit={handleGenerateSSH} className="surface p-4 flex flex-wrap items-end gap-3">
            <div className="flex-1 min-w-[200px]">
              <label className="field-label">New SSH Key Name (~/.ssh/)</label>
              <input required value={sshName} onChange={(e) => setSshName(e.target.value)} className="input font-mono" />
            </div>
            <div className="w-48">
              <label htmlFor="ssh-key-type" className="field-label">Key Type</label>
              <select
                id="ssh-key-type"
                value={sshType}
                onChange={(e) => setSshType(e.target.value as 'ed25519' | 'rsa')}
                className="select"
              >
                <option value="ed25519">Ed25519 (Recommended)</option>
                <option value="rsa">RSA 4096</option>
              </select>
            </div>
            <button type="submit" disabled={busyKey === 'gen-ssh'} className="btn-primary">
              {busyKey === 'gen-ssh' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Create SSH Key
            </button>
            <button
              type="button"
              disabled={busyKey === 'scan-ssh'}
              onClick={async () => {
                setBusyKey('scan-ssh');
                try {
                  const list = await discoverSSHKeys();
                  toast(`Found ${list.length} public key(s) in ~/.ssh`, 'info');
                  await onRefresh();
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusyKey('');
                }
              }}
              className="btn-secondary"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${busyKey === 'scan-ssh' ? 'animate-spin' : ''}`} />
              Find Existing Keys
            </button>
          </form>

          <div className="surface divide-y divide-app-border">
            {sshKeys.length === 0 ? (
              <div className="p-8 text-center text-xs text-app-muted">No SSH keys registered yet.</div>
            ) : (
              sshKeys.map((k) => {
                const targetAcct = uploadAcctByKey[k.id] || githubPATAccounts[0]?.id || '';
                const isUploading = uploadingKeyId === k.id;
                return (
                  <div key={k.id} className="p-4 flex flex-col md:flex-row md:items-center justify-between gap-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-xs font-mono font-semibold text-app-text truncate">{k.name}</span>
                        <span className="pill-accent">{k.key_type}</span>
                      </div>
                      <div className="text-xs font-mono text-app-dim truncate mt-0.5">{k.fingerprint}</div>
                    </div>
                    <div className="flex items-center gap-2 shrink-0 flex-wrap">
                      {githubPATAccounts.length > 0 && (
                        <div className="flex items-center gap-1.5">
                          {githubPATAccounts.length > 1 && (
                            <select
                              aria-label={`GitHub account for uploading ${k.name}`}
                              value={targetAcct}
                              onChange={(e) =>
                                setUploadAcctByKey((prev) => ({ ...prev, [k.id]: e.target.value }))
                              }
                              className="select !w-36 py-1 text-xs shrink-0"
                            >
                              {githubPATAccounts.map((ga) => (
                                <option key={ga.id} value={ga.id}>
                                  {ga.name}
                                </option>
                              ))}
                            </select>
                          )}
                          <button
                            type="button"
                            disabled={isUploading}
                            onClick={async () => {
                              if (!targetAcct) return;
                              setUploadingKeyId(k.id);
                              try {
                                await uploadSSHKeyToAccountGitHub(targetAcct, k.id);
                                toast(`Uploaded '${k.name}' public key to GitHub`, 'success');
                              } catch (err) {
                                const msg = String(err);
                                toast(msg, 'error');
                                const targetId = uploadAcctByKey[k.id] || githubPATAccounts[0]?.id || '';
                                if (targetId && (msg.includes('403') || msg.includes('404') || msg.includes('admin:public_key') || msg.includes('Resource not accessible'))) {
                                  setSshPermFixNeeded({ accountId: targetId, message: msg });
                                }
                              } finally {
                                setUploadingKeyId('');
                              }
                            }}
                            className="btn-secondary py-1.5"
                            title="GitHub API auto-upload (use Copy Public Key for GitLab/Bitbucket/Gitea)"
                          >
                            {isUploading && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                            {isUploading ? 'Uploading...' : 'Upload to GitHub'}
                          </button>
                        </div>
                      )}
                      <button
                        type="button"
                        onClick={async () => {
                          try {
                            await navigator.clipboard.writeText(k.public_key);
                            toast('Public key copied — paste in GitHub, GitLab, Bitbucket, or Gitea SSH settings.', 'success');
                          } catch (err) {
                            toast(String(err), 'error');
                          }
                        }}
                        className="btn-secondary py-1.5"
                      >
                        <Copy className="w-3.5 h-3.5" /> Copy Public Key
                      </button>
                      <button
                        type="button"
                        aria-label={`Delete SSH key ${k.name}`}
                        onClick={() => setConfirmDeleteSSHKey(k)}
                        className="btn-ghost text-app-err hover:bg-app-err/10"
                        title="Delete SSH key"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })
            )}
          </div>
          {sshPermFixNeeded && (
            <div className="p-3 rounded-lg bg-app-warn/10 border border-app-warn/30 flex flex-col sm:flex-row sm:items-center justify-between gap-2 text-xs">
              <div className="space-y-0.5 min-w-0">
                <div className="font-semibold text-app-warn">
                  GitHub token may need <code className="font-mono">admin:public_key</code> permission
                </div>
                <div className="text-app-muted truncate">{sshPermFixNeeded.message}</div>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={() => {
                    const target = accounts.find((a) => a.id === sshPermFixNeeded.accountId);
                    if (target) {
                      setSshPermFixNeeded(null);
                      void openPermissionsModal(target, ['admin:public_key']);
                    }
                  }}
                  className="btn-primary py-1"
                >
                  Grant admin:public_key...
                </button>
                <button type="button" onClick={() => setSshPermFixNeeded(null)} className="btn-ghost py-1">
                  Dismiss
                </button>
              </div>
            </div>
          )}
        </div>
      )}

      {/* SUB-TAB 3: AUTO-SWITCH RULES (Merged Cleanly!) */}
      {effectiveSub === 'rules' && (
        <AutoRulesView
          embedded
          accounts={accounts}
          rules={rules}
          patterns={patterns}
          onRefresh={onRefresh}
          onNavigateAccounts={() => setSubTab('profiles')}
        />
      )}

      {/* SUB-TAB 4: WORKSPACES (CIRCLES) & STAGE 2 GOVERNANCE */}
      {effectiveSub === 'workspaces' && (
        <WorkspacesPanel accounts={accounts} activeRepoPath={activeRepoPath} />
      )}

      {/* UNIFIED ADD / EDIT ACCOUNT MODAL */}
      <Modal
        open={acctModalOpen}
        onClose={() => setAcctModalOpen(false)}
        title={editing ? `Edit Account: ${editing.name}` : 'Add or Import Git Account'}
        width="max-w-xl"
      >
        {!editing && (
          <div className="space-y-4">
            <div className="grid grid-cols-3 gap-1 p-1 rounded-lg bg-app-input border border-app-border text-xs">
              {(
                [
                  ['pat', 'Paste Token (PAT)'],
                  ['import', 'Import Local Accounts'],
                  ['manual', 'Manual / SSH-Only'],
                ] as const
              ).map(([m, label]) => (
                <button
                  key={m}
                  type="button"
                  onClick={() => {
                    setAddMode(m);
                    if (m === 'import' && discoveredRows.length === 0) {
                      void loadLocalDiscovery();
                    }
                  }}
                  className={`py-1.5 px-2 rounded font-medium transition-colors ${
                    addMode === m
                      ? 'bg-app-surface text-app-text shadow-sm'
                      : 'text-app-muted hover:text-app-text'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            {addMode === 'pat' && (
              <form onSubmit={handlePATImport} className="space-y-3.5">
                <p className="text-xs text-app-muted leading-relaxed">
                  Encrypted locally in your device vault using AES-256-GCM (<code className="font-mono">.master_key</code>). Never uploaded to third-party servers.
                </p>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="field-label">Git Platform</label>
                    <select
                      value={patProvider}
                      onChange={(e) => setPatProvider(e.target.value as typeof patProvider)}
                      className="select"
                    >
                      <option value="github">GitHub</option>
                      <option value="gitlab">GitLab</option>
                      <option value="bitbucket">Bitbucket</option>
                      <option value="gitea">Gitea / Self-Hosted</option>
                    </select>
                  </div>
                  <div>
                    <label className="field-label">Enterprise / Custom Host (Optional)</label>
                    <input
                      value={patInstanceHost}
                      onChange={(e) => setPatInstanceHost(e.target.value)}
                      placeholder="github.com or git.company.com"
                      className="input font-mono"
                    />
                  </div>
                </div>
                <div>
                  <label className="field-label">Personal Access Token (PAT)</label>
                  <input
                    required
                    type="password"
                    value={importPAT}
                    onChange={(e) => setImportPAT(e.target.value)}
                    placeholder={TOKEN_PLACEHOLDERS[patProvider] || 'Paste access token...'}
                    className="input font-mono"
                  />
                </div>
                <div className="flex items-center justify-between gap-2 pt-1">
                  <button
                    type="button"
                    onClick={() => setAdvancedOAuthOpen((v) => !v)}
                    className="btn-ghost text-xs px-1"
                  >
                    {advancedOAuthOpen ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                    Advanced Browser OAuth (Client ID)
                  </button>
                  <button type="submit" disabled={busyKey === 'pat-import'} className="btn-primary">
                    {busyKey === 'pat-import' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    {patProvider === 'github' || patProvider === 'gitlab' ? 'Import Account & Save Token' : 'Continue with Profile'}
                  </button>
                </div>

                {advancedOAuthOpen && (
                  <div className="p-3 rounded-md bg-app-input border border-app-border space-y-2.5 text-xs">
                    <div className="text-app-muted">
                      Requires your own GitHub OAuth App Client ID (<code className="font-mono">Ov23li...</code>). Most developers prefer pasting a Personal Access Token above.
                    </div>
                    <div className="flex gap-2">
                      <input
                        value={clientID}
                        onChange={(e) => setClientID(e.target.value)}
                        placeholder="Ov23li..."
                        className="input font-mono flex-1"
                      />
                      <button
                        type="button"
                        disabled={busyKey === 'oauth-start'}
                        onClick={async () => {
                          if (!clientID.trim()) {
                            toast('Enter your GitHub OAuth App Client ID', 'warning');
                            return;
                          }
                          setBusyKey('oauth-start');
                          try {
                            const res = await startGitHubDeviceFlow(clientID.trim());
                            setDeviceResp(res);
                          } catch (err) {
                            toast(String(err), 'error');
                          } finally {
                            setBusyKey('');
                          }
                        }}
                        className="btn-secondary shrink-0"
                      >
                        Start Device Flow
                      </button>
                    </div>
                    {deviceResp && (
                      <div className="flex items-center justify-between gap-2 pt-1">
                        <span className="font-mono font-bold text-app-accent-soft text-sm">{deviceResp.user_code}</span>
                        <div className="flex gap-2">
                          <button
                            type="button"
                            onClick={() => openExternalURL(deviceResp.verification_uri).catch(() => {})}
                            className="btn-secondary py-1"
                          >
                            <ExternalLink className="w-3 h-3" /> Open GitHub
                          </button>
                          <button
                            type="button"
                            onClick={async () => {
                              setBusyKey('oauth-done');
                              try {
                                const res = await completeGitHubDeviceFlow(clientID.trim(), deviceResp);
                                toast(`Imported ${res.accountsCreated} profile(s)`, 'success');
                                setDeviceResp(null);
                                setAcctModalOpen(false);
                                await onRefresh();
                              } catch (err) {
                                toast(String(err), 'error');
                              } finally {
                                setBusyKey('');
                              }
                            }}
                            className="btn-primary py-1"
                          >
                            Complete Sign-In
                          </button>
                        </div>
                      </div>
                    )}
                  </div>
                )}
              </form>
            )}

            {addMode === 'import' && (
              <div className="space-y-3 text-xs">
                <div className="flex items-center justify-between">
                  <span className="text-app-muted">
                    Preview identities discovered from local Git config, GitHub CLI (<code className="font-mono">gh</code>), OS credentials &amp; SSH keys:
                  </span>
                  <button
                    type="button"
                    onClick={loadLocalDiscovery}
                    disabled={scanLoading}
                    className="btn-ghost py-1 shrink-0"
                  >
                    <RefreshCw className={`w-3.5 h-3.5 ${scanLoading ? 'animate-spin' : ''}`} /> Rescan
                  </button>
                </div>

                <div className="surface divide-y divide-app-border max-h-56 overflow-y-auto">
                  {scanLoading ? (
                    <div className="p-6 text-center text-app-muted">Scanning local config sources...</div>
                  ) : discoveredRows.length === 0 ? (
                    <div className="p-6 text-center text-app-dim">
                      No new local identities found (existing profiles are already in your vault).
                    </div>
                  ) : (
                    discoveredRows.map((row, idx) => (
                      <label
                        key={`${row.email}-${idx}`}
                        className="px-3.5 py-2.5 flex items-center justify-between gap-2 hover:bg-app-hover/40 cursor-pointer"
                      >
                        <div className="flex items-center gap-2.5 min-w-0">
                          <input
                            type="checkbox"
                            checked={row.selected}
                            onChange={(e) => {
                              const next = [...discoveredRows];
                              next[idx] = { ...next[idx], selected: e.target.checked };
                              setDiscoveredRows(next);
                            }}
                          />
                          <div className="min-w-0">
                            <div className="font-medium text-app-text truncate">
                              {row.name} ({row.displayName})
                            </div>
                            <div className="font-mono text-[11px] text-app-muted truncate">{row.email}</div>
                          </div>
                        </div>
                        <span className="pill-muted shrink-0">{row.source || 'local'}</span>
                      </label>
                    ))
                  )}
                </div>

                <div className="flex justify-end gap-2 pt-1">
                  <button type="button" onClick={() => setAcctModalOpen(false)} className="btn-secondary">
                    Cancel
                  </button>
                  <button
                    type="button"
                    disabled={busyKey === 'import-selected' || discoveredRows.filter((r) => r.selected).length === 0}
                    onClick={handleImportChecklist}
                    className="btn-primary"
                  >
                    {busyKey === 'import-selected' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    Import Selected ({discoveredRows.filter((r) => r.selected).length}) &amp; Scan SSH
                  </button>
                </div>
              </div>
            )}
          </div>
        )}

        {(editing || addMode === 'manual') && (
          <form onSubmit={saveManualAccount} className="space-y-3">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="field-label">Account Label *</label>
                <input
                  required
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder="WorkProfile"
                  className="input"
                />
              </div>
              <div>
                <label className="field-label">Commit Author Name</label>
                <input
                  value={form.display_name}
                  onChange={(e) => setForm({ ...form, display_name: e.target.value })}
                  placeholder="Jahid Hossen"
                  className="input"
                />
              </div>
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="field-label">Commit Email *</label>
                <input
                  required
                  type="email"
                  value={form.email}
                  onChange={(e) => setForm({ ...form, email: e.target.value })}
                  placeholder="dev@company.com"
                  className="input"
                />
              </div>
              <div>
                <label className="field-label">Username *</label>
                <input
                  required
                  value={form.username}
                  onChange={(e) => setForm({ ...form, username: e.target.value })}
                  placeholder="username"
                  className="input"
                />
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div>
                <label className="field-label">Platform</label>
                <select
                  value={form.provider}
                  onChange={(e) => setForm({ ...form, provider: e.target.value })}
                  className="select"
                >
                  <option value="github">GitHub</option>
                  <option value="gitlab">GitLab</option>
                  <option value="bitbucket">Bitbucket</option>
                  <option value="gitea">Gitea / Self-Hosted</option>
                </select>
              </div>
              <div>
                <label className="field-label">Instance Host</label>
                <input
                  value={form.instanceHost}
                  onChange={(e) => setForm({ ...form, instanceHost: e.target.value })}
                  placeholder="Optional (e.g. git.corp)"
                  className="input font-mono"
                />
              </div>
              <div>
                <label className="field-label">Purpose</label>
                <select
                  value={form.account_type}
                  onChange={(e) => setForm({ ...form, account_type: e.target.value })}
                  className="select"
                >
                  <option value="personal">Personal</option>
                  <option value="work">Work / Client</option>
                  <option value="shared">Shared</option>
                </select>
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className="field-label">SSH Key (Optional)</label>
                <select
                  value={form.ssh_key_id}
                  onChange={(e) => setForm({ ...form, ssh_key_id: e.target.value })}
                  className="select font-mono"
                >
                  <option value="">None (Use HTTPS / Default)</option>
                  {sshKeys.map((k) => (
                    <option key={k.id} value={k.id}>
                      {k.name} ({k.key_type})
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label className="field-label">GPG Signing Key ID (Optional)</label>
                <input
                  value={form.gpg_key_id}
                  onChange={(e) => setForm({ ...form, gpg_key_id: e.target.value })}
                  placeholder="e.g. 3AA5C34371567BD2"
                  className="input font-mono"
                />
              </div>
            </div>
            {!editing && (
              <div>
                <label className="field-label">Access Token (Optional — encrypted on this PC)</label>
                <input
                  type="password"
                  value={form.token}
                  onChange={(e) => setForm({ ...form, token: e.target.value })}
                  placeholder={TOKEN_PLACEHOLDERS[form.provider] || 'Access token...'}
                  className="input font-mono"
                />
              </div>
            )}
            <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer">
              <input
                type="checkbox"
                checked={form.is_default}
                onChange={(e) => setForm({ ...form, is_default: e.target.checked })}
              />
              <span>Set as app default account</span>
            </label>
            <div className="flex justify-end gap-2 pt-2 border-t border-app-border">
              <button type="button" onClick={() => setAcctModalOpen(false)} className="btn-secondary">
                Cancel
              </button>
              <button type="submit" disabled={busyKey === 'save-acct'} className="btn-primary">
                {busyKey === 'save-acct' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                {editing ? 'Save Changes' : 'Save Account'}
              </button>
            </div>
          </form>
        )}
      </Modal>

      {/* Modal: Save Token */}
      <Modal
        open={Boolean(patAccount)}
        onClose={() => setPatAccount(null)}
        title={`Save Access Token: ${patAccount?.name || ''}`}
      >
        <form onSubmit={savePAT} className="space-y-4">
          <p className="text-xs text-app-muted">
            Encrypted in your local device vault (AES-256-GCM) and returned automatically on <code className="font-mono">git push</code>.
          </p>
          {patAccount?.provider === 'github' && (
            <div className="p-2.5 rounded-md bg-app-input border border-app-border flex items-center justify-between gap-2">
              <span className="text-xs text-app-muted">
                Pull active token from GitHub CLI (<code className="font-mono">gh</code>):
              </span>
              <button
                type="button"
                disabled={busyKey === 'gh-cli'}
                onClick={async () => {
                  if (!patAccount) return;
                  setBusyKey('gh-cli');
                  try {
                    const info = await importGHTokenForAccount(patAccount.id);
                    toast(`Imported GitHub CLI token (${info.masked}) for ${patAccount.name}`, 'success');
                    setPatAccount(null);
                    await onRefresh();
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusyKey('');
                  }
                }}
                className="btn-secondary py-1 shrink-0"
              >
                Import from gh CLI
              </button>
            </div>
          )}
          <div>
            <label className="field-label">Access Token</label>
            <input
              required
              type="password"
              value={patToken}
              onChange={(e) => setPatToken(e.target.value)}
              placeholder={TOKEN_PLACEHOLDERS[patAccount?.provider || 'github'] || 'Paste token...'}
              className="input font-mono"
            />
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setPatAccount(null)} className="btn-secondary">
              Cancel
            </button>
            <button type="submit" disabled={busyKey === 'save-pat'} className="btn-primary">
              {busyKey === 'save-pat' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              Save Token
            </button>
          </div>
        </form>
      </Modal>

      {/* Modal: GitHub Permission & Scope Manager */}
      <Modal
        open={Boolean(permAccount)}
        onClose={() => {
          setPermAccount(null);
          setPermDeviceResp(null);
        }}
        title={`GitHub Permissions & Scopes: ${permAccount?.name || ''}`}
        width="max-w-2xl"
      >
        {permAccount && (() => {
          const st = permStatusMap[permAccount.id];
          const currentScopes = st?.effectiveScopes || [];
          const addedScopes = permSelectedScopes.filter((s) => !currentScopes.includes(s));
          const sensitiveSelected = scopeCatalog.filter((item) => item.sensitive && permSelectedScopes.includes(item.scope));
          const needsSensitiveAck = sensitiveSelected.some((item) => !currentScopes.includes(item.scope)) && !permSensitiveAck;

          const toggleScope = (scope: string) => {
            setPermSelectedScopes((prev) =>
              prev.includes(scope) ? prev.filter((s) => s !== scope) : [...prev, scope],
            );
            setPermSensitiveAck(false);
          };

          return (
            <div className="space-y-4 text-xs">
              {/* Current status header */}
              <div className="p-3 rounded-lg bg-app-input border border-app-border space-y-2">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <div className="space-y-0.5">
                    <div className="font-semibold text-app-text">
                      {permAccount.name} <span className="font-mono text-app-muted">@{permAccount.username}</span>
                    </div>
                    <div className="text-app-muted">
                      {permLoading
                        ? 'Checking stored token status...'
                        : st?.message || (permAccount.has_token ? 'Token encrypted in vault' : 'No token saved yet')}
                    </div>
                  </div>
                  {permAccount.has_token && (
                    <button
                      type="button"
                      disabled={permLoading}
                      onClick={async () => {
                        setPermLoading(true);
                        try {
                          const fresh = await getAccountPermissionStatus(permAccount.id, true);
                          setPermStatusMap((prev) => ({ ...prev, [permAccount.id]: fresh }));
                          if (fresh.effectiveScopes?.length) {
                            setPermSelectedScopes((prev) => Array.from(new Set([...fresh.effectiveScopes, ...prev.filter((s) => !DEFAULT_SAFE_SCOPES.includes(s))])));
                          }
                          toast(fresh.message, fresh.valid ? 'success' : 'warning');
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setPermLoading(false);
                        }
                      }}
                      className="btn-secondary py-1 shrink-0"
                    >
                      {permLoading && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                      Verify Live on GitHub
                    </button>
                  )}
                </div>
                {st?.hasToken && !st.usernameMatch && st.authenticatedAs && (
                  <div className="p-2 rounded bg-app-err/10 border border-app-err/30 text-app-err">
                    Mismatch: saved token currently authenticates as <code className="font-mono">@{st.authenticatedAs}</code> instead of <code className="font-mono">@{permAccount.username}</code>.
                  </div>
                )}
                {st?.effectiveScopes?.length ? (
                  <div className="flex flex-wrap gap-1.5 pt-0.5">
                    <span className="text-app-muted mr-1">Currently granted:</span>
                    {st.effectiveScopes.map((s) => (
                      <span key={s} className="pill-muted font-mono">
                        {s}
                      </span>
                    ))}
                  </div>
                ) : null}
              </div>

              {/* Scope checklist */}
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <span className="font-semibold text-app-text">Choose Permissions to Request</span>
                  <button
                    type="button"
                    onClick={() => {
                      setPermSelectedScopes(DEFAULT_SAFE_SCOPES);
                      setPermSensitiveAck(false);
                    }}
                    className="btn-ghost py-0.5 px-1.5 text-[11px]"
                  >
                    Reset to Safe Defaults
                  </button>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  {scopeCatalog.map((item) => {
                    const checked = permSelectedScopes.includes(item.scope);
                    const alreadyHas = currentScopes.includes(item.scope);
                    return (
                      <label
                        key={item.scope}
                        className={`flex items-start gap-2.5 p-2.5 rounded-lg border cursor-pointer transition-colors ${
                          item.sensitive && checked
                            ? 'bg-app-warn/10 border-app-warn/40'
                            : checked
                            ? 'bg-app-accent/10 border-app-accent/40'
                            : 'bg-app-surface border-app-border hover:border-app-border-strong'
                        }`}
                      >
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleScope(item.scope)}
                          className="mt-0.5 accent-[var(--color-app-accent)]"
                        />
                        <div className="space-y-0.5 min-w-0 flex-1">
                          <div className="flex items-center gap-1.5 flex-wrap">
                            <code className="font-mono font-semibold text-app-text">{item.scope}</code>
                            {alreadyHas && <span className="pill-ok text-[10px] py-0">Active</span>}
                            {item.sensitive && <span className="pill-warn text-[10px] py-0">Opt-in</span>}
                          </div>
                          <div className="text-[11px] text-app-muted leading-snug">{item.description}</div>
                        </div>
                      </label>
                    );
                  })}
                </div>
              </div>

              {/* Delta + Sensitive Confirmation */}
              {addedScopes.length > 0 && (
                <div className="p-2.5 rounded-md bg-app-surface border border-app-border flex flex-wrap items-center gap-1.5">
                  <span className="text-app-muted">Adding:</span>
                  {addedScopes.map((s) => (
                    <span key={s} className="pill-info font-mono">
                      +{s}
                    </span>
                  ))}
                </div>
              )}

              {sensitiveSelected.some((item) => !currentScopes.includes(item.scope)) && (
                <label className="flex items-start gap-2 p-2.5 rounded-md bg-app-warn/10 border border-app-warn/30 text-app-warn cursor-pointer">
                  <input
                    type="checkbox"
                    checked={permSensitiveAck}
                    onChange={(e) => setPermSensitiveAck(e.target.checked)}
                    className="mt-0.5"
                  />
                  <span>
                    I understand granting <code className="font-mono font-semibold">{sensitiveSelected.map((s) => s.scope).join(', ')}</code> permits destructive GitHub repository actions for <code className="font-mono">@{permAccount.username}</code>.
                  </span>
                </label>
              )}

              {/* Primary Path: Native Browser OAuth Device Flow */}
              <div className="p-3 rounded-lg bg-app-surface border border-app-border space-y-2.5">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <div>
                    <div className="font-semibold text-app-text">Authorize via Browser (GitHub OAuth)</div>
                    <div className="text-[11px] text-app-muted">
                      Ensure your browser is signed into GitHub as <code className="font-mono">@{permAccount.username}</code> — wrong accounts are blocked safely before saving.
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={busyKey === 'perm-oauth-start' || permSelectedScopes.length === 0 || needsSensitiveAck}
                    onClick={async () => {
                      setBusyKey('perm-oauth-start');
                      try {
                        const resp = await startGitHubDeviceFlowWithScopes(permClientID.trim(), permSelectedScopes);
                        setPermDeviceResp(resp);
                        toast(`Browser opened — enter code ${resp.user_code} as @${permAccount.username}`, 'info');
                        setTimeout(() => {
                          document.getElementById('perm-device-code-card')?.scrollIntoView({
                            behavior: 'smooth',
                            block: 'nearest',
                          });
                        }, 60);
                      } catch (err) {
                        toast(String(err), 'error');
                      } finally {
                        setBusyKey('');
                      }
                    }}
                    className="btn-primary shrink-0"
                  >
                    {busyKey === 'perm-oauth-start' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                    Authorize in Browser
                  </button>
                </div>

                {permDeviceResp && (
                  <div
                    id="perm-device-code-card"
                    className="p-2.5 rounded-md bg-app-input border border-app-border space-y-2"
                  >
                    <div className="flex items-center justify-between gap-2 flex-wrap">
                      <div>
                        <div className="text-[11px] text-app-muted">One-time verification code:</div>
                        <div className="font-mono font-bold text-base text-app-accent-soft tracking-wider">{permDeviceResp.user_code}</div>
                      </div>
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          onClick={async () => {
                            try {
                              await navigator.clipboard.writeText(permDeviceResp.user_code);
                              toast('Verification code copied', 'success');
                            } catch {
                              // ignore clipboard error
                            }
                          }}
                          className="btn-secondary py-1"
                        >
                          <Copy className="w-3 h-3" /> Copy Code
                        </button>
                        <button
                          type="button"
                          onClick={() => openExternalURL(permDeviceResp.verification_uri).catch(() => {})}
                          className="btn-secondary py-1"
                        >
                          Open GitHub
                        </button>
                        <button
                          type="button"
                          disabled={busyKey === 'perm-oauth-finish'}
                          onClick={async () => {
                            setBusyKey('perm-oauth-finish');
                            try {
                              const res = await refreshAccountPermissionsWithDeviceFlow(
                                permAccount.id,
                                permClientID.trim(),
                                permSelectedScopes,
                                permDeviceResp,
                              );
                              setPermLastResult(res);
                              setPermDeviceResp(null);
                              toast(res.message, 'success');
                              const refreshedStatus = await getAccountPermissionStatus(permAccount.id, false).catch(() => null);
                              if (refreshedStatus) {
                                setPermStatusMap((prev) => ({ ...prev, [permAccount.id]: refreshedStatus }));
                              }
                              await onRefresh();
                            } catch (err) {
                              toast(String(err), 'error');
                            } finally {
                              setBusyKey('');
                            }
                          }}
                          className="btn-primary py-1"
                        >
                          {busyKey === 'perm-oauth-finish' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                          I Approved It — Save Token
                        </button>
                      </div>
                    </div>
                  </div>
                )}

                <div>
                  <button
                    type="button"
                    onClick={() => setPermShowCustomClient((v) => !v)}
                    className="btn-ghost px-0 py-0 text-[11px] text-app-muted"
                  >
                    {permShowCustomClient ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                    Optional Custom OAuth Client ID
                  </button>
                  {permShowCustomClient && (
                    <input
                      value={permClientID}
                      onChange={(e) => setPermClientID(e.target.value)}
                      placeholder="Leave empty for built-in GitMultiverse OAuth App"
                      className="input font-mono mt-1.5"
                    />
                  )}
                </div>
              </div>

              {/* Alternative Path: Pre-filled Classic PAT URL */}
              <div className="space-y-2">
                <button
                  type="button"
                  onClick={() => setPermPATSectionOpen((v) => !v)}
                  className="btn-ghost px-0 py-0.5 text-xs text-app-muted hover:text-app-text"
                >
                  {permPATSectionOpen ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
                  Prefer a Pre-filled Classic PAT instead?
                </button>
                {permPATSectionOpen && (
                  <div className="p-3 rounded-lg bg-app-input border border-app-border space-y-2.5">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-app-muted">Opens GitHub with selected scopes pre-checked:</span>
                      <button
                        type="button"
                        disabled={permSelectedScopes.length === 0 || needsSensitiveAck}
                        onClick={async () => {
                          try {
                            const url = await buildGitHubPATPermissionURL(permAccount.id, permSelectedScopes);
                            await openExternalURL(url);
                          } catch (err) {
                            toast(String(err), 'error');
                          }
                        }}
                        className="btn-secondary py-1 shrink-0"
                      >
                        Open Pre-filled Token Page
                      </button>
                    </div>
                    <form
                      onSubmit={async (e) => {
                        e.preventDefault();
                        if (!permPAT.trim() || busyKey === 'perm-pat-save' || needsSensitiveAck) return;
                        setBusyKey('perm-pat-save');
                        try {
                          const res = await refreshAccountPermissionsWithPAT(
                            permAccount.id,
                            permSelectedScopes,
                            permPAT.trim(),
                          );
                          setPermLastResult(res);
                          setPermPAT('');
                          toast(res.message, 'success');
                          const refreshedStatus = await getAccountPermissionStatus(permAccount.id, false).catch(() => null);
                          if (refreshedStatus) {
                            setPermStatusMap((prev) => ({ ...prev, [permAccount.id]: refreshedStatus }));
                          }
                          await onRefresh();
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setBusyKey('');
                        }
                      }}
                      className="flex gap-2"
                    >
                      <input
                        id="perm-pat-input"
                        name="githubPat"
                        autoComplete="off"
                        type="password"
                        value={permPAT}
                        onChange={(e) => setPermPAT(e.target.value)}
                        placeholder={TOKEN_PLACEHOLDERS.github}
                        className="input font-mono flex-1"
                      />
                      <button
                        type="submit"
                        disabled={!permPAT.trim() || busyKey === 'perm-pat-save' || needsSensitiveAck}
                        className="btn-primary shrink-0"
                      >
                        {busyKey === 'perm-pat-save' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                        Verify &amp; Save PAT
                      </button>
                    </form>
                  </div>
                )}
              </div>

              {permLastResult && (
                <div className="p-2.5 rounded-md bg-app-ok/10 border border-app-ok/30 text-app-ok space-y-1">
                  <div className="font-semibold">{permLastResult.message}</div>
                  {permLastResult.grantedScopes?.length ? (
                    <div className="font-mono text-[11px]">
                      Granted: {permLastResult.grantedScopes.join(', ')}
                    </div>
                  ) : null}
                </div>
              )}

              {permGHHint && (
                <div className="p-2.5 rounded-md bg-app-input border border-app-border space-y-1 text-[11px] text-app-muted">
                  <div className="flex items-center justify-between gap-2">
                    <span>Optional standalone <code className="font-mono">gh</code> CLI equivalent:</span>
                    <button
                      type="button"
                      onClick={async () => {
                        try {
                          await navigator.clipboard.writeText(permGHHint);
                          toast('Copied gh CLI command', 'success');
                        } catch {
                          // ignore
                        }
                      }}
                      className="btn-ghost py-0.5 px-1.5 shrink-0"
                    >
                      <Copy className="w-3 h-3" /> Copy
                    </button>
                  </div>
                  <div className="font-mono text-app-text break-all">{permGHHint}</div>
                </div>
              )}

              <div className="flex justify-end pt-1">
                <button
                  type="button"
                  onClick={() => {
                    setPermAccount(null);
                    setPermDeviceResp(null);
                  }}
                  className="btn-secondary"
                >
                  Close
                </button>
              </div>
            </div>
          );
        })()}
      </Modal>

      {/* Confirmations */}
      <ConfirmModal
        open={Boolean(confirmRemoveTokenAcct)}
        onClose={() => setConfirmRemoveTokenAcct(null)}
        danger
        busy={busyKey === 'rm-token'}
        title={`Remove Token for ${confirmRemoveTokenAcct?.name || ''}`}
        description={`Remove the saved HTTPS access token from '${confirmRemoveTokenAcct?.name}'? Repositories using this account over HTTPS will prompt or fail until a new token or SSH key is saved.`}
        confirmLabel="Remove Token"
        onConfirm={async () => {
          if (!confirmRemoveTokenAcct) return;
          setBusyKey('rm-token');
          try {
            await deleteAccountCredential(confirmRemoveTokenAcct.id);
            toast(`Removed token for ${confirmRemoveTokenAcct.name}`, 'info');
            setConfirmRemoveTokenAcct(null);
            await onRefresh();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusyKey('');
          }
        }}
      />

      <ConfirmModal
        open={Boolean(confirmDeleteAccount)}
        onClose={() => setConfirmDeleteAccount(null)}
        danger
        busy={busyKey === 'del-acct'}
        title={`Remove Account: ${confirmDeleteAccount?.name || ''}`}
        description={`Removes '${confirmDeleteAccount?.name}' (<${confirmDeleteAccount?.email}>), its stored token, auto-switch rules, and exclusively generated SSH key. Your code repositories are never touched.`}
        confirmLabel="Remove Account"
        onConfirm={async () => {
          if (!confirmDeleteAccount) return;
          setBusyKey('del-acct');
          try {
            await removeAccountCompletely(confirmDeleteAccount.id);
            toast(`Removed ${confirmDeleteAccount.name}`, 'info');
            setConfirmDeleteAccount(null);
            await onRefresh();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusyKey('');
          }
        }}
      />

      <ConfirmModal
        open={Boolean(confirmDeleteSSHKey)}
        onClose={() => setConfirmDeleteSSHKey(null)}
        danger
        busy={busyKey === 'del-ssh'}
        title={`Delete SSH Key: ${confirmDeleteSSHKey?.name || ''}`}
        description={`Removes '${confirmDeleteSSHKey?.name}' from GitMultiverse and unlinks it from any accounts. Keys generated by GitMultiverse are removed from ~/.ssh/; pre-existing imported keys stay on disk.`}
        confirmLabel="Delete SSH Key"
        onConfirm={async () => {
          if (!confirmDeleteSSHKey) return;
          setBusyKey('del-ssh');
          try {
            await deleteSSHKey(confirmDeleteSSHKey.id);
            toast(`Deleted SSH key ${confirmDeleteSSHKey.name}`, 'info');
            setConfirmDeleteSSHKey(null);
            await onRefresh();
          } catch (err) {
            toast(String(err), 'error');
          } finally {
            setBusyKey('');
          }
        }}
      />
    </div>
  );
}
