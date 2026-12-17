package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Canonical Stage 2 RBAC / ReBAC / ABAC Permission & Policy Vocabulary (ARCHITECTURE_SPEC_V1 Sec. 7.1).
const (
	PermWorkspaceRead           = "workspace.read"
	PermWorkspaceSettingsManage = "workspace.settings.manage"
	PermWorkspaceMemberInvite   = "workspace.member.invite"
	PermTeamRead                = "team.read"
	PermTeamMemberManage        = "team.member.manage"
	PermProjectRead             = "project.read"
	PermProjectManage           = "project.manage"
	PermProjectShare            = "project.share"
	PermRepoRead                = "repository.read"
	PermRepoPush                = "repository.push"
	PermRepoAdmin               = "repository.admin"
	PermVaultMetadataRead       = "vault.metadata.read"
	PermVaultSecretDecrypt      = "vault.secret.decrypt"
	PermVaultSecretRotate       = "vault.secret.rotate"
	PermVaultAccessApprove      = "vault.access.approve"
	PermDeviceEnroll            = "device.enroll"
	PermDeviceRevoke            = "device.revoke"
	PermPolicyRead              = "policy.read"
	PermPolicyManage            = "policy.manage"

	// Canonical scoped RoleDefinitions (admin roles NEVER imply vault.secret.decrypt).
	RoleDefWorkspaceOwner    = "workspace.owner"
	RoleDefWorkspaceAdmin    = "workspace.admin"
	RoleDefWorkspaceMember   = "workspace.member"
	RoleDefWorkspaceViewer   = "workspace.viewer"
	RoleDefTeamLead          = "team.lead"
	RoleDefProjectMaintainer = "project.maintainer"
	RoleDefVaultSecretReader = "vault.secret_reader"
	RoleDefVaultAdmin        = "vault.admin"
	RoleDefPolicyAdmin       = "policy.admin"

	AuthzEffectAllow = "allow"
	AuthzEffectDeny  = "deny"

	ScopeTypeWorkspace  = "workspace"
	ScopeTypeTeam       = "team"
	ScopeTypeProject    = "project"
	ScopeTypeRepository = "repository"
	ScopeTypeVault      = "vault"

	SubjectTypeUser      = "user"
	SubjectTypeTeam      = "team"
	SubjectTypeWorkspace = "workspace"

	EnvTierDevelopment = "development"
	EnvTierStaging     = "staging"
	EnvTierProduction  = "production"

	SignerRoleRoot       = "root"
	SignerRoleGovernance = "governance"
	SignerRoleRecovery   = "recovery"
)

