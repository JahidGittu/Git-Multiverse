package cmd

import (
	"fmt"
	"os"
	"strings"
)

// cliColorEnabled returns true only when writing to an interactive TTY and NO_COLOR / TERM=dumb are not set.
func cliColorEnabled() bool {
	if os.Getenv("NO_COLOR") != "" || strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		return false
	}
	return IsInteractiveTTY()
}

func ansiWrap(code, s string) string {
	if !cliColorEnabled() {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func uiBold(s string) string   { return ansiWrap("1", s) }
func uiDim(s string) string    { return ansiWrap("2", s) }
func uiCyan(s string) string   { return ansiWrap("36", s) }
func uiGreen(s string) string  { return ansiWrap("32", s) }
func uiYellow(s string) string { return ansiWrap("33", s) }
func uiRed(s string) string    { return ansiWrap("31", s) }

// uiBanner prints a crisp create-next-app / gh style section header.
func uiBanner(title, subtitle string) {
	fmt.Println()
	fmt.Printf("  %s %s\n", uiCyan("◆"), uiBold(title))
	if strings.TrimSpace(subtitle) != "" {
		fmt.Printf("  %s\n", uiDim(subtitle))
	}
	fmt.Println()
}

func uiSuccess(msg string) {
	fmt.Printf("  %s %s\n", uiGreen("✓"), msg)
}

func uiInfo(msg string) {
	fmt.Printf("  %s %s\n", uiCyan("•"), msg)
}

func uiWarn(msg string) {
	fmt.Printf("  %s %s\n", uiYellow("!"), msg)
}

func uiErrorBox(title, cause, fix string) {
	fmt.Fprintf(os.Stderr, "\n  %s %s\n", uiRed("✖"), uiBold(title))
	if strings.TrimSpace(cause) != "" {
		fmt.Fprintf(os.Stderr, "    %s %s\n", uiDim("Cause:"), cause)
	}
	if strings.TrimSpace(fix) != "" {
		fmt.Fprintf(os.Stderr, "    %s %s\n", uiDim("Fix:  "), fix)
	}
}

func uiKV(label, value string) {
	fmt.Printf("    %-12s %s\n", uiDim(label+":"), value)
}
