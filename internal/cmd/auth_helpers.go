package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	githubNewPATURL = "https://github.com/settings/tokens/new?description=GitMultiverse&scopes=repo,read:user,user:email,read:org"
	gitlabNewPATURL = "https://gitlab.com/-/user_settings/personal_access_tokens?name=GitMultiverse&scopes=read_user,write_repository"
)

type signInMethodEntry struct {
	id    string
	label string
}

// buildSignInMethodOptions builds standalone zero-dependency sign-in choices (requires only Git SCM, never gh CLI).
func buildSignInMethodOptions(hintHost string) []signInMethodEntry {
	lowHost := strings.ToLower(strings.TrimSpace(hintHost))
	isGitLabHint := strings.Contains(lowHost, "gitlab")

	var methods []signInMethodEntry
	if !isGitLabHint {
		methods = append(methods, signInMethodEntry{
			id:    "github-browser",
			label: "Sign in with GitHub in Browser (recommended — instant, no extra CLI needed)",
		})
	}
	methods = append(methods,
		signInMethodEntry{
			id:    "pat",
			label: "Sign in with Personal Access Token (GitHub / GitLab — guided browser link)",
		},
		signInMethodEntry{
			id:    "import-local",
			label: "Auto-import existing local Git / SSH identities from this PC",
		},
		signInMethodEntry{
			id:    "manual",
			label: "Create local / SSH profile manually",
		},
	)
	return methods
}

// loginViaGitHubBrowserDeviceFlow performs 100% native GitHub OAuth Device Flow browser sign-in
// directly inside gitm (zero gh CLI or client secret required). Ctrl+C cancels cleanly without mutating config.
func loginViaGitHubBrowserDeviceFlow(ctx context.Context, db *gorm.DB, user *models.User, clientIDOverride string) (*models.Account, error) {
	if !IsInteractiveTTY() {
		return nil, errNonInteractivePrompt("GitHub browser sign-in")
	}
	clientID := services.ResolveGitHubDeviceClientID(clientIDOverride)
	df, err := services.StartGitHubDeviceFlowCodeOnly(clientID, nil)
	if err != nil {
		return nil, err
	}

	copied := services.CopyTextToClipboard(df.UserCode)
	fmt.Println()
	codeLine := uiBold(df.UserCode)
	if copied {
		codeLine += "  " + uiDim("(copied to clipboard)")
	}
	uiKV("One-time code", codeLine)
	uiKV("Open URL", uiCyan(df.VerificationURI))
	fmt.Println()

	if err := services.OpenBrowserURL(df.VerificationURI); err != nil {
		uiInfo("Open the URL above in your browser and enter the code.")
	} else {
		uiInfo("Browser opened — paste the code and click Authorize GitMultiverse.")
	}
	uiInfo("Waiting for authorization... (press Ctrl+C to cancel)")

	pollCtx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	oauthToken, pErr := services.PollGitHubDeviceToken(pollCtx, clientID, df)
	if pErr != nil {
		if pollCtx.Err() != nil {
			return nil, fmt.Errorf("sign-in cancelled by user")
		}
		return nil, pErr
	}

	res, impErr := services.ImportFromGitHub(db, ctx, user.ID, oauthToken.AccessToken)
	if impErr != nil {
		return nil, fmt.Errorf("%s", services.RedactSecretsFromText(impErr.Error(), oauthToken.AccessToken))
	}
	uiSuccess(fmt.Sprintf("Connected GitHub account %s and saved encrypted token to vault.", uiBold(res.PrimaryAccountName)))
	return findAccountAfterImport(ctx, db, user.ID, res)
}

func findAccountAfterImport(ctx context.Context, db *gorm.DB, userID uuid.UUID, res *services.ImportResult) (*models.Account, error) {
	accountRepo := repository.NewAccountRepository(db)
	if res != nil && res.PrimaryAccountID != uuid.Nil {
		if acc, err := accountRepo.FindByID(ctx, res.PrimaryAccountID); err == nil && acc != nil {
			return acc, nil
		}
	}
	accounts, err := accountRepo.FindByUserID(ctx, userID)
	if err != nil || len(accounts) == 0 {
		return nil, fmt.Errorf("account was imported but could not be loaded")
	}
	if res != nil && res.PrimaryAccountName != "" {
		for i := range accounts {
			if strings.EqualFold(accounts[i].Name, res.PrimaryAccountName) {
				return &accounts[i], nil
			}
		}
	}
	return &accounts[len(accounts)-1], nil
}

