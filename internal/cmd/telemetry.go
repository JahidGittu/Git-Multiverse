package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/JahidGittu/Git-Multiverse/internal/services"
	"github.com/spf13/cobra"
)

var (
	telemetryEndpointFlag string
	telemetryAPIKeyFlag   string
	telemetryEnvFlag      string
	telemetryJSONFlag     bool
)

var telemetryCmd = &cobra.Command{
	Use:   "telemetry",
	Short: "Manage opt-in, secret-redacted crash and bug reporting",
	Long: `Configure privacy-preserving bug & crash reporting for CLI and Desktop surfaces.
Disabled by default (strictly opt-in). When enabled, all tokens, PATs, .env values,
emails, usernames, and home folder paths are stripped before local spooling or upload.`,
}

var telemetryStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show current telemetry opt-in state, collector endpoint, and queued events",
	RunE: func(cmd *cobra.Command, args []string) error {
		v := services.GetTelemetryPublicStatus()
		if telemetryJSONFlag {
			b, _ := json.MarshalIndent(v, "", "  ")
			fmt.Println(string(b))
			return nil
		}
		state := "DISABLED (strictly local)"
		if v.Enabled {
			state = "ENABLED (opt-in redacted reporting)"
		}
		ep := v.Endpoint
		if ep == "" {
			ep = "(not configured — local spool only)"
		}
		fmt.Printf("  Telemetry Status: %s\n", state)
		fmt.Printf("  Collector Server: %s\n", ep)
		fmt.Printf("  Environment:      %s\n", v.Environment)
		if v.InstallID != "" {
			fmt.Printf("  Install UUID:     %s\n", v.InstallID)
		}
		fmt.Printf("  Queued Events:    %d\n", v.QueuedCount)
		if v.LastUploadAt != nil {
			fmt.Printf("  Last Upload:      %s\n", v.LastUploadAt.Format(time.RFC3339))
		}
		if v.LastUploadError != "" {
			fmt.Printf("  Last Error:       %s\n", v.LastUploadError)
		}
		fmt.Printf("  Privacy Policy:   %s\n", v.PrivacyNotice)
		return nil
	},
}

var telemetryEnableCmd = &cobra.Command{
	Use:   "enable",
	Short: "Enable opt-in redacted bug/crash reporting (optionally set collector URL)",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := services.LoadTelemetryConfig()
		cfg.Enabled = true
		if strings.TrimSpace(telemetryEndpointFlag) != "" {
			cfg.Endpoint = telemetryEndpointFlag
		}
		if strings.TrimSpace(telemetryAPIKeyFlag) != "" {
			cfg.APIKey = telemetryAPIKeyFlag
		}
		if strings.TrimSpace(telemetryEnvFlag) != "" {
			cfg.Environment = telemetryEnvFlag
		}
		saved, err := services.SaveTelemetryConfig(cfg)
		if err != nil {
			return err
		}
		ep := saved.Endpoint
		if ep == "" {
			ep = "(local queue only until --endpoint is configured)"
		}
		fmt.Printf("  Enabled opt-in redacted telemetry -> %s\n", ep)
		return nil
	},
}

var telemetryDisableCmd = &cobra.Command{
	Use:   "disable",
	Short: "Disable telemetry capture and upload",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := services.LoadTelemetryConfig()
		cfg.Enabled = false
		if _, err := services.SaveTelemetryConfig(cfg); err != nil {
			return err
		}
		fmt.Println("  Disabled telemetry capture and uploads.")
		return nil
	},
}

var telemetryQueueCmd = &cobra.Command{
	Use:     "queue",
	Aliases: []string{"inspect"},
	Short:   "Print exact redacted telemetry events waiting in the local queue",
	RunE: func(cmd *cobra.Command, args []string) error {
		q := services.ListTelemetryQueue()
		b, _ := json.MarshalIndent(q, "", "  ")
		fmt.Println(string(b))
		return nil
	},
}

var telemetrySampleCmd = &cobra.Command{
	Use:   "sample",
	Short: "Preview an example redacted JSON payload before enabling telemetry",
	RunE: func(cmd *cobra.Command, args []string) error {
		ev := services.BuildSampleTelemetryEvent(Version)
		b, _ := json.MarshalIndent(ev, "", "  ")
		fmt.Println(string(b))
		return nil
	},
}

var telemetrySendCmd = &cobra.Command{
	Use:     "send",
	Aliases: []string{"flush"},
	Short:   "Send queued redacted bug reports to the configured collector server",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		res, err := services.FlushTelemetryQueue(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("  %s (remaining in queue: %d)\n", res.Message, res.RemainingCount)
		return nil
	},
}

var telemetryClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Delete all locally queued telemetry events",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := services.ClearTelemetryQueue(); err != nil {
			return err
		}
		fmt.Println("  Cleared local telemetry queue.")
		return nil
	},
}

var telemetryTestCmd = &cobra.Command{
	Use:   "test",
	Short: "Queue a redacted test bug report (and send now if collector endpoint is configured)",
	RunE: func(cmd *cobra.Command, args []string) error {
		ev := services.RecordTelemetryEventWithBreadcrumbs(
			"cli",
			"warning",
			"gitm telemetry test",
			"TELEMETRY_SELF_TEST",
			"Synthetic self-test report verifying secret redaction for user@example.com and C:\\Users\\sample",
			"",
			Version,
			[]services.TelemetryBreadcrumb{
				{At: time.Now().UTC().Format(time.RFC3339), Category: "cli.cmd", Target: "gitm telemetry test"},
			},
			map[string]string{"self_test": "true"},
			true,
		)
		fmt.Printf("  Queued redacted test report %s (fingerprint: %s)\n", ev.EventID, ev.Fingerprint)
		cfg := services.LoadTelemetryConfig()
		if cfg.Enabled && cfg.Endpoint != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res, err := services.FlushTelemetryQueue(ctx)
			if err != nil {
				return err
			}
			fmt.Printf("  %s\n", res.Message)
		}
		return nil
	},
}

func init() {
	telemetryStatusCmd.Flags().BoolVar(&telemetryJSONFlag, "json", false, "Output status as JSON")
	telemetryEnableCmd.Flags().StringVar(&telemetryEndpointFlag, "endpoint", "", "Collector server base URL (e.g. https://telemetry.company.internal)")
	telemetryEnableCmd.Flags().StringVar(&telemetryAPIKeyFlag, "api-key", "", "Optional collector bearer/ingest key")
	telemetryEnableCmd.Flags().StringVar(&telemetryEnvFlag, "env", "production", "Environment label (production, staging, internal)")

	telemetryCmd.AddCommand(
		telemetryStatusCmd,
		telemetryEnableCmd,
		telemetryDisableCmd,
		telemetryQueueCmd,
		telemetrySampleCmd,
		telemetrySendCmd,
		telemetryClearCmd,
		telemetryTestCmd,
	)
	RootCmd.AddCommand(telemetryCmd)
}
