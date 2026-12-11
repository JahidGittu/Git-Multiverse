package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
)

var promptCmd = &cobra.Command{
	Use:   "prompt",
	Short: "Output current Git identity for shell prompts",
	Long: `Outputs the current Git identity for integration with shell prompts.
Designed for Bash, Zsh, PowerShell, and Starship.

Install prompt integration:
  # Bash: add to ~/.bashrc
  eval "$(gitm prompt --install bash)"

  # Zsh: add to ~/.zshrc
  eval "$(gitm prompt --install zsh)"

  # PowerShell: add to $PROFILE
  (& gitm prompt --install powershell | Out-String) | Invoke-Expression

  # Starship: add to ~/.config/starship.toml
  gitm prompt --install starship`,
	RunE: func(cmd *cobra.Command, args []string) error {
		install, _ := cmd.Flags().GetString("install")
		format, _ := cmd.Flags().GetString("format")

		if install != "" {
			return printInstallScript(install)
		}

		nameOut, _ := exec.Command("git", "config", "user.name").Output()
		emailOut, _ := exec.Command("git", "config", "user.email").Output()
		name := strings.TrimSpace(string(nameOut))
		email := strings.TrimSpace(string(emailOut))

		if name == "" && email == "" {
			return nil
		}

		switch format {
		case "json":
			b, _ := json.Marshal(struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			}{Name: name, Email: email})
			fmt.Print(string(b))
		case "short":
			if email != "" {
				fmt.Print(email)
			}
		default:
			if name != "" && email != "" {
				fmt.Printf("%s (%s)", name, email)
			} else if email != "" {
				fmt.Print(email)
			} else {
				fmt.Print(name)
			}
		}
		return nil
	},
}

func printInstallScript(shell string) error {
	switch shell {
	case "bash":
		fmt.Print(`# GitMultiverse prompt integration for Bash
# Add this to your ~/.bashrc
__gitm_prompt() {
  local identity
  identity=$(gitm prompt 2>/dev/null)
  if [ -n "$identity" ]; then
    echo " [$identity]"
  fi
}
PS1='${PS1}\[\e[36m\]$(__gitm_prompt)\[\e[0m\] '
`)
	case "zsh":
		_, _ = os.Stdout.WriteString("# GitMultiverse prompt integration for Zsh\n" +
			"# Add this to your ~/.zshrc\n" +
			"__gitm_prompt() {\n" +
			"  local identity\n" +
			"  identity=$(gitm prompt 2>/dev/null)\n" +
			"  if [[ -n \"$identity\" ]]; then\n" +
			"    echo \" %F{cyan}[$identity]%f\"\n" +
			"  fi\n" +
			"}\n" +
			"setopt PROMPT_SUBST\n" +
			"RPROMPT='$(__gitm_prompt)'\n")
	case "powershell":
		fmt.Println(`# GitMultiverse prompt integration for PowerShell`)
		fmt.Println(`function prompt { $base = "PS $($executionContext.SessionState.Path.CurrentLocation)$('>' * ($nestedPromptLevel + 1)) "; if (Get-Command gitm -ErrorAction SilentlyContinue) { $identity = (& gitm prompt 2>$null); if ($identity) { Write-Host -NoNewline $base; Write-Host -NoNewline -ForegroundColor Cyan "[$identity] "; return " " } }; return $base }`)
	case "starship":
		fmt.Print(`# GitMultiverse integration for Starship
# Add this to your ~/.config/starship.toml

[custom.gitm]
command = "gitm prompt --format short"
when = "gitm prompt --format short"
format = "[$output]($style) "
style = "bold cyan"
description = "Current Git identity from GitMultiverse"
`)
	default:
		return fmt.Errorf("unsupported shell: %s (use bash, zsh, powershell, or starship)", shell)
	}
	return nil
}

func init() {
	promptCmd.Flags().String("install", "", "Print install script for shell (bash, zsh, powershell, starship)")
	promptCmd.Flags().String("format", "", "Output format (default, short, json)")
	RootCmd.AddCommand(promptCmd)
}
