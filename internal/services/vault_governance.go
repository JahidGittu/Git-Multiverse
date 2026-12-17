package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const defaultOffboardingAdvisory = "Access revoked for future versions and recipient envelopes. Plaintext files or unlocked secrets already downloaded onto removed devices cannot be remotely erased; rotate upstream API keys and passwords."

// OffboardingResult summarizes immediate revocation and marked vault rotation state.
type OffboardingResult struct {
	TargetUserID          string   `json:"targetUserId"`
	WorkspaceSlug         string   `json:"workspaceSlug"`
	RevokedDevices        int      `json:"revokedDevices"`
	RevokedLeases         int      `json:"revokedLeases"`
	MarkedVaultCount      int      `json:"markedVaultCount"`
	MarkedVaultFiles      []string `json:"markedVaultFiles"`
	OffboardingAdvisory   string   `json:"offboardingAdvisory"`
}

// VaultGovernanceSnapshot bundles enrolled encryption devices, tracked vaults, pending requests & leases.
type VaultGovernanceSnapshot struct {
	WorkspaceSlug       string                       `json:"workspaceSlug"`
	EnrolledDevices     []models.EnrolledVaultDevice `json:"enrolledDevices"`
	TrackedVaults       []models.WorkspaceVaultRecord `json:"trackedVaults"`
	AccessRequests      []models.VaultAccessRequest  `json:"accessRequests"`
	AccessLeases        []models.VaultAccessLease    `json:"accessLeases"`
	OffboardingAdvisory string                       `json:"offboardingAdvisory"`
}

func computeDeterministicVaultID(wsID uuid.UUID, repoCanonicalKey, vaultFileName string) string {
	h := sha256.Sum256([]byte(wsID.String() + "|" + repoCanonicalKey + "|" + strings.ToLower(strings.TrimSpace(vaultFileName))))
	return "vlt-" + hex.EncodeToString(h[:8])
}

func findActiveVaultAccessLease(ctx context.Context, db *gorm.DB, wsID, userID uuid.UUID, action, resType, resID, env string, now time.Time) (*models.VaultAccessLease, bool) {
	if db == nil || wsID == uuid.Nil || userID == uuid.Nil {
		return nil, false
	}
	var leases []models.VaultAccessLease
	_ = db.WithContext(ctx).
		Where("workspace_id = ? AND grantee_user_id = ? AND status = ?", wsID, userID, models.AccessLeaseActive).
		Find(&leases).Error

	projID := uuid.Nil
	if resID != "" && (resType == models.ScopeTypeProject || resType == models.ScopeTypeRepository) {
		projID = resolveGrantProjectID(ctx, db, wsID, resType, resID)
	}
	for i := range leases {
		l := &leases[i]
		if l.RevokedAt != nil || !l.ExpiresAt.After(now) {
			continue
		}
		if !roleOrPermMatchesAction(l.Permission, action) {
			continue
		}
		if env != "" && l.EnvironmentTier != "" && l.EnvironmentTier != "*" && !strings.EqualFold(l.EnvironmentTier, env) {
			continue
		}
		if l.ProjectID != nil && resID != "" && projID != uuid.Nil && *l.ProjectID != projID {
			continue
		}
		if l.VaultID != "" && l.VaultID != "*" && resType == models.ScopeTypeVault && resID != "" && !strings.EqualFold(l.VaultID, resID) {
			continue
		}
		return l, true
	}
	return nil, false
}

// EnrollLocalDeviceToWorkspace enrolls this machine's PQ age encryption identity (never its Git SSH key)
// into a Workspace's EnrolledVaultDevice registry and marks it trusted cleanly for the acting user.
func EnrollLocalDeviceToWorkspace(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string) (*models.EnrolledVaultDevice, error) {
	localID, err := EnsureLocalEnvIdentity()
	if err != nil {
		return nil, err
	}
	devMeta, err := EnsureDeviceIdentity()
	if err != nil {
		return nil, err
	}
	return EnrollWorkspaceDevice(ctx, db, userID, workspaceIdent, userID, devMeta.DeviceID, devMeta.DeviceName, "", localID.Recipient().String(), true)
}

