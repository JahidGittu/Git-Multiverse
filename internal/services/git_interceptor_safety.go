package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/JahidGittu/Git-Multiverse/internal/models"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
)

var initFlagsTakingValue = map[string]bool{
	"-b":                 true,
	"--initial-branch":   true,
	"--template":         true,
	"--separate-git-dir": true,
	"--object-format":    true,
	"--ref-format":       true,
}

func resolveGitRepoDirFromArgs(fullArgs []string) string {
	dir, err := os.Getwd()
	if err != nil {
		dir = "."
	}
	for i := 0; i < len(fullArgs); i++ {
		arg := fullArgs[i]
		if arg == "-C" && i+1 < len(fullArgs) {
			next := fullArgs[i+1]
			if filepath.IsAbs(next) {
				dir = next
			} else {
				dir = filepath.Join(dir, next)
			}
			i++
			continue
		}
		if strings.HasPrefix(arg, "-C") && len(arg) > 2 {
			next := arg[2:]
			if filepath.IsAbs(next) {
				dir = next
			} else {
				dir = filepath.Join(dir, next)
			}
			continue
		}
		// Stop before subcommand positional arguments
		if !strings.HasPrefix(arg, "-") {
			break
		}
		if globalGitValueFlags[arg] && i+1 < len(fullArgs) {
			i++
		}
	}
	abs, absErr := filepath.Abs(dir)
	if absErr == nil {
		return abs
	}
	return dir
}

func parseInitTargetDir(fullArgs, initArgs []string) string {
	baseDir := resolveGitRepoDirFromArgs(fullArgs)
	for i := 0; i < len(initArgs); i++ {
		arg := initArgs[i]
		if arg == "--" {
			if i+1 < len(initArgs) && strings.TrimSpace(initArgs[i+1]) != "" {
				return joinRepoDir(baseDir, initArgs[i+1])
			}
			break
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.Contains(arg, "=") && initFlagsTakingValue[arg] && i+1 < len(initArgs) {
				i++
			}
			continue
		}
		return joinRepoDir(baseDir, arg)
	}
	return baseDir
}

func joinRepoDir(baseDir, target string) string {
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	abs, err := filepath.Abs(filepath.Join(baseDir, target))
	if err == nil {
		return abs
	}
	return filepath.Join(baseDir, target)
}

func hasFlagInArgs(args []string, flags ...string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f {
				return true
			}
		}
	}
	return false
}

