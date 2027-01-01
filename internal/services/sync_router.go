package services

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"filippo.io/age"
	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	RoutingPolicyPaused  = "paused"
	RoutingPolicyAuto    = "auto"
	RoutingPolicyLANOnly = "lan-only"
	RoutingPolicyGitHub  = "github-vault"
	RoutingPolicyFolder  = "folder"

	lanDialTimeout            = 1500 * time.Millisecond
	pinMaxAttempts            = 3
	pinTTL                    = 120 * time.Second
	maxFolderSnapshotsPerRepo = 5
)

// ProRelayProvider is the clean Open-Core extension interface implemented ONLY by the optional
// private Pro Cloud plugin (`Git-Multiverse-Cloud`) — keeping the public OSS build zero-telemetry.
type ProRelayProvider interface {
	IsConfigured() bool
	PushSnapshot(ctx context.Context, manifest ShelfManifest, cipherBytes []byte) error
	ListInbox(ctx context.Context) ([]ShelfManifest, error)
}

var (
	proRelayMu       sync.RWMutex
	proRelayProvider ProRelayProvider
)

// RegisterProRelayProvider attaches an optional enterprise/cloud relay implementation at runtime.
func RegisterProRelayProvider(p ProRelayProvider) {
	proRelayMu.Lock()
	defer proRelayMu.Unlock()
	proRelayProvider = p
}

func activeProRelay() ProRelayProvider {
	proRelayMu.RLock()
	defer proRelayMu.RUnlock()
	return proRelayProvider
}

// DeviceIdentity holds this machine's local cryptographic identity (stored protected in ~/.config/gitmultiverse/).
type DeviceIdentity struct {
	DeviceID      string `json:"deviceId"`
	DeviceName    string `json:"deviceName"`
	AgeRecipient  string `json:"ageRecipient"`
	AgePrivateKey string `json:"agePrivateKey"`
	HostSlotHash  string `json:"hostSlotHash,omitempty"`
}

// PairedDevice describes an authenticated peer laptop/desktop.
type PairedDevice struct {
	DeviceID     string    `json:"deviceId"`
	DeviceName   string    `json:"deviceName"`
	AgeRecipient string    `json:"ageRecipient"`
	TLSSPKIHash  string    `json:"tlsSpkiHash"`
	TrustStatus  string    `json:"trustStatus,omitempty"` // trusted | revoked
	LastAddr     string    `json:"lastAddr,omitempty"`
	PairedAt     time.Time `json:"pairedAt"`
}

// SyncConfig stores user-selected routing policy (Paused by default; optional Sync Folder path and per-repo permission list).
type SyncConfig struct {
	Policy                 string   `json:"policy"` // paused | auto | lan-only | github-vault | folder
	SyncFolder             string   `json:"syncFolder,omitempty"`
	GitHubAccount          string   `json:"githubAccount,omitempty"`
	AutoIncludeEnv         bool     `json:"autoIncludeEnv,omitempty"`
	AutoOnCommit           bool     `json:"autoOnCommit,omitempty"`
	SyncScope              string   `json:"syncScope,omitempty"`              // "" | "selected" | "workspace"
	WatchedRepos           []string `json:"watchedRepos,omitempty"`           // canonical repo paths approved for sync
	AutoWatchNewRepos      bool     `json:"autoWatchNewRepos,omitempty"`      // automatically add newly gitm init/clone repos
	LanEnabled             bool     `json:"lanEnabled,omitempty"`             // explicit user opt-in for direct Wi-Fi LAN discovery & pairing
	ExperimentalLANEnabled bool     `json:"experimentalLanEnabled,omitempty"` // computed runtime status of GITM_EXPERIMENTAL_LAN=1 or LanEnabled
}

func normalizeWatchedRepoKey(repoDir string) string {
	trimmed := strings.TrimSpace(repoDir)
	if trimmed == "" {
		return ""
	}
	if abs, aErr := filepath.Abs(trimmed); aErr == nil && abs != "" {
		trimmed = abs
	}
	clean := filepath.Clean(trimmed)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != "" {
		clean = filepath.Clean(resolved)
	}
	if os.PathSeparator == '\\' {
		return strings.ToLower(clean)
	}
	return clean
}

// IsRepoWatchedForSync reports whether repoDir is authorized under the current SyncConfig scope.
// Enforces default-deny: requires explicit "selected" scope and a non-empty approved allowlist.
func IsRepoWatchedForSync(cfg SyncConfig, repoDir string) bool {
	if !strings.EqualFold(strings.TrimSpace(cfg.SyncScope), "selected") || len(cfg.WatchedRepos) == 0 {
		return false
	}
	key := normalizeWatchedRepoKey(repoDir)
	if key == "" {
		return false
	}
	for _, w := range cfg.WatchedRepos {
		if normalizeWatchedRepoKey(w) == key {
			return true
		}
	}
	return false
}

// AuthorizeSync validates routing policy, scope safety, and per-repository approval before any transfer runs.
func AuthorizeSync(cfg SyncConfig, repoDir, targetPeerAddr string, allowOneOffUnwatched bool) error {
	if cfg.Policy == RoutingPolicyPaused && strings.TrimSpace(targetPeerAddr) == "" {
		return errors.New("device sync is paused by default (choose approved projects and enable 'auto', 'github-vault', 'lan-only', or 'folder', or use 'gitm shelf export')")
	}
	if strings.EqualFold(strings.TrimSpace(cfg.SyncScope), "workspace") {
		return errors.New("workspace sync scope is disabled until full workspace authorization is available; choose approved projects instead")
	}
	if !allowOneOffUnwatched && !IsRepoWatchedForSync(cfg, repoDir) {
		return errors.New("sync refused: repository is not in your approved projects allowlist")
	}
	return nil
}

