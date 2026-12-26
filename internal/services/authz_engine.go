package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Authz decision constants & machine-readable reason codes.
const (
	DecisionAllow = "ALLOW"
	DecisionDeny  = "DENY"

	ReasonAllowExplicitBinding        = "ALLOW_EXPLICIT_BINDING"
	ReasonAllowWorkspaceMembership    = "ALLOW_WORKSPACE_MEMBERSHIP"
	ReasonAllowTeamMembership         = "ALLOW_TEAM_MEMBERSHIP"
	ReasonAllowProjectGrant           = "ALLOW_PROJECT_GRANT"
	ReasonAllowAccessLease            = "ALLOW_ACCESS_LEASE"
	ReasonDenyUnauthenticated         = "DENY_UNAUTHENTICATED"
	ReasonDenyRevokedDevice           = "DENY_REVOKED_DEVICE"
	ReasonDenyUntrustedDevice         = "DENY_UNTRUSTED_DEVICE"
	ReasonDenyMembershipInactive      = "DENY_MEMBERSHIP_INACTIVE"
	ReasonDenyPolicyExplicitDeny      = "DENY_POLICY_EXPLICIT_DENY"
	ReasonDenyStaleOrMissingManifest  = "DENY_STALE_OR_MISSING_MANIFEST"
	ReasonDenySeparationOfDutiesVault = "DENY_SEPARATION_OF_DUTIES_VAULT"
	ReasonDenyAccessLeaseRequired     = "DENY_ACCESS_LEASE_REQUIRED"
	ReasonDenyNoMatchingGrant         = "DENY_NO_MATCHING_GRANT"
)

// AuthzRequest evaluates RBAC + ReBAC + ABAC conditions for a single sensitive or administrative action.
type AuthzRequest struct {
	SubjectUserID        uuid.UUID `json:"subjectUserId"`
	Action               string    `json:"action"`
	WorkspaceID          uuid.UUID `json:"workspaceId"`
	ResourceType         string    `json:"resourceType,omitempty"` // workspace | team | project | repository | vault
	ResourceID           string    `json:"resourceId,omitempty"`
	DeviceID             string    `json:"deviceId,omitempty"`
	DeviceTrusted        bool      `json:"deviceTrusted,omitempty"`
	DeviceRevoked        bool      `json:"deviceRevoked,omitempty"`
	RequireDeviceTrust   bool      `json:"requireDeviceTrust,omitempty"`
	RequireFreshManifest bool      `json:"requireFreshManifest,omitempty"`
	RequireAccessLease   bool      `json:"requireAccessLease,omitempty"`
	Environment          string    `json:"environment,omitempty"`
	Now                  time.Time `json:"now,omitempty"`
}

// AuthzDecision is the canonical policy verdict returned across CLI, Wails desktop, and sync/vault gates.
type AuthzDecision struct {
	Allowed     bool   `json:"allowed"`
	Decision    string `json:"decision"` // ALLOW | DENY
	ReasonCode  string `json:"reasonCode"`
	Explanation string `json:"explanation"`
	Action      string `json:"action"`
	Source      string `json:"source,omitempty"`
}

func denyDecision(action, code, explanation string) *AuthzDecision {
	return &AuthzDecision{
		Allowed:     false,
		Decision:    DecisionDeny,
		ReasonCode:  code,
		Explanation: explanation,
		Action:      action,
	}
}

func allowDecision(action, code, source, explanation string) *AuthzDecision {
	return &AuthzDecision{
		Allowed:     true,
		Decision:    DecisionAllow,
		ReasonCode:  code,
		Explanation: explanation,
		Action:      action,
		Source:      source,
	}
}

