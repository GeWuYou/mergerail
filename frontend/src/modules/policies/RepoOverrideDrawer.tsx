import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  AppCombobox,
  AppDrawer,
  AppSelect,
  Button,
  Input,
  Label,
  Switch,
  useRegisterUnsavedChanges,
  useUnsavedChanges,
  type ComboboxOption,
} from '@gewuyou/gkit-ui'
import { Play, Save } from 'lucide-react'
import { api, type RepoOverride } from '@/api/client'
import { getMessages, type Locale } from '@/locales'
import { buildMergeMethodOptions } from './policyHelpers'
import { FreezeWindowsSection } from './FreezeWindowsSection'
import { RepoOverrideCIResilienceFields } from './RepoOverrideCIResilienceFields'
import { RepoOverrideHygieneFields } from './RepoOverrideHygieneFields'
import { RepoOverrideLanesEditor } from './RepoOverrideLanesEditor'
import { RepoOverrideNamingFields } from './RepoOverrideNamingFields'
import { PolicyRulesDryRunDialog } from './PolicyRulesDryRunDialog'
import { PolicyRulesEditor } from './RepoOverrideRulesEditor'
import { RepoOverrideWave3Fields } from './RepoOverrideWave3Fields'
import { type TriSelectValue, type useRepoOverrideForm } from './useRepoOverrideForm'

type OverrideFormController = ReturnType<typeof useRepoOverrideForm>

