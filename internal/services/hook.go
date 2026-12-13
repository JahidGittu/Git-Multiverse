package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	hookBlockStart = "# >>> GitMultiverse Pre-Commit Hook >>>"
	hookBlockEnd   = "# <<< GitMultiverse Pre-Commit Hook <<<"
)

const preCommitHookBlock = hookBlockStart + `
# GitMultiverse Pre-Commit Identity Validator
# Chains local repo hooks safely across worktrees/submodules and blocks wrong or placeholder author emails

# Preserve and execute repository-local pre-commit hook first when active via global core.hooksPath
LOCAL_COMMON_DIR=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || git rev-parse --git-common-dir 2>/dev/null || echo ".git")
LOCAL_HOOK="$LOCAL_COMMON_DIR/hooks/pre-commit"
if [ -z "$GITM_HOOK_CHAIN" ] && [ -f "$LOCAL_HOOK" ] && [ -x "$LOCAL_HOOK" ] && [ "$LOCAL_HOOK" != "$0" ]; then
    GITM_HOOK_CHAIN=1 "$LOCAL_HOOK" "$@" || exit $?
fi

CONFIGURED_EMAIL="${GIT_AUTHOR_EMAIL:-${GIT_COMMITTER_EMAIL:-$(git config user.email)}}"
CONFIGURED_NAME="${GIT_AUTHOR_NAME:-${GIT_COMMITTER_NAME:-$(git config user.name)}}"

if [ -z "$CONFIGURED_EMAIL" ]; then
    echo ""
    echo "  [GitMultiverse] ERROR: No Git name or email is configured for this repository."
    echo "  Run: gitm use <account>"
    echo ""
    exit 1
fi

EMAIL_LOWER=$(printf '%s' "$CONFIGURED_EMAIL" | tr '[:upper:]' '[:lower:]')
NAME_LOWER=$(printf '%s' "$CONFIGURED_NAME" | tr '[:upper:]' '[:lower:]')
case "$EMAIL_LOWER" in
    your.email@*|*@example.com|*@example.org)
        echo ""
        echo "  [GitMultiverse] ERROR: Refusing commit with placeholder email <$CONFIGURED_EMAIL>."
        echo "  Run: gitm use <account>"
        echo ""
        exit 1
        ;;
esac
if [ "$NAME_LOWER" = "your name" ]; then
    echo ""
    echo "  [GitMultiverse] ERROR: Refusing commit with placeholder author 'Your Name'."
    echo "  Run: gitm use <account>"
    echo ""
    exit 1
fi

IGNORE_MISMATCH=$(git config --bool --get gitmultiverse.ignoreMismatch 2>/dev/null || true)
ALLOW_ACCT=$(git config --get gitmultiverse.allowAccount 2>/dev/null || true)
CURRENT_ACCT=$(git config --get gitmultiverse.account 2>/dev/null || true)
IS_ALLOWED=0
if [ "$IGNORE_MISMATCH" = "true" ]; then
    IS_ALLOWED=1
elif [ -n "$ALLOW_ACCT" ]; then
    ALLOW_LOWER=$(printf '%s' "$ALLOW_ACCT" | tr '[:upper:]' '[:lower:]')
    CURRENT_ACCT_LOWER=$(printf '%s' "$CURRENT_ACCT" | tr '[:upper:]' '[:lower:]')
    if [ "$ALLOW_LOWER" = "$EMAIL_LOWER" ] || { [ -n "$CURRENT_ACCT_LOWER" ] && [ "$ALLOW_LOWER" = "$CURRENT_ACCT_LOWER" ]; }; then
        IS_ALLOWED=1
    fi
fi

if [ "$IS_ALLOWED" -eq 0 ] && command -v gitm >/dev/null 2>&1; then
    REMOTE_URL=$(git config --get remote.origin.url 2>/dev/null || git config --get-regexp '^remote\..+\.url$' 2>/dev/null | head -n1 | awk '{print $2}')
    if [ -n "$REMOTE_URL" ]; then
        DETECTED=$(gitm detect --strict --format email -- "$REMOTE_URL" 2>/dev/null)
        DETECTED_LOWER=$(printf '%s' "$DETECTED" | tr '[:upper:]' '[:lower:]')
        if [ -n "$DETECTED_LOWER" ] && [ "$DETECTED_LOWER" != "$EMAIL_LOWER" ]; then
            echo ""
            echo "  [GitMultiverse] WARNING: Commit email mismatch detected!"
            echo "  Current:  $CONFIGURED_NAME <$CONFIGURED_EMAIL>"
            echo "  Expected: $DETECTED"
            echo ""
            echo "  To switch account:  gitm use <account>"
            echo "  To keep as collab:  git config --local gitmultiverse.ignoreMismatch true"
            echo "  To commit anyway:   git commit --no-verify"
            echo ""
            exit 1
        fi
    fi
fi

ALLOW_SENSITIVE=$(git config --bool --get gitmultiverse.allowSensitive 2>/dev/null)
if [ "$ALLOW_SENSITIVE" != "true" ]; then
    STAGED_FILES=$(git diff --cached --name-only --diff-filter=ACMR 2>/dev/null)
    OLD_IFS="$IFS"
    IFS='
'
    for f in $STAGED_FILES; do
        BASE=$(basename "$f")
        case "$BASE" in
            .env|.env.*)
                case "$BASE" in
                    *.example|*.sample|*.template) ;;
                    *.gitm|*.sealed)
                        BLOB=$(git show ":$f" 2>/dev/null || true)
                        case "$BLOB" in
                            *"GITM-VAULT-VER=1"*|*"BEGIN AGE ENCRYPTED FILE"*) ;;
                            *)
                                echo ""
                                echo "  [GitMultiverse] ERROR: Unencrypted '$f' staged! Encrypt cleanly first: gitm env lock"
                                echo "  Unstage: git rm --cached \"$f\"  |  Bypass once: git commit --no-verify"
                                echo ""
                                IFS="$OLD_IFS"
                                exit 1
                                ;;
                        esac
                        ;;
                    *)
                        echo ""
                        echo "  [GitMultiverse] WARNING: Sensitive .env file staged: $f"
                        echo "  Encrypt safely: gitm env lock  |  Unstage: git rm --cached \"$f\"  |  Bypass once: git commit --no-verify"
                        echo "  Allow permanently: git config --local gitmultiverse.allowSensitive true"
                        echo ""
                        IFS="$OLD_IFS"
                        exit 1
                        ;;
                esac
                ;;
            *.pem|*.p12|*.pfx|id_rsa|id_ed25519|id_ecdsa|.master_key)
                echo ""
                echo "  [GitMultiverse] WARNING: Private key / secret file staged: $f"
                echo "  Unstage: git rm --cached \"$f\"  |  Bypass once: git commit --no-verify"
                echo ""
                IFS="$OLD_IFS"
                exit 1
                ;;
        esac
    done
    IFS="$OLD_IFS"
fi
` + hookBlockEnd + "\n"

