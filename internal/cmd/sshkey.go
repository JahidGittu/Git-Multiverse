package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gitmultiverse/gitmultiverse/internal/models"
	"github.com/gitmultiverse/gitmultiverse/internal/repository"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

// sshKeyCmd represents the ssh-key command
var sshKeyCmd = &cobra.Command{
	Use:     "ssh-key",
	Aliases: []string{"key"},
	Short:   "Manage SSH keys",
	Long:  `Manage SSH keys for Git authentication. Run without subcommand for interactive menu (↑↓ arrow keys).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("\n  🔐 SSH Key Management (↑↓ select, Enter to run)")
		idx, err := SelectOption("What would you like to do?", []string{
			"Generate a new key",
			"List all keys",
			"Delete a key",
			"Show key details",
		}, 0)
		if err != nil {
			if IsInterrupt(err) {
				fmt.Println("\n  Cancelled.")
				return nil
			}
			return err
		}
		children := []*cobra.Command{sshKeyGenerateCmd, sshKeyListCmd, sshKeyDeleteCmd, sshKeyShowCmd}
		return children[idx].RunE(children[idx], nil)
	},
}

// sshKeyGenerateCmd represents the ssh-key generate command
var sshKeyGenerateCmd = &cobra.Command{
	Use:   "generate",
	Short: "Generate a new SSH key",
	Long: `Generate a new SSH key pair for Git authentication.

Run without flags for interactive mode (↑↓ arrow keys).
Examples:
  gitm ssh-key generate --name work-key --type ed25519
  gitm ssh-key generate  # interactive`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		keyType, _ := cmd.Flags().GetString("type")
		bits, _ := cmd.Flags().GetInt("bits")

		// Interactive mode when name omitted
		if name == "" {
			var err error
			name, err = InputString("Key name (e.g. work-key, personal-rsa):", "id_ed25519_gitm", true)
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
		}
		if keyType == "" || (keyType != "ed25519" && keyType != "rsa") {
			kt, err := SelectOptionWithValue("Key type:", []string{"ed25519", "rsa"}, "ed25519")
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			keyType = kt
		}
		if keyType == "rsa" && bits == 0 {
			b, err := SelectOptionWithValue("RSA key size:", []string{"2048", "4096"}, "4096")
			if err != nil {
				if IsInterrupt(err) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return err
			}
			bits = 4096
			if b == "2048" {
				bits = 2048
			}
		} else if keyType == "ed25519" {
			bits = 0
		}

		if err := services.ValidateSSHKeyName(name); err != nil {
			return err
		}
		if home, hErr := os.UserHomeDir(); hErr == nil {
			privPath := filepath.Join(home, ".ssh", name)
			if _, statErr := os.Stat(privPath); statErr == nil {
				return fmt.Errorf("SSH key %q already exists on disk (%s); choose a different key name", name, privPath)
			}
		}

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		// Get or create guest user
		userRepo := repository.NewUserRepository(db)
		ctx := context.Background()
		user, err := userRepo.FindOrCreateGuest(ctx, "GitMultiverse User")
		if err != nil {
			return fmt.Errorf("failed to get user: %w", err)
		}

		masterKey, err := services.GetOrCreateDeviceMasterKey()
		if err != nil {
			return fmt.Errorf("failed to resolve vault master key: %w", err)
		}
		encService, err := services.NewEncryptionService(masterKey)
		if err != nil {
			return fmt.Errorf("failed to initialize encryption: %w", err)
		}

		fmt.Printf("🔐 Generating %s SSH key pair...\n", keyType)

		// Generate SSH key pair
		privateKey, publicKey, fingerprint, err := encService.GenerateSSHKeyPair(keyType, bits)
		if err != nil {
			return fmt.Errorf("failed to generate SSH key: %w", err)
		}

		// Encrypt private key
		encryptedPrivateKey, err := encService.Encrypt(privateKey)
		if err != nil {
			return fmt.Errorf("failed to encrypt private key: %w", err)
		}

		// Create SSH key record
		sshKey := &models.SSHKey{
			UserID:              user.ID,
			Name:                name,
			PublicKey:           strings.TrimSpace(publicKey),
			EncryptedPrivateKey: encryptedPrivateKey,
			Fingerprint:         fingerprint,
			KeyType:             keyType,
		}

		// Save to database
		sshKeyRepo := repository.NewSSHKeyRepository(db)
		if err := sshKeyRepo.Create(ctx, sshKey); err != nil {
			return fmt.Errorf("failed to save SSH key: %w", err)
		}

		diskPath, writeErr := services.WriteSSHKeyToDisk(name, privateKey, sshKey.PublicKey)
		if writeErr != nil {
			_ = sshKeyRepo.Delete(ctx, sshKey.ID)
			return fmt.Errorf("failed to write SSH key to ~/.ssh: %w", writeErr)
		}

		fmt.Println("\n✅ SSH key generated successfully!")
		fmt.Println("\n📋 Key Details:")
		fmt.Printf("   Name:        %s\n", name)
		fmt.Printf("   Type:        %s\n", keyType)
		fmt.Printf("   Fingerprint: %s\n", fingerprint)
		fmt.Printf("   Disk Path:   %s\n", diskPath)
		fmt.Println("\n🔑 Public Key:")
		fmt.Println(publicKey)
		fmt.Println("\n💡 Add this public key to your Git provider:")
		fmt.Println("   GitHub:    Settings → SSH and GPG keys → New SSH key")
		fmt.Println("   GitLab:    Preferences → SSH Keys")
		fmt.Println("   Bitbucket: Personal settings → SSH keys")

		return nil
	},
}

