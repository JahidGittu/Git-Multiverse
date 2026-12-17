package services

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/pkg/detection"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrAmbiguousContext       = errors.New("ambiguous repository context")
	ErrUnresolvedContext      = errors.New("unresolved repository context")
	ErrContextAccessDenied    = errors.New("workspace membership is inactive or access denied")
	ErrExternalRepoRestricted = errors.New("external or unassigned repository requires explicit workspace binding")
)

// ContextResolveRequest defines inputs to the unified Stage 1 Context Resolution Engine.
type ContextResolveRequest struct {
	RepoDir             string `json:"repoDir"`
	TargetURL           string `json:"targetUrl,omitempty"`
	ExplicitWorkspace   string `json:"explicitWorkspace,omitempty"`
	ExplicitAccount     string `json:"explicitAccount,omitempty"`
	RequireSensitiveAuth bool  `json:"requireSensitiveAuth,omitempty"`
}

// RepoContextResult captures deterministic repository identity, workspace isolation, and diagnostic hints.
type RepoContextResult struct {
	CanonicalRoot    string            `json:"canonicalRoot"`
	CanonicalKey     string            `json:"canonicalKey"`
	GitCommonDir     string            `json:"gitCommonDir,omitempty"`
	IsGitRepo        bool              `json:"isGitRepo"`
	IsLinkedWorktree bool              `json:"isLinkedWorktree"`
	WorktreeID       string            `json:"worktreeId,omitempty"`
	Workspace        *models.Workspace `json:"workspace,omitempty"`
	WorkspaceRole    string            `json:"workspaceRole,omitempty"`
	WorkspaceSource  string            `json:"workspaceSource,omitempty"` // explicit | repo-binding | workspace-root | personal-default | none
	Account          *models.Account   `json:"account,omitempty"`
	AccountName      string            `json:"accountName,omitempty"`
	AccountEmail     string            `json:"accountEmail,omitempty"`
	AccountSource    string            `json:"accountSource"` // explicit | repo-binding | local-git-config | workspace-root | directory-rule | includeIf-hint | remote-owner-hint | external | unassigned | ambiguous
	IsExternal       bool              `json:"isExternal,omitempty"`
	IsProvisionalHint bool             `json:"isProvisionalHint,omitempty"`
	Ambiguous        bool              `json:"ambiguous,omitempty"`
	AmbiguousReason  string            `json:"ambiguousReason,omitempty"`
	Candidates       []string          `json:"candidates,omitempty"`
	Hints            []string          `json:"hints,omitempty"`
}

// CanonicalizeContextPath resolves ~, symlinks/junctions, and OS case sensitivity into a display path and canonical match key.
func CanonicalizeContextPath(rawPath string) (displayPath, matchKey string) {
	return canonicalizeContextPathWithCase(rawPath, runtime.GOOS == "windows")
}

func canonicalizeContextPathWithCase(rawPath string, caseInsensitive bool) (string, string) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", ""
	}
	if expanded, err := expandHomePath(trimmed); err == nil && expanded != "" {
		trimmed = expanded
	}
	if abs, err := filepath.Abs(trimmed); err == nil && abs != "" {
		trimmed = abs
	}
	resolved := resolveRealPathWithAncestor(filepath.Clean(trimmed))
	clean := filepath.Clean(resolved)
	slashed := filepath.ToSlash(clean)

	// Normalize Windows drive letter & preserve UNC //server/share prefix without trailing slash noise
	isUNC := strings.HasPrefix(slashed, "//")
	if slashed != "/" && (len(slashed) != 3 || slashed[1] != ':' || slashed[2] != '/') {
		slashed = strings.TrimRight(slashed, "/")
	}
	if isUNC && !strings.HasPrefix(slashed, "//") {
		slashed = "//" + strings.TrimLeft(slashed, "/")
	}

	key := slashed
	if caseInsensitive {
		key = strings.ToLower(key)
	}
	return clean, key
}

