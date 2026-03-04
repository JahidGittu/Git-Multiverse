import { useEffect, useState } from 'react';
import { getDirectoryRules, addDirectoryRule, removeDirectoryRule, getAccounts } from '../api';
import type { DirectoryRule, Account } from '../api/types';
import { useToast } from '../components/Toast';

export default function Rules() {
  const [rules, setRules] = useState<DirectoryRule[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [loading, setLoading] = useState(true);
  const [showAdd, setShowAdd] = useState(false);
  const [newDir, setNewDir] = useState('');
  const [newAccount, setNewAccount] = useState('');
  const { toast } = useToast();

  const loadData = () => {
    Promise.all([getDirectoryRules(), getAccounts()])
      .then(([r, a]) => { setRules(r); setAccounts(a); })
      .catch(() => {})
      .finally(() => setLoading(false));
  };

  useEffect(() => { loadData(); }, []);

  const handleAdd = async () => {
    if (!newDir || !newAccount) return;
    try {
      await addDirectoryRule(newDir, newAccount);
      toast('Rule added', 'success');
      setShowAdd(false);
      setNewDir('');
      setNewAccount('');
      loadData();
    } catch { toast('Failed to add rule', 'error'); }
  };

  const handleRemove = async (dir: string) => {
    if (!confirm(`Remove rule for ${dir}?`)) return;
    try {
      await removeDirectoryRule(dir);
      toast('Rule removed', 'success');
      loadData();
    } catch { toast('Failed to remove rule', 'error'); }
  };

  if (loading) return <div className="space-y-4">{[...Array(3)].map((_, i) => <div key={i} className="skeleton h-16 rounded-xl" />)}</div>;

  return (
    <div className="fade-in space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="page-title">Directory Rules</h1>
          <p className="text-sm text-brand-text-secondary mt-1">Auto-apply Git identity based on directory using git includeIf</p>
        </div>
        <button className="btn-primary" onClick={() => setShowAdd(true)}>Add Rule</button>
      </div>

      {showAdd && (
        <div className="card space-y-4">
          <h3 className="text-sm font-medium text-brand-text-primary">New Directory Rule</h3>
          <div className="grid grid-cols-2 gap-4">
            <div>
              <label className="text-xs text-brand-text-secondary block mb-1">Directory Path</label>
              <input className="input w-full" placeholder="~/work" value={newDir} onChange={e => setNewDir(e.target.value)} />
            </div>
            <div>
              <label className="text-xs text-brand-text-secondary block mb-1">Account</label>
              <select className="input w-full" value={newAccount} onChange={e => setNewAccount(e.target.value)}>
                <option value="">Select account...</option>
                {accounts.map(a => (
                  <option key={a.id} value={a.name}>{a.name} ({a.email})</option>
                ))}
              </select>
            </div>
          </div>
          <div className="flex gap-2">
            <button className="btn-primary text-sm" onClick={handleAdd}>Add</button>
            <button className="btn-secondary text-sm" onClick={() => setShowAdd(false)}>Cancel</button>
          </div>
        </div>
      )}

      {rules.length === 0 ? (
        <div className="card text-center py-12">
          <p className="text-brand-text-secondary">No directory rules configured</p>
          <p className="text-xs text-brand-text-secondary mt-2">Add a rule to auto-switch identity when entering a directory</p>
        </div>
      ) : (
        <div className="space-y-3">
          {rules.map((rule, idx) => (
            <div key={idx} className="card flex items-center justify-between">
              <div>
                <p className="text-sm font-medium text-brand-text-primary font-mono">{rule.directory}</p>
                <p className="text-xs text-brand-text-secondary mt-1">
                  Account: <span className="text-brand-accent">{rule.accountName}</span>
                  {rule.email && <span className="ml-2">({rule.email})</span>}
                </p>
              </div>
              <button className="text-brand-error text-xs hover:underline" onClick={() => handleRemove(rule.directory)}>
                Remove
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
