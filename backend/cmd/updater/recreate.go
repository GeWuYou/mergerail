package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

var shaDigestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

const targetStopGraceSeconds = 40

// Executor performs single-flight pull, clone-recreate, health verification, and rollback.
type Executor struct {
	docker          *DockerClient
	healthClient    *http.Client
	targetContainer string
	allowedImage    string
	healthURL       string
	readyURL        string
	stateDir        string
	dbPath          string
	cleanupDefault  *bool
	healthTimeout   time.Duration
	pollInterval    time.Duration
	logger          *slog.Logger

	mu       sync.Mutex
	running  bool
	stopping bool
	wg       sync.WaitGroup
}

// ValidatePayload enforces the strict allowlisted image prefix and immutable sha256 digest contract.
func (e *Executor) ValidatePayload(p updater.ApplyPayload) error {
	if strings.TrimSpace(p.OperationID) == "" {
		return errors.New("operation_id is required")
	}
	if strings.TrimSpace(p.TargetVersion) == "" {
		return errors.New("target_version is required")
	}
	if !shaDigestRe.MatchString(p.ImageDigest) {
		return fmt.Errorf("invalid image_digest %q", p.ImageDigest)
	}
	expectedRef := e.allowedImage + "@" + p.ImageDigest
	if p.ImageRef != expectedRef {
		return fmt.Errorf("image_ref %q does not match allowed image %q", p.ImageRef, expectedRef)
	}
	return nil
}

// StartAsync begins an update in the background; returns false if another update is already active
// or the executor is shutting down.
func (e *Executor) StartAsync(p updater.ApplyPayload) bool {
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
		e.Execute(context.Background(), p)
	}()
	return true
}