func gitPassthroughOutput(args ...string) (string, error) {
	cmd := pkgGit.SafeReadOnlyWithBinary(resolveRealGitBinary(), "", args...)
	cmd.Env = append(cmd.Env, "GITM_PASSTHROUGH=1")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func resolveGitRepoTopLevel(fullArgs []string) string {
	workDir := resolveGitRepoDirFromArgs(fullArgs)
	if top, err := gitPassthroughOutput("-C", workDir, "rev-parse", "--show-toplevel"); err == nil && top != "" {
		return top
	}
	return workDir
}

func (gi *GitInterceptor) findActiveAccountsForInterceptor() []models.Account {
	if gi.db == nil {
		return nil
	}
	var accounts []models.Account
	gi.db.Where("is_active = ?", true).Order("is_default desc, name asc").Find(&accounts)
	return accounts
}

func (gi *GitInterceptor) findMatchedOrDefaultAccount(repoPath string, accounts []models.Account) *models.Account {
	if len(accounts) == 0 {
		return nil
	}
	if gi.db != nil {
		var rules []models.Pattern
		gi.db.Where("pattern_type = ? AND is_enabled = ?", models.PatternTypePath, true).Order("priority desc").Find(&rules)
		cleanRepo := filepath.ToSlash(strings.ToLower(filepath.Clean(repoPath)))
		for _, r := range rules {
			pat := filepath.ToSlash(strings.ToLower(strings.TrimSpace(r.Pattern)))
			trimmed := strings.TrimSuffix(strings.TrimSuffix(pat, "/**"), "/*")
			if trimmed != "" && strings.Contains(cleanRepo, trimmed) {
				for i := range accounts {
					if accounts[i].ID == r.AccountID {
						return &accounts[i]
					}
				}
			}
		}
	}
	return &accounts[0]
}

func pickAccountInteractiveTTY(accounts []models.Account, defaultIdx int, header string) *models.Account {
	inF, outF, closeFn, err := OpenInteractiveTTY()
	if err != nil {
		return nil
	}
	defer closeFn()

	_, _ = fmt.Fprintf(outF, "\n[GitMultiverse] %s\n", header)
	for i, acc := range accounts {
		tag := ""
		if i == defaultIdx {
			tag = " [default]"
		}
		_, _ = fmt.Fprintf(outF, "  [%d] %s <%s>%s\n", i+1, acc.Name, acc.Email, tag)
	}
	choice, rErr := ReadTTYLine(inF, outF, fmt.Sprintf("Select account [1-%d, Enter=%d]: ", len(accounts), defaultIdx+1))
	if rErr != nil || choice == "" {
		return &accounts[defaultIdx]
	}
	idx, convErr := strconv.Atoi(choice)
	if convErr != nil || idx < 1 || idx > len(accounts) {
		return &accounts[defaultIdx]
	}
	return &accounts[idx-1]
}

func askInteractiveTTYConfirm(prompt string, defaultYes bool) bool {
	inF, outF, closeFn, err := OpenInteractiveTTY()
	if err != nil {
		return false
	}
	defer closeFn()

	suffix := " [y/N]: "
	if defaultYes {
		suffix = " [Y/n]: "
	}
	ans, rErr := ReadTTYLine(inF, outF, prompt+suffix)
	if rErr != nil {
		return false
	}
	ans = strings.ToLower(strings.TrimSpace(ans))
	if ans == "" {
		return defaultYes
	}
	return ans == "y" || ans == "yes"
}

func (gi *GitInterceptor) completeInitCommand(fullArgs, initArgs []string) error {
	if gi.db == nil || gi.cfg == nil {
		return nil
	}
	accounts := gi.findActiveAccountsForInterceptor()
	if len(accounts) == 0 {
		return nil
	}

	repoPath := parseInitTargetDir(fullArgs, initArgs)
	matched := gi.findMatchedOrDefaultAccount(repoPath, accounts)
	defaultIdx := 0
	for i := range accounts {
		if matched != nil && accounts[i].ID == matched.ID {
			defaultIdx = i
			break
		}
	}

	selected := matched
	if !hasFlagInArgs(initArgs, "-q", "--quiet") && !IsNonInteractiveEnv() && len(accounts) > 1 {
		if picked := pickAccountInteractiveTTY(accounts, defaultIdx, "Choose Git account for this repository:"); picked != nil {
			selected = picked
		}
	}
	if selected == nil {
		return nil
	}
	if !gi.cfg.Features.AutoPermissions && selected == matched && len(accounts) == 1 {
		return nil
	}
	return gi.configureGitRepo(repoPath, selected)
}

// IsAgentStrictMode reports whether GITM_AGENT_STRICT=1 is active to block destructive git commands in AI agent sessions (R5).
func IsAgentStrictMode() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv("GITM_AGENT_STRICT")))
	return v == "1" || v == "true" || v == "yes"
}

