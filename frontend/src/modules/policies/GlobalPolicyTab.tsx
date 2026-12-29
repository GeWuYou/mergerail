import { useCallback, useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, RefreshCw, Sliders } from 'lucide-react'
import { api, type GlobalPolicy } from '@/api/client'
import {
  AppErrorFeedback,
  Button,
  DomainCard,
  SettingSwitchList,
  Skeleton,
  StickyFormSaveBar,
  useRegisterUnsavedChanges,
} from '@gewuyou/gkit-ui'
import { resolveApiErrorMessage } from '@/api/clientError'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { BatchPolicySection } from './BatchPolicySection'
import { FreezeWindowsSection } from './FreezeWindowsSection'
import { GlobalPolicyAdvancedSection } from './GlobalPolicyAdvancedSection'
import { GlobalPolicyCoreCards } from './GlobalPolicyCoreCards'
import { GlobalPolicyWave3Section } from './GlobalPolicyWave3Section'
import { NamingPolicySection } from './NamingPolicySection'
import { PolicyRulesDryRunDialog } from './PolicyRulesDryRunDialog'
import { PolicyRulesEditor } from './RepoOverrideRulesEditor'
import { buildGlobalSwitchItems, csvToList, normalizeGlobalBaseline, normalizeNamingTemplates } from './policyHelpers'
import {
  normalizeWave3GlobalFields,
  numberMapToStringMap,
  parseTeamMembersStringMap,
  parseWeightStringMap,
  teamMembersToStringMap,
} from './wave3PolicyHelpers'

