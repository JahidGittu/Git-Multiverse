import {
  captureOptInDesktopError,
  getTelemetryCurrentView,
  recordBreadcrumb,
  sanitizeUiString,
} from '../utils/telemetryBreadcrumbs';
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
  DirectoryRule,
  SwitchResult,
  MismatchedCommit,
  OAuthImportResult,
  RepoStatusOverview,
  RepoConfigInspection,
  RescueFixResult,
  CredentialStatusInfo,
  HookStatusResult,
  BackupActionResult,
  DeviceCodeResponse,
  CommitInfo,
  ReauthorResult,
  CloneEntry,
  SetupAccountSelection,
  UninstallProgress,
  UninstallSummary,
  WorkbenchUIState,
  RepoAuthTestResult,
  TokenHealthResult,
  GitHubScopeInfo,
  AccountPermissionStatus,
  TokenPermissionRefreshResult,
  SupportBundleResult,
  UpdateCheckResult,
  UpdateApplyResult,
  DesktopUpdateState,
  ConfigPreviewResult,
  RepoSafetyReport,
  AuthPickerContext,
  WorkingTreeStatus,
  RepoBranchInfo,
  SafeCommitResult,
  SafePushResult,
  SafeSyncResult,
  EnvFileSummary,
  EnvEntry,
  EnvLockResult,
  RepoTeammatesDiscovery,
  CheckpointInfo,
  CheckpointRestoreResult,
  CommitSuggestResult,
  SyncConfig,
  PairedDevice,
  DeviceTrustRecord,
  DevicePruneResult,
  LANPeerBeacon,
  ShelfExportResult,
  ShelfImportResult,
  FolderSnapshotSummary,
  SmartSyncResult,
  LANReceiveStatus,
  AutoShadowResult,
  GitHubVaultSnapshotSummary,
  AutoSyncRunSummary,
  WorkspaceSummary,
  RepoContextResult,
  WorkspaceTeam,
  WorkspaceProject,
  ProjectGrant,
  RoleBinding,
  WorkspaceSignerKey,
  WorkspaceGovernanceSnapshot,
  AuthzDecision,
  SignedWorkspaceManifest,
  EnrolledVaultDevice,
  VaultAccessRequest,
  VaultAccessLease,
  VaultGovernanceSnapshot,
  WorkspaceSyncPolicySummary,
  WorkspaceTrustRefreshResult,
  SyncTransferSession,
  WorkspaceActivitySummary,
  WorkspaceCleanPreview,
  WorkspaceCleanResult,
  WorkspaceProjectHealthReport,
  EnvCompareReport,
  ConflictFileDetail,
  RuleSimulationReport,
  RepoRemoteInfo,
  CommitGraphNode,
  TelemetryBreadcrumb,
  TelemetrySettingsView,
  TelemetryConfigInput,
  TelemetryPayloadEvent,
  TelemetryFlushResult,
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

export const isWailsRuntime = (): boolean => Boolean(window.go?.main?.App);

function secureRandomHex(byteLen: number): string {
  const buf = new Uint8Array(byteLen);
  globalThis.crypto.getRandomValues(buf);
  return Array.from(buf, (b) => b.toString(16).padStart(2, '0')).join('');
}

// Browser preview state for UI verification when Wails WebView2 runtime is not attached.
const previewState = (() => {
  const now = new Date().toISOString();
  const accounts: Account[] = [
    {
      id: 'acc-personal',
      user_id: 'user-guest',
      name: 'alex-personal',
      display_name: 'Alex Rivera',
      email: 'alex@personal.dev',
      username: 'alex-dev',
      provider: 'github',
      account_type: 'personal',
      ssh_key_id: 'key-personal',
      gpg_key_id: '',
      has_token: true,
      ssh_ready: true,
      ssh_key_name: 'id_ed25519_personal',
      auth_summary: 'Token + SSH (id_ed25519_personal)',
      is_active: true,
      is_default: true,
      settings: { displayName: 'Alex Rivera' },
      last_used: now,
      created_at: now,
      updated_at: now,
    },
    {
      id: 'acc-work',
      user_id: 'user-guest',
      name: 'acme-work',
      display_name: 'Alex Rivera (Acme)',
      email: 'alex@acme-corp.dev',
      username: 'alex-acme',
      provider: 'github',
      account_type: 'work',
      ssh_key_id: 'key-personal',
      ssh_ready: true,
      ssh_key_name: 'id_ed25519_personal',
      auth_summary: 'Token + SSH (id_ed25519_personal)',
      gpg_key_id: '',
      has_token: true,
      is_active: true,
      is_default: false,
      settings: { organization: 'acme-corp' },
      last_used: now,
      created_at: now,
      updated_at: now,
    },
    {
      id: 'acc-client',
      user_id: 'user-guest',
      name: 'client-org',
      display_name: 'Client Workspace',
      email: 'alex@client-org.dev',
      username: 'alex-client',
      provider: 'github',
      account_type: 'shared',
      ssh_key_id: null,
      ssh_ready: false,
      auth_summary: 'Add PAT or SSH',
      gpg_key_id: '',
      has_token: false,
      is_active: true,
      is_default: false,
      settings: {},
      last_used: null,
      created_at: now,
      updated_at: now,
    },
  ];

  const sshKeys: SSHKey[] = [
    {
      id: 'key-personal',
      user_id: 'user-guest',
      name: 'id_ed25519_personal',
      public_key: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPreviewExampleKeyNotReal0001 alex@personal.dev',
      fingerprint: 'SHA256:GitMultiversePreviewFingerprint01',
      key_type: 'ed25519',
      passphrase_encrypted: false,
      last_used: now,
      created_at: now,
    },
  ];

  const patterns: Pattern[] = [
    {
      id: 'pat-acme',
      account_id: 'acc-work',
      pattern_type: 'org',
      pattern: 'acme-corp',
      priority: 9,
      is_enabled: true,
      is_system: false,
      created_at: now,
      updated_at: now,
    },
    {
      id: 'pat-personal',
      account_id: 'acc-personal',
      pattern_type: 'org',
      pattern: 'alex-dev',
      priority: 8,
      is_enabled: true,
      is_system: false,
      created_at: now,
      updated_at: now,
    },
  ];

  const rules: DirectoryRule[] = [
    {
      directory: 'C:/Users/dev/Projects/Personal/',
      accountName: 'alex-personal',
      email: 'alex@personal.dev',
      profilePath: 'C:/Users/dev/.gitconfig-personal',
      exists: true,
    },
  ];

  const repos: RepoScanResult[] = [
    {
      path: 'C:\\Users\\dev\\Projects\\ClientSite\\images',
      remoteUrl: 'https://github.com/acme-corp/marketing-grid-site.git',
      userName: 'Your Name',
      userEmail: 'your.email@example.com',
      accountName: '',
      status: 'unknown-identity',
      hasIssue: true,
      issueTag: 'Subfolder .git',
      issueReason: 'Local placeholder overrides global profile; initialized in images/ subfolder',
      fixId: 'move-repo-up',
      fixLabel: 'Move .git Up',
      branch: 'main',
      protocol: 'https',
      dirtyCount: 2,
      unpushedCount: 2,
      unpushedMismatchCount: 1,
    },
    {
      path: 'C:\\Users\\dev\\Projects\\Git-Multiverse',
      remoteUrl: 'git@github.com-personal:alex-dev/Git-Multiverse.git',
      userName: 'alex-personal',
      userEmail: 'alex@personal.dev',
      accountName: 'alex-personal',
      namespace: 'gitmultiverse:alex-personal',
      status: 'ok',
      hasIssue: false,
      branch: 'main',
      protocol: 'ssh',
      dirtyCount: 2,
      unpushedCount: 1,
      unpushedMismatchCount: 0,
    },
  ];

  const workingTreeByRepo: Record<string, WorkingTreeStatus> = {
    'C:\\Users\\dev\\Projects\\Git-Multiverse': {
      repoPath: 'C:\\Users\\dev\\Projects\\Git-Multiverse',
      currentBranch: 'main',
      upstream: 'origin/main',
      aheadCount: 1,
      behindCount: 0,
      detachedHead: false,
      files: [
        {
          path: 'frontend/src/App.tsx',
          code: 'M ',
          status: 'modified',
          staged: true,
          unstaged: false,
          sensitive: false,
          oversized: false,
        },
        {
          path: '.env.local',
          code: '??',
          status: 'untracked',
          staged: false,
          unstaged: true,
          sensitive: true,
          oversized: false,
        },
      ],
      stagedCount: 1,
      unstagedCount: 0,
      untrackedCount: 1,
      conflictedCount: 0,
      clean: false,
      canUndoCommit: true,
    },
    'C:\\Users\\dev\\Projects\\ClientSite\\images': {
      repoPath: 'C:\\Users\\dev\\Projects\\ClientSite\\images',
      currentBranch: 'main',
      upstream: 'origin/main',
      aheadCount: 2,
      behindCount: 0,
      detachedHead: false,
      files: [
        {
          path: 'styles/grid.css',
          code: ' M',
          status: 'modified',
          staged: false,
          unstaged: true,
          sensitive: false,
          oversized: false,
        },
        {
          path: '.env',
          code: '??',
          status: 'untracked',
          staged: false,
          unstaged: true,
          sensitive: true,
          oversized: false,
        },
      ],
      stagedCount: 0,
      unstagedCount: 1,
      untrackedCount: 1,
      conflictedCount: 0,
      clean: false,
      canUndoCommit: true,
    },
  };

  const inspectionByRepo: Record<string, RepoConfigInspection> = {
    'C:\\Users\\dev\\Projects\\ClientSite\\images': {
      repoPath: 'C:\\Users\\dev\\Projects\\ClientSite\\images',
      isGitRepo: true,
      wrongFolder: {
        detected: true,
        currentRepoRoot: 'C:\\Users\\dev\\Projects\\ClientSite\\images',
        suggestedParent: 'C:\\Users\\dev\\Projects\\ClientSite',
        reason: "Repository was initialized inside asset folder 'images/', while parent 'ClientSite/' contains project files and has no .git.",
      },
      effectiveName: 'Your Name',
      effectiveEmail: 'your.email@example.com',
      effectiveNamespace: '',
      effectiveCredUsername: '',
      activeAccount: '',
      matchedAccount: 'acme-work',
      waterfall: [
        { key: 'user.name', value: 'Your Name', scope: 'local', origin: '.git/config' },
        { key: 'user.email', value: 'your.email@example.com', scope: 'local', origin: '.git/config' },
        { key: 'remote.origin.url', value: 'https://github.com/acme-corp/marketing-grid-site.git', scope: 'local', origin: '.git/config' },
        { key: 'user.name', value: 'Alex Rivera', scope: 'global', origin: 'C:/Users/dev/.gitconfig', overriddenBy: 'local (Your Name)' },
        { key: 'user.email', value: 'alex@personal.dev', scope: 'global', origin: 'C:/Users/dev/.gitconfig', overriddenBy: 'local (your.email@example.com)' },
        { key: 'url.git@github.com-personal:alex-dev/.insteadof', value: 'https://github.com/alex-dev/', scope: 'global', origin: 'C:/Users/dev/.gitconfig' },
      ],
      remotes: [
        {
          name: 'origin',
          url: 'https://github.com/acme-corp/marketing-grid-site.git',
          protocol: 'https',
          host: 'github.com',
          owner: 'acme-corp',
          repo: 'marketing-grid-site',
          expectedAccount: 'acme-work',
          expectedEmail: 'alex@acme-corp.dev',
          authMechanism: 'windows-gcm',
          conflictingRule: "Global rule 'https://github.com/alex-dev/' -> 'git@github.com-personal:alex-dev/' does not match 'acme-corp/...', falling back to cached HTTPS credentials",
        },
      ],
      credentialHelpers: ['manager'],
      useHttpPath: false,
      osCachedCredentials: ['git:https://github.com (alex-client)'],
      hooksInstalled: false,
      globalHookInstalled: false,
      issues: [
        {
          id: 'local-placeholder-override',
          severity: 'critical',
          title: "Local placeholder identity ('Your Name <your.email@example.com>') overrides global profile",
          rootCause: 'Placeholder git config values in .git/config override your ~/.gitconfig and includeIf rules.',
          explanation: 'Unsetting local user.name and user.email lets your global or directory-matched profile take effect immediately.',
          fixId: 'unset-local-identity',
          fixLabel: 'Unset local placeholder overrides',
          fixCommand: 'git config --unset user.name && git config --unset user.email',
        },
        {
          id: 'insteadof-bypass-origin',
          severity: 'warning',
          title: 'Org URL bypasses personal insteadOf SSH rewrite',
          rootCause: "Org repository 'acme-corp/...' misses your personal insteadOf rewrite and hits cached Windows Credential Manager (alex-client -> 403).",
          explanation: 'Enable !gitm credential helper with useHttpPath=true so HTTPS pushes use acme-work tokens cleanly.',
          fixId: 'bind-account-https',
          fixLabel: 'Bind repo to acme-work & enable !gitm credential',
          fixCommand: 'gitm switch acme-work && git config --global credential.helper "!gitm credential"',
          params: { account: 'acme-work', clearCached: 'true' },
        },
        {
          id: 'wrong-folder-init',
          severity: 'warning',
          title: 'Git initialized inside a subfolder (images)',
          rootCause: "Repository initialized inside 'images/' while parent 'ClientSite/' lacks .git.",
          explanation: "Only files inside images/ are tracked; parent HTML/CSS files are excluded.",
          fixId: 'move-repo-up',
          fixLabel: 'Move .git up to parent folder (ClientSite)',
          fixCommand: 'gitm repo move-up --path "C:\\Users\\dev\\Projects\\ClientSite\\images"',
        },
      ],
    },
    'C:\\Users\\dev\\Projects\\Git-Multiverse': {
      repoPath: 'C:\\Users\\dev\\Projects\\Git-Multiverse',
      isGitRepo: true,
      wrongFolder: { detected: false },
      effectiveName: 'Alex Rivera',
      effectiveEmail: 'alex@personal.dev',
      effectiveNamespace: 'gitmultiverse:alex-personal',
      effectiveCredUsername: 'alex-dev',
      activeAccount: 'alex-personal',
      matchedAccount: 'alex-personal',
      waterfall: [
        { key: 'user.name', value: 'Alex Rivera', scope: 'local', origin: '.git/config' },
        { key: 'user.email', value: 'alex@personal.dev', scope: 'local', origin: '.git/config' },
        { key: 'credential.namespace', value: 'gitmultiverse:alex-personal', scope: 'local', origin: '.git/config' },
        { key: 'credential.helper', value: '!gitm credential', scope: 'global', origin: '~/.gitconfig' },
      ],
      remotes: [
        {
          name: 'origin',
          url: 'git@github.com-personal:alex-dev/Git-Multiverse.git',
          protocol: 'ssh',
          host: 'github.com-personal',
          owner: 'alex-dev',
          repo: 'Git-Multiverse',
          expectedAccount: 'alex-personal',
          expectedEmail: 'alex@personal.dev',
          authMechanism: 'ssh-identities-only',
        },
      ],
      credentialHelpers: ['!gitm credential'],
      useHttpPath: true,
      osCachedCredentials: [],
      hooksInstalled: true,
      globalHookInstalled: true,
      issues: [],
    },
  };

  let syncConfig: SyncConfig = {
    policy: 'paused',
    syncFolder: '',
    githubAccount: '',
    autoIncludeEnv: true,
    autoOnCommit: false,
    syncScope: 'selected',
    watchedRepos: ['C:\\Users\\dev\\Projects\\Git-Multiverse'],
    autoWatchNewRepos: false,
    lanEnabled: false,
    experimentalLanEnabled: false,
  };
  const syncRuntime = {
    config: syncConfig,
    peerApproved: false,
  };

  return { accounts, sshKeys, patterns, rules, repos, inspectionByRepo, workingTreeByRepo, syncRuntime };
})();

const TELEMETRY_METHODS = new Set([
  'GetTelemetrySettings',
  'SaveTelemetrySettings',
  'ListQueuedTelemetryEvents',
  'ListRecentTelemetryErrors',
  'GetSampleTelemetryPayload',
  'ClearTelemetryQueue',
  'SendTelemetryQueueNow',
  'ReportDesktopError',
  'ReportDesktopErrorDetailed',
]);

const PREVIEW_ALLOWED_EXTERNAL_ORIGINS: Record<string, string> = {
  'github.com': 'https://github.com',
  'www.github.com': 'https://www.github.com',
  'gitlab.com': 'https://gitlab.com',
  'bitbucket.org': 'https://bitbucket.org',
};

