package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
)

const queueBatchCols = `
	id, repo_full_name, base_branch, lane, base_sha, parent_batch_id, train_position,
	initial_train_position, candidate_kind, bisect_parent_id, bisect_side, bisect_depth,
	batch_branch, batch_pr_number, batch_pr_url, batch_head_sha, state, member_prs_json,
	member_commits_json, last_error, last_error_key, last_error_params_json, last_ci_summary,
	last_ci_summary_key, last_ci_summary_params, last_ci_url, ci_observation_json,
	created_at, state_entered_at, updated_at, completed_at`

func scanQueueBatch(scanner interface{ Scan(...any) error }) (domain.QueueBatch, error) {
	var b domain.QueueBatch
	var kindStr, stateStr, membersRaw, commitsRaw, errParamsRaw, ciParamsRaw, ciObsRaw string
	var created, entered, updated, completed string
	err := scanner.Scan(
		&b.ID, &b.RepoFullName, &b.BaseBranch, &b.Lane, &b.BaseSHA, &b.ParentBatchID, &b.TrainPosition,
		&b.InitialTrainPosition, &kindStr, &b.BisectParentID, &b.BisectSide, &b.BisectDepth,
		&b.BatchBranch, &b.BatchPRNumber, &b.BatchPRURL, &b.BatchHeadSHA, &stateStr, &membersRaw,
		&commitsRaw, &b.LastError, &b.LastErrorKey, &errParamsRaw, &b.LastCISummary,
		&b.LastCISummaryKey, &ciParamsRaw, &b.LastCIURL, &ciObsRaw,
		&created, &entered, &updated, &completed,
	)
	if err != nil {
		return domain.QueueBatch{}, err
	}
	b.CandidateKind = domain.CandidateKind(kindStr)
	b.State = domain.BatchState(stateStr)
	b.MemberPRs = unmarshalIntSlice(membersRaw)
	if strings.TrimSpace(commitsRaw) != "" && strings.TrimSpace(commitsRaw) != "{}" {
		_ = json.Unmarshal([]byte(commitsRaw), &b.MemberCommits)
	}
	b.LastErrorParams = unmarshalStringMap(errParamsRaw)
	b.LastCISummaryParams = unmarshalStringMap(ciParamsRaw)
	if strings.TrimSpace(ciObsRaw) != "" {
		_ = json.Unmarshal([]byte(ciObsRaw), &b.CIObservation)
	}
	b.CreatedAt = parseTime(created)
	b.StateEnteredAt = parseTime(entered)
	b.UpdatedAt = parseTime(updated)
	b.CompletedAt = parseOptionalTime(completed)
	return b, nil
}

