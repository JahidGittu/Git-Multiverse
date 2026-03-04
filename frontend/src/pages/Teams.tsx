import { useState } from 'react';
import Modal from '../components/Modal';
import { useToast } from '../components/Toast';

interface TeamMember {
  id: string;
  name: string;
  email: string;
  role: string;
  joinedAt: string;
}

interface Team {
  id: string;
  name: string;
  description: string;
  members: TeamMember[];
}

const mockTeams: Team[] = [
  {
    id: '1',
    name: 'Backend Team',
    description: 'Core backend development team',
    members: [
      { id: '1', name: 'John Doe', email: 'john@company.com', role: 'admin', joinedAt: '2024-01-15' },
      { id: '2', name: 'Jane Smith', email: 'jane@company.com', role: 'member', joinedAt: '2024-02-20' },
    ],
  },
];

export default function Teams() {
  const [teams] = useState<Team[]>(mockTeams);
  const [selected, setSelected] = useState<Team | null>(null);
  const [showInvite, setShowInvite] = useState(false);
  const { toast } = useToast();

  return (
    <div className="fade-in space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="page-title">Teams</h1>
          <p className="text-sm text-brand-text-secondary mt-1">Manage team access and shared configurations</p>
        </div>
        <button className="btn-primary" onClick={() => toast('Create team coming in enterprise version', 'info')}>
          + Create Team
        </button>
      </div>

      <div className="flex gap-5">
        <div className="flex-1 space-y-2">
          {teams.map((team) => (
            <div
              key={team.id}
              className={`card-hover cursor-pointer ${selected?.id === team.id ? 'border-brand-accent' : ''}`}
              onClick={() => setSelected(team)}
            >
              <div className="flex items-center gap-3">
                <div className="w-10 h-10 rounded-lg bg-brand-accent/10 flex items-center justify-center text-brand-accent font-bold">
                  {team.name.charAt(0)}
                </div>
                <div className="flex-1">
                  <p className="font-semibold text-brand-text-primary">{team.name}</p>
                  <p className="text-xs text-brand-text-secondary">{team.description}</p>
                </div>
                <span className="badge-accent">{team.members.length} members</span>
              </div>
            </div>
          ))}
        </div>

        {selected && (
          <div className="w-[400px] card slide-right space-y-4">
            <div className="flex items-center justify-between">
              <h3 className="font-bold text-lg text-brand-text-primary">{selected.name}</h3>
              <button className="btn-secondary text-xs" onClick={() => setShowInvite(true)}>Invite</button>
            </div>
            <p className="text-sm text-brand-text-secondary">{selected.description}</p>

            <div>
              <h4 className="text-sm font-semibold text-brand-text-primary mb-3">Members</h4>
              <div className="space-y-2">
                {selected.members.map((member) => (
                  <div key={member.id} className="flex items-center gap-3 p-3 rounded-lg bg-brand-bg">
                    <div className="w-8 h-8 rounded-full bg-brand-accent/20 flex items-center justify-center text-xs font-bold text-brand-accent">
                      {member.name.split(' ').map((n) => n[0]).join('')}
                    </div>
                    <div className="flex-1 min-w-0">
                      <p className="text-sm font-medium text-brand-text-primary">{member.name}</p>
                      <p className="text-xs text-brand-text-secondary">{member.email}</p>
                    </div>
                    <span className={member.role === 'admin' ? 'badge-accent' : 'badge-info'}>{member.role}</span>
                  </div>
                ))}
              </div>
            </div>
          </div>
        )}
      </div>

      <Modal open={showInvite} onClose={() => setShowInvite(false)} title="Invite Team Member">
        <div className="space-y-4">
          <div>
            <label className="label">Email Address</label>
            <input className="input" placeholder="colleague@company.com" />
          </div>
          <div>
            <label className="label">Role</label>
            <select className="select">
              <option value="member">Member</option>
              <option value="admin">Admin</option>
              <option value="viewer">Viewer</option>
            </select>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <button className="btn-ghost" onClick={() => setShowInvite(false)}>Cancel</button>
            <button className="btn-primary" onClick={() => { toast('Invite sent (enterprise feature)', 'info'); setShowInvite(false); }}>
              Send Invite
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
