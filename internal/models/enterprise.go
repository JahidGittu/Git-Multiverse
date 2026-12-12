package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Organization represents an enterprise tenant
type Organization struct {
	ID               uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	Name             string    `json:"name" gorm:"size:255;not null"`
	Slug             string    `json:"slug" gorm:"uniqueIndex;size:255;not null"`
	Domain           *string   `json:"domain" gorm:"size:255"`
	Settings         MapJSON   `json:"settings" gorm:"type:jsonb;default:'{}'"`
	SubscriptionTier string    `json:"subscription_tier" gorm:"size:50;default:'free'"`
	IsActive         bool      `json:"is_active" gorm:"default:true"`
	CreatedAt        time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt        time.Time `json:"updated_at" gorm:"autoUpdateTime"`

	// Relations
	Members []OrganizationMember `json:"members,omitempty" gorm:"foreignKey:OrganizationID"`
	Teams   []Team               `json:"teams,omitempty" gorm:"foreignKey:OrganizationID"`
}

func (o *Organization) BeforeCreate(_ *gorm.DB) error {
	if o.ID == uuid.Nil {
		o.ID = uuid.New()
	}
	return nil
}

func (Organization) TableName() string {
	return "organizations"
}

// OrganizationMember represents a member of an organization
type OrganizationMember struct {
	ID             uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	OrganizationID uuid.UUID  `json:"organization_id" gorm:"type:uuid;not null"`
	UserID         uuid.UUID  `json:"user_id" gorm:"type:uuid;not null"`
	Role           string     `json:"role" gorm:"size:50;default:'member'"`
	ExpiresAt      *time.Time `json:"expires_at"`
	IsRevoked      bool       `json:"is_revoked" gorm:"default:false"`
	JoinedAt       time.Time  `json:"joined_at" gorm:"autoCreateTime"`

	// Relations
	Organization Organization `json:"organization,omitempty" gorm:"foreignKey:OrganizationID"`
	User         User         `json:"user,omitempty" gorm:"foreignKey:UserID"`
}

func (om *OrganizationMember) BeforeCreate(_ *gorm.DB) error {
	if om.ID == uuid.Nil {
		om.ID = uuid.New()
	}
	return nil
}

func (OrganizationMember) TableName() string {
	return "organization_members"
}

// LicenseKey represents an enterprise license key
type LicenseKey struct {
	ID             uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	Key            string     `json:"-" gorm:"uniqueIndex;size:255;not null"`
	OrganizationID *uuid.UUID `json:"organization_id" gorm:"type:uuid"`
	LicenseType    string     `json:"license_type" gorm:"size:50;not null"`
	MaxUsers       *int       `json:"max_users"`
	ExpiresAt      *time.Time `json:"expires_at"`
	IsActive       bool       `json:"is_active" gorm:"default:true"`
	CreatedAt      time.Time  `json:"created_at" gorm:"autoCreateTime"`

	// Relations
	Organization *Organization `json:"organization,omitempty" gorm:"foreignKey:OrganizationID"`
}

func (lk *LicenseKey) BeforeCreate(_ *gorm.DB) error {
	if lk.ID == uuid.Nil {
		lk.ID = uuid.New()
	}
	return nil
}

func (LicenseKey) TableName() string {
	return "license_keys"
}

// SubscriptionTier constants
const (
	TierFree         = "free"
	TierProfessional = "professional"
	TierEnterprise   = "enterprise"
)

// SystemMetric represents performance or usage telemetry
type SystemMetric struct {
	ID        uint64    `json:"id" gorm:"primaryKey;autoIncrement"`
	Metric    string    `json:"metric" gorm:"size:100;index"`
	Value     float64   `json:"value"`
	Labels    MapJSON   `json:"labels" gorm:"type:jsonb"`
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime;index"`
}

func (SystemMetric) TableName() string {
	return "system_metrics"
}
