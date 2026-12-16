package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	hookBlockStart          = "# >>> GitMultiverse Pre-Commit Hook >>>"
	hookBlockEnd            = "# <<< GitMultiverse Pre-Commit Hook <<<"
	prePushHookBlockStart   = "# >>> GitMultiverse Pre-Push Hook >>>"
	prePushHookBlockEnd     = "# <<< GitMultiverse Pre-Push Hook <<<"
	postCommitHookBlockStart = "# >>> GitMultiverse Post-Commit Hook >>>"
	postCommitHookBlockEnd   = "# <<< GitMultiverse Post-Commit Hook <<<"
	forwarderMarker         = "# GitMultiverse-Managed-Hook-Forwarder"
)

var standardGitHookNames = []string{
	"commit-msg",
	"prepare-commit-msg",
	"post-commit",
	"post-merge",
	"post-checkout",
	"pre-rebase",
}

func resolveGitmExecutableForHook() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	base := strings.ToLower(filepath.Base(exe))
	if strings.HasPrefix(base, "gitm") && !strings.HasSuffix(base, ".test") && !strings.HasSuffix(base, ".test.exe") {
		return filepath.ToSlash(exe)
	}
	dir := filepath.Dir(exe)
	for _, name := range []string{"gitm.exe", "gitm"} {
		cand := filepath.Join(dir, name)
		if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() {
			return filepath.ToSlash(cand)
		}
	}
	return ""
}