// sshKeyListCmd represents the ssh-key list command
var sshKeyListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all SSH keys",
	Long:  "List all SSH keys stored in GitMultiverse.",
	RunE: func(cmd *cobra.Command, args []string) error {
		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		// Get primary guest user deterministically
		user, uErr := repository.NewUserRepository(db).FindGuest(context.Background())
		if uErr != nil {
			fmt.Println("No SSH keys found.")
			return nil
		}

		sshKeyRepo := repository.NewSSHKeyRepository(db)
		keys, err := sshKeyRepo.FindByUserID(context.Background(), user.ID)
		if err != nil {
			return fmt.Errorf("failed to list SSH keys: %w", err)
		}

		if len(keys) == 0 {
			fmt.Println("No SSH keys configured yet.")
			fmt.Println("\nUse 'gitm ssh-key generate' to create a new key.")
			return nil
		}

		fmt.Println("\n🔐 Stored SSH Keys:")
		fmt.Println(strings.Repeat("─", 90))
		fmt.Printf("%-8s %-20s %-12s %-40s\n", "ID", "Name", "Type", "Fingerprint")
		fmt.Println(strings.Repeat("─", 90))

		for _, key := range keys {
			shortID := key.ID.String()[:8]
			fmt.Printf("%-8s %-20s %-12s %-40s\n",
				shortID,
				truncate(key.Name, 20),
				key.KeyType,
				truncate(key.Fingerprint, 40),
			)
		}

		fmt.Println(strings.Repeat("─", 90))
		fmt.Printf("\nTotal: %d key(s)\n", len(keys))

		return nil
	},
}

// sshKeyDeleteCmd represents the ssh-key delete command
var sshKeyDeleteCmd = &cobra.Command{
	Use:     "delete [key-id]",
	Aliases: []string{"del"},
	Short:   "Delete an SSH key",
	Long:  "Delete an SSH key. Run without ID for interactive selection (↑↓ arrow keys).",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		force, _ := cmd.Flags().GetBool("force")

		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		sshKeyRepo := repository.NewSSHKeyRepository(db)
		ctx := context.Background()

		var key *models.SSHKey
		if len(args) > 0 {
			id, parseErr := uuid.Parse(args[0])
			if parseErr != nil {
				return fmt.Errorf("invalid key ID: %w", parseErr)
			}
			key, err = sshKeyRepo.FindByID(ctx, id)
			if err != nil {
				return fmt.Errorf("SSH key not found: %w", err)
			}
		} else {
			user, uErr := repository.NewUserRepository(db).FindGuest(ctx)
			if uErr != nil {
				return fmt.Errorf("no user found")
			}
			keys, kErr := sshKeyRepo.FindByUserID(ctx, user.ID)
			if kErr != nil || len(keys) == 0 {
				return fmt.Errorf("no SSH keys. Generate one with: gitm ssh-key generate")
			}
			options := make([]string, len(keys))
			for i, k := range keys {
				options[i] = fmt.Sprintf("%s (%s)", k.Name, truncate(k.Fingerprint, 20))
			}
			idx, selErr := SelectOption("Select key to delete:", options, 0)
			if selErr != nil {
				if IsInterrupt(selErr) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return selErr
			}
			key = &keys[idx]
		}

		id := key.ID

		// Confirm deletion
		if !force {
			ok, err := Confirm(fmt.Sprintf("Delete SSH key '%s' (%s)?", key.Name, key.Fingerprint), false)
			if err != nil || !ok {
				fmt.Println("  Cancelled.")
				return nil
			}
		}

		// Delete key cleanly along with generated disk keypair (imported keys stay on disk)
		if err := services.RemoveSSHKeyCompletely(db, ctx, key.UserID, id); err != nil {
			return fmt.Errorf("failed to delete SSH key: %w", err)
		}

		fmt.Printf("✅ SSH key '%s' deleted successfully!\n", key.Name)
		return nil
	},
}

