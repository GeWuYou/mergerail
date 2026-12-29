package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

func (e *Executor) effectiveStrategy(payloadStrategy string) string {
	if s := strings.TrimSpace(payloadStrategy); s != "" {
		if norm, err := updater.NormalizeStrategy(s); err == nil {
			return norm
		}
	}
	if s := strings.TrimSpace(e.defaultStrategy); s != "" {
		if norm, err := updater.NormalizeStrategy(s); err == nil {
			return norm
		}
	}
	return updater.StrategyBlueGreen
}

func (e *Executor) runBlueGreenPreVerification(
	ctx, opCtx context.Context,
	status updater.OperationStatus,
	p updater.ApplyPayload,
	inspect ContainerInspect,
) (updater.OperationStatus, bool) {
	status.State = updater.StateStagingGreen
	status.Progress = 45
	status.Message = fmt.Sprintf("Staging pre-verification Green container for %s before stopping live service", p.TargetTag)
	e.writeStatus(status)

	stagingDBPath, cleanupStagingDB, err := e.prepareStagingDB(p.BackupPath, inspect)
	if err != nil {
		return e.failStatus(status, "Blue-green pre-verification failed to stage SQLite snapshot (live container untouched)", err), true
	}
	defer cleanupStagingDB()

	greenName := buildGreenContainerName(e.targetContainer, p.OperationID)
	greenBody, greenExtraNets := buildGreenCreatePayload(inspect, p.ImageRef, stagingDBPath)

	greenID, err := e.docker.CreateContainer(opCtx, greenName, greenBody)
	if err != nil {
		return e.failStatus(status, "Blue-green pre-verification failed to create Green container (live container untouched)", err), true
	}
	defer func() {
		cleanCtx, cancelClean := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelClean()
		_ = e.docker.StopContainer(cleanCtx, greenName, 5)
		_ = e.docker.RemoveContainer(cleanCtx, greenName, true)
	}()

	for _, netAttach := range greenExtraNets {
		if err := e.docker.ConnectNetwork(opCtx, netAttach.name, greenID, EndpointConfig{}); err != nil {
			return e.failStatus(status, "Blue-green pre-verification failed to attach Green container network (live container untouched)", err), true
		}
	}
	if err := e.docker.StartContainer(opCtx, greenName); err != nil {
		return e.failStatus(status, "Blue-green pre-verification failed to start Green container (live container untouched)", err), true
	}

	greenHealthURL := e.resolveGreenHealthURL(greenName)
	greenReadyURL := deriveReadyURL(greenHealthURL)
	if err := e.waitForHealthyVersionAt(ctx, greenHealthURL, greenReadyURL, p.TargetVersion); err != nil {
		return e.failStatus(status, "Blue-green pre-verification failed health/readiness check; aborted before stopping live container", err), true
	}
	if e.logger != nil {
		e.logger.Info("blue-green pre-verification passed; proceeding to fast live cutover",
			"green_container", greenName,
			"target_version", p.TargetVersion,
		)
	}
	return status, false
}

func (e *Executor) resolveGreenHealthURL(greenName string) string {
	if e.greenHealthURLFn != nil {
		return e.greenHealthURLFn(greenName)
	}
	port := "8090"
	if u, err := url.Parse(strings.TrimSpace(e.healthURL)); err == nil && u.Port() != "" {
		port = u.Port()
	}
	return fmt.Sprintf("http://%s:%s/api/v1/health", greenName, port)
}

func buildGreenContainerName(target, opID string) string {
	var short strings.Builder
	for _, r := range opID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			short.WriteRune(r)
			if short.Len() >= 8 {
				break
			}
		}
	}
	suffix := strings.ToLower(short.String())
	if suffix == "" {
		suffix = fmt.Sprintf("%d", time.Now().UTC().Unix())
	}
	return fmt.Sprintf("%s-green-%s", target, suffix)
}

