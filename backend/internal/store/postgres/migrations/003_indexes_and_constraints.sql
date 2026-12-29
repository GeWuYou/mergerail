-- 003_indexes_and_constraints.sql: Production composite indexes and open-PR uniqueness constraints for PostgreSQL HA.

CREATE INDEX IF NOT EXISTS idx_pg_queue_items_state_updated_at
    ON queue_items (state, updated_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_pg_queue_items_batch_id
    ON queue_items (batch_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_pg_queue_items_open_repo_pr
    ON queue_items (lower(repo_full_name), pr_number)
    WHERE state NOT IN ('MERGED', 'EJECTED', 'REMOVED');

CREATE INDEX IF NOT EXISTS idx_pg_webhook_deliveries_created_repo_outcome
    ON webhook_deliveries (created_at DESC, repo_full_name, outcome);

CREATE INDEX IF NOT EXISTS idx_pg_ci_run_telemetry_repo_observed
    ON ci_run_telemetry (repo_full_name, observed_at DESC);

CREATE INDEX IF NOT EXISTS idx_pg_auth_sessions_family_user_expires
    ON auth_sessions (family_id, user_id, expires_at);

CREATE INDEX IF NOT EXISTS idx_pg_api_tokens_user_id
    ON api_tokens (user_id);

CREATE INDEX IF NOT EXISTS idx_pg_notification_deliveries_channel_created
    ON notification_deliveries (channel_id, created_at DESC, id DESC);
