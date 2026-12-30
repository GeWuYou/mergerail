import { useId, useState } from 'react'
import { AppCollapsible, AppScrollArea, AppTableExpandButton } from '@gewuyou/gkit-ui'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

interface AuditMetadataCellProps {
  id: string
  summary: string
  metadataJson?: string
}

function parseNonEmptyMetadata(raw?: string): string | null {
  if (!raw) return null
  const trimmed = raw.trim()
  if (!trimmed || trimmed === '{}') return null
  try {
    const parsed = JSON.parse(trimmed) as unknown
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed) && Object.keys(parsed).length === 0) {
      return null
    }
    return JSON.stringify(parsed, null, 2)
  } catch {
    return trimmed
  }
}

export function AuditMetadataCell({ id, summary, metadataJson }: AuditMetadataCellProps) {
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)
  const [open, setOpen] = useState(false)
  const panelId = `audit-meta-${id}-${useId()}`
  const formatted = parseNonEmptyMetadata(metadataJson)
  const toggleLabel = open ? t.audit.hideMetadata : t.audit.showMetadata

  return (
    <div className="space-y-1.5 min-w-0">
      <div className="flex items-start gap-1.5 min-w-0">
        <p className="text-sm text-[var(--app-fg)] leading-relaxed break-words flex-1 min-w-0 m-0">{summary}</p>
        {formatted && (
          <AppTableExpandButton
            expanded={open}
            label={toggleLabel}
            aria-controls={panelId}
            className="h-6 w-6 shrink-0"
            onClick={() => setOpen((prev) => !prev)}
          />
        )}
      </div>
      {formatted && (
        <AppCollapsible open={open} id={panelId} testId={`audit-meta-collapsible-${id}`} innerClassName="pt-1">
          <AppScrollArea
            orientation="both"
            className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 max-w-full"
            viewportClassName="max-h-64"
          >
            <pre className="p-2.5 font-mono text-xs leading-relaxed text-[var(--app-fg-muted)] whitespace-pre-wrap break-all m-0">
              {formatted}
            </pre>
          </AppScrollArea>
        </AppCollapsible>
      )}
    </div>
  )
}