// connectAccountInteractiveCLI runs a modern gh/create-next-app style inline sign-in wizard
// and returns the newly connected (or updated) GitMultiverse account ready for immediate binding.
func connectAccountInteractiveCLI(ctx context.Context, db *gorm.DB, user *models.User, hintHost, hintUsername string) (*models.Account, error) {
	if !IsInteractiveTTY() {
		return nil, errNonInteractivePrompt("Connect a new Git account")
	}

	lowHost := strings.ToLower(strings.TrimSpace(hintHost))
	isGitLabHint := strings.Contains(lowHost, "gitlab")
	methods := buildSignInMethodOptions(hintHost)

	labels := make([]string, len(methods))
	for i, m := range methods {
		labels[i] = m.label
	}

	title := "Connect a new Git account:"
	if hintUsername != "" {
		title = fmt.Sprintf("Connect account for '%s':", hintUsername)
	}
	sel, err := SelectOption(title, labels, 0)
	if err != nil {
		return nil, err
	}

	switch methods[sel].id {
	case "github-browser":
		return loginViaGitHubBrowserDeviceFlow(ctx, db, user, "")

	case "pat":
		defaultProv := 0
		if isGitLabHint {
			defaultProv = 1
		}
		provIdx, pErr := SelectOption("Select Git platform:", []string{"GitHub", "GitLab"}, defaultProv)
		if pErr != nil {
			return nil, pErr
		}
		tokenURL := githubNewPATURL
		provName := "GitHub"
		if provIdx == 1 {
			tokenURL = gitlabNewPATURL
			provName = "GitLab"
		}
		fmt.Println()
		uiInfo(fmt.Sprintf("Create a %s token with repo/user scopes here:", provName))
		fmt.Printf("    %s\n", uiCyan(tokenURL))
		if openNow, cErr := Confirm(fmt.Sprintf("Open %s token page in your browser now?", provName), false); cErr == nil && openNow {
			if bErr := services.OpenBrowserURL(tokenURL); bErr != nil {
				uiWarn(fmt.Sprintf("Could not open browser automatically: %v", bErr))
			}
		}
		tok, tErr := InputPassword(fmt.Sprintf("Paste %s Personal Access Token:", provName), true)
		if tErr != nil {
			return nil, tErr
		}
		var res *services.ImportResult
		var impErr error
		if provIdx == 0 {
			res, impErr = services.ImportFromGitHub(db, ctx, user.ID, tok)
		} else {
			res, impErr = services.ImportFromGitLab(db, ctx, user.ID, tok)
		}
		if impErr != nil {
			return nil, fmt.Errorf("%s", services.RedactSecretsFromText(impErr.Error(), tok))
		}
		uiSuccess(fmt.Sprintf("Connected %s account %s and saved encrypted token to vault.", provName, uiBold(res.PrimaryAccountName)))
		return findAccountAfterImport(ctx, db, user.ID, res)

	case "import-local":
		added, sshCount, impErr := importLocalAccountsAndSSHCLI(ctx, db, user.ID)
		if impErr != nil {
			return nil, impErr
		}
		if added == 0 {
			uiWarn("No new local Git identities found; switching to manual setup.")
			return createAccountInteractiveAndReturnCLI(ctx, db, user.ID)
		}
		uiSuccess(fmt.Sprintf("Imported %d local profile(s) and %d SSH key(s).", added, sshCount))
		accounts, aErr := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)
		if aErr != nil || len(accounts) == 0 {
			return nil, fmt.Errorf("no accounts available after import")
		}
		if len(accounts) == 1 {
			return &accounts[0], nil
		}
		return SelectAccount(accounts, "Choose the imported account to use:", len(accounts)-1)

	default:
		return createAccountInteractiveAndReturnCLI(ctx, db, user.ID)
	}
}