// PreCommitHookScript returns the standalone pre-commit hook script with shebang.
func PreCommitHookScript() string {
	return "#!/bin/sh\n" + preCommitHookBlock
}

// GlobalHooksDir returns the global hooks path (~/.config/git/hooks).
func GlobalHooksDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "git", "hooks"), nil
}

func resolveRepoHooksDir(repoPath string) (string, error) {
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		return "", err
	}
	if out, gErr := HiddenCmd("git", "-C", absPath, "rev-parse", "--path-format=absolute", "--git-common-dir").Output(); gErr == nil {
		commonDir := strings.TrimSpace(string(out))
		if commonDir != "" {
			hooksDir := filepath.Join(commonDir, "hooks")
			_ = os.MkdirAll(hooksDir, 0755)
			return hooksDir, nil
		}
	}
	hooksDir := filepath.Join(absPath, ".git", "hooks")
	if _, sErr := os.Stat(hooksDir); os.IsNotExist(sErr) {
		return "", fmt.Errorf("not a git repository (no .git/hooks directory): %s", absPath)
	}
	return hooksDir, nil
}

// InstallRepoPreCommitHook installs the GitMultiverse pre-commit block into <repo>'s resolved hooks/pre-commit.
func InstallRepoPreCommitHook(repoPath string) error {
	hooksDir, err := resolveRepoHooksDir(repoPath)
	if err != nil {
		return err
	}
	return installHookIntoFile(filepath.Join(hooksDir, "pre-commit"))
}

// RemoveRepoPreCommitHook removes only the GitMultiverse block from <repo>'s hooks/pre-commit.
func RemoveRepoPreCommitHook(repoPath string) error {
	hooksDir, err := resolveRepoHooksDir(repoPath)
	if err != nil {
		return nil
	}
	return removeHookFromFile(filepath.Join(hooksDir, "pre-commit"))
}

// IsRepoHookInstalled reports whether the GitMultiverse pre-commit hook is installed in repoPath.
func IsRepoHookInstalled(repoPath string) bool {
	hooksDir, err := resolveRepoHooksDir(repoPath)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(hooksDir, "pre-commit"))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), hookBlockStart) || strings.Contains(string(data), "GitMultiverse")
}

