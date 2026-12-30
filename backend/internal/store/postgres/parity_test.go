package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

type recordedSQL struct {
	query string
	args  []driver.NamedValue
}

type fakePGDriver struct {
	mu      sync.Mutex
	queries []recordedSQL
	onQuery func(query string, args []driver.NamedValue) (cols []string, rows [][]driver.Value, err error)
	onExec  func(query string, args []driver.NamedValue) (rowsAffected int64, err error)
}

func (d *fakePGDriver) Connect(context.Context) (driver.Conn, error) { return &fakePGConn{drv: d}, nil }
func (d *fakePGDriver) Driver() driver.Driver                        { return nil }

type fakePGConn struct{ drv *fakePGDriver }

func (c *fakePGConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (c *fakePGConn) Close() error                        { return nil }
func (c *fakePGConn) Begin() (driver.Tx, error)           { return &fakePGTx{}, nil }
func (c *fakePGConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return &fakePGTx{}, nil
}

func (c *fakePGConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.drv.mu.Lock()
	c.drv.queries = append(c.drv.queries, recordedSQL{query: query, args: append([]driver.NamedValue(nil), args...)})
	fn := c.drv.onQuery
	c.drv.mu.Unlock()
	if fn == nil {
		return &fakePGRows{}, nil
	}
	cols, rows, err := fn(query, args)
	if err != nil {
		return nil, err
	}
	return &fakePGRows{cols: cols, rows: rows}, nil
}

func (c *fakePGConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.drv.mu.Lock()
	c.drv.queries = append(c.drv.queries, recordedSQL{query: query, args: append([]driver.NamedValue(nil), args...)})
	fn := c.drv.onExec
	c.drv.mu.Unlock()
	if fn == nil {
		return driver.RowsAffected(1), nil
	}
	n, err := fn(query, args)
	return driver.RowsAffected(n), err
}

type fakePGTx struct{}

func (*fakePGTx) Commit() error   { return nil }
func (*fakePGTx) Rollback() error { return nil }

type fakePGRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *fakePGRows) Columns() []string { return r.cols }
func (r *fakePGRows) Close() error      { return nil }
func (r *fakePGRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func TestPostgresAuthTakeoverProtection(t *testing.T) {
	ctx := context.Background()
	drv := &fakePGDriver{
		onQuery: func(query string, _ []driver.NamedValue) ([]string, [][]driver.Value, error) {
			if strings.Contains(query, "FROM roles") {
				return []string{"id"}, [][]driver.Value{{domain.SystemRoleAdminID}}, nil
			}
			return []string{"id"}, nil, nil
		},
	}
	st := &Store{db: sql.OpenDB(drv)}
	defer func() { _ = st.Close() }()

	if _, err := st.UpsertUserByExternal(ctx, domain.User{Username: "admin", Source: "oidc_oauth", ExternalID: ""}, "viewer"); !errors.Is(err, domain.ErrInvalidPolicy) {
		t.Fatalf("expected ErrInvalidPolicy for empty external_id, got %v", err)
	}
	if _, err := st.UpsertUserByExternal(ctx, domain.User{
		Username: "alice", DisplayName: "Alice", Source: "oidc_oauth", ExternalID: "sub-1",
	}, "viewer"); err != nil {
		t.Fatalf("UpsertUserByExternal insert: %v", err)
	}

	var sawFallbackGuard bool
	for _, q := range drv.queries {
		if strings.Contains(q.query, "source IN ($1, 'manual') AND external_id = '' AND lower(username) = lower($2)") {
			sawFallbackGuard = true
		}
	}
	if !sawFallbackGuard {
		t.Fatalf("expected username fallback SQL restricted to source IN ($1, 'manual') AND external_id = '', got queries=%+v", drv.queries)
	}

	drv.queries = nil
	bg, err := st.EnsureBreakGlassUser(ctx)
	if err != nil {
		t.Fatalf("EnsureBreakGlassUser: %v", err)
	}
	if bg.Username != "admin-token" || bg.Source != "break_glass" || bg.ExternalID != "break-glass-admin" {
		t.Fatalf("unexpected break-glass user: %+v", bg)
	}
}

func TestPostgresApproveCLIAuthRequestWithRepos(t *testing.T) {
	ctx := context.Background()
	nowStr := formatTime(time.Now().UTC())
	drv := &fakePGDriver{
		onQuery: func(query string, _ []driver.NamedValue) ([]string, [][]driver.Value, error) {
			if strings.Contains(query, "FROM cli_auth_requests") {
				cols := []string{
					"id", "user_code", "device_code_hash", "code_challenge", "loopback_uri",
					"flow_kind", "oauth_client_id", "oauth_state", "oauth_resource",
					"client_name", "requested_ip", "requested_preset", "status",
					"approved_user_id", "approved_role", "approved_scopes_json", "allowed_repos_json",
					"approved_expires_in_days", "auth_code_hash", "auth_code_expires_at", "expires_at", "created_at",
				}
				rows := [][]driver.Value{{
					"req-1", "ABCD-EFGH", "", "", "", "cli", "", "", "", "cli", "127.0.0.1", "", "approved",
					"u-1", "operator", `["queues.read"]`, `["org/a","org/b"]`, int64(7), "hash", nowStr, nowStr, nowStr,
				}}
				return cols, rows, nil
			}
			return []string{"id"}, nil, nil
		},
	}
	st := &Store{db: sql.OpenDB(drv)}
	defer func() { _ = st.Close() }()

	approved, err := st.ApproveCLIAuthRequestWithRepos(ctx, "req-1", "u-1", "operator", []string{"queues.read"}, []string{"org/a", "org/b"}, 7, "hash", time.Now().UTC().Add(time.Minute))
	if err != nil {
		t.Fatalf("ApproveCLIAuthRequestWithRepos: %v", err)
	}
	if len(approved.AllowedRepos) != 2 || approved.AllowedRepos[0] != "org/a" {
		t.Fatalf("expected allowed_repos persisted, got %+v", approved.AllowedRepos)
	}
	if !queryCapturedArg(drv.queries, "allowed_repos_json=$4", `["org/a","org/b"]`) {
		t.Fatalf("expected UPDATE cli_auth_requests to persist allowed_repos_json, queries=%+v", drv.queries)
	}
}

func queryCapturedArg(queries []recordedSQL, substr, wantArg string) bool {
	for _, q := range queries {
		if !strings.Contains(q.query, substr) {
			continue
		}
		for _, a := range q.args {
			if s, ok := a.Value.(string); ok && s == wantArg {
				return true
			}
		}
	}
	return false
}

func TestPostgresStoreParityTokenAndWebhookDeliveries(t *testing.T) {
	ctx := context.Background()
	nowStr := formatTime(time.Now().UTC())
	drv := &fakePGDriver{
		onQuery: func(query string, _ []driver.NamedValue) ([]string, [][]driver.Value, error) {
			switch {
			case strings.Contains(query, "FROM api_tokens"):
				return []string{"id", "name", "user_id", "username", "role", "scopes_json", "allowed_repos_json", "token_prefix", "token_hash", "last_used_at", "expires_at", "revoked_at", "created_at"},
					[][]driver.Value{{"tok-1", "ci", "u-1", "alice", "operator", `["queues.read"]`, `["org/a"]`, "mrk_1234", "h", "", "", "", nowStr}}, nil
			case strings.Contains(query, "FROM webhook_deliveries"):
				if strings.Contains(query, "SELECT COUNT(1)") {
					return []string{"count"}, [][]driver.Value{{int64(1)}}, nil
				}
				if strings.Contains(query, "WHERE id = $1") {
					return []string{"id", "delivery_id", "event", "event_type", "action", "repo_full_name", "outcome", "http_status", "duration_ms", "message", "payload_json", "replayed_at", "replayed_by", "created_at"},
						[][]driver.Value{
							{int64(2), "d2", "pull_request", "pull_request", "opened", "org/b", "accepted", int64(200), int64(5), "ok", `{}`, "", "", nowStr},
						}, nil
				}
				return []string{"id", "delivery_id", "event", "event_type", "action", "repo_full_name", "outcome", "http_status", "duration_ms", "message", "payload_json", "replayed_at", "replayed_by", "created_at"},
					[][]driver.Value{
						{int64(1), "d1", "pull_request", "pull_request", "opened", "org/a", "accepted", int64(200), int64(4), "ok", `{}`, "", "", nowStr},
					}, nil
			default:
				return []string{"id"}, nil, nil
			}
		},
	}
	st := &Store{db: sql.OpenDB(drv)}
	defer func() { _ = st.Close() }()

	tok, err := st.FindAPITokenByID(ctx, "tok-1")
	if err != nil || tok == nil || tok.Username != "alice" || len(tok.AllowedRepos) != 1 {
		t.Fatalf("FindAPITokenByID mismatch: %+v err=%v", tok, err)
	}
	list, total, err := st.ListWebhookDeliveries(ctx, domain.WebhookDeliveryFilter{AllowedRepos: []string{"org/a"}, Limit: 10})
	if err != nil || total != 1 || len(list) != 1 || list[0].RepoFullName != "org/a" {
		t.Fatalf("ListWebhookDeliveries scoped mismatch: list=%+v total=%d err=%v", list, total, err)
	}
	gotDel, err := st.GetWebhookDelivery(ctx, 2)
	if err != nil || gotDel == nil || gotDel.ID != 2 {
		t.Fatalf("GetWebhookDelivery mismatch: %+v err=%v", gotDel, err)
	}
	if err := st.MarkWebhookDeliveryReplayed(ctx, 2, "alice", time.Now().UTC()); err != nil {
		t.Fatalf("MarkWebhookDeliveryReplayed: %v", err)
	}
	drv.onExec = func(string, []driver.NamedValue) (int64, error) { return 0, nil }
	if err := st.MarkWebhookDeliveryReplayed(ctx, 999, "alice", time.Now().UTC()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound when no webhook row updated, got %v", err)
	}
}

func TestPostgresSortingAndListUsersOrderSQL(t *testing.T) {
	ctx := context.Background()
	drv := &fakePGDriver{
		onQuery: func(query string, _ []driver.NamedValue) ([]string, [][]driver.Value, error) {
			if strings.Contains(query, "SELECT COUNT(1)") {
				return []string{"count"}, [][]driver.Value{{int64(0)}}, nil
			}
			return []string{"id"}, nil, nil
		},
	}
	st := &Store{db: sql.OpenDB(drv)}
	defer func() { _ = st.Close() }()

	if _, _, err := st.ListEvents(ctx, store.EventFilter{SortBy: "actor", SortDir: "asc", Limit: 10}); err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if _, _, err := st.ListSecurityAudits(ctx, domain.SecurityAuditFilter{SortBy: "outcome", SortDir: "asc", Limit: 10}); err != nil {
		t.Fatalf("ListSecurityAudits: %v", err)
	}
	if _, _, err := st.ListTerminalQueueItems(ctx, store.HistoryFilter{SortBy: "duration", SortDir: "asc", Limit: 10}); err != nil {
		t.Fatalf("ListTerminalQueueItems(duration asc): %v", err)
	}
	if _, _, err := st.ListTerminalQueueItems(ctx, store.HistoryFilter{SortBy: "duration", SortDir: "desc", Limit: 10}); err != nil {
		t.Fatalf("ListTerminalQueueItems(duration desc): %v", err)
	}
	if _, err := st.ListUsers(ctx); err != nil {
		t.Fatalf("ListUsers: %v", err)
	}

	wants := []string{
		"ORDER BY lower(actor) ASC, id DESC",
		"ORDER BY lower(result) ASC, id DESC",
		"ASC NULLS LAST, id DESC",
		"DESC NULLS LAST, id DESC",
		"FROM users ORDER BY username ASC, id ASC",
	}
	for _, want := range wants {
		found := false
		for _, q := range drv.queries {
			if strings.Contains(q.query, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected Postgres query containing %q, queries=%+v", want, drv.queries)
		}
	}
}
