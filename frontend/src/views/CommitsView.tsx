import { useEffect, useState } from 'react';
import { FolderOpen, RefreshCw, Wrench, Edit3, UserCog, AlertTriangle } from 'lucide-react';
import Modal from '../components/Modal';
import {
  bulkReauthor,
  findMismatchedCommits,
  fixMismatchedCommits,
  listCommits,
  reauthorCommit,
  rewordCommit,
  selectDirectory,
} from '../api';
import type { Account, CommitInfo, MismatchedCommit } from '../api/types';
import { useToast } from '../components/Toast';

interface CommitsViewProps {
  defaultRepoPath: string;
  accounts: Account[];
}

export default function CommitsView({ defaultRepoPath, accounts = [] }: CommitsViewProps) {
  const { toast } = useToast();
  const [repoPath, setRepoPath] = useState(defaultRepoPath || '');
  const [commits, setCommits] = useState<CommitInfo[]>([]);
  const [mismatched, setMismatched] = useState<MismatchedCommit[]>([]);
  const [loading, setLoading] = useState(false);

  const [rewordTarget, setRewordTarget] = useState<CommitInfo | null>(null);
  const [newMessage, setNewMessage] = useState('');
  const [reauthorTarget, setReauthorTarget] = useState<CommitInfo | null>(null);
  const [targetName, setTargetName] = useState('');
  const [targetEmail, setTargetEmail] = useState('');
  const [bulkOpen, setBulkOpen] = useState(false);
  const [oldEmail, setOldEmail] = useState('');
  const [bulkAcct, setBulkAcct] = useState(accounts[0]?.name || '');
  const [forcePushed, setForcePushed] = useState(false);

  const loadCommits = async (target = repoPath) => {
    if (!target.trim()) return;
    setLoading(true);
    try {
      const list = await listCommits(target, 40);
      setCommits(list || []);
      try {
        setMismatched((await findMismatchedCommits(target, 40)) || []);
      } catch {
        setMismatched([]);
      }
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (defaultRepoPath && !repoPath) setRepoPath(defaultRepoPath);
  }, [defaultRepoPath, repoPath]);

  useEffect(() => {
    if (repoPath) loadCommits(repoPath);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const fixAllUnpushed = async () => {
    if (!mismatched.length) return;
    setLoading(true);
    try {
      const n = await fixMismatchedCommits(repoPath, mismatched[0].expectedName, mismatched[0].expectedEmail, 40);
      toast(`Fixed author on ${n} unpushed commit(s)`, 'success');
      await loadCommits(repoPath);
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="px-6 py-5 max-w-6xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold text-app-text tracking-tight">Commit Author Control</h1>
          <p className="text-xs text-app-muted mt-1">
            Verify commit authors against your active profile and repair unpushed mistakes safely.
          </p>
        </div>
        <button onClick={() => setBulkOpen(true)} className="btn-secondary shrink-0">
          <UserCog className="w-3.5 h-3.5" /> Bulk Reauthor
        </button>
      </div>

      <div className="surface p-3 flex flex-wrap gap-2">
        <input
          value={repoPath}
          onChange={(e) => setRepoPath(e.target.value)}
          placeholder="Repository folder path"
          className="input font-mono flex-1 min-w-[220px]"
        />
        <button
          onClick={async () => {
            const d = await selectDirectory('Choose Repository');
            if (d) {
              setRepoPath(d);
              await loadCommits(d);
            }
          }}
          className="btn-secondary"
        >
          <FolderOpen className="w-3.5 h-3.5" /> Browse
        </button>
        <button onClick={() => loadCommits(repoPath)} disabled={loading} className="btn-primary">
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} /> Refresh
        </button>
      </div>

      {mismatched.length > 0 && (
        <div className="surface p-4 border-amber-500/35 bg-amber-500/5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-start gap-2.5">
            <AlertTriangle className="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
            <div>
              <div className="text-xs font-semibold text-amber-200">{mismatched.length} Mismatched Commit(s) Found</div>
              <div className="text-xs text-app-muted mt-0.5">
                Can rewrite unpushed commits to {mismatched[0].expectedName} &lt;{mismatched[0].expectedEmail}&gt;.
              </div>
            </div>
          </div>
          <button onClick={fixAllUnpushed} disabled={loading} className="btn-primary shrink-0">
            <Wrench className="w-3.5 h-3.5" /> Auto-Fix Unpushed
          </button>
        </div>
      )}

      <div className="surface divide-y divide-app-border">
        {commits.length === 0 ? (
          <div className="p-8 text-center text-xs text-app-dim">No commits loaded for this folder yet.</div>
        ) : (
          commits.map((c) => (
            <div key={c.hash} className="p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div className="min-w-0 space-y-1">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="pill-accent font-mono">{c.shortHash}</span>
                  <span className="text-xs font-medium text-app-text truncate">{c.subject}</span>
                  {!c.isPushed && <span className="pill-ok">UNPUSHED</span>}
                </div>
                <div className="text-[11px] font-mono text-app-muted">
                  {c.authorName} &lt;{c.authorEmail}&gt;
                </div>
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                <button
                  onClick={() => {
                    setRewordTarget(c);
                    setNewMessage(c.subject);
                  }}
                  className="btn-ghost"
                >
                  <Edit3 className="w-3.5 h-3.5" /> Reword
                </button>
                <button
                  onClick={() => {
                    setReauthorTarget(c);
                    setTargetName(accounts[0]?.display_name || accounts[0]?.name || c.authorName);
                    setTargetEmail(accounts[0]?.email || c.authorEmail);
                  }}
                  className="btn-secondary py-1.5"
                >
                  Reauthor
                </button>
              </div>
            </div>
          ))
        )}
      </div>

      <Modal open={Boolean(rewordTarget)} onClose={() => setRewordTarget(null)} title={`Reword ${rewordTarget?.shortHash || ''}`}>
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!rewordTarget) return;
            await rewordCommit(repoPath, rewordTarget.hash, newMessage.trim());
            setRewordTarget(null);
            await loadCommits(repoPath);
            toast('Commit message updated', 'success');
          }}
          className="space-y-3"
        >
          <textarea required rows={3} value={newMessage} onChange={(e) => setNewMessage(e.target.value)} className="input font-mono" />
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setRewordTarget(null)} className="btn-ghost">Cancel</button>
            <button type="submit" className="btn-primary">Save</button>
          </div>
        </form>
      </Modal>

      <Modal open={Boolean(reauthorTarget)} onClose={() => setReauthorTarget(null)} title={`Reauthor ${reauthorTarget?.shortHash || ''}`}>
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (!reauthorTarget) return;
            await reauthorCommit(repoPath, reauthorTarget.hash, targetName.trim(), targetEmail.trim());
            setReauthorTarget(null);
            await loadCommits(repoPath);
            toast('Commit author updated', 'success');
          }}
          className="space-y-3"
        >
          <div>
            <label className="field-label">Author Name</label>
            <input required value={targetName} onChange={(e) => setTargetName(e.target.value)} className="input" />
          </div>
          <div>
            <label className="field-label">Author Email</label>
            <input required type="email" value={targetEmail} onChange={(e) => setTargetEmail(e.target.value)} className="input" />
          </div>
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setReauthorTarget(null)} className="btn-ghost">Cancel</button>
            <button type="submit" className="btn-primary">Apply</button>
          </div>
        </form>
      </Modal>

      <Modal open={bulkOpen} onClose={() => setBulkOpen(false)} title="Bulk Reauthor Repository">
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            const acc = accounts.find((a) => a.name === bulkAcct) || accounts[0];
            if (!acc) return;
            const res = await bulkReauthor(repoPath, oldEmail.trim(), acc.display_name || acc.name, acc.email, forcePushed);
            toast(`Reauthored ${res.commitsChanged} commit(s)`, 'success');
            setBulkOpen(false);
            await loadCommits(repoPath);
          }}
          className="space-y-3"
        >
          <div>
            <label className="field-label">Old Email Filter (empty = all commits)</label>
            <input value={oldEmail} onChange={(e) => setOldEmail(e.target.value)} placeholder="your.email@example.com" className="input font-mono" />
          </div>
          <div>
            <label className="field-label">Target Profile</label>
            <select value={bulkAcct} onChange={(e) => setBulkAcct(e.target.value)} className="select">
              {accounts.map((a) => <option key={a.id} value={a.name}>{a.display_name || a.name} &lt;{a.email}&gt;</option>)}
            </select>
          </div>
          <label className="flex items-center gap-2 text-xs text-amber-300 cursor-pointer">
            <input type="checkbox" checked={forcePushed} onChange={(e) => setForcePushed(e.target.checked)} />
            <span>Include pushed commits (requires force push)</span>
          </label>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" onClick={() => setBulkOpen(false)} className="btn-ghost">Cancel</button>
            <button type="submit" className="btn-primary">Rewrite Commits</button>
          </div>
        </form>
      </Modal>
    </div>
  );
}
