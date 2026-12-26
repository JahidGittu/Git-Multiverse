package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/google/uuid"
)

func TestDefaultGitHubSafeScopes_ExcludesSensitive(t *testing.T) {
	safe := DefaultGitHubSafeScopes()
	if len(safe) < 4 {
		t.Fatalf("expected core default scopes, got %v", safe)
	}
	if sens := SensitiveScopesIn(safe); len(sens) != 0 {
		t.Fatalf("DefaultGitHubSafeScopes MUST NOT contain sensitive scopes, found %v", sens)
	}
	cat := DefaultGitHubScopeCatalog()
	var sawDeleteRepo, sawWorkflow, sawSSH bool
	for _, item := range cat {
		switch item.Scope {
		case "delete_repo":
			sawDeleteRepo = true
			if !item.Sensitive || item.Recommended {
				t.Fatalf("delete_repo must be Sensitive=true and Recommended=false, got %+v", item)
			}
		case "workflow":
			sawWorkflow = true
		case "admin:public_key":
			sawSSH = true
		}
	}
	if !sawDeleteRepo || !sawWorkflow || !sawSSH {
		t.Fatalf("expected catalog to include delete_repo, workflow, admin:public_key; got %+v", cat)
	}
}

func TestParseValidateAndMergeGitHubScopes(t *testing.T) {
	parsed := ParseGitHubScopes(" workflow , repo  READ:ORG , repo , custom:z, custom:a ")
	wantOrder := []string{"repo", "read:org", "workflow", "custom:a", "custom:z"}
	if strings.Join(parsed, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("unexpected canonical parse order: got %v, want %v", parsed, wantOrder)
	}

	if _, err := ValidateGitHubScopes([]string{"repo&delete_repo"}); err == nil {
		t.Fatal("expected ValidateGitHubScopes to reject '&' injection character")
	}
	if _, err := ValidateGitHubScopes([]string{"repo;rm -rf"}); err == nil {
		t.Fatal("expected ValidateGitHubScopes to reject ';' character")
	}

	// Empty current falls back to safe core baseline when adding workflow
	merged, err := MergeGitHubScopes(nil, []string{"workflow"}, nil, false)
	if err != nil {
		t.Fatalf("MergeGitHubScopes add workflow: %v", err)
	}
	got := strings.Join(merged, ",")
	for _, exp := range []string{"repo", "read:user", "user:email", "read:org", "workflow"} {
		if !strings.Contains(got, exp) {
			t.Fatalf("expected %q in merged scopes %v", exp, merged)
		}
	}
	if strings.Contains(got, "delete_repo") {
		t.Fatalf("unexpected delete_repo in default merge: %v", merged)
	}

	// Downgrade removes delete_repo cleanly while keeping safe scopes
	downgraded, err := MergeGitHubScopes([]string{"repo", "workflow", "delete_repo"}, nil, []string{"delete_repo"}, false)
	if err != nil {
		t.Fatalf("MergeGitHubScopes remove delete_repo: %v", err)
	}
	if strings.Join(downgraded, ",") != "repo,workflow" {
		t.Fatalf("expected [repo workflow] after removal, got %v", downgraded)
	}

	// Exact mode replaces rather than adding core defaults
	exact, err := MergeGitHubScopes([]string{"repo", "gist"}, []string{"read:user"}, nil, true)
	if err != nil {
		t.Fatalf("MergeGitHubScopes exact: %v", err)
	}
	if strings.Join(exact, ",") != "read:user" {
		t.Fatalf("expected exact [read:user], got %v", exact)
	}
	if _, err := MergeGitHubScopes([]string{"repo"}, []string{"repo"}, []string{"repo"}, true); err == nil {
		t.Fatal("expected exact mode with all scopes removed to fail cleanly")
	}
}