func (s *Store) getBatchByID(ctx context.Context, id string) (*domain.QueueBatch, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+queueBatchCols+` FROM queue_batches WHERE id = $1`, id)
	b, err := scanQueueBatch(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// CreateBatch inserts a new speculative queue batch.
func (s *Store) CreateBatch(ctx context.Context, batch domain.QueueBatch) (domain.QueueBatch, error) {
	now := time.Now().UTC()
	if strings.TrimSpace(batch.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return domain.QueueBatch{}, err
		}
		batch.ID = id
	}
	if batch.CreatedAt.IsZero() {
		batch.CreatedAt = now
	}
	if batch.StateEnteredAt.IsZero() {
		batch.StateEnteredAt = now
	}
	if batch.UpdatedAt.IsZero() {
		batch.UpdatedAt = now
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO queue_batches (`+queueBatchCols+`) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,
			$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31
		)`,
		batch.ID, batch.RepoFullName, batch.BaseBranch, batch.Lane, batch.BaseSHA, batch.ParentBatchID, batch.TrainPosition,
		batch.InitialTrainPosition, string(batch.CandidateKind), batch.BisectParentID, batch.BisectSide, batch.BisectDepth,
		batch.BatchBranch, batch.BatchPRNumber, batch.BatchPRURL, batch.BatchHeadSHA, string(batch.State), marshalJSONString(batch.MemberPRs, "[]"),
		marshalJSONString(batch.MemberCommits, "{}"), batch.LastError, batch.LastErrorKey, marshalJSONString(batch.LastErrorParams, "{}"), batch.LastCISummary,
		batch.LastCISummaryKey, marshalJSONString(batch.LastCISummaryParams, "{}"), batch.LastCIURL, marshalJSONString(batch.CIObservation, ""),
		formatTime(batch.CreatedAt), formatTime(batch.StateEnteredAt), formatTime(batch.UpdatedAt), formatOptionalTime(batch.CompletedAt),
	)
	return batch, err
}

// UpdateBatch updates an existing speculative batch row.
func (s *Store) UpdateBatch(ctx context.Context, batch domain.QueueBatch) error {
	return updateBatchExecPG(ctx, s.db, batch)
}

func updateBatchExecPG(ctx context.Context, exec pgExecer, batch domain.QueueBatch) error {
	if batch.UpdatedAt.IsZero() {
		batch.UpdatedAt = time.Now().UTC()
	}
	_, err := exec.ExecContext(ctx, `
		UPDATE queue_batches SET
			lane=$1, base_sha=$2, parent_batch_id=$3, train_position=$4, initial_train_position=$5,
			candidate_kind=$6, bisect_parent_id=$7, bisect_side=$8, bisect_depth=$9,
			batch_branch=$10, batch_pr_number=$11, batch_pr_url=$12, batch_head_sha=$13,
			state=$14, member_prs_json=$15, member_commits_json=$16, last_error=$17,
			last_error_key=$18, last_error_params_json=$19, last_ci_summary=$20,
			last_ci_summary_key=$21, last_ci_summary_params=$22, last_ci_url=$23,
			ci_observation_json=$24, state_entered_at=$25, updated_at=$26, completed_at=$27
		WHERE id=$28`,
		batch.Lane, batch.BaseSHA, batch.ParentBatchID, batch.TrainPosition, batch.InitialTrainPosition,
		string(batch.CandidateKind), batch.BisectParentID, batch.BisectSide, batch.BisectDepth,
		batch.BatchBranch, batch.BatchPRNumber, batch.BatchPRURL, batch.BatchHeadSHA,
		string(batch.State), marshalJSONString(batch.MemberPRs, "[]"), marshalJSONString(batch.MemberCommits, "{}"), batch.LastError,
		batch.LastErrorKey, marshalJSONString(batch.LastErrorParams, "{}"), batch.LastCISummary,
		batch.LastCISummaryKey, marshalJSONString(batch.LastCISummaryParams, "{}"), batch.LastCIURL,
		marshalJSONString(batch.CIObservation, ""), formatTime(batch.StateEnteredAt), formatTime(batch.UpdatedAt), formatOptionalTime(batch.CompletedAt), batch.ID,
	)
	return err
}

// CommitBatchAndItems atomically persists batch and member queue items in a single PostgreSQL transaction.
func (s *Store) CommitBatchAndItems(ctx context.Context, batch domain.QueueBatch, items []domain.QueueItem) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, it := range items {
		if err := updateQueueItemExecPG(ctx, tx, it); err != nil {
			return err
		}
	}
	if err := updateBatchExecPG(ctx, tx, batch); err != nil {
		return err
	}
	return tx.Commit()
}

// GetActiveBatch fetches the latest active batch for (repoFullName, baseBranch).
func (s *Store) GetActiveBatch(ctx context.Context, repoFullName, baseBranch string) (*domain.QueueBatch, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+queueBatchCols+` FROM queue_batches
		WHERE lower(repo_full_name)=lower($1) AND base_branch=$2 AND state IN ('BUILDING','WAITING_CI','MERGING')
		ORDER BY created_at DESC LIMIT 1`, repoFullName, baseBranch)
	b, err := scanQueueBatch(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// ListActiveBatches returns all active batches.
func (s *Store) ListActiveBatches(ctx context.Context) ([]domain.QueueBatch, error) {
	return s.ListActiveBatchesScoped(ctx, nil)
}

// ListActiveBatchesScoped returns active batches filtered by allowedRepos.
func (s *Store) ListActiveBatchesScoped(ctx context.Context, allowedRepos []string) ([]domain.QueueBatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+queueBatchCols+` FROM queue_batches WHERE state IN ('BUILDING','WAITING_CI','MERGING') ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.QueueBatch, 0)
	for rows.Next() {
		b, err := scanQueueBatch(rows)
		if err != nil {
			return nil, err
		}
		if repoAllowed(b.RepoFullName, allowedRepos) {
			out = append(out, b)
		}
	}
	return out, rows.Err()
}

