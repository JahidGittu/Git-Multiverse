package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

func TestVaultV3_MetadataBindingTamperRenameAndDowngradeRejected(t *testing.T) {
	db, userID, home := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsSum, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:           "Prod Sec Corp",
		Kind:           models.WorkspaceKindOrganization,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	proj, err := CreateWorkspaceProject(ctx, db, userID, wsSum.Slug, "Payment Gateway", models.EnvTierProduction, "Core prod")
	if err != nil {
		t.Fatalf("CreateWorkspaceProject: %v", err)
	}

	repoDir := filepath.Join(home, "payment-gateway")
	initCommittedGitRepo(t, repoDir, "SecOps", "sec@prodsec.example")
	prodEnvPath := filepath.Join(repoDir, ".env.production")
	if err := os.WriteFile(prodEnvPath, []byte("STRIPE_LIVE_KEY=sk_live_bound_v3_999\nDB_PASS=s3cr3t\n"), 0600); err != nil {
		t.Fatalf("write .env.production: %v", err)
	}

	res, rec, err := LockProjectEnvV3(ctx, db, userID, wsSum.Slug, proj.Slug, repoDir, ".env.production", "", models.EnvTierProduction, nil, false)
	if err != nil {
		t.Fatalf("LockProjectEnvV3: %v", err)
	}
	if res.VaultMetadata == nil || res.VaultMetadata.Classification != models.EnvTierProduction || rec.SecretVersion != 1 {
		t.Fatalf("expected production Vault v3 metadata sec#1, got res=%+v rec=%+v", res.VaultMetadata, rec)
	}

	// Normal decrypt works cleanly.
	entries, _, dek, decErr := DecryptVaultEntries(res.VaultFile, nil)
	if decErr != nil {
		t.Fatalf("DecryptVaultEntries valid v3: %v", decErr)
	}
	zeroByteSlice(dek)
	if len(entries) == 0 {
		t.Fatalf("expected decrypted entries")
	}

	origRaw, err := os.ReadFile(res.VaultFile)
	if err != nil {
		t.Fatalf("ReadFile vault: %v", err)
	}
	origText := string(origRaw)

	// 1. Filename trick check: copying .env.production.gitm to .env.development.gitm preserves bound production tier!
	renamedVault := filepath.Join(repoDir, ".env.development.gitm")
	if err := os.WriteFile(renamedVault, origRaw, 0600); err != nil {
		t.Fatalf("write renamed vault: %v", err)
	}
	sums, iErr := InspectRepoEnvFiles(repoDir)
	if iErr != nil {
		t.Fatalf("InspectRepoEnvFiles: %v", iErr)
	}
	foundRenamedProd := false
	for _, s := range sums {
		if s.Name == ".env.development.gitm" && s.VaultMetadata != nil && s.VaultMetadata.Classification == models.EnvTierProduction {
			foundRenamedProd = true
		}
	}
	if !foundRenamedProd {
		t.Fatalf("expected renamed .env.development.gitm to still report bound production metadata, got: %+v", sums)
	}

	// 2. Tampering # GITM-META= (changing classification from production -> development) MUST fail closed!
	tamperMeta := *res.VaultMetadata
	tamperMeta.Classification = models.EnvTierDevelopment
	tamperBytes, _ := json.Marshal(tamperMeta)
	tamperHeader := envVaultMetaPrefix + base64.StdEncoding.EncodeToString(tamperBytes)
	origHeader, _ := encodeVaultMetaHeader(res.VaultMetadata)
	tamperedMetaText := strings.Replace(origText, origHeader, tamperHeader, 1)
	tamperedMetaPath := filepath.Join(repoDir, ".env.tampered-meta.gitm")
	_ = os.WriteFile(tamperedMetaPath, []byte(tamperedMetaText), 0600)
	if _, _, _, err := DecryptVaultEntries(tamperedMetaPath, nil); err == nil {
		t.Fatalf("SECURITY VIOLATION: tampered # GITM-META classification succeeded decryption!")
	}

	// 3. Version header downgrade (# GITM-VAULT-VER=3 -> # GITM-VAULT-VER=2) MUST fail closed!
	downgradeHdrText := strings.Replace(origText, envVaultVersion3Header, envVaultVersion2Header, 1)
	downgradeHdrPath := filepath.Join(repoDir, ".env.downgrade-hdr.gitm")
	_ = os.WriteFile(downgradeHdrPath, []byte(downgradeHdrText), 0600)
	if _, _, _, err := DecryptVaultEntries(downgradeHdrPath, nil); err == nil {
		t.Fatalf("SECURITY VIOLATION: downgraded VER=3 -> VER=2 vault decrypted!")
	}

	// 4. Value downgrade / plaintext injection inside VER=3 MUST fail closed!
	downgradeValText := strings.Replace(origText, envEncValueV3Prefix, envEncValueV2Prefix, 1)
	downgradeValPath := filepath.Join(repoDir, ".env.downgrade-val.gitm")
	_ = os.WriteFile(downgradeValPath, []byte(downgradeValText), 0600)
	if _, _, _, err := DecryptVaultEntries(downgradeValPath, nil); err == nil {
		t.Fatalf("SECURITY VIOLATION: value prefix downgrade inside VER=3 succeeded!")
	}
}

