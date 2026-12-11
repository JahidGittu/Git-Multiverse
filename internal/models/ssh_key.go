package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// SSHKey represents an SSH key stored in GitMultiverse
type SSHKey struct {
	ID                  uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	UserID               uuid.UUID  `json:"user_id" gorm:"type:uuid;not null"`
	Name                 string     `json:"name" gorm:"size:255;not null"`
	PublicKey            string     `json:"public_key" gorm:"type:text;not null"`
	EncryptedPrivateKey  string     `json:"-" gorm:"type:text;not null"`
	Fingerprint          string     `json:"fingerprint" gorm:"uniqueIndex;size:255;not null"`
	KeyType              string     `json:"key_type" gorm:"size:50;default:'ed25519'"`
	PassphraseEncrypted bool       `json:"passphrase_encrypted" gorm:"default:false"`
	LastUsed             *time.Time `json:"last_used"`
	CreatedAt            time.Time  `json:"created_at" gorm:"autoCreateTime"`

	// Relations
	User User `json:"user,omitempty" gorm:"foreignKey:UserID"`
}

func (SSHKey) TableName() string {
	return "ssh_keys"
}

// BeforeCreate ensures a UUID is always assigned for SQLite compatibility.
func (s *SSHKey) BeforeCreate(_ *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}

// KeyType constants
const (
	KeyTypeRSA     = "rsa"
	KeyTypeED25519 = "ed25519"
	KeyTypeECDSA   = "ecdsa"
)

// CreateSSHKeyInput represents input for creating a new SSH key
type CreateSSHKeyInput struct {
	Name                 string `json:"name" binding:"required"`
	PublicKey            string `json:"public_key" binding:"required"`
	EncryptedPrivateKey  string `json:"encrypted_private_key" binding:"required"`
	Fingerprint          string `json:"fingerprint" binding:"required"`
	KeyType              string `json:"key_type"`
	PassphraseEncrypted bool   `json:"passphrase_encrypted"`
}

// SSHKeyResponse represents the API response for an SSH key
type SSHKeyResponse struct {
	ID                   uuid.UUID  `json:"id"`
	UserID               uuid.UUID  `json:"user_id"`
	Name                 string     `json:"name"`
	PublicKey            string     `json:"public_key"`
	Fingerprint          string     `json:"fingerprint"`
	KeyType              string     `json:"key_type"`
	PassphraseEncrypted bool       `json:"passphrase_encrypted"`
	LastUsed             *time.Time `json:"last_used"`
	CreatedAt            time.Time  `json:"created_at"`
}

// ToResponse converts an SSHKey to SSHKeyResponse
func (s *SSHKey) ToResponse() SSHKeyResponse {
	return SSHKeyResponse{
		ID:                   s.ID,
		UserID:               s.UserID,
		Name:                 s.Name,
		PublicKey:            s.PublicKey,
		Fingerprint:          s.Fingerprint,
		KeyType:              s.KeyType,
		PassphraseEncrypted: s.PassphraseEncrypted,
		LastUsed:             s.LastUsed,
		CreatedAt:            s.CreatedAt,
	}
}
