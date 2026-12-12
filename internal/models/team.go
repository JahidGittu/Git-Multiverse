package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Team represents a team in GitMultiverse
type Team struct {
	ID             uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	OrganizationID *uuid.UUID `json:"organization_id" gorm:"type:uuid"`
	Name           string     `json:"name" gorm:"size:255;not null"`
	Description    *string    `json:"description" gorm:"type:text"`
	CreatedBy      uuid.UUID  `json:"created_by" gorm:"type:uuid;not null"`
	Settings       MapJSON    `json:"settings" gorm:"type:jsonb;default:'{}'"`
	IsActive       bool       `json:"is_active" gorm:"default:true"`
	CreatedAt      time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt      time.Time  `json:"updated_at" gorm:"autoUpdateTime"`

	// Relations
	Organization *Organization    `json:"organization,omitempty" gorm:"foreignKey:OrganizationID"`
	Creator      User             `json:"creator,omitempty" gorm:"foreignKey:CreatedBy"`
	Members      []TeamMember     `json:"members,omitempty" gorm:"foreignKey:TeamID"`
	Invitations  []TeamInvitation `json:"invitations,omitempty" gorm:"foreignKey:TeamID"`
}

func (t *Team) BeforeCreate(_ *gorm.DB) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	return nil
}

func (Team) TableName() string {
	return "teams"
}

// TeamMember represents a member of a team
type TeamMember struct {
	ID        uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	TeamID    uuid.UUID  `json:"team_id" gorm:"type:uuid;not null"`
	UserID    uuid.UUID  `json:"user_id" gorm:"type:uuid;not null"`
	Role      string     `json:"role" gorm:"size:50;default:'member'"`
	ExpiresAt *time.Time `json:"expires_at"`
	IsRevoked bool       `json:"is_revoked" gorm:"default:false"`
	InvitedBy *uuid.UUID `json:"invited_by" gorm:"type:uuid"`
	JoinedAt  time.Time  `json:"joined_at" gorm:"autoCreateTime"`

	// Relations
	Team Team `json:"team,omitempty" gorm:"foreignKey:TeamID"`
	User User `json:"user,omitempty" gorm:"foreignKey:UserID"`
}

func (tm *TeamMember) BeforeCreate(_ *gorm.DB) error {
	if tm.ID == uuid.Nil {
		tm.ID = uuid.New()
	}
	return nil
}

func (TeamMember) TableName() string {
	return "team_members"
}

// TeamRole constants
const (
	RoleOwner   = "owner"
	RoleAdmin   = "admin"
	RoleMember  = "member"
	RoleViewer  = "viewer"
)

// TeamInvitation represents an invitation to join a team
type TeamInvitation struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	TeamID    uuid.UUID `json:"team_id" gorm:"type:uuid;not null"`
	Email     string    `json:"email" gorm:"size:255;not null"`
	Role      string    `json:"role" gorm:"size:50;default:'member'"`
	InvitedBy uuid.UUID `json:"invited_by" gorm:"type:uuid;not null"`
	Token     string    `json:"token" gorm:"uniqueIndex;size:255;not null"`
	ExpiresAt time.Time `json:"expires_at"`
	Status    string    `json:"status" gorm:"size:50;default:'pending'"`
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime"`

	// Relations
	Team Team `json:"team,omitempty" gorm:"foreignKey:TeamID"`
}

func (ti *TeamInvitation) BeforeCreate(_ *gorm.DB) error {
	if ti.ID == uuid.Nil {
		ti.ID = uuid.New()
	}
	return nil
}

func (TeamInvitation) TableName() string {
	return "team_invitations"
}

// InvitationStatus constants
const (
	InvitationStatusPending = "pending"
	InvitationStatusAccepted = "accepted"
	InvitationStatusExpired  = "expired"
	InvitationStatusRevoked  = "revoked"
)

// CreateTeamInput represents input for creating a new team
type CreateTeamInput struct {
	Name        string  `json:"name" binding:"required"`
	Description *string `json:"description"`
	Settings    MapJSON `json:"settings"`
}

// UpdateTeamInput represents input for updating a team
type UpdateTeamInput struct {
	Name        *string  `json:"name"`
	Description *string  `json:"description"`
	Settings    MapJSON  `json:"settings"`
	IsActive    *bool    `json:"is_active"`
}

// TeamResponse represents the API response for a team
type TeamResponse struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	CreatedBy   uuid.UUID  `json:"created_by"`
	Settings    MapJSON    `json:"settings"`
	IsActive    bool       `json:"is_active"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// ToResponse converts a Team to TeamResponse
func (t *Team) ToResponse() TeamResponse {
	return TeamResponse{
		ID:          t.ID,
		Name:        t.Name,
		Description: t.Description,
		CreatedBy:   t.CreatedBy,
		Settings:    t.Settings,
		IsActive:    t.IsActive,
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}
