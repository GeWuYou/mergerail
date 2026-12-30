package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

const openStatesSQL = `('QUEUED', 'WAITING_DEP', 'CHECKING_HEAD', 'UPDATING', 'AUTO_RESOLVE', 'WAITING_CI', 'MERGING')`
const terminalStatesSQL = `('MERGED', 'EJECTED', 'REMOVED')`
const queueItemSelectCols = `id, repo_full_name, pr_number, base_branch, lane, head_branch, head_sha, base_sha, merge_commit_sha, bot_updated_sha,
       title, author, html_url, state, priority_weight, priority_label, depends_on_json,
       author_push_count, conflict_check_count, auto_resolve_count, branch_update_count, preemption_count, batch_id, force_serial, eject_category, merged_by_queue,
       last_error, last_error_key, last_error_params_json, last_ci_summary, last_ci_summary_key, last_ci_summary_params_json, last_ci_url, merge_attempt_method,
       enqueued_at, promoted_at, ci_started_at, completed_at, state_entered_at, updated_at, ci_observation_json`

// ListOpenQueueItems returns all non-terminal queue items ordered by priority and enqueue time.
func (s *Store) ListOpenQueueItems(ctx context.Context) ([]domain.QueueItem, error) {
	return s.ListOpenQueueItemsScoped(ctx, nil)
}

// ListOpenQueueItemsScoped returns non-terminal queue items filtered by allowedRepos in SQL.
func (s *Store) ListOpenQueueItemsScoped(ctx context.Context, allowedRepos []string) ([]domain.QueueItem, error) {
	scopeParam := encodeAllowedReposSQLParam(allowedRepos)
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT `+queueItemSelectCols+`
		FROM queue_items
		WHERE state IN `+openStatesSQL+`
		  AND `+allowedRepoFullNameSQL+`
		ORDER BY priority_weight ASC, enqueued_at ASC, pr_number ASC`, scopeParam, scopeParam)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanQueueItems(rows)
}

// ListOpenQueueItemsByRepo returns all non-terminal queue items for a single repository.
func (s *Store) ListOpenQueueItemsByRepo(ctx context.Context, repoFullName string) ([]domain.QueueItem, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT `+queueItemSelectCols+`
		FROM queue_items
		WHERE repo_full_name = ? COLLATE NOCASE AND state IN `+openStatesSQL+`
		ORDER BY priority_weight ASC, enqueued_at ASC, pr_number ASC`, repoFullName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanQueueItems(rows)
}

// GetOpenQueueItem returns the active or queued item for a repository PR, or nil if none is open.
func (s *Store) GetOpenQueueItem(ctx context.Context, repoFullName string, prNumber int) (*domain.QueueItem, error) {
	return getOpenQueueItemQuery(ctx, s.readDB, repoFullName, prNumber)
}

type sqlQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func getOpenQueueItemQuery(ctx context.Context, q sqlQueryer, repoFullName string, prNumber int) (*domain.QueueItem, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT `+queueItemSelectCols+`
		FROM queue_items
		WHERE repo_full_name = ? COLLATE NOCASE AND pr_number = ? AND state IN `+openStatesSQL+`
		LIMIT 1`, repoFullName, prNumber)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items, err := scanQueueItems(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// UpsertQueueItem atomically updates an existing open queue item for the PR or inserts a new one.
func (s *Store) UpsertQueueItem(ctx context.Context, item domain.QueueItem) (domain.QueueItem, error) {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return domain.QueueItem{}, err
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := getOpenQueueItemQuery(ctx, tx, item.RepoFullName, item.PRNumber)
	if err != nil {
		return domain.QueueItem{}, err
	}
	now := time.Now().UTC()
	if existing != nil {
		merged := mergeExistingQueueItem(existing, item, now)
		if err := updateQueueItemExec(ctx, tx, merged); err != nil {
			return domain.QueueItem{}, err
		}
		if err := tx.Commit(); err != nil {
			return domain.QueueItem{}, err
		}
		return merged, nil
	}
	inserted, err := insertQueueItemTx(ctx, tx, item, now)
	if err != nil {
		return domain.QueueItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.QueueItem{}, err
	}
	return inserted, nil
}

func mergeExistingQueueItem(existing *domain.QueueItem, item domain.QueueItem, now time.Time) domain.QueueItem {
	item.ID = existing.ID
	item.EnqueuedAt = existing.EnqueuedAt
	if item.PromotedAt.IsZero() {
		item.PromotedAt = existing.PromotedAt
	}
	if item.CIStartedAt.IsZero() {
		item.CIStartedAt = existing.CIStartedAt
	}
	if item.CompletedAt.IsZero() {
		item.CompletedAt = existing.CompletedAt
	}
	if item.MergeCommitSHA == "" {
		item.MergeCommitSHA = existing.MergeCommitSHA
	}
	item.UpdatedAt = now
	return item
}

func insertQueueItemTx(ctx context.Context, tx *sql.Tx, item domain.QueueItem, now time.Time) (domain.QueueItem, error) {
	if item.EnqueuedAt.IsZero() {
		item.EnqueuedAt = now
	}
	if item.StateEnteredAt.IsZero() {
		item.StateEnteredAt = now
	}
	item.UpdatedAt = now
	if strings.TrimSpace(item.ID) == "" {
		newID, idErr := businessid.New()
		if idErr != nil {
			return domain.QueueItem{}, idErr
		}
		item.ID = newID
	}
	depsJSON := marshalInts(item.DependsOn)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO queue_items (
			id, repo_full_name, pr_number, base_branch, lane, head_branch, head_sha, base_sha, merge_commit_sha, bot_updated_sha,
			title, author, html_url, state, priority_weight, priority_label, depends_on_json,
			author_push_count, conflict_check_count, auto_resolve_count, branch_update_count, preemption_count, batch_id, force_serial, eject_category, merged_by_queue,
			last_error, last_error_key, last_error_params_json, last_ci_summary, last_ci_summary_key, last_ci_summary_params_json, last_ci_url, merge_attempt_method,
			enqueued_at, promoted_at, ci_started_at, completed_at, state_entered_at, updated_at, ci_observation_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.RepoFullName, item.PRNumber, item.BaseBranch, item.Lane, item.HeadBranch, item.HeadSHA, item.BaseSHA, item.MergeCommitSHA, item.BotUpdatedSHA,
		item.Title, item.Author, item.HTMLURL, string(item.State), item.PriorityWeight, item.PriorityLabel, depsJSON,
		item.AuthorPushCount, item.ConflictCheckCount, item.AutoResolveCount, item.BranchUpdateCount, item.PreemptionCount, nullIfEmpty(item.BatchID), boolToInt(item.ForceSerial), string(item.EjectCategory), boolToInt(item.MergedByQueue),
		item.LastError, item.LastErrorKey, domain.EncodeMessageParamsJSON(item.LastErrorParams), item.LastCISummary, item.LastCISummaryKey, domain.EncodeMessageParamsJSON(item.LastCISummaryParams), item.LastCIURL, item.MergeAttemptMethod,
		formatTime(item.EnqueuedAt), formatOptionalTime(item.PromotedAt), formatOptionalTime(item.CIStartedAt), formatOptionalTime(item.CompletedAt), formatTime(item.StateEnteredAt), formatTime(item.UpdatedAt), marshalCIObservation(item.CIObservation))
	if err != nil {
		if strings.Contains(err.Error(), "idx_queue_items_single_active") ||
			strings.Contains(err.Error(), "queue_items.repo_full_name, queue_items.base_branch") {
			return domain.QueueItem{}, domain.ErrActiveHeadExists
		}
		return domain.QueueItem{}, err
	}
	return item, nil
}

// UpdateQueueItem persists mutable fields for an existing queue item by ID.
func (s *Store) UpdateQueueItem(ctx context.Context, item domain.QueueItem) error {
	return updateQueueItemExec(ctx, s.writeDB, item)
}

func updateQueueItemExec(ctx context.Context, exec sqlExecer, item domain.QueueItem) error {
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = time.Now().UTC()
	}
	depsJSON := marshalInts(item.DependsOn)
	_, err := exec.ExecContext(ctx, `
		UPDATE queue_items SET
			base_branch = ?, lane = ?, head_branch = ?, head_sha = ?, base_sha = ?, merge_commit_sha = ?, bot_updated_sha = ?,
			title = ?, author = ?, html_url = ?, state = ?, priority_weight = ?, priority_label = ?,
			depends_on_json = ?, author_push_count = ?, conflict_check_count = ?, auto_resolve_count = ?,
			branch_update_count = ?, preemption_count = ?, batch_id = ?, force_serial = ?, eject_category = ?, merged_by_queue = ?,
			last_error = ?, last_error_key = ?, last_error_params_json = ?, last_ci_summary = ?, last_ci_summary_key = ?, last_ci_summary_params_json = ?, last_ci_url = ?, merge_attempt_method = ?,
			promoted_at = ?, ci_started_at = ?, completed_at = ?,
			state_entered_at = ?, updated_at = ?, ci_observation_json = ?
		WHERE id = ?`,
		item.BaseBranch, item.Lane, item.HeadBranch, item.HeadSHA, item.BaseSHA, item.MergeCommitSHA, item.BotUpdatedSHA,
		item.Title, item.Author, item.HTMLURL, string(item.State), item.PriorityWeight, item.PriorityLabel,
		depsJSON, item.AuthorPushCount, item.ConflictCheckCount, item.AutoResolveCount,
		item.BranchUpdateCount, item.PreemptionCount, nullIfEmpty(item.BatchID), boolToInt(item.ForceSerial), string(item.EjectCategory), boolToInt(item.MergedByQueue),
		item.LastError, item.LastErrorKey, domain.EncodeMessageParamsJSON(item.LastErrorParams), item.LastCISummary, item.LastCISummaryKey, domain.EncodeMessageParamsJSON(item.LastCISummaryParams), item.LastCIURL, item.MergeAttemptMethod,
		formatOptionalTime(item.PromotedAt), formatOptionalTime(item.CIStartedAt), formatOptionalTime(item.CompletedAt),
		formatTime(item.StateEnteredAt), formatTime(item.UpdatedAt), marshalCIObservation(item.CIObservation), item.ID)
	if err != nil && (strings.Contains(err.Error(), "idx_queue_items_single_active") ||
		strings.Contains(err.Error(), "queue_items.repo_full_name, queue_items.base_branch")) {
		return domain.ErrActiveHeadExists
	}
	return err
}

const terminalHistoryWhereSQL = `
	WHERE state IN ` + terminalStatesSQL + `
	  AND (? = '' OR repo_full_name = ? COLLATE NOCASE)
	  AND (? = '' OR state = ?)
	  AND (? = '' OR (state = 'EJECTED' AND lower(eject_category) = ?))
	  AND ` + allowedRepoFullNameSQL

const sqliteDurationMissingExpr = `(completed_at = '' OR enqueued_at = '' OR julianday(completed_at) IS NULL OR julianday(enqueued_at) IS NULL OR julianday(completed_at) < julianday(enqueued_at))`

// ListTerminalQueueItems returns paginated completed, ejected, or removed queue items with optional allowlisted sorting.
func (s *Store) ListTerminalQueueItems(ctx context.Context, filter store.HistoryFilter) ([]domain.QueueItem, int, error) {
	repoFullName := strings.TrimSpace(filter.RepoFullName)
	state := strings.TrimSpace(filter.State)
	ejectCategory := strings.ToLower(strings.TrimSpace(filter.EjectCategory))
	scopeParam := encodeAllowedReposSQLParam(filter.AllowedRepos)
	var total int
	if err := s.readDB.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM queue_items `+terminalHistoryWhereSQL,
		repoFullName, repoFullName, state, state, ejectCategory, ejectCategory, scopeParam, scopeParam,
	).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.queryTerminalQueueItemsPage(ctx, repoFullName, state, ejectCategory, scopeParam, filter)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items, err := scanQueueItems(rows)
	return items, total, err
}