// ensureAccountsAvailableInteractive handles 0-account setups cleanly inside CLI commands like `gitm init` or `gitm commit`.
func ensureAccountsAvailableInteractive(ctx context.Context, db *gorm.DB, user *models.User, skipPrompts bool) ([]models.Account, error) {
	accountRepo := repository.NewAccountRepository(db)
	accounts, err := accountRepo.FindByUserID(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to list accounts: %w", err)
	}
	if len(accounts) > 0 {
		return accounts, nil
	}
	if skipPrompts || !IsInteractiveTTY() {
		return nil, fmt.Errorf("no accounts configured. Add one with 'gitm auth login' or 'gitm account add'")
	}

	uiBanner("Welcome to GitMultiverse", "No Git accounts connected yet — let's connect your first account.")
	if _, err := connectAccountInteractiveCLI(ctx, db, user, "", ""); err != nil {
		return nil, err
	}
	return accountRepo.FindByUserID(ctx, user.ID)
}

func importLocalAccountsAndSSHCLI(ctx context.Context, db *gorm.DB, userID uuid.UUID) (accountsAdded, sshKeysAdded int, err error) {
	discovered, err := services.ImportGitAccounts(userID)
	if err != nil {
		return 0, 0, err
	}
	accountRepo := repository.NewAccountRepository(db)
	existingList, _ := accountRepo.FindByUserID(ctx, userID)
	seenEmail := make(map[string]bool, len(existingList))
	hasDefault := false
	for _, e := range existingList {
		seenEmail[strings.ToLower(strings.TrimSpace(e.Email))] = true
		if e.IsDefault {
			hasDefault = true
		}
	}
	for i := range discovered {
		acc := discovered[i]
		em := strings.ToLower(strings.TrimSpace(acc.Email))
		if em == "" || seenEmail[em] {
			continue
		}
		acc.ID = uuid.New()
		acc.UserID = userID
		acc.IsActive = true
		if !hasDefault {
			acc.IsDefault = true
			hasDefault = true
		}
		if cErr := accountRepo.Create(ctx, &acc); cErr == nil {
			seenEmail[em] = true
			accountsAdded++
			if acc.Username != "" {
				_ = repository.NewPatternRepository(db).Create(ctx, &models.Pattern{
					AccountID:   acc.ID,
					PatternType: models.PatternTypeOrg,
					Pattern:     strings.ToLower(acc.Username),
					Priority:    8,
					IsEnabled:   true,
				})
			}
		}
	}

	sshDiscovered, _ := services.DiscoverSSHKeys()
	sshRepo := repository.NewSSHKeyRepository(db)
	for _, k := range sshDiscovered {
		if services.ValidateSSHKeyName(k.Name) != nil {
			continue
		}
		var ex models.SSHKey
		if db.WithContext(ctx).Where("user_id = ? AND LOWER(name) = LOWER(?)", userID, k.Name).First(&ex).Error == nil {
			continue
		}
		k.UserID = userID
		k.EncryptedPrivateKey = "imported-public-only"
		if sshRepo.Create(ctx, &k) == nil {
			sshKeysAdded++
		}
	}
	return accountsAdded, sshKeysAdded, nil
}

func createAccountInteractiveAndReturnCLI(ctx context.Context, db *gorm.DB, userID uuid.UUID) (*models.Account, error) {
	name, email, username, provider, isDefault, token, err := runAccountAddInteractive()
	if err != nil {
		return nil, err
	}
	resolvedType, _ := resolveAccountCategory("", name, name)
	account := &models.Account{
		UserID:      userID,
		Name:        name,
		DisplayName: name,
		Email:       email,
		Username:    username,
		Provider:    provider,
		AccountType: resolvedType,
		IsDefault:   isDefault,
		Settings:    models.MapJSON{"displayName": name},
	}
	if err := repository.NewAccountRepository(db).Create(ctx, account); err != nil {
		return nil, err
	}
	createDefaultPatternsForAccount(ctx, db, account.ID, username, email)
	if token != "" {
		if err := services.StorePAT(db, ctx, userID, account.ID, provider, username, token, "pat"); err != nil {
			uiWarn(fmt.Sprintf("Account created, but could not save token: %v", err))
		}
	}
	return account, nil
}

func createDefaultPatternsForAccount(ctx context.Context, db *gorm.DB, accountID uuid.UUID, username, email string) {
	patternRepo := repository.NewPatternRepository(db)
	if username != "" {
		_ = patternRepo.Create(ctx, &models.Pattern{
			AccountID:   accountID,
			PatternType: models.PatternTypeOrg,
			Pattern:     strings.ToLower(username),
			Priority:    8,
			IsEnabled:   true,
		})
	}
	domain := extractDomain(email)
	if domain != "" && !isConsumerEmailDomain(domain) {
		_ = patternRepo.Create(ctx, &models.Pattern{
			AccountID:   accountID,
			PatternType: models.PatternTypeDomain,
			Pattern:     domain,
			Priority:    6,
			IsEnabled:   true,
		})
	}
}

