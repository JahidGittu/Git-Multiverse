import { useState } from 'react';
import {
  Plus,
  KeyRound,
  Star,
  Trash2,
  Copy,
  RefreshCw,
  ExternalLink,
  CheckCircle2,
  ShieldCheck,
} from 'lucide-react';
import Modal from '../components/Modal';
import {
  authGitHub,
  authGitLab,
  checkAccountTokenHealth,
  completeGitHubDeviceFlow,
  createAccount,
  deleteAccountCredential,
  deleteSSHKey,
  discoverSSHKeys,
  generateSSHKey,
  importGHTokenForAccount,
  importGitAccounts,
  openExternalURL,
  removeAccountCompletely,
  setDefaultAccount,
  startGitHubDeviceFlow,
  storeAccountCredential,
  updateAccount,
  uploadSSHKeyToAccountGitHub,
} from '../api';
import type { Account, DeviceCodeResponse, SSHKey, TokenHealthResult } from '../api/types';
import { useToast } from '../components/Toast';

interface AccountsViewProps {
  accounts: Account[];
  sshKeys: SSHKey[];
  hasActiveRepo?: boolean;
  subTab?: 'profiles' | 'ssh' | 'oauth';
  onSubTabChange?: (tab: 'profiles' | 'ssh' | 'oauth') => void;
  onRefresh: () => Promise<void>;
  onSwitchAccount: (accountName: string, scope: 'local' | 'global') => Promise<void>;
}

