package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Repository provides generic CRUD operations
type Repository[T any] struct {
	db *gorm.DB
}

// NewRepository creates a new repository instance
func NewRepository[T any](db *gorm.DB) *Repository[T] {
	return &Repository[T]{db: db}
}

// Create creates a new record
func (r *Repository[T]) Create(ctx context.Context, entity *T) error {
	return r.db.WithContext(ctx).Create(entity).Error
}

// FindByID finds a record by ID
func (r *Repository[T]) FindByID(ctx context.Context, id uuid.UUID) (*T, error) {
	var entity T
	result := r.db.WithContext(ctx).First(&entity, "id = ?", id)
	if result.Error != nil {
		return nil, result.Error
	}
	return &entity, nil
}

// FindAll finds all records
func (r *Repository[T]) FindAll(ctx context.Context) ([]T, error) {
	var entities []T
	result := r.db.WithContext(ctx).Find(&entities)
	return entities, result.Error
}

// Update updates a record
func (r *Repository[T]) Update(ctx context.Context, entity *T) error {
	return r.db.WithContext(ctx).Save(entity).Error
}

// Delete deletes a record by ID
func (r *Repository[T]) Delete(ctx context.Context, id uuid.UUID) error {
	var entity T
	return r.db.WithContext(ctx).Delete(&entity, "id = ?", id).Error
}

// DeleteByID deletes a record by ID (generic helper)
func (r *Repository[T]) DeleteByID(ctx context.Context, id string) error {
	uuid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return r.Delete(ctx, uuid)
}

// WithTransaction executes a function within a database transaction
func (r *Repository[T]) WithTransaction(ctx context.Context, fn func(*gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(fn)
}

// AccountRepository provides account-specific operations
type AccountRepository struct {
	db *gorm.DB
}

// NewAccountRepository creates a new account repository
func NewAccountRepository(db *gorm.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

// Create creates a new account, enforcing at most one default account per user.
func (r *AccountRepository) Create(ctx context.Context, account *models.Account) error {
	if account != nil && account.IsDefault && account.UserID != uuid.Nil {
		return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&models.Account{}).Where("user_id = ?", account.UserID).Update("is_default", false).Error; err != nil {
				return err
			}
			return tx.Create(account).Error
		})
	}
	return r.db.WithContext(ctx).Create(account).Error
}

// FindByID finds an account by ID
func (r *AccountRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.Account, error) {
	var account models.Account
	result := r.db.WithContext(ctx).Preload("Patterns").Preload("SSHKey").First(&account, "id = ?", id)
	if result.Error != nil {
		return nil, result.Error
	}
	return &account, nil
}

// FindByUserID finds all accounts for a user
func (r *AccountRepository) FindByUserID(ctx context.Context, userID uuid.UUID) ([]models.Account, error) {
	var accounts []models.Account
	result := r.db.WithContext(ctx).Preload("Patterns").Preload("SSHKey").Where("user_id = ?", userID).Find(&accounts)
	return accounts, result.Error
}

// FindDefault finds the default account for a user
func (r *AccountRepository) FindDefault(ctx context.Context, userID uuid.UUID) (*models.Account, error) {
	var account models.Account
	result := r.db.WithContext(ctx).Where("user_id = ? AND is_default = ?", userID, true).First(&account)
	if result.Error != nil {
		return nil, result.Error
	}
	return &account, nil
}

// Update updates an account without clobbering foreign keys from preloaded associations.
func (r *AccountRepository) Update(ctx context.Context, account *models.Account) error {
	return r.db.WithContext(ctx).Omit(clause.Associations).Save(account).Error
}

// Delete deletes an account
func (r *AccountRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&models.Account{}, "id = ?", id).Error
}

