import type { ReactNode } from 'react'
import { RefreshCw, Trash2 } from 'lucide-react'
import type { APITokenView, UserRole } from '@/api/client'
import { Badge, Button, ConfirmDialog } from '@gewuyou/gkit-ui'
import { exportRowsAsCsv, exportRowsAsJson } from '@/lib/tableExport'
import { cn, formatDateOnly, formatRelativeTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { getTokenStatus, type TokenHealthStatus } from './rbacCatalog'

export function getTokenStatusDotClass(status: TokenHealthStatus): string {
  if (status === 'active') return 'bg-[var(--app-success)]'
  if (status === 'expiring') return 'bg-[var(--app-warning)]'
  if (status === 'expired') return 'bg-[var(--app-danger)]'
  return 'bg-[var(--app-fg-faint)]'
}

export function getTokenRoleBadgeVariant(role: UserRole): 'primary' | 'info' | 'neutral' {
  return role === 'admin' ? 'primary' : role === 'operator' ? 'info' : 'neutral'
}

export function getTokenExpiryTextClass(status: TokenHealthStatus): string {
  if (status === 'expired') return 'text-[var(--app-danger)] font-medium'
  if (status === 'expiring') return 'text-[var(--app-warning)] font-medium'
  return 'text-[var(--app-fg-muted)]'
}

export function exportApiTokensRows(format: 'csv' | 'json', tokens: readonly APITokenView[]): void {
  if (format === 'json') {
    exportRowsAsJson('mergerail-api-tokens.json', tokens)
    return
  }
  exportRowsAsCsv('mergerail-api-tokens.csv', tokens, [
    { key: 'name', header: 'Name', value: (tok) => tok.name },
    { key: 'prefix', header: 'Prefix', value: (tok) => tok.token_prefix },
    { key: 'role', header: 'Role', value: (tok) => tok.role },
    { key: 'expires_at', header: 'Expires', value: (tok) => tok.expires_at ?? '' },
  ])
}

interface ServiceTokenMobileCardProps {
  token: APITokenView
  locale: Locale
  statusDotClass: (status: TokenHealthStatus) => string
  renderStatusBadge: (status: TokenHealthStatus) => ReactNode
  roleBadgeVariant: (role: UserRole) => 'primary' | 'info' | 'neutral'
  roleLabel: (role: UserRole) => string
  renderScopePopover: (tok: APITokenView) => ReactNode
  expiryTextClass: (status: TokenHealthStatus) => string
  canRotate: boolean
  isRotating: boolean
  isRevoking: boolean
  onRotate: (tok: APITokenView) => void
  onRevoke: (tok: APITokenView) => void
}

export function ServiceTokenMobileCard({
  token: tok,
  locale,
  statusDotClass,
  renderStatusBadge,
  roleBadgeVariant,
  roleLabel,
  renderScopePopover,
  expiryTextClass,
  canRotate,
  isRotating,
  isRevoking,
  onRotate,
  onRevoke,
}: ServiceTokenMobileCardProps) {
  const t = getMessages(locale)
  const status = getTokenStatus(tok)
  const revoked = status === 'revoked'

  return (
    <article className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-3 min-w-0">
      <div className="space-y-1.5 min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={cn('inline-block h-2 w-2 rounded-full shrink-0', statusDotClass(status))}
            aria-hidden="true"
          />
          <span
            className={cn(
              'text-sm font-semibold break-words',
              revoked ? 'line-through text-[var(--app-fg-muted)]' : 'text-[var(--app-fg)]',
            )}
          >
            {tok.name}
          </span>
          {renderStatusBadge(status)}
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge variant="neutral" className="font-mono text-xs">
            {tok.token_prefix}…
          </Badge>
          <Badge variant={roleBadgeVariant(tok.role)}>{roleLabel(tok.role)}</Badge>
          {renderScopePopover(tok)}
          {(tok.allowed_repos ?? []).map((pat) => (
            <Badge key={pat} variant="info" className="font-mono text-xs">
              {pat}
            </Badge>
          ))}
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs text-[var(--app-fg-muted)]">
        <div className="flex flex-wrap items-center gap-1.5 min-w-0">
          <span className="font-mono text-[var(--app-fg)]">{tok.username}</span>
          <span>·</span>
          <span className="tabular-nums">
            {tok.last_used_at ? formatRelativeTime(tok.last_used_at, locale) : t.access.tokenNeverUsed}
          </span>
        </div>
        <span className={cn('tabular-nums', expiryTextClass(status))}>
          {tok.expires_at ? formatDateOnly(tok.expires_at, locale) : t.access.tokenExpiresNever}
        </span>
      </div>

      {!revoked && (
        <div className="flex flex-wrap items-center gap-2">
          {canRotate && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              data-action-layout="block"
              className="flex-1"
              onClick={() => onRotate(tok)}
              disabled={isRotating || isRevoking}
            >
              <RefreshCw className="h-3.5 w-3.5" />
              <span>{t.access.tokenRotate}</span>
            </Button>
          )}
          <Button
            type="button"
            size="sm"
            variant="danger"
            data-action-layout="block"
            className="flex-1"
            onClick={() => onRevoke(tok)}
            disabled={isRevoking || isRotating}
          >
            <Trash2 className="h-3.5 w-3.5" />
            <span>{t.access.tokenRevoke}</span>
          </Button>
        </div>
      )}
    </article>
  )
}