// ListActiveBatchesByRepo returns active batches for repoFullName.
func (s *Store) ListActiveBatchesByRepo(ctx context.Context, repoFullName string) ([]domain.QueueBatch, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+queueBatchCols+` FROM queue_batches WHERE lower(repo_full_name)=lower($1) AND state IN ('BUILDING','WAITING_CI','MERGING') ORDER BY created_at ASC`, repoFullName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.QueueBatch, 0)
	for rows.Next() {
		b, err := scanQueueBatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ListBatchesSince lists batches created since timestamp.
func (s *Store) ListBatchesSince(ctx context.Context, since *time.Time, repoFullName string) ([]domain.QueueBatch, error) {
	return s.ListBatchesSinceScoped(ctx, since, repoFullName, nil)
}

// ListBatchesSinceScoped lists batches created since timestamp filtered by repo and allowedRepos.
func (s *Store) ListBatchesSinceScoped(ctx context.Context, since *time.Time, repoFullName string, allowedRepos []string) ([]domain.QueueBatch, error) {
	sinceStr := formatOptionalTimePtr(since)
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+queueBatchCols+` FROM queue_batches
		WHERE ($1 = '' OR created_at >= $2)
		  AND ($3 = '' OR lower(repo_full_name) = lower($4))
		ORDER BY created_at DESC`, sinceStr, sinceStr, repoFullName, repoFullName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.QueueBatch, 0)
	for rows.Next() {
		b, err := scanQueueBatch(rows)
		if err != nil {
			return nil, err
		}
		if repoAllowed(b.RepoFullName, allowedRepos) {
			out = append(out, b)
		}
	}
	return out, rows.Err()
}

// UpsertKnownRepo inserts or updates a discovered repository cache record.
func (s *Store) UpsertKnownRepo(ctx context.Context, repo domain.KnownRepo) error {
	_, err := s.UpsertKnownRepoTrackingChange(ctx, repo)
	return err
}

// UpsertKnownRepoTrackingChange upserts a known repository and reports whether metadata changed.
func (s *Store) UpsertKnownRepoTrackingChange(ctx context.Context, repo domain.KnownRepo) (bool, error) {
	if repo.LastSeenAt.IsZero() {
		repo.LastSeenAt = time.Now().UTC()
	}
	var oldBranch, oldStyle, oldURL string
	err := s.db.QueryRowContext(ctx, `SELECT default_branch, default_merge_style, html_url FROM known_repos WHERE full_name = $1`, repo.FullName).Scan(&oldBranch, &oldStyle, &oldURL)
	changed := errors.Is(err, sql.ErrNoRows) || oldBranch != repo.DefaultBranch || oldStyle != repo.DefaultMergeStyle || oldURL != repo.HTMLURL
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO known_repos (full_name, default_branch, default_merge_style, html_url, last_seen_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (full_name) DO UPDATE SET
			default_branch = EXCLUDED.default_branch,
			default_merge_style = EXCLUDED.default_merge_style,
			html_url = EXCLUDED.html_url,
			last_seen_at = EXCLUDED.last_seen_at`,
		repo.FullName, repo.DefaultBranch, repo.DefaultMergeStyle, repo.HTMLURL, formatTime(repo.LastSeenAt))
	return changed, err
}

// ListKnownRepos returns all known repositories.
func (s *Store) ListKnownRepos(ctx context.Context) ([]domain.KnownRepo, error) {
	return s.ListKnownReposScoped(ctx, nil)
}

// ListKnownReposScoped returns known repositories matching allowedRepos.
func (s *Store) ListKnownReposScoped(ctx context.Context, allowedRepos []string) ([]domain.KnownRepo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT full_name, default_branch, default_merge_style, html_url, last_seen_at FROM known_repos ORDER BY full_name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.KnownRepo, 0)
	for rows.Next() {
		var r domain.KnownRepo
		var lastSeen string
		if err := rows.Scan(&r.FullName, &r.DefaultBranch, &r.DefaultMergeStyle, &r.HTMLURL, &lastSeen); err != nil {
			return nil, err
		}
		if !repoAllowed(r.FullName, allowedRepos) {
			continue
		}
		r.LastSeenAt = parseTime(lastSeen)
		out = append(out, r)
	}
	return out, rows.Err()
}

// AppendWebhookDelivery records one webhook delivery telemetry row.
func (s *Store) AppendWebhookDelivery(ctx context.Context, d domain.WebhookDelivery) error {
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO webhook_deliveries (delivery_id, event, event_type, action, repo_full_name, outcome, http_status, duration_ms, message, payload_json, replayed_at, replayed_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		d.DeliveryID, d.Event, d.EventType, d.Action, d.RepoFullName, d.Outcome, d.HTTPStatus, d.DurationMS, d.Message, d.PayloadJSON,
		formatOptionalTimePtr(d.ReplayedAt), d.ReplayedBy, formatTime(d.CreatedAt))
	return err
}

// GetWebhookStats aggregates webhook delivery statistics since timestamp.
func (s *Store) GetWebhookStats(ctx context.Context, since time.Time) (domain.WebhookStats, error) {
	return s.GetWebhookStatsScoped(ctx, since, nil)
}

// GetWebhookStatsScoped aggregates webhook delivery statistics scoped to allowedRepos.
func (s *Store) GetWebhookStatsScoped(ctx context.Context, since time.Time, allowedRepos []string) (domain.WebhookStats, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT event, repo_full_name, outcome, created_at
		FROM webhook_deliveries
		WHERE created_at >= $1
		ORDER BY created_at DESC`, formatTime(since))
	if err != nil {
		return domain.WebhookStats{}, err
	}
	defer func() { _ = rows.Close() }()
	var stats domain.WebhookStats
	for rows.Next() {
		var ev, repo, outcome, createdStr string
		if err := rows.Scan(&ev, &repo, &outcome, &createdStr); err != nil {
			return domain.WebhookStats{}, err
		}
		if len(allowedRepos) > 0 && !repoAllowed(repo, allowedRepos) {
			continue
		}
		stats.Received++
		switch outcome {
		case "accepted":
			stats.Accepted++
		case "ignored":
			stats.Ignored++
		case "invalid_signature":
			stats.InvalidSig++
		default:
			stats.Failed++
		}
		if stats.LastReceivedAt == nil {
			t := parseTime(createdStr)
			stats.LastReceivedAt = &t
			stats.LastEvent = ev
			stats.LastRepo = repo
			stats.LastOutcome = outcome
		}
	}
	return stats, rows.Err()
}

