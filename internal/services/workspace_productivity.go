package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ActivityEventItem presents one redacted non-secret governance or sync event for UI & CLI insights.
type ActivityEventItem struct {
	ID         string    `json:"id"`
	Category   string    `json:"category"` // audit | transfer | lease
	Action     string    `json:"action"`
	Summary    string    `json:"summary"`
	Status     string    `json:"status"`
	OccurredAt time.Time `json:"occurredAt"`
}

// WorkspaceActivitySummary aggregates supporting operational visibility for a Workspace
// without exposing plaintext secrets, private keys, or credentials (Spec Sec. 14 Stage 7).
type WorkspaceActivitySummary struct {
	WorkspaceID           string              `json:"workspaceId"`
	WorkspaceSlug         string              `json:"workspaceSlug"`
	TotalAuditEvents      int                 `json:"totalAuditEvents"`
	TransferTotal         int                 `json:"transferTotal"`
	TransferCompleted     int                 `json:"transferCompleted"`
	TransferConflicted    int                 `json:"transferConflicted"`
	TransferBlocked       int                 `json:"transferBlocked"`
	ActiveLeases          int                 `json:"activeLeases"`
	PendingRequests       int                 `json:"pendingRequests"`
	TrackedVaults         int                 `json:"trackedVaults"`
	VaultsNeedingRotation int                 `json:"vaultsNeedingRotation"`
	ManifestValid         bool                `json:"manifestValid"`
	ManifestSequence      uint64              `json:"manifestSequence,omitempty"`
	RecentEvents          []ActivityEventItem `json:"recentEvents"`
	GeneratedAt           time.Time           `json:"generatedAt"`
}

// CleanableArtifact describes a stale temporary handoff bundle or resolved conflict sidecar
// eligible for safe cleanup without touching source files, git history, or .env secrets.
type CleanableArtifact struct {
	Kind      string    `json:"kind"` // conflict-sidecar | shelf-bundle
	Path      string    `json:"path"`
	RepoDir   string    `json:"repoDir"`
	SizeBytes int64     `json:"sizeBytes"`
	AgeHours  float64   `json:"ageHours"`
	Reason    string    `json:"reason"`
	ModTime   time.Time `json:"modTime"`
}

// WorkspaceCleanPreview summarizes reclaimable local artifacts prior to destructive confirmation.
type WorkspaceCleanPreview struct {
	WorkspaceID       string              `json:"workspaceId"`
	WorkspaceSlug     string              `json:"workspaceSlug"`
	RepoCount         int                 `json:"repoCount"`
	TotalBytes        int64               `json:"totalBytes"`
	ArtifactCount     int                 `json:"artifactCount"`
	MinAgeHours       int                 `json:"minAgeHours"`
	CleanableItems    []CleanableArtifact `json:"cleanableItems"`
	CheckpointCount   int                 `json:"checkpointCount"`
	Advisory          string              `json:"advisory"`
}

// WorkspaceCleanResult reports deleted vs skipped artifacts after explicit ExecuteWorkspaceCleanup confirmation.
type WorkspaceCleanResult struct {
	WorkspaceSlug string   `json:"workspaceSlug"`
	RemovedPaths  []string `json:"removedPaths"`
	BytesReclaimed int64   `json:"bytesReclaimed"`
	RemovedCount  int      `json:"removedCount"`
}

