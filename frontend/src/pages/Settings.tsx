import { useEffect, useState } from 'react';
import { getSettings, updateSettings, getSystemInfo, removeUserCompletely, createBackup, restoreBackup } from '../api';
import type { AppSettings, SystemInfo } from '../api/types';
import { useToast } from '../components/Toast';

export default function Settings() {
  const [settings, setSettings] = useState<AppSettings | null>(null);
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [loading, setLoading] = useState(true);
  const { toast } = useToast();

  useEffect(() => {
    Promise.all([getSettings(), getSystemInfo()])
      .then(([s, i]) => { setSettings(s); setSysInfo(i); })
      .catch(() => {})
      .finally(() => setLoading(false));
  }, []);

  const handleSave = async () => {
    if (!settings) return;
    try {
      await updateSettings(settings);
      toast('Settings saved', 'success');
    } catch { toast('Failed to save settings', 'error'); }
  };

  const handleResetApp = async () => {
    if (!confirm(
      'This will completely remove all Git accounts from your device:\n\n' +
      'WILL REMOVE:\n' +
      '• Account identity profiles\n' +
      '• SSH keys (from database AND ~/.ssh/)\n' +
      '• Global .gitconfig (user.name, user.email)\n' +
      '• Stored Git credentials (Windows Credential Manager)\n' +
      '• Detection patterns, clone history, audit logs\n' +
      '• App config directory\n\n' +
      'WILL NOT TOUCH:\n' +
      '• Your Git repositories and project files\n' +
      '• Your code, commits, branches\n\n' +
      'This cannot be undone. Continue?'
    )) return;
    if (prompt('Type DELETE to confirm:') !== 'DELETE') return;
    try {
      await removeUserCompletely();
      toast('All account data removed. Your repositories are untouched.', 'success');
    } catch { toast('Failed to remove data', 'error'); }
  };

  if (loading) return <div className="space-y-4">{[...Array(4)].map((_, i) => <div key={i} className="skeleton h-20 rounded-xl" />)}</div>;

  return (
    <div className="fade-in space-y-6">
      <h1 className="page-title">Settings</h1>

      {/* General */}
      <div className="card space-y-4">
        <h2 className="section-title flex items-center gap-2">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8"><circle cx="12" cy="12" r="3"/><path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/></svg>
          General
        </h2>
        <ToggleRow label="Auto Start" description="Launch GitMultiverse when Windows starts" checked={settings?.autoStart ?? false}
          onChange={(v) => setSettings(settings ? { ...settings, autoStart: v } : null)} />
        <ToggleRow label="Minimize to Tray" description="Minimize to system tray instead of closing" checked={settings?.minimizeToTray ?? false}
          onChange={(v) => setSettings(settings ? { ...settings, minimizeToTray: v } : null)} />
        <ToggleRow label="Auto Detection" description="Automatically detect accounts for repositories" checked={settings?.autoDetect ?? true}
          onChange={(v) => setSettings(settings ? { ...settings, autoDetect: v } : null)} />
      </div>

      {/* System Info */}
      <div className="card space-y-4">
        <h2 className="section-title flex items-center gap-2">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8"><rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8m-4-4v4"/></svg>
          System Information
        </h2>
        <div className="grid grid-cols-2 gap-3 text-sm">
          <InfoRow label="OS" value={`${sysInfo?.os ?? '-'} / ${sysInfo?.arch ?? '-'}`} />
          <InfoRow label="Git Version" value={sysInfo?.gitVersion ?? '-'} />
          <InfoRow label="App Version" value={sysInfo?.appVersion ?? '-'} />
          <InfoRow label="Go Version" value={sysInfo?.goVersion ?? '-'} />
          <InfoRow label="Install Path" value={sysInfo?.installPath ?? '-'} />
          <InfoRow label="Config Path" value={sysInfo?.configPath ?? '-'} />
          <InfoRow label="Database" value={sysInfo?.databasePath ?? '-'} />
        </div>
      </div>

      {/* Backup & Restore */}
      <div className="card space-y-4">
        <h2 className="section-title flex items-center gap-2">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>
          Backup & Restore
        </h2>
        <p className="text-xs text-brand-text-secondary">Export or import all accounts, patterns, and settings. Use a password to encrypt SSH keys.</p>
        <div className="flex gap-3">
          <button className="btn-primary text-sm" onClick={async () => {
            try {
              await createBackup('gitmultiverse-backup.json', false, '');
              toast('Backup created: gitmultiverse-backup.json', 'success');
            } catch { toast('Backup failed', 'error'); }
          }}>Export Backup</button>
          <button className="btn-secondary text-sm" onClick={async () => {
            const path = prompt('Backup file path:');
            if (!path) return;
            try {
              await restoreBackup(path, '');
              toast('Restore complete', 'success');
            } catch { toast('Restore failed', 'error'); }
          }}>Import Backup</button>
        </div>
      </div>

      {/* Danger Zone */}
      <div className="card border-brand-error/30 space-y-4">
        <h2 className="section-title text-brand-error flex items-center gap-2">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8"><path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>
          Danger Zone
        </h2>
        <div className="space-y-3">
          <p className="text-sm font-medium text-brand-text-primary">Completely remove all Git accounts from this device</p>
          <div className="grid grid-cols-2 gap-4 text-xs">
            <div>
              <p className="text-brand-error font-medium mb-1">Will Remove:</p>
              <ul className="text-brand-text-secondary space-y-0.5">
                <li>Account identity profiles</li>
                <li>SSH keys (DB + ~/.ssh/)</li>
                <li>Global .gitconfig entries</li>
                <li>Windows Credential Manager</li>
                <li>Patterns, history, audit logs</li>
                <li>App config directory</li>
              </ul>
            </div>
            <div>
              <p className="text-brand-success font-medium mb-1">Will Not Touch:</p>
              <ul className="text-brand-text-secondary space-y-0.5">
                <li>Git repositories & project files</li>
                <li>Your code, commits, branches</li>
                <li>Repository-level .git/config</li>
              </ul>
            </div>
          </div>
        </div>
        <button className="btn-danger" onClick={handleResetApp}>
          Remove All Accounts From Device
        </button>
      </div>

      <div className="flex justify-end">
        <button className="btn-primary" onClick={handleSave}>Save Settings</button>
      </div>
    </div>
  );
}

function ToggleRow({ label, description, checked, onChange }: { label: string; description: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="flex items-center justify-between py-2">
      <div>
        <p className="text-sm font-medium text-brand-text-primary">{label}</p>
        <p className="text-xs text-brand-text-secondary">{description}</p>
      </div>
      <button
        className={`relative w-11 h-6 rounded-full transition-colors duration-200 ${checked ? 'bg-brand-accent' : 'bg-brand-border'}`}
        onClick={() => onChange(!checked)}
      >
        <span className={`absolute top-0.5 w-5 h-5 bg-white rounded-full shadow transition-transform duration-200 ${checked ? 'translate-x-[22px]' : 'translate-x-0.5'}`} />
      </button>
    </div>
  );
}

function InfoRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="p-3 rounded-lg bg-brand-bg">
      <span className="text-xs text-brand-text-secondary">{label}</span>
      <p className="text-brand-text-primary text-xs font-mono truncate mt-0.5">{value}</p>
    </div>
  );
}
