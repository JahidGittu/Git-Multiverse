package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	WorkspaceKindPersonal     = "personal"
	WorkspaceKindOrganization = "organization"
	WorkspaceKindClient       = "client"

	WorkspaceSyncPaused   = "paused"
	WorkspaceSyncIsolated = "isolated"
	WorkspaceSyncInherit  = "inherit"

	MembershipStatusInvited   = "invited"
	MembershipStatusActive    = "active"
	MembershipStatusSuspended = "suspended"
	MembershipStatusExpired   = "expired"
	MembershipStatusRevoked   = "revoked"

	WorkspaceRoleOwner    = "owner"
	WorkspaceRoleHead     = "head"
	WorkspaceRoleAdmin    = "admin"
	WorkspaceRoleMember   = "member"
	WorkspaceRoleGuest    = "guest"
	WorkspaceRoleReviewer = "reviewer"
)

// Workspace represents a canonical isolation boundary (Personal, Organization, or Client).
// In the UI this may be presented as a Circle; backend policies always anchor to Workspace.
type Workspace struct {
	ID                 uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	OwnerUserID        uuid.UUID  `json:"owner_user_id" gorm:"type:uuid;not null;index"`
	Name               string     `json:"name" gorm:"size:255;not null"`
	Slug               string     `json:"slug" gorm:"size:255;not null;uniqueIndex:idx_workspaces_user_slug"`
	Kind               string     `json:"kind" gorm:"size:50;not null;default:'personal'"`
	RootPath           string     `json:"root_path" gorm:"size:1024;default:''"`
	DefaultAccountID   *uuid.UUID `json:"default_account_id" gorm:"type:uuid"`
	DefaultAccountName string     `json:"default_account_name" gorm:"size:255;default:''"`
	SyncPolicyHint     string     `json:"sync_policy_hint" gorm:"size:50;not null;default:'paused'"`
	IsDefaultPersonal  bool       `json:"is_default_personal" gorm:"default:false"`
	IsActive           bool       `json:"is_active" gorm:"default:true"`
	CreatedAt          time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt          time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (w *Workspace) BeforeCreate(_ *gorm.DB) error {
	if w.ID == uuid.Nil {
		w.ID = uuid.New()
	}
	return nil
}

func (Workspace) TableName() string {
	return "workspaces"
}

// WorkspaceMembership captures scoped role and lifecycle status for a principal inside a Workspace.
type WorkspaceMembership struct {
	ID          uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	UserID      uuid.UUID  `json:"user_id" gorm:"type:uuid;not null;index"`
	Role        string     `json:"role" gorm:"size:50;not null;default:'member'"`
	Status      string     `json:"status" gorm:"size:50;not null;default:'active'"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt   time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (wm *WorkspaceMembership) BeforeCreate(_ *gorm.DB) error {
	if wm.ID == uuid.Nil {
		wm.ID = uuid.New()
	}
	return nil
}

func (WorkspaceMembership) TableName() string {
	return "workspace_memberships"
}

// WorkspaceRepoBinding binds a canonical local repository or linked worktree to a Workspace and Account.
type WorkspaceRepoBinding struct {
	ID                uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID       uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	UserID            uuid.UUID  `json:"user_id" gorm:"type:uuid;not null;index"`
	RepoCanonicalPath string     `json:"repo_canonical_path" gorm:"size:1024;not null"`
	GitCommonDir      string     `json:"git_common_dir" gorm:"size:1024;default:''"`
	AccountID         *uuid.UUID `json:"account_id" gorm:"type:uuid"`
	AccountName       string     `json:"account_name" gorm:"size:255;default:''"`
	ProjectID         *uuid.UUID `json:"project_id,omitempty" gorm:"type:uuid"`
	IsExternal        bool       `json:"is_external" gorm:"default:false"`
	CreatedAt         time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt         time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (wb *WorkspaceRepoBinding) BeforeCreate(_ *gorm.DB) error {
	if wb.ID == uuid.Nil {
		wb.ID = uuid.New()
	}
	return nil
}

func (WorkspaceRepoBinding) TableName() string {
	return "workspace_repo_bindings"
}

// WorkspaceSummary presents a user's workspace alongside their scoped role and bound repository count.
type WorkspaceSummary struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Slug               string `json:"slug"`
	Kind               string `json:"kind"`
	RootPath           string `json:"rootPath,omitempty"`
	DefaultAccountName string `json:"defaultAccountName,omitempty"`
	SyncPolicyHint     string `json:"syncPolicyHint"`
	IsDefaultPersonal  bool   `json:"isDefaultPersonal"`
	Role               string `json:"role"`
	MembershipStatus   string `json:"membershipStatus"`
	BoundRepoCount     int    `json:"boundRepoCount"`
}