// ProjectHealthItem reports security, identity, vault protection, and hygiene state for one repository.
type ProjectHealthItem struct {
	RepoDir           string   `json:"repoDir"`
	RepoName          string   `json:"repoName"`
	AccountName       string   `json:"accountName,omitempty"`
	WorkspaceMatched  bool     `json:"workspaceMatched"`
	AmbiguousContext  bool     `json:"ambiguousContext"`
	HealthScore       int      `json:"healthScore"`
	Status            string   `json:"status"` // healthy | warning | attention
	EnvVaultMode      string   `json:"envVaultMode,omitempty"`
	HasPlaintextEnv   bool     `json:"hasPlaintextEnv"`
	PlaintextIgnored  bool     `json:"plaintextIgnored"`
	RotationNeeded    bool     `json:"rotationNeeded"`
	ConflictSidecars  int      `json:"conflictSidecars"`
	LeftoverShelfCount int     `json:"leftoverShelfCount"`
	CheckpointCount   int      `json:"checkpointCount"`
	Issues            []string `json:"issues"`
	Recommendations   []string `json:"recommendations"`
}

// WorkspaceProjectHealthReport summarizes repository hygiene and recommendations across a Workspace.
type WorkspaceProjectHealthReport struct {
	WorkspaceID      string              `json:"workspaceId"`
	WorkspaceSlug    string              `json:"workspaceSlug"`
	AverageScore     int                 `json:"averageScore"`
	HealthyCount     int                 `json:"healthyCount"`
	WarningCount     int                 `json:"warningCount"`
	AttentionCount   int                 `json:"attentionCount"`
	ManifestValid    bool                `json:"manifestValid"`
	ManifestNotice   string              `json:"manifestNotice,omitempty"`
	Projects         []ProjectHealthItem `json:"projects"`
	GeneratedAt      time.Time           `json:"generatedAt"`
}

func redactInsightText(raw string) string {
	return sanitizeBundleText(strings.TrimSpace(raw))
}

