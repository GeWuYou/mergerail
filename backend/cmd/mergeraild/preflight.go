package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/GeWuYou/mergerail/internal/diagnostics"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/store/postgres"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func handleEarlyExitModes(showVersion, healthcheck bool, restoreBackup string) (bool, int) {
	if showVersion {
		fmt.Println(version)
		return true, 0
	}
	if healthcheck {
		return true, runHealthcheck()
	}
	if path := strings.TrimSpace(restoreBackup); path != "" {
		return true, runRestoreBackup(path)
	}
	if isPreflightOnlyEnv() {
		return true, runPreflightCommand()
	}
	return false, 0
}

func runPreflightCommand() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := runPreflightOnly(ctx); err != nil {
		return 1
	}
	return 0
}

func isPreflightOnlyEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MERGERAIL_PREFLIGHT_ONLY"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

type preflightConfig struct {
	HTTPAddr      string
	StorageDriver string
	SQLitePath    string
	PostgresDSN   string
	LogLevel      string
}

func loadPreflightConfig() preflightConfig {
	addr := strings.TrimSpace(os.Getenv("MERGERAIL_HTTP_ADDR"))
	if addr == "" {
		addr = ":8090"
	}
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("MERGERAIL_STORAGE_DRIVER")))
	if driver == "" {
		driver = "sqlite"
	}
	sqlitePath := strings.TrimSpace(os.Getenv("MERGERAIL_SQLITE_PATH"))
	if sqlitePath == "" {
		sqlitePath = "./data/mergerail.db"
	}
	logLevel := strings.ToLower(strings.TrimSpace(os.Getenv("MERGERAIL_LOG_LEVEL")))
	if logLevel == "" {
		logLevel = "info"
	}
	return preflightConfig{
		HTTPAddr:      addr,
		StorageDriver: driver,
		SQLitePath:    sqlitePath,
		PostgresDSN:   strings.TrimSpace(os.Getenv("MERGERAIL_POSTGRES_DSN")),
		LogLevel:      logLevel,
	}
}

func openPreflightStore(ctx context.Context, cfg preflightConfig) (store.Store, error) {
	if strings.EqualFold(cfg.StorageDriver, "postgres") {
		return postgres.Open(ctx, cfg.PostgresDSN)
	}
	return sqlite.Open(ctx, cfg.SQLitePath)
}

func newPreflightMux(st store.Store, buildVersion string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":  "ok",
			"version": buildVersion,
		})
	})
	mux.HandleFunc("/api/v1/ready", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		dbOK := st != nil && st.Ping(r.Context()) == nil
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-MergeRail-DB-OK", strconv.FormatBool(dbOK))
		w.Header().Set("X-MergeRail-Forge-OK", "true")
		if !dbOK {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    "not_ready",
				"message": "database connectivity check failed",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":         "ready",
			"db_ok":          true,
			"forge_ok":       true,
			"preflight_only": true,
		})
	})
	return mux
}

func runPreflightOnly(ctx context.Context) error {
	cfg := loadPreflightConfig()
	logger := diagnostics.NewLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	st, err := openPreflightStore(ctx, cfg)
	if err != nil {
		logger.Error("preflight storage initialization failed", "driver", cfg.StorageDriver, "error", err)
		return err
	}
	defer func() { _ = st.Close() }()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           newPreflightMux(st, version),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("mergeraild listening in preflight-only mode",
			"addr", cfg.HTTPAddr,
			"storage_driver", cfg.StorageDriver,
			"version", version,
		)
		if listenErr := srv.ListenAndServe(); listenErr != nil && !errors.Is(listenErr, http.ErrServerClosed) {
			errCh <- listenErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down mergeraild preflight-only server")
	case srvErr := <-errCh:
		if srvErr != nil {
			return srvErr
		}
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutCtx)
}