function sanitizePreviewExternalURL(raw: unknown): string {
  const fallback = 'https://github.com/JahidGittu/Git-Multiverse/releases';
  if (typeof raw !== 'string' || !raw.trim()) return fallback;
  try {
    const parsed = new URL(raw.trim());
    const host = parsed.hostname.toLowerCase();
    if (
      parsed.protocol !== 'https:' ||
      !Object.prototype.hasOwnProperty.call(PREVIEW_ALLOWED_EXTERNAL_ORIGINS, host)
    ) {
      return fallback;
    }
    const safeOrigin = PREVIEW_ALLOWED_EXTERNAL_ORIGINS[host];
    return `${safeOrigin}${parsed.pathname}${parsed.search}${parsed.hash}`;
  } catch {
    return fallback;
  }
}

async function callGo<T>(method: string, ...args: unknown[]): Promise<T> {
  const startedAt = typeof performance !== 'undefined' ? performance.now() : Date.now();
  const isTelemetrySelfCall = TELEMETRY_METHODS.has(method);
  const invoke = async () => {
    if (window.go?.main?.App?.[method]) {
      return (await window.go.main.App[method](...args)) as T;
    }
    return previewDispatch<T>(method, args);
  };

  try {
    const res = await invoke();
    if (!isTelemetrySelfCall) {
      const elapsed = Math.round((typeof performance !== 'undefined' ? performance.now() : Date.now()) - startedAt);
      if (elapsed >= 3000) {
        recordBreadcrumb('rpc.slow', method, `${elapsed}ms`);
        void captureOptInDesktopError(
          `rpc/${method}`,
          'UX_SLOW_RPC',
          `RPC ${method} took ${elapsed}ms from ${getTelemetryCurrentView()}`,
        );
      } else {
        recordBreadcrumb('rpc.ok', method, `${elapsed}ms`);
      }
    }
    return res;
  } catch (err) {
    if (!isTelemetrySelfCall) {
      const elapsed = Math.round((typeof performance !== 'undefined' ? performance.now() : Date.now()) - startedAt);
      const errMsg = sanitizeUiString(err, 400);
      recordBreadcrumb('rpc.err', method, `${elapsed}ms: ${errMsg}`);
      void captureOptInDesktopError(`rpc/${method}`, 'RPC_ERROR', `${method} failed: ${errMsg}`);
    }
    throw err;
  }
}

let previewInstallStep = 0;
let previewUninstallStep = 0;
let previewDownloadStartMs = 0;
let previewPostUpdateNotice = (() => {
  if (typeof window === 'undefined') return '';
  const raw = new URLSearchParams(window.location.search).get('postUpdate') || '';
  const match = /^([0-9]+\.[0-9]+\.[0-9]+)$/.exec(raw.trim());
  return match ? match[1] : '';
})();
let previewDesktopUpdateState: DesktopUpdateState = (() => {
  const wantAvailable =
    typeof window !== 'undefined' &&
    new URLSearchParams(window.location.search).get('previewUpdate') === 'available';
  return wantAvailable
    ? {
        state: 'available',
        currentVersion: '3.0.19',
        latestVersion: '3.0.20',
        updateAvailable: true,
        supportsInAppInstall: true,
        assetName: 'gitmultiverse-windows-amd64-v3.0.20.exe',
        downloadUrl:
          'https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.20/gitmultiverse-windows-amd64-v3.0.20.exe',
        releaseUrl: 'https://github.com/JahidGittu/Git-Multiverse/releases/tag/v3.0.20',
        message: 'Version 3.0.20 is available.',
      }
    : {
        state: 'idle',
        currentVersion: '3.0.19',
        latestVersion: '3.0.19',
        updateAvailable: false,
        supportsInAppInstall: true,
        releaseUrl: 'https://github.com/JahidGittu/Git-Multiverse/releases',
        message: 'Up to date (v3.0.19).',
      };
})();
let previewScanRootsCache: string[] = ['C:\\Users\\dev\\Projects', 'C:\\Users\\dev\\Workspace'];
let previewWorkbenchStateCache: WorkbenchUIState = {
  visualSpecVersion: 2,
  windowWidth: 1280,
  windowHeight: 820,
  maximized: false,
  zoomLevel: 1.0,
  theme: 'light',
  density: 'comfortable',
  codeFontSize: 13,
  explorerOpen: true,
  outputOpen: false,
  activeTab: 'overview',
  activeRepo: '',
  accountsSub: 'profiles',
  reposSub: 'clone',
  systemSub: 'general',
  pinnedRepos: ['C:\\Users\\dev\\Projects\\Git-Multiverse'],
  projectGroups: [
    {
      id: 'grp-dokani',
      name: 'Dokani SaaS',
      description: 'Core platform services & client portal',
      repoPaths: ['C:\\Users\\dev\\Projects\\Git-Multiverse', 'C:\\Users\\dev\\Projects\\ClientSite\\images'],
    },
  ],
};