// GetWorkspaceActivityInsights computes non-secret audit, transfer, lease, and manifest activity for a Workspace.
func GetWorkspaceActivityInsights(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string, limit int) (*WorkspaceActivitySummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	now := time.Now().UTC()
	out := &WorkspaceActivitySummary{
		WorkspaceID:   ws.ID.String(),
		WorkspaceSlug: ws.Slug,
		GeneratedAt:   now,
	}

	var events []ActivityEventItem

	// 1. Scoped audit events (matched by resource_id or user_id without exposing secret values)
	var auditRows []models.AuditLog
	if err := db.WithContext(ctx).
		Where("resource_id = ?", ws.ID).
		Order("created_at DESC").
		Limit(limit).
		Find(&auditRows).Error; err == nil {
		out.TotalAuditEvents = len(auditRows)
		for _, a := range auditRows {
			summary := a.Action
			if len(a.NewValue) > 0 {
				keys := make([]string, 0, len(a.NewValue))
				for k := range a.NewValue {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				parts := make([]string, 0, len(keys))
				for _, k := range keys {
					// Never reflect credential/token/secret-named keys even if an external caller logged them.
					lk := strings.ToLower(k)
					if strings.Contains(lk, "secret") || strings.Contains(lk, "token") || strings.Contains(lk, "password") || strings.Contains(lk, "key") && !strings.Contains(lk, "epoch") && !strings.Contains(lk, "keyid") {
						parts = append(parts, k+"=[REDACTED]")
					} else {
						parts = append(parts, fmt.Sprintf("%s=%v", k, a.NewValue[k]))
					}
				}
				if len(parts) > 0 {
					summary = fmt.Sprintf("%s (%s)", a.Action, strings.Join(parts, ", "))
				}
			}
			events = append(events, ActivityEventItem{
				ID:         a.ID.String(),
				Category:   "audit",
				Action:     a.Action,
				Summary:    redactInsightText(summary),
				Status:     a.Status,
				OccurredAt: a.CreatedAt,
			})
		}
	}

	// 2. Sync transfer sessions
	var txRows []models.SyncTransferSession
	if err := db.WithContext(ctx).
		Where("workspace_id = ?", ws.ID).
		Order("created_at DESC").
		Limit(100).
		Find(&txRows).Error; err == nil {
		out.TransferTotal = len(txRows)
		for i, tx := range txRows {
			switch tx.Status {
			case models.TransferStatusCompleted:
				out.TransferCompleted++
			case models.TransferStatusConflicted:
				out.TransferConflicted++
			case models.TransferStatusBlocked:
				out.TransferBlocked++
			}
			if i < limit {
				events = append(events, ActivityEventItem{
					ID:         tx.TransferID,
					Category:   "transfer",
					Action:     fmt.Sprintf("%s.%s", tx.Direction, tx.DestinationRoute),
					Summary:    redactInsightText(fmt.Sprintf("%s snapshot %s (%d/%d B)", tx.Direction, tx.SnapshotID, tx.ConfirmedBytes, tx.TotalBytes)),
					Status:     tx.Status,
					OccurredAt: tx.CreatedAt,
				})
			}
		}
	}

	// 3. Vaults & rotation queue
	var vaults []models.WorkspaceVaultRecord
	if err := db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&vaults).Error; err == nil {
		out.TrackedVaults = len(vaults)
		for _, v := range vaults {
			if v.OffboardingRotateNeeded {
				out.VaultsNeedingRotation++
			}
		}
	}

	// 4. Break-glass requests & leases
	var pendingReqs int64
	_ = db.WithContext(ctx).Model(&models.VaultAccessRequest{}).
		Where("workspace_id = ? AND status = ?", ws.ID, models.AccessReqPending).
		Count(&pendingReqs).Error
	out.PendingRequests = int(pendingReqs)

	var leases []models.VaultAccessLease
	if err := db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Order("created_at DESC").Limit(50).Find(&leases).Error; err == nil {
		for _, l := range leases {
			if l.Status == models.AccessLeaseActive && l.ExpiresAt.After(now) {
				out.ActiveLeases++
			}
			if len(events) < limit*2 {
				events = append(events, ActivityEventItem{
					ID:         l.ID.String(),
					Category:   "lease",
					Action:     "vault.lease." + l.Permission,
					Summary:    redactInsightText(fmt.Sprintf("%s (%s) expires %s", l.Permission, l.EnvironmentTier, l.ExpiresAt.Format("2006-01-02 15:04Z"))),
					Status:     l.Status,
					OccurredAt: l.CreatedAt,
				})
			}
		}
	}

	// 5. Latest signed manifest verification
	var latest models.SignedManifestRecord
	if db.WithContext(ctx).Where("workspace_id = ? AND is_trusted = ?", ws.ID, true).Order("sequence DESC").First(&latest).Error == nil {
		out.ManifestSequence = latest.Sequence
		var env SignedWorkspaceManifest
		if json.Unmarshal([]byte(latest.ManifestJSON), &env) == nil {
			if _, vErr := VerifySignedWorkspaceManifest(&env, nil, now); vErr == nil {
				out.ManifestValid = true
			}
		}
	}

	sort.Slice(events, func(i, j int) bool {
		return events[i].OccurredAt.After(events[j].OccurredAt)
	})
	if len(events) > limit {
		events = events[:limit]
	}
	out.RecentEvents = events
	return out, nil
}

func collectWorkspaceRepoDirs(ctx context.Context, db *gorm.DB, ws *models.Workspace, extraRepos []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0)
	addCandidate := func(p string) {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return
		}
		root, ok := pkgGit.ResolveGitWorktreeRoot(trimmed)
		if !ok {
			return
		}
		canon, key := CanonicalizeContextPath(root)
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, canon)
		}
	}

	if db != nil && ws != nil {
		var bindings []models.WorkspaceRepoBinding
		_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&bindings).Error
		for _, b := range bindings {
			addCandidate(filepath.FromSlash(b.RepoCanonicalPath))
		}
		var vaults []models.WorkspaceVaultRecord
		_ = db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&vaults).Error
		for _, v := range vaults {
			addCandidate(filepath.FromSlash(v.RepoCanonicalPath))
		}
	}
	if ws != nil && strings.TrimSpace(ws.RootPath) != "" {
		if roots := collectGitRepoPaths(ctx, []string{ws.RootPath}, 4, 250); len(roots) > 0 {
			for _, r := range roots {
				addCandidate(r)
			}
		}
	}
	for _, er := range extraRepos {
		addCandidate(er)
	}
	sort.Strings(out)
	return out
}

