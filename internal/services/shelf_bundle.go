package services

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	shelfFormatVersion      = "gmshelf/1"
	maxUntrackedShelfFiles  = 5000
	maxShelfPayloadBytes    = 32 * 1024 * 1024 // Unified single-file & delta cap (32 MiB)
	maxCompressedArchiveCap = 128 * 1024 * 1024
	shelfHiddenRefPrefix    = "refs/gitm-shelf/"
)

var (
	winReservedDeviceRe = regexp.MustCompile(`^(?i)(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(\..*)?$`)
	dotGitLikeSegmentRe = regexp.MustCompile(`^(?i)(\.git[\.\s]*|git~[0-9]+)$`)
)

// ShelfManifest describes a portable encrypted snapshot in causal DAG order across devices.
type ShelfManifest struct {
	FormatVersion     string            `json:"formatVersion"`
	SnapshotID        string            `json:"snapshotId"`
	RepoFingerprint   string            `json:"repoFingerprint"`
	RepoName          string            `json:"repoName"`
	Branch            string            `json:"branch"`
	AccountHint       string            `json:"accountHint,omitempty"`
	AccountEmail      string            `json:"accountEmail,omitempty"`
	DeviceID          string            `json:"deviceId"`
	DeviceName        string            `json:"deviceName"`
	VectorClock       map[string]uint64 `json:"vectorClock"`
	ParentSnapshotIDs []string          `json:"parentSnapshotIds,omitempty"`
	BaseHeadSHA       string            `json:"baseHeadSha,omitempty"`
	WorktreeDigests   map[string]string `json:"worktreeDigests,omitempty"`
	HasBundle         bool              `json:"hasBundle"`
	UntrackedFiles    int               `json:"untrackedFiles"`
	SkippedFiles      []string          `json:"skippedFiles,omitempty"`
	LFSPointers       []string          `json:"lfsPointers,omitempty"`
	CreatedAt         time.Time         `json:"createdAt"`
}

// ShelfEnvelope encapsulates encrypted payload sections packed cleanly inside a .gmshelf file.
type ShelfEnvelope struct {
	Manifest         ShelfManifest `json:"manifest"`
	BundleBytes      []byte        `json:"bundleBytes,omitempty"`
	WorktreeTarGz    []byte        `json:"worktreeTarGz,omitempty"`
	EnvPocketArmored string        `json:"envPocketArmored,omitempty"`
}

// ShelfExportOptions configures `.gmshelf` generation.
type ShelfExportOptions struct {
	RepoDir              string
	OutPath              string
	Passphrase           string
	RecipientSpecs       []string
	IncludeEnv           bool
	ForceLarge           bool
	AllowOneOffUnwatched bool `json:"-"`
	DB                   *gorm.DB
	UserID               uuid.UUID
}

// ShelfExportResult summarizes an exported `.gmshelf` snapshot.
type ShelfExportResult struct {
	Manifest ShelfManifest `json:"manifest"`
	OutPath  string        `json:"outPath"`
	SizeBytes int64        `json:"sizeBytes"`
}

// ShelfImportOptions configures safe `.gmshelf` unpacking, dry-run previews, and conflict strategy.
type ShelfImportOptions struct {
	ApplyWorktree    bool
	Force            bool
	ConflictStrategy string // "" | "abort-safe" | "keep-both" | "overwrite-checkpoint"
	ResumeTransferID string
}

// ShelfImportResult summarizes unpacking (or dry-run previewing) a `.gmshelf` snapshot onto a target device.
type ShelfImportResult struct {
	Manifest           ShelfManifest `json:"manifest"`
	TargetRepoDir      string        `json:"targetRepoDir"`
	ImportedRef        string        `json:"importedRef,omitempty"`
	DryRun             bool          `json:"dryRun"`
	PreviewAdded       []string      `json:"previewAdded,omitempty"`
	PreviewChanged     []string      `json:"previewChanged,omitempty"`
	PreviewEnvFiles    []string      `json:"previewEnvFiles,omitempty"`
	ConflictFiles      []string      `json:"conflictFiles,omitempty"`
	SavedConflictDir   string        `json:"savedConflictDir,omitempty"`
	SafetyCheckpointID string        `json:"safetyCheckpointId,omitempty"`
	FilesRestored      int           `json:"filesRestored"`
	EnvRestored        int           `json:"envRestored"`
	AccountBound       string        `json:"accountBound,omitempty"`
	HasConflict        bool          `json:"hasConflict"`
	ConflictDetail     string        `json:"conflictDetail,omitempty"`
}

// ValidateUntrustedArchivePath enforces a strict allowlist on archive paths to block zip-slip,
// symlink escapes, NTFS 8.3 `.git` aliases (`GIT~1`, `GIT~2`, `.git.`, `.git `), ADS colons,
// and Windows reserved device names.
func ValidateUntrustedArchivePath(rawPath string) (string, error) {
	if rawPath == "" || len(rawPath) > 512 || strings.ContainsRune(rawPath, 0) || strings.Contains(rawPath, ":") {
		return "", fmt.Errorf("unsafe archive path %q", rawPath)
	}
	slash := strings.ReplaceAll(rawPath, "\\", "/")
	slash = strings.TrimPrefix(slash, "./")
	if slash == "" || strings.HasPrefix(slash, "/") {
		return "", fmt.Errorf("unsafe archive path %q", rawPath)
	}
	parts := strings.Split(slash, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("path traversal segment in archive path %q", rawPath)
		}
		normSeg := strings.TrimRight(seg, ". ")
		if normSeg == "" || normSeg == "." || normSeg == ".." {
			return "", fmt.Errorf("unsafe normalized archive segment %q in %q", seg, rawPath)
		}
		if dotGitLikeSegmentRe.MatchString(seg) || dotGitLikeSegmentRe.MatchString(normSeg) ||
			winReservedDeviceRe.MatchString(seg) || winReservedDeviceRe.MatchString(normSeg) {
			return "", fmt.Errorf("forbidden reserved/.git archive component %q in %q", seg, rawPath)
		}
	}
	return strings.Join(parts, "/"), nil
}