func TestBuildGitHubNewPATURL_AndGHCommand(t *testing.T) {
	u, err := BuildGitHubNewPATURL([]string{"repo", "workflow", "admin:public_key"}, "GitMultiverse (PTTABD)")
	if err != nil {
		t.Fatalf("BuildGitHubNewPATURL: %v", err)
	}
	if !strings.HasPrefix(u, "https://github.com/settings/tokens/new?") ||
		!strings.Contains(u, "scopes=repo%2Cworkflow%2Cadmin%3Apublic_key") ||
		!strings.Contains(u, "description=GitMultiverse+%28PTTABD%29") {
		t.Fatalf("unexpected PAT URL: %s", u)
	}

	args, cmdStr, err := BuildGHRefreshCommand([]string{"repo", "workflow", "delete_repo"})
	if err != nil {
		t.Fatalf("BuildGHRefreshCommand: %v", err)
	}
	if len(args) != 6 || args[4] != "-s" || args[5] != "repo,workflow,delete_repo" {
		t.Fatalf("unexpected gh args: %v", args)
	}
	if cmdStr != "gh auth refresh -h github.com -s repo,workflow,delete_repo" {
		t.Fatalf("unexpected gh cmdStr: %s", cmdStr)
	}
}

func TestInspectGitHubTokenAt_ClassicOAuthAndFineGrained(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user" {
			http.NotFound(w, r)
			return
		}
		auth := r.Header.Get("Authorization")
		switch {
		case strings.Contains(auth, "ghp_classicSecret1234"):
			w.Header().Set("X-OAuth-Scopes", "workflow, repo, read:org")
			w.Header().Set("GitHub-Authentication-Token-Expiration", "2027-06-01 00:00:00 UTC")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "PTTABD"})
		case strings.Contains(auth, "github_pat_fineGrained999"):
			// Fine-grained PATs intentionally omit X-OAuth-Scopes
			w.Header().Set("GitHub-Authentication-Token-Expiration", "2027-05-01 00:00:00 UTC")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "JahidGittu"})
		default:
			http.Error(w, `{"message":"bad token"}`, http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	classic := InspectGitHubTokenAt(srv.URL, "ghp_classicSecret1234")
	if !classic.Valid || classic.AuthenticatedAs != "PTTABD" || classic.TokenKind != "classic-pat" || classic.FineGrained {
		t.Fatalf("unexpected classic inspection: %+v", classic)
	}
	if strings.Join(classic.Scopes, ",") != "repo,read:org,workflow" {
		t.Fatalf("unexpected classic scopes: %v", classic.Scopes)
	}

	fg := InspectGitHubTokenAt(srv.URL, "github_pat_fineGrained999")
	if !fg.Valid || fg.AuthenticatedAs != "JahidGittu" || fg.TokenKind != "fine-grained" || !fg.FineGrained {
		t.Fatalf("unexpected fine-grained inspection: %+v", fg)
	}
	if !strings.Contains(strings.ToLower(fg.Message), "fine-grained") {
		t.Fatalf("expected fine-grained guidance in message, got %q", fg.Message)
	}

	badTok := "ghp_BadTokenShouldNeverAppearInErrors99"
	bad := InspectGitHubTokenAt(srv.URL, badTok)
	if bad.Valid || strings.Contains(bad.Message, badTok) {
		t.Fatalf("expected invalid un-leaked error, got %+v", bad)
	}
}

