# Enterprise Operations Guide (Rules Engine, OpenTelemetry, Offsite Backups, HA & ChatOps)

This guide documents MergeRail's P2 operational capabilities: conditional `[[rules]]` with `CODEOWNERS`, OpenTelemetry tracing & SLO Prometheus histograms, streaming SIEM audit export, AES-256-GCM encrypted offsite backups, multi-replica single-writer fencing with optional PostgreSQL storage, and two-way ChatOps.

## 1. Conditional Branch / Path / CODEOWNERS `[[rules]]` Engine

Ordered `[[rules]]` can be declared in global policy, per-repository overrides, or repository `.gitea/merge-queue.toml` / `.github/merge-queue.toml`.

### Matchers (logical AND within a rule)

- `base_branches`: glob patterns against the PR base branch (e.g. `main`, `release/*`).
- `paths`: glob patterns against changed file paths (supports `**`, e.g. `infra/**`, `backend/**/*.sql`).
- `labels`: case-insensitive match against PR labels.
- `codeowners`: case-insensitive match against owners resolved from repository `CODEOWNERS` (`.gitea/CODEOWNERS`, `.github/CODEOWNERS`, `CODEOWNERS`, `docs/CODEOWNERS`, last-match-wins).

### Actions (ordered evaluation)

- `priority_weight`: override PR priority weight (last matching rule wins).
- `lane`: assign PR to a named lane (`shared` or configured lane; last matching rule wins).
- `extra_approvals`: add required approvals on top of branch protection (summed across matched rules, capped at 20).
- `required_checks`: append additional required CI check contexts (unioned across matched rules).
- `auto_hold` + `auto_hold_reason`: hold matching PRs before batch promotion (last matching rule wins).
- `freeze_override`: allow matching PRs to bypass an active merge freeze window (last matching rule wins).

### Dry-Run Evaluation

- **HTTP API**: `POST /api/v1/policies/rules/evaluate`
- **CLI**: `mergerail policy rules-eval --repo owner/repo --base-branch release/1.0 --changed-files infra/main.tf --labels urgent`
- **MCP**: `mq_evaluate_policy_rules`
- **UI**: **Policies -> Test Rules** dialog and **Repository Overrides -> Conditional Policy Rules** editor.

## 2. OpenTelemetry Tracing, SLO Histograms & Streaming SIEM Export

### OpenTelemetry Tracing (Opt-In)

Configure via environment variables:

- `MERGERAIL_OTEL_ENABLED=true`
- `MERGERAIL_OTEL_PROTOCOL=otlphttp` (or `stdout`)
- `MERGERAIL_OTEL_ENDPOINT=http://otel-collector:4318/v1/traces`
- `MERGERAIL_OTEL_SERVICE_NAME=mergerail`
- `MERGERAIL_OTEL_SAMPLE_RATE=1.0`

When enabled, MergeRail propagates W3C `traceparent` / `tracestate` headers across HTTP requests, inbound webhooks, scheduler tick/batch/merge cycles, and outbound forge API calls.

### SLO Prometheus Histograms (`/metrics`)

- `mergerail_queue_wait_seconds` — PR queue wait latency until verification starts.
- `mergerail_ci_duration_seconds` — CI verification duration per merge attempt.
- `mergerail_time_to_merge_seconds` — end-to-end latency from enqueue to merge.
- `mergerail_webhook_processing_seconds` — inbound webhook ingestion and dispatch duration.

### Streaming SIEM Audit Export

- **HTTP API**: `GET /api/v1/audit-logs/export?format=jsonl|csv&since=...&until=...` (streams rows with `Content-Disposition: attachment`).
- **CLI**: `mergerail audit export --format jsonl --since 2026-04-01T00:00:00Z --out audit.jsonl`
- **MCP**: `mq_export_audit_logs`
- **UI**: **Security Audit -> Export JSONL / Export CSV** toolbar actions.

## 3. Cron Encrypted Offsite Backups & Verified Restore

MergeRail encrypts backup archives client-side using **AES-256-GCM envelope encryption** (HKDF-SHA256 KEK + random 256-bit DEK + authenticated metadata AAD) before uploading to S3/Cloudflare R2 (SigV4), WebDAV, or a mounted local directory.

### Configuration

