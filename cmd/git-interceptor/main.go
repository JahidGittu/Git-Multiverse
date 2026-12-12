package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
	"gorm.io/gorm"
)

func main() {
	if os.Getenv("GITM_PASSTHROUGH") == "1" {
		if err := services.PassthroughGitBinary(os.Args[1:]); err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				os.Exit(exitErr.ExitCode())
			}
			os.Exit(1)
		}
		return
	}

	cfg := config.NewConfig()
	var db *gorm.DB
	if services.NeedsDBForCommand(os.Args[1:]) {
		var err error
		db, err = config.InitializeDB(cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "GitMultiverse database warning: %v\n", err)
		}
	}

	interceptor := services.NewGitInterceptor(db, cfg)
	if err := interceptor.InterceptCommand(os.Args[1:]); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "GitMultiverse: %v\n", err)
		os.Exit(1)
	}
}
