package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	secretContentScanRe = regexp.MustCompile(`(ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|-----BEGIN (?:RSA |OPENSSH |EC )?PRIVATE KEY-----)`)
)

// EnvCompareCell describes the masked status of one variable key inside one .env profile.
type EnvCompareCell struct {
	Profile string `json:"profile"`
	State   string `json:"state"` // present | missing | empty | encrypted
	Digest  string `json:"digest,omitempty"`
}

// EnvCompareRow compares a single environment variable name across all discovered profiles cleanly without plaintext leaks.
type EnvCompareRow struct {
	Key        string           `json:"key"`
	RowStatus  string           `json:"rowStatus"` // same | different | partial | encrypted
	Cells      []EnvCompareCell `json:"cells"`
}

// EnvCompareReport compares keys & hashed values across all .env* files in a repository without exposing secret values.
type EnvCompareReport struct {
	RepoPath string          `json:"repoPath"`
	Profiles []string        `json:"profiles"`
	Rows     []EnvCompareRow `json:"rows"`
}

// CompareRepoEnvironments parses repository .env* files (excluding .sealed) and builds a masked comparison matrix.
func CompareRepoEnvironments(repoDir string) (*EnvCompareReport, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository: %s", repoDir)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	type profKeyInfo struct {
		state  string
		digest string
	}
	profileData := make(map[string]map[string]profKeyInfo)
	var profiles []string
	keySet := make(map[string]bool)

	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		low := strings.ToLower(name)
		if low != ".env" && !strings.HasPrefix(low, ".env.") {
			continue
		}
		if strings.HasSuffix(low, ".sealed") {
			continue
		}
		full := filepath.Join(root, name)
		if _, sErr := EnsureRegularSafeFile(full, true); sErr != nil {
			continue
		}
		raw, rErr := os.ReadFile(full)
		if rErr != nil {
			continue
		}
		parsed, _, pErr := ParseDotEnv(raw)
		if pErr != nil {
			continue
		}
		profiles = append(profiles, name)
		kv := make(map[string]profKeyInfo)
		for _, item := range parsed {
			if item.Kind != "var" || item.Key == "" {
				continue
			}
			keySet[item.Key] = true
			if item.Encrypted {
				kv[item.Key] = profKeyInfo{state: "encrypted"}
			} else if strings.TrimSpace(item.Value) == "" {
				kv[item.Key] = profKeyInfo{state: "empty"}
			} else {
				sum := sha256.Sum256([]byte(item.Value))
				kv[item.Key] = profKeyInfo{state: "present", digest: hex.EncodeToString(sum[:8])}
			}
		}
		profileData[name] = kv
	}

	sort.Slice(profiles, func(i, j int) bool {
		return strings.ToLower(profiles[i]) < strings.ToLower(profiles[j])
	})

	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	rows := make([]EnvCompareRow, 0, len(keys))
	for _, k := range keys {
		cells := make([]EnvCompareCell, len(profiles))
		presentCount := 0
		hasEncrypted := false
		digests := make(map[string]bool)
		for idx, prof := range profiles {
			info, ok := profileData[prof][k]
			if !ok {
				cells[idx] = EnvCompareCell{Profile: prof, State: "missing"}
				continue
			}
			presentCount++
			if info.state == "encrypted" {
				hasEncrypted = true
			}
			if info.digest != "" {
				digests[info.digest] = true
			}
			cells[idx] = EnvCompareCell{Profile: prof, State: info.state, Digest: info.digest}
		}
		status := "same"
		switch {
		case hasEncrypted:
			status = "encrypted"
		case presentCount < len(profiles):
			status = "partial"
		case len(digests) > 1:
			status = "different"
		}
		rows = append(rows, EnvCompareRow{
			Key:       k,
			RowStatus: status,
			Cells:     cells,
		})
	}

	return &EnvCompareReport{
		RepoPath: root,
		Profiles: profiles,
		Rows:     rows,
	}, nil
}