async function previewDispatch<T>(method: string, args: unknown[]): Promise<T> {
  const defaultPath = 'C:\\Users\\dev\\Projects\\ClientSite\\images';
  switch (method) {
    case 'WindowMinimize':
    case 'WindowToggleMaximize':
    case 'WindowClose':
      return undefined as T;
    case 'WindowIsMaximized':
      return false as T;
    case 'SelectDirectory':
      return 'C:\\Users\\dev\\Projects\\ClientSite' as T;
    case 'SelectFile':
      return 'C:\\Users\\dev\\.config\\gitmultiverse\\gitmultiverse-backup.json' as T;
    case 'SaveFileDialog':
      return 'C:\\Users\\dev\\.config\\gitmultiverse\\gitmultiverse-backup.json' as T;
    case 'OpenExternalURL':
      window.open(sanitizePreviewExternalURL(args[0]), '_blank', 'noopener');
      return undefined as T;
    case 'OpenInFileExplorer':
      return undefined as T;
    case 'ShouldShowInstaller':
      return false as T;
    case 'GetBootMode': {
      const q = new URLSearchParams(window.location.search);
      const m = q.get('setup');
      if (m === '1') return 'installer' as T;
      if (m === 'uninstall') return 'uninstaller' as T;
      if (q.get('authpicker') === '1') return 'auth-picker' as T;
      return 'workbench' as T;
    }
    case 'GetInitialRepo':
      return '' as T;
    case 'GetAuthPickerContext':
      return {
        repoPath: 'C:\\Users\\dev\\Projects\\Git-Multiverse',
        host: 'github.com',
      } satisfies AuthPickerContext as T;
    case 'SubmitAuthPickerSelection':
    case 'CancelAuthPicker':
      return undefined as T;
    case 'InspectRepoSafety':
      return {
        envFiles: [],
        largeFiles: [],
        secretFindings: [],
        indexLocked: false,
        indexLockStale: false,
        detachedHead: false,
        upstreamTracking: true,
        currentBranch: 'main',
        unpushedTagNames: [],
        phantomDiffCount: 0,
        missingLongPaths: false,
      } satisfies RepoSafetyReport as T;
    case 'ClearRepoIndexLock':
      return '.git/index.lock' as T;
    case 'ScrubRepoUnpushedFile':
    case 'ToggleRepoSSHSigning': {
      const rp = String(args[0] || defaultPath);
      const insp = previewState.inspectionByRepo[rp] || previewState.inspectionByRepo[defaultPath];
      return {
        fixId: method === 'ScrubRepoUnpushedFile' ? 'scrub-unpushed-secret' : 'enable-ssh-signing',
        success: true,
        summary:
          method === 'ScrubRepoUnpushedFile'
            ? 'Scrubbed sensitive file from unpushed commits cleanly.'
            : 'Updated SSH commit signing config cleanly.',
        actionsTaken: ['Updated local config cleanly'],
        updatedInspection: structuredClone(insp),
      } satisfies RescueFixResult as T;
    }
    case 'GetDefaultInstallDir':
      return 'C:\\Users\\dev\\AppData\\Local\\GitMultiverse' as T;
    case 'DiscoverSetupAccounts':
      return [...previewState.accounts] as T;
    case 'RunInstallation':
    case 'RunInstallationWithAccounts':
      previewInstallStep = 0;
      return undefined as T;
    case 'GetInstallProgress': {
      previewInstallStep += 1;
      if (previewInstallStep >= 4) {
        return { step: 10, totalSteps: 10, message: 'Setup complete!', percent: 100, done: true, error: '' } as T;
      }
      const steps = [
        { step: 2, totalSteps: 10, message: 'Creating installation directories...', percent: 25, done: false, error: '' },
        { step: 5, totalSteps: 10, message: 'Importing selected Git identities (deduplicated)...', percent: 55, done: false, error: '' },
        { step: 8, totalSteps: 10, message: 'Updating PATH and shell integration...', percent: 85, done: false, error: '' },
      ];
      return steps[previewInstallStep - 1] as T;
    }
    case 'LaunchInstalledAppAndQuit':
      return true as T;
    case 'GetUninstallSummary':
      return {
        installDir: 'C:\\Users\\dev\\AppData\\Local\\GitMultiverse',
        configDir: 'C:\\Users\\dev\\.config\\gitmultiverse',
      } satisfies UninstallSummary as T;
    case 'RunUninstallation':
      previewUninstallStep = 0;
      return undefined as T;
    case 'GetUninstallProgress': {
      previewUninstallStep += 1;
      if (previewUninstallStep >= 4) {
        return {
          step: 7,
          totalSteps: 7,
          message: 'Uninstallation complete',
          percent: 100,
          done: true,
          remainingPaths: [],
          error: '',
        } satisfies UninstallProgress as T;
      }
      const steps: UninstallProgress[] = [
        { step: 2, totalSteps: 7, message: 'Removing PATH & Windows registry entries...', percent: 28, done: false, remainingPaths: [], error: '' },
        { step: 4, totalSteps: 7, message: 'Cleaning Git credential helpers & shell hooks...', percent: 60, done: false, remainingPaths: [], error: '' },
        { step: 6, totalSteps: 7, message: 'Deleting local vault & binaries...', percent: 88, done: false, remainingPaths: [], error: '' },
      ];
      return steps[previewUninstallStep - 1] as T;
    }
    case 'FinishUninstallAndQuit':
    case 'LaunchUninstallerAndQuit':
      return undefined as T;
    case 'ImportGitAccounts':
      return previewState.accounts.length as T;
    case 'GetDashboardStats':
      return {
        totalAccounts: previewState.accounts.length,
        totalSSHKeys: previewState.sshKeys.length,
        totalClones: 14,
        totalPatterns: previewState.patterns.length,
        gitVersion: 'git version 2.47.1.windows.1',
        cliAvailable: true,
        isInstalled: true,
        credentialHelperActive: true,
        globalHookInstalled: false,
        activeAccount: previewState.accounts[0]?.name || 'None',
        activeEmail: previewState.accounts[0]?.email || '',
        recentClones: [
          {
            id: 'cl-1',
            url: 'https://github.com/acme-corp/marketing-grid-site.git',
            repositoryName: 'marketing-grid-site',
            provider: 'github',
            accountName: 'acme-work',
            localPath: 'C:\\Users\\dev\\Projects\\ClientSite',
            confidence: 0.94,
            createdAt: new Date().toISOString(),
          },
        ] satisfies CloneEntry[],
        accountsByType: { github: 3 },
      } as T;
    case 'GetStatus': {
      const rp = String(args[0] || defaultPath);
      const insp = await previewDispatch<RepoConfigInspection>('InspectRepoConfig', [rp]);
      return {
        name: insp.effectiveName,
        email: insp.effectiveEmail,
        account: insp.activeAccount || previewState.accounts[0]?.name || '',
        namespace: insp.effectiveNamespace,
        credentialHelperActive: insp.credentialHelpers.some((h) => h.includes('gitm credential')),
        useHttpPath: insp.useHttpPath,
        globalHookInstalled: insp.globalHookInstalled,
        rulesCount: previewState.rules.length,
        accountsCount: previewState.accounts.length,
        inspection: insp,
      } as T;
    }
    case 'InspectRepoConfig': {
      const rp = String(args[0] || defaultPath);
      const existing = previewState.inspectionByRepo[rp];
      if (existing) return structuredClone(existing) as T;
      return structuredClone(previewState.inspectionByRepo[defaultPath]) as T;
    }
    case 'AnalyzeError': {
      const rp = String(args[0] || defaultPath);
      const errText = String(args[1] || '');
      const base = await previewDispatch<RepoConfigInspection>('InspectRepoConfig', [rp]);
      if (errText.toLowerCase().includes('403') || errText.toLowerCase().includes('denied to')) {
        base.issues = [
          {
            id: 'error-403-preview',
            severity: 'critical',
            title: 'HTTP 403 Push Denied: Authenticated as wrong cached account',
            rootCause: 'Git used Windows Credential Manager (alex-client) instead of your bound GitMultiverse token.',
            explanation: 'Commit author config does not control HTTP transport credentials. Bind alex-personal and enable !gitm credential.',
            fixId: 'bind-account-https',
            fixLabel: 'Bind alex-personal + enable !gitm credential + clear cached login',
            fixCommand: 'gitm switch alex-personal --scope local',
            params: { account: 'alex-personal', clearCached: 'true' },
          },
          ...base.issues.filter((i) => i.id !== 'error-403-preview'),
        ];
      }
      return base as T;
    }
    case 'ApplyRescueFix': {
      const rp = String(args[0] || defaultPath);
      const fixID = String(args[1] || '');
      const insp = previewState.inspectionByRepo[rp] || previewState.inspectionByRepo[defaultPath];
      if (fixID === 'unset-local-identity') {
        insp.effectiveName = 'Alex Rivera';
        insp.effectiveEmail = 'alex@personal.dev';
        insp.waterfall = insp.waterfall.filter((w) => !(w.scope === 'local' && (w.key === 'user.name' || w.key === 'user.email')));
        insp.issues = insp.issues.filter((i) => i.id !== 'local-placeholder-override');
      } else if (fixID === 'bind-account-https' || fixID === 'enable-gitm-credential') {
        insp.credentialHelpers = ['!gitm credential'];
        insp.useHttpPath = true;
        insp.effectiveNamespace = 'gitmultiverse:alex-personal';
        insp.activeAccount = 'alex-personal';
        insp.osCachedCredentials = [];
        insp.remotes.forEach((r) => {
          if (r.protocol === 'https') {
            r.authMechanism = 'gitm-credential';
            r.conflictingRule = '';
          }
        });
        insp.issues = insp.issues.filter((i) => !i.id.includes('403') && !i.id.includes('insteadof'));
      } else if (fixID === 'switch-remote-ssh') {
        insp.remotes.forEach((r) => {
          r.protocol = 'ssh';
          r.url = `git@github.com-personal:${r.owner}/${r.repo}.git`;
          r.authMechanism = 'ssh-identities-only';
          r.conflictingRule = '';
        });
        insp.issues = insp.issues.filter((i) => !i.id.includes('403') && !i.id.includes('insteadof'));
      } else if (fixID === 'move-repo-up') {
        const parent = insp.wrongFolder.suggestedParent || 'C:\\Users\\dev\\Projects\\ClientSite';
        insp.wrongFolder = { detected: false };
        insp.repoPath = parent;
        insp.issues = insp.issues.filter((i) => i.id !== 'wrong-folder-init');
      }
      return {
        fixId: fixID,
        success: true,
        summary: `Applied ${fixID}`,
        actionsTaken: [`Executed ${fixID} cleanly in workspace`],
        updatedInspection: structuredClone(insp),
      } as T;
    }
    case 'UnsetRepoConfig': {
      const rp = String(args[0] || defaultPath);
      const scope = String(args[1] || 'local');
      const key = String(args[2] || '');
      const insp = previewState.inspectionByRepo[rp] || previewState.inspectionByRepo[defaultPath];
      insp.waterfall = insp.waterfall.filter((w) => !(w.scope === scope && w.key === key));
      return structuredClone(insp) as T;
    }
    case 'SwitchProfile': {
      const accountName = String(args[0] || '');
      const scope = String(args[1] || 'local');
      const dir = String(args[2] || '');
      const found = previewState.accounts.find((a) => a.name.toLowerCase() === accountName.toLowerCase()) || previewState.accounts[0];
      return {
        account: found.name,
        displayName: found.display_name || found.name,
        email: found.email,
        scope,
        sshKey: found.ssh_key_id ? 'id_ed25519_jahid' : '',
        sshHostAlias: found.ssh_key_id ? `github.com-${found.name.toLowerCase()}` : '',
        gpgKey: found.gpg_key_id,
        directory: dir,
        credentialHelperConfigured: found.has_token,
        hasStoredToken: found.has_token,
      } as T;
    }
    case 'GetAccounts':
      return [...previewState.accounts] as T;
    case 'CreateAccount': {
      const input = args[0] as CreateAccountInput;
      const created: Account = {
        id: 'acc-' + secureRandomHex(4),
        user_id: 'user-guest',
        name: input.name,
        display_name: input.display_name || input.name,
        email: input.email,
        username: input.username,
        provider: input.provider,
        account_type: input.account_type || 'personal',
        ssh_key_id: input.ssh_key_id || null,
        gpg_key_id: input.gpg_key_id || '',
        has_token: false,
        is_active: true,
        is_default: input.is_default,
        settings: input.settings || {},
        last_used: null,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      };
      previewState.accounts.push(created);
      return created as T;
    }
    case 'StoreAccountCredential': {
      const id = String(args[0]);
      const tok = String(args[1] || '');
      const acc = previewState.accounts.find((a) => a.id === id);
      if (acc) acc.has_token = true;
      return (tok.length > 8 ? tok.slice(0, 4) + '••••' + tok.slice(-4) : '••••••••') as T;
    }
    case 'DeleteAccountCredential': {
      const id = String(args[0]);
      const acc = previewState.accounts.find((a) => a.id === id);
      if (acc) acc.has_token = false;
      return undefined as T;
    }
    case 'GetAccountCredentialStatus': {
      const id = String(args[0]);
      const acc = previewState.accounts.find((a) => a.id === id);
      return { accountId: id, hasToken: Boolean(acc?.has_token), masked: acc?.has_token ? 'ghp_••••9x2z' : '' } as T;
    }
    case 'ImportGHTokenForAccount': {
      const id = String(args[0]);
      const acc = previewState.accounts.find((a) => a.id === id);
      if (acc) acc.has_token = true;
      return { accountId: id, hasToken: true, masked: 'gho_••••ghcli' } as T;
    }
    case 'DeleteAccount':
    case 'RemoveAccountCompletely': {
      const id = String(args[0]);
      const idx = previewState.accounts.findIndex((a) => a.id === id);
      if (idx >= 0) previewState.accounts.splice(idx, 1);
      return undefined as T;
    }
    case 'SetDefaultAccount': {
      const id = String(args[0]);
      previewState.accounts.forEach((a) => (a.is_default = a.id === id));
      return undefined as T;
    }
    case 'GetSSHKeys':
      return [...previewState.sshKeys] as T;
    case 'GenerateSSHKey': {
      const k: SSHKey = {
        id: 'key-' + secureRandomHex(4),
        user_id: 'user-guest',
        name: String(args[0] || 'id_ed25519_custom'),
        public_key: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINewPreviewKeyGenerated user@gitmultiverse',
        fingerprint: 'SHA256:' + secureRandomHex(12),
        key_type: String(args[1] || 'ed25519'),
        passphrase_encrypted: false,
        last_used: null,
        created_at: new Date().toISOString(),
      };
      previewState.sshKeys.push(k);
      return k as T;
    }
    case 'DeleteSSHKey': {
      const id = String(args[0]);
      const idx = previewState.sshKeys.findIndex((k) => k.id === id);
      if (idx >= 0) previewState.sshKeys.splice(idx, 1);
      return undefined as T;
    }
    case 'GetPatterns':
      return [...previewState.patterns] as T;
    case 'CreatePattern': {
      const input = args[0] as CreatePatternInput;
      const p: Pattern = {
        id: 'pat-' + secureRandomHex(4),
        account_id: input.account_id,
        pattern_type: input.pattern_type,
        pattern: input.pattern,
        priority: input.priority,
        is_enabled: true,
        is_system: false,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      };
      previewState.patterns.push(p);
      return p as T;
    }
    case 'DeletePattern': {
      const id = String(args[0]);
      const idx = previewState.patterns.findIndex((p) => p.id === id);
      if (idx >= 0) previewState.patterns.splice(idx, 1);
      return undefined as T;
    }
    case 'GetDirectoryRules':
      return [...previewState.rules] as T;
    case 'AddDirectoryRule': {
      const dir = String(args[0]);
      const accName = String(args[1]);
      const acc = previewState.accounts.find((a) => a.name === accName) || previewState.accounts[0];
      previewState.rules.push({
        directory: dir,
        accountName: acc.name,
        email: acc.email,
        profilePath: `C:/Users/dev/.config/gitmultiverse/profiles/${acc.name}.gitconfig`,
      });
      return undefined as T;
    }
    case 'RemoveDirectoryRule': {
      const dir = String(args[0]);
      const idx = previewState.rules.findIndex((r) => r.directory === dir);
      if (idx >= 0) previewState.rules.splice(idx, 1);
      return undefined as T;
    }
    case 'ScanRepositories':
      return [...previewState.repos] as T;
    case 'DetectAccount': {
      const url = String(args[0] || '').trim();
      const lower = url.toLowerCase();
      const ownerMatch = /(?:[:/])([A-Za-z0-9_.-]+)\/[A-Za-z0-9_.-]+(?:\.git)?$/i.exec(url);
      const owner = ownerMatch?.[1] || '';
      if (lower.includes('acme')) {
        return { account: previewState.accounts[1], pattern: 'org: acme-corp', confidence: 0.94, remoteOwner: owner || 'acme-corp' } as T;
      }
      if (lower.includes('alex-dev')) {
        return { account: previewState.accounts[0], pattern: 'owner: alex-dev', confidence: 0.95, remoteOwner: 'alex-dev' } as T;
      }
      if (lower.includes('client-org')) {
        return { account: previewState.accounts[2] || previewState.accounts[0], pattern: 'org: client-org', confidence: 0.92, remoteOwner: 'client-org' } as T;
      }
      return {
        account: previewState.accounts[0],
        pattern: '',
        confidence: 0.0,
        isFallbackOnly: Boolean(owner),
        remoteOwner: owner,
      } as T;
    }
    case 'RunDiagnostics':
      return [
        { name: 'git-installed', status: 'pass', message: 'Git 2.47.1 installed', severity: 'critical', canAutoFix: false },
        { name: 'git-credential-helper', status: 'warn', message: 'External helper active without multi-account isolation', severity: 'warning', canAutoFix: true },
        { name: 'global-pre-commit-hook', status: 'warn', message: 'Global pre-commit identity guard not active', severity: 'info', canAutoFix: true },
        { name: 'cli-in-path', status: 'pass', message: 'gitm CLI available', severity: 'warning', canAutoFix: true },
        { name: 'database-health', status: 'pass', message: 'SQLite vault database healthy', severity: 'critical', canAutoFix: false },
      ] as T;
    case 'ListCommits': {
      const rp = String(args[0] || '');
      if (rp.toLowerCase().includes('git-multiverse')) {
        return [
          {
            hash: 'c7f41e82b12d01944b89103f1c4b68c0834a9120',
            shortHash: 'c7f41e8',
            authorName: 'Alex Rivera',
            authorEmail: 'alex@personal.dev',
            committerName: 'Alex Rivera',
            committerEmail: 'alex@personal.dev',
            subject: 'feat(v2.1): add multi-drive scan roots and live auth probe',
            date: new Date().toISOString(),
            isPushed: true,
          },
        ] as T;
      }
      return [
        {
          hash: 'aa05ebe982a10044b2390e53d12c2f1091d85a12',
          shortHash: 'aa05ebe',
          authorName: 'Your Name',
          authorEmail: 'your.email@example.com',
          committerName: 'Your Name',
          committerEmail: 'your.email@example.com',
          subject: 'Grid Responsive Practice Resources',
          date: new Date().toISOString(),
          isPushed: false,
        },
      ] as T;
    }
    case 'FindMismatchedCommits': {
      const rp = String(args[0] || '');
      if (rp.toLowerCase().includes('git-multiverse')) {
        return [] as T;
      }
      return [
        {
          hash: 'aa05ebe982a10044b2390e53d12c2f1091d85a12',
          authorName: 'Your Name',
          authorEmail: 'your.email@example.com',
          subject: 'Grid Responsive Practice Resources',
          isPushed: false,
          expectedName: 'Alex Rivera',
          expectedEmail: 'alex@personal.dev',
        },
      ] as T;
    }
    case 'FixMismatchedCommits':
      return 1 as T;
    case 'GetHookStatus':
      return { repoInstalled: false, globalInstalled: false, repoPath: String(args[0] || '') } as T;
    case 'GetAuditLogs':
      return [] as T;
    case 'GetSystemInfo':
      return {
        os: 'windows',
        arch: 'amd64',
        goVersion: 'go1.26.0',
        gitVersion: 'git version 2.47.1',
        appVersion: '3.0.19',
        cliPath: 'C:\\Users\\dev\\AppData\\Local\\GitMultiverse\\bin\\gitm.exe',
        installPath: 'C:\\Users\\dev\\AppData\\Local\\GitMultiverse',
        configPath: 'C:\\Users\\dev\\.config\\gitmultiverse',
        databasePath: 'C:\\Users\\dev\\.config\\gitmultiverse\\gitmultiverse.db',
      } as T;
    case 'GetScanRoots':
      return [...previewScanRootsCache] as T;
    case 'SetScanRoots': {
      const rawRoots = Array.isArray(args[0]) ? args[0] : [];
      previewScanRootsCache = rawRoots.filter((r): r is string => typeof r === 'string' && r.trim().length > 0);
      return undefined as T;
    }
    case 'GetCommitFullMessage': {
      const rp = String(args[0] || '');
      const hash = String(args[1] || '');
      if (rp.toLowerCase().includes('git-multiverse') || hash.startsWith('c7f41e8')) {
        return 'feat(v2.1): add multi-drive scan roots and live auth probe\n\nIncludes SHA-256 update verification and redacted support diagnostics.' as T;
      }
      return 'Grid Responsive Practice Resources\n\nAligned author identity metadata.' as T;
    }
    case 'TestRepoAuth': {
      return {
        success: true,
        protocol: 'https',
        remoteUrl: 'https://github.com/alex-dev/demo-app.git',
        accountUsed: previewState.accounts[0]?.name || 'alex-personal',
        identityEmail: previewState.accounts[0]?.email || 'alex@personal.dev',
        durationMs: 218,
        message: 'Authentication succeeded (origin via HTTPS in 218 ms).',
      } satisfies RepoAuthTestResult as T;
    }
    case 'CheckAccountTokenHealth': {
      const id = String(args[0] || '');
      const acc = previewState.accounts.find((a) => a.id === id);
      if (!acc || !acc.has_token) {
        return { valid: false, message: 'No token stored' } satisfies TokenHealthResult as T;
      }
      return {
        valid: true,
        username: acc.username,
        scopes: 'repo, read:org, admin:public_key',
        message: 'Token active (GitHub scopes verified)',
      } satisfies TokenHealthResult as T;
    }
    case 'UploadSSHKeyToAccountGitHub': {
      return undefined as T;
    }
    case 'GetGitHubScopeCatalog': {
      return [
        { scope: 'repo', label: 'Full Repository Access', description: 'Clone, commit, push, and manage public and private repositories.', category: 'core', recommended: true, sensitive: false },
        { scope: 'read:user', label: 'Read User Profile', description: 'Verify your GitHub handle and display name safely.', category: 'core', recommended: true, sensitive: false },
        { scope: 'user:email', label: 'Read Verified Emails', description: 'Auto-match verified commit author email addresses.', category: 'core', recommended: true, sensitive: false },
        { scope: 'read:org', label: 'Read Organizations', description: 'Discover and route GitHub organization workspaces.', category: 'core', recommended: true, sensitive: false },
        { scope: 'workflow', label: 'GitHub Actions Workflows', description: 'Required by GitHub to push changes under .github/workflows/.', category: 'workflow', recommended: false, sensitive: false },
        { scope: 'admin:public_key', label: 'Manage SSH Public Keys', description: 'Allows one-click SSH key upload from Accounts & Rules -> SSH Keys.', category: 'ssh', recommended: false, sensitive: false },
        { scope: 'gist', label: 'Gists', description: 'Create and read GitHub Gists from CLI tools and integrations.', category: 'extended', recommended: false, sensitive: false },
        { scope: 'delete_repo', label: 'Delete Repositories', description: 'Opt-in only: permits permanent repository deletion. Off by default for safety.', category: 'dangerous', recommended: false, sensitive: true },
      ] satisfies GitHubScopeInfo[] as T;
    }
    case 'BuildGitHubPATPermissionURL': {
      const scopes = Array.isArray(args[1]) && args[1].length > 0 ? args[1].join(',') : 'repo,read:user,user:email,read:org';
      return `https://github.com/settings/tokens/new?description=GitMultiverse&scopes=${encodeURIComponent(scopes)}` as T;
    }
    case 'BuildGHRefreshCLIHint': {
      const scopes = Array.isArray(args[0]) && args[0].length > 0 ? args[0].join(',') : 'repo,read:user,user:email,read:org';
      return `gh auth refresh -h github.com -s ${scopes}` as T;
    }
    case 'GetAccountPermissionStatus': {
      const id = String(args[0] || '');
      const live = Boolean(args[1]);
      const acc = previewState.accounts.find((a) => a.id === id);
      const scopes = acc?.has_token ? ['repo', 'read:user', 'user:email', 'read:org'] : [];
      return {
        accountId: acc?.id || id,
        accountName: acc?.name || 'preview',
        username: acc?.username || 'preview-user',
        provider: acc?.provider || 'github',
        hasToken: Boolean(acc?.has_token),
        tokenKind: acc?.has_token ? 'oauth' : 'none',
        tokenType: acc?.has_token ? 'oauth' : '',
        masked: acc?.has_token ? 'gho_••••mock' : '',
        cachedScopes: scopes,
        liveScopes: live ? scopes : undefined,
        effectiveScopes: scopes,
        liveChecked: live,
        valid: Boolean(acc?.has_token),
        fineGrained: false,
        authenticatedAs: live ? acc?.username : undefined,
        usernameMatch: true,
        message: acc?.has_token ? (live ? 'Token active on GitHub (preview)' : 'Cached permissions (4 scope(s))') : 'No token stored for this account',
      } satisfies AccountPermissionStatus as T;
    }
    case 'StartGitHubDeviceFlowWithScopes': {
      return {
        device_code: 'preview_dev_code',
        user_code: 'GMV-4821',
        verification_uri: 'https://github.com/login/device',
        expires_in: 900,
        interval: 5,
      } satisfies DeviceCodeResponse as T;
    }
    case 'RefreshAccountPermissionsWithDeviceFlow':
    case 'RefreshAccountPermissionsWithPAT': {
      const id = String(args[0] || '');
      const scopes = Array.isArray(args[1]) ? (args[1] as string[]) : Array.isArray(args[2]) ? (args[2] as string[]) : ['repo', 'read:user'];
      const acc = previewState.accounts.find((a) => a.id === id);
      return {
        accountId: acc?.id || id,
        accountName: acc?.name || 'preview',
        username: acc?.username || 'preview-user',
        authenticatedAs: acc?.username || 'preview-user',
        tokenKind: 'oauth',
        beforeScopes: ['repo', 'read:user', 'user:email', 'read:org'],
        requestedScopes: scopes,
        grantedScopes: scopes,
        addedScopes: scopes.filter((s) => !['repo', 'read:user', 'user:email', 'read:org'].includes(s)),
        fineGrained: false,
        masked: 'gho_••••9f2a',
        message: `Updated token permissions for ${acc?.name || 'account'}`,
      } satisfies TokenPermissionRefreshResult as T;
    }
    case 'ExportSupportBundle': {
      return {
        summaryText:
          '# GitMultiverse Support Diagnostic Bundle (Redacted)\nVersion: 3.0.19 (windows/amd64)\nGit: git version 2.47.1\n\n## Environment Health Checks\n- [PASS] git-installed: Git 2.47.1 installed\n- [PASS] cli-in-path: gitm CLI available',
        createdAt: new Date().toISOString(),
        appVersion: '3.0.19',
        os: 'windows',
        arch: 'amd64',
        gitVersion: 'git version 2.47.1',
        checksPassed: 4,
        checksWarn: 1,
        checksFail: 0,
      } satisfies SupportBundleResult as T;
    }
    case 'CheckForUpdates': {
      const wantAvailable =
        previewDesktopUpdateState.updateAvailable ||
        (typeof window !== 'undefined' &&
          new URLSearchParams(window.location.search).get('previewUpdate') === 'available');
      if (wantAvailable && previewDesktopUpdateState.state === 'idle') {
        previewDesktopUpdateState = {
          ...previewDesktopUpdateState,
          state: 'available',
          latestVersion: '3.0.19',
          updateAvailable: true,
          supportsInAppInstall: true,
          assetName: 'gitmultiverse-windows-amd64-v3.0.19.exe',
          downloadUrl:
            'https://github.com/JahidGittu/Git-Multiverse/releases/download/v3.0.19/gitmultiverse-windows-amd64-v3.0.19.exe',
          releaseUrl: 'https://github.com/JahidGittu/Git-Multiverse/releases/tag/v3.0.19',
          message: 'Version 3.0.19 is available.',
        };
      }
      return {
        currentVersion: previewDesktopUpdateState.currentVersion,
        latestVersion: previewDesktopUpdateState.latestVersion,
        updateAvailable: previewDesktopUpdateState.updateAvailable,
        releaseUrl:
          previewDesktopUpdateState.releaseUrl || 'https://github.com/JahidGittu/Git-Multiverse/releases',
        assetName: previewDesktopUpdateState.assetName,
        downloadUrl: previewDesktopUpdateState.downloadUrl,
      } satisfies UpdateCheckResult as T;
    }
    case 'GetDesktopUpdateState': {
      if (previewDesktopUpdateState.state === 'downloading' && previewDownloadStartMs > 0) {
        const elapsed = Date.now() - previewDownloadStartMs;
        if (elapsed >= 900) {
          previewDesktopUpdateState = {
            ...previewDesktopUpdateState,
            state: 'ready',
            percent: 100,
            bytesDownloaded: 31457280,
            totalBytes: 31457280,
            verifiedSha256: 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
            message: `Update v${previewDesktopUpdateState.latestVersion} verified (SHA-256) and ready. Restart to update.`,
          };
        } else {
          const pct = Math.min(95, Math.max(12, Math.round((elapsed / 900) * 100)));
          previewDesktopUpdateState = {
            ...previewDesktopUpdateState,
            percent: pct,
            bytesDownloaded: Math.round((31457280 * pct) / 100),
            totalBytes: 31457280,
          };
        }
      } else if (previewDesktopUpdateState.state === 'installing' && previewDownloadStartMs > 0) {
        if (Date.now() - previewDownloadStartMs >= 800) {
          const nextVer = previewDesktopUpdateState.latestVersion || '3.0.19';
          previewDesktopUpdateState = {
            state: 'idle',
            currentVersion: nextVer,
            latestVersion: nextVer,
            updateAvailable: false,
            supportsInAppInstall: true,
            releaseUrl: 'https://github.com/JahidGittu/Git-Multiverse/releases',
            message: `Updated to v${nextVer}.`,
          };
        }
      }
      return { ...previewDesktopUpdateState } satisfies DesktopUpdateState as T;
    }
    case 'StartBackgroundUpdate': {
      if (
        previewDesktopUpdateState.state === 'downloading' ||
        previewDesktopUpdateState.state === 'ready' ||
        !previewDesktopUpdateState.updateAvailable
      ) {
        return { ...previewDesktopUpdateState } satisfies DesktopUpdateState as T;
      }
      previewDownloadStartMs = Date.now();
      previewDesktopUpdateState = {
        ...previewDesktopUpdateState,
        state: 'downloading',
        percent: 10,
        bytesDownloaded: 3145728,
        totalBytes: 31457280,
        errorMessage: undefined,
        message: `Downloading v${previewDesktopUpdateState.latestVersion} in background...`,
      };
      return { ...previewDesktopUpdateState } satisfies DesktopUpdateState as T;
    }
    case 'InstallStagedUpdateAndRestart': {
      previewDownloadStartMs = Date.now();
      previewDesktopUpdateState = {
        ...previewDesktopUpdateState,
        state: 'installing',
        message: `Restarting to install v${previewDesktopUpdateState.latestVersion}...`,
      };
      return undefined as T;
    }
    case 'ConsumePostUpdateNotice': {
      const notice = previewPostUpdateNotice;
      previewPostUpdateNotice = '';
      return notice as T;
    }
    case 'ApplySelfUpdate': {
      return {
        updated: false,
        oldVersion: previewDesktopUpdateState.currentVersion,
        newVersion: previewDesktopUpdateState.latestVersion,
        installedPath: 'C:\\Users\\dev\\AppData\\Local\\GitMultiverse\\GitMultiverse.exe',
        checksumVerified: true,
        message: `Already on latest version (${previewDesktopUpdateState.currentVersion}).`,
      } satisfies UpdateApplyResult as T;
    }
    case 'GetSettings':
      return {
        autoStart: false,
        minimizeToTray: false,
        theme: 'dark',
        cliPath: 'gitm',
        databasePath: 'C:\\Users\\dev\\.config\\gitmultiverse\\gitmultiverse.db',
        autoDetect: true,
      } as T;
    case 'GetWorkbenchState':
      return { ...previewWorkbenchStateCache } satisfies WorkbenchUIState as T;
    case 'SaveWorkbenchState': {
      const s = (args[0] || {}) as Partial<WorkbenchUIState>;
      previewWorkbenchStateCache = {
        visualSpecVersion: 2,
        windowWidth: Number(s.windowWidth) || 1280,
        windowHeight: Number(s.windowHeight) || 820,
        maximized: Boolean(s.maximized),
        zoomLevel: Number(s.zoomLevel) || 1.0,
        theme: s.theme === 'dark' || s.theme === 'system' ? s.theme : 'light',
        density: s.density === 'compact' ? 'compact' : 'comfortable',
        codeFontSize: Number(s.codeFontSize) || 13,
        explorerOpen: s.explorerOpen !== false,
        outputOpen: Boolean(s.outputOpen),
        activeTab: s.activeTab || 'overview',
        activeRepo: typeof s.activeRepo === 'string' ? s.activeRepo : '',
        accountsSub: s.accountsSub || 'profiles',
        reposSub: s.reposSub || 'clone',
        systemSub: s.systemSub || 'general',
        scanRoots: Array.isArray(s.scanRoots) ? s.scanRoots.filter((r): r is string => typeof r === 'string') : previewWorkbenchStateCache.scanRoots,
        pinnedRepos: Array.isArray(s.pinnedRepos) ? s.pinnedRepos : previewWorkbenchStateCache.pinnedRepos,
        projectGroups: Array.isArray(s.projectGroups) ? s.projectGroups : previewWorkbenchStateCache.projectGroups,
      };
      return undefined as T;
    }
    case 'CompareRepoEnvironments': {
      return {
        repoPath: String(args[0] || ''),
        profiles: ['.env.development', '.env.staging', '.env.production'],
        rows: [
          {
            key: 'DATABASE_URL',
            rowStatus: 'different',
            cells: [
              { profile: '.env.development', state: 'present', digest: 'a1b2c3d4' },
              { profile: '.env.staging', state: 'present', digest: 'b2c3d4e5' },
              { profile: '.env.production', state: 'present', digest: 'c3d4e5f6' },
            ],
          },
          {
            key: 'APP_ENV',
            rowStatus: 'same',
            cells: [
              { profile: '.env.development', state: 'present', digest: '1111aaaa' },
              { profile: '.env.staging', state: 'present', digest: '1111aaaa' },
              { profile: '.env.production', state: 'present', digest: '1111aaaa' },
            ],
          },
          {
            key: 'SENTRY_DSN',
            rowStatus: 'partial',
            cells: [
              { profile: '.env.development', state: 'missing' },
              { profile: '.env.staging', state: 'present', digest: '99887766' },
              { profile: '.env.production', state: 'present', digest: '99887766' },
            ],
          },
        ],
      } satisfies EnvCompareReport as T;
    }
    case 'SaveRepoEnvVariable':
    case 'CreateRepoEnvProfile':
    case 'ResolveConflictFile':
    case 'RevertRepoCommit':
    case 'DeleteLocalRepositoryDir':
    case 'SetSessionLockPasscode':
    case 'ClearSessionLockPasscode':
      return undefined as T;
    case 'GetSessionLockEnabled':
      return false as T;
    case 'VerifySessionLockPasscode':
      return true as T;
    case 'GetTelemetrySettings':
      return {
        enabled: false,
        endpoint: '',
        hasApiKey: false,
        installId: 'preview-install',
        environment: 'production',
        captureCli: true,
        captureDesktop: true,
        capturePanics: true,
        captureBreadcrumbs: true,
        queuedCount: 0,
        recentCount: 0,
        privacyNotice: 'Strictly opt-in. Tokens, .env secrets, emails, usernames, input values, and home folder paths are scrubbed before spooling or sending.',
      } satisfies TelemetrySettingsView as T;
    case 'SaveTelemetrySettings':
      return {
        enabled: Boolean((args[0] as TelemetryConfigInput | undefined)?.enabled),
        endpoint: String((args[0] as TelemetryConfigInput | undefined)?.endpoint || ''),
        hasApiKey: Boolean((args[0] as TelemetryConfigInput | undefined)?.apiKey),
        installId: 'preview-install',
        environment: String((args[0] as TelemetryConfigInput | undefined)?.environment || 'production'),
        captureCli: Boolean((args[0] as TelemetryConfigInput | undefined)?.captureCli ?? true),
        captureDesktop: Boolean((args[0] as TelemetryConfigInput | undefined)?.captureDesktop ?? true),
        capturePanics: Boolean((args[0] as TelemetryConfigInput | undefined)?.capturePanics ?? true),
        captureBreadcrumbs: Boolean((args[0] as TelemetryConfigInput | undefined)?.captureBreadcrumbs ?? true),
        queuedCount: 0,
        recentCount: 0,
        privacyNotice: 'Strictly opt-in. Tokens, .env secrets, emails, usernames, input values, and home folder paths are scrubbed before spooling or sending.',
      } satisfies TelemetrySettingsView as T;
    case 'ListQueuedTelemetryEvents':
    case 'ListRecentTelemetryErrors':
      return [] as T;
    case 'ClearTelemetryQueue':
    case 'ReportDesktopError':
    case 'ReportDesktopErrorDetailed':
      return undefined as T;
    case 'GetSampleTelemetryPayload':
      return {
        event_id: 'sample-event-uuid',
        install_id: 'preview-install',
        app_version: '3.0.19',
        os: 'windows',
        arch: 'amd64',
        surface: 'desktop',
        severity: 'error',
        command_or_view: 'accounts/profiles',
        error_code: 'RPC_ERROR',
        fingerprint: 'samplefp01234567',
        message: 'Sample redacted bug payload (tokens like [REDACTED] and emails like [REDACTED_EMAIL] are always stripped)',
        breadcrumbs: [
          { at: new Date(Date.now() - 12000).toISOString(), category: 'ui.nav', target: 'accounts/profiles' },
          { at: new Date(Date.now() - 5000).toISOString(), category: 'ui.click', target: 'Import Local' },
          { at: new Date(Date.now() - 1000).toISOString(), category: 'rpc.err', target: 'DiscoverSetupAccounts', detail: '42ms' },
        ],
        occurred_at: new Date().toISOString(),
      } satisfies TelemetryPayloadEvent as T;
    case 'SendTelemetryQueueNow':
      return {
        sentCount: 0,
        remainingCount: 0,
        endpoint: '',
        message: 'Telemetry preview mode: 0 event(s) queued.',
      } satisfies TelemetryFlushResult as T;
    case 'GetConflictFileDetail':
      return {
        filePath: String(args[1] || 'src/App.tsx'),
        rawContent: '<<<<<<< HEAD\nconst route = "/dashboard";\n=======\nconst route = "/workspace";\n>>>>>>> feature',
        hunks: [
          {
            index: 0,
            currentLabel: 'HEAD (main)',
            incomingLabel: 'feature/workspace',
            currentText: 'const route = "/dashboard";',
            incomingText: 'const route = "/workspace";',
          },
        ],
      } satisfies ConflictFileDetail as T;
    case 'SimulateRepoRules':
      return {
        repoPath: String(args[0] || ''),
        filesChecked: 48,
        wouldBlock: 2,
        wouldWarn: 1,
        identityOk: true,
        matches: [
          { path: '.env.production', severity: 'block', rule: 'Block plaintext .env secret files', detail: 'Unencrypted .env profile detected; encrypt to .env.gitm or ignore via .gitignore.' },
          { path: 'secrets/dev-key.pem', severity: 'block', rule: 'Block private key material', detail: 'Key/certificate file matches sensitive material policy.' },
          { path: 'src/config/dev.ts', severity: 'warn', rule: 'Inline token / key pattern', detail: 'Matched test credential pattern in preview scan.' },
        ],
      } satisfies RuleSimulationReport as T;
    case 'GetRepoRemotes':
      return [
        { name: 'origin', fetchUrl: 'git@github.com-personal:alex-dev/Git-Multiverse.git', pushUrl: 'git@github.com-personal:alex-dev/Git-Multiverse.git', protocol: 'ssh' },
      ] satisfies RepoRemoteInfo[] as T;
    case 'ListCommitGraph':
      return [
        { hash: 'a1b2c3d4e5f6', shortHash: 'a1b2c3d', parents: ['99887766'], refs: ['HEAD -> main', 'origin/main'], authorName: 'Alex Dev', authorEmail: 'alex@personal.dev', subject: 'feat: design-matched workbench UI shell', date: new Date().toISOString(), isPushed: true },
        { hash: '998877665544', shortHash: '9988776', parents: ['11223344'], refs: [], authorName: 'Alex Dev', authorEmail: 'alex@personal.dev', subject: 'feat(auth): GitHub permission scope manager', date: new Date(Date.now() - 3600000).toISOString(), isPushed: true },
      ] satisfies CommitGraphNode[] as T;
    case 'SafeSyncRepoWithStrategy':
      return { success: true, conflict: false, summary: `Synced cleanly via ${String(args[1] || 'rebase')}.` } as T;
    case 'OpenInTerminal':
    case 'OpenInEditor':
      return undefined as T;
    case 'GetClipboardErrorText':
      return '' as T;
    case 'PruneStaleDirectoryRules':
      return 0 as T;
    case 'MatchDirectoryRuleForPath': {
      const target = String(args[0] || '').toLowerCase();
      return (previewState.rules.find((r) => target.includes('learn web dev') && r.directory.toLowerCase().includes('learn web dev')) || null) as T;
    }
    case 'BatchFixUnpushedEmails':
      return 1 as T;
    case 'RemoveUserCompletelyWithOptions':
      return undefined as T;
    case 'RunUninstallationConfigured':
      return undefined as T;
    case 'ImportSelectedAccounts': {
      const sels = Array.isArray(args[0]) ? args[0] : [];
      return sels.filter((s: SetupAccountSelection) => s.selected).length as T;
    }
    case 'PreviewConfigAction': {
      const repoPath = String(args[0] || '');
      const kind = String(args[1] || '');
      const acct = String(args[2] || 'JahidGittu');
      const scope = String(args[3] || '');
      const matched = previewState.accounts.find((a) => a.name.toLowerCase() === acct.toLowerCase()) || previewState.accounts[0];
      const cfgFile = repoPath ? `${repoPath}\\.git\\config` : '~/.gitconfig';
      const curRemote = previewState.repos[0]?.remoteUrl || 'https://github.com/PTTABD/app.git';
      if (kind === 'switch-remote-ssh') {
        return {
          actionTitle: 'Switch Origin Remote to SSH',
          summary: `Updates remote.origin.url to push with ${acct}'s isolated SSH key alias.`,
          changes: [
            {
              targetFile: cfgFile,
              key: 'remote.origin.url',
              before: curRemote,
              after: `git@github.com-${acct.toLowerCase()}:PTTABD/Module-7-part---4-Grid-Responsive-Practice-Resources.git`,
            },
          ],
          undoNote: 'You can switch back to HTTPS or restore remotes anytime under Project Details -> Remotes & Config.',
        } satisfies ConfigPreviewResult as T;
      }
      if (kind === 'switch-remote-https') {
        return {
          actionTitle: 'Switch Origin Remote to HTTPS',
          summary: 'Converts remote.origin.url back to standard HTTPS (paired with Per-Repo PAT isolation).',
          changes: [
            {
              targetFile: cfgFile,
              key: 'remote.origin.url',
              before: `git@github.com-${acct.toLowerCase()}:PTTABD/repo.git`,
              after: curRemote,
            },
          ],
          undoNote: 'You can switch back to SSH anytime under Project Details -> Remotes & Config.',
        } satisfies ConfigPreviewResult as T;
      }
      if (kind === 'enable-ssh-signing') {
        return {
          actionTitle: 'Enable SSH Commit Signing (Verified Badge)',
          summary: 'Signs commits with your account SSH key and uploads signing key to GitHub if available.',
          changes: [
            { targetFile: cfgFile, key: 'gpg.format', before: '(unset)', after: 'ssh' },
            { targetFile: cfgFile, key: 'user.signingkey', before: '(unset)', after: '~/.ssh/id_ed25519_jahid.pub' },
            { targetFile: cfgFile, key: 'commit.gpgsign', before: 'false', after: 'true' },
          ],
          undoNote: 'Toggle off anytime without rewriting commit history.',
        } satisfies ConfigPreviewResult as T;
      }
      if (kind === 'disable-ssh-signing') {
        return {
          actionTitle: 'Disable SSH Commit Signing',
          summary: 'Turns off automatic SSH commit signing in this repository.',
          changes: [{ targetFile: cfgFile, key: 'commit.gpgsign', before: 'true', after: 'false' }],
          undoNote: 'Re-enable anytime in Identity & Auth.',
        } satisfies ConfigPreviewResult as T;
      }
      if (kind === 'enable-longpaths-crlf-fix') {
        return {
          actionTitle: 'Fix Long Paths & Ghost File-Mode Diffs',
          summary: 'Enables core.longpaths=true globally and core.filemode=false locally.',
          changes: [
            { targetFile: '~/.gitconfig', key: 'core.longpaths', before: 'false', after: 'true' },
            { targetFile: cfgFile, key: 'core.filemode', before: 'true', after: 'false' },
          ],
          undoNote: 'Never modifies or discards uncommitted code.',
        } satisfies ConfigPreviewResult as T;
      }
      return {
        actionTitle:
          scope === 'global'
            ? `Set Global Default Profile (${acct})`
            : scope === 'dir'
            ? `Bind Parent Folder to ${acct}`
            : `Apply ${acct} Profile in This Repo`,
        summary: 'Updates commit author identity and isolates push authentication for this target.',
        changes: [
          {
            targetFile: scope === 'global' ? '~/.gitconfig' : cfgFile,
            key: 'user.name',
            before: 'Your Name',
            after: matched?.display_name || matched?.name || acct,
          },
          {
            targetFile: scope === 'global' ? '~/.gitconfig' : cfgFile,
            key: 'user.email',
            before: 'your.email@example.com',
            after: matched?.email || 'jahid.hossen.me@gmail.com',
          },
        ],
        undoNote: 'You can inspect or clear keys anytime in Project Details -> Remotes & Config.',
      } satisfies ConfigPreviewResult as T;
    }
    case 'GetWorkingTree': {
      const rp = String(args[0] || defaultPath);
      const wt = previewState.workingTreeByRepo[rp];
      if (wt) return structuredClone(wt) as T;
      return {
        repoPath: rp,
        currentBranch: 'main',
        upstream: 'origin/main',
        aheadCount: 0,
        behindCount: 0,
        detachedHead: false,
        files: [],
        stagedCount: 0,
        unstagedCount: 0,
        untrackedCount: 0,
        conflictedCount: 0,
        clean: true,
        canUndoCommit: true,
      } satisfies WorkingTreeStatus as T;
    }
    case 'GetFileDiff': {
      const rel = String(args[1] || 'file');
      if (rel.includes('.env')) {
        return `--- /dev/null\n+++ b/${rel}\n@@ -0,0 +1,2 @@\n+GITHUB_TOKEN=ghp_mockSensitiveExample123456\n+NODE_ENV=development` as T;
      }
      return `diff --git a/${rel} b/${rel}\nindex a12b34c..d56e78f 100644\n--- a/${rel}\n+++ b/${rel}\n@@ -12,4 +12,6 @@ export function Config() {\n-  const mode = 'legacy';\n+  const mode = 'v2.4-cockpit';\n+  // Guarded identity & pre-flight safety enabled` as T;
    }
    case 'StageRepoFiles': {
      const rp = String(args[0] || defaultPath);
      const paths = (args[1] as string[]) || [];
      const wt = previewState.workingTreeByRepo[rp];
      if (wt) {
        for (const f of wt.files) {
          if (paths.length === 0 || paths.includes(f.path)) {
            f.staged = true;
            f.unstaged = false;
            f.code = f.status === 'untracked' ? 'A ' : 'M ';
          }
        }
        wt.stagedCount = wt.files.filter((x) => x.staged).length;
        wt.unstagedCount = wt.files.filter((x) => x.unstaged && x.status !== 'untracked').length;
      }
      return undefined as T;
    }
    case 'UnstageRepoFiles': {
      const rp = String(args[0] || defaultPath);
      const paths = (args[1] as string[]) || [];
      const wt = previewState.workingTreeByRepo[rp];
      if (wt) {
        for (const f of wt.files) {
          if (paths.length === 0 || paths.includes(f.path)) {
            f.staged = false;
            f.unstaged = true;
            f.code = f.status === 'untracked' ? '??' : ' M';
          }
        }
        wt.stagedCount = wt.files.filter((x) => x.staged).length;
        wt.unstagedCount = wt.files.filter((x) => x.unstaged && x.status !== 'untracked').length;
      }
      return undefined as T;
    }
    case 'AddFileToGitignore':
    case 'DiscardRepoFiles': {
      const rp = String(args[0] || defaultPath);
      const arg1 = args[1];
      const targets = Array.isArray(arg1) ? (arg1 as string[]) : [String(arg1 || '')];
      const wt = previewState.workingTreeByRepo[rp];
      if (wt) {
        wt.files = wt.files.filter((f) => !targets.includes(f.path));
        wt.stagedCount = wt.files.filter((x) => x.staged).length;
        wt.unstagedCount = wt.files.filter((x) => x.unstaged && x.status !== 'untracked').length;
        wt.untrackedCount = wt.files.filter((x) => x.status === 'untracked').length;
        wt.clean = wt.files.length === 0;
      }
      return (method === 'DiscardRepoFiles' ? targets.length : undefined) as T;
    }
    case 'SafeCommitRepo': {
      const rp = String(args[0] || defaultPath);
      const insp = previewState.inspectionByRepo[rp];
      const wt = previewState.workingTreeByRepo[rp];
      const env = wt?.files.find((f) => f.staged && f.sensitive);
      if (env) {
        return {
          success: false,
          blockedBy: 'secret',
          summary: `Blocked staged secret/env file: ${env.path} (click Ignore in .gitignore before committing)`,
        } satisfies SafeCommitResult as T;
      }
      if (wt) {
        wt.files = wt.files.filter((f) => !f.staged);
        wt.stagedCount = 0;
        wt.aheadCount += 1;
        wt.clean = wt.files.length === 0;
      }
      return {
        success: true,
        commitHash: 'a4c92d1',
        authorName: insp?.effectiveName || 'JahidGittu',
        authorEmail: insp?.effectiveEmail || 'jahid.hossen.me@gmail.com',
        summary: `Committed a4c92d1 as ${insp?.effectiveName || 'JahidGittu'} <${insp?.effectiveEmail || 'jahid.hossen.me@gmail.com'}>`,
      } satisfies SafeCommitResult as T;
    }
    case 'SafePushRepo': {
      const rp = String(args[0] || defaultPath);
      const wt = previewState.workingTreeByRepo[rp];
      if (wt) wt.aheadCount = 0;
      return { success: true, summary: `Pushed branch ${wt?.currentBranch || 'main'} cleanly.` } satisfies SafePushResult as T;
    }
    case 'SafeSyncRepo':
      return { success: true, conflict: false, summary: 'Branch synced cleanly (rebase + autostash).' } satisfies SafeSyncResult as T;
    case 'ListRepoBranches': {
      const rp = String(args[0] || defaultPath);
      const wt = previewState.workingTreeByRepo[rp];
      const cur = wt?.currentBranch || 'main';
      return [
        { name: cur, current: true, upstream: `origin/${cur}`, ahead: wt?.aheadCount || 0, behind: 0 },
        ...(cur !== 'dev' ? [{ name: 'dev', current: false, upstream: 'origin/dev', ahead: 0, behind: 0 }] : []),
      ] satisfies RepoBranchInfo[] as T;
    }
    case 'SwitchOrCreateBranch': {
      const rp = String(args[0] || defaultPath);
      const br = String(args[1] || 'main');
      const wt = previewState.workingTreeByRepo[rp];
      if (wt) wt.currentBranch = br;
      return undefined as T;
    }
    case 'UndoLastCommitSoft': {
      const rp = String(args[0] || defaultPath);
      const wt = previewState.workingTreeByRepo[rp];
      if (wt && wt.aheadCount > 0) wt.aheadCount -= 1;
      return 'Undid last commit cleanly — your file changes remain staged.' as T;
    }
    case 'InspectRepoEnvFiles':
      return [
        {
          name: '.env',
          kind: 'plaintext',
          gitIgnored: true,
          sizeBytes: 128,
          varCount: 2,
          encryptedCount: 0,
          hasVaultMate: true,
          keys: [
            { key: 'DATABASE_URL', maskedValue: '•••• (28 chars)', encrypted: false },
            { key: 'STRIPE_KEY', maskedValue: '•••• (24 chars)', encrypted: false },
          ],
        },
        {
          name: '.env.gitm',
          kind: 'vault',
          gitIgnored: false,
          sizeBytes: 420,
          varCount: 2,
          encryptedCount: 2,
          hasVaultMate: false,
          cryptoMode: 'pq-only',
          recipients: ['age1pq...local'],
          keys: [
            { key: 'DATABASE_URL', maskedValue: 'enc:v2:••••', encrypted: true },
            { key: 'STRIPE_KEY', maskedValue: 'enc:v2:••••', encrypted: true },
          ],
        },
        {
          name: '.env.staging.gitm',
          kind: 'vault',
          gitIgnored: false,
          sizeBytes: 512,
          varCount: 1,
          encryptedCount: 1,
          hasVaultMate: false,
          cryptoMode: 'mixed-pq-non-pq',
          recipients: ['age1pq...local', 'ssh-ed25519:SHA256:sarah'],
          keys: [
            { key: 'STAGING_API_KEY', maskedValue: 'enc:v2:••••', encrypted: true },
          ],
        },
        {
          name: '.env.ssh.gitm',
          kind: 'vault',
          gitIgnored: false,
          sizeBytes: 380,
          varCount: 1,
          encryptedCount: 1,
          hasVaultMate: false,
          cryptoMode: 'non-pq-only',
          recipients: ['ssh-ed25519:SHA256:legacy'],
          keys: [
            { key: 'LEGACY_TOKEN', maskedValue: 'enc:v2:••••', encrypted: true },
          ],
        },
        {
          name: '.env.v1.gitm',
          kind: 'vault',
          gitIgnored: false,
          sizeBytes: 310,
          varCount: 1,
          encryptedCount: 1,
          hasVaultMate: false,
          keys: [
            { key: 'OLD_KEY', maskedValue: 'enc:v1:••••', encrypted: true },
          ],
        },
      ] satisfies EnvFileSummary[] as T;
    case 'LockRepoEnvFile':
      return {
        sourceFile: '.env',
        vaultFile: '.env.gitm',
        varCount: 2,
        recipientCount: 1,
        recipients: ['age1pq...local'],
        cryptoMode: 'pq-only',
        gitignoreAdded: false,
      } satisfies EnvLockResult as T;
    case 'UnlockRepoEnvFile':
      return 'Decrypted 2 variable(s) -> .env' as T;
    case 'RotateRepoEnvFile':
      return {
        sourceFile: '.env.gitm',
        vaultFile: '.env.gitm',
        varCount: 2,
        recipientCount: 1,
        recipients: ['age1pq...rotated'],
        cryptoMode: 'pq-only',
        gitignoreAdded: false,
      } satisfies EnvLockResult as T;
    case 'SealRepoEnvForGitHub':
      return '-----BEGIN AGE ENCRYPTED FILE-----\nYWdlLWVuY3J5cHRpb24ub3JnL3Yx...\n-----END AGE ENCRYPTED FILE-----\n' as T;
    case 'RevealRepoEnvFile':
      return [
        { kind: 'var', key: 'DATABASE_URL', value: 'postgres://localhost:5432/app', encrypted: false },
        { kind: 'var', key: 'STRIPE_KEY', value: 'sk_test_preview_masked_example', encrypted: false },
      ] satisfies EnvEntry[] as T;
    case 'ListCheckpoints':
      return [
        {
          id: '1797009100-a1b2',
          ref: 'refs/gitm-checkpoints/1797009100-a1b2',
          commit: 'c06e264',
          message: 'Before AI refactor',
          branch: 'main',
          createdAt: new Date(Date.now() - 12 * 60000).toISOString(),
          beforeRestore: false,
        },
      ] satisfies CheckpointInfo[] as T;
    case 'CreateCheckpoint':
      return {
        id: '1797009999-c3d4',
        ref: 'refs/gitm-checkpoints/1797009999-c3d4',
        commit: 'd12f890',
        message: String(args[1] || 'Manual safety checkpoint'),
        branch: 'main',
        createdAt: new Date().toISOString(),
        beforeRestore: false,
      } satisfies CheckpointInfo as T;
    case 'RestoreCheckpoint':
      return {
        restoredRef: String(args[1] || '1797009100-a1b2'),
        restoredMessage: 'Before AI refactor',
        safetyUndoRef: '1797009999-undo',
        removedUntracked: 1,
      } satisfies CheckpointRestoreResult as T;
    case 'SuggestCommitMessage':
      return {
        message: 'feat(workspace): wire encrypted env vault and checkpoints',
        provider: 'heuristic',
        redactedDiffPreview: 'Modified files only (secrets scrubbed)',
        changedFiles: ['frontend/src/views/WorkspaceView.tsx'],
      } satisfies CommitSuggestResult as T;
    case 'DiscoverRepoTeammates':
      return {
        repoOwner: 'alex-work',
        repoName: 'fintech-api',
        provider: 'github',
        sourceNote: 'Loaded 2 collaborator(s) from GitHub alex-work/fintech-api',
        teammates: [
          {
            username: 'sarah-dev',
            role: 'write',
            source: 'github-collab',
            sshKeys: ['ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPreviewSarahKey'],
            keyTypes: ['ssh-ed25519'],
            fingerprints: ['SHA256:PreviewSarahFingerprint'],
            ready: true,
            alreadyIn: true,
          },
          {
            username: 'rafi-backend',
            role: 'write',
            source: 'github-collab',
            sshKeys: ['ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPreviewRafiKey'],
            keyTypes: ['ssh-ed25519'],
            fingerprints: ['SHA256:PreviewRafiFingerprint'],
            ready: true,
            alreadyIn: false,
          },
        ],
      } satisfies RepoTeammatesDiscovery as T;
    case 'UpdateRepoEnvTeamSharing':
      return {
        sourceFile: '.env',
        vaultFile: '.env.gitm',
        varCount: 2,
        recipientCount: Array.isArray(args[2]) ? args[2].length + 1 : 1,
        recipients: ['age1pq...local', ...(Array.isArray(args[2]) ? (args[2] as string[]) : [])],
        gitignoreAdded: true,
      } satisfies EnvLockResult as T;
    case 'ListScanDrives':
      return ['C:\\', 'D:\\'] as T;
    case 'DiscoverGitRepos':
      return previewState.repos as T;
    case 'GetSyncConfig':
      return { ...previewState.syncRuntime.config } satisfies SyncConfig as T;
    case 'SetLANEnabled':
      previewState.syncRuntime.config = {
        ...previewState.syncRuntime.config,
        lanEnabled: Boolean(args[0]),
        experimentalLanEnabled: Boolean(args[0]),
      };
      return { ...previewState.syncRuntime.config } satisfies SyncConfig as T;
    case 'DiscoverLANPeers':
      return [] satisfies LANPeerBeacon[] as T;
    case 'SaveSyncConfig':
      previewState.syncRuntime.config = {
        ...previewState.syncRuntime.config,
        ...((args[0] as SyncConfig) || {}),
      };
      return undefined as T;
    case 'DisconnectGitHubSyncAccount':
      previewState.syncRuntime.config = {
        ...previewState.syncRuntime.config,
        githubAccount: '',
        policy:
          previewState.syncRuntime.config.policy === 'auto' || previewState.syncRuntime.config.policy === 'github-vault'
            ? 'paused'
            : previewState.syncRuntime.config.policy,
      };
      previewState.syncRuntime.peerApproved = false;
      return undefined as T;
    case 'ApproveTrustedDevice':
      previewState.syncRuntime.peerApproved = true;
      return undefined as T;
    case 'RevokeTrustedDevice':
    case 'PurgeTrustedDevice':
      previewState.syncRuntime.peerApproved = false;
      return undefined as T;
    case 'StopLANReceiveSession':
      return undefined as T;
    case 'PruneStaleVaultDevices':
      return {
        removedCount: 0,
        vaultDeletedCount: 0,
        remainingCount: 1,
      } satisfies DevicePruneResult as T;
    case 'ListDeviceTrustRecords': {
      const base: DeviceTrustRecord[] = [
        {
          deviceId: 'self-local',
          deviceName: 'This Workstation',
          source: 'self',
          ageRecipient: 'age1pq1localdeviceexamplekey0000',
          fingerprint: 'SHA256:9f4a21c07b1184e2',
          keyHash: '9f4a21c07b1184e2',
          trustStatus: 'trusted',
          isSelf: true,
          firstSeenAt: new Date().toISOString(),
          approvedAt: new Date().toISOString(),
        },
      ];
      const cloudConnected = Boolean(previewState.syncRuntime.config.githubAccount?.trim());
      if (cloudConnected) {
        base.push({
          deviceId: 'laptop-a-dev',
          deviceName: 'Laptop-A (Ubuntu)',
          source: 'github-vault',
          ageRecipient: 'age1pq1laptopadevexamplekey0000',
          fingerprint: 'SHA256:74e14241d7c286ba',
          keyHash: '74e14241d7c286ba',
          trustStatus: previewState.syncRuntime.peerApproved ? 'trusted' : 'pending',
          isSelf: false,
          firstSeenAt: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
          approvedAt: previewState.syncRuntime.peerApproved ? new Date().toISOString() : '',
        });
      }
      return base satisfies DeviceTrustRecord[] as T;
    }
    case 'IsAutoShadowEnvEnabled':
      return true as T;
    case 'SetAutoShadowEnvEnabled':
      return { enabled: Boolean(args[1]), gitignoreAdded: true, created: args[1] ? ['.env.gitm'] : [] } satisfies AutoShadowResult as T;
    case 'SyncGitHubDeviceRing':
      return (previewState.syncRuntime.config.githubAccount?.trim() ? 2 : 0) as T;
    case 'ListGitHubVaultSnapshots': {
      const cloudOn =
        previewState.syncRuntime.config.policy === 'auto' || previewState.syncRuntime.config.policy === 'github-vault';
      if (!cloudOn || !previewState.syncRuntime.config.githubAccount?.trim()) {
        return [] satisfies GitHubVaultSnapshotSummary[] as T;
      }
      const acct = previewState.syncRuntime.config.githubAccount;
      return [
        {
          accountName: acct,
          accountUsername: acct,
          snapshotPath: 'snapshots/f9e8d7c6--laptop-a.gmshelf',
          sizeBytes: 24576,
          fromOtherDevice: true,
          manifest: {
            formatVersion: 'gmshelf/1',
            snapshotId: '7f3a91c2',
            repoFingerprint: 'f9e8d7c6',
            repoName: 'fintech-api',
            branch: 'feat/stripe-v2',
            accountHint: acct,
            accountEmail: 'alex@personal.dev',
            deviceId: 'laptop-a-dev',
            deviceName: 'Laptop-A (Ubuntu)',
            hasBundle: true,
            untrackedFiles: 3,
            createdAt: new Date(Date.now() - 12 * 60 * 1000).toISOString(),
          },
        },
      ] satisfies GitHubVaultSnapshotSummary[] as T;
    }
    case 'PullGitHubVaultSnapshot':
      return {
        manifest: {
          formatVersion: 'gmshelf/1',
          snapshotId: '7f3a91c2',
          repoFingerprint: 'f9e8d7c6',
          repoName: 'fintech-api',
          branch: 'feat/stripe-v2',
          deviceId: 'laptop-a-dev',
          deviceName: 'Laptop-A (Ubuntu)',
          hasBundle: true,
          untrackedFiles: 3,
          createdAt: new Date().toISOString(),
        },
        targetRepoDir: String(args[2] || defaultPath),
        filesRestored: 3,
        envRestored: 1,
        hasConflict: false,
      } satisfies ShelfImportResult as T;
    case 'AutoSyncAllDevices':
      return {
        deviceCount: 2,
        syncedRepos: [
          {
            routeUsed: 'github-vault',
            detail: 'Synced encrypted snapshot -> github.com/alex-work/gitmultiverse-sync-vault',
            manifest: {
              formatVersion: 'gmshelf/1',
              snapshotId: '7f3a91c2',
              repoFingerprint: 'f9e8d7c6',
              repoName: 'fintech-api',
              branch: 'main',
              deviceId: 'dev-preview',
              deviceName: 'Office-PC',
              hasBundle: true,
              untrackedFiles: 2,
              createdAt: new Date().toISOString(),
            },
          },
        ],
      } satisfies AutoSyncRunSummary as T;
    case 'ListPairedDevices':
      return [] satisfies PairedDevice[] as T;
    case 'ListSyncFolderSnapshots':
      return [] satisfies FolderSnapshotSummary[] as T;
    case 'ExportRepoShelfBundle':
      return {
        manifest: {
          formatVersion: 'gmshelf/1',
          snapshotId: 'a1b2c3d4',
          repoFingerprint: 'f9e8d7c6',
          repoName: 'Git-Multiverse',
          branch: 'main',
          deviceId: 'dev-preview',
          deviceName: 'Office-PC',
          hasBundle: true,
          untrackedFiles: 2,
          createdAt: new Date().toISOString(),
        },
        outPath: String(args[1] || 'C:\\Users\\dev\\Git-Multiverse.gmshelf'),
        sizeBytes: 18432,
      } satisfies ShelfExportResult as T;
    case 'ImportRepoShelfBundle':
      return {
        manifest: {
          formatVersion: 'gmshelf/1',
          snapshotId: 'a1b2c3d4',
          repoFingerprint: 'f9e8d7c6',
          repoName: 'Git-Multiverse',
          branch: 'main',
          deviceId: 'dev-preview',
          deviceName: 'Office-PC',
          hasBundle: true,
          untrackedFiles: 2,
          createdAt: new Date().toISOString(),
        },
        targetRepoDir: String(args[1] || defaultPath),
        filesRestored: 2,
        envRestored: 0,
        hasConflict: false,
      } satisfies ShelfImportResult as T;
    case 'SendSmartSync':
    case 'SendOneOffTransfer':
      return {
        routeUsed: 'lan-direct',
        manifest: {
          formatVersion: 'gmshelf/1',
          snapshotId: 'a1b2c3d4',
          repoFingerprint: 'f9e8d7c6',
          repoName: 'Git-Multiverse',
          branch: 'main',
          deviceId: 'dev-preview',
          deviceName: 'Office-PC',
          hasBundle: true,
          untrackedFiles: 2,
          createdAt: new Date().toISOString(),
        },
        detail: 'Delivered directly over Office LAN (18.0 KB)',
      } satisfies SmartSyncResult as T;
    case 'StartLANReceiveSession':
      return {
        active: true,
        address: '192.168.1.24:54321',
        pairingPin: '482913',
        pairCode: 'gitm-lan://192.168.1.24:54321#482913',
        expiresAt: new Date(Date.now() + 120000).toISOString(),
        received: [],
      } satisfies LANReceiveStatus as T;
    case 'PairLANDevice':
      return {
        deviceId: 'peer-1',
        deviceName: 'Home-Laptop',
        ageRecipient: 'age1pq...peer',
        tlsSpkiHash: 'deadbeef0123456789',
        lastAddr: String(args[0] || ''),
        pairedAt: new Date().toISOString(),
      } satisfies PairedDevice as T;
    case 'ListWorkspaces':
      return [
        {
          id: 'ws-personal',
          name: 'Personal',
          slug: 'personal',
          kind: 'personal',
          defaultAccountName: 'alex-personal',
          syncPolicyHint: 'inherit',
          isDefaultPersonal: true,
          role: 'head',
          membershipStatus: 'active',
          boundRepoCount: 3,
        },
        {
          id: 'ws-work',
          name: 'Client Alpha',
          slug: 'client-alpha',
          kind: 'client',
          defaultAccountName: 'acme-work',
          syncPolicyHint: 'isolated',
          isDefaultPersonal: false,
          role: 'member',
          membershipStatus: 'active',
          boundRepoCount: 1,
        },
      ] satisfies WorkspaceSummary[] as T;
    case 'ResolveRepoContext':
      return {
        canonicalRoot: String(args[0] || ''),
        canonicalKey: String(args[0] || ''),
        isGitRepo: true,
        isLinkedWorktree: false,
        workspace: {
          id: 'ws-personal',
          name: 'Personal',
          slug: 'personal',
          kind: 'personal',
          syncPolicyHint: 'inherit',
        },
        workspaceRole: 'head',
        workspaceSource: 'personal-fallback',
        accountName: 'alex-personal',
        accountEmail: 'alex@personal.dev',
        accountSource: 'local-git-config',
      } satisfies RepoContextResult as T;
    case 'GetWorkspaceGovernance':
      return {
        workspace: {
          id: 'ws-work',
          name: 'Client Alpha',
          slug: String(args[0] || 'client-alpha'),
          kind: 'client',
          defaultAccountName: 'acme-work',
          syncPolicyHint: 'isolated',
          isDefaultPersonal: false,
          role: 'head',
          membershipStatus: 'active',
          boundRepoCount: 1,
        },
        teams: [
          { id: 't-1', workspace_id: 'ws-work', name: 'Backend Engineering', slug: 'backend-eng', is_active: true, created_at: new Date().toISOString() },
        ],
        projects: [
          { id: 'p-1', workspace_id: 'ws-work', name: 'Payments API', slug: 'payments-api', environment_tier: 'production', is_active: true, created_at: new Date().toISOString() },
        ],
        projectGrants: [],
        roleBindings: [],
        signerKeys: [],
      } satisfies WorkspaceGovernanceSnapshot as T;
    case 'EvaluateWorkspaceAuthz':
      return {
        allowed: args[1] !== 'vault.secret.decrypt',
        decision: args[1] !== 'vault.secret.decrypt' ? 'ALLOW' : 'DENY',
        reasonCode: args[1] !== 'vault.secret.decrypt' ? 'ALLOW_WORKSPACE_MEMBERSHIP' : 'DENY_SEPARATION_OF_DUTIES_VAULT',
        explanation:
          args[1] !== 'vault.secret.decrypt'
            ? 'Authorized by active workspace membership.'
            : 'Workspace administrative roles do not grant secret decryption automatically. Assign an explicit vault.secret_reader role binding or secret grant.',
        action: String(args[1] || ''),
      } satisfies AuthzDecision as T;
    case 'GetVaultGovernance':
      return {
        workspaceSlug: String(args[0] || 'client-alpha'),
        enrolledDevices: [],
        trackedVaults: [],
        accessRequests: [],
        accessLeases: [],
        offboardingAdvisory: 'Access revoked for future versions. Plaintext copies already downloaded must be rotated upstream.',
      } satisfies VaultGovernanceSnapshot as T;
    case 'GetWorkspaceSyncPolicy':
    case 'UpsertWorkspaceSyncPolicy':
      return {
        workspaceId: 'ws-work',
        workspaceSlug: String(args[0] || 'client-alpha'),
        workspaceKind: 'client',
        syncPolicyHint: 'isolated',
        allowedDestinations: ['lan-direct', 'github-vault'],
        allowedGitHubAccounts: ['work'],
        allowedSyncFolders: [],
        allowProRelay: false,
        allowEnvInHandoff: false,
        requireFreshManifest: false,
        policyVersion: 1,
        isCustomPolicy: false,
      } satisfies WorkspaceSyncPolicySummary as T;
    case 'RefreshWorkspaceTrust':
      return {
        workspaceId: 'ws-work',
        workspaceSlug: String(args[0] || 'client-alpha'),
        membershipActive: true,
        hasManifest: true,
        manifestValid: true,
        manifestSequence: 1,
        trustedDeviceCount: 2,
        revokedDeviceCount: 0,
        refreshedAt: new Date().toISOString(),
      } satisfies WorkspaceTrustRefreshResult as T;
    case 'ListSyncTransferSessions':
      return [] satisfies SyncTransferSession[] as T;
    case 'GetWorkspaceActivityInsights':
      return {
        workspaceId: 'ws-work',
        workspaceSlug: String(args[0] || 'client-alpha'),
        totalAuditEvents: 2,
        transferTotal: 1,
        transferCompleted: 1,
        transferConflicted: 0,
        transferBlocked: 0,
        activeLeases: 0,
        pendingRequests: 0,
        trackedVaults: 1,
        vaultsNeedingRotation: 0,
        manifestValid: true,
        manifestSequence: 1,
        recentEvents: [
          {
            id: 'ev-1',
            category: 'audit',
            action: 'workspace.sync_route.updated',
            summary: 'Destination policy verified cleanly',
            status: 'success',
            occurredAt: new Date().toISOString(),
          },
        ],
        generatedAt: new Date().toISOString(),
      } satisfies WorkspaceActivitySummary as T;
    case 'InspectWorkspaceProjectHealth':
      return {
        workspaceId: 'ws-work',
        workspaceSlug: String(args[0] || 'client-alpha'),
        averageScore: 95,
        healthyCount: 1,
        warningCount: 0,
        attentionCount: 0,
        manifestValid: true,
        projects: [],
        generatedAt: new Date().toISOString(),
      } satisfies WorkspaceProjectHealthReport as T;
    case 'PreviewWorkspaceCleanup':
      return {
        workspaceId: 'ws-work',
        workspaceSlug: String(args[0] || 'client-alpha'),
        repoCount: 1,
        totalBytes: 0,
        artifactCount: 0,
        minAgeHours: 0,
        cleanableItems: [],
        checkpointCount: 0,
        advisory: 'Dry-run preview only: source files, .git history, and .env secrets are never modified or deleted.',
      } satisfies WorkspaceCleanPreview as T;
    case 'ExecuteWorkspaceCleanup':
      return {
        workspaceSlug: String(args[0] || 'client-alpha'),
        removedPaths: [],
        bytesReclaimed: 0,
        removedCount: 0,
      } satisfies WorkspaceCleanResult as T;
    default:
      return undefined as T;
  }
}