// CheckAgentStrictCommand refuses destructive git commands (`push --force`, `reset --hard`, `clean -fd`, `commit --amend`)
// when GITM_AGENT_STRICT=1 is enabled in AI coding sessions (R5).
func CheckAgentStrictCommand(subcmd string, subArgs []string) error {
	switch strings.ToLower(strings.TrimSpace(subcmd)) {
	case "push":
		for _, a := range subArgs {
			if a == "--force" || a == "-f" || strings.HasPrefix(a, "--force=") {
				return fmt.Errorf("blocked 'git push %s' under GITM_AGENT_STRICT=1 (force-pushing history is disabled for agent sessions; unset GITM_AGENT_STRICT or run manually)", a)
			}
			// Force refspec syntax: +src:dst or +branch
			if strings.HasPrefix(a, "+") && len(a) > 1 {
				return fmt.Errorf("blocked force refspec 'git push %s' under GITM_AGENT_STRICT=1", a)
			}
		}
	case "reset":
		for _, a := range subArgs {
			if a == "--hard" {
				return fmt.Errorf("blocked 'git reset --hard' under GITM_AGENT_STRICT=1 (use 'gitm checkpoint save' + non-destructive restore instead)")
			}
		}
	case "clean":
		for _, a := range subArgs {
			if a == "--force" || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsRune(a, 'f')) {
				return fmt.Errorf("blocked 'git clean %s' under GITM_AGENT_STRICT=1 (destroying untracked files is disabled for agent sessions)", a)
			}
		}
	case "commit":
		for _, a := range subArgs {
			if a == "--amend" {
				return fmt.Errorf("blocked 'git commit --amend' under GITM_AGENT_STRICT=1 (create a new commit instead of rewriting history)")
			}
		}
	}
	return nil
}

func isPlaceholderEmail(email string) bool {
	low := strings.ToLower(strings.TrimSpace(email))
	if low == "" {
		return false // Empty local email inherits global config cleanly (P1-13)
	}
	if strings.HasPrefix(low, "your.email@") {
		return true
	}
	switch low {
	case "you@example.com", "your.email@example.com", "user@example.com", "email@example.com", "name@example.com", "your@email.com":
		return true
	}
	return false
}

func isMissingOrPlaceholderGitIdentity(name, email string) bool {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(email) == "" {
		return true
	}
	if isPlaceholderName(name) {
		return true
	}
	return isPlaceholderEmail(email)
}

func (gi *GitInterceptor) handleCommitCommand(fullArgs, commitArgs []string) error {
	repoPath := resolveGitRepoTopLevel(fullArgs)

	if gi.db != nil {
		name, _ := gitPassthroughOutput("-C", repoPath, "config", "user.name")
		email, _ := gitPassthroughOutput("-C", repoPath, "config", "user.email")
		if isMissingOrPlaceholderGitIdentity(name, email) {
			accounts := gi.findActiveAccountsForInterceptor()
			if len(accounts) > 0 {
				if !IsNonInteractiveEnv() {
					matched := gi.findMatchedOrDefaultAccount(repoPath, accounts)
					defaultIdx := 0
					for i := range accounts {
						if matched != nil && accounts[i].ID == matched.ID {
							defaultIdx = i
							break
						}
					}
					var selected *models.Account
					if picked := pickAccountInteractiveTTY(accounts, defaultIdx, "Repository Git identity is empty/placeholder — choose account before commit:"); picked != nil {
						selected = picked
					} else if HasDisplaySession() {
						if err := LaunchDesktopAuthPicker(repoPath, ""); err == nil {
							return gi.passthroughCommand(fullArgs)
						}
					}
					if selected != nil {
						_ = gi.configureGitRepo(repoPath, selected)
					}
				} else if !hasFlagInArgs(commitArgs, "-n", "--no-verify") {
					return fmt.Errorf("[GitMultiverse] blocked commit with placeholder/empty identity (%q <%s>). Run 'gitm use <account>' first", strings.TrimSpace(name), strings.TrimSpace(email))
				}
			}
		}
	}

	if !hasFlagInArgs(commitArgs, "-n", "--no-verify") {
		allowVal, _ := gitPassthroughOutput("-C", repoPath, "config", "--bool", "--get", "gitmultiverse.allowSensitive")
		if allowVal != "true" {
			if safety, sErr := InspectRepoPreCommitSafety(repoPath); sErr == nil && safety != nil {
				if len(safety.EnvFiles) > 0 || len(safety.LargeFiles) > 0 || len(safety.SecretFindings) > 0 {
					summaryLines := formatPreCommitSafetyLines(safety)
					if !IsNonInteractiveEnv() {
						_, outF, closeFn, ttyErr := OpenInteractiveTTY()
						if ttyErr == nil {
							_, _ = fmt.Fprintln(outF, "\n[GitMultiverse] Pre-commit safety warning:")
							for _, ln := range summaryLines {
								_, _ = fmt.Fprintln(outF, ln)
							}
							closeFn()
							if !askInteractiveTTYConfirm("Continue commit anyway?", false) {
								return fmt.Errorf("commit cancelled by pre-commit safety check (unstage or encrypt secrets with 'gitm env lock')")
							}
						} else {
							return fmt.Errorf("[GitMultiverse] blocked commit in non-TTY shell (%s). Encrypt secrets with 'gitm env lock' or unstage with 'git reset HEAD'", strings.Join(summaryLines, "; "))
						}
					} else {
						// Fail closed in non-interactive and CI shells
						return fmt.Errorf("[GitMultiverse] blocked commit in non-interactive shell (%s). Run 'gitm env lock' for .env files or unstage sensitive files", strings.Join(summaryLines, "; "))
					}
				}
			}
		}
	}

	return gi.passthroughCommand(fullArgs)
}