// EnrollWorkspaceDevice registers a team member device's dedicated PQ/age encryption public key in a Workspace.
// Strictly keeps Git SSH transport keys separate by default (rejects non-age SSH keys unless explicitly approved).
func EnrollWorkspaceDevice(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent string, targetUserID uuid.UUID, deviceID, deviceName, subjectLabel, encryptionRecipient string, autoTrust bool) (*models.EnrolledVaultDevice, error) {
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
	if targetUserID == uuid.Nil {
		targetUserID = actorID
	}
	cleanRecip := strings.TrimSpace(encryptionRecipient)
	if !strings.HasPrefix(strings.ToLower(cleanRecip), "age1") {
		return nil, errors.New("workspace vault enrollment requires a dedicated GitMultiverse age public recipient (age1...), not a Git SSH transport key")
	}
	if _, _, err := ParseRecipientStrings([]string{cleanRecip}); err != nil {
		return nil, fmt.Errorf("invalid encryption recipient key: %w", err)
	}
	cleanDevID := strings.TrimSpace(deviceID)
	if cleanDevID == "" {
		sum := sha256.Sum256([]byte(cleanRecip))
		cleanDevID = "dev-" + hex.EncodeToString(sum[:8])
	}
	cleanName := strings.TrimSpace(deviceName)
	if cleanName == "" {
		cleanName = cleanDevID
	}

	now := time.Now().UTC()
	status := models.VaultDevicePending
	var approvedAt *time.Time
	if autoTrust {
		status = models.VaultDeviceTrusted
		approvedAt = &now
	}

	var existing models.EnrolledVaultDevice
	if err := db.WithContext(ctx).Where("workspace_id = ? AND device_id = ?", ws.ID, cleanDevID).First(&existing).Error; err == nil {
		existing.UserID = targetUserID
		existing.DeviceName = cleanName
		existing.SubjectLabel = strings.TrimSpace(subjectLabel)
		existing.EncryptionRecipient = cleanRecip
		existing.Status = status
		existing.ApprovedAt = approvedAt
		existing.RevokedAt = nil
		existing.KeyEpoch++
		if err := db.WithContext(ctx).Save(&existing).Error; err != nil {
			return nil, err
		}
		return &existing, nil
	}

	rec := &models.EnrolledVaultDevice{
		ID:                  uuid.New(),
		WorkspaceID:         ws.ID,
		UserID:              targetUserID,
		DeviceID:            cleanDevID,
		DeviceName:          cleanName,
		SubjectLabel:        strings.TrimSpace(subjectLabel),
		EncryptionRecipient: cleanRecip,
		KeyEpoch:            1,
		Status:              status,
		EnrolledByUserID:    actorID,
		ApprovedAt:          approvedAt,
	}
	if err := db.WithContext(ctx).Create(rec).Error; err != nil {
		return nil, err
	}
	return rec, nil
}

