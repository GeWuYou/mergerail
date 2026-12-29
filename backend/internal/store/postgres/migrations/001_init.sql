-- 001_init.sql: MergeRail PostgreSQL HA schema with single-writer instance_leases.

CREATE TABLE IF NOT EXISTS schema_migrations (
    version    TEXT PRIMARY KEY,
    applied_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS instance_leases (
    lease_key      TEXT PRIMARY KEY,
    holder_id      TEXT NOT NULL,
    fencing_token  BIGINT NOT NULL DEFAULT 1,
    expires_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pg_instance_leases_expires_at ON instance_leases (expires_at);

CREATE TABLE IF NOT EXISTS global_policy (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    version     INTEGER NOT NULL DEFAULT 1,
    policy_json TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS runner_pools (
    name               TEXT PRIMARY KEY,
    max_active         INTEGER NOT NULL DEFAULT 1,
    repo_patterns_json TEXT NOT NULL DEFAULT '[]',
    enabled            BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS repo_overrides (
    repo_full_name TEXT PRIMARY KEY,
    paused         BOOLEAN NOT NULL DEFAULT FALSE,
    override_json  TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS system_settings (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    version       INTEGER NOT NULL DEFAULT 1,
    settings_json TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS system_secrets (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS roles (
    id          TEXT PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_system   BOOLEAN NOT NULL DEFAULT FALSE,
    rank        INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id    TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    capability TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (role_id, capability)
);

CREATE TABLE IF NOT EXISTS users (
    id                      TEXT PRIMARY KEY,
    username                TEXT NOT NULL UNIQUE,
    display_name            TEXT NOT NULL DEFAULT '',
    avatar_url              TEXT NOT NULL DEFAULT '',
    email                   TEXT NOT NULL DEFAULT '',
    source                  TEXT NOT NULL DEFAULT 'manual',
    external_id             TEXT NOT NULL DEFAULT '',
    role                    TEXT NOT NULL DEFAULT 'viewer',
    role_id                 TEXT NOT NULL DEFAULT '',
    disabled                BOOLEAN NOT NULL DEFAULT FALSE,
    oauth_access_token_enc  TEXT NOT NULL DEFAULT '',
    oauth_refresh_token_enc TEXT NOT NULL DEFAULT '',
    oauth_token_expires_at  TEXT NOT NULL DEFAULT '',
    created_at              TEXT NOT NULL,
    updated_at              TEXT NOT NULL,
    last_login_at           TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS auth_sessions (
    id                 TEXT PRIMARY KEY,
    family_id          TEXT NOT NULL,
    user_id            TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash         TEXT NOT NULL UNIQUE,
    rotated_from_id    TEXT NOT NULL DEFAULT '',
    consumed_at        TEXT NOT NULL DEFAULT '',
    revoked_at         TEXT NOT NULL DEFAULT '',
    expires_at         TEXT NOT NULL,
    user_agent         TEXT NOT NULL DEFAULT '',
    ip                 TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL,
    session_kind       TEXT NOT NULL DEFAULT 'web',
    client_name        TEXT NOT NULL DEFAULT '',
    role_cap           TEXT NOT NULL DEFAULT '',
    scopes_json        TEXT NOT NULL DEFAULT '[]',
    allowed_repos_json TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE IF NOT EXISTS cli_auth_requests (
    id                       TEXT PRIMARY KEY,
    user_code                TEXT NOT NULL,
    device_code_hash         TEXT NOT NULL DEFAULT '',
    code_challenge           TEXT NOT NULL DEFAULT '',
    loopback_uri             TEXT NOT NULL DEFAULT '',
    flow_kind                TEXT NOT NULL DEFAULT '',
    oauth_client_id          TEXT NOT NULL DEFAULT '',
    oauth_state              TEXT NOT NULL DEFAULT '',
    oauth_resource           TEXT NOT NULL DEFAULT '',
    client_name              TEXT NOT NULL DEFAULT '',
    requested_ip             TEXT NOT NULL DEFAULT '',
    requested_preset         TEXT NOT NULL DEFAULT '',
    status                   TEXT NOT NULL DEFAULT 'pending',
    approved_user_id         TEXT NOT NULL DEFAULT '',
    approved_role            TEXT NOT NULL DEFAULT '',
    approved_scopes_json     TEXT NOT NULL DEFAULT '[]',
    allowed_repos_json       TEXT NOT NULL DEFAULT '[]',
    approved_expires_in_days INTEGER NOT NULL DEFAULT 0,
    auth_code_hash           TEXT NOT NULL DEFAULT '',
    auth_code_expires_at     TEXT NOT NULL DEFAULT '',
    expires_at               TEXT NOT NULL,
    created_at               TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS oauth_clients (
    client_id                  TEXT PRIMARY KEY,
    client_name                TEXT NOT NULL DEFAULT '',
    redirect_uris_json         TEXT NOT NULL DEFAULT '[]',
    token_endpoint_auth_method TEXT NOT NULL DEFAULT 'none',
    created_at                 TEXT NOT NULL,
    last_used_at               TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS api_tokens (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL,
    user_id            TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role               TEXT NOT NULL DEFAULT 'viewer',
    scopes_json        TEXT NOT NULL DEFAULT '[]',
    allowed_repos_json TEXT NOT NULL DEFAULT '[]',
    token_prefix       TEXT NOT NULL,
    token_hash         TEXT NOT NULL UNIQUE,
    last_used_at       TEXT NOT NULL DEFAULT '',
    expires_at         TEXT NOT NULL DEFAULT '',
    revoked_at         TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_passkeys (
    id               TEXT PRIMARY KEY,
    user_id          TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    credential_id    TEXT NOT NULL UNIQUE,
    public_key       BYTEA NOT NULL DEFAULT ''::bytea,
    attestation_type TEXT NOT NULL DEFAULT '',
    aaguid           TEXT NOT NULL DEFAULT '',
    sign_count       BIGINT NOT NULL DEFAULT 0,
    transports_json  TEXT NOT NULL DEFAULT '[]',
    backup_eligible  BOOLEAN NOT NULL DEFAULT FALSE,
    backup_state     BOOLEAN NOT NULL DEFAULT FALSE,
    clone_warning    BOOLEAN NOT NULL DEFAULT FALSE,
    credential_json  TEXT NOT NULL DEFAULT '',
    last_used_at     TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS queue_items (
    id                     TEXT PRIMARY KEY,
    repo_full_name         TEXT NOT NULL,
    pr_number              INTEGER NOT NULL,
    base_branch            TEXT NOT NULL,
    lane                   TEXT NOT NULL DEFAULT '',
    head_branch            TEXT NOT NULL DEFAULT '',
    head_sha               TEXT NOT NULL DEFAULT '',
    base_sha               TEXT NOT NULL DEFAULT '',
    bot_updated_sha        TEXT NOT NULL DEFAULT '',
    merge_attempt_method   TEXT NOT NULL DEFAULT '',
    title                  TEXT NOT NULL DEFAULT '',
    author                 TEXT NOT NULL DEFAULT '',
    html_url               TEXT NOT NULL DEFAULT '',
    state                  TEXT NOT NULL,
    priority_weight        INTEGER NOT NULL DEFAULT 50,
    priority_label         TEXT NOT NULL DEFAULT '',
    depends_on_json        TEXT NOT NULL DEFAULT '[]',
    author_push_count      INTEGER NOT NULL DEFAULT 0,
    conflict_check_count   INTEGER NOT NULL DEFAULT 0,
    auto_resolve_count     INTEGER NOT NULL DEFAULT 0,
    branch_update_count    INTEGER NOT NULL DEFAULT 0,
    batch_id               TEXT NOT NULL DEFAULT '',
    force_serial           BOOLEAN NOT NULL DEFAULT FALSE,
    eject_category         TEXT NOT NULL DEFAULT '',
    merged_by_queue        BOOLEAN NOT NULL DEFAULT FALSE,
    last_error             TEXT NOT NULL DEFAULT '',
    last_error_key         TEXT NOT NULL DEFAULT '',
    last_error_params_json TEXT NOT NULL DEFAULT '{}',
    last_ci_summary        TEXT NOT NULL DEFAULT '',
    last_ci_summary_key    TEXT NOT NULL DEFAULT '',
    last_ci_summary_params TEXT NOT NULL DEFAULT '{}',
    last_ci_url            TEXT NOT NULL DEFAULT '',
    ci_observation_json    TEXT NOT NULL DEFAULT '',
    enqueued_at            TEXT NOT NULL,
    promoted_at            TEXT NOT NULL DEFAULT '',
    ci_started_at          TEXT NOT NULL DEFAULT '',
    completed_at           TEXT NOT NULL DEFAULT '',
    state_entered_at       TEXT NOT NULL,
    updated_at             TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pg_queue_items_repo_state ON queue_items (repo_full_name, state);

CREATE TABLE IF NOT EXISTS queue_batches (
    id                     TEXT PRIMARY KEY,
    repo_full_name         TEXT NOT NULL,
    base_branch            TEXT NOT NULL,
    lane                   TEXT NOT NULL DEFAULT '',
    base_sha               TEXT NOT NULL DEFAULT '',
    parent_batch_id        TEXT NOT NULL DEFAULT '',
    train_position         INTEGER NOT NULL DEFAULT 0,
    initial_train_position INTEGER NOT NULL DEFAULT 0,
    candidate_kind         TEXT NOT NULL DEFAULT 'batch',
    bisect_parent_id       TEXT NOT NULL DEFAULT '',
    bisect_side            TEXT NOT NULL DEFAULT '',
    bisect_depth           INTEGER NOT NULL DEFAULT 0,
    batch_branch           TEXT NOT NULL DEFAULT '',
    batch_pr_number        INTEGER NOT NULL DEFAULT 0,
    batch_pr_url           TEXT NOT NULL DEFAULT '',
    batch_head_sha         TEXT NOT NULL DEFAULT '',
    state                  TEXT NOT NULL,
    member_prs_json        TEXT NOT NULL DEFAULT '[]',
    member_commits_json    TEXT NOT NULL DEFAULT '{}',
    last_error             TEXT NOT NULL DEFAULT '',
    last_error_key         TEXT NOT NULL DEFAULT '',
    last_error_params_json TEXT NOT NULL DEFAULT '{}',
    last_ci_summary        TEXT NOT NULL DEFAULT '',
    last_ci_summary_key    TEXT NOT NULL DEFAULT '',
    last_ci_summary_params TEXT NOT NULL DEFAULT '{}',
    last_ci_url            TEXT NOT NULL DEFAULT '',
    ci_observation_json    TEXT NOT NULL DEFAULT '',
    created_at             TEXT NOT NULL,
    state_entered_at       TEXT NOT NULL,
    updated_at             TEXT NOT NULL,
    completed_at           TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_pg_queue_batches_repo_state ON queue_batches (repo_full_name, state);

CREATE TABLE IF NOT EXISTS audit_events (
    id                  TEXT PRIMARY KEY,
    repo_full_name      TEXT NOT NULL,
    pr_number           INTEGER NOT NULL DEFAULT 0,
    kind                TEXT NOT NULL,
    from_state          TEXT NOT NULL DEFAULT '',
    to_state            TEXT NOT NULL DEFAULT '',
    head_sha            TEXT NOT NULL DEFAULT '',
    actor               TEXT NOT NULL DEFAULT '',
    message             TEXT NOT NULL DEFAULT '',
    message_key         TEXT NOT NULL DEFAULT '',
    message_params_json TEXT NOT NULL DEFAULT '{}',
    details_json        TEXT NOT NULL DEFAULT '{}',
    created_at          TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pg_audit_events_created ON audit_events (created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS security_audit_logs (
    id                  TEXT PRIMARY KEY,
    category            TEXT NOT NULL,
    action              TEXT NOT NULL,
    result              TEXT NOT NULL,
    actor_type          TEXT NOT NULL,
    actor_id            TEXT NOT NULL DEFAULT '',
    actor_name          TEXT NOT NULL DEFAULT '',
    target_type         TEXT NOT NULL DEFAULT '',
    target_id           TEXT NOT NULL DEFAULT '',
    ip_address          TEXT NOT NULL DEFAULT '',
    request_id          TEXT NOT NULL DEFAULT '',
    summary             TEXT NOT NULL DEFAULT '',
    summary_key         TEXT NOT NULL DEFAULT '',
    summary_params_json TEXT NOT NULL DEFAULT '{}',
    metadata_json       TEXT NOT NULL DEFAULT '{}',
    created_at          TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pg_security_audit_created ON security_audit_logs (created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id             BIGSERIAL PRIMARY KEY,
    delivery_id    TEXT NOT NULL DEFAULT '',
    event          TEXT NOT NULL DEFAULT '',
    event_type     TEXT NOT NULL DEFAULT '',
    action         TEXT NOT NULL DEFAULT '',
    repo_full_name TEXT NOT NULL DEFAULT '',
    outcome        TEXT NOT NULL DEFAULT '',
    http_status    INTEGER NOT NULL DEFAULT 0,
    duration_ms    BIGINT NOT NULL DEFAULT 0,
    message        TEXT NOT NULL DEFAULT '',
    payload_json   TEXT NOT NULL DEFAULT '',
    replayed_at    TEXT NOT NULL DEFAULT '',
    replayed_by    TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS known_repos (
    full_name           TEXT PRIMARY KEY,
    default_branch      TEXT NOT NULL DEFAULT 'main',
    default_merge_style TEXT NOT NULL DEFAULT '',
    html_url            TEXT NOT NULL DEFAULT '',
    last_seen_at        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_channels (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL UNIQUE,
    kind               TEXT NOT NULL,
    enabled            BOOLEAN NOT NULL DEFAULT TRUE,
    target_url         TEXT NOT NULL DEFAULT '',
    secret             TEXT NOT NULL DEFAULT '',
    config_json        TEXT NOT NULL DEFAULT '{}',
    events_json        TEXT NOT NULL DEFAULT '[]',
    repo_patterns_json TEXT NOT NULL DEFAULT '[]',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_deliveries (
    id             BIGSERIAL PRIMARY KEY,
    channel_id     TEXT NOT NULL DEFAULT '',
    channel_name   TEXT NOT NULL DEFAULT '',
    channel_kind   TEXT NOT NULL DEFAULT '',
    event          TEXT NOT NULL DEFAULT '',
    repo_full_name TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT '',
    http_status    INTEGER NOT NULL DEFAULT 0,
    attempts       INTEGER NOT NULL DEFAULT 1,
    error_message  TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS forge_installations (
    provider         TEXT NOT NULL,
    installation_id  BIGINT NOT NULL,
    app_id           TEXT NOT NULL DEFAULT '',
    account_login    TEXT NOT NULL DEFAULT '',
    token_expires_at TEXT NOT NULL DEFAULT '',
    updated_at       TEXT NOT NULL,
    PRIMARY KEY (provider, installation_id)
);

CREATE TABLE IF NOT EXISTS pr_stacks (
    id               TEXT PRIMARY KEY,
    repo_full_name   TEXT NOT NULL,
    root_base_branch TEXT NOT NULL,
    tip_pr_number    INTEGER NOT NULL,
    member_prs_json  TEXT NOT NULL DEFAULT '[]',
    state            TEXT NOT NULL DEFAULT 'ACTIVE',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cross_repo_dependencies (
    repo_full_name        TEXT NOT NULL,
    pr_number             INTEGER NOT NULL,
    target_repo_full_name TEXT NOT NULL,
    target_pr_number      INTEGER NOT NULL,
    created_at            TEXT NOT NULL,
    PRIMARY KEY (repo_full_name, pr_number, target_repo_full_name, target_pr_number)
);

CREATE TABLE IF NOT EXISTS ci_run_telemetry (
    id             BIGSERIAL PRIMARY KEY,
    repo_full_name TEXT NOT NULL,
    job_name       TEXT NOT NULL,
    test_name      TEXT NOT NULL DEFAULT '',
    head_sha       TEXT NOT NULL DEFAULT '',
    run_id         TEXT NOT NULL DEFAULT '',
    outcome        TEXT NOT NULL,
    observed_at    TEXT NOT NULL
);

-- Seed built-in RBAC roles & permissions idempotently.
INSERT INTO roles (id, slug, name, description, is_system, rank, created_at, updated_at) VALUES
  ('01900000-0000-7000-8000-000000000001', 'viewer', 'Viewer', 'Read-only access to dashboards, queues, repositories, policies, events, and metrics.', TRUE, 10, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'operator', 'Operator', 'Operate merge queues and manage repository enrollment in addition to read access.', TRUE, 20, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'admin', 'Administrator', 'Full administrative control including policies, system updates, and RBAC management.', TRUE, 30, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')
ON CONFLICT (id) DO NOTHING;

INSERT INTO role_permissions (role_id, capability, created_at) VALUES
  ('01900000-0000-7000-8000-000000000001', 'dashboard.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000001', 'queues.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000001', 'repos.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000001', 'policies.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000001', 'events.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000001', 'metrics.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'dashboard.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'queues.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'queues.operate', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'repos.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'repos.write', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'policies.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'events.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000002', 'metrics.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'dashboard.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'queues.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'queues.operate', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'repos.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'repos.write', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'policies.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'policies.write', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'events.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'metrics.read', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'system.update', '2026-01-01T00:00:00Z'),
  ('01900000-0000-7000-8000-000000000003', 'users.manage', '2026-01-01T00:00:00Z')
ON CONFLICT (role_id, capability) DO NOTHING;
