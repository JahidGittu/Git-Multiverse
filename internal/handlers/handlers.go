package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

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
		"version": "1.0.0",
	})
}

// Register handles user registration
func (h *Handlers) Register(w http.ResponseWriter, r *http.Request) {
	var input models.CreateUserInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Validate input
	if input.FullName == "" {
		Error(w, http.StatusBadRequest, "Full name is required")
		return
	}

	// Create user
	user := &models.User{
		Email:    input.Email,
		FullName: input.FullName,
		IsGuest:  false,
		IsActive: true,
		Settings: models.MapJSON{},
	}

	userRepo := repository.NewUserRepository(h.db)
	if err := userRepo.Create(r.Context(), user); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create user")
		return
	}

	Success(w, user.ToResponse())
}

// Login handles user login -- generates a session API key stored in config.
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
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
	if err != nil || user == nil {
		Error(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to generate session token")
		return
	}
	token := hex.EncodeToString(tokenBytes)
	h.cfg.APIKey = token

	Success(w, map[string]string{
		"token": token,
	})
}

// Logout handles user logout -- clears the API key.
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	h.cfg.APIKey = ""
	Success(w, map[string]string{
		"message": "Logged out successfully",
	})
}

// RefreshToken handles token refresh -- generates a new API key.
func (h *Handlers) RefreshToken(w http.ResponseWriter, r *http.Request) {
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to generate token")
		return
	}
	token := hex.EncodeToString(tokenBytes)
	h.cfg.APIKey = token

	Success(w, map[string]string{
		"token": token,
	})
}

// CreateGuest creates a guest user
func (h *Handlers) CreateGuest(w http.ResponseWriter, r *http.Request) {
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

func (h *Handlers) listAccounts(w http.ResponseWriter, r *http.Request) {
	// Get user ID from context (set by auth middleware)
	userID, ok := r.Context().Value("userID").(uuid.UUID)
	if !ok {
		// For now, get first guest user
		var user models.User
		h.db.Where("is_guest = ?", true).First(&user)
		userID = user.ID
	}

	accountRepo := repository.NewAccountRepository(h.db)
	accounts, err := accountRepo.FindByUserID(r.Context(), userID)
	if err != nil {
		Error(w, http.StatusInternalServerError, "Failed to list accounts")
		return
	}

	// Convert to responses
	responses := make([]models.AccountResponse, len(accounts))
	for i, acc := range accounts {
		responses[i] = acc.ToResponse()
	}

	Success(w, responses)
}

func (h *Handlers) createAccount(w http.ResponseWriter, r *http.Request) {
	var input models.CreateAccountInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		Error(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	// Get user ID from context
	userID, ok := r.Context().Value("userID").(uuid.UUID)
	if !ok {
		var user models.User
		h.db.Where("is_guest = ?", true).First(&user)
		userID = user.ID
	}

	// Create account
	account := &models.Account{
		UserID:      userID,
		Name:        input.Name,
		Email:       input.Email,
		Username:    input.Username,
		Provider:    input.Provider,
		AccountType: input.AccountType,
		IsDefault:   input.IsDefault,
		Settings:    input.Settings,
	}

	if input.SSHKeyID != nil {
		id, err := uuid.Parse(*input.SSHKeyID)
		if err == nil {
			account.SSHKeyID = &id
		}
	}

	accountRepo := repository.NewAccountRepository(h.db)
	if err := accountRepo.Create(r.Context(), account); err != nil {
		Error(w, http.StatusInternalServerError, "Failed to create account")
		return
	}

	// Create default pattern
	if input.Email != "" {
		domain := extractDomain(input.Email)
		if domain != "" {
			pattern := &models.Pattern{
				AccountID:   account.ID,
				PatternType: models.PatternTypeDomain,
				Pattern:     domain,
				Priority:    5,
				IsEnabled:   true,
			}
			patternRepo := repository.NewPatternRepository(h.db)
			_ = patternRepo.Create(r.Context(), pattern)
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
	userID, ok := r.Context().Value("userID").(uuid.UUID)
	if !ok {
		var user models.User
		h.db.Where("is_guest = ?", true).First(&user)
		userID = user.ID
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

	userID, ok := r.Context().Value("userID").(uuid.UUID)
	if !ok {
		var user models.User
		h.db.Where("is_guest = ?", true).First(&user)
		userID = user.ID
	}

	// Generate key pair
	encService, err := services.NewEncryptionService(userID.String())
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
	patternRepo := repository.NewPatternRepository(h.db)
	patterns, err := patternRepo.FindAllEnabled(r.Context())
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

	interceptor := services.NewGitInterceptor(h.db, h.cfg)
	account, pattern, confidence, err := interceptor.DetectAccount(input.URL)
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
