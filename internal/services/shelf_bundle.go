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
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	shelfFormatVersion      = "gmshelf/1"
	maxUntrackedShelfFiles  = 5000
	maxUntrackedShelfBytes  = 50 * 1024 * 1024
	maxCompressedArchiveCap = 128 * 1024 * 1024
	maxShelfFileEntryBytes  = 32 * 1024 * 1024
	shelfHiddenRefPrefix    = "refs/gitm-shelf/"
)

var (
	winReservedDeviceRe = regexp.MustCompile(`^(?i)(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(\..*)?$`)
	dotGitLikeSegmentRe = regexp.MustCompile(`^(?i)\.git\.?$|git~1$`)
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
	HasBundle         bool              `json:"hasBundle"`
	UntrackedFiles    int               `json:"untrackedFiles"`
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
	RepoDir        string
	OutPath        string
	Passphrase     string
	RecipientSpecs []string
	IncludeEnv     bool
	ForceLarge     bool
	DB             *gorm.DB
	UserID         uuid.UUID
}

// ShelfExportResult summarizes an exported `.gmshelf` snapshot.
type ShelfExportResult struct {
	Manifest ShelfManifest `json:"manifest"`
	OutPath  string        `json:"outPath"`
	SizeBytes int64        `json:"sizeBytes"`
}

// ShelfImportResult summarizes unpacking a `.gmshelf` snapshot onto a target device.
type ShelfImportResult struct {
	Manifest       ShelfManifest `json:"manifest"`
	TargetRepoDir  string        `json:"targetRepoDir"`
	ImportedRef    string        `json:"importedRef,omitempty"`
	FilesRestored  int           `json:"filesRestored"`
	EnvRestored    int           `json:"envRestored"`
	AccountBound   string        `json:"accountBound,omitempty"`
	HasConflict    bool          `json:"hasConflict"`
	ConflictDetail string        `json:"conflictDetail,omitempty"`
}