func validatePlainEnvProfileName(fileName string) (string, error) {
	name := strings.TrimSpace(fileName)
	low := strings.ToLower(name)
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", errors.New("invalid environment file name")
	}
	if low != ".env" && !strings.HasPrefix(low, ".env.") {
		return "", errors.New("environment file name must start with .env")
	}
	if strings.HasSuffix(low, ".gitm") || strings.HasSuffix(low, ".sealed") {
		return "", errors.New("cannot edit encrypted vault files as plaintext directly; unlock or lock via Vault actions")
	}
	return name, nil
}

// SaveRepoEnvProfileVar inserts or updates an environment variable inside a local plaintext .env* profile safely.
func SaveRepoEnvProfileVar(repoDir, fileName, key, value string) error {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return fmt.Errorf("not a valid Git repository: %s", repoDir)
	}
	name, err := validatePlainEnvProfileName(fileName)
	if err != nil {
		return err
	}
	cleanKey := strings.TrimSpace(key)
	if !validEnvKeyRe.MatchString(cleanKey) {
		return fmt.Errorf("invalid variable name %q (use letters, digits, and underscores)", cleanKey)
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return errors.New("environment variable values cannot contain raw newlines or null bytes")
	}

	fullPath := filepath.Join(root, name)
	var entries []EnvEntry
	eol := "\n"
	if info, sErr := EnsureRegularSafeFile(fullPath, false); sErr != nil {
		return sErr
	} else if info != nil {
		raw, rErr := os.ReadFile(fullPath)
		if rErr != nil {
			return rErr
		}
		parsed, parsedEOL, pErr := ParseDotEnv(raw)
		if pErr != nil {
			return pErr
		}
		entries = parsed
		if parsedEOL != "" {
			eol = parsedEOL
		}
	}

	updated := false
	for i := range entries {
		if entries[i].Kind == "var" && entries[i].Key == cleanKey {
			entries[i].Value = value
			entries[i].Encrypted = false
			updated = true
			break
		}
	}
	if !updated {
		entries = append(entries, EnvEntry{
			Kind:  "var",
			Key:   cleanKey,
			Value: value,
		})
	}

	out := SerializeDotEnv(entries, eol)
	if wErr := writePrivateFileAtomic(fullPath, []byte(out)); wErr != nil {
		return wErr
	}
	low := strings.ToLower(name)
	if !strings.HasSuffix(low, ".example") && !strings.HasSuffix(low, ".sample") && !strings.HasSuffix(low, ".template") {
		ensureGitignoreHasEnvRules(root)
	}
	return nil
}

// CreateRepoEnvProfile creates a new .env* profile file (refusing to overwrite existing files).
func CreateRepoEnvProfile(repoDir, fileName string, initialVars map[string]string) error {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return fmt.Errorf("not a valid Git repository: %s", repoDir)
	}
	name, err := validatePlainEnvProfileName(fileName)
	if err != nil {
		return err
	}
	fullPath := filepath.Join(root, name)
	if _, sErr := os.Lstat(fullPath); sErr == nil {
		return fmt.Errorf("environment profile %s already exists", name)
	}
	var entries []EnvEntry
	keys := make([]string, 0, len(initialVars))
	for k := range initialVars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		cleanKey := strings.TrimSpace(k)
		if !validEnvKeyRe.MatchString(cleanKey) {
			return fmt.Errorf("invalid initial variable name %q", cleanKey)
		}
		v := initialVars[k]
		if strings.ContainsAny(v, "\r\n\x00") {
			return fmt.Errorf("variable %s contains unsupported newlines", cleanKey)
		}
		entries = append(entries, EnvEntry{Kind: "var", Key: cleanKey, Value: v})
	}
	if wErr := writePrivateFileAtomic(fullPath, []byte(SerializeDotEnv(entries, "\n"))); wErr != nil {
		return wErr
	}
	low := strings.ToLower(name)
	if !strings.HasSuffix(low, ".example") && !strings.HasSuffix(low, ".sample") && !strings.HasSuffix(low, ".template") {
		ensureGitignoreHasEnvRules(root)
	}
	return nil
}