// SetDefault sets an account as default and unsets others atomically within the user scope.
func (r *AccountRepository) SetDefault(ctx context.Context, accountID uuid.UUID, userID uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Account{}).Where("user_id = ?", userID).Update("is_default", false).Error; err != nil {
			return err
		}
		res := tx.Model(&models.Account{}).Where("id = ? AND user_id = ?", accountID, userID).Update("is_default", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

// UserRepository provides user-specific operations
type UserRepository struct {
	db *gorm.DB
}

// NewUserRepository creates a new user repository
func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create creates a new user
func (r *UserRepository) Create(ctx context.Context, user *models.User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

// FindByID finds a user by ID
func (r *UserRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	var user models.User
	result := r.db.WithContext(ctx).Preload("Accounts.Patterns").Preload("SSHKeys").First(&user, "id = ?", id)
	if result.Error != nil {
		return nil, result.Error
	}
	return &user, nil
}

// FindByEmail finds a user by email
func (r *UserRepository) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	var user models.User
	result := r.db.WithContext(ctx).Where("email = ?", email).First(&user)
	if result.Error != nil {
		return nil, result.Error
	}
	return &user, nil
}

// FindGuest finds the primary guest user deterministically (oldest created_at first).
func (r *UserRepository) FindGuest(ctx context.Context) (*models.User, error) {
	var user models.User
	if err := r.db.WithContext(ctx).Where("is_guest = ?", true).Order("created_at ASC").First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// FindOrCreateGuest finds an existing guest user or creates a new one atomically.
func (r *UserRepository) FindOrCreateGuest(ctx context.Context, fullName string) (*models.User, error) {
	user, err := r.FindGuest(ctx)
	if err == nil {
		return user, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("lookup guest user: %w", err)
	}

	guest := &models.User{
		ID:       uuid.New(),
		FullName: fullName,
		IsGuest:  true,
		IsActive: true,
	}

	if err := r.db.WithContext(ctx).Create(guest).Error; err != nil {
		if existing, retryErr := r.FindGuest(ctx); retryErr == nil {
			return existing, nil
		}
		return nil, fmt.Errorf("failed to create guest user: %w", err)
	}

	return guest, nil
}

// Update updates a user
func (r *UserRepository) Update(ctx context.Context, user *models.User) error {
	return r.db.WithContext(ctx).Save(user).Error
}

// SSHKeyRepository provides SSH key operations
type SSHKeyRepository struct {
	db *gorm.DB
}

// NewSSHKeyRepository creates a new SSH key repository
func NewSSHKeyRepository(db *gorm.DB) *SSHKeyRepository {
	return &SSHKeyRepository{db: db}
}

// Create creates a new SSH key
func (r *SSHKeyRepository) Create(ctx context.Context, key *models.SSHKey) error {
	return r.db.WithContext(ctx).Create(key).Error
}

// FindByID finds an SSH key by ID
func (r *SSHKeyRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.SSHKey, error) {
	var key models.SSHKey
	result := r.db.WithContext(ctx).First(&key, "id = ?", id)
	if result.Error != nil {
		return nil, result.Error
	}
	return &key, nil
}

// FindByUserID finds all SSH keys for a user
func (r *SSHKeyRepository) FindByUserID(ctx context.Context, userID uuid.UUID) ([]models.SSHKey, error) {
	var keys []models.SSHKey
	result := r.db.WithContext(ctx).Where("user_id = ?", userID).Find(&keys)
	return keys, result.Error
}

// FindByFingerprint finds an SSH key by fingerprint
func (r *SSHKeyRepository) FindByFingerprint(ctx context.Context, fingerprint string) (*models.SSHKey, error) {
	var key models.SSHKey
	result := r.db.WithContext(ctx).Where("fingerprint = ?", fingerprint).First(&key)
	if result.Error != nil {
		return nil, result.Error
	}
	return &key, nil
}

// Update updates an SSH key
func (r *SSHKeyRepository) Update(ctx context.Context, key *models.SSHKey) error {
	return r.db.WithContext(ctx).Save(key).Error
}

// Delete deletes an SSH key
func (r *SSHKeyRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&models.SSHKey{}, "id = ?", id).Error
}

// PatternRepository provides pattern operations
type PatternRepository struct {
	db *gorm.DB
}

// NewPatternRepository creates a new pattern repository
func NewPatternRepository(db *gorm.DB) *PatternRepository {
	return &PatternRepository{db: db}
}

// Create creates a new pattern
func (r *PatternRepository) Create(ctx context.Context, pattern *models.Pattern) error {
	return r.db.WithContext(ctx).Create(pattern).Error
}

// FindByID finds a pattern by ID
func (r *PatternRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.Pattern, error) {
	var pattern models.Pattern
	result := r.db.WithContext(ctx).First(&pattern, "id = ?", id)
	if result.Error != nil {
		return nil, result.Error
	}
	return &pattern, nil
}

// FindByAccountID finds all patterns for an account
func (r *PatternRepository) FindByAccountID(ctx context.Context, accountID uuid.UUID) ([]models.Pattern, error) {
	var patterns []models.Pattern
	result := r.db.WithContext(ctx).Where("account_id = ?", accountID).Order("priority desc").Find(&patterns)
	return patterns, result.Error
}

// FindAllEnabled finds all enabled patterns
func (r *PatternRepository) FindAllEnabled(ctx context.Context) ([]models.Pattern, error) {
	var patterns []models.Pattern
	result := r.db.WithContext(ctx).Where("is_enabled = ?", true).Preload("Account").Order("priority desc").Find(&patterns)
	return patterns, result.Error
}

// FindAllEnabledByUserID finds all enabled patterns scoped strictly to a specific user's accounts.
func (r *PatternRepository) FindAllEnabledByUserID(ctx context.Context, userID uuid.UUID) ([]models.Pattern, error) {
	var patterns []models.Pattern
	result := r.db.WithContext(ctx).
		Joins("JOIN accounts ON accounts.id = patterns.account_id").
		Where("patterns.is_enabled = ? AND accounts.user_id = ?", true, userID).
		Preload("Account").
		Order("patterns.priority desc").
		Find(&patterns)
	return patterns, result.Error
}

// Update updates a pattern
func (r *PatternRepository) Update(ctx context.Context, pattern *models.Pattern) error {
	return r.db.WithContext(ctx).Save(pattern).Error
}

// Delete deletes a pattern
func (r *PatternRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&models.Pattern{}, "id = ?", id).Error
}