const asList = <T>(p: Promise<T[] | null | undefined>): Promise<T[]> =>
  p.then((v) => (Array.isArray(v) ? v : []));

const normalizeInspection = (r: RepoConfigInspection): RepoConfigInspection => ({
  ...r,
  waterfall: Array.isArray(r?.waterfall) ? r.waterfall : [],
  remotes: Array.isArray(r?.remotes) ? r.remotes : [],
  credentialHelpers: Array.isArray(r?.credentialHelpers) ? r.credentialHelpers : [],
  osCachedCredentials: Array.isArray(r?.osCachedCredentials) ? r.osCachedCredentials : [],
  issues: Array.isArray(r?.issues) ? r.issues : [],
});

// Window & OS Dialogs
export const windowMinimize = () => callGo<void>('WindowMinimize');
export const windowToggleMaximize = () => callGo<void>('WindowToggleMaximize');
export const windowClose = () => callGo<void>('WindowClose');
export const windowIsMaximized = () => callGo<boolean>('WindowIsMaximized');
export const getWorkbenchState = () => callGo<WorkbenchUIState>('GetWorkbenchState');
export const saveWorkbenchState = (state: WorkbenchUIState) => callGo<void>('SaveWorkbenchState', state);
export const selectDirectory = (title = 'Select Repository or Folder') => callGo<string>('SelectDirectory', title);
export const selectFile = (title = 'Select File', pattern = '') => callGo<string>('SelectFile', title, pattern);
export const saveFileDialog = (title = 'Save File', defaultFilename = 'gitmultiverse-backup.json') =>
  callGo<string>('SaveFileDialog', title, defaultFilename);
