package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gitmultiverse/gitmultiverse/internal/config"
	"github.com/gitmultiverse/gitmultiverse/internal/handlers"
	"github.com/gitmultiverse/gitmultiverse/internal/middleware"
	"gorm.io/gorm"
)

func main() {
	// Load configuration
	cfg := config.NewConfig()

	// Initialize database
	db, err := config.InitializeDB(cfg)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}

	// Create HTTP server
	server := newServer(cfg, db)

	// Start server in a goroutine
	go func() {
		addr := fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
		log.Printf("🚀 Starting GitMultiverse API server on %s", addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("🛑 Shutting down server...")

	// Graceful shutdown
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Server forced to shutdown: %v", err)
	}

	log.Println("✅ Server exited")
}

// newServer creates and configures the HTTP server
func newServer(cfg *config.Config, db *gorm.DB) *http.Server {
	// Initialize handlers
	h := handlers.NewHandlers(db, cfg)

	// Create router
	mux := http.NewServeMux()

	// Health check
	mux.HandleFunc("/health", h.HealthCheck)

	// API routes
	apiPrefix := "/api/v1/"

	// Auth routes
	mux.HandleFunc(apiPrefix+"auth/register", h.Register)
	mux.HandleFunc(apiPrefix+"auth/login", h.Login)
	mux.HandleFunc(apiPrefix+"auth/logout", h.Logout)
	mux.HandleFunc(apiPrefix+"auth/refresh", h.RefreshToken)
	mux.HandleFunc(apiPrefix+"auth/guest", h.CreateGuest)

	// Account routes
	mux.HandleFunc(apiPrefix+"accounts", func(w http.ResponseWriter, r *http.Request) {
		h.AccountHandler(w, r)
	})

	// SSH Key routes
	mux.HandleFunc(apiPrefix+"ssh-keys", func(w http.ResponseWriter, r *http.Request) {
		h.SSHKeyHandler(w, r)
	})

	// Pattern routes
	mux.HandleFunc(apiPrefix+"patterns", func(w http.ResponseWriter, r *http.Request) {
		h.PatternHandler(w, r)
	})

	// Detection routes
	mux.HandleFunc(apiPrefix+"detect", h.DetectAccount)

	// Apply global middleware
	handler := middleware.Chain(
		mux,
		middleware.CORSMiddleware(),
		middleware.RecoveryMiddleware(),
		middleware.LoggingMiddleware(),
	)

	return &http.Server{
		Addr:    fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port),
		Handler: handler,
	}
}