// InstallGlobalPreCommitHook installs the pre-commit hook into ~/.config/git/hooks
// and sets global git config core.hooksPath without clobbering a custom existing hooksPath.
func InstallGlobalPreCommitHook() error {
	hooksDir, err := GlobalHooksDir()
	if err != nil {
		return err
	}

	if curOut, cErr := HiddenCmd("git", "config", "--global", "--get", "core.hooksPath").Output(); cErr == nil {
		curClean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(string(curOut))))
		targetClean := filepath.ToSlash(filepath.Clean(hooksDir))
		if curClean != "" && !strings.EqualFold(curClean, targetClean) {
			return fmt.Errorf("global core.hooksPath is already set to %q; refusing to overwrite your custom hooks directory (add GitMultiverse hook manually or install per repo instead)", curClean)
		}
	}

	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		return fmt.Errorf("failed to create hooks directory: %w", err)
	}

	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := installHookIntoFile(hookPath); err != nil {
		return err
	}

	slashHooksDir := filepath.ToSlash(hooksDir)
	if out, err := HiddenCmd("git", "config", "--global", "core.hooksPath", slashHooksDir).CombinedOutput(); err != nil {
		return fmt.Errorf("installed hook file, but failed to configure core.hooksPath: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// RemoveGlobalPreCommitHook removes the GitMultiverse block from the global hook
// and unsets core.hooksPath if it points to GitMultiverse's hooks directory and is otherwise empty.
func RemoveGlobalPreCommitHook() error {
	hooksDir, err := GlobalHooksDir()
	if err != nil {
		return err
	}
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := removeHookFromFile(hookPath); err != nil {
		return err
	}

	curOut, err := HiddenCmd("git", "config", "--global", "--get", "core.hooksPath").Output()
	if err == nil {
		cur := filepath.ToSlash(filepath.Clean(strings.TrimSpace(string(curOut))))
		target := filepath.ToSlash(filepath.Clean(hooksDir))
		if strings.EqualFold(cur, target) {
			entries, readErr := os.ReadDir(hooksDir)
			if readErr == nil && len(entries) == 0 {
				_ = HiddenCmd("git", "config", "--global", "--unset", "core.hooksPath").Run()
			}
		}
	}
	return nil
}

// IsGlobalHookInstalled checks both that ~/.config/git/hooks/pre-commit has GitMultiverse
// and that git global core.hooksPath points to it.
func IsGlobalHookInstalled() bool {
	hooksDir, err := GlobalHooksDir()
	if err != nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(hooksDir, "pre-commit"))
	if err != nil || !strings.Contains(string(data), "GitMultiverse") {
		return false
	}
	curOut, err := HiddenCmd("git", "config", "--global", "--get", "core.hooksPath").Output()
	if err != nil {
		return false
	}
	cur := filepath.ToSlash(filepath.Clean(strings.TrimSpace(string(curOut))))
	target := filepath.ToSlash(filepath.Clean(hooksDir))
	return strings.EqualFold(cur, target)
}

func installHookIntoFile(hookPath string) error {
	if data, err := os.ReadFile(hookPath); err == nil {
		content := strings.ReplaceAll(string(data), "\r\n", "\n")
		if strings.Contains(content, hookBlockStart) {
			return nil
		}
		if strings.HasPrefix(content, "#!") {
			firstNL := strings.IndexByte(content, '\n')
			shebangLine := content
			rest := ""
			if firstNL >= 0 {
				shebangLine = content[:firstNL]
				rest = content[firstNL+1:]
			}
			isPOSIXShell := strings.Contains(shebangLine, "/bin/sh") ||
				strings.Contains(shebangLine, "/bin/bash") ||
				strings.Contains(shebangLine, "env sh") ||
				strings.Contains(shebangLine, "env bash")
			if isPOSIXShell {
				// Inject right after the shebang so GitMultiverse validates identity BEFORE existing exit/exec lines.
				combined := shebangLine + "\n\n" + preCommitHookBlock
				if strings.TrimSpace(rest) != "" {
					combined += "\n" + rest
				}
				if err := os.WriteFile(hookPath, []byte(combined), 0755); err != nil {
					return fmt.Errorf("failed to update hook: %w", err)
				}
				return nil
			}
			return fmt.Errorf("existing hook at %s uses a non-shell interpreter; preserving it untouched", hookPath)
		}
		if !strings.HasSuffix(content, "\n") && content != "" {
			content += "\n"
		}
		combined := "#!/bin/sh\n" + preCommitHookBlock + "\n" + content
		if err := os.WriteFile(hookPath, []byte(combined), 0755); err != nil {
			return fmt.Errorf("failed to update hook: %w", err)
		}
		return nil
	}

	if err := os.WriteFile(hookPath, []byte(PreCommitHookScript()), 0755); err != nil {
		return fmt.Errorf("failed to write hook: %w", err)
	}
	return nil
}

func removeHookFromFile(hookPath string) error {
	data, err := os.ReadFile(hookPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	content := string(data)
	startIdx := strings.Index(content, hookBlockStart)
	endIdx := strings.Index(content, hookBlockEnd)
	if startIdx >= 0 && endIdx > startIdx {
		afterEnd := endIdx + len(hookBlockEnd)
		for afterEnd < len(content) && (content[afterEnd] == '\r' || content[afterEnd] == '\n') {
			afterEnd++
		}
		remaining := strings.TrimSpace(content[:startIdx] + content[afterEnd:])
		if remaining == "" || remaining == "#!/bin/sh" || remaining == "#!/bin/bash" {
			return os.Remove(hookPath)
		}
		return os.WriteFile(hookPath, []byte(remaining+"\n"), 0755)
	}

	// Legacy unmarked GitMultiverse-only hook file
	if strings.Contains(content, "GitMultiverse Pre-Commit Identity Validator") {
		return os.Remove(hookPath)
	}
	return nil
}
