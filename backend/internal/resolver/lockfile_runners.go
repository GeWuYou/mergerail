package resolver

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

var allowedRegenBinaries = map[string]bool{
	"go":    true,
	"npm":   true,
	"pnpm":  true,
	"yarn":  true,
	"bun":   true,
	"cargo": true,
	"uv":    true,
}

var lockfileRegenCommands = map[string][]string{
	"go.sum":            {"go", "mod", "tidy"},
	"package-lock.json": {"npm", "install", "--package-lock-only", "--ignore-scripts"},
	"pnpm-lock.yaml":    {"pnpm", "install", "--lockfile-only", "--ignore-scripts"},
	"yarn.lock":         {"yarn", "install", "--mode=update-lockfile"},
	"bun.lock":          {"bun", "install", "--lockfile-only"},
	"bun.lockb":         {"bun", "install", "--lockfile-only"},
	"Cargo.lock":        {"cargo", "generate-lockfile"},
	"uv.lock":           {"uv", "lock"},
}

// NewExecCommandRunner returns an opt-in CommandRunner executing allowlisted lockfile
// regeneration tools (npm, pnpm, yarn, bun, cargo, go, uv) without shell interpolation.
func NewExecCommandRunner(timeout time.Duration) CommandRunner {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return func(ctx context.Context, dir, name string, args ...string) (string, error) {
		bin := strings.TrimSpace(name)
		if !allowedRegenBinaries[bin] {
			return "", fmt.Errorf("lockfile regeneration binary %q is not allowlisted", bin)
		}
		if _, err := exec.LookPath(bin); err != nil {
			return "", fmt.Errorf("%w: %s not found in PATH", errLockfileRegenUnavailable, bin)
		}
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(runCtx, bin, args...) //nolint:gosec // G204: bin is strictly validated against allowedRegenBinaries
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "CI=true", "NPM_CONFIG_IGNORE_SCRIPTS=true")
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		if err := cmd.Run(); err != nil {
			return buf.String(), fmt.Errorf("%s %s failed: %w (%s)", bin, strings.Join(args, " "), err, strings.TrimSpace(buf.String()))
		}
		return buf.String(), nil
	}
}