func (e *Executor) prepareStagingDB(backupPath string, inspect ContainerInspect) (string, func(), error) {
	if strings.TrimSpace(e.stateDir) == "" {
		return "", func() {}, nil
	}
	parentDir := filepath.Dir(e.stateDir)
	if err := os.MkdirAll(filepath.Clean(e.stateDir), 0o750); err != nil { //nolint:gosec // G703: operator-configured updater state directory
		return "", func() {}, fmt.Errorf("create update state dir: %w", err)
	}
	syncOwnership(e.stateDir, parentDir, e.stateDir)

	stagingPath := filepath.Join(e.stateDir, "staging-verify.db")
	cleanup := func() {
		_ = os.Remove(stagingPath)          //nolint:gosec // G703: managed staging-verify.db path under stateDir
		_ = os.Remove(stagingPath + "-wal") //nolint:gosec // G703: managed staging-verify.db WAL sidecar under stateDir
		_ = os.Remove(stagingPath + "-shm") //nolint:gosec // G703: managed staging-verify.db SHM sidecar under stateDir
	}
	cleanup()

	srcPath := strings.TrimSpace(backupPath)
	if srcPath == "" {
		srcPath = e.resolveTargetDBPath(inspect)
	}
	if srcPath != "" {
		if info, err := os.Stat(filepath.Clean(srcPath)); err == nil && !info.IsDir() { //nolint:gosec // G703: managed backup or SQLite DB path
			if err := copyStagingDBFile(srcPath, stagingPath); err != nil {
				cleanup()
				return "", func() {}, fmt.Errorf("copy sqlite snapshot %s -> %s: %w", srcPath, stagingPath, err)
			}
			syncOwnership(e.stateDir, parentDir, stagingPath)
		}
	}
	return stagingPath, cleanup, nil
}

func copyStagingDBFile(srcPath, dstPath string) error {
	in, err := os.Open(filepath.Clean(srcPath)) //nolint:gosec // G304: managed pre-update backup or SQLite path
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(filepath.Clean(dstPath), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // G304: managed staging-verify.db path under stateDir
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Chmod(0o600); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func buildGreenCreatePayload(inspect ContainerInspect, newImage, stagingDBPath string) (map[string]any, []extraNetwork) {
	body, extras := buildCreatePayload(inspect, newImage)

	// Deep-clone HostConfig so stripping PortBindings/RestartPolicy never mutates inspect.HostConfig.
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

	// Strip network aliases and static IPAM on the ephemeral Green container so live DNS/IPs stay untouched.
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

	// Inject MERGERAIL_PREFLIGHT_ONLY=true and staging SQLite path.
	envUpdates := map[string]string{
		"MERGERAIL_PREFLIGHT_ONLY": "true",
	}
	if strings.TrimSpace(stagingDBPath) != "" {
		envUpdates["MERGERAIL_SQLITE_PATH"] = stagingDBPath
	}
	body["Env"] = upsertEnvEntries(body["Env"], envUpdates)
	return body, extras
}

func upsertEnvEntries(rawEnv any, overrides map[string]string) []string {
	var existing []string
	switch items := rawEnv.(type) {
	case []string:
		existing = append(existing, items...)
	case []any:
		for _, item := range items {
			if s, ok := item.(string); ok {
				existing = append(existing, s)
			}
		}
	}
	out := make([]string, 0, len(existing)+len(overrides))
	seen := make(map[string]bool, len(overrides))
	for _, entry := range existing {
		k, _, hasEq := strings.Cut(entry, "=")
		if hasEq {
			if val, replace := overrides[k]; replace {
				out = append(out, k+"="+val)
				seen[k] = true
				continue
			}
		}
		out = append(out, entry)
	}
	for k, val := range overrides {
		if !seen[k] {
			out = append(out, k+"="+val)
		}
	}
	return out
}

func deepCloneMap(src map[string]any) map[string]any {
	raw, err := json.Marshal(src)
	if err != nil {
		out := make(map[string]any, len(src))
		for k, v := range src {
			out[k] = v
		}
		return out
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		out = make(map[string]any, len(src))
		for k, v := range src {
			out[k] = v
		}
	}
	return out
}
