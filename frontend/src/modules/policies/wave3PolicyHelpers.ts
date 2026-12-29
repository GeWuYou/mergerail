import type { GlobalPolicy, QuarantinedCheck, RepoOverride } from '@/api/client'
import type { getMessages } from '@/locales'

export type TriSelectValue = 'inherit' | 'true' | 'false'

export function csvToList(v: string): string[] {
  return v
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
}

export function triBoolToSelect(val: boolean | null | undefined): TriSelectValue {
  if (val === true) return 'true'
  if (val === false) return 'false'
  return 'inherit'
}

export interface Wave3OverrideDraft {
  prCommitStatusEnabled: TriSelectValue
  prCommitStatusContext: string
  preEnqueueRequiredChecks: string[]
  queueRequiredChecks: string[]
  requireCodeownersApproval: TriSelectValue
  dismissStaleApprovalsOnHeadChange: TriSelectValue
  codeownersTeamMembers: Record<string, string>
  autoPauseOnRedMain: TriSelectValue
  autoResumeOnGreenMain: TriSelectValue
  redMainWorkflows: string[]
  priorityAgingSecPerPoint: string
  maxPreemptionsPerPR: string
  quarantinedChecks: QuarantinedCheck[]
}

export const EMPTY_WAVE3_OVERRIDE_DRAFT: Wave3OverrideDraft = {
  prCommitStatusEnabled: 'inherit',
  prCommitStatusContext: '',
  preEnqueueRequiredChecks: [],
  queueRequiredChecks: [],
  requireCodeownersApproval: 'inherit',
  dismissStaleApprovalsOnHeadChange: 'inherit',
  codeownersTeamMembers: {},
  autoPauseOnRedMain: 'inherit',
  autoResumeOnGreenMain: 'inherit',
  redMainWorkflows: [],
  priorityAgingSecPerPoint: '',
  maxPreemptionsPerPR: '',
  quarantinedChecks: [],
}

export function numberMapToStringMap(weights?: Record<string, number> | null): Record<string, string> {
  if (!weights) return {}
  return Object.fromEntries(
    Object.entries(weights)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([k, v]) => [k, String(v)]),
  )
}

export function parseWeightStringMap(
  entries: Readonly<Record<string, string>>,
  opts: { min?: number; max?: number; caseInsensitive?: boolean; maxEntries?: number } = {},
): { ok: true; value: Record<string, number> } | { ok: false } {
  const out: Record<string, number> = {}
  const seen = new Set<string>()
  const sorted = Object.entries(entries).sort(([a], [b]) => a.localeCompare(b))
  if (opts.maxEntries !== undefined && sorted.length > opts.maxEntries) return { ok: false }
  for (const [rawKey, rawVal] of sorted) {
    const key = rawKey.trim()
    const numStr = rawVal.trim()
    if (!key || !/^-?\d+$/.test(numStr)) return { ok: false }
    const num = Number(numStr)
    if (opts.min !== undefined && num < opts.min) return { ok: false }
    if (opts.max !== undefined && num > opts.max) return { ok: false }
    const normKey = opts.caseInsensitive ? key.toLowerCase() : key
    if (seen.has(normKey)) return { ok: false }
    seen.add(normKey)
    out[key] = num
  }
  return { ok: true, value: out }
}

export function teamMembersToStringMap(teams?: Record<string, string[]> | null): Record<string, string> {
  if (!teams) return {}
  return Object.fromEntries(
    Object.entries(teams)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([team, members]) => [team, members.join(', ')]),
  )
}

export function parseTeamMembersStringMap(entries: Readonly<Record<string, string>>): Record<string, string[]> {
  const out: Record<string, string[]> = {}
  for (const [rawTeam, rawMembers] of Object.entries(entries).sort(([a], [b]) => a.localeCompare(b))) {
    const team = rawTeam.trim()
    if (!team) continue
    const members = csvToList(rawMembers)
    if (members.length > 0) {
      out[team] = members
    }
  }
  return out
}

export function validateAuthorKey(
  key: string,
  allKeys: readonly string[],
  wave3Msg: ReturnType<typeof getMessages>['wave3'],
): string | null {
  const norm = key.trim().toLowerCase()
  if (!norm) return null
  let count = 0
  for (const k of allKeys) {
    if (k.trim().toLowerCase() === norm) count += 1
  }
  return count > 1 ? wave3Msg.kvDuplicateAuthor.replace('{key}', key.trim()) : null
}

export function validateAuthorWeightValue(
  value: string,
  wave3Msg: ReturnType<typeof getMessages>['wave3'],
): string | null {
  const trimmed = value.trim()
  if (!/^\d+$/.test(trimmed)) return wave3Msg.kvAuthorRangeError
  const num = Number(trimmed)
  return num >= 0 && num <= 1000 ? null : wave3Msg.kvAuthorRangeError
}

