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
	"github.com/GeWuYou/mergerail/internal/store"
)

const queueItemCols = `
	id, repo_full_name, pr_number, base_branch, lane, head_branch, head_sha, base_sha,
	merge_commit_sha, bot_updated_sha, merge_attempt_method, title, author, html_url, state,
	priority_weight, priority_label, depends_on_json, author_push_count,
	conflict_check_count, auto_resolve_count, branch_update_count, preemption_count, batch_id,
	force_serial, eject_category, merged_by_queue, last_error, last_error_key,
	last_error_params_json, last_ci_summary, last_ci_summary_key, last_ci_summary_params,
	last_ci_url, ci_observation_json, enqueued_at, promoted_at, ci_started_at,
	completed_at, state_entered_at, updated_at`

func scanQueueItem(scanner interface{ Scan(...any) error }) (domain.QueueItem, error) {
	var it domain.QueueItem
	var stateStr, depsRaw, ejectStr, errParamsRaw, ciParamsRaw, ciObsRaw string
	var enq, prom, ciStart, comp, entered, upd string
	err := scanner.Scan(
		&it.ID, &it.RepoFullName, &it.PRNumber, &it.BaseBranch, &it.Lane, &it.HeadBranch, &it.HeadSHA, &it.BaseSHA,
		&it.MergeCommitSHA, &it.BotUpdatedSHA, &it.MergeAttemptMethod, &it.Title, &it.Author, &it.HTMLURL, &stateStr,
		&it.PriorityWeight, &it.PriorityLabel, &depsRaw, &it.AuthorPushCount,
		&it.ConflictCheckCount, &it.AutoResolveCount, &it.BranchUpdateCount, &it.PreemptionCount, &it.BatchID,
		&it.ForceSerial, &ejectStr, &it.MergedByQueue, &it.LastError, &it.LastErrorKey,
		&errParamsRaw, &it.LastCISummary, &it.LastCISummaryKey, &ciParamsRaw,
		&it.LastCIURL, &ciObsRaw, &enq, &prom, &ciStart, &comp, &entered, &upd,
	)
	if err != nil {
		return domain.QueueItem{}, err
	}
	it.State = domain.QueueState(stateStr)
	it.EjectCategory = domain.EjectCategory(ejectStr)
	it.DependsOn = unmarshalIntSlice(depsRaw)
	it.LastErrorParams = unmarshalStringMap(errParamsRaw)
	it.LastCISummaryParams = unmarshalStringMap(ciParamsRaw)
	if strings.TrimSpace(ciObsRaw) != "" {
		_ = json.Unmarshal([]byte(ciObsRaw), &it.CIObservation)
	}
	it.EnqueuedAt = parseTime(enq)
	it.PromotedAt = parseOptionalTime(prom)
	it.CIStartedAt = parseOptionalTime(ciStart)
	it.CompletedAt = parseOptionalTime(comp)
	it.StateEnteredAt = parseTime(entered)
	it.UpdatedAt = parseTime(upd)
	return it, nil
}

// ListOpenQueueItems returns all non-terminal queue items.
func (s *Store) ListOpenQueueItems(ctx context.Context) ([]domain.QueueItem, error) {
	return s.ListOpenQueueItemsScoped(ctx, nil)
}