export const openExternalURL = (url: string) => callGo<void>('OpenExternalURL', url);
export const openInFileExplorer = (folderPath: string) =>
  callGo<void>('OpenInFileExplorer', folderPath);
export const openInTerminal = (folderPath: string) => callGo<void>('OpenInTerminal', folderPath);
export const openInEditor = (folderPath: string) => callGo<void>('OpenInEditor', folderPath);
export const getClipboardErrorText = () => callGo<string>('GetClipboardErrorText');
export const previewConfigAction = (
  repoPath: string,
  actionKind: string,
  accountName = '',
  scope = ''
) => callGo<ConfigPreviewResult>('PreviewConfigAction', repoPath, actionKind, accountName, scope);

// Dashboard & Installer
export const getDashboardStats = () => callGo<DashboardStats>('GetDashboardStats');
export const shouldShowInstaller = () => callGo<boolean>('ShouldShowInstaller');
export const getBootMode = () =>
  callGo<'installer' | 'uninstaller' | 'auth-picker' | 'workbench'>('GetBootMode');
export const getInitialRepo = () => callGo<string>('GetInitialRepo');
export const getAuthPickerContext = () => callGo<AuthPickerContext>('GetAuthPickerContext');
export const submitAuthPickerSelection = (
  repoPath: string,
  host: string,
  accountName: string,
  patToken = ''
) => callGo<void>('SubmitAuthPickerSelection', repoPath, host, accountName, patToken);
export const cancelAuthPicker = () => callGo<void>('CancelAuthPicker');
export const inspectRepoSafety = (repoPath: string) =>
  callGo<RepoSafetyReport>('InspectRepoSafety', repoPath);
