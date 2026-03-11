//go:build windows
// +build windows

package ui

import (
	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"
)

// CLICategory holds a category of CLI commands
type CLICategory struct {
	Name     string
	Commands []CLICommand
}

// CLICommand holds command reference data
type CLICommand struct {
	Use         string // e.g. "gitm account add"
	Short       string // title/meaning
	Long        string // overview
	Example     string
	Aliases     string
	Category    string // e.g. "Accounts"
	SubCommands string // e.g. "add, list, update, delete"
	Problem     string // what problem it solves
	Solutions   string // how to use / tips
}

// CLIReference returns all CLI commands grouped by category
func CLIReference() []CLICategory {
	return []CLICategory{
		{
			Name: "Accounts",
			Commands: []CLICommand{
				{Use: "gitm account", Short: "Manage Git accounts", Long: "Manage multiple Git accounts for different repositories and organizations.", Example: "gitm account list", Aliases: "acc", Category: "Accounts", SubCommands: "add, list, update, delete, set-default", Problem: "Switching between work and personal Git identities manually is error-prone.", Solutions: "Add accounts once, then use rules or detect to auto-switch. Set a default for unmatched repos."},
				{Use: "gitm account add", Short: "Add a new Git account", Long: "Add a new Git account to GitMultiverse.", Example: "gitm account add --name personal --email user@example.com --username myuser --provider github", Aliases: "", Category: "Accounts", SubCommands: "", Problem: "Need to register a new identity for commits and pushes.", Solutions: "Provide name, email, username. Use --provider for GitHub/GitLab. Add SSH key separately with gitm ssh-key."},
				{Use: "gitm account list", Short: "List all Git accounts", Long: "List all configured Git accounts with their details.", Example: "gitm account list", Aliases: "", Category: "Accounts", SubCommands: "", Problem: "View all configured identities.", Solutions: "Shows ID, name, email. Use ID for update, delete, or set-default."},
				{Use: "gitm account update", Short: "Update an account", Long: "Update an existing Git account.", Example: "gitm account update <id> --name newname", Aliases: "", Category: "Accounts", SubCommands: "", Problem: "Email or name changed.", Solutions: "Pass account ID and new flags. Only changed fields need to be specified."},
				{Use: "gitm account delete", Short: "Delete an account", Long: "Remove an account from GitMultiverse.", Example: "gitm account delete <id>", Aliases: "", Category: "Accounts", SubCommands: "", Problem: "No longer need an identity.", Solutions: "Use account ID from gitm account list. Rules referencing it will need updating."},
				{Use: "gitm account set-default", Short: "Set default account", Long: "Set which account is used when no pattern matches.", Example: "gitm account set-default <id>", Aliases: "", Category: "Accounts", SubCommands: "", Problem: "Need a fallback when no rule matches.", Solutions: "Set default for personal or catch-all use. Use when directory rules don't apply."},
			},
		},
		{
			Name: "Detection & Clone",
			Commands: []CLICommand{
				{Use: "gitm detect [url]", Short: "Detect account for a URL", Long: "Detect which Git account would be selected for a given repository URL.", Example: "gitm detect https://github.com/myorg/myrepo.git", Aliases: "", Category: "Detection & Clone", SubCommands: "", Problem: "Uncertain which identity will be used for a repo.", Solutions: "Run before cloning or in any directory. Pass URL or use current dir. Shows matched account and rule."},
				{Use: "gitm clone [url] [path]", Short: "Clone with auto account", Long: "Clone a repository and automatically configure the correct Git account.", Example: "gitm clone https://github.com/org/repo.git", Aliases: "", Category: "Detection & Clone", SubCommands: "", Problem: "Clone needs correct identity from the start.", Solutions: "Replaces git clone. Auto-detects account from URL, clones, and configures user.name/user.email."},
			},
		},
		{
			Name: "Rules",
			Commands: []CLICommand{
				{Use: "gitm rule", Short: "Directory identity rules", Long: "Automatically apply the right Git identity based on directory.", Example: "gitm rule list", Aliases: "", Category: "Rules", SubCommands: "add, list, remove", Problem: "Manual identity switching per repo is tedious.", Solutions: "Add rules mapping directories to accounts. Git includeIf applies them automatically."},
				{Use: "gitm rule add", Short: "Add directory rule", Long: "Add a directory-based identity rule. Uses git includeIf.", Example: "gitm rule add --dir ~/work --account work-github", Aliases: "", Category: "Rules", SubCommands: "", Problem: "Need work repos to use work identity.", Solutions: "Specify --dir (e.g. ~/work) and --account name. Paths are matched by prefix."},
				{Use: "gitm rule list", Short: "List all rules", Long: "List all directory identity rules.", Example: "gitm rule list", Aliases: "", Category: "Rules", SubCommands: "", Problem: "See which rules are active.", Solutions: "Lists dir → account mappings. Use to debug or audit config."},
				{Use: "gitm rule remove", Short: "Remove a rule", Long: "Remove a directory identity rule.", Example: "gitm rule remove --dir ~/work", Aliases: "", Category: "Rules", SubCommands: "", Problem: "Rule no longer needed.", Solutions: "Pass --dir to remove. Matches the exact path used in add."},
			},
		},
		{
			Name: "Commits",
			Commands: []CLICommand{
				{Use: "gitm commit", Short: "Commit management", Long: "Browse and manage commit identities and messages.", Example: "gitm commit list", Aliases: "", Category: "Commits", SubCommands: "list, rename, reauth, reauth-all", Problem: "Committed with wrong email or need to fix history.", Solutions: "List to inspect, rename for message, reauth for author. Use reauth-all for bulk fixes."},
				{Use: "gitm commit list", Short: "List commits", Long: "List recent commits with author details.", Example: "gitm commit list --last 30", Aliases: "", Category: "Commits", SubCommands: "", Problem: "Check which identity was used for commits.", Solutions: "Use --last N to limit. Shows hash, author, date. Use hash with rename/reauth."},
				{Use: "gitm commit rename", Short: "Rename commit message", Long: "Change the message of a commit.", Example: "gitm commit rename <hash> --message \"New message\"", Aliases: "reword", Category: "Commits", SubCommands: "", Problem: "Typo or wrong message in a commit.", Solutions: "Pass commit hash and --message. Rewrites history; force-push if already pushed."},
				{Use: "gitm commit reauth", Short: "Reauthor one commit", Long: "Change the author identity of a single commit.", Example: "gitm commit reauth <hash> --name \"Name\" --email email@x.com", Aliases: "reauthor", Category: "Commits", SubCommands: "", Problem: "One commit has wrong author.", Solutions: "Specify hash and new --name/--email. Use account from gitm account list."},
				{Use: "gitm commit reauth-all", Short: "Reauthor all commits", Long: "Bulk rewrite commits matching an old email to new identity.", Example: "gitm commit reauth-all --old-email wrong@x.com --name Name --email correct@x.com", Aliases: "", Category: "Commits", SubCommands: "", Problem: "Many commits have wrong email.", Solutions: "Match by --old-email, set new identity. Rewrites history. Use with care on shared branches."},
			},
		},
		{
			Name: "SSH Keys",
			Commands: []CLICommand{
				{Use: "gitm ssh-key", Short: "Manage SSH keys", Long: "Generate, list, and manage SSH keys.", Example: "gitm ssh-key list", Aliases: "", Category: "SSH Keys", SubCommands: "generate, list, delete, show", Problem: "Need separate SSH keys per provider or account.", Solutions: "Generate keys, add to GitHub/GitLab. Use ssh-key show to copy public key."},
				{Use: "gitm ssh-key generate", Short: "Generate key", Long: "Generate a new SSH key pair.", Example: "gitm ssh-key generate --name id_ed25519_github", Aliases: "", Category: "SSH Keys", SubCommands: "", Problem: "Need new SSH key for GitHub or GitLab.", Solutions: "Use --name for the key file. Add public key to provider. Prefer ed25519."},
				{Use: "gitm ssh-key list", Short: "List keys", Long: "List all SSH keys.", Example: "gitm ssh-key list", Aliases: "", Category: "SSH Keys", SubCommands: "", Problem: "See which keys exist.", Solutions: "Shows name, path, provider. Use ID for show or delete."},
				{Use: "gitm ssh-key delete", Short: "Delete key", Long: "Delete an SSH key.", Example: "gitm ssh-key delete <id>", Aliases: "", Category: "SSH Keys", SubCommands: "", Problem: "Key compromised or no longer needed.", Solutions: "Pass key ID. Removes from config and optionally deletes file."},
				{Use: "gitm ssh-key show", Short: "Show key details", Long: "Show public key and fingerprint.", Example: "gitm ssh-key show <id>", Aliases: "", Category: "SSH Keys", SubCommands: "", Problem: "Need to copy public key for GitHub/GitLab.", Solutions: "Shows public key and fingerprint. Copy and add to provider settings."},
			},
		},
		{
			Name: "Hooks",
			Commands: []CLICommand{
				{Use: "gitm hook", Short: "Git hooks", Long: "Install and manage Git hooks for identity switching.", Example: "gitm hook status", Aliases: "", Category: "Hooks", SubCommands: "install, remove, status", Problem: "Identity not applied automatically in new repos.", Solutions: "Install hooks to run detect on clone/init. Use --global for template."},
				{Use: "gitm hook install", Short: "Install hooks", Long: "Install Git hooks to auto-detect identity.", Example: "gitm hook install --global", Aliases: "", Category: "Hooks", SubCommands: "", Problem: "New repos don't get correct identity.", Solutions: "Install in current repo or --global for all new repos. Hooks run on post-checkout, post-merge."},
				{Use: "gitm hook remove", Short: "Remove hooks", Long: "Remove GitMultiverse hooks.", Example: "gitm hook remove --global", Aliases: "", Category: "Hooks", SubCommands: "", Problem: "Stop using GitMultiverse hooks.", Solutions: "Removes hooks from repo or global template. Does not affect existing repos."},
				{Use: "gitm hook status", Short: "Hook status", Long: "Check if hooks are installed.", Example: "gitm hook status", Aliases: "", Category: "Hooks", SubCommands: "", Problem: "Verify hooks are active.", Solutions: "Shows installed/not installed for current repo and global template."},
			},
		},
		{
			Name: "Auth",
			Commands: []CLICommand{
				{Use: "gitm auth github", Short: "GitHub OAuth", Long: "Import accounts from GitHub via OAuth.", Example: "gitm auth github --token ghp_xxx", Aliases: "", Category: "Auth", SubCommands: "", Problem: "Import identities from GitHub.", Solutions: "Use --token with a GitHub PAT. Imports user and org identities. Add SSH keys separately."},
				{Use: "gitm auth gitlab", Short: "GitLab OAuth", Long: "Import accounts from GitLab via OAuth.", Example: "gitm auth gitlab --token glpat_xxx", Aliases: "", Category: "Auth", SubCommands: "", Problem: "Import identities from GitLab.", Solutions: "Use --token with a GitLab PAT. Imports user and group identities."},
			},
		},
		{
			Name: "Backup & Restore",
			Commands: []CLICommand{
				{Use: "gitm backup", Short: "Export backup", Long: "Export accounts and settings to a backup file.", Example: "gitm backup --output backup.json", Aliases: "", Category: "Backup & Restore", SubCommands: "", Problem: "Migrate or backup identities.", Solutions: "Export to JSON. Use --output. Includes accounts, rules, SSH keys. Store securely."},
				{Use: "gitm restore", Short: "Import backup", Long: "Import accounts and settings from a backup file.", Example: "gitm restore --input backup.json", Aliases: "", Category: "Backup & Restore", SubCommands: "", Problem: "Restore identities on new machine.", Solutions: "Use --input with backup file. Merges with existing. Review before overwriting."},
			},
		},
		{
			Name: "Install & Setup",
			Commands: []CLICommand{
				{Use: "gitm install", Short: "Install interceptor", Long: "Install Git interceptor for auto account switching.", Example: "gitm install", Aliases: "", Category: "Install & Setup", SubCommands: "", Problem: "Git commands use wrong identity.", Solutions: "Installs gitm as git wrapper in PATH. Intercepts clone, commit, etc. Run once per machine."},
				{Use: "gitm uninstall", Short: "Uninstall interceptor", Long: "Remove Git interceptor from PATH.", Example: "gitm uninstall", Aliases: "", Category: "Install & Setup", SubCommands: "", Problem: "Revert to standard Git.", Solutions: "Removes interceptor from PATH. Original git remains. Use if switching tools."},
			},
		},
		{
			Name: "Utilities",
			Commands: []CLICommand{
				{Use: "gitm doctor", Short: "Diagnose setup", Long: "Run diagnostics on Git, SSH, PATH, and config.", Example: "gitm doctor --fix", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "Something is broken with Git or identity.", Solutions: "Runs checks on Git, SSH, PATH. Use --fix to auto-repair where possible."},
				{Use: "gitm report", Short: "Scan repositories", Long: "Report identity status across repositories.", Example: "gitm report --dir ~/repos", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "Audit many repos at once.", Solutions: "Scans --dir recursively. Shows which account each repo uses. Good for compliance."},
				{Use: "gitm scan", Short: "Scan directory", Long: "Scan a directory for repos and check identity.", Example: "gitm scan ~/projects", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "Find repos with wrong identity.", Solutions: "Scans directory for .git. Reports identity per repo. Use before bulk fix."},
				{Use: "gitm fix", Short: "Fix commit authors", Long: "Fix commit authors in repositories.", Example: "gitm fix --apply --repo .", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "Bulk fix wrong authors in repos.", Solutions: "Use --apply to fix. --repo for target. Dry-run by default. Rewrites history."},
				{Use: "gitm prompt", Short: "Shell prompt", Long: "Show current identity in shell prompt.", Example: "gitm prompt --install powershell", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "See current identity in terminal.", Solutions: "Run in dir to show identity. --install adds to PowerShell/bash profile."},
				{Use: "gitm init", Short: "Init repository", Long: "Initialize a repo with selected account.", Example: "gitm init ./myproject", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "New repo needs correct identity.", Solutions: "Replaces git init. Select account, init, and configure in one step."},
				{Use: "gitm use", Short: "Use account", Long: "Switch to an account for current or specified directory.", Example: "gitm use my-account --dir ~/project", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "Manually switch identity for a dir.", Solutions: "Pass account name and optional --dir. Updates local config. Overrides rules."},
				{Use: "gitm status", Short: "Show status", Long: "Show current Git identity and SSH status.", Example: "gitm status", Aliases: "", Category: "Utilities", SubCommands: "", Problem: "Check current identity and setup.", Solutions: "Shows active account, SSH key, and basic diagnostics. Run in any repo."},
			},
		},
	}
}

