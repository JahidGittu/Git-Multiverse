package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/pkg/detection"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ConfigScopeEntry represents a single effective entry in the Git configuration precedence waterfall.
type ConfigScopeEntry struct {
	Key          string `json:"key"`
	Value        string `json:"value"`
	Scope        string `json:"scope"`
	Origin       string `json:"origin"`
	OverriddenBy string `json:"overriddenBy,omitempty"`
}

// RemoteAnalysis summarizes remote protocol, owner/repo, and auth routing health.
type RemoteAnalysis struct {
	Name            string `json:"name"`
	URL             string `json:"url"`
	Protocol        string `json:"protocol"`
	Host            string `json:"host"`
	Owner           string `json:"owner"`
	Repo            string `json:"repo"`
	ExpectedAccount string `json:"expectedAccount,omitempty"`
	ExpectedEmail   string `json:"expectedEmail,omitempty"`
	AuthMechanism   string `json:"authMechanism"`
	ConflictingRule string `json:"conflictingRule,omitempty"`
}

// WrongFolderWarning flags git init run inside an asset/child subfolder rather than parent project.
type WrongFolderWarning struct {
	Detected        bool   `json:"detected"`
	CurrentRepoRoot string `json:"currentRepoRoot,omitempty"`
	SuggestedParent string `json:"suggestedParent,omitempty"`
	Reason          string `json:"reason,omitempty"`
}

// RescueDiagnosis describes a detected issue and provides primary/optional secondary fix actions.
type RescueDiagnosis struct {
	ID                string            `json:"id"`
	Severity          string            `json:"severity"` // critical, warning, info
	Title             string            `json:"title"`
	RootCause         string            `json:"rootCause"`
	Explanation       string            `json:"explanation"`
	FixID             string            `json:"fixId"`
	FixLabel          string            `json:"fixLabel"`
	FixCommand        string            `json:"fixCommand"`
	Params            map[string]string `json:"params,omitempty"`
	SecondaryFixID    string            `json:"secondaryFixId,omitempty"`
	SecondaryFixLabel string            `json:"secondaryFixLabel,omitempty"`
}

// RepoConfigInspection captures the full Precedence Waterfall and Transport Auth Matrix for a repo.
type RepoConfigInspection struct {
	RepoPath              string              `json:"repoPath"`
	IsGitRepo             bool                `json:"isGitRepo"`
	WrongFolder           WrongFolderWarning  `json:"wrongFolder"`
	EffectiveName         string              `json:"effectiveName"`
	EffectiveEmail        string              `json:"effectiveEmail"`
	EffectiveNamespace    string              `json:"effectiveNamespace"`
	EffectiveCredUsername string              `json:"effectiveCredUsername"`
	ActiveAccount         string              `json:"activeAccount"`
	MatchedAccount        string              `json:"matchedAccount"`
	Waterfall             []ConfigScopeEntry  `json:"waterfall"`
	Remotes               []RemoteAnalysis    `json:"remotes"`
	CredentialHelpers     []string            `json:"credentialHelpers"`
	UseHttpPath           bool                `json:"useHttpPath"`
	OSCachedCredentials   []string            `json:"osCachedCredentials"`
	HooksInstalled        bool                `json:"hooksInstalled"`
	GlobalHookInstalled   bool                `json:"globalHookInstalled"`
	Issues                []RescueDiagnosis   `json:"issues"`
}

// RescueFixResult describes actions taken when applying an automated rescue fix.
type RescueFixResult struct {
	FixID             string                `json:"fixId"`
	Success           bool                  `json:"success"`
	Summary           string                `json:"summary"`
	ActionsTaken      []string              `json:"actionsTaken"`
	UpdatedInspection *RepoConfigInspection `json:"updatedInspection,omitempty"`
}

var (
	reDenied403 = regexp.MustCompile(`(?i)Permission to\s+([^\s]+)\s+denied to\s+([^\s\.]+)`)
	reErr403    = regexp.MustCompile(`(?i)(?:error:\s*403|403\s+Forbidden|requested URL returned error:\s*403)`)
)

// InspectRepoConfig runs Git config provenance inspection and transport auth diagnostics.
func InspectRepoConfig(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoPath string) (*RepoConfigInspection, error) {
	if repoPath == "" {
		if wd, err := os.Getwd(); err == nil {
			repoPath = wd
		}
	}
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		absPath = repoPath
	}

	out := &RepoConfigInspection{
		RepoPath:            absPath,
		GlobalHookInstalled: IsGlobalHookInstalled(),
		Waterfall:           []ConfigScopeEntry{},
		Remotes:             []RemoteAnalysis{},
		CredentialHelpers:   []string{},
		OSCachedCredentials: []string{},
		Issues:              []RescueDiagnosis{},
	}

	// Resolve intact Git worktree root cleanly (never admit bare archives, broken stubs, or non-.git folders).
	if root, ok := pkgGit.ResolveGitWorktreeRoot(absPath); ok {
		out.IsGitRepo = true
		out.RepoPath = root
		out.HooksInstalled = IsRepoHookInstalled(out.RepoPath)
	}

	// Load accounts for pattern and identity matching
	var accounts []models.Account
	if db != nil {
		var resolvedUID = userID
		if resolvedUID == uuid.Nil {
			userRepo := repository.NewUserRepository(db)
			if u, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User"); err == nil && u != nil {
				resolvedUID = u.ID
			}
		}
		if resolvedUID != uuid.Nil {
			_ = db.WithContext(ctx).Preload("Patterns").Preload("SSHKey").Where("user_id = ?", resolvedUID).Find(&accounts).Error
		}
	}

	var accountIDs []uuid.UUID
	for _, a := range accounts {
		accountIDs = append(accountIDs, a.ID)
	}
	hasPATMap := HasPATMap(db, ctx, accountIDs)

	// Parse full config waterfall via NUL-delimited `git config --show-origin --show-scope --list -z`
	cfgDir := ""
	if out.IsGitRepo {
		cfgDir = out.RepoPath
	}
	var cfgValues map[string]string
	var sysHasHelper bool
	parsedCfgOK := false
	if rawCfg, err := pkgGit.SafeReadOnly(cfgDir, "config", "--show-origin", "--show-scope", "--list", "-z").Output(); err == nil {
		cfgValues, sysHasHelper = parseConfigWaterfallFull(string(rawCfg), out)
		parsedCfgOK = true
	}

	readCfgCached := func(key string) string {
		if parsedCfgOK {
			if v, exists := cfgValues[strings.ToLower(strings.TrimSpace(key))]; exists {
				return strings.TrimSpace(v)
			}
			return ""
		}
		return readGitConfigValue(cfgDir, key)
	}

	out.EffectiveName = readCfgCached("user.name")
	out.EffectiveEmail = readCfgCached("user.email")
	out.EffectiveNamespace = readCfgCached("credential.namespace")
	out.EffectiveCredUsername = readCfgCached("credential.username")
	out.UseHttpPath = strings.EqualFold(readCfgCached("credential.useHttpPath"), "true")

	// Resolve ActiveAccount cleanly: gitmultiverse.account -> credential.namespace slug -> email match
	acctHint := readCfgCached("gitmultiverse.account")
	nsSlug := strings.TrimSpace(strings.TrimPrefix(out.EffectiveNamespace, "gitmultiverse:"))
	for i := range accounts {
		if acctHint != "" && strings.EqualFold(accounts[i].Name, acctHint) {
			out.ActiveAccount = accounts[i].Name
			break
		}
	}
	if out.ActiveAccount == "" && nsSlug != "" {
		for i := range accounts {
			if strings.EqualFold(accounts[i].Name, nsSlug) || strings.EqualFold(safeProfileFilenameSlug(accounts[i].Name), nsSlug) {
				out.ActiveAccount = accounts[i].Name
				break
			}
		}
	}
	if out.ActiveAccount == "" && out.EffectiveEmail != "" {
		for i := range accounts {
			if strings.EqualFold(accounts[i].Email, out.EffectiveEmail) {
				out.ActiveAccount = accounts[i].Name
				break
			}
		}
	}

	// Detect wrong-folder git init (respecting optional local trust override)
	if out.IsGitRepo && !strings.EqualFold(readCfgCached("gitmultiverse.ignoreWrongFolder"), "true") {
		out.WrongFolder = detectWrongFolderInit(out.RepoPath)
		if out.WrongFolder.Detected {
			out.Issues = append(out.Issues, RescueDiagnosis{
				ID:                "wrong-folder-init",
				Severity:          "warning",
				Title:             ".git is inside subfolder '" + filepath.Base(out.RepoPath) + "/' instead of project root",
				RootCause:         out.WrongFolder.Reason,
				Explanation:       "Parent folder '" + filepath.Base(out.WrongFolder.SuggestedParent) + "/' has project files that won't be tracked.",
				FixID:             "move-repo-up",
				FixLabel:          "Move .git Up to " + filepath.Base(out.WrongFolder.SuggestedParent),
				FixCommand:        fmt.Sprintf("gitm repo move-up --path \"%s\"", out.RepoPath),
				SecondaryFixID:    "ignore-wrong-folder",
				SecondaryFixLabel: "Trust This Folder",
			})
		}
	}

	// Check local override vs global/includeIf
	detectWaterfallOverrides(out, accounts)

	// Probe OS cached credentials (names only, no secret output)
	out.OSCachedCredentials = probeOSCredentialTargets()

	// Analyze remotes + insteadOf rules + transport auth compatibility
	analyzeRemotes(out, accounts, hasPATMap)

	// Detect remote vs active account mismatch cleanly (syncs Explorer warning with Workspace fix card)
	detectRemoteAccountMismatchWithConfig(out, accounts, cfgValues, parsedCfgOK)

	// Check credential helper health for HTTPS push
	if parsedCfgOK {
		detectCredentialHelperRisksWithSystem(out, accounts, hasPATMap, sysHasHelper)
	} else {
		detectCredentialHelperRisks(out, accounts, hasPATMap)
	}

	return out, nil
}

