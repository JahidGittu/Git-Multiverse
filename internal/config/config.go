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

// NewConfig creates a new Config instance
func NewConfig() *Config {
	return &Config{
		Database: DatabaseConfig{
			Driver: getEnv("DB_DRIVER", "sqlite"),
			DSN:    getEnv("DB_DSN", getDefaultDBPath()),
			Debug:  getEnvBool("DB_DEBUG", false),
		},
		Server: ServerConfig{
			Port: getEnvInt("SERVER_PORT", 8080),
			Host: getEnv("SERVER_HOST", "localhost"),
			Mode: getEnv("SERVER_MODE", "development"),
		},
		Security: SecurityConfig{
			JWTSecret: getJWTSecret(),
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

// getJWTSecret gets the JWT secret from environment or generates a secure one
func getJWTSecret() string {
	secret := getEnv("JWT_SECRET", "")
	if secret != "" {
		return secret
	}

	// Generate a secure random secret if not provided
	// In production, this should be set via environment variable
	homeDir, err := os.UserHomeDir()
	if err != nil {
		log.Println("Warning: Could not get home directory, using fallback JWT secret")
		return "gitmultiverse-dev-secret-do-not-use-in-production"
	}

	// Store generated secret in config file for persistence
	secretPath := filepath.Join(homeDir, ".config", "gitmultiverse", ".jwt_secret")

	// Try to read existing secret
	if data, err := os.ReadFile(secretPath); err == nil && len(data) > 0 {
		return string(data)
	}

	// Generate unbiased 256-bit (64 hex chars) cryptographic secret.
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		log.Println("Warning: Could not generate secure random, using fallback")
		return "gitmultiverse-dev-secret-do-not-use-in-production"
	}
	secret = hex.EncodeToString(rawBytes)

	// Save secret for persistence
	if err := os.MkdirAll(filepath.Dir(secretPath), 0700); err == nil {
		if err := os.WriteFile(secretPath, []byte(secret), 0600); err != nil {
			log.Println("Warning: Could not save JWT secret to file")
		}
	}

	return secret
}

// getDefaultDBPath returns the default database path for SQLite
func getDefaultDBPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		log.Printf("Error getting home directory: %v, using temp", err)
		homeDir = os.TempDir()
	}
	dbDir := filepath.Join(homeDir, ".config", "gitmultiverse")
	if err := os.MkdirAll(dbDir, 0700); err != nil {
		log.Printf("Error creating database directory: %v, using temp", err)
		dbDir = filepath.Join(os.TempDir(), "gitmultiverse")
		_ = os.MkdirAll(dbDir, 0700)
	}
	return filepath.Join(dbDir, "gitmultiverse.db")
}

// InitializeDB initializes the database connection
func InitializeDB(cfg *Config) (*gorm.DB, error) {
	var dialector gorm.Dialector

	switch cfg.Database.Driver {
	case "sqlite":
		dialector = sqlite.Open(cfg.Database.DSN)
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

	// Configure SQLite pragmas and create tables if they don't exist
	if cfg.Database.Driver == "sqlite" {
		_ = db.Exec("PRAGMA busy_timeout = 5000").Error
		if !strings.Contains(cfg.Database.DSN, ":memory:") {
			_ = db.Exec("PRAGMA journal_mode = WAL").Error
		}
		_ = db.Exec("PRAGMA foreign_keys = ON").Error
		if err := createSQLiteTables(db); err != nil {
			return nil, fmt.Errorf("failed to create tables: %w", err)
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
	`
	if err := db.Exec(sql).Error; err != nil {
		return err
	}
	// Add gpg_key_id and display_name to existing accounts tables (idempotent)
	for _, col := range []string{"gpg_key_id", "display_name"} {
		var exists int
		if db.Raw("SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name=?", col).Scan(&exists).Error == nil && exists == 0 {
			_ = db.Exec(fmt.Sprintf("ALTER TABLE accounts ADD COLUMN %s TEXT DEFAULT ''", col)).Error
		}
	}
	// Ensure passphrase_encrypted exists on pre-existing ssh_keys tables (idempotent)
	{
		var exists int
		if db.Raw("SELECT COUNT(*) FROM pragma_table_info('ssh_keys') WHERE name='passphrase_encrypted'").Scan(&exists).Error == nil && exists == 0 {
			_ = db.Exec("ALTER TABLE ssh_keys ADD COLUMN passphrase_encrypted INTEGER DEFAULT 0").Error
		}
	}
	return nil
}