func listRepoCleanableArtifacts(repoDir string, minAgeHours int, now time.Time) (items []CleanableArtifact, conflictCount int, shelfCount int) {
	// 1. Resolved conflict sidecars under <repo>/.gitmultiverse/conflicts/<snap>/
	conflictsRoot := filepath.Join(repoDir, ".gitmultiverse", "conflicts")
	if info, err := os.Lstat(conflictsRoot); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 && !pkgGit.IsSymlinkOrJunction(conflictsRoot) {
		if ents, rErr := os.ReadDir(conflictsRoot); rErr == nil {
			for _, e := range ents {
				sidecar := filepath.Join(conflictsRoot, e.Name())
				sInfo, lErr := os.Lstat(sidecar)
				if lErr != nil || !sInfo.IsDir() || sInfo.Mode()&os.ModeSymlink != 0 || pkgGit.IsSymlinkOrJunction(sidecar) {
					continue
				}
				conflictCount++
				ageH := now.Sub(sInfo.ModTime()).Hours()
				if minAgeHours > 0 && ageH < float64(minAgeHours) {
					continue
				}
				var dirSize int64
				_ = filepath.Walk(sidecar, func(p string, fi os.FileInfo, wErr error) error {
					if wErr == nil && fi != nil && !fi.IsDir() {
						dirSize += fi.Size()
					}
					return nil
				})
				items = append(items, CleanableArtifact{
					Kind:      "conflict-sidecar",
					Path:      sidecar,
					RepoDir:   repoDir,
					SizeBytes: dirSize,
					AgeHours:  ageH,
					Reason:    "Saved incoming conflict snapshot copy under .gitmultiverse/conflicts/",
					ModTime:   sInfo.ModTime(),
				})
			}
		}
	}

	// 2. Leftover .gmshelf export bundles at repo root
	if ents, err := os.ReadDir(repoDir); err == nil {
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".gmshelf") {
				continue
			}
			full := filepath.Join(repoDir, e.Name())
			fi, sErr := EnsureRegularSafeFile(full, true)
			if sErr != nil || fi == nil {
				continue
			}
			shelfCount++
			ageH := now.Sub(fi.ModTime()).Hours()
			if minAgeHours > 0 && ageH < float64(minAgeHours) {
				continue
			}
			items = append(items, CleanableArtifact{
				Kind:      "shelf-bundle",
				Path:      full,
				RepoDir:   repoDir,
				SizeBytes: fi.Size(),
				AgeHours:  ageH,
				Reason:    "Leftover encrypted .gmshelf snapshot file in working tree root",
				ModTime:   fi.ModTime(),
			})
		}
	}
	return items, conflictCount, shelfCount
}

