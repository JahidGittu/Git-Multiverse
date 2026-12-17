package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/repository"
	"github.com/JahidGittu/Git-Multiverse/internal/services"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

var envCmd = &cobra.Command{
	Use:   "env",
	Short: "Encrypt .env files, inject child process env, and share secrets",
	Long: `Manage project .env secrets without plaintext disk leaks:
  gitm env                 Inspect .env and .env.gitm files (values masked)
  gitm env lock [.env]     Encrypt values into Git-safe .env.gitm + update .gitignore
  gitm env unlock          Decrypt .env.gitm back to local .env
  gitm env rotate          Rotate DEK and re-wrap active recipients
  gitm env run -- <cmd>    Inject decrypted secrets into child env (avoids disk .env)
  gitm env seal --to ...   Encrypt .env directly to teammate GitHub SSH key
  gitm env open [file]     Decrypt a .env.sealed message using your SSH/vault key
  gitm env share [.env]    Serve a bot-proof 1-time LAN link (key in #fragment)`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runEnvInspectCommand()
	},
}

var (
	envLockOut               string
	envLockRecipients        []string
	envLockRemoveRecipients  []string
	envLockReplaceRecipients bool
	envLockAllowClassical    bool
	envLockAllowRSA          bool
	envLockYes               bool
	envLockNoIgnore          bool
	envLockTeam              bool
	envUnlockOut             string
	envUnlockForce           bool
	envRotateNoLocal         bool
	envRunFile               string
	envRunEphemeral          bool
	envRunAllowDangerous     bool
	envSealTo                []string
	envSealOut               string
	envSealStdout            bool
	envSealAllowRSA          bool
	envSealYes               bool
	envOpenOut               string
	envShareViews            int
	envShareExpires          string
	envShareLoopback         bool
	envShareInsecureLAN      bool
	envFetchPin              string
	envFetchOut              string
	envInspectJSON           bool
	envAutoShadowStage       bool
	envAutoShadowEnable      bool
	envAutoShadowDis         bool
	envAutoShadowForce       bool
	envAutoShadowQuiet       bool
)

func printEnvVaultRecipientMode(mode string) {
	switch mode {
	case "pq-only":
		fmt.Println("  Recipient set: PQ-hybrid only")
	case "mixed-pq-non-pq":
		fmt.Println("  WARNING: Mixed PQ + non-PQ recipients; this vault is not PQ-only.")
	case "non-pq-only":
		fmt.Println("  WARNING: Non-PQ recipients only; this vault is not PQ-only.")
	default:
		fmt.Println("  WARNING: Recipient protection mode could not be determined.")
	}
}

var envLockCmd = &cobra.Command{
	Use:   "lock [file]",
	Short: "Encrypt .env values into Git-committable .env.gitm",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		src := ".env"
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			src = args[0]
		}
		repoRoot, _ := resolveCurrentRepoForEnv()
		rawRecips := append([]string{}, envLockRecipients...)
		if envLockTeam && repoRoot != "" {
			teamRecips, tErr := resolveTeammateKeysForEnvCommand(cmd.Context(), repoRoot, envLockAllowRSA, envLockYes)
			if tErr != nil {
				return tErr
			}
			rawRecips = append(rawRecips, teamRecips...)
		}
		extraSpecs, err := resolveRecipientSpecsInteractive(cmd.Context(), rawRecips, envLockAllowRSA, envLockYes)
		if err != nil {
			return err
		}
		res, err := services.LockEnvFileWithOptions(repoRoot, src, envLockOut, services.EnvLockOptions{
			ExtraRecipients:   extraSpecs,
			RemoveRecipients:  envLockRemoveRecipients,
			ReplaceRecipients: envLockReplaceRecipients,
			IncludeLocal:      true,
			AllowClassical:    envLockAllowClassical,
			EnsureIgnore:      !envLockNoIgnore,
		})
		if err != nil {
			return err
		}
		fmt.Printf("\n  Encrypted %d variable(s) -> %s\n", res.VarCount, res.VaultFile)
		fmt.Printf("  Recipients (%d): %s\n", res.RecipientCount, strings.Join(res.Recipients, ", "))
		printEnvVaultRecipientMode(res.CryptoMode)
		if len(res.RemovedRecipients) > 0 {
			fmt.Printf("  Removed recipients (%d): %s\n", len(res.RemovedRecipients), strings.Join(res.RemovedRecipients, ", "))
		}
		if res.GitignoreAdded {
			fmt.Println("  Updated .gitignore to block plaintext .env while keeping .env.gitm committable.")
		}
		fmt.Println("  Run without leaving a plaintext .env file on disk: gitm env run -- <your command>")
		return nil
	},
}