// ConflictHunk describes one 3-way conflict block parsed from standard Git markers.
type ConflictHunk struct {
	Index         int    `json:"index"`
	CurrentLabel  string `json:"currentLabel"`
	IncomingLabel string `json:"incomingLabel"`
	CurrentText   string `json:"currentText"`
	IncomingText  string `json:"incomingText"`
}

// ConflictFileDetail contains parsed conflict blocks plus full raw content for manual editing.
type ConflictFileDetail struct {
	FilePath   string         `json:"filePath"`
	Hunks      []ConflictHunk `json:"hunks"`
	RawContent string         `json:"rawContent"`
}

func resolveRepoContainedPath(repoDir, relPath string) (string, string, string, os.FileInfo, error) {
	root, err := validateWorkingRepo(repoDir)
	if err != nil {
		return "", "", "", nil, err
	}
	cleanRel := filepath.ToSlash(strings.TrimSpace(relPath))
	if cleanRel == "" || strings.HasPrefix(cleanRel, "/") || filepath.IsAbs(relPath) {
		return "", "", "", nil, errors.New("relative repository file path is required")
	}
	target := filepath.Clean(filepath.Join(root, filepath.FromSlash(cleanRel)))
	relBack, rErr := filepath.Rel(root, target)
	if rErr != nil || relBack == "." || strings.HasPrefix(relBack, "..") {
		return "", "", "", nil, errors.New("path escapes repository root")
	}
	info, fErr := EnsureRegularSafeFile(target, true)
	if fErr != nil {
		return "", "", "", nil, fErr
	}
	return root, filepath.ToSlash(relBack), target, info, nil
}

// GetConflictFileDetail inspects a conflicted working-tree file and parses conflict marker hunks cleanly.
func GetConflictFileDetail(repoDir, relPath string) (*ConflictFileDetail, error) {
	_, normRel, target, _, err := resolveRepoContainedPath(repoDir, relPath)
	if err != nil {
		return nil, err
	}
	rawBytes, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	raw := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
	lines := strings.Split(raw, "\n")

	var hunks []ConflictHunk
	state := "normal" // normal | current | base | incoming
	var curLabel, incLabel string
	var curLines, incLines []string

	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "<<<<<<<"):
			state = "current"
			curLabel = strings.TrimSpace(strings.TrimPrefix(line, "<<<<<<<"))
			if curLabel == "" {
				curLabel = "HEAD"
			}
			curLines = nil
			incLines = nil
		case state == "current" && strings.HasPrefix(line, "|||||||"):
			state = "base"
		case (state == "current" || state == "base") && strings.HasPrefix(line, "======="):
			state = "incoming"
		case state == "incoming" && strings.HasPrefix(line, ">>>>>>>"):
			incLabel = strings.TrimSpace(strings.TrimPrefix(line, ">>>>>>>"))
			if incLabel == "" {
				incLabel = "incoming"
			}
			hunks = append(hunks, ConflictHunk{
				Index:         len(hunks),
				CurrentLabel:  curLabel,
				IncomingLabel: incLabel,
				CurrentText:   strings.Join(curLines, "\n"),
				IncomingText:  strings.Join(incLines, "\n"),
			})
			state = "normal"
		case state == "current":
			curLines = append(curLines, line)
		case state == "incoming":
			incLines = append(incLines, line)
		}
	}

	return &ConflictFileDetail{
		FilePath:   normRel,
		Hunks:      hunks,
		RawContent: string(rawBytes),
	}, nil
}

