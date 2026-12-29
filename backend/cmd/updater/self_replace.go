package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

const (
	defaultSelfContainer    = "mergerail-updater"
	defaultAllowedSelfImage = "ghcr.io/gewuyou/mergerail-updater"
)

// ValidateSelfPayload enforces strict image allowlist + immutable digest validation for updater self-updates.
func (e *Executor) ValidateSelfPayload(p updater.ApplyPayload) error {
	if strings.TrimSpace(p.OperationID) == "" {
		return errors.New("operation_id is required")
	}
	if strings.TrimSpace(p.TargetVersion) == "" {
		return errors.New("target_version is required")
	}
	if !shaDigestRe.MatchString(p.ImageDigest) {
		return fmt.Errorf("invalid image_digest %q", p.ImageDigest)
	}
	allowed := strings.TrimSpace(e.allowedSelfImage)
	if allowed == "" {
		allowed = defaultAllowedSelfImage
	}
	expectedRef := allowed + "@" + p.ImageDigest
	if p.ImageRef != expectedRef {
		return fmt.Errorf("image_ref %q does not match allowed self image %q", p.ImageRef, expectedRef)
	}
	return nil
}

func handleApplySelfUpdate(token string, exec *Executor) http.HandlerFunc {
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
		if err := exec.ValidateSelfPayload(payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !exec.StartSelfUpdateAsync(payload) {
			http.Error(w, "update already in progress", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"accepted":true,"operation_id":%q}`, payload.OperationID)
	}
}

// StartSelfUpdateAsync begins an updater sidecar self-update in the background.
func (e *Executor) StartSelfUpdateAsync(p updater.ApplyPayload) bool {
	e.mu.Lock()
	if e.running || e.stopping {
		e.mu.Unlock()
		return false
	}
	e.running = true
	e.wg.Add(1)
	e.mu.Unlock()

	go func() {
		defer e.wg.Done()
		defer func() {
			e.mu.Lock()
			e.running = false
			e.mu.Unlock()
		}()
		e.ExecuteSelfUpdate(context.Background(), p)
	}()
	return true
}

// ExecuteSelfUpdate pulls the verified updater image and spawns a one-shot helper container
// running the new image in --self-replace-target mode.
func (e *Executor) ExecuteSelfUpdate(ctx context.Context, p updater.ApplyPayload) updater.OperationStatus {
	started := time.Now().UTC()
	status := updater.OperationStatus{
		OperationID:   p.OperationID,
		State:         updater.StatePulling,
		Progress:      30,
		FromVersion:   p.FromVersion,
		TargetVersion: p.TargetVersion,
		Message:       fmt.Sprintf("Pulling verified updater image %s", p.ImageDigest[:19]),
		StartedAt:     &started,
		UpdatedAt:     started,
	}
	e.writeStatus(status)

	allowedSelf := strings.TrimSpace(e.allowedSelfImage)
	if allowedSelf == "" {
		allowedSelf = defaultAllowedSelfImage
	}
	selfContainer := strings.TrimSpace(e.selfContainer)
	if selfContainer == "" {
		selfContainer = defaultSelfContainer
	}
	selfHealthURL := strings.TrimSpace(e.selfHealthURL)
	if selfHealthURL == "" {
		selfHealthURL = fmt.Sprintf("http://%s:8091/health", selfContainer)
	}

	pullCtx, cancelPull := context.WithTimeout(ctx, 5*time.Minute)
	defer cancelPull()
	if err := e.docker.PullImage(pullCtx, p.ImageRef); err != nil {
		return e.failStatus(status, "Failed to pull verified updater image", err)
	}
	if tag := strings.TrimSpace(p.TargetTag); tag != "" {
		_ = e.docker.TagImage(pullCtx, p.ImageRef, allowedSelf, tag)
		if !strings.Contains(tag, "-") {
			_ = e.docker.TagImage(pullCtx, p.ImageRef, allowedSelf, "latest")
		}
	}

	opCtx, cancelOp := context.WithTimeout(ctx, 60*time.Second)
	defer cancelOp()

	inspect, err := e.docker.InspectContainer(opCtx, selfContainer)
	if err != nil {
		return e.failStatus(status, "Failed to inspect updater container for self-update", err)
	}

	status.State = updater.StateRecreating
	status.Progress = 55
	status.Message = fmt.Sprintf("Launching one-shot updater replacement helper for %s", selfContainer)
	e.writeStatus(status)

	helperName := fmt.Sprintf("%s-helper-%d", selfContainer, time.Now().UTC().Unix())
	helperBody, extraNets := buildSelfHelperCreatePayload(inspect, selfContainer, p, e.stateDir, selfHealthURL, e.defaultCleanup())

	helperID, err := e.docker.CreateContainer(opCtx, helperName, helperBody)
	if err != nil {
		return e.failStatus(status, "Failed to create updater self-replace helper container", err)
	}
	for _, netAttach := range extraNets {
		if err := e.docker.ConnectNetwork(opCtx, netAttach.name, helperID, EndpointConfig{}); err != nil {
			_ = e.docker.RemoveContainer(opCtx, helperName, true)
			return e.failStatus(status, "Failed to attach network to updater self-replace helper", err)
		}
	}
	if err := e.docker.StartContainer(opCtx, helperName); err != nil {
		_ = e.docker.RemoveContainer(opCtx, helperName, true)
		return e.failStatus(status, "Failed to start updater self-replace helper container", err)
	}
	if e.logger != nil {
		e.logger.Info("updater self-replace helper launched", "helper", helperName, "target", selfContainer, "operation_id", p.OperationID)
	}
	return status
}

func buildSelfHelperCreatePayload(
	inspect ContainerInspect,
	selfContainer string,
	p updater.ApplyPayload,
	stateDir, selfHealthURL string,
	defaultCleanup bool,
) (map[string]any, []extraNetwork) {
	body, extras := buildCreatePayload(inspect, p.ImageRef)
	cleanup := defaultCleanup
	if p.CleanupOldArtifacts != nil {
		cleanup = *p.CleanupOldArtifacts
	}
	body["Entrypoint"] = []string{"/updater"}
	cmd := []string{
		"--self-replace-target", selfContainer,
		"--self-replace-image", p.ImageRef,
		"--self-replace-tag", p.TargetTag,
		"--self-replace-op", p.OperationID,
		"--self-replace-state-dir", stateDir,
		"--self-replace-health-url", selfHealthURL,
		"--self-replace-version", p.TargetVersion,
		"--self-replace-from", p.FromVersion,
		fmt.Sprintf("--self-replace-cleanup=%t", cleanup),
	}
	body["Cmd"] = cmd

	if hc, ok := body["HostConfig"].(map[string]any); ok && hc != nil {
		clonedHC := deepCloneMap(hc)
		delete(clonedHC, "PortBindings")
		clonedHC["RestartPolicy"] = map[string]any{"Name": "no"}
		body["HostConfig"] = clonedHC
	} else {
		body["HostConfig"] = map[string]any{
			"RestartPolicy": map[string]any{"Name": "no"},
		}
	}
	if netCfg, ok := body["NetworkingConfig"].(map[string]any); ok && netCfg != nil {
		if eps, ok := netCfg["EndpointsConfig"].(map[string]EndpointConfig); ok {
			cleanEPs := make(map[string]EndpointConfig, len(eps))
			for netName := range eps {
				cleanEPs[netName] = EndpointConfig{}
			}
			body["NetworkingConfig"] = map[string]any{
				"EndpointsConfig": cleanEPs,
			}
		}
	}
	return body, extras
}

type selfReplaceOptions struct {
	TargetContainer  string
	ImageRef         string
	TargetTag        string
	TargetVersion    string
	FromVersion      string
	OperationID      string
	StateDir         string
	HealthURL        string
	AllowedSelfImage string
	Cleanup          bool
}

func runSelfReplace(
	ctx context.Context,
	docker *DockerClient,
	healthClient *http.Client,
	opts selfReplaceOptions,
	healthTimeout, pollInterval time.Duration,
	logger *slog.Logger,
) updater.OperationStatus {
	if logger == nil {
		logger = slog.Default()
	}
	targetVersion := strings.TrimSpace(opts.TargetVersion)
	if targetVersion == "" {
		targetVersion = updater.NormalizeVersion(opts.TargetTag)
	}
	healthURL := strings.TrimSpace(opts.HealthURL)
	if healthURL == "" {
		healthURL = fmt.Sprintf("http://%s:8091/health", opts.TargetContainer)
	}
	cleanup := opts.Cleanup
	exec := &Executor{
		docker:          docker,
		healthClient:    healthClient,
		targetContainer: opts.TargetContainer,
		allowedImage:    opts.AllowedSelfImage,
		healthURL:       healthURL,
		stateDir:        opts.StateDir,
		cleanupDefault:  &cleanup,
		healthTimeout:   healthTimeout,
		pollInterval:    pollInterval,
		logger:          logger,
	}

	started := time.Now().UTC()
	status := updater.OperationStatus{
		OperationID:   opts.OperationID,
		State:         updater.StateRecreating,
		Progress:      65,
		FromVersion:   opts.FromVersion,
		TargetVersion: targetVersion,
		Message:       fmt.Sprintf("Replacing updater sidecar %s with %s", opts.TargetContainer, opts.TargetTag),
		StartedAt:     &started,
		UpdatedAt:     started,
	}
	exec.writeStatus(status)

	opCtx, cancelOp := context.WithTimeout(ctx, 2*time.Minute)
	defer cancelOp()

	inspect, err := docker.InspectContainer(opCtx, opts.TargetContainer)
	if err != nil {
		return exec.failStatus(status, "Self-replace helper failed to inspect updater container", err)
	}
	oldImageID := strings.TrimSpace(inspect.Image)
	createBody, extraNets := buildCreatePayload(inspect, opts.ImageRef)
	rollbackName := fmt.Sprintf("%s-rollback-%d", opts.TargetContainer, time.Now().UTC().Unix())

	if err := docker.StopContainer(opCtx, opts.TargetContainer, 30); err != nil {
		return exec.failStatus(status, "Self-replace helper failed to stop updater container", err)
	}
	state := &recreateState{rollbackName: rollbackName}
	if reason, err := exec.swapAndStartContainer(opCtx, createBody, extraNets, state); err != nil {
		return exec.rollbackContainer(status, opts.FromVersion, state, reason, err)
	}

	status.State = updater.StateVerifying
	status.Progress = 85
	status.Message = fmt.Sprintf("Verifying updater sidecar %s health reports version %s", opts.TargetContainer, targetVersion)
	exec.writeStatus(status)

	if err := exec.waitForHealthyVersionAt(ctx, healthURL, "", targetVersion); err != nil {
		return exec.rollbackContainer(status, opts.FromVersion, state, "Updated updater sidecar failed health verification", err)
	}

	return exec.finalizeUpdate(status, updater.ApplyPayload{
		OperationID:         opts.OperationID,
		FromVersion:         opts.FromVersion,
		TargetVersion:       targetVersion,
		TargetTag:           opts.TargetTag,
		ImageRef:            opts.ImageRef,
		CleanupOldArtifacts: &cleanup,
	}, rollbackName, oldImageID)
}

func (e *Executor) cleanupExitedHelperContainers(ctx context.Context) {
	if e.docker == nil {
		return
	}
	selfName := strings.TrimSpace(e.selfContainer)
	if selfName == "" {
		selfName = defaultSelfContainer
	}
	helperRe := regexp.MustCompile(`^` + regexp.QuoteMeta(selfName) + `-helper-[0-9]+$`)
	cleanCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	containers, err := e.docker.ListContainers(cleanCtx, true)
	if err != nil {
		if e.logger != nil {
			e.logger.Warn("failed to list containers for helper cleanup", "error", err)
		}
		return
	}
	for _, c := range containers {
		name := matchExitedHelperName(c, helperRe)
		if name == "" {
			continue
		}
		e.removeExitedHelper(cleanCtx, name)
	}
}

func matchExitedHelperName(c ContainerSummary, helperRe *regexp.Regexp) string {
	if strings.EqualFold(strings.TrimSpace(c.State), "running") {
		return ""
	}
	for _, rawName := range c.Names {
		name := strings.TrimPrefix(strings.TrimSpace(rawName), "/")
		if helperRe.MatchString(name) {
			return name
		}
	}
	return ""
}

func (e *Executor) removeExitedHelper(ctx context.Context, name string) {
	if err := e.docker.RemoveContainer(ctx, name, true); err != nil {
		if e.logger != nil {
			e.logger.Warn("failed to remove exited self-replace helper container", "container", name, "error", err)
		}
		return
	}
	if e.logger != nil {
		e.logger.Info("cleaned up exited self-replace helper container", "container", name)
	}
}