// RolePermissions expands a canonical role definition into its granted permission vocabulary.
// Normative Rule (ARCHITECTURE_SPEC_V1 Sec 7.1): Admin roles (workspace.owner, head, admin, team.lead)
// NEVER implicitly grant vault.secret.decrypt or vault.secret.rotate.
func RolePermissions(role string) []string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case models.RoleDefWorkspaceOwner, models.WorkspaceRoleOwner, models.WorkspaceRoleHead:
		return []string{
			models.PermWorkspaceRead,
			models.PermWorkspaceSettingsManage,
			models.PermWorkspaceMemberInvite,
			models.PermTeamRead,
			models.PermTeamMemberManage,
			models.PermProjectRead,
			models.PermProjectManage,
			models.PermProjectShare,
			models.PermRepoRead,
			models.PermRepoPush,
			models.PermRepoAdmin,
			models.PermVaultMetadataRead,
			models.PermVaultAccessApprove,
			models.PermDeviceEnroll,
			models.PermDeviceRevoke,
			models.PermPolicyRead,
			models.PermPolicyManage,
		}
	case models.RoleDefWorkspaceAdmin, models.WorkspaceRoleAdmin:
		return []string{
			models.PermWorkspaceRead,
			models.PermWorkspaceSettingsManage,
			models.PermWorkspaceMemberInvite,
			models.PermTeamRead,
			models.PermTeamMemberManage,
			models.PermProjectRead,
			models.PermProjectManage,
			models.PermProjectShare,
			models.PermRepoRead,
			models.PermRepoPush,
			models.PermRepoAdmin,
			models.PermVaultMetadataRead,
			models.PermPolicyRead,
			models.PermPolicyManage,
		}
	case models.RoleDefTeamLead:
		return []string{
			models.PermWorkspaceRead,
			models.PermTeamRead,
			models.PermTeamMemberManage,
			models.PermProjectRead,
			models.PermProjectManage,
			models.PermRepoRead,
			models.PermRepoPush,
			models.PermVaultMetadataRead,
			models.PermPolicyRead,
		}
	case models.RoleDefProjectMaintainer:
		return []string{
			models.PermWorkspaceRead,
			models.PermProjectRead,
			models.PermProjectManage,
			models.PermProjectShare,
			models.PermRepoRead,
			models.PermRepoPush,
			models.PermRepoAdmin,
			models.PermVaultMetadataRead,
		}
	case models.RoleDefWorkspaceMember, models.WorkspaceRoleMember:
		return []string{
			models.PermWorkspaceRead,
			models.PermTeamRead,
			models.PermProjectRead,
			models.PermRepoRead,
			models.PermRepoPush,
			models.PermVaultMetadataRead,
		}
	case models.RoleDefWorkspaceViewer, models.RoleViewer, models.WorkspaceRoleReviewer, models.WorkspaceRoleGuest:
		return []string{
			models.PermWorkspaceRead,
			models.PermTeamRead,
			models.PermProjectRead,
			models.PermRepoRead,
			models.PermVaultMetadataRead,
		}
	case models.RoleDefVaultSecretReader:
		return []string{
			models.PermVaultMetadataRead,
			models.PermVaultSecretDecrypt,
		}
	case models.RoleDefVaultAdmin:
		return []string{
			models.PermVaultMetadataRead,
			models.PermVaultSecretDecrypt,
			models.PermVaultSecretRotate,
			models.PermVaultAccessApprove,
		}
	case models.RoleDefPolicyAdmin:
		return []string{
			models.PermPolicyRead,
			models.PermPolicyManage,
		}
	default:
		return nil
	}
}

func roleOrPermMatchesAction(roleOrPerm, action string) bool {
	normRole := strings.ToLower(strings.TrimSpace(roleOrPerm))
	normAction := strings.ToLower(strings.TrimSpace(action))
	if normRole == "" || normAction == "" {
		return false
	}
	if normRole == "*" || normRole == normAction {
		return true
	}
	return slices.Contains(RolePermissions(normRole), normAction)
}

func isSensitiveDeviceAction(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case models.PermVaultSecretDecrypt, models.PermVaultSecretRotate, models.PermVaultAccessApprove,
		models.PermDeviceRevoke, models.PermPolicyManage, models.PermWorkspaceSettingsManage:
		return true
	default:
		return false
	}
}

func isLifecycleActive(status string, expiresAt *time.Time, now time.Time) bool {
	if !strings.EqualFold(strings.TrimSpace(status), models.MembershipStatusActive) {
		return false
	}
	if expiresAt != nil && !expiresAt.After(now) {
		return false
	}
	return true
}

func scopeMatchesRequest(scopeType, scopeID, reqType, reqID string) bool {
	st := strings.ToLower(strings.TrimSpace(scopeType))
	rt := strings.ToLower(strings.TrimSpace(reqType))
	sid := strings.TrimSpace(scopeID)
	rid := strings.TrimSpace(reqID)

	if st == "" || st == models.ScopeTypeWorkspace {
		return true
	}
	if st != rt {
		return false
	}
	if sid == "" || sid == "*" {
		return true
	}
	return strings.EqualFold(sid, rid)
}