// ResolveConflictFile applies 'current', 'incoming', 'both', or 'manual' resolution and stages the resolved file.
func ResolveConflictFile(repoDir, relPath, strategy, manualContent string) error {
	root, normRel, target, info, err := resolveRepoContainedPath(repoDir, relPath)
	if err != nil {
		return err
	}
	rawBytes, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	eol := "\n"
	if bytes.Contains(rawBytes, []byte("\r\n")) {
		eol = "\r\n"
	}

	var resolved string
	if strategy == "manual" {
		if strings.Contains(manualContent, "<<<<<<<") || strings.Contains(manualContent, ">>>>>>>") {
			return errors.New("manual resolution still contains unresolved conflict markers")
		}
		resolved = manualContent
	} else {
		lines := strings.Split(strings.ReplaceAll(string(rawBytes), "\r\n", "\n"), "\n")
		var out []string
		state := "normal"
		var curLines, incLines []string

		for _, line := range lines {
			switch {
			case strings.HasPrefix(line, "<<<<<<<"):
				state = "current"
				curLines = nil
				incLines = nil
			case state == "current" && strings.HasPrefix(line, "|||||||"):
				state = "base"
			case (state == "current" || state == "base") && strings.HasPrefix(line, "======="):
				state = "incoming"
			case state == "incoming" && strings.HasPrefix(line, ">>>>>>>"):
				switch strategy {
				case "current":
					out = append(out, curLines...)
				case "incoming":
					out = append(out, incLines...)
				case "both":
					out = append(out, curLines...)
					out = append(out, incLines...)
				default:
					return fmt.Errorf("unknown conflict resolution strategy %q", strategy)
				}
				state = "normal"
			case state == "current":
				curLines = append(curLines, line)
			case state == "incoming":
				incLines = append(incLines, line)
			case state == "normal":
				out = append(out, line)
			}
		}
		if state != "normal" {
			return errors.New("file contains malformed or unclosed conflict markers; use manual edit")
		}
		resolved = strings.Join(out, eol)
	}

	perm := info.Mode().Perm()
	if perm == 0 {
		perm = 0644
	}
	if err := writePrivateFileAtomicWithMode(target, []byte(resolved), perm); err != nil {
		return err
	}
	if out, addErr := runGitCombinedInDir(root, "add", "--", normRel); addErr != nil {
		return fmt.Errorf("saved file, but staging resolved path failed: %s", strings.TrimSpace(out))
	}
	return nil
}

// RuleSimulationMatch identifies one file or condition matched during dry-run rule simulation.
type RuleSimulationMatch struct {
	Path     string `json:"path"`
	Severity string `json:"severity"` // block | warn
	Rule     string `json:"rule"`
	Detail   string `json:"detail"`
}

// RuleSimulationReport summarizes what guard & identity rules would flag without altering files or committing.
type RuleSimulationReport struct {
	RepoPath     string                `json:"repoPath"`
	FilesChecked int                   `json:"filesChecked"`
	WouldBlock   int                   `json:"wouldBlock"`
	WouldWarn    int                   `json:"wouldWarn"`
	IdentityOK   bool                  `json:"identityOk"`
	Matches      []RuleSimulationMatch `json:"matches"`
}