// ensureAccountAuthInInit checks PAT / SSH readiness for selectedAcc inside `gitm init` and offers inline setup when missing.
// Returns (hasPAT, hasSSH, cancelled) so callers can abort cleanly on Ctrl+C without mutating .git/config.
func ensureAccountAuthInInit(ctx context.Context, db *gorm.DB, user *models.User, acc *models.Account, authMode string, skipPrompts bool) (bool, bool, bool) {
	hasPAT := services.HasPAT(db, ctx, acc.ID)
	hasSSH := acc.SSHKeyID != nil

	if !hasPAT && strings.EqualFold(acc.Provider, models.ProviderGitHub) && acc.Username != "" {
		if tok, err := services.ImportGHTokenForAccount(acc.Username); err == nil && tok != "" {
			if services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "gh-cli") == nil {
				hasPAT = true
				uiSuccess(fmt.Sprintf("Imported active GitHub CLI token for %s", acc.Username))
			}
		}
	}

	if hasPAT || hasSSH || skipPrompts || !IsInteractiveTTY() {
		return hasPAT, hasSSH, false
	}

	if strings.EqualFold(authMode, "pat") {
		tok, err := InputPassword(fmt.Sprintf("Paste Personal Access Token for %s:", acc.Name), false)
		if err != nil {
			return hasPAT, hasSSH, IsInterrupt(err)
		}
		if tok != "" {
			if services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "pat") == nil {
				hasPAT = true
			}
		}
		return hasPAT, hasSSH, false
	}

	fmt.Printf("\n  %s '%s' does not have an HTTPS token or linked SSH key yet.\n", uiCyan("•"), uiBold(acc.Name))
	var authChoices []string
	var authIDs []string
	if strings.EqualFold(acc.Provider, models.ProviderGitHub) {
		authChoices = append(authChoices, "Sign in with GitHub in Browser (instant — no extra CLI needed)")
		authIDs = append(authIDs, "github-browser")
	}
	authChoices = append(authChoices,
		"Paste Personal Access Token (PAT) for HTTPS push",
		"Link an existing SSH key (~/.ssh)",
		"Skip for now (git push will prompt automatically when needed)",
	)
	authIDs = append(authIDs, "pat", "ssh", "skip")

	idx, err := SelectOption("Set up push auth now (so git push works on first try)?", authChoices, 0)
	if err != nil {
		return hasPAT, hasSSH, IsInterrupt(err)
	}

	switch authIDs[idx] {
	case "github-browser":
		if _, gErr := loginViaGitHubBrowserDeviceFlow(ctx, db, user, ""); gErr == nil {
			hasPAT = services.HasPAT(db, ctx, acc.ID)
		} else {
			if IsInterrupt(gErr) || strings.Contains(strings.ToLower(gErr.Error()), "cancelled") {
				return hasPAT, hasSSH, true
			}
			uiWarn(gErr.Error())
		}
	case "pat":
		tokenURL := githubNewPATURL
		if strings.EqualFold(acc.Provider, models.ProviderGitLab) {
			tokenURL = gitlabNewPATURL
		}
		uiInfo(fmt.Sprintf("Token page: %s", uiCyan(tokenURL)))
		tok, tErr := InputPassword(fmt.Sprintf("Enter PAT for %s (%s):", acc.Name, acc.Provider), false)
		if tErr != nil {
			return hasPAT, hasSSH, IsInterrupt(tErr)
		}
		if tok != "" {
			if err := services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "pat"); err == nil {
				hasPAT = true
				uiSuccess("Encrypted PAT saved to vault.")
			}
		}
	case "ssh":
		_, _, _ = importLocalAccountsAndSSHCLI(ctx, db, user.ID)
		keys, kErr := repository.NewSSHKeyRepository(db).FindByUserID(ctx, user.ID)
		if kErr == nil && len(keys) > 0 {
			opts := make([]string, len(keys))
			for i, k := range keys {
				opts[i] = fmt.Sprintf("%s (%s)", k.Name, k.KeyType)
			}
			kIdx, sErr := SelectOption("Select SSH key to bind:", opts, 0)
			if sErr != nil {
				return hasPAT, hasSSH, IsInterrupt(sErr)
			}
			keyID := keys[kIdx].ID
			_ = db.WithContext(ctx).Model(&models.Account{}).Where("id = ?", acc.ID).Update("ssh_key_id", &keyID).Error
			acc.SSHKeyID = &keyID
			hasSSH = true
			uiSuccess(fmt.Sprintf("Linked SSH key '%s' to %s.", keys[kIdx].Name, acc.Name))
		} else {
			uiInfo("No SSH keys found in ~/.ssh. Create one anytime via 'gitm ssh-key generate'.")
		}
	}
	return hasPAT, hasSSH, false
}

