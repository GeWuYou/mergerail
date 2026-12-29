package policy

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

var codeownersFilePaths = []string{
	"CODEOWNERS",
	".github/CODEOWNERS",
	".gitea/CODEOWNERS",
	".forgejo/CODEOWNERS",
	".gitlab/CODEOWNERS",
	"docs/CODEOWNERS",
}

type cachedCodeowners struct {
	entries   []domain.CodeownersEntry
	source    string
	expiresAt time.Time
}

type codeownersCache struct {
	mu      sync.RWMutex
	ttl     time.Duration
	now     func() time.Time
	logger  *slog.Logger
	entries map[string]cachedCodeowners
}

func newCodeownersCache(ttl time.Duration) *codeownersCache {
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	return &codeownersCache{
		ttl:     ttl,
		now:     time.Now,
		logger:  slog.Default(),
		entries: make(map[string]cachedCodeowners),
	}
}

func (c *codeownersCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *codeownersCache) Fetch(ctx context.Context, client forge.Client, owner, repo, ref string) ([]domain.CodeownersEntry, string) {
	entries, source, _ := c.FetchStrict(ctx, client, owner, repo, ref)
	return entries, source
}

// FetchStrict fetches and caches parsed CODEOWNERS rules, returning an error when
// Forge file retrieval fails (instead of silently returning empty entries) so callers
// enforcing security/policy rules can fail closed.
func (c *codeownersCache) FetchStrict(ctx context.Context, client forge.Client, owner, repo, ref string) ([]domain.CodeownersEntry, string, error) {
	if client == nil {
		return nil, "", nil
	}
	if strings.TrimSpace(ref) == "" {
		ref = "main"
	}
	key := strings.ToLower(owner + "/" + repo + "@" + ref)
	now := c.clock()

	c.mu.RLock()
	ent, hasCached := c.entries[key]
	c.mu.RUnlock()
	if hasCached && now.Before(ent.expiresAt) {
		return ent.entries, ent.source, nil
	}

	for _, candidate := range codeownersFilePaths {
		raw, ok, err := client.GetFileContent(ctx, owner, repo, candidate, ref)
		if err != nil {
			if c.logger != nil {
				c.logger.Warn("fetch CODEOWNERS failed",
					"repo", owner+"/"+repo, "path", candidate, "ref", ref, "error", err)
			}
			return nil, "", err
		}
		if ok {
			parsed := domain.ParseCodeowners(string(raw))
			c.store(key, cachedCodeowners{
				entries:   parsed,
				source:    candidate,
				expiresAt: now.Add(c.ttl),
			})
			return parsed, candidate, nil
		}
	}

	c.store(key, cachedCodeowners{entries: nil, source: "", expiresAt: now.Add(c.ttl)})
	return nil, "", nil
}

func (c *codeownersCache) store(key string, ent cachedCodeowners) {
	c.mu.Lock()
	c.entries[key] = ent
	c.mu.Unlock()
}

func (c *codeownersCache) InvalidateRepo(repoFullName string) {
	prefix := strings.ToLower(repoFullName) + "@"
	c.mu.Lock()
	for k := range c.entries {
		if strings.HasPrefix(k, prefix) {
			delete(c.entries, k)
		}
	}
	c.mu.Unlock()
}

// Codeowners fetches and caches parsed CODEOWNERS rules for owner/repo at ref.
func (m *Manager) Codeowners(ctx context.Context, owner, repo, ref string) ([]domain.CodeownersEntry, string) {
	if m == nil || m.codeownersCache == nil {
		return nil, ""
	}
	return m.codeownersCache.Fetch(ctx, m.forge, owner, repo, ref)
}

// CodeownersStrict fetches and caches parsed CODEOWNERS rules, returning an error on Forge failure.
func (m *Manager) CodeownersStrict(ctx context.Context, owner, repo, ref string) ([]domain.CodeownersEntry, string, error) {
	if m == nil || m.codeownersCache == nil {
		return nil, "", nil
	}
	return m.codeownersCache.FetchStrict(ctx, m.forge, owner, repo, ref)
}
