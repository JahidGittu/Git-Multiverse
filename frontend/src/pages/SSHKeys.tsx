import { useEffect, useState } from 'react';
import { getSSHKeys, generateSSHKey, deleteSSHKey } from '../api';
import type { SSHKey } from '../api/types';
import Modal from '../components/Modal';
import { useToast } from '../components/Toast';

export default function SSHKeys() {
  const [keys, setKeys] = useState<SSHKey[]>([]);
  const [loading, setLoading] = useState(true);
  const [showGen, setShowGen] = useState(false);
  const [selected, setSelected] = useState<SSHKey | null>(null);
  const { toast } = useToast();

  const load = () => {
    getSSHKeys().then(setKeys).catch(() => toast('Failed to load keys', 'error')).finally(() => setLoading(false));
  };
  useEffect(load, []);

  const handleDelete = async (key: SSHKey) => {
    if (!confirm(`Delete SSH key "${key.name}"?`)) return;
    try {
      await deleteSSHKey(key.id);
      toast('SSH key deleted', 'success');
      load();
      if (selected?.id === key.id) setSelected(null);
    } catch { toast('Failed to delete key', 'error'); }
  };

  return (
    <div className="fade-in space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="page-title">SSH Key Vault</h1>
          <p className="text-sm text-brand-text-secondary mt-1">Manage your SSH keys with AES-256-GCM encryption</p>
        </div>
        <button className="btn-primary" onClick={() => setShowGen(true)}>+ Generate Key</button>
      </div>

      <div className="flex gap-5">
        <div className="flex-1 space-y-2">
          {loading ? (
            [...Array(3)].map((_, i) => <div key={i} className="skeleton h-20 rounded-xl" />)
          ) : keys.length === 0 ? (
            <div className="card text-center py-12">
              <div className="w-16 h-16 mx-auto rounded-full bg-brand-accent/10 flex items-center justify-center mb-4">
                <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="#6366F1" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                  <path d="m21 2-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 7.777-7.777zm0 0L15.5 7.5m0 0 3 3L22 7l-3-3m-3.5 3.5L19 4"/>
                </svg>
              </div>
              <p className="text-brand-text-secondary">No SSH keys yet</p>
              <button className="btn-primary mt-4" onClick={() => setShowGen(true)}>Generate your first key</button>
            </div>
          ) : (
            keys.map((key) => (
              <div
                key={key.id}
                className={`card-hover cursor-pointer flex items-center gap-4 ${selected?.id === key.id ? 'border-brand-accent' : ''}`}
                onClick={() => setSelected(key)}
              >
                <div className="w-10 h-10 rounded-lg bg-brand-accent/10 flex items-center justify-center text-brand-accent">
                  <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                    <path d="m21 2-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 7.777-7.777zm0 0L15.5 7.5m0 0 3 3L22 7l-3-3m-3.5 3.5L19 4"/>
                  </svg>
                </div>
                <div className="flex-1 min-w-0">
                  <p className="font-semibold text-brand-text-primary">{key.name}</p>
                  <p className="text-xs text-brand-text-secondary font-mono truncate">{key.fingerprint}</p>
                </div>
                <span className="badge-accent">{key.key_type}</span>
              </div>
            ))
          )}
        </div>

        {selected && (
          <div className="w-[380px] card slide-right space-y-4">
            <h3 className="font-bold text-brand-text-primary">{selected.name}</h3>
            <div className="space-y-3 text-sm">
              <DetailRow label="Type" value={selected.key_type.toUpperCase()} />
              <DetailRow label="Fingerprint" value={selected.fingerprint} mono />
              <DetailRow label="Created" value={new Date(selected.created_at).toLocaleDateString()} />
              <DetailRow label="Last Used" value={selected.last_used ? new Date(selected.last_used).toLocaleDateString() : 'Never'} />
            </div>
            <div>
              <label className="label">Public Key</label>
              <textarea className="input h-24 font-mono text-xs resize-none" readOnly value={selected.public_key} />
            </div>
            <div className="flex gap-2">
              <button className="btn-secondary flex-1" onClick={() => { navigator.clipboard.writeText(selected.public_key); toast('Public key copied!', 'success'); }}>
                Copy Public Key
              </button>
              <button className="btn-danger" onClick={() => handleDelete(selected)}>Delete</button>
            </div>
          </div>
        )}
      </div>

      <GenerateKeyModal open={showGen} onClose={() => setShowGen(false)} onGenerated={() => { load(); setShowGen(false); }} />
    </div>
  );
}

function GenerateKeyModal({ open, onClose, onGenerated }: { open: boolean; onClose: () => void; onGenerated: () => void }) {
  const [name, setName] = useState('');
  const [keyType, setKeyType] = useState('ed25519');
  const [generating, setGenerating] = useState(false);
  const { toast } = useToast();

  const handleGen = async () => {
    if (!name) { toast('Key name is required', 'warning'); return; }
    setGenerating(true);
    try {
      await generateSSHKey(name, keyType);
      toast('SSH key generated', 'success');
      onGenerated();
      setName('');
    } catch { toast('Failed to generate key', 'error'); }
    setGenerating(false);
  };

  return (
    <Modal open={open} onClose={onClose} title="Generate SSH Key">
      <div className="space-y-4">
        <div>
          <label className="label">Key Name *</label>
          <input className="input" placeholder="e.g. work-github" value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div>
          <label className="label">Key Type</label>
          <div className="flex gap-3">
            {['ed25519', 'rsa'].map((t) => (
              <button key={t} className={`flex-1 py-2 px-4 rounded-lg border text-sm font-medium transition-all ${keyType === t ? 'border-brand-accent bg-brand-accent/10 text-brand-accent' : 'border-brand-border text-brand-text-secondary hover:border-brand-accent/50'}`} onClick={() => setKeyType(t)}>
                {t.toUpperCase()}
                {t === 'ed25519' && <span className="block text-[10px] mt-0.5 opacity-70">Recommended</span>}
              </button>
            ))}
          </div>
        </div>
        <div className="flex justify-end gap-2 pt-2">
          <button className="btn-ghost" onClick={onClose}>Cancel</button>
          <button className="btn-primary" onClick={handleGen} disabled={generating}>{generating ? 'Generating...' : 'Generate Key'}</button>
        </div>
      </div>
    </Modal>
  );
}

function DetailRow({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div>
      <span className="text-brand-text-secondary text-xs">{label}</span>
      <p className={`text-brand-text-primary truncate ${mono ? 'font-mono text-xs' : ''}`}>{value}</p>
    </div>
  );
}
