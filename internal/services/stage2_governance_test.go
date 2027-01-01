package services

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

func strPtr(s string) *string { return &s }

func TestAuthz_OwnerNeverImpliesVaultSecretDecrypt(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsSum, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:           "Acme Corp",
		Kind:           models.WorkspaceKindOrganization,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID, _ := uuid.Parse(wsSum.ID)

	// Workspace Head/Owner can manage settings and push repositories...
	decManage, err := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: userID,
		Action:        models.PermWorkspaceSettingsManage,
		WorkspaceID:   wsID,
		ResourceType:  models.ScopeTypeWorkspace,
	})
	if err != nil || !decManage.Allowed {
		t.Fatalf("expected owner to have workspace.settings.manage ALLOW, got %+v err=%v", decManage, err)
	}

	// ...but NEVER implies vault.secret.decrypt without an explicit secret role or grant!
	decDecrypt, err := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: userID,
		Action:        models.PermVaultSecretDecrypt,
		WorkspaceID:   wsID,
		ResourceType:  models.ScopeTypeVault,
	})
	if err != nil {
		t.Fatalf("EvaluateAuthorization: %v", err)
	}
	if decDecrypt.Allowed || decDecrypt.ReasonCode != ReasonDenySeparationOfDutiesVault {
		t.Fatalf("SECURITY VIOLATION: expected owner decrypt DENY (%s), got %+v", ReasonDenySeparationOfDutiesVault, decDecrypt)
	}

	// Explicitly binding vault.secret_reader grants decryption cleanly.
	if _, err := BindRole(ctx, db, userID, wsSum.Slug, models.SubjectTypeUser, "self", models.RoleDefVaultSecretReader, models.AuthzEffectAllow, models.ScopeTypeWorkspace, "", nil); err != nil {
		t.Fatalf("BindRole secret_reader: %v", err)
	}
	decAfter, err := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: userID,
		Action:        models.PermVaultSecretDecrypt,
		WorkspaceID:   wsID,
		ResourceType:  models.ScopeTypeVault,
	})
	if err != nil || !decAfter.Allowed {
		t.Fatalf("expected ALLOW after explicit vault.secret_reader binding, got %+v err=%v", decAfter, err)
	}
}

func TestAuthz_MandatoryDenyOverridesBroadAllow(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsSum, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:           "Fintech Org",
		Kind:           models.WorkspaceKindOrganization,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID, _ := uuid.Parse(wsSum.ID)

	projProd, err := CreateWorkspaceProject(ctx, db, userID, wsSum.Slug, "Prod Vault", models.EnvTierProduction, "Prod secrets")
	if err != nil {
		t.Fatalf("CreateWorkspaceProject prod: %v", err)
	}
	projDev, err := CreateWorkspaceProject(ctx, db, userID, wsSum.Slug, "Dev Sandbox", models.EnvTierDevelopment, "Dev secrets")
	if err != nil {
		t.Fatalf("CreateWorkspaceProject dev: %v", err)
	}

	// Broad workspace-level secret reader allow...
	if _, err := BindRole(ctx, db, userID, wsSum.Slug, models.SubjectTypeUser, "self", models.RoleDefVaultSecretReader, models.AuthzEffectAllow, models.ScopeTypeWorkspace, "", nil); err != nil {
		t.Fatalf("BindRole allow: %v", err)
	}
	// ...overridden on Prod project by explicit mandatory DENY!
	if _, err := BindRole(ctx, db, userID, wsSum.Slug, models.SubjectTypeUser, "self", models.PermVaultSecretDecrypt, models.AuthzEffectDeny, models.ScopeTypeProject, projProd.ID.String(), nil); err != nil {
		t.Fatalf("BindRole deny: %v", err)
	}

	decProd, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: userID,
		Action:        models.PermVaultSecretDecrypt,
		WorkspaceID:   wsID,
		ResourceType:  models.ScopeTypeProject,
		ResourceID:    projProd.ID.String(),
	})
	if decProd.Allowed || decProd.ReasonCode != ReasonDenyPolicyExplicitDeny {
		t.Fatalf("expected mandatory deny override on Prod project, got %+v", decProd)
	}

	decDev, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: userID,
		Action:        models.PermVaultSecretDecrypt,
		WorkspaceID:   wsID,
		ResourceType:  models.ScopeTypeProject,
		ResourceID:    projDev.ID.String(),
	})
	if !decDev.Allowed {
		t.Fatalf("expected Dev project to remain ALLOW cleanly, got %+v", decDev)
	}
}

