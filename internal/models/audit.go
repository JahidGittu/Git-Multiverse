package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuditLog represents an audit log entry
type AuditLog struct {
	ID            uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	UserID        *uuid.UUID `json:"user_id" gorm:"type:uuid"`
	TeamID        *uuid.UUID `json:"team_id" gorm:"type:uuid"`
	Action        string     `json:"action" gorm:"size:100;not null"`
	ResourceType  string     `json:"resource_type" gorm:"size:100;not null"`
	ResourceID    *uuid.UUID `json:"resource_id" gorm:"type:uuid"`
	OldValue      MapJSON    `json:"old_value" gorm:"type:jsonb"`
	NewValue      MapJSON    `json:"new_value" gorm:"type:jsonb"`
	IPAddress     *string    `json:"ip_address" gorm:"type:inet"`
	UserAgent     *string    `json:"user_agent" gorm:"type:text"`
	Status        string     `json:"status" gorm:"size:50;default:'success'"`
	CreatedAt     time.Time  `json:"created_at" gorm:"autoCreateTime"`

	// Relations
	User *User `json:"user,omitempty" gorm:"foreignKey:UserID"`
	Team *Team `json:"team,omitempty" gorm:"foreignKey:TeamID"`
}

func (AuditLog) TableName() string {
	return "audit_logs"
}

// BeforeCreate ensures a UUID is always assigned for SQLite compatibility.
func (a *AuditLog) BeforeCreate(_ *gorm.DB) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return nil
}

// AuditAction constants
const (
	ActionUserCreated     = "user.created"
	ActionUserUpdated     = "user.updated"
	ActionUserDeleted     = "user.deleted"
	ActionUserLogin       = "user.login"
	ActionUserLogout      = "user.logout"
	
	ActionAccountCreated  = "account.created"
	ActionAccountUpdated  = "account.updated"
	ActionAccountDeleted  = "account.deleted"
	ActionAccountUsed     = "account.used"
	
	ActionSSHKeyCreated   = "ssh_key.created"
	ActionSSHKeyDeleted   = "ssh_key.deleted"
	ActionSSHKeyUsed      = "ssh_key.used"
	
	ActionPatternCreated  = "pattern.created"
	ActionPatternUpdated  = "pattern.updated"
	ActionPatternDeleted  = "pattern.deleted"
	
	ActionTeamCreated     = "team.created"
	ActionTeamUpdated     = "team.updated"
	ActionTeamDeleted     = "team.deleted"
	ActionTeamMemberAdded = "team.member_added"
	ActionTeamMemberRemoved = "team.member_removed"
	ActionTeamInvited     = "team.invited"
	
	ActionClonePerformed  = "clone.performed"
	ActionCloneDetected  = "clone.detected"
)

// CloneHistory represents a clone operation history
type CloneHistory struct {
	ID                uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	UserID            uuid.UUID  `json:"user_id" gorm:"type:uuid;not null"`
	AccountID         *uuid.UUID `json:"account_id" gorm:"type:uuid"`
	URL               string     `json:"url" gorm:"type:text;not null"`
	RepositoryName    *string    `json:"repository_name" gorm:"size:255"`
	Provider          *string    `json:"provider" gorm:"size:50"`
	DetectedPatternID *uuid.UUID `json:"detected_pattern_id" gorm:"type:uuid"`
	ConfidenceScore   *float64   `json:"confidence_score"`
	LocalPath         *string    `json:"local_path" gorm:"type:text"`
	CreatedAt         time.Time  `json:"created_at" gorm:"autoCreateTime"`

	// Relations
	User    User     `json:"user,omitempty" gorm:"foreignKey:UserID"`
	Account *Account `json:"account,omitempty" gorm:"foreignKey:AccountID"`
	Pattern *Pattern `json:"pattern,omitempty" gorm:"foreignKey:DetectedPatternID"`
}

func (CloneHistory) TableName() string {
	return "clone_history"
}

// BeforeCreate ensures a UUID is always assigned for SQLite compatibility.
func (c *CloneHistory) BeforeCreate(_ *gorm.DB) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return nil
}

// CreateAuditLogInput represents input for creating an audit log
type CreateAuditLogInput struct {
	UserID       *uuid.UUID `json:"user_id"`
	TeamID       *uuid.UUID `json:"team_id"`
	Action       string     `json:"action" binding:"required"`
	ResourceType string     `json:"resource_type" binding:"required"`
	ResourceID   *uuid.UUID `json:"resource_id"`
	OldValue     MapJSON    `json:"old_value"`
	NewValue     MapJSON    `json:"new_value"`
	IPAddress    *string    `json:"ip_address"`
	UserAgent    *string    `json:"user_agent"`
	Status       string     `json:"status"`
}

// AuditLogResponse represents the API response for an audit log
type AuditLogResponse struct {
	ID            uuid.UUID  `json:"id"`
	UserID        *uuid.UUID `json:"user_id"`
	TeamID        *uuid.UUID `json:"team_id"`
	Action        string     `json:"action"`
	ResourceType  string     `json:"resource_type"`
	ResourceID    *uuid.UUID `json:"resource_id"`
	OldValue      MapJSON    `json:"old_value"`
	NewValue      MapJSON    `json:"new_value"`
	IPAddress     *string    `json:"ip_address"`
	UserAgent     *string    `json:"user_agent"`
	Status        string     `json:"status"`
	CreatedAt     time.Time  `json:"created_at"`
}

// ToResponse converts an AuditLog to AuditLogResponse
func (a *AuditLog) ToResponse() AuditLogResponse {
	return AuditLogResponse{
		ID:           a.ID,
		UserID:       a.UserID,
		TeamID:       a.TeamID,
		Action:       a.Action,
		ResourceType: a.ResourceType,
		ResourceID:   a.ResourceID,
		OldValue:     a.OldValue,
		NewValue:     a.NewValue,
		IPAddress:    a.IPAddress,
		UserAgent:    a.UserAgent,
		Status:       a.Status,
		CreatedAt:    a.CreatedAt,
	}
}