// BuildEncryptedShelfEnvelope creates a cryptographically authenticated `.gmshelf` payload bytes + manifest
// enforcing strict `.git`-only gating, zero plaintext `.env` leakage in code tarballs, and pre-stat size budgets.
func BuildEncryptedShelfEnvelope(ctx context.Context, opts ShelfExportOptions) ([]byte, *ShelfManifest, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(opts.RepoDir)
	if !ok {
		return nil, nil, fmt.Errorf("not a valid Git repository (.git required): %s", opts.RepoDir)
	}

	dev, err := EnsureDeviceIdentity()
	if err != nil {
		return nil, nil, err
	}

	fingerprint := computeRepoFingerprint(root)
	repoName := filepath.Base(root)
	branchName := "main"
	if brOut, bErr := pkgGit.SafeReadOnly(root, "symbolic-ref", "--short", "-q", "HEAD").Output(); bErr == nil {
		if b := strings.TrimSpace(string(brOut)); b != "" {
			branchName = b
		}
	}

	accountHint := readGitConfigValue(root, "gitmultiverse.account")
	accountEmail := readGitConfigValue(root, "user.email")

	// Collect non-ignored modified & untracked working tree files cleanly with unified pre-stat budgets
	var filesToPack []string
	var skippedFiles []string
	var totalBytes int64
	seenFiles := make(map[string]bool)

	addRelCandidate := func(rel string) error {
		slash := filepath.ToSlash(strings.TrimSpace(rel))
		if slash == "" || seenFiles[slash] {
			return nil
		}
		if _, pErr := ValidateUntrustedArchivePath(slash); pErr != nil {
			return nil
		}
		lowSlash := strings.ToLower(slash)
		// T2-H: NEVER recursively pack prior .gmshelf bundles.
		if strings.HasSuffix(lowSlash, ".gmshelf") {
			return nil
		}
		// NEVER allow plaintext .env*, private keys, or build caches inside code tarball
		if isSensitiveRepoPath(root, slash, false) {
			return nil
		}
		for _, seg := range strings.Split(lowSlash, "/") {
			if seg == "node_modules" || seg == ".venv" || seg == "venv" || seg == "dist" || seg == "build" || seg == "target" {
				return nil
			}
		}
		absFile := filepath.Join(root, filepath.FromSlash(slash))
		info, lErr := os.Lstat(absFile)
		if lErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || pkgGit.IsSymlinkOrJunction(absFile) {
			return nil
		}
		// T2-F: Unified single-file & delta size limit — oversized files go to visible SkippedFiles, NEVER counted in UntrackedFiles!
		if info.Size() > maxShelfPayloadBytes {
			skippedFiles = append(skippedFiles, fmt.Sprintf("%s (%.1f MiB > 32 MiB limit)", slash, float64(info.Size())/(1024*1024)))
			return nil
		}
		if !opts.ForceLarge {
			if len(seenFiles)+1 > maxUntrackedShelfFiles {
				skippedFiles = append(skippedFiles, fmt.Sprintf("%s (exceeds %d file limit)", slash, maxUntrackedShelfFiles))
				return nil
			}
			if totalBytes+info.Size() > maxShelfPayloadBytes {
				skippedFiles = append(skippedFiles, fmt.Sprintf("%s (exceeds 32 MiB total delta limit)", slash))
				return nil
			}
		}
		totalBytes += info.Size()
		seenFiles[slash] = true
		filesToPack = append(filesToPack, slash)
		return nil
	}

	if stOut, sErr := pkgGit.SafeReadOnly(root, "status", "--porcelain", "-z", "--untracked-files=all").Output(); sErr == nil {
		for _, rec := range strings.Split(string(stOut), "\x00") {
			if len(rec) <= 3 {
				continue
			}
			if err := addRelCandidate(rec[3:]); err != nil {
				return nil, nil, err
			}
		}
	}

	// Create verified git bundle if repository has at least one ref/commit
	var bundleBytes []byte
	hasBundle := false
	if refsOut, rErr := pkgGit.SafeReadOnly(root, "for-each-ref", "--count=1", "--format=%(refname)", "refs/heads/", "refs/tags/").Output(); rErr == nil && strings.TrimSpace(string(refsOut)) != "" {
		tmpBundleDir, mErr := os.MkdirTemp("", "gitm-shelf-bnd-*")
		if mErr != nil {
			return nil, nil, mErr
		}
		bundleFile := filepath.Join(tmpBundleDir, "repo.bundle")
		if out, bErr := pkgGit.SafeReadOnly(root, "bundle", "create", bundleFile, "--all").CombinedOutput(); bErr == nil {
			bundleBytes, _ = os.ReadFile(bundleFile)
			hasBundle = len(bundleBytes) > 0
		} else {
			_ = os.RemoveAll(tmpBundleDir)
			return nil, nil, fmt.Errorf("create git bundle: %s (%w)", strings.TrimSpace(string(out)), bErr)
		}
		_ = os.RemoveAll(tmpBundleDir)
	}

	sort.Strings(filesToPack)
	sort.Strings(skippedFiles)

	// P1-12: Detect Git LFS pointer files so users are warned clearly that binary LFS blobs live outside git bundles.
	var lfsPointers []string
	var nonLFSFiles []string
	for _, rel := range filesToPack {
		if isGitLFSPointerFile(filepath.Join(root, filepath.FromSlash(rel))) {
			lfsPointers = append(lfsPointers, rel)
			skippedFiles = append(skippedFiles, rel+" (Git LFS pointer — fetch binary via 'git lfs pull')")
			continue
		}
		nonLFSFiles = append(nonLFSFiles, rel)
	}
	filesToPack = nonLFSFiles
	sort.Strings(skippedFiles)
	worktreeDigests := make(map[string]string, len(filesToPack))
	for _, rel := range filesToPack {
		if sumHex, ok := computeLocalFileSHA256Hex(filepath.Join(root, filepath.FromSlash(rel))); ok {
			worktreeDigests[rel] = sumHex
		}
	}
	tarGzBytes, packedCount, err := packRegularFilesTarGz(root, filesToPack)
	if err != nil {
		return nil, nil, err
	}

	// Optional encrypted Zero-Knowledge .env pocket (strictly symlink-checked, isolated from code tar!)
	var recipients []age.Recipient
	if localID, lErr := EnsureLocalEnvIdentity(); lErr == nil && localID != nil {
		recipients = append(recipients, localID.Recipient())
	}
	if dev.AgeRecipient != "" {
		if recs, _, pErr := ParseRecipientStrings([]string{dev.AgeRecipient}); pErr == nil {
			recipients = append(recipients, recs...)
		}
	}
	if len(opts.RecipientSpecs) > 0 {
		if extraRecs, _, pErr := ParseRecipientStrings(opts.RecipientSpecs); pErr == nil {
			recipients = append(recipients, extraRecs...)
		} else {
			return nil, nil, pErr
		}
	}
	if opts.Passphrase != "" {
		scryptRec, sErr := age.NewScryptRecipient(opts.Passphrase)
		if sErr != nil {
			return nil, nil, fmt.Errorf("configure sync passphrase: %w", sErr)
		}
		recipients = append(recipients, scryptRec)
	}
	if len(recipients) == 0 {
		return nil, nil, errors.New("no encryption recipients available for .gmshelf export")
	}

	var envPocketArmored string
	if opts.IncludeEnv {
		envMap := collectSafePlaintextEnvFiles(root)
		if len(envMap) > 0 {
			rawPocket, _ := json.Marshal(envMap)
			encPocket, eErr := encryptBytesWithAgeSlots(rawPocket, recipients)
			zeroByteSlice(rawPocket)
			if eErr != nil {
				return nil, nil, eErr
			}
			envPocketArmored = hex.EncodeToString(encPocket)
		}
	}

	seq, prevID := bumpDeviceRepoClock(fingerprint, dev.DeviceID)
	vecClock := map[string]uint64{dev.DeviceID: seq}
	var parents []string
	if prevID != "" {
		parents = []string{prevID}
	}

	snapSum := sha256.New()
	_, _ = snapSum.Write([]byte(fingerprint))
	_, _ = snapSum.Write(bundleBytes)
	_, _ = snapSum.Write(tarGzBytes)
	randSalt := make([]byte, 8)
	_, _ = io.ReadFull(rand.Reader, randSalt)
	_, _ = snapSum.Write(randSalt)
	snapshotID := hex.EncodeToString(snapSum.Sum(nil))[:16]

	headSHAOut, _ := pkgGit.SafeReadOnly(root, "rev-parse", "HEAD").Output()
	baseHeadSHA := strings.TrimSpace(string(headSHAOut))

	manifest := ShelfManifest{
		FormatVersion:     shelfFormatVersion,
		SnapshotID:        snapshotID,
		RepoFingerprint:   fingerprint,
		RepoName:          repoName,
		Branch:            branchName,
		AccountHint:       accountHint,
		AccountEmail:      accountEmail,
		DeviceID:          dev.DeviceID,
		DeviceName:        dev.DeviceName,
		VectorClock:       vecClock,
		ParentSnapshotIDs: parents,
		BaseHeadSHA:       baseHeadSHA,
		WorktreeDigests:   worktreeDigests,
		HasBundle:         hasBundle,
		UntrackedFiles:    packedCount,
		SkippedFiles:      skippedFiles,
		LFSPointers:       lfsPointers,
		CreatedAt:         time.Now().UTC(),
	}
	saveDeviceRepoClockHead(fingerprint, dev.DeviceID, seq, snapshotID)

	env := ShelfEnvelope{
		Manifest:         manifest,
		BundleBytes:      bundleBytes,
		WorktreeTarGz:    tarGzBytes,
		EnvPocketArmored: envPocketArmored,
	}
	plainJSON, err := json.Marshal(env)
	if err != nil {
		return nil, nil, err
	}
	defer zeroByteSlice(plainJSON)

	cipherBlob, err := encryptBytesWithAgeSlots(plainJSON, recipients)
	if err != nil {
		return nil, nil, err
	}
	return cipherBlob, &manifest, nil
}

