import { spawnSync } from 'node:child_process'
import crypto from 'node:crypto'

export const E2E_SEED_IDS = {
  viewerUserId: '0195b4e2-3d9a-7100-8000-000000000001',
  viewerSessionId: '0195b4e2-3d9a-7100-8000-000000000002',
  viewerFamilyId: '0195b4e2-3d9a-7100-8000-000000000003',
  trainSlot0Id: '0195b4e2-3d9a-7200-8000-000000000001',
  trainSlot1Id: '0195b4e2-3d9a-7200-8000-000000000002',
  bisectBatchId: '0195b4e2-3d9a-7200-8000-000000000003',
} as const

const SEED_PYTHON_SCRIPT = `
import json, sqlite3, sys
from datetime import datetime, timedelta, timezone

db_path, viewer_token_hash = sys.argv[1], sys.argv[2]
now = datetime.now(timezone.utc)
def ts(delta_min=0):
    return (now + timedelta(minutes=delta_min)).strftime('%Y-%m-%dT%H:%M:%SZ')

conn = sqlite3.connect(db_path, timeout=10.0)
conn.execute('PRAGMA busy_timeout = 5000')
conn.execute('PRAGMA foreign_keys = ON')
cur = conn.cursor()

# Configure global policy so seeded active train stays stable during E2E runs.
row = cur.execute('SELECT policy_json FROM global_policy WHERE id = 1').fetchone()
policy = json.loads(row[0]) if row else {}
policy.update({
    'enabled': True,
    'dry_run': False,
    'enrollment_mode': 'label',
    'batch_enabled': True,
    'batch_max_size': 3,
    'batch_fallback_strategy': 'bisect',
    'reconcile_active_sec': 3600,
    'reconcile_idle_sec': 3600,
    'repo_allowlist': ['acme/*'],
})
if row:
    cur.execute('UPDATE global_policy SET policy_json = ?, updated_at = ? WHERE id = 1', (json.dumps(policy), ts()))
else:
    cur.execute(
        'INSERT INTO global_policy (id, version, policy_json, updated_at) VALUES (1, 1, ?, ?)',
        (json.dumps(policy), ts()),
    )

# Known repos and runner pool
cur.executemany(
    'INSERT OR REPLACE INTO known_repos (full_name, default_branch, default_merge_style, html_url, last_seen_at) VALUES (?, ?, ?, ?, ?)',
    [
        ('acme/demo-app', 'main', 'squash', 'http://127.0.0.1/acme/demo-app', ts(-2)),
        ('acme/docs-site', 'main', 'merge', 'http://127.0.0.1/acme/docs-site', ts(-5)),
    ],
)
cur.execute(
    'INSERT OR REPLACE INTO runner_pools (name, max_active, repo_patterns_json, enabled, updated_at) VALUES (?, ?, ?, ?, ?)',
    ('fast-ci', 2, json.dumps(['acme/*']), 1, ts(-10)),
)

# Active speculative train (slot 0 WAITING_CI, slot 1 BUILDING) + bisect candidate
slot0 = '0195b4e2-3d9a-7200-8000-000000000001'
slot1 = '0195b4e2-3d9a-7200-8000-000000000002'
bisect_id = '0195b4e2-3d9a-7200-8000-000000000003'

batches = [
    (slot0, 'acme/demo-app', 'main', 'base0001', f'mq-batch-{slot0}', 410, 'http://127.0.0.1/acme/demo-app/pulls/410',
     'head410a', 'WAITING_CI', '[401,402]', '{"401":"sha401a","402":"sha402b"}', '', 'ci/test running',
     'http://127.0.0.1/acme/demo-app/actions/runs/410', ts(-12), ts(-10), ts(-1), '', '', None, 0,
     'train', '', '', 0, ''),
    (slot1, 'acme/demo-app', 'main', 'head410a', f'mq-batch-{slot1}', 411, 'http://127.0.0.1/acme/demo-app/pulls/411',
     'head411b', 'BUILDING', '[403]', '{"403":"sha403c"}', '', 'Building speculative branch',
     '', ts(-6), ts(-5), ts(-1), '', '', slot0, 1,
     'train', '', '', 0, ''),
    (bisect_id, 'acme/demo-app', 'main', 'base0001', f'mq-batch-{bisect_id}', 412, 'http://127.0.0.1/acme/demo-app/pulls/412',
     'head412c', 'WAITING_CI', '[404]', '{"404":"sha404d"}', '', 'Bisect left half verifying',
     'http://127.0.0.1/acme/demo-app/actions/runs/412', ts(-4), ts(-3), ts(-1), '', '', None, 2,
     'bisect', slot0, 'left', 1, ''),
]
cur.executemany('''
    INSERT OR REPLACE INTO queue_batches (
      id, repo_full_name, base_branch, base_sha, batch_branch, batch_pr_number, batch_pr_url,
      batch_head_sha, state, member_prs_json, member_commits_json, last_error, last_ci_summary,
      last_ci_url, created_at, state_entered_at, updated_at, completed_at, ci_observation_json,
      parent_batch_id, train_position, candidate_kind, bisect_parent_id, bisect_side, bisect_depth, lane
    ) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
''', batches)

# Active batch member PRs + waiting queued PR with depends_on + completed MERGED/EJECTED history
items = [
    ('0195b4e2-3d9a-7300-8000-000000000001', 'acme/demo-app', 401, 'main', 'feat/train-a', 'sha401a', 'base0001',
     'feat: stream cache invalidation', 'alice', 'http://127.0.0.1/acme/demo-app/pulls/401', 'WAITING_CI',
     50, '', '[]', '', 'ci/test running', '', ts(-15), ts(-10), ts(-1), ts(-12), ts(-10), '', 1, '', 0, slot0, ''),
    ('0195b4e2-3d9a-7300-8000-000000000002', 'acme/demo-app', 402, 'main', 'feat/train-b', 'sha402b', 'base0001',
     'feat: bounded retry backoff', 'bob', 'http://127.0.0.1/acme/demo-app/pulls/402', 'WAITING_CI',
     50, '', '[]', '', 'ci/test running', '', ts(-14), ts(-10), ts(-1), ts(-12), ts(-10), '', 1, '', 0, slot0, ''),
    ('0195b4e2-3d9a-7300-8000-000000000003', 'acme/demo-app', 403, 'main', 'feat/train-c', 'sha403c', 'head410a',
     'feat: speculative train slot 1', 'carol', 'http://127.0.0.1/acme/demo-app/pulls/403', 'UPDATING',
     50, '', '[]', '', 'Building speculative branch', '', ts(-8), ts(-5), ts(-1), ts(-6), '', '', 0, '', 0, slot1, ''),
    ('0195b4e2-3d9a-7300-8000-000000000004', 'acme/demo-app', 404, 'main', 'fix/bisect-left', 'sha404d', 'base0001',
     'fix: isolate flaky integration check', 'dave', 'http://127.0.0.1/acme/demo-app/pulls/404', 'WAITING_CI',
     50, '', '[]', '', 'Bisect left half verifying', '', ts(-5), ts(-3), ts(-1), ts(-4), ts(-3), '', 0, '', 0, bisect_id, ''),
    ('0195b4e2-3d9a-7300-8000-000000000005', 'acme/demo-app', 405, 'main', 'feat/dependent-pr', 'sha405e', 'base0001',
     'feat: follow-up dependent change', 'eve', 'http://127.0.0.1/acme/demo-app/pulls/405', 'WAITING_DEP',
     80, 'priority/high', '[401]', '', '', '', ts(-3), ts(-3), ts(-1), '', '', '', 0, '', 0, None, ''),
    # Completed history rows (MERGED & EJECTED) for history table + ECharts analytics
    ('0195b4e2-3d9a-7300-8000-000000000011', 'acme/demo-app', 301, 'main', 'feat/auth-hardening', 'sha301a', 'base0000',
     'feat: harden refresh cookie rotation', 'alice', 'http://127.0.0.1/acme/demo-app/pulls/301', 'MERGED',
     50, '', '[]', '', 'All checks passed', '', ts(-240), ts(-230), ts(-225), ts(-238), ts(-235), ts(-225), 2, '', 1, None, ''),
    ('0195b4e2-3d9a-7300-8000-000000000012', 'acme/demo-app', 302, 'main', 'fix/sqlite-wal', 'sha302b', 'base0000',
     'fix: wal checkpoint busy timeout', 'bob', 'http://127.0.0.1/acme/demo-app/pulls/302', 'MERGED',
     50, '', '[]', '', 'All checks passed', '', ts(-180), ts(-172), ts(-168), ts(-178), ts(-175), ts(-168), 1, '', 1, None, ''),
    ('0195b4e2-3d9a-7300-8000-000000000013', 'acme/docs-site', 303, 'main', 'docs/quickstart', 'sha303c', 'base0000',
     'docs: update deployment topology', 'carol', 'http://127.0.0.1/acme/docs-site/pulls/303', 'MERGED',
     50, '', '[]', '', 'All checks passed', '', ts(-120), ts(-115), ts(-110), ts(-119), ts(-117), ts(-110), 1, '', 1, None, ''),
    ('0195b4e2-3d9a-7300-8000-000000000014', 'acme/demo-app', 304, 'main', 'feat/broken-ci', 'sha304d', 'base0000',
     'feat: unstable integration test', 'dave', 'http://127.0.0.1/acme/demo-app/pulls/304', 'EJECTED',
     50, '', '[]', 'ci/test failed after retry', 'ci/test failed', '', ts(-95), ts(-90), ts(-85), ts(-94), ts(-92), ts(-85), 1, 'ci_failed', 0, None, ''),
    ('0195b4e2-3d9a-7300-8000-000000000015', 'acme/demo-app', 305, 'main', 'fix/conflict-pr', 'sha305e', 'base0000',
     'fix: conflicting config schema', 'eve', 'http://127.0.0.1/acme/demo-app/pulls/305', 'EJECTED',
     50, '', '[]', 'Merge conflict on config.toml', 'Conflict detected', '', ts(-65), ts(-62), ts(-60), ts(-64), '', ts(-60), 0, 'conflict', 0, None, ''),
]
cur.executemany('''
    INSERT OR REPLACE INTO queue_items (
      id, repo_full_name, pr_number, base_branch, head_branch, head_sha, base_sha,
      title, author, html_url, state, priority_weight, priority_label, depends_on_json,
      last_error, last_ci_summary, last_ci_url, enqueued_at, state_entered_at, updated_at,
      promoted_at, ci_started_at, completed_at, branch_update_count, eject_category,
      merged_by_queue, batch_id, lane
    ) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
''', items)

# Audit events driving ECharts trends, flaky jobs leaderboard, and /events page
events = [
    ('0195b4e2-3d9a-7400-8000-000000000001', 'acme/demo-app', 301, 'branch_updated', 'UPDATING', 'WAITING_CI', 'sha301a',
     'Branch updated onto main', '{}', ts(-236), '', '', ''),
    ('0195b4e2-3d9a-7400-8000-000000000002', 'acme/demo-app', 301, 'merged', 'MERGING', 'MERGED', 'sha301a',
     'Automatically merged PR #301', '{}', ts(-225), '', '', ''),
    ('0195b4e2-3d9a-7400-8000-000000000003', 'acme/demo-app', 302, 'superseded_main_ci_cancelled', 'MERGING', 'MERGED', 'sha302b',
     'Cancelled superseded main CI run', '{}', ts(-169), '', '', ''),
    ('0195b4e2-3d9a-7400-8000-000000000004', 'acme/demo-app', 302, 'merged', 'MERGING', 'MERGED', 'sha302b',
     'Automatically merged PR #302', '{}', ts(-168), '', '', ''),
    ('0195b4e2-3d9a-7400-8000-000000000005', 'acme/docs-site', 303, 'merged', 'MERGING', 'MERGED', 'sha303c',
     'Automatically merged PR #303', '{}', ts(-110), '', '', ''),
    ('0195b4e2-3d9a-7400-8000-000000000006', 'acme/demo-app', 304, 'ci_flaky_retried', 'WAITING_CI', 'WAITING_CI', 'sha304d',
     'Auto-retried 1 failed job(s) in Actions run #77 (1/2): ci / integration-flaky',
     '{"run_id":77,"attempt":1,"max_attempts":2}', ts(-88), '', 'event_msg.ci_flaky_retried',
     '{"count":"1","run":"77","attempt":"1","max":"2","jobs":"ci / integration-flaky"}'),
    ('0195b4e2-3d9a-7400-8000-000000000007', 'acme/demo-app', 304, 'ejected', 'WAITING_CI', 'EJECTED', 'sha304d',
     'Ejected PR #304 due to CI failure', '{"eject_category":"ci_failed"}', ts(-85), '', '', ''),
    ('0195b4e2-3d9a-7400-8000-000000000008', 'acme/demo-app', 305, 'ejected', 'UPDATING', 'EJECTED', 'sha305e',
     'Ejected PR #305 due to merge conflict', '{"eject_category":"conflict","conflict_files":["config.toml"]}', ts(-60), '', '', ''),
]
cur.executemany('''
    INSERT OR REPLACE INTO audit_events (
      id, repo_full_name, pr_number, kind, from_state, to_state, head_sha,
      message, details_json, created_at, actor, message_key, message_params_json
    ) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
''', events)

# Seeded webhook deliveries (accepted + invalid_signature for diagnostics & dashboard banner)
webhooks = [
    ('pull_request', 'pull_request', 'labeled', 'acme/demo-app', 'accepted', 'Enqueued PR #401', ts(-20),
     'deliv-e2e-001', 202, 14, '{"action":"labeled","number":401}'),
    ('check_run', 'check_run', 'completed', 'acme/demo-app', 'accepted', 'Evaluated check ci/test', ts(-10),
     'deliv-e2e-002', 200, 9, '{"action":"completed","check_run":{"name":"ci/test"}}'),
    ('pull_request', 'pull_request', 'synchronize', 'acme/demo-app', 'invalid_signature', 'HMAC-SHA256 mismatch', ts(-5),
     'deliv-e2e-003', 401, 2, '{}'),
]
cur.executemany('''
    INSERT INTO webhook_deliveries (
      event, event_type, action, repo_full_name, outcome, message, created_at,
      delivery_id, http_status, duration_ms, payload_json
    ) VALUES (?,?,?,?,?,?,?,?,?,?,?)
''', webhooks)

# Seeded security audit logs (validates runtime i18n interpolation & server sorting on /audit)
security_audits = [
    ('0195b4e2-3d9a-7500-8000-000000000001', 'system', 'system.update_applied', 'success',
     'user', '', 'admin', 'system_update', 'v0.30.1', '127.0.0.1', '0195b4e2-3d9a-7500-8000-000000000091',
     'Initiated self-update from v0.30.0 to v0.30.1 (operation=op-e2e-001)',
     'audit_summary.system_update_applied',
     '{"from":"v0.30.0","to":"v0.30.1","operation":"op-e2e-001"}',
     '{"from_version":"v0.30.0","target_version":"v0.30.1","operation_id":"op-e2e-001","strategy":"docker"}',
     ts(-15)),
    ('0195b4e2-3d9a-7500-8000-000000000002', 'policy', 'policy.global_updated', 'success',
     'user', '', 'admin', 'policy', 'global', '127.0.0.1', '0195b4e2-3d9a-7500-8000-000000000092',
     'Updated global policy to v1 (enabled=true, dry_run=false, batch=true)',
     'audit_summary.global_policy_updated',
     '{"version":"1","enabled":"true","dry_run":"false","batch":"true"}',
     '{"version":1,"enabled":true,"dry_run":false,"batch_enabled":true}',
     ts(-30)),
]
cur.executemany('''
    INSERT OR REPLACE INTO security_audit_logs (
      id, category, action, result, actor_type, actor_id, actor_name,
      target_type, target_id, ip_address, request_id, summary,
      summary_key, summary_params_json, metadata_json, created_at
    ) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
''', security_audits)

# Viewer user & browser refresh session for real Viewer browser RBAC tests
viewer_uid = '0195b4e2-3d9a-7100-8000-000000000001'
viewer_sid = '0195b4e2-3d9a-7100-8000-000000000002'
viewer_fam = '0195b4e2-3d9a-7100-8000-000000000003'
cur.execute('''
    INSERT OR REPLACE INTO users (
      id, username, display_name, avatar_url, email, source, external_id, role,
      disabled, created_at, updated_at, last_login_at
    ) VALUES (?, ?, ?, '', 'viewer@example.com', 'gitea_oauth', 'viewer-ext-1', 'viewer', 0, ?, ?, ?)
''', (viewer_uid, 'e2e-viewer-user', 'E2E Viewer', ts(-60), ts(-60), ts(-5)))
cur.execute('''
    INSERT OR REPLACE INTO auth_sessions (
      id, family_id, user_id, token_hash, rotated_from_id, consumed_at, revoked_at,
      expires_at, user_agent, ip, created_at, session_kind, client_name, role_cap, scopes_json
    ) VALUES (?, ?, ?, ?, NULL, '', '', ?, 'Playwright-Viewer/1.0', '127.0.0.1', ?, 'web', '', '', '[]')
''', (viewer_sid, viewer_fam, viewer_uid, viewer_token_hash, ts(24 * 60), ts(-5)))

conn.commit()
conn.close()
`

export function seedE2EDatabase(dbPath: string, viewerRefreshToken: string): void {
  const tokenHash = crypto.createHash('sha256').update(viewerRefreshToken).digest('hex')
  const res = spawnSync('python3', ['-c', SEED_PYTHON_SCRIPT, dbPath, tokenHash], {
    encoding: 'utf8',
  })
  if (res.status !== 0) {
    throw new Error(`Failed to seed E2E SQLite database: ${res.stderr || res.stdout}`)
  }
}
