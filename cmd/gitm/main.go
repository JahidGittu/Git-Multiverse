package main

import (
	"os"

	"github.com/JahidGittu/Git-Multiverse/internal/cmd"
)

func main() {
	if code := cmd.ExecuteWithCode(); code != 0 {
		os.Exit(code)
	}
}
