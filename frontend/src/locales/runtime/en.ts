export const RUNTIME_MESSAGES_EN = {
  // Security audit summaries (audit_summary.*)
  'audit_summary.admin_token_login': 'Signed in via MERGERAIL_ADMIN_TOKEN (dual-token session issued)',
  'audit_summary.api_token_created': 'Created service API token "{name}" ({prefix}..., role={role})',
  'audit_summary.api_token_revoked': 'Revoked service API token {id}',
  'audit_summary.api_token_rotated': 'Rotated service API token "{name}" ({old_prefix}... -> {new_prefix}...)',
  'audit_summary.batch_prereqs_enabled': 'Enabled batch-mode merge prerequisites for {repo}',
  'audit_summary.chatops_action': 'Executed {provider} ChatOps action {action} on {repo} #{pr} by {user}',
  'audit_summary.cli_approved':
    'Approved CLI session for "{client}" (mode={mode}, role={role}, ttl={ttl_days}d, scopes={scopes})',
  'audit_summary.cli_denied': 'Denied CLI authorization request {id} for "{client}"',
  'audit_summary.cli_exchanged': 'Issued CLI session {family} for "{client}" (mode={mode}, role={role}, ip={ip})',
  'audit_summary.diagnostics_bundle_created': 'Generated redacted diagnostic bundle (window={window}, repo={repo})',
  'audit_summary.global_policy_updated':
    'Updated global policy to v{version} (enabled={enabled}, dry_run={dry_run}, batch={batch})',
  'audit_summary.login_failed': 'Sign-in failed (method={method}, reason={reason})',
  'audit_summary.logout': 'Signed out and revoked session family {family}',
  'audit_summary.mcp_approved':
    'Approved MCP OAuth session for "{client}" (role={role}, ttl={ttl_days}d, scopes={scopes})',
  'audit_summary.mcp_client_registered': 'Registered MCP OAuth client "{client}" ({client_id})',
  'audit_summary.mcp_denied': 'Denied MCP OAuth authorization request {id} for "{client}"',
  'audit_summary.mcp_exchanged':
    'Issued MCP OAuth session {family} for "{client}" (role={role}, resource={resource}, ip={ip})',
  'audit_summary.naming_updated': 'Updated {target} naming templates ({slots})',
  'audit_summary.notify_channel_created': 'Created notification channel "{name}" ({kind})',
  'audit_summary.notify_channel_deleted': 'Deleted notification channel "{name}" ({kind})',
  'audit_summary.notify_channel_updated': 'Updated notification channel "{name}" ({kind}, enabled={enabled})',
  'audit_summary.notify_legacy_migrated':
    'Migrated legacy webhook into notification channel "{name}" and cleared legacy settings',
  'audit_summary.oauth_login': 'Signed in via {forge} OAuth2 ({role})',
  'audit_summary.offsite_backup_keys_rotated':
    'Rotated offsite backup keys (dry_run={dry_run}, key_id={key_id}, rotated={rotated}/{scanned})',
  'audit_summary.offsite_backup_pushed': 'Uploaded encrypted offsite backup {key} to {provider} ({size} bytes)',
  'audit_summary.offsite_backup_restored':
    'Verified offsite backup {key} (verify_only={verify_only}, quick_check={quick_check})',
  'audit_summary.passkey_clone_warning': 'Passkey "{name}" triggered authenticator clone warning during sign-in',
  'audit_summary.passkey_deleted': 'Deleted passkey {id}',
  'audit_summary.passkey_login': 'Signed in via Passkey "{name}" ({role})',
  'audit_summary.passkey_registered': 'Registered passkey "{name}"',
  'audit_summary.passkey_renamed': 'Renamed passkey {id} to "{name}"',
  'audit_summary.pool_deleted': 'Deleted runner pool "{pool}"',
  'audit_summary.pool_updated': 'Saved runner pool "{pool}" (max_active={max_active}, enabled={enabled})',
  'audit_summary.pr_command_denied':
    'Denied PR command /mergerail {command} on {repo} #{pr} by {actor} (permission={permission})',
  'audit_summary.pr_command_executed': 'Executed PR command /mergerail {command} on {repo} #{pr} by {actor}',
  'audit_summary.pr_command_failed': 'PR command /mergerail {command} on {repo} #{pr} by {actor} failed: {error}',
  'audit_summary.queue_rerun_failed': 'Triggered rerun of failed CI jobs for {repo} #{pr}',
  'audit_summary.repo_linked': 'Linked repository {repo}',
  'audit_summary.repo_override_deleted': 'Deleted repository policy override for {repo}',
  'audit_summary.repo_override_updated': 'Updated repository policy override for {repo}',
  'audit_summary.repo_paused': 'Paused merge queue for {repo}',
  'audit_summary.repo_resumed': 'Resumed merge queue for {repo}',
  'audit_summary.repo_revert_created': 'Created revert PR #{pr} for {repo} commit {sha}',
  'audit_summary.repo_unlinked': 'Unlinked repository {repo}',
  'audit_summary.role_created': 'Created custom role {slug} ({name}) with {count} permissions',
  'audit_summary.role_deleted': 'Deleted custom role {slug} ({name})',
  'audit_summary.role_modified': 'Updated role {slug} ({name}, rank={rank})',
  'audit_summary.role_permissions_updated': 'Updated permissions for role {slug} ({count} capabilities)',
  'audit_summary.role_updated': 'Updated user {username} to role={role}, disabled={disabled}',
  'audit_summary.security_audit_exported': 'Exported security audit logs as {format} ({filename})',
  'audit_summary.session_revoked': 'Revoked session family {family}',
  'audit_summary.system_backup_created': 'Created SQLite backup {filename}',
  'audit_summary.system_settings_updated':
    'Updated system settings to v{version} (log_level={log_level}, channel={channel})',
  'audit_summary.system_update_applied': 'Triggered system update ({from} -> {to}, operation={operation})',
  'audit_summary.token_replay_revoked': 'Revoked {kind} session family {family} after refresh token replay from {ip}',
  'audit_summary.updater_self_update_applied':
    'Initiated updater sidecar self-update ({from} -> {to}, operation={operation})',
  'audit_summary.user_created': 'Created user {username} with role={role}',
  'audit_summary.user_deleted': 'Deleted user {username} (role={role})',
  'audit_summary.webhook_delivery_replayed': 'Replayed inbound webhook delivery #{id} ({event}, {repo})',

  // CI evaluation & observation summaries (ci.*)
  'ci.actions_run_concluded': 'Actions run #{run} ({path}) concluded with {conclusion}',
  'ci.actions_run_concluded_quoted': 'Actions run #{run} concluded with "{conclusion}"',
  'ci.actions_run_status': 'Actions run #{run} is {status}',
  'ci.actions_run_still': 'Actions run #{run} still {status}',
  'ci.all_checks_passed': 'All {count} check(s) passed',
  'ci.all_required_actions_verified': 'All {count} required Actions checks verified for PR #{pr}',
  'ci.all_required_checks_passed': 'All {count} required check(s) passed',
  'ci.batch_waiting_ci': '[{ref}] Waiting for batch PR #{pr} CI',
  'ci.check_failed': 'Check "{check}" failed ({status})',
  'ci.check_status': 'Check "{check}" is {status}',
  'ci.checks_in_progress': '{count} check(s) in progress',
  'ci.early_job_failed': 'Job {jobs} failed in Actions run #{run} (cancelled early)',
  'ci.missing_verified_actions_run': 'Missing verified Actions run for required check "{check}"',
  'ci.no_checks_appeared': 'No CI checks appeared',
  'ci.prefixed_summary': '[{ref}] {summary}',
  'ci.required_check_failed': 'Required Actions check "{check}" failed',
  'ci.required_checks_missing': 'Missing required check(s): {checks}',
  'ci.train_waiting_predecessor': '[Train #{position}] CI passed; waiting for predecessor',
  'ci.waiting_checks_appear': 'Waiting for CI checks to appear...',
  'ci.waiting_for_runner': 'Waiting for CI runner ({seconds}s)',
  'ci.waiting_required_checks': 'Waiting for required check(s): {checks}',
  'ci.waiting_verified_actions_run': 'Waiting for verified Actions run for "{check}"',

  // Queue item diagnostic evidence (diag.*)
  'diag.candidate_confirmation_pending': 'Candidate merge confirmation pending from Forge ({detail})',
  'diag.ejection_classified': 'Ejection category: {category} ({detail})',
  'diag.event_transition': 'Event {event_kind}: {from_state} → {to_state}',
  'diag.merge_confirmation_pending': 'Merge write pending PR readback ({detail})',
  'diag.runner_pool_full': 'Runner pool "{pool}" is at capacity ({active}/{max_active})',
  'diag.terminal_state_reached': 'Reached terminal state: {state}',
  'diag.unknown_blocker': 'Current blocker requires observation ({detail})',
  'diag.waiting_dependencies': 'Waiting for dependency PRs to merge: {deps}',

  // Queue lifecycle event messages (event_msg.*)
  'event_msg.author_push_limit_requeued':
    'Author pushed {count} times while active (limit {limit}); moved to queue tail',
  'event_msg.author_push_requeued': 'Author pushed new commit {sha}; moved to queue tail',
  'event_msg.author_push_reverify': 'Detected new commit {sha} ({count}/{limit}); resetting CI wait',
  'event_msg.base_drifted_before_merge': 'Base branch {base} advanced before merge; re-syncing',
  'event_msg.base_retargeted': 'PR target changed; returning to the queue',
  'event_msg.batch_aborted': 'Candidate aborted: {reason}',
  'event_msg.batch_ci_passed': 'Candidate {ref} passed CI: {summary}',
  'event_msg.batch_conflict_ejected': 'Ejected PR #{pr} during {ref} construction due to Git conflict: {reason}',
  'event_msg.batch_created': 'Included in {ref} (PR #{pr} @ {sha})',
  'event_msg.batch_fallback': 'Candidate {ref} ({prs}) failed ({reason}); falling back to {strategy}',
  'event_msg.batch_member_changed': 'Candidate {ref} landed before member head or target could be confirmed',
  'event_msg.batch_member_deferred':
    'Deferred PR #{pr} from {ref} due to conflict with unmerged predecessor ({reason})',
  'event_msg.batch_merged': 'Merged {ref} ({prs}) via fast-forward-only (sha={sha})',
  'event_msg.batch_preempted': 'Preempted {ref} for urgent PR #{pr}',
  'event_msg.batch_timeout_retry':
    'Candidate {ref} ({prs}) CI timed out ({reason}); requeuing for retry without bisecting',
  'event_msg.behind_base': 'PR is behind {base} ({sha}); updating branch',
  'event_msg.branch_updated': 'Updated PR branch with {base} ({sha}); waiting for CI',
  'event_msg.candidate_ci_cancelled': 'Cancelled obsolete candidate Actions run #{run}',
  'event_msg.ci_early_fail_fast': 'Cancelled Actions run #{run} early after job failure: {jobs}',
  'event_msg.ci_flaky_retried': 'Auto-retried {count} failed job(s) in Actions run #{run} ({attempt}/{max}): {jobs}',
  'event_msg.conflict_auto_resolve': 'Attempting automated conflict resolution via {resolver}',
  'event_msg.dependencies_changed': 'PR dependencies changed during verification',
  'event_msg.dependencies_satisfied': 'All Depends-On pull requests merged',
  'event_msg.dry_run_requeued': 'Released the serial slot for dry-run observation',
  'event_msg.ejected_merge_conflict': 'Merge conflict against {base} ({file_count} files)',
  'event_msg.ejected_merge_conflict_generic': 'Merge conflict against {base} ({ref})',
  'event_msg.enqueued': 'Enqueued PR #{pr} ({title}) with priority {priority}',
  'event_msg.head_drifted_before_merge': 'PR head SHA changed before merge; returning to CI verification',
  'event_msg.main_ci_cancelled':
    'Cancelled intermediate {base} push run #{run} ({path}) while queue still has waiting PRs',
  'event_msg.main_ci_failed': 'Main branch {branch} CI run #{run} ({path}) failed; auto-paused merge queue',
  'event_msg.main_ci_recovered': 'Main branch {branch} CI run #{run} ({path}) recovered; auto-resumed merge queue',
  'event_msg.manual_promote': 'Manually promoted to queue head',
  'event_msg.manual_rerun_failed': 'Manually triggered rerun of failed jobs in Actions run #{run} for PR #{pr}',
  'event_msg.manual_retry': 'Manually retried and re-enqueued',
  'event_msg.merge_head_drift': 'Optimistic head_commit_id check rejected stale merge; re-verifying new commit',
  'event_msg.merged': 'Merged PR #{pr} (merge_sha={sha})',
  'event_msg.merged_externally': 'PR was merged outside the merge queue',
  'event_msg.pr_command_hold': 'Held PR #{pr} with label "{label}" via PR command',
  'event_msg.pr_command_unhold': 'Removed hold labels from PR #{pr} via PR command',
  'event_msg.promoted_to_head': 'Promoted to active queue head',
  'event_msg.queued_pr_ci_cancelled':
    'Cancelled preempted PR #{pr} CI run #{run} ({path}) while active head/batch holds {base}',
  'event_msg.queued_pr_ci_retriggered': 'Retriggered previously preempted CI run #{run} ({path}) for promoted PR #{pr}',
  'event_msg.revert_pr_created': 'Created revert PR #{pr} for commit {sha}',
  'event_msg.train_promoted':
    'Promoted {ref} ({prs}) from train slot {from_slot} to slot {to_slot} after predecessor merged ({sha})',
  'event_msg.up_to_date': 'PR is already up to date with {base}; evaluating CI',
  'event_msg.up_to_date_ci_retriggered': 'PR is already up to date with {base}; retriggered previously preempted CI',
  'event_msg.verified_candidate_drifted': 'Base or PR head changed; verifying the new candidate',
  'event_msg.verified_candidate_requires_build': 'PR does not descend from the base on its first-parent chain',
  'event_msg.verified_checks_changed': 'Waiting for current verification evidence',

  // Queue / batch last_error messages (queue_err.*)
  'queue_err.merge_rejected': 'Merge rejected by Gitea: {detail}',
  'queue_err.merge_write_pending_candidate_readback': 'Merge write pending candidate PR readback',
  'queue_err.merge_write_pending_readback': 'Merge write pending PR readback',
  'queue_err.raw_detail': '{detail}',

  // Diagnostic recommendations (rec.*)
  'rec.api_token_expiring.title': 'Service API token(s) expiring within 14 days',
  'rec.api_token_expiring.message': '{count} active API token(s) expire within {days} day(s): {tokens}.',
  'rec.api_token_expiring.action':
    'Rotate expiring API tokens from an interactive browser session in the Access settings console before expiration.',
  'rec.batch_disabled_on_compatible_repo.title': 'Speculative batching is disabled on a compatible repository',
  'rec.batch_disabled_on_compatible_repo.message':
    '{repo} satisfies all speculative batch prerequisites (FF-only, manual merge, autodetect) while batch_enabled=false.',
  'rec.batch_disabled_on_compatible_repo.action':
    'Enable speculative batching via `mergerail policy set --batch-enabled true --batch-max-size 3 --batch-min-wait 45` to coalesce bursts into single CI runs.',
  'rec.batch_zero_hits.title': 'Speculative batching is enabled with zero merged batches',
  'rec.batch_zero_hits.message':
    '{merged} PR(s) merged in window {window} while batches_merged=0; PRs are arriving serially or at depth <= 2 outside batch_min_wait_sec ({wait_sec}s).',
  'rec.batch_zero_hits.action':
    'Increase `batch_min_wait_sec` (e.g. 45s) for rapid bursts, or enable speculative pipelining (`merge_method=fast-forward-only`, `speculative_depth=2`) when your runner pool has spare capacity.',
  'rec.dry_run_global.title': 'Global dry-run mode is active',
  'rec.dry_run_global.message':
    'Merge queue is running in dry-run mode; branches are not updated and pull requests are not merged automatically.',
  'rec.dry_run_global.action':
    'Set global dry_run=false via `mergerail policy set --dry-run false` once verification is complete.',
  'rec.dry_run_repo.title': 'Repository dry-run override is active',
  'rec.dry_run_repo.message': '{repo} has dry_run=true in its repository override; PRs will not be merged.',
  'rec.dry_run_repo.action': 'Disable dry-run override for {repo} when ready for automated merges.',
  'rec.external_bypass_detected.title': 'Pull requests are bypassing the merge queue',
  'rec.external_bypass_detected.message':
    '{external} PR(s) were merged externally vs {queue} merged by queue (automation rate {rate}%).',
  'rec.external_bypass_detected.action':
    'Route PR merges through the merge queue (prefer auto_ready mode and block admin merge override on protected branches).',
  'rec.missing_branch_protection.title': 'Default branch lacks branch protection',
  'rec.missing_branch_protection.message':
    '{repo} ({branch}) has no matching branch protection rule; required status checks and outdated-branch blocking cannot be enforced.',
  'rec.missing_branch_protection.action':
    'Configure a branch protection rule for {branch} on {repo} with status checks and BlockOnOutdatedBranch enabled.',
  'rec.outdated_branch_not_blocked.title': 'Branch protection does not block outdated PR branches',
  'rec.outdated_branch_not_blocked.message':
    '{repo} ({branch}) allows merging stale PRs without rebasing/updating onto the latest base commit.',
  'rec.outdated_branch_not_blocked.action': "Enable block_on_outdated_branch on {repo}'s branch protection rule.",
  'rec.queued_pr_ci_cancellation_disabled.title': 'Preempted queued PR CI cancellation is disabled',
  'rec.queued_pr_ci_cancellation_disabled.message':
    'Waiting PRs continue consuming CI runner slots while an active head or batch is already testing on the same base branch.',
  'rec.queued_pr_ci_cancellation_disabled.action':
    'Enable `cancel_queued_pr_ci` via `mergerail policy set --cancel-queued-pr-ci true` to prioritize active queue verification.',
  'rec.runner_queue_backlog_high.title': 'High Forge Actions waiting job backlog',
  'rec.runner_queue_backlog_high.message':
    '{waiting} Actions job(s) are waiting for runners (oldest wait {max_wait}s, {running} running).',
  'rec.runner_queue_backlog_high.action_disabled':
    'Enable adaptive runner backpressure via `mergerail policy set --runner-backpressure-enabled true` so speculative slots do not starve the head PR.',
  'rec.runner_queue_backlog_high.action_enabled':
    'Inspect waiting job pressure via `mergerail runners list`, scale runner capacity, or tune `runner_backpressure_waiting_threshold`.',
  'rec.runners_all_offline.title': 'All registered Forge Actions runners are offline',
  'rec.runners_all_offline.message':
    '{offline} registered runner(s) are offline ({stale} stale >24h) and 0 are online.',
  'rec.runners_all_offline.action': 'Check runner host services and inspect live status with `mergerail runners list`.',
  'rec.runners_stale_offline.title': 'Stale offline Forge runners detected',
  'rec.runners_stale_offline.message': '{stale} registered runner(s) have been offline for more than 24 hours.',
  'rec.runners_stale_offline.action':
    'Inspect stale runners via `mergerail runners list` and prune decommissioned runner registrations on your Forge.',
  'rec.webhook_signature_failures.title': 'Webhook HMAC signature failures detected',
  'rec.webhook_signature_failures.message': '{count} webhook delivery(ies) failed HMAC verification in the last 24h.',
  'rec.webhook_signature_failures.action':
    'Verify that your forge webhook secret matches MERGERAIL_WEBHOOK_SECRET on the MergeRail server.',
} as const satisfies Record<string, string>
