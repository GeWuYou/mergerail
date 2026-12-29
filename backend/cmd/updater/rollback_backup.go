package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/GeWuYou/mergerail/internal/backupfile"
)

func (e *Executor) resolveTargetDBPath(inspect ContainerInspect) string {
	if p := strings.TrimSpace(e.dbPath); p != "" {
		return p
	}
	if envPath := extractInspectEnv(inspect.Config, "MERGERAIL_SQLITE_PATH"); envPath != "" {
		return envPath
	}
	if envPath := extractInspectEnv(inspect.Config, "MERGERAIL_DB_PATH"); envPath != "" {
		return envPath
	}
	if stateDir := strings.TrimSpace(e.stateDir); stateDir != "" {
		return filepath.Join(filepath.Dir(filepath.Clean(stateDir)), "mergerail.db")
	}
	return ""
}

func extractInspectEnv(cfg map[string]any, key string) string {
	if cfg == nil {
		return ""
	}
	rawEnv, ok := cfg["Env"]
	if !ok || rawEnv == nil {
		return ""
	}
	prefix := key + "="
	switch items := rawEnv.(type) {
	case []any:
		for _, item := range items {
			if s, ok := item.(string); ok && strings.HasPrefix(s, prefix) {
				return strings.TrimSpace(strings.TrimPrefix(s, prefix))
			}
		}
	case []string:
		for _, s := range items {
			if strings.HasPrefix(s, prefix) {
				return strings.TrimSpace(strings.TrimPrefix(s, prefix))
			}
		}
	}
	return ""
}

func (e *Executor) restoreRollbackBackup(backupPath, targetDBPath string) (string, error) {
	src := strings.TrimSpace(backupPath)
	dst := strings.TrimSpace(targetDBPath)
	if src == "" || dst == "" {
		return "", nil
	}
	safetyPath, err := backupfile.RestoreBackup(src, dst)
	if err != nil {
		return safetyPath, fmt.Errorf("restore pre-update sqlite backup %s -> %s: %w", src, dst, err)
	}
	parentDir := filepath.Dir(dst)
	syncOwnership(e.stateDir, parentDir, dst)
	if safetyPath != "" {
		syncOwnership(e.stateDir, parentDir, safetyPath)
	}
	if e.logger != nil {
		e.logger.Info("restored pre-update sqlite backup during rollback",
			"backup", src,
			"target_db", dst,
			"safety_copy", safetyPath,
		)
	}
	return safetyPath, nil
}
