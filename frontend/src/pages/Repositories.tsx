import { useState } from 'react';
import { scanRepositories } from '../api';
import type { RepoScanResult } from '../api/types';
import { useToast } from '../components/Toast';

export default function Repositories() {
  const [repos, setRepos] = useState<RepoScanResult[]>([]);
  const [loading, setLoading] = useState(false);
  const [scanned, setScanned] = useState(false);
  const [scanPath, setScanPath] = useState('');
  const { toast } = useToast();

  const handleScan = async () => {
    setLoading(true);
    try {
      const results = await scanRepositories(scanPath);
      setRepos(results || []);
      setScanned(true);
      toast(`Found ${results?.length ?? 0} repositories`, 'success');
    } catch { toast('Scan failed', 'error'); }
    setLoading(false);
  };

  const issues = repos.filter((r) => r.hasIssue);
  const ok = repos.filter((r) => !r.hasIssue);

  return (
    <div className="fade-in space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="page-title">Repositories</h1>
          <p className="text-sm text-brand-text-secondary mt-1">Scan and verify Git identity configuration across your repos</p>
        </div>
      </div>

      <div className="card">
        <div className="flex gap-3">
          <input className="input flex-1" placeholder="Scan path (leave empty for home directory)" value={scanPath} onChange={(e) => setScanPath(e.target.value)} />
          <button className="btn-primary whitespace-nowrap" onClick={handleScan} disabled={loading}>
            {loading ? (
              <span className="flex items-center gap-2">
                <span className="w-4 h-4 border-2 border-white/30 border-t-white rounded-full animate-spin" />
                Scanning...
              </span>
            ) : 'Scan Repositories'}
          </button>
        </div>
      </div>

      {scanned && (
        <>
          <div className="grid grid-cols-3 gap-4">
            <div className="card">
              <p className="text-xs text-brand-text-secondary uppercase tracking-wider font-semibold">Total Found</p>
              <p className="text-2xl font-bold text-brand-text-primary mt-1">{repos.length}</p>
            </div>
            <div className="card">
              <p className="text-xs text-brand-text-secondary uppercase tracking-wider font-semibold">Configured OK</p>
              <p className="text-2xl font-bold text-brand-success mt-1">{ok.length}</p>
            </div>
            <div className="card">
              <p className="text-xs text-brand-text-secondary uppercase tracking-wider font-semibold">Issues Found</p>
              <p className="text-2xl font-bold text-brand-error mt-1">{issues.length}</p>
            </div>
          </div>

          {issues.length > 0 && (
            <div className="card border-brand-error/30">
              <h2 className="section-title text-brand-error mb-3">Repositories with Issues</h2>
              <div className="space-y-2">
                {issues.map((repo, i) => <RepoRow key={i} repo={repo} />)}
              </div>
            </div>
          )}

          <div className="card">
            <h2 className="section-title mb-3">All Repositories</h2>
            <table className="w-full">
              <thead>
                <tr className="border-b border-brand-border">
                  <th className="table-header">Path</th>
                  <th className="table-header">Identity</th>
                  <th className="table-header">Account</th>
                  <th className="table-header">Status</th>
                </tr>
              </thead>
              <tbody>
                {repos.map((repo, i) => (
                  <tr key={i} className="table-row">
                    <td className="table-cell font-mono text-xs truncate max-w-[300px]" title={repo.path}>{repo.path}</td>
                    <td className="table-cell text-sm">{repo.userEmail || <span className="text-brand-text-secondary italic">Not set</span>}</td>
                    <td className="table-cell text-sm">{repo.accountName || '-'}</td>
                    <td className="table-cell">
                      <StatusBadge status={repo.status} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}

      {!scanned && !loading && (
        <div className="card text-center py-16">
          <div className="w-16 h-16 mx-auto rounded-full bg-brand-accent/10 flex items-center justify-center mb-4">
            <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="#6366F1" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
              <path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>
            </svg>
          </div>
          <p className="text-brand-text-primary font-semibold text-lg">Scan your repositories</p>
          <p className="text-sm text-brand-text-secondary mt-2 max-w-md mx-auto">
            Find all Git repositories on your machine and verify their identity configuration matches your GitMultiverse accounts.
          </p>
        </div>
      )}
    </div>
  );
}

function RepoRow({ repo }: { repo: RepoScanResult }) {
  return (
    <div className="flex items-center gap-3 p-3 rounded-lg bg-brand-bg">
      <StatusBadge status={repo.status} />
      <div className="flex-1 min-w-0">
        <p className="font-mono text-xs text-brand-text-primary truncate">{repo.path}</p>
        <p className="text-xs text-brand-text-secondary">{repo.userEmail || 'No identity'} {repo.remoteUrl ? `- ${repo.remoteUrl}` : ''}</p>
      </div>
    </div>
  );
}

function StatusBadge({ status }: { status: string }) {
  const map: Record<string, string> = {
    ok: 'badge-success',
    'no-identity': 'badge-error',
    'unknown-identity': 'badge-warning',
  };
  const labels: Record<string, string> = {
    ok: 'OK',
    'no-identity': 'No Identity',
    'unknown-identity': 'Unknown',
  };
  return <span className={map[status] || 'badge-info'}>{labels[status] || status}</span>;
}