func TestAuthz_CrossWorkspaceIsolationAndDeviceAndProjectGrants(t *testing.T) {
	db, ownerA, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	// Create Workspace A owned by ownerA
	wsA, err := CreateWorkspace(ctx, db, ownerA, CreateWorkspaceInput{
		Name:           "Client Studio A",
		Kind:           models.WorkspaceKindClient,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace A: %v", err)
	}
	wsAID, _ := uuid.Parse(wsA.ID)
	projShared, err := CreateWorkspaceProject(ctx, db, ownerA, wsA.Slug, "Shared Portal", models.EnvTierStaging, "")
	if err != nil {
		t.Fatalf("CreateWorkspaceProject shared: %v", err)
	}
	projSecret, err := CreateWorkspaceProject(ctx, db, ownerA, wsA.Slug, "Internal Core", models.EnvTierProduction, "")
	if err != nil {
		t.Fatalf("CreateWorkspaceProject secret: %v", err)
	}

	// Create independent User B who is Owner/Admin of Workspace B (NOT a member of Workspace A)
	userB := models.User{
		ID:       uuid.New(),
		Email:    strPtr("contractor-b@partner.example"),
		FullName: "Contractor B",
		IsActive: true,
	}
	if err := db.Exec(
		"INSERT INTO users (id, email, full_name, is_guest, is_active) VALUES (?, ?, ?, 0, 1)",
		userB.ID.String(), *userB.Email, userB.FullName,
	).Error; err != nil {
		t.Fatalf("create userB: %v", err)
	}
	wsB, err := CreateWorkspace(ctx, db, userB.ID, CreateWorkspaceInput{
		Name:           "Agency B",
		Kind:           models.WorkspaceKindOrganization,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace B: %v", err)
	}

	// Before any grant: Agency B owner CANNOT read Client Studio A projects or workspace settings (same opaque error).
	decNoAccess, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: userB.ID,
		Action:        models.PermProjectRead,
		WorkspaceID:   wsAID,
		ResourceType:  models.ScopeTypeProject,
		ResourceID:    projShared.ID.String(),
	})
	if decNoAccess.Allowed || decNoAccess.ReasonCode != ReasonDenyMembershipInactive || strings.Contains(decNoAccess.Explanation, "Client Studio A") {
		t.Fatalf("cross-tenant isolation failed or leaked workspace name: %+v", decNoAccess)
	}

	// Grant ONLY Shared Portal (to Workspace B) with project.read,repository.push
	if _, err := GrantProjectAccess(ctx, db, ownerA, wsA.Slug, projShared.Slug, models.SubjectTypeWorkspace, wsB.Slug, "project.read,repository.push", nil); err != nil {
		t.Fatalf("GrantProjectAccess: %v", err)
	}

	// User B can push Shared Portal...
	decShared, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: userB.ID,
		Action:        models.PermRepoPush,
		WorkspaceID:   wsAID,
		ResourceType:  models.ScopeTypeProject,
		ResourceID:    projShared.ID.String(),
	})
	if !decShared.Allowed || decShared.ReasonCode != ReasonAllowProjectGrant {
		t.Fatalf("expected ALLOW on granted project, got %+v", decShared)
	}

	// ...still CANNOT access Internal Core OR workspace settings OR vault.secret.decrypt!
	for _, tc := range []struct {
		action  string
		resType string
		resID   string
	}{
		{models.PermProjectRead, models.ScopeTypeProject, projSecret.ID.String()},
		{models.PermWorkspaceSettingsManage, models.ScopeTypeWorkspace, ""},
		{models.PermVaultSecretDecrypt, models.ScopeTypeProject, projShared.ID.String()},
	} {
		dec, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
			SubjectUserID: userB.ID,
			Action:        tc.action,
			WorkspaceID:   wsAID,
			ResourceType:  tc.resType,
			ResourceID:    tc.resID,
		})
		if dec.Allowed {
			t.Fatalf("cross-workspace privilege escalation on %+v -> got ALLOW %+v", tc, dec)
		}
	}

	// Revoked or untrusted device blocks sensitive actions cleanly.
	decUntrusted, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: ownerA,
		Action:        models.PermVaultSecretRotate,
		WorkspaceID:   wsAID,
		DeviceID:      "dev-laptop-2",
		DeviceTrusted: false,
	})
	if decUntrusted.Allowed || decUntrusted.ReasonCode != ReasonDenyUntrustedDevice {
		t.Fatalf("expected DENY_UNTRUSTED_DEVICE, got %+v", decUntrusted)
	}

	decRevokedDev, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: ownerA,
		Action:        models.PermRepoPush,
		WorkspaceID:   wsAID,
		DeviceID:      "dev-laptop-lost",
		DeviceRevoked: true,
	})
	if decRevokedDev.Allowed || decRevokedDev.ReasonCode != ReasonDenyRevokedDevice {
		t.Fatalf("expected DENY_REVOKED_DEVICE, got %+v", decRevokedDev)
	}
}