export const clearRepoIndexLock = (repoPath: string) =>
  callGo<string>('ClearRepoIndexLock', repoPath);
export const scrubRepoUnpushedFile = (repoPath: string, relPath: string) =>
  callGo<RescueFixResult>('ScrubRepoUnpushedFile', repoPath, relPath);
export const toggleRepoSSHSigning = (repoPath: string, enable: boolean, accountName = '') =>
  callGo<RescueFixResult>('ToggleRepoSSHSigning', repoPath, enable, accountName);
export const getDefaultInstallDir = () => callGo<string>('GetDefaultInstallDir');
export const discoverSetupAccounts = () => asList(callGo<Account[]>('DiscoverSetupAccounts'));
export const runInstallation = (targetDir = '') => callGo<void>('RunInstallation', targetDir);
export const runInstallationWithAccounts = (targetDir: string, accounts: SetupAccountSelection[]) =>
  callGo<void>('RunInstallationWithAccounts', targetDir, accounts);
export const runInstallationConfigured = (
  targetDir: string,
  accounts: SetupAccountSelection[],
  enableCredIsolation: boolean,
  enableCommitGuard: boolean,
  enablePrompt: boolean
) =>
  callGo<void>(
    'RunInstallationConfigured',
    targetDir,
    accounts,
    enableCredIsolation,
    enableCommitGuard,
    enablePrompt
  );
