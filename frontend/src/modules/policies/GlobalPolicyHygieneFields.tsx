import type { GlobalPolicy } from '@/api/client'
import { Input, Label, SettingSwitchList } from '@gewuyou/gkit-ui'
import type { getMessages } from '@/locales'
import { AuthorPriorityWeightsEditor } from './PolicyKeyValueEditors'

interface GlobalPolicyHygieneFieldsProps {
  form: GlobalPolicy
  canWritePolicies: boolean
  botAuthorsText: string
  authorPriorityWeights: Record<string, string>
  t: ReturnType<typeof getMessages>
  onChangeForm: (next: GlobalPolicy) => void
  onChangeBotAuthors: (value: string) => void
  onChangeAuthorPriorityWeights: (value: Record<string, string>) => void
}

export function GlobalPolicyHygieneFields({
  form,
  canWritePolicies,
  botAuthorsText,
  authorPriorityWeights,
  t,
  onChangeForm,
  onChangeBotAuthors,
  onChangeAuthorPriorityWeights,
}: GlobalPolicyHygieneFieldsProps) {
  return (
    <div className="space-y-4">
      <SettingSwitchList
        items={[
          {
            id: 'policy-auto-ready-skip-failed-ci',
            label: t.policies.autoReadySkipFailedCI,
            description: t.policies.autoReadySkipFailedCIHint,
            checked: Boolean(form.auto_ready_skip_failed_ci),
            disabled: !canWritePolicies,
            onCheckedChange: (v) => onChangeForm({ ...form, auto_ready_skip_failed_ci: v }),
          },
          {
            id: 'policy-pr-commands-enabled',
            label: t.policies.prCommandsEnabled,
            description: t.policies.prCommandsEnabledHint,
            checked: form.pr_commands_enabled ?? true,
            disabled: !canWritePolicies,
            onCheckedChange: (v) => onChangeForm({ ...form, pr_commands_enabled: v }),
          },
        ]}
      />

      <div className="grid grid-cols-1 @2xl/card:grid-cols-2 gap-4 min-w-0">
        <div className="space-y-1.5">
          <Label htmlFor="policy-bot-authors">{t.policies.botAuthors}</Label>
          <Input
            id="policy-bot-authors"
            disabled={!canWritePolicies}
            value={botAuthorsText}
            onChange={(e) => onChangeBotAuthors(e.target.value)}
            placeholder="renovate[bot], dependabot[bot]"
          />
          <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.botAuthorsHint}</p>
        </div>
        <div className="space-y-1.5" data-testid="author-priority-weights-editor">
          <Label>{t.policies.authorPriorityWeights}</Label>
          <AuthorPriorityWeightsEditor
            value={authorPriorityWeights}
            onChange={onChangeAuthorPriorityWeights}
            readOnly={!canWritePolicies}
            wave3Msg={t.wave3}
          />
          <p className="text-xs text-[var(--app-fg-muted)]">{t.policies.authorPriorityWeightsHint}</p>
        </div>
      </div>
    </div>
  )
}