// ApproveEnrolledVaultDevice marks a pending enrolled device trusted for future vault DEK envelopes.
func ApproveEnrolledVaultDevice(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent, deviceID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	res := db.WithContext(ctx).Model(&models.EnrolledVaultDevice{}).
		Where("workspace_id = ? AND device_id = ?", ws.ID, strings.TrimSpace(deviceID)).
		Updates(map[string]any{
			"status":      models.VaultDeviceTrusted,
			"approved_at": &now,
			"revoked_at":  nil,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("enrolled device %q not found in workspace %q", deviceID, ws.Slug)
	}
	return nil
}

// RevokeEnrolledVaultDevice revokes a workspace device encryption key and flags affected workspace vaults for DEK rotation.
func RevokeEnrolledVaultDevice(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent, deviceID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	res := db.WithContext(ctx).Model(&models.EnrolledVaultDevice{}).
		Where("workspace_id = ? AND device_id = ?", ws.ID, strings.TrimSpace(deviceID)).
		Updates(map[string]any{
			"status":     models.VaultDeviceRevoked,
			"revoked_at": &now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("enrolled device %q not found in workspace %q", deviceID, ws.Slug)
	}
	_ = db.WithContext(ctx).Model(&models.WorkspaceVaultRecord{}).
		Where("workspace_id = ?", ws.ID).
		Update("offboarding_rotate_needed", true).Error
	return nil
}

// ResolveWorkspaceTrustedVaultRecipients returns strictly trusted (non-pending, non-revoked) encryption keys in wsID.
func ResolveWorkspaceTrustedVaultRecipients(ctx context.Context, db *gorm.DB, wsID uuid.UUID) []string {
	if db == nil || wsID == uuid.Nil {
		return nil
	}
	var devs []models.EnrolledVaultDevice
	_ = db.WithContext(ctx).
		Where("workspace_id = ? AND status = ?", wsID, models.VaultDeviceTrusted).
		Find(&devs).Error
	seen := make(map[string]bool)
	var out []string
	for _, d := range devs {
		if d.RevokedAt != nil {
			continue
		}
		r := strings.TrimSpace(d.EncryptionRecipient)
		if r != "" && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

// LockProjectEnvV3 encrypts a repository .env file using GITM-VAULT-VER=3 with cryptographically bound
// VaultID, WorkspaceID, ProjectID, Classification, SecretVersion, KeyEpoch, and trusted enrolled device keys.
func LockProjectEnvV3(
	ctx context.Context,
	db *gorm.DB,
	actorID uuid.UUID,
	workspaceIdent string,
	projectIdent string,
	repoDir string,
	srcEnvPath string,
	outVaultPath string,
	classification string,
	extraRecips []string,
	useEnrolledDevices bool,
) (*EnvLockResult, *models.WorkspaceVaultRecord, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return nil, nil, err
	}
	if actorID == uuid.Nil {
		actorID = ws.OwnerUserID
	}

	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		root = repoDir
	}
	canonRoot, canonKey := CanonicalizeContextPath(root)
	if strings.TrimSpace(srcEnvPath) == "" {
		srcEnvPath = ".env"
	}
	vaultFileName := filepath.Base(outVaultPath)
	if strings.TrimSpace(outVaultPath) == "" {
		vaultFileName = filepath.Base(srcEnvPath) + ".gitm"
	}

	var projID *uuid.UUID
	cleanTier := strings.ToLower(strings.TrimSpace(classification))
	if strings.TrimSpace(projectIdent) != "" {
		var proj models.WorkspaceProject
		if pid, pErr := uuid.Parse(strings.TrimSpace(projectIdent)); pErr == nil {
			err = db.WithContext(ctx).Where("workspace_id = ? AND id = ?", ws.ID, pid).First(&proj).Error
		} else {
			err = db.WithContext(ctx).Where("workspace_id = ? AND (LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?))", ws.ID, projectIdent, projectIdent).First(&proj).Error
		}
		if err != nil {
			return nil, nil, fmt.Errorf("project %q not found in workspace %q", projectIdent, ws.Slug)
		}
		projID = &proj.ID
		if cleanTier == "" {
			cleanTier = proj.EnvironmentTier
		}
	}
	if cleanTier == "" {
		lowFile := strings.ToLower(vaultFileName)
		switch {
		case strings.Contains(lowFile, "prod"):
			cleanTier = models.EnvTierProduction
		case strings.Contains(lowFile, "stag"):
			cleanTier = models.EnvTierStaging
		default:
			cleanTier = models.EnvTierDevelopment
		}
	}
	switch cleanTier {
	case models.EnvTierDevelopment, models.EnvTierStaging, models.EnvTierProduction:
	default:
		return nil, nil, fmt.Errorf("invalid vault classification %q (use development, staging, or production)", classification)
	}

	var rec models.WorkspaceVaultRecord
	findErr := db.WithContext(ctx).
		Where("repo_canonical_path = ? AND vault_file_name = ?", canonKey, vaultFileName).
		First(&rec).Error
	if findErr != nil {
		rec = models.WorkspaceVaultRecord{
			ID:                uuid.New(),
			VaultID:           computeDeterministicVaultID(ws.ID, canonKey, vaultFileName),
			WorkspaceID:       ws.ID,
			ProjectID:         projID,
			RepoCanonicalPath: canonKey,
			VaultFileName:     vaultFileName,
			EnvironmentID:     cleanTier,
			Classification:    cleanTier,
			PolicyVersion:     1,
			SecretVersion:     1,
			KeyEpoch:          1,
		}
	} else {
		rec.WorkspaceID = ws.ID
		rec.ProjectID = projID
		rec.EnvironmentID = cleanTier
		rec.Classification = cleanTier
		rec.SecretVersion++
		rec.OffboardingRotateNeeded = false
	}

	projStr := ""
	if rec.ProjectID != nil {
		projStr = rec.ProjectID.String()
	}
	meta := &VaultObjectMetadata{
		SchemaVersion:  "3.0",
		VaultID:        rec.VaultID,
		WorkspaceID:    ws.ID.String(),
		ProjectID:      projStr,
		EnvironmentID:  rec.EnvironmentID,
		Classification: rec.Classification,
		PolicyVersion:  rec.PolicyVersion,
		SecretVersion:  rec.SecretVersion,
		KeyEpoch:       rec.KeyEpoch,
	}

	mergedRecips := append([]string{}, extraRecips...)
	replaceMode := false
	var dropSpecs []string
	if useEnrolledDevices {
		trustedRecips := ResolveWorkspaceTrustedVaultRecipients(ctx, db, ws.ID)
		mergedRecips = append(mergedRecips, trustedRecips...)
		var revoked []models.EnrolledVaultDevice
		_ = db.WithContext(ctx).
			Where("workspace_id = ? AND status = ?", ws.ID, models.VaultDeviceRevoked).
			Find(&revoked).Error
		for _, r := range revoked {
			if strings.TrimSpace(r.EncryptionRecipient) != "" {
				dropSpecs = append(dropSpecs, r.EncryptionRecipient)
			}
		}
	}

	res, err := LockEnvFileWithOptions(canonRoot, srcEnvPath, outVaultPath, EnvLockOptions{
		ExtraRecipients:   mergedRecips,
		RemoveRecipients:  dropSpecs,
		ReplaceRecipients: replaceMode,
		IncludeLocal:      true,
		EnsureIgnore:      true,
		Metadata:          meta,
	})
	if err != nil {
		return nil, nil, err
	}

	now := time.Now().UTC()
	rec.LastRotatedAt = &now
	if err := db.WithContext(ctx).Save(&rec).Error; err != nil {
		return res, nil, err
	}
	return res, &rec, nil
}

// OffboardWorkspaceSubject revokes membership, team links, leases, and enrolled devices for targetUserID
// and flags workspace vaults for immediate DEK + upstream credential rotation (Sec. 9.5).
func OffboardWorkspaceSubject(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent string, targetUserID uuid.UUID, reason string) (*OffboardingResult, error) {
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
	now := time.Now().UTC()

	// 1. Revoke membership, team memberships, project grants.
	_ = db.WithContext(ctx).Model(&models.WorkspaceMembership{}).
		Where("workspace_id = ? AND user_id = ?", ws.ID, targetUserID).
		Update("status", models.MembershipStatusRevoked).Error
	_ = db.WithContext(ctx).Model(&models.WorkspaceTeamMember{}).
		Where("workspace_id = ? AND user_id = ?", ws.ID, targetUserID).
		Update("status", models.MembershipStatusRevoked).Error
	_ = db.WithContext(ctx).Model(&models.ProjectGrant{}).
		Where("workspace_id = ? AND subject_type = ? AND subject_id = ?", ws.ID, models.SubjectTypeUser, targetUserID).
		Update("status", models.MembershipStatusRevoked).Error

	// 2. Revoke active leases & enrolled devices belonging to targetUserID.
	leaseRes := db.WithContext(ctx).Model(&models.VaultAccessLease{}).
		Where("workspace_id = ? AND grantee_user_id = ? AND status = ?", ws.ID, targetUserID, models.AccessLeaseActive).
		Updates(map[string]any{
			"status":            models.AccessLeaseRevoked,
			"revoked_at":        &now,
			"revoked_by_user_id": &actorID,
		})
	devRes := db.WithContext(ctx).Model(&models.EnrolledVaultDevice{}).
		Where("workspace_id = ? AND user_id = ? AND status != ?", ws.ID, targetUserID, models.VaultDeviceRevoked).
		Updates(map[string]any{
			"status":     models.VaultDeviceRevoked,
			"revoked_at": &now,
		})

	// 3. Flag workspace vaults for DEK rotation.
	var vaults []models.WorkspaceVaultRecord
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&vaults).Error
	markedFiles := make([]string, 0, len(vaults))
	if len(vaults) > 0 {
		_ = db.WithContext(ctx).Model(&models.WorkspaceVaultRecord{}).
			Where("workspace_id = ?", ws.ID).
			Update("offboarding_rotate_needed", true).Error
		for _, v := range vaults {
			markedFiles = append(markedFiles, v.VaultFileName)
		}
	}

	// 4. Record non-secret audit event.
	_ = db.WithContext(ctx).Create(&models.AuditLog{
		ID:           uuid.New(),
		UserID:       &actorID,
		Action:       "workspace.subject.offboard",
		ResourceType: "workspace",
		ResourceID:   &ws.ID,
		Status:       "success",
		NewValue: models.MapJSON{
			"targetUserId":   targetUserID.String(),
			"revokedDevices": devRes.RowsAffected,
			"revokedLeases":  leaseRes.RowsAffected,
			"markedVaults":   len(markedFiles),
			"reason":         strings.TrimSpace(reason),
		},
	}).Error

	return &OffboardingResult{
		TargetUserID:        targetUserID.String(),
		WorkspaceSlug:       ws.Slug,
		RevokedDevices:      int(devRes.RowsAffected),
		RevokedLeases:       int(leaseRes.RowsAffected),
		MarkedVaultCount:    len(markedFiles),
		MarkedVaultFiles:    markedFiles,
		OffboardingAdvisory: defaultOffboardingAdvisory,
	}, nil
}

// RotateWorkspaceVaultAfterOffboarding generates a fresh DEK, removes revoked workspace device recipients,
// increments SecretVersion and KeyEpoch, clears OffboardingRotateNeeded, and surfaces honest upstream rotation guidance.
func RotateWorkspaceVaultAfterOffboarding(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent, repoDir, vaultFileName string, dropRecipients []string) (*EnvLockResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		root = repoDir
	}
	canonRoot, canonKey := CanonicalizeContextPath(root)
	if strings.TrimSpace(vaultFileName) == "" {
		vaultFileName = ".env.gitm"
	}
	vaultPath := filepath.Join(canonRoot, vaultFileName)
	if _, err := os.Stat(vaultPath); err != nil {
		return nil, err
	}

	var revokedDevs []models.EnrolledVaultDevice
	_ = db.WithContext(ctx).Where("workspace_id = ? AND status = ?", ws.ID, models.VaultDeviceRevoked).Find(&revokedDevs).Error
	removeSpecs := append([]string{}, dropRecipients...)
	for _, rd := range revokedDevs {
		if strings.TrimSpace(rd.EncryptionRecipient) != "" {
			removeSpecs = append(removeSpecs, rd.EncryptionRecipient)
		}
	}
	trustedRecips := ResolveWorkspaceTrustedVaultRecipients(ctx, db, ws.ID)

	var rec models.WorkspaceVaultRecord
	hasRec := db.WithContext(ctx).Where("repo_canonical_path = ? AND vault_file_name = ?", canonKey, vaultFileName).First(&rec).Error == nil
	var meta *VaultObjectMetadata
	if hasRec {
		rec.SecretVersion++
		rec.KeyEpoch++
		rec.OffboardingRotateNeeded = false
		projStr := ""
		if rec.ProjectID != nil {
			projStr = rec.ProjectID.String()
		}
		meta = &VaultObjectMetadata{
			SchemaVersion:  "3.0",
			VaultID:        rec.VaultID,
			WorkspaceID:    ws.ID.String(),
			ProjectID:      projStr,
			EnvironmentID:  rec.EnvironmentID,
			Classification: rec.Classification,
			PolicyVersion:  rec.PolicyVersion,
			SecretVersion:  rec.SecretVersion,
			KeyEpoch:       rec.KeyEpoch,
		}
	}

	res, err := RotateEnvFileWithOptions(canonRoot, vaultPath, EnvLockOptions{
		ExtraRecipients:  trustedRecips,
		RemoveRecipients: removeSpecs,
		IncludeLocal:     true,
		Metadata:         meta,
	})
	if err != nil {
		return nil, err
	}
	if res.OffboardingNote == "" {
		res.OffboardingNote = defaultOffboardingAdvisory
	}
	if hasRec {
		now := time.Now().UTC()
		rec.LastRotatedAt = &now
		_ = db.WithContext(ctx).Save(&rec).Error
	}
	return res, nil
}

