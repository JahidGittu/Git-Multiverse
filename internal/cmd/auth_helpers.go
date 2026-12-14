package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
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

// isGHCLIAvailableFn can be overridden in unit tests to verify both gh-present and no-gh UX paths.
var isGHCLIAvailableFn = func() bool {
	_, err := exec.LookPath("gh")
	return err == nil
}

// isGHCLIAvailable reports whether GitHub CLI (`gh`) is installed on PATH.
func isGHCLIAvailable() bool {
	return isGHCLIAvailableFn()
}

type signInMethodEntry struct {
	id    string
	label string
}

// buildSignInMethodOptions builds the ordered sign-in choices for a given host hint and gh availability.
func buildSignInMethodOptions(hintHost string, ghAvailable bool) []signInMethodEntry {
	lowHost := strings.ToLower(strings.TrimSpace(hintHost))
	isGitLabHint := strings.Contains(lowHost, "gitlab")

	var methods []signInMethodEntry
	if ghAvailable && !isGitLabHint {
		methods = append(methods, signInMethodEntry{
			id:    "gh-web",
			label: "Sign in with Browser via GitHub CLI ('gh') — fastest, no manual token",
		})
	}
	methods = append(methods,
		signInMethodEntry{
			id:    "pat",
			label: "Sign in with Personal Access Token (GitHub / GitLab — guided browser link)",
		},
		signInMethodEntry{
			id:    "device",
			label: "Sign in with GitHub Device Flow (OAuth App Client ID)",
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

// loginViaGHCLIAndImport runs interactive `gh auth login --web` for host, reads the fresh
// token, imports full profile/emails/orgs into GitMultiverse's encrypted vault, and returns the bound account.
func loginViaGHCLIAndImport(ctx context.Context, db *gorm.DB, user *models.User, host, hintUsername string) (*models.Account, error) {
	if !IsInteractiveTTY() {
		return nil, errNonInteractivePrompt("GitHub browser sign-in")
	}
	if !isGHCLIAvailable() {
		return nil, fmt.Errorf("GitHub CLI ('gh') is not installed on PATH; install from https://cli.github.com or use a Personal Access Token")
	}
	cleanHost := strings.TrimSpace(host)
	if cleanHost == "" || strings.EqualFold(cleanHost, "github") {
		cleanHost = "github.com"
	}

	uiInfo(fmt.Sprintf("Launching browser sign-in for %s via GitHub CLI ('gh')...", cleanHost))
	ghCmd := exec.Command("gh", "auth", "login", "--hostname", cleanHost, "--git-protocol", "https", "--web")
	ghCmd.Stdin = os.Stdin
	ghCmd.Stdout = os.Stdout
	ghCmd.Stderr = os.Stderr
	if err := ghCmd.Run(); err != nil {
		return nil, fmt.Errorf("GitHub browser sign-in did not complete: %w", err)
	}

	// Prefer hinted username if it was just signed in; otherwise fall back to newly active gh account.
	var tok string
	var tErr error
	if strings.TrimSpace(hintUsername) != "" {
		tok, tErr = services.ImportGHTokenForHostAndUser(cleanHost, hintUsername)
	}
	if tErr != nil || tok == "" {
		tok, tErr = services.ImportGHTokenForHostAndUser(cleanHost, "")
	}
	if tErr != nil || tok == "" {
		return nil, fmt.Errorf("browser sign-in finished, but could not read token from 'gh auth token': %v", tErr)
	}

	res, impErr := services.ImportFromGitHub(db, ctx, user.ID, tok)
	if impErr != nil {
		return nil, fmt.Errorf("%s", services.RedactSecretsFromText(impErr.Error(), tok))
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
	methods := buildSignInMethodOptions(hintHost, isGHCLIAvailable())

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
	case "gh-web":
		host := "github.com"
		if hintHost != "" && !strings.Contains(lowHost, "gitlab") {
			host = hintHost
		}
		return loginViaGHCLIAndImport(ctx, db, user, host, hintUsername)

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

	case "device":
		clientID, cErr := InputString("GitHub OAuth App Client ID:", "", true)
		if cErr != nil {
			return nil, cErr
		}
		df, dErr := services.StartGitHubDeviceFlow(clientID, nil)
		if dErr != nil {
			return nil, dErr
		}
		fmt.Println()
		uiInfo(fmt.Sprintf("Open: %s", uiCyan(df.VerificationURI)))
		uiInfo(fmt.Sprintf("Code: %s", uiBold(df.UserCode)))
		_ = services.OpenBrowserURL(df.VerificationURI)
		uiInfo("Waiting for browser authorization...")
		oauthToken, pErr := services.PollGitHubDeviceToken(ctx, clientID, df)
		if pErr != nil {
			return nil, pErr
		}
		res, impErr := services.ImportFromGitHub(db, ctx, user.ID, oauthToken.AccessToken)
		if impErr != nil {
			return nil, fmt.Errorf("%s", services.RedactSecretsFromText(impErr.Error(), oauthToken.AccessToken))
		}
		uiSuccess(fmt.Sprintf("Authorized & connected %s!", uiBold(res.PrimaryAccountName)))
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
	account := &models.Account{
		UserID:      userID,
		Name:        name,
		DisplayName: name,
		Email:       email,
		Username:    username,
		Provider:    provider,
		AccountType: models.AccountTypePersonal,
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
	if strings.EqualFold(acc.Provider, models.ProviderGitHub) && isGHCLIAvailable() {
		authChoices = append(authChoices, "Sign in with Browser via GitHub CLI ('gh') — 1-click web login")
		authIDs = append(authIDs, "gh-web")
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
	case "gh-web":
		if _, gErr := loginViaGHCLIAndImport(ctx, db, user, "github.com", acc.Username); gErr == nil {
			hasPAT = services.HasPAT(db, ctx, acc.ID)
			if !hasPAT && acc.Username != "" {
				if tok, tErr := services.ImportGHTokenForAccount(acc.Username); tErr == nil && tok != "" {
					if services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "gh-cli") == nil {
						hasPAT = true
					}
				}
			}
		} else {
			if IsInterrupt(gErr) {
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
