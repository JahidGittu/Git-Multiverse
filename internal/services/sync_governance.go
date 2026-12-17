package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// UpsertWorkspaceSyncRouteInput configures per-workspace allowed sync routes, destination
// allowlists, offline manifest freshness enforcement, and .env handoff permission.
type UpsertWorkspaceSyncRouteInput struct {
	AllowedDestinations   []string `json:"allowedDestinations"`
	AllowedGitHubAccounts []string `json:"allowedGitHubAccounts"`
	AllowedSyncFolders    []string `json:"allowedSyncFolders"`
	AllowProRelay         bool     `json:"allowProRelay"`
	AllowEnvInHandoff     bool     `json:"allowEnvInHandoff"`
	RequireFreshManifest  bool     `json:"requireFreshManifest"`
}

// WorkspaceSyncPolicySummary describes the resolved workspace sync route policy for CLI & UI.
type WorkspaceSyncPolicySummary struct {
	WorkspaceID           string    `json:"workspaceId"`
	WorkspaceSlug         string    `json:"workspaceSlug"`
	WorkspaceKind         string    `json:"workspaceKind"`
	SyncPolicyHint        string    `json:"syncPolicyHint"`
	AllowedDestinations   []string  `json:"allowedDestinations"`
	AllowedGitHubAccounts []string  `json:"allowedGitHubAccounts"`
	AllowedSyncFolders    []string  `json:"allowedSyncFolders"`
	AllowProRelay         bool      `json:"allowProRelay"`
	AllowEnvInHandoff     bool      `json:"allowEnvInHandoff"`
	RequireFreshManifest  bool      `json:"requireFreshManifest"`
	PolicyVersion         int       `json:"policyVersion"`
	IsCustomPolicy        bool      `json:"isCustomPolicy"`
	UpdatedAt             time.Time `json:"updatedAt,omitempty"`
}

// WorkspaceTrustRefreshResult reports offline-reconnection trust/manifest validation results (Sec. 10.4).
type WorkspaceTrustRefreshResult struct {
	WorkspaceID        string    `json:"workspaceId"`
	WorkspaceSlug      string    `json:"workspaceSlug"`
	MembershipActive   bool      `json:"membershipActive"`
	HasManifest        bool      `json:"hasManifest"`
	ManifestValid      bool      `json:"manifestValid"`
	ManifestSequence   uint64    `json:"manifestSequence,omitempty"`
	ManifestExpiresAt  string    `json:"manifestExpiresAt,omitempty"`
	ManifestError      string    `json:"manifestError,omitempty"`
	TrustedDeviceCount int       `json:"trustedDeviceCount"`
	RevokedDeviceCount int       `json:"revokedDeviceCount"`
	RefreshedAt        time.Time `json:"refreshedAt"`
}

// WorkspaceSyncDecision captures resolved workspace route constraints for one transfer.
type WorkspaceSyncDecision struct {
	Context                   *RepoContextResult
	RouteRecord               *models.WorkspaceSyncRoute
	AllowedDestinations       map[string]bool
	AllowedGitHubAccounts     map[string]bool
	AllowedSyncFolderKeys     map[string]bool
	HasGitHubAccountAllowlist bool
	HasSyncFolderAllowlist    bool
	EnforceWorkspaceDevices   bool
	WorkspaceRecipientSpecs   []string
}

func defaultWorkspaceSyncRoute(ws *models.Workspace) *models.WorkspaceSyncRoute {
	if ws == nil {
		return nil
	}
	if strings.EqualFold(ws.SyncPolicyHint, models.WorkspaceSyncPaused) {
		return &models.WorkspaceSyncRoute{
			WorkspaceID:         ws.ID,
			AllowedDestinations: "",
			AllowProRelay:       false,
			AllowEnvInHandoff:   false,
			PolicyVersion:       1,
		}
	}
	isRestrictedTenant := ws.Kind == models.WorkspaceKindClient ||
		ws.Kind == models.WorkspaceKindOrganization ||
		strings.EqualFold(ws.SyncPolicyHint, models.WorkspaceSyncIsolated)
	if isRestrictedTenant {
		allowedAccts := ""
		if strings.TrimSpace(ws.DefaultAccountName) != "" {
			allowedAccts = strings.TrimSpace(ws.DefaultAccountName)
		}
		return &models.WorkspaceSyncRoute{
			WorkspaceID:           ws.ID,
			AllowedDestinations:   models.SyncRouteLANDirect + "," + models.SyncRouteGitHubVault,
			AllowedGitHubAccounts: allowedAccts,
			AllowProRelay:         false,
			AllowEnvInHandoff:     false,
			PolicyVersion:         1,
		}
	}
	return &models.WorkspaceSyncRoute{
		WorkspaceID:         ws.ID,
		AllowedDestinations: models.SyncRouteLANDirect + "," + models.SyncRouteGitHubVault + "," + models.SyncRouteSyncFolder,
		AllowProRelay:       false,
		AllowEnvInHandoff:   true,
		PolicyVersion:       1,
	}
}

func parseSyncRouteCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if !seen[key] {
			seen[key] = true
			out = append(out, trimmed)
		}
	}
	return out
}

func sanitizeAllowedDestinations(dests []string, allowProRelay bool) ([]string, error) {
	seen := make(map[string]bool, len(dests))
	out := make([]string, 0, len(dests))
	for _, d := range dests {
		norm := strings.ToLower(strings.TrimSpace(d))
		if norm == "" {
			continue
		}
		switch norm {
		case models.SyncRouteLANDirect, models.SyncRouteGitHubVault, models.SyncRouteSyncFolder, models.SyncRouteProRelay:
		default:
			return nil, fmt.Errorf("unsupported sync destination %q (allowed: lan-direct, github-vault, sync-folder, pro-relay)", d)
		}
		if norm == models.SyncRouteProRelay && !allowProRelay {
			continue
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	if allowProRelay && !seen[models.SyncRouteProRelay] {
		out = append(out, models.SyncRouteProRelay)
	}
	sort.Strings(out)
	return out, nil
}

func loadEffectiveWorkspaceSyncRoute(ctx context.Context, db *gorm.DB, ws *models.Workspace) (*models.WorkspaceSyncRoute, bool) {
	if ws == nil {
		return nil, false
	}
	if db != nil {
		var rec models.WorkspaceSyncRoute
		if err := db.WithContext(ctx).Where("workspace_id = ?", ws.ID).First(&rec).Error; err == nil {
			return &rec, true
		}
	}
	return defaultWorkspaceSyncRoute(ws), false
}

// GetWorkspaceSyncPolicy resolves the effective sync routing & allowlist policy for one workspace.
func GetWorkspaceSyncPolicy(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string) (*WorkspaceSyncPolicySummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	rec, custom := loadEffectiveWorkspaceSyncRoute(ctx, db, ws)
	return &WorkspaceSyncPolicySummary{
		WorkspaceID:           ws.ID.String(),
		WorkspaceSlug:         ws.Slug,
		WorkspaceKind:         ws.Kind,
		SyncPolicyHint:        ws.SyncPolicyHint,
		AllowedDestinations:   parseSyncRouteCSV(rec.AllowedDestinations),
		AllowedGitHubAccounts: parseSyncRouteCSV(rec.AllowedGitHubAccounts),
		AllowedSyncFolders:    parseSyncRouteCSV(rec.AllowedSyncFolders),
		AllowProRelay:         rec.AllowProRelay,
		AllowEnvInHandoff:     rec.AllowEnvInHandoff,
		RequireFreshManifest:  rec.RequireFreshManifest,
		PolicyVersion:         rec.PolicyVersion,
		IsCustomPolicy:        custom,
		UpdatedAt:             rec.UpdatedAt,
	}, nil
}

// UpsertWorkspaceSyncPolicy authorizes via AuthorizationEngine and persists per-workspace sync destination rules.
func UpsertWorkspaceSyncPolicy(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent string, input UpsertWorkspaceSyncRouteInput) (*WorkspaceSyncPolicySummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if actorID == uuid.Nil {
		actorID = ws.OwnerUserID
	}

	dec, aErr := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: actorID,
		Action:        models.PermWorkspaceSettingsManage,
		WorkspaceID:   ws.ID,
		ResourceType:  models.ScopeTypeWorkspace,
		ResourceID:    ws.ID.String(),
	})
	if aErr != nil {
		return nil, aErr
	}
	if !dec.Allowed {
		return nil, fmt.Errorf("%w: %s", ErrContextAccessDenied, dec.Explanation)
	}

	dests, err := sanitizeAllowedDestinations(input.AllowedDestinations, input.AllowProRelay)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(ws.SyncPolicyHint, models.WorkspaceSyncPaused) && len(dests) > 0 {
		return nil, fmt.Errorf("workspace %q has SyncPolicyHint='paused'; update workspace sync policy before enabling destinations", ws.Slug)
	}

	cleanFolders := make([]string, 0, len(input.AllowedSyncFolders))
	seenFolders := make(map[string]bool)
	for _, f := range input.AllowedSyncFolders {
		trimmed := strings.TrimSpace(f)
		if trimmed == "" {
			continue
		}
		safeDir, dErr := ValidateSafeDirectoryPath(trimmed)
		if dErr != nil {
			return nil, fmt.Errorf("invalid allowed sync folder %q: %w", trimmed, dErr)
		}
		_, key := CanonicalizeContextPath(safeDir)
		if key != "" && !seenFolders[key] {
			seenFolders[key] = true
			cleanFolders = append(cleanFolders, safeDir)
		}
	}

	cleanAccts := make([]string, 0, len(input.AllowedGitHubAccounts))
	seenAccts := make(map[string]bool)
	for _, a := range input.AllowedGitHubAccounts {
		trimmed := strings.TrimSpace(a)
		if trimmed == "" {
			continue
		}
		low := strings.ToLower(trimmed)
		if !seenAccts[low] {
			seenAccts[low] = true
			cleanAccts = append(cleanAccts, trimmed)
		}
	}

	var existing models.WorkspaceSyncRoute
	findErr := db.WithContext(ctx).Where("workspace_id = ?", ws.ID).First(&existing).Error
	isNew := findErr != nil
	if isNew {
		existing = models.WorkspaceSyncRoute{
			ID:            uuid.New(),
			WorkspaceID:   ws.ID,
			PolicyVersion: 1,
		}
	} else {
		existing.PolicyVersion++
	}
	existing.AllowedDestinations = strings.Join(dests, ",")
	existing.AllowedGitHubAccounts = strings.Join(cleanAccts, ",")
	existing.AllowedSyncFolders = strings.Join(cleanFolders, ",")
	existing.AllowProRelay = input.AllowProRelay
	existing.AllowEnvInHandoff = input.AllowEnvInHandoff
	existing.RequireFreshManifest = input.RequireFreshManifest
	existing.UpdatedByUserID = actorID

	if isNew {
		if err := db.WithContext(ctx).Create(&existing).Error; err != nil {
			return nil, err
		}
	} else {
		if err := db.WithContext(ctx).Save(&existing).Error; err != nil {
			return nil, err
		}
	}

	_ = db.WithContext(ctx).Create(&models.AuditLog{
		ID:           uuid.New(),
		UserID:       &actorID,
		Action:       "workspace.sync_route.updated",
		ResourceType: models.ScopeTypeWorkspace,
		ResourceID:   &ws.ID,
		NewValue: models.MapJSON{
			"allowedDestinations":  existing.AllowedDestinations,
			"requireFreshManifest": existing.RequireFreshManifest,
			"allowEnvInHandoff":    existing.AllowEnvInHandoff,
			"policyVersion":        existing.PolicyVersion,
		},
		Status: "success",
	}).Error

	return GetWorkspaceSyncPolicy(ctx, db, actorID, ws.ID.String())
}

