package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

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
	if skipPrompts || services.IsNonInteractiveEnv() {
		return nil, fmt.Errorf("no accounts configured. Add one with 'gitm account add' or 'gitm auth github'")
	}

	fmt.Println("\n  No GitMultiverse accounts configured yet — let's set up your first account:")
	idx, selErr := SelectOption("Choose setup method:", []string{
		"Paste GitHub / GitLab Personal Access Token (auto-fills profile & enables 403-free push)",
		"Auto-import existing local Git / SSH identities from this PC",
		"Create profile manually (SSH or local identity)",
	}, 0)
	if selErr != nil {
		return nil, selErr
	}

	switch idx {
	case 0:
		provIdx, pErr := SelectOption("Platform:", []string{"GitHub", "GitLab"}, 0)
		if pErr != nil {
			return nil, pErr
		}
		tok, tErr := InputPassword("Paste Personal Access Token (PAT):", true)
		if tErr != nil {
			return nil, tErr
		}
		if provIdx == 0 {
			res, impErr := services.ImportFromGitHub(db, ctx, user.ID, tok)
			if impErr != nil {
				return nil, impErr
			}
			fmt.Printf("  ✅ Imported %d GitHub account(s) & saved encrypted PAT.\n", res.AccountsCreated)
		} else {
			res, impErr := services.ImportFromGitLab(db, ctx, user.ID, tok)
			if impErr != nil {
				return nil, impErr
			}
			fmt.Printf("  ✅ Imported %d GitLab account(s) & saved encrypted PAT.\n", res.AccountsCreated)
		}
	case 1:
		added, sshCount, impErr := importLocalAccountsAndSSHCLI(ctx, db, user.ID)
		if impErr != nil {
			return nil, impErr
		}
		if added == 0 {
			fmt.Println("  No local Git accounts detected; switching to manual setup.")
			if err := createAccountInteractiveCLI(ctx, db, user.ID); err != nil {
				return nil, err
			}
		} else {
			fmt.Printf("  ✅ Imported %d local profile(s) and %d SSH key(s).\n", added, sshCount)
		}
	default:
		if err := createAccountInteractiveCLI(ctx, db, user.ID); err != nil {
			return nil, err
		}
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

func createAccountInteractiveCLI(ctx context.Context, db *gorm.DB, userID uuid.UUID) error {
	name, email, username, provider, isDefault, token, err := runAccountAddInteractive()
	if err != nil {
		return err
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
		return err
	}
	createDefaultPatternsForAccount(ctx, db, account.ID, username, email)
	if token != "" {
		if err := services.StorePAT(db, ctx, userID, account.ID, provider, username, token, "pat"); err != nil {
			fmt.Printf("  ⚠️  Account created, but could not save token: %v\n", err)
		}
	}
	return nil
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
func ensureAccountAuthInInit(ctx context.Context, db *gorm.DB, user *models.User, acc *models.Account, authMode string, skipPrompts bool) (bool, bool) {
	hasPAT := services.HasPAT(db, ctx, acc.ID)
	hasSSH := acc.SSHKeyID != nil

	if !hasPAT && strings.EqualFold(acc.Provider, models.ProviderGitHub) && acc.Username != "" {
		if tok, err := services.ImportGHTokenForAccount(acc.Username); err == nil && tok != "" {
			if services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "gh-cli") == nil {
				hasPAT = true
				fmt.Printf("  🔐 Imported active GitHub CLI token for %s\n", acc.Username)
			}
		}
	}

	if hasPAT || hasSSH || skipPrompts || services.IsNonInteractiveEnv() {
		return hasPAT, hasSSH
	}

	if strings.EqualFold(authMode, "pat") {
		if tok, err := InputPassword(fmt.Sprintf("Paste Personal Access Token for %s:", acc.Name), false); err == nil && tok != "" {
			if services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "pat") == nil {
				hasPAT = true
			}
		}
		return hasPAT, hasSSH
	}

	fmt.Printf("\n  ℹ️  '%s' does not have an HTTPS token or linked SSH key yet.\n", acc.Name)
	idx, err := SelectOption("Set up push auth now (so git push works on first try)?", []string{
		"Paste Personal Access Token (PAT) for HTTPS push",
		"Link an existing SSH key (~/.ssh)",
		"Skip for now (git push will prompt automatically when needed)",
	}, 0)
	if err != nil {
		return hasPAT, hasSSH
	}

	switch idx {
	case 0:
		tok, tErr := InputPassword(fmt.Sprintf("Enter PAT for %s (%s):", acc.Name, acc.Provider), false)
		if tErr == nil && tok != "" {
			if err := services.StorePAT(db, ctx, user.ID, acc.ID, acc.Provider, acc.Username, tok, "pat"); err == nil {
				hasPAT = true
				fmt.Println("  ✅ Encrypted PAT saved to vault.")
			}
		}
	case 1:
		_, _, _ = importLocalAccountsAndSSHCLI(ctx, db, user.ID)
		keys, kErr := repository.NewSSHKeyRepository(db).FindByUserID(ctx, user.ID)
		if kErr == nil && len(keys) > 0 {
			opts := make([]string, len(keys))
			for i, k := range keys {
				opts[i] = fmt.Sprintf("%s (%s)", k.Name, k.KeyType)
			}
			kIdx, sErr := SelectOption("Select SSH key to bind:", opts, 0)
			if sErr == nil {
				keyID := keys[kIdx].ID
				_ = db.WithContext(ctx).Model(&models.Account{}).Where("id = ?", acc.ID).Update("ssh_key_id", &keyID).Error
				acc.SSHKeyID = &keyID
				hasSSH = true
				fmt.Printf("  ✅ Linked SSH key '%s' to %s.\n", keys[kIdx].Name, acc.Name)
			}
		} else {
			fmt.Println("  No SSH keys found in ~/.ssh. Create one anytime via 'gitm ssh-key generate'.")
		}
	}
	return hasPAT, hasSSH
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

// confirmInteractiveSimple asks a single survey confirm with interrupt handling.
func confirmInteractiveSimple(msg string, def bool) bool {
	var ok bool
	if err := survey.AskOne(&survey.Confirm{Message: msg, Default: def}, &ok); err != nil {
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
				if repoDir != "" {
					if rootDir, ok := pkgGit.ResolveGitWorktreeRoot(repoDir); ok {
						_, _ = services.SwitchProfile(db, ctx, user.ID, chosenAcc.Name, services.ScopeLocal, rootDir)
					}
				}
			}
		}

		if chosenAcc != nil {
			// 1) Try stored PAT or gh CLI token first for the chosen account
			if pat, pErr := services.GetPAT(db, ctx, chosenAcc.ID); pErr == nil && pat != "" {
				u := chosenAcc.Username
				if u == "" {
					u = chosenAcc.Name
				}
				return u, pat, true
			}
			if strings.EqualFold(chosenAcc.Provider, models.ProviderGitHub) && chosenAcc.Username != "" {
				if ghTok, ghErr := services.ImportGHTokenForHostAndUser(host, chosenAcc.Username); ghErr == nil && ghTok != "" {
					_ = services.StorePAT(db, ctx, user.ID, chosenAcc.ID, chosenAcc.Provider, chosenAcc.Username, ghTok, "gh-cli")
					return chosenAcc.Username, ghTok, true
				}
			}
			// 2) Prompt masked PAT directly inside terminal (or open Desktop dialog)
			tok, sErr := services.ReadTTYSecret(ttyIn, ttyOut, fmt.Sprintf("Paste Personal Access Token for '%s' (or press Enter to cancel): ", chosenAcc.Name))
			if sErr == nil && tok != "" {
				if services.StorePAT(db, ctx, user.ID, chosenAcc.ID, chosenAcc.Provider, chosenAcc.Username, tok, "pat") == nil {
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
