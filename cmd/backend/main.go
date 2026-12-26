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

	"github.com/JahidGittu/Git-Multiverse/internal/config"
	"github.com/JahidGittu/Git-Multiverse/internal/handlers"
	"github.com/JahidGittu/Git-Multiverse/internal/middleware"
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

	// Health check & Admin Triage UI shell (all data calls enforce Bearer JWT/API Key)
	mux.HandleFunc("/health", h.HealthCheck)
	mux.HandleFunc("/admin/telemetry", h.ServeTelemetryDashboard)

	// API routes
	apiPrefix := "/api/v1/"

	// Public auth routes
	mux.HandleFunc(apiPrefix+"auth/register", h.Register)
	mux.HandleFunc(apiPrefix+"auth/login", h.Login)
	mux.HandleFunc(apiPrefix+"auth/guest", h.CreateGuest)

	// Rate-limited public bug/crash telemetry intake (PII/secret scrubbed on ingest)
	mux.Handle(
		apiPrefix+"telemetry/report",
		middleware.RateLimitMiddleware(60, time.Minute)(http.HandlerFunc(h.PostTelemetryReport)),
	)

	// Protected routes (enforced via AuthMiddlewareWithDB)
	protectedMux := http.NewServeMux()
	protectedMux.HandleFunc(apiPrefix+"auth/logout", h.Logout)
	protectedMux.HandleFunc(apiPrefix+"auth/refresh", h.RefreshToken)
	protectedMux.HandleFunc(apiPrefix+"accounts", h.AccountHandler)
	protectedMux.HandleFunc(apiPrefix+"ssh-keys", h.SSHKeyHandler)
	protectedMux.HandleFunc(apiPrefix+"patterns", h.PatternHandler)
	protectedMux.HandleFunc(apiPrefix+"detect", h.DetectAccount)
	protectedMux.HandleFunc(apiPrefix+"telemetry/reports", h.ListTelemetryReports)
	protectedMux.HandleFunc(apiPrefix+"telemetry/summary", h.GetTelemetrySummary)
	protectedMux.HandleFunc(apiPrefix+"telemetry/reports/status", h.UpdateTelemetryReportStatus)

	mux.Handle(apiPrefix, middleware.AuthMiddlewareWithDB(cfg, db)(protectedMux))

	// Apply global middleware
	handler := middleware.Chain(
		mux,
		middleware.CORSMiddleware(),
		middleware.RecoveryMiddleware(),
		middleware.LoggingMiddleware(),
	)

	return &http.Server{
		Addr:              fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