func (s *Store) queryTerminalQueueItemsPage(
	ctx context.Context,
	repoFullName, state, ejectCategory, scopeParam string,
	filter store.HistoryFilter,
) (*sql.Rows, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	offset := max(filter.Offset, 0)

	orderBy := "COALESCE(NULLIF(completed_at, ''), updated_at) DESC, id DESC"
	switch domain.HistorySortKey(filter.SortBy, filter.SortDir) {
	case "completed:asc":
		orderBy = "COALESCE(NULLIF(completed_at, ''), updated_at) ASC, id DESC"
	case "pr:asc":
		orderBy = "pr_number ASC, id DESC"
	case "pr:desc":
		orderBy = "pr_number DESC, id DESC"
	case "state:asc":
		orderBy = "state ASC, id DESC"
	case "state:desc":
		orderBy = "state DESC, id DESC"
	case "duration:asc":
		orderBy = "CASE WHEN " + sqliteDurationMissingExpr + " THEN 1 ELSE 0 END ASC, CASE WHEN " + sqliteDurationMissingExpr + " THEN 0 ELSE (julianday(completed_at) - julianday(enqueued_at)) END ASC, id DESC"
	case "duration:desc":
		orderBy = "CASE WHEN " + sqliteDurationMissingExpr + " THEN 1 ELSE 0 END ASC, CASE WHEN " + sqliteDurationMissingExpr + " THEN 0 ELSE (julianday(completed_at) - julianday(enqueued_at)) END DESC, id DESC"
	}
	//nolint:gosec // G202: ORDER BY selected strictly from static allowlist switch
	return s.readDB.QueryContext(ctx, `
		SELECT `+queueItemSelectCols+`
		FROM queue_items `+terminalHistoryWhereSQL+`
		ORDER BY `+orderBy+`
		LIMIT ? OFFSET ?`,
		repoFullName, repoFullName, state, state, ejectCategory, ejectCategory, scopeParam, scopeParam, limit, offset,
	)
}

