import { useRef, useState } from 'react'
import { ChevronDown, Save, Wrench } from 'lucide-react'
import type { GlobalPolicy } from '@/api/client'
import {
  AppCollapsible,
  AppKeyValueEditor,
  Badge,
  Button,
  DomainCard,
  Input,
  Label,
  SettingSwitchList,
} from '@gewuyou/gkit-ui'
import { NumericInput } from '@/components/ui/NumericInput'
import { cn } from '@/lib/utils'
import type { getMessages, Locale } from '@/locales'
import { GlobalPolicyHygieneFields } from './GlobalPolicyHygieneFields'
import { QuarantinedChecksEditor } from './QuarantinedChecksEditor'

interface GlobalPolicyAdvancedSectionProps {
  form: GlobalPolicy
  canWritePolicies: boolean
  isDirty: boolean
  saving: boolean
  locale: Locale
  explicitChecksText: string
  flakyJobPatternsText: string
  priorityWeights: Record<string, string>
  botAuthorsText: string
  authorPriorityWeights: Record<string, string>
  t: ReturnType<typeof getMessages>
  onChangeForm: (next: GlobalPolicy) => void
  onChangeExplicitChecks: (value: string) => void
  onChangeFlakyJobPatterns: (value: string) => void
  onChangePriorityWeights: (value: Record<string, string>) => void
  onChangeBotAuthors: (value: string) => void
  onChangeAuthorPriorityWeights: (value: Record<string, string>) => void
}