// EvaluateAuthorization implements Section 7.2 & 7.3 evaluation:
//   - Rejects unauthenticated, revoked, or untrusted subjects/devices
//   - Rejects inactive/expired memberships without leaking cross-workspace existence
//   - Enforces manifest freshness when RequireFreshManifest is true
//   - Enforces separation of duties (admin != vault.secret.decrypt)
//   - Applies DENY-overrides strictly before ALLOW
func EvaluateAuthorization(ctx context.Context, db *gorm.DB, req AuthzRequest) (*AuthzDecision, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := req.Now.UTC()
	if req.Now.IsZero() {
		now = time.Now().UTC()
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		return denyDecision(action, ReasonDenyNoMatchingGrant, "No permission action was specified."), nil
	}

	// Rule 1: Reject unauthenticated or revoked subjects/devices.
	if req.SubjectUserID == uuid.Nil {
		return denyDecision(action, ReasonDenyUnauthenticated, "Sign in to a workspace profile before performing protected actions."), nil
	}
	if req.DeviceRevoked {
		return denyDecision(action, ReasonDenyRevokedDevice, "This device has been revoked from the workspace and cannot perform protected operations."), nil
	}
	if (req.RequireDeviceTrust || isSensitiveDeviceAction(action)) && req.DeviceID != "" && !req.DeviceTrusted {
		return denyDecision(action, ReasonDenyUntrustedDevice, "Approve this device in Device Trust Registry before decrypting secrets or changing policy."), nil
	}
	if db == nil || req.WorkspaceID == uuid.Nil {
		return denyDecision(action, ReasonDenyMembershipInactive, "Access denied: workspace context is unavailable or membership is inactive."), nil
	}

	// Rule 2: Verify Workspace exists and is active WITHOUT exposing another workspace's identity.
	var ws models.Workspace
	if err := db.WithContext(ctx).Where("id = ? AND is_active = ?", req.WorkspaceID, true).First(&ws).Error; err != nil {
		return denyDecision(action, ReasonDenyMembershipInactive, "Access denied: workspace context is unavailable or membership is inactive."), nil
	}

	// Rule 8 (Fail-closed manifest freshness if required).
	if req.RequireFreshManifest {
		var latest models.SignedManifestRecord
		if err := db.WithContext(ctx).
			Where("workspace_id = ? AND is_trusted = ?", req.WorkspaceID, true).
			Order("sequence DESC").
			First(&latest).Error; err != nil {
			return denyDecision(action, ReasonDenyStaleOrMissingManifest, "A verified signed workspace manifest is missing or unavailable; sensitive actions are blocked."), nil
		}
		if !latest.ExpiresAt.After(now) {
			return denyDecision(action, ReasonDenyStaleOrMissingManifest, "The signed workspace manifest has expired; refresh workspace manifest state before proceeding."), nil
		}
		var env SignedWorkspaceManifest
		if uErr := json.Unmarshal([]byte(latest.ManifestJSON), &env); uErr != nil {
			return denyDecision(action, ReasonDenyStaleOrMissingManifest, "Stored workspace manifest could not be parsed cleanly."), nil
		}
		if _, vErr := VerifySignedWorkspaceManifest(&env, nil, now); vErr != nil {
			return denyDecision(action, ReasonDenyStaleOrMissingManifest, "Stored workspace manifest failed signature verification."), nil
		}
	}

	// Load subject's WorkspaceMembership + active team memberships across user's workspaces (for cross-workspace grants).
	var membership models.WorkspaceMembership
	memErr := db.WithContext(ctx).Where("workspace_id = ? AND user_id = ?", req.WorkspaceID, req.SubjectUserID).First(&membership).Error
	hasMembershipRow := memErr == nil
	memberActive := hasMembershipRow && isLifecycleActive(membership.Status, membership.ExpiresAt, now)

	// Load active teams the subject belongs to inside this workspace (or any workspace for cross-workspace ProjectGrants).
	var teamMembers []models.WorkspaceTeamMember
	_ = db.WithContext(ctx).Where("user_id = ?", req.SubjectUserID).Find(&teamMembers).Error
	activeTeamIDsInWS := make([]uuid.UUID, 0)
	allActiveTeamIDs := make([]uuid.UUID, 0)
	activeTeamRolesInWS := make([]string, 0)
	for _, tm := range teamMembers {
		if !isLifecycleActive(tm.Status, tm.ExpiresAt, now) {
			continue
		}
		allActiveTeamIDs = append(allActiveTeamIDs, tm.TeamID)
		if tm.WorkspaceID == req.WorkspaceID {
			activeTeamIDsInWS = append(activeTeamIDsInWS, tm.TeamID)
			activeTeamRolesInWS = append(activeTeamRolesInWS, tm.Role)
		}
	}

	// Collect user's other active workspaces strictly for matching explicit cross-workspace ProjectGrants.
	var otherMemberships []models.WorkspaceMembership
	_ = db.WithContext(ctx).Where("user_id = ?", req.SubjectUserID).Find(&otherMemberships).Error
	activeUserWorkspaceIDs := make([]uuid.UUID, 0)
	for _, om := range otherMemberships {
		if isLifecycleActive(om.Status, om.ExpiresAt, now) {
			activeUserWorkspaceIDs = append(activeUserWorkspaceIDs, om.WorkspaceID)
		}
	}

	// Check explicit ProjectGrants targeting req.ResourceID (if project or repository scoped).
	grantAllow := false
	grantDetail := ""
	resType := strings.ToLower(strings.TrimSpace(req.ResourceType))
	if req.ResourceID != "" && (resType == models.ScopeTypeProject || resType == models.ScopeTypeRepository || resType == models.ScopeTypeVault) {
		var grants []models.ProjectGrant
		_ = db.WithContext(ctx).Where("workspace_id = ?", req.WorkspaceID).Find(&grants).Error
		projID := resolveGrantProjectID(ctx, db, req.WorkspaceID, resType, req.ResourceID)
		for _, g := range grants {
			if !isLifecycleActive(g.Status, g.ExpiresAt, now) {
				continue
			}
			if g.ProjectID.String() != req.ResourceID && (projID == uuid.Nil || g.ProjectID != projID) {
				continue
			}
			subjMatches := false
			switch strings.ToLower(strings.TrimSpace(g.SubjectType)) {
			case models.SubjectTypeUser:
				subjMatches = g.SubjectID == req.SubjectUserID
			case models.SubjectTypeTeam:
				subjMatches = slices.Contains(allActiveTeamIDs, g.SubjectID)
			case models.SubjectTypeWorkspace:
				subjMatches = slices.Contains(activeUserWorkspaceIDs, g.SubjectID)
			}
			if !subjMatches {
				continue
			}
			for _, perm := range strings.Split(g.Permissions, ",") {
				if roleOrPermMatchesAction(perm, action) {
					grantAllow = true
					grantDetail = fmt.Sprintf("Explicit project grant (%s)", g.SubjectType)
					break
				}
			}
		}
	}

	// Inactive/revoked explicit workspace membership blocks access immediately (unless non-member cross-workspace ProjectGrant covers ONLY that project).
	if hasMembershipRow && !memberActive {
		return denyDecision(action, ReasonDenyMembershipInactive, "Access denied: workspace membership is suspended, expired, or revoked."), nil
	}
	if !memberActive && !grantAllow {
		return denyDecision(action, ReasonDenyMembershipInactive, "Access denied: workspace context is unavailable or membership is inactive."), nil
	}

	// Load scoped RoleBindings inside this workspace for subject user & user's teams.
	var bindings []models.RoleBinding
	_ = db.WithContext(ctx).Where("workspace_id = ?", req.WorkspaceID).Find(&bindings).Error

	hasExplicitDeny := false
	explicitDenyReason := ""
	hasExplicitAllow := false
	explicitAllowSource := ""

	for _, rb := range bindings {
		if !isLifecycleActive(rb.Status, rb.ExpiresAt, now) {
			continue
		}
		subjMatches := false
		switch strings.ToLower(strings.TrimSpace(rb.SubjectType)) {
		case models.SubjectTypeUser:
			subjMatches = rb.SubjectID == req.SubjectUserID
		case models.SubjectTypeTeam:
			subjMatches = slices.Contains(activeTeamIDsInWS, rb.SubjectID)
		}
		if !subjMatches {
			continue
		}
		if !scopeMatchesRequest(rb.ScopeType, rb.ScopeID, resType, req.ResourceID) {
			continue
		}
		if !roleOrPermMatchesAction(rb.Role, action) {
			continue
		}
		if strings.EqualFold(rb.Effect, models.AuthzEffectDeny) {
			hasExplicitDeny = true
			explicitDenyReason = fmt.Sprintf("Mandatory deny role binding (%s on %s)", rb.Role, rb.ScopeType)
		} else if strings.EqualFold(rb.Effect, models.AuthzEffectAllow) {
			hasExplicitAllow = true
			explicitAllowSource = fmt.Sprintf("RoleBinding %s (%s)", rb.Role, rb.ScopeType)
		}
	}

	// Rule 7: Deny-overrides ALWAYS wins regardless of owner/grant/lease allows.
	if hasExplicitDeny {
		return denyDecision(action, ReasonDenyPolicyExplicitDeny, explicitDenyReason), nil
	}

	activeLease, hasLease := findActiveVaultAccessLease(ctx, db, req.WorkspaceID, req.SubjectUserID, action, resType, req.ResourceID, req.Environment, now)
	if req.RequireAccessLease {
		if hasLease && activeLease != nil {
			return allowDecision(
				action,
				ReasonAllowAccessLease,
				"lease:"+activeLease.ID.String(),
				fmt.Sprintf("Authorized via active break-glass Access Lease (expires %s).", activeLease.ExpiresAt.UTC().Format(time.RFC3339)),
			), nil
		}
		return denyDecision(
			action,
			ReasonDenyAccessLeaseRequired,
			"An approved, unexpired break-glass Access Lease is required for this environment tier or vault action.",
		), nil
	}

	if hasExplicitAllow {
		return allowDecision(action, ReasonAllowExplicitBinding, explicitAllowSource, fmt.Sprintf("Authorized via %s.", explicitAllowSource)), nil
	}
	if grantAllow {
		return allowDecision(action, ReasonAllowProjectGrant, grantDetail, fmt.Sprintf("Authorized via %s.", grantDetail)), nil
	}
	if hasLease && activeLease != nil {
		return allowDecision(
			action,
			ReasonAllowAccessLease,
			"lease:"+activeLease.ID.String(),
			fmt.Sprintf("Authorized via temporary break-glass Access Lease (expires %s).", activeLease.ExpiresAt.UTC().Format(time.RFC3339)),
		), nil
	}

	// Check role permissions derived from WorkspaceMembership & WorkspaceTeamMember (never infers vault.secret.decrypt!).
	if memberActive {
		if roleOrPermMatchesAction(membership.Role, action) {
			return allowDecision(action, ReasonAllowWorkspaceMembership, "workspace:"+membership.Role, fmt.Sprintf("Authorized by active workspace role %q.", membership.Role)), nil
		}
		for _, tRole := range activeTeamRolesInWS {
			mapped := tRole
			if strings.EqualFold(tRole, models.WorkspaceRoleHead) || strings.EqualFold(tRole, "lead") {
				mapped = models.RoleDefTeamLead
			}
			if roleOrPermMatchesAction(mapped, action) {
				return allowDecision(action, ReasonAllowTeamMembership, "team:"+tRole, fmt.Sprintf("Authorized by active workspace team role %q.", tRole)), nil
			}
		}
	}

	// Separation of duties clear diagnostic if owner/lead attempted vault decryption without explicit secret grant.
	if action == models.PermVaultSecretDecrypt && memberActive {
		r := strings.ToLower(strings.TrimSpace(membership.Role))
		if r == models.WorkspaceRoleOwner || r == models.WorkspaceRoleHead || r == models.WorkspaceRoleAdmin {
			return denyDecision(action, ReasonDenySeparationOfDutiesVault, "Workspace administrative roles do not grant secret decryption automatically. Assign an explicit `vault.secret_reader` role binding or secret grant."), nil
		}
	}

	return denyDecision(action, ReasonDenyNoMatchingGrant, fmt.Sprintf("No active workspace role or grant permits %q.", action)), nil
}

