import { AppCodeBlock, AppSegmentedControl } from '@gewuyou/gkit-ui'
import type { ClientSnippetTab } from './cliMcpQuickstartBuilders'

export interface CopySnippetRowProps {
  text: string
  copied?: boolean
  ariaLabel: string
  alignStart?: boolean
  onCopy: () => void
}

export function CopySnippetRow({ text, ariaLabel, onCopy }: CopySnippetRowProps) {
  return <AppCodeBlock code={text} scrollable={!text.includes('\n')} copyLabel={ariaLabel} onCopied={onCopy} />
}

export function ClientSnippetSwitcher({
  active,
  snippets,
  copiedKey,
  keyPrefix,
  labels,
  onSelect,
  onCopy,
}: {
  active: ClientSnippetTab
  snippets: Record<ClientSnippetTab, string>
  copiedKey: string | null
  keyPrefix: string
  labels: { claude: string; codex: string; json: string; copyJson: string; copyCommand: string }
  onSelect: (tab: ClientSnippetTab) => void
  onCopy: (key: string, value: string) => void
}) {
  return (
    <div className="space-y-2">
      <AppSegmentedControl
        value={active}
        onValueChange={onSelect}
        size="xs"
        scrollable
        options={[
          { value: 'claude', label: labels.claude },
          { value: 'codex', label: labels.codex },
          { value: 'json', label: labels.json },
        ]}
      />
      <CopySnippetRow
        text={snippets[active]}
        copied={copiedKey === `${keyPrefix}-${active}`}
        ariaLabel={active === 'json' ? labels.copyJson : labels.copyCommand}
        alignStart
        onCopy={() => onCopy(`${keyPrefix}-${active}`, snippets[active])}
      />
    </div>
  )
}