// ListOpenQueueItemsScoped returns non-terminal queue items scoped to allowedRepos in SQL.
func (s *Store) ListOpenQueueItemsScoped(ctx context.Context, allowedRepos []string) ([]domain.QueueItem, error) {
	unrestricted, scopeJSON := encodeAllowedReposPGParam(allowedRepos)
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+queueItemCols+`
		FROM queue_items
		WHERE state NOT IN ('MERGED','EJECTED','REMOVED')
		  AND ($1 OR EXISTS (
		        SELECT 1 FROM jsonb_array_elements_text($2::jsonb) AS pat
		        WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
		  ))
		ORDER BY priority_weight ASC, enqueued_at ASC, pr_number ASC`, unrestricted, scopeJSON)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.QueueItem, 0)
	for rows.Next() {
		it, err := scanQueueItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ListOpenQueueItemsByRepo returns non-terminal queue items for repoFullName.
func (s *Store) ListOpenQueueItemsByRepo(ctx context.Context, repoFullName string) ([]domain.QueueItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+queueItemCols+` FROM queue_items WHERE lower(repo_full_name) = lower($1) AND state NOT IN ('MERGED','EJECTED','REMOVED') ORDER BY priority_weight ASC, enqueued_at ASC, pr_number ASC`, repoFullName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.QueueItem, 0)
	for rows.Next() {
		it, err := scanQueueItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// GetOpenQueueItem returns the open queue item for (repoFullName, prNumber), or nil.
func (s *Store) GetOpenQueueItem(ctx context.Context, repoFullName string, prNumber int) (*domain.QueueItem, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+queueItemCols+` FROM queue_items WHERE lower(repo_full_name) = lower($1) AND pr_number = $2 AND state NOT IN ('MERGED','EJECTED','REMOVED') LIMIT 1`, repoFullName, prNumber)
	it, err := scanQueueItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// UpsertQueueItem inserts or updates an open queue item.
func (s *Store) UpsertQueueItem(ctx context.Context, item domain.QueueItem) (domain.QueueItem, error) {
	existing, err := s.GetOpenQueueItem(ctx, item.RepoFullName, item.PRNumber)
	if err != nil {
		return domain.QueueItem{}, err
	}
	if existing != nil {
		item.ID = existing.ID
		if item.MergeCommitSHA == "" {
			item.MergeCommitSHA = existing.MergeCommitSHA
		}
		if err := s.UpdateQueueItem(ctx, item); err != nil {
			return domain.QueueItem{}, err
		}
		return item, nil
	}
	now := time.Now().UTC()
	if strings.TrimSpace(item.ID) == "" {
		id, idErr := businessid.New()
		if idErr != nil {
			return domain.QueueItem{}, idErr
		}
		item.ID = id
	}
	if item.EnqueuedAt.IsZero() {
		item.EnqueuedAt = now
	}
	if item.StateEnteredAt.IsZero() {
		item.StateEnteredAt = now
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = now
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO queue_items (`+queueItemCols+`) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,
			$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41
		)`,
		item.ID, item.RepoFullName, item.PRNumber, item.BaseBranch, item.Lane, item.HeadBranch, item.HeadSHA, item.BaseSHA,
		item.MergeCommitSHA, item.BotUpdatedSHA, item.MergeAttemptMethod, item.Title, item.Author, item.HTMLURL, string(item.State),
		item.PriorityWeight, item.PriorityLabel, marshalJSONString(item.DependsOn, "[]"), item.AuthorPushCount,
		item.ConflictCheckCount, item.AutoResolveCount, item.BranchUpdateCount, item.PreemptionCount, item.BatchID,
		item.ForceSerial, string(item.EjectCategory), item.MergedByQueue, item.LastError, item.LastErrorKey,
		marshalJSONString(item.LastErrorParams, "{}"), item.LastCISummary, item.LastCISummaryKey, marshalJSONString(item.LastCISummaryParams, "{}"),
		item.LastCIURL, marshalJSONString(item.CIObservation, ""), formatTime(item.EnqueuedAt), formatOptionalTime(item.PromotedAt), formatOptionalTime(item.CIStartedAt),
		formatOptionalTime(item.CompletedAt), formatTime(item.StateEnteredAt), formatTime(item.UpdatedAt),
	)
	return item, err
}

type pgExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// UpdateQueueItem updates a tracked queue item by ID.
func (s *Store) UpdateQueueItem(ctx context.Context, item domain.QueueItem) error {
	return updateQueueItemExecPG(ctx, s.db, item)
}

func updateQueueItemExecPG(ctx context.Context, exec pgExecer, item domain.QueueItem) error {
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = time.Now().UTC()
	}
	_, err := exec.ExecContext(ctx, `
		UPDATE queue_items SET
			base_branch=$1, lane=$2, head_branch=$3, head_sha=$4, base_sha=$5,
			merge_commit_sha=$6, bot_updated_sha=$7, merge_attempt_method=$8, title=$9, author=$10, html_url=$11,
			state=$12, priority_weight=$13, priority_label=$14, depends_on_json=$15,
			author_push_count=$16, conflict_check_count=$17, auto_resolve_count=$18,
			branch_update_count=$19, preemption_count=$20, batch_id=$21, force_serial=$22, eject_category=$23,
			merged_by_queue=$24, last_error=$25, last_error_key=$26, last_error_params_json=$27,
			last_ci_summary=$28, last_ci_summary_key=$29, last_ci_summary_params=$30,
			last_ci_url=$31, ci_observation_json=$32, promoted_at=$33, ci_started_at=$34,
			completed_at=$35, state_entered_at=$36, updated_at=$37
		WHERE id=$38`,
		item.BaseBranch, item.Lane, item.HeadBranch, item.HeadSHA, item.BaseSHA,
		item.MergeCommitSHA, item.BotUpdatedSHA, item.MergeAttemptMethod, item.Title, item.Author, item.HTMLURL,
		string(item.State), item.PriorityWeight, item.PriorityLabel, marshalJSONString(item.DependsOn, "[]"),
		item.AuthorPushCount, item.ConflictCheckCount, item.AutoResolveCount,
		item.BranchUpdateCount, item.PreemptionCount, item.BatchID, item.ForceSerial, string(item.EjectCategory),
		item.MergedByQueue, item.LastError, item.LastErrorKey, marshalJSONString(item.LastErrorParams, "{}"),
		item.LastCISummary, item.LastCISummaryKey, marshalJSONString(item.LastCISummaryParams, "{}"),
		item.LastCIURL, marshalJSONString(item.CIObservation, ""), formatOptionalTime(item.PromotedAt), formatOptionalTime(item.CIStartedAt),
		formatOptionalTime(item.CompletedAt), formatTime(item.StateEnteredAt), formatTime(item.UpdatedAt), item.ID,
	)
	return err
}

const terminalHistoryWhereSQL = `
	WHERE state IN ('MERGED','EJECTED','REMOVED')
	  AND ($1 = '' OR lower(repo_full_name) = lower($1))
	  AND ($2 = '' OR upper(state) = upper($2))
	  AND ($3 = '' OR (state = 'EJECTED' AND lower(eject_category) = lower($3)))
	  AND ($4 OR EXISTS (
	        SELECT 1 FROM jsonb_array_elements_text($5::jsonb) AS pat
	        WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
	  ))`

// ListTerminalQueueItems returns paginated completed queue history using SQL COUNT(1),
// WHERE predicates, and LIMIT/OFFSET pushdown.
func (s *Store) ListTerminalQueueItems(ctx context.Context, filter store.HistoryFilter) ([]domain.QueueItem, int, error) {
	repo := strings.TrimSpace(filter.RepoFullName)
	state := strings.TrimSpace(filter.State)
	ejectCategory := strings.ToLower(strings.TrimSpace(filter.EjectCategory))
	unrestricted, scopeJSON := encodeAllowedReposPGParam(filter.AllowedRepos)

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM queue_items `+terminalHistoryWhereSQL,
		repo, state, ejectCategory, unrestricted, scopeJSON,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	offset := max(filter.Offset, 0)
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+queueItemCols+`
		FROM queue_items `+terminalHistoryWhereSQL+`
		ORDER BY COALESCE(NULLIF(completed_at, ''), updated_at) DESC, id DESC
		LIMIT $6 OFFSET $7`,
		repo, state, ejectCategory, unrestricted, scopeJSON, limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.QueueItem, 0)
	for rows.Next() {
		it, scanErr := scanQueueItem(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// ListCompletedItemsSince returns terminal items updated/completed since timestamp.
func (s *Store) ListCompletedItemsSince(ctx context.Context, since *time.Time, repoFullName string) ([]domain.QueueItem, error) {
	return s.ListCompletedItemsSinceScoped(ctx, since, repoFullName, nil)
}

// ListCompletedItemsSinceScoped returns terminal items since timestamp filtered by repo and allowedRepos in SQL.
func (s *Store) ListCompletedItemsSinceScoped(ctx context.Context, since *time.Time, repoFullName string, allowedRepos []string) ([]domain.QueueItem, error) {
	sinceStr := formatOptionalTimePtr(since)
	repo := strings.TrimSpace(repoFullName)
	unrestricted, scopeJSON := encodeAllowedReposPGParam(allowedRepos)
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+queueItemCols+`
		FROM queue_items
		WHERE state IN ('MERGED','EJECTED','REMOVED')
		  AND ($1 = '' OR COALESCE(NULLIF(completed_at, ''), updated_at) >= $1)
		  AND ($2 = '' OR lower(repo_full_name) = lower($2))
		  AND ($3 OR EXISTS (
		        SELECT 1 FROM jsonb_array_elements_text($4::jsonb) AS pat
		        WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
		  ))
		ORDER BY COALESCE(NULLIF(completed_at, ''), updated_at) ASC, id ASC`,
		sinceStr, repo, unrestricted, scopeJSON)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.QueueItem, 0)
	for rows.Next() {
		it, err := scanQueueItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ListCompletedDurationsSince implements store.MetricsReader for lightweight SLO histogram collection.
func (s *Store) ListCompletedDurationsSince(ctx context.Context, since *time.Time, repoFullName string) ([]store.CompletedDurationSample, error) {
	sinceStr := formatOptionalTimePtr(since)
	rows, err := s.db.QueryContext(ctx, `
		SELECT state, merged_by_queue, enqueued_at, promoted_at, ci_started_at, completed_at
		FROM queue_items
		WHERE state IN ('MERGED','EJECTED','REMOVED')
		  AND ($1 = '' OR updated_at >= $2)
		  AND ($3 = '' OR lower(repo_full_name) = lower($4))`, sinceStr, sinceStr, repoFullName, repoFullName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]store.CompletedDurationSample, 0)
	for rows.Next() {
		var stateStr, enq, prom, ci, comp string
		var mergedByQ bool
		if err := rows.Scan(&stateStr, &mergedByQ, &enq, &prom, &ci, &comp); err != nil {
			return nil, err
		}
		out = append(out, store.CompletedDurationSample{
			State:         domain.QueueState(stateStr),
			MergedByQueue: mergedByQ,
			EnqueuedAt:    parseTime(enq),
			PromotedAt:    parseOptionalTime(prom),
			CIStartedAt:   parseOptionalTime(ci),
			CompletedAt:   parseOptionalTime(comp),
		})
	}
	return out, rows.Err()
}

// CountEjectedByCategory counts terminal EJECTED items grouped by eject_category.
func (s *Store) CountEjectedByCategory(ctx context.Context) (map[domain.EjectCategory]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT eject_category, COUNT(1) FROM queue_items WHERE state = 'EJECTED' GROUP BY eject_category`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[domain.EjectCategory]int)
	for rows.Next() {
		var cat string
		var cnt int
		if err := rows.Scan(&cat, &cnt); err != nil {
			return nil, err
		}
		if cat == "" {
			cat = string(domain.EjectOther)
		}
		out[domain.EjectCategory(cat)] += cnt
	}
	return out, rows.Err()
}

// GetQueueDiagnosticSnapshot gathers item, batch, active slots, and recent events for one PR.
func (s *Store) GetQueueDiagnosticSnapshot(ctx context.Context, repoFullName string, prNumber int, attemptID string, includeSlots bool) (*store.QueueDiagnosticSnapshot, error) {
	var row *sql.Row
	if strings.TrimSpace(attemptID) != "" {
		row = s.db.QueryRowContext(ctx, `SELECT `+queueItemCols+` FROM queue_items WHERE id = $1 LIMIT 1`, strings.TrimSpace(attemptID))
	} else {
		row = s.db.QueryRowContext(ctx, `SELECT `+queueItemCols+` FROM queue_items WHERE lower(repo_full_name) = lower($1) AND pr_number = $2 ORDER BY updated_at DESC LIMIT 1`, repoFullName, prNumber)
	}
	item, err := scanQueueItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	snap := &store.QueueDiagnosticSnapshot{
		ObservedAt: time.Now().UTC(),
		Item:       item,
	}
	_ = s.db.QueryRowContext(ctx, `SELECT default_branch FROM known_repos WHERE lower(full_name) = lower($1)`, item.RepoFullName).Scan(&snap.DefaultBranch)
	if item.BatchID != "" {
		if b, bErr := s.getBatchByID(ctx, item.BatchID); bErr == nil {
			snap.Batch = b
		}
	}
	if includeSlots {
		if openItems, oErr := s.ListOpenQueueItems(ctx); oErr == nil {
			for _, o := range openItems {
				if o.State.IsActive() {
					snap.Slots = append(snap.Slots, store.ActiveQueueSlot{
						RepoFullName: o.RepoFullName,
						BaseBranch:   o.BaseBranch,
						BatchID:      o.BatchID,
					})
				}
			}
		}
	}
	events, _, err := s.ListEvents(ctx, store.EventFilter{
		RepoFullName: item.RepoFullName,
		PRNumber:     item.PRNumber,
		Limit:        30,
	})
	if err == nil {
		snap.Events = events
	}
	return snap, nil
}