func splitGitConfigKeyValue(keyVal string) (key, val string) {
	if nl := strings.IndexByte(keyVal, '\n'); nl >= 0 {
		return strings.TrimSpace(keyVal[:nl]), keyVal[nl+1:]
	}
	if eq := strings.IndexByte(keyVal, '='); eq >= 0 {
		return strings.TrimSpace(keyVal[:eq]), keyVal[eq+1:]
	}
	return strings.TrimSpace(keyVal), "true"
}

func parseConfigWaterfallFull(raw string, out *RepoConfigInspection) (map[string]string, bool) {
	cfgValues := make(map[string]string)
	sysHasHelper := false
	if raw == "" {
		return cfgValues, false
	}
	profDirSlash := strings.ToLower(filepath.ToSlash(getProfilesDir()))

	type parsedItem struct {
		scope  string
		origin string
		key    string
		val    string
	}
	var rawItems []parsedItem
	includeTargets := make(map[string]bool)

	// Parse git config --show-origin --show-scope --list -z output:
	// Git emits 3 NUL-terminated tokens per entry: <scope>\x00<origin>\x00<key>[\n<val>]\x00.
	// Also keep a defensive fallback if a single NUL record contains tab-separated fields.
	tokens := strings.Split(raw, "\x00")
	for i := 0; i < len(tokens); {
		if tokens[i] == "" {
			i++
			continue
		}
		var scope, origin, keyVal string
		if strings.Contains(tokens[i], "\t") && strings.IndexByte(tokens[i], '\t') < 24 {
			parts := strings.SplitN(tokens[i], "\t", 3)
			i++
			if len(parts) < 3 {
				continue
			}
			scope = strings.TrimSpace(parts[0])
			origin = strings.TrimPrefix(strings.TrimSpace(parts[1]), "file:")
			keyVal = parts[2]
		} else if i+2 < len(tokens) {
			scope = strings.TrimSpace(tokens[i])
			origin = strings.TrimPrefix(strings.TrimSpace(tokens[i+1]), "file:")
			keyVal = tokens[i+2]
			i += 3
		} else {
			break
		}

		key, val := splitGitConfigKeyValue(keyVal)
		lk := strings.ToLower(key)
		cfgValues[lk] = val
		if strings.EqualFold(scope, "system") && lk == "credential.helper" && strings.TrimSpace(val) != "" {
			sysHasHelper = true
		}
		if strings.HasPrefix(lk, "includeif.") && strings.HasSuffix(lk, ".path") && val != "" {
			normInc := strings.ToLower(filepath.ToSlash(filepath.Clean(val)))
			if exp, err := expandHomePath(val); err == nil {
				includeTargets[strings.ToLower(filepath.ToSlash(filepath.Clean(exp)))] = true
			}
			includeTargets[normInc] = true
		}
		rawItems = append(rawItems, parsedItem{scope: scope, origin: origin, key: key, val: val})
	}

	var orderedEntries []ConfigScopeEntry
	for _, item := range rawItems {
		effectiveScope := item.scope
		normOrigin := strings.ToLower(filepath.ToSlash(filepath.Clean(item.origin)))
		if item.scope == "global" && (includeTargets[normOrigin] || (profDirSlash != "" && strings.Contains(normOrigin, profDirSlash)) || strings.Contains(normOrigin, "/gitmultiverse/profiles/")) {
			effectiveScope = "includeIf"
		}

		lowerKey := strings.ToLower(item.key)
		if lowerKey == "user.name" || lowerKey == "user.email" ||
			lowerKey == "credential.username" || lowerKey == "credential.namespace" ||
			lowerKey == "credential.usehttppath" || lowerKey == "credential.helper" ||
			lowerKey == "core.sshcommand" || lowerKey == "user.signingkey" || lowerKey == "gpg.format" ||
			lowerKey == "gitmultiverse.account" || (strings.HasPrefix(lowerKey, "remote.") && (strings.HasSuffix(lowerKey, ".url") || strings.HasSuffix(lowerKey, ".pushurl"))) ||
			strings.HasPrefix(lowerKey, "includeif.") || strings.Contains(lowerKey, ".insteadof") || strings.Contains(lowerKey, ".pushinsteadof") {
			orderedEntries = append(orderedEntries, ConfigScopeEntry{
				Key:    item.key,
				Value:  item.val,
				Scope:  effectiveScope,
				Origin: item.origin,
			})
		}
		if lowerKey == "credential.helper" {
			out.CredentialHelpers = append(out.CredentialHelpers, strings.TrimSpace(item.val))
		}
	}

	// Mark any earlier-precedence entry that gets overridden by the last/winning entry for that single-valued key
	winningIdx := make(map[string]int)
	for idx, e := range orderedEntries {
		lk := strings.ToLower(e.Key)
		isInsteadOf := strings.HasPrefix(lk, "url.") && (strings.HasSuffix(lk, ".insteadof") || strings.HasSuffix(lk, ".pushinsteadof"))
		if lk != "credential.helper" && !strings.HasPrefix(lk, "includeif.") && !isInsteadOf {
			winningIdx[lk] = idx
		}
	}
	for idx := range orderedEntries {
		lk := strings.ToLower(orderedEntries[idx].Key)
		if win, ok := winningIdx[lk]; ok && idx < win {
			orderedEntries[idx].OverriddenBy = fmt.Sprintf("%s (%s)", orderedEntries[win].Scope, orderedEntries[win].Value)
		}
	}

	// Emit highest precedence first (worktree -> local -> includeIf -> global -> system) for intuitive UI inspection
	for i := len(orderedEntries) - 1; i >= 0; i-- {
		out.Waterfall = append(out.Waterfall, orderedEntries[i])
	}
	return cfgValues, sysHasHelper
}

func detectWaterfallOverrides(out *RepoConfigInspection, accounts []models.Account) {
	var localEmail, localName, globalEmail, includeIfEmail string
	for _, e := range out.Waterfall {
		switch strings.ToLower(e.Key) {
		case "user.email":
			switch e.Scope {
			case "local":
				localEmail = e.Value
			case "includeIf":
				includeIfEmail = e.Value
			case "global":
				globalEmail = e.Value
			}
		case "user.name":
			if e.Scope == "local" {
				localName = e.Value
			}
		}
	}

	isPlaceholder := (localName != "" && isPlaceholderName(localName)) || (localEmail != "" && isPlaceholderEmail(localEmail))

	if isPlaceholder {
		fixID := "unset-local-identity"
		fixLabel := "Remove Placeholder"
		var params map[string]string
		if len(accounts) > 0 {
			defAcct := accounts[0].Name
			for _, a := range accounts {
				if a.IsDefault {
					defAcct = a.Name
					break
				}
			}
			_ = defAcct
		}
		out.Issues = append(out.Issues, RescueDiagnosis{
			ID:          "local-placeholder-override",
			Severity:    "critical",
			Title:       fmt.Sprintf("Placeholder '%s <%s>' overrides your real profile", localName, localEmail),
			RootCause:   "Local placeholder git config hides your real profile.",
			Explanation: "Remove placeholder settings so your real Git account takes over.",
			FixID:       fixID,
			FixLabel:    fixLabel,
			FixCommand:  "git config --unset user.name && git config --unset user.email",
			Params:      params,
		})
	} else if localEmail != "" && (includeIfEmail != "" && !strings.EqualFold(localEmail, includeIfEmail)) {
		out.Issues = append(out.Issues, RescueDiagnosis{
			ID:          "local-shadows-includeif",
			Severity:    "warning",
			Title:       fmt.Sprintf("Local email (%s) overrides folder rule (%s)", localEmail, includeIfEmail),
			RootCause:   "Local repo config overrides your folder auto-switch rule.",
			Explanation: "Clear local override so this folder's auto-rule applies automatically.",
			FixID:       "unset-local-identity",
			FixLabel:    "Use Folder Rule",
			FixCommand:  "git config --unset user.name && git config --unset user.email",
		})
	} else if out.EffectiveEmail == "" {
		suggested := ""
		if len(accounts) > 0 {
			suggested = accounts[0].Name
			for _, a := range accounts {
				if a.IsDefault {
					suggested = a.Name
					break
				}
			}
		}
		fixCmd := "gitm use <account>"
		fixLabel := "Select Account"
		var fixParams map[string]string
		if suggested != "" {
			fixCmd = fmt.Sprintf("gitm use %q", suggested)
			fixLabel = "Use '" + suggested + "' here"
			fixParams = map[string]string{"account": suggested}
		}
		out.Issues = append(out.Issues, RescueDiagnosis{
			ID:          "missing-identity",
			Severity:    "warning",
			Title:       "No Git name or email set for this project",
			RootCause:   "Neither local nor global user.email is set.",
			Explanation: "Commits will fail until an account email is configured.",
			FixID:       "bind-account-https",
			FixLabel:    fixLabel,
			FixCommand:  fixCmd,
			Params:      fixParams,
		})
	}
	_ = globalEmail
}