// buildCLIPanelChildren builds the CLI reference panel widgets (categories + cards).
// getOwner is called when a card is clicked to resolve the dialog owner (mainWindow may be nil at build time).
func buildCLIPanelChildren(getOwner func() walk.Form, categories []CLICategory) []declarative.Widget {
	var w []declarative.Widget

	w = append(w,
		declarative.Label{
			Text:      "CLI Reference",
			Font:      declarative.Font{PointSize: 16, Bold: true},
			TextColor: walk.RGB(40, 40, 40),
		},
		declarative.Label{
			Text:      "Click any command card to view full usage guideline (description, example, aliases).",
			Font:      declarative.Font{PointSize: 9},
			TextColor: walk.RGB(120, 120, 120),
		},
		declarative.VSpacer{Size: 16},
	)

	for _, cat := range categories {
		catLabel := declarative.Label{
			Text:      cat.Name,
			Font:      declarative.Font{PointSize: 11, Bold: true},
			TextColor: walk.RGB(60, 60, 60),
		}
		w = append(w, catLabel, declarative.VSpacer{Size: 8})

		// Cards in a grid (4 columns)
		cols := 4
		rows := (len(cat.Commands) + cols - 1) / cols
		if rows < 1 {
			rows = 1
		}
		cardWidgets := make([]declarative.Widget, 0, len(cat.Commands))
		for _, cmd := range cat.Commands {
			c := cmd
			cardWidgets = append(cardWidgets, makeCLICard(getOwner, c))
		}
		w = append(w, declarative.Composite{
			Layout: declarative.Grid{Columns: cols, Spacing: 12},
			Children: cardWidgets,
		})
		w = append(w, declarative.VSpacer{Size: 20})
	}

	return w
}