func formatPreCommitSafetyLines(safety *RepoSafetyReport) []string {
	var lines []string
	for _, f := range safety.EnvFiles {
		lines = append(lines, fmt.Sprintf("  • Sensitive file staged: %s", f))
	}
	for _, l := range safety.LargeFiles {
		lines = append(lines, fmt.Sprintf("  • Oversized file (>95MB): %s (%.1f MB)", l.File, float64(l.SizeBytes)/(1024*1024)))
	}
	for _, s := range safety.SecretFindings {
		lines = append(lines, fmt.Sprintf("  • Possible %s in %s:%d (%s)", s.RuleName, s.File, s.LineNum, s.Snippet))
	}
	return lines
}

func (gi *GitInterceptor) handlePushCommand(fullArgs, pushArgs []string) error {
	if !hasFlagInArgs(pushArgs, "--no-verify") {
		repoPath := resolveGitRepoTopLevel(fullArgs)
		allowVal, _ := gitPassthroughOutput("-C", repoPath, "config", "--bool", "--get", "gitmultiverse.allowSensitive")
		if allowVal != "true" {
			if safety, sErr := InspectRepoPrePushSafety(repoPath); sErr == nil && safety != nil {
				if len(safety.EnvFiles) > 0 || len(safety.LargeFiles) > 0 || len(safety.SecretFindings) > 0 {
					if !IsNonInteractiveEnv() {
						_, outF, closeFn, ttyErr := OpenInteractiveTTY()
						if ttyErr == nil {
							_, _ = fmt.Fprintln(outF, "\n[GitMultiverse] Pre-push blocker warning (GitHub GH013 / GH001):")
							for _, f := range safety.EnvFiles {
								_, _ = fmt.Fprintf(outF, "  • Unpushed sensitive file: %s\n", f)
							}
							for _, l := range safety.LargeFiles {
								_, _ = fmt.Fprintf(outF, "  • Unpushed oversized file (>95MB): %s\n", l.File)
							}
							for _, sec := range safety.SecretFindings {
								_, _ = fmt.Fprintf(outF, "  • Unpushed %s in %s:%d (%s)\n", sec.RuleName, sec.File, sec.LineNum, sec.Snippet)
							}
							_, _ = fmt.Fprintln(outF, "  Tip: Run 'gitm push' to safely scrub unpushed files from history while keeping them on disk.")
							closeFn()
							if !askInteractiveTTYConfirm("Push anyway?", false) {
								return fmt.Errorf("push cancelled by GitMultiverse safety check")
							}
						} else {
							return fmt.Errorf("[GitMultiverse] blocked push in non-TTY shell: unpushed sensitive/secret/large files detected (run 'gitm push' to scrub or 'gitm env lock' to encrypt .env)")
						}
					} else {
						return fmt.Errorf("[GitMultiverse] blocked push in non-interactive/CI shell: unpushed sensitive/secret or >95MB file detected (run 'gitm push' to scrub or 'gitm env lock' to encrypt .env)")
					}
				}
			}
		}
	}
	return gi.passthroughCommand(fullArgs)
}
