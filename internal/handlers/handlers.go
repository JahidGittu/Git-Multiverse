package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/middleware"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// AppVersion can be injected at build time via -ldflags.
var AppVersion = "2.1.0"

// Handlers contains all HTTP handlers
type Handlers struct {
	db  *gorm.DB
	cfg *config.Config
}

// NewHandlers creates a new Handlers instance
func NewHandlers(db *gorm.DB, cfg *config.Config) *Handlers {
	return &Handlers{
		db:  db,
		cfg: cfg,
	}
}

// Response represents a standard API response
type Response struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
	Message string      `json:"message,omitempty"`
}

// JSON writes a JSON response
func JSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// Error writes an error response
func Error(w http.ResponseWriter, status int, message string) {
	JSON(w, status, Response{
		Success: false,
		Error:   message,
	})
}

// Success writes a success response
func Success(w http.ResponseWriter, data interface{}) {
	JSON(w, http.StatusOK, Response{
		Success: true,
		Data:    data,
	})
}

// HealthCheck handles health check requests
func (h *Handlers) HealthCheck(w http.ResponseWriter, r *http.Request) {
	sqlDB, err := h.db.DB()
	if err != nil {
		Error(w, http.StatusServiceUnavailable, "Database connection failed")
		return
	}

	if err := sqlDB.Ping(); err != nil {
		Error(w, http.StatusServiceUnavailable, "Database ping failed")
		return
	}

	Success(w, map[string]string{
		"status":  "healthy",
		"version": AppVersion,
	})
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		Error(w, http.StatusMethodNotAllowed, "Method not allowed")
		return false
	}
	return true
}

// Register handles user registration
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input models.CreateUserInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Validate input
	if strings.TrimSpace(input.FullName) == "" {
		Error(w, http.StatusBadRequest, "Full name is required")
		return
	}

	var passwordHash *string
	if !input.IsGuest {
		if len(input.Password) < 8 {
			Error(w, http.StatusBadRequest, "Password must be at least 8 characters")
			return
		}
		cost := h.cfg.Security.HashCost
		if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
			cost = bcrypt.DefaultCost
		}
		hashed, err := bcrypt.GenerateFromPassword([]byte(input.Password), cost)
		if err != nil {
			Error(w, http.StatusInternalServerError, "Failed to process password")
			return
		}
		s := string(hashed)
		passwordHash = &s
	}

	// Create user
	user := &models.User{
		ID:           uuid.New(),
		Email:        input.Email,
		PasswordHash: passwordHash,
		FullName:     strings.TrimSpace(input.FullName),
		IsGuest:      input.IsGuest,
		IsActive:     true,
		Settings:     models.MapJSON{},
	}

	userRepo := repository.NewUserRepository(h.db)
	if err := userRepo.Create(r.Context(), user); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create user")
		return
	}

	Success(w, user.ToResponse())
}

// Login handles user login -- issues a per-user signed JWT backed by a DB Session record.
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	userRepo := repository.NewUserRepository(h.db)
	user, err := userRepo.FindByEmail(r.Context(), input.Email)
	if err != nil || user == nil || user.PasswordHash == nil {
		Error(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(*user.PasswordHash), []byte(input.Password)); err != nil {
		Error(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}

	sessionID := uuid.New()
	expiresAt := time.Now().Add(24 * time.Hour)
	token, err := middleware.SignSessionToken(h.cfg.Security.JWTSecret, user.ID, sessionID, expiresAt)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to sign session token")
		return
	}

	sess := &models.Session{
		ID:        sessionID,
		UserID:    user.ID,
		Token:     middleware.HashSessionToken(token),
		ExpiresAt: expiresAt,
		IsActive:  true,
	}
	if err := h.db.WithContext(r.Context()).Create(sess).Error; err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create session")
		return
	}

	Success(w, map[string]interface{}{
		"token":      token,
		"expires_at": expiresAt,
	})
}

// Logout revokes only the caller's session without touching server config.
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if sid, ok := r.Context().Value(middleware.ContextSessionIDKey).(uuid.UUID); ok && sid != uuid.Nil {
		_ = h.db.WithContext(r.Context()).Model(&models.Session{}).Where("id = ?", sid).Update("is_active", false).Error
	}
	Success(w, map[string]string{
		"message": "Logged out successfully",
	})
}

