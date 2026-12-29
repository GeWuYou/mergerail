package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// HasGlobalPolicy reports whether the singleton global policy row exists.
func (s *Store) HasGlobalPolicy(ctx context.Context) (bool, error) {
	var cnt int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM global_policy WHERE id = 1`).Scan(&cnt)
	return cnt > 0, err
}

// GetGlobalPolicy returns the stored global policy or default values when unseeded.
func (s *Store) GetGlobalPolicy(ctx context.Context) (domain.GlobalPolicy, error) {
	var version int
	var raw, updatedAt string
	err := s.db.QueryRowContext(ctx, `SELECT version, policy_json, updated_at FROM global_policy WHERE id = 1`).Scan(&version, &raw, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DefaultGlobalPolicy(), nil
	}
	if err != nil {
		return domain.GlobalPolicy{}, err
	}
	p := domain.DefaultGlobalPolicy()
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return domain.GlobalPolicy{}, fmt.Errorf("unmarshal global policy: %w", err)
	}
	if strings.TrimSpace(p.EnrollmentMode) == "" {
		p.EnrollmentMode = "label"
	}
	if p.HoldLabels == nil {
		p.HoldLabels = []string{}
	}
	if p.BotAuthors == nil {
		p.BotAuthors = []string{}
	}
	if p.AuthorPriorityWeights == nil {
		p.AuthorPriorityWeights = map[string]int{}
	}
	if p.PreEnqueueRequiredChecks == nil {
		p.PreEnqueueRequiredChecks = []string{}
	}
	if p.QueueRequiredChecks == nil {
		p.QueueRequiredChecks = []string{}
	}
	if p.RedMainWorkflows == nil {
		p.RedMainWorkflows = []string{}
	}
	if p.CodeownersTeamMembers == nil {
		p.CodeownersTeamMembers = map[string][]string{}
	}
	if strings.TrimSpace(p.PRCommitStatusContext) == "" {
		p.PRCommitStatusContext = domain.DefaultPRCommitStatusContext
	}
	p.Version = version
	p.UpdatedAt = parseTime(updatedAt)
	return p, nil
}

// SeedGlobalPolicy inserts the initial global policy row if none exists.
func (s *Store) SeedGlobalPolicy(ctx context.Context, p domain.GlobalPolicy) error {
	exists, err := s.HasGlobalPolicy(ctx)
	if err != nil || exists {
		return err
	}
	p.Version = 1
	now := time.Now().UTC()
	p.UpdatedAt = now
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO global_policy (id, version, policy_json, updated_at) VALUES (1, 1, $1, $2) ON CONFLICT (id) DO NOTHING`,
		string(raw), formatTime(now))
	return err
}

// SaveGlobalPolicy persists a validated global policy with CAS version checking.
func (s *Store) SaveGlobalPolicy(ctx context.Context, p domain.GlobalPolicy, expectedVersion int) (domain.GlobalPolicy, error) {
	if err := p.Validate(); err != nil {
		return domain.GlobalPolicy{}, err
	}
	now := time.Now().UTC()
	nextVersion := expectedVersion + 1
	p.Version = nextVersion
	p.UpdatedAt = now
	raw, err := json.Marshal(p)
	if err != nil {
		return domain.GlobalPolicy{}, err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE global_policy SET version = $1, policy_json = $2, updated_at = $3 WHERE id = 1 AND version = $4`,
		nextVersion, string(raw), formatTime(now), expectedVersion)
	if err != nil {
		return domain.GlobalPolicy{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.GlobalPolicy{}, err
	}
	if affected == 0 {
		exists, existsErr := s.HasGlobalPolicy(ctx)
		if existsErr != nil {
			return domain.GlobalPolicy{}, existsErr
		}
		if !exists && expectedVersion == 0 {
			p.Version = 1
			raw, _ = json.Marshal(p)
			_, err = s.db.ExecContext(ctx,
				`INSERT INTO global_policy (id, version, policy_json, updated_at) VALUES (1, 1, $1, $2)`,
				string(raw), formatTime(now))
			return p, err
		}
		return domain.GlobalPolicy{}, domain.ErrVersionConflict
	}
	return p, nil
}

// ListRunnerPools returns all runner pools ordered by name.
func (s *Store) ListRunnerPools(ctx context.Context) ([]domain.RunnerPool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, max_active, repo_patterns_json, enabled, updated_at FROM runner_pools ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.RunnerPool, 0)
	for rows.Next() {
		var p domain.RunnerPool
		var patternsRaw, updatedAt string
		if err := rows.Scan(&p.Name, &p.MaxActive, &patternsRaw, &p.Enabled, &updatedAt); err != nil {
			return nil, err
		}
		p.RepoPatterns = unmarshalStringSlice(patternsRaw)
		p.UpdatedAt = parseTime(updatedAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpsertRunnerPool validates and persists a runner pool.
func (s *Store) UpsertRunnerPool(ctx context.Context, pool domain.RunnerPool) (domain.RunnerPool, error) {
	if err := pool.Validate(); err != nil {
		return domain.RunnerPool{}, err
	}
	if pool.RepoPatterns == nil {
		pool.RepoPatterns = []string{}
	}
	pool.UpdatedAt = time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO runner_pools (name, max_active, repo_patterns_json, enabled, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (name) DO UPDATE SET
			max_active = EXCLUDED.max_active,
			repo_patterns_json = EXCLUDED.repo_patterns_json,
			enabled = EXCLUDED.enabled,
			updated_at = EXCLUDED.updated_at`,
		pool.Name, pool.MaxActive, marshalJSONString(pool.RepoPatterns, "[]"), pool.Enabled, formatTime(pool.UpdatedAt))
	return pool, err
}