// ExportRepoShelfBundle writes an encrypted `.gmshelf` file atomically to disk.
func ExportRepoShelfBundle(ctx context.Context, opts ShelfExportOptions) (*ShelfExportResult, error) {
	cipherBytes, manifest, err := BuildEncryptedShelfEnvelope(ctx, opts)
	if err != nil {
		return nil, err
	}
	outPath := strings.TrimSpace(opts.OutPath)
	if outPath == "" {
		outPath = filepath.Join(filepath.Dir(opts.RepoDir), fmt.Sprintf("%s-%s.gmshelf", manifest.RepoName, manifest.SnapshotID))
	}
	if _, err := EnsureRegularSafeFileWithLimit(outPath, false, maxCompressedArchiveCap); err != nil {
		return nil, err
	}
	if err := writePrivateFileAtomic(outPath, cipherBytes); err != nil {
		return nil, err
	}
	return &ShelfExportResult{
		Manifest:  *manifest,
		OutPath:   outPath,
		SizeBytes: int64(len(cipherBytes)),
	}, nil
}

// ImportRepoShelfBundle decrypts, validates, and safely lands (or dry-run previews) a `.gmshelf` file into targetDir.
func ImportRepoShelfBundle(ctx context.Context, db *gorm.DB, userID uuid.UUID, bundlePath, targetDir, passphrase string, applyWorktree bool) (*ShelfImportResult, error) {
	return ImportRepoShelfBundleWithOptions(ctx, db, userID, bundlePath, targetDir, passphrase, ShelfImportOptions{
		ApplyWorktree: applyWorktree,
	})
}

