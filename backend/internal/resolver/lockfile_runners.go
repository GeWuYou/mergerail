package resolver

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"go.yaml.in/yaml/v3"
)

var errUnsafeLockfileConfig = errors.New("unsafe lockfile toolchain config blocked")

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
	"bun.lock":          {"bun", "install", "--lockfile-only", "--ignore-scripts"},
	"bun.lockb":         {"bun", "install", "--lockfile-only", "--ignore-scripts"},
	"Cargo.lock":        {"cargo", "generate-lockfile"},
	"uv.lock":           {"uv", "lock"},
}

// buildScrubbedLockfileEnv constructs a strictly minimal allowlisted environment for
// lockfile regeneration subprocesses so host secrets (MERGERAIL_*, GITHUB_*, GITEA_*,
// GITLAB_*, AWS_*, etc.) and host user configs (~/.npmrc, ~/.cargo) are never exposed.
func buildScrubbedLockfileEnv(sandboxDir, hostPath string) []string {
	return []string{
		"PATH=" + hostPath,
		"HOME=" + filepath.Join(sandboxDir, "home"),
		"TMPDIR=" + filepath.Join(sandboxDir, "tmp"),
		"XDG_CACHE_HOME=" + filepath.Join(sandboxDir, "cache"),
		"CARGO_HOME=" + filepath.Join(sandboxDir, "cargo"),
		"GOPATH=" + filepath.Join(sandboxDir, "gopath"),
		"NPM_CONFIG_USERCONFIG=" + filepath.Join(sandboxDir, "empty-npmrc"),
		"GIT_TERMINAL_PROMPT=0",
		"CI=true",
		"YARN_ENABLE_SCRIPTS=false",
		"NPM_CONFIG_IGNORE_SCRIPTS=true",
		"BUN_INSTALL_IGNORE_SCRIPTS=1",
	}
}

func prepareLockfileSandbox() (string, func(), error) {
	root, err := os.MkdirTemp("", "mergerail-lockfile-env-*")
	if err != nil {
		return "", nil, fmt.Errorf("create lockfile sandbox dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(root) }
	for _, sub := range []string{"home", "tmp", "cache", "cargo", "gopath"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o700); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("create lockfile sandbox subdir %s: %w", sub, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "empty-npmrc"), nil, 0o600); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("create empty npmrc: %w", err)
	}
	return root, cleanup, nil
}

// validateLockfileToolchainSafety inspects repository toolchain configs from dir upward
// through the repository root and blocks untrusted hook/binary directives before exec.
func validateLockfileToolchainSafety(bin, dir string) error {
	switch bin {
	case "yarn":
		return validateYarnConfigs(dir)
	case "cargo":
		return validateCargoConfigs(dir)
	default:
		return nil
	}
}

func ancestorDirsToRepoRoot(startDir string) []string {
	cur := filepath.Clean(strings.TrimSpace(startDir))
	if cur == "" || cur == "." {
		return nil
	}
	var dirs []string
	for range 32 {
		dirs = append(dirs, cur)
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return dirs
}

var (
	forbiddenYarnKeys = map[string]struct{}{
		"yarnpath":  {},
		"yarn-path": {},
		"plugins":   {},
	}
	forbiddenCargoKeys = map[string]struct{}{
		"credential-process":          {},
		"global-credential-providers": {},
		"rustc-wrapper":               {},
		"rustc-workspace-wrapper":     {},
		"linker":                      {},
	}
)

func validateYarnConfigs(dir string) error {
	for _, d := range ancestorDirsToRepoRoot(dir) {
		for _, name := range []string{".yarnrc.yml", ".yarnrc.yaml"} {
			cfgPath := filepath.Join(d, name)
			if err := scanYAMLForbiddenKeys(cfgPath, forbiddenYarnKeys); err != nil {
				return err
			}
		}
		if err := scanLegacyYarnRC(filepath.Join(d, ".yarnrc")); err != nil {
			return err
		}
	}
	return nil
}

func scanYAMLForbiddenKeys(cfgPath string, forbidden map[string]struct{}) error {
	raw, err := os.ReadFile(filepath.Clean(cfgPath)) //nolint:gosec // G304: repository-local toolchain config inspection
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("%w: unable to inspect %s: %w", errUnsafeLockfileConfig, cfgPath, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var doc yaml.Node
		if err := dec.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("%w: malformed yarn config %s: %w", errUnsafeLockfileConfig, filepath.Base(cfgPath), err)
		}
		if hit := findForbiddenYAMLNodeKey(&doc, forbidden, make(map[*yaml.Node]bool)); hit != "" {
			return fmt.Errorf("%w: untrusted yarn config %s declares %q", errUnsafeLockfileConfig, filepath.Base(cfgPath), hit)
		}
	}
}