// ListCompletedItemsSince returns terminal queue items completed on or after since.
func (s *Store) ListCompletedItemsSince(ctx context.Context, since *time.Time, repoFullName string) ([]domain.QueueItem, error) {
	return s.ListCompletedItemsSinceScoped(ctx, since, repoFullName, nil)
}

// ListCompletedItemsSinceScoped returns terminal queue items completed on or after since, filtered by allowedRepos in SQL.
func (s *Store) ListCompletedItemsSinceScoped(ctx context.Context, since *time.Time, repoFullName string, allowedRepos []string) ([]domain.QueueItem, error) {
	sinceStr := ""
	if since != nil {
		sinceStr = formatTime(since.UTC())
	}
	repo := strings.TrimSpace(repoFullName)
	scopeParam := encodeAllowedReposSQLParam(allowedRepos)
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT `+queueItemSelectCols+`
		FROM queue_items
		WHERE state IN `+terminalStatesSQL+`
		  AND (? = '' OR COALESCE(NULLIF(completed_at, ''), updated_at) >= ?)
		  AND (? = '' OR repo_full_name = ? COLLATE NOCASE)
		  AND `+allowedRepoFullNameSQL+`
		ORDER BY COALESCE(NULLIF(completed_at, ''), updated_at) ASC, id ASC`,
		sinceStr, sinceStr, repo, repo, scopeParam, scopeParam,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanQueueItems(rows)
}

// ListCompletedDurationsSince returns slim timestamp-only duration samples for terminal queue items
// without deserializing full queue_items columns and JSON blobs.
func (s *Store) ListCompletedDurationsSince(ctx context.Context, since *time.Time, repoFullName string) ([]store.CompletedDurationSample, error) {
	sinceStr := ""
	if since != nil {
		sinceStr = formatTime(since.UTC())
	}
	repo := strings.TrimSpace(repoFullName)
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT state, merged_by_queue, enqueued_at, promoted_at, ci_started_at, completed_at
		FROM queue_items
		WHERE state IN `+terminalStatesSQL+`
		  AND completed_at != ''
		  AND (? = '' OR completed_at >= ?)
		  AND (? = '' OR repo_full_name = ? COLLATE NOCASE)
		ORDER BY completed_at ASC, id ASC`,
		sinceStr, sinceStr, repo, repo,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]store.CompletedDurationSample, 0)
	for rows.Next() {
		var stateStr, enqAt, promAt, ciAt, compAt string
		var mergedByQueueInt int
		if err := rows.Scan(&stateStr, &mergedByQueueInt, &enqAt, &promAt, &ciAt, &compAt); err != nil {
			return nil, err
		}
		out = append(out, store.CompletedDurationSample{
			State:         domain.QueueState(stateStr),
			MergedByQueue: mergedByQueueInt != 0,
			EnqueuedAt:    parseTime(enqAt),
			PromotedAt:    parseOptionalTime(promAt),
			CIStartedAt:   parseOptionalTime(ciAt),
			CompletedAt:   parseOptionalTime(compAt),
		})
	}
	return out, rows.Err()
}