// InspectWorkspaceProjectHealth checks workspace repositories for identity alignment,
// .env hygiene, offboarding vault rotation debt, conflict sidecars, and manifest validity.
func InspectWorkspaceProjectHealth(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string, extraRepos []string) (*WorkspaceProjectHealthReport, error) {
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

	now := time.Now().UTC()
	rep := &WorkspaceProjectHealthReport{
		WorkspaceID:   ws.ID.String(),
		WorkspaceSlug: ws.Slug,
		GeneratedAt:   now,
	}

	var latest models.SignedManifestRecord
	if db.WithContext(ctx).Where("workspace_id = ? AND is_trusted = ?", ws.ID, true).Order("sequence DESC").First(&latest).Error == nil {
		var env SignedWorkspaceManifest
		if json.Unmarshal([]byte(latest.ManifestJSON), &env) == nil {
			if _, vErr := VerifySignedWorkspaceManifest(&env, nil, now); vErr == nil {
				rep.ManifestValid = true
			} else {
				rep.ManifestNotice = vErr.Error()
			}
		}
	} else {
		rep.ManifestNotice = "No signed workspace manifest issued yet."
	}

	vaultRotMap := make(map[string]bool)
	var wsVaults []models.WorkspaceVaultRecord
	if db.WithContext(ctx).Where("workspace_id = ?", ws.ID).Find(&wsVaults).Error == nil {
		for _, v := range wsVaults {
			if v.OffboardingRotateNeeded {
				vaultRotMap[strings.ToLower(v.RepoCanonicalPath)] = true
			}
		}
	}

	repos := collectWorkspaceRepoDirs(ctx, db, ws, extraRepos)
	totalScore := 0
	for _, repoDir := range repos {
		score := 100
		var issues []string
		var recs []string

		item := ProjectHealthItem{
			RepoDir:  repoDir,
			RepoName: filepath.Base(repoDir),
		}

		ctxRes, cErr := ResolveRepoContext(ctx, db, userID, ContextResolveRequest{RepoDir: repoDir})
		if cErr == nil && ctxRes != nil {
			item.AccountName = ctxRes.AccountName
			item.AmbiguousContext = ctxRes.Ambiguous
			if ctxRes.Workspace != nil && ctxRes.Workspace.ID == ws.ID {
				item.WorkspaceMatched = true
			}
			if ctxRes.Ambiguous {
				score -= 25
				issues = append(issues, "Ambiguous workspace/account context")
				recs = append(recs, "Run 'gitm workspace assign' to pin exact workspace and account")
			}
			if ctxRes.AccountName == "" {
				score -= 15
				issues = append(issues, "No bound Git account detected for repository")
				recs = append(recs, "Run 'gitm init' inside repository to bind a verified Git identity")
			}
		}

		if envFiles, eErr := InspectRepoEnvFiles(repoDir); eErr == nil {
			for _, ef := range envFiles {
				switch ef.Kind {
				case "plaintext":
					item.HasPlaintextEnv = true
					if ef.GitIgnored {
						item.PlaintextIgnored = true
					} else {
						score -= 25
						issues = append(issues, fmt.Sprintf("%s is NOT excluded by .gitignore", ef.Name))
						recs = append(recs, "Lock secrets with 'gitm workspace vault lock' or add .env to .gitignore")
					}
				case "vault":
					if item.EnvVaultMode == "" {
						item.EnvVaultMode = ef.CryptoMode
					}
					if ef.CryptoMode != "pq-only" && ef.CryptoMode != "" {
						score -= 10
						issues = append(issues, fmt.Sprintf("%s recipient metadata is %s (not PQ-only)", ef.Name, ef.CryptoMode))
					}
				}
			}
		}

		_, canonKey := CanonicalizeContextPath(repoDir)
		if vaultRotMap[strings.ToLower(canonKey)] {
			item.RotationNeeded = true
			score -= 25
			issues = append(issues, "Offboarding DEK rotation pending for this repository vault")
			recs = append(recs, "Run 'gitm workspace vault rotate' and rotate upstream service credentials")
		}

		_, confCount, shelfCount := listRepoCleanableArtifacts(repoDir, 0, now)
		item.ConflictSidecars = confCount
		item.LeftoverShelfCount = shelfCount
		if confCount > 0 {
			score -= 10
			issues = append(issues, fmt.Sprintf("%d conflict sidecar snapshot(s) in .gitmultiverse/conflicts/", confCount))
			recs = append(recs, "Review sidecar diffs and clear old conflicts with Workspace Cleaner")
		}
		if shelfCount > 0 {
			score -= 5
			issues = append(issues, fmt.Sprintf("%d leftover .gmshelf archive(s) in repository root", shelfCount))
			recs = append(recs, "Remove stale .gmshelf files once handoff finishes")
		}

		if cps, cpErr := ListCheckpoints(repoDir); cpErr == nil {
			item.CheckpointCount = len(cps)
		}

		if score < 0 {
			score = 0
		}
		item.HealthScore = score
		item.Issues = issues
		item.Recommendations = recs
		switch {
		case score >= 85:
			item.Status = "healthy"
			rep.HealthyCount++
		case score >= 60:
			item.Status = "warning"
			rep.WarningCount++
		default:
			item.Status = "attention"
			rep.AttentionCount++
		}
		totalScore += score
		rep.Projects = append(rep.Projects, item)
	}

	if len(rep.Projects) > 0 {
		rep.AverageScore = totalScore / len(rep.Projects)
	} else {
		rep.AverageScore = 100
	}
	return rep, nil
}

