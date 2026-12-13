package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Account represents a Git account (GitHub, GitLab, etc.)
type Account struct {
	ID          uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	UserID      uuid.UUID  `json:"user_id" gorm:"type:uuid;not null"`
	Name        string     `json:"name" gorm:"size:255;not null"`
	DisplayName string     `json:"display_name" gorm:"size:255;default:''"`
	Email       string     `json:"email" gorm:"size:255;not null"`
	Username    string     `json:"username" gorm:"size:255;not null"`
	Provider    string     `json:"provider" gorm:"size:50;default:'github'"`
	AccountType string     `json:"account_type" gorm:"size:50;default:'personal'"`
	SSHKeyID    *uuid.UUID `json:"ssh_key_id" gorm:"type:uuid"`
	GPGKeyID    string     `json:"gpg_key_id" gorm:"size:255"`
	IsActive    bool       `json:"is_active" gorm:"default:true"`
	IsDefault   bool       `json:"is_default" gorm:"default:false"`
	Settings    MapJSON    `json:"settings" gorm:"type:jsonb;default:'{}'"`
	LastUsed    *time.Time `json:"last_used"`
	CreatedAt   time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt   time.Time  `json:"updated_at" gorm:"autoUpdateTime"`

	// Relations
	User     User      `json:"user,omitempty" gorm:"foreignKey:UserID"`
	SSHKey   *SSHKey   `json:"ssh_key,omitempty" gorm:"foreignKey:SSHKeyID"`
	Patterns []Pattern `json:"patterns,omitempty" gorm:"foreignKey:AccountID"`
}

// BeforeCreate ensures a UUID is always assigned for SQLite compatibility.
func (a *Account) BeforeCreate(_ *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// AuthorName returns the Git commit author name (DisplayName -> Username -> Name).
func (a *Account) AuthorName() string {
	if a.DisplayName != "" {
		return a.DisplayName
	}
	if a.Settings != nil {
		if dn, ok := a.Settings["displayName"].(string); ok && dn != "" {
			return dn
		}
	}
	if a.Username != "" {
		return a.Username
	}
	return a.Name
}

func (Account) TableName() string {
	return "accounts"
}

// Provider types
const (
	ProviderGitHub   = "github"
	ProviderGitLab   = "gitlab"
	ProviderBitbucket = "bitbucket"
	ProviderGitea    = "gitea"
	ProviderCustom   = "custom"
)

// AccountType types
const (
	AccountTypePersonal = "personal"
	AccountTypeWork    = "work"
	AccountTypeShared  = "shared"
)

// CreateAccountInput represents input for creating a new account
type CreateAccountInput struct {
	Name        string  `json:"name" binding:"required"`
	DisplayName string  `json:"display_name"`
	Email       string  `json:"email" binding:"required,email"`
	Username    string  `json:"username" binding:"required"`
	Provider    string  `json:"provider" binding:"required"`
	AccountType string  `json:"account_type"`
	SSHKeyID    *string `json:"ssh_key_id"`
	GPGKeyID    string  `json:"gpg_key_id"`
	IsDefault   bool    `json:"is_default"`
	Settings    MapJSON `json:"settings"`
}

// UpdateAccountInput represents input for updating an account
type UpdateAccountInput struct {
	Name        *string `json:"name"`
	DisplayName *string `json:"display_name"`
	Email       *string `json:"email"`
	Username    *string `json:"username"`
	Provider    *string `json:"provider"`
	AccountType *string `json:"account_type"`
	SSHKeyID    *string `json:"ssh_key_id"`
	GPGKeyID    *string `json:"gpg_key_id"`
	IsDefault   *bool   `json:"is_default"`
	Settings    MapJSON `json:"settings"`
}

// AccountResponse represents the API response for an account
type AccountResponse struct {
	ID          uuid.UUID  `json:"id"`
	UserID      uuid.UUID  `json:"user_id"`
	Name        string     `json:"name"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	Username    string     `json:"username"`
	Provider    string     `json:"provider"`
	AccountType string     `json:"account_type"`
	SSHKeyID    *uuid.UUID `json:"ssh_key_id"`
	SSHReady    bool       `json:"ssh_ready"`
	SSHKeyName  string     `json:"ssh_key_name,omitempty"`
	AuthSummary string     `json:"auth_summary,omitempty"`
	GPGKeyID    string     `json:"gpg_key_id"`
	IsDefault   bool       `json:"is_default"`
	HasToken    bool       `json:"has_token"`
	Settings    MapJSON    `json:"settings"`
	LastUsed    *time.Time `json:"last_used"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// ToResponse converts an Account to AccountResponse
func (a *Account) ToResponse() AccountResponse {
	return AccountResponse{
		ID:          a.ID,
		UserID:      a.UserID,
		Name:        a.Name,
		DisplayName: a.AuthorName(),
		Email:       a.Email,
		Username:    a.Username,
		Provider:    a.Provider,
		AccountType: a.AccountType,
		SSHKeyID:    a.SSHKeyID,
		GPGKeyID:    a.GPGKeyID,
		IsDefault:   a.IsDefault,
		Settings:    a.Settings,
		LastUsed:    a.LastUsed,
		CreatedAt:   a.CreatedAt,
		UpdatedAt:   a.UpdatedAt,
	}
}