func detectWrongFolderInit(repoRoot string) WrongFolderWarning {
	// Submodules and linked worktrees have a .git file rather than a .git directory — never treat as wrong-folder init.
	if info, err := os.Lstat(filepath.Join(repoRoot, ".git")); err == nil && !info.IsDir() {
		return WrongFolderWarning{}
	}
	base := strings.ToLower(filepath.Base(repoRoot))
	assetDirs := map[string]bool{
		"images": true, "img": true, "assets": true, "css": true, "styles": true,
		"js": true, "scripts": true, "fonts": true, "media": true, "icons": true,
		"static": true, "public": true, "resources": true, "uploads": true, "docs": true,
	}
	if !assetDirs[base] {
		return WrongFolderWarning{}
	}
	if superOut, err := pkgGit.SafeReadOnly(repoRoot, "rev-parse", "--show-superproject-working-tree").Output(); err == nil && strings.TrimSpace(string(superOut)) != "" {
		return WrongFolderWarning{}
	}
	parent := filepath.Dir(repoRoot)
	if parent == "" || parent == repoRoot {
		return WrongFolderWarning{}
	}
	if _, err := ValidateSafeDirectoryPath(parent); err != nil {
		return WrongFolderWarning{}
	}
	// Parent already has .git -> intentional submodule/nested repo? Do not flag.
	if _, err := os.Stat(filepath.Join(parent, ".git")); err == nil {
		return WrongFolderWarning{}
	}

	parentMarkers := []string{"index.html", "package.json", "go.mod", "Cargo.toml", "pyproject.toml", "style.css", "README.md", "Makefile", "pom.xml", "composer.json"}
	parentHasProjectFiles := false
	for _, m := range parentMarkers {
		if _, err := os.Stat(filepath.Join(parent, m)); err == nil {
			parentHasProjectFiles = true
			break
		}
	}
	if !parentHasProjectFiles {
		return WrongFolderWarning{}
	}

	// Self-contained project files directly inside the subfolder indicate an intentional standalone repo.
	for _, ownMarker := range []string{"package.json", "go.mod", "Cargo.toml", "pyproject.toml", "README.md"} {
		if _, err := os.Stat(filepath.Join(repoRoot, ownMarker)); err == nil {
			return WrongFolderWarning{}
		}
	}

	// Intentional remote repo names matching the asset purpose (e.g. site-images.git, cdn-assets) -> do not nag.
	originURL := getPrimaryOrAnyRemoteURL(repoRoot)
	if originURL != "" {
		parsedOrigin := pkgGit.ParseURL(originURL)
		repoLow := strings.ToLower(parsedOrigin.Repo)
		assetStems := map[string]string{
			"images": "image", "img": "img", "assets": "asset", "scripts": "script",
			"icons": "icon", "fonts": "font", "media": "media", "static": "static",
			"public": "public", "resources": "resource", "styles": "style", "css": "css", "js": "js",
		}
		if repoLow != "" && (strings.Contains(repoLow, base) || (assetStems[base] != "" && strings.Contains(repoLow, assetStems[base]))) {
			return WrongFolderWarning{}
		}
	}

	// Inspect commit & remote history cleanly: if already pushed to a remote or >= 2 valid non-placeholder commits exist, respect user intent.
	commitCount := 0
	hasPlaceholderCommit := false
	if revOut, rErr := pkgGit.SafeReadOnly(repoRoot, "rev-list", "--max-count=3", "--format=%ae", "HEAD").Output(); rErr == nil {
		for _, ln := range strings.Split(strings.ReplaceAll(string(revOut), "\r\n", "\n"), "\n") {
			ln = strings.TrimSpace(ln)
			if ln == "" || strings.HasPrefix(ln, "commit ") {
				continue
			}
			commitCount++
			if isPlaceholderEmail(ln) {
				hasPlaceholderCommit = true
			}
		}
	}
	if commitCount > 0 {
		if remOut, rErr := pkgGit.SafeReadOnly(repoRoot, "for-each-ref", "--count=1", "refs/remotes/").Output(); rErr == nil && strings.TrimSpace(string(remOut)) != "" {
			return WrongFolderWarning{}
		}
		if commitCount >= 2 && !hasPlaceholderCommit {
			return WrongFolderWarning{}
		}
	}

	return WrongFolderWarning{
		Detected:        true,
		CurrentRepoRoot: repoRoot,
		SuggestedParent: parent,
		Reason:          fmt.Sprintf("Repository was initialized inside asset folder '%s/', while parent '%s/' contains project files and has no .git.", filepath.Base(repoRoot), filepath.Base(parent)),
	}
}

