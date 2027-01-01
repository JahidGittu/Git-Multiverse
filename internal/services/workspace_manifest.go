package services

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	manifestSchemaVersion  = "1.0"
	manifestSignDomain     = "GITM-WORKSPACE-MANIFEST-V1:"
	defaultManifestTTL     = 7 * 24 * time.Hour
	repoManifestRelPath    = ".gitmultiverse/workspace-manifest.json"
)

var (
	ErrManifestTampered          = errors.New("workspace manifest digest mismatch or tampered payload")
	ErrManifestExpired           = errors.New("workspace manifest has expired (freeze protection)")
	ErrManifestRollback          = errors.New("workspace manifest sequence rollback rejected")
	ErrManifestEquivocation      = errors.New("workspace manifest equivocation: conflicting payload at same sequence")
	ErrManifestBrokenChain       = errors.New("workspace manifest prevHash does not match pinned predecessor digest")
	ErrManifestThresholdNotMet   = errors.New("workspace manifest threshold signature requirement not met")
	ErrManifestUntrustedRootLoss = errors.New("new manifest signers are not authorized by pinned root or recovery quorum")
)

// ManifestSignerMeta describes a public Ed25519 governance/root/recovery signer inside a manifest (zero secrets).
type ManifestSignerMeta struct {
	KeyID        string `json:"keyId"`
	Label        string `json:"label"`
	Role         string `json:"role"` // root | governance | recovery
	PublicKeyHex string `json:"publicKeyHex"`
}

