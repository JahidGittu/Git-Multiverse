package services

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var workspaceSlugNonAlnum = regexp.MustCompile(`[^a-z0-9-]+`)

// CreateWorkspaceInput configures a local Personal, Client, or Organization workspace isolation boundary.
type CreateWorkspaceInput struct {
	Name               string `json:"name"`
	Kind               string `json:"kind"`               // personal | organization | client
	RootPath           string `json:"rootPath,omitempty"` // optional local folder boundary
	DefaultAccountName string `json:"defaultAccountName,omitempty"`
	SyncPolicyHint     string `json:"syncPolicyHint,omitempty"` // paused | isolated | inherit
}

func slugifyWorkspaceName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, "_", "-")
	s = workspaceSlugNonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "workspace"
	}
	return s
}

func validateWorkspaceRootPath(rawRoot string) (string, error) {
	trimmed := strings.TrimSpace(rawRoot)
	if trimmed == "" {
		return "", nil
	}
	display, key := CanonicalizeContextPath(trimmed)
	if display == "" || key == "" {
		return "", errors.New("invalid workspace root path")
	}
	cleanTrim := strings.TrimRight(key, "/")
	if cleanTrim == "" || (len(cleanTrim) == 2 && cleanTrim[1] == ':') {
		return "", fmt.Errorf("refusing drive/filesystem root %q as a workspace boundary; choose a dedicated folder", display)
	}
	if home, err := expandHomePath("~"); err == nil && home != "" {
		_, homeKey := CanonicalizeContextPath(home)
		if homeKey != "" && strings.TrimRight(homeKey, "/") == cleanTrim {
			return "", errors.New("refusing your home directory root as a workspace boundary; choose a project subfolder")
		}
	}
	return display, nil
}

func isReadOnlySQLiteDB(ctx context.Context, db *gorm.DB) bool {
	if db == nil {
		return false
	}
	var ro int
	if err := db.WithContext(ctx).Raw("PRAGMA query_only").Scan(&ro).Error; err == nil && ro != 0 {
		return true
	}
	return false
}

func defaultPersonalWorkspaceModel(userID uuid.UUID) *models.Workspace {
	return &models.Workspace{
		ID:                uuid.Nil,
		OwnerUserID:       userID,
		Name:              "Personal",
		Slug:              "personal",
		Kind:              models.WorkspaceKindPersonal,
		SyncPolicyHint:    models.WorkspaceSyncPaused,
		IsDefaultPersonal: true,
		IsActive:          true,
	}
}

// EnsurePersonalWorkspace guarantees that userID has an active Personal workspace and owner membership.
// On read-only SQLite handles (mode=ro), it never attempts DB writes and returns a virtual Personal descriptor when none is persisted yet.
func EnsurePersonalWorkspace(ctx context.Context, db *gorm.DB, userID uuid.UUID) (*models.Workspace, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	readOnly := isReadOnlySQLiteDB(ctx, db)
	if userID == uuid.Nil {
		if guest, gErr := repository.NewUserRepository(db).FindGuest(ctx); gErr == nil && guest != nil {
			userID = guest.ID
		} else if readOnly {
			return defaultPersonalWorkspaceModel(uuid.Nil), nil
		} else {
			guest, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
			if err != nil {
				return nil, err
			}
			userID = guest.ID
		}
	}

	var existing models.Workspace
	err := db.WithContext(ctx).Where("owner_user_id = ? AND is_default_personal = ?", userID, true).First(&existing).Error
	if err == nil {
		if !readOnly {
			ensureWorkspaceMembershipTx(ctx, db, existing.ID, userID, models.WorkspaceRoleOwner, models.MembershipStatusActive)
		}
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if readOnly {
		return defaultPersonalWorkspaceModel(userID), nil
	}

	ws := models.Workspace{
		ID:                uuid.New(),
		OwnerUserID:       userID,
		Name:              "Personal",
		Slug:              "personal",
		Kind:              models.WorkspaceKindPersonal,
		SyncPolicyHint:    models.WorkspaceSyncPaused,
		IsDefaultPersonal: true,
		IsActive:          true,
	}
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var raceCheck models.Workspace
		if tx.Where("owner_user_id = ? AND is_default_personal = ?", userID, true).First(&raceCheck).Error == nil {
			ws = raceCheck
			return nil
		}
		if err := tx.Create(&ws).Error; err != nil {
			return err
		}
		return tx.Create(&models.WorkspaceMembership{
			ID:          uuid.New(),
			WorkspaceID: ws.ID,
			UserID:      userID,
			Role:        models.WorkspaceRoleOwner,
			Status:      models.MembershipStatusActive,
		}).Error
	}); err != nil {
		return nil, err
	}
	return &ws, nil
}

