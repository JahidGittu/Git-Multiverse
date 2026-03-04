package main

import (
	"fmt"
	"os"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/services"
)

func main() {
	cfg := config.NewConfig()
	db, err := config.InitializeDB(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Database initialization warning: %v\n", err)
	}

	interceptor := services.NewGitInterceptor(db, cfg)
	if err := interceptor.InterceptCommand(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "GitMultiverse Interceptor Error: %v\n", err)
		os.Exit(1)
	}
}
