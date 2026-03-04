import { useEffect, useState } from 'react';
import { getAuditLogs } from '../api';
import type { AuditLog } from '../api/types';

export default function AuditLogs() {
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState('');

  useEffect(() => {
    getAuditLogs().then(setLogs).catch(() => {}).finally(() => setLoading(false));
  }, []);

  const filtered = logs.filter((l) =>
    `${l.action} ${l.resource_type} ${l.status}`.toLowerCase().includes(filter.toLowerCase())
  );

  const actionIcons: Record<string, { color: string; label: string }> = {
    'account.created': { color: 'text-brand-success', label: 'Account Created' },
    'account.updated': { color: 'text-brand-info', label: 'Account Updated' },
    'account.deleted': { color: 'text-brand-error', label: 'Account Deleted' },
    'ssh_key.created': { color: 'text-brand-success', label: 'SSH Key Created' },
    'ssh_key.deleted': { color: 'text-brand-error', label: 'SSH Key Deleted' },
    'clone.performed': { color: 'text-brand-accent', label: 'Clone Performed' },
    'user.login': { color: 'text-brand-info', label: 'User Login' },
    'user.created': { color: 'text-brand-success', label: 'User Created' },
    'pattern.created': { color: 'text-brand-success', label: 'Pattern Created' },
    'pattern.deleted': { color: 'text-brand-error', label: 'Pattern Deleted' },
  };

  return (
    <div className="fade-in space-y-5">
      <div>
        <h1 className="page-title">Audit Logs</h1>
        <p className="text-sm text-brand-text-secondary mt-1">Track all actions performed in GitMultiverse</p>
      </div>

      <input className="input max-w-sm" placeholder="Filter logs..." value={filter} onChange={(e) => setFilter(e.target.value)} />

      <div className="card">
        {loading ? (
          <div className="space-y-3">
            {[...Array(5)].map((_, i) => <div key={i} className="skeleton h-14 rounded-lg" />)}
          </div>
        ) : filtered.length === 0 ? (
          <p className="text-brand-text-secondary text-center py-8">No audit logs found</p>
        ) : (
          <div className="space-y-1">
            {filtered.map((log) => {
              const info = actionIcons[log.action] || { color: 'text-brand-text-secondary', label: log.action };
              return (
                <div key={log.id} className="flex items-center gap-3 p-3 rounded-lg hover:bg-white/[0.02] transition-colors">
                  <div className={`w-2 h-2 rounded-full ${log.status === 'success' ? 'bg-brand-success' : 'bg-brand-error'}`} />
                  <div className="flex-1 min-w-0">
                    <p className={`text-sm font-medium ${info.color}`}>{info.label}</p>
                    <p className="text-xs text-brand-text-secondary">
                      {log.resource_type} {log.resource_id ? `(${log.resource_id.slice(0, 8)}...)` : ''}
                    </p>
                  </div>
                  <span className={log.status === 'success' ? 'badge-success' : 'badge-error'}>{log.status}</span>
                  <span className="text-xs text-brand-text-secondary whitespace-nowrap">
                    {new Date(log.created_at).toLocaleString()}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
