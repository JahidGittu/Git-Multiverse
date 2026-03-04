import { useEffect, useState } from 'react';
import { getAccounts, createAccount, updateAccount, deleteAccount, setDefaultAccount, removeAccountCompletely } from '../api';
import type { Account, CreateAccountInput, UpdateAccountInput } from '../api/types';
import { PROVIDERS, ACCOUNT_TYPES } from '../api/types';
import Modal from '../components/Modal';
import { useToast } from '../components/Toast';

export default function Accounts() {
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState('');
  const [showAdd, setShowAdd] = useState(false);
  const [editing, setEditing] = useState<Account | null>(null);
  const [selected, setSelected] = useState<Account | null>(null);
  const { toast } = useToast();

  const load = () => {
    getAccounts().then(setAccounts).catch(() => toast('Failed to load accounts', 'error')).finally(() => setLoading(false));
  };
  useEffect(load, []);

  const filtered = accounts.filter((a) =>
    `${a.name} ${a.email} ${a.username} ${a.provider}`.toLowerCase().includes(search.toLowerCase())
  );

  const handleDelete = async (acc: Account) => {
    if (!confirm(`Remove "${acc.name}" and all associated data?`)) return;
    try {
      await removeAccountCompletely(acc.id);
      toast('Account removed completely', 'success');
      load();
      if (selected?.id === acc.id) setSelected(null);
    } catch { toast('Failed to remove account', 'error'); }
  };

  const handleSetDefault = async (id: string) => {
    try {
      await setDefaultAccount(id);
      toast('Default account updated', 'success');
      load();
    } catch { toast('Failed to set default', 'error'); }
  };

  return (
    <div className="fade-in space-y-5">
      <div className="flex items-center justify-between">
        <h1 className="page-title">Accounts</h1>
        <button className="btn-primary" onClick={() => setShowAdd(true)}>+ Add Account</button>
      </div>

      <input className="input max-w-sm" placeholder="Search accounts..." value={search} onChange={(e) => setSearch(e.target.value)} />

      <div className="flex gap-5">
        {/* Account List */}
        <div className="flex-1 space-y-2">
          {loading ? (
            [...Array(3)].map((_, i) => <div key={i} className="skeleton h-20 rounded-xl" />)
          ) : filtered.length === 0 ? (
            <div className="card text-center py-12">
              <p className="text-brand-text-secondary">No accounts found</p>
              <button className="btn-primary mt-4" onClick={() => setShowAdd(true)}>Add your first account</button>
            </div>
          ) : (
            filtered.map((acc) => (
              <div
                key={acc.id}
                className={`card-hover cursor-pointer flex items-center gap-4 ${selected?.id === acc.id ? 'border-brand-accent' : ''}`}
                onClick={() => setSelected(acc)}
              >
                <ProviderAvatar provider={acc.provider} />
                <div className="flex-1 min-w-0">
                  <div className="flex items-center gap-2">
                    <p className="font-semibold text-brand-text-primary truncate">{acc.name}</p>
                    {acc.is_default && <span className="badge-success">Default</span>}
                  </div>
                  <p className="text-sm text-brand-text-secondary truncate">{acc.email}</p>
                </div>
                <span className="badge-info text-[10px]">{acc.provider}</span>
              </div>
            ))
          )}
        </div>

        {/* Detail Panel */}
        {selected && (
          <div className="w-[340px] card slide-right space-y-4">
            <div className="flex items-center gap-3">
              <ProviderAvatar provider={selected.provider} size="lg" />
              <div>
                <p className="font-bold text-lg text-brand-text-primary">{selected.name}</p>
                <p className="text-sm text-brand-text-secondary">{selected.email}</p>
              </div>
            </div>
            <div className="space-y-3 text-sm">
              <DetailRow label="Username" value={selected.username} />
              <DetailRow label="Provider" value={selected.provider} />
              <DetailRow label="Type" value={selected.account_type} />
              <DetailRow label="Created" value={new Date(selected.created_at).toLocaleDateString()} />
              <DetailRow label="Last Used" value={selected.last_used ? new Date(selected.last_used).toLocaleDateString() : 'Never'} />
            </div>
            <div className="flex gap-2 pt-2">
              <button className="btn-secondary flex-1" onClick={() => setEditing(selected)}>Edit</button>
              {!selected.is_default && (
                <button className="btn-secondary flex-1" onClick={() => handleSetDefault(selected.id)}>Set Default</button>
              )}
              <button className="btn-danger" onClick={() => handleDelete(selected)}>Remove</button>
            </div>
          </div>
        )}
      </div>

      {/* Add Modal */}
      <AddAccountModal open={showAdd} onClose={() => setShowAdd(false)} onSaved={() => { load(); setShowAdd(false); }} />
      {editing && <EditAccountModal account={editing} onClose={() => setEditing(null)} onSaved={() => { load(); setEditing(null); }} />}
    </div>
  );
}