var envUnlockCmd = &cobra.Command{
	Use:   "unlock [vault-file]",
	Short: "Decrypt .env.gitm back to plaintext .env on this machine",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		vault := ".env.gitm"
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			vault = args[0]
		}
		outPath, count, err := services.UnlockEnvFile(vault, envUnlockOut, envUnlockForce, nil)
		if err != nil {
			return err
		}
		fmt.Printf("Decrypted %d variable(s) -> %s (mode 0600)\n", count, outPath)
		return nil
	},
}

var envRotateCmd = &cobra.Command{
	Use:   "rotate [vault-file]",
	Short: "Rotate DEK and update authorized recipients in .env.gitm",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		vault := ".env.gitm"
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			vault = args[0]
		}
		repoRoot, _ := resolveCurrentRepoForEnv()
		rawRecips := append([]string{}, envLockRecipients...)
		if envLockTeam && repoRoot != "" {
			teamRecips, tErr := resolveTeammateKeysForEnvCommand(cmd.Context(), repoRoot, envLockAllowRSA, envLockYes)
			if tErr != nil {
				return tErr
			}
			rawRecips = append(rawRecips, teamRecips...)
		}
		extraSpecs, err := resolveRecipientSpecsInteractive(cmd.Context(), rawRecips, envLockAllowRSA, envLockYes)
		if err != nil {
			return err
		}
		res, err := services.RotateEnvFileWithOptions(repoRoot, vault, services.EnvLockOptions{
			ExtraRecipients:   extraSpecs,
			RemoveRecipients:  envLockRemoveRecipients,
			ReplaceRecipients: envLockReplaceRecipients,
			IncludeLocal:      !envRotateNoLocal,
			AllowClassical:    envLockAllowClassical,
		})
		if err != nil {
			return err
		}
		fmt.Printf("\n  Rotated encryption key for %d variable(s) in %s\n", res.VarCount, res.VaultFile)
		fmt.Printf("  Active recipients (%d): %s\n", res.RecipientCount, strings.Join(res.Recipients, ", "))
		printEnvVaultRecipientMode(res.CryptoMode)
		if len(res.RemovedRecipients) > 0 {
			fmt.Printf("  Removed recipients (%d): %s\n", len(res.RemovedRecipients), strings.Join(res.RemovedRecipients, ", "))
		}
		fmt.Println("  Note: if revoking a former teammate, also rotate API/DB secret values upstream.")
		return nil
	},
}

var envRunCmd = &cobra.Command{
	Use:   "run -- <command...>",
	Short: "Inject .env.gitm secrets into child process env without writing plaintext .env",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		envFile := strings.TrimSpace(envRunFile)
		if envFile == "" {
			if _, err := os.Lstat(".env.gitm"); err == nil {
				envFile = ".env.gitm"
			} else {
				envFile = ".env"
			}
		}
		code, err := services.RunWithVaultEnvWithOptions(cmd.Context(), envFile, args, services.EnvRunOptions{
			MaterializeEphemeral: envRunEphemeral,
			AllowDangerous:       envRunAllowDangerous,
		})
		if err != nil {
			if code == ExitSafetyBlock {
				return newSafetyBlockError(err.Error())
			}
			if code != 0 {
				return fmt.Errorf("command exited with code %d: %w", code, err)
			}
			return err
		}
		return nil
	},
}

