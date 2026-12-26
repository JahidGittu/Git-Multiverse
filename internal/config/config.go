package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	sqlite "github.com/glebarez/sqlite"
)

// Config holds application configuration
type Config struct {
	Database DatabaseConfig
	Server   ServerConfig
	Security SecurityConfig
	Features FeatureConfig
	APIKey   string
}

// DatabaseConfig holds database configuration
type DatabaseConfig struct {
	DSN    string
	Driver string
	Debug  bool
}

// ServerConfig holds server configuration
type ServerConfig struct {
	Port int
	Host string
	Mode string
}

// SecurityConfig holds security configuration
type SecurityConfig struct {
	JWTSecret string
	HashCost  int
}

// FeatureConfig holds feature flag configuration
type FeatureConfig struct {
	EnableTeams     bool
	EnableSSO       bool
	EnableAudit     bool
	SoloMode        bool
	AutoPermissions bool
}

// Dir returns the canonical GitMultiverse configuration directory without creating it on disk (P1-3).
// Precedence: GITM_CONFIG_DIR -> $XDG_CONFIG_HOME/gitmultiverse -> ~/.config/gitmultiverse.
func Dir() string {
	if custom := strings.TrimSpace(os.Getenv("GITM_CONFIG_DIR")); custom != "" {
		return filepath.Clean(custom)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(filepath.Clean(xdg), "gitmultiverse")
	}
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		return filepath.Join(os.TempDir(), "gitmultiverse")
	}
	return filepath.Join(homeDir, ".config", "gitmultiverse")
}

// DefaultDBPath returns the default SQLite database path without creating any directories on disk.
func DefaultDBPath() string {
	return filepath.Join(Dir(), "gitmultiverse.db")
}

// NewConfig creates a new Config instance without performing any filesystem writes (P1-3).
func NewConfig() *Config {
	return &Config{
		Database: DatabaseConfig{
			Driver: getEnv("DB_DRIVER", "sqlite"),
			DSN:    getEnv("DB_DSN", DefaultDBPath()),
			Debug:  getEnvBool("DB_DEBUG", false),
		},
		Server: ServerConfig{
			Port: getEnvInt("SERVER_PORT", 8080),
			Host: getEnv("SERVER_HOST", "localhost"),
			Mode: getEnv("SERVER_MODE", "development"),
		},
		Security: SecurityConfig{
			JWTSecret: getJWTSecretReadOnly(),
			HashCost:  getEnvInt("HASH_COST", 14),
		},
		Features: FeatureConfig{
			EnableTeams:     getEnvBool("ENABLE_TEAMS", true),
			EnableSSO:       getEnvBool("ENABLE_SSO", false),
			EnableAudit:     getEnvBool("ENABLE_AUDIT", true),
			SoloMode:        getEnvBool("SOLO_MODE", true),
			AutoPermissions: getEnvBool("AUTO_PERMISSIONS", true),
		},
		APIKey: getEnv("API_KEY", ""),
	}
}

// getEnv gets an environment variable or returns a default value
func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

// getEnvInt gets an environment variable as integer or returns a default value
func getEnvInt(key string, defaultValue int) int {
	if value, exists := os.LookupEnv(key); exists {
		var intValue int
		if _, err := fmt.Sscanf(value, "%d", &intValue); err == nil {
			return intValue
		}
	}
	return defaultValue
}

// getEnvBool gets an environment variable as bool or returns a default value
func getEnvBool(key string, defaultValue bool) bool {
	if value, exists := os.LookupEnv(key); exists {
		switch strings.ToLower(value) {
		case "true", "1", "yes":
			return true
		case "false", "0", "no":
			return false
		}
	}
	return defaultValue
}