- `MERGERAIL_OFFSITE_BACKUP_ENABLED=true`
- `MERGERAIL_OFFSITE_BACKUP_PROVIDER=s3|r2|webdav|local`
- `MERGERAIL_OFFSITE_BACKUP_ENDPOINT=...`
- `MERGERAIL_OFFSITE_BACKUP_BUCKET=...` (for `s3`/`r2`)
- `MERGERAIL_OFFSITE_BACKUP_REGION=auto`
- `MERGERAIL_OFFSITE_BACKUP_PREFIX=mergerail-backups`
- `MERGERAIL_OFFSITE_BACKUP_ACCESS_KEY=...`
- `MERGERAIL_OFFSITE_BACKUP_SECRET_KEY=...`
- `MERGERAIL_OFFSITE_BACKUP_ENCRYPTION_KEY=...` (required when enabled)
- `MERGERAIL_OFFSITE_BACKUP_SCHEDULE="0 3 * * *"` (UTC 5-field cron, `@hourly`/`@daily`/`@weekly`, or Go duration)
- `MERGERAIL_OFFSITE_BACKUP_RETENTION_COUNT=14`

### Operations

- **HTTP API**: `GET /api/v1/system/backups/offsite`, `POST /api/v1/system/backups/offsite/push`, `POST /api/v1/system/backups/offsite/restore`
- **CLI**: `mergerail backup offsite list`, `mergerail backup offsite push`, `mergerail backup offsite restore --key <key> --verify-only`
- **MCP**: `mq_list_offsite_backups`, `mq_push_offsite_backup`, `mq_restore_offsite_backup`
- **UI**: **Settings -> Maintenance -> Encrypted Offsite Backups**

## 4. High Availability: Single-Writer Fencing Leases & Optional PostgreSQL Store

### Single-Writer Fencing (`instance_leases`)

Migration `025_instance_leases_and_p2.sql` adds the `instance_leases` table (`lease_key`, `holder_id`, `fencing_token`, `expires_at`, `updated_at`). When the scheduler engine starts, each replica acquires or renews the `scheduler:leader` lease with a monotonic `fencing_token` (TTL configured via `MERGERAIL_LEASE_TTL_SEC`, default `30`s). Standby replicas automatically skip reconcile ticks until the leader expires, enabling safe active-passive failover.

### Optional PostgreSQL HA Store

SQLite remains the default zero-dependency single-binary store. For multi-replica HA deployments, opt into PostgreSQL:

- `MERGERAIL_STORAGE_DRIVER=postgres`
- `MERGERAIL_POSTGRES_DSN=postgres://user:pass@host:5432/mergerail?sslmode=require`

Run PostgreSQL integration tests by exporting `MERGERAIL_TEST_POSTGRES_DSN` before running `go test -race ./internal/store/postgres/...`.

## 5. Two-Way ChatOps & Alert Hygiene

### Providers & Alert Hygiene

Notification channels now support **PagerDuty Events v2** (`pagerduty`), **Microsoft Teams Adaptive Cards** (`msteams`), and **WeCom** (`wecom`), in addition to Slack, Discord, Feishu, DingTalk, Telegram, SMTP, and Generic Webhook.

Per-channel `config` supports:

- `dedup_window_sec`: suppresses identical `(channel, event, repo, pr)` alerts within the window.
- `cooldown_sec`: rate-limits channel dispatches per event/repo.
- `digest_interval_sec`: batches repeated alerts into periodic digest summaries.
- `chatops_interactive`: attaches interactive Hold / Unhold / Retry / Dequeue buttons on Slack and Feishu notifications.

### Signed Interactive Callbacks

- **Slack**: `POST /api/v1/chatops/slack/interactions` (verifies `X-Slack-Request-Timestamp` + `X-Slack-Signature` HMAC-SHA256 `v0=...` with replay window).
- **Feishu / Lark**: `POST /api/v1/chatops/feishu/interactions` (verifies `X-Lark-Request-Timestamp` + `X-Lark-Request-Nonce` + `X-Lark-Signature` SHA-256 and supports URL challenge handshake).
- **Status**: `GET /api/v1/chatops/status`, CLI `mergerail notify chatops-status`, MCP `mq_get_chatops_status`, UI **Settings -> Notifications -> Two-Way ChatOps**.

Configure via:

- `MERGERAIL_CHATOPS_SLACK_SIGNING_SECRET`
- `MERGERAIL_CHATOPS_FEISHU_SIGNING_SECRET` / `MERGERAIL_CHATOPS_FEISHU_VERIFICATION_TOKEN`
- `MERGERAIL_CHATOPS_ALLOWED_USERS` (comma-separated allowlist of immutable provider user IDs such as Slack `U...` or Feishu `ou_...`; fails closed when empty)
- `MERGERAIL_CHATOPS_REPLAY_WINDOW_SEC` (default `300`)

Every interactive action (`hold`, `unhold`, `retry`, `dequeue`) writes an immutable `repo.chatops_action` security audit log entry.