// PreviewWorkspaceCleanup scans workspace repositories for stale .gmshelf bundles and
// conflict sidecar directories without mutating any disk state (dry-run preview).
func PreviewWorkspaceCleanup(ctx context.Context, db *gorm.DB, userID uuid.UUID, workspaceIdent string, extraRepos []string, minAgeHours int) (*WorkspaceCleanPreview, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, userID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if minAgeHours < 0 {
		minAgeHours = 0
	}
	now := time.Now().UTC()
	repos := collectWorkspaceRepoDirs(ctx, db, ws, extraRepos)

	preview := &WorkspaceCleanPreview{
		WorkspaceID:   ws.ID.String(),
		WorkspaceSlug: ws.Slug,
		RepoCount:     len(repos),
		MinAgeHours:   minAgeHours,
		Advisory:      "Dry-run preview only: source files, .git history, and .env secrets are never modified or deleted.",
	}
	for _, repoDir := range repos {
		items, _, _ := listRepoCleanableArtifacts(repoDir, minAgeHours, now)
		for _, it := range items {
			preview.TotalBytes += it.SizeBytes
			preview.CleanableItems = append(preview.CleanableItems, it)
		}
		if cps, cpErr := ListCheckpoints(repoDir); cpErr == nil {
			preview.CheckpointCount += len(cps)
		}
	}
	preview.ArtifactCount = len(preview.CleanableItems)
	sort.Slice(preview.CleanableItems, func(i, j int) bool {
		return preview.CleanableItems[i].AgeHours > preview.CleanableItems[j].AgeHours
	})
	return preview, nil
}

func validateSafeCleanupTarget(repoDirs []string, rawTarget string) (string, bool, error) {
	trimmed := strings.TrimSpace(rawTarget)
	if trimmed == "" {
		return "", false, errors.New("empty cleanup target")
	}
	absTarget, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return "", false, err
	}
	targetInfo, lErr := os.Lstat(absTarget)
	if lErr != nil {
		return "", false, lErr
	}
	if targetInfo.Mode()&os.ModeSymlink != 0 || pkgGit.IsSymlinkOrJunction(absTarget) {
		return "", false, fmt.Errorf("refusing symlink/junction cleanup target %q", absTarget)
	}

	parentDisplay, parentKey := CanonicalizeContextPath(filepath.Dir(absTarget))
	baseName := filepath.Base(absTarget)
	if parentKey == "" || baseName == "" || baseName == "." || baseName == ".." {
		return "", false, fmt.Errorf("invalid cleanup target %q", rawTarget)
	}
	resolvedTarget := filepath.Join(parentDisplay, baseName)

	for _, repo := range repoDirs {
		repoDisplay, repoKey := CanonicalizeContextPath(repo)
		if repoKey == "" {
			continue
		}
		// Rule A: Direct child of <repo>/.gitmultiverse/conflicts/<sidecar-dir>
		conflictsBase := filepath.Join(repoDisplay, ".gitmultiverse", "conflicts")
		_, conflictsBaseKey := CanonicalizeContextPath(conflictsBase)
		if parentKey == conflictsBaseKey && targetInfo.IsDir() && !pkgGit.IsSymlinkOrJunction(conflictsBase) {
			return resolvedTarget, true, nil
		}
		// Rule B: Regular .gmshelf file directly inside <repo> root
		if parentKey == repoKey && strings.HasSuffix(strings.ToLower(baseName), ".gmshelf") {
			if fi, sErr := EnsureRegularSafeFile(resolvedTarget, true); sErr == nil && fi != nil {
				return resolvedTarget, false, nil
			}
		}
	}
	return "", false, fmt.Errorf("refusing unsafe cleanup target %q: only .gitmultiverse/conflicts/* directories or root *.gmshelf artifacts inside workspace repos are cleanable", rawTarget)
}

