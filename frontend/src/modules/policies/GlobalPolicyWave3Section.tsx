import { ShieldCheck } from 'lucide-react'
import { DomainCard, Input, Label, SettingSwitchList } from '@gewuyou/gkit-ui'
import type { GlobalPolicy } from '@/api/client'
import type { getMessages } from '@/locales'
import { CsvListInput } from './CsvListInput'
import { CodeownersTeamMembersEditor } from './PolicyKeyValueEditors'

interface GlobalPolicyWave3SectionProps {
  form: GlobalPolicy
  canWritePolicies: boolean
  codeownersTeamMap: Record<string, string>
  t: ReturnType<typeof getMessages>
  onChangeForm: (next: GlobalPolicy) => void
  onChangeCodeownersTeamMap: (next: Record<string, string>) => void
}

export function GlobalPolicyWave3Section({
  form,
  canWritePolicies,
  codeownersTeamMap,
  t,
  onChangeForm,
  onChangeCodeownersTeamMap,
}: GlobalPolicyWave3SectionProps) {
  const w = t.wave3

  return (
    <DomainCard title={w.sectionTitle} description={w.sectionDesc} icon={ShieldCheck}>
      <div data-testid="global-policy-wave3-section" className="space-y-5 min-w-0">
        <div className="space-y-3">
          <h4 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] m-0">
            {w.commitStatusGroup}
          </h4>
          <SettingSwitchList
            items={[
              {
                id: 'policy-pr-commit-status-enabled',
                label: w.prCommitStatusEnabled,
                description: w.prCommitStatusEnabledHint,
                checked: Boolean(form.pr_commit_status_enabled),
                disabled: !canWritePolicies,
                onCheckedChange: (v) => onChangeForm({ ...form, pr_commit_status_enabled: v }),
              },
            ]}
          />
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4 min-w-0">
            <div className="space-y-1.5">
              <Label htmlFor="policy-pr-commit-status-context">{w.prCommitStatusContext}</Label>
              <Input
                id="policy-pr-commit-status-context"
                disabled={!canWritePolicies}
                value={form.pr_commit_status_context ?? ''}
                onChange={(e) => onChangeForm({ ...form, pr_commit_status_context: e.target.value })}
                placeholder="mergerail/queue"
                maxLength={128}
              />
              <p className="text-xs text-[var(--app-fg-muted)] m-0">{w.prCommitStatusContextHint}</p>
            </div>
          </div>
        </div>

        <div className="space-y-3 pt-4 border-t border-[var(--app-border)]">
          <h4 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] m-0">
            {w.twoStageCiGroup}
          </h4>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4 min-w-0">
            <div className="space-y-1.5">
              <Label htmlFor="policy-pre-enqueue-checks">{w.preEnqueueChecks}</Label>
              <CsvListInput
                id="policy-pre-enqueue-checks"
                disabled={!canWritePolicies}
                values={form.pre_enqueue_required_checks ?? []}
                placeholder="ci / lint, ci / unit"
                onChangeValues={(next) => onChangeForm({ ...form, pre_enqueue_required_checks: next })}
              />
              <p className="text-xs text-[var(--app-fg-muted)] m-0">{w.preEnqueueChecksHint}</p>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="policy-queue-required-checks">{w.queueRequiredChecks}</Label>
              <CsvListInput
                id="policy-queue-required-checks"
                disabled={!canWritePolicies}
                values={form.queue_required_checks ?? []}
                placeholder="ci / integration, ci / e2e"
                onChangeValues={(next) => onChangeForm({ ...form, queue_required_checks: next })}
              />
              <p className="text-xs text-[var(--app-fg-muted)] m-0">{w.queueRequiredChecksHint}</p>
            </div>
          </div>
        </div>

        <div className="space-y-3 pt-4 border-t border-[var(--app-border)]">
          <h4 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] m-0">
            {w.codeownersGroup}
          </h4>
          <SettingSwitchList
            items={[
              {
                id: 'policy-require-codeowners-approval',
                label: w.requireCodeownersApproval,
                description: w.requireCodeownersApprovalHint,
                checked: Boolean(form.require_codeowners_approval),
                disabled: !canWritePolicies,
                onCheckedChange: (v) => onChangeForm({ ...form, require_codeowners_approval: v }),
              },
              {
                id: 'policy-dismiss-stale-approvals',
                label: w.dismissStaleApprovals,
                description: w.dismissStaleApprovalsHint,
                checked: Boolean(form.dismiss_stale_approvals_on_head_change),
                disabled: !canWritePolicies,
                onCheckedChange: (v) => onChangeForm({ ...form, dismiss_stale_approvals_on_head_change: v }),
              },
            ]}
          />
          <div className="space-y-1.5" data-testid="global-codeowners-team-editor">
            <Label>{w.codeownersTeamMembers}</Label>
            <CodeownersTeamMembersEditor
              value={codeownersTeamMap}
              onChange={onChangeCodeownersTeamMap}
              readOnly={!canWritePolicies}
              wave3Msg={w}
            />
            <p className="text-xs text-[var(--app-fg-muted)] m-0">{w.codeownersTeamMembersHint}</p>
          </div>
        </div>

        <div className="space-y-3 pt-4 border-t border-[var(--app-border)]">
          <h4 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] m-0">
            {w.redMainGroup}
          </h4>
          <SettingSwitchList
            items={[
              {
                id: 'policy-auto-pause-red-main',
                label: w.autoPauseOnRedMain,
                description: w.autoPauseOnRedMainHint,
                checked: Boolean(form.auto_pause_on_red_main),
                disabled: !canWritePolicies,
                onCheckedChange: (v) => onChangeForm({ ...form, auto_pause_on_red_main: v }),
              },
              {
                id: 'policy-auto-resume-green-main',
                label: w.autoResumeOnGreenMain,
                description: w.autoResumeOnGreenMainHint,
                checked: Boolean(form.auto_resume_on_green_main),
                disabled: !canWritePolicies,
                onCheckedChange: (v) => onChangeForm({ ...form, auto_resume_on_green_main: v }),
              },
            ]}
          />
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4 min-w-0">
            <div className="space-y-1.5">
              <Label htmlFor="policy-red-main-workflows">{w.redMainWorkflows}</Label>
              <CsvListInput
                id="policy-red-main-workflows"
                disabled={!canWritePolicies}
                values={form.red_main_workflows ?? []}
                placeholder="ci.yml, release-gate.yml"
                onChangeValues={(next) => onChangeForm({ ...form, red_main_workflows: next })}
              />
              <p className="text-xs text-[var(--app-fg-muted)] m-0">{w.redMainWorkflowsHint}</p>
            </div>
          </div>
        </div>

        <div className="space-y-3 pt-4 border-t border-[var(--app-border)]">
          <h4 className="text-xs font-semibold uppercase tracking-wide text-[var(--app-fg-muted)] m-0">
            {w.starvationGroup}
          </h4>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 min-w-0">
            <div className="space-y-1.5">
              <Label htmlFor="policy-priority-aging-sec">{w.priorityAgingSecPerPoint}</Label>
              <Input
                id="policy-priority-aging-sec"
                type="number"
                min={0}
                max={86400}
                disabled={!canWritePolicies}
                value={form.priority_aging_sec_per_point ?? 0}
                onChange={(e) => onChangeForm({ ...form, priority_aging_sec_per_point: Number(e.target.value) })}
              />
              <p className="text-xs text-[var(--app-fg-muted)] m-0">{w.priorityAgingSecPerPointHint}</p>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="policy-max-preemptions-per-pr">{w.maxPreemptionsPerPr}</Label>
              <Input
                id="policy-max-preemptions-per-pr"
                type="number"
                min={0}
                max={100}
                disabled={!canWritePolicies}
                value={form.max_preemptions_per_pr ?? 0}
                onChange={(e) => onChangeForm({ ...form, max_preemptions_per_pr: Number(e.target.value) })}
              />
              <p className="text-xs text-[var(--app-fg-muted)] m-0">{w.maxPreemptionsPerPrHint}</p>
            </div>
          </div>
        </div>
      </div>
    </DomainCard>
  )
}