func resolveGrantProjectID(ctx context.Context, db *gorm.DB, wsID uuid.UUID, resType, resID string) uuid.UUID {
	if id, err := uuid.Parse(strings.TrimSpace(resID)); err == nil && resType == models.ScopeTypeProject {
		return id
	}
	var proj models.WorkspaceProject
	if err := db.WithContext(ctx).
		Where("workspace_id = ? AND (LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?))", wsID, resID, resID).
		First(&proj).Error; err == nil {
		return proj.ID
	}
	if resType == models.ScopeTypeRepository {
		_, key := CanonicalizeContextPath(resID)
		var b models.WorkspaceRepoBinding
		if key != "" && db.WithContext(ctx).Where("workspace_id = ? AND repo_canonical_path = ?", wsID, key).First(&b).Error == nil && b.ProjectID != nil {
			return *b.ProjectID
		}
	}
	return uuid.Nil
}

// --- Stage 2 Governance CRUD Services ---

func lookupWorkspaceOwnedOrActive(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdentifier string) (*models.Workspace, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	readOnly := isReadOnlySQLiteDB(ctx, db)
	if userID == uuid.Nil {
		if guest, gErr := repository.NewUserRepository(db).FindGuest(ctx); gErr == nil && guest != nil {
			userID = guest.ID
		} else if !readOnly {
			guest, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
			if err != nil {
				return nil, err
			}
			userID = guest.ID
		}
	}
	ws, _, err := lookupActiveWorkspaceForUser(ctx, db, userID, workspaceIdentifier, time.Now().UTC())
	if err != nil && readOnly && strings.EqualFold(strings.TrimSpace(workspaceIdentifier), "personal") {
		return defaultPersonalWorkspaceModel(userID), nil
	}
	return ws, err
}

