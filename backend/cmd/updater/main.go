// Command updater is the optional, minimal-privilege Docker self-update sidecar for MergeRail.
package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe local /health endpoint and exit")
	showVersion := flag.Bool("version", false, "print updater version and exit")
	selfReplaceTarget := flag.String("self-replace-target", "", "run one-shot updater self-replacement for target container and exit")
	selfReplaceImage := flag.String("self-replace-image", "", "verified image reference for self-replacement")
	selfReplaceTag := flag.String("self-replace-tag", "", "target release tag for self-replacement")
	selfReplaceVersion := flag.String("self-replace-version", "", "target version for self-replacement health verification")
	selfReplaceFrom := flag.String("self-replace-from", "", "previous updater version for rollback reporting")
	selfReplaceOp := flag.String("self-replace-op", "", "operation ID for status.json reporting")
	selfReplaceStateDir := flag.String("self-replace-state-dir", "/data/update", "state directory for status.json reporting")
	selfReplaceHealthURL := flag.String("self-replace-health-url", "", "health endpoint URL for replaced updater container")
	selfReplaceCleanup := flag.Bool("self-replace-cleanup", true, "remove rollback container and old image after self-replace succeeds")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}
	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	socketPath := envOr("MERGERAIL_UPDATER_DOCKER_SOCKET", "/var/run/docker.sock")
	allowedSelfImage := envOr("MERGERAIL_UPDATER_ALLOWED_SELF_IMAGE", defaultAllowedSelfImage)
	healthTimeout := parseHealthTimeout(os.Getenv("MERGERAIL_UPDATER_HEALTH_TIMEOUT"), logger)

	if targetName := strings.TrimSpace(*selfReplaceTarget); targetName != "" {
		os.Exit(executeSelfReplaceCLI(selfReplaceOptions{
			TargetContainer:  targetName,
			ImageRef:         strings.TrimSpace(*selfReplaceImage),
			TargetTag:        strings.TrimSpace(*selfReplaceTag),
			TargetVersion:    strings.TrimSpace(*selfReplaceVersion),
			FromVersion:      strings.TrimSpace(*selfReplaceFrom),
			OperationID:      strings.TrimSpace(*selfReplaceOp),
			StateDir:         strings.TrimSpace(*selfReplaceStateDir),
			HealthURL:        strings.TrimSpace(*selfReplaceHealthURL),
			AllowedSelfImage: allowedSelfImage,
			Cleanup:          *selfReplaceCleanup,
		}, socketPath, healthTimeout, logger))
	}

	token := strings.TrimSpace(os.Getenv("MERGERAIL_UPDATER_TOKEN"))
	if token == "" {
		logger.Error("MERGERAIL_UPDATER_TOKEN is required")
		os.Exit(1)
	}

	addr := envOr("MERGERAIL_UPDATER_ADDR", ":8091")
	exec := buildDaemonExecutor(socketPath, allowedSelfImage, healthTimeout, logger)

	srv := &http.Server{
		Addr:              addr,
		Handler:           newUpdaterMux(token, exec),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go exec.cleanupExitedHelperContainers(ctx)

	go func() {
		logger.Info("mergerail updater listening",
			"addr", addr,
			"version", version,
			"target", exec.targetContainer,
			"allowed_image", exec.allowedImage,
			"strategy", exec.defaultStrategy,
			"cleanup_default", exec.defaultCleanup(),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("updater server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down mergerail updater")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("updater http shutdown error", "error", err)
	}
	drainCtx, drainCancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer drainCancel()
	if err := exec.Wait(drainCtx); err != nil {
		logger.Warn("updater execution did not finish before shutdown deadline", "error", err)
	}
}

func buildDaemonExecutor(socketPath, allowedSelfImage string, healthTimeout time.Duration, logger *slog.Logger) *Executor {
	target := envOr("MERGERAIL_UPDATER_TARGET_CONTAINER", "mergerail")
	allowedImage := envOr("MERGERAIL_UPDATER_ALLOWED_IMAGE", "ghcr.io/gewuyou/mergerail")
	selfContainer := envOr("MERGERAIL_UPDATER_SELF_CONTAINER", defaultSelfContainer)
	defaultStrategy := envOr("MERGERAIL_UPDATER_STRATEGY", updater.StrategyBlueGreen)
	if normStrat, err := updater.NormalizeStrategy(defaultStrategy); err == nil {
		defaultStrategy = normStrat
	} else {
		logger.Warn("invalid MERGERAIL_UPDATER_STRATEGY; defaulting to blue_green", "value", defaultStrategy)
		defaultStrategy = updater.StrategyBlueGreen
	}
	rawHealthURL := envOr("MERGERAIL_UPDATER_HEALTH_URL", fmt.Sprintf("http://%s:8090/api/v1/health", target))
	rawReadyURL := strings.TrimSpace(os.Getenv("MERGERAIL_UPDATER_READY_URL"))
	healthURL, readyURL, urlWarn := normalizeHealthAndReadyURLs(rawHealthURL, rawReadyURL)
	if urlWarn != "" {
		logger.Warn(urlWarn, "health_url", healthURL, "ready_url", readyURL)
	}
	cleanupDefault := envBoolOr("MERGERAIL_UPDATER_CLEANUP_DEFAULT", true)
	return &Executor{
		docker:           NewDockerClient(socketPath),
		healthClient:     &http.Client{Timeout: 4 * time.Second},
		targetContainer:  target,
		allowedImage:     allowedImage,
		selfContainer:    selfContainer,
		allowedSelfImage: allowedSelfImage,
		selfHealthURL:    fmt.Sprintf("http://%s:8091/health", selfContainer),
		defaultStrategy:  defaultStrategy,
		healthURL:        healthURL,
		readyURL:         readyURL,
		stateDir:         envOr("MERGERAIL_UPDATER_STATE_DIR", "/data/update"),
		dbPath:           strings.TrimSpace(os.Getenv("MERGERAIL_UPDATER_DB_PATH")),
		cleanupDefault:   &cleanupDefault,
		healthTimeout:    healthTimeout,
		pollInterval:     time.Second,
		logger:           logger,
	}
}

func executeSelfReplaceCLI(opts selfReplaceOptions, socketPath string, healthTimeout time.Duration, logger *slog.Logger) int {
	st := runSelfReplace(context.Background(), NewDockerClient(socketPath), &http.Client{Timeout: 4 * time.Second}, opts, healthTimeout, time.Second, logger)
	if st.State != updater.StateSucceeded {
		logger.Error("updater self-replacement failed", "state", st.State, "error", st.Error)
		return 1
	}
	logger.Info("updater self-replacement succeeded", "target", opts.TargetContainer, "version", st.TargetVersion)
	return 0
}

func newUpdaterMux(token string, exec *Executor) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"status":"ok","version":%q,"capabilities":["apply","apply_self","blue_green"],"self_update_supported":true}`, version)
	})
	mux.HandleFunc("/apply", handleApplyUpdate(token, exec))
	mux.HandleFunc("/apply-self", handleApplySelfUpdate(token, exec))
	return mux
}

func handleApplyUpdate(token string, exec *Executor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !isAuthorizedBearer(r.Header.Get("Authorization"), token) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		sig := strings.TrimSpace(r.Header.Get("X-MergeRail-Signature"))
		wantSig := "sha256=" + updater.SignPayload(body, token)
		if subtle.ConstantTimeCompare([]byte(sig), []byte(wantSig)) != 1 {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		var payload updater.ApplyPayload
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(w, "invalid json payload", http.StatusBadRequest)
			return
		}
		if err := exec.ValidatePayload(payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !exec.StartAsync(payload) {
			http.Error(w, "update already in progress", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"accepted":true,"operation_id":%q}`, payload.OperationID)
	}
}

func isAuthorizedBearer(header, token string) bool {
	auth := strings.TrimSpace(header)
	if !strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(auth[7:])), []byte(token)) == 1
}

func parseHealthTimeout(raw string, logger *slog.Logger) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultHealthTimeout
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		if logger != nil {
			logger.Warn("invalid MERGERAIL_UPDATER_HEALTH_TIMEOUT; using default", "value", trimmed, "default", defaultHealthTimeout.String(), "error", err)
		}
		return defaultHealthTimeout
	}
	if d < minHealthTimeout {
		if logger != nil {
			logger.Warn("MERGERAIL_UPDATER_HEALTH_TIMEOUT below minimum; clamping", "value", trimmed, "minimum", minHealthTimeout.String())
		}
		return minHealthTimeout
	}
	return d
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func envBoolOr(k string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
	if v == "" {
		return fallback
	}
	switch v {
	case "0", "false", "no", "off":
		return false
	case "1", "true", "yes", "on":
		return true
	default:
		return fallback
	}
}

func runHealthcheck() int {
	addr := envOr("MERGERAIL_UPDATER_ADDR", ":8091")
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		port = "8091"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://%s/health", net.JoinHostPort(host, port)), nil)
	if err != nil {
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
