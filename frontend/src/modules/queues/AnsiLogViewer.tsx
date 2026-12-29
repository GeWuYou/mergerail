import { useMemo, useState } from 'react'
import { AppScrollArea, Badge, Button, useCopyWithFeedback } from '@gewuyou/gkit-ui'
import { Check, ChevronDown, Copy, ExternalLink } from 'lucide-react'
import type { FailedJobSummary } from '@/api/client'
import { cn } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

interface AnsiSegment {
  text: string
  className?: string
}

const ESC = String.fromCharCode(0x1b)
const BEL = String.fromCharCode(0x07)
const ANSI_OSC_RE = new RegExp(`${ESC}\\][^${BEL}${ESC}]*(?:${BEL}|${ESC}\\\\)`, 'g')
const ANSI_SGR_RE = new RegExp(`${ESC}\\[([0-9;]*)m`, 'g')
const ANSI_NON_SGR_CSI_RE = new RegExp(`${ESC}\\[[0-9;?]*[ -/]*[A-LN-Za-ln-z@~]`, 'g')
const ANSI_STRIP_ALL_RE = new RegExp(
  `${ESC}\\][^${BEL}${ESC}]*(?:${BEL}|${ESC}\\\\)|${ESC}\\[[0-9;?]*[ -/]*[@-~]|${ESC}[@-Z\\\\-_]`,
  'g',
)

export function stripAnsi(raw: string): string {
  return raw.replace(ANSI_STRIP_ALL_RE, '')
}

function mapSgrCodes(codes: number[], prev: { color?: string; bold?: boolean; dim?: boolean }) {
  const next = { ...prev }
  if (codes.length === 0) {
    return {}
  }
  for (const code of codes) {
    if (code === 0) {
      next.color = undefined
      next.bold = false
      next.dim = false
    } else if (code === 1) {
      next.bold = true
    } else if (code === 2) {
      next.dim = true
    } else if (code === 22) {
      next.bold = false
      next.dim = false
    } else if (code === 31 || code === 91) {
      next.color = 'text-[var(--app-danger)]'
    } else if (code === 32 || code === 92) {
      next.color = 'text-[var(--app-success)]'
    } else if (code === 33 || code === 93) {
      next.color = 'text-[var(--app-warning)]'
    } else if (code === 34 || code === 94 || code === 36 || code === 96) {
      next.color = 'text-[var(--app-info)]'
    } else if (code === 35 || code === 95) {
      next.color = 'text-[var(--app-primary-text)]'
    } else if (code === 39) {
      next.color = undefined
    }
  }
  return next
}

export function parseAnsiSegments(raw: string): AnsiSegment[] {
  const cleaned = raw.replace(ANSI_OSC_RE, '').replace(ANSI_NON_SGR_CSI_RE, '')
  const segments: AnsiSegment[] = []
  let style: { color?: string; bold?: boolean; dim?: boolean } = {}
  let lastIdx = 0
  ANSI_SGR_RE.lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = ANSI_SGR_RE.exec(cleaned)) !== null) {
    if (match.index > lastIdx) {
      segments.push({
        text: cleaned.slice(lastIdx, match.index),
        className: cn(style.color, style.bold && 'font-semibold', style.dim && 'opacity-70') || undefined,
      })
    }
    const codes = match[1]
      ? match[1]
          .split(';')
          .map((n) => Number.parseInt(n, 10))
          .filter((n) => !Number.isNaN(n))
      : [0]
    style = mapSgrCodes(codes, style)
    lastIdx = ANSI_SGR_RE.lastIndex
  }
  if (lastIdx < cleaned.length) {
    segments.push({
      text: cleaned.slice(lastIdx),
      className: cn(style.color, style.bold && 'font-semibold', style.dim && 'opacity-70') || undefined,
    })
  }
  return segments
}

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
  const [expanded, setExpanded] = useState(defaultExpanded)
  const { copiedKey, copy } = useCopyWithFeedback({
    onSuccess: () => showToast('success', t.status.copied),
    onError: () => showToast('error', t.status.clipboardUnavailable),
  })

  const rawText = job.log_tail?.trim() ?? ''
  const plainText = useMemo(() => (rawText ? stripAnsi(rawText) : ''), [rawText])
  const segments = useMemo(() => (rawText ? parseAnsiSegments(rawText) : []), [rawText])
  const copied = copiedKey === String(job.id)

  return (
    <li className="rounded-lg border border-[var(--app-border)] bg-[var(--app-surface-muted)]/40 p-2.5 space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center flex-wrap gap-1.5 min-w-0">
          <span className="font-mono text-xs font-semibold text-[var(--app-fg)] break-all">{job.name}</span>
          <Badge variant="danger">{job.conclusion}</Badge>
        </div>
        <div className="flex items-center gap-1.5 shrink-0">
          {job.url && (
            <a
              href={job.url}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-xs text-[var(--app-primary-text)] hover:underline"
            >
              {t.queues.diagnostics.open}
              <ExternalLink className="h-3 w-3" />
            </a>
          )}
          {rawText && (
            <Button
              type="button"
              variant="ghost"
              size="iconSm"
              aria-label={t.p1.queues.ansiCopy}
              onClick={() => void copy(String(job.id), plainText)}
            >
              {copied ? <Check className="h-3.5 w-3.5 text-[var(--app-success)]" /> : <Copy className="h-3.5 w-3.5" />}
            </Button>
          )}
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-expanded={expanded}
            onClick={() => setExpanded((v) => !v)}
          >
            <ChevronDown className={cn('h-3.5 w-3.5 transition-transform', expanded && 'rotate-180')} />
            <span>{expanded ? t.queues.diagnostics.hideLogs : t.queues.diagnostics.showLogs}</span>
          </Button>
        </div>
      </div>
      {expanded && (
        <AppScrollArea
          type="hover"
          className="rounded-md border border-[var(--app-border)] bg-[var(--app-surface)]"
          viewportClassName="max-h-60"
        >
          <pre
            data-testid={`ansi-log-${job.id}`}
            className="p-2.5 font-mono text-xs text-[var(--app-fg-muted)] whitespace-pre-wrap break-all m-0"
          >
            {segments.length > 0
              ? segments.map((seg, i) => (
                  <span key={i} className={seg.className}>
                    {seg.text}
                  </span>
                ))
              : t.queues.diagnostics.noLogTail}
          </pre>
        </AppScrollArea>
      )}
    </li>
  )
}