// ImportRepoShelfBundleWithOptions supports dry-run previews and --force checkpoint-backed dirty apply.
func ImportRepoShelfBundleWithOptions(ctx context.Context, db *gorm.DB, userID uuid.UUID, bundlePath, targetDir, passphrase string, opts ShelfImportOptions) (*ShelfImportResult, error) {
	// T2-F: Use bundle size cap (128 MiB) instead of the 2 MiB .env file limit.
	if _, err := EnsureRegularSafeFileWithLimit(bundlePath, true, maxCompressedArchiveCap); err != nil {
		return nil, fmt.Errorf("unsafe shelf file: %w", err)
	}
	cipherBytes, err := os.ReadFile(bundlePath)
	if err != nil {
		return nil, err
	}
	return ApplyEncryptedShelfBytesWithOptions(ctx, db, userID, cipherBytes, targetDir, passphrase, opts)
}

// ApplyEncryptedShelfBytes decrypts raw `.gmshelf` bytes and safely imports into targetDir.
func ApplyEncryptedShelfBytes(ctx context.Context, db *gorm.DB, userID uuid.UUID, cipherBytes []byte, targetDir, passphrase string, applyWorktree bool) (*ShelfImportResult, error) {
	return ApplyEncryptedShelfBytesWithOptions(ctx, db, userID, cipherBytes, targetDir, passphrase, ShelfImportOptions{
		ApplyWorktree: applyWorktree,
	})
}