// PathBoundaryMatchDepth checks whether candidatePath lies inside or equals rootPath strictly on path-segment boundaries.
// Prevents "D:/Work/ABC" from falsely prefix-matching "D:/Work/ABC-Other".
func PathBoundaryMatchDepth(candidatePath, rootPath string) (bool, int) {
	return pathBoundaryMatchDepthWithCase(candidatePath, rootPath, runtime.GOOS == "windows")
}

func pathBoundaryMatchDepthWithCase(candidatePath, rootPath string, caseInsensitive bool) (bool, int) {
	_, candKey := canonicalizeContextPathWithCase(candidatePath, caseInsensitive)
	_, rootKey := canonicalizeContextPathWithCase(rootPath, caseInsensitive)
	if candKey == "" || rootKey == "" {
		return false, 0
	}
	if candKey == rootKey {
		return true, len(rootKey)
	}
	rootTrim := strings.TrimRight(rootKey, "/")
	if rootTrim == "" {
		// Filesystem root "/"
		if strings.HasPrefix(candKey, "/") {
			return true, 1
		}
		return false, 0
	}
	boundary := rootTrim + "/"
	if strings.HasPrefix(candKey, boundary) {
		return true, len(boundary)
	}
	return false, 0
}

// IsWorkspaceMembershipActive verifies that membership is currently ACTIVE and not past ExpiresAt.
func IsWorkspaceMembershipActive(m *models.WorkspaceMembership, now time.Time) bool {
	if m == nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(m.Status), models.MembershipStatusActive) {
		return false
	}
	if m.ExpiresAt != nil && !m.ExpiresAt.After(now) {
		return false
	}
	return true
}