export function GlobalPolicyTab({ canWritePolicies }: { canWritePolicies: boolean }) {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const qc = useQueryClient()
  const [dryRunOpen, setDryRunOpen] = useState(false)

  const {
    data: globalData,
    isLoading,
    isError,
    refetch,
  } = useQuery({
    queryKey: ['policy-global'],
    queryFn: api.getGlobalPolicy,
  })

  const [syncedGlobal, setSyncedGlobal] = useState<GlobalPolicy | null>(null)
  const [form, setForm] = useState<GlobalPolicy | null>(null)
  const [allowText, setAllowText] = useState('')
  const [denyText, setDenyText] = useState('')
  const [wfText, setWfText] = useState('')
  const [holdLabelsText, setHoldLabelsText] = useState('')
  const [explicitChecksText, setExplicitChecksText] = useState('')
  const [flakyJobPatternsText, setFlakyJobPatternsText] = useState('')
  const [priorityWeightsMap, setPriorityWeightsMap] = useState<Record<string, string>>({})
  const [botAuthorsText, setBotAuthorsText] = useState('')
  const [authorPriorityWeightsMap, setAuthorPriorityWeightsMap] = useState<Record<string, string>>({})
  const [codeownersTeamMap, setCodeownersTeamMap] = useState<Record<string, string>>({})

  const applyGlobalSnapshot = useCallback((next: GlobalPolicy) => {
    setSyncedGlobal(next)
    setForm(next)
    setAllowText(next.repo_allowlist.join(', '))
    setDenyText(next.repo_denylist.join(', '))
    setWfText(next.superseded_main_workflows.join(', '))
    setHoldLabelsText((next.hold_labels ?? []).join(', '))
    setExplicitChecksText((next.explicit_required_checks ?? []).join(', '))
    setFlakyJobPatternsText((next.ci_flaky_retry_job_patterns ?? []).join(', '))
    setPriorityWeightsMap(numberMapToStringMap(next.priority_weights))
    setBotAuthorsText((next.bot_authors ?? []).join(', '))
    setAuthorPriorityWeightsMap(numberMapToStringMap(next.author_priority_weights))
    setCodeownersTeamMap(teamMembersToStringMap(next.codeowners_team_members))
  }, [])

  const buildGlobalSnapshot = useCallback(
    (
      base: GlobalPolicy,
      priorityWeights: Record<string, number>,
      authorPriorityWeights: Record<string, number>,
      codeownersTeams: Record<string, string[]>,
    ) => ({
      ...base,
      ...normalizeWave3GlobalFields(base, codeownersTeams),
      require_approvals_before_enqueue: Boolean(base.require_approvals_before_enqueue),
      preempt_on_urgent: Boolean(base.preempt_on_urgent),
      freeze_windows: base.freeze_windows ?? [],
      rules: base.rules ?? [],
      naming: normalizeNamingTemplates(base.naming),
      repo_allowlist: csvToList(allowText),
      repo_denylist: csvToList(denyText),
      superseded_main_workflows: csvToList(wfText),
      hold_labels: csvToList(holdLabelsText),
      explicit_required_checks: csvToList(explicitChecksText),
      ci_flaky_retry_job_patterns: csvToList(flakyJobPatternsText),
      bot_authors: csvToList(botAuthorsText),
      priority_weights: priorityWeights,
      author_priority_weights: authorPriorityWeights,
      labels: {
        queue: base.labels.queue.trim(),
        failed: base.labels.failed.trim(),
        paused: base.labels.paused?.trim() || undefined,
      },
    }),
    [allowText, denyText, wfText, holdLabelsText, explicitChecksText, flakyJobPatternsText, botAuthorsText],
  )

  const isGlobalDirty = useMemo(() => {
    if (!form || !syncedGlobal) return false
    const parsedWeights = parseWeightStringMap(priorityWeightsMap)
    const parsedAuthorWeights = parseWeightStringMap(authorPriorityWeightsMap, {
      min: 0,
      max: 1000,
      caseInsensitive: true,
      maxEntries: 50,
    })
    if (!parsedWeights.ok || !parsedAuthorWeights.ok) return true
    const teams = parseTeamMembersStringMap(codeownersTeamMap)
    const currentSnapshot = buildGlobalSnapshot(form, parsedWeights.value, parsedAuthorWeights.value, teams)
    const baselineSnapshot = normalizeGlobalBaseline(syncedGlobal)
    return JSON.stringify(currentSnapshot) !== JSON.stringify(baselineSnapshot)
  }, [form, syncedGlobal, buildGlobalSnapshot, priorityWeightsMap, authorPriorityWeightsMap, codeownersTeamMap])

  useEffect(() => {
    if (!globalData || globalData === syncedGlobal) return
    if (!syncedGlobal || !isGlobalDirty) {
      applyGlobalSnapshot(globalData)
    }
  }, [globalData, syncedGlobal, isGlobalDirty, applyGlobalSnapshot])

  const hasRemoteGlobalUpdate = useMemo(() => {
    if (!syncedGlobal || !globalData || !isGlobalDirty) return false
    return JSON.stringify(globalData) !== JSON.stringify(syncedGlobal)
  }, [globalData, syncedGlobal, isGlobalDirty])

  const saveGlobalMut = useMutation({
    mutationFn: (next: GlobalPolicy) => api.updateGlobalPolicy(next),
    onSuccess: (saved) => {
      applyGlobalSnapshot(saved)
      qc.setQueryData(['policy-global'], saved)
      showToast('success', t.policies.saved)
      void qc.invalidateQueries({ queryKey: ['overview'] })
      void qc.invalidateQueries({ queryKey: ['naming-catalog'] })
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  function submitGlobalPolicy() {
    if (!form) return
    const parsedWeights = parseWeightStringMap(priorityWeightsMap)
    if (!parsedWeights.ok) {
      showToast('error', t.policies.priorityWeightsInvalid)
      return
    }
    const parsedAuthorWeights = parseWeightStringMap(authorPriorityWeightsMap, {
      min: 0,
      max: 1000,
      caseInsensitive: true,
      maxEntries: 50,
    })
    if (!parsedAuthorWeights.ok) {
      showToast('error', t.policies.authorPriorityWeightsInvalid)
      return
    }
    const teams = parseTeamMembersStringMap(codeownersTeamMap)
    saveGlobalMut.mutate(buildGlobalSnapshot(form, parsedWeights.value, parsedAuthorWeights.value, teams))
  }

  function handleSaveGlobal(e: React.FormEvent) {
    e.preventDefault()
    submitGlobalPolicy()
  }
  function handleResetGlobal() {
    if (syncedGlobal) applyGlobalSnapshot(syncedGlobal)
  }
  useRegisterUnsavedChanges('policy-global', isGlobalDirty, t.policies.globalTab)
  if (isError && !form) {
    return <AppErrorFeedback message={t.status.loadFailed} retryLabel={t.status.retry} onRetry={() => void refetch()} />
  }
  if (isLoading || !form) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-44 w-full rounded-xl" />
        <Skeleton className="h-36 w-full rounded-xl" />
      </div>
    )
  }
  const switchItems = buildGlobalSwitchItems(form, canWritePolicies, t.policies, setForm)

  return (
    <form onSubmit={handleSaveGlobal} className="space-y-4 sm:space-y-6">
      {hasRemoteGlobalUpdate && globalData && (
        <div
          role="alert"
          data-testid="policies-remote-update-banner"
          className="rounded-xl border border-[var(--app-warning-border)] bg-[var(--app-warning-soft)] px-4 py-3 flex flex-wrap items-center justify-between gap-3"
        >
          <div className="flex items-start gap-2.5 min-w-0">
            <AlertTriangle className="h-4 w-4 text-[var(--app-warning)] shrink-0 mt-0.5" />
            <div className="min-w-0 space-y-0.5">
              <div className="text-sm font-semibold text-[var(--app-fg)]">{t.policies.remoteUpdateTitle}</div>
              <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.remoteUpdateDesc}</p>
            </div>
          </div>
          <Button type="button" size="sm" variant="outline" onClick={() => applyGlobalSnapshot(globalData)}>
            <RefreshCw className="h-3.5 w-3.5" />
            <span>{t.policies.reloadLatest}</span>
          </Button>
        </div>
      )}

      <DomainCard title={t.policies.sectionSwitches} icon={Sliders}>
        <SettingSwitchList items={switchItems} />
      </DomainCard>

      <BatchPolicySection form={form} canWritePolicies={canWritePolicies} t={t} onChange={setForm} />

      <FreezeWindowsSection
        windows={form.freeze_windows ?? []}
        canWritePolicies={canWritePolicies}
        t={t}
        onChange={(freeze_windows) => setForm({ ...form, freeze_windows })}
      />

      <PolicyRulesEditor
        embedded={false}
        rules={form.rules ?? []}
        canWritePolicies={canWritePolicies}
        t={t}
        onChangeRules={(rules) => setForm({ ...form, rules })}
        onDryRunDraft={() => setDryRunOpen(true)}
      />

      <NamingPolicySection form={form} canWritePolicies={canWritePolicies} t={t} locale={locale} onChange={setForm} />

      <GlobalPolicyCoreCards
        form={form}
        canWritePolicies={canWritePolicies}
        holdLabelsText={holdLabelsText}
        wfText={wfText}
        allowText={allowText}
        denyText={denyText}
        t={t}
        onChangeForm={setForm}
        onChangeHoldLabels={setHoldLabelsText}
        onChangeWf={setWfText}
        onChangeAllow={setAllowText}
        onChangeDeny={setDenyText}
      />

      <GlobalPolicyWave3Section
        form={form}
        canWritePolicies={canWritePolicies}
        codeownersTeamMap={codeownersTeamMap}
        t={t}
        onChangeForm={setForm}
        onChangeCodeownersTeamMap={setCodeownersTeamMap}
      />

      <GlobalPolicyAdvancedSection
        form={form}
        canWritePolicies={canWritePolicies}
        isDirty={isGlobalDirty}
        saving={saveGlobalMut.isPending}
        explicitChecksText={explicitChecksText}
        flakyJobPatternsText={flakyJobPatternsText}
        priorityWeights={priorityWeightsMap}
        botAuthorsText={botAuthorsText}
        authorPriorityWeights={authorPriorityWeightsMap}
        t={t}
        onChangeForm={setForm}
        onChangeExplicitChecks={setExplicitChecksText}
        onChangeFlakyJobPatterns={setFlakyJobPatternsText}
        onChangePriorityWeights={setPriorityWeightsMap}
        onChangeBotAuthors={setBotAuthorsText}
        onChangeAuthorPriorityWeights={setAuthorPriorityWeightsMap}
      />

      <StickyFormSaveBar
        visible={isGlobalDirty}
        versionLabel={`CAS v${form.version}`}
        statusLabel={t.policies.unsavedChanges}
        statusTone="warning"
        saveLabel={t.policies.save}
        resetLabel={t.settings.reset}
        saving={saveGlobalMut.isPending}
        saveDisabled={!canWritePolicies}
        onSave={submitGlobalPolicy}
        onReset={handleResetGlobal}
      />

      <PolicyRulesDryRunDialog open={dryRunOpen} onOpenChange={setDryRunOpen} draftRules={form.rules ?? []} />
    </form>
  )
}