func scanQueueItems(rows *sql.Rows) ([]domain.QueueItem, error) {
	items := make([]domain.QueueItem, 0)
	for rows.Next() {
		var it domain.QueueItem
		var batchID sql.NullString
		var stateStr, depsRaw, ejectCat, errParamsRaw, ciSumParamsRaw, enqAt, promAt, ciAt, compAt, stateAt, updAt, ciRaw string
		var forceSerialInt, mergedByQueueInt int
		if err := rows.Scan(
			&it.ID, &it.RepoFullName, &it.PRNumber, &it.BaseBranch, &it.Lane, &it.HeadBranch, &it.HeadSHA, &it.BaseSHA, &it.MergeCommitSHA, &it.BotUpdatedSHA,
			&it.Title, &it.Author, &it.HTMLURL, &stateStr, &it.PriorityWeight, &it.PriorityLabel, &depsRaw,
			&it.AuthorPushCount, &it.ConflictCheckCount, &it.AutoResolveCount, &it.BranchUpdateCount, &it.PreemptionCount, &batchID, &forceSerialInt, &ejectCat, &mergedByQueueInt,
			&it.LastError, &it.LastErrorKey, &errParamsRaw, &it.LastCISummary, &it.LastCISummaryKey, &ciSumParamsRaw, &it.LastCIURL, &it.MergeAttemptMethod,
			&enqAt, &promAt, &ciAt, &compAt, &stateAt, &updAt, &ciRaw,
		); err != nil {
			return nil, err
		}
		it.LastErrorParams = domain.DecodeMessageParamsJSON(errParamsRaw)
		it.LastCISummaryParams = domain.DecodeMessageParamsJSON(ciSumParamsRaw)
		it.BatchID = batchID.String
		it.State = domain.QueueState(stateStr)
		it.ForceSerial = forceSerialInt != 0
		it.EjectCategory = domain.EjectCategory(ejectCat)
		it.MergedByQueue = mergedByQueueInt != 0
		_ = json.Unmarshal([]byte(depsRaw), &it.DependsOn)
		if it.DependsOn == nil {
			it.DependsOn = []int{}
		}
		it.EnqueuedAt = parseTime(enqAt)
		it.PromotedAt = parseOptionalTime(promAt)
		it.CIStartedAt = parseOptionalTime(ciAt)
		it.CompletedAt = parseOptionalTime(compAt)
		it.StateEnteredAt = parseTime(stateAt)
		it.UpdatedAt = parseTime(updAt)
		_ = json.Unmarshal([]byte(ciRaw), &it.CIObservation)
		items = append(items, it)
	}
	return items, rows.Err()
}
