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

// TelemetryEvent represents a privacy-scrubbed, aggregated crash or operational bug report
// collected from opted-in CLI, Desktop, or Installer surfaces.
type TelemetryEvent struct {
	ID            uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	EventID       string    `json:"event_id" gorm:"uniqueIndex;size:64;not null"`
	InstallID     string    `json:"install_id" gorm:"size:64;index"`
	AppVersion    string    `json:"app_version" gorm:"size:32;index"`
	OS            string    `json:"os" gorm:"size:32;index"`
	Arch          string    `json:"arch" gorm:"size:32"`
	Surface       string    `json:"surface" gorm:"size:32;index"`  // cli | desktop | installer | backend
	Severity      string    `json:"severity" gorm:"size:16;index"` // error | panic | warning
	CommandOrView string    `json:"command_or_view" gorm:"size:128;index"`
	ErrorCode     string    `json:"error_code" gorm:"size:64;index"`
	Fingerprint   string    `json:"fingerprint" gorm:"size:64;index"`
	Message       string    `json:"message" gorm:"size:1024;not null"`
	StackTrace    string    `json:"stack_trace,omitempty" gorm:"type:text"`
	ContextJSON   MapJSON   `json:"context,omitempty" gorm:"type:jsonb"`
	Occurrences   int64     `json:"occurrences" gorm:"default:1"`
	Status        string    `json:"status" gorm:"size:24;default:open;index"` // open | acknowledged | resolved
	FirstSeenAt   time.Time `json:"first_seen_at" gorm:"index"`
	LastSeenAt    time.Time `json:"last_seen_at" gorm:"index"`
	CreatedAt     time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt     time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

func (te *TelemetryEvent) BeforeCreate(_ *gorm.DB) error {
	if te.ID == uuid.Nil {
		te.ID = uuid.New()
	}
	now := time.Now().UTC()
	if te.FirstSeenAt.IsZero() {
		te.FirstSeenAt = now
	}
	if te.LastSeenAt.IsZero() {
		te.LastSeenAt = now
	}
	if te.Occurrences <= 0 {
		te.Occurrences = 1
	}
	if te.Status == "" {
		te.Status = "open"
	}
	return nil
}

func (TelemetryEvent) TableName() string {
	return "telemetry_events"
}

// TelemetryReceipt records seen client event IDs for atomic at-most-once aggregation.
type TelemetryReceipt struct {
	EventID   string    `json:"event_id" gorm:"primaryKey;size:64"`
	CreatedAt time.Time `json:"created_at" gorm:"autoCreateTime;index"`
}

func (TelemetryReceipt) TableName() string {
	return "telemetry_receipts"
}
