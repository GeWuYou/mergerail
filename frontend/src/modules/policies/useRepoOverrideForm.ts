import { useMemo, useState } from 'react'
import type { FreezeWindow, PolicyRule, QueueLane, RepoOverride } from '@/api/client'
import type { NamingTemplates } from '@/api/naming'
import { buildRepoOverridePayload, normalizeNamingTemplates, triBoolToSelect } from './policyHelpers'
import {
  EMPTY_WAVE3_OVERRIDE_DRAFT,
  numberMapToStringMap,
  parseWeightStringMap,
  populateWave3OverrideDraft,
  type TriSelectValue,
  type Wave3OverrideDraft,
} from './wave3PolicyHelpers'

export type { TriSelectValue }

interface OverrideDraftSnapshot {
  repo: string
  enrollmentMode: string
  mergeMethod: string
  updateStyle: string
  deleteBranch: string
  ciTimeoutMin: string
  ciQueueWaitMin: string
  ciEarlyFailFast: TriSelectValue
  ciFlakyRetryMax: string
  ciFlakyMaxJobs: string
  ciFlakyPatterns: string
  runnerBPEnabled: TriSelectValue
  runnerBPThreshold: string
  batchMaxSize: string
  speculativeDepth: string
  dryRun: TriSelectValue
  cancelMain: TriSelectValue
  cancelQueued: TriSelectValue
  batchEnabled: TriSelectValue
  preemptOnUrgent: TriSelectValue
  prStatusComment: TriSelectValue
  prCommandsEnabled: TriSelectValue
  autoReadySkipFailedCI: TriSelectValue
  botAuthors: string
  authorPriorityWeights: Record<string, string>
  paused: boolean
  naming: NamingTemplates | undefined
  laneCarryGreen: TriSelectValue
  lanes: QueueLane[]
  freezeWindows: FreezeWindow[]
  rules: PolicyRule[]
  wave3: Wave3OverrideDraft
}

const EMPTY_SNAPSHOT: OverrideDraftSnapshot = {
  repo: '',
  enrollmentMode: '',
  mergeMethod: '',
  updateStyle: '',
  deleteBranch: '',
  ciTimeoutMin: '',
  ciQueueWaitMin: '',
  ciEarlyFailFast: 'inherit',
  ciFlakyRetryMax: '',
  ciFlakyMaxJobs: '',
  ciFlakyPatterns: '',
  runnerBPEnabled: 'inherit',
  runnerBPThreshold: '',
  batchMaxSize: '',
  speculativeDepth: '',
  dryRun: 'inherit',
  cancelMain: 'inherit',
  cancelQueued: 'inherit',
  batchEnabled: 'inherit',
  preemptOnUrgent: 'inherit',
  prStatusComment: 'inherit',
  prCommandsEnabled: 'inherit',
  autoReadySkipFailedCI: 'inherit',
  botAuthors: '',
  authorPriorityWeights: {},
  paused: false,
  naming: undefined,
  laneCarryGreen: 'inherit',
  lanes: [],
  freezeWindows: [],
  rules: [],
  wave3: EMPTY_WAVE3_OVERRIDE_DRAFT,
}

const EMPTY_SNAPSHOT_JSON = JSON.stringify(EMPTY_SNAPSHOT)