func ensureWorkspaceMembershipTx(ctx context.Context, db *gorm.DB, wsID, userID uuid.UUID, role, status string) {
	var m models.WorkspaceMembership
	if err := db.WithContext(ctx).Where("workspace_id = ? AND user_id = ?", wsID, userID).First(&m).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		_ = db.WithContext(ctx).Create(&models.WorkspaceMembership{
			ID:          uuid.New(),
			WorkspaceID: wsID,
			UserID:      userID,
			Role:        role,
			Status:      status,
		}).Error
	}
}

// CreateWorkspace creates a new isolated Workspace with explicit root validation and owner/head membership.
func CreateWorkspace(ctx context.Context, db *gorm.DB, userID uuid.UUID, input CreateWorkspaceInput) (*models.WorkspaceSummary, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := EnsurePersonalWorkspace(ctx, db, userID); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, errors.New("workspace name is required")
	}
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	switch kind {
	case "", models.WorkspaceKindClient, models.WorkspaceKindOrganization, models.WorkspaceKindPersonal:
		if kind == "" {
			kind = models.WorkspaceKindOrganization
		}
	default:
		return nil, fmt.Errorf("invalid workspace kind %q (use personal, organization, or client)", input.Kind)
	}

	syncHint := strings.ToLower(strings.TrimSpace(input.SyncPolicyHint))
	switch syncHint {
	case "", models.WorkspaceSyncPaused, models.WorkspaceSyncIsolated, models.WorkspaceSyncInherit:
		if syncHint == "" {
			if kind == models.WorkspaceKindClient || kind == models.WorkspaceKindOrganization {
				syncHint = models.WorkspaceSyncIsolated
			} else {
				syncHint = models.WorkspaceSyncPaused
			}
		}
	default:
		return nil, fmt.Errorf("invalid syncPolicyHint %q (use paused, isolated, or inherit)", input.SyncPolicyHint)
	}

	rootPath, err := validateWorkspaceRootPath(input.RootPath)
	if err != nil {
		return nil, err
	}

	var defaultAccID *uuid.UUID
	defaultAccName := strings.TrimSpace(input.DefaultAccountName)
	if defaultAccName != "" {
		acc, aErr := lookupAccountDeterministic(db, ctx, userID, defaultAccName)
		if aErr != nil {
			return nil, fmt.Errorf("default account %q not found: %w", defaultAccName, aErr)
		}
		defaultAccID = &acc.ID
		defaultAccName = acc.Name
	}

	baseSlug := slugifyWorkspaceName(name)
	slug := baseSlug
	for suffix := 2; ; suffix++ {
		var count int64
		_ = db.WithContext(ctx).Model(&models.Workspace{}).Where("owner_user_id = ? AND slug = ?", userID, slug).Count(&count).Error
		if count == 0 {
			break
		}
		slug = fmt.Sprintf("%s-%d", baseSlug, suffix)
	}

	role := models.WorkspaceRoleOwner
	if kind == models.WorkspaceKindOrganization || kind == models.WorkspaceKindClient {
		role = models.WorkspaceRoleHead
	}

	ws := models.Workspace{
		ID:                 uuid.New(),
		OwnerUserID:        userID,
		Name:               name,
		Slug:               slug,
		Kind:               kind,
		RootPath:           rootPath,
		DefaultAccountID:   defaultAccID,
		DefaultAccountName: defaultAccName,
		SyncPolicyHint:     syncHint,
		IsDefaultPersonal:  false,
		IsActive:           true,
	}
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&ws).Error; err != nil {
			return err
		}
		return tx.Create(&models.WorkspaceMembership{
			ID:          uuid.New(),
			WorkspaceID: ws.ID,
			UserID:      userID,
			Role:        role,
			Status:      models.MembershipStatusActive,
		}).Error
	}); err != nil {
		return nil, err
	}

	return &models.WorkspaceSummary{
		ID:                 ws.ID.String(),
		Name:               ws.Name,
		Slug:               ws.Slug,
		Kind:               ws.Kind,
		RootPath:           ws.RootPath,
		DefaultAccountName: ws.DefaultAccountName,
		SyncPolicyHint:     ws.SyncPolicyHint,
		IsDefaultPersonal:  ws.IsDefaultPersonal,
		Role:               role,
		MembershipStatus:   models.MembershipStatusActive,
		BoundRepoCount:     0,
	}, nil
}

