package resolver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type gitExecConfig struct {
	GitBin          string
	Token           string
	TokenProvider   func(context.Context) (string, error)
	GitAuthUsername string
	BaseURL         string
	RemoteURLFunc   func(repoFullName string) string
}

func (g gitExecConfig) resolveRemoteURL(repoFullName string) string {
	if g.RemoteURLFunc != nil {
		return g.RemoteURLFunc(repoFullName)
	}
	base := strings.TrimRight(strings.TrimSpace(g.BaseURL), "/")
	base = strings.TrimSuffix(base, "/api/v1")
	return fmt.Sprintf("%s/%s.git", base, strings.TrimPrefix(strings.TrimSpace(repoFullName), "/"))
}

func (g gitExecConfig) runGit(ctx context.Context, dir string, withAuth bool, args ...string) (string, error) {
	out, err := g.runGitRaw(ctx, dir, withAuth, args...)
	return strings.TrimSpace(out), err
}

func (g gitExecConfig) runGitRaw(ctx context.Context, dir string, withAuth bool, args ...string) (string, error) {
	fullArgs := append([]string{"-c", "core.hooksPath=/dev/null", "-c", "gc.auto=0"}, args...)
	cmd := exec.CommandContext(ctx, defaultStr(g.GitBin, "git"), fullArgs...) //nolint:gosec // G204: invokes configured git binary with explicit argv (no shell)
	cmd.Dir = dir
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if withAuth {
		tok := g.Token
		if g.TokenProvider != nil {
			resolved, err := g.TokenProvider(ctx)
			if err != nil {
				return "", fmt.Errorf("resolve resolver git auth token: %w", err)
			}
			tok = resolved
		}
		if tok = strings.TrimSpace(tok); tok != "" {
			basic := base64.StdEncoding.EncodeToString([]byte(defaultStr(g.GitAuthUsername, defaultGitAuthUsername) + ":" + tok))
			env = append(env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+basic)
		}
	}
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		if trimmed := strings.TrimSpace(buf.String()); trimmed != "" {
			return buf.String(), fmt.Errorf("%w: %s", err, trimmed)
		}
		return buf.String(), err
	}
	return buf.String(), nil
}

func scanFileForConflictMarkers(fullPath, relPath string) error {
	data, err := os.ReadFile(fullPath) //nolint:gosec // G304: fullPath is validated by safeJoinUnder
	if err != nil {
		return fmt.Errorf("scan resolved file %s: %w", relPath, err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if hasConflictMarkerLine(scanner.Text()) {
			return fmt.Errorf("conflict marker found in %s at line %d", relPath, lineNo)
		}
	}
	return scanner.Err()
}

func hasConflictMarkerLine(line string) bool {
	return strings.HasPrefix(line, "<<<<<<<") ||
		line == "=======" ||
		strings.HasPrefix(line, "======= ") ||
		strings.HasPrefix(line, ">>>>>>>")
}

func defaultStr(v, fallback string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return fallback
}

func safeJoinUnder(baseDir, relPath string) (string, error) {
	cleanBase := filepath.Clean(baseDir)
	full := filepath.Clean(filepath.Join(cleanBase, filepath.FromSlash(relPath)))
	rel, err := filepath.Rel(cleanBase, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("conflicted file path escapes worktree")
	}
	return full, nil
}

func splitRepoName(full string) (string, string, bool) {
	trimmed := strings.Trim(strings.TrimSpace(full), "/")
	idx := strings.LastIndex(trimmed, "/")
	if idx <= 0 || idx >= len(trimmed)-1 {
		return "", "", false
	}
	owner := strings.TrimSpace(trimmed[:idx])
	repo := strings.TrimSpace(trimmed[idx+1:])
	if owner == "" || repo == "" {
		return "", "", false
	}
	return owner, repo, true
}