// AuthorizeSyncWithContext enforces base sync permissions plus workspace isolation (Restrictive-Wins):
// blocks transfers when workspace membership is inactive, workspace sync policy is paused,
// context is ambiguous, or an isolated client/org workspace targets a mismatched GitHub vault account.
func AuthorizeSyncWithContext(ctx context.Context, db *gorm.DB, userID uuid.UUID, cfg SyncConfig, repoDir, targetPeerAddr string, allowOneOffUnwatched bool) (*RepoContextResult, error) {
	if err := AuthorizeSync(cfg, repoDir, targetPeerAddr, allowOneOffUnwatched); err != nil {
		return nil, err
	}
	if db == nil || userID == uuid.Nil {
		return nil, nil
	}
	ctxRes, err := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: repoDir})
	if errors.Is(err, ErrContextAccessDenied) {
		return ctxRes, err
	}
	if ctxRes == nil {
		return nil, nil
	}
	if ctxRes.Ambiguous && !allowOneOffUnwatched {
		return ctxRes, fmt.Errorf("%w: %s", ErrAmbiguousContext, ctxRes.AmbiguousReason)
	}
	if ctxRes.Workspace != nil {
		if strings.EqualFold(ctxRes.Workspace.SyncPolicyHint, models.WorkspaceSyncPaused) {
			return ctxRes, fmt.Errorf("sync blocked by workspace %q policy ('paused' prevents outbound snapshots)", ctxRes.Workspace.Name)
		}
		if strings.EqualFold(ctxRes.Workspace.SyncPolicyHint, models.WorkspaceSyncIsolated) &&
			(cfg.Policy == RoutingPolicyGitHub || cfg.Policy == RoutingPolicyAuto) {
			expectedAcct := strings.TrimSpace(ctxRes.AccountName)
			if expectedAcct == "" {
				expectedAcct = strings.TrimSpace(ctxRes.Workspace.DefaultAccountName)
			}
			isClientOrOrg := ctxRes.Workspace.Kind == models.WorkspaceKindClient || ctxRes.Workspace.Kind == models.WorkspaceKindOrganization
			if expectedAcct == "" && isClientOrOrg && (cfg.Policy == RoutingPolicyGitHub || strings.TrimSpace(cfg.GitHubAccount) != "") {
				return ctxRes, fmt.Errorf("sync refused by isolated workspace %q: assign a repository/workspace account before syncing to GitHub Vault", ctxRes.Workspace.Name)
			}
			if cfg.GitHubAccount != "" && expectedAcct != "" && !strings.EqualFold(cfg.GitHubAccount, expectedAcct) {
				return ctxRes, fmt.Errorf("sync refused by isolated workspace %q: GitHub destination %q does not match bound workspace account %q", ctxRes.Workspace.Name, cfg.GitHubAccount, expectedAcct)
			}
		}
	}
	return ctxRes, nil
}

// AddWatchedRepoToSyncConfig adds repoDir to cfg.WatchedRepos if absent and persists sync_config.json.
func AddWatchedRepoToSyncConfig(repoDir string) error {
	cleanDir, err := ValidateSafeDirectoryPath(repoDir)
	if err != nil {
		return err
	}
	cfg := LoadSyncConfig()
	key := normalizeWatchedRepoKey(cleanDir)
	for _, existing := range cfg.WatchedRepos {
		if normalizeWatchedRepoKey(existing) == key {
			return nil
		}
	}
	cfg.WatchedRepos = append(cfg.WatchedRepos, cleanDir)
	return SaveSyncConfig(cfg)
}

// RemoveWatchedRepoFromSyncConfig removes repoDir from cfg.WatchedRepos if present and returns whether any entry was removed.
func RemoveWatchedRepoFromSyncConfig(repoDir string) (bool, error) {
	cleanDir, err := ValidateSafeDirectoryPath(repoDir)
	if err != nil {
		return false, err
	}
	cfg := LoadSyncConfig()
	key := normalizeWatchedRepoKey(cleanDir)
	kept := make([]string, 0, len(cfg.WatchedRepos))
	removed := false
	for _, existing := range cfg.WatchedRepos {
		if normalizeWatchedRepoKey(existing) == key {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		return false, nil
	}
	cfg.WatchedRepos = kept
	return true, SaveSyncConfig(cfg)
}

// FolderSnapshotSummary describes an encrypted `.gmshelf` snapshot sitting inside a mapped cloud folder.
type FolderSnapshotSummary struct {
	FileName   string    `json:"fileName"`
	Path       string    `json:"path"`
	RepoName   string    `json:"repoName"`
	SnapshotID string    `json:"snapshotId"`
	SizeBytes  int64     `json:"sizeBytes"`
	ModifiedAt time.Time `json:"modifiedAt"`
}

// SmartSyncResult reports the exact route chosen by the adaptive transport router.
type SmartSyncResult struct {
	RouteUsed string        `json:"routeUsed"`
	Manifest  ShelfManifest `json:"manifest"`
	Detail    string        `json:"detail"`
}

type clockState struct {
	Seq        uint64 `json:"seq"`
	SnapshotID string `json:"snapshotId"`
}

func shelfConfigDir() (string, error) {
	dir := config.Dir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return dir, nil
}

// EnsureDeviceIdentity loads or creates this machine's local DeviceIdentity (sealed via DPAPI on Windows).
func EnsureDeviceIdentity() (*DeviceIdentity, error) {
	dir, err := shelfConfigDir()
	if err != nil {
		return nil, err
	}
	slotHash := ComputeLocalMachineSlotHash(dir)
	p := filepath.Join(dir, "device_identity.json")
	mk, err := GetOrCreateDeviceMasterKey()
	if err != nil {
		return nil, err
	}
	encSvc, err := NewEncryptionService(mk)
	if err != nil {
		return nil, err
	}
	if fi, lErr := EnsureRegularSafeFile(p, false); lErr == nil && fi != nil {
		raw, rErr := os.ReadFile(p)
		if rErr != nil {
			return nil, rErr
		}
		var dev DeviceIdentity
		if json.Unmarshal(raw, &dev) == nil && dev.DeviceID != "" {
			if strings.HasPrefix(dev.AgePrivateKey, "ENC:") {
				plainKey, dErr := encSvc.Decrypt(strings.TrimPrefix(dev.AgePrivateKey, "ENC:"))
				if dErr != nil {
					return nil, dErr
				}
				dev.AgePrivateKey = plainKey
			}
			if dev.HostSlotHash == "" && slotHash != "" {
				dev.HostSlotHash = slotHash
				if sealedKey, sErr := encSvc.Encrypt(dev.AgePrivateKey); sErr == nil {
					stored := dev
					stored.AgePrivateKey = "ENC:" + sealedKey
					if b, mErr := json.MarshalIndent(stored, "", "  "); mErr == nil {
						_ = writePrivateFileAtomic(p, b)
					}
				}
			}
			return &dev, nil
		}
	}
	host, _ := os.Hostname()
	if strings.TrimSpace(host) == "" {
		host = "dev-machine"
	}
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, err
	}
	sealedKey, err := encSvc.Encrypt(id.String())
	if err != nil {
		return nil, err
	}
	plain := DeviceIdentity{
		DeviceID:      uuid.NewString(),
		DeviceName:    host,
		AgeRecipient:  id.Recipient().String(),
		AgePrivateKey: id.String(),
		HostSlotHash:  slotHash,
	}
	stored := plain
	stored.AgePrivateKey = "ENC:" + sealedKey
	b, _ := json.MarshalIndent(stored, "", "  ")
	if err := writePrivateFileAtomic(p, b); err != nil {
		return nil, err
	}
	return &plain, nil
}

