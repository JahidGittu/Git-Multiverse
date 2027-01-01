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
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	DeviceTrustStatusPending = "pending"
	DeviceTrustStatusTrusted = "trusted"
	DeviceTrustStatusRevoked = "revoked"

	deviceTrustRegistryFile = "device_trust_registry.json"
)

var deviceTrustMu sync.Mutex

// DeviceTrustRecord tracks explicit local enrollment, approval, tamper detection, and revocation
// for every peer or GitHub Vault device key discovered by this machine.
type DeviceTrustRecord struct {
	DeviceID        string     `json:"deviceId"`
	DeviceName      string     `json:"deviceName"`
	Source          string     `json:"source"` // self | github-vault | lan
	AgeRecipient    string     `json:"ageRecipient,omitempty"`
	EnvAgeRecipient string     `json:"envAgeRecipient,omitempty"`
	Fingerprint     string     `json:"fingerprint,omitempty"`
	KeyHash         string     `json:"keyHash"`
	HostSlotHash    string     `json:"hostSlotHash,omitempty"`
	TrustStatus     string     `json:"trustStatus"` // pending | trusted | revoked
	IsSelf          bool       `json:"isSelf,omitempty"`
	TamperAlert     string     `json:"tamperAlert,omitempty"`
	FirstSeenAt     time.Time  `json:"firstSeenAt"`
	UpdatedAt       *time.Time `json:"updatedAt,omitempty"`
	ApprovedAt      *time.Time `json:"approvedAt,omitempty"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
}

// DevicePruneResult summarizes stale/duplicate GitHub Vault device cleanup.
type DevicePruneResult struct {
	RemovedCount      int      `json:"removedCount"`
	VaultDeletedCount int      `json:"vaultDeletedCount"`
	RemovedDeviceIDs  []string `json:"removedDeviceIds,omitempty"`
	RemainingCount    int      `json:"remainingCount"`
}

func computeDeviceKeyDigest(ageRecip, envRecip string) (keyHash, fingerprint string) {
	canonical := strings.TrimSpace(ageRecip) + "\n" + strings.TrimSpace(envRecip)
	sum := sha256.Sum256([]byte(canonical))
	hexSum := hex.EncodeToString(sum[:])
	return hexSum, "SHA256:" + hexSum[:16]
}

func loadDeviceTrustRegistryLocked() map[string]DeviceTrustRecord {
	out := make(map[string]DeviceTrustRecord)
	path := filepath.Join(configDirSafe(), deviceTrustRegistryFile)
	if _, err := EnsureRegularSafeFile(path, true); err != nil {
		return out
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var list []DeviceTrustRecord
	if json.Unmarshal(raw, &list) == nil {
		for _, rec := range list {
			if strings.TrimSpace(rec.DeviceID) != "" {
				out[rec.DeviceID] = rec
			}
		}
	}
	return out
}

func saveDeviceTrustRegistryLocked(reg map[string]DeviceTrustRecord) error {
	dir, err := shelfConfigDir()
	if err != nil {
		return err
	}
	list := make([]DeviceTrustRecord, 0, len(reg))
	for _, rec := range reg {
		list = append(list, rec)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].DeviceName) < strings.ToLower(list[j].DeviceName)
	})
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFileAtomic(filepath.Join(dir, deviceTrustRegistryFile), b)
}

func configDirSafe() string {
	dir, err := shelfConfigDir()
	if err != nil {
		return ""
	}
	return dir
}

// ListDeviceTrustRecords returns this machine first (always trusted locally) followed by all known
// GitHub Vault and LAN peer device records with explicit pending/trusted/revoked statuses.
func ListDeviceTrustRecords() ([]DeviceTrustRecord, error) {
	selfDev, selfErr := EnsureDeviceIdentity()
	envRecip := ""
	if localEnvID, lErr := EnsureLocalEnvIdentity(); lErr == nil && localEnvID != nil {
		envRecip = localEnvID.Recipient().String()
	}

	deviceTrustMu.Lock()
	reg := loadDeviceTrustRegistryLocked()
	deviceTrustMu.Unlock()

	var out []DeviceTrustRecord
	seen := make(map[string]bool)
	if selfErr == nil && selfDev != nil && selfDev.DeviceID != "" {
		kh, fp := computeDeviceKeyDigest(selfDev.AgeRecipient, envRecip)
		now := time.Now().UTC()
		out = append(out, DeviceTrustRecord{
			DeviceID:        selfDev.DeviceID,
			DeviceName:      selfDev.DeviceName,
			Source:          "self",
			AgeRecipient:    selfDev.AgeRecipient,
			EnvAgeRecipient: envRecip,
			Fingerprint:     fp,
			KeyHash:         kh,
			HostSlotHash:    selfDev.HostSlotHash,
			TrustStatus:     DeviceTrustStatusTrusted,
			IsSelf:          true,
			FirstSeenAt:     now,
			ApprovedAt:      &now,
		})
		seen[selfDev.DeviceID] = true
	}

	slottedNames := make(map[string]bool)
	selfNameKey := ""
	selfSlot := ""
	if selfErr == nil && selfDev != nil {
		selfNameKey = strings.ToLower(strings.TrimSpace(selfDev.DeviceName))
		selfSlot = strings.TrimSpace(selfDev.HostSlotHash)
		if selfSlot != "" && selfNameKey != "" {
			slottedNames[selfNameKey] = true
		}
	}
	for _, rec := range reg {
		if strings.TrimSpace(rec.HostSlotHash) != "" {
			nk := strings.ToLower(strings.TrimSpace(rec.DeviceName))
			if nk != "" {
				slottedNames[nk] = true
			}
		}
	}

	var rest []DeviceTrustRecord
	for _, rec := range reg {
		if seen[rec.DeviceID] {
			continue
		}
		if rec.TrustStatus == DeviceTrustStatusPending && strings.TrimSpace(rec.HostSlotHash) == "" {
			nk := strings.ToLower(strings.TrimSpace(rec.DeviceName))
			if (selfNameKey != "" && nk == selfNameKey) || slottedNames[nk] {
				continue
			}
		}
		seen[rec.DeviceID] = true
		rest = append(rest, rec)
	}
	if devs, err := ListPairedDevices(); err == nil {
		for _, d := range devs {
			if d.DeviceID == "" || seen[d.DeviceID] {
				continue
			}
			seen[d.DeviceID] = true
			kh, fp := computeDeviceKeyDigest(d.AgeRecipient, "")
			status := d.TrustStatus
			if status == "" {
				status = DeviceTrustStatusTrusted
			}
			rest = append(rest, DeviceTrustRecord{
				DeviceID:     d.DeviceID,
				DeviceName:   d.DeviceName,
				Source:       "lan",
				AgeRecipient: d.AgeRecipient,
				Fingerprint:  fp,
				KeyHash:      kh,
				TrustStatus:  status,
				FirstSeenAt:  d.PairedAt,
				ApprovedAt:   &d.PairedAt,
			})
		}
	}

	sort.Slice(rest, func(i, j int) bool {
		order := func(s string) int {
			switch s {
			case DeviceTrustStatusPending:
				return 0
			case DeviceTrustStatusTrusted:
				return 1
			default:
				return 2
			}
		}
		if order(rest[i].TrustStatus) != order(rest[j].TrustStatus) {
			return order(rest[i].TrustStatus) < order(rest[j].TrustStatus)
		}
		return strings.ToLower(rest[i].DeviceName) < strings.ToLower(rest[j].DeviceName)
	})
	return append(out, rest...), nil
}

// ReconcileGitHubVaultDevices verifies discovered remote device records against the local trust registry.
// Unseen remote devices enter `pending` status (NOT trusted for encryption until explicitly approved).
// Revoked devices and unexpected key mutations are quarantined and excluded from trusted recipients.
func ReconcileGitHubVaultDevices(records []GitHubVaultDeviceRecord) ([]string, error) {
	selfDev, _ := EnsureDeviceIdentity()
	selfID := ""
	selfNameKey := ""
	selfSlot := ""
	if selfDev != nil {
		selfID = selfDev.DeviceID
		selfNameKey = strings.ToLower(strings.TrimSpace(selfDev.DeviceName))
		selfSlot = selfDev.HostSlotHash
	}

	deviceTrustMu.Lock()
	defer deviceTrustMu.Unlock()

	reg := loadDeviceTrustRegistryLocked()
	changed := false
	now := time.Now().UTC()

	slottedHosts := make(map[string]bool)
	if selfSlot != "" && selfNameKey != "" {
		slottedHosts[selfNameKey] = true
	}
	for _, r := range records {
		if strings.TrimSpace(r.HostSlotHash) != "" {
			nk := strings.ToLower(strings.TrimSpace(r.DeviceName))
			if nk != "" {
				slottedHosts[nk] = true
			}
		}
	}

	for id, rec := range reg {
		nk := strings.ToLower(strings.TrimSpace(rec.DeviceName))
		isSelfSlotDup := (selfID != "" && id == selfID) || (selfSlot != "" && rec.HostSlotHash == selfSlot)
		isOwnLegacyGhost := rec.HostSlotHash == "" && rec.TrustStatus == DeviceTrustStatusPending && selfNameKey != "" && nk == selfNameKey
		isUpgradedPeerLegacyGhost := rec.HostSlotHash == "" && rec.TrustStatus == DeviceTrustStatusPending && slottedHosts[nk]
		if isSelfSlotDup || isOwnLegacyGhost || isUpgradedPeerLegacyGhost {
			delete(reg, id)
			changed = true
		}
	}

	for _, r := range records {
		id := strings.TrimSpace(r.DeviceID)
		nk := strings.ToLower(strings.TrimSpace(r.DeviceName))
		if id == "" || (selfID != "" && id == selfID) || (selfSlot != "" && r.HostSlotHash == selfSlot) {
			continue
		}
		if strings.TrimSpace(r.HostSlotHash) == "" && selfNameKey != "" && nk == selfNameKey {
			if existing, ok := reg[id]; !ok || existing.TrustStatus == DeviceTrustStatusPending {
				continue
			}
		}
		var updatedAtPtr *time.Time
		if !r.UpdatedAt.IsZero() {
			u := r.UpdatedAt.UTC()
			updatedAtPtr = &u
		}
		ageR := strings.TrimSpace(r.AgeRecipient)
		envR := strings.TrimSpace(r.EnvAgeRecipient)
		validKeys := []string{}
		for _, k := range []string{ageR, envR} {
			if k != "" {
				if _, _, err := ParseRecipientStrings([]string{k}); err == nil {
					validKeys = append(validKeys, k)
				} else {
					if k == ageR {
						ageR = ""
					}
					if k == envR {
						envR = ""
					}
				}
			}
		}
		if len(validKeys) == 0 {
			continue
		}
		kh, fp := computeDeviceKeyDigest(ageR, envR)

		existing, exists := reg[id]
		if !exists {
			reg[id] = DeviceTrustRecord{
				DeviceID:        id,
				DeviceName:      strings.TrimSpace(r.DeviceName),
				Source:          "github-vault",
				AgeRecipient:    ageR,
				EnvAgeRecipient: envR,
				Fingerprint:     fp,
				KeyHash:         kh,
				HostSlotHash:    strings.TrimSpace(r.HostSlotHash),
				TrustStatus:     DeviceTrustStatusPending,
				FirstSeenAt:     now,
				UpdatedAt:       updatedAtPtr,
			}
			changed = true
			continue
		}
		if existing.TrustStatus == DeviceTrustStatusRevoked {
			// Revoked devices NEVER regain trust automatically.
			continue
		}
		if existing.TrustStatus == DeviceTrustStatusTrusted && existing.KeyHash != "" && existing.KeyHash != kh {
			// Unexpected key swap on a previously trusted device -> quarantine to pending!
			existing.TrustStatus = DeviceTrustStatusPending
			existing.AgeRecipient = ageR
			existing.EnvAgeRecipient = envR
			existing.Fingerprint = fp
			existing.KeyHash = kh
			existing.HostSlotHash = strings.TrimSpace(r.HostSlotHash)
			existing.TamperAlert = "Public key changed on remote vault — verify fingerprint and re-approve manually before trusting."
			existing.ApprovedAt = nil
			existing.UpdatedAt = updatedAtPtr
			reg[id] = existing
			changed = true
			continue
		}
		if existing.DeviceName != strings.TrimSpace(r.DeviceName) || existing.KeyHash != kh || existing.HostSlotHash != strings.TrimSpace(r.HostSlotHash) {
			existing.DeviceName = strings.TrimSpace(r.DeviceName)
			existing.AgeRecipient = ageR
			existing.EnvAgeRecipient = envR
			existing.Fingerprint = fp
			existing.KeyHash = kh
			existing.HostSlotHash = strings.TrimSpace(r.HostSlotHash)
			existing.UpdatedAt = updatedAtPtr
			reg[id] = existing
			changed = true
		}
	}

	if changed {
		if err := saveDeviceTrustRegistryLocked(reg); err != nil {
			return nil, err
		}
	}

	trustedKeys := collectTrustedVaultKeysLocked(reg)
	CacheGitHubVaultPeerRecipients(trustedKeys)
	return trustedKeys, nil
}

func collectTrustedVaultKeysLocked(reg map[string]DeviceTrustRecord) []string {
	var out []string
	seen := make(map[string]bool)
	for _, rec := range reg {
		if rec.TrustStatus != DeviceTrustStatusTrusted {
			continue
		}
		for _, k := range []string{rec.AgeRecipient, rec.EnvAgeRecipient} {
			t := strings.TrimSpace(k)
			if t == "" || seen[t] {
				continue
			}
			if _, _, err := ParseRecipientStrings([]string{t}); err == nil {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// ApproveTrustedDevice explicitly marks a pending or LAN-paired device trusted for future snapshot/.env encryption.
func ApproveTrustedDevice(deviceID string) error {
	id := strings.TrimSpace(deviceID)
	if id == "" {
		return errors.New("device ID is required")
	}
	deviceTrustMu.Lock()
	defer deviceTrustMu.Unlock()

	reg := loadDeviceTrustRegistryLocked()
	rec, ok := reg[id]
	if !ok {
		return fmt.Errorf("device %q not found in device registry", id)
	}
	if rec.KeyHash == "" {
		rec.KeyHash, rec.Fingerprint = computeDeviceKeyDigest(rec.AgeRecipient, rec.EnvAgeRecipient)
	}
	now := time.Now().UTC()
	rec.TrustStatus = DeviceTrustStatusTrusted
	rec.TamperAlert = ""
	rec.ApprovedAt = &now
	rec.RevokedAt = nil
	reg[id] = rec

	if err := saveDeviceTrustRegistryLocked(reg); err != nil {
		return err
	}
	CacheGitHubVaultPeerRecipients(collectTrustedVaultKeysLocked(reg))
	return nil
}

// RevokeTrustedDevice revokes trust for deviceID across both GitHub Vault recipient cache and paired LAN peers.
func RevokeTrustedDevice(deviceID string) error {
	id := strings.TrimSpace(deviceID)
	if id == "" {
		return errors.New("device ID is required")
	}
	selfDev, _ := EnsureDeviceIdentity()
	if selfDev != nil && selfDev.DeviceID == id {
		return errors.New("cannot revoke the current active device")
	}

	deviceTrustMu.Lock()
	defer deviceTrustMu.Unlock()

	reg := loadDeviceTrustRegistryLocked()
	now := time.Now().UTC()
	if rec, ok := reg[id]; ok {
		rec.TrustStatus = DeviceTrustStatusRevoked
		rec.RevokedAt = &now
		rec.ApprovedAt = nil
		reg[id] = rec
	} else {
		devs, _ := ListPairedDevices()
		var matched *PairedDevice
		for i := range devs {
			if devs[i].DeviceID == id {
				matched = &devs[i]
				break
			}
		}
		if matched == nil {
			return fmt.Errorf("device %q not found", id)
		}
		kh, fp := computeDeviceKeyDigest(matched.AgeRecipient, "")
		reg[id] = DeviceTrustRecord{
			DeviceID:     matched.DeviceID,
			DeviceName:   matched.DeviceName,
			Source:       "lan",
			AgeRecipient: matched.AgeRecipient,
			Fingerprint:  fp,
			KeyHash:      kh,
			TrustStatus:  DeviceTrustStatusRevoked,
			FirstSeenAt:  matched.PairedAt,
			RevokedAt:    &now,
		}
	}

	if err := saveDeviceTrustRegistryLocked(reg); err != nil {
		return err
	}
	_ = markLANPeerRevoked(id)
	CacheGitHubVaultPeerRecipients(collectTrustedVaultKeysLocked(reg))
	return nil
}

func markLANPeerRevoked(deviceID string) error {
	dir, err := shelfConfigDir()
	if err != nil {
		return err
	}
	devs, err := ListPairedDevices()
	if err != nil || len(devs) == 0 {
		return err
	}
	var filtered []PairedDevice
	for _, d := range devs {
		if d.DeviceID == deviceID {
			continue
		}
		filtered = append(filtered, d)
	}
	b, _ := json.MarshalIndent(filtered, "", "  ")
	return writePrivateFileAtomic(filepath.Join(dir, "devices.json"), b)
}

func removeLocalTrustEntry(deviceID string) {
	id := strings.TrimSpace(deviceID)
	if id == "" {
		return
	}
	deviceTrustMu.Lock()
	defer deviceTrustMu.Unlock()
	reg := loadDeviceTrustRegistryLocked()
	if _, ok := reg[id]; ok {
		delete(reg, id)
		_ = saveDeviceTrustRegistryLocked(reg)
		CacheGitHubVaultPeerRecipients(collectTrustedVaultKeysLocked(reg))
	}
}

func deleteDeviceFromGitHubVaults(ctx context.Context, db *gorm.DB, userID uuid.UUID, deviceIDs []string, commitMsg string) (int, error) {
	if db == nil || len(deviceIDs) == 0 {
		return 0, nil
	}
	creds := resolveAllGitHubTokensForVaultCleanup(ctx, db, userID)
	if len(creds) == 0 {
		return 0, nil
	}
	client := newGitHubVaultClient()
	deleted := 0
	var firstErr error
	for _, devID := range deviceIDs {
		seg := sanitizeGitHubVaultSegment(devID)
		if seg == "" || seg == "default" {
			continue
		}
		rel := fmt.Sprintf("devices/%s.json", seg)
		devDeleted := false
		for _, cr := range creds {
			exists, login, cErr := client.CheckPrivateVaultRepo(ctx, cr.Username, cr.Token)
			if cErr != nil || !exists {
				if cErr != nil && firstErr == nil {
					firstErr = cErr
				}
				continue
			}
			if dErr := client.deleteFileContents(ctx, login, rel, cr.Token, commitMsg, ""); dErr != nil {
				if firstErr == nil {
					firstErr = dErr
				}
				continue
			}
			devDeleted = true
		}
		if devDeleted {
			deleted++
		}
	}
	return deleted, firstErr
}

// PurgeTrustedDevice permanently forgets a device from local trust state and (when deleteFromVault is true)
// removes its devices/<id>.json key record from all signed-in GitHub Private Vault repos so future installs do not re-fetch it.
func PurgeTrustedDevice(ctx context.Context, db *gorm.DB, userID uuid.UUID, deviceID string, deleteFromVault bool) error {
	id := strings.TrimSpace(deviceID)
	if id == "" {
		return errors.New("device ID is required")
	}
	selfDev, _ := EnsureDeviceIdentity()
	if selfDev != nil && selfDev.DeviceID == id {
		return errors.New("cannot remove the current active device")
	}

	if deleteFromVault {
		if _, err := deleteDeviceFromGitHubVaults(ctx, db, userID, []string{id}, fmt.Sprintf("chore(device): remove stale device %s from vault ring", id)); err != nil {
			return err
		}
	}

	deviceTrustMu.Lock()
	reg := loadDeviceTrustRegistryLocked()
	delete(reg, id)
	saveErr := saveDeviceTrustRegistryLocked(reg)
	CacheGitHubVaultPeerRecipients(collectTrustedVaultKeysLocked(reg))
	deviceTrustMu.Unlock()

	_ = markLANPeerRevoked(id)
	return saveErr
}

// DisconnectGitHubSyncState removes locally cached GitHub Vault peer entries and recipient cache
// when a user disconnects GitHub sync, while leaving local self identity and LAN pairings intact.
func DisconnectGitHubSyncState() error {
	deviceTrustMu.Lock()
	reg := loadDeviceTrustRegistryLocked()
	changed := false
	for id, rec := range reg {
		if strings.EqualFold(strings.TrimSpace(rec.Source), "github-vault") {
			delete(reg, id)
			changed = true
		}
	}
	var saveErr error
	if changed {
		saveErr = saveDeviceTrustRegistryLocked(reg)
	}
	CacheGitHubVaultPeerRecipients(collectTrustedVaultKeysLocked(reg))
	deviceTrustMu.Unlock()
	return saveErr
}

// RemoveSelfDeviceFromConfiguredVault best-effort removes the current computer's public key record
// from the configured GitHub Private Vault repository on explicit disconnect.
func RemoveSelfDeviceFromConfiguredVault(ctx context.Context, db *gorm.DB, userID uuid.UUID, accountName string) error {
	if db == nil {
		return nil
	}
	selfDev, err := EnsureDeviceIdentity()
	if err != nil || selfDev == nil || strings.TrimSpace(selfDev.DeviceID) == "" {
		return nil
	}
	var creds []githubSyncAccountCreds
	if strings.TrimSpace(accountName) != "" {
		creds = resolveAllGitHubSyncCredentials(ctx, db, userID, accountName)
	} else {
		creds = resolveAllGitHubTokensForVaultCleanup(ctx, db, userID)
	}
	if len(creds) == 0 {
		return nil
	}
	rel := fmt.Sprintf("devices/%s.json", sanitizeGitHubVaultSegment(selfDev.DeviceID))
	client := newGitHubVaultClient()
	for _, cr := range creds {
		exists, login, cErr := client.CheckPrivateVaultRepo(ctx, cr.Username, cr.Token)
		if cErr != nil || !exists {
			continue
		}
		_ = client.deleteFileContents(ctx, login, rel, cr.Token, fmt.Sprintf("chore(device): disconnect %s from sync vault", selfDev.DeviceName), "")
	}
	return nil
}

// PruneStaleVaultDevices removes duplicate/superseded pending or revoked device entries
// (never touching the current active device or explicitly trusted peer devices).
func PruneStaleVaultDevices(ctx context.Context, db *gorm.DB, userID uuid.UUID) (*DevicePruneResult, error) {
	selfDev, _ := EnsureDeviceIdentity()
	selfID := ""
	selfName := ""
	selfSlot := ""
	if selfDev != nil {
		selfID = strings.TrimSpace(selfDev.DeviceID)
		selfName = strings.TrimSpace(selfDev.DeviceName)
		selfSlot = strings.TrimSpace(selfDev.HostSlotHash)
	}

	deviceTrustMu.Lock()
	reg := loadDeviceTrustRegistryLocked()
	snapshot := make([]DeviceTrustRecord, 0, len(reg))
	for _, rec := range reg {
		snapshot = append(snapshot, rec)
	}
	deviceTrustMu.Unlock()

	trustedNames := make(map[string]bool)
	nonTrustedByHost := make(map[string][]DeviceTrustRecord)
	for _, rec := range snapshot {
		nameKey := strings.ToLower(strings.TrimSpace(rec.DeviceName))
		if rec.TrustStatus == DeviceTrustStatusTrusted && nameKey != "" {
			trustedNames[nameKey] = true
		} else if rec.TrustStatus != DeviceTrustStatusTrusted {
			nonTrustedByHost[nameKey] = append(nonTrustedByHost[nameKey], rec)
		}
	}

	recordTime := func(r DeviceTrustRecord) time.Time {
		if r.UpdatedAt != nil && !r.UpdatedAt.IsZero() {
			return *r.UpdatedAt
		}
		return r.FirstSeenAt
	}

	pruneSet := make(map[string]bool)
	for _, rec := range snapshot {
		if rec.DeviceID == "" || rec.DeviceID == selfID || rec.TrustStatus == DeviceTrustStatusTrusted {
			continue
		}
		nameKey := strings.ToLower(strings.TrimSpace(rec.DeviceName))
		if selfSlot != "" && rec.HostSlotHash == selfSlot {
			pruneSet[rec.DeviceID] = true
			continue
		}
		if selfName != "" && strings.EqualFold(strings.TrimSpace(rec.DeviceName), selfName) {
			pruneSet[rec.DeviceID] = true
			continue
		}
		if nameKey != "" && trustedNames[nameKey] {
			pruneSet[rec.DeviceID] = true
			continue
		}
	}

	// For any other hostname with multiple pending/revoked duplicates, retain only the single newest pending entry.
	for _, group := range nonTrustedByHost {
		if len(group) < 2 {
			continue
		}
		sort.Slice(group, func(i, j int) bool {
			// Prefer pending over revoked, then most recent timestamp
			if (group[i].TrustStatus == DeviceTrustStatusPending) != (group[j].TrustStatus == DeviceTrustStatusPending) {
				return group[i].TrustStatus == DeviceTrustStatusPending
			}
			return recordTime(group[i]).After(recordTime(group[j]))
		})
		for i := 1; i < len(group); i++ {
			pruneSet[group[i].DeviceID] = true
		}
	}

	if len(pruneSet) == 0 {
		return &DevicePruneResult{RemainingCount: len(snapshot)}, nil
	}

	ids := make([]string, 0, len(pruneSet))
	for id := range pruneSet {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	vaultDeleted, dErr := deleteDeviceFromGitHubVaults(ctx, db, userID, ids, "chore(device): prune stale duplicate device records from vault ring")
	if dErr != nil {
		return nil, dErr
	}

	deviceTrustMu.Lock()
	reg = loadDeviceTrustRegistryLocked()
	for _, id := range ids {
		delete(reg, id)
	}
	saveErr := saveDeviceTrustRegistryLocked(reg)
	remaining := len(reg)
	CacheGitHubVaultPeerRecipients(collectTrustedVaultKeysLocked(reg))
	deviceTrustMu.Unlock()
	if saveErr != nil {
		return nil, saveErr
	}
	for _, id := range ids {
		_ = markLANPeerRevoked(id)
	}

	return &DevicePruneResult{
		RemovedCount:      len(ids),
		VaultDeletedCount: vaultDeleted,
		RemovedDeviceIDs:  ids,
		RemainingCount:    remaining,
	}, nil
}
