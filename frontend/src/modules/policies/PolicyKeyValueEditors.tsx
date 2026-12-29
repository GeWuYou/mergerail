import { AppKeyValueEditor } from '@gewuyou/gkit-ui'
import type { getMessages } from '@/locales'
import { validateAuthorKey, validateAuthorWeightValue, validateTeamMembersValue } from './wave3PolicyHelpers'

type Wave3Messages = ReturnType<typeof getMessages>['wave3']

export function AuthorPriorityWeightsEditor({
  value,
  onChange,
  readOnly,
  wave3Msg,
}: {
  value: Record<string, string>
  onChange: (next: Record<string, string>) => void
  readOnly: boolean
  wave3Msg: Wave3Messages
}) {
  return (
    <AppKeyValueEditor
      value={value}
      onChange={onChange}
      readOnly={readOnly}
      keyLabel={wave3Msg.kvAuthorKey}
      valueLabel={wave3Msg.kvWeightValue}
      keyPlaceholder="renovate[bot]"
      valuePlaceholder="95"
      addLabel={wave3Msg.kvAddWeight}
      emptyLabel={wave3Msg.kvEmptyWeights}
      maxEntries={50}
      validateKey={(key, allKeys) => validateAuthorKey(key, allKeys, wave3Msg)}
      validateValue={(val) => validateAuthorWeightValue(val, wave3Msg)}
    />
  )
}

export function CodeownersTeamMembersEditor({
  value,
  onChange,
  readOnly,
  wave3Msg,
}: {
  value: Record<string, string>
  onChange: (next: Record<string, string>) => void
  readOnly: boolean
  wave3Msg: Wave3Messages
}) {
  return (
    <AppKeyValueEditor
      value={value}
      onChange={onChange}
      readOnly={readOnly}
      keyLabel={wave3Msg.codeownersTeamKeyLabel}
      valueLabel={wave3Msg.codeownersMembersValLabel}
      keyPlaceholder="@org/platform"
      valuePlaceholder="alice, bob"
      addLabel={wave3Msg.codeownersAddTeam}
      emptyLabel={wave3Msg.codeownersEmptyTeams}
      maxEntries={100}
      validateValue={(val) => validateTeamMembersValue(val, wave3Msg)}
    />
  )
}