func analyzeRemotes(out *RepoConfigInspection, accounts []models.Account, hasPAT map[uuid.UUID]bool) {
	if !out.IsGitRepo {
		return
	}
	rawRemotes, err := runGitInDir(out.RepoPath, "remote", "-v")
	if err != nil {
		return
	}

	var allPatterns []models.Pattern
	for _, a := range accounts {
		allPatterns = append(allPatterns, a.Patterns...)
	}
	det := detection.NewDetector(allPatterns, accounts)

	// Extract configured insteadOf rules from waterfall
	type insteadOf struct {
		prefix string
		target string
	}
	var insteadRules []insteadOf
	for _, e := range out.Waterfall {
		lk := strings.ToLower(e.Key)
		if strings.HasPrefix(lk, "url.") && strings.HasSuffix(lk, ".insteadof") && e.Value != "" {
			insteadRules = append(insteadRules, insteadOf{
				prefix: e.Value,
				target: strings.TrimSuffix(strings.TrimPrefix(e.Key, "url."), ".insteadof"),
			})
		}
	}

	seen := make(map[string]bool)
	for _, line := range strings.Split(strings.ReplaceAll(rawRemotes, "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name, rawURL := fields[0], fields[1]
		if seen[name] {
			continue
		}
		seen[name] = true

		parsed := pkgGit.ParseURL(rawURL)
		ra := RemoteAnalysis{
			Name:     name,
			URL:      rawURL,
			Protocol: parsed.Protocol,
			Host:     parsed.Host,
			Owner:    parsed.Owner,
			Repo:     parsed.Repo,
		}

		// Check if an explicit insteadOf rule rewrites this remote URL
		for _, r := range insteadRules {
			if strings.HasPrefix(rawURL, r.prefix) {
				ra.ConflictingRule = fmt.Sprintf("Matched global rewrite: %s -> %s", r.prefix, r.target)
				break
			}
		}

		if res := det.Detect(rawURL); res != nil && res.Account != nil && res.Pattern != nil {
			ra.ExpectedAccount = res.Account.Name
			ra.ExpectedEmail = res.Account.Email
			if out.MatchedAccount == "" {
				out.MatchedAccount = res.Account.Name
			}
		}

		switch ra.Protocol {
		case "ssh":
			if strings.Contains(ra.Host, "-") {
				ra.AuthMechanism = "ssh-identities-only"
			} else {
				ra.AuthMechanism = "ssh-default"
			}
		case "https", "http":
			joinedHelpers := strings.Join(out.CredentialHelpers, ",")
			if strings.Contains(joinedHelpers, "gitm credential") {
				ra.AuthMechanism = "gitm-credential"
			} else if strings.Contains(strings.ToLower(joinedHelpers), "manager") || len(out.OSCachedCredentials) > 0 {
				ra.AuthMechanism = "windows-gcm"
			} else {
				ra.AuthMechanism = "none"
			}
		default:
			ra.AuthMechanism = "unknown"
		}

		out.Remotes = append(out.Remotes, ra)
	}
}

func detectRemoteAccountMismatchWithConfig(out *RepoConfigInspection, accounts []models.Account, cfgValues map[string]string, parsedCfgOK bool) {
	if !out.IsGitRepo || len(accounts) == 0 || isPlaceholderEmail(out.EffectiveEmail) {
		return
	}

	// Check if active email matches a saved account
	var emailOwner *models.Account
	for i := range accounts {
		if strings.EqualFold(accounts[i].Email, out.EffectiveEmail) {
			emailOwner = &accounts[i]
			break
		}
	}

	// Check if remote expects a specific account
	var expectedAcct *models.Account
	var expectedOwnerLabel string
	for _, r := range out.Remotes {
		if r.ExpectedAccount != "" {
			for i := range accounts {
				if strings.EqualFold(accounts[i].Name, r.ExpectedAccount) {
					expectedAcct = &accounts[i]
					expectedOwnerLabel = r.Owner
					if expectedOwnerLabel == "" {
						expectedOwnerLabel = r.Host
					}
					break
				}
			}
			if expectedAcct != nil {
				break
			}
		}
	}

	var ignoreMismatchVal, allowAccountVal string
	if parsedCfgOK {
		ignoreMismatchVal = cfgValues["gitmultiverse.ignoremismatch"]
		allowAccountVal = cfgValues["gitmultiverse.allowaccount"]
	} else {
		ignoreMismatchVal = readGitConfigValue(out.RepoPath, "gitmultiverse.ignoreMismatch")
		allowAccountVal = readGitConfigValue(out.RepoPath, "gitmultiverse.allowAccount")
	}
	if strings.EqualFold(strings.TrimSpace(ignoreMismatchVal), "true") {
		return
	}
	allowAccount := strings.TrimSpace(allowAccountVal)
	if allowAccount != "" && emailOwner != nil && strings.EqualFold(allowAccount, emailOwner.Name) {
		return
	}

	if expectedAcct != nil && (emailOwner == nil || emailOwner.ID != expectedAcct.ID) {
		currentLabel := out.EffectiveEmail
		if emailOwner != nil {
			currentLabel = emailOwner.Name
		}
		out.Issues = append(out.Issues, RescueDiagnosis{
			ID:                "remote-account-mismatch",
			Severity:          "warning",
			Title:             fmt.Sprintf("Wrong account: using %s on a %s repo", currentLabel, expectedAcct.Name),
			RootCause:         fmt.Sprintf("Remote (%s) expects %s, not %s.", expectedOwnerLabel, expectedAcct.Name, currentLabel),
			Explanation:       fmt.Sprintf("Switch this repo to %s <%s> so commits and logins match, or click \"Keep %s\" if this is a collaborator repo.", expectedAcct.Name, expectedAcct.Email, currentLabel),
			FixID:             "bind-account-https",
			FixLabel:          "Switch to " + expectedAcct.Name,
			FixCommand:        fmt.Sprintf("gitm use \"%s\"", expectedAcct.Name),
			Params:            map[string]string{"account": expectedAcct.Name},
			SecondaryFixID:    "allow-repo-mismatch",
			SecondaryFixLabel: "Keep " + currentLabel,
		})
		return
	}

	if emailOwner == nil && len(accounts) > 0 {
		suggested := accounts[0]
		for _, a := range accounts {
			if a.IsDefault {
				suggested = a
				break
			}
		}
		out.Issues = append(out.Issues, RescueDiagnosis{
			ID:                "unknown-active-email",
			Severity:          "warning",
			Title:             fmt.Sprintf("Active email (%s) isn't saved in GitMultiverse", out.EffectiveEmail),
			RootCause:         "Current git user.email doesn't match any saved account.",
			Explanation:       fmt.Sprintf("Use %s <%s> here to manage logins and commit emails for this project.", suggested.Name, suggested.Email),
			FixID:             "bind-account-https",
			FixLabel:          "Use " + suggested.Name,
			FixCommand:        fmt.Sprintf("gitm use \"%s\"", suggested.Name),
			Params:            map[string]string{"account": suggested.Name},
			SecondaryFixID:    "allow-repo-mismatch",
			SecondaryFixLabel: "Keep Email",
		})
	}
}

func detectCredentialHelperRisks(out *RepoConfigInspection, accounts []models.Account, hasPAT map[uuid.UUID]bool) {
	detectCredentialHelperRisksWithSystem(out, accounts, hasPAT, hasSystemCredentialHelper())
}

func detectCredentialHelperRisksWithSystem(out *RepoConfigInspection, accounts []models.Account, hasPAT map[uuid.UUID]bool, sysHasHelper bool) {
	hasHTTPSRemote := false
	hasBypassRisk := false
	bypassOwner := ""
	primaryHTTPSHost := ""
	for _, r := range out.Remotes {
		if r.Protocol == "https" || r.Protocol == "http" {
			hasHTTPSRemote = true
			if primaryHTTPSHost == "" {
				primaryHTTPSHost = r.Host
			}
			if r.ConflictingRule != "" && strings.Contains(r.ConflictingRule, "falling back to cached HTTPS credentials") {
				hasBypassRisk = true
				bypassOwner = r.Owner
			}
		}
	}

	distinctHostLogins := countDistinctHostLogins(accounts, primaryHTTPSHost)
	credIsolated := isCredentialHelperChainIsolatedWithSystem(out.CredentialHelpers, sysHasHelper)
	joinedHelpers := strings.Join(out.CredentialHelpers, ",")
	if hasHTTPSRemote && !credIsolated && (distinctHostLogins > 1 || hasBypassRisk) {
		desc := "Shared Windows/OS login across multiple accounts can unexpectedly block pushes."
		if strings.Contains(joinedHelpers, "gitm credential") {
			desc = "System Git Credential Manager runs before gitm unless an empty credential.helper reset is added."
		} else if bypassOwner != "" {
			desc = fmt.Sprintf("Pushing HTTPS to '%s' currently uses your shared OS login instead of its own saved login.", bypassOwner)
		}
		out.Issues = append(out.Issues, RescueDiagnosis{
			ID:          "multi-account-https-risk",
			Severity:    "warning",
			Title:       "Shared Windows login may block HTTPS push",
			RootCause:   "Git is sharing one saved login across multiple usernames.",
			Explanation: desc,
			FixID:       "enable-gitm-credential",
			FixLabel:    "Turn On Separate Logins",
			FixCommand:  "git config --global --replace-all credential.helper \"!gitm credential\" && git config --global credential.useHttpPath true",
		})
		return
	}

	if hasHTTPSRemote && strings.Contains(joinedHelpers, "gitm credential") && !out.UseHttpPath && distinctHostLogins > 1 {
		out.Issues = append(out.Issues, RescueDiagnosis{
			ID:          "usehttppath-disabled",
			Severity:    "warning",
			Title:       "Per-repo HTTPS login setting is off",
			RootCause:   "Git is sharing one login across all repositories on the same host.",
			Explanation: "Turn on per-repo matching so each project can use its own token on GitHub.",
			FixID:       "enable-gitm-credential",
			FixLabel:    "Fix Setting",
			FixCommand:  "git config --global credential.useHttpPath true",
		})
		return
	}

	// Warn if HTTPS remote uses gitm credential helper but matched/active account lacks both PAT and gh CLI login
	if hasHTTPSRemote && strings.Contains(joinedHelpers, "gitm credential") {
		targetName := out.ActiveAccount
		if targetName == "" {
			targetName = out.MatchedAccount
		}
		primaryRemote := "origin"
		if len(out.Remotes) > 0 && out.Remotes[0].Name != "" {
			primaryRemote = out.Remotes[0].Name
		}
		readiness := ResolveAccountAuthReadiness(accounts, nil, hasPAT)
		for _, a := range accounts {
			if targetName != "" && strings.EqualFold(a.Name, targetName) {
				r := readiness[a.ID]
				if r.HasToken || r.GHCLILinked {
					break
				}
				fixID := "switch-remote-ssh"
				fixLabel := "Switch Remote to SSH"
				if !r.SSHReady && a.SSHKey == nil && a.SSHKeyID == nil {
					fixID = "bind-account-https"
					fixLabel = "Import/Bind Account"
				}
				out.Issues = append(out.Issues, RescueDiagnosis{
					ID:          "missing-pat-for-https",
					Severity:    "warning",
					Title:       fmt.Sprintf("No access token saved for '%s'", a.Name),
					RootCause:   "Separate push logins are on, but no access token is saved for this account.",
					Explanation: "Save an Access Token in Accounts & Rules, or switch this remote to SSH.",
					FixID:       fixID,
					FixLabel:    fixLabel,
					FixCommand:  fmt.Sprintf("gitm account credential set %s  (or switch remote to SSH)", a.Name),
					Params:      map[string]string{"account": a.Name, "remote": primaryRemote},
				})
				return
			}
		}
	}

	// Only report cached OS credential when multiple distinct usernames exist or cached username conflicts with expected owner
	if hasHTTPSRemote && len(out.OSCachedCredentials) > 0 && !strings.Contains(joinedHelpers, "gitm credential") {
		target := out.OSCachedCredentials[0]
		expectedOwner := ""
		if len(out.Remotes) > 0 {
			expectedOwner = out.Remotes[0].Owner
		}
		hasConflict := distinctHostLogins > 1
		if !hasConflict && expectedOwner != "" && strings.Contains(target, "(") && !strings.Contains(strings.ToLower(target), strings.ToLower(expectedOwner)) {
			hasConflict = true
		}
		if hasConflict {
			out.Issues = append(out.Issues, RescueDiagnosis{
				ID:          "os-cached-credential",
				Severity:    "info",
				Title:       "Shared OS login found (" + target + ")",
				RootCause:   "Cached Windows login can override account switches on HTTPS push.",
				Explanation: "Clear this cached login or turn on separate push logins.",
				FixID:       "clear-os-credential",
				FixLabel:    "Clear Cached Login",
				FixCommand:  "cmdkey /delete:" + target,
				Params:      map[string]string{"target": target},
			})
		}
	}
}

func probeOSCredentialTargets() []string {
	if os.Getenv("GITM_SKIP_OS_CRED_SCAN") == "1" {
		return nil
	}
	var targets []string
	switch runtime.GOOS {
	case "windows":
		out, err := HiddenCmd("cmdkey", "/list").Output()
		if err != nil {
			return targets
		}
		for _, line := range strings.Split(string(out), "\n") {
			lower := strings.ToLower(line)
			if strings.Contains(lower, "target:") &&
				(strings.Contains(lower, "github.com") || strings.Contains(lower, "gitlab") || strings.Contains(lower, "bitbucket.org") || strings.Contains(lower, "dev.azure.com") || strings.Contains(lower, "git:https://")) {
				idx := strings.IndexByte(line, ':')
				if idx >= 0 {
					t := strings.TrimSpace(line[idx+1:])
					if eq := strings.Index(strings.ToLower(t), "target="); eq >= 0 {
						t = strings.TrimSpace(t[eq+7:])
					}
					if t != "" && !strings.HasPrefix(strings.ToLower(t), "gh:") {
						targets = append(targets, t)
					}
				}
			}
		}
	case "darwin":
		for _, host := range []string{"github.com", "gitlab.com", "bitbucket.org"} {
			if err := HiddenCmd("security", "find-internet-password", "-s", host).Run(); err == nil {
				targets = append(targets, "keychain:"+host)
			}
		}
	default:
		if home, err := os.UserHomeDir(); err == nil {
			if raw, rErr := os.ReadFile(filepath.Join(home, ".git-credentials")); rErr == nil && strings.TrimSpace(string(raw)) != "" {
				targets = append(targets, "~/.git-credentials")
			}
		}
	}
	return targets
}

// AnalyzeAndDiagnoseError combines live repo inspection with pasted terminal Git error output (403, publickey, typo, etc.).
func AnalyzeAndDiagnoseError(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoPath, errText string) (*RepoConfigInspection, error) {
	insp, err := InspectRepoConfig(db, ctx, userID, repoPath)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(errText)
	if trimmed == "" {
		return insp, nil
	}

	if m := reDenied403.FindStringSubmatch(trimmed); len(m) == 3 {
		deniedRepo, deniedUser := m[1], m[2]
		var targetAccount string
		var targetHasSSH bool

		// Load accounts to recommend the right target account
		if db != nil {
			var accounts []models.Account
			q := db.WithContext(ctx).Preload("SSHKey")
			if userID != uuid.Nil {
				q = q.Where("user_id = ?", userID)
			}
			_ = q.Find(&accounts).Error
			for _, a := range accounts {
				if !strings.EqualFold(a.Username, deniedUser) && !strings.EqualFold(a.Name, deniedUser) {
					targetAccount = a.Name
					targetHasSSH = a.SSHKey != nil
					break
				}
			}
		}

		rootCause := fmt.Sprintf("Git tried pushing to '%s' using an old saved login ('%s') that does not have write access.", deniedRepo, deniedUser)
		fixID := "enable-gitm-credential"
		fixLabel := "Turn on separate push logins"
		fixCmd := "gitm credential isolation + switch account"
		params := map[string]string{"clearCached": "true"}
		if targetAccount != "" {
			params["account"] = targetAccount
			if targetHasSSH {
				fixID = "switch-remote-ssh"
				fixLabel = fmt.Sprintf("Switch remote to SSH for '%s'", targetAccount)
				fixCmd = fmt.Sprintf("gitm switch \"%s\" && rewrite remote to SSH", targetAccount)
			} else {
				fixID = "bind-account-https"
				fixLabel = fmt.Sprintf("Use '%s' here & clear old %s login", targetAccount, deniedUser)
				fixCmd = fmt.Sprintf("gitm switch \"%s\" --scope local", targetAccount)
			}
		}

		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-403-wrong-transport-user",
			Severity:    "critical",
			Title:       fmt.Sprintf("Push blocked: Windows used wrong saved login ('%s')", deniedUser),
			RootCause:   rootCause,
			Explanation: "Changing user.name or user.email only changes who shows on commits — Windows still sends the old saved HTTPS login when pushing. Turn on separate push logins and attach a token or SSH key for the right account.",
			FixID:       fixID,
			FixLabel:    fixLabel,
			FixCommand:  fixCmd,
			Params:      params,
		}}, insp.Issues...)
	} else if reErr403.MatchString(trimmed) {
		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-403-generic",
			Severity:    "critical",
			Title:       "Push blocked — active login lacks write access to this repo",
			RootCause:   "GitHub denied push permission because the saved login or token lacks write access to this repo.",
			Explanation: "Attach this project to an account that has write access and clear old saved Windows logins.",
			FixID:       "enable-gitm-credential",
			FixLabel:    "Turn On Separate Logins & Clear Cache",
			FixCommand:  "gitm switch <authorized-account>",
			Params:      map[string]string{"clearCached": "true"},
		}}, insp.Issues...)
	}

	lowerTrim := strings.ToLower(trimmed)

	if strings.Contains(lowerTrim, "401") ||
		strings.Contains(lowerTrim, "authentication failed") ||
		strings.Contains(lowerTrim, "http basic: access denied") ||
		strings.Contains(lowerTrim, "could not read username") ||
		strings.Contains(lowerTrim, "terminal prompts disabled") ||
		strings.Contains(lowerTrim, "invalid username or password") ||
		strings.Contains(lowerTrim, "logon failed") ||
		strings.Contains(lowerTrim, "bad credentials") {
		exp := "Git server rejected the Access Token or password used for this repository."
		if strings.Contains(lowerTrim, "could not read username") || strings.Contains(lowerTrim, "terminal prompts disabled") {
			exp = "Git could not find a saved login token for this HTTPS remote (and prompts are disabled). Store a PAT for this profile or switch remote to SSH."
		} else if strings.Contains(lowerTrim, "http basic: access denied") || strings.Contains(lowerTrim, "gitlab") {
			exp += " On GitLab (especially with 2FA enabled), HTTPS pushes require a Personal Access Token (read_repository + write_repository) rather than your account password."
		} else {
			exp += " Save a valid token (or link an SSH key) for this account in Accounts & Logins, then apply it to this project."
		}
		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-auth-rejected",
			Severity:    "critical",
			Title:       "Login rejected or missing — HTTPS token required",
			RootCause:   "Git could not authenticate HTTPS push access for this repository.",
			Explanation: exp,
			FixID:       "bind-account-https",
			FixLabel:    "Fix Account & Clear Old Login",
			FixCommand:  "gitm switch <account>",
			Params:      map[string]string{"clearCached": "true"},
		}}, insp.Issues...)
	}

	if strings.Contains(lowerTrim, "repository not found") ||
		strings.Contains(lowerTrim, "the project you were looking for could not be found") ||
		strings.Contains(lowerTrim, "returned error: 404") {
		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-repo-not-found",
			Severity:    "critical",
			Title:       "Repository not accessible — wrong account for private repo or bad URL",
			RootCause:   "Git servers return 'Repository not found' when the saved login cannot access a private repo, or when the URL has a typo.",
			Explanation: "Check the remote URL spelling and make sure this repo uses the account that owns or has access to it.",
			FixID:       "bind-account-https",
			FixLabel:    "Use Authorized Account",
			FixCommand:  "gitm switch <authorized-account>",
			Params:      map[string]string{"clearCached": "true"},
		}}, insp.Issues...)
	}

	if strings.Contains(trimmed, "Author identity unknown") || strings.Contains(trimmed, "Please tell me who you are") {
		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-missing-author",
			Severity:    "critical",
			Title:       "Commit refused — Git author name and email are missing",
			RootCause:   "user.name and user.email are unset in effective Git config.",
			Explanation: "Bind a GitMultiverse profile locally or globally before committing.",
			FixID:       "bind-account-https",
			FixLabel:    "Bind Default Profile",
			FixCommand:  "gitm switch <account>",
		}}, insp.Issues...)
	}

	if strings.Contains(trimmed, "Permission denied (publickey)") {
		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-ssh-publickey",
			Severity:    "critical",
			Title:       "SSH key rejected — wrong or missing SSH key",
			RootCause:   "OpenSSH either found no SSH key or sent the wrong account's SSH key to the server.",
			Explanation: "Set up this account's own SSH key here and make sure the public key is added on GitHub / GitLab.",
			FixID:       "switch-remote-ssh",
			FixLabel:    "Set Up Separate SSH Key",
			FixCommand:  "gitm ssh-key generate && gitm use <account>",
		}}, insp.Issues...)
	}

	isPolicyRejection := strings.Contains(lowerTrim, "gh013") ||
		strings.Contains(lowerTrim, "gh001") ||
		strings.Contains(lowerTrim, "gh006") ||
		strings.Contains(lowerTrim, "protected branch") ||
		strings.Contains(lowerTrim, "not allowed to push code to protected branches") ||
		strings.Contains(lowerTrim, "not allowed to push") ||
		strings.Contains(lowerTrim, "not allowed to upload") ||
		strings.Contains(lowerTrim, "changes must be made through a pull request") ||
		strings.Contains(lowerTrim, "saml enforcement") ||
		strings.Contains(lowerTrim, "saml sso") ||
		strings.Contains(lowerTrim, "protected by organization saml") ||
		strings.Contains(lowerTrim, "create or update workflow")
	if !isPolicyRejection &&
		(strings.Contains(lowerTrim, "non-fast-forward") || strings.Contains(lowerTrim, "fetch first") || strings.Contains(lowerTrim, "[rejected]")) {
		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-non-fast-forward",
			Severity:    "warning",
			Title:       "Remote branch has newer commits — pull changes before pushing",
			RootCause:   "Someone else (or another device) pushed commits to this branch that you do not have locally yet.",
			Explanation: "This is not an account login error. Run 'git pull --rebase' first to integrate remote commits, then push again.",
			FixCommand:  "git pull --rebase && git push",
		}}, insp.Issues...)
	}

	if strings.Contains(lowerTrim, "could not resolve host") || strings.Contains(lowerTrim, "connection timed out") {
		insp.Issues = append([]RescueDiagnosis{{
			ID:          "error-network-unreachable",
			Severity:    "warning",
			Title:       "Server unreachable — network, DNS, or proxy connection failed",
			RootCause:   "Git could not connect to the remote host over your internet connection.",
			Explanation: "Check Wi-Fi, VPN, firewall, or proxy settings and verify the remote host domain name.",
			FixCommand:  "gitm doctor",
		}}, insp.Issues...)
	}

	if extra := DiagnoseExtendedGitErrors(trimmed, lowerTrim); len(extra) > 0 {
		insp.Issues = append(extra, insp.Issues...)
	}

	return insp, nil
}