// CreateWorkspaceTeam creates a named Team strictly scoped inside one Organization/Client workspace.
func CreateWorkspaceTeam(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent, name, description string) (*models.WorkspaceTeam, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if ws.Kind == models.WorkspaceKindPersonal {
		return nil, errors.New("teams belong inside Client or Organization workspaces, not Personal space")
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("team name is required")
	}
	if userID == uuid.Nil {
		userID = ws.OwnerUserID
	}

	baseSlug := slugifyWorkspaceName(cleanName)
	slug := baseSlug
	for suffix := 2; ; suffix++ {
		var count int64
		_ = db.WithContext(ctx).Model(&models.WorkspaceTeam{}).Where("workspace_id = ? AND slug = ?", ws.ID, slug).Count(&count).Error
		if count == 0 {
			break
		}
		slug = fmt.Sprintf("%s-%d", baseSlug, suffix)
	}

	team := &models.WorkspaceTeam{
		ID:              uuid.New(),
		WorkspaceID:     ws.ID,
		Name:            cleanName,
		Slug:            slug,
		Description:     strings.TrimSpace(description),
		CreatedByUserID: userID,
		IsActive:        true,
	}
	if err := db.WithContext(ctx).Create(team).Error; err != nil {
		return nil, err
	}
	// Creator starts as team head.
	_ = db.WithContext(ctx).Create(&models.WorkspaceTeamMember{
		ID:          uuid.New(),
		TeamID:      team.ID,
		WorkspaceID: ws.ID,
		UserID:      userID,
		Role:        models.RoleDefTeamLead,
		Status:      models.MembershipStatusActive,
	}).Error
	return team, nil
}