function AddAccountModal({ open, onClose, onSaved }: { open: boolean; onClose: () => void; onSaved: () => void }) {
  const [form, setForm] = useState<CreateAccountInput>({ name: '', email: '', username: '', provider: 'github', account_type: 'personal', is_default: false });
  const { toast } = useToast();
  const [saving, setSaving] = useState(false);

  const handleSave = async () => {
    if (!form.name || !form.email || !form.username) { toast('Fill all required fields', 'warning'); return; }
    setSaving(true);
    try {
      await createAccount(form);
      toast('Account created', 'success');
      onSaved();
      setForm({ name: '', email: '', username: '', provider: 'github', account_type: 'personal', is_default: false });
    } catch { toast('Failed to create account', 'error'); }
    setSaving(false);
  };

  return (
    <Modal open={open} onClose={onClose} title="Add Account">
      <div className="space-y-4">
        <div>
          <label className="label">Profile Name *</label>
          <input className="input" placeholder="e.g. Work GitHub" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        </div>
        <div>
          <label className="label">Email *</label>
          <input className="input" type="email" placeholder="user@example.com" value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} />
        </div>
        <div>
          <label className="label">Username *</label>
          <input className="input" placeholder="github-username" value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <div>
            <label className="label">Provider</label>
            <select className="select" value={form.provider} onChange={(e) => setForm({ ...form, provider: e.target.value })}>
              {PROVIDERS.map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
            </select>
          </div>
          <div>
            <label className="label">Account Type</label>
            <select className="select" value={form.account_type} onChange={(e) => setForm({ ...form, account_type: e.target.value })}>
              {ACCOUNT_TYPES.map((t) => <option key={t.value} value={t.value}>{t.label}</option>)}
            </select>
          </div>
        </div>
        <label className="flex items-center gap-2 cursor-pointer">
          <input type="checkbox" checked={form.is_default} onChange={(e) => setForm({ ...form, is_default: e.target.checked })} className="rounded" />
          <span className="text-sm text-brand-text-secondary">Set as default account</span>
        </label>
        <div className="flex justify-end gap-2 pt-2">
          <button className="btn-ghost" onClick={onClose}>Cancel</button>
          <button className="btn-primary" onClick={handleSave} disabled={saving}>{saving ? 'Creating...' : 'Create Account'}</button>
        </div>
      </div>
    </Modal>
  );
}

function EditAccountModal({ account, onClose, onSaved }: { account: Account; onClose: () => void; onSaved: () => void }) {
  const [form, setForm] = useState<UpdateAccountInput>({ name: account.name, email: account.email, username: account.username, provider: account.provider, account_type: account.account_type });
  const { toast } = useToast();

  const handleSave = async () => {
    try {
      await updateAccount(account.id, form);
      toast('Account updated', 'success');
      onSaved();
    } catch { toast('Failed to update', 'error'); }
  };

  return (
    <Modal open={true} onClose={onClose} title="Edit Account">
      <div className="space-y-4">
        <div>
          <label className="label">Profile Name</label>
          <input className="input" value={form.name ?? ''} onChange={(e) => setForm({ ...form, name: e.target.value })} />
        </div>
        <div>
          <label className="label">Email</label>
          <input className="input" value={form.email ?? ''} onChange={(e) => setForm({ ...form, email: e.target.value })} />
        </div>
        <div>
          <label className="label">Username</label>
          <input className="input" value={form.username ?? ''} onChange={(e) => setForm({ ...form, username: e.target.value })} />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <div>
            <label className="label">Provider</label>
            <select className="select" value={form.provider ?? ''} onChange={(e) => setForm({ ...form, provider: e.target.value })}>
              {PROVIDERS.map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
            </select>
          </div>
          <div>
            <label className="label">Account Type</label>
            <select className="select" value={form.account_type ?? ''} onChange={(e) => setForm({ ...form, account_type: e.target.value })}>
              {ACCOUNT_TYPES.map((t) => <option key={t.value} value={t.value}>{t.label}</option>)}
            </select>
          </div>
        </div>
        <div className="flex justify-end gap-2 pt-2">
          <button className="btn-ghost" onClick={onClose}>Cancel</button>
          <button className="btn-primary" onClick={handleSave}>Save Changes</button>
        </div>
      </div>
    </Modal>
  );
}

function ProviderAvatar({ provider, size = 'md' }: { provider: string; size?: 'md' | 'lg' }) {
  const colors: Record<string, string> = {
    github: 'bg-gray-700', gitlab: 'bg-orange-600/20 text-orange-400',
    bitbucket: 'bg-blue-600/20 text-blue-400', gitea: 'bg-green-600/20 text-green-400',
    custom: 'bg-purple-600/20 text-purple-400',
  };
  const s = size === 'lg' ? 'w-12 h-12 text-base' : 'w-9 h-9 text-xs';
  return (
    <div className={`${s} rounded-lg ${colors[provider] || colors.custom} flex items-center justify-center font-bold uppercase`}>
      {provider.slice(0, 2)}
    </div>
  );
}

function DetailRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex justify-between">
      <span className="text-brand-text-secondary">{label}</span>
      <span className="text-brand-text-primary font-medium">{value}</span>
    </div>
  );
}