// ApplyRescueFix applies a specific automated fix and re-inspects the repository.
func ApplyRescueFix(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoPath, fixID string, params map[string]string) (*RescueFixResult, error) {
	if repoPath == "" {
		if wd, err := os.Getwd(); err == nil {
			repoPath = wd
		}
	}
	absPath, _ := filepath.Abs(repoPath)
	res := &RescueFixResult{
		FixID:        fixID,
		ActionsTaken: []string{},
	}

	switch fixID {
	case "unset-local-identity":
		_, _ = runGitCombinedInDir(absPath, "config", "--local", "--unset-all", "user.name")
		_, _ = runGitCombinedInDir(absPath, "config", "--local", "--unset-all", "user.email")
		res.ActionsTaken = append(res.ActionsTaken, "Unset local user.name and user.email overrides in "+absPath)
		res.Summary = "Removed local overrides so global / includeIf rules apply."

	case "enable-gitm-credential":
		if err := fixGitCredentialHelper(); err != nil {
			return nil, err
		}
		res.ActionsTaken = append(res.ActionsTaken, "Reset global credential helper chain and enabled !gitm credential with useHttpPath=true")
		importedCount := 0
		missingPATAccounts := []string{}
		if db != nil {
			var accs []models.Account
			q := db.WithContext(ctx)
			if userID != uuid.Nil {
				q = q.Where("user_id = ?", userID)
			}
			if q.Find(&accs).Error == nil && len(accs) > 0 {
				ids := make([]uuid.UUID, 0, len(accs))
				for _, a := range accs {
					ids = append(ids, a.ID)
				}
				hasPAT := HasPATMap(db, ctx, ids)
				for _, a := range accs {
					if hasPAT[a.ID] {
						continue
					}
					if strings.EqualFold(a.Provider, models.ProviderGitHub) && a.Username != "" {
						if tok, gErr := ImportGHTokenForAccount(a.Username); gErr == nil && tok != "" {
							if StorePAT(db, ctx, a.UserID, a.ID, a.Provider, a.Username, tok, "gh-cli") == nil {
								importedCount++
								continue
							}
						}
					}
					missingPATAccounts = append(missingPATAccounts, a.Name)
				}
			}
		}
		if importedCount > 0 {
			res.ActionsTaken = append(res.ActionsTaken, fmt.Sprintf("Auto-imported %d token(s) from signed-in GitHub CLI (gh)", importedCount))
		}
		if params != nil && params["clearCached"] == "true" {
			clearGitCredentialsForAccount("", "", "", "github.com", "gitlab.com", "bitbucket.org", "dev.azure.com")
			res.ActionsTaken = append(res.ActionsTaken, "Cleared cached global OS Git logins across Git hosts")
		}
		if len(missingPATAccounts) > 0 {
			res.Summary = fmt.Sprintf("Separate push logins turned ON. Add a token (or use SSH) in Accounts for: %s", strings.Join(missingPATAccounts, ", "))
		} else {
			res.Summary = "Enabled separate per-project push logins."
		}

	case "clear-os-credential":
		target := ""
		if params != nil {
			target = params["target"]
		}
		if runtime.GOOS == "windows" && target != "" {
			if out, err := HiddenCmd("cmdkey", "/delete:"+target).CombinedOutput(); err != nil {
				outStr := strings.TrimSpace(string(out))
				if strings.Contains(strings.ToLower(outStr), "not found") {
					res.ActionsTaken = append(res.ActionsTaken, "Windows credential "+target+" was already removed")
				} else {
					return nil, fmt.Errorf("cmdkey delete %s failed: %s (%w)", target, outStr, err)
				}
			} else {
				res.ActionsTaken = append(res.ActionsTaken, "Deleted Windows credential "+target)
			}
		} else {
			clearGitCredentialsForAccount("", "", "github")
			res.ActionsTaken = append(res.ActionsTaken, "Cleared cached OS credentials for GitHub")
		}
		res.Summary = "Cleared cached OS credentials."

	case "bind-account-https":
		accountName := ""
		if params != nil {
			accountName = params["account"]
		}
		if accountName == "" && db != nil {
			var acc models.Account
			if db.WithContext(ctx).Where("user_id = ?", userID).Order("is_default DESC").First(&acc).Error == nil {
				accountName = acc.Name
			}
		}
		if accountName == "" {
			return nil, fmt.Errorf("no account specified and no default account exists")
		}
		swRes, err := SwitchProfile(db, ctx, userID, accountName, ScopeLocal, absPath)
		if err != nil {
			return nil, err
		}
		res.ActionsTaken = append(res.ActionsTaken, fmt.Sprintf("Bound account '%s' locally (user.name/email + credential.namespace)", accountName))
		// Try auto-importing gh token for the bound GitHub account if it has no stored PAT yet.
		hasTokenNow := swRes != nil && swRes.HasStoredToken
		if !hasTokenNow && db != nil {
			var boundAcc models.Account
			if db.WithContext(ctx).Where("user_id = ? AND LOWER(name) = LOWER(?)", userID, accountName).First(&boundAcc).Error == nil &&
				strings.EqualFold(boundAcc.Provider, models.ProviderGitHub) && boundAcc.Username != "" {
				if tok, gErr := ImportGHTokenForAccount(boundAcc.Username); gErr == nil && tok != "" {
					if StorePAT(db, ctx, boundAcc.UserID, boundAcc.ID, boundAcc.Provider, boundAcc.Username, tok, "gh-cli") == nil {
						hasTokenNow = true
						res.ActionsTaken = append(res.ActionsTaken, "Imported active token from GitHub CLI (gh) for "+boundAcc.Username)
					}
				}
			}
		}
		forceHelper := params != nil && params["forceHelper"] == "true"
		if params != nil && params["clearCached"] == "true" {
			var extraHosts []string
			if absPath != "" {
				if rURL := getPrimaryOrAnyRemoteURL(absPath); rURL != "" {
					if parsed := pkgGit.ParseURL(rURL); parsed.Host != "" {
						extraHosts = append(extraHosts, parsed.Host)
					}
				}
			}
			if len(extraHosts) == 0 {
				extraHosts = []string{"github.com", "gitlab.com", "bitbucket.org", "dev.azure.com"}
			}
			clearGitCredentialsForAccount("", "", "", extraHosts...)
			res.ActionsTaken = append(res.ActionsTaken, "Cleared conflicting cached global OS Git logins")
		}
		if (hasTokenNow || forceHelper) && (swRes == nil || !swRes.CredentialHelper) {
			if err := fixGitCredentialHelper(); err == nil {
				res.ActionsTaken = append(res.ActionsTaken, "Enabled !gitm credential + empty reset + useHttpPath=true")
			}
		} else if hasTokenNow && swRes != nil && swRes.CredentialHelper {
			res.ActionsTaken = append(res.ActionsTaken, "Enabled !gitm credential + empty reset + useHttpPath=true")
		}
		if forceHelper && !hasTokenNow {
			res.Summary = fmt.Sprintf("Switched to %s and enabled Separate Logins (add a token in Accounts or use SSH if push prompts).", accountName)
		} else {
			res.Summary = "Bound repo transport & author identity to " + accountName
		}

	case "switch-remote-ssh":
		accountName := ""
		if params != nil {
			accountName = params["account"]
		}
		remoteName := "origin"
		if params != nil && params["remote"] != "" {
			remoteName = params["remote"]
		}
		currentURL := readGitConfigValue(absPath, "remote."+remoteName+".url")
		if currentURL == "" {
			return nil, fmt.Errorf("no remote '%s' configured in %s", remoteName, absPath)
		}
		sshAlias := ""
		if accountName != "" && db != nil {
			var accCheck models.Account
			if db.WithContext(ctx).Preload("SSHKey").Where("user_id = ? AND LOWER(name) = LOWER(?)", userID, accountName).First(&accCheck).Error == nil {
				if accCheck.SSHKey == nil {
					return nil, fmt.Errorf("account '%s' has no SSH key linked yet. Link or create an SSH key in Accounts & Logins first", accCheck.Name)
				}
			}
			if sr, err := SwitchProfile(db, ctx, userID, accountName, ScopeLocal, absPath); err == nil {
				sshAlias = sr.SSHHostAlias
				res.ActionsTaken = append(res.ActionsTaken, "Switched profile to "+accountName)
			}
		}
		if !IsSSHConfigHostAlias(pkgGit.ParseURL(currentURL).Host) && sshAlias == "" {
			return nil, fmt.Errorf("select an account with a valid SSH key before switching remote to SSH")
		}
		newURL, err := RewriteRemoteToSSH(currentURL, sshAlias)
		if err != nil {
			return nil, err
		}
		if out, err := runGitCombinedInDir(absPath, "remote", "set-url", remoteName, newURL); err != nil {
			return nil, fmt.Errorf("failed to update remote URL: %s (%w)", out, err)
		}
		res.ActionsTaken = append(res.ActionsTaken, fmt.Sprintf("Rewrote remote '%s' to %s", remoteName, newURL))
		res.Summary = "Switched push remote to isolated SSH transport."

	case "switch-remote-https":
		accountName := ""
		if params != nil {
			accountName = params["account"]
		}
		remoteName := "origin"
		if params != nil && params["remote"] != "" {
			remoteName = params["remote"]
		}
		currentURL := readGitConfigValue(absPath, "remote."+remoteName+".url")
		if currentURL == "" {
			return nil, fmt.Errorf("no remote '%s' configured in %s", remoteName, absPath)
		}
		providerHost := ""
		if accountName != "" && db != nil {
			var accCheck models.Account
			if db.WithContext(ctx).Where("user_id = ? AND LOWER(name) = LOWER(?)", userID, accountName).First(&accCheck).Error == nil {
				if ih, ok := accCheck.Settings["instanceHost"].(string); ok && strings.TrimSpace(ih) != "" {
					providerHost = strings.TrimSpace(ih)
				}
			}
			if _, sErr := SwitchProfile(db, ctx, userID, accountName, ScopeLocal, absPath); sErr == nil {
				res.ActionsTaken = append(res.ActionsTaken, "Bound account "+accountName+" locally")
			}
		}
		// R14: RewriteRemoteToHTTPS preserves existing remote host (gitlab.com, self-hosted, etc.) and resolves SSH aliases.
		newURL, err := RewriteRemoteToHTTPS(currentURL, providerHost)
		if err != nil {
			return nil, err
		}
		if out, err := runGitCombinedInDir(absPath, "remote", "set-url", remoteName, newURL); err != nil {
			return nil, fmt.Errorf("failed to update remote URL: %s (%w)", out, err)
		}
		_ = fixGitCredentialHelper()
		res.ActionsTaken = append(res.ActionsTaken, fmt.Sprintf("Rewrote remote '%s' to %s", remoteName, newURL))
		res.Summary = "Switched push remote to HTTPS transport."

	case "move-repo-up":
		newRoot, err := MoveRepoRootUp(absPath)
		if err != nil {
			return nil, err
		}
		absPath = newRoot
		res.ActionsTaken = append(res.ActionsTaken, "Moved .git repository root up to "+newRoot)
		res.Summary = "Moved repository root up to " + filepath.Base(newRoot)

	case "install-hook":
		if err := InstallRepoPreCommitHook(absPath); err != nil {
			return nil, err
		}
		res.ActionsTaken = append(res.ActionsTaken, "Installed GitMultiverse pre-commit hook")
		res.Summary = "Installed wrong-email commit blocker for this repo."

	case "allow-repo-mismatch":
		_, _ = runGitCombinedInDir(absPath, "config", "--local", "gitmultiverse.ignoreMismatch", "true")
		activeEmail := readGitConfigValue(absPath, "user.email")
		if activeEmail != "" && db != nil {
			var matched models.Account
			if db.WithContext(ctx).Where("user_id = ? AND LOWER(email) = LOWER(?)", userID, activeEmail).First(&matched).Error == nil {
				_, _ = runGitCombinedInDir(absPath, "config", "--local", "gitmultiverse.allowAccount", matched.Name)
			}
		}
		res.ActionsTaken = append(res.ActionsTaken, "Marked current repository account as intentional (collaborator/org override)")
		res.Summary = "Kept current account for this repository."

	case "ignore-wrong-folder":
		_, _ = runGitCombinedInDir(absPath, "config", "--local", "gitmultiverse.ignoreWrongFolder", "true")
		res.ActionsTaken = append(res.ActionsTaken, "Trusted current repository root folder")
		res.Summary = "Trusted this folder layout (warning dismissed)."

	default:
		handled, extErr := ApplyExtendedRescueFix(db, ctx, userID, absPath, fixID, params, res)
		if !handled {
			return nil, fmt.Errorf("unknown rescue fix ID: %s", fixID)
		}
		if extErr != nil {
			return nil, extErr
		}
	}

	res.Success = true
	if updated, err := InspectRepoConfig(db, ctx, userID, absPath); err == nil {
		res.UpdatedInspection = updated
	}
	return res, nil
}

