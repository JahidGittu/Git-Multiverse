package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
)

func TestAppTokenScopeCatalogAndPermissionRPCs(t *testing.T) {
	app, _ := setupAppTest(t, "workbench")

	cat := app.GetGitHubScopeCatalog()
	if len(cat) < 6 {
		t.Fatalf("expected curated GitHub scope catalog, got %+v", cat)
	}

	acc, err := app.CreateAccount(models.CreateAccountInput{
		Name:        "PTTABD",
		DisplayName: "PTTABD Work",
		Email:       "pttabd@example.com",
		Username:    "PTTABD",
		Provider:    models.ProviderGitHub,
		AccountType: models.AccountTypeWork,
	})
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	patURL, err := app.BuildGitHubPATPermissionURL(acc.ID.String(), []string{"repo", "workflow", "admin:public_key"})
	if err != nil {
		t.Fatalf("BuildGitHubPATPermissionURL: %v", err)
	}
	if !strings.Contains(patURL, "PTTABD") || !strings.Contains(patURL, "workflow") || !strings.Contains(patURL, "admin%3Apublic_key") {
		t.Fatalf("unexpected BuildGitHubPATPermissionURL: %s", patURL)
	}

	ghHint, err := app.BuildGHRefreshCLIHint([]string{"repo", "delete_repo"})
	if err != nil || ghHint != "gh auth refresh -h github.com -s repo,delete_repo" {
		t.Fatalf("unexpected BuildGHRefreshCLIHint: hint=%q err=%v", ghHint, err)
	}

	if _, err := app.StoreAccountCredential(acc.ID.String(), "ghp_AppInitialToken1234", "pat"); err != nil {
		t.Fatalf("StoreAccountCredential: %v", err)
	}

	// Offline RPC status check returns stored token without hitting network and serializes non-nil slices
	st, err := app.GetAccountPermissionStatus(acc.ID.String(), false)
	if err != nil || !st.HasToken || st.LiveChecked {
		t.Fatalf("unexpected offline GetAccountPermissionStatus: %+v err=%v", st, err)
	}
	rawJSON, mErr := json.Marshal(st)
	if mErr != nil {
		t.Fatalf("marshal AccountPermissionStatus: %v", mErr)
	}
	if strings.Contains(string(rawJSON), `"effectiveScopes":null`) || strings.Contains(string(rawJSON), `"cachedScopes":null`) {
		t.Fatalf("AccountPermissionStatus MUST NOT marshal empty scopes as JSON null (causes UI crash): %s", string(rawJSON))
	}

	// CreateAccount validates required profile fields cleanly
	if _, cErr := app.CreateAccount(models.CreateAccountInput{Name: " ", Email: "valid@example.com"}); cErr == nil {
		t.Fatal("expected blank account name to fail validation")
	}
	if _, cErr := app.CreateAccount(models.CreateAccountInput{Name: "badmail", Email: "not-an-email"}); cErr == nil {
		t.Fatal("expected invalid email to fail validation")
	}

	// Verify RefreshAccountPermissionsWithPAT fails cleanly on bad empty PAT
	if _, err := app.RefreshAccountPermissionsWithPAT(acc.ID.String(), []string{"repo"}, ""); err == nil {
		t.Fatal("expected empty PAT refresh to fail cleanly")
	}

	// Verify Refresh flow against local httptest server using ApplyRefreshedGitHubTokenAt and cached RPC readout
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OAuth-Scopes", "repo, read:org, workflow, admin:public_key")
		_ = json.NewEncoder(w).Encode(map[string]any{"login": "PTTABD"})
	}))
	defer srv.Close()

	user, err := app.getGuestUser()
	if err != nil {
		t.Fatalf("getGuestUser: %v", err)
	}
	if _, err := services.ApplyRefreshedGitHubTokenAt(
		app.db, context.Background(), srv.URL, user.ID, acc.ID,
		[]string{"repo", "read:org", "workflow", "admin:public_key"},
		"gho_MockUpgradedRPC1234", "oauth",
	); err != nil {
		t.Fatalf("ApplyRefreshedGitHubTokenAt: %v", err)
	}

	stAfter, err := app.GetAccountPermissionStatus(acc.ID.String(), false)
	if err != nil {
		t.Fatalf("GetAccountPermissionStatus post-upgrade: %v", err)
	}
	if strings.Join(stAfter.EffectiveScopes, ",") != "repo,read:org,workflow,admin:public_key" {
		t.Fatalf("expected persisted upgraded scopes via RPC, got %+v", stAfter)
	}
}