// makeCLICard returns one card with flex-col (VBox): line 1 top, line 2 bottom. Whole card clickable.
// Uses CustomWidget for text so the entire card (including text) receives clicks; walk Labels
// use a static child that intercepts mouse events and never fires OnMouseDown.
func makeCLICard(getOwner func() walk.Form, cmd CLICommand) declarative.Composite {
	c := cmd
	onClick := func() {
		if owner := getOwner(); owner != nil {
			RunCLICommandDetailDialog(owner, c)
		}
	}
	onMouseDown := func(x, y int, button walk.MouseButton) {
		if button == walk.LeftButton {
			onClick()
		}
	}
	// CustomWidget draws text and receives all mouse events (unlike Labels).
	// Use fixed widget dimensions (not bounds/RcPaint) to avoid garbled text when
	// scrolling: partial repaints pass a dirty rect; drawing with full dimensions
	// ensures correct layout. PaintBuffered avoids scroll artifacts.
	const cwW, cwH = 192, 50
	paint := func(canvas *walk.Canvas, bounds walk.Rectangle) error {
		// PaintBuffered skips WM_ERASEBKGND; fill white so background isn't black.
		// Use bounds (not fixed size) so the full dirty rect is filled; avoids black line
		// on right when widget is 193px wide due to DPI scaling.
		if brush, err := walk.NewSolidColorBrush(walk.RGB(255, 255, 255)); err == nil {
			_ = canvas.FillRectanglePixels(brush, bounds)
			brush.Dispose()
		}
		fontBold, _ := walk.NewFont("Segoe UI", 11, walk.FontBold)
		fontNorm, _ := walk.NewFont("Segoe UI", 8, 0)
		if fontBold != nil {
			defer fontBold.Dispose()
		}
		if fontNorm != nil {
			defer fontNorm.Dispose()
		}
		// Top line: command (11pt bold)
		top := walk.Rectangle{X: 0, Y: 0, Width: cwW, Height: cwH / 2}
		if fontBold != nil {
			_ = canvas.DrawTextPixels(c.Use, fontBold, walk.RGB(30, 30, 30), top, walk.TextCenter|walk.TextVCenter|walk.TextWordbreak)
		}
		// Bottom line: title (8pt)
		bot := walk.Rectangle{X: 0, Y: cwH / 2, Width: cwW, Height: cwH / 2}
		if fontNorm != nil {
			_ = canvas.DrawTextPixels(c.Short, fontNorm, walk.RGB(100, 100, 100), bot, walk.TextCenter|walk.TextTop|walk.TextWordbreak)
		}
		return nil
	}
	return declarative.Composite{
		MinSize:    declarative.Size{Width: 220, Height: 72},
		MaxSize:    declarative.Size{Width: 220, Height: 72},
		Layout:     declarative.VBox{Margins: declarative.Margins{Left: 3, Top: 3}},
		Background: declarative.SolidColorBrush{Color: walk.RGB(210, 210, 210)},
		Children: []declarative.Widget{
			declarative.Composite{
				Background: declarative.SolidColorBrush{Color: walk.RGB(255, 255, 255)},
				MinSize:    declarative.Size{Width: 212, Height: 66},
				MaxSize:    declarative.Size{Width: 212, Height: 66},
				Layout:     declarative.VBox{Margins: declarative.Margins{Left: 10, Right: 10, Top: 8, Bottom: 8}, Alignment: declarative.AlignHCenterVCenter},
				OnMouseDown: onMouseDown,
				Children: []declarative.Widget{
					declarative.CustomWidget{
						PaintPixels: paint,
						PaintMode:   declarative.PaintBuffered,
						OnMouseDown: onMouseDown,
						MinSize:     declarative.Size{Width: 192, Height: 50},
					},
				},
			},
		},
	}
}