export function ServiceTokenConfirmDialogs({
  locale,
  pendingRevoke,
  pendingRotate,
  pendingBulkRevoke,
  isRevoking,
  isRotating,
  bulkRevoking,
  onCloseRevoke,
  onConfirmRevoke,
  onCloseRotate,
  onConfirmRotate,
  onCloseBulkRevoke,
  onConfirmBulkRevoke,
}: {
  locale: Locale
  pendingRevoke: APITokenView | null
  pendingRotate: APITokenView | null
  pendingBulkRevoke: readonly APITokenView[] | null
  isRevoking: boolean
  isRotating: boolean
  bulkRevoking: boolean
  onCloseRevoke: () => void
  onConfirmRevoke: (tok: APITokenView) => void
  onCloseRotate: () => void
  onConfirmRotate: (tok: APITokenView) => void
  onCloseBulkRevoke: () => void
  onConfirmBulkRevoke: (tokens: readonly APITokenView[]) => void
}) {
  const t = getMessages(locale)
  return (
    <>
      <ConfirmDialog
        open={Boolean(pendingRevoke)}
        onOpenChange={(open) => !open && onCloseRevoke()}
        danger
        loading={isRevoking}
        title={t.access.tokenRevokeConfirmTitle}
        description={
          pendingRevoke
            ? t.access.tokenRevokeConfirmDesc
                .replace('{name}', pendingRevoke.name)
                .replace('{prefix}', pendingRevoke.token_prefix)
            : ''
        }
        confirmLabel={t.access.tokenRevoke}
        cancelLabel={t.status.cancel}
        onConfirm={() => pendingRevoke && onConfirmRevoke(pendingRevoke)}
      />

      <ConfirmDialog
        open={Boolean(pendingRotate)}
        onOpenChange={(open) => !open && onCloseRotate()}
        loading={isRotating}
        title={t.access.tokenRotateConfirmTitle}
        description={
          pendingRotate
            ? t.access.tokenRotateConfirmDesc
                .replace('{name}', pendingRotate.name)
                .replace('{prefix}', pendingRotate.token_prefix)
            : ''
        }
        confirmLabel={t.access.tokenRotate}
        cancelLabel={t.status.cancel}
        onConfirm={() => pendingRotate && onConfirmRotate(pendingRotate)}
      />

      <ConfirmDialog
        open={Boolean(pendingBulkRevoke && pendingBulkRevoke.length > 0)}
        onOpenChange={(open) => !open && onCloseBulkRevoke()}
        danger
        loading={bulkRevoking || isRevoking}
        title={t.p1.bulkRevokeTokensConfirmTitle}
        description={
          pendingBulkRevoke ? t.p1.bulkRevokeTokensConfirmDesc.replace('{count}', String(pendingBulkRevoke.length)) : ''
        }
        confirmLabel={t.p1.bulkRevokeTokens}
        cancelLabel={t.status.cancel}
        onConfirm={() => pendingBulkRevoke && onConfirmBulkRevoke(pendingBulkRevoke)}
      />
    </>
  )
}