// seedMinimalGitignore writes a lean stack-aware .gitignore only if one does not already exist.
func seedMinimalGitignore(repoDir string) bool {
	giPath := filepath.Join(repoDir, ".gitignore")
	if _, err := os.Stat(giPath); err == nil {
		return false
	}
	lines := []string{
		"# Secrets & environment files (GitMultiverse safeguard)",
		".env",
		".env.*",
		"!.env.example",
		"",
		"# OS clutter",
		".DS_Store",
		"Thumbs.db",
	}
	if _, err := os.Stat(filepath.Join(repoDir, "package.json")); err == nil {
		lines = append(lines, "", "# Node.js", "node_modules/", "dist/")
	}
	_, py1 := os.Stat(filepath.Join(repoDir, "requirements.txt"))
	_, py2 := os.Stat(filepath.Join(repoDir, "pyproject.toml"))
	if py1 == nil || py2 == nil {
		lines = append(lines, "", "# Python", ".venv/", "__pycache__/", "*.pyc")
	}
	if _, err := os.Stat(filepath.Join(repoDir, "Cargo.toml")); err == nil {
		lines = append(lines, "", "# Rust", "target/")
	}
	content := strings.Join(lines, "\n") + "\n"
	return os.WriteFile(giPath, []byte(content), 0644) == nil
}

// applyRepoErgonomicDefaults sets push.autoSetupRemote and Windows core.longpaths cleanly.
func applyRepoErgonomicDefaults(repoDir string) {
	_ = services.HiddenCmd("git", "-C", repoDir, "config", "--local", "push.autoSetupRemote", "true").Run()
	if runtime.GOOS == "windows" {
		_ = services.HiddenCmd("git", "-C", repoDir, "config", "--local", "core.longpaths", "true").Run()
	}
}

// confirmInteractiveSimple asks a single guarded confirm prompt (returns false in non-TTY).
func confirmInteractiveSimple(msg string, def bool) bool {
	if !IsInteractiveTTY() {
		return false
	}
	ok, err := Confirm(msg, def)
	if err != nil {
		return false
	}
	return ok
}

