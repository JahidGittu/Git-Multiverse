package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Pattern represents an auto-detection pattern for accounts
type Pattern struct {
	ID          uuid.UUID `json:"id" gorm:"type:uuid;primaryKey"`
	AccountID   uuid.UUID  `json:"account_id" gorm:"type:uuid;not null"`
	PatternType string     `json:"pattern_type" gorm:"size:50;not null"`
	Pattern     string     `json:"pattern" gorm:"size:500;not null"`
	Priority    int        `json:"priority" gorm:"default:5"`
	IsEnabled   bool       `json:"is_enabled" gorm:"default:true"`
	IsSystem    bool       `json:"is_system" gorm:"default:false"`
	CreatedAt   time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt   time.Time  `json:"updated_at" gorm:"autoUpdateTime"`

	// Relations
	Account Account `json:"account,omitempty" gorm:"foreignKey:AccountID"`
}

func (Pattern) TableName() string {
	return "patterns"
}

// BeforeCreate ensures a UUID is always assigned for SQLite compatibility.
func (p *Pattern) BeforeCreate(_ *gorm.DB) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return nil
}

// PatternType constants
const (
	PatternTypeDomain   = "domain"
	PatternTypeRegex   = "regex"
	PatternTypePath    = "path"
	PatternTypeOrg     = "org"
	PatternTypeEmail   = "email"
)

// CreatePatternInput represents input for creating a new pattern
type CreatePatternInput struct {
	AccountID   string `json:"account_id" binding:"required"`
	PatternType string `json:"pattern_type" binding:"required"`
	Pattern     string `json:"pattern" binding:"required"`
	Priority    int    `json:"priority"`
	IsEnabled   bool   `json:"is_enabled"`
}

// UpdatePatternInput represents input for updating a pattern
type UpdatePatternInput struct {
	PatternType *string `json:"pattern_type"`
	Pattern     *string `json:"pattern"`
	Priority    *int    `json:"priority"`
	IsEnabled   *bool   `json:"is_enabled"`
}

// PatternResponse represents the API response for a pattern
type PatternResponse struct {
	ID          uuid.UUID `json:"id"`
	AccountID   uuid.UUID `json:"account_id"`
	PatternType string    `json:"pattern_type"`
	Pattern     string    `json:"pattern"`
	Priority    int       `json:"priority"`
	IsEnabled   bool      `json:"is_enabled"`
	IsSystem    bool      `json:"is_system"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ToResponse converts a Pattern to PatternResponse
func (p *Pattern) ToResponse() PatternResponse {
	return PatternResponse{
		ID:          p.ID,
		AccountID:   p.AccountID,
		PatternType: p.PatternType,
		Pattern:     p.Pattern,
		Priority:    p.Priority,
		IsEnabled:   p.IsEnabled,
		IsSystem:    p.IsSystem,
		CreatedAt:   p.CreatedAt,
		UpdatedAt:   p.UpdatedAt,
	}
}
