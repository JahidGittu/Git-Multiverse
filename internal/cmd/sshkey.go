package cmd

import (
	"context"
	"fmt"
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
	Long:  `Manage SSH keys for Git authentication. Generate new keys or add existing ones.`,
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("Use one of the subcommands: generate, add, list, delete")
	},
}

// sshKeyGenerateCmd represents the ssh-key generate command
var sshKeyGenerateCmd = &cobra.Command{
	Use:   "generate",
	Short: "Generate a new SSH key",
	Long: `Generate a new SSH key pair for Git authentication.

Example:
  gitm ssh-key generate --name work-key --type ed25519
  gitm ssh-key generate --name personal-rsa --type rsa --bits 4096`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		keyType, _ := cmd.Flags().GetString("type")
		bits, _ := cmd.Flags().GetInt("bits")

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

		// Generate encryption service with a default key (in production, use user-provided passphrase)
		encService, err := services.NewEncryptionService(user.ID.String())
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

		fmt.Println("\n✅ SSH key generated successfully!")
		fmt.Println("\n📋 Key Details:")
		fmt.Printf("   Name:        %s\n", name)
		fmt.Printf("   Type:        %s\n", keyType)
		fmt.Printf("   Fingerprint: %s\n", fingerprint)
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

		// Get user
		var user models.User
		result := db.Where("is_guest = ?", true).First(&user)
		if result.Error != nil {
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
	Long:  "Delete an SSH key from GitMultiverse.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		keyID := args[0]
		force, _ := cmd.Flags().GetBool("force")

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		sshKeyRepo := repository.NewSSHKeyRepository(db)
		ctx := context.Background()

		// Parse UUID
		id, err := uuid.Parse(keyID)
		if err != nil {
			return fmt.Errorf("invalid key ID: %w", err)
		}

		// Find key
		key, err := sshKeyRepo.FindByID(ctx, id)
		if err != nil {
			return fmt.Errorf("SSH key not found: %w", err)
		}

		// Confirm deletion
		if !force {
			fmt.Println()
			fmt.Println("🗑️  Delete SSH key")
			fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			fmt.Printf("  Name:        %s\n", key.Name)
			fmt.Printf("  Fingerprint: %s\n", key.Fingerprint)
			fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			fmt.Print("  Delete? [y/N]: ")
			var response string
			_, _ = fmt.Scanln(&response)
			if strings.ToLower(response) != "y" && strings.ToLower(response) != "yes" {
				fmt.Println("  Cancelled.")
				return nil
			}
			fmt.Println()
		}

		// Delete key
		if err := sshKeyRepo.Delete(ctx, id); err != nil {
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
	Long:  "Display the public key for a given SSH key ID.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		keyID := args[0]

		// Initialize database
		db, err := initDB()
		if err != nil {
			return fmt.Errorf("failed to initialize database: %w", err)
		}

		sshKeyRepo := repository.NewSSHKeyRepository(db)
		ctx := context.Background()

		// Parse UUID
		id, err := uuid.Parse(keyID)
		if err != nil {
			return fmt.Errorf("invalid key ID: %w", err)
		}

		// Find key
		key, err := sshKeyRepo.FindByID(ctx, id)
		if err != nil {
			return fmt.Errorf("SSH key not found: %w", err)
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
	sshKeyGenerateCmd.Flags().StringP("name", "n", "", "Key name (required)")
	sshKeyGenerateCmd.Flags().StringP("type", "t", "ed25519", "Key type (ed25519, rsa)")
	sshKeyGenerateCmd.Flags().IntP("bits", "b", 0, "Key bits (for RSA: 2048, 4096)")
	_ = sshKeyGenerateCmd.MarkFlagRequired("name")

	// Delete flags
	sshKeyDeleteCmd.Flags().BoolP("force", "f", false, "Force deletion without confirmation")
}