export function useRepoOverrideForm() {
  const [repo, setRepo] = useState('')
  const [enrollmentMode, setEnrollmentMode] = useState('')
  const [mergeMethod, setMergeMethod] = useState('')
  const [updateStyle, setUpdateStyle] = useState('')
  const [deleteBranch, setDeleteBranch] = useState('')
  const [ciTimeoutMin, setCiTimeoutMin] = useState('')
  const [ciQueueWaitMin, setCiQueueWaitMin] = useState('')
  const [ciEarlyFailFast, setCiEarlyFailFast] = useState<TriSelectValue>('inherit')
  const [ciFlakyRetryMax, setCiFlakyRetryMax] = useState('')
  const [ciFlakyMaxJobs, setCiFlakyMaxJobs] = useState('')
  const [ciFlakyPatterns, setCiFlakyPatterns] = useState('')
  const [runnerBPEnabled, setRunnerBPEnabled] = useState<TriSelectValue>('inherit')
  const [runnerBPThreshold, setRunnerBPThreshold] = useState('')
  const [batchMaxSize, setBatchMaxSize] = useState('')
  const [speculativeDepth, setSpeculativeDepth] = useState('')
  const [dryRun, setDryRun] = useState<TriSelectValue>('inherit')
  const [cancelMain, setCancelMain] = useState<TriSelectValue>('inherit')
  const [cancelQueued, setCancelQueued] = useState<TriSelectValue>('inherit')
  const [batchEnabled, setBatchEnabled] = useState<TriSelectValue>('inherit')
  const [preemptOnUrgent, setPreemptOnUrgent] = useState<TriSelectValue>('inherit')
  const [prStatusComment, setPRStatusComment] = useState<TriSelectValue>('inherit')
  const [prCommandsEnabled, setPRCommandsEnabled] = useState<TriSelectValue>('inherit')
  const [autoReadySkipFailedCI, setAutoReadySkipFailedCI] = useState<TriSelectValue>('inherit')
  const [botAuthors, setBotAuthors] = useState('')
  const [authorPriorityWeights, setAuthorPriorityWeights] = useState<Record<string, string>>({})
  const [paused, setPaused] = useState(false)
  const [naming, setNaming] = useState<NamingTemplates | undefined>(undefined)
  const [laneCarryGreen, setLaneCarryGreen] = useState<TriSelectValue>('inherit')
  const [lanes, setLanes] = useState<QueueLane[]>([])
  const [freezeWindows, setFreezeWindows] = useState<FreezeWindow[]>([])
  const [rules, setRules] = useState<PolicyRule[]>([])
  const [wave3, setWave3] = useState<Wave3OverrideDraft>(EMPTY_WAVE3_OVERRIDE_DRAFT)
  const [baselineJson, setBaselineJson] = useState(EMPTY_SNAPSHOT_JSON)

  const currentJson = useMemo(
    () =>
      JSON.stringify({
        repo,
        enrollmentMode,
        mergeMethod,
        updateStyle,
        deleteBranch,
        ciTimeoutMin,
        ciQueueWaitMin,
        ciEarlyFailFast,
        ciFlakyRetryMax,
        ciFlakyMaxJobs,
        ciFlakyPatterns,
        runnerBPEnabled,
        runnerBPThreshold,
        batchMaxSize,
        speculativeDepth,
        dryRun,
        cancelMain,
        cancelQueued,
        batchEnabled,
        preemptOnUrgent,
        prStatusComment,
        prCommandsEnabled,
        autoReadySkipFailedCI,
        botAuthors,
        authorPriorityWeights,
        paused,
        naming,
        laneCarryGreen,
        lanes,
        freezeWindows,
        rules,
        wave3,
      } satisfies OverrideDraftSnapshot),
    [
      repo,
      enrollmentMode,
      mergeMethod,
      updateStyle,
      deleteBranch,
      ciTimeoutMin,
      ciQueueWaitMin,
      ciEarlyFailFast,
      ciFlakyRetryMax,
      ciFlakyMaxJobs,
      ciFlakyPatterns,
      runnerBPEnabled,
      runnerBPThreshold,
      batchMaxSize,
      speculativeDepth,
      dryRun,
      cancelMain,
      cancelQueued,
      batchEnabled,
      preemptOnUrgent,
      prStatusComment,
      prCommandsEnabled,
      autoReadySkipFailedCI,
      botAuthors,
      authorPriorityWeights,
      paused,
      naming,
      laneCarryGreen,
      lanes,
      freezeWindows,
      rules,
      wave3,
    ],
  )
  const isDirty = currentJson !== baselineJson

  function reset() {
    setRepo('')
    setEnrollmentMode('')
    setMergeMethod('')
    setUpdateStyle('')
    setDeleteBranch('')
    setCiTimeoutMin('')
    setCiQueueWaitMin('')
    setCiEarlyFailFast('inherit')
    setCiFlakyRetryMax('')
    setCiFlakyMaxJobs('')
    setCiFlakyPatterns('')
    setRunnerBPEnabled('inherit')
    setRunnerBPThreshold('')
    setBatchMaxSize('')
    setSpeculativeDepth('')
    setDryRun('inherit')
    setCancelMain('inherit')
    setCancelQueued('inherit')
    setBatchEnabled('inherit')
    setPreemptOnUrgent('inherit')
    setPRStatusComment('inherit')
    setPRCommandsEnabled('inherit')
    setAutoReadySkipFailedCI('inherit')
    setBotAuthors('')
    setAuthorPriorityWeights({})
    setPaused(false)
    setNaming(undefined)
    setLaneCarryGreen('inherit')
    setLanes([])
    setFreezeWindows([])
    setRules([])
    setWave3(EMPTY_WAVE3_OVERRIDE_DRAFT)
    setBaselineJson(EMPTY_SNAPSHOT_JSON)
  }

  function populate(ov: RepoOverride) {
    const optNum = (v: number | null | undefined) => (v !== null && v !== undefined ? String(v) : '')
    const snap: OverrideDraftSnapshot = {
      repo: ov.repo_full_name,
      enrollmentMode: ov.enrollment_mode ?? '',
      mergeMethod: ov.merge_method ?? '',
      updateStyle: ov.update_style ?? '',
      deleteBranch: ov.delete_branch_after_merge ?? '',
      ciTimeoutMin: optNum(ov.ci_timeout_min),
      ciQueueWaitMin: optNum(ov.ci_queue_wait_timeout_min),
      ciEarlyFailFast: triBoolToSelect(ov.ci_early_fail_fast),
      ciFlakyRetryMax: optNum(ov.ci_flaky_retry_max),
      ciFlakyMaxJobs: optNum(ov.ci_flaky_retry_max_failed_jobs),
      ciFlakyPatterns: (ov.ci_flaky_retry_job_patterns ?? []).join(', '),
      runnerBPEnabled: triBoolToSelect(ov.runner_backpressure_enabled),
      runnerBPThreshold: optNum(ov.runner_backpressure_waiting_threshold),
      batchMaxSize: optNum(ov.batch_max_size),
      speculativeDepth: optNum(ov.speculative_depth),
      dryRun: triBoolToSelect(ov.dry_run),
      cancelMain: triBoolToSelect(ov.cancel_superseded_main_ci),
      cancelQueued: triBoolToSelect(ov.cancel_queued_pr_ci),
      batchEnabled: triBoolToSelect(ov.batch_enabled),
      preemptOnUrgent: triBoolToSelect(ov.preempt_on_urgent),
      prStatusComment: triBoolToSelect(ov.pr_status_comment_enabled),
      prCommandsEnabled: triBoolToSelect(ov.pr_commands_enabled),
      autoReadySkipFailedCI: triBoolToSelect(ov.auto_ready_skip_failed_ci),
      botAuthors: (ov.bot_authors ?? []).join(', '),
      authorPriorityWeights: numberMapToStringMap(ov.author_priority_weights),
      paused: Boolean(ov.paused),
      naming: normalizeNamingTemplates(ov.naming),
      laneCarryGreen: triBoolToSelect(ov.lane_carry_green_on_disjoint_base),
      lanes: ov.lanes ? ov.lanes.map((l) => ({ name: l.name, paths: [...l.paths] })) : [],
      freezeWindows: ov.freeze_windows ? ov.freeze_windows.map((w) => ({ ...w })) : [],
      rules: ov.rules ? ov.rules.map((r) => ({ ...r, match: { ...r.match }, actions: { ...r.actions } })) : [],
      wave3: populateWave3OverrideDraft(ov),
    }
    setRepo(snap.repo)
    setEnrollmentMode(snap.enrollmentMode)
    setMergeMethod(snap.mergeMethod)
    setUpdateStyle(snap.updateStyle)
    setDeleteBranch(snap.deleteBranch)
    setCiTimeoutMin(snap.ciTimeoutMin)
    setCiQueueWaitMin(snap.ciQueueWaitMin)
    setCiEarlyFailFast(snap.ciEarlyFailFast)
    setCiFlakyRetryMax(snap.ciFlakyRetryMax)
    setCiFlakyMaxJobs(snap.ciFlakyMaxJobs)
    setCiFlakyPatterns(snap.ciFlakyPatterns)
    setRunnerBPEnabled(snap.runnerBPEnabled)
    setRunnerBPThreshold(snap.runnerBPThreshold)
    setBatchMaxSize(snap.batchMaxSize)
    setSpeculativeDepth(snap.speculativeDepth)
    setDryRun(snap.dryRun)
    setCancelMain(snap.cancelMain)
    setCancelQueued(snap.cancelQueued)
    setBatchEnabled(snap.batchEnabled)
    setPreemptOnUrgent(snap.preemptOnUrgent)
    setPRStatusComment(snap.prStatusComment)
    setPRCommandsEnabled(snap.prCommandsEnabled)
    setAutoReadySkipFailedCI(snap.autoReadySkipFailedCI)
    setBotAuthors(snap.botAuthors)
    setAuthorPriorityWeights(snap.authorPriorityWeights)
    setPaused(snap.paused)
    setNaming(snap.naming)
    setLaneCarryGreen(snap.laneCarryGreen)
    setLanes(snap.lanes)
    setFreezeWindows(snap.freezeWindows)
    setRules(snap.rules)
    setWave3(snap.wave3)
    setBaselineJson(JSON.stringify(snap))
  }

  function buildPayload(
    fullName: string,
    existing?: RepoOverride,
  ): { ok: true; payload: RepoOverride } | { ok: false; error: 'author_weights' } {
    const parsedAuthorWeights = parseWeightStringMap(authorPriorityWeights, {
      min: 0,
      max: 1000,
      caseInsensitive: true,
      maxEntries: 50,
    })
    if (!parsedAuthorWeights.ok) {
      return { ok: false, error: 'author_weights' }
    }
    return {
      ok: true,
      payload: buildRepoOverridePayload({
        fullName,
        existing,
        paused,
        enrollmentMode,
        mergeMethod,
        updateStyle,
        deleteBranch,
        ciTimeoutMin,
        ciQueueWaitTimeoutMin: ciQueueWaitMin,
        ciEarlyFailFast,
        ciFlakyRetryMax,
        ciFlakyRetryMaxFailedJobs: ciFlakyMaxJobs,
        ciFlakyRetryJobPatterns: ciFlakyPatterns,
        runnerBackpressureEnabled: runnerBPEnabled,
        runnerBackpressureThreshold: runnerBPThreshold,
        batchMaxSize,
        speculativeDepth,
        dryRun,
        cancelMain,
        cancelQueued,
        batchEnabled,
        preemptOnUrgent,
        prStatusComment,
        prCommandsEnabled,
        autoReadySkipFailedCI,
        botAuthors,
        authorPriorityWeights: parsedAuthorWeights.value,
        naming,
        laneCarryGreen,
        lanes: lanes.filter((l) => l.name.trim().length > 0),
        freezeWindows,
        rules: rules.filter((r) => r.name.trim().length > 0),
        wave3,
      }),
    }
  }

  return {
    repo,
    setRepo,
    enrollmentMode,
    setEnrollmentMode,
    mergeMethod,
    setMergeMethod,
    updateStyle,
    setUpdateStyle,
    deleteBranch,
    setDeleteBranch,
    ciTimeoutMin,
    setCiTimeoutMin,
    ciQueueWaitMin,
    setCiQueueWaitMin,
    ciEarlyFailFast,
    setCiEarlyFailFast,
    ciFlakyRetryMax,
    setCiFlakyRetryMax,
    ciFlakyMaxJobs,
    setCiFlakyMaxJobs,
    ciFlakyPatterns,
    setCiFlakyPatterns,
    runnerBPEnabled,
    setRunnerBPEnabled,
    runnerBPThreshold,
    setRunnerBPThreshold,
    batchMaxSize,
    setBatchMaxSize,
    speculativeDepth,
    setSpeculativeDepth,
    dryRun,
    setDryRun,
    cancelMain,
    setCancelMain,
    cancelQueued,
    setCancelQueued,
    batchEnabled,
    setBatchEnabled,
    preemptOnUrgent,
    setPreemptOnUrgent,
    prStatusComment,
    setPRStatusComment,
    prCommandsEnabled,
    setPRCommandsEnabled,
    autoReadySkipFailedCI,
    setAutoReadySkipFailedCI,
    botAuthors,
    setBotAuthors,
    authorPriorityWeights,
    setAuthorPriorityWeights,
    paused,
    setPaused,
    naming,
    setNaming,
    laneCarryGreen,
    setLaneCarryGreen,
    lanes,
    setLanes,
    freezeWindows,
    setFreezeWindows,
    rules,
    setRules,
    wave3,
    setWave3,
    isDirty,
    reset,
    populate,
    buildPayload,
  }
}