var envSealCmd = &cobra.Command{
	Use:   "seal [file] --to <github:user | ssh-pubkey | age-key>",
	Short: "Encrypt .env directly to a teammate's GitHub SSH public key",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		src := ".env"
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			src = args[0]
		}
		if len(envSealTo) == 0 {
			return fmt.Errorf("specify at least one recipient with --to (e.g., --to github:username)")
		}
		if _, err := services.EnsureRegularSafeFile(src, true); err != nil {
			return fmt.Errorf("unsafe env file: %w", err)
		}
		plain, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		specs, err := resolveRecipientSpecsInteractive(cmd.Context(), envSealTo, envSealAllowRSA, envSealYes)
		if err != nil {
			return err
		}
		armored, labels, err := services.SealEnvToRecipients(plain, specs)
		if err != nil {
			return err
		}
		if envSealStdout {
			fmt.Print(armored)
			return nil
		}
		outPath := strings.TrimSpace(envSealOut)
		if outPath == "" {
			outPath = src + ".sealed"
		}
		if _, err := services.EnsureRegularSafeFile(outPath, false); err != nil {
			return err
		}
		if err := os.WriteFile(outPath, []byte(armored), 0600); err != nil {
			return err
		}
		fmt.Printf("\n  Sealed %s -> %s\n", src, outPath)
		fmt.Printf("  Locked for: %s\n", strings.Join(labels, ", "))
		fmt.Printf("  Recipient opens with: gitm env open %s\n", filepath.Base(outPath))
		return nil
	},
}

var envOpenCmd = &cobra.Command{
	Use:   "open [sealed-file]",
	Short: "Decrypt a .env.sealed message received from a teammate",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		src := ".env.sealed"
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			src = args[0]
		}
		if _, err := services.EnsureRegularSafeFile(src, true); err != nil {
			return err
		}
		sealed, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		plain, err := services.OpenSealedEnv(sealed, nil)
		if err != nil {
			return err
		}
		if strings.TrimSpace(envOpenOut) != "" {
			if _, err := services.EnsureRegularSafeFile(envOpenOut, false); err != nil {
				return err
			}
			if err := os.WriteFile(envOpenOut, plain, 0600); err != nil {
				return err
			}
			fmt.Printf("Decrypted sealed env -> %s (mode 0600)\n", envOpenOut)
			return nil
		}
		fmt.Print(string(plain))
		return nil
	},
}

var envShareCmd = &cobra.Command{
	Use:   "share [file]",
	Short: "[experimental over LAN] Create a bot-proof 1-time link (key stays inside URL #fragment)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		src := ".env"
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			src = args[0]
		}
		if _, err := services.EnsureRegularSafeFile(src, true); err != nil {
			return err
		}
		ttl, err := time.ParseDuration(envShareExpires)
		if err != nil || ttl <= 0 {
			return fmt.Errorf("invalid --expires duration %q (use e.g. 10m, 1h)", envShareExpires)
		}
		var payload []byte
		if services.HasEncryptedVaultStructureFile(src) {
			entries, eol, dek, dErr := services.DecryptVaultEntries(src, nil)
			if dErr != nil {
				return dErr
			}
			for i := range dek {
				dek[i] = 0
			}
			payload = []byte(services.SerializeDotEnv(entries, eol))
		} else {
			payload, err = os.ReadFile(src)
			if err != nil {
				return err
			}
		}

		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
		defer stop()

		sess, err := services.StartBotProofShareServerWithOptions(ctx, payload, services.EnvShareOptions{
			MaxViews:     envShareViews,
			TTL:          ttl,
			LoopbackOnly: envShareLoopback,
			InsecureLAN:  envShareInsecureLAN,
			UseTLS:       !envShareLoopback && !envShareInsecureLAN,
		})
		if err != nil {
			return err
		}
		defer func() { _ = sess.Close() }()

		fmt.Println("\n  Bot-Proof 1-Time Encrypted Share Ready:")
		fmt.Printf("  URL: %s\n", sess.URL)
		if sess.SPKIPin != "" {
			fmt.Printf("  TLS Pin: %s\n", sess.SPKIPin)
			fmt.Printf("  CLI Receive: gitm env fetch %q --pin %q\n", sess.URL, sess.SPKIPin)
		} else {
			fmt.Printf("  CLI Receive: gitm env fetch %q\n", sess.URL)
		}
		fmt.Printf("  Max views: %d  |  Expires: %s\n", sess.MaxViews, sess.ExpiresAt.Format("15:04:05"))
		fmt.Println("  Link preview bots (Slack/WhatsApp) will NOT consume views; waiting for Reveal click or Ctrl+C...")

		<-sess.WaitExpired
		fmt.Printf("  Share session ended cleanly (views revealed: %d).\n", sess.ViewsUsed())
		return nil
	},
}