// ApplyEncryptedShelfBytesWithOptions implements T2 fail-closed passphrase decryption, dry-run preview,
// dirty-worktree checkpoint guard, Day-2 fast-forward, and conflict-safe .env isolation.
func ApplyEncryptedShelfBytesWithOptions(ctx context.Context, db *gorm.DB, userID uuid.UUID, cipherBytes []byte, targetDir, passphrase string, opts ShelfImportOptions) (*ShelfImportResult, error) {
	var ids []age.Identity
	// T2-C: When an explicit --passphrase is supplied, use ONLY that passphrase (NEVER silently fall back to local keys!).
	if passphrase != "" {
		scID, sErr := age.NewScryptIdentity(passphrase)
		if sErr != nil {
			return nil, fmt.Errorf("invalid sync passphrase: %w", sErr)
		}
		ids = []age.Identity{scID}
	} else {
		localIDs, _ := LoadLocalAgeIdentities(nil)
		ids = append(ids, localIDs...)
		if dev, dErr := EnsureDeviceIdentity(); dErr == nil && dev != nil && dev.AgePrivateKey != "" {
			if id, pErr := age.ParseHybridIdentity(dev.AgePrivateKey); pErr == nil {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("no decryption identity or passphrase available to open .gmshelf")
	}

	plainJSON, err := decryptBytesWithAgeSlots(cipherBytes, ids, maxCompressedArchiveCap)
	if err != nil {
		return nil, fmt.Errorf("decrypt .gmshelf failed (check sync passphrase or paired device key): %w", err)
	}
	defer zeroByteSlice(plainJSON)

	var env ShelfEnvelope
	if err := json.Unmarshal(plainJSON, &env); err != nil {
		return nil, fmt.Errorf("corrupted .gmshelf payload: %w", err)
	}
	if env.Manifest.FormatVersion != shelfFormatVersion {
		return nil, fmt.Errorf("unsupported shelf format version %q", env.Manifest.FormatVersion)
	}

	safeTarget, err := ValidateSafeDirectoryPath(targetDir)
	if err != nil {
		return nil, err
	}

	safeDeviceName := sanitizeShelfSlugToken(env.Manifest.DeviceName, "peer", 32)
	safeSnapshotID := sanitizeShelfSlugToken(env.Manifest.SnapshotID, "snap", 16)
	safeBranch := sanitizeShelfBranchName(env.Manifest.Branch)
	safeBaseHeadSHA := sanitizeGitHexSHA(env.Manifest.BaseHeadSHA)

	// Strict .git-only target guard: refuse unpacking onto an existing populated non-.git folder
	isNewRepo := false
	if _, statErr := os.Stat(safeTarget); statErr == nil {
		if !pkgGit.IsValidGitWorktree(safeTarget) {
			ents, rErr := os.ReadDir(safeTarget)
			if rErr == nil && len(ents) > 0 {
				return nil, fmt.Errorf("refusing import: target folder %s already exists and is not a .git repository", safeTarget)
			}
			isNewRepo = true
		}
	} else {
		isNewRepo = true
	}

	res := &ShelfImportResult{
		Manifest:      env.Manifest,
		TargetRepoDir: safeTarget,
		DryRun:        !opts.ApplyWorktree,
	}

	// Preview tar entries, detect overlapping uncommitted edits, and inspect .env pocket cleanly
	if len(env.WorktreeTarGz) > 0 {
		added, changed, conflictFiles, pErr := previewTarGzAndDetectConflicts(safeTarget, env.WorktreeTarGz, isNewRepo)
		if pErr != nil {
			return nil, pErr
		}
		res.PreviewAdded = added
		res.PreviewChanged = changed
		res.ConflictFiles = conflictFiles
	}
	var decodedEnvPocket map[string]string
	if env.EnvPocketArmored != "" {
		if rawPocket, hErr := hex.DecodeString(env.EnvPocketArmored); hErr == nil {
			if pocketJSON, pErr := decryptBytesWithAgeSlots(rawPocket, ids, maxEnvFileBytes); pErr == nil {
				var envFiles map[string]string
				if json.Unmarshal(pocketJSON, &envFiles) == nil {
					decodedEnvPocket = make(map[string]string, len(envFiles))
					for name, content := range envFiles {
						safeRel, vErr := ValidateUntrustedArchivePath(name)
						if vErr != nil || strings.Contains(safeRel, "/") {
							continue
						}
						low := strings.ToLower(safeRel)
						if low != ".env" && !strings.HasPrefix(low, ".env.") {
							continue
						}
						decodedEnvPocket[safeRel] = content
						res.PreviewEnvFiles = append(res.PreviewEnvFiles, safeRel)
					}
					sort.Strings(res.PreviewEnvFiles)
				}
				zeroByteSlice(pocketJSON)
			}
		}
	}

	// T2-A: Dry-run mode — never write files to disk until --apply is explicitly requested!
	if !opts.ApplyWorktree {
		if len(res.ConflictFiles) > 0 {
			res.HasConflict = true
			res.ConflictDetail = fmt.Sprintf("Worktree conflict on %d locally edited file(s) (%s); local changes preserved (use --conflict keep-both or --apply --force).", len(res.ConflictFiles), strings.Join(res.ConflictFiles, ", "))
			return res, nil
		}
		if !isNewRepo && safeBaseHeadSHA != "" {
			if headOut, hErr := pkgGit.SafeReadOnly(safeTarget, "rev-parse", "HEAD").Output(); hErr == nil {
				localHead := strings.TrimSpace(string(headOut))
				if localHead != "" && localHead != safeBaseHeadSHA {
					isFF := pkgGit.SafeReadOnly(safeTarget, "merge-base", "--is-ancestor", localHead, safeBaseHeadSHA).Run() == nil
					if !isFF {
						res.HasConflict = true
						res.ConflictDetail = fmt.Sprintf("Base revision %s is not a fast-forward over local HEAD %s (diverged branch history).", shortSHA(safeBaseHeadSHA), shortSHA(localHead))
						return res, nil
					}
				}
			}
		}
		if !isNewRepo && env.Manifest.HasBundle && len(env.BundleBytes) > 0 {
			if stOut, sErr := pkgGit.SafeReadOnly(safeTarget, "status", "--porcelain").Output(); sErr == nil && strings.TrimSpace(string(stOut)) != "" {
				res.ConflictDetail = "Target repository has uncommitted local changes (re-run with --apply --force to checkpoint and apply)."
			}
		}
		return res, nil
	}

	// T2-B: Dirty-worktree safety on existing repo BEFORE mutating anything.
	if !isNewRepo {
		if stOut, sErr := pkgGit.SafeReadOnly(safeTarget, "status", "--porcelain").Output(); sErr == nil && strings.TrimSpace(string(stOut)) != "" {
			if !opts.Force {
				return nil, fmt.Errorf("target repository %s has uncommitted local changes; commit/stash them first or re-run with --apply --force (auto-creates a checkpoint first)", safeTarget)
			}
			cp, cpErr := CreateCheckpoint(safeTarget, "Before shelf import "+safeSnapshotID, true)
			if cpErr != nil {
				return nil, fmt.Errorf("failed to create safety checkpoint before forced shelf import: %w", cpErr)
			}
			res.SafetyCheckpointID = cp.ID
		}
	}

	if isNewRepo {
		if err := os.MkdirAll(safeTarget, 0755); err != nil {
			return nil, err
		}
		if out, iErr := pkgGit.Safe("", "init", "--", safeTarget).CombinedOutput(); iErr != nil {
			return nil, fmt.Errorf("git init target: %s (%w)", strings.TrimSpace(string(out)), iErr)
		}
	}

	// Verify and fetch verified git bundle with strict RCE/symlink restrictions (zero hook/config copy)
	if env.Manifest.HasBundle && len(env.BundleBytes) > 0 {
		tmpBDir, _ := os.MkdirTemp("", "gitm-shelf-imp-*")
		defer func() { _ = os.RemoveAll(tmpBDir) }()
		bndPath := filepath.Join(tmpBDir, "in.bundle")
		if wErr := os.WriteFile(bndPath, env.BundleBytes, 0600); wErr != nil {
			return nil, wErr
		}
		if out, vErr := pkgGit.SafeReadOnly(safeTarget, "bundle", "verify", bndPath).CombinedOutput(); vErr != nil {
			return nil, fmt.Errorf("untrusted git bundle failed verify: %s (%w)", strings.TrimSpace(string(out)), vErr)
		}

		safeDev := safeDeviceName
		snapShort := safeSnapshotID
		if len(snapShort) > 6 {
			snapShort = snapShort[:6]
		}
		shelfRefSpec := fmt.Sprintf("refs/heads/*:%s%s/%s-*", shelfHiddenRefPrefix, safeDev, snapShort)
		fetchCmd := pkgGit.Safe(safeTarget,
			"-c", "core.symlinks=false",
			"-c", "submodule.recurse=false",
			"-c", "protocol.file.allow=always",
			"fetch", bndPath, shelfRefSpec,
		)
		if out, fErr := fetchCmd.CombinedOutput(); fErr != nil {
			return nil, fmt.Errorf("safe bundle fetch failed: %s (%w)", strings.TrimSpace(string(out)), fErr)
		}

		br := safeBranch
		importedRef := fmt.Sprintf("%s%s/%s-%s", shelfHiddenRefPrefix, safeDev, snapShort, br)
		if pkgGit.SafeReadOnly(safeTarget, "rev-parse", "--verify", importedRef).Run() == nil {
			res.ImportedRef = importedRef
		} else if refsOut, rErr := pkgGit.SafeReadOnly(safeTarget, "for-each-ref", "--count=1", "--format=%(refname)", shelfHiddenRefPrefix).Output(); rErr == nil {
			cand := strings.TrimSpace(string(refsOut))
			if isSafeShelfRef(cand) {
				res.ImportedRef = cand
			}
		}

		if isNewRepo && res.ImportedRef != "" {
			_ = pkgGit.Safe(safeTarget, "branch", "-f", "--", br, res.ImportedRef).Run()
			_ = pkgGit.Safe(safeTarget, "-c", "core.symlinks=false", "checkout", "-q", br).Run()
		} else if !isNewRepo && res.ImportedRef != "" {
			// T2-E: Day-2 re-import — fast-forward HEAD cleanly if ancestor, otherwise report divergence and change NOTHING!
			headSHAOut, _ := pkgGit.SafeReadOnly(safeTarget, "rev-parse", "HEAD").Output()
			impSHAOut, _ := pkgGit.SafeReadOnly(safeTarget, "rev-parse", res.ImportedRef).Output()
			headSHA := strings.TrimSpace(string(headSHAOut))
			impSHA := strings.TrimSpace(string(impSHAOut))
			if headSHA != "" && impSHA != "" && headSHA != impSHA {
				isFF := pkgGit.SafeReadOnly(safeTarget, "merge-base", "--is-ancestor", "HEAD", res.ImportedRef).Run() == nil
				if isFF {
					if out, ffErr := pkgGit.Safe(safeTarget, "-c", "core.symlinks=false", "merge", "--ff-only", res.ImportedRef).CombinedOutput(); ffErr != nil {
						res.HasConflict = true
						res.ConflictDetail = fmt.Sprintf("Fast-forward to incoming %s failed (%s). Incoming history preserved safely at %s.", safeDeviceName, strings.TrimSpace(string(out)), res.ImportedRef)
					}
				} else {
					res.HasConflict = true
					res.ConflictDetail = fmt.Sprintf("Local branch diverged from incoming %s. Incoming history preserved safely at %s — nothing overwritten.", safeDeviceName, res.ImportedRef)
				}
			}
		}
	}

	// Restore working-tree delta cleanly without silent Last-Write-Wins clobbering
	if len(env.WorktreeTarGz) > 0 && !res.HasConflict {
		strategy := strings.ToLower(strings.TrimSpace(opts.ConflictStrategy))
		if len(res.ConflictFiles) > 0 && strategy == models.ShelfConflictAbortSafe {
			res.HasConflict = true
			res.ConflictDetail = fmt.Sprintf("Aborted worktree unpack cleanly: %d locally edited file(s) collide (%s); local edits & .env preserved untouched.", len(res.ConflictFiles), strings.Join(res.ConflictFiles, ", "))
		} else if len(res.ConflictFiles) > 0 && strategy == models.ShelfConflictKeepBoth {
			snapShort := safeSnapshotID
			if len(snapShort) > 8 {
				snapShort = snapShort[:8]
			}
			if snapShort == "" {
				snapShort = "incoming"
			}
			conflictOutRoot := filepath.Join(safeTarget, ".gitmultiverse", "conflicts", snapShort)
			conflictSet := make(map[string]bool, len(res.ConflictFiles))
			for _, cf := range res.ConflictFiles {
				conflictSet[cf] = true
			}
			count, uErr := unpackSafeTarGzWithConflictFilter(safeTarget, env.WorktreeTarGz, conflictSet, conflictOutRoot)
			if uErr != nil {
				return nil, uErr
			}
			res.FilesRestored = count
			res.HasConflict = true
			res.SavedConflictDir = conflictOutRoot
			res.ConflictDetail = fmt.Sprintf("Preserved %d locally edited file(s) and wrote incoming versions cleanly to %s.", len(res.ConflictFiles), conflictOutRoot)
		} else {
			count, uErr := unpackSafeTarGz(safeTarget, env.WorktreeTarGz)
			if uErr != nil {
				return nil, uErr
			}
			res.FilesRestored = count
		}
	}

	// T2-D: NEVER unpack .env pocket when a merge/divergence conflict occurred!
	if len(decodedEnvPocket) > 0 && !res.HasConflict {
		for safeRel, content := range decodedEnvPocket {
			dest := filepath.Join(safeTarget, safeRel)
			if _, err := EnsureRegularSafeFile(dest, false); err == nil {
				if writePrivateFileAtomic(dest, []byte(content)) == nil {
					res.EnvRestored++
				}
			}
		}
		_ = ensureGitignoreHasEnvRules(safeTarget)
	}

	// Auto-lock matching GitMultiverse profile/email on the target device cleanly (only if no conflict)
	if !res.HasConflict && db != nil && (env.Manifest.AccountHint != "" || env.Manifest.AccountEmail != "") {
		accounts, _ := repository.NewAccountRepository(db).FindByUserID(ctx, userID)
		var match *models.Account
		for i := range accounts {
			if env.Manifest.AccountEmail != "" && strings.EqualFold(accounts[i].Email, env.Manifest.AccountEmail) {
				match = &accounts[i]
				break
			}
		}
		if match == nil && env.Manifest.AccountHint != "" {
			for i := range accounts {
				if strings.EqualFold(accounts[i].Name, env.Manifest.AccountHint) {
					match = &accounts[i]
					break
				}
			}
		}
		if match != nil {
			if _, sErr := SwitchProfile(db, ctx, userID, match.Name, ScopeLocal, safeTarget); sErr == nil {
				res.AccountBound = match.Name
			}
		}
	}

	return res, nil
}

func packRegularFilesTarGz(rootDir string, relPaths []string) ([]byte, int, error) {
	if len(relPaths) == 0 {
		return nil, 0, nil
	}
	execSet := make(map[string]bool)
	if lsOut, err := pkgGit.SafeReadOnly(rootDir, "ls-files", "-s").Output(); err == nil {
		for _, ln := range strings.Split(strings.ReplaceAll(string(lsOut), "\r\n", "\n"), "\n") {
			if strings.HasPrefix(ln, "100755 ") {
				if tab := strings.IndexByte(ln, '\t'); tab > 0 {
					execSet[filepath.ToSlash(strings.TrimSpace(ln[tab+1:]))] = true
				}
			}
		}
	}

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	packed := 0
	for _, rel := range relPaths {
		absPath := filepath.Join(rootDir, filepath.FromSlash(rel))
		info, lErr := os.Lstat(absPath)
		if lErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || pkgGit.IsSymlinkOrJunction(absPath) {
			continue
		}
		if info.Size() > maxShelfPayloadBytes {
			continue
		}
		mode := int64(0644)
		if info.Mode()&0111 != 0 || execSet[filepath.ToSlash(rel)] {
			mode = 0755
		} else {
			if fProbe, pErr := os.Open(absPath); pErr == nil {
				var sig [2]byte
				n, _ := fProbe.Read(sig[:])
				_ = fProbe.Close()
				if n == 2 && sig[0] == '#' && sig[1] == '!' {
					mode = 0755
				}
			}
		}
		hdr := &tar.Header{
			Name:    filepath.ToSlash(rel),
			Mode:    mode,
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, packed, err
		}
		f, oErr := os.Open(absPath)
		if oErr != nil {
			return nil, packed, oErr
		}
		_, cErr := io.CopyN(tw, f, info.Size())
		_ = f.Close()
		if cErr != nil {
			return nil, packed, cErr
		}
		packed++
	}
	if err := tw.Close(); err != nil {
		return nil, packed, err
	}
	if err := gw.Close(); err != nil {
		return nil, packed, err
	}
	return buf.Bytes(), packed, nil
}

func shortSHA(s string) string {
	t := strings.TrimSpace(s)
	if len(t) > 8 {
		return t[:8]
	}
	return t
}

func collectLocalDirtyRelPaths(repoRoot string) map[string]bool {
	out := make(map[string]bool)
	stOut, err := pkgGit.SafeReadOnly(repoRoot, "status", "--porcelain", "-z", "--untracked-files=all").Output()
	if err != nil {
		return out
	}
	for _, rec := range strings.Split(string(stOut), "\x00") {
		if len(rec) <= 3 {
			continue
		}
		slash := filepath.ToSlash(strings.TrimSpace(rec[3:]))
		if slash != "" {
			out[slash] = true
		}
	}
	return out
}

func previewTarGzAndDetectConflicts(targetRoot string, tarGz []byte, isNewRepo bool) (added []string, changed []string, conflictFiles []string, err error) {
	gr, err := gzip.NewReader(bytes.NewReader(tarGz))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("invalid worktree delta gzip: %w", err)
	}
	defer func() { _ = gr.Close() }()

	var dirtySet map[string]bool
	if !isNewRepo {
		dirtySet = collectLocalDirtyRelPaths(targetRoot)
	}

	tr := tar.NewReader(gr)
	var totalInspected int64
	for {
		hdr, nErr := tr.Next()
		if nErr == io.EOF {
			break
		}
		if nErr != nil {
			return nil, nil, nil, nErr
		}
		safeRel, vErr := ValidateUntrustedArchivePath(hdr.Name)
		if vErr != nil {
			return nil, nil, nil, vErr
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return nil, nil, nil, fmt.Errorf("refusing non-regular tar entry (%v) for %q", hdr.Typeflag, hdr.Name)
		}
		if hdr.Size < 0 || hdr.Size > maxShelfPayloadBytes {
			return nil, nil, nil, fmt.Errorf("tar entry %q exceeds file limit", safeRel)
		}
		totalInspected += hdr.Size
		if totalInspected > maxCompressedArchiveCap {
			return nil, nil, nil, errors.New("tar payload exceeds inspection cap")
		}
		incData, rErr := io.ReadAll(io.LimitReader(tr, hdr.Size+1))
		if rErr != nil {
			return nil, nil, nil, rErr
		}
		incSum := sha256.Sum256(incData)
		incHex := hex.EncodeToString(incSum[:])

		dest := filepath.Join(targetRoot, filepath.FromSlash(safeRel))
		if _, sErr := os.Lstat(dest); sErr == nil {
			changed = append(changed, safeRel)
			if !isNewRepo && dirtySet[safeRel] {
				locHex, ok := computeLocalFileSHA256Hex(dest)
				if !ok || locHex != incHex {
					conflictFiles = append(conflictFiles, safeRel)
				}
			}
		} else {
			added = append(added, safeRel)
		}
	}
	sort.Strings(added)
	sort.Strings(changed)
	sort.Strings(conflictFiles)
	return added, changed, conflictFiles, nil
}

func unpackSafeTarGz(targetRoot string, tarGz []byte) (int, error) {
	return unpackSafeTarGzWithConflictFilter(targetRoot, tarGz, nil, "")
}

func unpackSafeTarGzWithConflictFilter(targetRoot string, tarGz []byte, conflictRelSet map[string]bool, conflictOutRoot string) (int, error) {
	gr, err := gzip.NewReader(bytes.NewReader(tarGz))
	if err != nil {
		return 0, fmt.Errorf("invalid worktree delta gzip: %w", err)
	}
	defer func() { _ = gr.Close() }()

	tr := tar.NewReader(gr)
	restored := 0
	var totalWritten int64
	for {
		hdr, nErr := tr.Next()
		if nErr == io.EOF {
			break
		}
		if nErr != nil {
			return restored, nErr
		}
		safeRel, vErr := ValidateUntrustedArchivePath(hdr.Name)
		if vErr != nil {
			return restored, vErr
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return restored, fmt.Errorf("refusing non-regular tar entry (%v) for %q", hdr.Typeflag, hdr.Name)
		}
		if hdr.Size < 0 || hdr.Size > maxShelfPayloadBytes {
			return restored, fmt.Errorf("tar entry %q exceeds file limit", safeRel)
		}
		totalWritten += hdr.Size
		if totalWritten > maxCompressedArchiveCap {
			return restored, errors.New("tar payload exceeds decompression cap")
		}
		destRoot := targetRoot
		isConflictSidecar := conflictRelSet != nil && conflictRelSet[safeRel] && conflictOutRoot != ""
		if isConflictSidecar {
			destRoot = conflictOutRoot
		}
		dest := filepath.Join(destRoot, filepath.FromSlash(safeRel))
		if err := ensureSafeAncestorsInsideRoot(destRoot, dest); err != nil {
			return restored, err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return restored, err
		}
		if pkgGit.IsSymlinkOrJunction(dest) || pkgGit.IsSymlinkOrJunction(filepath.Dir(dest)) {
			return restored, fmt.Errorf("refusing write through symlink at %s", dest)
		}
		data, rErr := io.ReadAll(io.LimitReader(tr, hdr.Size+1))
		if rErr != nil {
			return restored, rErr
		}
		if int64(len(data)) != hdr.Size {
			return restored, fmt.Errorf("unexpected size mismatch unpacking %s", safeRel)
		}
		perm := os.FileMode(0644)
		if hdr.Mode&0111 != 0 {
			perm = 0755
		}
		if err := writePrivateFileAtomicWithMode(dest, data, perm); err != nil {
			return restored, err
		}
		if !isConflictSidecar {
			restored++
		}
	}
	return restored, nil
}

func ensureSafeAncestorsInsideRoot(rootDir, destPath string) error {
	cleanRoot := filepath.Clean(rootDir)
	cleanDest := filepath.Clean(destPath)
	rel, err := filepath.Rel(cleanRoot, cleanDest)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("archive target escapes root: %s", destPath)
	}
	cur := cleanRoot
	if pkgGit.IsSymlinkOrJunction(cur) {
		return fmt.Errorf("refusing archive unpack into symlink root %s", cur)
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		if info, lErr := os.Lstat(cur); lErr == nil {
			if info.Mode()&os.ModeSymlink != 0 || pkgGit.IsSymlinkOrJunction(cur) {
				return fmt.Errorf("refusing write through symlink/junction ancestor %s", cur)
			}
		}
	}
	return nil
}