// ManifestMemberEntry records workspace membership and lifecycle in a signed snapshot.
type ManifestMemberEntry struct {
	UserID    string `json:"userId"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}

// ManifestTeamEntry records scoped team definitions inside one Workspace.
type ManifestTeamEntry struct {
	TeamID string `json:"teamId"`
	Slug   string `json:"slug"`
	Name   string `json:"name"`
}

// ManifestProjectEntry records projects and environment tiers owned by the Workspace.
type ManifestProjectEntry struct {
	ProjectID       string `json:"projectId"`
	Slug            string `json:"slug"`
	Name            string `json:"name"`
	EnvironmentTier string `json:"environmentTier"`
}

// ManifestGrantEntry records explicit project collaboration grants.
type ManifestGrantEntry struct {
	ProjectID   string `json:"projectId"`
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
	Permissions string `json:"permissions"`
	Status      string `json:"status"`
	ExpiresAt   string `json:"expiresAt,omitempty"`
}

// ManifestRoleBindingEntry records scoped RBAC/deny policy bindings.
type ManifestRoleBindingEntry struct {
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
	Role        string `json:"role"`
	Effect      string `json:"effect"`
	ScopeType   string `json:"scopeType"`
	ScopeID     string `json:"scopeId"`
	Status      string `json:"status"`
	ExpiresAt   string `json:"expiresAt,omitempty"`
}

// ManifestDeviceKeyEntry records enrolled public device encryption keys & key epochs (never private keys).
type ManifestDeviceKeyEntry struct {
	DeviceID     string `json:"deviceId"`
	DeviceName   string `json:"deviceName"`
	AgeRecipient string `json:"ageRecipient"`
	KeyEpoch     int    `json:"keyEpoch"`
	TrustStatus  string `json:"trustStatus"`
}

// WorkspaceManifestPayload holds the complete security metadata snapshot for a Workspace (never secret values or PATs).
type WorkspaceManifestPayload struct {
	SchemaVersion string                     `json:"schemaVersion"`
	WorkspaceID   string                     `json:"workspaceId"`
	WorkspaceSlug string                     `json:"workspaceSlug"`
	WorkspaceKind string                     `json:"workspaceKind"`
	Sequence      uint64                     `json:"sequence"`
	PrevHash      string                     `json:"prevHash,omitempty"`
	IssuedAt      time.Time                  `json:"issuedAt"`
	ExpiresAt     time.Time                  `json:"expiresAt"`
	Threshold     int                        `json:"threshold"`
	RootSigners   []ManifestSignerMeta       `json:"rootSigners"`
	Members       []ManifestMemberEntry      `json:"members"`
	Teams         []ManifestTeamEntry        `json:"teams"`
	Projects      []ManifestProjectEntry     `json:"projects"`
	ProjectGrants []ManifestGrantEntry       `json:"projectGrants"`
	RoleBindings  []ManifestRoleBindingEntry `json:"roleBindings"`
	DeviceKeys    []ManifestDeviceKeyEntry   `json:"deviceKeys"`
	RevokedKeyIDs []string                   `json:"revokedKeyIds"`
	PolicyVersion int                        `json:"policyVersion"`
}

// ManifestSignature captures one Ed25519 signature over CanonicalDigest.
type ManifestSignature struct {
	KeyID      string    `json:"keyId"`
	SignerRole string    `json:"signerRole"`
	SigHex     string    `json:"sigHex"`
	SignedAt   time.Time `json:"signedAt"`
}

// SignedWorkspaceManifest wraps WorkspaceManifestPayload with its deterministic digest and threshold signatures.
type SignedWorkspaceManifest struct {
	Payload         WorkspaceManifestPayload `json:"payload"`
	CanonicalDigest string                   `json:"canonicalDigest"`
	Signatures      []ManifestSignature      `json:"signatures"`
}

// IssueManifestOptions configures publishing and signing of a workspace manifest version.
type IssueManifestOptions struct {
	Threshold       int      `json:"threshold,omitempty"`
	TTLHours        int      `json:"ttlHours,omitempty"`
	SignerKeyIDs    []string `json:"signerKeyIds,omitempty"`
	ExportToRepoDir string   `json:"exportToRepoDir,omitempty"`
}

func workspaceSignerKeyPath(wsID uuid.UUID, keyID string) string {
	return filepath.Join(config.Dir(), "workspace_signers", wsID.String(), keyID+".key.enc")
}

func canonicalizeManifestPayload(in WorkspaceManifestPayload) WorkspaceManifestPayload {
	out := in
	out.IssuedAt = in.IssuedAt.UTC().Truncate(time.Millisecond)
	out.ExpiresAt = in.ExpiresAt.UTC().Truncate(time.Millisecond)
	out.RootSigners = slices.Clone(in.RootSigners)
	out.Members = slices.Clone(in.Members)
	out.Teams = slices.Clone(in.Teams)
	out.Projects = slices.Clone(in.Projects)
	out.ProjectGrants = slices.Clone(in.ProjectGrants)
	out.RoleBindings = slices.Clone(in.RoleBindings)
	out.DeviceKeys = slices.Clone(in.DeviceKeys)
	out.RevokedKeyIDs = slices.Clone(in.RevokedKeyIDs)

	sort.Slice(out.RootSigners, func(i, j int) bool { return out.RootSigners[i].KeyID < out.RootSigners[j].KeyID })
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].UserID < out.Members[j].UserID })
	sort.Slice(out.Teams, func(i, j int) bool { return out.Teams[i].TeamID < out.Teams[j].TeamID })
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].ProjectID < out.Projects[j].ProjectID })
	sort.Slice(out.ProjectGrants, func(i, j int) bool {
		a := out.ProjectGrants[i]
		b := out.ProjectGrants[j]
		return (a.ProjectID + "|" + a.SubjectType + "|" + a.SubjectID) < (b.ProjectID + "|" + b.SubjectType + "|" + b.SubjectID)
	})
	sort.Slice(out.RoleBindings, func(i, j int) bool {
		a := out.RoleBindings[i]
		b := out.RoleBindings[j]
		return (a.ScopeType + "|" + a.ScopeID + "|" + a.SubjectID + "|" + a.Role + "|" + a.Effect) <
			(b.ScopeType + "|" + b.ScopeID + "|" + b.SubjectID + "|" + b.Role + "|" + b.Effect)
	})
	sort.Slice(out.DeviceKeys, func(i, j int) bool { return out.DeviceKeys[i].DeviceID < out.DeviceKeys[j].DeviceID })
	sort.Strings(out.RevokedKeyIDs)
	return out
}

func computeManifestPayloadDigest(payload WorkspaceManifestPayload) (string, error) {
	norm := canonicalizeManifestPayload(payload)
	b, err := json.Marshal(norm)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// CreateWorkspaceSignerKey generates a new Ed25519 root/governance/recovery signer keypair for a Workspace,
// seals the private key under the local device master key, and stores ONLY the public key in the DB.
func CreateWorkspaceSignerKey(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent, label, role string) (*models.WorkspaceSignerKey, error) {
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

	normRole := strings.ToLower(strings.TrimSpace(role))
	switch normRole {
	case "", models.SignerRoleGovernance:
		normRole = models.SignerRoleGovernance
	case models.SignerRoleRoot, models.SignerRoleRecovery:
	default:
		return nil, fmt.Errorf("invalid signer role %q (use root, governance, or recovery)", role)
	}
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = normRole + "-signer"
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate signer key: %w", err)
	}
	pubSum := sha256.Sum256(pub)
	keyID := "k-" + hex.EncodeToString(pubSum[:8])

	mk, err := getOrCreateDeviceMasterKey()
	if err != nil {
		return nil, fmt.Errorf("load device master key: %w", err)
	}
	enc, err := NewEncryptionService(mk)
	if err != nil {
		return nil, err
	}
	sealedPriv, err := enc.Encrypt(hex.EncodeToString(priv))
	if err != nil {
		return nil, err
	}
	privPath := workspaceSignerKeyPath(ws.ID, keyID)
	if err := os.MkdirAll(filepath.Dir(privPath), 0700); err != nil {
		return nil, err
	}
	if err := writePrivateFileAtomic(privPath, []byte(sealedPriv)); err != nil {
		return nil, err
	}

	rec := &models.WorkspaceSignerKey{
		ID:           uuid.New(),
		WorkspaceID:  ws.ID,
		UserID:       userID,
		KeyID:        keyID,
		Label:        cleanLabel,
		Role:         normRole,
		PublicKeyHex: hex.EncodeToString(pub),
		IsRevoked:    false,
	}
	if err := db.WithContext(ctx).Create(rec).Error; err != nil {
		_ = os.Remove(privPath)
		return nil, err
	}
	return rec, nil
}

// SealRecoverySignerWithPassphrase exports an offline passphrase-encrypted backup of a local workspace signer key
// using salted Argon2id + AES-256-GCM so single-device loss never locks out a recovery signer quorum.
func SealRecoverySignerWithPassphrase(wsID uuid.UUID, keyID, passphrase string) (string, error) {
	if strings.TrimSpace(passphrase) == "" {
		return "", errors.New("passphrase is required to seal offline recovery signer")
	}
	priv, err := loadSealedWorkspaceSignerPrivKey(wsID, keyID)
	if err != nil {
		return "", err
	}
	hexBytes := []byte(hex.EncodeToString(priv))
	defer zeroByteSlice(hexBytes)
	defer zeroByteSlice(priv)
	return SealWithPassphraseArgon2id(passphrase, hexBytes)
}

// UnsealRecoverySignerWithPassphrase decrypts an offline recovery signer key sealed with SealRecoverySignerWithPassphrase.
func UnsealRecoverySignerWithPassphrase(sealed, passphrase string) (ed25519.PrivateKey, error) {
	hexBytes, err := OpenWithPassphraseArgon2id(passphrase, strings.TrimSpace(sealed))
	if err != nil {
		return nil, err
	}
	defer zeroByteSlice(hexBytes)
	privBytes, err := hex.DecodeString(strings.TrimSpace(string(hexBytes)))
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return nil, errors.New("corrupt unsealed Ed25519 recovery key")
	}
	return ed25519.PrivateKey(privBytes), nil
}

// RevokeWorkspaceSignerKey marks a signer key revoked so future manifests exclude it and list its KeyID under RevokedKeyIDs.
func RevokeWorkspaceSignerKey(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent, keyID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return err
	}
	res := db.WithContext(ctx).Model(&models.WorkspaceSignerKey{}).
		Where("workspace_id = ? AND key_id = ?", ws.ID, strings.TrimSpace(keyID)).
		Update("is_revoked", true)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("signer key %q not found in workspace %q", keyID, ws.Slug)
	}
	return nil
}

func loadSealedWorkspaceSignerPrivKey(wsID uuid.UUID, keyID string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(workspaceSignerKeyPath(wsID, keyID))
	if err != nil {
		return nil, fmt.Errorf("private key for signer %q not present on this device: %w", keyID, err)
	}
	mk, err := loadDeviceMasterKey()
	if err != nil {
		return nil, err
	}
	enc, err := NewEncryptionService(mk)
	if err != nil {
		return nil, err
	}
	privHex, err := enc.Decrypt(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("decrypt local signer key %q: %w", keyID, err)
	}
	privBytes, err := hex.DecodeString(strings.TrimSpace(privHex))
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("corrupt Ed25519 private key for %q", keyID)
	}
	return ed25519.PrivateKey(privBytes), nil
}

// IssueSignedWorkspaceManifest builds a fresh governance snapshot from DB state (zero plaintext secrets),
// chains sequence & PrevHash cleanly, signs with active local signer keys, verifies threshold compliance,
// stores in signed_manifest_versions, and optionally writes .gitmultiverse/workspace-manifest.json.
func IssueSignedWorkspaceManifest(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string, opts IssueManifestOptions) (*SignedWorkspaceManifest, error) {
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

	var allSigners []models.WorkspaceSignerKey
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at ASC").Find(&allSigners).Error
	if len(allSigners) == 0 {
		firstKey, kErr := CreateWorkspaceSignerKey(ctx, db, userID, ws.ID.String(), "primary-root", models.SignerRoleRoot)
		if kErr != nil {
			return nil, kErr
		}
		allSigners = append(allSigners, *firstKey)
	}

	rootSigners := make([]ManifestSignerMeta, 0)
	revokedIDs := make([]string, 0)
	activeSigners := make([]models.WorkspaceSignerKey, 0)
	for _, s := range allSigners {
		if s.IsRevoked {
			revokedIDs = append(revokedIDs, s.KeyID)
			continue
		}
		activeSigners = append(activeSigners, s)
		rootSigners = append(rootSigners, ManifestSignerMeta{
			KeyID:        s.KeyID,
			Label:        s.Label,
			Role:         s.Role,
			PublicKeyHex: s.PublicKeyHex,
		})
	}
	if len(activeSigners) == 0 {
		return nil, errors.New("no active non-revoked workspace signer keys remain; add a recovery/root key before publishing")
	}

	threshold := opts.Threshold
	if threshold <= 0 {
		threshold = 1
	}
	if threshold > len(activeSigners) {
		return nil, fmt.Errorf("requested signature threshold (%d) exceeds active non-revoked signer keys (%d)", threshold, len(activeSigners))
	}

	var prevEnv *SignedWorkspaceManifest
	var prevRecord models.SignedManifestRecord
	nextSeq := uint64(1)
	prevHash := ""
	if db.WithContext(ctx).Where("workspace_id = ? AND is_trusted = ?", ws.ID, true).Order("sequence DESC").First(&prevRecord).Error == nil {
		nextSeq = prevRecord.Sequence + 1
		prevHash = prevRecord.PayloadHash
		var parsedPrev SignedWorkspaceManifest
		if json.Unmarshal([]byte(prevRecord.ManifestJSON), &parsedPrev) == nil {
			prevEnv = &parsedPrev
		}
	}

	var memberships []models.WorkspaceMembership
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&memberships).Error
	memEntries := make([]ManifestMemberEntry, 0, len(memberships))
	for _, m := range memberships {
		exp := ""
		if m.ExpiresAt != nil {
			exp = m.ExpiresAt.UTC().Format(time.RFC3339)
		}
		memEntries = append(memEntries, ManifestMemberEntry{
			UserID:    m.UserID.String(),
			Role:      m.Role,
			Status:    m.Status,
			ExpiresAt: exp,
		})
	}

	var teams []models.WorkspaceTeam
	_ = db.WithContext(ctx).Where("workspace_id = ? AND is_active = ?", ws.ID, true).Find(&teams).Error
	teamEntries := make([]ManifestTeamEntry, 0, len(teams))
	for _, t := range teams {
		teamEntries = append(teamEntries, ManifestTeamEntry{
			TeamID: t.ID.String(),
			Slug:   t.Slug,
			Name:   t.Name,
		})
	}

	var projs []models.WorkspaceProject
	_ = db.WithContext(ctx).Where("workspace_id = ? AND is_active = ?", ws.ID, true).Find(&projs).Error
	projEntries := make([]ManifestProjectEntry, 0, len(projs))
	for _, p := range projs {
		projEntries = append(projEntries, ManifestProjectEntry{
			ProjectID:       p.ID.String(),
			Slug:            p.Slug,
			Name:            p.Name,
			EnvironmentTier: p.EnvironmentTier,
		})
	}

	var grants []models.ProjectGrant
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&grants).Error
	grantEntries := make([]ManifestGrantEntry, 0, len(grants))
	for _, g := range grants {
		exp := ""
		if g.ExpiresAt != nil {
			exp = g.ExpiresAt.UTC().Format(time.RFC3339)
		}
		grantEntries = append(grantEntries, ManifestGrantEntry{
			ProjectID:   g.ProjectID.String(),
			SubjectType: g.SubjectType,
			SubjectID:   g.SubjectID.String(),
			Permissions: g.Permissions,
			Status:      g.Status,
			ExpiresAt:   exp,
		})
	}

	var bindings []models.RoleBinding
	_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&bindings).Error
	bindingEntries := make([]ManifestRoleBindingEntry, 0, len(bindings))
	for _, rb := range bindings {
		exp := ""
		if rb.ExpiresAt != nil {
			exp = rb.ExpiresAt.UTC().Format(time.RFC3339)
		}
		bindingEntries = append(bindingEntries, ManifestRoleBindingEntry{
			SubjectType: rb.SubjectType,
			SubjectID:   rb.SubjectID.String(),
			Role:        rb.Role,
			Effect:      rb.Effect,
			ScopeType:   rb.ScopeType,
			ScopeID:     rb.ScopeID,
			Status:      rb.Status,
			ExpiresAt:   exp,
		})
	}

	// Include ONLY public device encryption keys (trusted/revoked state + PQ ageRecipient), NEVER private keys.
	devEntries := make([]ManifestDeviceKeyEntry, 0)
	if selfDev, sErr := EnsureDeviceIdentity(); sErr == nil && selfDev != nil && selfDev.AgeRecipient != "" {
		devEntries = append(devEntries, ManifestDeviceKeyEntry{
			DeviceID:     selfDev.DeviceID,
			DeviceName:   selfDev.DeviceName,
			AgeRecipient: selfDev.AgeRecipient,
			KeyEpoch:     1,
			TrustStatus:  DeviceTrustStatusTrusted,
		})
	}
	if paired, pErr := ListDeviceTrustRecords(); pErr == nil {
		for _, p := range paired {
			if p.IsSelf || strings.TrimSpace(p.AgeRecipient) == "" {
				continue
			}
			devEntries = append(devEntries, ManifestDeviceKeyEntry{
				DeviceID:     p.DeviceID,
				DeviceName:   p.DeviceName,
				AgeRecipient: p.AgeRecipient,
				KeyEpoch:     1,
				TrustStatus:  p.TrustStatus,
			})
		}
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	ttl := defaultManifestTTL
	if opts.TTLHours > 0 {
		ttl = time.Duration(opts.TTLHours) * time.Hour
	}

	payload := canonicalizeManifestPayload(WorkspaceManifestPayload{
		SchemaVersion: manifestSchemaVersion,
		WorkspaceID:   ws.ID.String(),
		WorkspaceSlug: ws.Slug,
		WorkspaceKind: ws.Kind,
		Sequence:      nextSeq,
		PrevHash:      prevHash,
		IssuedAt:      now,
		ExpiresAt:     now.Add(ttl),
		Threshold:     threshold,
		RootSigners:   rootSigners,
		Members:       memEntries,
		Teams:         teamEntries,
		Projects:      projEntries,
		ProjectGrants: grantEntries,
		RoleBindings:  bindingEntries,
		DeviceKeys:    devEntries,
		RevokedKeyIDs: revokedIDs,
		PolicyVersion: 1,
	})

	digest, err := computeManifestPayloadDigest(payload)
	if err != nil {
		return nil, err
	}

	selectedKeyFilter := make(map[string]bool)
	for _, id := range opts.SignerKeyIDs {
		if t := strings.TrimSpace(id); t != "" {
			selectedKeyFilter[t] = true
		}
	}

	sigs := make([]ManifestSignature, 0, len(activeSigners))
	msg := []byte(manifestSignDomain + digest)
	for _, sk := range activeSigners {
		if len(selectedKeyFilter) > 0 && !selectedKeyFilter[sk.KeyID] {
			continue
		}
		priv, lErr := loadSealedWorkspaceSignerPrivKey(ws.ID, sk.KeyID)
		if lErr != nil {
			continue
		}
		rawSig := ed25519.Sign(priv, msg)
		sigs = append(sigs, ManifestSignature{
			KeyID:      sk.KeyID,
			SignerRole: sk.Role,
			SigHex:     hex.EncodeToString(rawSig),
			SignedAt:   now,
		})
	}

	env := &SignedWorkspaceManifest{
		Payload:         payload,
		CanonicalDigest: digest,
		Signatures:      sigs,
	}

	if _, vErr := VerifySignedWorkspaceManifest(env, prevEnv, now); vErr != nil {
		return nil, vErr
	}

	rawJSON, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return nil, err
	}
	rec := &models.SignedManifestRecord{
		ID:           uuid.New(),
		WorkspaceID:  ws.ID,
		Sequence:     payload.Sequence,
		PrevHash:     payload.PrevHash,
		PayloadHash:  digest,
		Threshold:    payload.Threshold,
		IssuedAt:     payload.IssuedAt,
		ExpiresAt:    payload.ExpiresAt,
		ManifestJSON: string(rawJSON),
		IsTrusted:    true,
	}
	if err := db.WithContext(ctx).Create(rec).Error; err != nil {
		return nil, err
	}

	if strings.TrimSpace(opts.ExportToRepoDir) != "" {
		if wErr := WriteManifestToRepo(opts.ExportToRepoDir, env); wErr != nil {
			return env, wErr
		}
	}
	return env, nil
}

// VerifySignedWorkspaceManifest strictly enforces integrity, expiry (anti-freeze), anti-rollback,
// hash chaining, and unique Ed25519 threshold signatures (including pinned predecessor root authorization).
func VerifySignedWorkspaceManifest(env, pinnedPrev *SignedWorkspaceManifest, now time.Time) (int, error) {
	if env == nil {
		return 0, errors.New("manifest is nil")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if env.Payload.SchemaVersion != manifestSchemaVersion {
		return 0, fmt.Errorf("unsupported manifest schemaVersion %q", env.Payload.SchemaVersion)
	}
	if env.Payload.Threshold < 1 {
		return 0, ErrManifestThresholdNotMet
	}

	expectedDigest, err := computeManifestPayloadDigest(env.Payload)
	if err != nil {
		return 0, err
	}
	if !strings.EqualFold(expectedDigest, strings.TrimSpace(env.CanonicalDigest)) {
		return 0, ErrManifestTampered
	}

	if !env.Payload.ExpiresAt.After(now) {
		return 0, fmt.Errorf("%w (expired at %s)", ErrManifestExpired, env.Payload.ExpiresAt.Format(time.RFC3339))
	}

	if pinnedPrev != nil {
		if !strings.EqualFold(pinnedPrev.Payload.WorkspaceID, env.Payload.WorkspaceID) {
			return 0, errors.New("manifest workspaceId does not match pinned workspace")
		}
		if env.Payload.Sequence < pinnedPrev.Payload.Sequence {
			return 0, fmt.Errorf("%w: got seq %d < pinned seq %d", ErrManifestRollback, env.Payload.Sequence, pinnedPrev.Payload.Sequence)
		}
		if env.Payload.Sequence == pinnedPrev.Payload.Sequence && !strings.EqualFold(env.CanonicalDigest, pinnedPrev.CanonicalDigest) {
			return 0, fmt.Errorf("%w: seq %d digest differs from pinned state", ErrManifestEquivocation, env.Payload.Sequence)
		}
		if env.Payload.Sequence == pinnedPrev.Payload.Sequence+1 && !strings.EqualFold(env.Payload.PrevHash, pinnedPrev.CanonicalDigest) {
			return 0, fmt.Errorf("%w: prevHash %q != %q", ErrManifestBrokenChain, env.Payload.PrevHash, pinnedPrev.CanonicalDigest)
		}
		if env.Payload.Threshold < pinnedPrev.Payload.Threshold && !hasValidRecoverySignature(env, pinnedPrev) {
			return 0, fmt.Errorf("%w: cannot lower threshold (%d < pinned %d) without recovery key signature", ErrManifestUntrustedRootLoss, env.Payload.Threshold, pinnedPrev.Payload.Threshold)
		}
	}

	validCount := countUniqueValidSignatures(env.CanonicalDigest, env.Payload.RootSigners, env.Payload.RevokedKeyIDs, env.Signatures)
	if validCount < env.Payload.Threshold {
		return validCount, fmt.Errorf("%w: got %d valid unique signature(s), require %d", ErrManifestThresholdNotMet, validCount, env.Payload.Threshold)
	}

	// Prevent rogue root key replacement: advancing manifests must ALSO pass pinned predecessor root quorum (or recovery key).
	if pinnedPrev != nil && env.Payload.Sequence > pinnedPrev.Payload.Sequence {
		pinnedCount := countUniqueValidSignatures(env.CanonicalDigest, pinnedPrev.Payload.RootSigners, pinnedPrev.Payload.RevokedKeyIDs, env.Signatures)
		if pinnedCount < pinnedPrev.Payload.Threshold && !hasValidRecoverySignature(env, pinnedPrev) {
			return validCount, fmt.Errorf("%w: got %d pinned signer signature(s), require %d", ErrManifestUntrustedRootLoss, pinnedCount, pinnedPrev.Payload.Threshold)
		}
	}

	return validCount, nil
}

func countUniqueValidSignatures(digest string, signers []ManifestSignerMeta, revoked []string, sigs []ManifestSignature) int {
	revokedMap := make(map[string]bool, len(revoked))
	for _, r := range revoked {
		revokedMap[strings.TrimSpace(r)] = true
	}
	signerByID := make(map[string]ManifestSignerMeta, len(signers))
	for _, s := range signers {
		if !revokedMap[s.KeyID] {
			signerByID[s.KeyID] = s
		}
	}

	msg := []byte(manifestSignDomain + digest)
	seenKeys := make(map[string]bool)
	valid := 0
	for _, sig := range sigs {
		if seenKeys[sig.KeyID] {
			continue
		}
		meta, ok := signerByID[sig.KeyID]
		if !ok {
			continue
		}
		pubBytes, pErr := hex.DecodeString(strings.TrimSpace(meta.PublicKeyHex))
		sigBytes, sErr := hex.DecodeString(strings.TrimSpace(sig.SigHex))
		if pErr != nil || sErr != nil || len(pubBytes) != ed25519.PublicKeySize || len(sigBytes) != ed25519.SignatureSize {
			continue
		}
		if ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sigBytes) {
			seenKeys[sig.KeyID] = true
			valid++
		}
	}
	return valid
}

func hasValidRecoverySignature(env, pinned *SignedWorkspaceManifest) bool {
	if pinned == nil {
		return false
	}
	revoked := make(map[string]bool, len(pinned.Payload.RevokedKeyIDs))
	for _, r := range pinned.Payload.RevokedKeyIDs {
		revoked[strings.TrimSpace(r)] = true
	}
	recoverySigners := make([]ManifestSignerMeta, 0)
	for _, s := range pinned.Payload.RootSigners {
		if !revoked[s.KeyID] && strings.EqualFold(s.Role, models.SignerRoleRecovery) {
			recoverySigners = append(recoverySigners, s)
		}
	}
	if len(recoverySigners) == 0 {
		return false
	}
	return countUniqueValidSignatures(env.CanonicalDigest, recoverySigners, pinned.Payload.RevokedKeyIDs, env.Signatures) >= 1
}

// WriteManifestToRepo exports a signed workspace manifest into <repoDir>/.gitmultiverse/workspace-manifest.json
// without including any plaintext secrets or credentials.
func WriteManifestToRepo(repoDir string, env *SignedWorkspaceManifest) error {
	cleanDir, err := ValidateSafeDirectoryPath(repoDir)
	if err != nil {
		return err
	}
	outPath := filepath.Join(cleanDir, filepath.FromSlash(repoManifestRelPath))
	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, append(b, '\n'), 0644)
}

// VerifyRepoManifestFile loads <repoDir>/.gitmultiverse/workspace-manifest.json and validates it against
// any pinned trusted manifest stored in DB for that workspace (fail-closed on tamper/rollback/expiry).
func VerifyRepoManifestFile(ctx context.Context, db *gorm.DB, manifestOrRepoPath string) (*SignedWorkspaceManifest, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	target := strings.TrimSpace(manifestOrRepoPath)
	info, statErr := os.Stat(target)
	if statErr == nil && info.IsDir() {
		target = filepath.Join(target, filepath.FromSlash(repoManifestRelPath))
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	var env SignedWorkspaceManifest
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("parse workspace manifest JSON: %w", err)
	}

	var pinned *SignedWorkspaceManifest
	if db != nil && env.Payload.WorkspaceID != "" {
		if wsID, pErr := uuid.Parse(env.Payload.WorkspaceID); pErr == nil {
			var prevRec models.SignedManifestRecord
			if db.WithContext(ctx).Where("workspace_id = ? AND is_trusted = ?", wsID, true).Order("sequence DESC").First(&prevRec).Error == nil {
				var pEnv SignedWorkspaceManifest
				if json.Unmarshal([]byte(prevRec.ManifestJSON), &pEnv) == nil {
					pinned = &pEnv
				}
			}
		}
	}

	if _, vErr := VerifySignedWorkspaceManifest(&env, pinned, time.Now().UTC()); vErr != nil {
		return &env, vErr
	}
	return &env, nil
}
