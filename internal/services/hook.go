package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const preCommitHookScript = `#!/bin/sh
# GitMultiverse Pre-Commit Identity Validator
# Ensures you're committing with the correct Git identity

CONFIGURED_EMAIL=$(git config user.email)
CONFIGURED_NAME=$(git config user.name)

if [ -z "$CONFIGURED_EMAIL" ]; then
    echo ""
    echo "  [GitMultiverse] ERROR: No Git identity configured for this repository."
    echo "  Run: gitm detect $(git config --get remote.origin.url)"
    echo ""
    exit 1
fi

REMOTE_URL=$(git config --get remote.origin.url 2>/dev/null)
if [ -n "$REMOTE_URL" ]; then
    DETECTED=$(gitm detect "$REMOTE_URL" --format email 2>/dev/null)
    if [ -n "$DETECTED" ] && [ "$DETECTED" != "$CONFIGURED_EMAIL" ]; then
        echo ""
        echo "  [GitMultiverse] WARNING: Identity mismatch detected!"
        echo "  Current:  $CONFIGURED_NAME <$CONFIGURED_EMAIL>"
        echo "  Expected: $DETECTED"
        echo ""
        echo "  To fix, run: gitm detect $REMOTE_URL"
        echo "  To force commit: git commit --no-verify"
        echo ""
        exit 1
    fi
fi
`

// InstallRepoPreCommitHook installs the pre-commit hook in the given repository.
func InstallRepoPreCommitHook(repoPath string) error {
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		return err
	}

	hooksDir := filepath.Join(absPath, ".git", "hooks")
	if _, err := os.Stat(hooksDir); os.IsNotExist(err) {
		return fmt.Errorf("not a git repository: %s", absPath)
	}

	hookPath := filepath.Join(hooksDir, "pre-commit")

	if data, err := os.ReadFile(hookPath); err == nil {
		if strings.Contains(string(data), "GitMultiverse") {
			return nil // already installed
		}
		combined := string(data) + "\n" + preCommitHookScript
		if err := os.WriteFile(hookPath, []byte(combined), 0755); err != nil {
			return fmt.Errorf("failed to update hook: %w", err)
		}
		return nil
	}

	if err := os.WriteFile(hookPath, []byte(preCommitHookScript), 0755); err != nil {
		return fmt.Errorf("failed to write hook: %w", err)
	}
	return nil
}

// InstallGlobalPreCommitHook installs the pre-commit hook globally.
func InstallGlobalPreCommitHook() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	hooksDir := filepath.Join(home, ".config", "git", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		return fmt.Errorf("failed to create hooks directory: %w", err)
	}

	hookPath := filepath.Join(hooksDir, "pre-commit")
	if err := os.WriteFile(hookPath, []byte(preCommitHookScript), 0755); err != nil {
		return fmt.Errorf("failed to write hook: %w", err)
	}
	return nil
}