// LatestAcceptedWebhookDelivery fetches the most recent accepted delivery for repoFullName.
func (s *Store) LatestAcceptedWebhookDelivery(ctx context.Context, repoFullName string) (*domain.WebhookDelivery, error) {
	var d domain.WebhookDelivery
	var repAt, createdStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, delivery_id, event, event_type, action, repo_full_name, outcome, http_status, duration_ms, message, payload_json, replayed_at, replayed_by, created_at
		FROM webhook_deliveries
		WHERE lower(repo_full_name) = lower($1) AND outcome = 'accepted'
		ORDER BY created_at DESC LIMIT 1`, repoFullName).Scan(
		&d.ID, &d.DeliveryID, &d.Event, &d.EventType, &d.Action, &d.RepoFullName, &d.Outcome,
		&d.HTTPStatus, &d.DurationMS, &d.Message, &d.PayloadJSON, &repAt, &d.ReplayedBy, &createdStr,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.ReplayedAt = parseOptionalTimePtr(repAt)
	d.CreatedAt = parseTime(createdStr)
	return &d, nil
}

// CountWebhookDeliveriesByOutcome counts webhook deliveries grouped by outcome.
func (s *Store) CountWebhookDeliveriesByOutcome(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT outcome, COUNT(1) FROM webhook_deliveries GROUP BY outcome`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]int)
	for rows.Next() {
		var outcome string
		var cnt int
		if err := rows.Scan(&outcome, &cnt); err != nil {
			return nil, err
		}
		out[outcome] = cnt
	}
	return out, rows.Err()
}

// PruneWebhookDeliveries deletes webhook deliveries older than before and scrubs
// payload_json on accepted/ignored rows older than 24h while preserving dedup metadata and DLQ payloads.
func (s *Store) PruneWebhookDeliveries(ctx context.Context, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM webhook_deliveries WHERE created_at < $1`, formatTime(before)); err != nil {
		return err
	}
	scrubCutoff := time.Now().UTC().Add(-24 * time.Hour)
	_, err := s.db.ExecContext(ctx, `
		UPDATE webhook_deliveries
		SET payload_json = ''
		WHERE outcome IN ('accepted', 'ignored')
		  AND payload_json != ''
		  AND created_at < $1`, formatTime(scrubCutoff))
	return err
}