export const launchInstalledAppAndQuit = (targetDir = '') =>
  callGo<boolean>('LaunchInstalledAppAndQuit', targetDir);
export const getInstallProgress = () => callGo<InstallProgress | null>('GetInstallProgress');
export const getUninstallSummary = () => callGo<UninstallSummary>('GetUninstallSummary');
export const runUninstallation = () => callGo<void>('RunUninstallation');
export const runUninstallationConfigured = (keepVault: boolean) =>
  callGo<void>('RunUninstallationConfigured', keepVault);
export const getUninstallProgress = () => callGo<UninstallProgress | null>('GetUninstallProgress');
export const finishUninstallAndQuit = () => callGo<void>('FinishUninstallAndQuit');
export const launchUninstallerAndQuit = () => callGo<void>('LaunchUninstallerAndQuit');

// 403 Rescue & Config Precedence Waterfall
export const inspectRepoConfig = (repoPath = '') =>
  callGo<RepoConfigInspection>('InspectRepoConfig', repoPath).then(normalizeInspection);
export const analyzeError = (repoPath: string, errorText: string) =>
  callGo<RepoConfigInspection>('AnalyzeError', repoPath, errorText).then(normalizeInspection);
export const applyRescueFix = (repoPath: string, fixID: string, params: Record<string, string> = {}) =>
  callGo<RescueFixResult>('ApplyRescueFix', repoPath, fixID, params).then((res) => ({
    ...res,
    actionsTaken: Array.isArray(res?.actionsTaken) ? res.actionsTaken : [],
    updatedInspection: res?.updatedInspection ? normalizeInspection(res.updatedInspection) : undefined,
  }));
export const unsetRepoConfig = (repoPath: string, scope: string, key: string) =>
  callGo<RepoConfigInspection>('UnsetRepoConfig', repoPath, scope, key).then(normalizeInspection);
export const moveRepoRootUp = (repoPath: string) => callGo<string>('MoveRepoRootUp', repoPath);
export const initRepository = (repoPath: string, accountName = '') =>
  callGo<RepoStatusOverview>('InitRepository', repoPath, accountName);

// Accounts & Credential Vault
export const getAccounts = () => asList(callGo<Account[]>('GetAccounts'));
export const createAccount = (input: CreateAccountInput) => callGo<Account>('CreateAccount', input);
export const updateAccount = (id: string, input: UpdateAccountInput) => callGo<Account>('UpdateAccount', id, input);
export const deleteAccount = (id: string) => callGo<void>('DeleteAccount', id);
export const setDefaultAccount = (id: string) => callGo<void>('SetDefaultAccount', id);
export const storeAccountCredential = (accountID: string, token: string, tokenType = 'pat') =>
  callGo<string>('StoreAccountCredential', accountID, token, tokenType);
export const importGHTokenForAccount = (accountID: string) =>
  callGo<CredentialStatusInfo>('ImportGHTokenForAccount', accountID);
export const deleteAccountCredential = (accountID: string) => callGo<void>('DeleteAccountCredential', accountID);
export const getAccountCredentialStatus = (accountID: string) =>
  callGo<CredentialStatusInfo>('GetAccountCredentialStatus', accountID);
export const removeAccountCompletely = (id: string) => callGo<void>('RemoveAccountCompletely', id);
export const removeUserCompletely = () => callGo<void>('RemoveUserCompletely');
export const removeUserCompletelyWithOptions = (revertGitConfig: boolean) =>
  callGo<void>('RemoveUserCompletelyWithOptions', revertGitConfig);
export const importSelectedAccounts = (selections: SetupAccountSelection[]) =>
  callGo<number>('ImportSelectedAccounts', selections);

// OAuth / Device Flow
export const startGitHubDeviceFlow = (clientID: string) => callGo<DeviceCodeResponse>('StartGitHubDeviceFlow', clientID);
export const completeGitHubDeviceFlow = (clientID: string, deviceResp: DeviceCodeResponse) =>
  callGo<OAuthImportResult>('CompleteGitHubDeviceFlow', clientID, deviceResp);
export const authGitHub = (token: string, clientID = '', clientSecret = '') =>
  callGo<OAuthImportResult>('AuthGitHub', clientID, clientSecret, token);
export const authGitLab = (token: string, clientID = '', clientSecret = '') =>
  callGo<OAuthImportResult>('AuthGitLab', clientID, clientSecret, token);

// SSH Keys
export const getSSHKeys = () => asList(callGo<SSHKey[]>('GetSSHKeys'));
export const generateSSHKey = (name: string, keyType = 'ed25519') => callGo<SSHKey>('GenerateSSHKey', name, keyType);
export const deleteSSHKey = (id: string) => callGo<void>('DeleteSSHKey', id);
export const discoverSSHKeys = () => asList(callGo<SSHKey[]>('DiscoverSSHKeys'));
export const importGitAccounts = () => callGo<number>('ImportGitAccounts');

// Patterns & Rules & Hooks
export const getPatterns = () => asList(callGo<Pattern[]>('GetPatterns'));
export const createPattern = (input: CreatePatternInput) => callGo<Pattern>('CreatePattern', input);
export const deletePattern = (id: string) => callGo<void>('DeletePattern', id);
export const getDirectoryRules = () => asList(callGo<DirectoryRule[]>('GetDirectoryRules'));
export const addDirectoryRule = (dir: string, accountName: string) =>
  callGo<void>('AddDirectoryRule', dir, accountName);
export const removeDirectoryRule = (dir: string) => callGo<void>('RemoveDirectoryRule', dir);
export const pruneStaleDirectoryRules = () => callGo<number>('PruneStaleDirectoryRules');
export const matchDirectoryRuleForPath = (folderPath: string) =>
  callGo<DirectoryRule | null>('MatchDirectoryRuleForPath', folderPath);
export const getHookStatus = (repoPath = '') => callGo<HookStatusResult>('GetHookStatus', repoPath);
export const installHook = (scope: 'local' | 'global', repoPath = '') => callGo<void>('InstallHook', scope, repoPath);
export const removeHook = (scope: 'local' | 'global', repoPath = '') => callGo<void>('RemoveHook', scope, repoPath);

// Detection, Clone, Scanner
export const detectAccount = (url: string) => callGo<DetectResult>('DetectAccount', url);
export const cloneRepository = (url: string, targetPath = '', accountName = '') =>
  callGo<string>('CloneRepository', url, targetPath, accountName);
export const scanRepositories = (rootPath = '') => asList(callGo<RepoScanResult[]>('ScanRepositories', rootPath));
export const getCloneHistory = () => asList(callGo<CloneEntry[]>('GetCloneHistory'));

// Doctor & Status & Profile
export const runDiagnostics = () => asList(callGo<DiagnosticResult[]>('RunDiagnostics'));
export const fixDiagnostic = (name: string) => callGo<void>('FixDiagnostic', name);
export const getAuditLogs = () => asList(callGo<AuditLog[]>('GetAuditLogs'));
export const getSystemInfo = () => callGo<SystemInfo>('GetSystemInfo');
export const getSettings = () => callGo<AppSettings>('GetSettings');
export const updateSettings = (settings: AppSettings) => callGo<void>('UpdateSettings', settings);
export const switchProfile = (accountName: string, scope: 'local' | 'global' | 'dir', dir = '') =>
  callGo<SwitchResult>('SwitchProfile', accountName, scope, dir);
export const getStatus = (repoPath = '') => callGo<RepoStatusOverview>('GetStatus', repoPath);

export const getScanRoots = () => asList(callGo<string[]>('GetScanRoots'));
export const setScanRoots = (roots: string[]) => callGo<void>('SetScanRoots', roots);
export const testRepoAuth = (repoPath: string) => callGo<RepoAuthTestResult>('TestRepoAuth', repoPath);
export const checkAccountTokenHealth = (accountID: string) =>
  callGo<TokenHealthResult>('CheckAccountTokenHealth', accountID);
export const getGitHubScopeCatalog = () =>
  asList(callGo<GitHubScopeInfo[]>('GetGitHubScopeCatalog'));
export const getAccountPermissionStatus = (accountID: string, live = false) =>
  callGo<AccountPermissionStatus>('GetAccountPermissionStatus', accountID, live);
export const buildGitHubPATPermissionURL = (accountID: string, scopes: string[]) =>
  callGo<string>('BuildGitHubPATPermissionURL', accountID, scopes);
export const buildGHRefreshCLIHint = (scopes: string[]) =>
  callGo<string>('BuildGHRefreshCLIHint', scopes);
export const startGitHubDeviceFlowWithScopes = (clientID: string, scopes: string[]) =>
  callGo<DeviceCodeResponse>('StartGitHubDeviceFlowWithScopes', clientID, scopes);
export const refreshAccountPermissionsWithDeviceFlow = (
  accountID: string,
  clientID: string,
  scopes: string[],
  deviceResp: DeviceCodeResponse,
) =>
  callGo<TokenPermissionRefreshResult>(
    'RefreshAccountPermissionsWithDeviceFlow',
    accountID,
    clientID,
    scopes,
    deviceResp,
  );
export const refreshAccountPermissionsWithPAT = (accountID: string, scopes: string[], pat: string) =>
  callGo<TokenPermissionRefreshResult>('RefreshAccountPermissionsWithPAT', accountID, scopes, pat);
export const uploadSSHKeyToAccountGitHub = (accountID: string, keyID: string) =>
  callGo<void>('UploadSSHKeyToAccountGitHub', accountID, keyID);
export const exportSupportBundle = (repoPath = '') =>
  callGo<SupportBundleResult>('ExportSupportBundle', repoPath);
export const checkForUpdates = () => callGo<UpdateCheckResult>('CheckForUpdates');
export const getDesktopUpdateState = () => callGo<DesktopUpdateState>('GetDesktopUpdateState');
export const startBackgroundUpdate = () => callGo<DesktopUpdateState>('StartBackgroundUpdate');
export const installStagedUpdateAndRestart = () => callGo<void>('InstallStagedUpdateAndRestart');
export const consumePostUpdateNotice = () => callGo<string>('ConsumePostUpdateNotice');
export const applySelfUpdate = () => callGo<UpdateApplyResult>('ApplySelfUpdate');

// Commits & Backup
export const getCommitFullMessage = (repoPath: string, hash: string) =>
  callGo<string>('GetCommitFullMessage', repoPath, hash);
export const listCommits = (repoPath: string, limit = 50) => asList(callGo<CommitInfo[]>('ListCommits', repoPath, limit));
export const rewordCommit = (repoPath: string, hash: string, message: string) =>
  callGo<void>('RewordCommit', repoPath, hash, message);
export const reauthorCommit = (repoPath: string, hash: string, name: string, email: string) =>
  callGo<void>('ReauthorCommit', repoPath, hash, name, email);
export const bulkReauthor = (repoPath: string, oldEmail: string, name: string, email: string, force: boolean) =>
  callGo<ReauthorResult>('BulkReauthor', repoPath, oldEmail, name, email, force);
export const findMismatchedCommits = (repoPath: string, limit = 30) =>
  asList(callGo<MismatchedCommit[]>('FindMismatchedCommits', repoPath, limit));
export const fixMismatchedCommits = (repoPath: string, name: string, email: string, limit = 30) =>
  callGo<number>('FixMismatchedCommits', repoPath, name, email, limit);
export const batchFixUnpushedEmails = (repoPaths: string[]) =>
  callGo<number>('BatchFixUnpushedEmails', repoPaths);
export const createBackup = (outputPath: string, password: string, includeKeys: boolean) =>
  callGo<BackupActionResult>('CreateBackup', outputPath, password, includeKeys);
export const restoreBackup = (inputPath: string, password: string) =>
  callGo<BackupActionResult>('RestoreBackup', inputPath, password);

// Working Tree & Daily Git Cockpit
export const getWorkingTree = (repoPath: string) =>
  callGo<WorkingTreeStatus>('GetWorkingTree', repoPath);
export const getFileDiff = (repoPath: string, relPath: string, staged: boolean) =>
  callGo<string>('GetFileDiff', repoPath, relPath, staged);
export const stageRepoFiles = (repoPath: string, relPaths: string[]) =>
  callGo<void>('StageRepoFiles', repoPath, relPaths);
export const unstageRepoFiles = (repoPath: string, relPaths: string[]) =>
  callGo<void>('UnstageRepoFiles', repoPath, relPaths);
export const discardRepoFiles = (repoPath: string, relPaths: string[]) =>
  callGo<number>('DiscardRepoFiles', repoPath, relPaths);
export const addFileToGitignore = (repoPath: string, relPath: string) =>
  callGo<void>('AddFileToGitignore', repoPath, relPath);
export const safeCommitRepo = (repoPath: string, message: string, stageAll: boolean, allowMismatch = false) =>
  callGo<SafeCommitResult>('SafeCommitRepo', repoPath, message, stageAll, allowMismatch);
export const safePushRepo = (repoPath: string, allowOverride = false) =>
  callGo<SafePushResult>('SafePushRepo', repoPath, allowOverride);
export const safeSyncRepo = (repoPath: string) =>
  callGo<SafeSyncResult>('SafeSyncRepo', repoPath);
export const listRepoBranches = (repoPath: string) =>
  asList(callGo<RepoBranchInfo[]>('ListRepoBranches', repoPath));
export const switchOrCreateBranch = (repoPath: string, branchName: string, createNew: boolean) =>
  callGo<void>('SwitchOrCreateBranch', repoPath, branchName, createNew);
export const undoLastCommitSoft = (repoPath: string) =>
  callGo<string>('UndoLastCommitSoft', repoPath);

// Encrypted .env Vault, Teammate Sharing, Checkpoints & Commit Suggest
export const inspectRepoEnvFiles = (repoPath: string) =>
  asList(callGo<EnvFileSummary[]>('InspectRepoEnvFiles', repoPath));
export const lockRepoEnvFile = (repoPath: string, fileName: string, recipients: string[] = []) =>
  callGo<EnvLockResult>('LockRepoEnvFile', repoPath, fileName, recipients);
export const unlockRepoEnvFile = (repoPath: string, fileName: string, overwrite = true) =>
  callGo<string>('UnlockRepoEnvFile', repoPath, fileName, overwrite);
export const rotateRepoEnvFile = (repoPath: string, fileName: string, recipients: string[] = []) =>
  callGo<EnvLockResult>('RotateRepoEnvFile', repoPath, fileName, recipients);
export const sealRepoEnvForGitHub = (
  repoPath: string,
  fileName: string,
  githubUser: string,
  allowRSA = false
) => callGo<string>('SealRepoEnvForGitHub', repoPath, fileName, githubUser, allowRSA);
export const revealRepoEnvFile = (repoPath: string, fileName: string) =>
  asList(callGo<EnvEntry[]>('RevealRepoEnvFile', repoPath, fileName));
export const discoverRepoTeammates = (repoPath: string, allowRSA = false) =>
  callGo<RepoTeammatesDiscovery>('DiscoverRepoTeammates', repoPath, allowRSA);
export const updateRepoEnvTeamSharing = (
  repoPath: string,
  fileName: string,
  recipients: string[],
  replaceExisting = true
) => callGo<EnvLockResult>('UpdateRepoEnvTeamSharing', repoPath, fileName, recipients, replaceExisting);
export const listScanDrives = () => asList(callGo<string[]>('ListScanDrives'));
export const discoverGitRepos = (roots: string[] = [], scanAllDrives = false) =>
  asList(callGo<RepoScanResult[]>('DiscoverGitRepos', roots, scanAllDrives));
export const listCheckpoints = (repoPath: string) =>
  asList(callGo<CheckpointInfo[]>('ListCheckpoints', repoPath));
export const createCheckpoint = (repoPath: string, label = '') =>
  callGo<CheckpointInfo>('CreateCheckpoint', repoPath, label);
export const restoreCheckpoint = (repoPath: string, idOrRef: string) =>
  callGo<CheckpointRestoreResult>('RestoreCheckpoint', repoPath, idOrRef);
export const suggestCommitMessage = (repoPath: string) =>
  callGo<CommitSuggestResult>('SuggestCommitMessage', repoPath);