// ValidateUntrustedArchivePath enforces a strict allowlist on archive paths to block zip-slip,
// symlink escapes, NTFS 8.3 `.git` aliases (`GIT~1`, `.git.`), and Windows reserved device names.
func ValidateUntrustedArchivePath(rawPath string) (string, error) {
	slash := strings.ReplaceAll(strings.TrimSpace(rawPath), "\\", "/")
	slash = strings.TrimPrefix(slash, "./")
	if slash == "" || len(slash) > 512 || strings.HasPrefix(slash, "/") || strings.Contains(slash, ":") || strings.ContainsRune(slash, 0) {
		return "", fmt.Errorf("unsafe archive path %q", rawPath)
	}
	parts := strings.Split(slash, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("path traversal segment in archive path %q", rawPath)
		}
		if dotGitLikeSegmentRe.MatchString(seg) || winReservedDeviceRe.MatchString(seg) {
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
	if brOut, bErr := HiddenCmd("git", "-C", root, "symbolic-ref", "--short", "-q", "HEAD").Output(); bErr == nil {
		if b := strings.TrimSpace(string(brOut)); b != "" {
			branchName = b
		}
	}

	accountHint := readGitConfigValue(root, "gitmultiverse.account")
	accountEmail := readGitConfigValue(root, "user.email")

	// Collect non-ignored modified & untracked working tree files cleanly with pre-stat budgets
	var filesToPack []string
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
		// NEVER allow plaintext .env*, private keys, or build caches inside code tarball
		if isSensitiveRepoPath(root, slash, false) {
			return nil
		}
		lowSlash := strings.ToLower(slash)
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
		totalBytes += info.Size()
		if !opts.ForceLarge {
			if len(seenFiles)+1 > maxUntrackedShelfFiles {
				return fmt.Errorf("workspace exceeds %d non-ignored files budget (add build folders to .gitignore)", maxUntrackedShelfFiles)
			}
			if totalBytes > maxUntrackedShelfBytes {
				return fmt.Errorf("unpushed working-tree delta exceeds 50 MiB budget (check large binaries before syncing)")
			}
		}
		seenFiles[slash] = true
		filesToPack = append(filesToPack, slash)
		return nil
	}

	if stOut, sErr := HiddenCmd("git", "-C", root, "status", "--porcelain", "-z", "--untracked-files=all").Output(); sErr == nil {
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
	if refsOut, rErr := HiddenCmd("git", "-C", root, "for-each-ref", "--count=1", "--format=%(refname)", "refs/heads/", "refs/tags/").Output(); rErr == nil && strings.TrimSpace(string(refsOut)) != "" {
		tmpBundleDir, mErr := os.MkdirTemp("", "gitm-shelf-bnd-*")
		if mErr != nil {
			return nil, nil, mErr
		}
		bundleFile := filepath.Join(tmpBundleDir, "repo.bundle")
		if out, bErr := HiddenCmd("git", "-C", root, "bundle", "create", bundleFile, "--all").CombinedOutput(); bErr == nil {
			bundleBytes, _ = os.ReadFile(bundleFile)
			hasBundle = len(bundleBytes) > 0
		} else {
			_ = os.RemoveAll(tmpBundleDir)
			return nil, nil, fmt.Errorf("create git bundle: %s (%w)", strings.TrimSpace(string(out)), bErr)
		}
		_ = os.RemoveAll(tmpBundleDir)
	}

	sort.Strings(filesToPack)
	tarGzBytes, err := packRegularFilesTarGz(root, filesToPack)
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
		HasBundle:         hasBundle,
		UntrackedFiles:    len(filesToPack),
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
	if _, err := EnsureRegularSafeFile(outPath, false); err != nil {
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

// ImportRepoShelfBundle decrypts, validates, and safely lands a `.gmshelf` file into targetRepoDir
// without executing untrusted hooks/configs or clobbering existing non-`.git` folders or dirty edits.
func ImportRepoShelfBundle(ctx context.Context, db *gorm.DB, userID uuid.UUID, bundlePath, targetDir, passphrase string, applyWorktree bool) (*ShelfImportResult, error) {
	if _, err := EnsureRegularSafeFile(bundlePath, true); err != nil {
		return nil, fmt.Errorf("unsafe shelf file: %w", err)
	}
	cipherBytes, err := os.ReadFile(bundlePath)
	if err != nil {
		return nil, err
	}
	return ApplyEncryptedShelfBytes(ctx, db, userID, cipherBytes, targetDir, passphrase, applyWorktree)
}

// ApplyEncryptedShelfBytes decrypts raw `.gmshelf` bytes and safely imports into targetDir.
func ApplyEncryptedShelfBytes(ctx context.Context, db *gorm.DB, userID uuid.UUID, cipherBytes []byte, targetDir, passphrase string, applyWorktree bool) (*ShelfImportResult, error) {
	ids, _ := LoadLocalAgeIdentities(nil)
	if dev, dErr := EnsureDeviceIdentity(); dErr == nil && dev != nil && dev.AgePrivateKey != "" {
		if id, pErr := age.ParseHybridIdentity(dev.AgePrivateKey); pErr == nil {
			ids = append(ids, id)
		}
	}
	if passphrase != "" {
		if scID, sErr := age.NewScryptIdentity(passphrase); sErr == nil {
			ids = append(ids, scID)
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

	if isNewRepo {
		if err := os.MkdirAll(safeTarget, 0755); err != nil {
			return nil, err
		}
		if out, iErr := HiddenCmd("git", "init", safeTarget).CombinedOutput(); iErr != nil {
			return nil, fmt.Errorf("git init target: %s (%w)", strings.TrimSpace(string(out)), iErr)
		}
	}

	res := &ShelfImportResult{
		Manifest:      env.Manifest,
		TargetRepoDir: safeTarget,
	}

	// Verify and fetch verified git bundle with strict RCE/symlink restrictions (zero hook/config copy)
	if env.Manifest.HasBundle && len(env.BundleBytes) > 0 {
		tmpBDir, _ := os.MkdirTemp("", "gitm-shelf-imp-*")
		defer func() { _ = os.RemoveAll(tmpBDir) }()
		bndPath := filepath.Join(tmpBDir, "in.bundle")
		if wErr := os.WriteFile(bndPath, env.BundleBytes, 0600); wErr != nil {
			return nil, wErr
		}
		if out, vErr := HiddenCmd("git", "-C", safeTarget, "bundle", "verify", bndPath).CombinedOutput(); vErr != nil {
			return nil, fmt.Errorf("untrusted git bundle failed verify: %s (%w)", strings.TrimSpace(string(out)), vErr)
		}

		safeDev := safeProfileFilenameSlug(env.Manifest.DeviceName)
		if safeDev == "" {
			safeDev = "peer"
		}
		shelfRefSpec := fmt.Sprintf("refs/heads/*:%s%s/%s-*", shelfHiddenRefPrefix, safeDev, env.Manifest.SnapshotID[:6])
		fetchCmd := HiddenCmd("git", "-C", safeTarget,
			"-c", "core.symlinks=false",
			"-c", "submodule.recurse=false",
			"-c", "protocol.ext.allow=never",
			"-c", "protocol.file.allow=always",
			"fetch", bndPath, shelfRefSpec,
		)
		if out, fErr := fetchCmd.CombinedOutput(); fErr != nil {
			return nil, fmt.Errorf("safe bundle fetch failed: %s (%w)", strings.TrimSpace(string(out)), fErr)
		}

		// Record main imported ref & checkout cleanly if brand-new repo or preview conflict cleanly
		br := env.Manifest.Branch
		if br == "" {
			br = "main"
		}
		importedRef := fmt.Sprintf("%s%s/%s-%s", shelfHiddenRefPrefix, safeDev, env.Manifest.SnapshotID[:6], br)
		if HiddenCmd("git", "-C", safeTarget, "rev-parse", "--verify", importedRef).Run() == nil {
			res.ImportedRef = importedRef
		} else if refsOut, rErr := HiddenCmd("git", "-C", safeTarget, "for-each-ref", "--count=1", "--format=%(refname)", shelfHiddenRefPrefix).Output(); rErr == nil {
			res.ImportedRef = strings.TrimSpace(string(refsOut))
		}

		if isNewRepo && res.ImportedRef != "" {
			_ = HiddenCmd("git", "-C", safeTarget, "branch", "-f", br, res.ImportedRef).Run()
			_ = HiddenCmd("git", "-C", safeTarget, "checkout", "-q", br).Run()
		} else if !isNewRepo && res.ImportedRef != "" {
			// Check non-destructive merge compatibility before working-tree changes
			if out, mErr := HiddenCmd("git", "-C", safeTarget, "merge-tree", "--write-tree", "HEAD", res.ImportedRef).CombinedOutput(); mErr != nil {
				res.HasConflict = true
				res.ConflictDetail = fmt.Sprintf("Local branch diverged from incoming %s (%s). Incoming history preserved safely at %s.", env.Manifest.DeviceName, strings.TrimSpace(string(out)), res.ImportedRef)
			}
		}
	}

	// Restore working-tree delta ONLY safely (on new repo or explicit apply when no conflicts)
	if len(env.WorktreeTarGz) > 0 && (isNewRepo || (applyWorktree && !res.HasConflict)) {
		count, uErr := unpackSafeTarGz(safeTarget, env.WorktreeTarGz)
		if uErr != nil {
			return nil, uErr
		}
		res.FilesRestored = count
	}

	// Unpack Zero-Knowledge encrypted .env pocket cleanly if present
	if env.EnvPocketArmored != "" {
		rawPocket, hErr := hex.DecodeString(env.EnvPocketArmored)
		if hErr == nil {
			if pocketJSON, pErr := decryptBytesWithAgeSlots(rawPocket, ids, maxEnvFileBytes); pErr == nil {
				var envFiles map[string]string
				if json.Unmarshal(pocketJSON, &envFiles) == nil {
					for name, content := range envFiles {
						safeRel, vErr := ValidateUntrustedArchivePath(name)
						if vErr != nil || strings.Contains(safeRel, "/") {
							continue
						}
						low := strings.ToLower(safeRel)
						if low != ".env" && !strings.HasPrefix(low, ".env.") {
							continue
						}
						dest := filepath.Join(safeTarget, safeRel)
						if _, err := EnsureRegularSafeFile(dest, false); err == nil {
							if writePrivateFileAtomic(dest, []byte(content)) == nil {
								res.EnvRestored++
							}
						}
					}
					_ = ensureGitignoreHasEnvRules(safeTarget)
				}
				zeroByteSlice(pocketJSON)
			}
		}
	}

	// Auto-lock matching GitMultiverse profile/email on the target device cleanly
	if db != nil && (env.Manifest.AccountHint != "" || env.Manifest.AccountEmail != "") {
		accounts, _ := repository.NewAccountRepository(db).FindByUserID(ctx, userID)
		var match *models.Account
		for i := range accounts {
			if env.Manifest.AccountHint != "" && strings.EqualFold(accounts[i].Name, env.Manifest.AccountHint) {
				match = &accounts[i]
				break
			}
			if env.Manifest.AccountEmail != "" && strings.EqualFold(accounts[i].Email, env.Manifest.AccountEmail) {
				match = &accounts[i]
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

func packRegularFilesTarGz(rootDir string, relPaths []string) ([]byte, error) {
	if len(relPaths) == 0 {
		return nil, nil
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, rel := range relPaths {
		absPath := filepath.Join(rootDir, filepath.FromSlash(rel))
		info, lErr := os.Lstat(absPath)
		if lErr != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if info.Size() > maxShelfFileEntryBytes {
			continue
		}
		hdr := &tar.Header{
			Name:    filepath.ToSlash(rel),
			Mode:    0644,
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		f, oErr := os.Open(absPath)
		if oErr != nil {
			return nil, oErr
		}
		_, cErr := io.CopyN(tw, f, info.Size())
		_ = f.Close()
		if cErr != nil {
			return nil, cErr
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unpackSafeTarGz(targetRoot string, tarGz []byte) (int, error) {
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
		if hdr.Size < 0 || hdr.Size > maxShelfFileEntryBytes {
			return restored, fmt.Errorf("tar entry %q exceeds file limit", safeRel)
		}
		totalWritten += hdr.Size
		if totalWritten > maxCompressedArchiveCap {
			return restored, errors.New("tar payload exceeds decompression cap")
		}
		dest := filepath.Join(targetRoot, filepath.FromSlash(safeRel))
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
		if err := writePrivateFileAtomicWithMode(dest, data, 0644); err != nil {
			return restored, err
		}
		restored++
	}
	return restored, nil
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
	if out, err := HiddenCmd("git", "-C", repoRoot, "rev-list", "--max-parents=0", "--all").Output(); err == nil {
		first := strings.TrimSpace(strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")[0])
		if first != "" {
			return first
		}
	}
	norm := strings.ToLower(filepath.Base(repoRoot))
	h := sha256.Sum256([]byte("unborn:" + norm))
	return hex.EncodeToString(h[:])[:16]
}