// ResolveRepoContext deterministically resolves workspace, repository identity, and provider account
// across CLI, Desktop Workbench, and Sync Router (ADR-006 / Spec Section 6).
func ResolveRepoContext(ctx context.Context, db *gorm.DB, userID uuid.UUID, req ContextResolveRequest) (*RepoContextResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	targetInput := strings.TrimSpace(req.RepoDir)
	if targetInput == "" {
		targetInput = "."
	}
	targetDisplay, targetKey := CanonicalizeContextPath(targetInput)
	res := &RepoContextResult{
		CanonicalRoot:   targetDisplay,
		CanonicalKey:    targetKey,
		WorkspaceSource: "none",
		AccountSource:   "unassigned",
	}

	if db != nil && userID == uuid.Nil {
		if guest, gErr := repository.NewUserRepository(db).FindGuest(ctx); gErr == nil && guest != nil {
			userID = guest.ID
		}
	}

	// Step 2: Canonical Git repository / linked worktree identity
	if gitInfo, err := pkgGit.ResolveGitDir(targetDisplay); err == nil && gitInfo != nil {
		res.IsGitRepo = true
		canonRoot, canonKey := CanonicalizeContextPath(gitInfo.TopLevel)
		if canonRoot != "" {
			res.CanonicalRoot = canonRoot
			res.CanonicalKey = canonKey
		}
		_, commonKey := CanonicalizeContextPath(gitInfo.CommonDir)
		res.GitCommonDir = commonKey
		res.IsLinkedWorktree = gitInfo.IsLinkedWorktree
		res.WorktreeID = gitInfo.WorktreeID
	}

	var accounts []models.Account
	if db != nil && userID != uuid.Nil {
		accounts, _ = repository.NewAccountRepository(db).FindByUserID(ctx, userID)
	}
	findAcctByIdentifier := func(ident string) *models.Account {
		needle := strings.ToLower(strings.TrimSpace(ident))
		if needle == "" {
			return nil
		}
		needleTrimNS := strings.TrimPrefix(needle, "gitmultiverse:")
		for i := range accounts {
			a := &accounts[i]
			slug := strings.ToLower(safeProfileFilenameSlug(a.Name))
			if strings.EqualFold(a.Name, needle) ||
				slug == needleTrimNS ||
				strings.EqualFold(a.ID.String(), needle) ||
				strings.EqualFold(a.Username, needle) ||
				strings.EqualFold(a.Email, needle) {
				return a
			}
		}
		return nil
	}

	now := time.Now().UTC()
	var explicitWS *models.Workspace
	var explicitWSRole string

	// Step 1A: Explicit Workspace override
	if strings.TrimSpace(req.ExplicitWorkspace) != "" {
		ws, role, err := lookupActiveWorkspaceForUser(ctx, db, userID, req.ExplicitWorkspace, now)
		if err != nil {
			return res, err
		}
		explicitWS = ws
		explicitWSRole = role
		res.Workspace = ws
		res.WorkspaceRole = role
		res.WorkspaceSource = "explicit"
	}

	// Step 1B: Explicit Account override
	var explicitAcct *models.Account
	if strings.TrimSpace(req.ExplicitAccount) != "" {
		explicitAcct = findAcctByIdentifier(req.ExplicitAccount)
		if explicitAcct == nil {
			return res, fmt.Errorf("%w: account %q not found for current user", ErrContextAccessDenied, req.ExplicitAccount)
		}
	}

	// Read strictly local git config values (never confusing global config as explicit repo lock)
	localAcct := ""
	localNS := ""
	localExt := false
	remotes := map[string]string{}
	if res.IsGitRepo {
		localAcct = readLocalOnlyGitConfig(res.CanonicalRoot, "gitmultiverse.account")
		localNS = readLocalOnlyGitConfig(res.CanonicalRoot, "credential.namespace")
		localExt = strings.EqualFold(readLocalOnlyGitConfig(res.CanonicalRoot, "gitmultiverse.external"), "true")
		remotes = readAllGitRemotes(res.CanonicalRoot)
	}
	if strings.TrimSpace(req.TargetURL) != "" {
		remotes["requested"] = strings.TrimSpace(req.TargetURL)
	}

	// Step 3: Registered repository binding in DB + local git binding
	var repoBinding *models.WorkspaceRepoBinding
	var bindingWS *models.Workspace
	var bindingRole string
	if db != nil && userID != uuid.Nil && res.IsGitRepo {
		b, bErr := findWorkspaceRepoBinding(ctx, db, userID, res.CanonicalKey, res.GitCommonDir)
		if bErr == nil && b != nil {
			repoBinding = b
			ws, role, mErr := lookupActiveWorkspaceForUser(ctx, db, userID, b.WorkspaceID.String(), now)
			if mErr != nil {
				return res, mErr
			}
			bindingWS = ws
			bindingRole = role
		}
	}

	if explicitWS != nil && bindingWS != nil && explicitWS.ID != bindingWS.ID {
		res.Ambiguous = true
		res.AccountSource = "ambiguous"
		res.AmbiguousReason = fmt.Sprintf("explicit workspace %q conflicts with repository binding to workspace %q", explicitWS.Slug, bindingWS.Slug)
		res.Candidates = []string{explicitWS.Slug, bindingWS.Slug}
	} else if res.Workspace == nil && bindingWS != nil {
		res.Workspace = bindingWS
		res.WorkspaceRole = bindingRole
		res.WorkspaceSource = "repo-binding"
	}

	var localBoundAcct *models.Account
	if localAcct != "" {
		localBoundAcct = findAcctByIdentifier(localAcct)
	}
	if localBoundAcct == nil && localNS != "" {
		localBoundAcct = findAcctByIdentifier(localNS)
	}

	var dbBoundAcct *models.Account
	if repoBinding != nil && !repoBinding.IsExternal {
		if repoBinding.AccountID != nil {
			dbBoundAcct = findAcctByIdentifier(repoBinding.AccountID.String())
		}
		if dbBoundAcct == nil && repoBinding.AccountName != "" {
			dbBoundAcct = findAcctByIdentifier(repoBinding.AccountName)
		}
	}

	if explicitAcct != nil {
		res.Account = explicitAcct
		res.AccountName = explicitAcct.Name
		res.AccountEmail = explicitAcct.Email
		res.AccountSource = "explicit"
	} else if !res.Ambiguous {
		if (localExt && localBoundAcct == nil) || (repoBinding != nil && repoBinding.IsExternal && localBoundAcct == nil) {
			res.IsExternal = true
			res.AccountSource = "external"
		} else if dbBoundAcct != nil && localBoundAcct != nil && dbBoundAcct.ID != localBoundAcct.ID {
			res.Ambiguous = true
			res.AccountSource = "ambiguous"
			res.AmbiguousReason = fmt.Sprintf("local .git/config binds '%s' while repository binding specifies '%s'", localBoundAcct.Name, dbBoundAcct.Name)
			res.Candidates = []string{localBoundAcct.Name, dbBoundAcct.Name}
		} else if dbBoundAcct != nil {
			res.Account = dbBoundAcct
			res.AccountName = dbBoundAcct.Name
			res.AccountEmail = dbBoundAcct.Email
			res.AccountSource = "repo-binding"
		} else if localBoundAcct != nil {
			res.Account = localBoundAcct
			res.AccountName = localBoundAcct.Name
			res.AccountEmail = localBoundAcct.Email
			res.AccountSource = "local-git-config"
		}
	}

	// Step 4 & 5: Deepest segment-boundary registered workspace root vs path-aware directory rule
	var deepestWS *models.Workspace
	deepestWSRole := ""
	wsDepth := -1
	if db != nil && userID != uuid.Nil {
		matchedList, depth, roleMap, _ := findDeepestActiveWorkspacesForPath(ctx, db, userID, res.CanonicalKey, now)
		if len(matchedList) > 1 {
			names := make([]string, 0, len(matchedList))
			for _, w := range matchedList {
				names = append(names, w.Slug)
			}
			sort.Strings(names)
			if explicitWS == nil && bindingWS == nil {
				res.Ambiguous = true
				res.AccountSource = "ambiguous"
				res.AmbiguousReason = fmt.Sprintf("multiple registered workspace roots match at equal specificity (%s)", strings.Join(names, ", "))
				res.Candidates = names
			}
		} else if len(matchedList) == 1 {
			deepestWS = &matchedList[0]
			deepestWSRole = roleMap[deepestWS.ID]
			wsDepth = depth
			if res.Workspace == nil {
				res.Workspace = deepestWS
				res.WorkspaceRole = deepestWSRole
				res.WorkspaceSource = "workspace-root"
			}
		}
	}

	var matchedRule *DirectoryRule
	ruleDepth := -1
	if rule, rErr := FindMatchingDirectoryRule(res.CanonicalRoot); rErr == nil && rule != nil {
		ruleDisk := resolveDirectoryRuleDiskPath(rule.Directory)
		if ok, d := PathBoundaryMatchDepth(res.CanonicalRoot, ruleDisk); ok {
			matchedRule = rule
			ruleDepth = d
		}
	}

	if !res.Ambiguous && res.Account == nil && !res.IsExternal {
		var wsDefaultAcct *models.Account
		targetWS := res.Workspace
		if targetWS == nil {
			targetWS = deepestWS
		}
		if targetWS != nil {
			if targetWS.DefaultAccountID != nil {
				wsDefaultAcct = findAcctByIdentifier(targetWS.DefaultAccountID.String())
			}
			if wsDefaultAcct == nil && targetWS.DefaultAccountName != "" {
				wsDefaultAcct = findAcctByIdentifier(targetWS.DefaultAccountName)
			}
		}
		var ruleAcct *models.Account
		if matchedRule != nil {
			ruleAcct = findAcctByIdentifier(matchedRule.AccountName)
		}

		// Most specific segment-boundary depth wins cleanly between Directory Rule and Workspace Root.
		if ruleAcct != nil && (ruleDepth >= wsDepth || wsDefaultAcct == nil) {
			res.Account = ruleAcct
			res.AccountName = ruleAcct.Name
			res.AccountEmail = ruleAcct.Email
			res.AccountSource = "directory-rule"
		} else if wsDefaultAcct != nil {
			res.Account = wsDefaultAcct
			res.AccountName = wsDefaultAcct.Name
			res.AccountEmail = wsDefaultAcct.Email
			res.AccountSource = "workspace-root"
		}
	}

	// Step 6: Non-authoritative hints only (Git includeIf and multi-remote URL inspection)
	fast := FastReadRepoIdentity(res.CanonicalRoot)
	if fast != nil && fast.Scope == "includeIf" {
		res.Hints = append(res.Hints, fmt.Sprintf("includeIf matched (%s): %s <%s>", fast.OriginFile, fast.UserName, fast.UserEmail))
		if !res.Ambiguous && res.Account == nil && !res.IsExternal {
			hintAcct := findAcctByIdentifier(fast.Account)
			if hintAcct == nil && fast.UserEmail != "" {
				hintAcct = findAcctByIdentifier(fast.UserEmail)
			}
			if hintAcct != nil {
				res.Account = hintAcct
				res.AccountName = hintAcct.Name
				res.AccountEmail = hintAcct.Email
				res.AccountSource = "includeIf-hint"
				res.IsProvisionalHint = true
			}
		}
	}

	if len(remotes) > 0 && len(accounts) > 0 {
		var allPatterns []models.Pattern
		for _, a := range accounts {
			allPatterns = append(allPatterns, a.Patterns...)
		}
		det := detection.NewDetector(allPatterns, accounts)

		remoteMatchedIDs := make(map[uuid.UUID]*models.Account)
		hasForeignOwner := false
		remoteNames := make([]string, 0, len(remotes))
		for k := range remotes {
			remoteNames = append(remoteNames, k)
		}
		sort.Strings(remoteNames)

		for _, rName := range remoteNames {
			rURL := remotes[rName]
			parsed := pkgGit.ParseURL(rURL)
			var matched *models.Account
			if dRes := det.Detect(rURL); dRes != nil && dRes.Account != nil && dRes.Pattern != nil {
				matched = dRes.Account
			} else if parsed.IsValid && parsed.Owner != "" {
				for i := range accounts {
					if parsed.Provider != "" && accounts[i].Provider != "" && !strings.EqualFold(parsed.Provider, accounts[i].Provider) {
						continue
					}
					if strings.EqualFold(parsed.Owner, accounts[i].Username) || strings.EqualFold(parsed.Owner, accounts[i].Name) {
						matched = &accounts[i]
						break
					}
				}
			}
			if matched != nil {
				remoteMatchedIDs[matched.ID] = matched
				res.Hints = append(res.Hints, fmt.Sprintf("remote %q -> %s (%s)", rName, matched.Name, parsed.Owner))
			} else if parsed.IsValid && parsed.Owner != "" {
				hasForeignOwner = true
				res.Hints = append(res.Hints, fmt.Sprintf("remote %q -> external @%s", rName, parsed.Owner))
			}
		}

		if !res.Ambiguous && res.Account == nil && !res.IsExternal {
			if len(remoteMatchedIDs) > 1 {
				cands := make([]string, 0, len(remoteMatchedIDs))
				for _, a := range remoteMatchedIDs {
					cands = append(cands, a.Name)
				}
				sort.Strings(cands)
				res.Ambiguous = true
				res.AccountSource = "ambiguous"
				res.AmbiguousReason = fmt.Sprintf("multiple remotes map to different accounts (%s)", strings.Join(cands, ", "))
				res.Candidates = cands
			} else if len(remoteMatchedIDs) == 1 {
				for _, a := range remoteMatchedIDs {
					res.Account = a
					res.AccountName = a.Name
					res.AccountEmail = a.Email
					res.AccountSource = "remote-owner-hint"
					res.IsProvisionalHint = true
				}
			} else if hasForeignOwner {
				res.IsExternal = true
				res.AccountSource = "external"
				res.IsProvisionalHint = true
			}
		}
	}

	if res.Workspace == nil && db != nil && userID != uuid.Nil && !res.IsExternal && !res.Ambiguous && !res.IsProvisionalHint && res.Account != nil {
		// Safe read-only personal context label ONLY when account is already explicitly bound and no org workspace claimed it
		if pws, pErr := findPersonalWorkspaceReadOnly(ctx, db, userID); pErr == nil && pws != nil {
			res.Workspace = pws
			res.WorkspaceRole = models.WorkspaceRoleOwner
			res.WorkspaceSource = "personal-default"
		}
	}

	// Step 7: Fail-closed gate for sensitive operations (never silently default to Personal!)
	if req.RequireSensitiveAuth {
		if res.Ambiguous {
			return res, fmt.Errorf("%w: %s", ErrAmbiguousContext, res.AmbiguousReason)
		}
		if res.IsExternal {
			return res, fmt.Errorf("%w (%s)", ErrExternalRepoRestricted, res.CanonicalRoot)
		}
		if res.Account == nil || res.IsProvisionalHint {
			return res, fmt.Errorf("%w: no explicit workspace, directory rule, or repository lock covers %s", ErrUnresolvedContext, res.CanonicalRoot)
		}
	}
	_ = explicitWSRole
	return res, nil
}