// resolveLiveCredentialInteractive prompts directly via controlling TTY or launches the compact Desktop --auth-picker.
func resolveLiveCredentialInteractive(
	ctx context.Context,
	db *gorm.DB,
	host, urlPath, requestedUser, repoDir string,
	boundAcc *models.Account,
) (username, secret string, resolved bool) {
	if services.IsNonInteractiveEnv() {
		return "", "", false
	}

	ttyIn, ttyOut, closeTTY, ttyErr := services.OpenInteractiveTTY()
	if ttyErr == nil {
		defer closeTTY()

		targetLabel := host
		if strings.TrimPrefix(urlPath, "/") != "" {
			targetLabel = host + "/" + strings.TrimPrefix(urlPath, "/")
		}
		_, _ = fmt.Fprintf(ttyOut, "\n[GitMultiverse] Authentication needed for https://%s\n", targetLabel)

		user, err := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return "", "", false
		}
		accounts, _ := repository.NewAccountRepository(db).FindByUserID(ctx, user.ID)

		chosenAcc := boundAcc
		needBindRepo := false
		if chosenAcc == nil && len(accounts) > 0 {
			_, _ = fmt.Fprintln(ttyOut, "Choose an account for this push:")
			for i, a := range accounts {
				_, _ = fmt.Fprintf(ttyOut, "  [%d] %s (%s <%s>)\n", i+1, a.Name, a.Provider, a.Email)
			}
			_, _ = fmt.Fprintf(ttyOut, "  [%d] Add new PAT / Connect account\n", len(accounts)+1)
			_, _ = fmt.Fprintln(ttyOut, "  [0] Cancel")
			ans, rErr := services.ReadTTYLine(ttyIn, ttyOut, "Select number [1]: ")
			if rErr != nil {
				return "", "", false
			}
			if ans == "" {
				ans = "1"
			}
			n, convErr := strconv.Atoi(ans)
			if convErr != nil || n == 0 {
				return "", "", false
			}
			if n >= 1 && n <= len(accounts) {
				chosenAcc = &accounts[n-1]
				needBindRepo = true
			}
		}

		bindChosenRepo := func(acc *models.Account) {
			if !needBindRepo || acc == nil || repoDir == "" {
				return
			}
			if rootDir, ok := pkgGit.ResolveGitWorktreeRoot(repoDir); ok {
				_, _ = services.SwitchProfile(db, ctx, user.ID, acc.Name, services.ScopeLocal, rootDir)
			}
		}

		if chosenAcc != nil {
			// 1) Try stored PAT or gh CLI token first for the chosen account
			if pat, pErr := services.GetPAT(db, ctx, chosenAcc.ID); pErr == nil && pat != "" {
				bindChosenRepo(chosenAcc)
				u := chosenAcc.Username
				if u == "" {
					u = chosenAcc.Name
				}
				return u, pat, true
			}
			if strings.EqualFold(chosenAcc.Provider, models.ProviderGitHub) && chosenAcc.Username != "" {
				if ghTok, ghErr := services.ImportGHTokenForHostAndUser(host, chosenAcc.Username); ghErr == nil && ghTok != "" {
					_ = services.StorePAT(db, ctx, user.ID, chosenAcc.ID, chosenAcc.Provider, chosenAcc.Username, ghTok, "gh-cli")
					bindChosenRepo(chosenAcc)
					return chosenAcc.Username, ghTok, true
				}
			}
			// 2) Prompt masked PAT directly inside terminal (ONLY bind repo after valid token is supplied)
			tok, sErr := services.ReadTTYSecret(ttyIn, ttyOut, fmt.Sprintf("Paste Personal Access Token for '%s' (or press Enter to cancel): ", chosenAcc.Name))
			if sErr == nil && tok != "" {
				if services.StorePAT(db, ctx, user.ID, chosenAcc.ID, chosenAcc.Provider, chosenAcc.Username, tok, "pat") == nil {
					bindChosenRepo(chosenAcc)
					u := chosenAcc.Username
					if u == "" {
						u = chosenAcc.Name
					}
					_, _ = fmt.Fprintf(ttyOut, "[GitMultiverse] Token encrypted & saved for '%s'. Continuing Git operation...\n", chosenAcc.Name)
					return u, tok, true
				}
			}
			return "", "", false
		}

		// User chose "Add new PAT / Connect account" or 0 accounts exist
		tok, sErr := services.ReadTTYSecret(ttyIn, ttyOut, fmt.Sprintf("Paste %s Personal Access Token (Enter to cancel): ", host))
		if sErr == nil && tok != "" {
			if strings.Contains(strings.ToLower(host), "gitlab") {
				if _, gErr := services.ImportFromGitLab(db, ctx, user.ID, tok); gErr == nil {
					if u, sec, _, rErr := services.ResolveCredentialForURLWithUsername(db, ctx, user.ID, host, urlPath, requestedUser, repoDir); rErr == nil && sec != "" {
						return u, sec, true
					}
				}
			} else {
				if _, gErr := services.ImportFromGitHub(db, ctx, user.ID, tok); gErr == nil {
					if u, sec, _, rErr := services.ResolveCredentialForURLWithUsername(db, ctx, user.ID, host, urlPath, requestedUser, repoDir); rErr == nil && sec != "" {
						return u, sec, true
					}
				}
			}
		}
		return "", "", false
	}

	// Non-TTY (e.g., VS Code Source Control or JetBrains Sync): open compact GUI --auth-picker dialog
	if services.LaunchDesktopAuthPicker(repoDir, host) == nil {
		u, sec, _, rErr := services.ResolveCredentialForURLWithUsername(db, ctx, uuid.Nil, host, urlPath, requestedUser, repoDir)
		if rErr == nil && sec != "" {
			return u, sec, true
		}
	}
	return "", "", false
}