// Smart Device Shelf, Export/Import & LAN Pairing
export const getSyncConfig = () => callGo<SyncConfig>('GetSyncConfig');
export const saveSyncConfig = (cfg: SyncConfig) => callGo<void>('SaveSyncConfig', cfg);
export const listPairedDevices = () => asList(callGo<PairedDevice[]>('ListPairedDevices'));
export const exportRepoShelfBundle = (
  repoPath: string,
  outPath: string,
  passphrase = '',
  includeEnv = false
) => callGo<ShelfExportResult>('ExportRepoShelfBundle', repoPath, outPath, passphrase, includeEnv);
export const importRepoShelfBundle = (
  bundlePath: string,
  targetDir: string,
  passphrase = '',
  applyWorktree = true
) => callGo<ShelfImportResult>('ImportRepoShelfBundle', bundlePath, targetDir, passphrase, applyWorktree);
export const listSyncFolderSnapshots = () =>
  asList(callGo<FolderSnapshotSummary[]>('ListSyncFolderSnapshots'));
export const sendSmartSync = (
  repoPath: string,
  passphrase = '',
  targetPeerAddr = '',
  includeEnv = false
) => callGo<SmartSyncResult>('SendSmartSync', repoPath, passphrase, targetPeerAddr, includeEnv);
export const sendOneOffTransfer = (
  repoPath: string,
  passphrase = '',
  targetPeerAddr = '',
  includeEnv = false
) => callGo<SmartSyncResult>('SendOneOffTransfer', repoPath, passphrase, targetPeerAddr, includeEnv);
export const startLANReceiveSession = (destRootDir = '', passphrase = '') =>
  callGo<LANReceiveStatus>('StartLANReceiveSession', destRootDir, passphrase);
export const stopLANReceiveSession = () => callGo<void>('StopLANReceiveSession');
export const setLANEnabled = (enabled: boolean) =>
  callGo<SyncConfig>('SetLANEnabled', enabled);
export const discoverLANPeers = () =>
  asList(callGo<LANPeerBeacon[]>('DiscoverLANPeers'));
export function splitQuickLanPairCode(raw: string): { address: string; pin: string } | null {
  const trimmed = raw.trim();
  const body = trimmed.toLowerCase().startsWith('gitm-lan://')
    ? trimmed.slice('gitm-lan://'.length)
    : trimmed;
  const hashIdx = body.indexOf('#');
  if (hashIdx <= 0) return null;
  const address = body.slice(0, hashIdx).trim();
  const pin = body.slice(hashIdx + 1).trim();
  if (!address || !pin) return null;
  return { address, pin };
}
export const pairLANDevice = (peerAddr: string, pin: string) =>
  callGo<PairedDevice>('PairLANDevice', peerAddr, pin);
export const isAutoShadowEnvEnabled = (repoPath: string) =>
  callGo<boolean>('IsAutoShadowEnvEnabled', repoPath);
export const setAutoShadowEnvEnabled = (repoPath: string, enabled: boolean) =>
  callGo<AutoShadowResult>('SetAutoShadowEnvEnabled', repoPath, enabled);
export const syncGitHubDeviceRing = () =>
  callGo<number>('SyncGitHubDeviceRing');
export const listDeviceTrustRecords = () =>
  asList(callGo<DeviceTrustRecord[]>('ListDeviceTrustRecords'));
export const approveTrustedDevice = (deviceID: string) =>
  callGo<void>('ApproveTrustedDevice', deviceID);
export const revokeTrustedDevice = (deviceID: string) =>
  callGo<void>('RevokeTrustedDevice', deviceID);
export const purgeTrustedDevice = (deviceID: string, deleteFromVault = true) =>
  callGo<void>('PurgeTrustedDevice', deviceID, deleteFromVault);
export const pruneStaleVaultDevices = () =>
  callGo<DevicePruneResult>('PruneStaleVaultDevices');
export const listGitHubVaultSnapshots = () =>
  asList(callGo<GitHubVaultSnapshotSummary[]>('ListGitHubVaultSnapshots'));
export const disconnectGitHubSyncAccount = (removeSelfFromVault = false) =>
  callGo<void>('DisconnectGitHubSyncAccount', removeSelfFromVault);
export const pullGitHubVaultSnapshot = (
  accountName: string,
  snapshotPath: string,
  targetDir: string,
  passphrase = '',
  applyWorktree = true,
  force = false
) => callGo<ShelfImportResult>('PullGitHubVaultSnapshot', accountName, snapshotPath, targetDir, passphrase, applyWorktree, force);
export const pullGitHubVaultSnapshotWithStrategy = (
  accountName: string,
  snapshotPath: string,
  targetDir: string,
  passphrase = '',
  applyWorktree = true,
  force = false,
  conflictStrategy = ''
) => callGo<ShelfImportResult>('PullGitHubVaultSnapshotWithStrategy', accountName, snapshotPath, targetDir, passphrase, applyWorktree, force, conflictStrategy);
export const importRepoShelfBundleWithStrategy = (
  bundlePath: string,
  targetDir: string,
  passphrase = '',
  applyWorktree = true,
  force = false,
  conflictStrategy = ''
) => callGo<ShelfImportResult>('ImportRepoShelfBundleWithStrategy', bundlePath, targetDir, passphrase, applyWorktree, force, conflictStrategy);
export const autoSyncAllDevices = (force = false) =>
  callGo<AutoSyncRunSummary>('AutoSyncAllDevices', force);

export const listWorkspaces = () => asList(callGo<WorkspaceSummary[]>('ListWorkspaces'));

export const createWorkspace = (input: {
  name: string;
  kind: string;
  rootPath?: string;
  defaultAccountName?: string;
  syncPolicyHint?: string;
}) => callGo<WorkspaceSummary>('CreateWorkspace', input);

export const assignRepoWorkspace = (
  repoPath: string,
  workspaceSlug: string,
  accountName = '',
  markExternal = false,
) => callGo<unknown>('AssignRepoWorkspace', repoPath, workspaceSlug, accountName, markExternal);

export const resolveRepoContext = (repoPath: string, requireSensitive = false) =>
  callGo<RepoContextResult>('ResolveRepoContext', repoPath, requireSensitive);

export const getWorkspaceGovernance = (workspaceSlug: string) =>
  callGo<WorkspaceGovernanceSnapshot>('GetWorkspaceGovernance', workspaceSlug);

export const createWorkspaceTeam = (workspaceSlug: string, name: string, description = '') =>
  callGo<WorkspaceTeam>('CreateWorkspaceTeam', workspaceSlug, name, description);

export const createWorkspaceProject = (
  workspaceSlug: string,
  name: string,
  envTier = 'development',
  description = '',
) => callGo<WorkspaceProject>('CreateWorkspaceProject', workspaceSlug, name, envTier, description);

export const grantWorkspaceProjectAccess = (
  workspaceSlug: string,
  projectIdent: string,
  subjectType: string,
  subjectIdent: string,
  permissions: string,
) => callGo<ProjectGrant>('GrantWorkspaceProjectAccess', workspaceSlug, projectIdent, subjectType, subjectIdent, permissions);

export const bindWorkspaceRole = (
  workspaceSlug: string,
  subjectType: string,
  subjectIdent: string,
  role: string,
  effect = 'allow',
  scopeType = 'workspace',
  scopeID = '',
) => callGo<RoleBinding>('BindWorkspaceRole', workspaceSlug, subjectType, subjectIdent, role, effect, scopeType, scopeID);

export const evaluateWorkspaceAuthz = (
  workspaceIDOrSlug: string,
  action: string,
  resourceType = 'workspace',
  resourceID = '',
  requireFreshManifest = false,
  requireAccessLease = false,
  environment = '',
) =>
  callGo<AuthzDecision>(
    'EvaluateWorkspaceAuthz',
    workspaceIDOrSlug,
    action,
    resourceType,
    resourceID,
    requireFreshManifest,
    requireAccessLease,
    environment,
  );

export const getVaultGovernance = (workspaceSlug: string) =>
  callGo<VaultGovernanceSnapshot>('GetVaultGovernance', workspaceSlug);

export const enrollLocalDeviceToWorkspace = (workspaceSlug: string) =>
  callGo<EnrolledVaultDevice>('EnrollLocalDeviceToWorkspace', workspaceSlug);

export const approveWorkspaceVaultDevice = (workspaceSlug: string, deviceID: string) =>
  callGo<void>('ApproveWorkspaceVaultDevice', workspaceSlug, deviceID);

export const revokeWorkspaceVaultDevice = (workspaceSlug: string, deviceID: string) =>
  callGo<void>('RevokeWorkspaceVaultDevice', workspaceSlug, deviceID);

export const lockProjectEnvVaultV3 = (
  workspaceSlug: string,
  projectIdent: string,
  repoDir: string,
  srcEnvPath = '.env',
  classification = '',
  useEnrolledDevices = true,
) =>
  callGo<EnvLockResult>(
    'LockProjectEnvVaultV3',
    workspaceSlug,
    projectIdent,
    repoDir,
    srcEnvPath,
    classification,
    useEnrolledDevices,
  );

export const rotateWorkspaceVaultAfterOffboard = (
  workspaceSlug: string,
  repoDir: string,
  vaultFileName = '.env.gitm',
) => callGo<EnvLockResult>('RotateWorkspaceVaultAfterOffboard', workspaceSlug, repoDir, vaultFileName);

export const requestVaultAccessLease = (
  workspaceSlug: string,
  projectIdent: string,
  vaultID: string,
  envTier: string,
  permission: string,
  reason: string,
  durationMinutes: number,
) =>
  callGo<VaultAccessRequest>(
    'RequestVaultAccessLease',
    workspaceSlug,
    projectIdent,
    vaultID,
    envTier,
    permission,
    reason,
    durationMinutes,
  );

export const approveVaultAccessLease = (workspaceSlug: string, requestID: string, note = '') =>
  callGo<VaultAccessLease>('ApproveVaultAccessLease', workspaceSlug, requestID, note);

export const revokeVaultAccessLease = (workspaceSlug: string, leaseID: string) =>
  callGo<void>('RevokeVaultAccessLease', workspaceSlug, leaseID);

export const createWorkspaceSignerKey = (workspaceSlug: string, label: string, role = 'governance') =>
  callGo<WorkspaceSignerKey>('CreateWorkspaceSignerKey', workspaceSlug, label, role);

export const revokeWorkspaceSignerKey = (workspaceSlug: string, keyID: string) =>
  callGo<void>('RevokeWorkspaceSignerKey', workspaceSlug, keyID);

export const issueSignedWorkspaceManifest = (
  workspaceSlug: string,
  threshold = 1,
  ttlHours = 168,
  exportRepoDir = '',
) => callGo<SignedWorkspaceManifest>('IssueSignedWorkspaceManifest', workspaceSlug, threshold, ttlHours, exportRepoDir);

export const verifyWorkspaceManifest = (repoOrFilePath: string) =>
  callGo<SignedWorkspaceManifest>('VerifyWorkspaceManifest', repoOrFilePath);

export const getWorkspaceSyncPolicy = (workspaceSlug: string) =>
  callGo<WorkspaceSyncPolicySummary>('GetWorkspaceSyncPolicy', workspaceSlug);

export const upsertWorkspaceSyncPolicy = (
  workspaceSlug: string,
  input: {
    allowedDestinations: string[];
    allowedGitHubAccounts: string[];
    allowedSyncFolders: string[];
    allowProRelay: boolean;
    allowEnvInHandoff: boolean;
    requireFreshManifest: boolean;
  },
) => callGo<WorkspaceSyncPolicySummary>('UpsertWorkspaceSyncPolicy', workspaceSlug, input);

export const refreshWorkspaceTrust = (workspaceSlug: string, repoDir = '') =>
  callGo<WorkspaceTrustRefreshResult>('RefreshWorkspaceTrust', workspaceSlug, repoDir);

export const listSyncTransferSessions = (workspaceSlug = '', repoDir = '') =>
  asList(callGo<SyncTransferSession[]>('ListSyncTransferSessions', workspaceSlug, repoDir));

export const getWorkspaceActivityInsights = (workspaceSlug: string) =>
  callGo<WorkspaceActivitySummary>('GetWorkspaceActivityInsights', workspaceSlug);

export const inspectWorkspaceProjectHealth = (workspaceSlug: string, extraRepos: string[] = []) =>
  callGo<WorkspaceProjectHealthReport>('InspectWorkspaceProjectHealth', workspaceSlug, extraRepos);

export const previewWorkspaceCleanup = (
  workspaceSlug: string,
  extraRepos: string[] = [],
  minAgeHours = 0,
) => callGo<WorkspaceCleanPreview>('PreviewWorkspaceCleanup', workspaceSlug, extraRepos, minAgeHours);

export const executeWorkspaceCleanup = (
  workspaceSlug: string,
  extraRepos: string[],
  targetPaths: string[],
) => callGo<WorkspaceCleanResult>('ExecuteWorkspaceCleanup', workspaceSlug, extraRepos, targetPaths);

// Design-Matched Studio Capabilities
export const compareRepoEnvironments = (repoPath: string) =>
  callGo<EnvCompareReport>('CompareRepoEnvironments', repoPath);
export const saveRepoEnvVariable = (repoPath: string, fileName: string, key: string, value: string) =>
  callGo<void>('SaveRepoEnvVariable', repoPath, fileName, key, value);
export const createRepoEnvProfile = (
  repoPath: string,
  fileName: string,
  initialVars: Record<string, string> = {},
) => callGo<void>('CreateRepoEnvProfile', repoPath, fileName, initialVars);
export const getConflictFileDetail = (repoPath: string, relPath: string) =>
  callGo<ConflictFileDetail>('GetConflictFileDetail', repoPath, relPath);
export const resolveConflictFile = (
  repoPath: string,
  relPath: string,
  strategy: 'current' | 'incoming' | 'both' | 'manual',
  manualContent = '',
) => callGo<void>('ResolveConflictFile', repoPath, relPath, strategy, manualContent);
export const simulateRepoRules = (repoPath: string) =>
  callGo<RuleSimulationReport>('SimulateRepoRules', repoPath);
export const getRepoRemotes = (repoPath: string) =>
  asList(callGo<RepoRemoteInfo[]>('GetRepoRemotes', repoPath));
export const listCommitGraph = (repoPath: string, limit = 40) =>
  asList(callGo<CommitGraphNode[]>('ListCommitGraph', repoPath, limit));
export const revertRepoCommit = (repoPath: string, hash: string) =>
  callGo<void>('RevertRepoCommit', repoPath, hash);
export const safeSyncRepoWithStrategy = (repoPath: string, strategy: 'rebase' | 'merge') =>
  callGo<{ success: boolean; conflict: boolean; summary: string }>('SafeSyncRepoWithStrategy', repoPath, strategy);
export const deleteLocalRepositoryDir = (repoPath: string, confirmName: string) =>
  callGo<void>('DeleteLocalRepositoryDir', repoPath, confirmName);
export const getSessionLockEnabled = () => callGo<boolean>('GetSessionLockEnabled');
export const setSessionLockPasscode = (passcode: string) =>
  callGo<void>('SetSessionLockPasscode', passcode);
export const verifySessionLockPasscode = (passcode: string) =>
  callGo<boolean>('VerifySessionLockPasscode', passcode);
export const clearSessionLockPasscode = (currentPasscode: string) =>
  callGo<void>('ClearSessionLockPasscode', currentPasscode);

export const getTelemetrySettings = () => callGo<TelemetrySettingsView>('GetTelemetrySettings');
export const saveTelemetrySettings = (input: TelemetryConfigInput) =>
  callGo<TelemetrySettingsView>('SaveTelemetrySettings', input);
export const listQueuedTelemetryEvents = () =>
  asList(callGo<TelemetryPayloadEvent[]>('ListQueuedTelemetryEvents'));
export const listRecentTelemetryErrors = () =>
  asList(callGo<TelemetryPayloadEvent[]>('ListRecentTelemetryErrors'));
export const getSampleTelemetryPayload = () =>
  callGo<TelemetryPayloadEvent>('GetSampleTelemetryPayload');
export const clearTelemetryQueue = () => callGo<void>('ClearTelemetryQueue');
export const sendTelemetryQueueNow = () => callGo<TelemetryFlushResult>('SendTelemetryQueueNow');
export const reportDesktopError = (
  surface: string,
  component: string,
  code: string,
  message: string,
  stack = '',
  forceQueue = false,
) => callGo<TelemetryPayloadEvent | null>('ReportDesktopError', surface, component, code, message, stack, forceQueue);

export const reportDesktopErrorDetailed = (
  surface: string,
  component: string,
  code: string,
  message: string,
  stack = '',
  breadcrumbs: TelemetryBreadcrumb[] = [],
  forceQueue = false,
) =>
  callGo<TelemetryPayloadEvent | null>(
    'ReportDesktopErrorDetailed',
    surface,
    component,
    code,
    message,
    stack,
    breadcrumbs,
    forceQueue,
  );
