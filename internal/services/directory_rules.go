package services

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type DirectoryRule struct {
	Directory   string `json:"directory"`
	AccountName string `json:"accountName"`
	Email       string `json:"email"`
	ProfilePath string `json:"profilePath"`
}

func getProfilesDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "gitmultiverse", "profiles")
}

// AddDirectoryRule creates a profile-specific .gitconfig and adds an includeIf
// block to the global .gitconfig so git automatically uses the right identity.
func AddDirectoryRule(dir, accountName, email, username string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("invalid directory: %w", err)
	}

	if !strings.HasSuffix(absDir, string(os.PathSeparator)) {
		absDir += string(os.PathSeparator)
	}

	profilesDir := getProfilesDir()
	if err := os.MkdirAll(profilesDir, 0755); err != nil {
		return fmt.Errorf("failed to create profiles directory: %w", err)
	}

	safeName := strings.ReplaceAll(accountName, " ", "_")
	profilePath := filepath.Join(profilesDir, safeName+".gitconfig")

	profileContent := fmt.Sprintf("[user]\n\tname = %s\n\temail = %s\n", username, email)
	if err := os.WriteFile(profilePath, []byte(profileContent), 0644); err != nil {
		return fmt.Errorf("failed to write profile: %w", err)
	}

	gitdir := absDir
	gitdir = strings.ReplaceAll(gitdir, `\`, `/`)
	if !strings.HasSuffix(gitdir, "/") {
		gitdir += "/"
	}

	includeKey := fmt.Sprintf("includeIf.gitdir:%s.path", gitdir)
	_ = exec.Command("git", "config", "--global", includeKey, profilePath).Run()

	return nil
}

// RemoveDirectoryRule removes an includeIf block from global .gitconfig
// and deletes the profile file.
func RemoveDirectoryRule(dir string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("invalid directory: %w", err)
	}

	gitdir := strings.ReplaceAll(absDir, `\`, `/`)
	if !strings.HasSuffix(gitdir, "/") {
		gitdir += "/"
	}

	includeKey := fmt.Sprintf("includeIf.gitdir:%s.path", gitdir)

	pathOut, _ := exec.Command("git", "config", "--global", "--get", includeKey).Output()
	profilePath := strings.TrimSpace(string(pathOut))
	if profilePath != "" {
		os.Remove(profilePath)
	}

	_ = exec.Command("git", "config", "--global", "--unset", includeKey).Run()
	return nil
}

// ListDirectoryRules reads the global .gitconfig and extracts all includeIf rules
// managed by GitMultiverse (profile paths containing our profiles dir).
func ListDirectoryRules() ([]DirectoryRule, error) {
	out, err := exec.Command("git", "config", "--global", "--list").Output()
	if err != nil {
		return nil, fmt.Errorf("failed to read git config: %w", err)
	}

	profilesDir := getProfilesDir()
	var rules []DirectoryRule

	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "includeif.gitdir:") {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		profilePath := strings.TrimSpace(parts[1])
		if !strings.Contains(profilePath, profilesDir) && !strings.Contains(profilePath, "gitmultiverse") {
			continue
		}

		key := parts[0]
		key = strings.TrimPrefix(key, "includeif.gitdir:")
		key = strings.TrimSuffix(key, ".path")

		accountName := filepath.Base(profilePath)
		accountName = strings.TrimSuffix(accountName, ".gitconfig")

		email := readProfileEmail(profilePath)

		rules = append(rules, DirectoryRule{
			Directory:   key,
			AccountName: accountName,
			Email:       email,
			ProfilePath: profilePath,
		})
	}

	return rules, nil
}

func readProfileEmail(path string) string {
	out, err := exec.Command("git", "config", "--file", path, "user.email").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