func collectSafePlaintextEnvFiles(rootDir string) map[string]string {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return nil
	}
	out := make(map[string]string)
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		low := strings.ToLower(name)
		if (low != ".env" && !strings.HasPrefix(low, ".env.")) || strings.HasSuffix(low, ".gitm") || strings.HasSuffix(low, ".sealed") {
			continue
		}
		full := filepath.Join(rootDir, name)
		if _, err := EnsureRegularSafeFile(full, true); err != nil {
			continue
		}
		if b, rErr := os.ReadFile(full); rErr == nil {
			out[name] = string(b)
		}
	}
	return out
}

func computeRepoFingerprint(repoRoot string) string {
	if out, err := pkgGit.SafeReadOnly(repoRoot, "rev-list", "--max-parents=0", "--all").Output(); err == nil {
		first := strings.TrimSpace(strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")[0])
		if first != "" {
			return first
		}
	}
	norm := strings.ToLower(filepath.Base(repoRoot))
	h := sha256.Sum256([]byte("unborn:" + norm))
	return hex.EncodeToString(h[:])[:16]
}

// isGitLFSPointerFile checks small text files (< 1 KiB) for the standard Git LFS pointer header (P1-12).
func isGitLFSPointerFile(absPath string) bool {
	info, err := os.Lstat(absPath)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 1024 {
		return false
	}
	f, err := os.Open(absPath)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 256)
	n, _ := f.Read(buf)
	if n == 0 {
		return false
	}
	head := string(buf[:n])
	return strings.HasPrefix(head, "version https://git-lfs.github.com/spec/v1") && strings.Contains(head, "oid sha256:")
}

