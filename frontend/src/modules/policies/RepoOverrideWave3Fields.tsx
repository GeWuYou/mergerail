import { AppSelect, Input, Label } from '@gewuyou/gkit-ui'
import type { getMessages, Locale } from '@/locales'
import { CsvListInput } from './CsvListInput'
import { CodeownersTeamMembersEditor } from './PolicyKeyValueEditors'
import { QuarantinedChecksEditor } from './QuarantinedChecksEditor'
import { type TriSelectValue, type Wave3OverrideDraft } from './wave3PolicyHelpers'

interface RepoOverrideWave3FieldsProps {
  value: Wave3OverrideDraft
  canWritePolicies: boolean
  locale: Locale
  t: ReturnType<typeof getMessages>
  onChange: (next: Wave3OverrideDraft) => void
}

export function RepoOverrideWave3Fields({
  value,
  canWritePolicies,
  locale,
  t,
  onChange,
}: RepoOverrideWave3FieldsProps) {
  const w = t.wave3
  const triOptions = [
    { value: 'inherit', label: t.policies.inheritGlobal },
    { value: 'true', label: t.policies.optionTrue },
    { value: 'false', label: t.policies.optionFalse },
  ]
  const patch = (partial: Partial<Wave3OverrideDraft>) => onChange({ ...value, ...partial })

  const triSelects: Array<{
    key: string
    label: string
    val: TriSelectValue
    field:
      | 'prCommitStatusEnabled'
      | 'requireCodeownersApproval'
      | 'dismissStaleApprovalsOnHeadChange'
      | 'autoPauseOnRedMain'
      | 'autoResumeOnGreenMain'
  }> = [
    {
      key: 'commit-status',
      label: w.prCommitStatusEnabled,
      val: value.prCommitStatusEnabled,
      field: 'prCommitStatusEnabled',
    },
    {
      key: 'codeowners',
      label: w.requireCodeownersApproval,
      val: value.requireCodeownersApproval,
      field: 'requireCodeownersApproval',
    },
    {
      key: 'dismiss-stale',
      label: w.dismissStaleApprovals,
      val: value.dismissStaleApprovalsOnHeadChange,
      field: 'dismissStaleApprovalsOnHeadChange',
    },
    { key: 'red-main-pause', label: w.autoPauseOnRedMain, val: value.autoPauseOnRedMain, field: 'autoPauseOnRedMain' },
    {
      key: 'green-main-resume',
      label: w.autoResumeOnGreenMain,
      val: value.autoResumeOnGreenMain,
      field: 'autoResumeOnGreenMain',
    },
  ]

  return (
    <div
      data-testid="repo-override-wave3-fields"
      className="space-y-4 pt-4 border-t border-[var(--app-border)] min-w-0"
    >
      <h3 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)]">{w.sectionTitle}</h3>

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-end min-w-0">
        {triSelects.map((item) => (
          <div key={item.key} className="space-y-1.5">
            <Label>{item.label}</Label>
            <AppSelect
              layout="field"
              disabled={!canWritePolicies}
              value={item.val}
              ariaLabel={item.label}
              onValueChange={(next) => patch({ [item.field]: next as TriSelectValue })}
              options={triOptions}
            />
          </div>
        ))}

        <div className="space-y-1.5">
          <Label htmlFor="ov-pr-commit-status-context">{w.prCommitStatusContext}</Label>
          <Input
            id="ov-pr-commit-status-context"
            disabled={!canWritePolicies}
            value={value.prCommitStatusContext}
            placeholder={t.policies.inheritGlobalPlaceholder}
            maxLength={128}
            onChange={(e) => patch({ prCommitStatusContext: e.target.value })}
          />
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="ov-pre-enqueue-checks">{w.preEnqueueChecks}</Label>
          <CsvListInput
            id="ov-pre-enqueue-checks"
            disabled={!canWritePolicies}
            values={value.preEnqueueRequiredChecks}
            placeholder={t.policies.inheritGlobalPlaceholder}
            onChangeValues={(next) => patch({ preEnqueueRequiredChecks: next })}
          />
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="ov-queue-required-checks">{w.queueRequiredChecks}</Label>
          <CsvListInput
            id="ov-queue-required-checks"
            disabled={!canWritePolicies}
            values={value.queueRequiredChecks}
            placeholder={t.policies.inheritGlobalPlaceholder}
            onChangeValues={(next) => patch({ queueRequiredChecks: next })}
          />
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="ov-red-main-workflows">{w.redMainWorkflows}</Label>
          <CsvListInput
            id="ov-red-main-workflows"
            disabled={!canWritePolicies}
            values={value.redMainWorkflows}
            placeholder={t.policies.inheritGlobalPlaceholder}
            onChangeValues={(next) => patch({ redMainWorkflows: next })}
          />
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="ov-priority-aging-sec">{w.priorityAgingSecPerPoint}</Label>
          <Input
            id="ov-priority-aging-sec"
            type="number"
            min={0}
            max={86400}
            disabled={!canWritePolicies}
            value={value.priorityAgingSecPerPoint}
            placeholder={t.policies.inheritGlobalPlaceholder}
            onChange={(e) => patch({ priorityAgingSecPerPoint: e.target.value })}
          />
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="ov-max-preemptions-per-pr">{w.maxPreemptionsPerPr}</Label>
          <Input
            id="ov-max-preemptions-per-pr"
            type="number"
            min={0}
            max={100}
            disabled={!canWritePolicies}
            value={value.maxPreemptionsPerPR}
            placeholder={t.policies.inheritGlobalPlaceholder}
            onChange={(e) => patch({ maxPreemptionsPerPR: e.target.value })}
          />
        </div>

        <div className="space-y-1.5 sm:col-span-2" data-testid="ov-codeowners-team-editor">
          <Label>{w.codeownersTeamMembers}</Label>
          <CodeownersTeamMembersEditor
            value={value.codeownersTeamMembers}
            onChange={(next) => patch({ codeownersTeamMembers: next })}
            readOnly={!canWritePolicies}
            wave3Msg={w}
          />
        </div>

        <div className="sm:col-span-2">
          <QuarantinedChecksEditor
            checks={value.quarantinedChecks}
            canWritePolicies={canWritePolicies}
            locale={locale}
            onChange={(next) => patch({ quarantinedChecks: next })}
            testIdPrefix="ov-quarantine-editor"
          />
        </div>
      </div>
    </div>
  )
}
