package cmd

import (
	"fmt"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/AlecAivazis/survey/v2/terminal"
	"github.com/gitmultiverse/gitmultiverse/internal/models"
)

// IsInterrupt returns true if err is Ctrl+C (user cancelled).
func IsInterrupt(err error) bool {
	return err == terminal.InterruptErr
}

// SelectAccount shows an arrow-key select menu for accounts and returns the selected account.
func SelectAccount(accounts []models.Account, message string, defaultIdx int) (*models.Account, error) {
	if len(accounts) == 0 {
		return nil, fmt.Errorf("no accounts available")
	}
	options := make([]string, len(accounts))
	for i, acc := range accounts {
		options[i] = fmt.Sprintf("%-15s %-30s (%s)", acc.Name, truncate(acc.Email, 30), acc.Provider)
	}

	var idx int
	prompt := &survey.Select{
		Message:  message,
		Options:  options,
		PageSize: 10,
		Default:  defaultIdx,
	}
	if err := survey.AskOne(prompt, &idx); err != nil {
		return nil, err
	}
	return &accounts[idx], nil
}

// InputString prompts for a single-line string with optional default.
func InputString(message, defaultVal string, required bool) (string, error) {
	prompt := &survey.Input{
		Message: message,
		Default: defaultVal,
	}
	var out string
	if err := survey.AskOne(prompt, &out); err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	if required && out == "" {
		return "", fmt.Errorf("this field is required")
	}
	return out, nil
}

// InputPassword prompts for sensitive input (tokens, passwords) with masked input.
func InputPassword(message string, required bool) (string, error) {
	prompt := &survey.Password{
		Message: message,
	}
	var out string
	if err := survey.AskOne(prompt, &out); err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	if required && out == "" {
		return "", fmt.Errorf("this field is required")
	}
	return out, nil
}

// SelectOption shows an arrow-key select for a list of options.
func SelectOption(message string, options []string, defaultIdx int) (int, error) {
	if len(options) == 0 {
		return -1, fmt.Errorf("no options available")
	}
	var idx int
	prompt := &survey.Select{
		Message:  message,
		Options:  options,
		PageSize: 12,
		Default:  defaultIdx,
	}
	if err := survey.AskOne(prompt, &idx); err != nil {
		return -1, err
	}
	return idx, nil
}

// Confirm shows a y/n prompt.
func Confirm(message string, defaultVal bool) (bool, error) {
	var out bool
	prompt := &survey.Confirm{
		Message: message,
		Default: defaultVal,
	}
	if err := survey.AskOne(prompt, &out); err != nil {
		return false, err
	}
	return out, nil
}

// SelectOptionWithValue returns the selected string value.
func SelectOptionWithValue(message string, options []string, defaultVal string) (string, error) {
	idx := 0
	for i, o := range options {
		if o == defaultVal {
			idx = i
			break
		}
	}
	i, err := SelectOption(message, options, idx)
	if err != nil {
		return "", err
	}
	return options[i], nil
}

// MultiSelectAccount allows selecting multiple accounts (for batch operations).
func MultiSelectAccount(accounts []models.Account, message string) ([]*models.Account, error) {
	if len(accounts) == 0 {
		return nil, fmt.Errorf("no accounts available")
	}
	options := make([]string, len(accounts))
	for i, acc := range accounts {
		options[i] = fmt.Sprintf("%s <%s>", acc.Name, acc.Email)
	}

	var selected []int
	prompt := &survey.MultiSelect{
		Message:  message,
		Options:  options,
		PageSize: 10,
	}
	if err := survey.AskOne(prompt, &selected, survey.WithKeepFilter(true)); err != nil {
		return nil, err
	}
	result := make([]*models.Account, len(selected))
	for i, idx := range selected {
		result[i] = &accounts[idx]
	}
	return result, nil
}
