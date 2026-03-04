import { useState } from 'react';
import { detectAccount } from '../api';
import type { DetectResult } from '../api/types';
import { useToast } from '../components/Toast';

export default function Detection() {
  const [url, setUrl] = useState('');
  const [result, setResult] = useState<DetectResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [history, setHistory] = useState<DetectResult[]>([]);
  const { toast } = useToast();

  const handleDetect = async () => {
    if (!url) { toast('Enter a repository URL', 'warning'); return; }
    setLoading(true);
    try {
      const res = await detectAccount(url);
      setResult(res);
      setHistory((prev) => [res, ...prev.slice(0, 9)]);
    } catch { toast('No matching account found', 'error'); setResult(null); }
    setLoading(false);
  };

  return (
    <div className="fade-in space-y-5">
      <div>
        <h1 className="page-title">Smart Detection</h1>
        <p className="text-sm text-brand-text-secondary mt-1">Auto-detect the best Git identity for any repository URL</p>
      </div>

      <div className="card">
        <div className="flex gap-3">
          <input
            className="input flex-1"
            placeholder="Enter repository URL (e.g. git@github.com:org/repo.git)"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && handleDetect()}
          />
          <button className="btn-primary whitespace-nowrap" onClick={handleDetect} disabled={loading}>
            {loading ? 'Analyzing...' : 'Detect'}
          </button>
        </div>
      </div>

      {result && (
        <div className="card slide-up border-brand-accent/30">
          <div className="flex items-start gap-4">
            <div className="w-12 h-12 rounded-xl bg-brand-accent/10 flex items-center justify-center text-brand-accent shrink-0">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                <path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7z"/>
                <circle cx="12" cy="12" r="3"/>
              </svg>
            </div>
            <div className="flex-1">
              <div className="flex items-center justify-between">
                <h3 className="font-bold text-brand-text-primary text-lg">Detection Result</h3>
                <ConfidenceBadge value={result.confidence} />
              </div>
              <div className="mt-3 grid grid-cols-2 gap-4 text-sm">
                <div>
                  <span className="text-brand-text-secondary">Suggested Account</span>
                  <p className="text-brand-text-primary font-semibold">{result.account.name}</p>
                </div>
                <div>
                  <span className="text-brand-text-secondary">Email</span>
                  <p className="text-brand-text-primary">{result.account.email}</p>
                </div>
                <div>
                  <span className="text-brand-text-secondary">Provider</span>
                  <p className="text-brand-text-primary capitalize">{result.account.provider}</p>
                </div>
                <div>
                  <span className="text-brand-text-secondary">Matched Pattern</span>
                  <p className="text-brand-text-primary font-mono text-xs">{result.pattern || 'Default fallback'}</p>
                </div>
              </div>
              <div className="mt-4 flex gap-2">
                <button className="btn-primary" onClick={() => toast('Account applied for future clones', 'success')}>Apply</button>
                <button className="btn-ghost" onClick={() => setResult(null)}>Dismiss</button>
              </div>
            </div>
          </div>
        </div>
      )}

      {history.length > 0 && (
        <div className="card">
          <h2 className="section-title mb-3">Recent Detections</h2>
          <div className="space-y-2">
            {history.map((h, i) => (
              <div key={i} className="flex items-center gap-3 p-3 rounded-lg bg-brand-bg">
                <ConfidenceBadge value={h.confidence} />
                <div className="flex-1 min-w-0">
                  <p className="font-semibold text-brand-text-primary text-sm">{h.account.name}</p>
                  <p className="text-xs text-brand-text-secondary">{h.account.email}</p>
                </div>
                <span className="badge-info text-[10px]">{h.account.provider}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

function ConfidenceBadge({ value }: { value: number }) {
  const pct = Math.round(value * 100);
  const cls = pct > 80 ? 'badge-success' : pct > 50 ? 'badge-warning' : 'badge-error';
  return <span className={cls}>{pct}% confident</span>;
}
