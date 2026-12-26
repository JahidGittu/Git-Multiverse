import { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  AlertTriangle,
  ArrowLeft,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  ExternalLink,
  Globe,
  KeyRound,
  Loader2,
  MoreHorizontal,
  Plus,
  RefreshCw,
  Search,
  Shield,
  Sparkles,
  Star,
  Terminal,
  Trash2,
  UserCheck,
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
  RepoScanResult,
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
  repos?: RepoScanResult[];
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

function formatProviderLabel(provider?: string): string {
  const p = (provider || '').trim().toLowerCase();
  if (p === 'github') return 'GitHub';
  if (p === 'gitlab') return 'GitLab';
  if (p === 'bitbucket') return 'Bitbucket';
  if (p === 'gitea') return 'Gitea';
  if (p === 'generic') return 'Custom Git';
  if (!p) return 'Git';
  return p.charAt(0).toUpperCase() + p.slice(1);
}

export default function AccountsView({
  accounts = [],
  sshKeys = [],
  rules = [],
  patterns = [],
  repos = [],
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
  const [menuPos, setMenuPos] = useState<{
    right: number;
    top?: number;
    bottom?: number;
  } | null>(null);

  useEffect(() => {
    if (!openMenuId) return;
    let armed = false;
    const armTimer = window.setTimeout(() => {
      armed = true;
    }, 80);
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target?.closest('[data-acct-menu-root="true"]')) {
        setOpenMenuId(null);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpenMenuId(null);
    };
    const onViewportChange = (e?: Event) => {
      if (!armed) return;
      const target = (e?.target as HTMLElement | null) ?? null;
      if (target && typeof target.closest === 'function' && target.closest('[data-acct-menu-root="true"]')) {
        return;
      }
      setOpenMenuId(null);
    };
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    window.addEventListener('resize', onViewportChange);
    window.addEventListener('scroll', onViewportChange, true);
    return () => {
      window.clearTimeout(armTimer);
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('resize', onViewportChange);
      window.removeEventListener('scroll', onViewportChange, true);
    };
  }, [openMenuId]);

  const openMenuForButton = (accId: string, btnEl: HTMLButtonElement) => {
    if (openMenuId === accId) {
      setOpenMenuId(null);
      return;
    }
    const rect = btnEl.getBoundingClientRect();
    const spaceBelow = window.innerHeight - rect.bottom;
    const placeAbove = spaceBelow < 290 && rect.top > spaceBelow;
    const right = Math.max(12, window.innerWidth - rect.right);
    setMenuPos(
      placeAbove
        ? { right, bottom: window.innerHeight - rect.top + 6 }
        : { right, top: rect.bottom + 6 }
    );
    setOpenMenuId(accId);
  };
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
  const [permAuthMethod, setPermAuthMethod] = useState<'oauth' | 'pat' | 'advanced'>('oauth');
  const [permDeviceResp, setPermDeviceResp] = useState<DeviceCodeResponse | null>(null);
  const [permPAT, setPermPAT] = useState('');
  const [permGHHint, setPermGHHint] = useState('');
  const [permLastResult, setPermLastResult] = useState<TokenPermissionRefreshResult | null>(null);
  const [sshPermFixNeeded, setSshPermFixNeeded] = useState<{ accountId: string; message: string } | null>(null);

  // Visual Design Spec Redesign States (download (7)-(10))
  const [catFilter, setCatFilter] = useState<'all' | 'personal' | 'work' | 'shared'>('all');
  const [acctSearch, setAcctSearch] = useState('');
  const [selectedDetailId, setSelectedDetailId] = useState<string | null>(null);
  const [detailTab, setDetailTab] = useState<'overview' | 'identity' | 'ssh' | 'repos' | 'auth'>('overview');
  const [sshSearch, setSshSearch] = useState('');
  const [genSSHOpen, setGenSSHOpen] = useState(false);
  const [wizardStep, setWizardStep] = useState<1 | 2 | 3 | 4>(1);
  const [wizardNote, setWizardNote] = useState('');

  const selectedDetailAcct = useMemo(
    () => (selectedDetailId ? accounts.find((a) => a.id === selectedDetailId) || null : null),
    [accounts, selectedDetailId],
  );
  const filteredAccounts = useMemo(() => {
    const q = acctSearch.trim().toLowerCase();
    return accounts.filter((a) => {
      if (catFilter !== 'all' && (a.account_type || 'personal') !== catFilter) return false;
      if (!q) return true;
      return (
        a.name.toLowerCase().includes(q) ||
        a.email.toLowerCase().includes(q) ||
        a.username.toLowerCase().includes(q) ||
        (a.display_name || '').toLowerCase().includes(q)
      );
    });
  }, [accounts, catFilter, acctSearch]);
  const filteredSSHKeys = useMemo(() => {
    const q = sshSearch.trim().toLowerCase();
    if (!q) return sshKeys;
    return sshKeys.filter(
      (k) =>
        k.name.toLowerCase().includes(q) ||
        k.fingerprint.toLowerCase().includes(q) ||
        k.key_type.toLowerCase().includes(q)
    );
  }, [sshKeys, sshSearch]);
  const activeIdentity = useMemo(
    () => accounts.find((a) => a.is_default) || accounts[0] || null,
    [accounts],
  );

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
    setPermAuthMethod('oauth');
    setPermSensitiveAck(false);
    setPermLastResult(null);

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

  const openUnifiedAdd = (initialMode: 'pat' | 'import' | 'manual' = 'manual') => {
    setEditing(null);
    setAddMode(initialMode);
    setWizardStep(1);
    setWizardNote('');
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
    if (!editing && addMode === 'manual') {
      if (wizardStep < 4) return;
      if (!form.name.trim()) {
        toast('Enter an Account Profile Name first', 'warning');
        setWizardStep(1);
        return;
      }
      if (!form.username.trim() || !form.email.trim() || !form.email.includes('@')) {
        toast('Enter a valid Username and Commit Email', 'warning');
        setWizardStep(2);
        return;
      }
    }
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
    <div className="p-6 max-w-[1320px] mx-auto space-y-5">
      {/* SUB-TAB 1: ACCOUNTS (List download__7 + Master-Detail download__9) */}
      {effectiveSub === 'profiles' && (
        selectedDetailAcct ? (() => {
          const acc = selectedDetailAcct;
          const linkedKey = sshKeys.find((k) => k.id === acc.ssh_key_id);
          const matchedRepos = repos.filter(
            (r) =>
              (r.accountName || '').toLowerCase() === acc.name.toLowerCase() ||
              (r.expectedAccount || '').toLowerCase() === acc.name.toLowerCase() ||
              (r.userEmail || '').toLowerCase() === acc.email.toLowerCase()
          );
          const monogram = (acc.display_name || acc.name || 'GM').slice(0, 2).toUpperCase();
          return (
            <div className="space-y-5">
              <button
                type="button"
                onClick={() => setSelectedDetailId(null)}
                className="inline-flex items-center gap-1.5 text-xs font-medium text-app-muted hover:text-app-text"
              >
                <ArrowLeft className="w-3.5 h-3.5" /> Back to accounts
              </button>

              {/* Hero Account Card (Design Spec download (9).svg) */}
              <div className="surface p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
                <div className="flex items-center gap-4 min-w-0">
                  <div className="w-14 h-14 rounded-full well-indigo font-bold text-lg flex items-center justify-center shrink-0">
                    {monogram}
                  </div>
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex items-center gap-2 flex-wrap">
                      <h1 className="text-[20px] font-bold text-app-text truncate">{acc.display_name || acc.name}</h1>
                      <StatusPill
                        tone={acc.account_type === 'work' ? 'info' : acc.account_type === 'shared' ? 'warn' : 'muted'}
                        withIcon={false}
                        label={(acc.account_type || 'personal').toUpperCase()}
                      />
                      {acc.is_default && <StatusPill tone="ok" label="Default" />}
                    </div>
                    <div className="text-xs font-mono text-app-muted truncate">
                      {acc.username} · {acc.email}
                    </div>
                    <div className="text-[11px] text-app-dim">
                      {formatProviderLabel(acc.provider)} · {linkedKey ? `SSH: ${linkedKey.name}` : 'HTTPS token authentication'}
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-2 flex-wrap shrink-0">
                  <button type="button" onClick={() => openEdit(acc)} className="btn-secondary">
                    Edit account
                  </button>
                  {acc.provider === 'github' && (
                    <button type="button" onClick={() => void openPermissionsModal(acc)} className="btn-secondary">
                      Permissions &amp; Scopes
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => onSwitchAccount(acc.name, hasActiveRepo ? 'local' : 'global')}
                    className="btn-primary"
                  >
                    {hasActiveRepo ? 'Use in Active Repo' : 'Switch to this'}
                  </button>
                </div>
              </div>

              {/* Detail Internal Sub-Tabs */}
              <div className="flex items-center gap-1 border-b border-app-border pb-2 overflow-x-auto text-xs">
                {(
                  [
                    ['overview', 'Overview'],
                    ['identity', 'Git identity'],
                    ['ssh', 'SSH mapping'],
                    ['repos', `Repositories (${matchedRepos.length})`],
                    ['auth', 'Authentication & Scopes'],
                  ] as const
                ).map(([tid, tlabel]) => (
                  <button
                    key={tid}
                    type="button"
                    onClick={() => setDetailTab(tid)}
                    className={`px-3.5 py-1.5 rounded-[7px] font-medium transition-colors whitespace-nowrap ${
                      detailTab === tid
                        ? 'bg-app-selected text-app-selected-text'
                        : 'text-app-muted hover:bg-app-hover hover:text-app-text'
                    }`}
                  >
                    {tlabel}
                  </button>
                ))}
              </div>

              {detailTab === 'overview' && (
                <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
                  <div className="surface p-5 space-y-3">
                    <div>
                      <h2 className="text-sm font-bold text-app-text">Git identity</h2>
                      <p className="text-[11px] text-app-muted">Author information used for commits.</p>
                    </div>
                    <div className="grid grid-cols-2 gap-3 text-xs">
                      <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                        <div className="text-[10px] font-bold uppercase text-app-dim">User Name</div>
                        <div className="font-mono font-medium text-app-text mt-1 truncate">{acc.display_name || acc.username}</div>
                      </div>
                      <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                        <div className="text-[10px] font-bold uppercase text-app-dim">Email</div>
                        <div className="font-mono font-medium text-app-text mt-1 truncate">{acc.email}</div>
                      </div>
                    </div>
                    <button type="button" onClick={() => openEdit(acc)} className="text-xs font-semibold text-app-accent-soft hover:underline">
                      Edit author identity →
                    </button>
                  </div>

                  <div className="surface p-5 space-y-3">
                    <div>
                      <h2 className="text-sm font-bold text-app-text">SSH key mapping</h2>
                      <p className="text-[11px] text-app-muted">Key selected for this account&apos;s remote authentication.</p>
                    </div>
                    <div className="p-3 rounded-[8px] bg-app-input border border-app-border flex items-center justify-between gap-2 text-xs">
                      <div className="flex items-center gap-2.5 min-w-0">
                        <div className="w-8 h-8 rounded-[7px] well-indigo flex items-center justify-center shrink-0">
                          <KeyRound className="w-4 h-4" />
                        </div>
                        <div className="min-w-0">
                          <div className="font-mono font-semibold text-app-text truncate">
                            {linkedKey ? linkedKey.name : acc.ssh_key_name || 'No SSH key linked'}
                          </div>
                          <div className="text-[11px] text-app-dim font-mono truncate">
                            {linkedKey ? `${linkedKey.key_type} · ${linkedKey.fingerprint}` : 'Uses encrypted HTTPS PAT'}
                          </div>
                        </div>
                      </div>
                      <button type="button" onClick={() => openEdit(acc)} className="text-xs font-semibold text-app-accent-soft hover:underline shrink-0">
                        Change →
                      </button>
                    </div>
                  </div>

                  <div className="surface p-5 space-y-3">
                    <div>
                      <h2 className="text-sm font-bold text-app-text">Repository mappings</h2>
                      <p className="text-[11px] text-app-muted">Repositories currently associated with this identity.</p>
                    </div>
                    {matchedRepos.length === 0 ? (
                      <div className="p-4 rounded-[8px] bg-app-input border border-app-border text-xs text-app-muted">
                        No scanned repositories assigned to {acc.name} yet.
                      </div>
                    ) : (
                      <div className="divide-y divide-app-border border border-app-border rounded-[8px]">
                        {matchedRepos.slice(0, 4).map((r) => (
                          <div key={r.path} className="px-3 py-2 flex items-center justify-between gap-2 text-xs">
                            <span className="font-mono font-medium text-app-text truncate">
                              {r.path.split(/[\\/]/).pop()}
                            </span>
                            <StatusPill tone={r.hasIssue ? 'warn' : 'ok'} label={r.hasIssue ? 'Attention' : 'Configured'} />
                          </div>
                        ))}
                      </div>
                    )}
                    <button type="button" onClick={() => setSubTab('rules')} className="text-xs font-semibold text-app-accent-soft hover:underline">
                      Manage folder &amp; URL rules →
                    </button>
                  </div>

                  <div className="surface p-5 space-y-3">
                    <div>
                      <h2 className="text-sm font-bold text-app-text">Authentication</h2>
                      <p className="text-[11px] text-app-muted">Connection &amp; scope checks run on demand.</p>
                    </div>
                    <div className="p-3 rounded-[8px] bg-app-input border border-app-border flex items-center justify-between gap-2 text-xs">
                      <div>
                        <div className="font-semibold text-app-text">Credential status</div>
                        <div className="text-[11px] text-app-muted">
                          {tokenHealthMap[acc.id]?.message || (acc.has_token ? 'Encrypted PAT stored' : acc.auth_summary || 'Not verified yet')}
                        </div>
                      </div>
                      {acc.has_token ? (
                        <button
                          type="button"
                          disabled={checkingTokenId === acc.id}
                          onClick={async () => {
                            setCheckingTokenId(acc.id);
                            try {
                              const res = await checkAccountTokenHealth(acc.id);
                              setTokenHealthMap((prev) => ({ ...prev, [acc.id]: res }));
                              toast(res.message, res.valid ? 'success' : 'warning');
                            } catch (err) {
                              toast(String(err), 'error');
                            } finally {
                              setCheckingTokenId(null);
                            }
                          }}
                          className="btn-secondary py-1 text-xs"
                        >
                          {checkingTokenId === acc.id ? 'Testing...' : 'Test sign-in'}
                        </button>
                      ) : (
                        <button
                          type="button"
                          onClick={() => {
                            setPatAccount(acc);
                            setPatToken('');
                          }}
                          className="btn-primary py-1 text-xs"
                        >
                          Add PAT
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              )}

              {detailTab === 'identity' && (
                <div className="surface p-5 space-y-4 text-xs">
                  <div className="flex items-center justify-between">
                    <div>
                      <h2 className="text-sm font-bold text-app-text">Git commit author metadata</h2>
                      <p className="text-app-muted">Changes update saved account profile, not past commits.</p>
                    </div>
                    <button type="button" onClick={() => openEdit(acc)} className="btn-primary">
                      Edit Profile Details
                    </button>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                    <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                      <div className="text-[10px] font-bold uppercase text-app-dim">Account Handle</div>
                      <div className="font-mono font-semibold text-app-text mt-1">{acc.username}</div>
                    </div>
                    <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                      <div className="text-[10px] font-bold uppercase text-app-dim">Author Name</div>
                      <div className="font-mono font-semibold text-app-text mt-1">{acc.display_name || acc.name}</div>
                    </div>
                    <div className="p-3 rounded-[8px] bg-app-input border border-app-border">
                      <div className="text-[10px] font-bold uppercase text-app-dim">Author Email</div>
                      <div className="font-mono font-semibold text-app-text mt-1">{acc.email}</div>
                    </div>
                  </div>
                </div>
              )}

              {detailTab === 'ssh' && (
                <div className="surface p-5 space-y-3 text-xs">
                  <div className="flex items-center justify-between">
                    <h2 className="text-sm font-bold text-app-text">SSH Key Assignment</h2>
                    <button type="button" onClick={() => setSubTab('ssh')} className="btn-secondary">
                      Open All SSH Keys →
                    </button>
                  </div>
                  <div className="p-4 rounded-[8px] bg-app-input border border-app-border">
                    {linkedKey ? (
                      <div className="space-y-1">
                        <div className="font-mono font-bold text-app-text">{linkedKey.name} ({linkedKey.key_type})</div>
                        <div className="font-mono text-app-muted break-all">{linkedKey.fingerprint}</div>
                      </div>
                    ) : (
                      <div className="text-app-muted">
                        No exclusive SSH key linked. Edit profile to assign a key from{' '}
                        <code className="font-mono">~/.ssh/</code>.
                      </div>
                    )}
                  </div>
                </div>
              )}

              {detailTab === 'repos' && (
                <div className="surface overflow-hidden">
                  <div className="px-4 py-3 border-b border-app-border text-xs font-bold text-app-text">
                    Matched Local Repositories ({matchedRepos.length})
                  </div>
                  {matchedRepos.length === 0 ? (
                    <div className="p-6 text-center text-xs text-app-muted">No repositories currently matched to {acc.name}.</div>
                  ) : (
                    <div className="divide-y divide-app-border text-xs">
                      {matchedRepos.map((r) => (
                        <div key={r.path} className="px-4 py-3 flex items-center justify-between gap-2">
                          <div className="min-w-0">
                            <div className="font-semibold text-app-text">{r.path.split(/[\\/]/).pop()}</div>
                            <div className="font-mono text-[11px] text-app-dim truncate">{r.path}</div>
                          </div>
                          <StatusPill tone={r.hasIssue ? 'warn' : 'ok'} label={r.hasIssue ? r.issueTag || 'Attention' : 'Protected'} />
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              {detailTab === 'auth' && (
                <div className="surface p-5 space-y-4 text-xs">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <h2 className="text-sm font-bold text-app-text">Access Tokens &amp; OAuth Permissions</h2>
                      <p className="text-app-muted">Stored with AES-256-GCM local encryption. Add or refresh scopes at any time.</p>
                    </div>
                    <div className="flex gap-2">
                      {acc.provider === 'github' && (
                        <button type="button" onClick={() => void openPermissionsModal(acc)} className="btn-primary">
                          Permissions &amp; Scopes...
                        </button>
                      )}
                      <button type="button" onClick={() => { setPatAccount(acc); setPatToken(''); }} className="btn-secondary">
                        Update Access Token
                      </button>
                    </div>
                  </div>
                  {acc.provider === 'github' && permStatusMap[acc.id] && (
                    <div className="p-3 rounded-[8px] bg-app-input border border-app-border space-y-2">
                      <div className="font-semibold text-app-text">Granted Token Scopes:</div>
                      <div className="flex flex-wrap gap-1.5">
                        {(permStatusMap[acc.id].effectiveScopes || []).length > 0 ? (
                          (permStatusMap[acc.id].effectiveScopes || []).map((sc) => (
                            <span key={sc} className="pill-accent font-mono">{sc}</span>
                          ))
                        ) : (
                          <span className="text-app-muted">Token saved (click Verify Live in Permissions &amp; Scopes to inspect scopes).</span>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </div>
          );
        })() : (
          <div className="space-y-5">
            {/* Accounts List Page Header (Design Spec download (7).svg) */}
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
              <div>
                <h1 className="text-[24px] font-bold tracking-tight text-app-text">Accounts &amp; Rules</h1>
                <p className="text-xs text-app-muted mt-0.5">
                  Manage your Git identities, commit email profiles, and account credentials.
                </p>
              </div>
              <div className="flex items-center gap-2 shrink-0 flex-wrap">
                <button type="button" onClick={() => openUnifiedAdd('import')} className="btn-secondary">
                  <Sparkles className="w-3.5 h-3.5 text-app-accent" />
                  Import Local
                </button>
                <button type="button" onClick={() => openUnifiedAdd('manual')} className="btn-primary">
                  <Plus className="w-3.5 h-3.5" /> Add account
                </button>
              </div>
            </div>

            {/* 4 KPI Cards Matching download (7).svg */}
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
              <div className="surface p-4 space-y-2">
                <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Total accounts</div>
                <div className="flex items-baseline gap-2">
                  <span className="text-2xl font-bold tabular-nums text-app-text">{String(accounts.length).padStart(2, '0')}</span>
                  <span className="text-xs text-app-muted">saved identities</span>
                </div>
              </div>
              <div className="surface p-4 space-y-2">
                <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Active identity</div>
                <div className="text-sm font-bold text-app-text truncate">
                  {activeIdentity ? activeIdentity.display_name || activeIdentity.name : 'None'}
                </div>
                <div className="text-[11px] font-mono text-app-muted truncate">
                  {activeIdentity ? activeIdentity.email : 'Add or import an account'}
                </div>
              </div>
              <button type="button" onClick={() => setSubTab('ssh')} className="surface p-4 text-left space-y-2 hover:border-app-accent/50 transition-colors">
                <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">SSH keys</div>
                <div className="flex items-baseline gap-2">
                  <span className="text-2xl font-bold tabular-nums text-app-text">{String(sshKeys.length).padStart(2, '0')}</span>
                  <span className="text-xs text-app-muted">configured locally</span>
                </div>
              </button>
              <button type="button" onClick={() => setSubTab('rules')} className="surface p-4 text-left space-y-2 hover:border-app-accent/50 transition-colors">
                <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Rule mappings</div>
                <div className="flex items-baseline gap-2">
                  <span className="text-2xl font-bold tabular-nums text-app-text">{String(rules.length + patterns.length).padStart(2, '0')}</span>
                  <span className="text-xs text-app-muted">folder &amp; URL rules</span>
                </div>
              </button>
            </div>

            {/* Category Filter Pills & Search Toolbar */}
            <div className="surface p-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div className="flex items-center gap-1.5 flex-wrap text-xs">
                {(
                  [
                    ['all', `All accounts (${accounts.length})`],
                    ['personal', `Personal (${accounts.filter((a) => (a.account_type || 'personal') === 'personal').length})`],
                    ['work', `Work (${accounts.filter((a) => a.account_type === 'work').length})`],
                    ['shared', `Shared / Client (${accounts.filter((a) => a.account_type === 'shared').length})`],
                  ] as const
                ).map(([cid, clabel]) => (
                  <button
                    key={cid}
                    type="button"
                    onClick={() => setCatFilter(cid)}
                    className={`px-3 py-1 rounded-[7px] font-medium transition-colors ${
                      catFilter === cid ? 'bg-app-selected text-app-selected-text' : 'text-app-muted hover:bg-app-hover'
                    }`}
                  >
                    {clabel}
                  </button>
                ))}
              </div>
              <div className="relative min-w-[220px]">
                <Search className="w-3.5 h-3.5 text-app-dim absolute left-2.5 top-1/2 -translate-y-1/2" />
                <input
                  id="acct-search-input"
                  value={acctSearch}
                  onChange={(e) => setAcctSearch(e.target.value)}
                  placeholder="Search accounts..."
                  className="input pl-8 py-1 text-xs min-h-[32px]"
                />
              </div>
            </div>

            {/* Saved Identities Clean Table (Design Spec download (7).svg) */}
            <div className="surface overflow-visible">
              <div className="px-5 py-4 border-b border-app-border flex items-center justify-between gap-2">
                <div>
                  <h2 className="text-sm font-bold text-app-text">Saved identities</h2>
                  <p className="text-[11px] text-app-muted">Click any identity row to inspect SSH mappings, scopes, and associated repositories.</p>
                </div>
              </div>

              {accounts.length === 0 ? (
                <div className="p-10 text-center space-y-3">
                  <UserCheck className="w-9 h-9 text-app-accent mx-auto opacity-80" />
                  <p className="text-xs text-app-muted">
                    No Git profiles saved yet. Import existing local accounts or create your first identity.
                  </p>
                  <div className="flex justify-center gap-2">
                    <button type="button" onClick={() => openUnifiedAdd('import')} className="btn-primary">
                      Import Local Accounts
                    </button>
                    <button type="button" onClick={() => openUnifiedAdd('pat')} className="btn-secondary">
                      Paste Access Token
                    </button>
                  </div>
                </div>
              ) : filteredAccounts.length === 0 ? (
                <div className="p-8 text-center text-xs text-app-muted">No accounts match this filter.</div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-left border-collapse text-xs">
                    <thead>
                      <tr className="border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                        <th className="py-2.5 px-5">Identity</th>
                        <th className="py-2.5 px-3">Category</th>
                        <th className="py-2.5 px-3">Commit Author</th>
                        <th className="py-2.5 px-3">SSH Key</th>
                        <th className="py-2.5 px-3">Auth State</th>
                        <th className="py-2.5 px-5 text-right">Actions</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-app-border">
                      {filteredAccounts.map((acc) => {
                        const linkedKey = sshKeys.find((k) => k.id === acc.ssh_key_id);
                        const menuOpen = openMenuId === acc.id;
                        const monogram = (acc.display_name || acc.name || 'GM').slice(0, 2).toUpperCase();
                        return (
                          <tr key={acc.id} className="hover:bg-app-hover/50 transition-colors">
                            <td className="py-3.5 px-5">
                              <button
                                type="button"
                                onClick={() => {
                                  setDetailTab('overview');
                                  setSelectedDetailId(acc.id);
                                }}
                                className="flex items-center gap-3 text-left group"
                              >
                                <div className="w-9 h-9 rounded-full well-indigo font-bold text-xs flex items-center justify-center shrink-0">
                                  {monogram}
                                </div>
                                <div className="min-w-0">
                                  <div className="font-semibold text-app-text group-hover:text-app-accent-soft flex items-center gap-1.5">
                                    <span>{acc.name}</span>
                                    {acc.is_default && (
                                      <Star className="w-3 h-3 text-app-warn fill-current" aria-label="Default account" />
                                    )}
                                  </div>
                                  <div className="text-[11px] text-app-muted">{formatProviderLabel(acc.provider)}</div>
                                </div>
                              </button>
                            </td>
                            <td className="py-3.5 px-3">
                              <StatusPill
                                tone={acc.account_type === 'work' ? 'info' : acc.account_type === 'shared' ? 'warn' : 'muted'}
                                withIcon={false}
                                label={(acc.account_type || 'personal').toUpperCase()}
                              />
                            </td>
                            <td className="py-3.5 px-3">
                              <div className="font-medium text-app-text">{acc.display_name || acc.username}</div>
                              <div className="font-mono text-[11px] text-app-muted">{acc.email}</div>
                            </td>
                            <td className="py-3.5 px-3 font-mono text-app-muted">
                              {linkedKey ? linkedKey.name : acc.ssh_key_name || '—'}
                            </td>
                            <td className="py-3.5 px-3">
                              <div className="flex flex-col items-start gap-1">
                                {tokenHealthMap[acc.id] ? (
                                  <StatusPill
                                    tone={tokenHealthMap[acc.id].valid ? 'ok' : 'critical'}
                                    label={tokenHealthMap[acc.id].message}
                                  />
                                ) : acc.has_token ? (
                                  <StatusPill tone="ok" label="Token Saved" />
                                ) : acc.ssh_ready || linkedKey ? (
                                  <StatusPill tone="ok" label="SSH Ready" />
                                ) : acc.auth_summary === 'gh CLI Ready' ? (
                                  <StatusPill tone="info" label="gh CLI Ready" />
                                ) : (
                                  <StatusPill tone="muted" withIcon={false} label="Not checked" />
                                )}
                                {acc.provider === 'github' && (permStatusMap[acc.id]?.effectiveScopes || []).length > 0 && (
                                  <span className="text-[10px] font-mono text-app-dim">
                                    Scopes: {(permStatusMap[acc.id]?.effectiveScopes || []).slice(0, 3).join(', ')}
                                    {(permStatusMap[acc.id]?.effectiveScopes || []).length > 3 ? '…' : ''}
                                  </span>
                                )}
                              </div>
                            </td>
                            <td className="py-3.5 px-5 text-right">
                              <div className="inline-flex items-center gap-1.5 relative">
                                <button
                                  type="button"
                                  onClick={() => onSwitchAccount(acc.name, hasActiveRepo ? 'local' : 'global')}
                                  className="btn-secondary py-1 px-2.5 min-h-[28px] text-[11px]"
                                >
                                  {hasActiveRepo ? 'Use in Repo' : 'Switch'}
                                </button>
                                <button
                                  type="button"
                                  data-acct-menu-root="true"
                                  aria-label={`More actions for ${acc.name}`}
                                  aria-expanded={menuOpen}
                                  aria-haspopup="menu"
                                  onClick={(e) => openMenuForButton(acc.id, e.currentTarget)}
                                  className={`btn-ghost p-1.5 min-h-[28px] rounded-[7px] border ${
                                    menuOpen
                                      ? 'border-app-accent bg-app-selected text-app-selected-text'
                                      : 'border-transparent hover:border-app-border'
                                  }`}
                                >
                                  <MoreHorizontal className="w-4 h-4" />
                                </button>

                                {menuOpen && menuPos &&
                                  createPortal(
                                    <div
                                      role="menu"
                                      data-acct-menu-root="true"
                                      style={{
                                        position: 'fixed',
                                        right: menuPos.right,
                                        ...(menuPos.top !== undefined ? { top: menuPos.top } : {}),
                                        ...(menuPos.bottom !== undefined ? { bottom: menuPos.bottom } : {}),
                                      }}
                                      className="z-[70] w-56 bg-app-surface border border-app-border-strong rounded-[10px] shadow-2xl py-1.5 text-xs text-left"
                                    >
                                      <button
                                        role="menuitem"
                                        type="button"
                                        onClick={() => {
                                          setOpenMenuId(null);
                                          setDetailTab('overview');
                                          setSelectedDetailId(acc.id);
                                        }}
                                        className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-text transition-colors"
                                      >
                                        Inspect Profile Details
                                      </button>
                                      <button
                                        role="menuitem"
                                        type="button"
                                        onClick={() => {
                                          setOpenMenuId(null);
                                          void onSwitchAccount(acc.name, 'global');
                                        }}
                                        className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-text transition-colors"
                                      >
                                        Set Global Fallback
                                      </button>
                                      {!acc.is_default && (
                                        <button
                                          role="menuitem"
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
                                          className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-text transition-colors"
                                        >
                                          Make App Default
                                        </button>
                                      )}
                                      <button
                                        role="menuitem"
                                        type="button"
                                        onClick={() => {
                                          setOpenMenuId(null);
                                          setPatAccount(acc);
                                          setPatToken('');
                                        }}
                                        className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-text transition-colors"
                                      >
                                        {acc.has_token ? 'Update Token...' : 'Add Access Token...'}
                                      </button>
                                      {acc.provider === 'github' && (
                                        <button
                                          role="menuitem"
                                          type="button"
                                          onClick={() => void openPermissionsModal(acc)}
                                          className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-accent-soft font-semibold transition-colors"
                                        >
                                          Permissions &amp; Scopes...
                                        </button>
                                      )}
                                      {acc.has_token && (
                                        <button
                                          role="menuitem"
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
                                          className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-text transition-colors"
                                        >
                                          Verify Token Live
                                        </button>
                                      )}
                                      {acc.has_token && (
                                        <button
                                          role="menuitem"
                                          type="button"
                                          onClick={() => {
                                            setOpenMenuId(null);
                                            setConfirmRemoveTokenAcct(acc);
                                          }}
                                          className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-warn transition-colors"
                                        >
                                          Remove Token...
                                        </button>
                                      )}
                                      <button
                                        role="menuitem"
                                        type="button"
                                        onClick={() => openEdit(acc)}
                                        className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-text transition-colors"
                                      >
                                        Edit Profile &amp; Keys...
                                      </button>
                                      <div className="my-1 border-t border-app-border" />
                                      <button
                                        role="menuitem"
                                        type="button"
                                        onClick={() => {
                                          setOpenMenuId(null);
                                          setConfirmDeleteAccount(acc);
                                        }}
                                        className="block w-full text-left px-3.5 py-2 hover:bg-app-hover text-app-err transition-colors"
                                      >
                                        Remove Account...
                                      </button>
                                    </div>,
                                    document.body
                                  )}
                              </div>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>

            <p className="text-[11px] text-app-dim">
              Profiles are stored locally. Only commit metadata (author name &amp; email) enters Git commits.
            </p>
          </div>
        )
      )}

      {/* SUB-TAB 2: SSH KEYS (Design Spec download (10).svg) */}
      {effectiveSub === 'ssh' && (
        <div className="space-y-5">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h1 className="text-[24px] font-bold tracking-tight text-app-text">SSH Keys</h1>
              <p className="text-xs text-app-muted mt-0.5">
                Manage SSH key metadata, account assignments and connection checks.
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0 flex-wrap">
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
                Import key
              </button>
              <button type="button" onClick={() => setGenSSHOpen((v) => !v)} className="btn-primary">
                <Plus className="w-3.5 h-3.5" /> Generate key
              </button>
            </div>
          </div>

          {genSSHOpen && (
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
                Create Key
              </button>
              <button type="button" onClick={() => setGenSSHOpen(false)} className="btn-secondary">
                Cancel
              </button>
            </form>
          )}

          {/* 3 KPI Cards Matching download (10).svg */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <div className="surface p-4 space-y-2">
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Registered keys</div>
              <div className="flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums text-app-text">{String(sshKeys.length).padStart(2, '0')}</span>
                <span className="text-xs text-app-muted">local key records</span>
              </div>
            </div>
            <div className="surface p-4 space-y-2">
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Assigned keys</div>
              <div className="flex items-baseline gap-2">
                <span className="text-2xl font-bold tabular-nums text-app-text">
                  {String(sshKeys.filter((k) => accounts.some((a) => a.ssh_key_id === k.id)).length).padStart(2, '0')}
                </span>
                <span className="text-xs text-app-muted">linked to accounts</span>
              </div>
            </div>
            <div className="surface p-4 space-y-2">
              <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Security policy</div>
              <div className="text-xs font-medium text-app-text mt-1">
                Private keys stay on disk only (~/.ssh)
              </div>
            </div>
          </div>

          <div className="surface overflow-hidden">
            <div className="px-5 py-4 border-b border-app-border flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <h2 className="text-sm font-bold text-app-text">Your key collection</h2>
                <p className="text-[11px] text-app-muted">Private key material remains hidden. Only metadata and fingerprints are shown.</p>
              </div>
              <div className="relative min-w-[200px]">
                <Search className="w-3.5 h-3.5 text-app-dim absolute left-2.5 top-1/2 -translate-y-1/2" />
                <input
                  id="ssh-search-input"
                  value={sshSearch}
                  onChange={(e) => setSshSearch(e.target.value)}
                  placeholder="Search keys..."
                  className="input pl-8 py-1 text-xs min-h-[32px]"
                />
              </div>
            </div>

            {filteredSSHKeys.length === 0 ? (
              <div className="p-8 text-center text-xs text-app-muted">No SSH keys found. Click + Generate key or Import key above.</div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left border-collapse text-xs">
                  <thead>
                    <tr className="border-b border-app-border text-[10px] font-bold uppercase tracking-wider text-app-dim">
                      <th className="py-2.5 px-5">Key Name</th>
                      <th className="py-2.5 px-3">Algorithm</th>
                      <th className="py-2.5 px-3">Assigned Account</th>
                      <th className="py-2.5 px-3">Fingerprint</th>
                      <th className="py-2.5 px-5 text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-app-border">
                    {filteredSSHKeys.map((k) => {
                      const targetAcct = uploadAcctByKey[k.id] || githubPATAccounts[0]?.id || '';
                      const isUploading = uploadingKeyId === k.id;
                      const assignedAcct = accounts.find((a) => a.ssh_key_id === k.id);
                      return (
                        <tr key={k.id} className="hover:bg-app-hover/50 transition-colors">
                          <td className="py-3.5 px-5">
                            <div className="flex items-center gap-3">
                              <div className="w-8 h-8 rounded-[8px] well-indigo flex items-center justify-center shrink-0">
                                <KeyRound className="w-4 h-4" />
                              </div>
                              <div>
                                <div className="font-mono font-semibold text-app-text">{k.name}</div>
                                <div className="text-[11px] font-mono text-app-dim">~/.ssh/{k.name}</div>
                              </div>
                            </div>
                          </td>
                          <td className="py-3.5 px-3">
                            <span className="pill-accent uppercase">{k.key_type}</span>
                          </td>
                          <td className="py-3.5 px-3">
                            {assignedAcct ? (
                              <span className="font-medium text-app-text">{assignedAcct.name}</span>
                            ) : (
                              <span className="text-app-dim">Unassigned</span>
                            )}
                          </td>
                          <td className="py-3.5 px-3 font-mono text-[11px] text-app-muted max-w-[210px] truncate" title={k.fingerprint}>
                            {k.fingerprint}
                          </td>
                          <td className="py-3.5 px-5 text-right">
                            <div className="inline-flex items-center gap-1.5 flex-wrap justify-end">
                              {githubPATAccounts.length > 0 && (
                                <div className="inline-flex items-center gap-1">
                                  {githubPATAccounts.length > 1 && (
                                    <select
                                      aria-label={`GitHub account for uploading ${k.name}`}
                                      value={targetAcct}
                                      onChange={(e) =>
                                        setUploadAcctByKey((prev) => ({ ...prev, [k.id]: e.target.value }))
                                      }
                                      className="select !w-28 py-0.5 min-h-[28px] text-[11px]"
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
                                    className="btn-secondary py-1 px-2 min-h-[28px] text-[11px]"
                                  >
                                    {isUploading ? 'Uploading...' : 'Upload'}
                                  </button>
                                </div>
                              )}
                              <button
                                type="button"
                                onClick={async () => {
                                  try {
                                    await navigator.clipboard.writeText(k.public_key);
                                    toast('Public key copied', 'success');
                                  } catch (err) {
                                    toast(String(err), 'error');
                                  }
                                }}
                                className="btn-ghost py-1 px-2 min-h-[28px] text-[11px]"
                              >
                                <Copy className="w-3 h-3" /> Copy
                              </button>
                              <button
                                type="button"
                                aria-label={`Delete SSH key ${k.name}`}
                                onClick={() => setConfirmDeleteSSHKey(k)}
                                className="btn-ghost p-1 min-h-[28px] text-app-err"
                                title="Delete SSH key"
                              >
                                <Trash2 className="w-3.5 h-3.5" />
                              </button>
                            </div>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}

            <div className="m-4 p-3.5 rounded-[8px] banner-warn flex items-center justify-between gap-2 text-xs">
              <div className="flex items-start gap-2">
                <Shield className="w-4 h-4 shrink-0 mt-0.5" />
                <div>
                  <div className="font-semibold">Security reminder</div>
                  <div>Never paste or display your private key in logs, screenshots, or shared messages.</div>
                </div>
              </div>
            </div>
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

      {/* SUB-TAB 3: RULES & POLICIES */}
      {effectiveSub === 'rules' && (
        <div className="space-y-5">
          <div>
            <h1 className="text-[24px] font-bold tracking-tight text-app-text">Rules &amp; Policies</h1>
            <p className="text-xs text-app-muted mt-0.5">
              Automatically pick accounts by parent folder, clone URL pattern, and dry-run repository safety rules.
            </p>
          </div>
          <AutoRulesView
            embedded
            accounts={accounts}
            rules={rules}
            patterns={patterns}
            onRefresh={onRefresh}
            onNavigateAccounts={() => setSubTab('profiles')}
          />
        </div>
      )}

      {/* SUB-TAB 4: WORKSPACES & CIRCLES */}
      {effectiveSub === 'workspaces' && (
        <div className="space-y-5">
          <div>
            <h1 className="text-[24px] font-bold tracking-tight text-app-text">Workspaces &amp; Circles</h1>
            <p className="text-xs text-app-muted mt-0.5">
              Isolate client, organization, and personal environments with role boundaries and signed manifests.
            </p>
          </div>
          <WorkspacesPanel accounts={accounts} activeRepoPath={activeRepoPath} />
        </div>
      )}

      {/* UNIFIED ADD A GIT ACCOUNT 4-STEP WIZARD + PAT + IMPORT MODAL (Design Spec download (8).svg) */}
      <Modal
        open={acctModalOpen}
        onClose={() => setAcctModalOpen(false)}
        title={editing ? `Edit Account: ${editing.name}` : 'Add a Git account'}
        width="max-w-3xl"
      >
        {!editing && (
          <div className="space-y-4">
            <div className="grid grid-cols-3 gap-1 p-1 rounded-[9px] bg-app-input border border-app-border text-xs">
              {(
                [
                  ['manual', 'Guided 4-Step Setup'],
                  ['pat', 'Quick Token (PAT)'],
                  ['import', 'Import Local Accounts'],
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
                  className={`py-1.5 px-2 rounded-[7px] font-medium transition-colors ${
                    addMode === m
                      ? 'bg-app-surface text-app-text shadow-sm'
                      : 'text-app-muted hover:text-app-text'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            {addMode === 'manual' && (
              <form onSubmit={saveManualAccount} className="grid grid-cols-1 md:grid-cols-12 gap-5 pt-1">
                {/* Left Stepper Rail Matching download (8).svg */}
                <div className="md:col-span-4 p-4 rounded-[10px] bg-app-input border border-app-border flex flex-col justify-between gap-4">
                  <div className="space-y-3">
                    <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">Setup progress</div>
                    {(
                      [
                        [1, 'Account type', 'Personal, work or client'],
                        [2, 'Git identity', 'Name and email'],
                        [3, 'SSH & credentials', 'Key and authentication'],
                        [4, 'Review & finish', 'Verify your setup'],
                      ] as const
                    ).map(([st, title, desc]) => {
                      const active = wizardStep === st;
                      const done = wizardStep > st;
                      return (
                        <button
                          key={st}
                          type="button"
                          onClick={() => {
                            if (st <= wizardStep) {
                              setWizardStep(st);
                              return;
                            }
                            if (st >= 2 && !form.name.trim()) {
                              toast('Enter an Account Profile Name first', 'warning');
                              setWizardStep(1);
                              return;
                            }
                            if (st >= 3 && (!form.username.trim() || !form.email.trim())) {
                              toast('Enter Username and Commit Email first', 'warning');
                              setWizardStep(2);
                              return;
                            }
                            setWizardStep(st);
                          }}
                          className="w-full flex items-start gap-2.5 text-left"
                        >
                          <span
                            className={`w-6 h-6 rounded-full text-[11px] font-bold flex items-center justify-center shrink-0 border ${
                              active
                                ? 'bg-app-accent text-white border-app-accent'
                                : done
                                ? 'bg-app-ok/15 text-app-ok border-app-ok/40'
                                : 'bg-app-surface text-app-dim border-app-border'
                            }`}
                          >
                            {st}
                          </span>
                          <div className="min-w-0">
                            <div className={`text-xs font-semibold ${active ? 'text-app-text' : 'text-app-muted'}`}>{title}</div>
                            <div className="text-[11px] text-app-dim">{desc}</div>
                          </div>
                        </button>
                      );
                    })}
                  </div>
                  <div className="p-3 rounded-[8px] bg-app-surface border border-app-border text-[11px] text-app-muted">
                    <div className="font-semibold text-app-text">Local-first by default</div>
                    <div className="mt-0.5">Your account profile stays on this device unless you choose to sync it.</div>
                  </div>
                </div>

                {/* Right Wizard Content Area */}
                <div className="md:col-span-8 flex flex-col justify-between gap-4 min-h-[340px]">
                  {wizardStep === 1 && (
                    <div className="space-y-3">
                      <div>
                        <h3 className="text-base font-bold text-app-text">What type of account is this?</h3>
                        <p className="text-xs text-app-muted">Choose a category to keep identities organized and avoid mixing work.</p>
                      </div>
                      {(
                        [
                          ['personal', 'Personal account', 'Your own GitHub, GitLab or open-source profile'],
                          ['work', 'Work account', 'Identity used for your employer or engineering team'],
                          ['shared', 'Client / Shared account', 'Contract or external client-specific credentials'],
                        ] as const
                      ).map(([tid, title, sub]) => (
                        <button
                          key={tid}
                          type="button"
                          onClick={() => setForm({ ...form, account_type: tid })}
                          className={`w-full p-3.5 rounded-[10px] border text-left flex items-center justify-between gap-3 transition-colors ${
                            form.account_type === tid
                              ? 'border-app-accent bg-app-selected/40'
                              : 'border-app-border hover:bg-app-hover/50'
                          }`}
                        >
                          <div>
                            <div className="text-xs font-bold text-app-text">{title}</div>
                            <div className="text-[11px] text-app-muted mt-0.5">{sub}</div>
                          </div>
                          <span className={`w-4 h-4 rounded-full border-2 shrink-0 ${form.account_type === tid ? 'border-app-accent bg-app-accent' : 'border-app-border-strong'}`} />
                        </button>
                      ))}
                      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                        <div>
                          <label htmlFor="acct-profile-name-input" className="field-label">Profile Name / Alias *</label>
                          <input
                            id="acct-profile-name-input"
                            name="accountProfileName"
                            value={form.name}
                            onChange={(e) => setForm({ ...form, name: e.target.value })}
                            placeholder="e.g. personal-gh"
                            className="input"
                          />
                        </div>
                        <div>
                          <label htmlFor="acct-note-input" className="field-label">Optional Note</label>
                          <input
                            id="acct-note-input"
                            name="accountNote"
                            value={wizardNote}
                            onChange={(e) => setWizardNote(e.target.value)}
                            placeholder="e.g. Open-source profile"
                            className="input"
                          />
                        </div>
                      </div>
                    </div>
                  )}

                  {wizardStep === 2 && (
                    <div className="space-y-3">
                      <div>
                        <h3 className="text-base font-bold text-app-text">Configure Git author identity</h3>
                        <p className="text-xs text-app-muted">Set the author details stamped onto local commits.</p>
                      </div>
                      <div className="grid grid-cols-2 gap-3">
                        <div>
                          <label className="field-label">Platform</label>
                          <select value={form.provider} onChange={(e) => setForm({ ...form, provider: e.target.value })} className="select">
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
                      </div>
                      <div className="grid grid-cols-2 gap-3">
                        <div>
                          <label className="field-label">Commit Author Name</label>
                          <input
                            value={form.display_name}
                            onChange={(e) => setForm({ ...form, display_name: e.target.value })}
                            placeholder="Jahid Hossen"
                            className="input"
                          />
                        </div>
                        <div>
                          <label className="field-label">Username *</label>
                          <input
                            required
                            value={form.username}
                            onChange={(e) => setForm({ ...form, username: e.target.value })}
                            placeholder="JahidGittu"
                            className="input"
                          />
                        </div>
                      </div>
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
                    </div>
                  )}

                  {wizardStep === 3 && (
                    <div className="space-y-3">
                      <div>
                        <h3 className="text-base font-bold text-app-text">SSH key &amp; credentials</h3>
                        <p className="text-xs text-app-muted">Optional authentication keys stored encrypted on this machine.</p>
                      </div>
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
                        <label className="field-label">Access Token (Optional — encrypted AES-256-GCM)</label>
                        <input
                          type="password"
                          value={form.token}
                          onChange={(e) => setForm({ ...form, token: e.target.value })}
                          placeholder={TOKEN_PLACEHOLDERS[form.provider] || 'Access token...'}
                          className="input font-mono"
                        />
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
                  )}

                  {wizardStep === 4 && (
                    <div className="space-y-3">
                      <div>
                        <h3 className="text-base font-bold text-app-text">Review &amp; save profile</h3>
                        <p className="text-xs text-app-muted">Confirm identity details before adding to your encrypted local vault.</p>
                      </div>
                      <div className="p-4 rounded-[9px] bg-app-input border border-app-border grid grid-cols-2 gap-3 text-xs">
                        <div>
                          <div className="text-[10px] uppercase text-app-dim">Account Name</div>
                          <div className="font-semibold text-app-text">{form.name || form.username || 'Unnamed'}</div>
                        </div>
                        <div>
                          <div className="text-[10px] uppercase text-app-dim">Category &amp; Platform</div>
                          <div className="font-semibold text-app-text">
                            <span className="capitalize">{form.account_type}</span> · {formatProviderLabel(form.provider)}
                          </div>
                        </div>
                        <div>
                          <div className="text-[10px] uppercase text-app-dim">Commit Author</div>
                          <div className="font-mono text-app-text">{form.display_name || form.username || '—'}</div>
                        </div>
                        <div>
                          <div className="text-[10px] uppercase text-app-dim">Email</div>
                          <div className="font-mono text-app-text">{form.email || '—'}</div>
                        </div>
                      </div>
                      <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer">
                        <input
                          type="checkbox"
                          checked={form.is_default}
                          onChange={(e) => setForm({ ...form, is_default: e.target.checked })}
                        />
                        <span>Set as app default account</span>
                      </label>
                    </div>
                  )}

                  <div className="flex items-center justify-between pt-3 border-t border-app-border">
                    <span className="text-[11px] text-app-dim">You can edit these details later.</span>
                    <div className="flex items-center gap-2">
                      {wizardStep > 1 && (
                        <button type="button" onClick={() => setWizardStep((s) => (s - 1) as 1 | 2 | 3 | 4)} className="btn-secondary">
                          Back
                        </button>
                      )}
                      {wizardStep < 4 ? (
                        <button
                          key="wizard-next"
                          type="button"
                          onClick={(e) => {
                            e.preventDefault();
                            if (wizardStep === 1 && !form.name.trim()) {
                              toast('Enter an Account Profile Name first', 'warning');
                              return;
                            }
                            if (wizardStep === 2 && (!form.email.trim() || !form.username.trim())) {
                              toast('Enter Username and Commit Email', 'warning');
                              return;
                            }
                            setWizardStep((s) => (s + 1) as 1 | 2 | 3 | 4);
                          }}
                          className="btn-primary"
                        >
                          Continue →
                        </button>
                      ) : (
                        <button key="wizard-save" type="submit" disabled={busyKey === 'save-acct'} className="btn-primary">
                          {busyKey === 'save-acct' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                          Save Account
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              </form>
            )}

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
                      Uses GitMultiverse&apos;s built-in public OAuth App or your own custom GitHub OAuth Client ID (<code className="font-mono">Ov23li...</code>).
                    </div>
                    <div className="flex gap-2">
                      <input
                        value={clientID}
                        onChange={(e) => setClientID(e.target.value)}
                        placeholder="Optional custom OAuth Client ID (Ov23li...)"
                        className="input font-mono flex-1"
                      />
                      <button
                        type="button"
                        disabled={busyKey === 'oauth-start'}
                        onClick={async () => {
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

        {editing && (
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
                Save Changes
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
        title="GitHub Permissions & Scopes"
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

          const accountInitial = (permAccount.name || permAccount.username || 'G').trim().charAt(0).toUpperCase();
          const tokenStatusTone = st?.valid
            ? 'ok'
            : permAccount.has_token
              ? 'info'
              : 'muted';
          const tokenStatusLabel = permLoading
            ? 'Checking...'
            : st?.valid
              ? 'Live Verified'
              : permAccount.has_token
                ? 'Token Saved'
                : 'Not Connected';

          return (
            <div className="space-y-4 text-xs">
              {/* Serene Account Header Card */}
              <div className="p-4 rounded-[10px] bg-app-input border border-app-border space-y-3">
                <div className="flex items-center justify-between gap-3 flex-wrap">
                  <div className="flex items-center gap-3 min-w-0">
                    <div className="w-10 h-10 rounded-full bg-app-accent text-white font-bold text-sm flex items-center justify-center shrink-0">
                      {accountInitial}
                    </div>
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-sm font-bold text-app-text truncate">{permAccount.name}</span>
                        <span className="font-mono text-[11px] text-app-muted">@{permAccount.username}</span>
                        <StatusPill tone={tokenStatusTone} withIcon={false} label={tokenStatusLabel} />
                      </div>
                      <div className="text-[11px] text-app-muted truncate">
                        {permLoading
                          ? 'Checking current GitHub scopes...'
                          : st?.message || (permAccount.has_token ? 'Encrypted token ready — verify live scopes anytime.' : 'Choose permissions below and sign in to save a scoped token.')}
                      </div>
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
                            setPermSelectedScopes((prev) =>
                              Array.from(
                                new Set([
                                  ...fresh.effectiveScopes,
                                  ...prev.filter((s) => !DEFAULT_SAFE_SCOPES.includes(s)),
                                ]),
                              ),
                            );
                          }
                          toast(fresh.message, fresh.valid ? 'success' : 'warning');
                        } catch (err) {
                          toast(String(err), 'error');
                        } finally {
                          setPermLoading(false);
                        }
                      }}
                      className="btn-secondary py-1.5 shrink-0"
                    >
                      {permLoading ? (
                        <Loader2 className="w-3.5 h-3.5 animate-spin" />
                      ) : (
                        <RefreshCw className="w-3.5 h-3.5" />
                      )}
                      Verify Live
                    </button>
                  )}
                </div>

                {st?.hasToken && !st.usernameMatch && st.authenticatedAs && (
                  <div className="p-2.5 rounded-md bg-app-err/10 border border-app-err/30 text-app-err flex items-start gap-2">
                    <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                    <span>
                      Saved token currently authenticates as <code className="font-mono">@{st.authenticatedAs}</code> instead of{' '}
                      <code className="font-mono">@{permAccount.username}</code>. Re-authorize as{' '}
                      <code className="font-mono">@{permAccount.username}</code> to fix push permissions.
                    </span>
                  </div>
                )}

                {(st?.effectiveScopes || []).length > 0 ? (
                  <div className="flex flex-wrap items-center gap-1.5 pt-2 border-t border-app-border/70">
                    <span className="text-[11px] font-medium text-app-dim mr-0.5">Active grants:</span>
                    {(st?.effectiveScopes || []).map((s) => (
                      <span key={s} className="pill-muted font-mono">
                        {s}
                      </span>
                    ))}
                  </div>
                ) : null}
              </div>

              {/* Step 1: Permission Checklist */}
              <div className="space-y-2.5">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <div>
                    <h3 className="text-xs font-bold text-app-text">1. Select Permissions to Grant</h3>
                    {addedScopes.length > 0 && (
                      <p className="text-[11px] text-app-accent-soft mt-0.5">
                        Adding {addedScopes.length} new {addedScopes.length === 1 ? 'scope' : 'scopes'}:{' '}
                        <span className="font-mono">{addedScopes.join(', ')}</span>
                      </p>
                    )}
                  </div>
                  <button
                    type="button"
                    onClick={() => {
                      setPermSelectedScopes(DEFAULT_SAFE_SCOPES);
                      setPermSensitiveAck(false);
                    }}
                    className="btn-ghost py-1 px-2 text-[11px]"
                  >
                    Reset Safe Defaults
                  </button>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  {scopeCatalog.map((item) => {
                    const checked = permSelectedScopes.includes(item.scope);
                    const alreadyHas = currentScopes.includes(item.scope);
                    const scopeId = `perm-scope-${item.scope.replace(/[^a-z0-9]/gi, '-')}`;
                    return (
                      <label
                        key={item.scope}
                        htmlFor={scopeId}
                        className={`flex items-start gap-2.5 p-2.5 rounded-[8px] border cursor-pointer transition-colors ${
                          item.sensitive && checked
                            ? 'bg-app-warn/10 border-app-warn/40'
                            : checked
                              ? 'bg-app-selected/60 border-app-accent/50'
                              : 'bg-app-surface border-app-border hover:border-app-border-strong'
                        }`}
                      >
                        <input
                          id={scopeId}
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleScope(item.scope)}
                          className="mt-0.5 accent-[var(--color-app-accent)] shrink-0"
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

                {sensitiveSelected.some((item) => !currentScopes.includes(item.scope)) && (
                  <label
                    htmlFor="perm-sensitive-ack"
                    className="flex items-start gap-2 p-2.5 rounded-[8px] bg-app-warn/10 border border-app-warn/30 text-app-warn cursor-pointer"
                  >
                    <input
                      id="perm-sensitive-ack"
                      type="checkbox"
                      checked={permSensitiveAck}
                      onChange={(e) => setPermSensitiveAck(e.target.checked)}
                      className="mt-0.5 shrink-0"
                    />
                    <span>
                      I understand granting{' '}
                      <code className="font-mono font-semibold">{sensitiveSelected.map((s) => s.scope).join(', ')}</code>{' '}
                      permits destructive GitHub repository actions for{' '}
                      <code className="font-mono">@{permAccount.username}</code>.
                    </span>
                  </label>
                )}
              </div>

              {/* Step 2: Clean Segmented Authorization Method Switcher */}
              <div className="surface p-4 space-y-3">
                <div className="flex items-center justify-between gap-2 flex-wrap">
                  <h3 className="text-xs font-bold text-app-text">2. Authorize &amp; Update Token</h3>
                  <div className="inline-flex p-0.5 rounded-[8px] bg-app-input border border-app-border text-[11px]">
                    <button
                      type="button"
                      onClick={() => setPermAuthMethod('oauth')}
                      className={`px-2.5 py-1 rounded-[6px] font-medium flex items-center gap-1.5 transition-colors ${
                        permAuthMethod === 'oauth'
                          ? 'bg-app-surface text-app-text shadow-sm'
                          : 'text-app-muted hover:text-app-text'
                      }`}
                    >
                      <Globe className="w-3 h-3" />
                      Browser OAuth
                    </button>
                    <button
                      type="button"
                      onClick={() => setPermAuthMethod('pat')}
                      className={`px-2.5 py-1 rounded-[6px] font-medium flex items-center gap-1.5 transition-colors ${
                        permAuthMethod === 'pat'
                          ? 'bg-app-surface text-app-text shadow-sm'
                          : 'text-app-muted hover:text-app-text'
                      }`}
                    >
                      <KeyRound className="w-3 h-3" />
                      Classic PAT
                    </button>
                    <button
                      type="button"
                      onClick={() => setPermAuthMethod('advanced')}
                      className={`px-2.5 py-1 rounded-[6px] font-medium flex items-center gap-1.5 transition-colors ${
                        permAuthMethod === 'advanced'
                          ? 'bg-app-surface text-app-text shadow-sm'
                          : 'text-app-muted hover:text-app-text'
                      }`}
                    >
                      <Terminal className="w-3 h-3" />
                      CLI &amp; Custom
                    </button>
                  </div>
                </div>

                {permAuthMethod === 'oauth' && (
                  <div className="space-y-3">
                    <div className="flex items-center justify-between gap-3 flex-wrap">
                      <p className="text-[11px] text-app-muted leading-relaxed">
                        Opens GitHub in your browser. Ensure you sign in as{' '}
                        <code className="font-mono text-app-text">@{permAccount.username}</code> — mismatched accounts are blocked automatically.
                      </p>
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
                        {busyKey === 'perm-oauth-start' ? (
                          <Loader2 className="w-3.5 h-3.5 animate-spin" />
                        ) : (
                          <ExternalLink className="w-3.5 h-3.5" />
                        )}
                        Authorize in Browser
                      </button>
                    </div>

                    {permDeviceResp && (
                      <div
                        id="perm-device-code-card"
                        className="p-3.5 rounded-[8px] bg-app-input border border-app-accent/40 flex items-center justify-between gap-3 flex-wrap"
                      >
                        <div>
                          <div className="text-[10px] font-bold uppercase tracking-wider text-app-dim">
                            One-Time Verification Code
                          </div>
                          <div className="font-mono font-bold text-lg text-app-accent-soft tracking-widest mt-0.5">
                            {permDeviceResp.user_code}
                          </div>
                        </div>
                        <div className="flex items-center gap-2 flex-wrap">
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
                            className="btn-secondary py-1.5"
                          >
                            <Copy className="w-3 h-3" /> Copy Code
                          </button>
                          <button
                            type="button"
                            onClick={() => openExternalURL(permDeviceResp.verification_uri).catch(() => {})}
                            className="btn-secondary py-1.5"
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
                            className="btn-primary py-1.5"
                          >
                            {busyKey === 'perm-oauth-finish' && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                            I Approved It — Save Token
                          </button>
                        </div>
                      </div>
                    )}
                  </div>
                )}

                {permAuthMethod === 'pat' && (
                  <div className="space-y-3">
                    <div className="flex items-center justify-between gap-2 flex-wrap p-2.5 rounded-[8px] bg-app-input border border-app-border">
                      <span className="text-[11px] text-app-muted">
                        Step 1: Open GitHub with your chosen permissions pre-checked.
                      </span>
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
                        <ExternalLink className="w-3 h-3" /> Open Pre-filled Token Page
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
                      className="space-y-1.5"
                    >
                      <label htmlFor="perm-pat-input" className="field-label">
                        Step 2: Paste Generated Token
                      </label>
                      <div className="flex gap-2">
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
                      </div>
                    </form>
                  </div>
                )}

                {permAuthMethod === 'advanced' && (
                  <div className="space-y-3">
                    <div>
                      <label htmlFor="perm-custom-client-id" className="field-label">
                        Custom GitHub OAuth Client ID (Optional)
                      </label>
                      <input
                        id="perm-custom-client-id"
                        value={permClientID}
                        onChange={(e) => setPermClientID(e.target.value)}
                        placeholder="Leave empty for built-in GitMultiverse OAuth App"
                        className="input font-mono"
                      />
                    </div>
                    {permGHHint && (
                      <div className="p-2.5 rounded-[8px] bg-app-input border border-app-border space-y-1.5 text-[11px] text-app-muted">
                        <div className="flex items-center justify-between gap-2">
                          <span>Optional standalone GitHub CLI (<code className="font-mono">gh</code>) command:</span>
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
                  </div>
                )}
              </div>

              {permLastResult && (
                <div className="p-3 rounded-[8px] bg-app-ok/10 border border-app-ok/30 text-app-ok flex items-start gap-2">
                  <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5" />
                  <div className="space-y-0.5 min-w-0">
                    <div className="font-semibold">{permLastResult.message}</div>
                    {(permLastResult.grantedScopes || []).length > 0 ? (
                      <div className="font-mono text-[11px] break-all">
                        Granted: {(permLastResult.grantedScopes || []).join(', ')}
                      </div>
                    ) : null}
                  </div>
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
                  Done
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