export default function AccountsView({
  accounts = [],
  sshKeys = [],
  hasActiveRepo = true,
  subTab: controlledSubTab,
  onSubTabChange,
  onRefresh,
  onSwitchAccount,
}: AccountsViewProps) {
  const { toast } = useToast();
  const [localSubTab, setLocalSubTab] = useState<'profiles' | 'ssh' | 'oauth'>('profiles');
  const subTab = controlledSubTab || localSubTab;
  const setSubTab = (next: 'profiles' | 'ssh' | 'oauth') => {
    setLocalSubTab(next);
    onSubTabChange?.(next);
  };

  // Account Add/Edit Modal
  const [acctOpen, setAcctOpen] = useState(false);
  const [editing, setEditing] = useState<Account | null>(null);
  const [form, setForm] = useState({
    name: '',
    display_name: '',
    email: '',
    username: '',
    provider: 'github',
    account_type: 'personal',
    ssh_key_id: '',
    gpg_key_id: '',
    is_default: false,
    token: '',
  });

  // PAT Modal
  const [patAccount, setPatAccount] = useState<Account | null>(null);
  const [patToken, setPatToken] = useState('');

  // SSH Modal
  const [sshName, setSshName] = useState('id_ed25519_work');
  const [sshType, setSshType] = useState<'ed25519' | 'rsa'>('ed25519');

  // Delete confirmations
  const [confirmDeleteAccount, setConfirmDeleteAccount] = useState<Account | null>(null);
  const [confirmDeleteSSHKey, setConfirmDeleteSSHKey] = useState<SSHKey | null>(null);

  // OAuth / Device Flow State
  const [clientID, setClientID] = useState('');
  const [deviceResp, setDeviceResp] = useState<DeviceCodeResponse | null>(null);
  const [patProvider, setPatProvider] = useState<'github' | 'gitlab'>('github');
  const [importPAT, setImportPAT] = useState('');
  const [busy, setBusy] = useState(false);
  const [tokenHealthMap, setTokenHealthMap] = useState<Record<string, TokenHealthResult>>({});
  const [checkingTokenId, setCheckingTokenId] = useState<string | null>(null);
  const githubPATAccounts = accounts.filter(
    (a) => a.provider === 'github' && a.has_token
  );
  const [uploadAcctId, setUploadAcctId] = useState('');

  const openAdd = () => {
    setEditing(null);
    setForm({
      name: '',
      display_name: '',
      email: '',
      username: '',
      provider: 'github',
      account_type: 'personal',
      ssh_key_id: '',
      gpg_key_id: '',
      is_default: false,
      token: '',
    });
    setAcctOpen(true);
  };

  const openEdit = (acc: Account) => {
    setEditing(acc);
    setForm({
      name: acc.name,
      display_name: acc.display_name || acc.name,
      email: acc.email,
      username: acc.username,
      provider: acc.provider,
      account_type: acc.account_type,
      ssh_key_id: acc.ssh_key_id || '',
      gpg_key_id: acc.gpg_key_id || '',
      is_default: acc.is_default,
      token: '',
    });
    setAcctOpen(true);
  };

  const saveAccount = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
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
        });
        if (form.token.trim()) {
          await storeAccountCredential(created.id, form.token.trim(), 'pat');
        }
        toast(`Added profile ${created.name}`, 'success');
      }
      setAcctOpen(false);
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const savePAT = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!patAccount || !patToken.trim()) return;
    setBusy(true);
    try {
      const masked = await storeAccountCredential(patAccount.id, patToken.trim(), 'pat');
      toast(`Encrypted PAT saved for ${patAccount.name} (${masked})`, 'success');
      setPatAccount(null);
      setPatToken('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleGenerateSSH = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const key = await generateSSHKey(sshName.trim(), sshType);
      toast(`Generated ${key.key_type} key ${key.name} in ~/.ssh`, 'success');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const startDeviceFlow = async () => {
    if (!clientID.trim()) {
      toast('Enter your GitHub OAuth App Client ID', 'warning');
      return;
    }
    setBusy(true);
    try {
      const res = await startGitHubDeviceFlow(clientID.trim());
      setDeviceResp(res);
      toast(`Enter code ${res.user_code} on GitHub, then click Complete Sign-In`, 'info');
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const completeDeviceFlow = async () => {
    if (!deviceResp || !clientID.trim()) return;
    setBusy(true);
    try {
      const res = await completeGitHubDeviceFlow(clientID.trim(), deviceResp);
      toast(`Imported ${res.accountsCreated} profile(s) & encrypted OAuth credential`, 'success');
      setDeviceResp(null);
      setSubTab('profiles');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handlePATImport = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!importPAT.trim()) return;
    setBusy(true);
    try {
      const res = patProvider === 'github' ? await authGitHub(importPAT.trim()) : await authGitLab(importPAT.trim());
      toast(`Imported ${res.accountsCreated} profile(s) & stored token`, 'success');
      setImportPAT('');
      setSubTab('profiles');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleAutoImportPC = async () => {
    setBusy(true);
    try {
      const count = await importGitAccounts();
      toast(count > 0 ? `Imported ${count} account(s) from your PC` : 'All PC accounts are already imported', 'success');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-3 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">Accounts &amp; Logins</h1>
          <p className="text-xs text-app-muted mt-0.5">
            Save your Git accounts, access tokens, and SSH keys so every project uses the right login.
          </p>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <button onClick={handleAutoImportPC} disabled={busy} className="btn-secondary">
            <RefreshCw className={`w-3.5 h-3.5 ${busy ? 'animate-spin' : ''}`} /> Auto-Import from PC
          </button>
          <button onClick={openAdd} className="btn-primary">
            <Plus className="w-3.5 h-3.5" /> Add Account
          </button>
        </div>
      </div>

      {/* Clean Segmented Switch */}
      <div className="inline-flex p-1 rounded-lg bg-app-sidebar border border-app-border">
        {[
          ['profiles', `Saved Accounts (${accounts.length})`],
          ['ssh', `SSH Keys (${sshKeys.length})`],
          ['oauth', 'Sign In / Import Token'],
        ].map(([id, label]) => (
          <button
            key={id}
            onClick={() => setSubTab(id as typeof subTab)}
            className={`px-3.5 py-1.5 rounded-md text-xs font-medium transition-colors ${
              subTab === id
                ? 'bg-app-surface text-app-text shadow-sm'
                : 'text-app-muted hover:text-app-text'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {subTab === 'profiles' && (
        <div className="surface divide-y divide-app-border">
          {accounts.length === 0 ? (
            <div className="p-8 text-center space-y-3">
              <p className="text-xs text-app-muted">
                No accounts saved yet. Import existing accounts from your PC or add one manually.
              </p>
              <div className="flex justify-center gap-2">
                <button onClick={handleAutoImportPC} disabled={busy} className="btn-primary">
                  Auto-Import from PC
                </button>
                <button onClick={openAdd} className="btn-secondary">
                  Add Manually
                </button>
              </div>
            </div>
          ) : (
            accounts.map((acc) => (
              <div key={acc.id} className="p-4 flex flex-col md:flex-row md:items-center justify-between gap-4">
                <div className="space-y-1 min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    {acc.is_default && <Star className="w-3.5 h-3.5 text-amber-500 fill-amber-500 shrink-0" />}
                    <span className="text-sm font-semibold text-app-text">{acc.name}</span>
                    <span className="pill-muted">{acc.provider}</span>
                    {acc.has_token ? (
                      <span className="pill-ok">
                        <ShieldCheck className="w-3 h-3" /> Token Saved
                      </span>
                    ) : (
                      <span className="pill-warn">No Token</span>
                    )}
                    {acc.ssh_key_id && <span className="pill-accent">SSH Linked</span>}
                    {tokenHealthMap[acc.id] && (
                      <span className={tokenHealthMap[acc.id].valid ? 'pill-ok' : 'pill-err'}>
                        {tokenHealthMap[acc.id].message}
                      </span>
                    )}
                  </div>
                  <div className="text-xs font-mono text-app-muted truncate">
                    {acc.display_name || acc.username} &lt;{acc.email}&gt; • @{acc.username}
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                  <button
                    onClick={() => onSwitchAccount(acc.name, hasActiveRepo ? 'local' : 'global')}
                    className="btn-secondary py-1.5"
                    title={hasActiveRepo ? 'Use this account in the active project' : 'Set as default account everywhere'}
                  >
                    {hasActiveRepo ? 'Use in Project' : 'Use Everywhere'}
                  </button>
                  <button
                    onClick={() => {
                      setPatAccount(acc);
                      setPatToken('');
                    }}
                    className="btn-secondary py-1.5"
                  >
                    <KeyRound className="w-3.5 h-3.5 text-emerald-500" />
                    {acc.has_token ? 'Update Token' : 'Add Token'}
                  </button>
                  {acc.has_token && (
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
                      className="btn-ghost"
                      title="Verify token validity and expiration"
                    >
                      {checkingTokenId === acc.id ? 'Checking...' : 'Check Token'}
                    </button>
                  )}
                  {acc.has_token && (
                    <button
                      onClick={async () => {
                        try {
                          await deleteAccountCredential(acc.id);
                          await onRefresh();
                          toast(`Removed token for ${acc.name}`, 'info');
                        } catch (err) {
                          toast(String(err), 'error');
                        }
                      }}
                      className="btn-ghost"
                    >
                      Remove Token
                    </button>
                  )}
                  {!acc.is_default && (
                    <button
                      onClick={async () => {
                        try {
                          await setDefaultAccount(acc.id);
                          await onRefresh();
                          toast(`${acc.name} is now your default account`, 'success');
                        } catch (err) {
                          toast(String(err), 'error');
                        }
                      }}
                      className="btn-ghost"
                    >
                      Make Default
                    </button>
                  )}
                  <button onClick={() => openEdit(acc)} className="btn-ghost">
                    Edit
                  </button>
                  <button
                    type="button"
                    aria-label={`Delete account ${acc.name}`}
                    onClick={() => setConfirmDeleteAccount(acc)}
                    className="btn-ghost text-app-err hover:bg-app-err/10"
                    title="Delete profile & credentials"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      )}

      {subTab === 'ssh' && (
        <div className="space-y-4">
          <form onSubmit={handleGenerateSSH} className="surface p-4 flex flex-wrap items-end gap-3">
            <div className="flex-1 min-w-[200px]">
              <label className="field-label">New SSH Key Name (~/.ssh/)</label>
              <input required value={sshName} onChange={(e) => setSshName(e.target.value)} className="input font-mono" />
            </div>
            <div className="w-48">
              <label htmlFor="ssh-key-type" className="field-label">Key Type</label>
              <select id="ssh-key-type" value={sshType} onChange={(e) => setSshType(e.target.value as 'ed25519' | 'rsa')} className="select">
                <option value="ed25519">Ed25519 (Recommended)</option>
                <option value="rsa">RSA 4096</option>
              </select>
            </div>
            <button type="submit" disabled={busy} className="btn-primary">
              Create SSH Key
            </button>
            <button
              type="button"
              onClick={async () => {
                try {
                  const list = await discoverSSHKeys();
                  toast(`Found ${list.length} public key(s) in ~/.ssh`, 'info');
                  await onRefresh();
                } catch (err) {
                  toast(String(err), 'error');
                }
              }}
              className="btn-secondary"
            >
              <RefreshCw className="w-3.5 h-3.5" /> Find Existing Keys
            </button>
          </form>

          <div className="surface divide-y divide-app-border">
            {sshKeys.length === 0 ? (
              <div className="p-8 text-center text-xs text-app-muted">No SSH keys registered yet.</div>
            ) : (
              sshKeys.map((k) => (
                <div key={k.id} className="p-4 flex flex-col md:flex-row md:items-center justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="text-xs font-mono font-semibold text-app-text truncate">{k.name}</span>
                      <span className="pill-accent">{k.key_type}</span>
                    </div>
                    <div className="text-[11px] font-mono text-app-dim truncate mt-0.5">{k.fingerprint}</div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0 flex-wrap">
                    {githubPATAccounts.length > 0 && (
                      <div className="flex items-center gap-1.5">
                        {githubPATAccounts.length > 1 && (
                          <select
                            aria-label="GitHub account for SSH upload"
                            value={uploadAcctId || githubPATAccounts[0].id}
                            onChange={(e) => setUploadAcctId(e.target.value)}
                            className="select !w-36 py-1 text-[11px] shrink-0"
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
                          disabled={busy}
                          onClick={async () => {
                            const targetAcct = uploadAcctId || githubPATAccounts[0]?.id;
                            if (!targetAcct) return;
                            setBusy(true);
                            try {
                              await uploadSSHKeyToAccountGitHub(targetAcct, k.id);
                              toast(`Uploaded '${k.name}' public key to GitHub`, 'success');
                            } catch (err) {
                              toast(String(err), 'error');
                            } finally {
                              setBusy(false);
                            }
                          }}
                          className="btn-secondary py-1.5"
                          title="Uploads this public key directly to your GitHub account via API"
                        >
                          Upload to GitHub
                        </button>
                      </div>
                    )}
                    <button
                      onClick={async () => {
                        try {
                          await navigator.clipboard.writeText(k.public_key);
                          toast('Public key copied', 'success');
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
              ))
            )}
          </div>
        </div>
      )}

      {subTab === 'oauth' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div className="surface p-5 space-y-4">
            <div>
              <h2 className="text-sm font-semibold text-app-text">Sign In via Browser (GitHub)</h2>
              <p className="text-xs text-app-muted mt-1">
                Sign in through your web browser using a GitHub App Client ID.
              </p>
            </div>
            <div>
              <label className="field-label">GitHub App Client ID</label>
              <input
                value={clientID}
                onChange={(e) => setClientID(e.target.value)}
                placeholder="Ov23li..."
                className="input font-mono"
              />
            </div>

            {!deviceResp ? (
              <button onClick={startDeviceFlow} disabled={busy} className="btn-primary w-full">
                Start Browser Sign-In
              </button>
            ) : (
              <div className="p-4 rounded-md bg-app-input border border-app-border-strong text-center space-y-3">
                <div className="text-[11px] text-app-muted uppercase">Verification Code</div>
                <div className="text-2xl font-mono font-bold tracking-widest text-app-accent-hover">
                  {deviceResp.user_code}
                </div>
                <div className="flex justify-center gap-2">
                  <button
                    onClick={async () => {
                      try {
                        await navigator.clipboard.writeText(deviceResp.user_code);
                        toast('Code copied', 'success');
                      } catch (err) {
                        toast(String(err), 'error');
                      }
                    }}
                    className="btn-secondary py-1"
                  >
                    <Copy className="w-3 h-3" /> Copy
                  </button>
                  <button
                    onClick={() => openExternalURL(deviceResp.verification_uri).catch((err) => toast(String(err), 'error'))}
                    className="btn-secondary py-1"
                  >
                    <ExternalLink className="w-3 h-3" /> Open GitHub
                  </button>
                </div>
                <button onClick={completeDeviceFlow} disabled={busy} className="btn-primary w-full">
                  <CheckCircle2 className="w-3.5 h-3.5" /> Complete Import
                </button>
              </div>
            )}
          </div>

          <form onSubmit={handlePATImport} className="surface p-5 space-y-4">
            <div>
              <h2 className="text-sm font-semibold text-app-text">Import Using Access Token (PAT)</h2>
              <p className="text-xs text-app-muted mt-1">
                Loads your name, verified emails, and organizations automatically and stores your token safely on this PC.
              </p>
            </div>
            <div>
              <label className="field-label">Platform</label>
              <select
                value={patProvider}
                onChange={(e) => setPatProvider(e.target.value as 'github' | 'gitlab')}
                className="select"
              >
                <option value="github">GitHub</option>
                <option value="gitlab">GitLab</option>
              </select>
            </div>
            <div>
              <label className="field-label">Access Token</label>
              <input
                required
                type="password"
                value={importPAT}
                onChange={(e) => setImportPAT(e.target.value)}
                placeholder="ghp_... / glpat-..."
                className="input font-mono"
              />
            </div>
            <button type="submit" disabled={busy} className="btn-primary w-full">
              Import Account &amp; Save Token
            </button>
          </form>
        </div>
      )}

      {/* Modal: Add/Edit Account */}
      <Modal
        open={acctOpen}
        onClose={() => setAcctOpen(false)}
        title={editing ? `Edit Account: ${editing.name}` : 'Add Git Account'}
      >
        <form onSubmit={saveAccount} className="space-y-3.5">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="field-label">Short Name *</label>
              <input required value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="JahidGittu" className="input" />
            </div>
            <div>
              <label className="field-label">Name on Commits</label>
              <input value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} placeholder="Jahid Hossen" className="input" />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="field-label">Git Email *</label>
              <input required type="email" value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} placeholder="jahid@example.com" className="input" />
            </div>
            <div>
              <label className="field-label">GitHub / GitLab Username *</label>
              <input required value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} placeholder="JahidGittu" className="input" />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="field-label">Platform</label>
              <select value={form.provider} onChange={(e) => setForm({ ...form, provider: e.target.value })} className="select">
                <option value="github">GitHub</option>
                <option value="gitlab">GitLab</option>
                <option value="bitbucket">Bitbucket</option>
                <option value="gitea">Gitea</option>
              </select>
            </div>
            <div>
              <label className="field-label">Account Purpose</label>
              <select value={form.account_type} onChange={(e) => setForm({ ...form, account_type: e.target.value })} className="select">
                <option value="personal">Personal</option>
                <option value="work">Work / Client</option>
                <option value="shared">Shared</option>
              </select>
            </div>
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
          {!editing && (
            <div>
              <label className="field-label">Access Token (Optional)</label>
              <input type="password" value={form.token} onChange={(e) => setForm({ ...form, token: e.target.value })} placeholder="ghp_..." className="input font-mono" />
            </div>
          )}
          <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer">
            <input type="checkbox" checked={form.is_default} onChange={(e) => setForm({ ...form, is_default: e.target.checked })} />
            <span>Use as my default account</span>
          </label>
          <div className="flex justify-end gap-2 pt-2 border-t border-app-border">
            <button type="button" onClick={() => setAcctOpen(false)} className="btn-ghost">Cancel</button>
            <button type="submit" disabled={busy} className="btn-primary">{editing ? 'Save Changes' : 'Save Account'}</button>
          </div>
        </form>
      </Modal>

      {/* Modal: Save Token */}
      <Modal
        open={Boolean(patAccount)}
        onClose={() => setPatAccount(null)}
        title={`Save Access Token: ${patAccount?.name || ''}`}
      >
        <form onSubmit={savePAT} className="space-y-4">
          <p className="text-xs text-app-muted">
            Saved safely on your device and used automatically whenever you push from projects linked to this account.
          </p>
          {patAccount?.provider === 'github' && (
            <div className="p-2.5 rounded-md bg-app-input border border-app-border flex items-center justify-between gap-2">
              <span className="text-[11px] text-app-muted">
                Signed into GitHub CLI (<code className="font-mono">gh</code>)? Pull its token automatically:
              </span>
              <button
                type="button"
                disabled={busy}
                onClick={async () => {
                  if (!patAccount) return;
                  setBusy(true);
                  try {
                    const info = await importGHTokenForAccount(patAccount.id);
                    toast(`Imported GitHub CLI token (${info.masked}) for ${patAccount.name}`, 'success');
                    setPatAccount(null);
                    await onRefresh();
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setBusy(false);
                  }
                }}
                className="btn-secondary py-1 text-[11px] shrink-0"
              >
                Import from gh CLI
              </button>
            </div>
          )}
          <div>
            <label className="field-label">Access Token (PAT)</label>
            <input required type="password" value={patToken} onChange={(e) => setPatToken(e.target.value)} placeholder="ghp_..." className="input font-mono" />
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setPatAccount(null)} className="btn-ghost">Cancel</button>
            <button type="submit" disabled={busy} className="btn-primary">Save Token</button>
          </div>
        </form>
      </Modal>

      {/* Modal: Confirm Account Deletion */}
      <Modal
        open={Boolean(confirmDeleteAccount)}
        onClose={() => setConfirmDeleteAccount(null)}
        title={`Remove Account: ${confirmDeleteAccount?.name || ''}`}
      >
        <div className="space-y-4">
          <p className="text-xs text-app-muted leading-relaxed">
            This removes <strong className="text-app-text">{confirmDeleteAccount?.name}</strong> (&lt;{confirmDeleteAccount?.email}&gt;),
            its stored token, folder auto-switch rules, and any exclusively generated GitMultiverse SSH key.
            Your code and local Git repositories are never touched.
          </p>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setConfirmDeleteAccount(null)} className="btn-ghost">
              Cancel
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={async () => {
                if (!confirmDeleteAccount) return;
                setBusy(true);
                try {
                  await removeAccountCompletely(confirmDeleteAccount.id);
                  toast(`Removed ${confirmDeleteAccount.name}`, 'info');
                  setConfirmDeleteAccount(null);
                  await onRefresh();
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusy(false);
                }
              }}
              className="btn-danger"
            >
              Remove Account
            </button>
          </div>
        </div>
      </Modal>

      {/* Modal: Confirm SSH Key Deletion */}
      <Modal
        open={Boolean(confirmDeleteSSHKey)}
        onClose={() => setConfirmDeleteSSHKey(null)}
        title={`Delete SSH Key: ${confirmDeleteSSHKey?.name || ''}`}
      >
        <div className="space-y-4">
          <p className="text-xs text-app-muted leading-relaxed">
            Removes <code className="font-mono text-app-text">{confirmDeleteSSHKey?.name}</code> from GitMultiverse and unlinks it from any accounts.
            Keys generated by GitMultiverse are also removed from <code className="font-mono">~/.ssh/</code>; pre-existing imported keys stay safely on disk.
          </p>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setConfirmDeleteSSHKey(null)} className="btn-ghost">
              Cancel
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={async () => {
                if (!confirmDeleteSSHKey) return;
                setBusy(true);
                try {
                  await deleteSSHKey(confirmDeleteSSHKey.id);
                  toast(`Deleted SSH key ${confirmDeleteSSHKey.name}`, 'info');
                  setConfirmDeleteSSHKey(null);
                  await onRefresh();
                } catch (err) {
                  toast(String(err), 'error');
                } finally {
                  setBusy(false);
                }
              }}
              className="btn-danger"
            >
              Delete SSH Key
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
