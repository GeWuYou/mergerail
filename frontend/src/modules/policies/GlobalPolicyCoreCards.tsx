import { AppSelect, DomainCard, Input, Label } from '@gewuyou/gkit-ui'
import type { GlobalPolicy } from '@/api/client'
import { NumericInput } from '@/components/ui/NumericInput'
import type { getMessages } from '@/locales'
import { buildMergeMethodOptions } from './policyHelpers'

interface GlobalPolicyCoreCardsProps {
  form: GlobalPolicy
  canWritePolicies: boolean
  holdLabelsText: string
  wfText: string
  allowText: string
  denyText: string
  t: ReturnType<typeof getMessages>
  onChangeForm: (next: GlobalPolicy) => void
  onChangeHoldLabels: (value: string) => void
  onChangeWf: (value: string) => void
  onChangeAllow: (value: string) => void
  onChangeDeny: (value: string) => void
}

export function GlobalPolicyCoreCards({
  form,
  canWritePolicies,
  holdLabelsText,
  wfText,
  allowText,
  denyText,
  t,
  onChangeForm,
  onChangeHoldLabels,
  onChangeWf,
  onChangeAllow,
  onChangeDeny,
}: GlobalPolicyCoreCardsProps) {
  return (
    <>
      <div className="grid grid-cols-1 @5xl/main:grid-cols-2 gap-4 sm:gap-6 min-w-0">
        <DomainCard title={t.policies.sectionMerge}>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 min-w-0">
            <div className="space-y-1.5">
              <Label>{t.policies.enrollmentMode}</Label>
              <AppSelect
                layout="field"
                disabled={!canWritePolicies}
                value={form.enrollment_mode}
                ariaLabel={t.policies.enrollmentMode}
                onValueChange={(v) => onChangeForm({ ...form, enrollment_mode: v as GlobalPolicy['enrollment_mode'] })}
                options={[
                  { value: 'label', label: t.policies.enrollmentModeLabel },
                  { value: 'auto_ready', label: t.policies.enrollmentModeAutoReady },
                  { value: 'auto_merge', label: t.policies.enrollmentModeAutoMerge },
                ]}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t.policies.mergeMethod}</Label>
              <AppSelect
                layout="field"
                disabled={!canWritePolicies}
                value={form.merge_method}
                ariaLabel={t.policies.mergeMethod}
                onValueChange={(v) => onChangeForm({ ...form, merge_method: v as GlobalPolicy['merge_method'] })}
                options={buildMergeMethodOptions(t.policies)}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t.policies.updateStyle}</Label>
              <AppSelect
                layout="field"
                disabled={!canWritePolicies}
                value={form.update_style}
                ariaLabel={t.policies.updateStyle}
                onValueChange={(v) => onChangeForm({ ...form, update_style: v as GlobalPolicy['update_style'] })}
                options={[
                  { value: 'merge', label: t.policies.updateStyleMerge },
                  { value: 'rebase', label: t.policies.updateStyleRebase },
                ]}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t.policies.deleteBranch}</Label>
              <AppSelect
                layout="field"
                disabled={!canWritePolicies}
                value={form.delete_branch_after_merge}
                ariaLabel={t.policies.deleteBranch}
                onValueChange={(v) =>
                  onChangeForm({ ...form, delete_branch_after_merge: v as GlobalPolicy['delete_branch_after_merge'] })
                }
                options={[
                  { value: 'repo_default', label: t.policies.deleteBranchRepoDefault },
                  { value: 'true', label: t.policies.deleteBranchTrue },
                  { value: 'false', label: t.policies.deleteBranchFalse },
                ]}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t.policies.requiredChecksMode}</Label>
              <AppSelect
                layout="field"
                disabled={!canWritePolicies}
                value={form.required_checks_mode}
                ariaLabel={t.policies.requiredChecksMode}
                onValueChange={(v) =>
                  onChangeForm({ ...form, required_checks_mode: v as GlobalPolicy['required_checks_mode'] })
                }
                options={[
                  { value: 'branch_protection', label: t.policies.checksModeBranchProtection },
                  { value: 'explicit', label: t.policies.checksModeExplicit },
                  { value: 'any_success', label: t.policies.checksModeAnySuccess },
                ]}
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t.policies.onActivePush}</Label>
              <AppSelect
                layout="field"
                disabled={!canWritePolicies}
                value={form.on_active_push}
                ariaLabel={t.policies.onActivePush}
                onValueChange={(v) => onChangeForm({ ...form, on_active_push: v as GlobalPolicy['on_active_push'] })}
                options={[
                  { value: 'reverify', label: t.policies.onActivePushReverify },
                  { value: 'requeue_tail', label: t.policies.onActivePushRequeueTail },
                  { value: 'eject', label: t.policies.onActivePushEject },
                ]}
              />
            </div>
          </div>
        </DomainCard>

        <DomainCard title={t.policies.sectionTimeouts}>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 min-w-0">
            {[
              {
                id: 'policy-ci-timeout',
                label: t.policies.ciTimeout,
                min: 1,
                max: 360,
                value: form.ci_timeout_min,
                key: 'ci_timeout_min' as const,
              },
              {
                id: 'policy-ci-appear-timeout',
                label: t.policies.ciAppearTimeout,
                min: 10,
                max: 1800,
                value: form.ci_appear_timeout_sec,
                key: 'ci_appear_timeout_sec' as const,
              },
              {
                id: 'policy-reconcile-active',
                label: t.policies.reconcileActive,
                min: 3,
                max: 300,
                value: form.reconcile_active_sec,
                key: 'reconcile_active_sec' as const,
              },
              {
                id: 'policy-reconcile-idle',
                label: t.policies.reconcileIdle,
                min: 15,
                max: 3600,
                value: form.reconcile_idle_sec,
                key: 'reconcile_idle_sec' as const,
              },
            ].map((field) => (
              <div key={field.id} className="space-y-1.5">
                <Label htmlFor={field.id}>{field.label}</Label>
                <NumericInput
                  id={field.id}
                  min={field.min}
                  max={field.max}
                  disabled={!canWritePolicies}
                  value={field.value}
                  onValueChange={(v) => onChangeForm({ ...form, [field.key]: v })}
                />
              </div>
            ))}
          </div>
        </DomainCard>
      </div>

      <DomainCard title={t.policies.sectionScope}>
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 min-w-0">
          <div className="space-y-1.5">
            <Label htmlFor="policy-hold-labels">{t.policies.holdLabels}</Label>
            <Input
              id="policy-hold-labels"
              disabled={!canWritePolicies}
              value={holdLabelsText}
              onChange={(e) => onChangeHoldLabels(e.target.value)}
              placeholder="do-not-merge, wip, hold"
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-main-workflows">{t.policies.mainWorkflows}</Label>
            <Input
              id="policy-main-workflows"
              disabled={!canWritePolicies}
              value={wfText}
              onChange={(e) => onChangeWf(e.target.value)}
              placeholder="ci.yml, ci.yaml"
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-allowlist">{t.policies.allowlist}</Label>
            <Input
              id="policy-allowlist"
              disabled={!canWritePolicies}
              value={allowText}
              onChange={(e) => onChangeAllow(e.target.value)}
              placeholder="acme/*"
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="policy-denylist">{t.policies.denylist}</Label>
            <Input
              id="policy-denylist"
              disabled={!canWritePolicies}
              value={denyText}
              onChange={(e) => onChangeDeny(e.target.value)}
              placeholder="org/legacy-*"
            />
          </div>
        </div>
      </DomainCard>
    </>
  )
}
