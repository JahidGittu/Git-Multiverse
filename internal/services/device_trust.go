package services

import (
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
	TrustStatus     string     `json:"trustStatus"` // pending | trusted | revoked
	IsSelf          bool       `json:"isSelf,omitempty"`
	TamperAlert     string     `json:"tamperAlert,omitempty"`
	FirstSeenAt     time.Time  `json:"firstSeenAt"`
	ApprovedAt      *time.Time `json:"approvedAt,omitempty"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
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
			TrustStatus:     DeviceTrustStatusTrusted,
			IsSelf:          true,
			FirstSeenAt:     now,
			ApprovedAt:      &now,
		})
		seen[selfDev.DeviceID] = true
	}

	var rest []DeviceTrustRecord
	for _, rec := range reg {
		if seen[rec.DeviceID] {
			continue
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
	if selfDev != nil {
		selfID = selfDev.DeviceID
	}

	deviceTrustMu.Lock()
	defer deviceTrustMu.Unlock()

	reg := loadDeviceTrustRegistryLocked()
	changed := false
	now := time.Now().UTC()

	for _, r := range records {
		id := strings.TrimSpace(r.DeviceID)
		if id == "" || (selfID != "" && id == selfID) {
			continue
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
				TrustStatus:     DeviceTrustStatusPending,
				FirstSeenAt:     now,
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
			existing.TamperAlert = "Public key changed on remote vault — verify fingerprint and re-approve manually before trusting."
			existing.ApprovedAt = nil
			reg[id] = existing
			changed = true
			continue
		}
		if existing.DeviceName != strings.TrimSpace(r.DeviceName) || existing.KeyHash != kh {
			existing.DeviceName = strings.TrimSpace(r.DeviceName)
			existing.AgeRecipient = ageR
			existing.EnvAgeRecipient = envR
			existing.Fingerprint = fp
			existing.KeyHash = kh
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
