import { AppCodeBlock, useCopyWithFeedback } from '@gewuyou/gkit-ui'
import { Check, Copy, FileWarning } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { AppScrollArea } from '@/components/ui/controls'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { buildLocalRebaseCommand, type EventConflictDetails } from './eventConflictDetails'

export interface EventDetailPanelProps {
  resolvedMessage: string
  conflictDetails: EventConflictDetails | null
  locale: Locale
}

export function EventDetailPanel({ resolvedMessage, conflictDetails, locale }: EventDetailPanelProps) {
  const t = getMessages(locale)
  const showToast = useUIStore((s) => s.showToast)
  const { copiedKey, copy } = useCopyWithFeedback()

  const conflictFiles = conflictDetails?.conflictFiles ?? []
  const hasConflictFiles = conflictFiles.length > 0
  const showRebaseHint = Boolean(conflictDetails && (hasConflictFiles || conflictDetails.baseBranch))
  const rebaseCommand = showRebaseHint ? buildLocalRebaseCommand(conflictDetails?.baseBranch || 'main') : ''
  const fullMessageText = conflictDetails?.rawReason?.trim() || resolvedMessage
  const pathsCopied = copiedKey === 'conflict-files'

  async function handleCopyPaths() {
    const ok = await copy(conflictFiles.join('\n'), 'conflict-files')
    if (ok) {
      showToast('success', t.events.copied)
    }
  }

  return (
    <div data-testid="event-detail-panel" className="space-y-3 text-xs min-w-0">
      {hasConflictFiles && (
        <div className="space-y-1.5 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="inline-flex items-center gap-1.5 font-semibold text-[var(--app-danger)]">
              <FileWarning className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
              <span>
                {t.events.conflictFilesTitle} ({conflictFiles.length})
              </span>
            </div>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-xs"
              onClick={() => void handleCopyPaths()}
            >
              {pathsCopied ? (
                <Check className="h-3.5 w-3.5 text-[var(--app-success)]" aria-hidden="true" />
              ) : (
                <Copy className="h-3.5 w-3.5" aria-hidden="true" />
              )}
              <span>{pathsCopied ? t.events.copied : t.events.copyConflictFiles}</span>
            </Button>
          </div>

          <AppScrollArea className="max-h-44 rounded-lg border border-[var(--app-border)] bg-[var(--app-surface)]">
            <ul className="m-0 list-none divide-y divide-[var(--app-border)]/60 p-0">
              {conflictFiles.map((filePath) => (
                <li
                  key={filePath}
                  className="px-3 py-1.5 font-mono text-[11px] text-[var(--app-fg)] break-all select-all"
                >
                  {filePath}
                </li>
              ))}
            </ul>
          </AppScrollArea>
        </div>
      )}

      {showRebaseHint && (
        <AppCodeBlock
          label={t.events.rebaseHintTitle}
          code={rebaseCommand}
          scrollable
          copyLabel={t.events.copyCommand}
          onCopied={() => showToast('success', t.events.copied)}
        />
      )}

      <AppCodeBlock
        label={t.events.rawMessageTitle}
        code={fullMessageText}
        copyLabel={t.status.copy}
        onCopied={() => showToast('success', t.events.copied)}
      />
    </div>
  )
}
