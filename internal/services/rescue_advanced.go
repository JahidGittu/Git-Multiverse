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
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	reGH013Path    = regexp.MustCompile(`(?i)path:\s*["']?([^\s"':]+)["']?`)
	reGH001File    = regexp.MustCompile(`(?i)File\s+([^\s]+)\s+is\s+[0-9.]+\s*MB`)
	reSAMLAuthURL  = regexp.MustCompile(`https://github\.com/orgs/[^\s"']+`)
	reSSHPort22Err = regexp.MustCompile(`(?i)(?:ssh:\s*connect to host\s+[^\s]+\s+port 22|port 22:\s*(?:Connection timed out|Connection refused|Network is unreachable))`)
)

// DiagnoseExtendedGitErrors identifies actionable non-auth and advanced GitHub/Git blockers from command stderr.
func DiagnoseExtendedGitErrors(trimmed, lowerTrim string) []RescueDiagnosis {
	var extra []RescueDiagnosis

	if strings.Contains(lowerTrim, "gh013") ||
		strings.Contains(lowerTrim, "push protection") ||
		strings.Contains(lowerTrim, "push declined due to repository rule violations") {
		secretPath := ""
		if m := reGH013Path.FindStringSubmatch(trimmed); len(m) == 2 {
			secretPath = strings.TrimSpace(m[1])
		}
		params := map[string]string{}
		if secretPath != "" {
			params["file"] = secretPath
		}
		extra = append(extra, RescueDiagnosis{
			ID:          "error-gh013-secret",
			Severity:    "critical",
			Title:       "Push blocked by GitHub Secret Scanning (GH013)",
			RootCause:   "An unpushed commit contains a secret token or API key pattern that GitHub Push Protection blocks.",
			Explanation: "Deleting the file in a new commit will NOT unblock push because the secret remains in unpushed commit history. Scrub it cleanly from unpushed commits while keeping the file on disk.",
			FixID:       "scrub-unpushed-secret",
			FixLabel:    "Scrub Unpushed Secret (Keep Disk File)",
			FixCommand:  "gitm push",
			Params:      params,
		})
	}

	if strings.Contains(lowerTrim, "gh001") ||
		strings.Contains(lowerTrim, "exceeds github's file size limit") ||
		strings.Contains(lowerTrim, "large files detected") {
		largePath := ""
		if m := reGH001File.FindStringSubmatch(trimmed); len(m) == 2 {
			largePath = strings.TrimSpace(m[1])
		}
		params := map[string]string{}
		if largePath != "" {
			params["file"] = largePath
		}
		extra = append(extra, RescueDiagnosis{
			ID:          "error-gh001-large-file",
			Severity:    "critical",
			Title:       "Push rejected — file exceeds GitHub 100 MB limit (GH001)",
			RootCause:   "GitHub rejects any blob 100 MB or larger committed in unpushed history.",
			Explanation: "Unstage and remove the oversized file from unpushed history (keeping your local copy on disk) and add it to .gitignore.",
			FixID:       "unstage-large-file",
			FixLabel:    "Remove Large File From Unpushed Commits",
			FixCommand:  "git rm --cached && add to .gitignore",
			Params:      params,
		})
	}

	if strings.Contains(lowerTrim, "index.lock") || strings.Contains(lowerTrim, "another git process seems to be running") {
		extra = append(extra, RescueDiagnosis{
			ID:          "error-index-lock",
			Severity:    "warning",
			Title:       "Repository locked by stale .git/index.lock",
			RootCause:   "A crashed editor or previous Git command left behind a lock file blocking new commits, pulls, or checkouts.",
			Explanation: "Once no active Git process is running, removing the stale index.lock unblocks the repository immediately.",
			FixID:       "clear-index-lock",
			FixLabel:    "Clear Stale index.lock",
			FixCommand:  "rm -f .git/index.lock",
		})
	}

	if strings.Contains(lowerTrim, "saml enforcement") ||
		strings.Contains(lowerTrim, "protected by organization saml") ||
		strings.Contains(lowerTrim, "enabled or enforced saml sso") {
		ssoURL := ""
		if m := reSAMLAuthURL.FindString(trimmed); m != "" {
			ssoURL = m
		}
		exp := "Your personal token is valid, but your organization requires you to authorize it for SAML SSO on GitHub."
		if ssoURL != "" {
			exp += " Open this link to authorize: " + ssoURL
		}
		params := map[string]string{}
		if ssoURL != "" {
			params["url"] = ssoURL
		}
		extra = append(extra, RescueDiagnosis{
			ID:          "error-saml-sso",
			Severity:    "critical",
			Title:       "Token requires Organization SAML SSO authorization",
			RootCause:   "GitHub blocked access because the token/SSH key has not been SSO-authorized by the org yet.",
			Explanation: exp,
			FixCommand:  "Open GitHub -> Settings -> Developer settings -> Tokens -> Configure SSO -> Authorize",
			Params:      params,
		})
	}

	if strings.Contains(lowerTrim, "gh006") ||
		strings.Contains(lowerTrim, "protected branch") ||
		strings.Contains(lowerTrim, "not allowed to push code to protected branches") ||
		strings.Contains(lowerTrim, "changes must be made through a pull request") ||
		strings.Contains(lowerTrim, "required status check") {
		extra = append(extra, RescueDiagnosis{
			ID:          "error-protected-branch",
			Severity:    "critical",
			Title:       "Push blocked by repository branch protection rules",
			RootCause:   "Your credentials succeeded, but GitHub/GitLab prohibits direct pushes to this protected branch.",
			Explanation: "Create a feature branch and push a Pull Request / Merge Request instead of pushing directly to the protected branch.",
			FixCommand:  "git switch -c feat/my-change && git push -u origin HEAD",
		})
	}

	if strings.Contains(lowerTrim, "resource not accessible by personal access token") ||
		strings.Contains(lowerTrim, "you are not allowed to push code to this project") ||
		strings.Contains(lowerTrim, "you are not allowed to upload code") ||
		strings.Contains(lowerTrim, "deploy keys are not allowed to push") {
		extra = append(extra, RescueDiagnosis{
			ID:          "error-pat-scope-or-role",
			Severity:    "critical",
			Title:       "Token scope or project role cannot push to this repository",
			RootCause:   "The server authenticated your login, but the token lacks write scope or your member role lacks push permissions.",
			Explanation: "For GitHub Fine-grained PATs grant 'Contents: Read and write' on this repository; for GitLab grant 'write_repository' (and verify Developer/Maintainer role or writable deploy key).",
			FixID:       "bind-account-https",
			FixLabel:    "Switch Account or Update Token",
			FixCommand:  "gitm account credential set <account>",
		})
	}

	if strings.Contains(lowerTrim, "without `workflow` scope") || strings.Contains(lowerTrim, "create or update workflow") {
		extra = append(extra, RescueDiagnosis{
			ID:          "error-workflow-scope",
			Severity:    "critical",
			Title:       "Push to .github/workflows refused — missing 'workflow' scope",
			RootCause:   "Your saved GitHub token does not include the 'workflow' permission required to push CI workflow files.",
			Explanation: "Upgrade token permissions directly via 'gitm auth refresh -s workflow' (or open Accounts & Rules -> Permissions in the desktop app).",
			FixID:       "bind-account-https",
			FixLabel:    "Update Token With Workflow Scope",
			FixCommand:  "gitm auth refresh -s workflow",
		})
	}

	if strings.Contains(lowerTrim, "filename too long") ||
		strings.Contains(lowerTrim, "would be replaced by crlf") ||
		strings.Contains(lowerTrim, "lf will be replaced by crlf") {
		extra = append(extra, RescueDiagnosis{
			ID:          "error-longpaths-crlf",
			Severity:    "warning",
			Title:       "Windows long paths or CRLF line-ending ghost diffs detected",
			RootCause:   "Windows defaults to 260-char paths (core.longpaths=false) or line-ending normalization mismatches.",
			Explanation: "Enable core.longpaths=true and core.filemode=false safely to eliminate path truncation and fake diffs.",
			FixID:       "enable-longpaths-crlf-fix",
			FixLabel:    "Fix Long Paths & Ghost Diffs",
			FixCommand:  "git config --global core.longpaths true && git config core.filemode false",
		})
	}

	if strings.Contains(lowerTrim, "you are not currently on a branch") ||
		strings.Contains(lowerTrim, "detached head") ||
		strings.Contains(lowerTrim, "head detached at") {
		extra = append(extra, RescueDiagnosis{
			ID:          "error-detached-head",
			Severity:    "warning",
			Title:       "Repository is in detached HEAD state",
			RootCause:   "You checked out a commit or tag directly instead of a branch, so new commits could become orphaned.",
			Explanation: "Create and switch to a recovery branch pointing to your current HEAD so no commits are lost.",
			FixID:       "reattach-head",
			FixLabel:    "Save Commits Onto Safe Branch",
			FixCommand:  "git switch -c rescue-head",
		})
	}

	if reSSHPort22Err.MatchString(trimmed) {
		extra = append(extra, RescueDiagnosis{
			ID:          "error-ssh-port22",
			Severity:    "warning",
			Title:       "SSH port 22 blocked by network/firewall",
			RootCause:   "Your network, VPN, or firewall blocks outbound SSH traffic on port 22.",
			Explanation: "GitHub serves SSH cleanly over HTTPS port 443 via ssh.github.com. Enable the port 443 SSH fallback rule.",
			FixID:       "enable-ssh-port443",
			FixLabel:    "Switch GitHub SSH to Port 443",
			FixCommand:  "Host github.com -> Hostname ssh.github.com Port 443",
		})
	}

	return extra
}

