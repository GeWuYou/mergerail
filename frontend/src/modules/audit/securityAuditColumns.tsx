import { Badge, Tooltip, type DataTableColumn } from '@gewuyou/gkit-ui'
import { Check, Copy } from 'lucide-react'
import type { SecurityAuditLog } from '@/api/client'
import { getAuditActionMeta, getAuditCategoryMeta, getAuditResultMeta } from '@/lib/auditMeta'
import { formatDateTime, formatRelativeTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { AuditMetadataCell } from './AuditMetadataCell'
import { AuditActorCell, formatAuditTarget, shortRequestId } from './SecurityAuditMobileCard'

export function buildSecurityAuditColumns({
  locale,
  copiedReqId,
  onCopyRequestId,
}: {
  locale: Locale
  copiedReqId: string | null
  onCopyRequestId: (reqId: string) => void
}): DataTableColumn<SecurityAuditLog>[] {
  const t = getMessages(locale)
  return [
    {
      key: 'time',
      label: t.audit.time,
      pinned: true,
      sortable: true,
      cellClassName: 'whitespace-nowrap text-xs text-[var(--app-fg-muted)] tabular-nums',
      render: (rec) => (
        <time dateTime={rec.created_at} title={formatDateTime(rec.created_at, locale)}>
          {formatRelativeTime(rec.created_at, locale)}
        </time>
      ),
    },
    {
      key: 'category',
      label: t.audit.category,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        const meta = getAuditCategoryMeta(rec.category, locale)
        return <Badge variant={meta.tone}>{meta.label}</Badge>
      },
    },
    {
      key: 'action',
      label: t.audit.action,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        const meta = getAuditActionMeta(rec.action, locale)
        return (
          <Badge variant={meta.tone} title={rec.action}>
            {meta.label}
          </Badge>
        )
      },
    },
    {
      key: 'result',
      label: t.audit.result,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        const meta = getAuditResultMeta(rec.result, locale)
        return (
          <Badge variant={meta.tone} dot>
            {meta.label}
          </Badge>
        )
      },
    },
    {
      key: 'actor',
      label: t.audit.actor,
      sortable: true,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => <AuditActorCell record={rec} locale={locale} />,
    },
    {
      key: 'target',
      label: t.audit.target,
      cellClassName: 'whitespace-nowrap font-mono text-xs text-[var(--app-fg-muted)]',
      render: (rec) => {
        const target = formatAuditTarget(rec)
        return (
          <span className="block max-w-[240px] truncate" title={target}>
            {target}
          </span>
        )
      },
    },
    {
      key: 'ip',
      label: t.audit.ipAddress,
      cellClassName: 'whitespace-nowrap font-mono text-xs text-[var(--app-fg-muted)] tabular-nums',
      render: (rec) => rec.ip_address || '—',
    },
    {
      key: 'requestId',
      label: t.audit.requestId,
      cellClassName: 'whitespace-nowrap',
      render: (rec) => {
        if (!rec.request_id) return <span className="text-xs text-[var(--app-fg-faint)]">—</span>
        const copied = copiedReqId === rec.request_id
        return (
          <Tooltip content={`${t.audit.copyRequestId}: ${rec.request_id}`} side="top">
            <button
              type="button"
              onClick={() => onCopyRequestId(rec.request_id!)}
              aria-label={`${t.audit.copyRequestId} ${rec.request_id}`}
              className="inline-flex items-center gap-1 rounded-md border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 px-2 py-0.5 font-mono text-xs text-[var(--app-fg-muted)] hover:text-[var(--app-fg)] cursor-pointer transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
            >
              <span>{shortRequestId(rec.request_id)}</span>
              {copied ? <Check className="h-3 w-3 text-[var(--app-success)]" /> : <Copy className="h-3 w-3" />}
            </button>
          </Tooltip>
        )
      },
    },
    {
      key: 'summary',
      label: t.audit.summary,
      cellClassName: 'min-w-[16rem]',
      render: (rec) => (
        <AuditMetadataCell
          id={rec.id}
          summary={resolveLocalizedMessage(rec.summary_key, rec.summary_params, rec.summary, locale)}
          metadataJson={rec.metadata_json}
        />
      ),
    },
  ]
}
