package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	VaultDevicePending = "pending"
	VaultDeviceTrusted = "trusted"
	VaultDeviceRevoked = "revoked"

	AccessReqPending   = "pending"
	AccessReqApproved  = "approved"
	AccessReqDenied    = "denied"
	AccessReqCancelled = "cancelled"

	AccessLeaseActive  = "active"
	AccessLeaseExpired = "expired"
	AccessLeaseRevoked = "revoked"
)

// EnrolledVaultDevice tracks workspace-enrolled PQ/hybrid device encryption keys strictly separated
// from Git SSH authentication identities (ARCHITECTURE_SPEC_V1 Sec. 9.4).
type EnrolledVaultDevice struct {
	ID                  uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID         uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index;uniqueIndex:idx_enrolled_ws_dev"`
	UserID              uuid.UUID  `json:"user_id" gorm:"type:uuid;not null;index"`
	DeviceID            string     `json:"device_id" gorm:"size:128;not null;uniqueIndex:idx_enrolled_ws_dev"`
	DeviceName          string     `json:"device_name" gorm:"size:255;not null"`
	SubjectLabel        string     `json:"subject_label" gorm:"size:255;default:''"`
	EncryptionRecipient string     `json:"encryption_recipient" gorm:"size:512;not null"`
	KeyEpoch            int        `json:"key_epoch" gorm:"not null;default:1"`
	Status              string     `json:"status" gorm:"size:32;not null;default:'pending'"` // pending | trusted | revoked
	EnrolledByUserID    uuid.UUID  `json:"enrolled_by_user_id" gorm:"type:uuid;not null"`
	ApprovedAt          *time.Time `json:"approved_at"`
	RevokedAt           *time.Time `json:"revoked_at"`
	CreatedAt           time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt           time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (e *EnrolledVaultDevice) BeforeCreate(_ *gorm.DB) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	return nil
}

func (EnrolledVaultDevice) TableName() string {
	return "enrolled_vault_devices"
}

// WorkspaceVaultRecord indexes tracked .env.gitm v3 vault objects alongside version, epoch, and offboarding rotation state.
type WorkspaceVaultRecord struct {
	ID                      uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	VaultID                 string     `json:"vault_id" gorm:"size:128;not null;uniqueIndex"`
	WorkspaceID             uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	ProjectID               *uuid.UUID `json:"project_id" gorm:"type:uuid;index"`
	RepoCanonicalPath       string     `json:"repo_canonical_path" gorm:"size:1024;not null;uniqueIndex:idx_ws_vault_file"`
	VaultFileName           string     `json:"vault_file_name" gorm:"size:255;not null;uniqueIndex:idx_ws_vault_file"`
	EnvironmentID           string     `json:"environment_id" gorm:"size:64;not null;default:'development'"`
	Classification          string     `json:"classification" gorm:"size:64;not null;default:'development'"`
	PolicyVersion           int        `json:"policy_version" gorm:"not null;default:1"`
	SecretVersion           uint64     `json:"secret_version" gorm:"not null;default:1"`
	KeyEpoch                int        `json:"key_epoch" gorm:"not null;default:1"`
	OffboardingRotateNeeded bool       `json:"offboarding_rotate_needed" gorm:"default:false"`
	LastRotatedAt           *time.Time `json:"last_rotated_at"`
	CreatedAt               time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt               time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (w *WorkspaceVaultRecord) BeforeCreate(_ *gorm.DB) error {
	if w.ID == uuid.Nil {
		w.ID = uuid.New()
	}
	return nil
}

func (WorkspaceVaultRecord) TableName() string {
	return "workspace_vaults"
}

// VaultAccessRequest requests time-limited break-glass access to a protected Vault / Tier (Sec. 4.3).
type VaultAccessRequest struct {
	ID              uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID     uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	ProjectID       *uuid.UUID `json:"project_id" gorm:"type:uuid"`
	VaultID         string     `json:"vault_id" gorm:"size:128;not null;default:'*'"`
	EnvironmentTier string     `json:"environment_tier" gorm:"size:64;not null;default:'production'"`
	RequesterUserID uuid.UUID  `json:"requester_user_id" gorm:"type:uuid;not null;index"`
	RequesterLabel  string     `json:"requester_label" gorm:"size:255;default:''"`
	Permission      string     `json:"permission" gorm:"size:100;not null;default:'vault.secret.decrypt'"`
	DurationMinutes int        `json:"duration_minutes" gorm:"not null;default:60"`
	Reason          string     `json:"reason" gorm:"type:text;default:''"`
	Status          string     `json:"status" gorm:"size:32;not null;default:'pending'"` // pending | approved | denied | cancelled
	ReviewerUserID  *uuid.UUID `json:"reviewer_user_id" gorm:"type:uuid"`
	ReviewNote      string     `json:"review_note" gorm:"type:text;default:''"`
	ReviewedAt      *time.Time `json:"reviewed_at"`
	CreatedAt       time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt       time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (r *VaultAccessRequest) BeforeCreate(_ *gorm.DB) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	return nil
}

func (VaultAccessRequest) TableName() string {
	return "vault_access_requests"
}

// VaultAccessLease grants time-bounded, explicitly revocable break-glass authorization (ADR-008).
type VaultAccessLease struct {
	ID              uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	RequestID       *uuid.UUID `json:"request_id" gorm:"type:uuid"`
	WorkspaceID     uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	ProjectID       *uuid.UUID `json:"project_id" gorm:"type:uuid"`
	VaultID         string     `json:"vault_id" gorm:"size:128;not null;default:'*'"`
	EnvironmentTier string     `json:"environment_tier" gorm:"size:64;not null;default:'production'"`
	GranteeUserID   uuid.UUID  `json:"grantee_user_id" gorm:"type:uuid;not null;index"`
	GranteeLabel    string     `json:"grantee_label" gorm:"size:255;default:''"`
	Permission      string     `json:"permission" gorm:"size:100;not null;default:'vault.secret.decrypt'"`
	IssuedByUserID  uuid.UUID  `json:"issued_by_user_id" gorm:"type:uuid;not null"`
	ExpiresAt       time.Time  `json:"expires_at" gorm:"not null;index"`
	RevokedAt       *time.Time `json:"revoked_at"`
	RevokedByUserID *uuid.UUID `json:"revoked_by_user_id" gorm:"type:uuid"`
	Status          string     `json:"status" gorm:"size:32;not null;default:'active'"` // active | expired | revoked
	Reason          string     `json:"reason" gorm:"type:text;default:''"`
	CreatedAt       time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt       time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (l *VaultAccessLease) BeforeCreate(_ *gorm.DB) error {
	if l.ID == uuid.Nil {
		l.ID = uuid.New()
	}
	return nil
}

func (VaultAccessLease) TableName() string {
	return "vault_access_leases"
}