var envFetchCmd = &cobra.Command{
	Use:   "fetch <share-url>",
	Short: "Fetch and decrypt a 1-time 'gitm env share' link directly in the CLI",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		plain, err := services.FetchBotProofShareURL(cmd.Context(), args[0], envFetchPin)
		if err != nil {
			return err
		}
		if strings.TrimSpace(envFetchOut) != "" {
			if _, err := services.EnsureRegularSafeFile(envFetchOut, false); err != nil {
				return err
			}
			if err := os.WriteFile(envFetchOut, plain, 0600); err != nil {
				return err
			}
			fmt.Printf("Decrypted shared env -> %s (mode 0600)\n", envFetchOut)
			return nil
		}
		fmt.Print(string(plain))
		return nil
	},
}

func resolveCurrentRepoForEnv() (string, bool) {
	wd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	return pkgGit.ResolveGitWorktreeRoot(wd)
}

func runEnvInspectCommand() error {
	root, ok := resolveCurrentRepoForEnv()
	if !ok {
		return fmt.Errorf("current directory is not inside a valid Git repository (.git required)")
	}
	files, err := services.InspectRepoEnvFiles(root)
	if err != nil {
		return err
	}
	if envInspectJSON {
		b, jErr := json.MarshalIndent(files, "", "  ")
		if jErr != nil {
			return jErr
		}
		fmt.Println(string(b))
		return nil
	}
	if len(files) == 0 {
		fmt.Printf("\n  No .env or .env.gitm files found in %s\n", filepath.Base(root))
		return nil
	}
	fmt.Printf("\n  Environment files in %s (.git verified):\n\n", filepath.Base(root))
	for _, f := range files {
		ig := "NOT gitignored"
		if f.GitIgnored {
			ig = "gitignored"
		} else if f.Kind == "vault" || f.Kind == "sealed" || f.Kind == "template" {
			ig = "safe to commit"
		}
		if f.DriftFromPlaintext {
			fmt.Printf("  %-20s [%-9s | %d vars | %s | DRIFT vs .env.gitm]\n", f.Name, f.Kind, f.VarCount, ig)
		} else {
			fmt.Printf("  %-20s [%-9s | %d vars | %s]\n", f.Name, f.Kind, f.VarCount, ig)
		}
		for _, k := range f.Keys {
			fmt.Printf("      %s = %s\n", k.Key, k.MaskedValue)
		}
	}
	fmt.Println()
	return nil
}

