import { useEffect, useState } from 'react';
import { getDashboardStats } from '../api';
import type { DashboardStats } from '../api/types';

export default function Dashboard() {
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    getDashboardStats()
      .then(setStats)
      .catch(() => {})
      .finally(() => setLoading(false));
  }, []);

  if (loading) return <DashboardSkeleton />;

  return (
    <div className="fade-in space-y-6">
      <h1 className="page-title">Dashboard</h1>

      {/* Status Cards */}
      <div className="grid grid-cols-4 gap-4">
        <StatCard
          label="Git Status"
          value={stats?.gitVersion?.replace('git version ', 'v') || 'Unknown'}
          ok={stats?.gitVersion !== 'Not installed'}
          icon={<GitIcon />}
        />
        <StatCard
          label="CLI Status"
          value={stats?.cliAvailable ? 'Connected' : 'Not Found'}
          ok={stats?.cliAvailable ?? false}
          icon={<TerminalIcon />}
        />
        <StatCard
          label="Active Account"
          value={stats?.activeAccount || 'None'}
          ok={!!stats?.activeAccount && stats.activeAccount !== 'None'}
          icon={<UserIcon />}
        />
        <StatCard
          label="Total Clones"
          value={String(stats?.totalClones ?? 0)}
          ok={true}
          icon={<CloneIcon />}
        />
      </div>

      {/* Stats Row */}
      <div className="grid grid-cols-3 gap-4">
        <div className="card">
          <p className="text-brand-text-secondary text-xs uppercase tracking-wider font-semibold mb-2">Accounts</p>
          <p className="text-3xl font-bold text-brand-text-primary">{stats?.totalAccounts ?? 0}</p>
          <div className="mt-3 flex flex-wrap gap-2">
            {stats?.accountsByType && Object.entries(stats.accountsByType).map(([provider, count]) => (
              <span key={provider} className="badge-accent">{provider}: {count}</span>
            ))}
          </div>
        </div>
        <div className="card">
          <p className="text-brand-text-secondary text-xs uppercase tracking-wider font-semibold mb-2">SSH Keys</p>
          <p className="text-3xl font-bold text-brand-text-primary">{stats?.totalSSHKeys ?? 0}</p>
          <p className="mt-2 text-xs text-brand-text-secondary">AES-256-GCM encrypted</p>
        </div>
        <div className="card">
          <p className="text-brand-text-secondary text-xs uppercase tracking-wider font-semibold mb-2">Detection Patterns</p>
          <p className="text-3xl font-bold text-brand-text-primary">{stats?.totalPatterns ?? 0}</p>
          <p className="mt-2 text-xs text-brand-text-secondary">Active auto-detection rules</p>
        </div>
      </div>

      {/* Recent Clones */}
      <div className="card">
        <h2 className="section-title mb-4">Recent Clone Operations</h2>
        {!stats?.recentClones?.length ? (
          <p className="text-brand-text-secondary text-sm py-4 text-center">No clone history yet</p>
        ) : (
          <table className="w-full">
            <thead>
              <tr className="border-b border-brand-border">
                <th className="table-header">Repository</th>
                <th className="table-header">Provider</th>
                <th className="table-header">Account</th>
                <th className="table-header">Confidence</th>
                <th className="table-header">Date</th>
              </tr>
            </thead>
            <tbody>
              {stats.recentClones.map((clone) => (
                <tr key={clone.id} className="table-row">
                  <td className="table-cell font-medium">{clone.repositoryName || clone.url}</td>
                  <td className="table-cell"><span className="badge-info">{clone.provider || 'unknown'}</span></td>
                  <td className="table-cell">{clone.accountName || '-'}</td>
                  <td className="table-cell">
                    <ConfidenceBar value={clone.confidence} />
                  </td>
                  <td className="table-cell text-brand-text-secondary text-xs">
                    {new Date(clone.createdAt).toLocaleDateString()}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}

function StatCard({ label, value, ok, icon }: { label: string; value: string; ok: boolean; icon: React.ReactNode }) {
  return (
    <div className="card-hover flex items-start gap-3">
      <div className={`w-10 h-10 rounded-lg flex items-center justify-center ${ok ? 'bg-brand-success/10 text-brand-success' : 'bg-brand-error/10 text-brand-error'}`}>
        {icon}
      </div>
      <div className="min-w-0">
        <p className="text-xs text-brand-text-secondary uppercase tracking-wider font-semibold">{label}</p>
        <p className="text-sm font-semibold text-brand-text-primary mt-0.5 truncate">{value}</p>
        <span className={`inline-block w-1.5 h-1.5 rounded-full mt-1 ${ok ? 'bg-brand-success' : 'bg-brand-error'}`} />
      </div>
    </div>
  );
}

function ConfidenceBar({ value }: { value: number }) {
  const pct = Math.round(value * 100);
  const color = pct > 80 ? 'bg-brand-success' : pct > 50 ? 'bg-brand-warning' : 'bg-brand-error';
  return (
    <div className="flex items-center gap-2">
      <div className="w-16 h-1.5 bg-brand-border rounded-full overflow-hidden">
        <div className={`h-full rounded-full ${color}`} style={{ width: `${pct}%` }} />
      </div>
      <span className="text-xs text-brand-text-secondary">{pct}%</span>
    </div>
  );
}

function DashboardSkeleton() {
  return (
    <div className="space-y-6">
      <div className="skeleton h-8 w-40" />
      <div className="grid grid-cols-4 gap-4">
        {[...Array(4)].map((_, i) => <div key={i} className="skeleton h-24 rounded-xl" />)}
      </div>
      <div className="grid grid-cols-3 gap-4">
        {[...Array(3)].map((_, i) => <div key={i} className="skeleton h-32 rounded-xl" />)}
      </div>
      <div className="skeleton h-48 rounded-xl" />
    </div>
  );
}

function GitIcon() {
  return <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><circle cx="12" cy="12" r="4"/><line x1="1.05" y1="12" x2="7" y2="12"/><line x1="17.01" y1="12" x2="22.96" y2="12"/></svg>;
}
function TerminalIcon() {
  return <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><polyline points="4 17 10 11 4 5"/><line x1="12" y1="19" x2="20" y2="19"/></svg>;
}
function UserIcon() {
  return <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/></svg>;
}
function CloneIcon() {
  return <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M4 14.899A7 7 0 1 1 15.71 8h1.79a4.5 4.5 0 0 1 2.5 8.242"/><path d="M12 12v9"/><path d="m8 17 4 4 4-4"/></svg>;
}