// sshKeyShowCmd represents the ssh-key show command
var sshKeyShowCmd = &cobra.Command{
	Use:   "show [key-id]",
	Short: "Show SSH key details",
	Long:  "Display the public key. Run without ID for interactive selection (↑↓ arrow keys).",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		sshKeyRepo := repository.NewSSHKeyRepository(db)
		ctx := context.Background()

		var key *models.SSHKey
		if len(args) > 0 {
			id, parseErr := uuid.Parse(args[0])
			if parseErr != nil {
				return fmt.Errorf("invalid key ID: %w", parseErr)
			}
			key, err = sshKeyRepo.FindByID(ctx, id)
			if err != nil {
				return fmt.Errorf("SSH key not found: %w", err)
			}
		} else {
			user, uErr := repository.NewUserRepository(db).FindGuest(ctx)
			if uErr != nil {
				return fmt.Errorf("no user found")
			}
			keys, kErr := sshKeyRepo.FindByUserID(ctx, user.ID)
			if kErr != nil || len(keys) == 0 {
				return fmt.Errorf("no SSH keys. Generate one with: gitm ssh-key generate")
			}
			options := make([]string, len(keys))
			for i, k := range keys {
				options[i] = fmt.Sprintf("%s (%s)", k.Name, truncate(k.Fingerprint, 20))
			}
			idx, selErr := SelectOption("Select key to show:", options, 0)
			if selErr != nil {
				if IsInterrupt(selErr) {
					fmt.Println("\n  Cancelled.")
					return nil
				}
				return selErr
			}
			key = &keys[idx]
		}

		fmt.Println("\n🔐 SSH Key Details:")
		fmt.Println(strings.Repeat("─", 60))
		fmt.Printf("Name:        %s\n", key.Name)
		fmt.Printf("Type:        %s\n", key.KeyType)
		fmt.Printf("Fingerprint: %s\n", key.Fingerprint)
		fmt.Printf("Created:     %s\n", key.CreatedAt.Format("2006-01-02 15:04:05"))
		fmt.Println(strings.Repeat("─", 60))
		fmt.Println("\nPublic Key:")
		fmt.Println(key.PublicKey)

		return nil
	},
}

func init() {
	RootCmd.AddCommand(sshKeyCmd)
	sshKeyCmd.AddCommand(sshKeyGenerateCmd)
	sshKeyCmd.AddCommand(sshKeyListCmd)
	sshKeyCmd.AddCommand(sshKeyDeleteCmd)
	sshKeyCmd.AddCommand(sshKeyShowCmd)

	// Generate flags
	sshKeyGenerateCmd.Flags().StringP("name", "n", "", "Key name (omit for interactive)")
	sshKeyGenerateCmd.Flags().StringP("type", "t", "ed25519", "Key type (ed25519, rsa)")
	sshKeyGenerateCmd.Flags().IntP("bits", "b", 0, "Key bits (for RSA: 2048, 4096)")

	// Delete flags
	sshKeyDeleteCmd.Flags().BoolP("force", "f", false, "Force deletion without confirmation")
}