func buildPreCommitHookBlock() string {
	embeddedPath := resolveGitmExecutableForHook()
	gitmResolve := `GITM_BIN=""
if command -v gitm >/dev/null 2>&1; then
    GITM_BIN="$(command -v gitm)"
fi`
	if embeddedPath != "" {
		quoted := POSIXSingleQuote(embeddedPath)
		gitmResolve = fmt.Sprintf(`GITM_BIN=""
if [ -x %s ]; then
    GITM_BIN=%s
elif command -v gitm >/dev/null 2>&1; then
    GITM_BIN="$(command -v gitm)"
fi`, quoted, quoted)
	}

	return hookBlockStart + `
# GitMultiverse Pre-Commit Identity & Secret Validator (R5)
# Chains repository-local & previous global hooks safely across worktrees/submodules

_gitm_canon_path() {
    _p="$1"
    [ -z "$_p" ] && return 1
    _d=$(dirname "$_p")
    _b=$(basename "$_p")
    if [ -d "$_d" ]; then
        _cd=$(cd "$_d" 2>/dev/null && pwd -P)
        [ -n "$_cd" ] && printf '%s/%s' "$_cd" "$_b" && return 0
    fi
    printf '%s' "$_p"
}

SELF_CANON=$(_gitm_canon_path "$0")
LOCAL_COMMON_DIR=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || git rev-parse --git-common-dir 2>/dev/null || echo ".git")
LOCAL_HOOK="$LOCAL_COMMON_DIR/hooks/pre-commit"
LOCAL_CANON=$(_gitm_canon_path "$LOCAL_HOOK")
if [ -z "$GITM_HOOK_CHAIN" ] && [ -f "$LOCAL_HOOK" ] && [ -x "$LOCAL_HOOK" ] && [ "$LOCAL_CANON" != "$SELF_CANON" ]; then
    GITM_HOOK_CHAIN=1 "$LOCAL_HOOK" "$@" || exit $?
fi

PREV_HOOKS_PATH=$(git config --global --get gitmultiverse.prevHooksPath 2>/dev/null || true)
if [ -z "$GITM_HOOK_CHAIN" ] && [ -n "$PREV_HOOKS_PATH" ]; then
    PREV_HOOK="$PREV_HOOKS_PATH/pre-commit"
    PREV_CANON=$(_gitm_canon_path "$PREV_HOOK")
    if [ -f "$PREV_HOOK" ] && [ -x "$PREV_HOOK" ] && [ "$PREV_CANON" != "$SELF_CANON" ] && [ "$PREV_CANON" != "$LOCAL_CANON" ]; then
        GITM_HOOK_CHAIN=1 "$PREV_HOOK" "$@" || exit $?
    fi
fi

` + gitmResolve + `
if [ -z "$GITM_BIN" ] && [ "${GITM_STRICT:-0}" = "1" ]; then
    echo ""
    echo "  [GitMultiverse] ERROR (GITM_STRICT=1): gitm binary not found in PATH or install directory."
    echo "  Reinstall GitMultiverse or fix PATH before committing."
    echo ""
    exit 1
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

if [ "$IS_ALLOWED" -eq 0 ] && [ -n "$GITM_BIN" ]; then
    REMOTE_URL=$(git config --get remote.origin.url 2>/dev/null || git config --get-regexp '^remote\..+\.url$' 2>/dev/null | head -n1 | awk '{print $2}')
    DETECTED=""
    if [ -n "$REMOTE_URL" ]; then
        DETECTED=$("$GITM_BIN" detect --strict --format email -- "$REMOTE_URL" 2>/dev/null)
    fi
    if [ -z "$DETECTED" ] && [ -n "$CURRENT_ACCT" ]; then
        DETECTED=$("$GITM_BIN" detect --account "$CURRENT_ACCT" --format email 2>/dev/null)
    fi
    DETECTED_LOWER=$(printf '%s' "$DETECTED" | tr '[:upper:]' '[:lower:]')
    if [ -n "$DETECTED_LOWER" ] && [ "$DETECTED_LOWER" != "$EMAIL_LOWER" ]; then
        echo ""
        echo "  [GitMultiverse] ERROR: Commit email mismatch detected!"
        echo "  Current:  $CONFIGURED_NAME <$CONFIGURED_EMAIL>"
        echo "  Expected: $DETECTED"
        echo ""
        if [ -n "$CURRENT_ACCT" ]; then
            echo "  To restore bound account:  gitm use \"$CURRENT_ACCT\""
        else
            echo "  To switch account:  gitm use <account>"
        fi
        echo "  To keep as collab:  git config --local gitmultiverse.ignoreMismatch true"
        echo ""
        exit 1
    fi
fi

ALLOW_SENSITIVE=$(git config --bool --get gitmultiverse.allowSensitive 2>/dev/null)
AUTO_SHADOW=$(git config --bool --get gitmultiverse.autoShadowEnv 2>/dev/null)
if [ "$ALLOW_SENSITIVE" != "true" ] && [ "$AUTO_SHADOW" = "true" ] && [ -n "$GITM_BIN" ] && [ -x "$GITM_BIN" ]; then
    "$GITM_BIN" env auto-shadow --stage || exit 1
fi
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
                            *"GITM-VAULT-VER=2"*|*"GITM-VAULT-VER=1"*|*"BEGIN AGE ENCRYPTED FILE"*) ;;
                            *)
                                echo ""
                                echo "  [GitMultiverse] ERROR: Unencrypted '$f' staged! Encrypt cleanly first: gitm env lock"
                                echo "  Unstage: git rm --cached \"$f\""
                                echo ""
                                IFS="$OLD_IFS"
                                exit 1
                                ;;
                        esac
                        ;;
                    *)
                        echo ""
                        echo "  [GitMultiverse] ERROR: Sensitive .env file staged: $f"
                        echo "  Encrypt safely: gitm env lock  |  Unstage: git rm --cached \"$f\""
                        echo "  Or use: gitm commit --allow-secrets (explicit override)"
                        echo ""
                        IFS="$OLD_IFS"
                        exit 1
                        ;;
                esac
                ;;
            *.pem|*.p12|*.pfx|*.p8|*.jks|*.keystore|*.tfvars|terraform.tfstate|kubeconfig|id_rsa|id_ed25519|id_ecdsa|.master_key)
                echo ""
                echo "  [GitMultiverse] ERROR: Private key / secret file staged: $f"
                echo "  Unstage: git rm --cached \"$f\""
                echo ""
                IFS="$OLD_IFS"
                exit 1
                ;;
        esac
    done
    IFS="$OLD_IFS"
fi
` + hookBlockEnd + "\n"
}

// PreCommitHookScript returns the standalone pre-commit hook script with shebang.
func PreCommitHookScript() string {
	return "#!/bin/sh\n" + buildPreCommitHookBlock()
}

// PrePushHookScript returns a managed pre-push hook that chains repo-local pre-push hooks
// and enforces GITM_STRICT=1 binary checks cleanly (R5).
func PrePushHookScript() string {
	return "#!/bin/sh\n" + buildPrePushHookBlock()
}