// ApplyExtendedRescueFix handles advanced safety, signing, sync, and OS workaround fixes.
func ApplyExtendedRescueFix(db *gorm.DB, ctx context.Context, userID uuid.UUID, absPath, fixID string, params map[string]string, res *RescueFixResult) (bool, error) {
	switch fixID {
	case "clear-index-lock":
		removed, err := ClearStaleIndexLock(absPath)
		if err != nil {
			return true, err
		}
		res.ActionsTaken = append(res.ActionsTaken, "Removed stale lock "+removed)
		res.Summary = "Cleared stale .git/index.lock — repository unlocked."
		return true, nil

	case "scrub-unpushed-secret":
		targets := []string{}
		if params != nil && strings.TrimSpace(params["file"]) != "" {
			targets = append(targets, strings.TrimSpace(params["file"]))
		} else if rep, sErr := InspectRepoPrePushSafety(absPath); sErr == nil && rep != nil {
			targets = append(targets, rep.EnvFiles...)
		}
		if len(targets) == 0 {
			return true, fmt.Errorf("specify file path or stage clean .env/.key targets to scrub")
		}
		for _, f := range targets {
			cleaned, err := ScrubUnpushedFile(absPath, f)
			if err != nil {
				return true, err
			}
			res.ActionsTaken = append(res.ActionsTaken, fmt.Sprintf("Scrubbed '%s' from unpushed history (kept disk copy & added to .gitignore)", cleaned))
		}
		res.Summary = fmt.Sprintf("Scrubbed %d sensitive file(s) from unpushed commits.", len(targets))
		return true, nil

	case "unstage-large-file":
		target := ""
		if params != nil {
			target = strings.TrimSpace(params["file"])
		}
		if target == "" {
			if rep, sErr := InspectRepoPrePushSafety(absPath); sErr == nil && rep != nil && len(rep.LargeFiles) > 0 {
				target = rep.LargeFiles[0].File
			}
		}
		if target == "" {
			return true, fmt.Errorf("specify large file path to remove from staging/unpushed commits")
		}
		_ = runGitNoErr(absPath, "rm", "--cached", "--ignore-unmatch", "--", target)
		if _, err := ScrubUnpushedFile(absPath, target); err != nil {
			// If nothing was in unpushed commits yet, unstaged + gitignore suffices
			appendIgnorePatternIfMissing(absPath, filepath.ToSlash(target))
		}
		res.ActionsTaken = append(res.ActionsTaken, "Removed oversized file '"+target+"' from Git index/unpushed history and added to .gitignore")
		res.Summary = "Removed oversized blob cleanly while keeping disk file."
		return true, nil

	case "enable-longpaths-crlf-fix":
		_, _ = HiddenCmd("git", "config", "--global", "core.longpaths", "true").CombinedOutput()
		if absPath != "" && IsGitRepositoryDir(absPath) {
			_, _ = runGitCombinedInDir(absPath, "config", "--local", "core.longpaths", "true")
			_, _ = runGitCombinedInDir(absPath, "config", "--local", "core.filemode", "false")
			_, _ = runGitCombinedInDir(absPath, "update-index", "--really-refresh", "-q")
		}
		res.ActionsTaken = append(res.ActionsTaken, "Enabled core.longpaths=true and core.filemode=false and refreshed index")
		res.Summary = "Configured long paths & ghost-diff protection."
		return true, nil

	case "reattach-head":
		targetBranch := "rescue-head"
		if params != nil && strings.TrimSpace(params["branch"]) != "" {
			targetBranch = strings.TrimSpace(params["branch"])
		}
		if out, err := runGitCombinedInDir(absPath, "switch", "-c", targetBranch); err != nil {
			return true, fmt.Errorf("create branch %s: %s (%w)", targetBranch, out, err)
		}
		res.ActionsTaken = append(res.ActionsTaken, "Switched detached HEAD onto branch '"+targetBranch+"'")
		res.Summary = "Reattached HEAD onto branch " + targetBranch + "."
		return true, nil

	case "sync-divergent":
		stashed := false
		if stOut, err := runGitCombinedInDir(absPath, "status", "--porcelain"); err == nil && strings.TrimSpace(stOut) != "" {
			if _, sErr := runGitCombinedInDir(absPath, "stash", "push", "-u", "-m", "gitmultiverse-sync"); sErr == nil {
				stashed = true
				res.ActionsTaken = append(res.ActionsTaken, "Temporarily stashed uncommitted local edits")
			}
		}
		if out, err := runGitCombinedInDir(absPath, "pull", "--rebase"); err != nil {
			return true, fmt.Errorf("pull --rebase stopped (resolve conflicts then run git rebase --continue): %s (%w)", out, err)
		}
		res.ActionsTaken = append(res.ActionsTaken, "Rebased branch cleanly onto remote upstream")
		if stashed {
			if out, pErr := runGitCombinedInDir(absPath, "stash", "pop"); pErr != nil {
				return true, fmt.Errorf("rebased, but git stash pop had conflicts: %s (%w)", out, pErr)
			}
			res.ActionsTaken = append(res.ActionsTaken, "Restored local uncommitted edits from stash")
		}
		res.Summary = "Branch synced cleanly with remote."
		return true, nil

	case "enable-ssh-signing":
		accName := ""
		if params != nil {
			accName = strings.TrimSpace(params["account"])
		}
		if err := applySSHCommitSigning(db, ctx, userID, absPath, accName, true, res); err != nil {
			return true, err
		}
		return true, nil

	case "disable-ssh-signing":
		if err := applySSHCommitSigning(db, ctx, userID, absPath, "", false, res); err != nil {
			return true, err
		}
		return true, nil

	case "enable-ssh-port443":
		if err := enableGitHubSSHPort443Config(); err != nil {
			return true, err
		}
		res.ActionsTaken = append(res.ActionsTaken, "Configured Host github.com -> ssh.github.com:443 in ~/.ssh/config")
		res.Summary = "Enabled GitHub SSH over HTTPS port 443."
		return true, nil

	default:
		return false, nil
	}
}

