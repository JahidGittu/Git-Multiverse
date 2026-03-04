package models

import (
	"time"

	"github.com/google/uuid"
)

// Session represents a user session
type Session struct {
	ID           uuid.UUID `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	UserID       uuid.UUID `json:"user_id" gorm:"type:uuid;not null"`
	Token        string    `json:"-" gorm:"uniqueIndex;size:500;not null"`
	RefreshToken *string   `json:"-" gorm:"size:500"`
	ExpiresAt    time.Time `json:"expires_at" gorm:"not null"`
	IPAddress    *string   `json:"ip_address" gorm:"type:inet"`
	UserAgent    *string   `json:"user_agent" gorm:"type:text"`
	IsActive     bool      `json:"is_active" gorm:"default:true"`
	CreatedAt    time.Time `json:"created_at" gorm:"autoCreateTime"`

	// Relations
	User User `json:"user,omitempty" gorm:"foreignKey:UserID"`
}

func (Session) TableName() string {
	return "sessions"
}
