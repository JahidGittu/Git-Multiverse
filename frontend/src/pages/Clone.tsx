import { useState } from 'react';
import { cloneRepository, detectAccount, getCloneHistory } from '../api';
import type { DetectResult, CloneEntry } from '../api/types';
import { useToast } from '../components/Toast';
import { useEffect } from 'react';

export default function Clone() {
  const [url, setUrl] = useState('');
  const [targetPath, setTargetPath] = useState('');
  const [detection, setDetection] = useState<DetectResult | null>(null);
  const [cloning, setCloning] = useState(false);
  const [history, setHistory] = useState<CloneEntry[]>([]);
  const { toast } = useToast();

  useEffect(() => {
    getCloneHistory().then(setHistory).catch(() => {});
  }, []);

  const handleDetect = async () => {
    if (!url) return;
    try {
      const res = await detectAccount(url);
      setDetection(res);
    } catch { setDetection(null); }
  };

  const handleClone = async () => {
    if (!url) { toast('Enter a repository URL', 'warning'); return; }
    setCloning(true);
    try {
      const msg = await cloneRepository(url, targetPath);
      toast(msg || 'Clone successful', 'success');
      getCloneHistory().then(setHistory).catch(() => {});
    } catch (e) { toast(`Clone failed: ${e}`, 'error'); }
    setCloning(false);
  };

  return (
    <div className="fade-in space-y-5">
      <div>
        <h1 className="page-title">Clone Repository</h1>
        <p className="text-sm text-brand-text-secondary mt-1">Clone with automatic identity detection and configuration</p>
      </div>

      <div className="card space-y-4">
        <div>
          <label className="label">Repository URL *</label>
          <input
            className="input"
            placeholder="https://github.com/org/repo.git or git@github.com:org/repo.git"
            value={url}
            onChange={(e) => { setUrl(e.target.value); setDetection(null); }}
            onBlur={handleDetect}
          />
        </div>
        <div>
          <label className="label">Target Directory (optional)</label>
          <input className="input" placeholder="Leave empty to use repo name" value={targetPath} onChange={(e) => setTargetPath(e.target.value)} />
        </div>

        {detection && (
          <div className="p-4 rounded-lg bg-brand-accent/5 border border-brand-accent/20 slide-up">
            <div className="flex items-center gap-3">
              <span className={`w-2 h-2 rounded-full ${detection.confidence > 0.7 ? 'bg-brand-success' : 'bg-brand-warning'}`} />
              <p className="text-sm text-brand-text-primary">
                Will use <strong>{detection.account.name}</strong> ({detection.account.email})
              </p>
              <span className="badge-accent ml-auto">{Math.round(detection.confidence * 100)}% match</span>
            </div>
          </div>
        )}

        <button className="btn-primary w-full py-3" onClick={handleClone} disabled={cloning}>
          {cloning ? (
            <span className="flex items-center justify-center gap-2">
              <span className="w-4 h-4 border-2 border-white/30 border-t-white rounded-full animate-spin" />
              Cloning...
            </span>
          ) : 'Clone & Auto-Configure'}
        </button>
      </div>

      {history.length > 0 && (
        <div className="card">
          <h2 className="section-title mb-3">Clone History</h2>
          <table className="w-full">
            <thead>
              <tr className="border-b border-brand-border">
                <th className="table-header">Repository</th>
                <th className="table-header">Account</th>
                <th className="table-header">Date</th>
              </tr>
            </thead>
            <tbody>
              {history.map((entry) => (
                <tr key={entry.id} className="table-row">
                  <td className="table-cell">
                    <p className="font-medium">{entry.repositoryName || entry.url}</p>
                    <p className="text-xs text-brand-text-secondary truncate">{entry.url}</p>
                  </td>
                  <td className="table-cell">{entry.accountName || '-'}</td>
                  <td className="table-cell text-brand-text-secondary text-xs">{new Date(entry.createdAt).toLocaleDateString()}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