// RefreshWorkspaceTrustBeforeSync re-validates membership, signed manifest freshness/anti-rollback
// (including optional repo manifest import), and trusted device state after offline reconnection (Sec. 10.4).
func RefreshWorkspaceTrustBeforeSync(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent, repoDir string) (*WorkspaceTrustRefreshResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if userID == uuid.Nil {
		userID = ws.OwnerUserID
	}

	now := time.Now().UTC()
	res := &WorkspaceTrustRefreshResult{
		WorkspaceID:      ws.ID.String(),
		WorkspaceSlug:    ws.Slug,
		MembershipActive: true,
		RefreshedAt:      now,
	}

	// If repoDir contains a signed manifest file, verify against pinned state and record if newer valid sequence.
	if strings.TrimSpace(repoDir) != "" {
		manifestPath := filepath.Join(filepath.Clean(repoDir), filepath.FromSlash(repoManifestRelPath))
		if _, sErr := os.Stat(manifestPath); sErr == nil {
			env, vErr := VerifyRepoManifestFile(ctx, db, repoDir)
			if vErr != nil {
				res.HasManifest = env != nil
				res.ManifestValid = false
				res.ManifestError = vErr.Error()
				return res, fmt.Errorf("repo manifest verification failed during trust refresh: %w", vErr)
			}
			if env != nil && strings.EqualFold(env.Payload.WorkspaceID, ws.ID.String()) {
				var existing models.SignedManifestRecord
				if db.WithContext(ctx).Where("workspace_id = ? AND sequence = ?", ws.ID, env.Payload.Sequence).First(&existing).Error != nil {
					if raw, mErr := json.MarshalIndent(env, "", "  "); mErr == nil {
						_ = db.WithContext(ctx).Create(&models.SignedManifestRecord{
							ID:           uuid.New(),
							WorkspaceID:  ws.ID,
							Sequence:     env.Payload.Sequence,
							PrevHash:     env.Payload.PrevHash,
							PayloadHash:  env.CanonicalDigest,
							Threshold:    env.Payload.Threshold,
							IssuedAt:     env.Payload.IssuedAt,
							ExpiresAt:    env.Payload.ExpiresAt,
							ManifestJSON: string(raw),
							IsTrusted:    true,
						}).Error
					}
				}
			}
		}
	}

	var latest models.SignedManifestRecord
	if db.WithContext(ctx).Where("workspace_id = ? AND is_trusted = ?", ws.ID, true).Order("sequence DESC").First(&latest).Error == nil {
		res.HasManifest = true
		res.ManifestSequence = latest.Sequence
		res.ManifestExpiresAt = latest.ExpiresAt.Format(time.RFC3339)

		var env SignedWorkspaceManifest
		if uErr := json.Unmarshal([]byte(latest.ManifestJSON), &env); uErr != nil {
			res.ManifestValid = false
			res.ManifestError = uErr.Error()
		} else if _, vErr := VerifySignedWorkspaceManifest(&env, nil, now); vErr != nil {
			res.ManifestValid = false
			res.ManifestError = vErr.Error()
		} else {
			res.ManifestValid = true
		}
	}

	var devs []models.EnrolledVaultDevice
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&devs).Error
	for _, d := range devs {
		switch d.Status {
		case models.VaultDeviceTrusted:
			res.TrustedDeviceCount++
		case models.VaultDeviceRevoked:
			res.RevokedDeviceCount++
		}
	}

	_ = db.WithContext(ctx).Create(&models.AuditLog{
		ID:           uuid.New(),
		UserID:       &userID,
		Action:       "workspace.trust.refreshed",
		ResourceType: models.ScopeTypeWorkspace,
		ResourceID:   &ws.ID,
		NewValue: models.MapJSON{
			"hasManifest":        res.HasManifest,
			"manifestValid":      res.ManifestValid,
			"manifestSequence":   res.ManifestSequence,
			"trustedDeviceCount": res.TrustedDeviceCount,
		},
		Status: "success",
	}).Error

	return res, nil
}