export function validateTeamMembersValue(
  value: string,
  wave3Msg: ReturnType<typeof getMessages>['wave3'],
): string | null {
  return csvToList(value).length > 0 ? null : wave3Msg.kvMembersRequired
}

function selectToTriBool(val: TriSelectValue): boolean | null {
  return val === 'inherit' ? null : val === 'true'
}

function parseOptInt(raw: string): number | null {
  if (raw.trim() === '') return null
  const n = Number(raw)
  return Number.isFinite(n) ? n : null
}

export function populateWave3OverrideDraft(ov: RepoOverride): Wave3OverrideDraft {
  const optNum = (v: number | null | undefined) => (v !== null && v !== undefined ? String(v) : '')
  return {
    prCommitStatusEnabled: triBoolToSelect(ov.pr_commit_status_enabled),
    prCommitStatusContext: ov.pr_commit_status_context ?? '',
    preEnqueueRequiredChecks: [...(ov.pre_enqueue_required_checks ?? [])],
    queueRequiredChecks: [...(ov.queue_required_checks ?? [])],
    requireCodeownersApproval: triBoolToSelect(ov.require_codeowners_approval),
    dismissStaleApprovalsOnHeadChange: triBoolToSelect(ov.dismiss_stale_approvals_on_head_change),
    codeownersTeamMembers: teamMembersToStringMap(ov.codeowners_team_members),
    autoPauseOnRedMain: triBoolToSelect(ov.auto_pause_on_red_main),
    autoResumeOnGreenMain: triBoolToSelect(ov.auto_resume_on_green_main),
    redMainWorkflows: [...(ov.red_main_workflows ?? [])],
    priorityAgingSecPerPoint: optNum(ov.priority_aging_sec_per_point),
    maxPreemptionsPerPR: optNum(ov.max_preemptions_per_pr),
    quarantinedChecks: (ov.quarantined_checks ?? []).map((q) => ({ ...q })),
  }
}

export function buildWave3OverridePayload(draft?: Wave3OverrideDraft): Partial<RepoOverride> {
  if (!draft) return {}
  const teams = parseTeamMembersStringMap(draft.codeownersTeamMembers)
  const trimmedCtx = draft.prCommitStatusContext.trim()
  return {
    pr_commit_status_enabled: selectToTriBool(draft.prCommitStatusEnabled),
    pr_commit_status_context: trimmedCtx || undefined,
    pre_enqueue_required_checks: draft.preEnqueueRequiredChecks.length > 0 ? draft.preEnqueueRequiredChecks : undefined,
    queue_required_checks: draft.queueRequiredChecks.length > 0 ? draft.queueRequiredChecks : undefined,
    require_codeowners_approval: selectToTriBool(draft.requireCodeownersApproval),
    dismiss_stale_approvals_on_head_change: selectToTriBool(draft.dismissStaleApprovalsOnHeadChange),
    codeowners_team_members: Object.keys(teams).length > 0 ? teams : null,
    auto_pause_on_red_main: selectToTriBool(draft.autoPauseOnRedMain),
    auto_resume_on_green_main: selectToTriBool(draft.autoResumeOnGreenMain),
    red_main_workflows: draft.redMainWorkflows.length > 0 ? draft.redMainWorkflows : undefined,
    priority_aging_sec_per_point: parseOptInt(draft.priorityAgingSecPerPoint),
    max_preemptions_per_pr: parseOptInt(draft.maxPreemptionsPerPR),
    quarantined_checks: draft.quarantinedChecks.length > 0 ? draft.quarantinedChecks : undefined,
  }
}

export function normalizeWave3GlobalFields(policy: GlobalPolicy, teamMembersOverride?: Record<string, string[]>) {
  const teams = teamMembersOverride ?? policy.codeowners_team_members ?? {}
  const sortedTeams = Object.fromEntries(
    Object.entries(teams)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([k, v]) => [k, [...v]]),
  )
  return {
    pr_commit_status_enabled: Boolean(policy.pr_commit_status_enabled),
    pr_commit_status_context: policy.pr_commit_status_context?.trim() ?? '',
    pre_enqueue_required_checks: policy.pre_enqueue_required_checks ?? [],
    queue_required_checks: policy.queue_required_checks ?? [],
    require_codeowners_approval: Boolean(policy.require_codeowners_approval),
    dismiss_stale_approvals_on_head_change: Boolean(policy.dismiss_stale_approvals_on_head_change),
    codeowners_team_members: sortedTeams,
    auto_pause_on_red_main: Boolean(policy.auto_pause_on_red_main),
    auto_resume_on_green_main: Boolean(policy.auto_resume_on_green_main),
    red_main_workflows: policy.red_main_workflows ?? [],
    priority_aging_sec_per_point: policy.priority_aging_sec_per_point ?? 0,
    max_preemptions_per_pr: policy.max_preemptions_per_pr ?? 0,
    quarantined_checks: policy.quarantined_checks ?? [],
  }
}