// SimulateRepoRules performs a pure read-only dry-run evaluation of repository safety & identity policies.
func SimulateRepoRules(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoDir string) (*RuleSimulationReport, error) {
	root, err := validateWorkingRepo(repoDir)
	if err != nil {
		return nil, err
	}
	rep := &RuleSimulationReport{
		RepoPath:   root,
		IdentityOK: true,
	}

	if insp, iErr := InspectRepoConfig(db, ctx, userID, root); iErr == nil && insp != nil {
		for _, rem := range insp.Remotes {
			if rem.ExpectedEmail != "" && insp.EffectiveEmail != "" && !strings.EqualFold(rem.ExpectedEmail, insp.EffectiveEmail) {
				rep.IdentityOK = false
				rep.WouldBlock++
				rep.Matches = append(rep.Matches, RuleSimulationMatch{
					Path:     ".git/config",
					Severity: "block",
					Rule:     "Commit identity lock (" + rem.Name + ")",
					Detail:   fmt.Sprintf("Effective email <%s> differs from expected <%s>", insp.EffectiveEmail, rem.ExpectedEmail),
				})
				break
			}
		}
		if rep.IdentityOK {
			for _, iss := range insp.Issues {
				if strings.Contains(iss.ID, "email") || strings.Contains(iss.ID, "identity") || strings.Contains(iss.ID, "mismatch") {
					rep.IdentityOK = false
					rep.WouldBlock++
					rep.Matches = append(rep.Matches, RuleSimulationMatch{
						Path:     ".git/config",
						Severity: "block",
						Rule:     iss.Title,
						Detail:   iss.Explanation,
					})
					break
				}
			}
		}
	}

	// Collect changed + untracked + sample tracked files (bounded for snappy response).
	fileSet := make(map[string]bool)
	if wt, wErr := GetRepoWorkingTree(root); wErr == nil && wt != nil {
		for _, f := range wt.Files {
			if f.Path != "" {
				fileSet[f.Path] = true
			}
		}
	}
	if trackedOut, tErr := HiddenCmd("git", "-C", root, "ls-files").Output(); tErr == nil {
		for _, line := range strings.Split(string(trackedOut), "\n") {
			p := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if p == "" {
				continue
			}
			fileSet[p] = true
			if len(fileSet) >= 250 {
				break
			}
		}
	}

	paths := make([]string, 0, len(fileSet))
	for p := range fileSet {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	for _, rel := range paths {
		rep.FilesChecked++
		low := strings.ToLower(rel)
		base := strings.ToLower(filepath.Base(rel))
		full := filepath.Join(root, filepath.FromSlash(rel))

		if base == ".env" || (strings.HasPrefix(base, ".env.") &&
			!strings.HasSuffix(base, ".example") &&
			!strings.HasSuffix(base, ".sample") &&
			!strings.HasSuffix(base, ".template") &&
			!strings.HasSuffix(base, ".gitm") &&
			!strings.HasSuffix(base, ".sealed")) {
			rep.WouldBlock++
			rep.Matches = append(rep.Matches, RuleSimulationMatch{
				Path:     rel,
				Severity: "block",
				Rule:     "Block plaintext .env secret files",
				Detail:   "Unencrypted .env profile detected; encrypt to .env.gitm or ignore via .gitignore.",
			})
			continue
		}

		if strings.HasSuffix(low, ".pem") || strings.HasSuffix(low, ".key") || strings.HasSuffix(low, ".p12") || strings.HasSuffix(low, ".pfx") || strings.HasSuffix(low, ".kdbx") {
			rep.WouldBlock++
			rep.Matches = append(rep.Matches, RuleSimulationMatch{
				Path:     rel,
				Severity: "block",
				Rule:     "Block private key material",
				Detail:   "Key/certificate file matches sensitive material policy.",
			})
			continue
		}

		info, sErr := os.Lstat(full)
		if sErr != nil || info.IsDir() || (info.Mode()&os.ModeSymlink != 0) {
			continue
		}
		if info.Size() > 95*1024*1024 {
			rep.WouldBlock++
			rep.Matches = append(rep.Matches, RuleSimulationMatch{
				Path:     rel,
				Severity: "block",
				Rule:     "GitHub 95 MB limit",
				Detail:   fmt.Sprintf("File is %.1f MB (exceeds safe push limit)", float64(info.Size())/(1024*1024)),
			})
			continue
		}
		if info.Size() > 50*1024*1024 {
			rep.WouldWarn++
			rep.Matches = append(rep.Matches, RuleSimulationMatch{
				Path:     rel,
				Severity: "warn",
				Rule:     "Large file warning",
				Detail:   fmt.Sprintf("File is %.1f MB", float64(info.Size())/(1024*1024)),
			})
			continue
		}
		if info.Size() <= 256*1024 {
			if raw, rErr := os.ReadFile(full); rErr == nil && !bytes.Contains(raw, []byte{0}) {
				if secretContentScanRe.Match(raw) {
					rep.WouldWarn++
					rep.Matches = append(rep.Matches, RuleSimulationMatch{
						Path:     rel,
						Severity: "warn",
						Rule:     "Inline token / key pattern",
						Detail:   "Potential API token or private key header matched content scan.",
					})
				}
			}
		}
	}

	return rep, nil
}

// RepoRemoteInfo describes one Git remote configured inside a repository.
type RepoRemoteInfo struct {
	Name     string `json:"name"`
	FetchURL string `json:"fetchUrl"`
	PushURL  string `json:"pushUrl"`
	Protocol string `json:"protocol"` // ssh | https | local | other
}

// GetRepoRemotes lists configured Git remotes cleanly.
func GetRepoRemotes(repoDir string) ([]RepoRemoteInfo, error) {
	root, err := validateWorkingRepo(repoDir)
	if err != nil {
		return nil, err
	}
	out, err := HiddenCmd("git", "-C", root, "remote", "-v").Output()
	if err != nil {
		return nil, err
	}
	byName := make(map[string]*RepoRemoteInfo)
	var order []string
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name, rawURL := fields[0], fields[1]
		role := ""
		if len(fields) >= 3 {
			role = strings.Trim(fields[2], "()")
		}
		item, ok := byName[name]
		if !ok {
			proto := "other"
			low := strings.ToLower(rawURL)
			switch {
			case strings.HasPrefix(low, "git@") || strings.HasPrefix(low, "ssh://"):
				proto = "ssh"
			case strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://"):
				proto = "https"
			case strings.HasPrefix(low, "/") || strings.Contains(low, ":\\"):
				proto = "local"
			}
			item = &RepoRemoteInfo{Name: name, FetchURL: rawURL, PushURL: rawURL, Protocol: proto}
			byName[name] = item
			order = append(order, name)
		}
		switch role {
		case "fetch":
			item.FetchURL = rawURL
		case "push":
			item.PushURL = rawURL
		}
	}
	sort.Strings(order)
	res := make([]RepoRemoteInfo, 0, len(order))
	for _, n := range order {
		res = append(res, *byName[n])
	}
	return res, nil
}