func TestInspectAndApplyRefreshedGitHubTokenAt_EnforcesIdentityAndDelta(t *testing.T) {
	db, userID, _ := setupTestEnvAndDB(t)
	ctx := context.Background()

	acc := models.Account{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        "PTTABD",
		Username:    "PTTABD",
		Email:       "pttabd@example.com",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
		IsActive:    true,
	}
	if err := db.Create(&acc).Error; err != nil {
		t.Fatalf("create account: %v", err)
	}

	oldTok := "gho_OldSafeToken00001111"
	newTokGood := "gho_UpgradedToken22223333"
	newTokWrongUser := "gho_OtherUserToken44445555"

	if err := StorePATWithScopes(db, ctx, userID, acc.ID, models.ProviderGitHub, acc.Username, oldTok, "oauth", "repo, read:org"); err != nil {
		t.Fatalf("StorePATWithScopes: %v", err)
	}

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.Header.Get("Authorization") {
		case "Bearer " + oldTok:
			w.Header().Set("X-OAuth-Scopes", "repo, read:org")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "PTTABD"})
		case "Bearer " + newTokGood:
			w.Header().Set("X-OAuth-Scopes", "repo, read:user, user:email, read:org, workflow, delete_repo")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "PTTABD"})
		case "Bearer " + newTokWrongUser:
			w.Header().Set("X-OAuth-Scopes", "repo, workflow")
			_ = json.NewEncoder(w).Encode(map[string]any{"login": "JahidGittu"})
		default:
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		}
	}))
	defer srv.Close()

	// Offline check MUST make zero HTTP hits
	offline, err := InspectAccountPermissionStatusAt(db, ctx, srv.URL, userID, acc.ID, false)
	if err != nil {
		t.Fatalf("InspectAccountPermissionStatusAt offline: %v", err)
	}
	if hits.Load() != 0 || !offline.HasToken || offline.LiveChecked || strings.Join(offline.EffectiveScopes, ",") != "repo,read:org" {
		t.Fatalf("unexpected offline permission state (hits=%d): %+v", hits.Load(), offline)
	}

	// Wrong GitHub browser user MUST fail closed without overwriting the saved token!
	if _, err := ApplyRefreshedGitHubTokenAt(db, ctx, srv.URL, userID, acc.ID, []string{"repo", "workflow"}, newTokWrongUser, "oauth"); err == nil {
		t.Fatal("expected user mismatch to fail cleanly")
	}
	stillOld, gErr := GetPAT(db, ctx, acc.ID)
	if gErr != nil || stillOld != oldTok {
		t.Fatalf("wrong-user refresh must NOT overwrite stored token; got %q err=%v", stillOld, gErr)
	}

	// Matching user updates vault token, calculates delta, caches scopes, and tracks missing requested scope
	reqScopes := []string{"repo", "read:user", "user:email", "read:org", "workflow", "admin:public_key", "delete_repo"}
	res, err := ApplyRefreshedGitHubTokenAt(db, ctx, srv.URL, userID, acc.ID, reqScopes, newTokGood, "oauth")
	if err != nil {
		t.Fatalf("ApplyRefreshedGitHubTokenAt matching user: %v", err)
	}
	if res.AuthenticatedAs != "PTTABD" {
		t.Fatalf("expected AuthenticatedAs PTTABD, got %+v", res)
	}
	if strings.Join(res.AddedScopes, ",") != "read:user,user:email,workflow,delete_repo" {
		t.Fatalf("unexpected AddedScopes: %v", res.AddedScopes)
	}
	if strings.Join(res.MissingScopes, ",") != "admin:public_key" {
		t.Fatalf("expected MissingScopes [admin:public_key], got %v", res.MissingScopes)
	}
	if strings.Join(res.SensitiveGranted, ",") != "delete_repo" {
		t.Fatalf("expected SensitiveGranted [delete_repo], got %v", res.SensitiveGranted)
	}
	if strings.Contains(res.Masked, "22223333") && res.Masked == newTokGood {
		t.Fatalf("masked string should be redacted, got %q", res.Masked)
	}

	storedNow, err := GetPAT(db, ctx, acc.ID)
	if err != nil || storedNow != newTokGood {
		t.Fatalf("expected stored token updated to newTokGood, got err=%v", err)
	}

	// Subsequent offline status reads persisted scopes cleanly without hitting HTTP
	beforeHits := hits.Load()
	postOffline, err := InspectAccountPermissionStatusAt(db, ctx, srv.URL, userID, acc.ID, false)
	if err != nil {
		t.Fatalf("post-refresh offline status: %v", err)
	}
	if hits.Load() != beforeHits || len(postOffline.SensitiveGranted) != 1 || postOffline.SensitiveGranted[0] != "delete_repo" {
		t.Fatalf("expected updated offline cache with zero extra HTTP hits, got hitsDelta=%d status=%+v", hits.Load()-beforeHits, postOffline)
	}

	// Empty scopes MUST return non-nil []string{} so JSON serialization produces [] never null
	emptyScopes := ParseGitHubScopes("")
	if emptyScopes == nil || len(emptyScopes) != 0 {
		t.Fatalf("expected non-nil empty slice from ParseGitHubScopes(\"\"), got %#v", emptyScopes)
	}
}