func buildPrePushHookBlock() string {
	embeddedPath := resolveGitmExecutableForHook()
	gitmResolve := `GITM_BIN=""
if command -v gitm >/dev/null 2>&1; then
    GITM_BIN="$(command -v gitm)"
fi`
	if embeddedPath != "" {
		quoted := POSIXSingleQuote(embeddedPath)
		gitmResolve = fmt.Sprintf(`GITM_BIN=""
if [ -x %s ]; then
    GITM_BIN=%s
elif command -v gitm >/dev/null 2>&1; then
    GITM_BIN="$(command -v gitm)"
fi`, quoted, quoted)
	}
	return prePushHookBlockStart + `
# GitMultiverse Pre-Push Hook (chains local hooks and enforces strict mode)
_gitm_canon_path() {
    _p="$1"
    [ -z "$_p" ] && return 1
    _d=$(dirname "$_p")
    _b=$(basename "$_p")
    if [ -d "$_d" ]; then
        _cd=$(cd "$_d" 2>/dev/null && pwd -P)
        [ -n "$_cd" ] && printf '%s/%s' "$_cd" "$_b" && return 0
    fi
    printf '%s' "$_p"
}
SELF_CANON=$(_gitm_canon_path "$0")
LOCAL_COMMON_DIR=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || git rev-parse --git-common-dir 2>/dev/null || echo ".git")
LOCAL_HOOK="$LOCAL_COMMON_DIR/hooks/pre-push"
LOCAL_CANON=$(_gitm_canon_path "$LOCAL_HOOK")
if [ -z "$GITM_HOOK_CHAIN" ] && [ -f "$LOCAL_HOOK" ] && [ -x "$LOCAL_HOOK" ] && [ "$LOCAL_CANON" != "$SELF_CANON" ]; then
    GITM_HOOK_CHAIN=1 "$LOCAL_HOOK" "$@" || exit $?
fi
` + gitmResolve + `
if [ -z "$GITM_BIN" ] && [ "${GITM_STRICT:-0}" = "1" ]; then
    echo "  [GitMultiverse] ERROR (GITM_STRICT=1): gitm binary not found." >&2
    exit 1
fi
` + prePushHookBlockEnd + "\n"
}

func buildPostCommitHookBlock() string {
	embeddedPath := resolveGitmExecutableForHook()
	gitmResolve := `GITM_BIN=""
if command -v gitm >/dev/null 2>&1; then
    GITM_BIN="$(command -v gitm)"
fi`
	if embeddedPath != "" {
		quoted := POSIXSingleQuote(embeddedPath)
		gitmResolve = fmt.Sprintf(`GITM_BIN=""
if [ -x %s ]; then
    GITM_BIN=%s
elif command -v gitm >/dev/null 2>&1; then
    GITM_BIN="$(command -v gitm)"
fi`, quoted, quoted)
	}
	return postCommitHookBlockStart + "\n" + `# GitMultiverse Post-Commit Auto-Sync Trigger (instant no-op when paused)
if [ "${GITM_SKIP_POST_COMMIT_SYNC:-0}" != "1" ]; then
` + gitmResolve + `
    if [ -n "$GITM_BIN" ]; then
        if [ "${GITM_SYNC_FOREGROUND:-0}" = "1" ]; then
            "$GITM_BIN" shelf sync --auto-on-commit --quiet . >/dev/null 2>&1 || true
        else
            ("$GITM_BIN" shelf sync --auto-on-commit --quiet . </dev/null >/dev/null 2>&1 &)
        fi
    fi
fi
` + postCommitHookBlockEnd + "\n"
}

