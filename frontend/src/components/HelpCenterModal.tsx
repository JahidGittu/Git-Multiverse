import { useMemo, useState } from 'react';
import {
  ArrowRight,
  BookOpen,
  KeyRound,
  Laptop,
  Search,
  ShieldCheck,
  Sparkles,
  Wrench,
} from 'lucide-react';
import Modal from './Modal';

interface HelpCenterModalProps {
  open: boolean;
  onClose: () => void;
  onOpenDiagnostics: () => void;
  onOpenAccounts: () => void;
  onOpenDevices: () => void;
}

interface GuideEntry {
  id: string;
  topic: 'getting-started' | 'accounts' | 'security' | 'devices';
  title: string;
  summary: string;
  steps: string[];
}

const TOPICS = [
  {
    id: 'getting-started' as const,
    title: 'Getting started',
    desc: 'Installation, setup and first repository',
    icon: Sparkles,
    well: 'well-indigo',
  },
  {
    id: 'accounts' as const,
    title: 'Accounts & identity',
    desc: 'Account setup, SSH and identity rules',
    icon: KeyRound,
    well: 'well-ok',
  },
  {
    id: 'security' as const,
    title: 'Security & secrets',
    desc: 'Environment locks and protection',
    icon: ShieldCheck,
    well: 'well-warn',
  },
  {
    id: 'devices' as const,
    title: 'Devices & recovery',
    desc: 'Transfers, shelf, backup and restore',
    icon: Laptop,
    well: 'well-slate',
  },
];

const GUIDES: GuideEntry[] = [
  {
    id: 'wrong-account',
    topic: 'accounts',
    title: 'How do I prevent the wrong Git account from being used?',
    summary: 'Identity locks, folder rules (includeIf), and per-repo credential isolation.',
    steps: [
      'Save Personal, Work, and Client profiles under Accounts & Rules.',
      'Enable Per-Repo Push Auth in Repository Workspace -> Identity & Auth.',
      'Bind entire parent folders (like ~/Work or ~/Client) under Auto-Switch Rules so newly cloned repos inherit the right identity automatically.',
    ],
  },
  {
    id: 'protect-env',
    topic: 'security',
    title: 'How do I protect my .env files?',
    summary: 'Secret guards, .env.gitm encryption, and masked environment comparison.',
    steps: [
      'Open any repository Workspace -> .env & Secrets.',
      'Enable Auto-Encrypt Vault on Commit (.env.gitm) or click Lock & Encrypt so plaintext secrets never leave your disk.',
      'Use Compare Environments to audit Dev vs Staging vs Production variable coverage safely without exposing raw secret strings.',
    ],
  },
  {
    id: 'handoff-work',
    topic: 'devices',
    title: 'How do I move unfinished work to another computer?',
    summary: 'Create an encrypted .gmshelf work package or push safely via private GitHub vault.',
    steps: [
      'Go to Devices & Sync and pick only the repositories you explicitly allowlist in Sync Scope.',
      'Pair your second device via Device Pairing or sign into the same private GitHub account vault.',
      'Before applying incoming edits on the destination machine, review changed files and resolve any conflicts safely without silent overwrites.',
    ],
  },
  {
    id: 'push-failed',
    topic: 'getting-started',
    title: 'Why did my push fail (HTTP 403 / workflow scope / SSH)?',
    summary: 'Authentication, remote access, token permissions, and push guard recovery.',
    steps: [
      'Open Diagnose from the top bar or click Inspect Repository Issues.',
      'If GitHub blocked a workflow push or SSH upload, open Accounts & Rules -> ... -> Permissions & Scopes... (or run gitm auth refresh) to upgrade workflow / admin:public_key cleanly.',
      'Run Rule Simulation inside Rules & Policies before pushing to preview secret or identity blocks.',
    ],
  },
];

const SHORTCUTS = [
  ['Open command palette', 'Ctrl + K'],
  ['Open activity drawer', 'Ctrl + J'],
  ['Toggle explorer', 'Ctrl + B'],
  ['Show / hide help', 'F1'],
  ['Zoom in / out / reset', 'Ctrl + = / - / 0'],
];