// ExecuteWorkspaceCleanup deletes explicitly requested conflict sidecars or leftover .gmshelf
// bundles after verifying AuthorizationEngine permission and strict artifact boundary safety.
func ExecuteWorkspaceCleanup(ctx context.Context, db *gorm.DB, actorID uuid.UUID, workspaceIdent string, extraRepos, targetPaths []string) (*WorkspaceCleanResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ws, err := lookupWorkspaceOwnedOrActive(ctx, db, actorID, workspaceIdent)
	if err != nil {
		return nil, err
	}
	if actorID == uuid.Nil {
		actorID = ws.OwnerUserID
	}

	dec, aErr := EvaluateAuthorization(ctx, db, AuthzRequest{
		SubjectUserID: actorID,
		Action:        models.PermWorkspaceSettingsManage,
		WorkspaceID:   ws.ID,
		ResourceType:  models.ScopeTypeWorkspace,
		ResourceID:    ws.ID.String(),
	})
	if aErr != nil {
		return nil, aErr
	}
	if !dec.Allowed {
		return nil, fmt.Errorf("%w: %s", ErrContextAccessDenied, dec.Explanation)
	}

	repos := collectWorkspaceRepoDirs(ctx, db, ws, extraRepos)
	type validatedTarget struct {
		path  string
		isDir bool
		bytes int64
	}
	targets := make([]validatedTarget, 0, len(targetPaths))
	seen := make(map[string]bool)
	for _, tp := range targetPaths {
		safePath, isDir, vErr := validateSafeCleanupTarget(repos, tp)
		if vErr != nil {
			return nil, vErr
		}
		key := strings.ToLower(safePath)
		if seen[key] {
			continue
		}
		seen[key] = true
		var sz int64
		if isDir {
			_ = filepath.Walk(safePath, func(_ string, fi os.FileInfo, wErr error) error {
				if wErr == nil && fi != nil && !fi.IsDir() {
					sz += fi.Size()
				}
				return nil
			})
		} else if fi, sErr := os.Lstat(safePath); sErr == nil {
			sz = fi.Size()
		}
		targets = append(targets, validatedTarget{path: safePath, isDir: isDir, bytes: sz})
	}

	res := &WorkspaceCleanResult{WorkspaceSlug: ws.Slug}
	for _, t := range targets {
		if t.isDir {
			if rErr := os.RemoveAll(t.path); rErr != nil {
				return res, rErr
			}
		} else {
			if rErr := os.Remove(t.path); rErr != nil {
				return res, rErr
			}
		}
		res.RemovedPaths = append(res.RemovedPaths, t.path)
		res.BytesReclaimed += t.bytes
		res.RemovedCount++
	}

	_ = db.WithContext(ctx).Create(&models.AuditLog{
		ID:           uuid.New(),
		UserID:       &actorID,
		Action:       "workspace.cleanup.executed",
		ResourceType: models.ScopeTypeWorkspace,
		ResourceID:   &ws.ID,
		NewValue: models.MapJSON{
			"removedCount":   res.RemovedCount,
			"bytesReclaimed": res.BytesReclaimed,
		},
		Status: "success",
	}).Error

	return res, nil
}