// getJWTSecretReadOnly reads JWT_SECRET or an existing .jwt_secret file without ever creating
// directories or writing files on disk (read-only CLI commands stay zero-write, P1-3).
func getJWTSecretReadOnly() string {
	if secret := strings.TrimSpace(getEnv("JWT_SECRET", "")); secret != "" {
		return secret
	}
	secretPath := filepath.Join(Dir(), ".jwt_secret")
	if data, rErr := os.ReadFile(secretPath); rErr == nil {
		if trimmed := strings.TrimSpace(string(data)); len(trimmed) >= 32 {
			return trimmed
		}
	}
	// Ephemeral per-process CSPRNG secret (never persisted during CLI startup).
	rawBytes := make([]byte, 32)
	_, _ = rand.Read(rawBytes)
	return hex.EncodeToString(rawBytes)
}

// OpenDBReadOnlyIfExists opens only an existing on-disk SQLite database in read-only mode.
// It never initializes a database, creates directories/files, or falls back to another driver.
// A missing, in-memory, or non-SQLite database is reported as os.ErrNotExist so read-only
// callers can continue without persisted user state.
func OpenDBReadOnlyIfExists(cfg *Config) (*gorm.DB, error) {
	if cfg == nil {
		cfg = NewConfig()
	}
	if cfg.Database.Driver != "sqlite" {
		return nil, os.ErrNotExist
	}

	dsn := strings.TrimSpace(cfg.Database.DSN)
	if dsn == "" || strings.Contains(dsn, ":memory:") || strings.Contains(dsn, "mode=memory") {
		return nil, os.ErrNotExist
	}

	info, err := os.Stat(dsn)
	if err != nil {
		return nil, err
	}
	if info.IsDir() || info.Size() == 0 {
		return nil, os.ErrNotExist
	}

	roDSN := dsn + "?_pragma=busy_timeout(5000)&_pragma=query_only(1)&mode=ro"
	if strings.Contains(dsn, "?") {
		roDSN = dsn + "&_pragma=busy_timeout(5000)&_pragma=query_only(1)&mode=ro"
	}
	return gorm.Open(sqlite.Open(roDSN), &gorm.Config{
		Logger: logger.Discard,
	})
}

func buildSQLiteDSN(rawDSN string) string {
	params := []string{
		"_pragma=busy_timeout(10000)",
		"_pragma=foreign_keys(1)",
		"_pragma=synchronous(NORMAL)",
		"_txlock=immediate",
	}
	if !strings.Contains(rawDSN, ":memory:") && !strings.Contains(rawDSN, "mode=memory") {
		params = append(params, "_pragma=journal_mode(WAL)")
	}
	sep := "?"
	if strings.Contains(rawDSN, "?") {
		sep = "&"
	}
	return rawDSN + sep + strings.Join(params, "&")
}

