package main

import (
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
	"github.com/athanasius/arda-web-gateway/backend/internal/config"
	"github.com/athanasius/arda-web-gateway/backend/internal/httpapi"
)

func main() {
	if len(os.Args) > 1 {
		runCommand()
		return
	}
	cfg := config.Load()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{}))
	logger.Info("gateway starting", "host", cfg.Host, "port", cfg.Port, "version", cfg.BuildVersion, "commit", cfg.BuildCommit)

	if _, err := checked(""); err != nil {
		logger.Error("invalid embedded catalog", "error", err.Error())
		os.Exit(1)
	}
	var rules catalog.Store
	path := os.Getenv("APP_CATALOG")
	if cfg.PublicOrigin != "" && path != "" {
		logger.Error("APP_CATALOG is local only")
		os.Exit(1)
	}
	reload(&rules, path, logger)
	server := &http.Server{
		Addr:         cfg.Address(),
		Handler:      httpapi.NewRouterWithCatalog(cfg, logger, &rules),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 40 * time.Second, // MCP long polls may wait up to 30s.
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("gateway server failed", "error", err.Error())
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
running:
	for {
		select {
		case <-sigCh:
			break running
		case <-hup:
			reload(&rules, path, logger)
		}
	}

	logger.Info("gateway shutting down")
	shutdownCtx, cancel := config.ShutdownContext()
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("gateway graceful shutdown failed", "error", err.Error())
		os.Exit(1)
	}

	logger.Info("gateway stopped")
}
