package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	SyncRouteLANDirect   = "lan-direct"
	SyncRouteGitHubVault = "github-vault"
	SyncRouteSyncFolder  = "sync-folder"
	SyncRouteProRelay    = "pro-relay"

	TransferDirOutbound = "outbound"
	TransferDirInbound  = "inbound"

	TransferStatusPrepared     = "prepared"
	TransferStatusTransferring = "transferring"
	TransferStatusCompleted    = "completed"
	TransferStatusConflicted   = "conflicted"
	TransferStatusBlocked      = "blocked"
	TransferStatusAborted      = "aborted"

	ShelfConflictAbortSafe = "abort-safe"
	ShelfConflictKeepBoth  = "keep-both"
	ShelfConflictOverwrite = "overwrite-checkpoint"
)

// WorkspaceSyncRoute defines per-workspace mandatory destination allowlists,
// offline manifest freshness requirements, and environment handoff controls (Spec Sec. 10).
type WorkspaceSyncRoute struct {
	ID                    uuid.UUID `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID           uuid.UUID `json:"workspace_id" gorm:"column:workspace_id;type:uuid;not null;uniqueIndex:idx_ws_sync_route_ws"`
	AllowedDestinations   string    `json:"allowed_destinations" gorm:"column:allowed_destinations;size:512;not null;default:'lan-direct,github-vault'"`
	AllowedGitHubAccounts string    `json:"allowed_github_accounts" gorm:"column:allowed_github_accounts;size:1024;default:''"`
	AllowedSyncFolders    string    `json:"allowed_sync_folders" gorm:"column:allowed_sync_folders;type:text;default:''"`
	AllowProRelay         bool      `json:"allow_pro_relay" gorm:"column:allow_pro_relay;default:false"`
	AllowEnvInHandoff     bool      `json:"allow_env_in_handoff" gorm:"column:allow_env_in_handoff;default:false"`
	RequireFreshManifest  bool      `json:"require_fresh_manifest" gorm:"column:require_fresh_manifest;default:false"`
	PolicyVersion         int       `json:"policy_version" gorm:"column:policy_version;not null;default:1"`
	UpdatedByUserID       uuid.UUID `json:"updated_by_user_id" gorm:"column:updated_by_user_id;type:uuid;not null"`
	CreatedAt             time.Time `json:"created_at" gorm:"column:created_at;autoCreateTime"`
	UpdatedAt             time.Time `json:"updated_at" gorm:"column:updated_at;autoUpdateTime"`
}

func (r *WorkspaceSyncRoute) BeforeCreate(_ *gorm.DB) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	return nil
}

func (WorkspaceSyncRoute) TableName() string {
	return "workspace_sync_routes"
}

// SyncTransferSession records resumable encrypted snapshot transfer progress, base revision,
// causal vector clock, and conflict/resume status without overwriting local work.
type SyncTransferSession struct {
	ID                uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	TransferID        string     `json:"transfer_id" gorm:"size:64;not null;uniqueIndex"`
	WorkspaceID       *uuid.UUID `json:"workspace_id" gorm:"type:uuid;index"`
	RepoFingerprint   string     `json:"repo_fingerprint" gorm:"size:128;index"`
	RepoCanonicalPath string     `json:"repo_canonical_path" gorm:"size:1024;index"`
	SnapshotID        string     `json:"snapshot_id" gorm:"size:64;index"`
	Direction         string     `json:"direction" gorm:"size:24;not null;default:'outbound'"`
	DestinationRoute  string     `json:"destination_route" gorm:"size:64;not null;default:''"`
	DestinationDetail string     `json:"destination_detail" gorm:"size:512;default:''"`
	BaseHeadSHA       string     `json:"base_head_sha" gorm:"size:64;default:''"`
	VectorClockJSON   string     `json:"vector_clock_json" gorm:"type:text;default:'{}'"`
	CipherSHA256      string     `json:"cipher_sha256" gorm:"size:64;default:''"`
	TotalBytes        int64      `json:"total_bytes" gorm:"default:0"`
	ConfirmedBytes    int64      `json:"confirmed_bytes" gorm:"default:0"`
	Status            string     `json:"status" gorm:"size:32;not null;default:'prepared'"`
	LastError         string     `json:"last_error" gorm:"size:512;default:''"`
	CreatedAt         time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt         time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (s *SyncTransferSession) BeforeCreate(_ *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}

func (SyncTransferSession) TableName() string {
	return "sync_transfer_sessions"
}
