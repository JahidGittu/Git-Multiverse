import { useEffect, useState } from 'react';
import { getDashboardStats } from '../api';

export default function TopBar() {
  const [gitOk, setGitOk] = useState<boolean | null>(null);
  const [cliOk, setCliOk] = useState<boolean | null>(null);

  useEffect(() => {
    getDashboardStats()
      .then((stats) => {
        setGitOk(stats.gitVersion !== 'Not installed');
        setCliOk(stats.cliAvailable);
      })
      .catch(() => {});
  }, []);

  return (
    <header className="h-12 min-h-[48px] bg-brand-sidebar border-b border-brand-border flex items-center justify-between px-5">
      <div className="flex items-center gap-4">
        <div className="flex items-center gap-2 text-xs text-brand-text-secondary">
          <StatusDot status={gitOk} />
          <span>Git</span>
        </div>
        <div className="flex items-center gap-2 text-xs text-brand-text-secondary">
          <StatusDot status={cliOk} />
          <span>CLI</span>
        </div>
      </div>

      <div className="flex items-center gap-3">
        <span className="text-xs text-brand-text-secondary">GitMultiverse v1.1.0</span>
        <div className="w-7 h-7 rounded-full bg-brand-accent/20 flex items-center justify-center">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="#6366F1" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <path d="M20 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2"/>
            <circle cx="12" cy="7" r="4"/>
          </svg>
        </div>
      </div>
    </header>
  );
}

function StatusDot({ status }: { status: boolean | null }) {
  if (status === null) return <span className="w-2 h-2 rounded-full bg-brand-warning animate-pulse" />;
  return (
    <span className={`w-2 h-2 rounded-full ${status ? 'bg-brand-success' : 'bg-brand-error'}`} />
  );
}
