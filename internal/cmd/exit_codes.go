package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

const (
	ExitOK          = 0
	ExitRuntime     = 1
	ExitUsage       = 2
	ExitSafetyBlock = 3
)

// UsageError marks an invalid CLI invocation (unknown subcommand, bad arguments, missing required flags).
type UsageError struct {
	Msg string
}

func (e *UsageError) Error() string { return e.Msg }

func newUsageError(msg string) error {
	return &UsageError{Msg: msg}
}

// SafetyBlockError marks an intentional fail-closed block by a security or data-safety guard (exit code 3).
type SafetyBlockError struct {
	Msg string
}

func (e *SafetyBlockError) Error() string { return e.Msg }

func newSafetyBlockError(msg string) error {
	return &SafetyBlockError{Msg: msg}
}

// ExitCode maps any CLI error to the documented GitMultiverse exit code contract:
// 0 = ok, 1 = runtime error, 2 = usage error, 3 = blocked by a safety guard.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	var safetyErr *SafetyBlockError
	if errors.As(err, &safetyErr) {
		return ExitSafetyBlock
	}
	var usageErr *UsageError
	if errors.As(err, &usageErr) {
		return ExitUsage
	}
	low := strings.ToLower(err.Error())
	for _, pat := range []string{
		"unknown command",
		"unknown flag",
		"unknown shorthand flag",
		"flag needs an argument",
		"accepts ",
		"requires at least",
		"requires at most",
		"invalid argument",
		"required flag(s)",
	} {
		if strings.Contains(low, pat) {
			return ExitUsage
		}
	}
	return ExitRuntime
}

// rejectUnknownGroupArgs ensures parent/group commands never silently exit 0 on typos
// like `gitm env typo-subcommand`. With no args it returns nil; with any unknown arg it returns exit code 2.
func rejectUnknownGroupArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return newUsageError(fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath()))
	}
	return nil
}

// groupCommandHelpRunE prints help cleanly when invoked with no subcommand, and rejects unknown subcommands with exit 2.
func groupCommandHelpRunE(cmd *cobra.Command, args []string) error {
	if err := rejectUnknownGroupArgs(cmd, args); err != nil {
		return err
	}
	return cmd.Help()
}