func bumpDeviceRepoClock(repoFingerprint, deviceID string) (uint64, string) {
	dir, err := shelfConfigDir()
	if err != nil {
		return 1, ""
	}
	p := filepath.Join(dir, "shelf_clocks.json")
	clocks := map[string]clockState{}
	if b, rErr := os.ReadFile(p); rErr == nil {
		_ = json.Unmarshal(b, &clocks)
	}
	k := repoFingerprint + ":" + deviceID
	cur := clocks[k]
	return cur.Seq + 1, cur.SnapshotID
}

func saveDeviceRepoClockHead(repoFingerprint, deviceID string, seq uint64, snapshotID string) {
	dir, err := shelfConfigDir()
	if err != nil {
		return
	}
	p := filepath.Join(dir, "shelf_clocks.json")
	clocks := map[string]clockState{}
	if b, rErr := os.ReadFile(p); rErr == nil {
		_ = json.Unmarshal(b, &clocks)
	}
	clocks[repoFingerprint+":"+deviceID] = clockState{Seq: seq, SnapshotID: snapshotID}
	if b, mErr := json.MarshalIndent(clocks, "", "  "); mErr == nil {
		_ = writePrivateFileAtomic(p, b)
	}
}

// LoadSyncConfig returns the saved sync routing settings (Paused by default).
func LoadSyncConfig() SyncConfig {
	cfg := SyncConfig{
		Policy:                 RoutingPolicyPaused,
		ExperimentalLANEnabled: IsExperimentalLANEnabled(),
	}
	dir, err := shelfConfigDir()
	if err != nil {
		return cfg
	}
	b, err := os.ReadFile(filepath.Join(dir, "sync_config.json"))
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	cfg.ExperimentalLANEnabled = IsExperimentalLANEnabled() || cfg.LanEnabled
	switch cfg.Policy {
	case RoutingPolicyPaused, RoutingPolicyAuto, RoutingPolicyLANOnly, RoutingPolicyGitHub, RoutingPolicyFolder:
	default:
		cfg.Policy = RoutingPolicyPaused
	}
	switch strings.ToLower(strings.TrimSpace(cfg.SyncScope)) {
	case "selected":
		cfg.SyncScope = "selected"
	case "workspace":
		cfg.SyncScope = "workspace"
	default:
		cfg.SyncScope = ""
	}
	return cfg
}

// SaveSyncConfig validates and persists the sync routing configuration safely.
func SaveSyncConfig(cfg SyncConfig) error {
	switch cfg.Policy {
	case RoutingPolicyPaused, RoutingPolicyAuto, RoutingPolicyLANOnly, RoutingPolicyGitHub, RoutingPolicyFolder:
	default:
		return fmt.Errorf("invalid routing policy %q", cfg.Policy)
	}
	if strings.TrimSpace(cfg.SyncFolder) != "" {
		safeFolder, err := ValidateSafeDirectoryPath(cfg.SyncFolder)
		if err != nil {
			return fmt.Errorf("unsafe sync folder: %w", err)
		}
		cfg.SyncFolder = safeFolder
	}
	switch strings.ToLower(strings.TrimSpace(cfg.SyncScope)) {
	case "selected":
		cfg.SyncScope = "selected"
	case "workspace":
		cfg.SyncScope = "workspace"
	case "":
		cfg.SyncScope = ""
	default:
		return fmt.Errorf("invalid sync scope %q", cfg.SyncScope)
	}
	if len(cfg.WatchedRepos) > 0 {
		cleanRepos := make([]string, 0, len(cfg.WatchedRepos))
		seen := make(map[string]bool, len(cfg.WatchedRepos))
		for _, r := range cfg.WatchedRepos {
			trimmed := strings.TrimSpace(r)
			if trimmed == "" {
				continue
			}
			safeRepo, rErr := ValidateSafeDirectoryPath(trimmed)
			if rErr != nil {
				return fmt.Errorf("unsafe watched repo %q: %w", trimmed, rErr)
			}
			k := normalizeWatchedRepoKey(safeRepo)
			if !seen[k] {
				seen[k] = true
				cleanRepos = append(cleanRepos, safeRepo)
			}
		}
		cfg.WatchedRepos = cleanRepos
	}
	cfg.ExperimentalLANEnabled = false // Runtime computed; never persist env-gate status to disk.
	dir, err := shelfConfigDir()
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return writePrivateFileAtomic(filepath.Join(dir, "sync_config.json"), b)
}

// ListPairedDevices returns paired peer devices saved locally.
func ListPairedDevices() ([]PairedDevice, error) {
	dir, err := shelfConfigDir()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "devices.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var devs []PairedDevice
	if err := json.Unmarshal(b, &devs); err != nil {
		return nil, err
	}
	return devs, nil
}

func savePairedDevice(peer PairedDevice) error {
	dir, err := shelfConfigDir()
	if err != nil {
		return err
	}
	devs, _ := ListPairedDevices()
	var next []PairedDevice
	replaced := false
	for _, d := range devs {
		if d.DeviceID == peer.DeviceID {
			next = append(next, peer)
			replaced = true
		} else {
			next = append(next, d)
		}
	}
	if !replaced {
		next = append(next, peer)
	}
	b, _ := json.MarshalIndent(next, "", "  ")
	return writePrivateFileAtomic(filepath.Join(dir, "devices.json"), b)
}