func TestVaultDeviceEnrollment_SeparatesSSHAndDropsRevokedOnRotate(t *testing.T) {
	db, ownerID, home := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsSum, err := CreateWorkspace(ctx, db, ownerID, CreateWorkspaceInput{
		Name:           "Vault Team Org",
		Kind:           models.WorkspaceKindOrganization,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID, _ := uuid.Parse(wsSum.ID)

	// 1. Reject Git SSH transport keys during workspace vault device enrollment!
	sshPub := generateTestEd25519PubString(t)
	if _, err := EnrollWorkspaceDevice(ctx, db, ownerID, wsSum.Slug, ownerID, "dev-ssh-attempt", "Laptop", "", sshPub, true); err == nil {
		t.Fatalf("SECURITY VIOLATION: SSH key should not be accepted as default Workspace PQ vault encryption key")
	}

	// 2. Enroll dedicated local PQ device + second user/device B initially pending -> excluded until approved!
	if _, err := EnrollLocalDeviceToWorkspace(ctx, db, ownerID, wsSum.Slug); err != nil {
		t.Fatalf("EnrollLocalDeviceToWorkspace: %v", err)
	}
	teammateID := uuid.New()
	if err := db.Exec(
		"INSERT INTO users (id, email, full_name, is_guest, is_active) VALUES (?, ?, ?, 0, 1)",
		teammateID.String(), "teammate@vaultteam.example", "Teammate",
	).Error; err != nil {
		t.Fatalf("create teammate: %v", err)
	}
	devBIdentity, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatalf("age.GenerateHybridIdentity: %v", err)
	}
	devB, err := EnrollWorkspaceDevice(ctx, db, ownerID, wsSum.Slug, teammateID, "dev-teammate-b", "Teammate Mac", "teammate@vaultteam.example", devBIdentity.Recipient().String(), false)
	if err != nil {
		t.Fatalf("EnrollWorkspaceDevice B: %v", err)
	}

	// Pending device B must NOT receive recipients yet.
	if trusted := ResolveWorkspaceTrustedVaultRecipients(ctx, db, wsID); len(trusted) != 1 {
		t.Fatalf("expected only 1 trusted device before approving B, got %v", trusted)
	}

	// Approve device B -> LockProjectEnvV3 wraps DEK to BOTH local device + device B!
	if err := ApproveEnrolledVaultDevice(ctx, db, ownerID, wsSum.Slug, devB.DeviceID); err != nil {
		t.Fatalf("ApproveEnrolledVaultDevice: %v", err)
	}
	repoDir := filepath.Join(home, "team-vault-repo")
	initCommittedGitRepo(t, repoDir, "Owner", "owner@vaultteam.example")
	_ = os.WriteFile(filepath.Join(repoDir, ".env"), []byte("API_SECRET=ultra_secret_team_val_777\n"), 0600)

	lockRes, _, err := LockProjectEnvV3(ctx, db, ownerID, wsSum.Slug, "", repoDir, ".env", "", models.EnvTierStaging, nil, true)
	if err != nil {
		t.Fatalf("LockProjectEnvV3: %v", err)
	}
	if lockRes.RecipientCount != 2 {
		t.Fatalf("expected 2 PQ recipients (local + approved device B), got %d (%v)", lockRes.RecipientCount, lockRes.Recipients)
	}

	// Confirm device B identity can unwrap the DEK from the locked vault before offboarding.
	beforeRaw, _ := os.ReadFile(lockRes.VaultFile)
	beforeEntries, _, _ := ParseDotEnv(beforeRaw)
	beforeDEK := ""
	for _, e := range beforeEntries {
		if e.Kind == "comment" && strings.HasPrefix(strings.TrimSpace(e.RawLine), envVaultDEKPrefix) {
			beforeDEK = strings.TrimPrefix(strings.TrimSpace(e.RawLine), envVaultDEKPrefix)
		}
	}
	dekB, err := unwrapDEKWithAge(beforeDEK, []age.Identity{devBIdentity})
	if err != nil || len(dekB) != 32 {
		t.Fatalf("expected approved device B to unwrap DEK before offboarding, err=%v", err)
	}
	zeroByteSlice(dekB)

	// 3. Offboard teammate -> revokes device B, marks vaults for rotation, emits zero-secret audit log + advisory!
	offRes, err := OffboardWorkspaceSubject(ctx, db, ownerID, wsSum.Slug, teammateID, "contractor engagement ended")
	if err != nil {
		t.Fatalf("OffboardWorkspaceSubject: %v", err)
	}
	if offRes.RevokedDevices != 1 || offRes.MarkedVaultCount != 1 || offRes.OffboardingAdvisory == "" {
		t.Fatalf("unexpected OffboardWorkspaceSubject result: %+v", offRes)
	}

	var auditLogs []models.AuditLog
	_ = db.Find(&auditLogs).Error
	for _, al := range auditLogs {
		if strings.Contains(string(al.NewValue["reason"].(string)), "ultra_secret_team_val_777") {
			t.Fatalf("SECURITY VIOLATION: audit log leaked plaintext secret value")
		}
	}

	// 4. RotateWorkspaceVaultAfterOffboarding generates fresh DEK + epoch 2 + drops device B + keeps local!
	rotRes, err := RotateWorkspaceVaultAfterOffboarding(ctx, db, ownerID, wsSum.Slug, repoDir, ".env.gitm", nil)
	if err != nil {
		t.Fatalf("RotateWorkspaceVaultAfterOffboarding: %v", err)
	}
	if rotRes.RecipientCount != 1 || rotRes.VaultMetadata == nil || rotRes.VaultMetadata.KeyEpoch != 2 || rotRes.VaultMetadata.SecretVersion != 2 {
		t.Fatalf("expected rotated 1 recipient epoch=2 sec#=2, got %+v meta=%+v", rotRes, rotRes.VaultMetadata)
	}
	if rotRes.OffboardingNote == "" {
		t.Fatalf("expected honest offboarding rotation note")
	}

	// Device B identity MUST NOT decrypt rotated DEK!
	afterRaw, _ := os.ReadFile(rotRes.VaultFile)
	afterEntries, _, _ := ParseDotEnv(afterRaw)
	afterDEK := ""
	for _, e := range afterEntries {
		if e.Kind == "comment" && strings.HasPrefix(strings.TrimSpace(e.RawLine), envVaultDEKPrefix) {
			afterDEK = strings.TrimPrefix(strings.TrimSpace(e.RawLine), envVaultDEKPrefix)
		}
	}
	if _, err := unwrapDEKWithAge(afterDEK, []age.Identity{devBIdentity}); err == nil {
		t.Fatalf("SECURITY VIOLATION: revoked device B still unwrapped rotated vault DEK!")
	}
}

func TestAccessLease_RequestApproveUseExpiryRevokeAndDenyOverride(t *testing.T) {
	db, ownerID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsSum, err := CreateWorkspace(ctx, db, ownerID, CreateWorkspaceInput{
		Name:           "Prod Lease Org",
		Kind:           models.WorkspaceKindOrganization,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID, _ := uuid.Parse(wsSum.ID)

	// Engineer with standard workspace member role (no vault.access.approve and no vault.secret.decrypt)
	engID := uuid.New()
	if err := db.Exec(
		"INSERT INTO users (id, email, full_name, is_guest, is_active) VALUES (?, ?, ?, 0, 1)",
		engID.String(), "eng@lease.example", "Engineer",
	).Error; err != nil {
		t.Fatalf("create eng: %v", err)
	}
	if err := db.Create(&models.WorkspaceMembership{
		ID:          uuid.New(),
		WorkspaceID: wsID,
		UserID:      engID,
		Role:        models.WorkspaceRoleMember,
		Status:      models.MembershipStatusActive,
	}).Error; err != nil {
		t.Fatalf("create eng membership: %v", err)
	}

	now := time.Now().UTC()
	// 1. Before lease: RequireAccessLease fails closed with DENY_ACCESS_LEASE_REQUIRED.
	decBefore, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID:      engID,
		Action:             models.PermVaultSecretDecrypt,
		WorkspaceID:        wsID,
		ResourceType:       models.ScopeTypeVault,
		RequireAccessLease: true,
		Environment:        models.EnvTierProduction,
		Now:                now,
	})
	if decBefore.Allowed || decBefore.ReasonCode != ReasonDenyAccessLeaseRequired {
		t.Fatalf("expected DENY_ACCESS_LEASE_REQUIRED before lease, got %+v", decBefore)
	}

	// 2. Engineer submits break-glass request -> engineer CANNOT self-approve!
	req, err := RequestVaultAccessLease(ctx, db, engID, wsSum.Slug, "", "*", models.EnvTierProduction, models.PermVaultSecretDecrypt, "urgent P1 hotfix", 30)
	if err != nil {
		t.Fatalf("RequestVaultAccessLease: %v", err)
	}
	if _, err := ApproveVaultAccessLease(ctx, db, engID, wsSum.Slug, req.ID, "self-approve attempt", now); err == nil {
		t.Fatalf("SECURITY VIOLATION: standard member self-approved break-glass Access Lease!")
	}

	// 3. Workspace owner approves -> engineer now gets ALLOW_ACCESS_LEASE!
	lease, err := ApproveVaultAccessLease(ctx, db, ownerID, wsSum.Slug, req.ID, "approved for P1", now)
	if err != nil {
		t.Fatalf("ApproveVaultAccessLease: %v", err)
	}
	decActive, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID:      engID,
		Action:             models.PermVaultSecretDecrypt,
		WorkspaceID:        wsID,
		ResourceType:       models.ScopeTypeVault,
		RequireAccessLease: true,
		Environment:        models.EnvTierProduction,
		Now:                now.Add(5 * time.Minute),
	})
	if !decActive.Allowed || decActive.ReasonCode != ReasonAllowAccessLease {
		t.Fatalf("expected ALLOW_ACCESS_LEASE while active, got %+v", decActive)
	}

	// 4. After lease expires -> immediately returns DENY_ACCESS_LEASE_REQUIRED.
	decExpired, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID:      engID,
		Action:             models.PermVaultSecretDecrypt,
		WorkspaceID:        wsID,
		ResourceType:       models.ScopeTypeVault,
		RequireAccessLease: true,
		Environment:        models.EnvTierProduction,
		Now:                lease.ExpiresAt.Add(time.Second),
	})
	if decExpired.Allowed || decExpired.ReasonCode != ReasonDenyAccessLeaseRequired {
		t.Fatalf("expected DENY_ACCESS_LEASE_REQUIRED after expiry, got %+v", decExpired)
	}

	// 5. Mandatory DENY overrides active lease; and RevokeVaultAccessLease terminates unexpired lease immediately!
	denyRule, err := BindRole(ctx, db, ownerID, wsSum.Slug, models.SubjectTypeUser, engID.String(), models.PermVaultSecretDecrypt, models.AuthzEffectDeny, models.ScopeTypeVault, "*", nil)
	if err != nil {
		t.Fatalf("BindRole deny: %v", err)
	}
	decDenyWins, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID:      engID,
		Action:             models.PermVaultSecretDecrypt,
		WorkspaceID:        wsID,
		ResourceType:       models.ScopeTypeVault,
		RequireAccessLease: true,
		Environment:        models.EnvTierProduction,
		Now:                now.Add(5 * time.Minute),
	})
	if decDenyWins.Allowed || decDenyWins.ReasonCode != ReasonDenyPolicyExplicitDeny {
		t.Fatalf("expected mandatory DENY to override active Access Lease, got %+v", decDenyWins)
	}
	_ = RevokeRoleBinding(ctx, db, ownerID, wsSum.Slug, denyRule.ID)

	if err := RevokeVaultAccessLease(ctx, db, ownerID, wsSum.Slug, lease.ID); err != nil {
		t.Fatalf("RevokeVaultAccessLease: %v", err)
	}
	decRevoked, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID:      engID,
		Action:             models.PermVaultSecretDecrypt,
		WorkspaceID:        wsID,
		ResourceType:       models.ScopeTypeVault,
		RequireAccessLease: true,
		Environment:        models.EnvTierProduction,
		Now:                now.Add(5 * time.Minute),
	})
	if decRevoked.Allowed || decRevoked.ReasonCode != ReasonDenyAccessLeaseRequired {
		t.Fatalf("expected DENY_ACCESS_LEASE_REQUIRED after lease revocation, got %+v", decRevoked)
	}
}