// CommitGraphNode represents a commit with its parent SHAs & refs for branch-graph rendering.
type CommitGraphNode struct {
	Hash        string   `json:"hash"`
	ShortHash   string   `json:"shortHash"`
	Parents     []string `json:"parents"`
	Refs        []string `json:"refs,omitempty"`
	AuthorName  string   `json:"authorName"`
	AuthorEmail string   `json:"authorEmail"`
	Subject     string   `json:"subject"`
	Date        string   `json:"date"`
	IsPushed    bool     `json:"isPushed"`
}

// ListCommitGraph returns commits ordered topologically with parent SHAs and ref decorations.
func ListCommitGraph(repoDir string, limit int) ([]CommitGraphNode, error) {
	if limit <= 0 {
		limit = 40
	}
	root, err := validateWorkingRepo(repoDir)
	if err != nil {
		return nil, err
	}
	if err := HiddenCmd("git", "-C", root, "rev-parse", "--verify", "HEAD").Run(); err != nil {
		return []CommitGraphNode{}, nil
	}
	logFmt := "--format=%H%x1f%P%x1f%h%x1f%D%x1f%an%x1f%ae%x1f%s%x1f%aI"
	out, err := HiddenCmd("git", "-C", root, "log", "--all", "--topo-order", logFmt, "-n", strconv.Itoa(limit)).Output()
	if err != nil {
		return nil, fmt.Errorf("read commit graph: %w", err)
	}
	pushed := getPushedHashes(root)
	var nodes []CommitGraphNode
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 8)
		if len(parts) < 8 {
			continue
		}
		var parents []string
		if p := strings.TrimSpace(parts[1]); p != "" {
			parents = strings.Fields(p)
		}
		var refs []string
		if d := strings.TrimSpace(parts[3]); d != "" {
			for _, r := range strings.Split(d, ",") {
				if trimmed := strings.TrimSpace(r); trimmed != "" {
					refs = append(refs, trimmed)
				}
			}
		}
		nodes = append(nodes, CommitGraphNode{
			Hash:        parts[0],
			ShortHash:   parts[2],
			Parents:     parents,
			Refs:        refs,
			AuthorName:  parts[4],
			AuthorEmail: parts[5],
			Subject:     parts[6],
			Date:        parts[7],
			IsPushed:    pushed[parts[0]],
		})
	}
	return nodes, nil
}