func validateWorkspaceFreshManifestGate(ctx context.Context, db *gorm.DB, ws *models.Workspace, now time.Time) error {
	if db == nil || ws == nil {
		return errors.New("workspace trust store unavailable for fresh manifest check")
	}
	var latest models.SignedManifestRecord
	if err := db.WithContext(ctx).Where("workspace_id = ? AND is_trusted = ?", ws.ID, true).Order("sequence DESC").First(&latest).Error; err != nil {
		return fmt.Errorf("sync blocked: workspace %q requires a verified, non-expired signed manifest before sync (issue or refresh manifest first)", ws.Slug)
	}
	var env SignedWorkspaceManifest
	if err := json.Unmarshal([]byte(latest.ManifestJSON), &env); err != nil {
		return fmt.Errorf("sync blocked: workspace %q stored manifest is malformed (%w)", ws.Slug, err)
	}
	if _, vErr := VerifySignedWorkspaceManifest(&env, nil, now); vErr != nil {
		return fmt.Errorf("sync blocked: workspace %q signed manifest failed freshness verification (%w)", ws.Slug, vErr)
	}
	return nil
}

// AllowRoute reports whether route (lan-direct, github-vault, sync-folder, pro-relay) is allowed by workspace policy.
func (d *WorkspaceSyncDecision) AllowRoute(route string) bool {
	if d == nil || d.RouteRecord == nil {
		return true
	}
	return d.AllowedDestinations[strings.ToLower(strings.TrimSpace(route))]
}

