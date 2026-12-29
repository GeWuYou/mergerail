import { AppSegmentedControl } from '@gewuyou/gkit-ui'
import { Check, Copy } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { AppScrollArea } from '@/components/ui/controls'
import { cn } from '@/lib/utils'
import type { ClientSnippetTab } from './cliMcpQuickstartBuilders'

export interface CopySnippetRowProps {
  text: string
  copied: boolean
  ariaLabel: string
  alignStart?: boolean
  onCopy: () => void
}

export function CopySnippetRow({ text, copied, ariaLabel, alignStart = false, onCopy }: CopySnippetRowProps) {
  return (
    <div
      className={cn(
        'bg-[var(--app-bg)] border border-[var(--app-border)]/80 rounded-lg px-3 py-2 flex gap-2 min-w-0',
        alignStart ? 'items-start sm:items-center' : 'items-center',
      )}
    >
      <AppScrollArea orientation="horizontal" className="min-w-0 flex-1">
        <pre className="m-0 font-mono text-xs text-[var(--app-fg)] leading-5 select-all whitespace-pre">{text}</pre>
      </AppScrollArea>
      <Button
        type="button"
        size="iconSm"
        variant="ghost"
        className="h-7 w-7 shrink-0"
        aria-label={ariaLabel}
        onClick={onCopy}
      >
        {copied ? <Check className="h-3.5 w-3.5 text-[var(--app-success)]" /> : <Copy className="h-3.5 w-3.5" />}
      </Button>
    </div>
  )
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