// RefreshToken rotates the authenticated caller's session token cleanly.
func (h *Handlers) RefreshToken(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	userID, err := h.resolveRequestUserID(r)
	if err != nil || userID == uuid.Nil {
		Error(w, http.StatusUnauthorized, "Authenticated user required")
		return
	}
	if oldSID, ok := r.Context().Value(middleware.ContextSessionIDKey).(uuid.UUID); ok && oldSID != uuid.Nil {
		_ = h.db.WithContext(r.Context()).Model(&models.Session{}).Where("id = ?", oldSID).Update("is_active", false).Error
	}

	sessionID := uuid.New()
	expiresAt := time.Now().Add(24 * time.Hour)
	token, err := middleware.SignSessionToken(h.cfg.Security.JWTSecret, userID, sessionID, expiresAt)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to generate token")
		return
	}
	sess := &models.Session{
		ID:        sessionID,
		UserID:    userID,
		Token:     middleware.HashSessionToken(token),
		ExpiresAt: expiresAt,
		IsActive:  true,
	}
	if err := h.db.WithContext(r.Context()).Create(sess).Error; err != nil {
		Error(w, http.StatusInternalServerError, "Failed to save refreshed session")
		return
	}

	Success(w, map[string]interface{}{
		"token":      token,
		"expires_at": expiresAt,
	})
}

// CreateGuest creates a guest user
func (h *Handlers) CreateGuest(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	userRepo := repository.NewUserRepository(h.db)
	user, err := userRepo.FindOrCreateGuest(r.Context(), "Guest User")
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create guest user")
		return
	}

	Success(w, user.ToResponse())
}

// AccountHandler handles account-related requests
func (h *Handlers) AccountHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listAccounts(w, r)
	case http.MethodPost:
		h.createAccount(w, r)
	default:
		Error(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (h *Handlers) resolveRequestUserID(r *http.Request) (uuid.UUID, error) {
	if userID, ok := r.Context().Value(middleware.ContextUserIDKey).(uuid.UUID); ok && userID != uuid.Nil {
		return userID, nil
	}
	if userID, ok := r.Context().Value("userID").(uuid.UUID); ok && userID != uuid.Nil {
		return userID, nil
	}
	userRepo := repository.NewUserRepository(h.db)
	user, err := userRepo.FindOrCreateGuest(r.Context(), "GitMultiverse User")
	if err != nil {
		return uuid.Nil, err
	}
	return user.ID, nil
}

func (h *Handlers) listAccounts(w http.ResponseWriter, r *http.Request) {
	userID, err := h.resolveRequestUserID(r)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve user")
		return
	}

	accountRepo := repository.NewAccountRepository(h.db)
	accounts, err := accountRepo.FindByUserID(r.Context(), userID)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to list accounts")
		return
	}

	// Convert to responses with HasToken flags
	ids := make([]uuid.UUID, 0, len(accounts))
	for _, acc := range accounts {
		ids = append(ids, acc.ID)
	}
	hasPAT := services.HasPATMap(h.db, r.Context(), ids)
	responses := make([]models.AccountResponse, len(accounts))
	for i, acc := range accounts {
		resp := acc.ToResponse()
		resp.HasToken = hasPAT[acc.ID]
		responses[i] = resp
	}

	Success(w, responses)
}

func (h *Handlers) createAccount(w http.ResponseWriter, r *http.Request) {
	var input models.CreateAccountInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	userID, err := h.resolveRequestUserID(r)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve user")
		return
	}

	// Create account
	account := &models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        input.Name,
		DisplayName: input.DisplayName,
		Email:       input.Email,
		Username:    input.Username,
		Provider:    input.Provider,
		AccountType: input.AccountType,
		IsDefault:   input.IsDefault,
		IsActive:    true,
		Settings:    input.Settings,
	}

	if input.SSHKeyID != nil {
		id, err := uuid.Parse(*input.SSHKeyID)
		if err != nil {
			Error(w, http.StatusBadRequest, "Invalid SSH key ID")
			return
		}
		sshKeyRepo := repository.NewSSHKeyRepository(h.db)
		key, kErr := sshKeyRepo.FindByID(r.Context(), id)
		if kErr != nil || key == nil || key.UserID != userID {
			Error(w, http.StatusForbidden, "SSH key not found for current user")
			return
		}
		account.SSHKeyID = &id
	}

	accountRepo := repository.NewAccountRepository(h.db)
	if err := accountRepo.Create(r.Context(), account); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create account")
		return
	}

	// Create default patterns (username/org + non-consumer email domain)
	patternRepo := repository.NewPatternRepository(h.db)
	if input.Username != "" {
		_ = patternRepo.Create(r.Context(), &models.Pattern{
			AccountID:   account.ID,
			PatternType: models.PatternTypeOrg,
			Pattern:     strings.ToLower(input.Username),
			Priority:    8,
			IsEnabled:   true,
		})
	}
	if input.Email != "" {
		domain := strings.ToLower(extractDomain(input.Email))
		if domain != "" && domain != "gmail.com" && domain != "outlook.com" && domain != "hotmail.com" &&
			domain != "yahoo.com" && domain != "icloud.com" && domain != "proton.me" && domain != "protonmail.com" &&
			domain != "users.noreply.github.com" {
			_ = patternRepo.Create(r.Context(), &models.Pattern{
				AccountID:   account.ID,
				PatternType: models.PatternTypeDomain,
				Pattern:     domain,
				Priority:    5,
				IsEnabled:   true,
			})
		}
	}

	Success(w, account.ToResponse())
}