// IsGitHubAccountAllowed checks account allowlist compliance inside a governed workspace.
func (d *WorkspaceSyncDecision) IsGitHubAccountAllowed(acctName, username string) bool {
	if d == nil || !d.HasGitHubAccountAllowlist {
		return true
	}
	if acctName != "" && d.AllowedGitHubAccounts[strings.ToLower(strings.TrimSpace(acctName))] {
		return true
	}
	if username != "" && d.AllowedGitHubAccounts[strings.ToLower(strings.TrimSpace(username))] {
		return true
	}
	return false
}

// IsSyncFolderAllowed validates canonical sync folder allowlists and blocks unallowlisted folders in isolated tenants.
func (d *WorkspaceSyncDecision) IsSyncFolderAllowed(folder string) bool {
	if d == nil || d.RouteRecord == nil {
		return true
	}
	if !d.AllowRoute(models.SyncRouteSyncFolder) {
		return false
	}
	if !d.HasSyncFolderAllowlist {
		// Isolated client/org workspaces without an explicit approved folder allowlist refuse sync folders.
		if d.Context != nil && d.Context.Workspace != nil &&
			(d.Context.Workspace.Kind != models.WorkspaceKindPersonal ||
				strings.EqualFold(d.Context.Workspace.SyncPolicyHint, models.WorkspaceSyncIsolated)) {
			return false
		}
		return true
	}
	safeDir, err := ValidateSafeDirectoryPath(folder)
	if err != nil {
		return false
	}
	_, candKey := CanonicalizeContextPath(safeDir)
	return candKey != "" && d.AllowedSyncFolderKeys[candKey]
}

// EvaluateWorkspaceSyncDecision runs base sync authorization plus workspace destination allowlist,
// offline manifest freshness, .env handoff gating, and scoped workspace device recipients.
func EvaluateWorkspaceSyncDecision(
	ctx context.Context,
	db *gorm.DB,
	userID uuid.UUID,
	cfg SyncConfig,
	repoDir string,
	targetPeerAddr string,
	includeEnv bool,
	allowOneOffUnwatched bool,
) (*WorkspaceSyncDecision, error) {
	ctxRes, authErr := AuthorizeSyncWithContext(ctx, db, userID, cfg, repoDir, targetPeerAddr, allowOneOffUnwatched)
	if authErr != nil {
		return nil, authErr
	}
	dec := &WorkspaceSyncDecision{
		Context:               ctxRes,
		AllowedDestinations:   make(map[string]bool),
		AllowedGitHubAccounts: make(map[string]bool),
		AllowedSyncFolderKeys: make(map[string]bool),
	}
	if ctxRes == nil || ctxRes.Workspace == nil || db == nil {
		return dec, nil
	}

	ws := ctxRes.Workspace
	routeRec, custom := loadEffectiveWorkspaceSyncRoute(ctx, db, ws)
	dec.RouteRecord = routeRec
	for _, dest := range parseSyncRouteCSV(routeRec.AllowedDestinations) {
		dec.AllowedDestinations[strings.ToLower(dest)] = true
	}
	if routeRec.AllowProRelay {
		dec.AllowedDestinations[models.SyncRouteProRelay] = true
	}
	for _, acct := range parseSyncRouteCSV(routeRec.AllowedGitHubAccounts) {
		dec.AllowedGitHubAccounts[strings.ToLower(acct)] = true
		dec.HasGitHubAccountAllowlist = true
	}
	for _, f := range parseSyncRouteCSV(routeRec.AllowedSyncFolders) {
		if safeDir, err := ValidateSafeDirectoryPath(f); err == nil {
			_, key := CanonicalizeContextPath(safeDir)
			if key != "" {
				dec.AllowedSyncFolderKeys[key] = true
				dec.HasSyncFolderAllowlist = true
			}
		}
	}

	// Enforce offline freshness gate (Sec. 10.4)
	if routeRec.RequireFreshManifest {
		if fErr := validateWorkspaceFreshManifestGate(ctx, db, ws, time.Now().UTC()); fErr != nil {
			return dec, fErr
		}
	}

	// Enforce .env handoff policy when custom policy explicitly configured or restricted org/client with no env opt-in.
	if includeEnv && !routeRec.AllowEnvInHandoff {
		return dec, fmt.Errorf("sync refused by workspace %q policy: plaintext .env handoff inside snapshots is disabled (use Vault v3 with explicit Access Lease instead)", ws.Name)
	}

	// Validate explicit single-route choices immediately for clear errors.
	switch cfg.Policy {
	case RoutingPolicyLANOnly:
		if !dec.AllowRoute(models.SyncRouteLANDirect) {
			return dec, fmt.Errorf("sync refused by workspace %q policy: destination 'lan-direct' is not in workspace allowlist", ws.Name)
		}
	case RoutingPolicyGitHub:
		if !dec.AllowRoute(models.SyncRouteGitHubVault) {
			return dec, fmt.Errorf("sync refused by workspace %q policy: destination 'github-vault' is not in workspace allowlist", ws.Name)
		}
		if cfg.GitHubAccount != "" && !dec.IsGitHubAccountAllowed(cfg.GitHubAccount, cfg.GitHubAccount) {
			return dec, fmt.Errorf("sync refused by workspace %q policy: GitHub account %q is not in workspace allowlist", ws.Name, cfg.GitHubAccount)
		}
	case RoutingPolicyFolder:
		if !dec.AllowRoute(models.SyncRouteSyncFolder) {
			return dec, fmt.Errorf("sync refused by workspace %q policy: destination 'sync-folder' is not allowed", ws.Name)
		}
		if custom && cfg.SyncFolder != "" && !dec.IsSyncFolderAllowed(cfg.SyncFolder) {
			return dec, fmt.Errorf("sync refused by workspace %q policy: folder %q is outside allowed sync folders", ws.Name, cfg.SyncFolder)
		}
		if !custom && ws.Kind != models.WorkspaceKindPersonal && strings.EqualFold(ws.SyncPolicyHint, models.WorkspaceSyncIsolated) {
			return dec, fmt.Errorf("sync refused by isolated workspace %q: sync-folder is disabled without an explicit folder allowlist", ws.Name)
		}
	}

	// Restrictive recipient scope: Client & Organization workspaces must only wrap .gmshelf
	// for enrolled/trusted devices inside THAT workspace (plus the local device), never global personal keys.
	if ws.Kind != models.WorkspaceKindPersonal {
		dec.EnforceWorkspaceDevices = true
		dec.WorkspaceRecipientSpecs = ResolveWorkspaceTrustedVaultRecipients(ctx, db, ws.ID)
	}

	return dec, nil
}

