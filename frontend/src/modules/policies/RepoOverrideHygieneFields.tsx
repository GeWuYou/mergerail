import { AppSelect, Input, Label } from '@gewuyou/gkit-ui'
import type { getMessages } from '@/locales'
import { AuthorPriorityWeightsEditor } from './PolicyKeyValueEditors'
import { type TriSelectValue } from './wave3PolicyHelpers'

interface RepoOverrideHygieneFieldsProps {
  autoReadySkipFailedCI: TriSelectValue
  prCommandsEnabled: TriSelectValue
  botAuthors: string
  authorPriorityWeights: Record<string, string>
  canWritePolicies?: boolean
  t: ReturnType<typeof getMessages>
  onChangeAutoReadySkipFailedCI: (v: TriSelectValue) => void
  onChangePRCommandsEnabled: (v: TriSelectValue) => void
  onChangeBotAuthors: (v: string) => void
  onChangeAuthorPriorityWeights: (v: Record<string, string>) => void
}

export function RepoOverrideHygieneFields({
  autoReadySkipFailedCI,
  prCommandsEnabled,
  botAuthors,
  authorPriorityWeights,
  canWritePolicies = true,
  t,
  onChangeAutoReadySkipFailedCI,
  onChangePRCommandsEnabled,
  onChangeBotAuthors,
  onChangeAuthorPriorityWeights,
}: RepoOverrideHygieneFieldsProps) {
  const triOptions = [
    { value: 'inherit', label: t.policies.inheritGlobal },
    { value: 'true', label: t.policies.optionTrue },
    { value: 'false', label: t.policies.optionFalse },
  ]
  return (
    <>
      <div className="space-y-1.5">
        <Label>{t.policies.overrideAutoReadySkipFailedCI}</Label>
        <AppSelect
          layout="field"
          value={autoReadySkipFailedCI}
          ariaLabel={t.policies.overrideAutoReadySkipFailedCI}
          onValueChange={(v) => onChangeAutoReadySkipFailedCI(v as TriSelectValue)}
          options={triOptions}
        />
      </div>
      <div className="space-y-1.5">
        <Label>{t.policies.overridePRCommandsEnabled}</Label>
        <AppSelect
          layout="field"
          value={prCommandsEnabled}
          ariaLabel={t.policies.overridePRCommandsEnabled}
          onValueChange={(v) => onChangePRCommandsEnabled(v as TriSelectValue)}
          options={triOptions}
        />
      </div>
      <div className="space-y-1.5 @md/card:col-span-2">
        <Label htmlFor="ov-bot-authors">{t.policies.overrideBotAuthors}</Label>
        <Input
          id="ov-bot-authors"
          value={botAuthors}
          placeholder={t.policies.inheritGlobalPlaceholder}
          onChange={(e) => onChangeBotAuthors(e.target.value)}
        />
      </div>
      <div className="space-y-1.5 @md/card:col-span-2" data-testid="ov-author-priority-weights-editor">
        <Label>{t.policies.overrideAuthorPriorityWeights}</Label>
        <AuthorPriorityWeightsEditor
          value={authorPriorityWeights}
          onChange={onChangeAuthorPriorityWeights}
          readOnly={!canWritePolicies}
          wave3Msg={t.wave3}
        />
      </div>
    </>
  )
}