// UnsetRepoConfig removes a specific key from local or global git config.
func UnsetRepoConfig(repoPath, scope, key string) error {
	if key == "" {
		return fmt.Errorf("config key is required")
	}
	if scope == "global" {
		if out, err := pkgGit.Safe("", "config", "--global", "--unset-all", key).CombinedOutput(); err != nil {
			return fmt.Errorf("unset global %s: %s (%w)", key, strings.TrimSpace(string(out)), err)
		}
		return nil
	}
	if repoPath == "" {
		repoPath = "."
	}
	if out, err := runGitCombinedInDir(repoPath, "config", "--local", "--unset-all", key); err != nil {
		return fmt.Errorf("unset local %s: %s (%w)", key, out, err)
	}
	return nil
}

// MoveRepoRootUp safely relocates <repoPath>/.git into its parent folder without deleting any files.
func MoveRepoRootUp(repoPath string) (string, error) {
	if repoPath == "" {
		return "", fmt.Errorf("repository path is required")
	}
	absPath, err := expandHomePath(repoPath)
	if err != nil {
		return "", err
	}
	srcGit := filepath.Join(absPath, ".git")
	st, err := os.Lstat(srcGit)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("no valid .git directory found inside %s", absPath)
	}
	parent := filepath.Dir(absPath)
	if parent == "" || parent == absPath {
		return "", fmt.Errorf("repository %s is already at filesystem root", absPath)
	}
	safeParent, err := ValidateSafeDirectoryPath(parent)
	if err != nil {
		return "", fmt.Errorf("unsafe destination parent directory: %w", err)
	}
	if super, sErr := pkgGit.SafeReadOnly(safeParent, "rev-parse", "--git-dir").Output(); sErr == nil && strings.TrimSpace(string(super)) != "" {
		return "", fmt.Errorf("parent directory %s is already tracked inside a Git repository", safeParent)
	}
	dstGit := filepath.Join(safeParent, ".git")
	if _, err := os.Lstat(dstGit); err == nil {
		return "", fmt.Errorf("parent directory %s already contains a .git entry", safeParent)
	}
	if err := os.Rename(srcGit, dstGit); err != nil {
		return "", fmt.Errorf("move .git up to %s: %w", safeParent, err)
	}
	return safeParent, nil
}

