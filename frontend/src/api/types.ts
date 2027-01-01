export interface Account {
  id: string;
  user_id: string;
  name: string;
  display_name: string;
  email: string;
  username: string;
  provider: string;
  account_type: string;
  ssh_key_id: string | null;
  ssh_ready?: boolean;
  ssh_key_name?: string;
  auth_summary?: string;
  gpg_key_id: string;
  has_token: boolean;
  is_active: boolean;
  is_default: boolean;
  settings: Record<string, unknown>;
  last_used: string | null;
  created_at: string;
  updated_at: string;
}

export interface CreateAccountInput {
  name: string;
  display_name?: string;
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
  display_name?: string;
  email?: string;
  username?: string;
  provider?: string;
  account_type?: string;
  ssh_key_id?: string;
  gpg_key_id?: string;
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
  credentialHelperActive: boolean;
  globalHookInstalled: boolean;
  activeAccount: string;
  activeEmail: string;
  recentClones: CloneEntry[];
  accountsByType: Record<string, number>;
}

export interface CloneEntry {
  id: string;
  url: string;
  repositoryName: string;
  provider: string;
  accountName: string;
  localPath?: string;
  confidence: number;
  createdAt: string;
}

export interface DetectResult {
  account: Account;
  pattern: string;
  confidence: number;
  remoteOwner?: string;
  isFallbackOnly?: boolean;
}

export interface RepoScanResult {
  path: string;
  remoteUrl: string;
  userName: string;
  userEmail: string;
  accountName: string;
  expectedAccount?: string;
  ownerAccount?: string;
  originOwnership?: 'bound' | 'account-match' | 'fork' | 'external' | 'local-only' | 'unbound' | string;
  isExternalOrigin?: boolean;
  remoteOwner?: string;
  inheritedAccount?: string;
  repoAuthorName?: string;
  repoAuthorEmail?: string;
  identitySource?: string;
  namespace?: string;
  status: string;
  hasIssue: boolean;
  issueTag?: string;
  issueReason?: string;
  fixId?: string;
  fixLabel?: string;
  secondaryFixId?: string;
  secondaryFixLabel?: string;
  branch?: string;
  protocol?: string;
  dirtyCount?: number;
  unpushedCount?: number;
  unpushedMismatchCount?: number;
  hasIndexLock?: boolean;
  stagedSensitiveCount?: number;
  oversizedCount?: number;
  sshSigningEnabled?: boolean;
  envDriftCount?: number;
  envDriftFiles?: string[];
  hasEnvVault?: boolean;
}

export interface SecretMatch {
  file: string;
  lineNum: number;
  ruleName: string;
  snippet: string;
}

export interface LargeFileWarning {
  file: string;
  sizeBytes: number;
}

export interface RepoSafetyReport {
  envFiles?: string[];
  largeFiles?: LargeFileWarning[];
  secretFindings?: SecretMatch[];
  indexLocked: boolean;
  indexLockStale: boolean;
  indexLockPath?: string;
  detachedHead: boolean;
  upstreamTracking: boolean;
  currentBranch?: string;
  unpushedTagNames?: string[];
  phantomDiffCount: number;
  missingLongPaths: boolean;
}

export interface AuthPickerContext {
  repoPath: string;
  host: string;
}

export interface ConfigChangeEntry {
  targetFile: string;
  key: string;
  before: string;
  after: string;
}

export interface ConfigPreviewResult {
  actionTitle: string;
  summary: string;
  changes: ConfigChangeEntry[];
  undoNote: string;
}

export type UnifiedSeverity = 'ok' | 'info' | 'warn' | 'critical' | 'muted';

export interface ConfigScopeEntry {
  key: string;
  value: string;
  scope: 'local' | 'includeIf' | 'global' | 'system' | 'worktree' | string;
  origin: string;
  overriddenBy?: string;
}