// ListWorkspaces lists all workspaces accessible to userID alongside role, lifecycle status, and bound repo counts.
func ListWorkspaces(ctx context.Context, db *gorm.DB, userID uuid.UUID) ([]models.WorkspaceSummary, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	personalWS, err := EnsurePersonalWorkspace(ctx, db, userID)
	if err != nil {
		return nil, err
	}
	if userID == uuid.Nil && personalWS != nil {
		userID = personalWS.OwnerUserID
	}

	var workspaces []models.Workspace
	if userID != uuid.Nil {
		if err := db.WithContext(ctx).Where("owner_user_id = ? AND is_active = ?", userID, true).
			Order("is_default_personal DESC, created_at ASC").
			Find(&workspaces).Error; err != nil {
			return nil, err
		}
	}

	out := make([]models.WorkspaceSummary, 0, len(workspaces)+1)
	hasPersonal := false
	for _, ws := range workspaces {
		if ws.IsDefaultPersonal {
			hasPersonal = true
		}
		role := models.WorkspaceRoleOwner
		status := models.MembershipStatusActive
		var m models.WorkspaceMembership
		if db.WithContext(ctx).Where("workspace_id = ? AND user_id = ?", ws.ID, userID).First(&m).Error == nil {
			role = m.Role
			status = m.Status
		}
		var repoCount int64
		_ = db.WithContext(ctx).Model(&models.WorkspaceRepoBinding{}).Where("workspace_id = ? AND user_id = ?", ws.ID, userID).Count(&repoCount).Error

		out = append(out, models.WorkspaceSummary{
			ID:                 ws.ID.String(),
			Name:               ws.Name,
			Slug:               ws.Slug,
			Kind:               ws.Kind,
			RootPath:           ws.RootPath,
			DefaultAccountName: ws.DefaultAccountName,
			SyncPolicyHint:     ws.SyncPolicyHint,
			IsDefaultPersonal:  ws.IsDefaultPersonal,
			Role:               role,
			MembershipStatus:   status,
			BoundRepoCount:     int(repoCount),
		})
	}
	if !hasPersonal && personalWS != nil {
		out = append([]models.WorkspaceSummary{{
			ID:                "personal",
			Name:              personalWS.Name,
			Slug:              personalWS.Slug,
			Kind:              personalWS.Kind,
			SyncPolicyHint:    personalWS.SyncPolicyHint,
			IsDefaultPersonal: true,
			Role:              models.WorkspaceRoleOwner,
			MembershipStatus:  models.MembershipStatusActive,
			BoundRepoCount:    0,
		}}, out...)
	}
	return out, nil
}