// ValidatePullTargetAgainstWorkspace ensures incoming GitHub/Folder snapshot pulls honor destination,
// account, and fresh-manifest gates when targeting an active workspace directory.
func ValidatePullTargetAgainstWorkspace(ctx context.Context, db *gorm.DB, userID uuid.UUID, targetDir, route, accountName string) error {
	if db == nil || userID == uuid.Nil || strings.TrimSpace(targetDir) == "" {
		return nil
	}
	ctxRes, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: targetDir})
	if errors.Is(err, ErrContextAccessDenied) {
		return err
	}
	if ctxRes == nil || ctxRes.Workspace == nil {
		return nil
	}
	ws := ctxRes.Workspace
	if strings.EqualFold(ws.SyncPolicyHint, models.WorkspaceSyncPaused) {
		return fmt.Errorf("pull blocked by workspace %q policy ('paused')", ws.Name)
	}
	routeRec, _ := loadEffectiveWorkspaceSyncRoute(ctx, db, ws)
	allowed := make(map[string]bool)
	for _, d := range parseSyncRouteCSV(routeRec.AllowedDestinations) {
		allowed[strings.ToLower(d)] = true
	}
	if routeRec.AllowProRelay {
		allowed[models.SyncRouteProRelay] = true
	}
	if route != "" && !allowed[strings.ToLower(route)] {
		return fmt.Errorf("pull refused by workspace %q policy: route %q is disallowed", ws.Name, route)
	}
	if route == models.SyncRouteGitHubVault && strings.TrimSpace(accountName) != "" {
		accts := parseSyncRouteCSV(routeRec.AllowedGitHubAccounts)
		if len(accts) > 0 {
			matched := false
			for _, a := range accts {
				if strings.EqualFold(a, accountName) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("pull refused by workspace %q policy: GitHub account %q is not allowlisted", ws.Name, accountName)
			}
		}
	}
	if routeRec.RequireFreshManifest {
		if fErr := validateWorkspaceFreshManifestGate(ctx, db, ws, time.Now().UTC()); fErr != nil {
			return fErr
		}
	}
	return nil
}