export interface RemoteAnalysis {
  name: string;
  url: string;
  protocol: string;
  host: string;
  owner: string;
  repo: string;
  expectedAccount?: string;
  expectedEmail?: string;
  authMechanism: string;
  conflictingRule?: string;
}

export interface WrongFolderWarning {
  detected: boolean;
  currentRepoRoot?: string;
  suggestedParent?: string;
  reason?: string;
}

export interface RescueDiagnosis {
  id: string;
  severity: 'critical' | 'warning' | 'info' | string;
  title: string;
  rootCause: string;
  explanation: string;
  fixId: string;
  fixLabel: string;
  secondaryFixId?: string;
  secondaryFixLabel?: string;
  fixCommand: string;
  params?: Record<string, string>;
}

export interface RepoConfigInspection {
  repoPath: string;
  isGitRepo: boolean;
  wrongFolder: WrongFolderWarning;
  effectiveName: string;
  effectiveEmail: string;
  effectiveNamespace: string;
  effectiveCredUsername: string;
  activeAccount: string;
  matchedAccount: string;
  waterfall: ConfigScopeEntry[];
  remotes: RemoteAnalysis[];
  credentialHelpers: string[];
  useHttpPath: boolean;
  osCachedCredentials: string[];
  hooksInstalled: boolean;
  globalHookInstalled: boolean;
  issues: RescueDiagnosis[];
}

export interface RescueFixResult {
  fixId: string;
  success: boolean;
  summary: string;
  actionsTaken: string[];
  updatedInspection?: RepoConfigInspection;
}

export interface RepoStatusOverview {
  name: string;
  email: string;
  account: string;
  namespace: string;
  credentialHelperActive: boolean;
  useHttpPath: boolean;
  globalHookInstalled: boolean;
  rulesCount: number;
  accountsCount: number;
  inspection?: RepoConfigInspection;
}

export interface CredentialStatusInfo {
  accountId: string;
  hasToken: boolean;
  masked: string;
}

export interface HookStatusResult {
  repoInstalled: boolean;
  globalInstalled: boolean;
  repoPath: string;
}

export interface BackupActionResult {
  path: string;
  accountsCount: number;
  patternsCount: number;
  rulesCount: number;
  sshKeysCount: number;
  encrypted: boolean;
}