// AssignRepoToWorkspace binds a canonical repository (and its linked worktree common-dir) to workspaceIdentifier.
func AssignRepoToWorkspace(ctx context.Context, db *gorm.DB, userID uuid.UUID, repoPath, workspaceIdentifier, accountName string, markExternal bool) (*models.WorkspaceRepoBinding, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := EnsurePersonalWorkspace(ctx, db, userID); err != nil {
		return nil, err
	}

	cleanRepo, err := ValidateSafeDirectoryPath(repoPath)
	if err != nil {
		return nil, err
	}
	gitInfo, gErr := pkgGit.ResolveGitDir(cleanRepo)
	if gErr != nil || gitInfo == nil {
		return nil, fmt.Errorf("not a valid Git repository or worktree: %s", filepath.Base(cleanRepo))
	}
	_, canonicalKey := CanonicalizeContextPath(gitInfo.TopLevel)
	_, commonKey := CanonicalizeContextPath(gitInfo.CommonDir)

	now := time.Now().UTC()
	ws, _, wErr := lookupActiveWorkspaceForUser(ctx, db, userID, workspaceIdentifier, now)
	if wErr != nil {
		return nil, wErr
	}

	var accountID *uuid.UUID
	cleanAcctName := ""
	if !markExternal && strings.TrimSpace(accountName) != "" {
		acc, aErr := lookupAccountDeterministic(db, ctx, userID, accountName)
		if aErr != nil {
			return nil, fmt.Errorf("account %q not found: %w", accountName, aErr)
		}
		accountID = &acc.ID
		cleanAcctName = acc.Name
	}

	var existing models.WorkspaceRepoBinding
	findErr := db.WithContext(ctx).Where("user_id = ? AND repo_canonical_path = ?", userID, canonicalKey).First(&existing).Error
	if errors.Is(findErr, gorm.ErrRecordNotFound) {
		binding := models.WorkspaceRepoBinding{
			ID:                uuid.New(),
			WorkspaceID:       ws.ID,
			UserID:            userID,
			RepoCanonicalPath: canonicalKey,
			GitCommonDir:      commonKey,
			AccountID:         accountID,
			AccountName:       cleanAcctName,
			IsExternal:        markExternal,
		}
		if err := db.WithContext(ctx).Create(&binding).Error; err != nil {
			return nil, err
		}
		return &binding, nil
	}
	if findErr != nil {
		return nil, findErr
	}

	existing.WorkspaceID = ws.ID
	existing.GitCommonDir = commonKey
	existing.AccountID = accountID
	existing.AccountName = cleanAcctName
	existing.IsExternal = markExternal
	if err := db.WithContext(ctx).Save(&existing).Error; err != nil {
		return nil, err
	}
	return &existing, nil
}

// UpdateWorkspaceMembershipStatus updates lifecycle status (active | suspended | expired | revoked) for membership checks.
func UpdateWorkspaceMembershipStatus(ctx context.Context, db *gorm.DB, workspaceID, userID uuid.UUID, status string, expiresAt *time.Time) error {
	if db == nil {
		return errors.New("database unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	normStatus := strings.ToLower(strings.TrimSpace(status))
	switch normStatus {
	case models.MembershipStatusInvited, models.MembershipStatusActive, models.MembershipStatusSuspended, models.MembershipStatusExpired, models.MembershipStatusRevoked:
	default:
		return fmt.Errorf("invalid workspace membership status %q", status)
	}
	res := db.WithContext(ctx).Model(&models.WorkspaceMembership{}).
		Where("workspace_id = ? AND user_id = ?", workspaceID, userID).
		Updates(map[string]any{
			"status":     normStatus,
			"expires_at": expiresAt,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("membership not found for workspace %s", workspaceID)
	}
	return nil
}
