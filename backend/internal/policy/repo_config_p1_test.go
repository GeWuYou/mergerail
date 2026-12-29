package policy

import (
	"context"
	"testing"

	"github.com/GeWuYou/mergerail/internal/forge"
)

type probeForgeClient struct {
	forge.Client
	provider string
	probed   []string
	files    map[string]string
}

func (f *probeForgeClient) Capabilities() forge.Capabilities {
	return forge.DefaultCapabilities(f.provider)
}

func (f *probeForgeClient) GetFileContent(_ context.Context, _, _, filePath, _ string) ([]byte, bool, error) {
	f.probed = append(f.probed, filePath)
	if body, ok := f.files[filePath]; ok {
		return []byte(body), true, nil
	}
	return nil, false, nil
}

func TestForgeAwareRepoConfigProbing(t *testing.T) {
	ctx := context.Background()

	gh := &probeForgeClient{
		provider: forge.TypeGitHub,
		files:    map[string]string{".github/merge-queue.toml": "batch_enabled = true\n"},
	}
	ov := newRepoConfigCache(0).Fetch(ctx, gh, "acme", "app", "main")
	if ov == nil || ov.BatchEnabled == nil || !*ov.BatchEnabled {
		t.Fatalf("expected .github/merge-queue.toml to be parsed, got %+v", ov)
	}
	for _, p := range gh.probed {
		if p == ".gitea/merge-queue.toml" || p == ".forgejo/merge-queue.toml" {
			t.Fatalf("GitHub client must never probe Gitea/Forgejo config path %q", p)
		}
	}

	gl := &probeForgeClient{
		provider: forge.TypeGitLab,
		files:    map[string]string{".gitlab/merge-queue.toml": "batch_enabled = true\n"},
	}
	ovGL := newRepoConfigCache(0).Fetch(ctx, gl, "org/sub", "app", "main")
	if ovGL == nil || ovGL.BatchEnabled == nil || !*ovGL.BatchEnabled {
		t.Fatalf("expected .gitlab/merge-queue.toml to be parsed, got %+v", ovGL)
	}
	for _, p := range gl.probed {
		if p == ".gitea/merge-queue.toml" || p == ".forgejo/merge-queue.toml" {
			t.Fatalf("GitLab client must never probe Gitea/Forgejo config path %q", p)
		}
	}
}