func runGitNoErr(repoDir string, args ...string) error {
	_, err := runGitCombinedInDir(repoDir, args...)
	return err
}

func applySSHCommitSigning(db *gorm.DB, ctx context.Context, userID uuid.UUID, absPath, accountName string, enable bool, res *RescueFixResult) error {
	scopeFlag := "--global"
	cfgTarget := "~/.gitconfig"
	dirArgs := []string{}
	if absPath != "" && IsGitRepositoryDir(absPath) {
		scopeFlag = "--local"
		cfgTarget = absPath
		dirArgs = []string{"-C", absPath}
	}

	if !enable {
		args := append(dirArgs, "config", scopeFlag, "commit.gpgsign", "false")
		if out, err := HiddenCmd("git", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("disable ssh signing: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		res.ActionsTaken = append(res.ActionsTaken, "Turned off commit.gpgsign in "+cfgTarget)
		res.Summary = "SSH commit signing turned off."
		return nil
	}

	pubKeyPath, pubKeyText, acc := resolveSSHSigningKey(db, ctx, userID, absPath, accountName)
	if pubKeyPath == "" {
		return fmt.Errorf("no SSH public key found for signing — generate or import an SSH key under Accounts & Rules first")
	}

	for _, kv := range [][2]string{
		{"gpg.format", "ssh"},
		{"user.signingkey", pubKeyPath},
		{"commit.gpgsign", "true"},
	} {
		args := append(append([]string{}, dirArgs...), "config", scopeFlag, kv[0], kv[1])
		if out, err := HiddenCmd("git", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("set %s: %s (%w)", kv[0], strings.TrimSpace(string(out)), err)
		}
	}
	res.ActionsTaken = append(res.ActionsTaken, fmt.Sprintf("Enabled SSH commit signing (user.signingkey=%s) in %s", filepath.Base(pubKeyPath), cfgTarget))

	if acc != nil && db != nil && strings.EqualFold(acc.Provider, models.ProviderGitHub) && strings.TrimSpace(pubKeyText) != "" {
		if pat, pErr := GetPAT(db, ctx, acc.ID); pErr == nil && pat != "" {
			title := "GitMultiverse Signing (" + runtime.GOOS + ")"
			if uErr := UploadSSHSigningKeyToGitHub(pat, title, pubKeyText); uErr == nil {
				res.ActionsTaken = append(res.ActionsTaken, "Uploaded SSH signing key to GitHub ('Verified' badge enabled)")
			}
		}
	}
	res.Summary = "Enabled SSH commit signing (Verified commits)."
	return nil
}

func resolveSSHSigningKey(db *gorm.DB, ctx context.Context, userID uuid.UUID, absPath, accountName string) (pubPath string, pubContent string, acc *models.Account) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", nil
	}
	sshDir := filepath.Join(home, ".ssh")

	if db != nil {
		var candidate models.Account
		found := false
		if accountName != "" {
			found = db.WithContext(ctx).Preload("SSHKey").Where("user_id = ? AND LOWER(name) = LOWER(?)", userID, accountName).First(&candidate).Error == nil
		}
		if !found && absPath != "" {
			if boundName := readGitConfigValue(absPath, "gitmultiverse.account"); boundName != "" {
				found = db.WithContext(ctx).Preload("SSHKey").Where("user_id = ? AND LOWER(name) = LOWER(?)", userID, boundName).First(&candidate).Error == nil
			}
		}
		if !found {
			found = db.WithContext(ctx).Preload("SSHKey").Where("user_id = ? AND is_default = ? AND is_active = ?", userID, true, true).First(&candidate).Error == nil
		}
		if found {
			acc = &candidate
			if candidate.SSHKey != nil && candidate.SSHKey.Name != "" {
				ensureSSHKeyMaterialOnDisk(candidate.SSHKey)
				p := filepath.Join(sshDir, candidate.SSHKey.Name+".pub")
				if raw, rErr := os.ReadFile(p); rErr == nil {
					return p, strings.TrimSpace(string(raw)), acc
				}
				if candidate.SSHKey.PublicKey != "" {
					_ = os.MkdirAll(sshDir, 0700)
					if os.WriteFile(p, []byte(strings.TrimSpace(candidate.SSHKey.PublicKey)+"\n"), 0644) == nil {
						return p, strings.TrimSpace(candidate.SSHKey.PublicKey), acc
					}
				}
			}
		}
	}

	// Fallback to any existing standard .pub key in ~/.ssh
	for _, fallback := range []string{"id_ed25519.pub", "id_ecdsa.pub", "id_rsa.pub"} {
		p := filepath.Join(sshDir, fallback)
		if raw, rErr := os.ReadFile(p); rErr == nil {
			return p, strings.TrimSpace(string(raw)), acc
		}
	}
	entries, _ := os.ReadDir(sshDir)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".pub") {
			p := filepath.Join(sshDir, e.Name())
			if raw, rErr := os.ReadFile(p); rErr == nil {
				return p, strings.TrimSpace(string(raw)), acc
			}
		}
	}
	return "", "", acc
}