export interface DiagnosticResult {
  name: string;
  status: 'pass' | 'warn' | 'fail' | 'info' | string;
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

export interface UninstallProgress {
  step: number;
  totalSteps: number;
  message: string;
  percent: number;
  done: boolean;
  remainingPaths: string[];
  error: string;
}

export interface UninstallSummary {
  installDir: string;
  configDir: string;
}

export interface SetupAccountSelection {
  name: string;
  displayName: string;
  username: string;
  email: string;
  provider: string;
  accountType: string;
  source?: string;
  token?: string;
  isDefault: boolean;
  selected: boolean;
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
  cliPath?: string;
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
  exists?: boolean;
}

export interface SwitchResult {
  account: string;
  displayName: string;
  email: string;
  scope: string;
  sshKey: string;
  sshHostAlias?: string;
  gpgKey: string;
  directory: string;
  credentialHelperConfigured: boolean;
  hasStoredToken: boolean;
  warnings?: string[];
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

export interface DeviceCodeResponse {
  device_code: string;
  user_code: string;
  verification_uri: string;
  expires_in: number;
  interval: number;
}

export interface OAuthImportResult {
  accountsCreated: number;
  patternsCreated: number;
  orgsImported: string[];
  emails: string[];
  sshKeysFound: number;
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

export type WorkbenchTabKind =
  | 'welcome'
  | 'repo'
  | 'accounts'
  | 'commits'
  | 'rules'
  | 'clone'
  | 'hooks'
  | 'settings';

export interface WorkbenchTab {
  id: string;
  kind: WorkbenchTabKind;
  title: string;
  subtitle?: string;
  repoPath?: string;
}

export interface OutputLogEntry {
  id: string;
  ts: string;
  level: 'info' | 'ok' | 'warn' | 'err';
  source: string;
  message: string;
}

export interface ProjectGroup {
  id: string;
  name: string;
  description?: string;
  repoPaths: string[];
}

export interface WorkbenchUIState {
  visualSpecVersion?: number;
  windowWidth: number;
  windowHeight: number;
  maximized: boolean;
  zoomLevel: number;
  theme: 'dark' | 'light' | 'system';
  density?: 'comfortable' | 'compact';
  codeFontSize?: number;
  explorerOpen: boolean;
  outputOpen: boolean;
  activeTab: 'overview' | 'projects' | 'workspace' | 'accounts' | 'devices' | 'repos' | 'rules' | 'guard' | 'system';
  activeRepo: string;
  accountsSub: 'profiles' | 'ssh' | 'rules' | 'workspaces' | 'oauth';
  reposSub: 'clone' | 'rules';
  systemSub: 'overview' | 'general' | 'appearance' | 'security' | 'cli' | 'health' | 'backup' | 'privacy' | 'help';
  scanRoots?: string[];
  pinnedRepos?: string[];
  projectGroups?: ProjectGroup[];
}

export interface RepoAuthTestResult {
  success: boolean;
  protocol: string;
  remoteUrl: string;
  accountUsed?: string;
  identityEmail?: string;
  durationMs: number;
  message: string;
  rawDetail?: string;
}

export interface TokenHealthResult {
  valid: boolean;
  username?: string;
  expiresAt?: string;
  scopes?: string;
  message: string;
}

export interface GitHubScopeInfo {
  scope: string;
  label: string;
  description: string;
  category: 'core' | 'workflow' | 'ssh' | 'extended' | 'dangerous' | string;
  recommended: boolean;
  sensitive: boolean;
}

export interface AccountPermissionStatus {
  accountId: string;
  accountName: string;
  username: string;
  provider: string;
  hasToken: boolean;
  tokenKind: string;
  tokenType: string;
  masked?: string;
  cachedScopes: string[];
  liveScopes?: string[];
  effectiveScopes: string[];
  missingCore?: string[];
  sensitiveGranted?: string[];
  liveChecked: boolean;
  valid: boolean;
  fineGrained: boolean;
  expiresAt?: string;
  authenticatedAs?: string;
  usernameMatch: boolean;
  message: string;
}

export interface TokenPermissionRefreshResult {
  accountId: string;
  accountName: string;
  username: string;
  authenticatedAs: string;
  tokenKind: string;
  beforeScopes: string[];
  requestedScopes: string[];
  grantedScopes: string[];
  addedScopes: string[];
  missingScopes?: string[];
  sensitiveGranted?: string[];
  fineGrained: boolean;
  expiresAt?: string;
  masked: string;
  message: string;
}

export interface SupportBundleResult {
  summaryText: string;
  createdAt: string;
  appVersion: string;
  os: string;
  arch: string;
  gitVersion: string;
  checksPassed: number;
  checksWarn: number;
  checksFail: number;
}

export interface UpdateCheckResult {
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  releaseUrl: string;
  releaseNotes?: string;
  assetName?: string;
  downloadUrl?: string;
  checksumUrl?: string;
}

export interface UpdateApplyResult {
  updated: boolean;
  oldVersion: string;
  newVersion: string;
  installedPath: string;
  checksumVerified: boolean;
  message: string;
}

export type DesktopUpdateLifecycleState =
  | 'idle'
  | 'checking'
  | 'available'
  | 'downloading'
  | 'ready'
  | 'installing'
  | 'error';

export interface DesktopUpdateState {
  state: DesktopUpdateLifecycleState;
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  supportsInAppInstall: boolean;
  assetName?: string;
  downloadUrl?: string;
  releaseUrl?: string;
  releaseNotes?: string;
  bytesDownloaded?: number;
  totalBytes?: number;
  percent?: number;
  verifiedSha256?: string;
  errorMessage?: string;
  message?: string;
}

export interface WorkingTreeFile {
  path: string;
  origPath?: string;
  code: string;
  status: string;
  staged: boolean;
  unstaged: boolean;
  sensitive: boolean;
  oversized: boolean;
}

export interface WorkingTreeStatus {
  repoPath: string;
  currentBranch: string;
  upstream?: string;
  aheadCount: number;
  behindCount: number;
  detachedHead: boolean;
  files: WorkingTreeFile[];
  stagedCount: number;
  unstagedCount: number;
  untrackedCount: number;
  conflictedCount: number;
  clean: boolean;
  canUndoCommit: boolean;
}

export interface RepoBranchInfo {
  name: string;
  current: boolean;
  upstream?: string;
  ahead: number;
  behind: number;
}

export interface SafeCommitResult {
  success: boolean;
  commitHash?: string;
  summary: string;
  authorName?: string;
  authorEmail?: string;
  blockedBy?: string;
}

export interface SafePushResult {
  success: boolean;
  summary: string;
  blockedBy?: string;
  inspection?: RepoConfigInspection;
}

export interface SafeSyncResult {
  success: boolean;
  summary: string;
  conflict: boolean;
}

export interface EnvKeyPreview {
  key: string;
  maskedValue: string;
  encrypted: boolean;
}

export interface EnvFileSummary {
  name: string;
  kind: 'plaintext' | 'vault' | 'sealed' | 'template';
  gitIgnored: boolean;
  sizeBytes: number;
  varCount: number;
  encryptedCount: number;
  hasVaultMate: boolean;
  driftFromPlaintext?: boolean;
  recipients?: string[];
  cryptoMode?: 'pq-only' | 'mixed-pq-non-pq' | 'non-pq-only' | 'unknown';
  vaultVersion?: number;
  vaultMetadata?: VaultObjectMetadata;
  keys: EnvKeyPreview[];
}

export interface VaultObjectMetadata {
  schemaVersion: string;
  vaultId: string;
  workspaceId: string;
  projectId?: string;
  environmentId: string;
  classification: 'development' | 'staging' | 'production' | string;
  policyVersion: number;
  secretVersion: number;
  keyEpoch: number;
  cipherDigest?: string;
}

export interface RepoTeammateKey {
  username: string;
  avatarUrl?: string;
  role?: string;
  source: 'github-collab' | 'git-log' | 'vault' | string;
  sshKeys?: string[];
  keyTypes?: string[];
  fingerprints?: string[];
  ready: boolean;
  alreadyIn?: boolean;
  isSelf?: boolean;
  reason?: string;
}

export interface RepoTeammatesDiscovery {
  repoOwner?: string;
  repoName?: string;
  provider?: string;
  sourceNote?: string;
  teammates: RepoTeammateKey[];
}

export interface EnvEntry {
  kind: string;
  hasExport?: boolean;
  key?: string;
  value?: string;
  inlineComment?: string;
  encrypted: boolean;
}

export interface EnvLockResult {
  sourceFile: string;
  vaultFile: string;
  varCount: number;
  recipientCount: number;
  recipients: string[];
  cryptoMode?: 'pq-only' | 'mixed-pq-non-pq' | 'non-pq-only' | 'unknown';
  vaultMetadata?: VaultObjectMetadata;
  offboardingNote?: string;
  gitignoreAdded: boolean;
}

export interface CheckpointInfo {
  id: string;
  ref: string;
  commit: string;
  message: string;
  branch: string;
  createdAt: string;
  beforeRestore: boolean;
}

export interface CheckpointRestoreResult {
  restoredRef: string;
  restoredMessage: string;
  safetyUndoRef?: string;
  removedUntracked: number;
}

export interface CommitSuggestResult {
  message: string;
  provider: 'ollama' | 'byok' | 'heuristic';
  redactedDiffPreview: string;
  changedFiles: string[];
  timedOut?: boolean;
}

export type SyncRoutingPolicy = 'paused' | 'auto' | 'lan-only' | 'github-vault' | 'folder';

export interface SyncConfig {
  policy: SyncRoutingPolicy;
  syncFolder?: string;
  githubAccount?: string;
  autoIncludeEnv?: boolean;
  autoOnCommit?: boolean;
  syncScope?: 'selected' | 'workspace' | '';
  watchedRepos?: string[];
  autoWatchNewRepos?: boolean;
  lanEnabled?: boolean;
  experimentalLanEnabled?: boolean;
}

export interface AutoShadowResult {
  enabled: boolean;
  created?: string[];
  updated?: string[];
  unchanged?: string[];
  unstagedPlain?: string[];
  stagedVaults?: string[];
  gitignoreAdded: boolean;
  emptyAfterUnstage?: boolean;
}

export interface GitHubVaultSnapshotSummary {
  accountName: string;
  accountUsername: string;
  snapshotPath: string;
  manifest: ShelfManifest;
  sizeBytes: number;
  fromOtherDevice: boolean;
  localMatchPath?: string;
  localMatchBranch?: string;
}

export interface AutoSyncRunSummary {
  syncedRepos?: SmartSyncResult[];
  skippedRepos?: string[];
  errors?: string[];
  incoming?: GitHubVaultSnapshotSummary[];
  deviceCount: number;
}

export interface PairedDevice {
  deviceId: string;
  deviceName: string;
  ageRecipient: string;
  tlsSpkiHash: string;
  trustStatus?: 'trusted' | 'revoked';
  lastAddr?: string;
  pairedAt: string;
}

export interface DeviceTrustRecord {
  deviceId: string;
  deviceName: string;
  source: 'self' | 'github-vault' | 'lan' | string;
  ageRecipient?: string;
  envAgeRecipient?: string;
  fingerprint?: string;
  keyHash: string;
  hostSlotHash?: string;
  trustStatus: 'pending' | 'trusted' | 'revoked';
  isSelf?: boolean;
  tamperAlert?: string;
  firstSeenAt: string;
  updatedAt?: string;
  approvedAt?: string;
  revokedAt?: string;
}

export interface DevicePruneResult {
  removedCount: number;
  vaultDeletedCount: number;
  removedDeviceIds?: string[];
  remainingCount: number;
}

export interface LANPeerBeacon {
  proto: string;
  deviceId: string;
  deviceName: string;
  address: string;
  spkiShort: string;
  expiresAt: string;
}

export interface ShelfManifest {
  formatVersion: string;
  snapshotId: string;
  repoFingerprint: string;
  repoName: string;
  branch: string;
  accountHint?: string;
  accountEmail?: string;
  deviceId: string;
  deviceName: string;
  baseHeadSha?: string;
  hasBundle: boolean;
  untrackedFiles: number;
  createdAt: string;
}

export interface ShelfExportResult {
  manifest: ShelfManifest;
  outPath: string;
  sizeBytes: number;
}

export interface ShelfImportResult {
  manifest: ShelfManifest;
  targetRepoDir: string;
  importedRef?: string;
  dryRun?: boolean;
  previewAdded?: string[];
  previewChanged?: string[];
  previewEnvFiles?: string[];
  conflictFiles?: string[];
  savedConflictDir?: string;
  safetyCheckpointId?: string;
  filesRestored: number;
  envRestored: number;
  accountBound?: string;
  hasConflict: boolean;
  conflictDetail?: string;
}

export interface FolderSnapshotSummary {
  fileName: string;
  path: string;
  repoName: string;
  snapshotId: string;
  sizeBytes: number;
  modifiedAt: string;
}

export interface SmartSyncResult {
  routeUsed: string;
  manifest: ShelfManifest;
  detail: string;
}

export interface LANReceiveStatus {
  active: boolean;
  address?: string;
  pairingPin?: string;
  pairCode?: string;
  expiresAt?: string;
  received?: ShelfManifest[];
}

export interface WorkspaceSummary {
  id: string;
  name: string;
  slug: string;
  kind: 'personal' | 'organization' | 'client' | string;
  rootPath?: string;
  defaultAccountName?: string;
  syncPolicyHint: 'paused' | 'isolated' | 'inherit' | string;
  isDefaultPersonal: boolean;
  role: string;
  membershipStatus: string;
  boundRepoCount: number;
}

export interface RepoContextResult {
  canonicalRoot: string;
  canonicalKey: string;
  gitCommonDir?: string;
  isGitRepo: boolean;
  isLinkedWorktree: boolean;
  worktreeId?: string;
  workspace?: {
    id: string;
    name: string;
    slug: string;
    kind: string;
    syncPolicyHint: string;
  };
  workspaceRole?: string;
  workspaceSource?: string;
  accountName?: string;
  accountEmail?: string;
  accountSource: string;
  isExternal?: boolean;
  isProvisionalHint?: boolean;
  ambiguous?: boolean;
  ambiguousReason?: string;
  candidates?: string[];
  hints?: string[];
}

export interface WorkspaceTeam {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  description?: string;
  is_active: boolean;
  created_at: string;
}

export interface WorkspaceProject {
  id: string;
  workspace_id: string;
  name: string;
  slug: string;
  description?: string;
  environment_tier: 'development' | 'staging' | 'production' | string;
  is_active: boolean;
  created_at: string;
}

export interface ProjectGrant {
  id: string;
  project_id: string;
  workspace_id: string;
  subject_type: string;
  subject_id: string;
  subject_label: string;
  permissions: string;
  status: string;
  created_at: string;
}

export interface RoleBinding {
  id: string;
  workspace_id: string;
  subject_type: string;
  subject_id: string;
  subject_label: string;
  role: string;
  effect: 'allow' | 'deny' | string;
  scope_type: string;
  scope_id: string;
  status: string;
  created_at: string;
}

export interface WorkspaceSignerKey {
  id: string;
  workspace_id: string;
  key_id: string;
  label: string;
  role: 'root' | 'governance' | 'recovery' | string;
  public_key_hex: string;
  is_revoked: boolean;
  created_at: string;
}

export interface SignedManifestRecord {
  id: string;
  workspace_id: string;
  sequence: number;
  prev_hash?: string;
  payload_hash: string;
  threshold: number;
  issued_at: string;
  expires_at: string;
  manifest_json: string;
  is_trusted: boolean;
}

export interface WorkspaceGovernanceSnapshot {
  workspace: WorkspaceSummary;
  teams: WorkspaceTeam[];
  projects: WorkspaceProject[];
  projectGrants: ProjectGrant[];
  roleBindings: RoleBinding[];
  signerKeys: WorkspaceSignerKey[];
  latestManifest?: SignedManifestRecord;
}

export interface AuthzDecision {
  allowed: boolean;
  decision: 'ALLOW' | 'DENY' | string;
  reasonCode: string;
  explanation: string;
  action: string;
  source?: string;
}

export interface SignedWorkspaceManifest {
  payload: {
    schemaVersion: string;
    workspaceId: string;
    workspaceSlug: string;
    workspaceKind: string;
    sequence: number;
    prevHash?: string;
    issuedAt: string;
    expiresAt: string;
    threshold: number;
    rootSigners: { keyId: string; label: string; role: string; publicKeyHex: string }[];
    revokedKeyIds: string[];
    policyVersion: number;
  };
  canonicalDigest: string;
  signatures: { keyId: string; signerRole: string; sigHex: string; signedAt: string }[];
}

export interface EnrolledVaultDevice {
  id: string;
  workspace_id: string;
  user_id: string;
  device_id: string;
  device_name: string;
  subject_label: string;
  encryption_recipient: string;
  key_epoch: number;
  status: 'pending' | 'trusted' | 'revoked' | string;
  created_at: string;
}

export interface WorkspaceVaultRecord {
  id: string;
  vault_id: string;
  workspace_id: string;
  project_id?: string;
  repo_canonical_path: string;
  vault_file_name: string;
  environment_id: string;
  classification: 'development' | 'staging' | 'production' | string;
  policy_version: number;
  secret_version: number;
  key_epoch: number;
  offboarding_rotate_needed: boolean;
  last_rotated_at?: string;
}

export interface VaultAccessRequest {
  id: string;
  workspace_id: string;
  project_id?: string;
  vault_id: string;
  environment_tier: string;
  requester_user_id: string;
  permission: string;
  duration_minutes: number;
  reason: string;
  status: 'pending' | 'approved' | 'denied' | 'cancelled' | string;
  created_at: string;
}

export interface VaultAccessLease {
  id: string;
  workspace_id: string;
  vault_id: string;
  environment_tier: string;
  grantee_user_id: string;
  permission: string;
  expires_at: string;
  status: 'active' | 'expired' | 'revoked' | string;
  reason: string;
  created_at: string;
}

export interface VaultGovernanceSnapshot {
  workspaceSlug: string;
  enrolledDevices: EnrolledVaultDevice[];
  trackedVaults: WorkspaceVaultRecord[];
  accessRequests: VaultAccessRequest[];
  accessLeases: VaultAccessLease[];
  offboardingAdvisory: string;
}

export interface WorkspaceSyncPolicySummary {
  workspaceId: string;
  workspaceSlug: string;
  workspaceKind: string;
  syncPolicyHint: string;
  allowedDestinations: string[];
  allowedGitHubAccounts: string[];
  allowedSyncFolders: string[];
  allowProRelay: boolean;
  allowEnvInHandoff: boolean;
  requireFreshManifest: boolean;
  policyVersion: number;
  isCustomPolicy: boolean;
  updatedAt?: string;
}

export interface WorkspaceTrustRefreshResult {
  workspaceId: string;
  workspaceSlug: string;
  membershipActive: boolean;
  hasManifest: boolean;
  manifestValid: boolean;
  manifestSequence?: number;
  manifestExpiresAt?: string;
  manifestError?: string;
  trustedDeviceCount: number;
  revokedDeviceCount: number;
  refreshedAt: string;
}

export interface SyncTransferSession {
  id: string;
  transfer_id: string;
  workspace_id?: string;
  repo_fingerprint: string;
  repo_canonical_path: string;
  snapshot_id: string;
  direction: 'outbound' | 'inbound' | string;
  destination_route: string;
  destination_detail: string;
  base_head_sha: string;
  total_bytes: number;
  confirmed_bytes: number;
  status: string;
  last_error?: string;
  created_at: string;
}

export interface ActivityEventItem {
  id: string;
  category: 'audit' | 'transfer' | 'lease' | string;
  action: string;
  summary: string;
  status: string;
  occurredAt: string;
}

export interface WorkspaceActivitySummary {
  workspaceId: string;
  workspaceSlug: string;
  totalAuditEvents: number;
  transferTotal: number;
  transferCompleted: number;
  transferConflicted: number;
  transferBlocked: number;
  activeLeases: number;
  pendingRequests: number;
  trackedVaults: number;
  vaultsNeedingRotation: number;
  manifestValid: boolean;
  manifestSequence?: number;
  recentEvents: ActivityEventItem[];
  generatedAt: string;
}

export interface CleanableArtifact {
  kind: 'conflict-sidecar' | 'shelf-bundle' | string;
  path: string;
  repoDir: string;
  sizeBytes: number;
  ageHours: number;
  reason: string;
  modTime: string;
}

export interface WorkspaceCleanPreview {
  workspaceId: string;
  workspaceSlug: string;
  repoCount: number;
  totalBytes: number;
  artifactCount: number;
  minAgeHours: number;
  cleanableItems: CleanableArtifact[];
  checkpointCount: number;
  advisory: string;
}

export interface WorkspaceCleanResult {
  workspaceSlug: string;
  removedPaths: string[];
  bytesReclaimed: number;
  removedCount: number;
}

export interface ProjectHealthItem {
  repoDir: string;
  repoName: string;
  accountName?: string;
  workspaceMatched: boolean;
  ambiguousContext: boolean;
  healthScore: number;
  status: 'healthy' | 'warning' | 'attention' | string;
  envVaultMode?: string;
  hasPlaintextEnv: boolean;
  plaintextIgnored: boolean;
  rotationNeeded: boolean;
  conflictSidecars: number;
  leftoverShelfCount: number;
  checkpointCount: number;
  issues: string[];
  recommendations: string[];
}

export interface WorkspaceProjectHealthReport {
  workspaceId: string;
  workspaceSlug: string;
  averageScore: number;
  healthyCount: number;
  warningCount: number;
  attentionCount: number;
  manifestValid: boolean;
  manifestNotice?: string;
  projects: ProjectHealthItem[];
  generatedAt: string;
}

export interface EnvCompareCell {
  profile: string;
  state: 'present' | 'missing' | 'empty' | 'encrypted' | string;
  digest?: string;
}

export interface EnvCompareRow {
  key: string;
  rowStatus: 'same' | 'different' | 'partial' | 'encrypted' | string;
  cells: EnvCompareCell[];
}

export interface EnvCompareReport {
  repoPath: string;
  profiles: string[];
  rows: EnvCompareRow[];
}

export interface ConflictHunk {
  index: number;
  currentLabel: string;
  incomingLabel: string;
  currentText: string;
  incomingText: string;
}

export interface ConflictFileDetail {
  filePath: string;
  hunks: ConflictHunk[];
  rawContent: string;
}

export interface RuleSimulationMatch {
  path: string;
  severity: 'block' | 'warn' | string;
  rule: string;
  detail: string;
}

export interface RuleSimulationReport {
  repoPath: string;
  filesChecked: number;
  wouldBlock: number;
  wouldWarn: number;
  identityOk: boolean;
  matches: RuleSimulationMatch[];
}

export interface RepoRemoteInfo {
  name: string;
  fetchUrl: string;
  pushUrl: string;
  protocol: 'ssh' | 'https' | 'local' | 'other' | string;
}

export interface CommitGraphNode {
  hash: string;
  shortHash: string;
  parents?: string[];
  refs?: string[];
  authorName: string;
  authorEmail: string;
  subject: string;
  date: string;
  isPushed: boolean;
}

export interface TelemetrySettingsView {
  enabled: boolean;
  endpoint: string;
  hasApiKey: boolean;
  apiKeyMasked?: string;
  installId: string;
  environment: string;
  captureCli: boolean;
  captureDesktop: boolean;
  capturePanics: boolean;
  captureBreadcrumbs: boolean;
  queuedCount: number;
  recentCount: number;
  lastUploadAt?: string;
  lastUploadError?: string;
  privacyNotice: string;
}

export interface TelemetryConfigInput {
  enabled: boolean;
  endpoint: string;
  apiKey?: string;
  clearApiKey?: boolean;
  installId?: string;
  environment: string;
  captureCli: boolean;
  captureDesktop: boolean;
  capturePanics: boolean;
  captureBreadcrumbs?: boolean;
}

export interface TelemetryBreadcrumb {
  at: string;
  category: string;
  target: string;
  detail?: string;
}

export interface TelemetryPayloadEvent {
  event_id: string;
  install_id: string;
  app_version: string;
  os: string;
  arch: string;
  surface: string;
  severity: string;
  command_or_view: string;
  error_code: string;
  fingerprint: string;
  message: string;
  stack_trace?: string;
  breadcrumbs?: TelemetryBreadcrumb[];
  context?: Record<string, string>;
  occurred_at: string;
}

export interface TelemetryFlushResult {
  sentCount: number;
  remainingCount: number;
  endpoint: string;
  message: string;
}