// InitializeDB initializes the database connection (creating the config directory only when writing).
func InitializeDB(cfg *Config) (*gorm.DB, error) {
	var dialector gorm.Dialector

	switch cfg.Database.Driver {
	case "sqlite":
		if !strings.Contains(cfg.Database.DSN, ":memory:") && !strings.Contains(cfg.Database.DSN, "mode=memory") {
			if err := os.MkdirAll(filepath.Dir(cfg.Database.DSN), 0700); err != nil {
				return nil, fmt.Errorf("create config directory: %w", err)
			}
		}
		dialector = sqlite.Open(buildSQLiteDSN(cfg.Database.DSN))
	case "postgres":
		dialector = postgres.Open(cfg.Database.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", cfg.Database.Driver)
	}

	logLevel := logger.Error
	if cfg.Database.Debug {
		logLevel = logger.Info
	}

	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: logger.New(log.New(os.Stderr, "\r\n", log.LstdFlags), logger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  logLevel,
			IgnoreRecordNotFoundError: true,
		}),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	// Configure SQLite concurrency & pragmas cleanly on a serialized pool
	switch cfg.Database.Driver {
	case "sqlite":
		if sqlDB, sqlErr := db.DB(); sqlErr == nil {
			sqlDB.SetMaxOpenConns(1)
			sqlDB.SetMaxIdleConns(1)
		}
		if err := db.Exec("PRAGMA busy_timeout = 10000").Error; err != nil {
			return nil, fmt.Errorf("configure busy_timeout: %w", err)
		}
		if !strings.Contains(cfg.Database.DSN, ":memory:") {
			_ = db.Exec("PRAGMA journal_mode = WAL").Error
		}
		if err := db.Exec("PRAGMA foreign_keys = ON").Error; err != nil {
			return nil, fmt.Errorf("configure foreign_keys: %w", err)
		}
		if err := createSQLiteTables(db); err != nil {
			return nil, fmt.Errorf("failed to create tables: %w", err)
		}
	case "postgres":
		if err := db.AutoMigrate(
			&models.User{},
			&models.Organization{},
			&models.OrganizationMember{},
			&models.Team{},
			&models.TeamMember{},
			&models.TeamInvitation{},
			&models.Account{},
			&models.AccountCredential{},
			&models.SSHKey{},
			&models.Pattern{},
			&models.Session{},
			&models.LicenseKey{},
			&models.AuditLog{},
			&models.CloneHistory{},
			&models.SystemMetric{},
			&models.TelemetryEvent{},
			&models.TelemetryReceipt{},
			&models.Workspace{},
			&models.WorkspaceMembership{},
			&models.WorkspaceRepoBinding{},
			&models.WorkspaceTeam{},
			&models.WorkspaceTeamMember{},
			&models.WorkspaceProject{},
			&models.ProjectGrant{},
			&models.RoleBinding{},
			&models.WorkspaceSignerKey{},
			&models.SignedManifestRecord{},
			&models.EnrolledVaultDevice{},
			&models.WorkspaceVaultRecord{},
			&models.VaultAccessRequest{},
			&models.VaultAccessLease{},
			&models.WorkspaceSyncRoute{},
			&models.SyncTransferSession{},
		); err != nil {
			return nil, fmt.Errorf("failed to migrate postgres schema: %w", err)
		}
	}

	if cfg.Database.Debug {
		log.Println("Database connection initialized successfully")
	}
	return db, nil
}