// --- Break-Glass Vault Access Requests & Time-Limited Leases ---

// RequestVaultAccessLease creates a pending break-glass request for temporary secret access.
func RequestVaultAccessLease(ctx context.Context, db *gorm.DB, requesterID uuid.UUID, workspaceIdent, projectIdent, vaultID, envTier, permission, reason string, durationMinutes int) (*models.VaultAccessRequest, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, requesterID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if requesterID == uuid.Nil {
		requesterID = ws.OwnerUserID
	}
	if durationMinutes <= 0 {
		durationMinutes = 60
	}
	if durationMinutes > 10080 {
		return nil, errors.New("access lease duration cannot exceed 7 days (10080 minutes)")
	}
	cleanPerm := strings.ToLower(strings.TrimSpace(permission))
	if cleanPerm == "" {
		cleanPerm = models.PermVaultSecretDecrypt
	}
	switch cleanPerm {
	case models.PermVaultSecretDecrypt, models.PermVaultSecretRotate, models.PermRepoPush:
	default:
		return nil, fmt.Errorf("unsupported lease permission %q", permission)
	}
	cleanTier := strings.ToLower(strings.TrimSpace(envTier))
	if cleanTier == "" {
		cleanTier = models.EnvTierProduction
	}

	var projID *uuid.UUID
	if strings.TrimSpace(projectIdent) != "" {
		id := resolveGrantProjectID(ctx, db, ws.ID, models.ScopeTypeProject, projectIdent)
		if id == uuid.Nil {
			return nil, fmt.Errorf("project %q not found in workspace %q", projectIdent, ws.Slug)
		}
		projID = &id
	}
	cleanVault := strings.TrimSpace(vaultID)
	if cleanVault == "" {
		cleanVault = "*"
	}

	req := &models.VaultAccessRequest{
		ID:              uuid.New(),
		WorkspaceID:     ws.ID,
		ProjectID:       projID,
		VaultID:         cleanVault,
		EnvironmentTier: cleanTier,
		RequesterUserID: requesterID,
		Permission:      cleanPerm,
		DurationMinutes: durationMinutes,
		Reason:          strings.TrimSpace(reason),
		Status:          models.AccessReqPending,
	}
	if err := db.WithContext(ctx).Create(req).Error; err != nil {
		return nil, err
	}
	return req, nil
}