// SaveSnapshotToSyncFolder stages `.gmshelf` on the SAME volume as destDir (avoiding cross-drive C:->D:/G:
// rename failures) and names snapshots with a monotonic sequence prefix so lagging device clocks never
// prune their own newest snapshot (P1-12).
func SaveSnapshotToSyncFolder(syncFolder string, manifest ShelfManifest, cipherBytes []byte) (string, error) {
	safeFolder, err := ValidateSafeDirectoryPath(syncFolder)
	if err != nil {
		return "", err
	}
	shelfDir := filepath.Join(safeFolder, "GitMultiverse-Shelf", safeProfileFilenameSlug(manifest.RepoName)+"-"+manifest.RepoFingerprint[:8])
	if err := os.MkdirAll(shelfDir, 0755); err != nil {
		return "", err
	}

	// Compute monotonic sequence across existing folder snapshots so clock skew on any laptop cannot prune the newest snapshot.
	nextSeq := manifest.VectorClock[manifest.DeviceID]
	if existingMax := maxFolderSnapshotSeq(shelfDir); existingMax >= nextSeq {
		nextSeq = existingMax + 1
	}
	if nextSeq == 0 {
		nextSeq = 1
	}
	destName := fmt.Sprintf("s%08d-%d-%s.gmshelf", nextSeq, manifest.CreatedAt.UnixMilli(), manifest.SnapshotID)
	destPath := filepath.Join(shelfDir, destName)

	// Stage temporary file inside shelfDir (guaranteed same volume as destPath!) with hidden prefix then atomic rename.
	tmpFile, err := os.CreateTemp(shelfDir, ".gitm-stage-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(cipherBytes); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if sErr := tmpFile.Sync(); sErr != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", sErr
	}
	if cErr := tmpFile.Close(); cErr != nil {
		_ = os.Remove(tmpPath)
		return "", cErr
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("atomic rename into sync folder failed: %w", err)
	}
	pruneFolderShelfSnapshots(shelfDir, maxFolderSnapshotsPerRepo)
	return destPath, nil
}

func parseSnapshotOrderKey(name string) (seq uint64, ts int64) {
	if strings.HasPrefix(name, "s") {
		if dash := strings.IndexByte(name, '-'); dash > 1 {
			if n, err := strconv.ParseUint(name[1:dash], 10, 64); err == nil {
				seq = n
			}
			rest := name[dash+1:]
			if d2 := strings.IndexByte(rest, '-'); d2 > 0 {
				if t, err := strconv.ParseInt(rest[:d2], 10, 64); err == nil {
					ts = t
				}
			}
			return seq, ts
		}
	}
	if dash := strings.IndexByte(name, '-'); dash > 0 {
		if t, err := strconv.ParseInt(name[:dash], 10, 64); err == nil {
			ts = t
		}
	}
	return 0, ts
}

func maxFolderSnapshotSeq(shelfDir string) uint64 {
	entries, err := os.ReadDir(shelfDir)
	if err != nil {
		return 0
	}
	var maxSeq uint64
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".gmshelf") {
			continue
		}
		if s, _ := parseSnapshotOrderKey(ent.Name()); s > maxSeq {
			maxSeq = s
		}
	}
	return maxSeq
}

func pruneFolderShelfSnapshots(shelfDir string, keep int) {
	entries, err := os.ReadDir(shelfDir)
	if err != nil {
		return
	}
	var names []string
	for _, ent := range entries {
		if !ent.IsDir() && strings.HasSuffix(strings.ToLower(ent.Name()), ".gmshelf") {
			names = append(names, ent.Name())
		}
	}
	if len(names) <= keep {
		return
	}
	// Sort strictly by monotonic sequence first (immune to clock skew), then timestamp, then filename.
	sort.Slice(names, func(i, j int) bool {
		si, ti := parseSnapshotOrderKey(names[i])
		sj, tj := parseSnapshotOrderKey(names[j])
		if si != sj {
			return si < sj
		}
		if ti != tj {
			return ti < tj
		}
		return names[i] < names[j]
	})
	for i := 0; i < len(names)-keep; i++ {
		_ = os.Remove(filepath.Join(shelfDir, names[i]))
	}
}