// SSHKeyHandler handles SSH key requests
func (h *Handlers) SSHKeyHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listSSHKeys(w, r)
	case http.MethodPost:
		h.createSSHKey(w, r)
	default:
		Error(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (h *Handlers) listSSHKeys(w http.ResponseWriter, r *http.Request) {
	userID, err := h.resolveRequestUserID(r)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve user")
		return
	}

	sshKeyRepo := repository.NewSSHKeyRepository(h.db)
	keys, err := sshKeyRepo.FindByUserID(r.Context(), userID)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to list SSH keys")
		return
	}

	responses := make([]models.SSHKeyResponse, len(keys))
	for i, key := range keys {
		responses[i] = key.ToResponse()
	}

	Success(w, responses)
}

func (h *Handlers) createSSHKey(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name      string `json:"name"`
		KeyType   string `json:"key_type"`
		PublicKey string `json:"public_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	userID, err := h.resolveRequestUserID(r)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve user")
		return
	}
	if input.KeyType == "" {
		input.KeyType = models.KeyTypeED25519
	}
	if err := services.ValidateSSHKeyName(input.Name); err != nil {
		Error(w, http.StatusBadRequest, err.Error())
		return
	}

	masterKey, err := services.GetOrCreateDeviceMasterKey()
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve vault master key")
		return
	}

	// Generate key pair
	encService, err := services.NewEncryptionService(masterKey)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to initialize encryption service")
		return
	}

	privateKey, publicKey, fingerprint, err := encService.GenerateSSHKeyPair(input.KeyType, 0)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to generate SSH key")
		return
	}

	// Encrypt private key
	encryptedPrivateKey, err := encService.Encrypt(privateKey)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to encrypt private key")
		return
	}

	sshKey := &models.SSHKey{
		ID:                  uuid.New(),
		UserID:              userID,
		Name:                input.Name,
		PublicKey:           strings.TrimSpace(publicKey),
		EncryptedPrivateKey: encryptedPrivateKey,
		Fingerprint:         fingerprint,
		KeyType:             input.KeyType,
	}

	sshKeyRepo := repository.NewSSHKeyRepository(h.db)
	if err := sshKeyRepo.Create(r.Context(), sshKey); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to save SSH key")
		return
	}

	Success(w, sshKey.ToResponse())
}

// PatternHandler handles pattern requests
func (h *Handlers) PatternHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listPatterns(w, r)
	case http.MethodPost:
		h.createPattern(w, r)
	default:
		Error(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (h *Handlers) listPatterns(w http.ResponseWriter, r *http.Request) {
	userID, err := h.resolveRequestUserID(r)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve user")
		return
	}
	patternRepo := repository.NewPatternRepository(h.db)
	patterns, err := patternRepo.FindAllEnabledByUserID(r.Context(), userID)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to list patterns")
		return
	}

	responses := make([]models.PatternResponse, len(patterns))
	for i, pattern := range patterns {
		responses[i] = pattern.ToResponse()
	}

	Success(w, responses)
}

func (h *Handlers) createPattern(w http.ResponseWriter, r *http.Request) {
	var input models.CreatePatternInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	accountID, err := uuid.Parse(input.AccountID)
	if err != nil {
		Error(w, http.StatusBadRequest, "Invalid account ID")
		return
	}
	userID, err := h.resolveRequestUserID(r)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve user")
		return
	}
	acct, aErr := repository.NewAccountRepository(h.db).FindByID(r.Context(), accountID)
	if aErr != nil || acct == nil || acct.UserID != userID {
		Error(w, http.StatusForbidden, "Account does not belong to current user")
		return
	}

	pattern := &models.Pattern{
		AccountID:   accountID,
		PatternType: input.PatternType,
		Pattern:     input.Pattern,
		Priority:    input.Priority,
		IsEnabled:   input.IsEnabled,
	}

	patternRepo := repository.NewPatternRepository(h.db)
	if err := patternRepo.Create(r.Context(), pattern); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create pattern")
		return
	}

	Success(w, pattern.ToResponse())
}

// DetectAccount handles account detection requests
func (h *Handlers) DetectAccount(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	if input.URL == "" {
		Error(w, http.StatusBadRequest, "URL is required")
		return
	}
	userID, err := h.resolveRequestUserID(r)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to resolve user")
		return
	}

	interceptor := services.NewGitInterceptor(h.db, h.cfg)
	account, pattern, confidence, err := interceptor.DetectAccountForUser(userID, input.URL)
	if err != nil {
		Error(w, http.StatusNotFound, "No matching account found")
		return
	}

	Success(w, map[string]interface{}{
		"account":    account.ToResponse(),
		"pattern":    pattern,
		"confidence": confidence,
	})
}

// extractDomain extracts domain from email
func extractDomain(email string) string {
	parts := strings.Split(email, "@")
	if len(parts) == 2 {
		return parts[1]
	}
	return ""
}
