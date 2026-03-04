package models

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// User represents a GitMultiverse user
type User struct {
	ID           uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	Email        *string    `json:"email" gorm:"uniqueIndex;size:255"`
	PasswordHash *string    `json:"-" gorm:"size:255"`
	FullName     string     `json:"full_name" gorm:"size:255;not null"`
	IsGuest      bool       `json:"is_guest" gorm:"default:true"`
	LastLogin    *time.Time `json:"last_login"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	Settings     MapJSON    `json:"settings" gorm:"type:text"`
	IsActive     bool       `json:"is_active" gorm:"default:true"`

	// Relations
	Accounts        []Account      `json:"accounts,omitempty" gorm:"foreignKey:UserID"`
	SSHKeys         []SSHKey       `json:"ssh_keys,omitempty" gorm:"foreignKey:UserID"`
	Patterns        []Pattern      `json:"patterns,omitempty" gorm:"foreignKey:AccountID"`
	CloneHistory    []CloneHistory `json:"clone_history,omitempty" gorm:"foreignKey:UserID"`
	AuditLogs       []AuditLog     `json:"audit_logs,omitempty" gorm:"foreignKey:UserID"`
	TeamMemberships []TeamMember   `json:"team_memberships,omitempty" gorm:"foreignKey:UserID"`
}

func (User) TableName() string {
	return "users"
}

// MapJSON is a custom type for JSON map storage
type MapJSON map[string]interface{}

// Scan implements the sql.Scanner interface for MapJSON
func (m *MapJSON) Scan(value interface{}) error {
	if value == nil {
		*m = make(MapJSON)
		return nil
	}
	bytes, ok := value.([]byte)
	if !ok {
		*m = make(MapJSON)
		return nil
	}
	return json.Unmarshal(bytes, m)
}

// Value implements the driver.Valuer interface for MapJSON
func (m MapJSON) Value() (driver.Value, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(m)
}

// CreateUserInput represents input for creating a new user
type CreateUserInput struct {
	Email    *string `json:"email" binding:"omitempty,email"`
	Password string  `json:"password" binding:"omitempty,min=8"`
	FullName string  `json:"full_name" binding:"required"`
	IsGuest  bool    `json:"is_guest"`
	Settings MapJSON `json:"settings"`
}

// UpdateUserInput represents input for updating a user
type UpdateUserInput struct {
	Email    *string `json:"email" binding:"omitempty,email"`
	FullName *string `json:"full_name"`
	Settings MapJSON `json:"settings"`
	IsActive *bool   `json:"is_active"`
}

// UserResponse represents the API response for a user
type UserResponse struct {
	ID        uuid.UUID  `json:"id"`
	Email     *string    `json:"email"`
	FullName  string     `json:"full_name"`
	IsGuest   bool       `json:"is_guest"`
	LastLogin *time.Time `json:"last_login"`
	CreatedAt time.Time  `json:"created_at"`
	Settings  MapJSON    `json:"settings"`
	IsActive  bool       `json:"is_active"`
}

// ToResponse converts a User to UserResponse
func (u *User) ToResponse() UserResponse {
	return UserResponse{
		ID:        u.ID,
		Email:     u.Email,
		FullName:  u.FullName,
		IsGuest:   u.IsGuest,
		LastLogin: u.LastLogin,
		CreatedAt: u.CreatedAt,
		Settings:  u.Settings,
		IsActive:  u.IsActive,
	}
}