const (
	strictGitRefAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-/"
	strictHexAlphabet    = "0123456789abcdef"
)

func isAllowedGitRefRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
		r == '.' || r == '_' || r == '-' || r == '/'
}

// sanitizeShelfSlugToken rebuilds a device/snapshot identifier strictly from the
// compile-time strictLANSlugAlphabet allowlist so untrusted manifest values never reach paths/git commands.
func sanitizeShelfSlugToken(raw, fallback string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = 32
	}
	var b strings.Builder
	var prevUnderscore bool
	for i := 0; i < len(raw) && b.Len() < maxLen; i++ {
		c := raw[i]
		if idx := strings.IndexByte(strictLANSlugAlphabet, c); idx >= 0 {
			b.WriteByte(strictLANSlugAlphabet[idx])
			prevUnderscore = strictLANSlugAlphabet[idx] == '_'
		} else if (c == ' ' || c == '.') && !prevUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	res := strings.Trim(b.String(), "_-")
	if res == "" || res == "." || res == ".." {
		return fallback
	}
	return res
}

// sanitizeGitHexSHA accepts only valid 40- or 64-character Git object hashes,
// copying bytes strictly from the compile-time hex alphabet.
func sanitizeGitHexSHA(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) != 40 && len(s) != 64 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(strictHexAlphabet, s[i])
		if idx < 0 {
			return ""
		}
		b.WriteByte(strictHexAlphabet[idx])
	}
	return b.String()
}

// sanitizeShelfBranchName enforces a strict safe Git branch name allowlist for untrusted
// .gmshelf manifests so option injection (leading '-') or ref traversal ('..') cannot occur,
// reconstructing the returned token strictly from the compile-time ref alphabet.
func sanitizeShelfBranchName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 128 {
		return "main"
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(strictGitRefAlphabet, s[i])
		if idx < 0 {
			return "main"
		}
		b.WriteByte(strictGitRefAlphabet[idx])
	}
	out := b.String()
	if strings.HasPrefix(out, "-") || strings.HasPrefix(out, "/") || strings.HasPrefix(out, ".") ||
		strings.HasSuffix(out, "/") || strings.HasSuffix(out, ".") || strings.HasSuffix(out, ".lock") ||
		strings.Contains(out, "..") || strings.Contains(out, "//") || strings.Contains(out, "@{") {
		return "main"
	}
	return out
}

func isSafeShelfRef(ref string) bool {
	if !strings.HasPrefix(ref, shelfHiddenRefPrefix) || len(ref) > 256 ||
		strings.Contains(ref, "..") || strings.Contains(ref, "@{") {
		return false
	}
	for _, r := range ref {
		if !isAllowedGitRefRune(r) {
			return false
		}
	}
	return true
}