func TestSignedManifest_ChainThresholdTamperRollbackAndFreeze(t *testing.T) {
	db, userID, home := setupTestEnvAndDB(t)
	ctx := context.Background()

	wsSum, err := CreateWorkspace(ctx, db, userID, CreateWorkspaceInput{
		Name:           "Threshold Org",
		Kind:           models.WorkspaceKindOrganization,
		SyncPolicyHint: models.WorkspaceSyncIsolated,
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	wsID, _ := uuid.Parse(wsSum.ID)

	// Create 3 signers: 1 root, 1 governance, 1 offline recovery
	rootKey, err := CreateWorkspaceSignerKey(ctx, db, userID, wsSum.Slug, "Primary Root", models.SignerRoleRoot)
	if err != nil {
		t.Fatalf("CreateWorkspaceSignerKey root: %v", err)
	}
	govKey, err := CreateWorkspaceSignerKey(ctx, db, userID, wsSum.Slug, "SecOps Signer", models.SignerRoleGovernance)
	if err != nil {
		t.Fatalf("CreateWorkspaceSignerKey gov: %v", err)
	}
	recKey, err := CreateWorkspaceSignerKey(ctx, db, userID, wsSum.Slug, "Offline Recovery", models.SignerRoleRecovery)
	if err != nil {
		t.Fatalf("CreateWorkspaceSignerKey recovery: %v", err)
	}

	// Verify SealRecoverySignerWithPassphrase produces Argon2id GMA2 encrypted material (never raw key)
	sealedRec, err := SealRecoverySignerWithPassphrase(wsID, recKey.KeyID, "correct-horse-battery-staple")
	if err != nil || !strings.HasPrefix(sealedRec, passphraseArgon2Prefix) || strings.Contains(sealedRec, "AGE-SECRET") {
		t.Fatalf("SealRecoverySignerWithPassphrase failed: sealedLen=%d err=%v", len(sealedRec), err)
	}
	if _, err := UnsealRecoverySignerWithPassphrase(sealedRec, "wrong-passphrase"); err == nil {
		t.Fatalf("expected UnsealRecoverySignerWithPassphrase with wrong passphrase to fail")
	}
	unsealedRec, err := UnsealRecoverySignerWithPassphrase(sealedRec, "correct-horse-battery-staple")
	if err != nil || len(unsealedRec) == 0 {
		t.Fatalf("expected UnsealRecoverySignerWithPassphrase roundtrip success, got err=%v", err)
	}

	repoDir := home + "/org-manifest-repo"
	initCommittedGitRepo(t, repoDir, "Org Dev", "dev@threshold.example")

	// Issue manifest seq=1 with 2-of-3 threshold and export to repo
	env1, err := IssueSignedWorkspaceManifest(ctx, db, userID, wsSum.Slug, IssueManifestOptions{
		Threshold:       2,
		TTLHours:        48,
		ExportToRepoDir: repoDir,
	})
	if err != nil {
		t.Fatalf("IssueSignedWorkspaceManifest seq=1: %v", err)
	}
	if env1.Payload.Sequence != 1 || env1.Payload.Threshold != 2 || len(env1.Signatures) < 2 {
		t.Fatalf("unexpected env1: seq=%d thresh=%d sigs=%d", env1.Payload.Sequence, env1.Payload.Threshold, len(env1.Signatures))
	}

	// Must never serialize private keys or PATs into manifest JSON
	raw1, _ := json.Marshal(env1)
	if strings.Contains(string(raw1), "AGE-SECRET-KEY") || strings.Contains(string(raw1), "ghp_") {
		t.Fatalf("manifest serialized sensitive key or token material!")
	}

	// Verify from repo file succeeds
	if verified, vErr := VerifyRepoManifestFile(ctx, db, repoDir); vErr != nil || verified.Payload.Sequence != 1 {
		t.Fatalf("VerifyRepoManifestFile failed: err=%v res=%+v", vErr, verified)
	}

	// Threshold attack: single signature OR duplicate signature from same key must FAIL
	dupSigEnv := *env1
	dupSigEnv.Signatures = []ManifestSignature{env1.Signatures[0], env1.Signatures[0]}
	if _, err := VerifySignedWorkspaceManifest(&dupSigEnv, nil, time.Now().UTC()); !errors.Is(err, ErrManifestThresholdNotMet) {
		t.Fatalf("expected ErrManifestThresholdNotMet for duplicated signer key, got: %v", err)
	}

	// Tamper attack: changing member/expiry breaks CanonicalDigest
	tampered := *env1
	tampered.Payload.WorkspaceSlug = "tampered-slug"
	if _, err := VerifySignedWorkspaceManifest(&tampered, nil, time.Now().UTC()); !errors.Is(err, ErrManifestTampered) {
		t.Fatalf("expected ErrManifestTampered on mutated payload, got: %v", err)
	}

	// Freeze attack: checking verification after ExpiresAt rejects expired manifest
	if _, err := VerifySignedWorkspaceManifest(env1, nil, env1.Payload.ExpiresAt.Add(time.Minute)); !errors.Is(err, ErrManifestExpired) {
		t.Fatalf("expected ErrManifestExpired after TTL, got: %v", err)
	}

	// Advance to seq=2 (prevHash links strictly to env1.CanonicalDigest)
	_, _ = CreateWorkspaceProject(ctx, db, userID, wsSum.Slug, "Manifested Project", models.EnvTierProduction, "")
	env2, err := IssueSignedWorkspaceManifest(ctx, db, userID, wsSum.Slug, IssueManifestOptions{
		Threshold:       2,
		ExportToRepoDir: repoDir,
	})
	if err != nil {
		t.Fatalf("IssueSignedWorkspaceManifest seq=2: %v", err)
	}
	if env2.Payload.Sequence != 2 || env2.Payload.PrevHash != env1.CanonicalDigest {
		t.Fatalf("broken manifest hash chain: seq=%d prevHash=%s want=%s", env2.Payload.Sequence, env2.Payload.PrevHash, env1.CanonicalDigest)
	}

	// Rollback attack: presenting seq=1 when seq=2 is pinned MUST fail!
	if _, err := VerifySignedWorkspaceManifest(env1, env2, time.Now().UTC()); !errors.Is(err, ErrManifestRollback) {
		t.Fatalf("expected ErrManifestRollback when replaying seq=1 over seq=2, got: %v", err)
	}

	// Rogue key replacement attack: attacker signs seq=3 with their own unknown Ed25519 key (threshold=1)
	roguePub, roguePriv, _ := ed25519.GenerateKey(rand.Reader)
	roguePayload := env2.Payload
	roguePayload.Sequence = 3
	roguePayload.PrevHash = env2.CanonicalDigest
	roguePayload.Threshold = 1
	roguePayload.RootSigners = []ManifestSignerMeta{{
		KeyID:        "k-rogue",
		Label:        "Attacker",
		Role:         models.SignerRoleRoot,
		PublicKeyHex: hex.EncodeToString(roguePub),
	}}
	rogueDigest, _ := computeManifestPayloadDigest(roguePayload)
	rogueSig := ed25519.Sign(roguePriv, []byte(manifestSignDomain+rogueDigest))
	rogueEnv := &SignedWorkspaceManifest{
		Payload:         roguePayload,
		CanonicalDigest: rogueDigest,
		Signatures: []ManifestSignature{{
			KeyID:      "k-rogue",
			SignerRole: models.SignerRoleRoot,
			SigHex:     hex.EncodeToString(rogueSig),
			SignedAt:   time.Now().UTC(),
		}},
	}
	if _, err := VerifySignedWorkspaceManifest(rogueEnv, env2, time.Now().UTC()); !errors.Is(err, ErrManifestUntrustedRootLoss) {
		t.Fatalf("expected ErrManifestUntrustedRootLoss on forged signer rotation, got: %v", err)
	}

	// Revoke compromised govKey and issue seq=3 cleanly using remaining rootKey + recKey (2-of-2 active)!
	if err := RevokeWorkspaceSignerKey(ctx, db, userID, wsSum.Slug, govKey.KeyID); err != nil {
		t.Fatalf("RevokeWorkspaceSignerKey: %v", err)
	}
	env3, err := IssueSignedWorkspaceManifest(ctx, db, userID, wsSum.Slug, IssueManifestOptions{Threshold: 2})
	if err != nil {
		t.Fatalf("IssueSignedWorkspaceManifest seq=3 after key revocation: %v", err)
	}
	if len(env3.Payload.RevokedKeyIDs) != 1 || env3.Payload.RevokedKeyIDs[0] != govKey.KeyID {
		t.Fatalf("expected %s in RevokedKeyIDs, got %v", govKey.KeyID, env3.Payload.RevokedKeyIDs)
	}

	// Verify fresh-manifest enforcement inside EvaluateAuthorization passes while seq=3 valid, fails if expired
	decFresh, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID:        userID,
		Action:               models.PermRepoPush,
		WorkspaceID:          wsID,
		RequireFreshManifest: true,
	})
	if !decFresh.Allowed {
		t.Fatalf("expected ALLOW with valid seq=3 manifest, got %+v", decFresh)
	}
	if err := db.Model(&models.SignedManifestRecord{}).
		Where("workspace_id = ?", wsID).
		Update("expires_at", time.Now().UTC().Add(-time.Hour)).Error; err != nil {
		t.Fatalf("expire manifest in DB: %v", err)
	}
	decStale, _ := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID:        userID,
		Action:               models.PermRepoPush,
		WorkspaceID:          wsID,
		RequireFreshManifest: true,
	})
	if decStale.Allowed || decStale.ReasonCode != ReasonDenyStaleOrMissingManifest {
		t.Fatalf("expected DENY_STALE_OR_MISSING_MANIFEST after expiry, got %+v", decStale)
	}
	_ = rootKey
}