func enableGitHubSSHPort443Config() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		return err
	}
	cfgPath := filepath.Join(sshDir, "config")
	rawBytes, _ := os.ReadFile(cfgPath)
	content := string(rawBytes)
	const marker = "# GitMultiverse: github-port443"
	if strings.Contains(content, marker) {
		return nil
	}
	block := "\n" + marker + "\nHost github.com\n    Hostname ssh.github.com\n    Port 443\n    User git\n"
	updated := strings.TrimRight(content, "\r\n") + block
	return os.WriteFile(cfgPath, []byte(updated), 0600)
}

// PreviewExtendedConfigMutation provides Before -> After config transparency for new v2.3.0 rescues.
func PreviewExtendedConfigMutation(absRepo, localCfgFile, actionKind string, readBeforeLocal, readBeforeGlobal func(string) string) (*ConfigPreviewResult, bool) {
	switch actionKind {
	case "clear-index-lock":
		return &ConfigPreviewResult{
			ActionTitle: "Clear Stale .git/index.lock",
			Summary:     "Checks that no live Git process is active and safely removes the orphaned lock file.",
			Changes: []ConfigChangeEntry{{
				TargetFile: filepath.Join(absRepo, ".git", "index.lock"),
				Key:        "lock file",
				Before:     "Exists (blocking Git operations)",
				After:      "(removed)",
			}},
			UndoNote: "No commits or tracked files are modified.",
		}, true

	case "enable-ssh-signing":
		return &ConfigPreviewResult{
			ActionTitle: "Enable SSH Commit Signing (Verified Badge)",
			Summary:     "Signs every commit cryptographically with your account SSH key and uploads the signing key to GitHub if connected.",
			Changes: []ConfigChangeEntry{
				{TargetFile: localCfgFile, Key: "gpg.format", Before: readBeforeLocal("gpg.format"), After: "ssh"},
				{TargetFile: localCfgFile, Key: "user.signingkey", Before: readBeforeLocal("user.signingkey"), After: "~/.ssh/<account-key>.pub"},
				{TargetFile: localCfgFile, Key: "commit.gpgsign", Before: readBeforeLocal("commit.gpgsign"), After: "true"},
			},
			UndoNote: "Toggle off anytime in Identity & Auth without affecting commit history.",
		}, true

	case "disable-ssh-signing":
		return &ConfigPreviewResult{
			ActionTitle: "Disable SSH Commit Signing",
			Summary:     "Turns off automatic SSH commit signing in this repository.",
			Changes: []ConfigChangeEntry{
				{TargetFile: localCfgFile, Key: "commit.gpgsign", Before: readBeforeLocal("commit.gpgsign"), After: "false"},
			},
			UndoNote: "Turn back on anytime in one click.",
		}, true

	case "enable-longpaths-crlf-fix":
		return &ConfigPreviewResult{
			ActionTitle: "Fix Long Paths & Ghost File-Mode Diffs",
			Summary:     "Enables core.longpaths globally and turns off spurious file-mode diffs locally.",
			Changes: []ConfigChangeEntry{
				{TargetFile: "~/.gitconfig", Key: "core.longpaths", Before: readBeforeGlobal("core.longpaths"), After: "true"},
				{TargetFile: localCfgFile, Key: "core.filemode", Before: readBeforeLocal("core.filemode"), After: "false"},
			},
			UndoNote: "Never modifies or discards uncommitted working tree code.",
		}, true

	case "enable-ssh-port443":
		return &ConfigPreviewResult{
			ActionTitle: "Route GitHub SSH Over HTTPS Port 443",
			Summary:     "Adds an ssh.github.com:443 rule in ~/.ssh/config so networks blocking port 22 work cleanly.",
			Changes: []ConfigChangeEntry{
				{TargetFile: "~/.ssh/config", Key: "Host github.com -> Port", Before: "22 (default)", After: "ssh.github.com:443"},
			},
			UndoNote: "Remove the # GitMultiverse: github-port443 block from ~/.ssh/config anytime.",
		}, true

	default:
		return nil, false
	}
}