// DeleteRunnerPool deletes a runner pool by name.
func (s *Store) DeleteRunnerPool(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM runner_pools WHERE name = $1`, name)
	return err
}

// ListRepoOverrides returns all repository policy overrides.
func (s *Store) ListRepoOverrides(ctx context.Context) ([]domain.RepoOverride, error) {
	return s.ListRepoOverridesScoped(ctx, nil)
}

// ListRepoOverridesScoped returns repository policy overrides matching allowedRepos.
func (s *Store) ListRepoOverridesScoped(ctx context.Context, allowedRepos []string) ([]domain.RepoOverride, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT repo_full_name, paused, override_json, updated_at FROM repo_overrides ORDER BY repo_full_name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.RepoOverride, 0)
	for rows.Next() {
		var name, raw, updatedAt string
		var paused bool
		if err := rows.Scan(&name, &paused, &raw, &updatedAt); err != nil {
			return nil, err
		}
		if !repoAllowed(name, allowedRepos) {
			continue
		}
		var o domain.RepoOverride
		if err := json.Unmarshal([]byte(raw), &o); err != nil {
			return nil, err
		}
		o.RepoFullName = name
		o.Paused = paused
		o.UpdatedAt = parseTime(updatedAt)
		out = append(out, o)
	}
	return out, rows.Err()
}

// GetRepoOverride fetches one repository policy override case-insensitively.
func (s *Store) GetRepoOverride(ctx context.Context, repoFullName string) (*domain.RepoOverride, error) {
	var raw, updatedAt string
	var paused bool
	err := s.db.QueryRowContext(ctx,
		`SELECT paused, override_json, updated_at FROM repo_overrides WHERE lower(repo_full_name) = lower($1)`,
		repoFullName).Scan(&paused, &raw, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var o domain.RepoOverride
	if err := json.Unmarshal([]byte(raw), &o); err != nil {
		return nil, err
	}
	o.RepoFullName = repoFullName
	o.Paused = paused
	o.UpdatedAt = parseTime(updatedAt)
	return &o, nil
}

// UpsertRepoOverride validates and saves one repository policy override, normalizing
// repo_full_name via lower() so mixed-case writes never create duplicate rows.
func (s *Store) UpsertRepoOverride(ctx context.Context, override domain.RepoOverride) (domain.RepoOverride, error) {
	if err := override.Validate(); err != nil {
		return domain.RepoOverride{}, err
	}
	normRepo := strings.ToLower(strings.TrimSpace(override.RepoFullName))
	override.RepoFullName = normRepo
	override.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(override)
	if err != nil {
		return domain.RepoOverride{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RepoOverride{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM repo_overrides WHERE lower(repo_full_name) = $1 AND repo_full_name != $1`, normRepo); err != nil {
		return domain.RepoOverride{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO repo_overrides (repo_full_name, paused, override_json, updated_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (repo_full_name) DO UPDATE SET
			paused = EXCLUDED.paused,
			override_json = EXCLUDED.override_json,
			updated_at = EXCLUDED.updated_at`,
		normRepo, override.Paused, string(raw), formatTime(override.UpdatedAt)); err != nil {
		return domain.RepoOverride{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.RepoOverride{}, err
	}
	return override, nil
}

// DeleteRepoOverride removes a repository policy override.
func (s *Store) DeleteRepoOverride(ctx context.Context, repoFullName string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM repo_overrides WHERE lower(repo_full_name) = lower($1)`, repoFullName)
	return err
}

// GetSystemSettings loads the singleton system settings row if present.
func (s *Store) GetSystemSettings(ctx context.Context) (*domain.SystemSettingsRecord, error) {
	var version int
	var raw, updatedAt string
	err := s.db.QueryRowContext(ctx, `SELECT version, settings_json, updated_at FROM system_settings WHERE id = 1`).Scan(&version, &raw, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st := domain.DefaultSystemSettings()
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil, err
	}
	return &domain.SystemSettingsRecord{
		Version:   version,
		Settings:  st.Normalized(),
		UpdatedAt: parseTime(updatedAt),
	}, nil
}

// UpsertSystemSettings updates singleton system settings with CAS version locking.
func (s *Store) UpsertSystemSettings(ctx context.Context, settings domain.SystemSettings, expectedVersion int) (domain.SystemSettingsRecord, error) {
	norm := settings.Normalized()
	if err := norm.Validate(); err != nil {
		return domain.SystemSettingsRecord{}, err
	}
	now := time.Now().UTC()
	raw, err := json.Marshal(norm)
	if err != nil {
		return domain.SystemSettingsRecord{}, err
	}
	if expectedVersion <= 0 {
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO system_settings (id, version, settings_json, updated_at)
			VALUES (1, 1, $1, $2)
			ON CONFLICT (id) DO NOTHING`, string(raw), formatTime(now))
		if err != nil {
			return domain.SystemSettingsRecord{}, err
		}
		cur, err := s.GetSystemSettings(ctx)
		if err != nil {
			return domain.SystemSettingsRecord{}, err
		}
		if cur != nil && cur.Version == 1 {
			return *cur, nil
		}
		return domain.SystemSettingsRecord{}, domain.ErrVersionConflict
	}
	nextVer := expectedVersion + 1
	res, err := s.db.ExecContext(ctx,
		`UPDATE system_settings SET version = $1, settings_json = $2, updated_at = $3 WHERE id = 1 AND version = $4`,
		nextVer, string(raw), formatTime(now), expectedVersion)
	if err != nil {
		return domain.SystemSettingsRecord{}, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.SystemSettingsRecord{}, domain.ErrVersionConflict
	}
	return domain.SystemSettingsRecord{Version: nextVer, Settings: norm, UpdatedAt: now}, nil
}