func resolveTeammateKeysForEnvCommand(ctx context.Context, repoRoot string, allowRSA, autoConfirm bool) ([]string, error) {
	db, dbErr := initDB()
	var userID uuid.UUID
	if dbErr == nil && db != nil {
		if u, uErr := repository.NewUserRepository(db).FindOrCreateGuest(ctx, "GitMultiverse User"); uErr == nil && u != nil {
			userID = u.ID
		}
	} else {
		db = nil
	}
	disc, err := services.DiscoverRepoTeammates(ctx, db, userID, repoRoot, allowRSA)
	if err != nil {
		return nil, err
	}
	if disc.SourceNote != "" {
		fmt.Printf("  %s\n", disc.SourceNote)
	}
	var ready []services.RepoTeammateKey
	for _, t := range disc.Teammates {
		if t.IsSelf {
			continue
		}
		if t.Ready {
			ready = append(ready, t)
		} else if t.Reason != "" {
			fmt.Printf("  [skip] @%-16s — %s\n", t.Username, t.Reason)
		}
	}
	if len(ready) == 0 {
		fmt.Println("  No teammates with usable GitHub SSH keys discovered automatically (use --to github:<user>).")
		return nil, nil
	}

	var chosen []services.RepoTeammateKey
	if autoConfirm || services.IsNonInteractiveEnv() || !IsInteractiveTTY() {
		chosen = ready
	} else {
		modeIdx, sErr := SelectOption(
			fmt.Sprintf("Share encrypted .env.gitm with discovered teammates (%d ready):", len(ready)),
			[]string{
				fmt.Sprintf("All %d ready teammates", len(ready)),
				"Pick specific teammates...",
			},
			0,
		)
		if sErr != nil {
			return nil, sErr
		}
		if modeIdx == 0 {
			chosen = ready
		} else {
			opts := make([]string, len(ready))
			var defaults []int
			for i, t := range ready {
				tag := t.Role
				if t.AlreadyIn {
					tag += ", currently shared"
					defaults = append(defaults, i)
				}
				opts[i] = fmt.Sprintf("@%s (%s · %s)", t.Username, tag, strings.Join(t.KeyTypes, ","))
			}
			indices, mErr := MultiSelectIndices("Select teammates who can decrypt .env.gitm:", opts, defaults)
			if mErr != nil {
				return nil, mErr
			}
			for _, idx := range indices {
				chosen = append(chosen, ready[idx])
			}
		}
	}
	var out []string
	for _, t := range chosen {
		out = append(out, t.SSHKeys...)
	}
	return out, nil
}

func resolveRecipientSpecsInteractive(ctx context.Context, rawSpecs []string, allowRSA, autoConfirm bool) ([]string, error) {
	var resolved []string
	for _, spec := range rawSpecs {
		s := strings.TrimSpace(spec)
		if s == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(s), "github:") {
			cands, err := services.FetchGitHubSSHRecipients(ctx, s, allowRSA)
			if err != nil {
				return nil, err
			}
			if len(cands) == 0 {
				return nil, fmt.Errorf("no usable SSH Ed25519 keys found for %s (pass --allow-rsa to allow legacy RSA)", s)
			}
			for _, c := range cands {
				fmt.Printf("  Verify recipient %s (%s %s)\n", c.Source, c.KeyType, c.Fingerprint)
			}
			if !autoConfirm && !services.IsNonInteractiveEnv() {
				ok, pErr := Confirm(fmt.Sprintf("Encrypt strictly for these %d key(s) from %s?", len(cands), s), true)
				if pErr != nil || !ok {
					return nil, fmt.Errorf("aborted by user during key fingerprint confirmation")
				}
			}
			for _, c := range cands {
				resolved = append(resolved, c.PublicKey)
			}
			continue
		}
		resolved = append(resolved, s)
	}
	return resolved, nil
}