// ConfigChangeEntry describes a single exact configuration edit shown before applying changes.
type ConfigChangeEntry struct {
	TargetFile string `json:"targetFile"`
	Key        string `json:"key"`
	Before     string `json:"before"`
	After      string `json:"after"`
}

// ConfigPreviewResult holds real Before -> After lines so the UI never mutates configs blindly.
type ConfigPreviewResult struct {
	ActionTitle string              `json:"actionTitle"`
	Summary     string              `json:"summary"`
	Changes     []ConfigChangeEntry `json:"changes"`
	UndoNote    string              `json:"undoNote"`
}

// PreviewConfigMutation inspects current Git/SSH configs and computes exact Before -> After entries.
func PreviewConfigMutation(db *gorm.DB, ctx context.Context, userID uuid.UUID, repoPath, actionKind, accountName, scope string) (*ConfigPreviewResult, error) {
	res := &ConfigPreviewResult{
		UndoNote: "You can inspect or clear keys later under Project Details -> Remotes & Config.",
	}
	var acc models.Account
	hasAcc := false
	if accountName != "" && db != nil {
		if db.WithContext(ctx).Preload("SSHKey").Where("user_id = ? AND LOWER(name) = LOWER(?)", userID, accountName).First(&acc).Error == nil {
			hasAcc = true
		}
	}

	absRepo := ""
	if strings.TrimSpace(repoPath) != "" {
		if exp, err := expandHomePath(repoPath); err == nil {
			absRepo = exp
		} else {
			absRepo = filepath.Clean(repoPath)
		}
	}
	localCfgFile := ".git/config"
	if absRepo != "" {
		localCfgFile = filepath.Join(absRepo, ".git", "config")
	}

	readBeforeLocal := func(key string) string {
		if absRepo == "" {
			return "(not set)"
		}
		if v := readGitConfigValue(absRepo, key); v != "" {
			return v
		}
		return "(inherited / not set)"
	}
	readBeforeGlobal := func(key string) string {
		if out, err := pkgGit.SafeReadOnly("", "config", "--global", key).Output(); err == nil {
			if s := strings.TrimSpace(string(out)); s != "" {
				return s
			}
		}
		return "(not set)"
	}

	switch actionKind {
	case "switch-repo":
		if !hasAcc {
			return nil, fmt.Errorf("select an account first")
		}
		res.ActionTitle = fmt.Sprintf("Apply '%s' to This Project", acc.Name)
		res.Summary = "Writes commit author and isolated credential namespace strictly inside this repository."
		res.Changes = append(res.Changes,
			ConfigChangeEntry{TargetFile: localCfgFile, Key: "user.name", Before: readBeforeLocal("user.name"), After: acc.AuthorName()},
			ConfigChangeEntry{TargetFile: localCfgFile, Key: "user.email", Before: readBeforeLocal("user.email"), After: acc.Email},
			ConfigChangeEntry{TargetFile: localCfgFile, Key: "credential.namespace", Before: readBeforeLocal("credential.namespace"), After: "gitmultiverse:" + safeProfileFilenameSlug(acc.Name)},
			ConfigChangeEntry{TargetFile: localCfgFile, Key: "gitmultiverse.account", Before: readBeforeLocal("gitmultiverse.account"), After: acc.Name},
		)
		if acc.SSHKey != nil {
			res.Changes = append(res.Changes, ConfigChangeEntry{
				TargetFile: localCfgFile,
				Key:        "core.sshCommand",
				Before:     readBeforeLocal("core.sshCommand"),
				After:      "ssh -i ~/.ssh/" + acc.SSHKey.Name + " -o IdentitiesOnly=yes",
			})
		}

	case "switch-folder":
		if !hasAcc {
			return nil, fmt.Errorf("select an account first")
		}
		targetFolder := filepath.Dir(absRepo)
		if targetFolder == "" || targetFolder == "." {
			targetFolder = absRepo
		}
		res.ActionTitle = fmt.Sprintf("Auto-Switch Folder to '%s'", acc.Name)
		res.Summary = "Creates a folder rule so every existing and future Git repo inside the parent folder uses this account."
		res.Changes = append(res.Changes,
			ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "includeIf.gitdir:" + filepath.ToSlash(targetFolder) + "/.path", Before: "(none)", After: "~/.config/gitmultiverse/profiles/" + safeProfileFilenameSlug(acc.Name) + ".gitconfig"},
			ConfigChangeEntry{TargetFile: "Profile File", Key: "user.name / user.email", Before: "(profile)", After: fmt.Sprintf("%s <%s>", acc.AuthorName(), acc.Email)},
		)

	case "switch-global":
		if !hasAcc {
			return nil, fmt.Errorf("select an account first")
		}
		res.ActionTitle = fmt.Sprintf("Set '%s' as Global Fallback Identity", acc.Name)
		res.Summary = "Updates ~/.gitconfig for any repository outside folder rules or local overrides."
		res.Changes = append(res.Changes,
			ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "user.name", Before: readBeforeGlobal("user.name"), After: acc.AuthorName()},
			ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "user.email", Before: readBeforeGlobal("user.email"), After: acc.Email},
			ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "gitmultiverse.account", Before: readBeforeGlobal("gitmultiverse.account"), After: acc.Name},
		)
		res.UndoNote = "Project-local settings and Folder Rules continue to override ~/.gitconfig."

	case "email-guard-repo":
		installing := scope == "on"
		res.ActionTitle = "Toggle Email Guard (This Repo)"
		if installing {
			res.Summary = "Installs a local pre-commit script strictly in this repository to block wrong-email commits."
			res.Changes = append(res.Changes, ConfigChangeEntry{TargetFile: filepath.Join(absRepo, ".git", "hooks", "pre-commit"), Key: "hook", Before: "(not installed)", After: "GitMultiverse Email Guard"})
		} else {
			res.Summary = "Removes the local Email Guard pre-commit hook from this repository only."
			res.Changes = append(res.Changes, ConfigChangeEntry{TargetFile: filepath.Join(absRepo, ".git", "hooks", "pre-commit"), Key: "hook", Before: "GitMultiverse Email Guard", After: "(removed)"})
		}

	case "email-guard-global":
		installing := scope == "on"
		res.ActionTitle = "Toggle Email Guard (Global)"
		afterVal := "(removed)"
		beforeVal := readBeforeGlobal("core.hooksPath")
		if installing {
			res.Summary = "Enables the wrong-email commit blocker globally across repositories via core.hooksPath."
			afterVal = "~/.config/gitmultiverse/hooks"
		} else {
			res.Summary = "Disables the global core.hooksPath Email Guard hook."
		}
		res.Changes = append(res.Changes, ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "core.hooksPath", Before: beforeVal, After: afterVal})

	case "rebind-push-auth":
		acctLabel := accountName
		if hasAcc {
			acctLabel = acc.Name
		}
		res.ActionTitle = "Rebind Push Login & Clear Stale Cache"
		res.Summary = "Sets Git credential helper isolation so GitMultiverse supplies the exact token for this repository."
		res.Changes = append(res.Changes,
			ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "credential.helper", Before: readBeforeGlobal("credential.helper"), After: "!gitm credential (isolated before OS fallback)"},
			ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "credential.useHttpPath", Before: readBeforeGlobal("credential.useHttpPath"), After: "true"},
			ConfigChangeEntry{TargetFile: localCfgFile, Key: "credential.namespace", Before: readBeforeLocal("credential.namespace"), After: "gitmultiverse:" + safeProfileFilenameSlug(acctLabel)},
			ConfigChangeEntry{TargetFile: "OS Credential Store", Key: "cached host credentials", Before: "May hold wrong account", After: "Cleared stale cache for clean push"},
		)

	case "switch-remote-ssh":
		curURL := readBeforeLocal("remote.origin.url")
		alias := ""
		if hasAcc {
			host := providerDefaultHost(acc.Provider)
			if ih, ok := acc.Settings["instanceHost"].(string); ok && strings.TrimSpace(ih) != "" {
				host = strings.TrimSpace(ih)
			}
			alias = fmt.Sprintf("%s-%s", host, safeProfileFilenameSlug(acc.Name))
		}
		newURL, err := RewriteRemoteToSSH(curURL, alias)
		if err != nil {
			return nil, err
		}
		res.ActionTitle = "Switch Origin Remote to SSH"
		res.Summary = "Updates remote.origin.url to push via this account's isolated SSH key alias."
		res.Changes = append(res.Changes, ConfigChangeEntry{TargetFile: localCfgFile, Key: "remote.origin.url", Before: curURL, After: newURL})

	case "switch-remote-https":
		curURL := readBeforeLocal("remote.origin.url")
		pHost := ""
		if hasAcc {
			pHost = providerDefaultHost(acc.Provider)
			if ih, ok := acc.Settings["instanceHost"].(string); ok && strings.TrimSpace(ih) != "" {
				pHost = strings.TrimSpace(ih)
			}
		}
		newURL, err := RewriteRemoteToHTTPS(curURL, pHost)
		if err != nil {
			return nil, err
		}
		res.ActionTitle = "Switch Origin Remote to HTTPS"
		res.Summary = "Updates remote.origin.url to push over HTTPS with per-repo PAT isolation."
		res.Changes = append(res.Changes,
			ConfigChangeEntry{TargetFile: localCfgFile, Key: "remote.origin.url", Before: curURL, After: newURL},
			ConfigChangeEntry{TargetFile: "~/.gitconfig", Key: "credential.helper", Before: readBeforeGlobal("credential.helper"), After: "!gitm credential"},
		)

	default:
		if extPreview, ok := PreviewExtendedConfigMutation(absRepo, localCfgFile, actionKind, readBeforeLocal, readBeforeGlobal); ok {
			return extPreview, nil
		}
		res.ActionTitle = "Preview Git Config Change"
		res.Summary = "Modifies Git configuration cleanly for the selected scope."
	}

	return res, nil
}
