package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type GitHubUser struct {
	Login string `json:"login"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type GitHubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

type GitHubOrg struct {
	Login string `json:"login"`
}

type GitHubSSHKey struct {
	ID    int    `json:"id"`
	Key   string `json:"key"`
	Title string `json:"title"`
}

type GitLabUser struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
}

type ImportResult struct {
	AccountsCreated int
	PatternsCreated int
	OrgsImported    []string
	Emails          []string
	SSHKeysFound    int
}

// ImportFromGitHub fetches the user profile, emails, organizations, and SSH
// keys from the GitHub API and creates corresponding GitMultiverse accounts
// and detection patterns.
func ImportFromGitHub(db *gorm.DB, ctx context.Context, userID uuid.UUID, token string) (*ImportResult, error) {
	result := &ImportResult{}

	user, err := githubGet[GitHubUser](token, "https://api.github.com/user")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitHub profile: %w", err)
	}

	emails, _ := githubGetList[GitHubEmail](token, "https://api.github.com/user/emails")
	for _, e := range emails {
		if e.Verified {
			result.Emails = append(result.Emails, e.Email)
		}
	}

	primaryEmail := user.Email
	for _, e := range emails {
		if e.Primary && e.Verified {
			primaryEmail = e.Email
			break
		}
	}

	if primaryEmail == "" && len(result.Emails) > 0 {
		primaryEmail = result.Emails[0]
	}

	displayName := user.Name
	if displayName == "" {
		displayName = user.Login
	}

	var existing models.Account
	err = db.Where("user_id = ? AND provider = ? AND username = ?", userID, "github", user.Login).First(&existing).Error
	if err != nil {
		account := models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        user.Login,
			Email:       primaryEmail,
			Username:    user.Login,
			Provider:    "github",
			AccountType: "personal",
			Settings: models.MapJSON{
				"displayName": displayName,
				"importedVia": "oauth",
			},
		}
		if err := db.Create(&account).Error; err == nil {
			result.AccountsCreated++

			pattern := models.Pattern{
				ID:          uuid.New(),
				AccountID:   account.ID,
				PatternType: "domain",
				Pattern:     fmt.Sprintf("github.com/%s", user.Login),
				Priority:    10,
				IsEnabled:   true,
			}
			if err := db.Create(&pattern).Error; err == nil {
				result.PatternsCreated++
			}
		}
	}

	orgs, _ := githubGetList[GitHubOrg](token, "https://api.github.com/user/orgs")
	for _, org := range orgs {
		result.OrgsImported = append(result.OrgsImported, org.Login)

		var orgAccount models.Account
		err := db.Where("user_id = ? AND provider = ? AND name = ?", userID, "github", "github-"+org.Login).First(&orgAccount).Error
		if err != nil {
			orgAcc := models.Account{
				ID:          uuid.New(),
				UserID:      userID,
				Name:        "github-" + org.Login,
				Email:       primaryEmail,
				Username:    user.Login,
				Provider:    "github",
				AccountType: "work",
				Settings: models.MapJSON{
					"organization": org.Login,
					"importedVia":  "oauth",
				},
			}
			if err := db.Create(&orgAcc).Error; err == nil {
				result.AccountsCreated++

				orgPattern := models.Pattern{
					ID:          uuid.New(),
					AccountID:   orgAcc.ID,
					PatternType: "org",
					Pattern:     fmt.Sprintf("github.com/%s", org.Login),
					Priority:    8,
					IsEnabled:   true,
				}
				if err := db.Create(&orgPattern).Error; err == nil {
					result.PatternsCreated++
				}
			}
		}
	}

	sshKeys, _ := githubGetList[GitHubSSHKey](token, "https://api.github.com/user/keys")
	result.SSHKeysFound = len(sshKeys)

	return result, nil
}

// ImportFromGitLab fetches the user profile from GitLab and creates a
// GitMultiverse account with the appropriate detection pattern.
func ImportFromGitLab(db *gorm.DB, ctx context.Context, userID uuid.UUID, token string) (*ImportResult, error) {
	result := &ImportResult{}

	user, err := gitlabGet[GitLabUser](token, "https://gitlab.com/api/v4/user")
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitLab profile: %w", err)
	}

	result.Emails = append(result.Emails, user.Email)

	displayName := user.Name
	if displayName == "" {
		displayName = user.Username
	}

	var existing models.Account
	err = db.Where("user_id = ? AND provider = ? AND username = ?", userID, "gitlab", user.Username).First(&existing).Error
	if err != nil {
		account := models.Account{
			ID:          uuid.New(),
			UserID:      userID,
			Name:        "gitlab-" + user.Username,
			Email:       user.Email,
			Username:    user.Username,
			Provider:    "gitlab",
			AccountType: "personal",
			Settings: models.MapJSON{
				"displayName": displayName,
				"importedVia": "oauth",
			},
		}
		if err := db.Create(&account).Error; err == nil {
			result.AccountsCreated++

			pattern := models.Pattern{
				ID:          uuid.New(),
				AccountID:   account.ID,
				PatternType: "domain",
				Pattern:     fmt.Sprintf("gitlab.com/%s", user.Username),
				Priority:    10,
				IsEnabled:   true,
			}
			if err := db.Create(&pattern).Error; err == nil {
				result.PatternsCreated++
			}
		}
	}

	return result, nil
}

func githubGet[T any](token, url string) (*T, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	var result T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}

func githubGetList[T any](token, url string) ([]T, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("API error %d", resp.StatusCode)
	}

	var result []T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result, nil
}

func gitlabGet[T any](token, url string) (*T, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}

	var result T
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}