func init() {
	envCmd.Flags().BoolVar(&envInspectJSON, "json", false, "Output masked .env status as JSON")
	envLockCmd.Flags().StringVarP(&envLockOut, "out", "o", "", "Output encrypted vault path (default <file>.gitm)")
	envLockCmd.Flags().StringArrayVar(&envLockRecipients, "to", nil, "Additional recipient (github:<user>, ssh-..., or age1...)")
	envLockCmd.Flags().StringArrayVar(&envLockRemoveRecipients, "remove", nil, "Explicitly remove a recipient by key, label, or fingerprint")
	envLockCmd.Flags().BoolVar(&envLockReplaceRecipients, "replace-recipients", false, "Replace existing vault recipients instead of preserving them")
	envLockCmd.Flags().BoolVar(&envLockAllowClassical, "allow-classical", false, "Also add classical SSH recipients; any classical slot makes the vault non-PQ-only")
	envLockCmd.Flags().BoolVar(&envLockAllowRSA, "allow-rsa", false, "Allow legacy ssh-rsa keys from GitHub")
	envLockCmd.Flags().BoolVarP(&envLockYes, "yes", "y", false, "Skip interactive GitHub SSH fingerprint confirmation")
	envLockCmd.Flags().BoolVar(&envLockNoIgnore, "no-gitignore", false, "Do not update .gitignore")
	envLockCmd.Flags().BoolVar(&envLockTeam, "team", false, "Discover repository teammates & their GitHub SSH keys for shared .env.gitm encryption")

	envUnlockCmd.Flags().StringVarP(&envUnlockOut, "out", "o", "", "Output plaintext file path")
	envUnlockCmd.Flags().BoolVarP(&envUnlockForce, "force", "f", false, "Overwrite existing plaintext .env file")

	envRotateCmd.Flags().StringArrayVar(&envLockRecipients, "to", nil, "Additional recipients to include after rotation (repeat per recipient)")
	envRotateCmd.Flags().StringArrayVar(&envLockRemoveRecipients, "remove", nil, "Explicitly remove a recipient by key, label, or fingerprint")
	envRotateCmd.Flags().BoolVar(&envLockReplaceRecipients, "replace-recipients", false, "Replace existing vault recipients instead of preserving them")
	envRotateCmd.Flags().BoolVar(&envLockAllowClassical, "allow-classical", false, "Also add classical SSH recipients; any classical slot makes the vault non-PQ-only")
	envRotateCmd.Flags().BoolVar(&envRotateNoLocal, "no-local", false, "Exclude this machine's local keys when re-wrapping")
	envRotateCmd.Flags().BoolVar(&envLockAllowRSA, "allow-rsa", false, "Allow legacy ssh-rsa keys")
	envRotateCmd.Flags().BoolVarP(&envLockYes, "yes", "y", false, "Skip interactive fingerprint confirmation")
	envRotateCmd.Flags().BoolVar(&envLockTeam, "team", false, "Discover repository teammates & pick who keeps access after rotation")

	envRunCmd.Flags().StringVar(&envRunFile, "file", "", "Env/vault file to load (defaults to .env.gitm or .env)")
	envRunCmd.Flags().BoolVar(&envRunEphemeral, "materialize-ephemeral", false, "Temporarily write owner-only .env during command and delete on exit")
	envRunCmd.Flags().BoolVar(&envRunAllowDangerous, "allow-dangerous", false, "Explicitly permit injecting dangerous variables (LD_PRELOAD, NODE_OPTIONS, PATH, etc.)")

	envSealCmd.Flags().StringArrayVar(&envSealTo, "to", nil, "Recipient (github:<user>, ssh-ed25519..., or age1...)")
	envSealCmd.Flags().StringVarP(&envSealOut, "out", "o", "", "Output sealed path (default <file>.sealed)")
	envSealCmd.Flags().BoolVar(&envSealStdout, "stdout", false, "Print armored sealed output to stdout instead of writing file")
	envSealCmd.Flags().BoolVar(&envSealAllowRSA, "allow-rsa", false, "Allow legacy ssh-rsa keys")
	envSealCmd.Flags().BoolVarP(&envSealYes, "yes", "y", false, "Skip interactive fingerprint confirmation")

	envOpenCmd.Flags().StringVarP(&envOpenOut, "out", "o", "", "Write decrypted env to file instead of stdout")

	envShareCmd.Flags().IntVar(&envShareViews, "views", 1, "Maximum reveal clicks before link self-destructs")
	envShareCmd.Flags().StringVar(&envShareExpires, "expires", "15m", "Maximum link lifetime (e.g., 10m, 1h)")
	envShareCmd.Flags().BoolVar(&envShareLoopback, "loopback", false, "Bind 127.0.0.1 only instead of LAN interface")
	envShareCmd.Flags().BoolVar(&envShareInsecureLAN, "insecure-lan", false, "Allow plain HTTP over LAN (for CLI 'gitm env fetch' only; browsers block WebCrypto)")

	envFetchCmd.Flags().StringVar(&envFetchPin, "pin", "", "Expected sha256/... TLS SPKI pin printed by 'gitm env share'")
	envFetchCmd.Flags().StringVarP(&envFetchOut, "out", "o", "", "Write decrypted env to file instead of stdout")

	envAutoShadowCmd.Flags().BoolVar(&envAutoShadowStage, "stage", false, "Stage .env*.gitm + .gitignore updates cleanly inside pre-commit")
	envAutoShadowCmd.Flags().BoolVar(&envAutoShadowEnable, "enable", false, "Enable zero-command .env -> .env.gitm auto-shadowing on git commit for this repo")
	envAutoShadowCmd.Flags().BoolVar(&envAutoShadowDis, "disable", false, "Disable zero-command auto-shadowing for this repo")
	envAutoShadowCmd.Flags().BoolVar(&envAutoShadowForce, "force", false, "Run auto-shadow pass immediately even if gitmultiverse.autoShadowEnv is unset")
	envAutoShadowCmd.Flags().BoolVar(&envAutoShadowQuiet, "quiet", false, "Suppress informational output")

	envCmd.AddCommand(envLockCmd, envUnlockCmd, envRotateCmd, envRunCmd, envSealCmd, envOpenCmd, envShareCmd, envFetchCmd, envAutoShadowCmd)
	RootCmd.AddCommand(envCmd)
}