// WorkspaceTeam represents a named functional group scoped strictly inside one Organization/Client Workspace.
type WorkspaceTeam struct {
	ID              uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID     uuid.UUID `json:"workspace_id" gorm:"type:uuid;not null;uniqueIndex:idx_ws_team_slug"`
	Name            string    `json:"name" gorm:"size:255;not null"`
	Slug            string    `json:"slug" gorm:"size:255;not null;uniqueIndex:idx_ws_team_slug"`
	Description     string    `json:"description" gorm:"type:text;default:''"`
	CreatedByUserID uuid.UUID `json:"created_by_user_id" gorm:"type:uuid;not null"`
	IsActive        bool      `json:"is_active" gorm:"default:true"`
	CreatedAt       time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt       time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

func (wt *WorkspaceTeam) BeforeCreate(_ *gorm.DB) error {
	if wt.ID == uuid.Nil {
		wt.ID = uuid.New()
	}
	return nil
}

func (WorkspaceTeam) TableName() string {
	return "workspace_teams"
}

// WorkspaceTeamMember binds a platform user to a WorkspaceTeam with independent role and lifecycle status.
type WorkspaceTeamMember struct {
	ID          uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	TeamID      uuid.UUID  `json:"team_id" gorm:"type:uuid;not null;uniqueIndex:idx_ws_team_member_pair"`
	WorkspaceID uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	UserID      uuid.UUID  `json:"user_id" gorm:"type:uuid;not null;uniqueIndex:idx_ws_team_member_pair"`
	Role        string     `json:"role" gorm:"size:64;not null;default:'member'"`
	Status      string     `json:"status" gorm:"size:50;not null;default:'active'"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt   time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (wtm *WorkspaceTeamMember) BeforeCreate(_ *gorm.DB) error {
	if wtm.ID == uuid.Nil {
		wtm.ID = uuid.New()
	}
	return nil
}

func (WorkspaceTeamMember) TableName() string {
	return "workspace_team_members"
}

// WorkspaceProject represents an owned unit within a Workspace that may collaborate across teams and external grants.
type WorkspaceProject struct {
	ID              uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID     uuid.UUID `json:"workspace_id" gorm:"type:uuid;not null;uniqueIndex:idx_ws_project_slug"`
	Name            string    `json:"name" gorm:"size:255;not null"`
	Slug            string    `json:"slug" gorm:"size:255;not null;uniqueIndex:idx_ws_project_slug"`
	Description     string    `json:"description" gorm:"type:text;default:''"`
	EnvironmentTier string    `json:"environment_tier" gorm:"size:50;not null;default:'development'"`
	IsActive        bool      `json:"is_active" gorm:"default:true"`
	CreatedAt       time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt       time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

func (wp *WorkspaceProject) BeforeCreate(_ *gorm.DB) error {
	if wp.ID == uuid.Nil {
		wp.ID = uuid.New()
	}
	return nil
}

func (WorkspaceProject) TableName() string {
	return "workspace_projects"
}

// ProjectGrant encodes explicit cross-workspace, team, or direct-user access to a single Project without org-wide discovery.
type ProjectGrant struct {
	ID              uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	ProjectID       uuid.UUID  `json:"project_id" gorm:"type:uuid;not null;index"`
	WorkspaceID     uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	SubjectType     string     `json:"subject_type" gorm:"size:50;not null"` // user | team | workspace
	SubjectID       uuid.UUID  `json:"subject_id" gorm:"type:uuid;not null;index"`
	SubjectLabel    string     `json:"subject_label" gorm:"size:255;default:''"`
	Permissions     string     `json:"permissions" gorm:"type:text;not null"` // CSV of Perm* constants
	GrantedByUserID uuid.UUID  `json:"granted_by_user_id" gorm:"type:uuid;not null"`
	Status          string     `json:"status" gorm:"size:50;not null;default:'active'"`
	ExpiresAt       *time.Time `json:"expires_at"`
	CreatedAt       time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt       time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (pg *ProjectGrant) BeforeCreate(_ *gorm.DB) error {
	if pg.ID == uuid.Nil {
		pg.ID = uuid.New()
	}
	return nil
}

func (ProjectGrant) TableName() string {
	return "project_grants"
}

// RoleBinding binds (Subject, Role, Effect) to an explicit ScopeType + ScopeID inside a Workspace.
type RoleBinding struct {
	ID            uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID   uuid.UUID  `json:"workspace_id" gorm:"type:uuid;not null;index"`
	SubjectType   string     `json:"subject_type" gorm:"size:50;not null"` // user | team
	SubjectID     uuid.UUID  `json:"subject_id" gorm:"type:uuid;not null;index"`
	SubjectLabel  string     `json:"subject_label" gorm:"size:255;default:''"`
	Role          string     `json:"role" gorm:"size:100;not null"`
	Effect        string     `json:"effect" gorm:"size:16;not null;default:'allow'"` // allow | deny
	ScopeType     string     `json:"scope_type" gorm:"size:50;not null"`             // workspace | team | project | repository | vault
	ScopeID       string     `json:"scope_id" gorm:"size:255;not null"`
	GrantorUserID uuid.UUID  `json:"grantor_user_id" gorm:"type:uuid;not null"`
	Status        string     `json:"status" gorm:"size:50;not null;default:'active'"`
	ExpiresAt     *time.Time `json:"expires_at"`
	CreatedAt     time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt     time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (rb *RoleBinding) BeforeCreate(_ *gorm.DB) error {
	if rb.ID == uuid.Nil {
		rb.ID = uuid.New()
	}
	return nil
}

func (RoleBinding) TableName() string {
	return "role_bindings"
}

// WorkspaceSignerKey tracks Ed25519 governance/root/recovery public keys for signed workspace manifests (ADR-007).
// Private key material is NEVER persisted in this table; it resides sealed under the OS device master key.
type WorkspaceSignerKey struct {
	ID           uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID  uuid.UUID `json:"workspace_id" gorm:"type:uuid;not null;index"`
	UserID       uuid.UUID `json:"user_id" gorm:"type:uuid;not null;index"`
	KeyID        string    `json:"key_id" gorm:"size:128;not null;uniqueIndex:idx_ws_signer_keyid"`
	Label        string    `json:"label" gorm:"size:255;not null"`
	Role         string    `json:"role" gorm:"size:32;not null;default:'governance'"` // root | governance | recovery
	PublicKeyHex string    `json:"public_key_hex" gorm:"size:128;not null"`
	IsRevoked    bool      `json:"is_revoked" gorm:"default:false"`
	CreatedAt    time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt    time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

func (wsk *WorkspaceSignerKey) BeforeCreate(_ *gorm.DB) error {
	if wsk.ID == uuid.Nil {
		wsk.ID = uuid.New()
	}
	return nil
}

func (WorkspaceSignerKey) TableName() string {
	return "workspace_signer_keys"
}

// SignedManifestRecord persists the verified manifest chain state for rollback/freeze protection (ADR-007).
type SignedManifestRecord struct {
	ID           uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID  uuid.UUID `json:"workspace_id" gorm:"type:uuid;not null;uniqueIndex:idx_ws_manifest_seq"`
	Sequence     uint64    `json:"sequence" gorm:"not null;uniqueIndex:idx_ws_manifest_seq"`
	PrevHash     string    `json:"prev_hash" gorm:"size:128;default:''"`
	PayloadHash  string    `json:"payload_hash" gorm:"size:128;not null"`
	Threshold    int       `json:"threshold" gorm:"not null;default:1"`
	IssuedAt     time.Time `json:"issued_at" gorm:"not null"`
	ExpiresAt    time.Time `json:"expires_at" gorm:"not null"`
	ManifestJSON string    `json:"manifest_json" gorm:"type:text;not null"`
	IsTrusted    bool      `json:"is_trusted" gorm:"default:true"`
	CreatedAt    time.Time `json:"created_at" gorm:"autoCreateTime"`
}

func (smr *SignedManifestRecord) BeforeCreate(_ *gorm.DB) error {
	if smr.ID == uuid.Nil {
		smr.ID = uuid.New()
	}
	return nil
}

func (SignedManifestRecord) TableName() string {
	return "signed_manifest_versions"
}