// ApproveVaultAccessLease verifies reviewer authority (PermVaultAccessApprove via AuthorizationEngine)
// and mints an explicit time-bounded VaultAccessLease expiring at now + DurationMinutes.
func ApproveVaultAccessLease(ctx context.Context, db *gorm.DB, reviewerID uuid.UUID, workspaceIdent string, requestID uuid.UUID, note string, now time.Time) (*models.VaultAccessLease, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, reviewerID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if reviewerID == uuid.Nil {
		reviewerID = ws.OwnerUserID
	}

	dec, dErr := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: reviewerID,
		Action:        models.PermVaultAccessApprove,
		WorkspaceID:   ws.ID,
		ResourceType:  models.ScopeTypeVault,
		Now:           now,
	})
	if dErr != nil {
		return nil, dErr
	}
	if !dec.Allowed {
		return nil, fmt.Errorf("lease approval denied (%s): %s", dec.ReasonCode, dec.Explanation)
	}

	var accessReq models.VaultAccessRequest
	if err := db.WithContext(ctx).Where("workspace_id = ? AND id = ?", ws.ID, requestID).First(&accessReq).Error; err != nil {
		return nil, fmt.Errorf("access request %s not found in workspace %q", requestID, ws.Slug)
	}
	if accessReq.Status != models.AccessReqPending {
		return nil, fmt.Errorf("access request is already %s", accessReq.Status)
	}

	var lease *models.VaultAccessLease
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		accessReq.Status = models.AccessReqApproved
		accessReq.ReviewerUserID = &reviewerID
		accessReq.ReviewNote = strings.TrimSpace(note)
		accessReq.ReviewedAt = &now
		if err := tx.Save(&accessReq).Error; err != nil {
			return err
		}
		lease = &models.VaultAccessLease{
			ID:              uuid.New(),
			RequestID:       &accessReq.ID,
			WorkspaceID:     ws.ID,
			ProjectID:       accessReq.ProjectID,
			VaultID:         accessReq.VaultID,
			EnvironmentTier: accessReq.EnvironmentTier,
			GranteeUserID:   accessReq.RequesterUserID,
			GranteeLabel:    accessReq.RequesterLabel,
			Permission:      accessReq.Permission,
			IssuedByUserID:  reviewerID,
			ExpiresAt:       now.Add(time.Duration(accessReq.DurationMinutes) * time.Minute),
			Status:          models.AccessLeaseActive,
			Reason:          accessReq.Reason,
		}
		return tx.Create(lease).Error
	}); err != nil {
		return nil, err
	}
	return lease, nil
}

