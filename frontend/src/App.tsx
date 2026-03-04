import { Routes, Route } from 'react-router-dom';
import { ToastProvider } from './components/Toast';
import Sidebar from './components/Sidebar';
import TopBar from './components/TopBar';
import Dashboard from './pages/Dashboard';
import Accounts from './pages/Accounts';
import SSHKeys from './pages/SSHKeys';
import Repositories from './pages/Repositories';
import Detection from './pages/Detection';
import Clone from './pages/Clone';
import Teams from './pages/Teams';
import AuditLogs from './pages/AuditLogs';
import Settings from './pages/Settings';
import Doctor from './pages/Doctor';
import Rules from './pages/Rules';
import Commits from './pages/Commits';
import InstallerWizard from './pages/InstallerWizard';

export default function App() {
  return (
    <ToastProvider>
      <Routes>
        <Route path="/installer" element={<InstallerWizard />} />
        <Route path="*" element={<MainLayout />} />
      </Routes>
    </ToastProvider>
  );
}

function MainLayout() {
  return (
    <div className="flex h-screen bg-brand-bg">
      <Sidebar />
      <div className="flex-1 flex flex-col min-w-0">
        <TopBar />
        <main className="flex-1 overflow-y-auto p-6">
          <Routes>
            <Route path="/" element={<Dashboard />} />
            <Route path="/accounts" element={<Accounts />} />
            <Route path="/ssh-keys" element={<SSHKeys />} />
            <Route path="/repositories" element={<Repositories />} />
            <Route path="/detection" element={<Detection />} />
            <Route path="/clone" element={<Clone />} />
            <Route path="/teams" element={<Teams />} />
            <Route path="/audit" element={<AuditLogs />} />
            <Route path="/settings" element={<Settings />} />
            <Route path="/doctor" element={<Doctor />} />
            <Route path="/rules" element={<Rules />} />
            <Route path="/commits" element={<Commits />} />
          </Routes>
        </main>
      </div>
    </div>
  );
}
