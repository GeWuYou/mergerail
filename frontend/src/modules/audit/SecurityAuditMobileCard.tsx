import { Badge, exportRowsAsCsv, exportRowsAsJson, Tooltip, type CsvExportColumn } from '@gewuyou/gkit-ui'
import type { SecurityAuditLog } from '@/api/client'
import { getAuditActionMeta, getAuditActorTypeLabel, getAuditCategoryMeta, getAuditResultMeta } from '@/lib/auditMeta'
import { formatDateTime, formatRelativeTime } from '@/lib/utils'
import type { Locale } from '@/locales'
import { resolveLocalizedMessage } from '@/locales/runtimeMessages'
import { AuditMetadataCell } from './AuditMetadataCell'

export const SECURITY_AUDIT_EXPORT_COLUMNS: readonly CsvExportColumn<SecurityAuditLog>[] = [
  { key: 'created_at', header: 'Time', value: (r) => r.created_at },
  { key: 'category', header: 'Category', value: (r) => r.category },
  { key: 'action', header: 'Action', value: (r) => r.action },
  { key: 'result', header: 'Result', value: (r) => r.result },
  { key: 'actor_name', header: 'Actor', value: (r) => r.actor_name || r.actor_type },
  { key: 'ip_address', header: 'IP', value: (r) => r.ip_address ?? '' },
  { key: 'summary', header: 'Summary', value: (r) => r.summary },
]

export function shortRequestId(id: string): string {
  return id.length > 12 ? `${id.slice(0, 8)}…` : id
}

export function formatAuditTarget(rec: SecurityAuditLog): string {
  if (rec.target_type && rec.target_id) return `${rec.target_type}: ${rec.target_id}`
  return rec.target_id || rec.target_type || '—'
}

export function AuditActorCell({ record: rec, locale }: { record: SecurityAuditLog; locale: Locale }) {
  const typeLabel = getAuditActorTypeLabel(rec.actor_type, locale)
  if (rec.actor_type === 'system' && !rec.actor_name) {
    return <Badge variant="neutral">{typeLabel}</Badge>
  }
  return (
    <div className="flex items-center gap-1.5">
      <span className="font-mono text-xs font-medium text-[var(--app-fg)]">
        {rec.actor_name ? `@${rec.actor_name}` : typeLabel}
      </span>
      <Badge variant="neutral" className="text-xs">
        {typeLabel}
      </Badge>
    </div>
  )
}

export function exportSecurityAuditRows(format: 'csv' | 'json', subset: readonly SecurityAuditLog[]): void {
  if (format === 'json') {
    exportRowsAsJson(subset, { filename: 'mergerail-security-audit' })
    return
  }
  exportRowsAsCsv(subset, {
    filename: 'mergerail-security-audit',
    columns: SECURITY_AUDIT_EXPORT_COLUMNS,
  })
}

export function SecurityAuditMobileCard({
  record: rec,
  locale,
  formatTarget,
}: {
  record: SecurityAuditLog
  locale: Locale
  formatTarget: (rec: SecurityAuditLog) => string
}) {
  const catMeta = getAuditCategoryMeta(rec.category, locale)
  const actMeta = getAuditActionMeta(rec.action, locale)
  const resMeta = getAuditResultMeta(rec.result, locale)
  const actorTypeLabel = getAuditActorTypeLabel(rec.actor_type, locale)

  return (
    <article className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-2.5">
      <div className="flex items-start justify-between gap-2">
        <div className="flex items-center flex-wrap gap-1.5 min-w-0">
          <Badge variant={actMeta.tone}>{actMeta.label}</Badge>
          <Badge variant={catMeta.tone}>{catMeta.label}</Badge>
          <Badge variant={resMeta.tone} dot>
            {resMeta.label}
          </Badge>
        </div>
        <Tooltip content={formatDateTime(rec.created_at, locale)} side="top">
          <time
            tabIndex={0}
            dateTime={rec.created_at}
            className="text-xs text-[var(--app-fg-faint)] tabular-nums shrink-0 cursor-default rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
          >
            {formatRelativeTime(rec.created_at, locale)}
          </time>
        </Tooltip>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-xs font-mono text-[var(--app-fg-muted)]">
        <span className="font-semibold text-[var(--app-fg)]">
          {rec.actor_name ? `@${rec.actor_name}` : actorTypeLabel}
        </span>
        {(rec.target_type || rec.target_id) && <span className="break-all">{formatTarget(rec)}</span>}
        {rec.ip_address && <span className="tabular-nums">{rec.ip_address}</span>}
      </div>
      <AuditMetadataCell
        id={rec.id}
        summary={resolveLocalizedMessage(rec.summary_key, rec.summary_params, rec.summary, locale)}
        metadataJson={rec.metadata_json}
      />
    </article>
  )
}