// RevokeVaultAccessLease immediately terminates a previously approved Access Lease.
func RevokeVaultAccessLease(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent string, leaseID uuid.UUID) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return err
	}
	if actorID == uuid.Nil {
		actorID = ws.OwnerUserID
	}
	now := time.Now().UTC()
	res := db.WithContext(ctx).Model(&models.VaultAccessLease{}).
		Where("workspace_id = ? AND id = ?", ws.ID, leaseID).
		Updates(map[string]any{
			"status":             models.AccessLeaseRevoked,
			"revoked_at":         &now,
			"revoked_by_user_id": &actorID,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("access lease %s not found in workspace %q", leaseID, ws.Slug)
	}
	return nil
}

// GetVaultGovernanceSnapshot lists enrolled devices, tracked v3 vaults, requests, and active/expired leases.
func GetVaultGovernanceSnapshot(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string) (*VaultGovernanceSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	snap := &VaultGovernanceSnapshot{
		WorkspaceSlug:       ws.Slug,
		OffboardingAdvisory: defaultOffboardingAdvisory,
	}
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at ASC").Find(&snap.EnrolledDevices).Error
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at DESC").Find(&snap.TrackedVaults).Error
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at DESC").Find(&snap.AccessRequests).Error
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at DESC").Find(&snap.AccessLeases).Error
	return snap, nil
}
