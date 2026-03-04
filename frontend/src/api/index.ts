import type {
  Account,
  CreateAccountInput,
  UpdateAccountInput,
  SSHKey,
  Pattern,
  CreatePatternInput,
  DashboardStats,
  DetectResult,
  RepoScanResult,
  DiagnosticResult,
  InstallProgress,
  AppSettings,
  SystemInfo,
  AuditLog,
  CloneEntry,
  DirectoryRule,
  SwitchResult,
  MismatchedCommit,
  OAuthImportResult,
  StatusInfo,
  CommitInfo,
  ReauthorResult,
} from './types';

declare global {
  interface Window {
    go?: {
      main: {
        App: Record<string, (...args: unknown[]) => Promise<unknown>>;
      };
    };
  }
}

function callGo<T>(method: string, ...args: unknown[]): Promise<T> {
  if (window.go?.main?.App?.[method]) {
    return window.go.main.App[method](...args) as Promise<T>;
  }
  return Promise.reject(new Error(`Wails binding not available: ${method}`));
}

// Dashboard
export const getDashboardStats = () => callGo<DashboardStats>('GetDashboardStats');
export const shouldShowInstaller = () => callGo<boolean>('ShouldShowInstaller');

// Accounts
export const getAccounts = () => callGo<Account[]>('GetAccounts');
export const createAccount = (input: CreateAccountInput) => callGo<Account>('CreateAccount', input);
export const updateAccount = (id: string, input: UpdateAccountInput) => callGo<Account>('UpdateAccount', id, input);
export const deleteAccount = (id: string) => callGo<void>('DeleteAccount', id);
export const setDefaultAccount = (id: string) => callGo<void>('SetDefaultAccount', id);
export const removeAccountCompletely = (id: string) => callGo<void>('RemoveAccountCompletely', id);
export const removeUserCompletely = () => callGo<void>('RemoveUserCompletely');

// SSH Keys
export const getSSHKeys = () => callGo<SSHKey[]>('GetSSHKeys');
export const generateSSHKey = (name: string, keyType: string) => callGo<SSHKey>('GenerateSSHKey', name, keyType);
export const deleteSSHKey = (id: string) => callGo<void>('DeleteSSHKey', id);

// Patterns
export const getPatterns = () => callGo<Pattern[]>('GetPatterns');
export const createPattern = (input: CreatePatternInput) => callGo<Pattern>('CreatePattern', input);
export const deletePattern = (id: string) => callGo<void>('DeletePattern', id);

// Detection & Clone
export const detectAccount = (url: string) => callGo<DetectResult>('DetectAccount', url);
export const cloneRepository = (url: string, targetPath: string) => callGo<string>('CloneRepository', url, targetPath);

// Scanner
export const scanRepositories = (rootPath: string) => callGo<RepoScanResult[]>('ScanRepositories', rootPath);

// Doctor
export const runDiagnostics = () => callGo<DiagnosticResult[]>('RunDiagnostics');
export const fixDiagnostic = (name: string) => callGo<void>('FixDiagnostic', name);

// Audit
export const getAuditLogs = () => callGo<AuditLog[]>('GetAuditLogs');

// Clone History
export const getCloneHistory = () => callGo<CloneEntry[]>('GetCloneHistory');

// System
export const getSystemInfo = () => callGo<SystemInfo>('GetSystemInfo');
export const getSettings = () => callGo<AppSettings>('GetSettings');
export const updateSettings = (settings: AppSettings) => callGo<void>('UpdateSettings', settings);

// Install
export const runInstallation = (targetDir: string) => callGo<void>('RunInstallation', targetDir);
export const getInstallProgress = () => callGo<InstallProgress | null>('GetInstallProgress');

// Import
export const importGitAccounts = () => callGo<number>('ImportGitAccounts');
export const discoverSSHKeys = () => callGo<SSHKey[]>('DiscoverSSHKeys');

// Profile Switcher
export const switchProfile = (accountName: string, scope: string, dir?: string) =>
  callGo<SwitchResult>('SwitchProfile', accountName, scope, dir || '');
export const getStatus = () => callGo<StatusInfo>('GetStatus');

// Directory Rules
export const getDirectoryRules = () => callGo<DirectoryRule[]>('GetDirectoryRules');
export const addDirectoryRule = (dir: string, accountName: string) =>
  callGo<void>('AddDirectoryRule', dir, accountName);
export const removeDirectoryRule = (dir: string) => callGo<void>('RemoveDirectoryRule', dir);

// Commit Fixer
export const findMismatchedCommits = (repoPath: string, limit: number) =>
  callGo<MismatchedCommit[]>('FindMismatchedCommits', repoPath, limit);
export const fixMismatchedCommits = (repoPath: string, name: string, email: string, limit: number) =>
  callGo<number>('FixMismatchedCommits', repoPath, name, email, limit);

// Backup & Restore
export const createBackup = (outputPath: string, includeKeys: boolean, password: string) =>
  callGo<string>('CreateBackup', outputPath, includeKeys, password);
export const restoreBackup = (inputPath: string, password: string) =>
  callGo<void>('RestoreBackup', inputPath, password);

// OAuth Import
export const authGitHub = (token: string) => callGo<OAuthImportResult>('AuthGitHub', token);
export const authGitLab = (token: string) => callGo<OAuthImportResult>('AuthGitLab', token);

// Commit Management
export const listCommits = (repoPath: string, limit: number) =>
  callGo<CommitInfo[]>('ListCommits', repoPath, limit);
export const rewordCommit = (repoPath: string, hash: string, message: string) =>
  callGo<void>('RewordCommit', repoPath, hash, message);
export const reauthorCommit = (repoPath: string, hash: string, name: string, email: string) =>
  callGo<void>('ReauthorCommit', repoPath, hash, name, email);
export const bulkReauthor = (repoPath: string, oldEmail: string, name: string, email: string, force: boolean) =>
  callGo<ReauthorResult>('BulkReauthor', repoPath, oldEmail, name, email, force);
