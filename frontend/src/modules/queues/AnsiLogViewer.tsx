import { AppAnsiLogViewer, Badge, parseAnsiSegments, stripAnsi } from '@gewuyou/gkit-ui'
import { ExternalLink, ShieldAlert } from 'lucide-react'
import type { FailedJobSummary } from '@/api/client'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export { parseAnsiSegments, stripAnsi }

export function AnsiLogViewer({
  job,
  locale,
  defaultExpanded = false,
}: {
  job: FailedJobSummary
  locale: Locale
  defaultExpanded?: boolean
}) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const rawText = job.log_tail?.trim() ?? ''

  return (
    <li className="list-none">
      <AppAnsiLogViewer
        content={rawText}
        title={job.name}
        badge={
          <span className="inline-flex items-center gap-1.5">
            <Badge variant="danger">{job.conclusion}</Badge>
            {job.quarantined && (
              <Badge variant="warning" data-testid={`quarantined-job-${job.id}`}>
                <ShieldAlert className="h-3 w-3" aria-hidden="true" />
                <span>{t.wave3.quarantine.badge}</span>
              </Badge>
            )}
          </span>
        }
        actions={
          job.url ? (
            <a
              href={job.url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-xs text-[var(--app-primary-text)] hover:underline"
            >
              {t.queues.diagnostics.open}
              <ExternalLink className="h-3 w-3" />
            </a>
          ) : undefined
        }
        collapsible
        defaultExpanded={defaultExpanded}
        searchable={rawText.length > 0}
        copyable={rawText.length > 0}
        maxHeightClassName="max-h-60"
        emptyText={t.queues.diagnostics.noLogTail}
        testId={`ansi-log-${job.id}`}
        onCopySuccess={() => showToast('success', t.status.copied)}
        onCopyError={() => showToast('error', t.status.clipboardUnavailable)}
      />
    </li>
  )
}