// CreateWorkspaceProject creates a Project inside one Workspace cleanly.
func CreateWorkspaceProject(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent, name, envTier, description string) (*models.WorkspaceProject, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("project name is required")
	}
	tier := strings.ToLower(strings.TrimSpace(envTier))
	switch tier {
	case "", models.EnvTierDevelopment:
		tier = models.EnvTierDevelopment
	case models.EnvTierStaging, models.EnvTierProduction:
	default:
		return nil, fmt.Errorf("invalid environment tier %q (use development, staging, or production)", envTier)
	}

	baseSlug := slugifyWorkspaceName(cleanName)
	slug := baseSlug
	for suffix := 2; ; suffix++ {
		var count int64
		_ = db.WithContext(ctx).Model(&models.WorkspaceProject{}).Where("workspace_id = ? AND slug = ?", ws.ID, slug).Count(&count).Error
		if count == 0 {
			break
		}
		slug = fmt.Sprintf("%s-%d", baseSlug, suffix)
	}

	proj := &models.WorkspaceProject{
		ID:              uuid.New(),
		WorkspaceID:     ws.ID,
		Name:            cleanName,
		Slug:            slug,
		Description:     strings.TrimSpace(description),
		EnvironmentTier: tier,
		IsActive:        true,
	}
	if err := db.WithContext(ctx).Create(proj).Error; err != nil {
		return nil, err
	}
	return proj, nil
}

// GrantProjectAccess creates an explicit cross-workspace, team, or direct user ProjectGrant on one Project.
func GrantProjectAccess(ctx context.Context, db *gorm.DB, grantorID uuid.UUID, workspaceIdent, projectIdent, subjectType, subjectIdent, permissions string, expiresAt *time.Time) (*models.ProjectGrant, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, grantorID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if grantorID == uuid.Nil {
		grantorID = ws.OwnerUserID
	}

	var proj models.WorkspaceProject
	if pid, pErr := uuid.Parse(strings.TrimSpace(projectIdent)); pErr == nil {
		err = db.WithContext(ctx).Where("workspace_id = ? AND id = ?", ws.ID, pid).First(&proj).Error
	} else {
		err = db.WithContext(ctx).Where("workspace_id = ? AND (LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?))", ws.ID, projectIdent, projectIdent).First(&proj).Error
	}
	if err != nil {
		return nil, fmt.Errorf("project %q not found in workspace %q", projectIdent, ws.Slug)
	}

	normSubjType := strings.ToLower(strings.TrimSpace(subjectType))
	var subjID uuid.UUID
	subjLabel := strings.TrimSpace(subjectIdent)
	switch normSubjType {
	case models.SubjectTypeUser:
		id, pErr := uuid.Parse(subjLabel)
		if pErr != nil {
			var u models.User
			if uErr := db.WithContext(ctx).Where("LOWER(email) = LOWER(?)", subjLabel).First(&u).Error; uErr != nil {
				return nil, fmt.Errorf("user %q not found", subjLabel)
			}
			id = u.ID
			if u.Email != nil && *u.Email != "" {
				subjLabel = *u.Email
			} else if u.FullName != "" {
				subjLabel = u.FullName
			}
		}
		subjID = id
	case models.SubjectTypeTeam:
		var t models.WorkspaceTeam
		if tid, pErr := uuid.Parse(subjLabel); pErr == nil {
			err = db.WithContext(ctx).Where("id = ?", tid).First(&t).Error
		} else {
			err = db.WithContext(ctx).Where("workspace_id = ? AND (LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?))", ws.ID, subjLabel, subjLabel).First(&t).Error
		}
		if err != nil {
			return nil, fmt.Errorf("team %q not found", subjLabel)
		}
		subjID = t.ID
		subjLabel = t.Slug
	case models.SubjectTypeWorkspace:
		var targetWS models.Workspace
		if wid, pErr := uuid.Parse(subjLabel); pErr == nil {
			err = db.WithContext(ctx).Where("id = ?", wid).First(&targetWS).Error
		} else {
			err = db.WithContext(ctx).Where("LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?)", subjLabel, subjLabel).First(&targetWS).Error
		}
		if err != nil {
			return nil, fmt.Errorf("workspace %q not found", subjLabel)
		}
		subjID = targetWS.ID
		subjLabel = targetWS.Slug
	default:
		return nil, fmt.Errorf("invalid subjectType %q (use user, team, or workspace)", subjectType)
	}

	perms := strings.TrimSpace(permissions)
	if perms == "" {
		perms = models.PermProjectRead + "," + models.PermRepoRead
	}
	grant := &models.ProjectGrant{
		ID:              uuid.New(),
		ProjectID:       proj.ID,
		WorkspaceID:     ws.ID,
		SubjectType:     normSubjType,
		SubjectID:       subjID,
		SubjectLabel:    subjLabel,
		Permissions:     perms,
		GrantedByUserID: grantorID,
		Status:          models.MembershipStatusActive,
		ExpiresAt:       expiresAt,
	}
	if err := db.WithContext(ctx).Create(grant).Error; err != nil {
		return nil, err
	}
	return grant, nil
}

