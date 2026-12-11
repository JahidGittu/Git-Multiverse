package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AccountCredential stores an encrypted Personal Access Token or OAuth token for an account.
type AccountCredential struct {
	ID             uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	AccountID      uuid.UUID  `json:"account_id" gorm:"type:uuid;uniqueIndex;not null"`
	UserID         uuid.UUID  `json:"user_id" gorm:"type:uuid;not null"`
	Provider       string     `json:"provider" gorm:"size:50;not null"`
	Username       string     `json:"username" gorm:"size:255;not null"`
	EncryptedToken string     `json:"-" gorm:"type:text;not null"`
	Salt           string     `json:"-" gorm:"size:64;not null"`
	TokenType      string     `json:"token_type" gorm:"size:32;default:'pat'"`
	Scopes         string     `json:"scopes" gorm:"type:text"`
	ExpiresAt      *time.Time `json:"expires_at"`
	CreatedAt      time.Time  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt      time.Time  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (AccountCredential) TableName() string {
	return "credentials"
}

// BeforeCreate ensures a UUID is assigned for SQLite compatibility.
func (c *AccountCredential) BeforeCreate(_ *gorm.DB) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	return nil
}