func findForbiddenYAMLNodeKey(node *yaml.Node, forbidden map[string]struct{}, seen map[*yaml.Node]bool) string {
	if node == nil || seen[node] {
		return ""
	}
	seen[node] = true
	if node.Kind == yaml.AliasNode {
		return findForbiddenYAMLNodeKey(node.Alias, forbidden, seen)
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			if keyNode.Kind == yaml.AliasNode && keyNode.Alias != nil {
				keyNode = keyNode.Alias
			}
			norm := strings.ToLower(strings.TrimSpace(keyNode.Value))
			if _, bad := forbidden[norm]; bad {
				return norm
			}
			if hit := findForbiddenYAMLNodeKey(node.Content[i+1], forbidden, seen); hit != "" {
				return hit
			}
		}
		return ""
	}
	for _, child := range node.Content {
		if hit := findForbiddenYAMLNodeKey(child, forbidden, seen); hit != "" {
			return hit
		}
	}
	return ""
}

func scanLegacyYarnRC(cfgPath string) error {
	raw, err := os.ReadFile(filepath.Clean(cfgPath)) //nolint:gosec // G304: repository-local toolchain config inspection
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("%w: unable to inspect %s: %w", errUnsafeLockfileConfig, cfgPath, err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		first := strings.ToLower(strings.Trim(fields[0], `"'`))
		if _, bad := forbiddenYarnKeys[first]; bad {
			return fmt.Errorf("%w: untrusted legacy .yarnrc declares %q", errUnsafeLockfileConfig, first)
		}
	}
	return scanner.Err()
}

func validateCargoConfigs(dir string) error {
	for _, d := range ancestorDirsToRepoRoot(dir) {
		for _, name := range []string{"config.toml", "config"} {
			cfgPath := filepath.Join(d, ".cargo", name)
			if err := scanCargoConfig(cfgPath, forbiddenCargoKeys); err != nil {
				return err
			}
		}
	}
	return nil
}

func scanCargoConfig(cfgPath string, forbidden map[string]struct{}) error {
	raw, err := os.ReadFile(filepath.Clean(cfgPath)) //nolint:gosec // G304: repository-local toolchain config inspection
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("%w: unable to inspect %s: %w", errUnsafeLockfileConfig, cfgPath, err)
	}
	var doc any
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("%w: malformed cargo config %s: %w", errUnsafeLockfileConfig, filepath.Base(cfgPath), err)
	}
	if hit := findForbiddenTOMLKey(doc, forbidden); hit != "" {
		return fmt.Errorf("%w: untrusted cargo config %s declares %q", errUnsafeLockfileConfig, filepath.Base(cfgPath), hit)
	}
	return nil
}

func findForbiddenTOMLKey(v any, forbidden map[string]struct{}) string {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			norm := strings.ToLower(strings.TrimSpace(k))
			if _, bad := forbidden[norm]; bad {
				return norm
			}
			if hit := findForbiddenTOMLKey(child, forbidden); hit != "" {
				return hit
			}
		}
	case []map[string]any:
		for _, item := range x {
			if hit := findForbiddenTOMLKey(item, forbidden); hit != "" {
				return hit
			}
		}
	case []any:
		for _, item := range x {
			if hit := findForbiddenTOMLKey(item, forbidden); hit != "" {
				return hit
			}
		}
	}
	return ""
}

// NewExecCommandRunner returns an opt-in CommandRunner executing allowlisted lockfile
// regeneration tools (npm, pnpm, yarn, bun, cargo, go, uv) without shell interpolation
// and with a strictly scrubbed minimal environment and toolchain safety guards.
func NewExecCommandRunner(timeout time.Duration) CommandRunner {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return func(ctx context.Context, dir, name string, args ...string) (string, error) {
		bin := strings.TrimSpace(name)
		if !allowedRegenBinaries[bin] {
			return "", fmt.Errorf("lockfile regeneration binary %q is not allowlisted", bin)
		}
		if err := validateLockfileToolchainSafety(bin, dir); err != nil {
			return "", err
		}
		if _, err := exec.LookPath(bin); err != nil {
			return "", fmt.Errorf("%w: %s not found in PATH", errLockfileRegenUnavailable, bin)
		}
		sandboxDir, cleanup, err := prepareLockfileSandbox()
		if err != nil {
			return "", err
		}
		defer cleanup()

		runCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(runCtx, bin, args...) //nolint:gosec // G204: bin is strictly validated against allowedRegenBinaries
		cmd.Dir = dir
		cmd.Env = buildScrubbedLockfileEnv(sandboxDir, os.Getenv("PATH"))
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		if err := cmd.Run(); err != nil {
			return buf.String(), fmt.Errorf("%s %s failed: %w (%s)", bin, strings.Join(args, " "), err, strings.TrimSpace(buf.String()))
		}
		return buf.String(), nil
	}
}