// BindRole creates an explicit scoped allow/deny RoleBinding inside a Workspace.
func BindRole(ctx context.Context, db *gorm.DB, grantorID uuid.UUID, workspaceIdent, subjectType, subjectIdent, role, effect, scopeType, scopeID string, expiresAt *time.Time) (*models.RoleBinding, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, grantorID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if grantorID == uuid.Nil {
		grantorID = ws.OwnerUserID
	}

	normSubj := strings.ToLower(strings.TrimSpace(subjectType))
	if normSubj == "" {
		normSubj = models.SubjectTypeUser
	}
	var subjID uuid.UUID
	subjLabel := strings.TrimSpace(subjectIdent)
	switch normSubj {
	case models.SubjectTypeUser:
		if subjLabel == "" || strings.EqualFold(subjLabel, "self") || strings.EqualFold(subjLabel, "me") {
			subjID = grantorID
			subjLabel = "current-user"
		} else if uid, pErr := uuid.Parse(subjLabel); pErr == nil {
			subjID = uid
		} else {
			var u models.User
			if uErr := db.WithContext(ctx).Where("LOWER(email) = LOWER(?)", subjLabel).First(&u).Error; uErr != nil {
				return nil, fmt.Errorf("user %q not found", subjLabel)
			}
			subjID = u.ID
			if u.Email != nil && *u.Email != "" {
				subjLabel = *u.Email
			} else if u.FullName != "" {
				subjLabel = u.FullName
			}
		}
	case models.SubjectTypeTeam:
		var t models.WorkspaceTeam
		if tid, pErr := uuid.Parse(subjLabel); pErr == nil {
			err = db.WithContext(ctx).Where("workspace_id = ? AND id = ?", ws.ID, tid).First(&t).Error
		} else {
			err = db.WithContext(ctx).Where("workspace_id = ? AND (LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?))", ws.ID, subjLabel, subjLabel).First(&t).Error
		}
		if err != nil {
			return nil, fmt.Errorf("team %q not found in workspace %q", subjLabel, ws.Slug)
		}
		subjID = t.ID
		subjLabel = t.Slug
	default:
		return nil, fmt.Errorf("invalid subjectType %q (use user or team)", subjectType)
	}

	normEffect := strings.ToLower(strings.TrimSpace(effect))
	if normEffect == "" {
		normEffect = models.AuthzEffectAllow
	}
	if normEffect != models.AuthzEffectAllow && normEffect != models.AuthzEffectDeny {
		return nil, fmt.Errorf("invalid effect %q (use allow or deny)", effect)
	}
	normScope := strings.ToLower(strings.TrimSpace(scopeType))
	if normScope == "" {
		normScope = models.ScopeTypeWorkspace
	}
	cleanScopeID := strings.TrimSpace(scopeID)
	if cleanScopeID == "" && normScope == models.ScopeTypeWorkspace {
		cleanScopeID = ws.ID.String()
	}

	cleanRole := strings.ToLower(strings.TrimSpace(role))
	if cleanRole == "" {
		return nil, errors.New("role or permission name is required")
	}

	rb := &models.RoleBinding{
		ID:            uuid.New(),
		WorkspaceID:   ws.ID,
		SubjectType:   normSubj,
		SubjectID:     subjID,
		SubjectLabel:  subjLabel,
		Role:          cleanRole,
		Effect:        normEffect,
		ScopeType:     normScope,
		ScopeID:       cleanScopeID,
		GrantorUserID: grantorID,
		Status:        models.MembershipStatusActive,
		ExpiresAt:     expiresAt,
	}
	if err := db.WithContext(ctx).Create(rb).Error; err != nil {
		return nil, err
	}
	return rb, nil
}

