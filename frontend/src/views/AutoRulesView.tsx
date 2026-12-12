import { useEffect, useState } from 'react';
import {
  CheckCircle2,
  FolderGit2,
  FolderOpen,
  GitBranch,
  Link2,
  Plus,
  Search,
  Sparkles,
  Trash2,
} from 'lucide-react';
import {
  addDirectoryRule,
  createPattern,
  deletePattern,
  detectAccount,
  removeDirectoryRule,
  selectDirectory,
} from '../api';
import type { Account, DetectResult, DirectoryRule, Pattern } from '../api/types';
import { useToast } from '../components/Toast';

interface AutoRulesViewProps {
  accounts: Account[];
  rules: DirectoryRule[];
  patterns: Pattern[];
  onRefresh: () => Promise<void>;
  onNavigateAccounts: () => void;
}

export default function AutoRulesView({
  accounts = [],
  rules = [],
  patterns = [],
  onRefresh,
  onNavigateAccounts,
}: AutoRulesViewProps) {
  const { toast } = useToast();
  const [ruleDir, setRuleDir] = useState('');
  const [ruleAcct, setRuleAcct] = useState(accounts[0]?.name || '');
  const [patAcctID, setPatAcctID] = useState(accounts[0]?.id || '');
  const [patType, setPatType] = useState('org');
  const [patValue, setPatValue] = useState('');
  const [testURL, setTestURL] = useState('');
  const [testResult, setTestResult] = useState<DetectResult | null>(null);
  const [testErr, setTestErr] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!ruleAcct && accounts.length > 0) setRuleAcct(accounts[0].name);
    if (!patAcctID && accounts.length > 0) setPatAcctID(accounts[0].id);
  }, [accounts, ruleAcct, patAcctID]);

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault();
    const target = ruleAcct || accounts[0]?.name;
    if (!ruleDir.trim() || !target) return;
    setBusy(true);
    try {
      await addDirectoryRule(ruleDir.trim(), target);
      toast(`Added auto-switch folder rule for ${ruleDir.trim()}`, 'success');
      setRuleDir('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleAddPattern = async (e: React.FormEvent) => {
    e.preventDefault();
    const aid = patAcctID || accounts[0]?.id;
    if (!aid || !patValue.trim()) return;
    setBusy(true);
    try {
      await createPattern({
        account_id: aid,
        pattern_type: patType,
        pattern: patValue.trim(),
        priority: 8,
        is_enabled: true,
      });
      toast(`Added ${patType} pattern '${patValue.trim()}'`, 'success');
      setPatValue('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleTestURL = async (url: string) => {
    setTestURL(url);
    setTestErr('');
    if (!url.trim()) {
      setTestResult(null);
      return;
    }
    try {
      const res = await detectAccount(url.trim());
      setTestResult(res);
    } catch {
      setTestResult(null);
      setTestErr('No rule matched — will fall back to default account.');
    }
  };

  const acctName = (id: string) => accounts.find((a) => a.id === id)?.name || id.slice(0, 8);

  return (
    <div className="px-6 py-5 max-w-5xl mx-auto space-y-5">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
        <div>
          <h1 className="text-lg font-semibold text-app-text tracking-tight">
            Auto-Switch by Folder or URL
          </h1>
          <p className="text-xs text-app-muted mt-0.5">
            Automatically use the right Git account based on which folder a project lives in, or its repository URL when cloning.
          </p>
        </div>
        <span className="pill-accent shrink-0 font-mono">gitm rule add · gitm detect</span>
      </div>

      {accounts.length === 0 && (
        <div className="surface p-4 border-app-accent/35 flex items-center justify-between gap-3">
          <div className="text-xs text-app-muted">
            Import or create at least one Git profile before creating folder or URL automation rules.
          </div>
          <button onClick={onNavigateAccounts} className="btn-primary shrink-0">
            Configure Accounts →
          </button>
        </div>
      )}

      {/* How It Protects You (Compact 2-Pill Explainer) */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        <div className="surface p-3.5 flex items-start gap-3">
          <FolderGit2 className="w-4 h-4 text-app-accent-soft shrink-0 mt-0.5" />
          <div className="text-xs text-app-muted leading-relaxed">
            <strong className="text-app-text">Folder Rules ({rules.length}):</strong> Any Git project inside a matching parent folder automatically gets that account&apos;s name, email, and login.
          </div>
        </div>
        <div className="surface p-3.5 flex items-start gap-3">
          <Link2 className="w-4 h-4 text-emerald-500 shrink-0 mt-0.5" />
          <div className="text-xs text-app-muted leading-relaxed">
            <strong className="text-app-text">URL Rules ({patterns.length}):</strong> Matching org names or hosts automatically pick the right login whenever you run{' '}
            <code className="font-mono text-app-text">gitm clone</code>.
          </div>
        </div>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Card 1: Directory Auto-Switch Rules (includeIf) */}
        <div className="surface overflow-hidden">
          <div className="px-4 py-3 border-b border-app-border flex items-center justify-between">
            <span className="text-xs font-semibold text-app-text flex items-center gap-2">
              <GitBranch className="w-4 h-4 text-app-accent-soft" />
              Switch Automatically by Folder
            </span>
            <span className="text-[10px] font-mono text-app-dim">gitm rule add</span>
          </div>

          <form onSubmit={handleAddRule} className="p-3.5 border-b border-app-border space-y-2.5 bg-app-input/40">
            <div className="flex gap-2">
              <input
                value={ruleDir}
                onChange={(e) => setRuleDir(e.target.value)}
                placeholder="C:\Projects\Work or ~/work"
                className="input font-mono flex-1"
              />
              <button
                type="button"
                onClick={async () => {
                  try {
                    const d = await selectDirectory('Select Base Folder for Auto-Switch');
                    if (d) setRuleDir(d);
                  } catch (err) {
                    toast(String(err), 'error');
                  }
                }}
                className="btn-secondary px-2.5"
                title="Browse Folder"
              >
                <FolderOpen className="w-3.5 h-3.5" />
              </button>
            </div>
            <div className="flex gap-2">
              <select
                value={ruleAcct || accounts[0]?.name || ''}
                onChange={(e) => setRuleAcct(e.target.value)}
                className="select flex-1"
              >
                {accounts.length === 0 ? (
                  <option value="">No accounts saved</option>
                ) : (
                  accounts.map((a) => (
                    <option key={a.id} value={a.name}>
                      {a.name} ({a.email})
                    </option>
                  ))
                )}
              </select>
              <button type="submit" disabled={busy || accounts.length === 0 || !ruleDir.trim()} className="btn-primary">
                <Plus className="w-3.5 h-3.5" /> Add Rule
              </button>
            </div>
          </form>

          <div className="divide-y divide-app-border max-h-72 overflow-y-auto">
            {rules.length === 0 ? (
              <div className="p-6 text-center text-xs text-app-dim">
                No folder rules yet. Example: bind <code className="font-mono">~/Work</code> to your work account.
              </div>
            ) : (
              rules.map((r) => (
                <div key={r.directory} className="px-4 py-2.5 flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="text-xs font-mono text-app-text truncate">{r.directory}</div>
                    <div className="text-[11px] text-app-muted mt-0.5">
                      → {r.accountName} &lt;{r.email}&gt;
                    </div>
                  </div>
                  <button
                    type="button"
                    aria-label={`Remove folder rule ${r.directory}`}
                    onClick={async () => {
                      try {
                        await removeDirectoryRule(r.directory);
                        toast(`Removed folder rule ${r.directory}`, 'info');
                        await onRefresh();
                      } catch (err) {
                        toast(String(err), 'error');
                      }
                    }}
                    className="btn-ghost text-app-err p-1.5 shrink-0"
                    title="Remove rule"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              ))
            )}
          </div>
        </div>

        {/* Card 2: Smart URL Detection Patterns + Live Matcher */}
        <div className="surface overflow-hidden">
          <div className="px-4 py-3 border-b border-app-border flex items-center justify-between">
            <span className="text-xs font-semibold text-app-text flex items-center gap-2">
              <Sparkles className="w-4 h-4 text-emerald-500" />
              Match Account by Repo URL
            </span>
            <span className="text-[10px] font-mono text-app-dim">gitm detect</span>
          </div>

          <form onSubmit={handleAddPattern} className="p-3.5 border-b border-app-border space-y-2.5 bg-app-input/40">
            <div className="grid grid-cols-2 gap-2">
              <select
                value={patAcctID || accounts[0]?.id || ''}
                onChange={(e) => setPatAcctID(e.target.value)}
                className="select"
              >
                {accounts.length === 0 ? (
                  <option value="">No accounts saved</option>
                ) : (
                  accounts.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name}
                    </option>
                  ))
                )}
              </select>
              <select value={patType} onChange={(e) => setPatType(e.target.value)} className="select">
                <option value="org">Org / Username</option>
                <option value="domain">Website / Host</option>
                <option value="regex">URL Pattern</option>
                <option value="path">Folder Path</option>
              </select>
            </div>
            <div className="flex gap-2">
              <input
                value={patValue}
                onChange={(e) => setPatValue(e.target.value)}
                placeholder="e.g. my-company-org or gitlab.work.com"
                className="input font-mono flex-1"
              />
              <button type="submit" disabled={busy || accounts.length === 0 || !patValue.trim()} className="btn-primary">
                <Plus className="w-3.5 h-3.5" /> Add Pattern
              </button>
            </div>
          </form>

          <div className="divide-y divide-app-border max-h-52 overflow-y-auto">
            {patterns.length === 0 ? (
              <div className="p-6 text-center text-xs text-app-dim">
                No URL rules added yet. Import accounts from your PC to add org rules automatically.
              </div>
            ) : (
              patterns.map((p) => (
                <div key={p.id} className="px-4 py-2.5 flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="pill-accent">{p.pattern_type}</span>
                      <span className="text-xs font-mono text-app-text truncate">{p.pattern}</span>
                    </div>
                    <div className="text-[11px] text-app-muted mt-0.5">→ {acctName(p.account_id)}</div>
                  </div>
                  <button
                    type="button"
                    aria-label={`Delete URL pattern ${p.pattern}`}
                    onClick={async () => {
                      try {
                        await deletePattern(p.id);
                        toast('Removed URL pattern', 'info');
                        await onRefresh();
                      } catch (err) {
                        toast(String(err), 'error');
                      }
                    }}
                    className="btn-ghost text-app-err p-1.5 shrink-0"
                    title="Delete pattern"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              ))
            )}
          </div>

          {/* Interactive Live URL Rule Tester */}
          <div className="p-3.5 border-t border-app-border bg-app-input/40 space-y-2">
            <div className="text-[11px] font-medium text-app-muted flex items-center gap-1.5">
              <Search className="w-3 h-3" />
              Test Any Repo URL Right Now
            </div>
            <input
              value={testURL}
              onChange={(e) => handleTestURL(e.target.value)}
              placeholder="Paste URL (e.g. https://github.com/org/repo.git)..."
              className="input font-mono"
            />
            {testResult && (
              <div className="text-xs text-emerald-500 flex items-center gap-1.5">
                <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                Matched <strong>{testResult.account.name}</strong> ({Math.round(testResult.confidence * 100)}% via {testResult.pattern || 'auto'})
              </div>
            )}
            {testErr && !testResult && <div className="text-[11px] text-app-dim">{testErr}</div>}
          </div>
        </div>
      </div>
    </div>
  );
}
