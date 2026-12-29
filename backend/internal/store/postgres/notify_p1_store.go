package postgres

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

func scanNotificationChannel(scanner interface{ Scan(...any) error }) (domain.NotificationChannel, error) {
	var ch domain.NotificationChannel
	var kindStr, cfgRaw, eventsRaw, patternsRaw, created, updated string
	err := scanner.Scan(&ch.ID, &ch.Name, &kindStr, &ch.Enabled, &ch.TargetURL, &ch.Secret, &cfgRaw, &eventsRaw, &patternsRaw, &created, &updated)
	if err != nil {
		return domain.NotificationChannel{}, err
	}
	ch.Kind = domain.NotificationChannelKind(kindStr)
	ch.HasSecret = strings.TrimSpace(ch.Secret) != ""
	ch.Config = map[string]any{}
	_ = json.Unmarshal([]byte(cfgRaw), &ch.Config)
	ch.Events = unmarshalStringSlice(eventsRaw)
	ch.RepoPatterns = unmarshalStringSlice(patternsRaw)
	ch.CreatedAt = parseTime(created)
	ch.UpdatedAt = parseTime(updated)
	return ch, nil
}

// ListNotificationChannels returns all notification channels ordered by name.
func (s *Store) ListNotificationChannels(ctx context.Context) ([]domain.NotificationChannel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, enabled, target_url, secret, config_json, events_json, repo_patterns_json, created_at, updated_at FROM notification_channels ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.NotificationChannel, 0)
	for rows.Next() {
		ch, err := scanNotificationChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.decryptNotificationChannelSecrets(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetNotificationChannel fetches one notification channel by ID.
func (s *Store) GetNotificationChannel(ctx context.Context, id string) (*domain.NotificationChannel, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, name, kind, enabled, target_url, secret, config_json, events_json, repo_patterns_json, created_at, updated_at FROM notification_channels WHERE id = $1`, id)
	ch, err := scanNotificationChannel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.decryptNotificationChannelSecret(ctx, &ch); err != nil {
		return nil, err
	}
	return &ch, nil
}

// CreateNotificationChannel validates and creates a notification channel.
func (s *Store) CreateNotificationChannel(ctx context.Context, ch domain.NotificationChannel) (domain.NotificationChannel, error) {
	norm := ch.Normalized()
	if err := domain.ValidateNotificationChannel(norm); err != nil {
		return domain.NotificationChannel{}, err
	}
	now := time.Now().UTC()
	if norm.ID == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.NotificationChannel{}, err
		}
		norm.ID = id
	}
	storedSecret, err := s.encryptNotificationSecret(ctx, norm.Secret)
	if err != nil {
		return domain.NotificationChannel{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.NotificationChannel{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM notification_channels WHERE lower(name) = lower($1)`, norm.Name).Scan(&exists); err != nil {
		return domain.NotificationChannel{}, err
	}
	if exists > 0 {
		return domain.NotificationChannel{}, domain.ErrNotificationChannelAlreadyExists
	}

	norm.CreatedAt = now
	norm.UpdatedAt = now
	norm.HasSecret = norm.Secret != ""
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO notification_channels (id, name, kind, enabled, target_url, secret, config_json, events_json, repo_patterns_json, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		norm.ID, norm.Name, string(norm.Kind), norm.Enabled, norm.TargetURL, storedSecret,
		marshalJSONString(norm.Config, "{}"), marshalJSONString(norm.Events, "[]"), marshalJSONString(norm.RepoPatterns, "[]"),
		formatTime(norm.CreatedAt), formatTime(norm.UpdatedAt)); err != nil {
		return domain.NotificationChannel{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.NotificationChannel{}, err
	}
	return norm, nil
}

// UpdateNotificationChannel validates and updates an existing notification channel.
func (s *Store) UpdateNotificationChannel(ctx context.Context, ch domain.NotificationChannel) (domain.NotificationChannel, error) {
	norm := ch.Normalized()
	if norm.ID == "" {
		return domain.NotificationChannel{}, domain.ErrNotFound
	}
	if err := domain.ValidateNotificationChannel(norm); err != nil {
		return domain.NotificationChannel{}, err
	}
	storedSecret, err := s.encryptNotificationSecret(ctx, norm.Secret)
	if err != nil {
		return domain.NotificationChannel{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.NotificationChannel{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var createdAtStr string
	err = tx.QueryRowContext(ctx, `SELECT created_at FROM notification_channels WHERE id = $1`, norm.ID).Scan(&createdAtStr)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NotificationChannel{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.NotificationChannel{}, err
	}

	var dup int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM notification_channels WHERE lower(name) = lower($1) AND id != $2`, norm.Name, norm.ID).Scan(&dup); err != nil {
		return domain.NotificationChannel{}, err
	}
	if dup > 0 {
		return domain.NotificationChannel{}, domain.ErrNotificationChannelAlreadyExists
	}

	norm.CreatedAt = parseTime(createdAtStr)
	norm.UpdatedAt = time.Now().UTC()
	norm.HasSecret = norm.Secret != ""
	if _, err := tx.ExecContext(ctx, `
		UPDATE notification_channels
		SET name=$1, kind=$2, enabled=$3, target_url=$4, secret=$5, config_json=$6, events_json=$7, repo_patterns_json=$8, updated_at=$9
		WHERE id=$10`,
		norm.Name, string(norm.Kind), norm.Enabled, norm.TargetURL, storedSecret,
		marshalJSONString(norm.Config, "{}"), marshalJSONString(norm.Events, "[]"), marshalJSONString(norm.RepoPatterns, "[]"),
		formatTime(norm.UpdatedAt), norm.ID); err != nil {
		return domain.NotificationChannel{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.NotificationChannel{}, err
	}
	return norm, nil
}

// DeleteNotificationChannel removes a notification channel by ID.
func (s *Store) DeleteNotificationChannel(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// AppendNotificationDelivery inserts one outbound notification delivery telemetry row.
func (s *Store) AppendNotificationDelivery(ctx context.Context, d domain.NotificationDelivery) error {
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO notification_deliveries (channel_id, channel_name, channel_kind, event, repo_full_name, status, http_status, attempts, error_message, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		d.ChannelID, d.ChannelName, string(d.ChannelKind), d.Event, d.RepoFullName, string(d.Status),
		d.HTTPStatus, d.Attempts, d.ErrorMessage, formatTime(d.CreatedAt))
	return err
}

const notifyDeliveriesWhereSQL = `
	WHERE ($1 = '' OR channel_id = $1)
	  AND ($2 = '' OR lower(event) = lower($2))
	  AND ($3 = '' OR lower(status) = lower($3))
	  AND ($4 = '' OR ($5 AND lower(repo_full_name) = lower($4)) OR (NOT $5 AND strpos(lower(repo_full_name), lower($4)) > 0))
	  AND ($6 = '' OR created_at >= $6)
	  AND ($7 = '' OR created_at <= $7)`

// ListNotificationDeliveries returns filtered, paginated outbound delivery records using SQL COUNT(1) and LIMIT/OFFSET.
func (s *Store) ListNotificationDeliveries(ctx context.Context, filter domain.NotificationDeliveryFilter) ([]domain.NotificationDelivery, int, error) {
	chID := strings.TrimSpace(filter.ChannelID)
	ev := strings.ToLower(strings.TrimSpace(filter.Event))
	st := strings.ToLower(strings.TrimSpace(filter.Status))
	repo := strings.TrimSpace(filter.RepoFullName)
	repoExact := strings.Contains(repo, "/")
	sinceStr := formatOptionalTimePtr(filter.Since)
	untilStr := formatOptionalTimePtr(filter.Until)

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM notification_deliveries `+notifyDeliveriesWhereSQL,
		chID, ev, st, repo, repoExact, sinceStr, untilStr,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := normalizePageLimit(filter.Limit, 50, 200, false)
	offset := max(filter.Offset, 0)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, channel_id, channel_name, channel_kind, event, repo_full_name, status, http_status, attempts, error_message, created_at
		FROM notification_deliveries `+notifyDeliveriesWhereSQL+`
		ORDER BY created_at DESC, id DESC
		LIMIT $8 OFFSET $9`,
		chID, ev, st, repo, repoExact, sinceStr, untilStr, limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.NotificationDelivery, 0)
	for rows.Next() {
		var d domain.NotificationDelivery
		var kindStr, statusStr, createdStr string
		if err := rows.Scan(&d.ID, &d.ChannelID, &d.ChannelName, &kindStr, &d.Event, &d.RepoFullName, &statusStr, &d.HTTPStatus, &d.Attempts, &d.ErrorMessage, &createdStr); err != nil {
			return nil, 0, err
		}
		d.ChannelKind = domain.NotificationChannelKind(kindStr)
		d.Status = domain.NotificationDeliveryStatus(statusStr)
		d.CreatedAt = parseTime(createdStr)
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// PruneNotificationDeliveries deletes notification deliveries older than before.
func (s *Store) PruneNotificationDeliveries(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM notification_deliveries WHERE created_at < $1`, formatTime(before))
	return err
}

// UpsertForgeInstallation records or updates external Forge App installation metadata.
func (s *Store) UpsertForgeInstallation(ctx context.Context, inst domain.ForgeInstallation) error {
	if inst.UpdatedAt.IsZero() {
		inst.UpdatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO forge_installations (provider, installation_id, app_id, account_login, token_expires_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (provider, installation_id) DO UPDATE SET
			app_id = EXCLUDED.app_id,
			account_login = EXCLUDED.account_login,
			token_expires_at = EXCLUDED.token_expires_at,
			updated_at = EXCLUDED.updated_at`,
		strings.ToLower(strings.TrimSpace(inst.Provider)), inst.InstallationID, strconv.FormatInt(inst.AppID, 10),
		strings.TrimSpace(inst.AccountLogin), formatOptionalTime(inst.TokenExpiresAt), formatTime(inst.UpdatedAt))
	return err
}

// GetForgeInstallation fetches Forge App installation metadata.
func (s *Store) GetForgeInstallation(ctx context.Context, provider string, installationID int64) (*domain.ForgeInstallation, error) {
	var inst domain.ForgeInstallation
	var appIDStr, expStr, updStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT provider, installation_id, app_id, account_login, token_expires_at, updated_at
		FROM forge_installations WHERE lower(provider)=lower($1) AND installation_id=$2`, provider, installationID).
		Scan(&inst.Provider, &inst.InstallationID, &appIDStr, &inst.AccountLogin, &expStr, &updStr)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	inst.AppID, _ = strconv.ParseInt(strings.TrimSpace(appIDStr), 10, 64)
	inst.TokenExpiresAt = parseOptionalTime(expStr)
	inst.UpdatedAt = parseTime(updStr)
	return &inst, nil
}

// UpsertPRStack inserts or updates an active stacked PR group.
func (s *Store) UpsertPRStack(ctx context.Context, stack domain.PRStack) (domain.PRStack, error) {
	now := time.Now().UTC()
	if strings.TrimSpace(stack.State) == "" {
		stack.State = "ACTIVE"
	}
	if stack.CreatedAt.IsZero() {
		stack.CreatedAt = now
	}
	stack.UpdatedAt = now
	var existingID string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM pr_stacks WHERE lower(repo_full_name)=lower($1) AND tip_pr_number=$2 AND state='ACTIVE'`, stack.RepoFullName, stack.TipPRNumber).Scan(&existingID)
	if err == nil && existingID != "" {
		stack.ID = existingID
		_, err = s.db.ExecContext(ctx, `UPDATE pr_stacks SET root_base_branch=$1, member_prs_json=$2, state=$3, updated_at=$4 WHERE id=$5`,
			stack.RootBaseBranch, marshalJSONString(stack.MemberPRs, "[]"), stack.State, formatTime(stack.UpdatedAt), stack.ID)
		return stack, err
	}
	if strings.TrimSpace(stack.ID) == "" {
		id, idErr := businessid.New()
		if idErr != nil {
			return domain.PRStack{}, idErr
		}
		stack.ID = id
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO pr_stacks (id, repo_full_name, root_base_branch, tip_pr_number, member_prs_json, state, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		stack.ID, stack.RepoFullName, stack.RootBaseBranch, stack.TipPRNumber,
		marshalJSONString(stack.MemberPRs, "[]"), stack.State, formatTime(stack.CreatedAt), formatTime(stack.UpdatedAt))
	return stack, err
}

// ListPRStacksByRepo returns active PR stacks for repoFullName.
func (s *Store) ListPRStacksByRepo(ctx context.Context, repoFullName string) ([]domain.PRStack, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, repo_full_name, root_base_branch, tip_pr_number, member_prs_json, state, created_at, updated_at FROM pr_stacks WHERE lower(repo_full_name)=lower($1) AND state='ACTIVE' ORDER BY tip_pr_number ASC`, repoFullName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.PRStack, 0)
	for rows.Next() {
		var st domain.PRStack
		var membersRaw, createdStr, updatedStr string
		if err := rows.Scan(&st.ID, &st.RepoFullName, &st.RootBaseBranch, &st.TipPRNumber, &membersRaw, &st.State, &createdStr, &updatedStr); err != nil {
			return nil, err
		}
		st.MemberPRs = unmarshalIntSlice(membersRaw)
		st.CreatedAt = parseTime(createdStr)
		st.UpdatedAt = parseTime(updatedStr)
		out = append(out, st)
	}
	return out, rows.Err()
}

// DeletePRStack deletes active stacks for (repoFullName, tipPR).
func (s *Store) DeletePRStack(ctx context.Context, repoFullName string, tipPR int) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pr_stacks WHERE lower(repo_full_name)=lower($1) AND tip_pr_number=$2`, repoFullName, tipPR)
	return err
}

// ReplaceCrossRepoDependencies atomically replaces cross-repo dependency edges for (repoFullName, prNumber).
func (s *Store) ReplaceCrossRepoDependencies(ctx context.Context, repoFullName string, prNumber int, deps []domain.CrossRepoDependency) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM cross_repo_dependencies WHERE lower(repo_full_name)=lower($1) AND pr_number=$2`, repoFullName, prNumber); err != nil {
		return err
	}
	nowStr := formatTime(time.Now().UTC())
	for _, d := range deps {
		if strings.TrimSpace(d.TargetRepoFullName) == "" || d.TargetPRNumber <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO cross_repo_dependencies (repo_full_name, pr_number, target_repo_full_name, target_pr_number, created_at)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
			repoFullName, prNumber, strings.TrimSpace(d.TargetRepoFullName), d.TargetPRNumber, nowStr); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListCrossRepoDependencies returns cross-repo dependencies declared by PRs in repoFullName.
func (s *Store) ListCrossRepoDependencies(ctx context.Context, repoFullName string) ([]domain.CrossRepoDependency, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT repo_full_name, pr_number, target_repo_full_name, target_pr_number, created_at FROM cross_repo_dependencies WHERE lower(repo_full_name)=lower($1) ORDER BY pr_number ASC`, repoFullName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanCrossRepoDeps(rows)
}

// ListAllCrossRepoDependencies returns all persisted cross-repo Depends-On edges.
func (s *Store) ListAllCrossRepoDependencies(ctx context.Context) ([]domain.CrossRepoDependency, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT repo_full_name, pr_number, target_repo_full_name, target_pr_number, created_at FROM cross_repo_dependencies ORDER BY repo_full_name ASC, pr_number ASC`)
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
		var createdStr string
		if err := rows.Scan(&d.RepoFullName, &d.PRNumber, &d.TargetRepoFullName, &d.TargetPRNumber, &createdStr); err != nil {
			return nil, err
		}
		d.CreatedAt = parseTime(createdStr)
		out = append(out, d)
	}
	return out, rows.Err()
}

// RecordCIRunTelemetry appends CI job execution telemetry entries.
func (s *Store) RecordCIRunTelemetry(ctx context.Context, entries []domain.CIRunTelemetry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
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
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			strings.TrimSpace(ent.RepoFullName), strings.TrimSpace(ent.JobName), strings.TrimSpace(ent.TestName),
			strings.TrimSpace(ent.HeadSHA), strconv.FormatInt(ent.RunID, 10), strings.ToLower(strings.TrimSpace(ent.Outcome)), formatTime(obs)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListCIRunTelemetrySinceScoped lists CI run telemetry scoped by window, repo, and allowedRepos in SQL before LIMIT.
func (s *Store) ListCIRunTelemetrySinceScoped(ctx context.Context, since *time.Time, repoFilter string, allowedRepos []string) ([]domain.CIRunTelemetry, error) {
	sinceStr := formatOptionalTimePtr(since)
	repo := strings.TrimSpace(repoFilter)
	unrestricted, scopeJSON := encodeAllowedReposPGParam(allowedRepos)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, repo_full_name, job_name, test_name, head_sha, run_id, outcome, observed_at
		FROM ci_run_telemetry
		WHERE ($1 = '' OR observed_at >= $1)
		  AND ($2 = '' OR lower(repo_full_name) = lower($2))
		  AND ($3 OR EXISTS (
		        SELECT 1 FROM jsonb_array_elements_text($4::jsonb) AS pat
		        WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
		  ))
		ORDER BY observed_at DESC LIMIT 20000`, sinceStr, repo, unrestricted, scopeJSON)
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

// PruneCIRunTelemetry deletes CI telemetry older than before.
func (s *Store) PruneCIRunTelemetry(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM ci_run_telemetry WHERE observed_at < $1`, formatTime(before))
	return err
}