export function RepoOverrideDrawer({
  open,
  onOpenChange,
  editingRepoName,
  draft,
  canWritePolicies,
  saving,
  locale,
  existingOverrides,
  onSubmit,
  onSimulateDraft,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  editingRepoName: string | null
  draft: OverrideFormController
  canWritePolicies: boolean
  saving: boolean
  locale: Locale
  existingOverrides: readonly RepoOverride[]
  onSubmit: (e: React.FormEvent) => void
  onSimulateDraft: () => void
}) {
  const t = getMessages(locale)
  const [dryRunOpen, setDryRunOpen] = useState(false)
  const { confirmNavigation } = useUnsavedChanges()
  useRegisterUnsavedChanges(
    'repo-override-drawer',
    open && draft.isDirty,
    editingRepoName || t.p1.policies.newOverrideDrawerTitle,
  )

  function handleOpenChange(nextOpen: boolean) {
    if (!nextOpen && open && draft.isDirty) {
      void confirmNavigation().then((ok) => {
        if (ok) onOpenChange(false)
      })
      return
    }
    onOpenChange(nextOpen)
  }
  const { data: reposData } = useQuery({
    queryKey: ['repos'],
    queryFn: api.listRepos,
    enabled: open,
    staleTime: 30_000,
  })

  const repoOptions = useMemo<ComboboxOption[]>(() => {
    const names = new Set<string>()
    for (const r of reposData?.repos ?? []) names.add(r.full_name)
    for (const ov of existingOverrides) names.add(ov.repo_full_name)
    if (draft.repo.trim()) names.add(draft.repo.trim())
    return [...names].sort().map((full) => ({ value: full, label: full }))
  }, [draft.repo, existingOverrides, reposData?.repos])

  return (
    <AppDrawer
      open={open}
      onOpenChange={handleOpenChange}
      side="right"
      size="xl"
      title={editingRepoName ? t.p1.policies.editOverrideDrawerTitle : t.p1.policies.newOverrideDrawerTitle}
      description={editingRepoName ? editingRepoName : t.p1.policies.overrideDrawerDesc}
      footer={
        <div className="flex flex-wrap items-center justify-between gap-2 w-full">
          <Button type="button" size="sm" variant="outline" disabled={!draft.repo.trim()} onClick={onSimulateDraft}>
            <Play className="h-3.5 w-3.5" />
            <span>{t.p1.policies.simulateDraftBtn}</span>
          </Button>
          <div className="flex items-center gap-2">
            <Button type="button" size="sm" variant="outline" onClick={() => handleOpenChange(false)}>
              {t.status.cancel}
            </Button>
            <Button
              type="submit"
              form="repo-override-drawer-form"
              size="sm"
              disabled={!canWritePolicies || saving || !draft.repo.trim()}
            >
              <Save className="h-3.5 w-3.5" />
              <span>{t.policies.saveOverride}</span>
            </Button>
          </div>
        </div>
      }
    >
      <form id="repo-override-drawer-form" onSubmit={onSubmit} className="space-y-5 min-w-0">
        <div className="space-y-3 min-w-0">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
            {t.policies.sectionMerge}
          </h3>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-end min-w-0">
            <div className="space-y-1.5 min-w-0 sm:col-span-2">
              <Label htmlFor="ov-repo-combobox">{t.policies.repoName}</Label>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <AppCombobox
                  id="ov-repo-combobox"
                  value={draft.repo}
                  onValueChange={draft.setRepo}
                  options={repoOptions}
                  disabled={!canWritePolicies || Boolean(editingRepoName)}
                  clearable={!editingRepoName}
                  placeholder={t.p1.policies.overrideRepoPlaceholder}
                  emptyText={t.p1.policies.overrideRepoEmpty}
                  ariaLabel={t.policies.repoName}
                />
                <Input
                  id="ov-repo-input"
                  value={draft.repo}
                  disabled={!canWritePolicies || Boolean(editingRepoName)}
                  onChange={(e) => draft.setRepo(e.target.value)}
                  placeholder="acme/core-engine"
                  aria-label={t.policies.repoName}
                  required
                />
              </div>
            </div>

            <div className="space-y-1.5">
              <Label>{t.policies.enrollmentMode}</Label>
              <AppSelect
                layout="field"
                value={draft.enrollmentMode}
                ariaLabel={t.policies.enrollmentMode}
                onValueChange={draft.setEnrollmentMode}
                options={[
                  { value: '', label: t.policies.inheritGlobal },
                  { value: 'label', label: t.dashboard.enrollmentLabel },
                  { value: 'auto_ready', label: t.dashboard.enrollmentAutoReady },
                  { value: 'auto_merge', label: t.policies.enrollmentModeAutoMerge },
                ]}
              />
            </div>

            <div className="space-y-1.5">
              <Label>{t.policies.mergeMethod}</Label>
              <AppSelect
                layout="field"
                value={draft.mergeMethod}
                ariaLabel={t.policies.mergeMethod}
                onValueChange={draft.setMergeMethod}
                options={buildMergeMethodOptions(t.policies, true)}
              />
            </div>

            <div className="space-y-1.5">
              <Label>{t.policies.overrideDryRunLabel}</Label>
              <AppSelect
                layout="field"
                value={draft.dryRun}
                ariaLabel={t.policies.overrideDryRunLabel}
                onValueChange={(v) => draft.setDryRun(v as TriSelectValue)}
                options={[
                  { value: 'inherit', label: t.policies.inheritGlobal },
                  { value: 'false', label: t.policies.overrideDryRunLive },
                  { value: 'true', label: t.policies.overrideDryRunEnabled },
                ]}
              />
            </div>

            <div className="space-y-1.5">
              <Label>{t.policies.overrideUpdateStyle}</Label>
              <AppSelect
                layout="field"
                value={draft.updateStyle}
                ariaLabel={t.policies.overrideUpdateStyle}
                onValueChange={draft.setUpdateStyle}
                options={[
                  { value: '', label: t.policies.inheritGlobal },
                  { value: 'merge', label: t.policies.updateStyleMerge },
                  { value: 'rebase', label: t.policies.updateStyleRebase },
                ]}
              />
            </div>

            <div className="space-y-1.5">
              <Label>{t.policies.overrideDeleteBranch}</Label>
              <AppSelect
                layout="field"
                value={draft.deleteBranch}
                ariaLabel={t.policies.overrideDeleteBranch}
                onValueChange={draft.setDeleteBranch}
                options={[
                  { value: '', label: t.policies.inheritGlobal },
                  { value: 'repo_default', label: t.policies.deleteBranchRepoDefault },
                  { value: 'true', label: t.policies.deleteBranchTrue },
                  { value: 'false', label: t.policies.deleteBranchFalse },
                ]}
              />
            </div>

            <div className="space-y-1.5">
              <Label>{t.policies.overridePRStatusComment}</Label>
              <AppSelect
                layout="field"
                value={draft.prStatusComment}
                ariaLabel={t.policies.overridePRStatusComment}
                onValueChange={(v) => draft.setPRStatusComment(v as TriSelectValue)}
                options={[
                  { value: 'inherit', label: t.policies.inheritGlobal },
                  { value: 'true', label: t.policies.optionTrue },
                  { value: 'false', label: t.policies.optionFalse },
                ]}
              />
            </div>
          </div>
        </div>

        <div className="space-y-3 pt-4 border-t border-[var(--app-border)] min-w-0">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
            {t.policies.sectionBatch}
          </h3>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-end min-w-0">
            {(
              [
                {
                  key: 'batch-enabled',
                  label: t.policies.overrideBatchLabel,
                  value: draft.batchEnabled,
                  onChange: draft.setBatchEnabled,
                },
                {
                  key: 'cancel-main',
                  label: t.policies.overrideCancelMainLabel,
                  value: draft.cancelMain,
                  onChange: draft.setCancelMain,
                },
                {
                  key: 'cancel-queued',
                  label: t.policies.overrideCancelQueuedLabel,
                  value: draft.cancelQueued,
                  onChange: draft.setCancelQueued,
                },
                {
                  key: 'preempt-on-urgent',
                  label: t.policies.overridePreemptOnUrgent,
                  value: draft.preemptOnUrgent,
                  onChange: draft.setPreemptOnUrgent,
                },
              ] as const
            ).map((field) => (
              <div key={field.key} className="space-y-1.5">
                <Label>{field.label}</Label>
                <AppSelect
                  layout="field"
                  value={field.value}
                  ariaLabel={field.label}
                  onValueChange={(v) => field.onChange(v as TriSelectValue)}
                  options={[
                    { value: 'inherit', label: t.policies.inheritGlobal },
                    { value: 'true', label: t.policies.optionTrue },
                    { value: 'false', label: t.policies.optionFalse },
                  ]}
                />
              </div>
            ))}
            <div className="space-y-1.5">
              <Label htmlFor="ov-ci-timeout">{t.policies.overrideCiTimeout}</Label>
              <Input
                id="ov-ci-timeout"
                type="number"
                min={1}
                max={360}
                value={draft.ciTimeoutMin}
                placeholder={t.policies.inheritGlobalPlaceholder}
                onChange={(e) => draft.setCiTimeoutMin(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="ov-batch-max">{t.policies.overrideBatchMaxSize}</Label>
              <Input
                id="ov-batch-max"
                type="number"
                min={2}
                max={10}
                value={draft.batchMaxSize}
                placeholder={t.policies.inheritGlobalPlaceholder}
                onChange={(e) => draft.setBatchMaxSize(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="ov-speculative-depth">{t.policies.overrideSpeculativeDepth}</Label>
              <Input
                id="ov-speculative-depth"
                type="number"
                min={1}
                max={4}
                value={draft.speculativeDepth}
                placeholder={t.policies.inheritGlobalPlaceholder}
                onChange={(e) => draft.setSpeculativeDepth(e.target.value)}
              />
            </div>
          </div>
        </div>

        <RepoOverrideLanesEditor
          lanes={draft.lanes}
          laneCarryGreen={draft.laneCarryGreen}
          canWritePolicies={canWritePolicies}
          t={t}
          onChangeLanes={draft.setLanes}
          onChangeLaneCarryGreen={draft.setLaneCarryGreen}
        />

        <PolicyRulesEditor
          rules={draft.rules}
          canWritePolicies={canWritePolicies}
          t={t}
          onChangeRules={draft.setRules}
          onDryRunDraft={() => setDryRunOpen(true)}
        />
        <PolicyRulesDryRunDialog
          open={dryRunOpen}
          onOpenChange={setDryRunOpen}
          draftRules={draft.rules}
          initialRepo={draft.repo.trim() || undefined}
        />

        <FreezeWindowsSection
          embedded
          title={t.p1.policies.repoFreezeTitle}
          windows={draft.freezeWindows}
          canWritePolicies={canWritePolicies}
          t={t}
          onChange={draft.setFreezeWindows}
        />

        <div className="space-y-3 pt-4 border-t border-[var(--app-border)] min-w-0">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">
            {t.policies.sectionAdvanced}
          </h3>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-end min-w-0">
            <RepoOverrideCIResilienceFields
              ciQueueWaitTimeoutMin={draft.ciQueueWaitMin}
              ciEarlyFailFast={draft.ciEarlyFailFast}
              ciFlakyRetryMax={draft.ciFlakyRetryMax}
              ciFlakyRetryMaxFailedJobs={draft.ciFlakyMaxJobs}
              ciFlakyRetryJobPatterns={draft.ciFlakyPatterns}
              runnerBackpressureEnabled={draft.runnerBPEnabled}
              runnerBackpressureThreshold={draft.runnerBPThreshold}
              t={t}
              onChangeQueueWaitTimeoutMin={draft.setCiQueueWaitMin}
              onChangeEarlyFailFast={draft.setCiEarlyFailFast}
              onChangeFlakyRetryMax={draft.setCiFlakyRetryMax}
              onChangeFlakyRetryMaxFailedJobs={draft.setCiFlakyMaxJobs}
              onChangeFlakyRetryJobPatterns={draft.setCiFlakyPatterns}
              onChangeRunnerBackpressureEnabled={draft.setRunnerBPEnabled}
              onChangeRunnerBackpressureThreshold={draft.setRunnerBPThreshold}
            />
            <RepoOverrideHygieneFields
              autoReadySkipFailedCI={draft.autoReadySkipFailedCI}
              prCommandsEnabled={draft.prCommandsEnabled}
              botAuthors={draft.botAuthors}
              authorPriorityWeights={draft.authorPriorityWeights}
              canWritePolicies={canWritePolicies}
              t={t}
              onChangeAutoReadySkipFailedCI={draft.setAutoReadySkipFailedCI}
              onChangePRCommandsEnabled={draft.setPRCommandsEnabled}
              onChangeBotAuthors={draft.setBotAuthors}
              onChangeAuthorPriorityWeights={draft.setAuthorPriorityWeights}
            />
          </div>
        </div>

        <RepoOverrideWave3Fields
          value={draft.wave3}
          canWritePolicies={canWritePolicies}
          locale={locale}
          t={t}
          onChange={draft.setWave3}
        />

        <RepoOverrideNamingFields
          repo={draft.repo}
          value={draft.naming}
          canWrite={canWritePolicies}
          t={t}
          locale={locale}
          onChange={draft.setNaming}
        />

        <div className="pt-2 border-t border-[var(--app-border)]">
          <label className="inline-flex items-center gap-2.5 text-sm text-[var(--app-fg-muted)] cursor-pointer">
            <Switch
              checked={draft.paused}
              disabled={!canWritePolicies}
              aria-label={t.status.paused}
              onCheckedChange={draft.setPaused}
            />
            <span>{t.status.paused}</span>
          </label>
        </div>
      </form>
    </AppDrawer>
  )
}
