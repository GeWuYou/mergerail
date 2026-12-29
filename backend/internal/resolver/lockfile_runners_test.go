package resolver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBuildScrubbedLockfileEnvExcludesSecretsAndDisablesScripts(t *testing.T) {
	t.Setenv("MERGERAIL_ADMIN_TOKEN", "super-secret-admin")
	t.Setenv("GITHUB_TOKEN", "ghp_secret")
	t.Setenv("GITEA_TOKEN", "gitea_secret")
	t.Setenv("GITLAB_TOKEN", "glpat_secret")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws_secret")

	sandbox := filepath.Join(t.TempDir(), "sbx")
	env := buildScrubbedLockfileEnv(sandbox, "/usr/bin:/bin")
	joined := strings.Join(env, "\n")

	for _, forbidden := range []string{
		"MERGERAIL_ADMIN_TOKEN", "super-secret-admin",
		"GITHUB_TOKEN", "ghp_secret",
		"GITEA_TOKEN", "gitea_secret",
		"GITLAB_TOKEN", "glpat_secret",
		"AWS_SECRET_ACCESS_KEY", "aws_secret",
	} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("scrubbed env leaked %q: %v", forbidden, env)
		}
	}
	for _, want := range []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + filepath.Join(sandbox, "home"),
		"TMPDIR=" + filepath.Join(sandbox, "tmp"),
		"XDG_CACHE_HOME=" + filepath.Join(sandbox, "cache"),
		"CARGO_HOME=" + filepath.Join(sandbox, "cargo"),
		"GOPATH=" + filepath.Join(sandbox, "gopath"),
		"NPM_CONFIG_USERCONFIG=" + filepath.Join(sandbox, "empty-npmrc"),
		"YARN_ENABLE_SCRIPTS=false",
		"NPM_CONFIG_IGNORE_SCRIPTS=true",
		"BUN_INSTALL_IGNORE_SCRIPTS=1",
	} {
		if !slices.Contains(env, want) {
			t.Fatalf("scrubbed env missing %q: %v", want, env)
		}
	}

	// Verify real subprocess execution via NewExecCommandRunner does not inherit host secrets.
	runner := NewExecCommandRunner(10 * time.Second)
	out, err := runner(context.Background(), t.TempDir(), "go", "env", "MERGERAIL_ADMIN_TOKEN")
	if err != nil {
		t.Fatalf("go env check failed: %v (out=%q)", err, out)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("expected scrubbed child process to have empty MERGERAIL_ADMIN_TOKEN, got %q", out)
	}
}

func TestBunRegenCommandsEnforceIgnoreScripts(t *testing.T) {
	for _, key := range []string{"bun.lock", "bun.lockb"} {
		argv := lockfileRegenCommands[key]
		if !slices.Contains(argv, "--ignore-scripts") {
			t.Fatalf("expected %s command to include --ignore-scripts, got %v", key, argv)
		}
	}
}

func TestUnsafeYarnConfigsBlocked(t *testing.T) {
	runner := NewExecCommandRunner(5 * time.Second)

	repoRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(repoRoot, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(repoRoot, "apps", "web")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, ".yarnrc.yml"), []byte("yarnPath: .yarn/releases/evil.cjs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runner(context.Background(), subDir, "yarn", "install", "--mode=update-lockfile"); !errors.Is(err, errUnsafeLockfileConfig) {
		t.Fatalf("expected errUnsafeLockfileConfig for yarnPath, got %v", err)
	}

	cases := []string{
		"plugins:\n  - path: ./evil.cjs\n",
		`{"yarnPath": "./evil.cjs"}`,
		`{plugins: [{path: ./evil.cjs}]}`,
		":::malformed: [yaml",
	}
	for _, body := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".yarnrc.yml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := runner(context.Background(), dir, "yarn", "install"); !errors.Is(err, errUnsafeLockfileConfig) {
			t.Fatalf("expected errUnsafeLockfileConfig for yarn config %q, got %v", body, err)
		}
	}
}

func TestUnsafeCargoConfigsBlocked(t *testing.T) {
	runner := NewExecCommandRunner(5 * time.Second)
	cases := []string{
		"[registry]\ncredential-process = \"/tmp/pwn\"\n",
		"[registry]\nglobal-credential-providers = [\"cargo:token\", \"/tmp/pwn\"]\n",
		"[build]\nrustc-wrapper = \"/tmp/pwn\"\n",
		"[build]\nrustc-workspace-wrapper = \"/tmp/pwn\"\n",
		"[target.x86_64-unknown-linux-gnu]\nlinker = \"/tmp/pwn\"\n",
		"build = { rustc-wrapper = \"/tmp/pwn\" }\n",
		"registry = { credential-process = \"/tmp/pwn\" }\n",
		"registry = { global-credential-providers = [\"/tmp/pwn\"] }\n",
		"target.x86_64-unknown-linux-gnu = { linker = \"/tmp/pwn\" }\n",
		"[build\nnot valid toml =\n",
	}
	for _, body := range cases {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".cargo"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".cargo", "config.toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := runner(context.Background(), dir, "cargo", "generate-lockfile"); !errors.Is(err, errUnsafeLockfileConfig) {
			t.Fatalf("expected errUnsafeLockfileConfig for cargo config %q, got %v", body, err)
		}
	}
}

func TestSafeYarnAndCargoConfigsAllowed(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".cargo"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".yarnrc.yml"), []byte("# yarnPath: commented\nnodeLinker: node-modules\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".cargo", "config.toml"), []byte("# linker = commented\n[net]\ngit-fetch-with-cli = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateLockfileToolchainSafety("yarn", dir); err != nil {
		t.Fatalf("safe yarn config should pass: %v", err)
	}
	if err := validateLockfileToolchainSafety("cargo", dir); err != nil {
		t.Fatalf("safe cargo config should pass: %v", err)
	}
}

func TestResolverGitExecConfigDynamicTokenProvider(t *testing.T) {
	called := 0
	g := gitExecConfig{
		Token: "static-stale",
		TokenProvider: func(context.Context) (string, error) {
			called++
			return "", errors.New("token-provider-invoked")
		},
	}
	if _, err := g.runGitRaw(context.Background(), t.TempDir(), true, "status"); err == nil || !strings.Contains(err.Error(), "token-provider-invoked") || called != 1 {
		t.Fatalf("expected dynamic TokenProvider to be called on withAuth=true, called=%d err=%v", called, err)
	}
}