// StartSyncTransferSession creates a durable resumable-transfer record before network/folder I/O begins.
func StartSyncTransferSession(
	ctx context.Context,
	db *gorm.DB,
	wsID *uuid.UUID,
	repoDir string,
	manifest ShelfManifest,
	direction string,
	route string,
	detail string,
	cipherBytes []byte,
) *models.SyncTransferSession {
	if db == nil {
		return nil
	}
	sum := sha256.Sum256(cipherBytes)
	vecBytes, _ := json.Marshal(manifest.VectorClock)
	_, canonKey := CanonicalizeContextPath(repoDir)
	if canonKey == "" {
		canonKey = filepath.ToSlash(filepath.Clean(repoDir))
	}
	sess := &models.SyncTransferSession{
		ID:                uuid.New(),
		TransferID:        "tx_" + uuid.NewString()[:12],
		WorkspaceID:       wsID,
		RepoFingerprint:   manifest.RepoFingerprint,
		RepoCanonicalPath: canonKey,
		SnapshotID:        manifest.SnapshotID,
		Direction:         direction,
		DestinationRoute:  route,
		DestinationDetail: detail,
		BaseHeadSHA:       manifest.BaseHeadSHA,
		VectorClockJSON:   string(vecBytes),
		CipherSHA256:      hex.EncodeToString(sum[:]),
		TotalBytes:        int64(len(cipherBytes)),
		ConfirmedBytes:    0,
		Status:            models.TransferStatusTransferring,
	}
	if err := db.WithContext(ctx).Create(sess).Error; err != nil {
		return nil
	}
	return sess
}

// AdvanceSyncTransferSession updates progress/completion/conflict state for resumable transfer auditability.
func AdvanceSyncTransferSession(ctx context.Context, db *gorm.DB, sess *models.SyncTransferSession, confirmedBytes int64, status, errMsg string) {
	if db == nil || sess == nil || sess.ID == uuid.Nil {
		return
	}
	sess.ConfirmedBytes = confirmedBytes
	sess.Status = status
	sess.LastError = strings.TrimSpace(errMsg)
	_ = db.WithContext(ctx).Model(&models.SyncTransferSession{}).
		Where("id = ?", sess.ID).
		Updates(map[string]any{
			"confirmed_bytes": confirmedBytes,
			"status":          status,
			"last_error":      sess.LastError,
		}).Error
}

// FindResumableSyncTransfer locates an interrupted/completed matching transfer session by fingerprint + cipher digest.
func FindResumableSyncTransfer(ctx context.Context, db *gorm.DB, repoFingerprint, cipherSHA256 string) (*models.SyncTransferSession, error) {
	if db == nil {
		return nil, nil
	}
	var sess models.SyncTransferSession
	err := db.WithContext(ctx).
		Where("repo_fingerprint = ? AND cipher_sha256 = ?", strings.TrimSpace(repoFingerprint), strings.TrimSpace(cipherSHA256)).
		Order("created_at DESC").
		First(&sess).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &sess, nil
}

// ListSyncTransferSessions returns recent multi-device transfer sessions filtered by workspace or repo path.
func ListSyncTransferSessions(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent, repoDir string, limit int) ([]models.SyncTransferSession, error) {
	if db == nil {
		return []models.SyncTransferSession{}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	q := db.WithContext(ctx).Model(&models.SyncTransferSession{})
	if strings.TrimSpace(workspaceIdent) != "" {
		ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
		if err != nil {
			return nil, err
		}
		q = q.Where("workspace_id = ?", ws.ID)
	}
	if strings.TrimSpace(repoDir) != "" {
		if _, canonKey := CanonicalizeContextPath(repoDir); canonKey != "" {
			q = q.Where("repo_canonical_path = ?", canonKey)
		}
	}
	var out []models.SyncTransferSession
	if err := q.Order("created_at DESC").Limit(limit).Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// ComputeLocalFileSHA256Hex returns lowercase SHA-256 hex for an existing non-symlink regular file.
func computeLocalFileSHA256Hex(absPath string) (string, bool) {
	info, err := os.Lstat(absPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || pkgGit.IsSymlinkOrJunction(absPath) {
		return "", false
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), true
}