// RevertRepoCommit safely creates a revert commit undoing hash without rewriting shared history.
func RevertRepoCommit(repoDir, hash string) error {
	root, err := validateWorkingRepo(repoDir)
	if err != nil {
		return err
	}
	resolved, err := resolveReachableCommit(root, hash)
	if err != nil {
		return err
	}
	if err := ensureCleanWorktreeForRewrite(root); err != nil {
		return err
	}
	_ = EnsureUndoSafetyRef(root, "pre-revert")
	out, err := runGitCombinedInDir(root, "revert", "--no-edit", resolved)
	if err != nil {
		return fmt.Errorf("git revert failed: %s", strings.TrimSpace(out))
	}
	return nil
}

// SafeSyncRepoWithStrategy pulls remote changes using either 'rebase' (autostash) or 'merge'.
func SafeSyncRepoWithStrategy(repoDir, strategy string) (*SafeSyncResult, error) {
	if strings.ToLower(strings.TrimSpace(strategy)) != "merge" {
		return SafeSyncRepo(repoDir)
	}
	absPath, err := validateWorkingRepo(repoDir)
	if err != nil {
		return nil, err
	}
	_ = EnsureUndoSafetyRef(absPath, "pre-sync")
	cmd := HiddenCmd("git", "-C", absPath, "pull", "--no-rebase", "--no-edit")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	outBytes, pErr := cmd.CombinedOutput()
	outText := strings.TrimSpace(string(outBytes))
	if pErr != nil {
		low := strings.ToLower(outText)
		if strings.Contains(low, "conflict") || strings.Contains(low, "automatic merge failed") {
			return &SafeSyncResult{
				Success:  false,
				Conflict: true,
				Summary:  "Merge paused due to conflicts. Resolve conflicting files in Changes & Ship -> Conflict Editor.",
			}, nil
		}
		return &SafeSyncResult{Success: false, Summary: outText}, nil
	}
	if outText == "" {
		outText = "Merged upstream changes cleanly."
	}
	return &SafeSyncResult{Success: true, Summary: outText}, nil
}

// DeleteLocalRepositoryDir safely deletes a local Git repository folder ONLY after verifying the path
// is a real Git worktree root, matches confirmName, and is not a system or home root directory.
func DeleteLocalRepositoryDir(repoDir, confirmName string) error {
	clean := filepath.Clean(strings.TrimSpace(repoDir))
	root, ok := pkgGit.ResolveGitWorktreeRoot(clean)
	if !ok {
		return fmt.Errorf("target is not a valid Git repository: %s", repoDir)
	}
	if !strings.EqualFold(filepath.Clean(root), clean) {
		return errors.New("path must match the exact Git repository root directory")
	}
	base := filepath.Base(clean)
	if base == "" || base == "." || base == string(filepath.Separator) || strings.HasSuffix(base, ":") {
		return errors.New("refusing to delete protected root directory")
	}
	if home, err := os.UserHomeDir(); err == nil && strings.EqualFold(filepath.Clean(home), clean) {
		return errors.New("refusing to delete user home directory")
	}
	if strings.TrimSpace(confirmName) != base {
		return fmt.Errorf("confirmation folder name mismatch: expected %q", base)
	}
	return os.RemoveAll(clean)
}

// HashSessionPasscode hashes a session lock passcode using a random 16-byte salt (hex(salt):hex(sha256)).
func HashSessionPasscode(passcode string) (string, error) {
	if len(strings.TrimSpace(passcode)) < 4 {
		return "", errors.New("session lock passcode must be at least 4 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write(salt)
	h.Write([]byte(passcode))
	return hex.EncodeToString(salt) + ":" + hex.EncodeToString(h.Sum(nil)), nil
}

// VerifySessionPasscode compares a candidate passcode against a stored salted SHA-256 hash in constant time.
func VerifySessionPasscode(stored, candidate string) bool {
	parts := strings.SplitN(stored, ":", 2)
	if len(parts) != 2 {
		return false
	}
	salt, err := hex.DecodeString(parts[0])
	wantSum, err2 := hex.DecodeString(parts[1])
	if err != nil || err2 != nil || len(salt) == 0 || len(wantSum) == 0 {
		return false
	}
	h := sha256.New()
	h.Write(salt)
	h.Write([]byte(candidate))
	gotSum := h.Sum(nil)
	return subtle.ConstantTimeCompare(wantSum, gotSum) == 1
}