var envAutoShadowCmd = &cobra.Command{
	Use:   "auto-shadow",
	Short: "Auto-encrypt changed .env* into .env*.gitm cleanly (used automatically on git commit)",
	RunE: func(cmd *cobra.Command, args []string) error {
		root, ok := resolveCurrentRepoForEnv()
		if !ok {
			return fmt.Errorf("current directory is not inside a valid Git repository (.git required)")
		}
		if envAutoShadowEnable && envAutoShadowDis {
			return fmt.Errorf("cannot specify both --enable and --disable")
		}
		if envAutoShadowEnable {
			if err := services.SetAutoShadowEnabled(root, true); err != nil {
				return err
			}
			if !services.IsGlobalHookInstalled() {
				_ = services.InstallRepoPreCommitHook(root)
			}
			envAutoShadowForce = true
		}
		if envAutoShadowDis {
			if err := services.SetAutoShadowEnabled(root, false); err != nil {
				return err
			}
			if !envAutoShadowQuiet {
				fmt.Println("Disabled zero-command .env auto-shadowing in this repository.")
			}
			return nil
		}
		res, err := services.AutoShadowRepoEnvFiles(root, services.AutoShadowOptions{
			StageEncrypted: envAutoShadowStage,
			Force:          envAutoShadowForce,
		})
		if err != nil {
			return err
		}
		if res.EmptyAfterUnstage {
			fmt.Println("  🛡️  [GitMultiverse] Blocked plaintext .env from Git history (.env kept safely on disk; .env.gitm is already up to date — nothing left to commit).")
			return fmt.Errorf("aborted commit to avoid empty commit after blocking plaintext .env")
		}
		if !envAutoShadowQuiet && (len(res.Created) > 0 || len(res.Updated) > 0 || len(res.UnstagedPlain) > 0) {
			changed := append([]string{}, res.Created...)
			changed = append(changed, res.Updated...)
			if len(changed) > 0 {
				fmt.Printf("  🔐 [GitMultiverse] Auto-encrypted %s (plaintext .env stays gitignored on disk)\n", strings.Join(changed, ", "))
			} else if len(res.UnstagedPlain) > 0 {
				fmt.Printf("  🛡️  [GitMultiverse] Unstaged %s (plaintext .env kept safely gitignored on disk)\n", strings.Join(res.UnstagedPlain, ", "))
			}
		}
		return nil
	},
}