// ListSyncFolderSnapshots discovers encrypted `.gmshelf` snapshots ready inside the user's sync folder.
func ListSyncFolderSnapshots(syncFolder string) ([]FolderSnapshotSummary, error) {
	safeFolder, err := ValidateSafeDirectoryPath(syncFolder)
	if err != nil {
		return nil, err
	}
	rootShelf := filepath.Join(safeFolder, "GitMultiverse-Shelf")
	dirs, err := os.ReadDir(rootShelf)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []FolderSnapshotSummary
	for _, d := range dirs {
		if !d.IsDir() || pkgGit.IsSymlinkOrJunction(filepath.Join(rootShelf, d.Name())) {
			continue
		}
		sub := filepath.Join(rootShelf, d.Name())
		files, fErr := os.ReadDir(sub)
		if fErr != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(strings.ToLower(f.Name()), ".gmshelf") {
				continue
			}
			full := filepath.Join(sub, f.Name())
			info, sErr := EnsureRegularSafeFile(full, true)
			if sErr != nil || info == nil {
				continue
			}
			snapID := strings.TrimSuffix(f.Name(), ".gmshelf")
			if idx := strings.LastIndex(snapID, "-"); idx >= 0 {
				snapID = snapID[idx+1:]
			}
			out = append(out, FolderSnapshotSummary{
				FileName:   f.Name(),
				Path:       full,
				RepoName:   d.Name(),
				SnapshotID: snapID,
				SizeBytes:  info.Size(),
				ModifiedAt: info.ModTime(),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ModifiedAt.After(out[j].ModifiedAt)
	})
	return out, nil
}

// IsExperimentalLANEnabled reports whether the user explicitly opted into
// direct LAN discovery/pairing via GITM_EXPERIMENTAL_LAN=1 or SyncConfig.LanEnabled.
func IsExperimentalLANEnabled() bool {
	v := strings.TrimSpace(os.Getenv("GITM_EXPERIMENTAL_LAN"))
	if v == "1" || strings.EqualFold(v, "true") {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(config.Dir(), "sync_config.json"))
	if err != nil {
		return false
	}
	var partial struct {
		LanEnabled bool `json:"lanEnabled"`
	}
	return json.Unmarshal(raw, &partial) == nil && partial.LanEnabled
}

// SetLANEnabled persists the user's opt-in setting for same-Wi-Fi direct LAN discovery & pairing.
func SetLANEnabled(enabled bool) (SyncConfig, error) {
	cfg := LoadSyncConfig()
	cfg.LanEnabled = enabled
	cfg.ExperimentalLANEnabled = IsExperimentalLANEnabled() || enabled
	if err := SaveSyncConfig(cfg); err != nil {
		return cfg, err
	}
	return LoadSyncConfig(), nil
}

// RouteSmartSync executes opportunistic priority routing strictly obeying RoutingPolicy:
//   - "paused"   -> fails safely asking user to opt in or use `gitm shelf export`
//   - "lan-only" -> tries P1 Direct LAN ONLY (requires GITM_EXPERIMENTAL_LAN=1; strict NDA: zero cloud/folder writes)
//   - "auto"     -> P1 Direct LAN (only if GITM_EXPERIMENTAL_LAN=1) -> P2 ProRelay (if configured) -> P3 Sync Folder
//   - "folder"   -> P3 Sync Folder directly
func RouteSmartSync(ctx context.Context, opts ShelfExportOptions, cfg SyncConfig, targetPeerAddr string) (*SmartSyncResult, error) {
	syncDec, authErr := EvaluateWorkspaceSyncDecision(ctx, opts.DB, opts.UserID, cfg, opts.RepoDir, targetPeerAddr, opts.IncludeEnv, opts.AllowOneOffUnwatched)
	if authErr != nil {
		return nil, authErr
	}
	ctxRes := syncDec.Context
	var wsIDPtr *uuid.UUID
	if ctxRes != nil && ctxRes.Workspace != nil {
		id := ctxRes.Workspace.ID
		wsIDPtr = &id
	}
	if (cfg.Policy == RoutingPolicyLANOnly || strings.TrimSpace(targetPeerAddr) != "") && !IsExperimentalLANEnabled() {
		return nil, errors.New("direct LAN sync is [experimental] and disabled by default (set GITM_EXPERIMENTAL_LAN=1 to opt in, or use GitHub Private Vault / Sync Folder / 'gitm shelf export')")
	}

	var ghCred *githubSyncAccountCreds
	var ghErr error
	ghAttempted := false
	allowGitHubRoute := syncDec.AllowRoute(models.SyncRouteGitHubVault)
	if (cfg.Policy == RoutingPolicyAuto || cfg.Policy == RoutingPolicyGitHub) && allowGitHubRoute {
		ghAttempted = true
		if c, cErr := resolveGitHubSyncCredentialForRepo(ctx, opts.DB, opts.UserID, opts.RepoDir, cfg.GitHubAccount); cErr == nil {
			if ctxRes != nil && ctxRes.Workspace != nil && !syncDec.IsGitHubAccountAllowed(c.Account.Name, c.Username) {
				allowErr := fmt.Errorf("sync refused by workspace %q allowlist: GitHub account %q is not permitted", ctxRes.Workspace.Name, c.Account.Name)
				if cfg.Policy == RoutingPolicyGitHub {
					return nil, allowErr
				}
				ghErr = allowErr
				c = nil
			}
			if c != nil && ctxRes != nil && ctxRes.Workspace != nil && strings.EqualFold(ctxRes.Workspace.SyncPolicyHint, models.WorkspaceSyncIsolated) {
				expectedAcct := strings.TrimSpace(ctxRes.AccountName)
				if expectedAcct == "" {
					expectedAcct = strings.TrimSpace(ctxRes.Workspace.DefaultAccountName)
				}
				mismatchAcct := expectedAcct != "" && !strings.EqualFold(c.Account.Name, expectedAcct)
				unboundClientOrgRisk := expectedAcct == "" &&
					(ctxRes.Workspace.Kind == models.WorkspaceKindClient || ctxRes.Workspace.Kind == models.WorkspaceKindOrganization)
				if mismatchAcct || unboundClientOrgRisk {
					isoErr := fmt.Errorf("sync refused by isolated workspace %q: cannot upload to unverified GitHub vault account %q", ctxRes.Workspace.Name, c.Account.Name)
					if cfg.Policy == RoutingPolicyGitHub {
						return nil, isoErr
					}
					ghErr = isoErr
					c = nil
				}
			}
			if c != nil {
				ghCred = c
				_, _ = newGitHubVaultClient().SyncDevicePublicKeyRing(ctx, ghCred.Username, ghCred.Token)
			}
		} else {
			ghErr = cErr
			if cfg.Policy == RoutingPolicyGitHub {
				return nil, cErr
			}
		}
	}

	peers, _ := ListPairedDevices()
	var recipientSpecs []string
	seenSpecs := make(map[string]bool)
	addRecip := func(s string) {
		t := strings.TrimSpace(s)
		if t != "" && !seenSpecs[t] {
			seenSpecs[t] = true
			recipientSpecs = append(recipientSpecs, t)
		}
	}
	for _, s := range opts.RecipientSpecs {
		addRecip(s)
	}
	for _, p := range peers {
		addRecip(p.AgeRecipient)
	}
	if syncDec.EnforceWorkspaceDevices {
		for _, k := range syncDec.WorkspaceRecipientSpecs {
			addRecip(k)
		}
	} else if cfg.Policy != RoutingPolicyLANOnly {
		for _, k := range CollectTrustedDeviceAgeRecipients() {
			addRecip(k)
		}
	}
	opts.RecipientSpecs = recipientSpecs

	cipherBytes, manifest, err := BuildEncryptedShelfEnvelope(ctx, opts)
	if err != nil {
		return nil, err
	}

	recordTransfer := func(route, detail, status, errMsg string) {
		if opts.DB == nil {
			return
		}
		tx := StartSyncTransferSession(ctx, opts.DB, wsIDPtr, opts.RepoDir, *manifest, models.TransferDirOutbound, route, detail, cipherBytes)
		if tx != nil {
			confirmed := int64(len(cipherBytes))
			if status != models.TransferStatusCompleted {
				confirmed = 0
			}
			AdvanceSyncTransferSession(ctx, opts.DB, tx, confirmed, status, errMsg)
		}
	}

	// P1: Try Direct Same-LAN Peer (strict 1.5s dial budget; gated behind GITM_EXPERIMENTAL_LAN=1)
	if IsExperimentalLANEnabled() && syncDec.AllowRoute(models.SyncRouteLANDirect) &&
		(cfg.Policy == RoutingPolicyAuto || cfg.Policy == RoutingPolicyLANOnly || strings.TrimSpace(targetPeerAddr) != "") {
		addrCandidates := []string{}
		if strings.TrimSpace(targetPeerAddr) != "" {
			addrCandidates = append(addrCandidates, strings.TrimSpace(targetPeerAddr))
		} else {
			for _, p := range peers {
				if p.LastAddr != "" {
					addrCandidates = append(addrCandidates, p.LastAddr)
				}
			}
		}
		for _, addr := range addrCandidates {
			if err := sendShelfOverLAN(ctx, addr, peers, *manifest, cipherBytes); err == nil {
				detail := fmt.Sprintf("Delivered directly over LAN to %s (%.1f KB)", addr, float64(len(cipherBytes))/1024)
				recordTransfer(models.SyncRouteLANDirect, addr, models.TransferStatusCompleted, "")
				return &SmartSyncResult{
					RouteUsed: "lan-direct",
					Manifest:  *manifest,
					Detail:    detail,
				}, nil
			}
		}
		if cfg.Policy == RoutingPolicyLANOnly {
			recordTransfer(models.SyncRouteLANDirect, targetPeerAddr, models.TransferStatusBlocked, "strict NDA policy (lan-only): no paired LAN peer reachable")
			return nil, errors.New("strict NDA policy (lan-only): no paired LAN peer reachable; zero cloud/folder fallback allowed")
		}
	}

	// P2: Zero-Server Private GitHub Vault (encrypted PQ .gmshelf inside user's private gitmultiverse-sync-vault)
	if (cfg.Policy == RoutingPolicyAuto || cfg.Policy == RoutingPolicyGitHub) && allowGitHubRoute {
		if ghCred == nil && !ghAttempted && opts.DB != nil {
			ghCred, ghErr = resolveGitHubSyncCredentialForRepo(ctx, opts.DB, opts.UserID, opts.RepoDir, cfg.GitHubAccount)
			if ghCred != nil && ctxRes != nil && ctxRes.Workspace != nil && !syncDec.IsGitHubAccountAllowed(ghCred.Account.Name, ghCred.Username) {
				ghErr = fmt.Errorf("sync refused by workspace %q allowlist: GitHub account %q is not permitted", ctxRes.Workspace.Name, ghCred.Account.Name)
				ghCred = nil
			}
		}
		if ghCred != nil {
			if pErr := newGitHubVaultClient().PushEncryptedSnapshot(ctx, ghCred.Username, ghCred.Token, *manifest, cipherBytes); pErr == nil {
				detail := fmt.Sprintf("Synced encrypted snapshot -> github.com/%s/%s (%.1f KB)", ghCred.Username, GitHubVaultRepoName, float64(len(cipherBytes))/1024)
				recordTransfer(models.SyncRouteGitHubVault, ghCred.Username+"/"+GitHubVaultRepoName, models.TransferStatusCompleted, "")
				return &SmartSyncResult{
					RouteUsed: "github-vault",
					Manifest:  *manifest,
					Detail:    detail,
				}, nil
			} else {
				ghErr = pErr
			}
		}
		if cfg.Policy == RoutingPolicyGitHub {
			if ghErr != nil {
				recordTransfer(models.SyncRouteGitHubVault, "", models.TransferStatusBlocked, ghErr.Error())
				return nil, ghErr
			}
			return nil, errors.New("no authenticated GitHub account token found for private vault sync")
		}
	}

	// P3: Optional Pro Cloud Relay (ONLY when registered & workspace route allows pro-relay)
	if cfg.Policy == RoutingPolicyAuto && syncDec.AllowRoute(models.SyncRouteProRelay) &&
		(syncDec.RouteRecord != nil || ctxRes == nil || ctxRes.Workspace == nil) {
		if relay := activeProRelay(); relay != nil && relay.IsConfigured() {
			if err := relay.PushSnapshot(ctx, *manifest, cipherBytes); err == nil {
				recordTransfer(models.SyncRouteProRelay, "pro-relay", models.TransferStatusCompleted, "")
				return &SmartSyncResult{
					RouteUsed: "pro-relay",
					Manifest:  *manifest,
					Detail:    "Delivered end-to-end encrypted via Pro Relay",
				}, nil
			}
		}
	}

	// P4: Mapped Local Sync Folder (OneDrive / Google Drive / Dropbox / Syncthing)
	if cfg.SyncFolder != "" && (cfg.Policy == RoutingPolicyAuto || cfg.Policy == RoutingPolicyFolder) {
		if !syncDec.IsSyncFolderAllowed(cfg.SyncFolder) {
			folderErr := fmt.Errorf("sync refused by workspace policy: sync-folder %q is outside workspace destination allowlist", cfg.SyncFolder)
			recordTransfer(models.SyncRouteSyncFolder, cfg.SyncFolder, models.TransferStatusBlocked, folderErr.Error())
			if ghErr != nil {
				return nil, fmt.Errorf("%v; %w", ghErr, folderErr)
			}
			return nil, folderErr
		}
		dest, sErr := SaveSnapshotToSyncFolder(cfg.SyncFolder, *manifest, cipherBytes)
		if sErr != nil {
			recordTransfer(models.SyncRouteSyncFolder, cfg.SyncFolder, models.TransferStatusAborted, sErr.Error())
			return nil, sErr
		}
		recordTransfer(models.SyncRouteSyncFolder, dest, models.TransferStatusCompleted, "")
		return &SmartSyncResult{
			RouteUsed: "sync-folder",
			Manifest:  *manifest,
			Detail:    fmt.Sprintf("Saved encrypted snapshot -> %s", dest),
		}, nil
	}

	if ghErr != nil {
		return nil, fmt.Errorf("no paired LAN peer, sync folder, or GitHub Vault reachable (%v)", ghErr)
	}
	return nil, errors.New("no paired online LAN peer, authenticated GitHub Vault, or Sync Folder reachable (use 'gitm shelf export' for manual .gmshelf handoff)")
}

// LANReceiverSession represents a listening mutual-TLS LAN pairing & encrypted snapshot receiver.
type LANReceiverSession struct {
	Address    string
	PairingPIN string
	PairCode   string
	SPKIHash   string
	Device     DeviceIdentity
	ExpiresAt  time.Time
	Received   func() []ShelfManifest
	Close      func() error
	WaitClosed <-chan struct{}
}

// StartLANReceiver starts a TLS 1.3 LAN endpoint bound with a single-use 6-digit ephemeral PIN.
// Gated behind GITM_EXPERIMENTAL_LAN=1 until PAKE/mTLS hardening completes.
func StartLANReceiver(ctx context.Context, db *gorm.DB, userID uuid.UUID, destRootDir, passphrase string, loopbackOnly bool) (*LANReceiverSession, error) {
	if !IsExperimentalLANEnabled() {
		return nil, errors.New("LAN receiver is [experimental] and disabled by default (set GITM_EXPERIMENTAL_LAN=1 to opt in)")
	}
	dev, err := EnsureDeviceIdentity()
	if err != nil {
		return nil, err
	}
	cert, spkiHash, err := generateEphemeralTLSCert(dev.DeviceName)
	if err != nil {
		return nil, err
	}

	pinNum, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, err
	}
	pin := fmt.Sprintf("%06d", pinNum.Int64())
	expiresAt := time.Now().Add(pinTTL)

	var failedAttempts atomic.Int32
	var pinLocked atomic.Bool
	var pinConsumed atomic.Bool
	var mu sync.Mutex
	var received []ShelfManifest

	bindHost := "0.0.0.0"
	advHost := detectPrimaryLANIPv4()
	if loopbackOnly || advHost == "" {
		bindHost = "127.0.0.1"
		advHost = "127.0.0.1"
	}

	ln, err := tls.Listen("tcp", bindHost+":0", &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
	})
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().(*net.TCPAddr)
	listenAddr := fmt.Sprintf("%s:%d", advHost, addr.Port)

	doneCh := make(chan struct{})
	var closeOnce sync.Once
	var srv *http.Server
	closeFn := func() error {
		var cErr error
		closeOnce.Do(func() {
			if srv != nil {
				sCtx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
				defer cancel()
				cErr = srv.Shutdown(sCtx)
			}
			close(doneCh)
		})
		return cErr
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/pair", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		if pinLocked.Load() || time.Now().After(expiresAt) || pinConsumed.Load() {
			http.Error(w, "Pairing PIN expired or destroyed after failed attempts", http.StatusLocked)
			return
		}
		if r.TLS == nil {
			http.Error(w, "TLS required", http.StatusForbidden)
			return
		}
		ekm, eErr := r.TLS.ExportKeyingMaterial("gitm-pair-v1", nil, 32)
		if eErr != nil {
			http.Error(w, "TLS channel binding unavailable", http.StatusForbidden)
			return
		}
		var req struct {
			DeviceID     string `json:"deviceId"`
			DeviceName   string `json:"deviceName"`
			AgeRecipient string `json:"ageRecipient"`
			TLSSPKIHash  string `json:"tlsSpkiHash"`
			ProofHex     string `json:"proofHex"`
			Addr         string `json:"addr"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
			http.Error(w, "invalid pairing payload", http.StatusBadRequest)
			return
		}
		expected := computePINChannelProof(pin, spkiHash, ekm, req.DeviceID)
		gotBytes, _ := hex.DecodeString(req.ProofHex)
		if !hmac.Equal(gotBytes, expected) {
			n := failedAttempts.Add(1)
			if n >= pinMaxAttempts {
				pinLocked.Store(true)
			}
			http.Error(w, fmt.Sprintf("invalid pairing PIN (attempt %d/%d)", n, pinMaxAttempts), http.StatusUnauthorized)
			return
		}
		if !pinConsumed.CompareAndSwap(false, true) {
			http.Error(w, "Pairing PIN already consumed", http.StatusLocked)
			return
		}
		peer := PairedDevice{
			DeviceID:     req.DeviceID,
			DeviceName:   req.DeviceName,
			AgeRecipient: req.AgeRecipient,
			TLSSPKIHash:  req.TLSSPKIHash,
			LastAddr:     req.Addr,
			PairedAt:     time.Now().UTC(),
		}
		_ = savePairedDevice(peer)

		resp := PairedDevice{
			DeviceID:     dev.DeviceID,
			DeviceName:   dev.DeviceName,
			AgeRecipient: dev.AgeRecipient,
			TLSSPKIHash:  spkiHash,
			LastAddr:     listenAddr,
			PairedAt:     time.Now().UTC(),
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/v1/push", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.TLS == nil {
			http.Error(w, "TLS POST required", http.StatusMethodNotAllowed)
			return
		}
		senderID := strings.TrimSpace(r.Header.Get("X-GitM-Device-ID"))
		sigHex := strings.TrimSpace(r.Header.Get("X-GitM-Channel-HMAC"))
		peers, _ := ListPairedDevices()
		var paired *PairedDevice
		for i := range peers {
			if peers[i].DeviceID == senderID {
				paired = &peers[i]
				break
			}
		}
		if paired == nil {
			http.Error(w, "unpaired peer rejected", http.StatusForbidden)
			return
		}
		ekm, eErr := r.TLS.ExportKeyingMaterial("gitm-push-v1", nil, 32)
		if eErr != nil {
			http.Error(w, "TLS EKM unavailable", http.StatusForbidden)
			return
		}
		expectedSig := hmacSHA256(ekm, []byte(senderID+":"+spkiHash))
		gotSig, _ := hex.DecodeString(sigHex)
		if !hmac.Equal(gotSig, expectedSig) {
			http.Error(w, "channel binding verification failed", http.StatusForbidden)
			return
		}

		body, rErr := io.ReadAll(io.LimitReader(r.Body, maxCompressedArchiveCap))
		if rErr != nil {
			http.Error(w, rErr.Error(), http.StatusBadRequest)
			return
		}
		targetRepo, targetErr := resolveSafeLANTargetDir(destRootDir, r.Header.Get("X-GitM-Repo-Name"))
		if targetErr != nil {
			http.Error(w, "invalid target repository name", http.StatusBadRequest)
			return
		}
		imp, iErr := ApplyEncryptedShelfBytes(r.Context(), db, userID, body, targetRepo, passphrase, true)
		if iErr != nil {
			http.Error(w, iErr.Error(), http.StatusUnprocessableEntity)
			return
		}
		mu.Lock()
		received = append(received, imp.Manifest)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(imp)
	})

	srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	go func() {
		select {
		case <-ctx.Done():
			_ = closeFn()
		case <-doneCh:
		}
	}()

	if !loopbackOnly {
		startLANBeaconBroadcaster(doneCh, dev, listenAddr, spkiHash, expiresAt)
	}
	return &LANReceiverSession{
		Address:    listenAddr,
		PairingPIN: pin,
		PairCode:   BuildLANPairCode(listenAddr, pin),
		SPKIHash:   spkiHash,
		Device:     *dev,
		ExpiresAt:  expiresAt,
		Received: func() []ShelfManifest {
			mu.Lock()
			defer mu.Unlock()
			return append([]ShelfManifest{}, received...)
		},
		Close:      closeFn,
		WaitClosed: doneCh,
	}, nil
}

// PairWithLANPeer connects to a listening peer using its ephemeral 6-digit PIN and TLS 1.3 EKM binding.
// Gated behind GITM_EXPERIMENTAL_LAN=1 until PAKE/mTLS hardening completes.
func PairWithLANPeer(ctx context.Context, peerAddr, pin string) (*PairedDevice, error) {
	if !IsExperimentalLANEnabled() {
		return nil, errors.New("LAN pairing is disabled by default (toggle Same-Network LAN on in Devices or set GITM_EXPERIMENTAL_LAN=1)")
	}
	peerAddr, pin = ParseLANPairInput(peerAddr, pin)
	dev, err := EnsureDeviceIdentity()
	if err != nil {
		return nil, err
	}
	var serverSPKI string
	var ekm []byte
	dialer := &net.Dialer{Timeout: lanDialTimeout}
	conn, err := tls.DialWithDialer(dialer, "tcp", peerAddr, &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // Verified out-of-band via channel-bound PIN HMAC below!
	})
	if err != nil {
		return nil, fmt.Errorf("LAN peer %s unreachable: %w", peerAddr, err)
	}
	st := conn.ConnectionState()
	if len(st.PeerCertificates) > 0 {
		sum := sha256.Sum256(st.PeerCertificates[0].RawSubjectPublicKeyInfo)
		serverSPKI = hex.EncodeToString(sum[:])
	}
	ekm, err = st.ExportKeyingMaterial("gitm-pair-v1", nil, 32)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	proof := computePINChannelProof(pin, serverSPKI, ekm, dev.DeviceID)
	payload, _ := json.Marshal(map[string]string{
		"deviceId":     dev.DeviceID,
		"deviceName":   dev.DeviceName,
		"ageRecipient": dev.AgeRecipient,
		"proofHex":     hex.EncodeToString(proof),
	})

	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialTLSContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return conn, nil
			},
		},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+peerAddr+"/v1/pair", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("pairing failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var peer PairedDevice
	if err := json.NewDecoder(resp.Body).Decode(&peer); err != nil {
		return nil, err
	}
	peer.LastAddr = peerAddr
	peer.TrustStatus = DeviceTrustStatusTrusted
	if peer.TLSSPKIHash == "" {
		peer.TLSSPKIHash = serverSPKI
	}
	if err := savePairedDevice(peer); err != nil {
		return nil, err
	}
	return &peer, nil
}

const strictLANSlugAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"

// sanitizeLANRepoSlug constructs an untainted folder slug exclusively from compile-time allowed characters.
func sanitizeLANRepoSlug(raw string) string {
	cleaned := safeProfileFilenameSlug(raw)
	var b strings.Builder
	for i := 0; i < len(cleaned) && b.Len() < 64; i++ {
		if idx := strings.IndexByte(strictLANSlugAlphabet, cleaned[i]); idx >= 0 {
			b.WriteByte(strictLANSlugAlphabet[idx])
		}
	}
	res := strings.Trim(b.String(), "_-")
	if res == "" || res == "." || res == ".." {
		return "incoming-repo"
	}
	return res
}

func resolveSafeLANTargetDir(destRootDir, requestedRepoHeader string) (string, error) {
	cleanRoot := filepath.Clean(destRootDir)
	repoName := sanitizeLANRepoSlug(requestedRepoHeader)
	if entries, err := os.ReadDir(cleanRoot); err == nil {
		for _, ent := range entries {
			if ent.IsDir() && strings.EqualFold(ent.Name(), repoName) {
				target := filepath.Join(cleanRoot, ent.Name())
				relCheck, relErr := filepath.Rel(cleanRoot, target)
				if relErr == nil && relCheck != "." && relCheck != ".." && !strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) && !filepath.IsAbs(relCheck) {
					return target, nil
				}
			}
		}
	}
	target := filepath.Join(cleanRoot, repoName)
	relCheck, relErr := filepath.Rel(cleanRoot, target)
	if relErr != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
		return "", errors.New("invalid target repository name")
	}
	return target, nil
}

func sendShelfOverLAN(ctx context.Context, peerAddr string, peers []PairedDevice, manifest ShelfManifest, cipherBytes []byte) error {
	dev, err := EnsureDeviceIdentity()
	if err != nil {
		return err
	}
	var matchedSPKI string
	for _, p := range peers {
		if p.LastAddr == peerAddr && p.TLSSPKIHash != "" {
			matchedSPKI = p.TLSSPKIHash
			break
		}
	}
	if matchedSPKI == "" && strings.Contains(peerAddr, "127.0.0.1") {
		for _, p := range peers {
			if p.TLSSPKIHash != "" {
				matchedSPKI = p.TLSSPKIHash
				break
			}
		}
	}
	if matchedSPKI == "" {
		return errors.New("refusing LAN push: peer has no pinned TLS SPKI hash (pair the device first)")
	}
	dialer := &net.Dialer{Timeout: lanDialTimeout}
	conn, err := tls.DialWithDialer(dialer, "tcp", peerAddr, &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // Custom SPKI pin strictly enforced in VerifyPeerCertificate below
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("LAN peer presented no TLS certificate")
			}
			cert, pErr := x509.ParseCertificate(rawCerts[0])
			if pErr != nil {
				return fmt.Errorf("parse LAN peer certificate: %w", pErr)
			}
			now := time.Now()
			if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
				return errors.New("LAN peer TLS certificate expired or not yet valid")
			}
			sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
			peerSPKI := hex.EncodeToString(sum[:])
			if !hmac.Equal([]byte(peerSPKI), []byte(matchedSPKI)) {
				return errors.New("TLS SPKI mismatch on LAN peer (possible MITM)")
			}
			return nil
		},
	})
	if err != nil {
		return err
	}
	st := conn.ConnectionState()
	ekm, err := st.ExportKeyingMaterial("gitm-push-v1", nil, 32)
	if err != nil {
		_ = conn.Close()
		return err
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			DialTLSContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return conn, nil
			},
		},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+peerAddr+"/v1/push", bytes.NewReader(cipherBytes))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-GitM-Device-ID", dev.DeviceID)
	req.Header.Set("X-GitM-Repo-Name", manifest.RepoName)
	req.Header.Set("X-GitM-Channel-HMAC", hex.EncodeToString(hmacSHA256(ekm, []byte(dev.DeviceID+":"+matchedSPKI))))
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("LAN push rejected (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func generateEphemeralTLSCert(cn string) (tls.Certificate, string, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	spkiDER, _ := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	sum := sha256.Sum256(spkiDER)
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}, hex.EncodeToString(sum[:]), nil
}

func computePINChannelProof(pin, spkiHash string, ekm []byte, deviceID string) []byte {
	mac := hmac.New(sha256.New, ekm)
	_, _ = mac.Write([]byte(pin))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(spkiHash))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(deviceID))
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(deviceID)))
	_, _ = mac.Write(lenBuf[:])
	return mac.Sum(nil)
}

func hmacSHA256(key, msg []byte) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(msg)
	return m.Sum(nil)
}
