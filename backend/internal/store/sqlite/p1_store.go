package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
)

// UpsertForgeInstallation records or updates external Forge App installation metadata.
func (s *Store) UpsertForgeInstallation(ctx context.Context, inst domain.ForgeInstallation) error {
	now := time.Now().UTC()
	if inst.UpdatedAt.IsZero() {
		inst.UpdatedAt = now
	}
	expStr := ""
	if !inst.TokenExpiresAt.IsZero() {
		expStr = formatTime(inst.TokenExpiresAt)
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO forge_installations (provider, installation_id, app_id, account_login, token_expires_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(provider, installation_id) DO UPDATE SET
			app_id = excluded.app_id,
			account_login = excluded.account_login,
			token_expires_at = excluded.token_expires_at,
			updated_at = excluded.updated_at`,
		strings.ToLower(strings.TrimSpace(inst.Provider)),
		inst.InstallationID,
		strconv.FormatInt(inst.AppID, 10),
		strings.TrimSpace(inst.AccountLogin),
		expStr,
		formatTime(inst.UpdatedAt),
	)
	return err
}

// GetForgeInstallation retrieves stored metadata for (provider, installationID).
func (s *Store) GetForgeInstallation(ctx context.Context, provider string, installationID int64) (*domain.ForgeInstallation, error) {
	var inst domain.ForgeInstallation
	var appIDStr, expStr, updStr string
	err := s.readDB.QueryRowContext(ctx, `
		SELECT provider, installation_id, app_id, account_login, token_expires_at, updated_at
		FROM forge_installations
		WHERE lower(provider) = lower(?) AND installation_id = ?`,
		strings.TrimSpace(provider), installationID,
	).Scan(&inst.Provider, &inst.InstallationID, &appIDStr, &inst.AccountLogin, &expStr, &updStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	inst.AppID, _ = strconv.ParseInt(strings.TrimSpace(appIDStr), 10, 64)
	if expStr != "" {
		inst.TokenExpiresAt = parseTime(expStr)
	}
	inst.UpdatedAt = parseTime(updStr)
	return &inst, nil
}

// UpsertPRStack inserts or updates an active PR stack keyed by (repo_full_name, tip_pr_number).
func (s *Store) UpsertPRStack(ctx context.Context, stack domain.PRStack) (domain.PRStack, error) {
	now := time.Now().UTC()
	if strings.TrimSpace(stack.State) == "" {
		stack.State = "ACTIVE"
	}
	if stack.CreatedAt.IsZero() {
		stack.CreatedAt = now
	}
	stack.UpdatedAt = now
	if stack.MemberPRs == nil {
		stack.MemberPRs = []int{}
	}
	membersJSON, err := json.Marshal(stack.MemberPRs)
	if err != nil {
		return domain.PRStack{}, err
	}
	var existingID string
	err = s.readDB.QueryRowContext(ctx, `
		SELECT id FROM pr_stacks
		WHERE lower(repo_full_name) = lower(?) AND tip_pr_number = ? AND state = 'ACTIVE'`,
		stack.RepoFullName, stack.TipPRNumber,
	).Scan(&existingID)
	if err == nil && existingID != "" {
		stack.ID = existingID
		_, err = s.writeDB.ExecContext(ctx, `
			UPDATE pr_stacks
			SET root_base_branch = ?, member_prs_json = ?, state = ?, updated_at = ?
			WHERE id = ?`,
			stack.RootBaseBranch, string(membersJSON), stack.State, formatTime(stack.UpdatedAt), stack.ID,
		)
		return stack, err
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.PRStack{}, err
	}
	if strings.TrimSpace(stack.ID) == "" {
		newID, idErr := businessid.New()
		if idErr != nil {
			return domain.PRStack{}, idErr
		}
		stack.ID = newID
	}
	_, err = s.writeDB.ExecContext(ctx, `
		INSERT INTO pr_stacks (id, repo_full_name, root_base_branch, tip_pr_number, member_prs_json, state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		stack.ID, stack.RepoFullName, stack.RootBaseBranch, stack.TipPRNumber,
		string(membersJSON), stack.State, formatTime(stack.CreatedAt), formatTime(stack.UpdatedAt),
	)
	return stack, err
}

// ListPRStacksByRepo lists active stacked PR groups for repoFullName.
func (s *Store) ListPRStacksByRepo(ctx context.Context, repoFullName string) ([]domain.PRStack, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, repo_full_name, root_base_branch, tip_pr_number, member_prs_json, state, created_at, updated_at
		FROM pr_stacks
		WHERE lower(repo_full_name) = lower(?) AND state = 'ACTIVE'
		ORDER BY tip_pr_number ASC`,
		repoFullName,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.PRStack, 0)
	for rows.Next() {
		var st domain.PRStack
		var membersRaw, createdAt, updatedAt string
		if err := rows.Scan(&st.ID, &st.RepoFullName, &st.RootBaseBranch, &st.TipPRNumber, &membersRaw, &st.State, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(membersRaw), &st.MemberPRs)
		if st.MemberPRs == nil {
			st.MemberPRs = []int{}
		}
		st.CreatedAt = parseTime(createdAt)
		st.UpdatedAt = parseTime(updatedAt)
		out = append(out, st)
	}
	return out, rows.Err()
}

// DeletePRStack marks or removes an active stack for (repoFullName, tipPR).
func (s *Store) DeletePRStack(ctx context.Context, repoFullName string, tipPR int) error {
	_, err := s.writeDB.ExecContext(ctx, `
		DELETE FROM pr_stacks WHERE lower(repo_full_name) = lower(?) AND tip_pr_number = ?`,
		repoFullName, tipPR,
	)
	return err
}

// ReplaceCrossRepoDependencies atomically replaces all cross-repo Depends-On edges for (repoFullName, prNumber).
func (s *Store) ReplaceCrossRepoDependencies(ctx context.Context, repoFullName string, prNumber int, deps []domain.CrossRepoDependency) error {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM cross_repo_dependencies WHERE lower(repo_full_name) = lower(?) AND pr_number = ?`,
		repoFullName, prNumber); err != nil {
		return err
	}
	nowStr := formatTime(time.Now().UTC())
	for _, d := range deps {
		if strings.TrimSpace(d.TargetRepoFullName) == "" || d.TargetPRNumber <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO cross_repo_dependencies (repo_full_name, pr_number, target_repo_full_name, target_pr_number, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			repoFullName, prNumber, strings.TrimSpace(d.TargetRepoFullName), d.TargetPRNumber, nowStr); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListCrossRepoDependencies returns all cross-repo dependencies declared by PRs in repoFullName.
func (s *Store) ListCrossRepoDependencies(ctx context.Context, repoFullName string) ([]domain.CrossRepoDependency, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT repo_full_name, pr_number, target_repo_full_name, target_pr_number, created_at
		FROM cross_repo_dependencies
		WHERE lower(repo_full_name) = lower(?)
		ORDER BY pr_number ASC, target_repo_full_name ASC, target_pr_number ASC`,
		repoFullName,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanCrossRepoDeps(rows)
}

// ListAllCrossRepoDependencies returns all persisted cross-repo Depends-On edges across all repositories.
func (s *Store) ListAllCrossRepoDependencies(ctx context.Context) ([]domain.CrossRepoDependency, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT repo_full_name, pr_number, target_repo_full_name, target_pr_number, created_at
		FROM cross_repo_dependencies
		ORDER BY repo_full_name ASC, pr_number ASC, target_repo_full_name ASC, target_pr_number ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanCrossRepoDeps(rows)
}

func scanCrossRepoDeps(rows *sql.Rows) ([]domain.CrossRepoDependency, error) {
	out := make([]domain.CrossRepoDependency, 0)
	for rows.Next() {
		var d domain.CrossRepoDependency
		var createdAt string
		if err := rows.Scan(&d.RepoFullName, &d.PRNumber, &d.TargetRepoFullName, &d.TargetPRNumber, &createdAt); err != nil {
			return nil, err
		}
		d.CreatedAt = parseTime(createdAt)
		out = append(out, d)
	}
	return out, rows.Err()
}

// RecordCIRunTelemetry appends CI job/test execution observations for flake-rate denominators.
func (s *Store) RecordCIRunTelemetry(ctx context.Context, entries []domain.CIRunTelemetry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	for _, ent := range entries {
		if strings.TrimSpace(ent.RepoFullName) == "" || strings.TrimSpace(ent.JobName) == "" {
			continue
		}
		obs := ent.ObservedAt
		if obs.IsZero() {
			obs = now
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO ci_run_telemetry (repo_full_name, job_name, test_name, head_sha, run_id, outcome, observed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			strings.TrimSpace(ent.RepoFullName),
			strings.TrimSpace(ent.JobName),
			strings.TrimSpace(ent.TestName),
			strings.TrimSpace(ent.HeadSHA),
			strconv.FormatInt(ent.RunID, 10),
			strings.ToLower(strings.TrimSpace(ent.Outcome)),
			formatTime(obs),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListCIRunTelemetrySinceScoped retrieves CI job/test telemetry records scoped by window, repo, and allowedRepos.
func (s *Store) ListCIRunTelemetrySinceScoped(ctx context.Context, since *time.Time, repoFilter string, allowedRepos []string) ([]domain.CIRunTelemetry, error) {
	sinceStr := ""
	if since != nil && !since.IsZero() {
		sinceStr = formatTime(*since)
	}
	repoParam := strings.TrimSpace(repoFilter)
	scopeParam := encodeAllowedReposSQLParam(allowedRepos)
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, repo_full_name, job_name, test_name, head_sha, run_id, outcome, observed_at
		FROM ci_run_telemetry
		WHERE (? = '' OR observed_at >= ?)
		  AND (? = '' OR lower(repo_full_name) = lower(?))
		  AND `+allowedRepoFullNameSQL+`
		ORDER BY observed_at DESC
		LIMIT 20000`,
		sinceStr, sinceStr, repoParam, repoParam, scopeParam, scopeParam,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.CIRunTelemetry, 0)
	for rows.Next() {
		var t domain.CIRunTelemetry
		var runIDStr, obs string
		if err := rows.Scan(&t.ID, &t.RepoFullName, &t.JobName, &t.TestName, &t.HeadSHA, &runIDStr, &t.Outcome, &obs); err != nil {
			return nil, err
		}
		t.RunID, _ = strconv.ParseInt(strings.TrimSpace(runIDStr), 10, 64)
		t.ObservedAt = parseTime(obs)
		out = append(out, t)
	}
	return out, rows.Err()
}

// PruneCIRunTelemetry deletes CI telemetry records older than before.
func (s *Store) PruneCIRunTelemetry(ctx context.Context, before time.Time) error {
	_, err := s.writeDB.ExecContext(ctx, `DELETE FROM ci_run_telemetry WHERE observed_at < ?`, formatTime(before))
	return err
}