func readLocalOnlyGitConfig(repoDir, key string) string {
	out, err := pkgGit.SafeReadOnly(repoDir, "config", "--local", "--get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func readAllGitRemotes(repoDir string) map[string]string {
	out, err := pkgGit.SafeReadOnly(repoDir, "config", "--local", "--get-regexp", `^remote\..*\.url$`).Output()
	if err != nil {
		return map[string]string{}
	}
	res := make(map[string]string)
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, " ", 2)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		if strings.HasPrefix(key, "remote.") && strings.HasSuffix(key, ".url") && val != "" {
			name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
			res[name] = val
		}
	}
	return res
}

func lookupActiveWorkspaceForUser(ctx context.Context, db *gorm.DB, userID uuid.UUID, identifier string, now time.Time) (*models.Workspace, string, error) {
	if db == nil {
		return nil, "", errors.New("database unavailable")
	}
	needle := strings.TrimSpace(identifier)
	if id, pErr := uuid.Parse(needle); pErr == nil {
		var ws models.Workspace
		if err := db.WithContext(ctx).Where("is_active = ? AND id = ?", true, id).First(&ws).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, "", fmt.Errorf("%w: workspace %q not found", ErrContextAccessDenied, identifier)
			}
			return nil, "", err
		}
		var m models.WorkspaceMembership
		if err := db.WithContext(ctx).Where("workspace_id = ? AND user_id = ?", ws.ID, userID).First(&m).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) && ws.OwnerUserID == userID {
				return &ws, models.WorkspaceRoleOwner, nil
			}
			return nil, "", fmt.Errorf("%w: no membership for workspace %q", ErrContextAccessDenied, ws.Slug)
		}
		if !IsWorkspaceMembershipActive(&m, now) {
			return nil, "", fmt.Errorf("%w: membership in workspace %q is %s", ErrContextAccessDenied, ws.Slug, m.Status)
		}
		return &ws, m.Role, nil
	}

	if needle == "" {
		return nil, "", fmt.Errorf("%w: workspace %q not found", ErrContextAccessDenied, identifier)
	}
	var candidates []models.Workspace
	if err := db.WithContext(ctx).
		Where("is_active = ? AND (LOWER(slug) = LOWER(?) OR LOWER(name) = LOWER(?))", true, needle, needle).
		Find(&candidates).Error; err != nil {
		return nil, "", err
	}
	if len(candidates) == 0 {
		return nil, "", fmt.Errorf("%w: workspace %q not found", ErrContextAccessDenied, identifier)
	}

	type activeMatch struct {
		ws   models.Workspace
		role string
	}
	var matches []activeMatch
	var inactiveErr error
	for _, cand := range candidates {
		var m models.WorkspaceMembership
		err := db.WithContext(ctx).Where("workspace_id = ? AND user_id = ?", cand.ID, userID).First(&m).Error
		if err == nil {
			if IsWorkspaceMembershipActive(&m, now) {
				matches = append(matches, activeMatch{ws: cand, role: m.Role})
			} else if inactiveErr == nil {
				inactiveErr = fmt.Errorf("%w: membership in workspace %q is %s", ErrContextAccessDenied, cand.Slug, m.Status)
			}
			continue
		}
		if errors.Is(err, gorm.ErrRecordNotFound) && cand.OwnerUserID == userID {
			matches = append(matches, activeMatch{ws: cand, role: models.WorkspaceRoleOwner})
		}
	}

	if len(matches) == 1 {
		wsCopy := matches[0].ws
		return &wsCopy, matches[0].role, nil
	}
	if len(matches) > 1 {
		return nil, "", fmt.Errorf("%w: ambiguous workspace %q; specify workspace ID", ErrContextAccessDenied, identifier)
	}
	if inactiveErr != nil {
		return nil, "", inactiveErr
	}
	return nil, "", fmt.Errorf("%w: workspace %q not found", ErrContextAccessDenied, identifier)
}

