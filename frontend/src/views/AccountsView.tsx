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
  completeGitHubDeviceFlow,
  createAccount,
  deleteAccountCredential,
  deleteSSHKey,
  discoverSSHKeys,
  generateSSHKey,
  importGitAccounts,
  openExternalURL,
  removeAccountCompletely,
  setDefaultAccount,
  startGitHubDeviceFlow,
  storeAccountCredential,
  updateAccount,
} from '../api';
import type { Account, DeviceCodeResponse, SSHKey } from '../api/types';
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

  // OAuth / Device Flow State
  const [clientID, setClientID] = useState('');
  const [deviceResp, setDeviceResp] = useState<DeviceCodeResponse | null>(null);
  const [patProvider, setPatProvider] = useState<'github' | 'gitlab'>('github');
  const [importPAT, setImportPAT] = useState('');
  const [busy, setBusy] = useState(false);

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
          <h1 className="text-lg font-semibold text-app-text tracking-tight">Accounts &amp; Auth</h1>
          <p className="text-xs text-app-muted mt-0.5">
            Git identities, encrypted HTTPS tokens, and SSH keys for pushing without 403 errors.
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
          ['profiles', `Profiles & PATs (${accounts.length})`],
          ['ssh', `SSH Keys (${sshKeys.length})`],
          ['oauth', 'GitHub / GitLab Import'],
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
                No accounts saved yet. Auto-import from Git Config / GitHub CLI / SSH keys or add manually.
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
                        <ShieldCheck className="w-3 h-3" /> HTTPS Token
                      </span>
                    ) : (
                      <span className="pill-warn">No PAT</span>
                    )}
                    {acc.ssh_key_id && <span className="pill-accent">SSH Linked</span>}
                  </div>
                  <div className="text-xs font-mono text-app-muted truncate">
                    {acc.display_name || acc.username} &lt;{acc.email}&gt; • @{acc.username}
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                  <button
                    onClick={() => onSwitchAccount(acc.name, hasActiveRepo ? 'local' : 'global')}
                    className="btn-secondary py-1.5"
                    title={hasActiveRepo ? 'Bind this profile to active repository' : 'Apply globally (no active repository)'}
                  >
                    {hasActiveRepo ? 'Use in Repo' : 'Set Global'}
                  </button>
                  <button
                    onClick={() => {
                      setPatAccount(acc);
                      setPatToken('');
                    }}
                    className="btn-secondary py-1.5"
                  >
                    <KeyRound className="w-3.5 h-3.5 text-emerald-500" />
                    {acc.has_token ? 'Update PAT' : 'Store PAT'}
                  </button>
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
                      Clear PAT
                    </button>
                  )}
                  {!acc.is_default && (
                    <button
                      onClick={async () => {
                        try {
                          await setDefaultAccount(acc.id);
                          await onRefresh();
                          toast(`${acc.name} is now default`, 'success');
                        } catch (err) {
                          toast(String(err), 'error');
                        }
                      }}
                      className="btn-ghost"
                    >
                      Set Default
                    </button>
                  )}
                  <button onClick={() => openEdit(acc)} className="btn-ghost">
                    Edit
                  </button>
                  <button
                    onClick={async () => {
                      try {
                        await removeAccountCompletely(acc.id);
                        await onRefresh();
                        toast(`Removed ${acc.name}`, 'info');
                      } catch (err) {
                        toast(String(err), 'error');
                      }
                    }}
                    className="btn-ghost text-red-500 hover:bg-red-500/10"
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
              <label className="field-label">New Key Filename (~/.ssh/)</label>
              <input required value={sshName} onChange={(e) => setSshName(e.target.value)} className="input font-mono" />
            </div>
            <div className="w-40">
              <label className="field-label">Algorithm</label>
              <select value={sshType} onChange={(e) => setSshType(e.target.value as 'ed25519' | 'rsa')} className="select">
                <option value="ed25519">Ed25519</option>
                <option value="rsa">RSA 4096</option>
              </select>
            </div>
            <button type="submit" disabled={busy} className="btn-primary">
              Generate Key Pair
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
              <RefreshCw className="w-3.5 h-3.5" /> Scan ~/.ssh
            </button>
          </form>

          <div className="surface divide-y divide-app-border">
            {sshKeys.length === 0 ? (
              <div className="p-8 text-center text-xs text-app-muted">No SSH keys registered yet.</div>
            ) : (
              sshKeys.map((k) => (
                <div key={k.id} className="p-4 flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="text-xs font-mono font-semibold text-app-text">{k.name}</span>
                      <span className="pill-accent">{k.key_type}</span>
                    </div>
                    <div className="text-[11px] font-mono text-app-dim truncate mt-0.5">{k.fingerprint}</div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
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
                      onClick={async () => {
                        try {
                          await deleteSSHKey(k.id);
                          await onRefresh();
                          toast(`Deleted SSH key ${k.name}`, 'info');
                        } catch (err) {
                          toast(String(err), 'error');
                        }
                      }}
                      className="btn-ghost text-red-500 hover:bg-red-500/10"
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
              <h2 className="text-sm font-semibold text-app-text">GitHub Device Flow OAuth</h2>
              <p className="text-xs text-app-muted mt-1">
                Sign in interactively via browser using an OAuth App Client ID with Device Flow enabled.
              </p>
            </div>
            <div>
              <label className="field-label">GitHub OAuth App Client ID</label>
              <input
                value={clientID}
                onChange={(e) => setClientID(e.target.value)}
                placeholder="Ov23li..."
                className="input font-mono"
              />
            </div>

            {!deviceResp ? (
              <button onClick={startDeviceFlow} disabled={busy} className="btn-primary w-full">
                Start Device Flow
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
              <h2 className="text-sm font-semibold text-app-text">Quick Token Import (PAT)</h2>
              <p className="text-xs text-app-muted mt-1">
                Fetches your profile, verified emails, orgs, and stores the encrypted token in the vault.
              </p>
            </div>
            <div>
              <label className="field-label">Provider</label>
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
              <label className="field-label">Personal Access Token</label>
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
              Import Accounts & Save Token
            </button>
          </form>
        </div>
      )}

      {/* Modal: Add/Edit Profile */}
      <Modal
        open={acctOpen}
        onClose={() => setAcctOpen(false)}
        title={editing ? `Edit Profile: ${editing.name}` : 'Add Git Profile'}
      >
        <form onSubmit={saveAccount} className="space-y-3.5">
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="field-label">Profile Slug *</label>
              <input required value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="JahidGittu" className="input" />
            </div>
            <div>
              <label className="field-label">Commit Author Name</label>
              <input value={form.display_name} onChange={(e) => setForm({ ...form, display_name: e.target.value })} placeholder="Jahid Hossen" className="input" />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="field-label">Git Email *</label>
              <input required type="email" value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} placeholder="jahid@example.com" className="input" />
            </div>
            <div>
              <label className="field-label">Provider Username *</label>
              <input required value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} placeholder="JahidGittu" className="input" />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="field-label">Provider</label>
              <select value={form.provider} onChange={(e) => setForm({ ...form, provider: e.target.value })} className="select">
                <option value="github">GitHub</option>
                <option value="gitlab">GitLab</option>
                <option value="bitbucket">Bitbucket</option>
                <option value="gitea">Gitea</option>
              </select>
            </div>
            <div>
              <label className="field-label">Type</label>
              <select value={form.account_type} onChange={(e) => setForm({ ...form, account_type: e.target.value })} className="select">
                <option value="personal">Personal</option>
                <option value="work">Work / Org</option>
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
              <option value="">None (HTTPS / system default)</option>
              {sshKeys.map((k) => (
                <option key={k.id} value={k.id}>
                  {k.name} ({k.key_type})
                </option>
              ))}
            </select>
          </div>
          {!editing && (
            <div>
              <label className="field-label">HTTPS Personal Access Token (Optional)</label>
              <input type="password" value={form.token} onChange={(e) => setForm({ ...form, token: e.target.value })} placeholder="ghp_..." className="input font-mono" />
            </div>
          )}
          <label className="flex items-center gap-2 text-xs text-app-muted cursor-pointer">
            <input type="checkbox" checked={form.is_default} onChange={(e) => setForm({ ...form, is_default: e.target.checked })} />
            <span>Set as default profile</span>
          </label>
          <div className="flex justify-end gap-2 pt-2 border-t border-app-border">
            <button type="button" onClick={() => setAcctOpen(false)} className="btn-ghost">Cancel</button>
            <button type="submit" disabled={busy} className="btn-primary">{editing ? 'Save Changes' : 'Create Profile'}</button>
          </div>
        </form>
      </Modal>

      {/* Modal: Store PAT */}
      <Modal
        open={Boolean(patAccount)}
        onClose={() => setPatAccount(null)}
        title={`Store HTTPS Token: ${patAccount?.name || ''}`}
      >
        <form onSubmit={savePAT} className="space-y-4">
          <p className="text-xs text-app-muted">
            Token is encrypted using AES-256-GCM + PBKDF2-SHA256 and supplied cleanly by <code className="font-mono">!gitm credential</code> whenever pushing from repositories bound to this profile.
          </p>
          <div>
            <label className="field-label">Personal Access Token</label>
            <input required type="password" value={patToken} onChange={(e) => setPatToken(e.target.value)} placeholder="ghp_..." className="input font-mono" />
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setPatAccount(null)} className="btn-ghost">Cancel</button>
            <button type="submit" disabled={busy} className="btn-primary">Encrypt & Save</button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
