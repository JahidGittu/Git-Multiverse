package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/AlecAivazis/survey/v2/terminal"
	"github.com/JahidGittu/Git-Multiverse/internal/models"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"golang.org/x/term"
)

// IsInteractiveTTY is the single authoritative check for whether CLI prompts may run.
// Returns true ONLY when both stdin and stdout are attached to a real terminal AND
// GITM_NONINTERACTIVE / CI environment guards are not set.
func IsInteractiveTTY() bool {
	if services.IsNonInteractiveEnv() {
		return false
	}
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// errNonInteractivePrompt returns a clear, actionable error instead of letting survey crash with
// Windows "Incorrect function." or hang on EOF when stdin/stdout is not a TTY.
func errNonInteractivePrompt(message string) error {
	return fmt.Errorf("interactive prompt %q requires a TTY (pass explicit flags or --yes in non-interactive/CI mode)", strings.TrimSpace(message))
}

// IsInterrupt returns true if err is Ctrl+C (user cancelled).
func IsInterrupt(err error) bool {
	return err == terminal.InterruptErr
}

// SelectAccount shows an arrow-key select menu for accounts and returns the selected account.
func SelectAccount(accounts []models.Account, message string, defaultIdx int) (*models.Account, error) {
	if len(accounts) == 0 {
		return nil, fmt.Errorf("no accounts available")
	}
	if !IsInteractiveTTY() {
		return nil, errNonInteractivePrompt(message)
	}
	options := formatAccountPickerOptions(accounts)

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

// SelectAccountOrAdd shows a modern arrow-key account picker with an inline "+ Sign in / Add new account" option.
// Returns (selectedAccount, addNewChosen, err).
func SelectAccountOrAdd(accounts []models.Account, message string, defaultIdx int) (*models.Account, bool, error) {
	if !IsInteractiveTTY() {
		return nil, false, errNonInteractivePrompt(message)
	}
	options := formatAccountPickerOptions(accounts)
	addNewOption := "+ Sign in / Add a new GitHub or GitLab account"
	options = append(options, addNewOption)

	if defaultIdx < 0 || defaultIdx >= len(options) {
		defaultIdx = 0
	}

	var idx int
	prompt := &survey.Select{
		Message:  message,
		Options:  options,
		PageSize: 12,
		Default:  defaultIdx,
	}
	if err := survey.AskOne(prompt, &idx); err != nil {
		return nil, false, err
	}
	if idx == len(accounts) {
		return nil, true, nil
	}
	return &accounts[idx], false, nil
}

// SelectAccountOrExternal presents configured accounts plus an explicit "External / Unassigned"
// choice for third-party repositories cloned without locking any personal commit identity.
func SelectAccountOrExternal(accounts []models.Account, message string, defaultIdx int) (*models.Account, bool, error) {
	if !IsInteractiveTTY() {
		return nil, false, errNonInteractivePrompt(message)
	}
	options := formatAccountPickerOptions(accounts)
	options = append(options, "External / Unassigned  (clone without locking my account)")

	if defaultIdx < 0 || defaultIdx >= len(options) {
		defaultIdx = 0
	}

	var idx int
	prompt := &survey.Select{
		Message:  message,
		Options:  options,
		PageSize: 12,
		Default:  defaultIdx,
	}
	if err := survey.AskOne(prompt, &idx); err != nil {
		return nil, false, err
	}
	if idx == len(accounts) {
		return nil, true, nil
	}
	return &accounts[idx], false, nil
}

func formatAccountPickerOptions(accounts []models.Account) []string {
	options := make([]string, len(accounts))
	for i, acc := range accounts {
		tag := acc.Provider
		if acc.IsDefault {
			tag += " · default"
		}
		identity := strings.TrimSpace(acc.Email)
		if u := strings.TrimSpace(strings.TrimPrefix(acc.Username, "@")); u != "" {
			if identity != "" {
				identity = "@" + u + " / " + identity
			} else {
				identity = "@" + u
			}
		}
		options[i] = fmt.Sprintf("%-14s %-42s [%s]", truncate(acc.Name, 14), truncate(identity, 42), tag)
	}
	return options
}

// InputString prompts for a single-line string with optional default.
func InputString(message, defaultVal string, required bool) (string, error) {
	if !IsInteractiveTTY() {
		return "", errNonInteractivePrompt(message)
	}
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
	if !IsInteractiveTTY() {
		return "", errNonInteractivePrompt(message)
	}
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
	if !IsInteractiveTTY() {
		return -1, errNonInteractivePrompt(message)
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
	if !IsInteractiveTTY() {
		return false, errNonInteractivePrompt(message)
	}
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
	if !IsInteractiveTTY() {
		return nil, errNonInteractivePrompt(message)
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

// MultiSelectIndices lets an interactive user check multiple string options with optional default indices.
func MultiSelectIndices(message string, options []string, defaultIndices []int) ([]int, error) {
	if len(options) == 0 {
		return nil, fmt.Errorf("no options available")
	}
	if !IsInteractiveTTY() {
		return nil, errNonInteractivePrompt(message)
	}
	var selected []int
	prompt := &survey.MultiSelect{
		Message:  message,
		Options:  options,
		Default:  defaultIndices,
		PageSize: 12,
	}
	if err := survey.AskOne(prompt, &selected, survey.WithKeepFilter(true)); err != nil {
		return nil, err
	}
	return selected, nil
}
