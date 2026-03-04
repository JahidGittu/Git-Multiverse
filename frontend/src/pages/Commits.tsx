import { useState } from 'react';
import { listCommits, rewordCommit, reauthorCommit, bulkReauthor, getAccounts } from '../api';
import type { CommitInfo, Account } from '../api/types';
import { useToast } from '../components/Toast';

export default function Commits() {
  const [repoPath, setRepoPath] = useState('');
  const [commits, setCommits] = useState<CommitInfo[]>([]);
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [loading, setLoading] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [selected, setSelected] = useState<CommitInfo | null>(null);
  const [mode, setMode] = useState<'reword' | 'reauthor' | null>(null);
  const [showBulk, setShowBulk] = useState(false);

  const [rewordMsg, setRewordMsg] = useState('');
  const [reauthorName, setReauthorName] = useState('');
  const [reauthorEmail, setReauthorEmail] = useState('');
  const [bulkOldEmail, setBulkOldEmail] = useState('');
  const [bulkName, setBulkName] = useState('');
  const [bulkEmail, setBulkEmail] = useState('');
  const [bulkForce, setBulkForce] = useState(false);

  const { toast } = useToast();

  const loadCommits = async () => {
    setLoading(true);
    try {
      const [c, a] = await Promise.all([listCommits(repoPath || '.', 100), getAccounts()]);
      setCommits(c);
      setAccounts(a);
      setLoaded(true);
    } catch { toast('Failed to load commits. Is this a git repo?', 'error'); }
    setLoading(false);
  };

  const handleReword = async () => {
    if (!selected || !rewordMsg) return;
    try {
      await rewordCommit(repoPath || '.', selected.hash, rewordMsg);
      toast('Commit message updated', 'success');
      setSelected(null);
      setMode(null);
      setRewordMsg('');
      loadCommits();
    } catch (e) { toast(`Reword failed: ${e}`, 'error'); }
  };

  const handleReauthor = async () => {
    if (!selected || !reauthorName || !reauthorEmail) return;
    try {
      await reauthorCommit(repoPath || '.', selected.hash, reauthorName, reauthorEmail);
      toast('Commit identity updated', 'success');
      setSelected(null);
      setMode(null);
      setReauthorName('');
      setReauthorEmail('');
      loadCommits();
    } catch (e) { toast(`Reauthor failed: ${e}`, 'error'); }
  };

  const handleBulkReauthor = async () => {
    if (!bulkName || !bulkEmail) return;
    try {
      const result = await bulkReauthor(repoPath || '.', bulkOldEmail, bulkName, bulkEmail, bulkForce);
      toast(`${result.commitsChanged} commit(s) rewritten to ${result.newName}`, 'success');
      setShowBulk(false);
      setBulkOldEmail('');
      setBulkName('');
      setBulkEmail('');
      setBulkForce(false);
      loadCommits();
    } catch (e) { toast(`Bulk reauthor failed: ${e}`, 'error'); }
  };

  const applyAccount = (acc: Account) => {
    setReauthorName(acc.username || acc.name);
    setReauthorEmail(acc.email);
  };

  const applyAccountBulk = (acc: Account) => {
    setBulkName(acc.username || acc.name);
    setBulkEmail(acc.email);
  };

  const uniqueEmails = [...new Set(commits.map(c => c.authorEmail))];

  return (
    <div className="fade-in space-y-6">
      <div>
        <h1 className="page-title">Commit Management</h1>
        <p className="text-sm text-brand-text-secondary mt-1">Browse, reword, and re-author commits</p>
      </div>

      {/* Repo path input */}
      <div className="card flex gap-3 items-end">
        <div className="flex-1">
          <label className="text-xs text-brand-text-secondary block mb-1">Repository Path</label>
          <input className="input w-full" placeholder=". (current directory)" value={repoPath} onChange={e => setRepoPath(e.target.value)} />
        </div>
        <button className="btn-primary text-sm whitespace-nowrap" onClick={loadCommits} disabled={loading}>
          {loading ? 'Loading...' : 'Load Commits'}
        </button>
        {loaded && (
          <button className="btn-secondary text-sm whitespace-nowrap" onClick={() => setShowBulk(true)}>
            Bulk Re-Auth
          </button>
        )}
      </div>

      {/* Bulk reauthor modal */}
      {showBulk && (
        <div className="card space-y-4 border border-brand-accent/30">
          <h3 className="text-sm font-medium text-brand-accent">Bulk Re-Auth All Commits</h3>
          <p className="text-xs text-brand-text-secondary">Rewrite identity on all commits matching an email. Leave "Old Email" blank to rewrite every commit.</p>

          {uniqueEmails.length > 0 && (
            <div className="flex gap-2 flex-wrap">
              <span className="text-xs text-brand-text-secondary">Found emails:</span>
              {uniqueEmails.map(email => (
                <button key={email} className="text-xs px-2 py-1 rounded bg-brand-card border border-brand-text-secondary/20 hover:border-brand-accent transition-colors" onClick={() => setBulkOldEmail(email)}>
                  {email}
                </button>
              ))}
            </div>
          )}

          <div className="grid grid-cols-3 gap-3">
            <div>
              <label className="text-xs text-brand-text-secondary block mb-1">Old Email (match)</label>
              <input className="input w-full" placeholder="(all commits)" value={bulkOldEmail} onChange={e => setBulkOldEmail(e.target.value)} />
            </div>
            <div>
              <label className="text-xs text-brand-text-secondary block mb-1">New Name</label>
              <input className="input w-full" placeholder="Jahid Hossen" value={bulkName} onChange={e => setBulkName(e.target.value)} />
            </div>
            <div>
              <label className="text-xs text-brand-text-secondary block mb-1">New Email</label>
              <input className="input w-full" placeholder="jahid@example.com" value={bulkEmail} onChange={e => setBulkEmail(e.target.value)} />
            </div>
          </div>

          {accounts.length > 0 && (
            <div className="flex gap-2 flex-wrap">
              <span className="text-xs text-brand-text-secondary">Quick fill from account:</span>
              {accounts.map(a => (
                <button key={a.id} className="text-xs px-2 py-1 rounded bg-brand-accent/10 text-brand-accent hover:bg-brand-accent/20 transition-colors" onClick={() => applyAccountBulk(a)}>
                  {a.name}
                </button>
              ))}
            </div>
          )}

          <div className="flex items-center gap-4">
            <label className="flex items-center gap-2 text-xs text-brand-text-secondary cursor-pointer">
              <input type="checkbox" checked={bulkForce} onChange={e => setBulkForce(e.target.checked)} className="accent-brand-accent" />
              Force rewrite pushed commits (requires git push --force)
            </label>
          </div>
          <div className="flex gap-2">
            <button className="btn-primary text-sm" onClick={handleBulkReauthor}>Re-Auth All</button>
            <button className="btn-secondary text-sm" onClick={() => setShowBulk(false)}>Cancel</button>
          </div>
        </div>
      )}

      {/* Edit panel for single commit */}
      {selected && mode && (
        <div className="card space-y-4 border border-brand-accent/30">
          <h3 className="text-sm font-medium text-brand-accent">
            {mode === 'reword' ? 'Rename Commit' : 'Re-Auth Commit'}: {selected.shortHash}
          </h3>
          <p className="text-xs text-brand-text-secondary font-mono">{selected.subject}</p>

          {mode === 'reword' && (
            <>
              <textarea className="input w-full h-24 resize-y" placeholder="New commit message..." value={rewordMsg} onChange={e => setRewordMsg(e.target.value)} />
              <div className="flex gap-2">
                <button className="btn-primary text-sm" onClick={handleReword}>Update Message</button>
                <button className="btn-secondary text-sm" onClick={() => { setSelected(null); setMode(null); }}>Cancel</button>
              </div>
            </>
          )}

          {mode === 'reauthor' && (
            <>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="text-xs text-brand-text-secondary block mb-1">New Author Name</label>
                  <input className="input w-full" value={reauthorName} onChange={e => setReauthorName(e.target.value)} />
                </div>
                <div>
                  <label className="text-xs text-brand-text-secondary block mb-1">New Author Email</label>
                  <input className="input w-full" value={reauthorEmail} onChange={e => setReauthorEmail(e.target.value)} />
                </div>
              </div>
              {accounts.length > 0 && (
                <div className="flex gap-2 flex-wrap">
                  <span className="text-xs text-brand-text-secondary">Use account:</span>
                  {accounts.map(a => (
                    <button key={a.id} className="text-xs px-2 py-1 rounded bg-brand-accent/10 text-brand-accent hover:bg-brand-accent/20 transition-colors" onClick={() => applyAccount(a)}>
                      {a.name}
                    </button>
                  ))}
                </div>
              )}
              <div className="flex gap-2">
                <button className="btn-primary text-sm" onClick={handleReauthor}>Update Identity</button>
                <button className="btn-secondary text-sm" onClick={() => { setSelected(null); setMode(null); }}>Cancel</button>
              </div>
            </>
          )}
        </div>
      )}

      {/* Commit list */}
      {loaded && (
        <div className="space-y-2">
          <p className="text-xs text-brand-text-secondary">{commits.length} commit(s) loaded</p>
          {commits.length === 0 ? (
            <div className="card text-center py-12">
              <p className="text-brand-text-secondary">No commits found</p>
            </div>
          ) : (
            <div className="space-y-1">
              {commits.map(c => (
                <div key={c.hash} className={`card flex items-center gap-4 py-3 cursor-pointer hover:border-brand-accent/40 transition-colors ${selected?.hash === c.hash ? 'border-brand-accent/60' : ''}`}>
                  <div className="flex-shrink-0 w-20">
                    <span className="font-mono text-xs text-brand-accent">{c.shortHash}</span>
                    {c.isPushed && (
                      <span className="ml-1 text-[10px] px-1 py-0.5 rounded bg-brand-success/10 text-brand-success">P</span>
                    )}
                  </div>
                  <div className="flex-1 min-w-0">
                    <p className="text-sm text-brand-text-primary truncate">{c.subject}</p>
                    <p className="text-xs text-brand-text-secondary mt-0.5">
                      {c.authorName} &lt;{c.authorEmail}&gt; &middot; {new Date(c.date).toLocaleDateString()}
                    </p>
                  </div>
                  <div className="flex gap-1 flex-shrink-0">
                    <button className="text-xs px-2 py-1 rounded bg-brand-card border border-brand-text-secondary/20 hover:border-brand-accent hover:text-brand-accent transition-colors"
                      onClick={() => { setSelected(c); setMode('reword'); setRewordMsg(c.subject); }}>
                      Rename
                    </button>
                    <button className="text-xs px-2 py-1 rounded bg-brand-card border border-brand-text-secondary/20 hover:border-brand-accent hover:text-brand-accent transition-colors"
                      onClick={() => { setSelected(c); setMode('reauthor'); setReauthorName(c.authorName); setReauthorEmail(c.authorEmail); }}>
                      Re-Auth
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
