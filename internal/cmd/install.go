package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/spf13/cobra"
)

// installCmd represents the install command
var installCmd = &cobra.Command{
	Use:   "install",
	Short: "Install GitMultiverse git interceptor",
	Long: `Install the GitMultiverse git interceptor to automatically handle Git accounts.

This command will:
1. Build the git-interceptor binary
2. Add it to your PATH with higher priority than the system git
3. Configure your shell to use the interceptor

The interceptor works transparently - it only activates during 'git clone' commands
and passes all other commands through to the real git binary.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		force, _ := cmd.Flags().GetBool("force")

		fmt.Println("🔧 Installing GitMultiverse Git Interceptor...")
		fmt.Println()

		// Get config directory
		configDir := getConfigDir()
		binDir := filepath.Join(configDir, "bin")

		// Create bin directory
		if err := os.MkdirAll(binDir, 0755); err != nil {
			return fmt.Errorf("failed to create bin directory: %w", err)
		}

		// Determine binary name
		gitBinaryName := "git"
		if runtime.GOOS == "windows" {
			gitBinaryName = "git.exe"
		}

		interceptorPath := filepath.Join(binDir, gitBinaryName)

		// Check if already installed
		if _, err := os.Stat(interceptorPath); err == nil && !force {
			fmt.Println("⚠️  Git interceptor is already installed.")
			fmt.Printf("   Location: %s\n", interceptorPath)
			fmt.Println("\nUse --force to reinstall.")
			return nil
		}

		// Find the git-interceptor binary
		exePath, err := os.Executable()
		if err != nil {
			return fmt.Errorf("failed to get executable path: %w", err)
		}
		exeDir := filepath.Dir(exePath)

		gitIntName := "git-interceptor"
		if runtime.GOOS == "windows" {
			gitIntName = "git-interceptor.exe"
		}
		sourcePath := ""
		candidates := []string{filepath.Join(exeDir, gitIntName)}
		if home, hErr := os.UserHomeDir(); hErr == nil {
			if runtime.GOOS == "windows" {
				if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
					candidates = append(candidates, filepath.Join(localApp, "GitMultiverse", "bin", gitIntName))
				}
				candidates = append(candidates, filepath.Join(`C:\Program Files\GitMultiverse\bin`, gitIntName))
			} else {
				candidates = append(candidates, filepath.Join(home, ".local", "share", "gitmultiverse", "bin", gitIntName))
			}
		}
		for _, c := range candidates {
			if info, sErr := os.Stat(c); sErr == nil && !info.IsDir() {
				sourcePath = c
				break
			}
		}

		// If running inside source tree with go.mod, attempt building git-interceptor directly.
		if sourcePath == "" {
			fallbackTarget := filepath.Join(exeDir, gitIntName)
			if _, modErr := os.Stat("go.mod"); modErr == nil {
				fmt.Println("📦 Building git-interceptor binary from source...")
				buildCmd := exec.Command("go", "build", "-o", fallbackTarget, "./cmd/git-interceptor")
				buildCmd.Stdout = os.Stdout
				buildCmd.Stderr = os.Stderr
				if bErr := buildCmd.Run(); bErr != nil {
					return fmt.Errorf("failed to build git-interceptor: %w", bErr)
				}
				sourcePath = fallbackTarget
			} else {
				return fmt.Errorf("git-interceptor binary not found beside %s; reinstall GitMultiverse or run 'gitm clone' / 'gitm init' directly", exeDir)
			}
		}

		// Copy/rename the interceptor
		if err := copyFile(sourcePath, interceptorPath); err != nil {
			return fmt.Errorf("failed to install interceptor: %w", err)
		}

		// Make executable (not needed on Windows, but harmless)
		if err := os.Chmod(interceptorPath, 0755); err != nil {
			fmt.Printf("Warning: Could not set executable permissions: %v\n", err)
		}

		fmt.Println("✅ Git interceptor installed!")
		fmt.Printf("   Location: %s\n", interceptorPath)
		fmt.Println()

		// Print shell configuration instructions
		printShellInstructions(binDir)

		return nil
	},
}

// uninstallCmd represents the uninstall command
var uninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Uninstall GitMultiverse git interceptor",
	Long:  `Remove the GitMultiverse git interceptor from your system.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("🔧 Uninstalling GitMultiverse Git Interceptor...")

		configDir := getConfigDir()
		binDir := filepath.Join(configDir, "bin")

		gitBinaryName := "git"
		if runtime.GOOS == "windows" {
			gitBinaryName = "git.exe"
		}

		interceptorPath := filepath.Join(binDir, gitBinaryName)

		// Remove interceptor
		if err := os.Remove(interceptorPath); err != nil {
			if os.IsNotExist(err) {
				fmt.Println("ℹ️  Git interceptor is not installed.")
				return nil
			}
			return fmt.Errorf("failed to remove interceptor: %w", err)
		}

		fmt.Println("✅ Git interceptor removed!")
		fmt.Println()
		fmt.Println("⚠️  Remember to remove the following from your shell configuration:")
		fmt.Printf("   export PATH=\"%s:$PATH\"\n", binDir)

		return nil
	},
}

func init() {
	RootCmd.AddCommand(installCmd)
	RootCmd.AddCommand(uninstallCmd)

	installCmd.Flags().BoolP("force", "f", false, "Force reinstallation")
}

// printShellInstructions prints shell configuration instructions
func printShellInstructions(binDir string) {
	fmt.Println("📋 To complete installation, add the following to your shell configuration:")
	fmt.Println()

	switch runtime.GOOS {
	case "windows":
		fmt.Println("Windows (PowerShell):")
		fmt.Printf("   $env:PATH = \"%s;$env:PATH\"\n", binDir)
		fmt.Println("   Add to your PowerShell profile to make permanent")
		fmt.Println()
		fmt.Println("Windows (Command Prompt):")
		fmt.Printf("   set PATH=%s;%%PATH%%\n", binDir)
	default:
		// Unix-like systems
		fmt.Println("Bash (~/.bashrc):")
		fmt.Printf("   export PATH=\"%s:$PATH\"\n", binDir)
		fmt.Println()
		fmt.Println("Zsh (~/.zshrc):")
		fmt.Printf("   export PATH=\"%s:$PATH\"\n", binDir)
		fmt.Println()
		fmt.Println("Fish (~/.config/fish/config.fish):")
		fmt.Printf("   set -x PATH %s $PATH\n", binDir)
	}

	fmt.Println()
	fmt.Println("📝 After updating your shell configuration, restart your terminal or run:")
	fmt.Println("   source ~/.bashrc  # or ~/.zshrc, etc.")
	fmt.Println()
	fmt.Println("✨ Then use 'git clone' normally - GitMultiverse will handle the rest!")
}

// copyFile copies a file from src to dst with proper permissions and directory creation
func copyFile(src, dst string) error {
	// Ensure source file exists and is readable
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("source file not accessible: %w", err)
	}

	if !srcInfo.Mode().IsRegular() {
		return fmt.Errorf("source is not a regular file")
	}

	// Create destination directory if it doesn't exist
	dstDir := filepath.Dir(dst)
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}

	// Read source file
	input, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("failed to read source file: %w", err)
	}

	// Write destination file with appropriate permissions
	perm := srcInfo.Mode() & 0777
	if err = os.WriteFile(dst, input, perm); err != nil {
		return fmt.Errorf("failed to write destination file: %w", err)
	}

	return nil
}