// Wait prevents new async updates from starting and waits for any in-flight update execution
// to finish cleanly until ctx expires.
func (e *Executor) Wait(ctx context.Context) error {
	e.mu.Lock()
	e.stopping = true
	e.mu.Unlock()

	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Execute runs the full update pipeline synchronously and writes terminal status to status.json.
func (e *Executor) Execute(ctx context.Context, p updater.ApplyPayload) updater.OperationStatus {
	started := time.Now().UTC()
	status := updater.OperationStatus{
		OperationID:   p.OperationID,
		State:         updater.StatePulling,
		Progress:      30,
		FromVersion:   p.FromVersion,
		TargetVersion: p.TargetVersion,
		Message:       fmt.Sprintf("Pulling verified image %s", p.ImageDigest[:19]),
		BackupPath:    p.BackupPath,
		StartedAt:     &started,
		UpdatedAt:     started,
	}
	e.writeStatus(status)

	if err := e.pullAndTagImage(ctx, p); err != nil {
		return e.failStatus(status, "Failed to pull verified container image", err)
	}

	status.State = updater.StateRecreating
	status.Progress = 55
	status.Message = fmt.Sprintf("Recreating container %s with %s", e.targetContainer, p.TargetTag)
	e.writeStatus(status)

	opCtx, cancelOp := context.WithTimeout(ctx, 2*time.Minute)
	defer cancelOp()

	inspect, err := e.docker.InspectContainer(opCtx, e.targetContainer)
	if err != nil {
		return e.failStatus(status, "Failed to inspect target container", err)
	}
	oldImageID := strings.TrimSpace(inspect.Image)
	createBody, extraNets := buildCreatePayload(inspect, p.ImageRef)
	rollbackName := fmt.Sprintf("%s-rollback-%d", e.targetContainer, time.Now().UTC().Unix())

	if err := e.preflightHealth(opCtx); err != nil {
		return e.failStatus(status, "Pre-flight health check failed", err)
	}

	if err := e.docker.StopContainer(opCtx, e.targetContainer, targetStopGraceSeconds); err != nil {
		return e.failStatus(status, "Failed to stop running container", err)
	}

	state := &recreateState{
		rollbackName: rollbackName,
		backupPath:   strings.TrimSpace(p.BackupPath),
		targetDBPath: e.resolveTargetDBPath(inspect),
	}
	if reason, err := e.swapAndStartContainer(opCtx, createBody, extraNets, state); err != nil {
		return e.rollbackContainer(status, p.FromVersion, state, reason, err)
	}

	status.State = updater.StateVerifying
	status.Progress = 80
	status.Message = fmt.Sprintf("Waiting for %s health check to report version %s", e.targetContainer, p.TargetVersion)
	e.writeStatus(status)

	if err := e.waitForHealthyVersion(ctx, p.TargetVersion); err != nil {
		return e.rollbackContainer(status, p.FromVersion, state, "Updated container failed health verification", err)
	}

	return e.finalizeUpdate(status, p, rollbackName, oldImageID)
}

type recreateState struct {
	rollbackName string
	backupPath   string
	targetDBPath string
	renamed      bool
	newCreated   bool
	newStarted   bool
}

func (e *Executor) pullAndTagImage(ctx context.Context, p updater.ApplyPayload) error {
	pullCtx, cancelPull := context.WithTimeout(ctx, 5*time.Minute)
	defer cancelPull()
	if err := e.docker.PullImage(pullCtx, p.ImageRef); err != nil {
		return err
	}
	if tag := strings.TrimSpace(p.TargetTag); tag != "" {
		_ = e.docker.TagImage(pullCtx, p.ImageRef, e.allowedImage, tag)
		if !strings.Contains(tag, "-") {
			_ = e.docker.TagImage(pullCtx, p.ImageRef, e.allowedImage, "latest")
		}
	}
	return nil
}

func (e *Executor) swapAndStartContainer(
	ctx context.Context,
	createBody map[string]any,
	extraNets []extraNetwork,
	state *recreateState,
) (string, error) {
	if err := e.docker.RenameContainer(ctx, e.targetContainer, state.rollbackName); err != nil {
		return "Failed to stage old container for rollback", err
	}
	state.renamed = true

	newID, err := e.docker.CreateContainer(ctx, e.targetContainer, createBody)
	if err != nil {
		return "Failed to create updated container", err
	}
	state.newCreated = true

	for _, netAttach := range extraNets {
		if err := e.docker.ConnectNetwork(ctx, netAttach.name, newID, netAttach.ep); err != nil {
			return "Failed to attach container network " + netAttach.name, err
		}
	}

	state.newStarted = true
	if err := e.docker.StartContainer(ctx, e.targetContainer); err != nil {
		return "Failed to start updated container", err
	}
	return "", nil
}

func (e *Executor) rollbackContainer(
	status updater.OperationStatus,
	fromVersion string,
	state *recreateState,
	reason string,
	cause error,
) updater.OperationStatus {
	e.logger.Error("self-update failed; executing automatic rollback", "reason", reason, "error", cause)
	rbCtx, cancelRB := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancelRB()
	if state.newCreated {
		if err := e.docker.StopContainer(rbCtx, e.targetContainer, 5); err != nil {
			e.logger.Warn("rollback failed to stop unhealthy container", "container", e.targetContainer, "error", err)
		}
		if err := e.docker.RemoveContainer(rbCtx, e.targetContainer, true); err != nil {
			e.logger.Warn("rollback failed to remove unhealthy container", "container", e.targetContainer, "error", err)
		}
	}
	restoredBackup := false
	if state.newStarted && state.backupPath != "" && state.targetDBPath != "" {
		if _, restoreErr := e.restoreRollbackBackup(state.backupPath, state.targetDBPath); restoreErr != nil {
			e.logger.Error("rollback failed to restore pre-update sqlite backup", "backup", state.backupPath, "target_db", state.targetDBPath, "error", restoreErr)
			return e.failStatus(status, reason+" (SQLite backup restore failed)", fmt.Errorf("%w; backup restore: %w", cause, restoreErr))
		}
		restoredBackup = true
	}
	if state.renamed {
		if renameErr := e.docker.RenameContainer(rbCtx, state.rollbackName, e.targetContainer); renameErr != nil {
			e.logger.Error("rollback failed to restore container name", "from", state.rollbackName, "to", e.targetContainer, "error", renameErr)
			return e.failStatus(status, reason+" (rollback rename failed)", fmt.Errorf("%w; rollback rename: %w", cause, renameErr))
		}
	}
	if startErr := e.docker.StartContainer(rbCtx, e.targetContainer); startErr != nil {
		return e.failStatus(status, reason+" (rollback start also failed)", fmt.Errorf("%w; rollback: %w", cause, startErr))
	}
	recordFailedStage(&status)
	status.State = updater.StateRolledBack
	if restoredBackup {
		status.Message = fmt.Sprintf("%s; restored SQLite backup and automatically rolled back to %s", reason, fromVersion)
	} else {
		status.Message = fmt.Sprintf("%s; automatically rolled back to %s", reason, fromVersion)
	}
	status.Error = cause.Error()
	status.UpdatedAt = time.Now().UTC()
	e.writeStatus(status)
	return status
}

func (e *Executor) finalizeUpdate(
	status updater.OperationStatus,
	p updater.ApplyPayload,
	rollbackName, oldImageID string,
) updater.OperationStatus {
	shouldCleanup := e.defaultCleanup()
	if p.CleanupOldArtifacts != nil {
		shouldCleanup = *p.CleanupOldArtifacts
	}
	if !shouldCleanup {
		status.CleanupSummary = &updater.CleanupSummary{Skipped: true}
		status.State = updater.StateSucceeded
		status.Progress = 100
		status.Message = fmt.Sprintf("Successfully updated to %s (retained previous container & image)", p.TargetTag)
		status.Error = ""
		status.UpdatedAt = time.Now().UTC()
		e.writeStatus(status)
		return status
	}

	cleanCtx, cancelClean := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelClean()
	summary := e.cleanupOldArtifacts(cleanCtx, rollbackName, oldImageID)
	status.CleanupSummary = &summary
	status.State = updater.StateSucceeded
	status.Progress = 100
	status.Message = fmt.Sprintf("Successfully updated to %s", p.TargetTag)
	status.Error = ""
	status.UpdatedAt = time.Now().UTC()
	e.writeStatus(status)
	return status
}

type extraNetwork struct {
	name string
	ep   EndpointConfig
}

func buildCreatePayload(inspect ContainerInspect, newImage string) (map[string]any, []extraNetwork) {
	body := make(map[string]any, len(inspect.Config)+2)
	shortID := inspect.ID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	for k, v := range inspect.Config {
		if skipOrCleanConfigField(body, k, v, shortID) {
			continue
		}
		body[k] = v
	}
	body["Image"] = newImage
	if inspect.HostConfig != nil {
		body["HostConfig"] = inspect.HostConfig
	}

	netCfg, extras := buildCreateNetworks(inspect, shortID)
	if netCfg != nil {
		body["NetworkingConfig"] = netCfg
	}
	return body, extras
}

func skipOrCleanConfigField(body map[string]any, key string, val any, shortID string) bool {
	switch key {
	case "Hostname":
		hs, ok := val.(string)
		return ok && shortID != "" && hs == shortID
	case "MacAddress":
		return true
	case "Labels":
		if labels, ok := val.(map[string]any); ok {
			body[key] = stripOCILabels(labels)
			return true
		}
	}
	return false
}

func stripOCILabels(labels map[string]any) map[string]any {
	cleaned := make(map[string]any, len(labels))
	for lk, lv := range labels {
		if strings.HasPrefix(lk, "org.opencontainers.image.") {
			continue
		}
		cleaned[lk] = lv
	}
	return cleaned
}

func buildCreateNetworks(inspect ContainerInspect, shortID string) (map[string]any, []extraNetwork) {
	networkMode := ""
	if inspect.HostConfig != nil {
		if nm, ok := inspect.HostConfig["NetworkMode"].(string); ok {
			networkMode = strings.TrimSpace(nm)
		}
	}
	modeLower := strings.ToLower(networkMode)
	if modeLower == "host" || modeLower == "none" || strings.HasPrefix(modeLower, "container:") {
		return nil, nil
	}

	netNames := make([]string, 0, len(inspect.NetworkSettings.Networks))
	for name := range inspect.NetworkSettings.Networks {
		netNames = append(netNames, name)
	}
	sort.Strings(netNames)
	if len(netNames) == 0 {
		return nil, nil
	}

	primary := netNames[0]
	if _, exists := inspect.NetworkSettings.Networks[networkMode]; networkMode != "" && exists {
		primary = networkMode
	}
	netCfg := map[string]any{
		"EndpointsConfig": map[string]EndpointConfig{
			primary: sanitizeEndpoint(inspect.NetworkSettings.Networks[primary], shortID),
		},
	}
	var extras []extraNetwork
	for _, name := range netNames {
		if name == primary {
			continue
		}
		extras = append(extras, extraNetwork{
			name: name,
			ep:   sanitizeEndpoint(inspect.NetworkSettings.Networks[name], shortID),
		})
	}
	return netCfg, extras
}

func sanitizeEndpoint(ep EndpointConfig, oldShortID string) EndpointConfig {
	out := EndpointConfig{IPAMConfig: ep.IPAMConfig}
	for _, a := range ep.Aliases {
		if oldShortID != "" && a == oldShortID {
			continue
		}
		out.Aliases = append(out.Aliases, a)
	}
	return out
}

func recordFailedStage(st *updater.OperationStatus) {
	if st.FailedStage == "" && st.State.IsInProgress() {
		st.FailedStage = string(st.State)
	}
}

func (e *Executor) failStatus(st updater.OperationStatus, msg string, err error) updater.OperationStatus {
	recordFailedStage(&st)
	st.State = updater.StateFailed
	st.Message = msg
	st.Error = err.Error()
	st.UpdatedAt = time.Now().UTC()
	e.writeStatus(st)
	return st
}

func (e *Executor) writeStatus(st updater.OperationStatus) {
	if strings.TrimSpace(e.stateDir) == "" {
		return
	}
	if st.UpdatedAt.IsZero() {
		st.UpdatedAt = time.Now().UTC()
	}
	parentDir := filepath.Dir(e.stateDir)
	if err := os.MkdirAll(e.stateDir, 0o750); err != nil {
		e.logger.Warn("create update state dir failed", "error", err)
		return
	}
	syncOwnership(e.stateDir, parentDir, e.stateDir)
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	tmpFile, err := os.CreateTemp(e.stateDir, "status.json.*.tmp")
	if err != nil {
		e.logger.Warn("create temp status failed", "error", err)
		return
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmpFile.Chmod(0o640); err != nil {
		_ = tmpFile.Close()
		e.logger.Warn("chmod temp status failed", "error", err)
		return
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		e.logger.Warn("write temp status failed", "error", err)
		return
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		e.logger.Warn("sync temp status failed", "error", err)
		return
	}
	if err := tmpFile.Close(); err != nil {
		e.logger.Warn("close temp status failed", "error", err)
		return
	}
	syncOwnership(e.stateDir, parentDir, tmpPath)
	finalPath := filepath.Join(e.stateDir, "status.json")
	if err := os.Rename(tmpPath, finalPath); err != nil {
		e.logger.Warn("commit status failed", "error", err)
		return
	}
	cleanupTmp = false
	syncOwnership(e.stateDir, parentDir, finalPath)
}