func findWorkspaceRepoBinding(ctx context.Context, db *gorm.DB, userID uuid.UUID, canonicalKey, commonDirKey string) (*models.WorkspaceRepoBinding, error) {
	if db == nil || userID == uuid.Nil || canonicalKey == "" {
		return nil, nil
	}
	var b models.WorkspaceRepoBinding
	err := db.WithContext(ctx).Where("user_id = ? AND repo_canonical_path = ?", userID, canonicalKey).First(&b).Error
	if err == nil {
		return &b, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if commonDirKey != "" {
		err = db.WithContext(ctx).Where("user_id = ? AND git_common_dir = ?", userID, commonDirKey).First(&b).Error
		if err == nil {
			return &b, nil
		}
	}
	return nil, nil
}

func findDeepestActiveWorkspacesForPath(ctx context.Context, db *gorm.DB, userID uuid.UUID, canonicalKey string, now time.Time) ([]models.Workspace, int, map[uuid.UUID]string, error) {
	var all []models.Workspace
	if err := db.WithContext(ctx).Where("is_active = ? AND root_path != ''", true).Find(&all).Error; err != nil {
		return nil, 0, nil, err
	}
	roles := make(map[uuid.UUID]string)
	bestDepth := -1
	var best []models.Workspace
	for _, ws := range all {
		var m models.WorkspaceMembership
		mErr := db.WithContext(ctx).Where("workspace_id = ? AND user_id = ?", ws.ID, userID).First(&m).Error
		if mErr == nil {
			if !IsWorkspaceMembershipActive(&m, now) {
				continue
			}
			roles[ws.ID] = m.Role
		} else if ws.OwnerUserID == userID {
			roles[ws.ID] = models.WorkspaceRoleOwner
		} else {
			continue
		}

		matched, depth := PathBoundaryMatchDepth(canonicalKey, ws.RootPath)
		if !matched {
			continue
		}
		if depth > bestDepth {
			bestDepth = depth
			best = []models.Workspace{ws}
		} else if depth == bestDepth {
			best = append(best, ws)
		}
	}
	return best, bestDepth, roles, nil
}

func findPersonalWorkspaceReadOnly(ctx context.Context, db *gorm.DB, userID uuid.UUID) (*models.Workspace, error) {
	var ws models.Workspace
	err := db.WithContext(ctx).Where("owner_user_id = ? AND is_default_personal = ? AND is_active = ?", userID, true, true).First(&ws).Error
	if err != nil {
		return nil, err
	}
	return &ws, nil
}
