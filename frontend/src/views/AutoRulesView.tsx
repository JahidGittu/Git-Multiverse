import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  FolderGit2,
  FolderOpen,
  GitBranch,
  Link2,
  Loader2,
  Plus,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
} from 'lucide-react';
import StatusPill from '../components/StatusPill';
import {
  addDirectoryRule,
  createPattern,
  deletePattern,
  detectAccount,
  matchDirectoryRuleForPath,
  pruneStaleDirectoryRules,
  removeDirectoryRule,
  selectDirectory,
  simulateRepoRules,
} from '../api';
import type { Account, DetectResult, DirectoryRule, Pattern, RuleSimulationReport } from '../api/types';
import { useToast } from '../components/Toast';

interface AutoRulesViewProps {
  accounts: Account[];
  rules: DirectoryRule[];
  patterns: Pattern[];
  onRefresh: () => Promise<void>;
  onNavigateAccounts: () => void;
  embedded?: boolean;
}

const PATTERN_TYPE_LABELS: Record<string, string> = {
  org: 'Org / Owner',
  domain: 'Host',
  regex: 'URL Pattern',
  path: 'Folder Path',
};

export default function AutoRulesView({
  accounts = [],
  rules = [],
  patterns = [],
  onRefresh,
  onNavigateAccounts,
  embedded = false,
}: AutoRulesViewProps) {
  const { toast } = useToast();
  const [ruleDir, setRuleDir] = useState('');
  const [ruleAcct, setRuleAcct] = useState(accounts[0]?.name || '');
  const [patAcctID, setPatAcctID] = useState(accounts[0]?.id || '');
  const [patType, setPatType] = useState('org');
  const [patValue, setPatValue] = useState('');
  const [patPriority, setPatPriority] = useState(8);
  const [testQuery, setTestQuery] = useState('');
  const [testResult, setTestResult] = useState<DetectResult | null>(null);
  const [testFolderRule, setTestFolderRule] = useState<DirectoryRule | null>(null);
  const [testErr, setTestErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [simRepoDir, setSimRepoDir] = useState('');
  const [simLoading, setSimLoading] = useState(false);
  const [simReport, setSimReport] = useState<RuleSimulationReport | null>(null);

  useEffect(() => {
    if (!ruleAcct && accounts.length > 0) setRuleAcct(accounts[0].name);
    if (!patAcctID && accounts.length > 0) setPatAcctID(accounts[0].id);
  }, [accounts, ruleAcct, patAcctID]);

  const staleCount = rules.filter((r) => r.exists === false).length;

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault();
    const target = ruleAcct || accounts[0]?.name;
    if (!ruleDir.trim() || !target) return;
    setBusy(true);
    try {
      await addDirectoryRule(ruleDir.trim(), target);
      toast(`Added folder rule for ${ruleDir.trim()}`, 'success');
      setRuleDir('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handlePruneStale = async () => {
    setBusy(true);
    try {
      const removed = await pruneStaleDirectoryRules();
      toast(
        removed > 0 ? `Cleaned up ${removed} missing folder rule(s)` : 'No stale folder rules found',
        removed > 0 ? 'success' : 'info'
      );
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
        priority: patPriority,
        is_enabled: true,
      });
      toast(`Added ${PATTERN_TYPE_LABELS[patType] || patType} rule '${patValue.trim()}'`, 'success');
      setPatValue('');
      await onRefresh();
    } catch (err) {
      toast(String(err), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleTestFolderOrURL = async (raw: string) => {
    setTestQuery(raw);
    setTestErr('');
    setTestResult(null);
    setTestFolderRule(null);
    const q = raw.trim();
    if (!q) return;

    const looksLikePath =
      q.startsWith('~/') ||
      q.startsWith('~\\') ||
      q.startsWith('/') ||
      /^[a-zA-Z]:[\\/]/.test(q);

    if (looksLikePath) {
      try {
        const matched = await matchDirectoryRuleForPath(q);
        if (matched) {
          setTestFolderRule(matched);
        } else {
          setTestErr('No folder rule covers this directory (uses global fallback unless locally configured).');
        }
      } catch {
        setTestErr('Could not check this directory path.');
      }
      return;
    }

    try {
      const res = await detectAccount(q);
      setTestResult(res);
    } catch {
      setTestErr('No URL rule matched — clone will prompt or use default account.');
    }
  };

  const acctName = (id: string) => {
    const found = accounts.find((a) => a.id === id);
    return found ? `${found.name} [${found.provider}]` : id.slice(0, 8);
  };

  return (
    <div className={embedded ? 'space-y-4' : 'px-6 py-5 max-w-5xl mx-auto space-y-5'}>
      {!embedded && (
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-3.5 border-b border-app-border">
          <div>
            <h1 className="text-lg font-semibold text-app-text tracking-tight">
              Auto-Switch Rules
            </h1>
            <p className="text-xs text-app-muted mt-0.5">
              Automatically pick accounts by parent folder or repository clone URL.
            </p>
          </div>
          <span className="pill-accent shrink-0 font-mono">gitm rule add · gitm detect</span>
        </div>
      )}

      {accounts.length === 0 && (
        <div className="surface p-4 border-app-accent/35 flex items-center justify-between gap-3">
          <div className="text-xs text-app-muted">
            Add or import at least one Git account before creating auto-switch rules.
          </div>
          <button type="button" onClick={onNavigateAccounts} className="btn-primary shrink-0">
            Go to Saved Accounts →
          </button>
        </div>
      )}

      {/* Clear 1-Line Rule Precedence Explainer */}
      <div className="surface p-3 text-xs text-app-muted flex items-center gap-2">
        <FolderGit2 className="w-4 h-4 text-app-accent-soft shrink-0" />
        <span>
          <strong className="text-app-text">Rule Precedence:</strong> URL rules choose the login during{' '}
          <code className="font-mono text-app-text">gitm clone</code>; Folder rules switch identities automatically inside local folders; Project Details overrides both.
        </span>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
        {/* Card 1: Folder Rules (includeIf) */}
        <div className="surface overflow-hidden">
          <div className="px-4 py-3 border-b border-app-border flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-app-text flex items-center gap-2">
              <GitBranch className="w-4 h-4 text-app-accent-soft" />
              Folder Rules ({rules.length})
            </span>
            {staleCount > 0 ? (
              <button
                type="button"
                disabled={busy}
                onClick={handlePruneStale}
                className="btn-secondary py-1 text-xs text-app-warn border-app-warn/40"
              >
                Prune Missing ({staleCount})
              </button>
            ) : (
              <span className="text-[11px] font-mono text-app-dim">includeIf</span>
            )}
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
                aria-label="Browse base folder for auto-switch rule"
                onClick={async () => {
                  try {
                    const d = await selectDirectory('Select Base Folder for Auto-Switch');
                    if (d) setRuleDir(d);
                  } catch (err) {
                    toast(String(err), 'error');
                  }
                }}
                className="btn-secondary px-2.5 shrink-0"
              >
                <FolderOpen className="w-3.5 h-3.5" />
                Browse
              </button>
            </div>
            <div className="flex gap-2">
              <select
                aria-label="Account for folder rule"
                value={ruleAcct || accounts[0]?.name || ''}
                onChange={(e) => setRuleAcct(e.target.value)}
                className="select flex-1"
              >
                {accounts.length === 0 ? (
                  <option value="">No accounts saved</option>
                ) : (
                  accounts.map((a) => (
                    <option key={a.id} value={a.name}>
                      {a.name} ({a.email}) [{a.provider}]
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
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="text-xs font-mono text-app-text truncate">{r.directory}</span>
                      {r.exists === false && <StatusPill tone="warn" label="Missing Folder" />}
                    </div>
                    <div className="text-xs text-app-muted mt-0.5 truncate">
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

        {/* Card 2: Clone URL Rules + Unified Tester */}
        <div className="surface overflow-hidden">
          <div className="px-4 py-3 border-b border-app-border flex items-center justify-between">
            <span className="text-xs font-semibold text-app-text flex items-center gap-2">
              <Link2 className="w-4 h-4 text-app-ok" />
              URL Clone Rules ({patterns.length})
            </span>
            <span className="text-[11px] font-mono text-app-dim">gitm clone / detect</span>
          </div>

          <form onSubmit={handleAddPattern} className="p-3.5 border-b border-app-border space-y-2.5 bg-app-input/40">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <select
                aria-label="Account for URL clone rule"
                value={patAcctID || accounts[0]?.id || ''}
                onChange={(e) => setPatAcctID(e.target.value)}
                className="select sm:col-span-2"
              >
                {accounts.length === 0 ? (
                  <option value="">No accounts saved</option>
                ) : (
                  accounts.map((a) => (
                    <option key={a.id} value={a.id}>
                      {a.name} ({a.email}) [{a.provider}]
                    </option>
                  ))
                )}
              </select>
              <select
                aria-label="URL rule match type"
                value={patType}
                onChange={(e) => setPatType(e.target.value)}
                className="select"
              >
                <option value="org">Org / Owner</option>
                <option value="domain">Website / Host</option>
                <option value="regex">URL Pattern</option>
              </select>
            </div>
            <div className="flex gap-2">
              <input
                value={patValue}
                onChange={(e) => setPatValue(e.target.value)}
                placeholder="e.g. my-company-org or gitlab.work.com"
                className="input font-mono flex-1"
              />
              <select
                aria-label="Rule priority"
                value={patPriority}
                onChange={(e) => setPatPriority(Number(e.target.value))}
                className="select w-28 shrink-0"
                title="Higher priority wins when multiple URL rules match"
              >
                <option value={10}>Priority 10</option>
                <option value={8}>Priority 8</option>
                <option value={5}>Priority 5</option>
              </select>
              <button type="submit" disabled={busy || accounts.length === 0 || !patValue.trim()} className="btn-primary shrink-0">
                <Plus className="w-3.5 h-3.5" /> Add URL Rule
              </button>
            </div>
          </form>

          <div className="divide-y divide-app-border max-h-52 overflow-y-auto">
            {patterns.length === 0 ? (
              <div className="p-6 text-center text-xs text-app-dim">
                No URL clone rules added yet. Add org names or custom Git hosts above.
              </div>
            ) : (
              patterns.map((p) => (
                <div key={p.id} className="px-4 py-2.5 flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="pill-accent">{PATTERN_TYPE_LABELS[p.pattern_type] || p.pattern_type}</span>
                      <span className="text-xs font-mono text-app-text truncate">{p.pattern}</span>
                      <span className="text-[11px] text-app-dim font-mono">p{p.priority}</span>
                    </div>
                    <div className="text-xs text-app-muted mt-0.5 truncate">→ {acctName(p.account_id)}</div>
                  </div>
                  <button
                    type="button"
                    aria-label={`Delete URL rule ${p.pattern}`}
                    onClick={async () => {
                      try {
                        await deletePattern(p.id);
                        toast('Removed URL rule', 'info');
                        await onRefresh();
                      } catch (err) {
                        toast(String(err), 'error');
                      }
                    }}
                    className="btn-ghost text-app-err p-1.5 shrink-0"
                    title="Delete URL rule"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              ))
            )}
          </div>

          {/* Live Tester for BOTH Folder Path & Repo URL */}
          <div className="p-3.5 border-t border-app-border bg-app-input/40 space-y-2">
            <div className="text-xs font-medium text-app-muted flex items-center gap-1.5">
              <Search className="w-3.5 h-3.5" />
              Test Folder or Repo URL Right Now
            </div>
            <div className="flex gap-2">
              <input
                value={testQuery}
                onChange={(e) => void handleTestFolderOrURL(e.target.value)}
                placeholder="Paste repo URL (https://...) or folder path (~/work/app)..."
                className="input font-mono flex-1"
              />
              <button
                type="button"
                aria-label="Pick folder to test rules"
                onClick={async () => {
                  const d = await selectDirectory('Select Project Folder to Test Rule');
                  if (d) void handleTestFolderOrURL(d);
                }}
                className="btn-secondary px-2.5 shrink-0"
                title="Browse local folder to test Folder Rules"
              >
                <FolderOpen className="w-3.5 h-3.5" />
              </button>
            </div>
            {testFolderRule && (
              <div className="text-xs text-app-ok flex items-center gap-1.5">
                <CheckCircle2 className="w-3.5 h-3.5 shrink-0" />
                <span>
                  Matched Folder Rule: <strong>{testFolderRule.accountName}</strong> &lt;{testFolderRule.email}&gt; ({testFolderRule.directory})
                </span>
              </div>
            )}
            {testResult && (
              <div className="text-xs text-app-ok flex items-center gap-1.5">
                <Sparkles className="w-3.5 h-3.5 shrink-0" />
                <span>
                  Matched URL Rule: <strong>{testResult.account.name}</strong> ({Math.round(testResult.confidence * 100)}% via {testResult.pattern || 'auto'})
                </span>
              </div>
            )}
            {testErr && !testResult && !testFolderRule && (
              <div className="text-xs text-app-dim flex items-center gap-1.5">
                <AlertTriangle className="w-3.5 h-3.5 shrink-0 text-app-warn" />
                <span>{testErr}</span>
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Rule Precedence & Dry-Run Rule Simulation (Design Specs download (92)-(93).svg) */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-start">
        <div className="lg:col-span-5 surface overflow-hidden">
          <div className="px-4 py-3 border-b border-app-border">
            <div className="text-xs font-semibold text-app-text flex items-center gap-2">
              <ShieldCheck className="w-4 h-4 text-app-accent" />
              Rule Precedence Policy
            </div>
            <p className="text-[11px] text-app-muted mt-0.5">
              Evaluation scope: Repository → User → Default. Security blocks never yield to lower-priority overrides.
            </p>
          </div>
          <div className="p-4 space-y-2 text-xs">
            {[
              ['01 · HIGHEST PRIORITY', 'Block .env and secret key material', 'ok'],
              ['02 · IDENTITY GUARD', 'Require matching repository commit identity', 'ok'],
              ['03 · SIZE POLICY', 'Warn on large binaries (>50MB) / block >95MB', 'info'],
            ].map(([pri, title, tone]) => (
              <div key={pri} className="p-3 rounded-[8px] bg-app-input border border-app-border flex items-center justify-between gap-2">
                <div>
                  <div className="text-[10px] font-bold tracking-wider text-app-dim">{pri}</div>
                  <div className="font-medium text-app-text mt-0.5">{title}</div>
                </div>
                <StatusPill tone={tone as 'ok' | 'info'} label="Enabled" />
              </div>
            ))}
          </div>
        </div>

        <div className="lg:col-span-7 surface overflow-hidden">
          <div className="px-4 py-3 border-b border-app-border flex flex-wrap items-center justify-between gap-2">
            <div>
              <div className="text-xs font-semibold text-app-text">Rule Simulation (Dry-Run)</div>
              <p className="text-[11px] text-app-muted">
                Test security &amp; identity rules on a repository without modifying any files or creating a commit.
              </p>
            </div>
          </div>
          <div className="p-4 space-y-3 text-xs">
            <div className="flex gap-2">
              <input
                value={simRepoDir}
                onChange={(e) => setSimRepoDir(e.target.value)}
                placeholder="Choose or paste repository path to simulate..."
                className="input font-mono flex-1"
              />
              <button
                type="button"
                onClick={async () => {
                  const picked = await selectDirectory('Select Repository to Simulate Rules');
                  if (picked) setSimRepoDir(picked);
                }}
                className="btn-secondary shrink-0"
              >
                <FolderOpen className="w-3.5 h-3.5" /> Browse
              </button>
              <button
                type="button"
                disabled={!simRepoDir.trim() || simLoading}
                onClick={async () => {
                  setSimLoading(true);
                  try {
                    setSimReport(await simulateRepoRules(simRepoDir.trim()));
                  } catch (err) {
                    toast(String(err), 'error');
                  } finally {
                    setSimLoading(false);
                  }
                }}
                className="btn-primary shrink-0"
              >
                {simLoading && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
                Simulate
              </button>
            </div>

            {simReport && (
              <div className="space-y-2.5">
                <div className="grid grid-cols-3 gap-2">
                  <div className="p-2.5 rounded-[8px] bg-app-input border border-app-border">
                    <div className="text-[10px] text-app-dim uppercase">Files Checked</div>
                    <div className="text-base font-bold tabular-nums text-app-text">{simReport.filesChecked}</div>
                  </div>
                  <div className="p-2.5 rounded-[8px] bg-app-err/10 border border-app-err/30">
                    <div className="text-[10px] text-app-err uppercase">Would Block</div>
                    <div className="text-base font-bold tabular-nums text-app-err">{simReport.wouldBlock}</div>
                  </div>
                  <div className="p-2.5 rounded-[8px] bg-app-warn/10 border border-app-warn/30">
                    <div className="text-[10px] text-app-warn uppercase">Would Warn</div>
                    <div className="text-base font-bold tabular-nums text-app-warn">{simReport.wouldWarn}</div>
                  </div>
                </div>
                {simReport.matches.length === 0 ? (
                  <div className="p-3 rounded-[8px] bg-app-ok/10 border border-app-ok/30 text-app-ok font-medium">
                    Simulation clean — zero blocking rules or warnings matched.
                  </div>
                ) : (
                  <div className="divide-y divide-app-border border border-app-border rounded-[8px] max-h-48 overflow-y-auto">
                    {simReport.matches.map((m, idx) => (
                      <div key={idx} className="px-3 py-2 flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="font-mono text-app-text truncate">{m.path}</div>
                          <div className="text-[11px] text-app-muted">{m.detail}</div>
                        </div>
                        <StatusPill tone={m.severity === 'block' ? 'critical' : 'warn'} label={m.severity === 'block' ? 'Would block' : 'Would warn'} />
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}