export function GlobalPolicyAdvancedSection({
  form,
  canWritePolicies,
  isDirty,
  saving,
  locale,
  explicitChecksText,
  flakyJobPatternsText,
  priorityWeights,
  botAuthorsText,
  authorPriorityWeights,
  t,
  onChangeForm,
  onChangeExplicitChecks,
  onChangeFlakyJobPatterns,
  onChangePriorityWeights,
  onChangeBotAuthors,
  onChangeAuthorPriorityWeights,
}: GlobalPolicyAdvancedSectionProps) {
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const advancedTriggerRef = useRef<HTMLButtonElement | null>(null)

  return (
    <DomainCard
      title={t.policies.sectionAdvanced}
      description={t.policies.advancedDesc}
      icon={Wrench}
      actions={
        <Button
          ref={advancedTriggerRef}
          type="button"
          size="sm"
          variant="outline"
          data-testid="toggle-advanced-policy"
          aria-expanded={advancedOpen}
          onClick={() => setAdvancedOpen((v) => !v)}
        >
          <ChevronDown
            className={cn(
              'h-3.5 w-3.5 transition-transform duration-[var(--app-motion-ui)] ease-[var(--app-motion-easing)]',
              advancedOpen && 'rotate-180',
            )}
          />
          <span>{advancedOpen ? t.policies.advancedCollapse : t.policies.advancedExpand}</span>
        </Button>
      }
    >
      <AppCollapsible
        open={advancedOpen}
        triggerRef={advancedTriggerRef}
        testId="advanced-policy-fields"
        innerClassName="space-y-4"
      >
        <SettingSwitchList
          items={[
            {
              id: 'policy-pr-status-comment',
              label: t.policies.prStatusCommentEnabled,
              description: t.policies.prStatusCommentEnabledHint,
              checked: Boolean(form.pr_status_comment_enabled),
              disabled: !canWritePolicies,
              onCheckedChange: (v) => onChangeForm({ ...form, pr_status_comment_enabled: v }),
            },
            {
              id: 'policy-ci-early-fail-fast',
              label: t.policies.ciEarlyFailFast,
              description: t.policies.ciEarlyFailFastHint,
              checked: Boolean(form.ci_early_fail_fast),
              disabled: !canWritePolicies,
              onCheckedChange: (v) => onChangeForm({ ...form, ci_early_fail_fast: v }),
            },
            {
              id: 'policy-runner-backpressure-enabled',
              label: t.policies.runnerBackpressureEnabled,
              description: t.policies.runnerBackpressureEnabledHint,
              checked: Boolean(form.runner_backpressure_enabled),
              disabled: !canWritePolicies,
              onCheckedChange: (v) => onChangeForm({ ...form, runner_backpressure_enabled: v }),
            },
          ]}
        />

        <div className="grid grid-cols-1 @md/card:grid-cols-2 gap-4 min-w-0">
          <div className="space-y-1.5">
            <Label htmlFor="policy-runner-backpressure-threshold">
              {t.policies.runnerBackpressureWaitingThreshold}
            </Label>
            <NumericInput
              id="policy-runner-backpressure-threshold"
              min={1}
              max={200}
              disabled={!canWritePolicies}
              value={form.runner_backpressure_waiting_threshold ?? 4}
              onValueChange={(v) => onChangeForm({ ...form, runner_backpressure_waiting_threshold: v })}
            />
            <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.runnerBackpressureWaitingThresholdHint}</p>
          </div>
        </div>

        <div className="grid grid-cols-1 @md/card:grid-cols-2 @4xl/card:grid-cols-4 gap-4 min-w-0">
          <div className="space-y-1.5">
            <Label htmlFor="policy-ci-queue-wait-timeout">{t.policies.ciQueueWaitTimeoutMin}</Label>
            <NumericInput
              id="policy-ci-queue-wait-timeout"
              min={0}
              max={1440}
              disabled={!canWritePolicies}
              value={form.ci_queue_wait_timeout_min ?? 0}
              onValueChange={(v) => onChangeForm({ ...form, ci_queue_wait_timeout_min: v })}
            />
            <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.ciQueueWaitTimeoutMinHint}</p>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-ci-flaky-retry-max">{t.policies.ciFlakyRetryMax}</Label>
            <NumericInput
              id="policy-ci-flaky-retry-max"
              min={0}
              max={3}
              disabled={!canWritePolicies}
              value={form.ci_flaky_retry_max ?? 0}
              onValueChange={(v) => onChangeForm({ ...form, ci_flaky_retry_max: v })}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-ci-flaky-retry-max-jobs">{t.policies.ciFlakyRetryMaxFailedJobs}</Label>
            <NumericInput
              id="policy-ci-flaky-retry-max-jobs"
              min={1}
              max={5}
              disabled={!canWritePolicies}
              value={form.ci_flaky_retry_max_failed_jobs ?? 2}
              onValueChange={(v) => onChangeForm({ ...form, ci_flaky_retry_max_failed_jobs: v })}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-ci-flaky-job-patterns">{t.policies.ciFlakyRetryJobPatterns}</Label>
            <Input
              id="policy-ci-flaky-job-patterns"
              disabled={!canWritePolicies}
              value={flakyJobPatternsText}
              onChange={(e) => onChangeFlakyJobPatterns(e.target.value)}
              placeholder="e2e-*, flaky/*"
            />
            <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.ciFlakyRetryJobPatternsHint}</p>
          </div>
        </div>

        <div className="grid grid-cols-1 @md/card:grid-cols-2 @4xl/card:grid-cols-4 gap-4 min-w-0">
          <div className="space-y-1.5">
            <Label htmlFor="policy-label-queue">{t.policies.labelQueue}</Label>
            <Input
              id="policy-label-queue"
              disabled={!canWritePolicies}
              value={form.labels.queue}
              onChange={(e) => onChangeForm({ ...form, labels: { ...form.labels, queue: e.target.value } })}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-label-failed">{t.policies.labelFailed}</Label>
            <Input
              id="policy-label-failed"
              disabled={!canWritePolicies}
              value={form.labels.failed}
              onChange={(e) => onChangeForm({ ...form, labels: { ...form.labels, failed: e.target.value } })}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-label-paused">{t.policies.labelPaused}</Label>
            <Input
              id="policy-label-paused"
              disabled={!canWritePolicies}
              value={form.labels.paused ?? ''}
              onChange={(e) => onChangeForm({ ...form, labels: { ...form.labels, paused: e.target.value } })}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-max-push-retries">{t.policies.maxActivePushRetries}</Label>
            <NumericInput
              id="policy-max-push-retries"
              min={0}
              max={20}
              disabled={!canWritePolicies}
              value={form.max_active_push_retries}
              onValueChange={(v) => onChangeForm({ ...form, max_active_push_retries: v })}
            />
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 min-w-0">
          <div className="space-y-1.5">
            <Label htmlFor="policy-explicit-checks">{t.policies.explicitRequiredChecks}</Label>
            <Input
              id="policy-explicit-checks"
              disabled={!canWritePolicies}
              value={explicitChecksText}
              onChange={(e) => onChangeExplicitChecks(e.target.value)}
              placeholder="ci / test, ci / lint"
            />
            <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.explicitRequiredChecksHint}</p>
          </div>
          <div className="space-y-1.5" data-testid="priority-weights-editor">
            <Label>{t.policies.priorityWeights}</Label>
            <AppKeyValueEditor
              value={priorityWeights}
              onChange={onChangePriorityWeights}
              readOnly={!canWritePolicies}
              keyLabel={t.wave3.kvLabelKey}
              valueLabel={t.wave3.kvWeightValue}
              keyPlaceholder="priority/urgent"
              valuePlaceholder="0"
              addLabel={t.wave3.kvAddWeight}
              emptyLabel={t.wave3.kvEmptyWeights}
              validateValue={(val) => (/^-?\d+$/.test(val.trim()) ? null : t.wave3.kvIntegerRequired)}
            />
            <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.priorityWeightsHint}</p>
          </div>
        </div>

        <GlobalPolicyHygieneFields
          form={form}
          canWritePolicies={canWritePolicies}
          botAuthorsText={botAuthorsText}
          authorPriorityWeights={authorPriorityWeights}
          t={t}
          onChangeForm={onChangeForm}
          onChangeBotAuthors={onChangeBotAuthors}
          onChangeAuthorPriorityWeights={onChangeAuthorPriorityWeights}
        />

        <QuarantinedChecksEditor
          checks={form.quarantined_checks ?? []}
          canWritePolicies={canWritePolicies}
          locale={locale}
          onChange={(quarantined_checks) => onChangeForm({ ...form, quarantined_checks })}
          testIdPrefix="global-quarantine-editor"
        />
      </AppCollapsible>

      {!isDirty && (
        <div
          className={cn(
            'flex flex-wrap items-center justify-between gap-3',
            advancedOpen && 'pt-5 mt-5 border-t border-[var(--app-border)]',
          )}
        >
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant="neutral" className="font-mono">
              CAS v{form.version}
            </Badge>
          </div>
          {canWritePolicies && (
            <Button type="submit" disabled={saving}>
              <Save className="h-4 w-4" />
              <span>{t.policies.save}</span>
            </Button>
          )}
        </div>
      )}
    </DomainCard>
  )
}
