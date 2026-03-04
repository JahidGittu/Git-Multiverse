export interface Account {
  id: string;
  user_id: string;
  name: string;
  email: string;
  username: string;
  provider: string;
  account_type: string;
  ssh_key_id: string | null;
  gpg_key_id: string;
  is_default: boolean;
  settings: Record<string, unknown>;
  last_used: string | null;
  created_at: string;
  updated_at: string;
}

export interface CreateAccountInput {
  name: string;
  email: string;
  username: string;
  provider: string;
  account_type: string;
  ssh_key_id?: string;
  gpg_key_id?: string;
  is_default: boolean;
  settings?: Record<string, unknown>;
}

export interface UpdateAccountInput {
  name?: string;
  email?: string;
  username?: string;
  provider?: string;
  account_type?: string;
  is_default?: boolean;
}

export interface SSHKey {
  id: string;
  user_id: string;
  name: string;
  public_key: string;
  fingerprint: string;
  key_type: string;
  passphrase_encrypted: boolean;
  last_used: string | null;
  created_at: string;
}

export interface Pattern {
  id: string;
  account_id: string;
  pattern_type: string;
  pattern: string;
  priority: number;
  is_enabled: boolean;
  is_system: boolean;
  created_at: string;
  updated_at: string;
}

export interface CreatePatternInput {
  account_id: string;
  pattern_type: string;
  pattern: string;
  priority: number;
  is_enabled: boolean;
}

export interface DashboardStats {
  totalAccounts: number;
  totalSSHKeys: number;
  totalClones: number;
  totalPatterns: number;
  gitVersion: string;
  cliAvailable: boolean;
  isInstalled: boolean;
  activeAccount: string;
  recentClones: CloneEntry[];
  accountsByType: Record<string, number>;
}

export interface CloneEntry {
  id: string;
  url: string;
  repositoryName: string;
  provider: string;
  accountName: string;
  confidence: number;
  createdAt: string;
}

export interface DetectResult {
  account: Account;
  pattern: string;
  confidence: number;
}

export interface RepoScanResult {
  path: string;
  remoteUrl: string;
  userName: string;
  userEmail: string;
  accountName: string;
  status: string;
  hasIssue: boolean;
}

export interface DiagnosticResult {
  name: string;
  status: string;
  message: string;
  severity: string;
  canAutoFix: boolean;
}

export interface InstallProgress {
  step: number;
  totalSteps: number;
  message: string;
  percent: number;
  done: boolean;
  error: string;
}

export interface AppSettings {
  autoStart: boolean;
  minimizeToTray: boolean;
  theme: string;
  cliPath: string;
  databasePath: string;
  autoDetect: boolean;
}

export interface SystemInfo {
  os: string;
  arch: string;
  goVersion: string;
  gitVersion: string;
  appVersion: string;
  installPath: string;
  configPath: string;
  databasePath: string;
}

export interface AuditLog {
  id: string;
  user_id: string | null;
  team_id: string | null;
  action: string;
  resource_type: string;
  resource_id: string | null;
  old_value: Record<string, unknown>;
  new_value: Record<string, unknown>;
  ip_address: string | null;
  user_agent: string | null;
  status: string;
  created_at: string;
}

export interface DirectoryRule {
  directory: string;
  accountName: string;
  email: string;
  profilePath: string;
}

export interface SwitchResult {
  account: string;
  email: string;
  scope: string;
  sshKey: string;
  gpgKey: string;
  directory: string;
}

export interface MismatchedCommit {
  hash: string;
  authorName: string;
  authorEmail: string;
  subject: string;
  isPushed: boolean;
  expectedName: string;
  expectedEmail: string;
}

export interface BackupData {
  version: string;
  createdAt: string;
  accounts: { name: string; email: string; provider: string }[];
  patterns: { accountName: string; patternType: string; pattern: string }[];
  rules: DirectoryRule[];
}

export interface OAuthImportResult {
  accountsCreated: number;
  patternsCreated: number;
  orgsImported: string[];
  emails: string[];
  sshKeysFound: number;
}

export interface StatusInfo {
  identity: string;
  email: string;
  scope: string;
  sshKeysLoaded: number;
  gpgKey: string;
  rulesCount: number;
  accountsCount: number;
  gitVersion: string;
}

export interface CommitInfo {
  hash: string;
  shortHash: string;
  authorName: string;
  authorEmail: string;
  committerName: string;
  committerEmail: string;
  subject: string;
  date: string;
  isPushed: boolean;
}

export interface ReauthorResult {
  commitsChanged: number;
  newName: string;
  newEmail: string;
  forcePushHint: boolean;
}

export const PROVIDERS = [
  { value: 'github', label: 'GitHub', icon: 'GH' },
  { value: 'gitlab', label: 'GitLab', icon: 'GL' },
  { value: 'bitbucket', label: 'Bitbucket', icon: 'BB' },
  { value: 'gitea', label: 'Gitea', icon: 'GT' },
  { value: 'custom', label: 'Custom', icon: 'CU' },
] as const;

export const ACCOUNT_TYPES = [
  { value: 'personal', label: 'Personal' },
  { value: 'work', label: 'Work' },
  { value: 'shared', label: 'Shared' },
] as const;

export const PATTERN_TYPES = [
  { value: 'domain', label: 'Domain' },
  { value: 'org', label: 'Organization' },
  { value: 'path', label: 'Path' },
  { value: 'regex', label: 'Regex' },
  { value: 'email', label: 'Email' },
] as const;