// WorkspaceGovernanceSnapshot bundles Stage 2 Teams, Projects, Grants, RoleBindings, Signers & Manifest state.
type WorkspaceGovernanceSnapshot struct {
	Workspace     models.WorkspaceSummary        `json:"workspace"`
	Teams         []models.WorkspaceTeam         `json:"teams"`
	Projects      []models.WorkspaceProject      `json:"projects"`
	ProjectGrants []models.ProjectGrant          `json:"projectGrants"`
	RoleBindings  []models.RoleBinding           `json:"roleBindings"`
	SignerKeys    []models.WorkspaceSignerKey    `json:"signerKeys"`
	LatestManifest *models.SignedManifestRecord  `json:"latestManifest,omitempty"`
}

// GetWorkspaceGovernance returns complete scoped governance metadata for workspaceIdent (isolated strictly to that workspace).
func GetWorkspaceGovernance(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string) (*WorkspaceGovernanceSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, role, err := lookupActiveWorkspaceForUser(ctx, db, userID, workspaceIdent, time.Now().UTC())
	if err != nil {
		return nil, err
	}

	var repoCount int64
	_ = db.WithContext(ctx).Model(&models.WorkspaceRepoBinding{}).Where("workspace_id = ? AND user_id = ?", ws.ID, userID).Count(&repoCount).Error

	snap := &WorkspaceGovernanceSnapshot{
		Workspace: models.WorkspaceSummary{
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
			BoundRepoCount:     int(repoCount),
		},
	}
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at ASC").Find(&snap.Teams).Error
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at ASC").Find(&snap.Projects).Error
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at DESC").Find(&snap.ProjectGrants).Error
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at DESC").Find(&snap.RoleBindings).Error
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at ASC").Find(&snap.SignerKeys).Error

	var latest models.SignedManifestRecord
	if db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("sequence DESC").First(&latest).Error == nil {
		snap.LatestManifest = &latest
	}
	return snap, nil
}

// AddWorkspaceTeamMember adds or updates a user's scoped role & lifecycle status inside a WorkspaceTeam.
func AddWorkspaceTeamMember(ctx context.Context, db *gorm.DB, grantorID uuid.UUID, workspaceIdent, teamIdent string, memberUserID uuid.UUID, role string) (*models.WorkspaceTeamMember, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, grantorID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	var team models.WorkspaceTeam
	if tid, pErr := uuid.Parse(strings.TrimSpace(teamIdent)); pErr == nil {
		err = db.WithContext(ctx).Where("workspace_id = ? AND id = ?", ws.ID, tid).First(&team).Error
	} else {
		err = db.WithContext(ctx).Where("workspace_id = ? AND (LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?))", ws.ID, teamIdent, teamIdent).First(&team).Error
	}
	if err != nil {
		return nil, fmt.Errorf("team %q not found in workspace %q", teamIdent, ws.Slug)
	}
	if memberUserID == uuid.Nil {
		return nil, errors.New("valid user ID is required for team membership")
	}
	cleanRole := strings.TrimSpace(role)
	if cleanRole == "" {
		cleanRole = models.WorkspaceRoleMember
	}

	var existing models.WorkspaceTeamMember
	if fErr := db.WithContext(ctx).Where("team_id = ? AND user_id = ?", team.ID, memberUserID).First(&existing).Error; fErr == nil {
		existing.Role = cleanRole
		existing.Status = models.MembershipStatusActive
		existing.ExpiresAt = nil
		if sErr := db.WithContext(ctx).Save(&existing).Error; sErr != nil {
			return nil, sErr
		}
		return &existing, nil
	}
	m := &models.WorkspaceTeamMember{
		ID:          uuid.New(),
		TeamID:      team.ID,
		WorkspaceID: ws.ID,
		UserID:      memberUserID,
		Role:        cleanRole,
		Status:      models.MembershipStatusActive,
	}
	if err := db.WithContext(ctx).Create(m).Error; err != nil {
		return nil, err
	}
	return m, nil
}

// RevokeProjectGrant revokes a previously issued cross-workspace, team, or user project grant.
func RevokeProjectGrant(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent string, grantID uuid.UUID) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return err
	}
	res := db.WithContext(ctx).Model(&models.ProjectGrant{}).
		Where("workspace_id = ? AND id = ?", ws.ID, grantID).
		Update("status", models.MembershipStatusRevoked)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("project grant %s not found in workspace %q", grantID, ws.Slug)
	}
	return nil
}

// RevokeRoleBinding revokes an active allow/deny role binding inside a Workspace.
func RevokeRoleBinding(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent string, bindingID uuid.UUID) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return err
	}
	res := db.WithContext(ctx).Model(&models.RoleBinding{}).
		Where("workspace_id = ? AND id = ?", ws.ID, bindingID).
		Update("status", models.MembershipStatusRevoked)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("role binding %s not found in workspace %q", bindingID, ws.Slug)
	}
	return nil
}