func buildHookForwarderScript(hookName string) string {
	extraBlock := ""
	if hookName == "post-commit" {
		extraBlock = "\n" + buildPostCommitHookBlock()
	}
	return fmt.Sprintf(`#!/bin/sh
%s
# Forwards %s to repository-local .git/hooks/%s and any previously configured global core.hooksPath.
_gitm_canon_path() {
    _p="$1"
    [ -z "$_p" ] && return 1
    _d=$(dirname "$_p")
    _b=$(basename "$_p")
    if [ -d "$_d" ]; then
        _cd=$(cd "$_d" 2>/dev/null && pwd -P)
        [ -n "$_cd" ] && printf '%%s/%%s' "$_cd" "$_b" && return 0
    fi
    printf '%%s' "$_p"
}
SELF_CANON=$(_gitm_canon_path "$0")
LOCAL_COMMON_DIR=$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || git rev-parse --git-common-dir 2>/dev/null || echo ".git")
LOCAL_HOOK="$LOCAL_COMMON_DIR/hooks/%s"
LOCAL_CANON=$(_gitm_canon_path "$LOCAL_HOOK")
if [ -f "$LOCAL_HOOK" ] && [ -x "$LOCAL_HOOK" ] && [ "$LOCAL_CANON" != "$SELF_CANON" ]; then
    "$LOCAL_HOOK" "$@" || exit $?
fi
PREV_HOOKS_PATH=$(git config --global --get gitmultiverse.prevHooksPath 2>/dev/null || true)
if [ -n "$PREV_HOOKS_PATH" ]; then
    PREV_HOOK="$PREV_HOOKS_PATH/%s"
    PREV_CANON=$(_gitm_canon_path "$PREV_HOOK")
    if [ -f "$PREV_HOOK" ] && [ -x "$PREV_HOOK" ] && [ "$PREV_CANON" != "$SELF_CANON" ] && [ "$PREV_CANON" != "$LOCAL_CANON" ]; then
        "$PREV_HOOK" "$@" || exit $?
    fi
fi
%sexit 0
`, forwarderMarker, hookName, hookName, hookName, hookName, extraBlock)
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

// InstallRepoPreCommitHook installs the GitMultiverse pre-commit block (and post-commit sync block) into <repo>'s hooks.
func InstallRepoPreCommitHook(repoPath string) error {
	hooksDir, err := resolveRepoHooksDir(repoPath)
	if err != nil {
		return err
	}
	if err := installHookIntoFile(filepath.Join(hooksDir, "pre-commit")); err != nil {
		return err
	}
	_ = installBlockIntoFile(filepath.Join(hooksDir, "post-commit"), postCommitHookBlockStart, postCommitHookBlockEnd, buildPostCommitHookBlock())
	return nil
}

// InstallRepoPostCommitHook installs only the GitMultiverse post-commit auto-sync block into <repo>'s hooks/post-commit.
func InstallRepoPostCommitHook(repoPath string) error {
	hooksDir, err := resolveRepoHooksDir(repoPath)
	if err != nil {
		return err
	}
	return installBlockIntoFile(filepath.Join(hooksDir, "post-commit"), postCommitHookBlockStart, postCommitHookBlockEnd, buildPostCommitHookBlock())
}

// RemoveRepoPreCommitHook removes only GitMultiverse blocks from <repo>'s hooks.
func RemoveRepoPreCommitHook(repoPath string) error {
	hooksDir, err := resolveRepoHooksDir(repoPath)
	if err != nil {
		return nil
	}
	_ = removeBlockFromFile(filepath.Join(hooksDir, "post-commit"), postCommitHookBlockStart, postCommitHookBlockEnd)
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

// InstallGlobalPreCommitHook installs GitMultiverse hooks + standard hook forwarders into ~/.config/git/hooks,
// saving any previous global core.hooksPath into gitmultiverse.prevHooksPath so repo-local and previous hooks continue running (R11).
func InstallGlobalPreCommitHook() error {
	hooksDir, err := GlobalHooksDir()
	if err != nil {
		return err
	}

	if curOut, cErr := HiddenCmd("git", "config", "--global", "--get", "core.hooksPath").Output(); cErr == nil {
		curRaw := strings.TrimSpace(string(curOut))
		curClean := filepath.ToSlash(filepath.Clean(curRaw))
		targetClean := filepath.ToSlash(filepath.Clean(hooksDir))
		if curRaw != "" && !strings.EqualFold(curClean, targetClean) {
			_ = HiddenCmd("git", "config", "--global", "gitmultiverse.prevHooksPath", curRaw).Run()
		}
	}

	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		return fmt.Errorf("failed to create hooks directory: %w", err)
	}

	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := installHookIntoFile(hookPath); err != nil {
		return err
	}
	prePushPath := filepath.Join(hooksDir, "pre-push")
	if err := installBlockIntoFile(prePushPath, prePushHookBlockStart, prePushHookBlockEnd, buildPrePushHookBlock()); err != nil {
		return err
	}

	// Install forwarders for all standard Git hooks so repository-local hooks (Husky, Lefthook, custom commit-msg, etc.) still execute.
	for _, hName := range standardGitHookNames {
		fp := filepath.Join(hooksDir, hName)
		if existing, rErr := os.ReadFile(fp); rErr == nil && !strings.Contains(string(existing), forwarderMarker) {
			continue // Preserve any user-authored hook file in ~/.config/git/hooks
		}
		_ = os.WriteFile(fp, []byte(buildHookForwarderScript(hName)), 0755)
	}

	slashHooksDir := filepath.ToSlash(hooksDir)
	if out, err := HiddenCmd("git", "config", "--global", "core.hooksPath", slashHooksDir).CombinedOutput(); err != nil {
		return fmt.Errorf("installed hook file, but failed to configure core.hooksPath: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// RemoveGlobalPreCommitHook removes GitMultiverse blocks and managed forwarders from global hooks
// and restores any saved gitmultiverse.prevHooksPath back into core.hooksPath (R11).
func RemoveGlobalPreCommitHook() error {
	hooksDir, err := GlobalHooksDir()
	if err != nil {
		return err
	}
	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := removeHookFromFile(hookPath); err != nil {
		return err
	}
	_ = removeBlockFromFile(filepath.Join(hooksDir, "pre-push"), prePushHookBlockStart, prePushHookBlockEnd)

	for _, hName := range standardGitHookNames {
		fp := filepath.Join(hooksDir, hName)
		if existing, rErr := os.ReadFile(fp); rErr == nil && strings.Contains(string(existing), forwarderMarker) {
			_ = os.Remove(fp)
		}
	}

	curOut, err := HiddenCmd("git", "config", "--global", "--get", "core.hooksPath").Output()
	if err == nil {
		cur := filepath.ToSlash(filepath.Clean(strings.TrimSpace(string(curOut))))
		target := filepath.ToSlash(filepath.Clean(hooksDir))
		if strings.EqualFold(cur, target) {
			prevOut, prevErr := HiddenCmd("git", "config", "--global", "--get", "gitmultiverse.prevHooksPath").Output()
			prevPath := strings.TrimSpace(string(prevOut))
			if prevErr == nil && prevPath != "" {
				_ = HiddenCmd("git", "config", "--global", "core.hooksPath", prevPath).Run()
				_ = HiddenCmd("git", "config", "--global", "--unset", "gitmultiverse.prevHooksPath").Run()
			} else {
				entries, readErr := os.ReadDir(hooksDir)
				if readErr == nil && len(entries) == 0 {
					_ = HiddenCmd("git", "config", "--global", "--unset", "core.hooksPath").Run()
				}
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
	return installBlockIntoFile(hookPath, hookBlockStart, hookBlockEnd, buildPreCommitHookBlock())
}

func installBlockIntoFile(hookPath, startMarker, endMarker, block string) error {
	if data, err := os.ReadFile(hookPath); err == nil {
		content := strings.ReplaceAll(string(data), "\r\n", "\n")
		if strings.Contains(content, startMarker) {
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
				combined := shebangLine + "\n\n" + block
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
		combined := "#!/bin/sh\n" + block + "\n" + content
		if err := os.WriteFile(hookPath, []byte(combined), 0755); err != nil {
			return fmt.Errorf("failed to update hook: %w", err)
		}
		return nil
	}

	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\n"+block), 0755); err != nil {
		return fmt.Errorf("failed to write hook: %w", err)
	}
	return nil
}

func removeBlockFromFile(hookPath, startMarker, endMarker string) error {
	data, err := os.ReadFile(hookPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	content := string(data)
	startIdx := strings.Index(content, startMarker)
	endIdx := strings.Index(content, endMarker)
	if startIdx >= 0 && endIdx > startIdx {
		afterEnd := endIdx + len(endMarker)
		for afterEnd < len(content) && (content[afterEnd] == '\r' || content[afterEnd] == '\n') {
			afterEnd++
		}
		remaining := strings.TrimSpace(content[:startIdx] + content[afterEnd:])
		if remaining == "" || remaining == "#!/bin/sh" || remaining == "#!/bin/bash" {
			return os.Remove(hookPath)
		}
		return os.WriteFile(hookPath, []byte(remaining+"\n"), 0755)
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