export default function HelpCenterModal({
  open,
  onClose,
  onOpenDiagnostics,
  onOpenAccounts,
  onOpenDevices,
}: HelpCenterModalProps) {
  const [query, setQuery] = useState('');
  const [activeTopic, setActiveTopic] = useState<string>('all');
  const [expandedId, setExpandedId] = useState<string>('wrong-account');

  const filteredGuides = useMemo(() => {
    const q = query.trim().toLowerCase();
    return GUIDES.filter((g) => {
      if (activeTopic !== 'all' && g.topic !== activeTopic) return false;
      if (!q) return true;
      return (
        g.title.toLowerCase().includes(q) ||
        g.summary.toLowerCase().includes(q) ||
        g.steps.some((s) => s.toLowerCase().includes(q))
      );
    });
  }, [query, activeTopic]);

  return (
    <Modal open={open} onClose={onClose} title="Help Center — How GitMultiverse Works" width="max-w-3xl">
      <div className="space-y-5 text-xs">
        {/* Search Hero */}
        <div className="p-4 rounded-[10px] bg-app-input border border-app-border space-y-3">
          <div className="flex items-start justify-between gap-3 flex-wrap">
            <div>
              <h3 className="text-sm font-bold text-app-text">Find answers and learn GitMultiverse</h3>
              <p className="text-app-muted mt-0.5">Guides, CLI workflows, and push/identity troubleshooting for your workspace.</p>
            </div>
            <button
              type="button"
              onClick={() => {
                onClose();
                onOpenDiagnostics();
              }}
              className="btn-secondary py-1 text-xs"
            >
              <Wrench className="w-3.5 h-3.5 text-app-accent" /> Open Diagnostics
            </button>
          </div>
          <div className="relative">
            <Search className="w-3.5 h-3.5 text-app-dim absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search for a feature, command, or error (e.g., 403, .env, workflow, handoff)..."
              className="input pl-8"
            />
          </div>
        </div>

        {/* Browse Topics */}
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <span className="text-[11px] font-bold uppercase tracking-wider text-app-dim">Browse topics</span>
            {activeTopic !== 'all' && (
              <button type="button" onClick={() => setActiveTopic('all')} className="btn-ghost py-0.5 text-[11px]">
                Show all topics
              </button>
            )}
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2.5">
            {TOPICS.map((t) => {
              const Icon = t.icon;
              const active = activeTopic === t.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => setActiveTopic((cur) => (cur === t.id ? 'all' : t.id))}
                  className={`p-3 rounded-[10px] border text-left transition-colors ${
                    active
                      ? 'border-app-accent bg-app-selected/60'
                      : 'border-app-border bg-app-surface hover:bg-app-hover'
                  }`}
                >
                  <div className={`w-8 h-8 rounded-[8px] flex items-center justify-center mb-2 ${t.well}`}>
                    <Icon className="w-4 h-4" />
                  </div>
                  <div className="font-semibold text-app-text">{t.title}</div>
                  <div className="text-[11px] text-app-muted mt-0.5 leading-snug">{t.desc}</div>
                </button>
              );
            })}
          </div>
        </div>

        {/* Popular Guides + Keyboard Shortcuts */}
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
          <div className="lg:col-span-7 space-y-2">
            <div className="text-[11px] font-bold uppercase tracking-wider text-app-dim">Popular guides</div>
            {filteredGuides.length === 0 ? (
              <div className="surface p-5 text-center text-app-muted">
                No guides matched &ldquo;{query}&rdquo;.
              </div>
            ) : (
              <div className="surface divide-y divide-app-border">
                {filteredGuides.map((g) => {
                  const expanded = expandedId === g.id || query.trim() !== '';
                  return (
                    <div key={g.id} className="p-3">
                      <button
                        type="button"
                        onClick={() => setExpandedId((cur) => (cur === g.id ? '' : g.id))}
                        className="w-full text-left flex items-start justify-between gap-2"
                      >
                        <div>
                          <div className="font-semibold text-app-text">{g.title}</div>
                          <div className="text-[11px] text-app-muted mt-0.5">{g.summary}</div>
                        </div>
                        <BookOpen className="w-3.5 h-3.5 text-app-accent shrink-0 mt-0.5" />
                      </button>
                      {expanded && (
                        <ol className="mt-2.5 pt-2.5 border-t border-app-border space-y-1.5 text-[11px] text-app-text list-decimal list-inside">
                          {g.steps.map((s, idx) => (
                            <li key={idx} className="leading-relaxed">
                              {s}
                            </li>
                          ))}
                        </ol>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          <div className="lg:col-span-5 space-y-3">
            <div className="text-[11px] font-bold uppercase tracking-wider text-app-dim">Keyboard shortcuts</div>
            <div className="surface divide-y divide-app-border">
              {SHORTCUTS.map(([label, key]) => (
                <div key={label} className="px-3 py-2 flex items-center justify-between gap-2">
                  <span className="text-app-muted">{label}</span>
                  <span className="kbd">{key}</span>
                </div>
              ))}
            </div>

            <div className="surface p-3 space-y-2">
              <div className="font-semibold text-app-text">Jump directly to common tools</div>
              <div className="flex flex-col gap-1.5">
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    onOpenAccounts();
                  }}
                  className="btn-secondary justify-between py-1 text-xs"
                >
                  <span>Accounts &amp; Permission Manager</span>
                  <ArrowRight className="w-3.5 h-3.5" />
                </button>
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    onOpenDevices();
                  }}
                  className="btn-secondary justify-between py-1 text-xs"
                >
                  <span>Devices &amp; Sync Transfers</span>
                  <ArrowRight className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </Modal>
  );
}