// createSQLiteTables creates the necessary tables for SQLite
func createSQLiteTables(db *gorm.DB) error {
	sql := `
CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    email TEXT UNIQUE,
    password_hash TEXT,
    full_name TEXT NOT NULL DEFAULT '',
    is_guest INTEGER DEFAULT 1,
    last_login DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    settings TEXT DEFAULT '{}',
    is_active INTEGER DEFAULT 1
);

CREATE TABLE IF NOT EXISTS organizations (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    slug TEXT UNIQUE NOT NULL,
    domain TEXT,
    settings TEXT DEFAULT '{}',
    subscription_tier TEXT DEFAULT 'free',
    is_active INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS organization_members (
    id TEXT PRIMARY KEY,
    organization_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    role TEXT DEFAULT 'member',
    expires_at DATETIME,
    is_revoked INTEGER DEFAULT 0,
    joined_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (organization_id) REFERENCES organizations(id),
    FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS teams (
    id TEXT PRIMARY KEY,
    organization_id TEXT,
    name TEXT NOT NULL,
    description TEXT,
    created_by TEXT NOT NULL,
    settings TEXT DEFAULT '{}',
    is_active INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (organization_id) REFERENCES organizations(id),
    FOREIGN KEY (created_by) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS team_members (
    id TEXT PRIMARY KEY,
    team_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    role TEXT DEFAULT 'member',
    expires_at DATETIME,
    is_revoked INTEGER DEFAULT 0,
    invited_by TEXT,
    joined_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (team_id) REFERENCES teams(id),
    FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS team_invitations (
    id TEXT PRIMARY KEY,
    team_id TEXT NOT NULL,
    email TEXT NOT NULL,
    role TEXT DEFAULT 'member',
    invited_by TEXT NOT NULL,
    token TEXT UNIQUE NOT NULL,
    expires_at DATETIME,
    status TEXT DEFAULT 'pending',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (team_id) REFERENCES teams(id)
);

CREATE TABLE IF NOT EXISTS accounts (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    display_name TEXT DEFAULT '',
    email TEXT NOT NULL,
    username TEXT NOT NULL,
    provider TEXT DEFAULT 'github',
    account_type TEXT DEFAULT 'personal',
    ssh_key_id TEXT,
    gpg_key_id TEXT DEFAULT '',
    settings TEXT DEFAULT '{}',
    is_active INTEGER DEFAULT 1,
    is_default INTEGER DEFAULT 0,
    last_used DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS credentials (
    id TEXT PRIMARY KEY,
    account_id TEXT UNIQUE NOT NULL,
    user_id TEXT NOT NULL,
    provider TEXT NOT NULL,
    username TEXT NOT NULL,
    encrypted_token TEXT NOT NULL,
    salt TEXT NOT NULL,
    token_type TEXT DEFAULT 'pat',
    scopes TEXT DEFAULT '',
    expires_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (account_id) REFERENCES accounts(id),
    FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS system_metrics (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    metric TEXT,
    value REAL,
    labels TEXT DEFAULT '{}',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS ssh_keys (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    account_id TEXT,
    name TEXT NOT NULL,
    public_key TEXT NOT NULL,
    encrypted_private_key TEXT NOT NULL,
    fingerprint TEXT UNIQUE NOT NULL,
    key_type TEXT DEFAULT 'ed25519',
    passphrase_encrypted INTEGER DEFAULT 0,
    is_active INTEGER DEFAULT 1,
    last_used DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS patterns (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    pattern_type TEXT NOT NULL,
    pattern TEXT NOT NULL,
    priority INTEGER DEFAULT 5,
    is_active INTEGER DEFAULT 1,
    is_enabled INTEGER DEFAULT 1,
    is_system INTEGER DEFAULT 0,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (account_id) REFERENCES accounts(id)
);

CREATE TABLE IF NOT EXISTS sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    token TEXT NOT NULL,
    refresh_token TEXT,
    expires_at DATETIME NOT NULL,
    ip_address TEXT,
    user_agent TEXT,
    is_active INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS license_keys (
    id TEXT PRIMARY KEY,
    key TEXT UNIQUE NOT NULL,
    organization_id TEXT,
    license_type TEXT NOT NULL,
    max_users INTEGER,
    expires_at DATETIME,
    is_active INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (organization_id) REFERENCES organizations(id)
);

CREATE TABLE IF NOT EXISTS audit_logs (
    id TEXT PRIMARY KEY,
    user_id TEXT,
    team_id TEXT,
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT,
    old_value TEXT,
    new_value TEXT,
    ip_address TEXT,
    user_agent TEXT,
    status TEXT DEFAULT 'success',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id),
    FOREIGN KEY (team_id) REFERENCES teams(id)
);

CREATE TABLE IF NOT EXISTS clone_history (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    account_id TEXT,
    url TEXT NOT NULL,
    repository_name TEXT,
    provider TEXT,
    detected_pattern_id TEXT,
    confidence_score REAL DEFAULT 0,
    local_path TEXT,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id),
    FOREIGN KEY (account_id) REFERENCES accounts(id),
    FOREIGN KEY (detected_pattern_id) REFERENCES patterns(id)
);

CREATE INDEX IF NOT EXISTS idx_accounts_user ON accounts(user_id);
CREATE INDEX IF NOT EXISTS idx_ssh_keys_user ON ssh_keys(user_id);
CREATE INDEX IF NOT EXISTS idx_patterns_account ON patterns(account_id);
CREATE INDEX IF NOT EXISTS idx_sessions_token ON sessions(token);
CREATE INDEX IF NOT EXISTS idx_audit_logs_user ON audit_logs(user_id);
CREATE INDEX IF NOT EXISTS idx_clone_history_user ON clone_history(user_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_single_guest ON users(is_guest) WHERE is_guest = 1;
	`
	var userVersion int
	if err := db.Raw("PRAGMA user_version").Scan(&userVersion).Error; err == nil && userVersion >= 7 {
		return nil
	}

	if userVersion < 2 {
		if err := db.Exec(sql).Error; err != nil {
			return err
		}
		// Add columns to pre-existing tables idempotently and return any unexpected ALTER errors.
		alterColumns := []struct {
			table string
			col   string
			ddl   string
		}{
			{"accounts", "gpg_key_id", "ALTER TABLE accounts ADD COLUMN gpg_key_id TEXT DEFAULT ''"},
			{"accounts", "display_name", "ALTER TABLE accounts ADD COLUMN display_name TEXT DEFAULT ''"},
			{"ssh_keys", "passphrase_encrypted", "ALTER TABLE ssh_keys ADD COLUMN passphrase_encrypted INTEGER DEFAULT 0"},
			{"organization_members", "expires_at", "ALTER TABLE organization_members ADD COLUMN expires_at DATETIME"},
			{"organization_members", "is_revoked", "ALTER TABLE organization_members ADD COLUMN is_revoked INTEGER DEFAULT 0"},
			{"team_members", "expires_at", "ALTER TABLE team_members ADD COLUMN expires_at DATETIME"},
			{"team_members", "is_revoked", "ALTER TABLE team_members ADD COLUMN is_revoked INTEGER DEFAULT 0"},
		}
		for _, m := range alterColumns {
			var exists int
			if err := db.Raw(fmt.Sprintf("SELECT COUNT(*) FROM pragma_table_info('%s') WHERE name=?", m.table), m.col).Scan(&exists).Error; err != nil {
				return fmt.Errorf("inspect %s.%s: %w", m.table, m.col, err)
			}
			if exists == 0 {
				if err := db.Exec(m.ddl).Error; err != nil {
					return fmt.Errorf("migrate %s.%s: %w", m.table, m.col, err)
				}
			}
		}
		if err := db.Exec("PRAGMA user_version = 2").Error; err != nil {
			return fmt.Errorf("set user_version: %w", err)
		}
	}

	if userVersion < 3 {
		v3SQL := `
CREATE TABLE IF NOT EXISTS workspaces (
    id TEXT PRIMARY KEY,
    owner_user_id TEXT NOT NULL,
    name TEXT NOT NULL,
    slug TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'personal',
    root_path TEXT NOT NULL DEFAULT '',
    default_account_id TEXT,
    default_account_name TEXT NOT NULL DEFAULT '',
    sync_policy_hint TEXT NOT NULL DEFAULT 'paused',
    is_default_personal INTEGER DEFAULT 0,
    is_active INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (owner_user_id) REFERENCES users(id),
    FOREIGN KEY (default_account_id) REFERENCES accounts(id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_workspaces_user_slug ON workspaces(owner_user_id, slug);
CREATE INDEX IF NOT EXISTS idx_workspaces_owner ON workspaces(owner_user_id);

CREATE TABLE IF NOT EXISTS workspace_memberships (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'member',
    status TEXT NOT NULL DEFAULT 'active',
    expires_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_membership_pair ON workspace_memberships(workspace_id, user_id);
CREATE INDEX IF NOT EXISTS idx_workspace_memberships_user ON workspace_memberships(user_id);

CREATE TABLE IF NOT EXISTS workspace_repo_bindings (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    repo_canonical_path TEXT NOT NULL,
    git_common_dir TEXT NOT NULL DEFAULT '',
    account_id TEXT,
    account_name TEXT NOT NULL DEFAULT '',
    is_external INTEGER DEFAULT 0,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_repo_user_path ON workspace_repo_bindings(user_id, repo_canonical_path);
CREATE INDEX IF NOT EXISTS idx_workspace_repo_ws ON workspace_repo_bindings(workspace_id);
		`
		if err := db.Exec(v3SQL).Error; err != nil {
			return fmt.Errorf("migrate v3 workspace tables: %w", err)
		}
		if err := db.Exec("PRAGMA user_version = 3").Error; err != nil {
			return fmt.Errorf("set user_version=3: %w", err)
		}
	}

	if userVersion < 4 {
		v4SQL := `
CREATE TABLE IF NOT EXISTS workspace_teams (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL,
    slug TEXT NOT NULL,
    description TEXT DEFAULT '',
    created_by_user_id TEXT NOT NULL,
    is_active INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
    FOREIGN KEY (created_by_user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ws_team_slug ON workspace_teams(workspace_id, slug);
CREATE INDEX IF NOT EXISTS idx_ws_teams_ws ON workspace_teams(workspace_id);

CREATE TABLE IF NOT EXISTS workspace_team_members (
    id TEXT PRIMARY KEY,
    team_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'member',
    status TEXT NOT NULL DEFAULT 'active',
    expires_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (team_id) REFERENCES workspace_teams(id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ws_team_member_pair ON workspace_team_members(team_id, user_id);
CREATE INDEX IF NOT EXISTS idx_ws_team_members_ws ON workspace_team_members(workspace_id);

CREATE TABLE IF NOT EXISTS workspace_projects (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL,
    slug TEXT NOT NULL,
    description TEXT DEFAULT '',
    environment_tier TEXT NOT NULL DEFAULT 'development',
    is_active INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ws_project_slug ON workspace_projects(workspace_id, slug);
CREATE INDEX IF NOT EXISTS idx_ws_projects_ws ON workspace_projects(workspace_id);

CREATE TABLE IF NOT EXISTS project_grants (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    subject_type TEXT NOT NULL,
    subject_id TEXT NOT NULL,
    subject_label TEXT DEFAULT '',
    permissions TEXT NOT NULL,
    granted_by_user_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    expires_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (project_id) REFERENCES workspace_projects(id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_project_grants_proj ON project_grants(project_id);
CREATE INDEX IF NOT EXISTS idx_project_grants_subj ON project_grants(subject_type, subject_id);

CREATE TABLE IF NOT EXISTS role_bindings (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    subject_type TEXT NOT NULL,
    subject_id TEXT NOT NULL,
    subject_label TEXT DEFAULT '',
    role TEXT NOT NULL,
    effect TEXT NOT NULL DEFAULT 'allow',
    scope_type TEXT NOT NULL,
    scope_id TEXT NOT NULL,
    grantor_user_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    expires_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_role_bindings_ws_subj ON role_bindings(workspace_id, subject_type, subject_id);
CREATE INDEX IF NOT EXISTS idx_role_bindings_scope ON role_bindings(scope_type, scope_id);

CREATE TABLE IF NOT EXISTS workspace_signer_keys (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    key_id TEXT NOT NULL,
    label TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'governance',
    public_key_hex TEXT NOT NULL,
    is_revoked INTEGER DEFAULT 0,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ws_signer_keyid ON workspace_signer_keys(key_id);
CREATE INDEX IF NOT EXISTS idx_ws_signers_ws ON workspace_signer_keys(workspace_id);

CREATE TABLE IF NOT EXISTS signed_manifest_versions (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    prev_hash TEXT DEFAULT '',
    payload_hash TEXT NOT NULL,
    threshold INTEGER NOT NULL DEFAULT 1,
    issued_at DATETIME NOT NULL,
    expires_at DATETIME NOT NULL,
    manifest_json TEXT NOT NULL,
    is_trusted INTEGER DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ws_manifest_seq ON signed_manifest_versions(workspace_id, sequence);
		`
		if err := db.Exec(v4SQL).Error; err != nil {
			return fmt.Errorf("migrate v4 governance tables: %w", err)
		}
		var hasProjCol int
		if err := db.Raw("SELECT COUNT(*) FROM pragma_table_info('workspace_repo_bindings') WHERE name='project_id'").Scan(&hasProjCol).Error; err != nil {
			return fmt.Errorf("inspect workspace_repo_bindings.project_id: %w", err)
		}
		if hasProjCol == 0 {
			if err := db.Exec("ALTER TABLE workspace_repo_bindings ADD COLUMN project_id TEXT").Error; err != nil {
				return fmt.Errorf("add workspace_repo_bindings.project_id: %w", err)
			}
		}
		if err := db.Exec("PRAGMA user_version = 4").Error; err != nil {
			return fmt.Errorf("set user_version=4: %w", err)
		}
	}

	if userVersion < 5 {
		v5SQL := `
CREATE TABLE IF NOT EXISTS enrolled_vault_devices (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    device_id TEXT NOT NULL,
    device_name TEXT NOT NULL,
    subject_label TEXT DEFAULT '',
    encryption_recipient TEXT NOT NULL,
    key_epoch INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'pending',
    enrolled_by_user_id TEXT NOT NULL,
    approved_at DATETIME,
    revoked_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_enrolled_ws_dev ON enrolled_vault_devices(workspace_id, device_id);
CREATE INDEX IF NOT EXISTS idx_enrolled_dev_ws ON enrolled_vault_devices(workspace_id);

CREATE TABLE IF NOT EXISTS workspace_vaults (
    id TEXT PRIMARY KEY,
    vault_id TEXT UNIQUE NOT NULL,
    workspace_id TEXT NOT NULL,
    project_id TEXT,
    repo_canonical_path TEXT NOT NULL,
    vault_file_name TEXT NOT NULL,
    environment_id TEXT NOT NULL DEFAULT 'development',
    classification TEXT NOT NULL DEFAULT 'development',
    policy_version INTEGER NOT NULL DEFAULT 1,
    secret_version INTEGER NOT NULL DEFAULT 1,
    key_epoch INTEGER NOT NULL DEFAULT 1,
    offboarding_rotate_needed INTEGER DEFAULT 0,
    last_rotated_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ws_vault_file ON workspace_vaults(repo_canonical_path, vault_file_name);
CREATE INDEX IF NOT EXISTS idx_ws_vaults_ws ON workspace_vaults(workspace_id);

CREATE TABLE IF NOT EXISTS vault_access_requests (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    project_id TEXT,
    vault_id TEXT NOT NULL DEFAULT '*',
    environment_tier TEXT NOT NULL DEFAULT 'production',
    requester_user_id TEXT NOT NULL,
    requester_label TEXT DEFAULT '',
    permission TEXT NOT NULL DEFAULT 'vault.secret.decrypt',
    duration_minutes INTEGER NOT NULL DEFAULT 60,
    reason TEXT DEFAULT '',
    status TEXT NOT NULL DEFAULT 'pending',
    reviewer_user_id TEXT,
    review_note TEXT DEFAULT '',
    reviewed_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_vault_req_ws ON vault_access_requests(workspace_id);

CREATE TABLE IF NOT EXISTS vault_access_leases (
    id TEXT PRIMARY KEY,
    request_id TEXT,
    workspace_id TEXT NOT NULL,
    project_id TEXT,
    vault_id TEXT NOT NULL DEFAULT '*',
    environment_tier TEXT NOT NULL DEFAULT 'production',
    grantee_user_id TEXT NOT NULL,
    grantee_label TEXT DEFAULT '',
    permission TEXT NOT NULL DEFAULT 'vault.secret.decrypt',
    issued_by_user_id TEXT NOT NULL,
    expires_at DATETIME NOT NULL,
    revoked_at DATETIME,
    revoked_by_user_id TEXT,
    status TEXT NOT NULL DEFAULT 'active',
    reason TEXT DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_vault_leases_ws_user ON vault_access_leases(workspace_id, grantee_user_id);
CREATE INDEX IF NOT EXISTS idx_vault_leases_exp ON vault_access_leases(expires_at);
		`
		if err := db.Exec(v5SQL).Error; err != nil {
			return fmt.Errorf("migrate v5 vault governance tables: %w", err)
		}
		if err := db.Exec("PRAGMA user_version = 5").Error; err != nil {
			return fmt.Errorf("set user_version=5: %w", err)
		}
	}

	if userVersion < 6 {
		v6SQL := `
CREATE TABLE IF NOT EXISTS workspace_sync_routes (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    allowed_destinations TEXT NOT NULL DEFAULT 'lan-direct,github-vault',
    allowed_github_accounts TEXT DEFAULT '',
    allowed_sync_folders TEXT DEFAULT '',
    allow_pro_relay INTEGER DEFAULT 0,
    allow_env_in_handoff INTEGER DEFAULT 0,
    require_fresh_manifest INTEGER DEFAULT 0,
    policy_version INTEGER NOT NULL DEFAULT 1,
    updated_by_user_id TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ws_sync_route_ws ON workspace_sync_routes(workspace_id);

CREATE TABLE IF NOT EXISTS sync_transfer_sessions (
    id TEXT PRIMARY KEY,
    transfer_id TEXT UNIQUE NOT NULL,
    workspace_id TEXT,
    repo_fingerprint TEXT DEFAULT '',
    repo_canonical_path TEXT DEFAULT '',
    snapshot_id TEXT DEFAULT '',
    direction TEXT NOT NULL DEFAULT 'outbound',
    destination_route TEXT DEFAULT '',
    destination_detail TEXT DEFAULT '',
    base_head_sha TEXT DEFAULT '',
    vector_clock_json TEXT DEFAULT '{}',
    cipher_sha256 TEXT DEFAULT '',
    total_bytes INTEGER DEFAULT 0,
    confirmed_bytes INTEGER DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'prepared',
    last_error TEXT DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_sync_tx_ws ON sync_transfer_sessions(workspace_id);
CREATE INDEX IF NOT EXISTS idx_sync_tx_fp ON sync_transfer_sessions(repo_fingerprint);
CREATE INDEX IF NOT EXISTS idx_sync_tx_snap ON sync_transfer_sessions(snapshot_id);
		`
		if err := db.Exec(v6SQL).Error; err != nil {
			return fmt.Errorf("migrate v6 sync governance tables: %w", err)
		}
		if err := db.Exec("PRAGMA user_version = 6").Error; err != nil {
			return fmt.Errorf("set user_version=6: %w", err)
		}
	}

	if userVersion < 7 {
		v7SQL := `
CREATE TABLE IF NOT EXISTS telemetry_events (
    id TEXT PRIMARY KEY,
    event_id TEXT UNIQUE NOT NULL,
    install_id TEXT NOT NULL DEFAULT '',
    app_version TEXT NOT NULL DEFAULT '',
    os TEXT NOT NULL DEFAULT '',
    arch TEXT NOT NULL DEFAULT '',
    surface TEXT NOT NULL DEFAULT 'cli',
    severity TEXT NOT NULL DEFAULT 'error',
    command_or_view TEXT NOT NULL DEFAULT '',
    error_code TEXT NOT NULL DEFAULT '',
    fingerprint TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL,
    stack_trace TEXT DEFAULT '',
    context_json TEXT DEFAULT '{}',
    occurrences INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'open',
    first_seen_at DATETIME NOT NULL,
    last_seen_at DATETIME NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_telemetry_fp ON telemetry_events(fingerprint);
CREATE INDEX IF NOT EXISTS idx_telemetry_surface ON telemetry_events(surface);
CREATE INDEX IF NOT EXISTS idx_telemetry_status ON telemetry_events(status);
CREATE INDEX IF NOT EXISTS idx_telemetry_last_seen ON telemetry_events(last_seen_at);
CREATE TABLE IF NOT EXISTS telemetry_receipts (
    event_id TEXT PRIMARY KEY,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
		`
		if err := db.Exec(v7SQL).Error; err != nil {
			return fmt.Errorf("migrate v7 telemetry_events table: %w", err)
		}
		if err := db.Exec("PRAGMA user_version = 7").Error; err != nil {
			return fmt.Errorf("set user_version=7: %w", err)
		}
	}
	return nil
}
