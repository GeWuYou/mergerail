import { Badge, Button, type DataTableColumn } from '@gewuyou/gkit-ui'
import { RefreshCw, Trash2 } from 'lucide-react'
import type { ReactNode } from 'react'
import type { APITokenView, UserRole } from '@/api/client'
import { cn, formatDateOnly, formatRelativeTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { getTokenStatus, type TokenHealthStatus } from './rbacCatalog'
import { getTokenExpiryTextClass, getTokenRoleBadgeVariant, getTokenStatusDotClass } from './ServiceTokenMobileCard'

export function buildServiceTokenColumns({
  locale,
  roleLabel,
  renderStatusBadge,
  renderScopePopover,
  canRotate,
  isRotating,
  isRevoking,
  onRotate,
  onRevoke,
}: {
  locale: Locale
  roleLabel: (role: UserRole) => string
  renderStatusBadge: (status: TokenHealthStatus) => ReactNode
  renderScopePopover: (tok: APITokenView) => ReactNode
  canRotate: boolean
  isRotating: boolean
  isRevoking: boolean
  onRotate: (tok: APITokenView) => void
  onRevoke: (tok: APITokenView) => void
}): DataTableColumn<APITokenView>[] {
  const t = getMessages(locale)
  return [
    {
      key: 'name',
      label: t.access.tokensColName,
      pinned: true,
      sortable: true,
      render: (tok) => {
        const status = getTokenStatus(tok)
        const revoked = status === 'revoked'
        return (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <span
                className={cn('inline-block h-2 w-2 rounded-full shrink-0', getTokenStatusDotClass(status))}
                aria-hidden="true"
              />
              <span
                className={cn(
                  'font-semibold',
                  revoked ? 'line-through text-[var(--app-fg-muted)]' : 'text-[var(--app-fg)]',
                )}
              >
                {tok.name}
              </span>
              {renderStatusBadge(status)}
            </div>
            <div className="mt-1 pl-4">
              <span className="inline-flex rounded-md border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 px-1.5 py-0.5 font-mono text-xs text-[var(--app-fg-muted)]">
                {tok.token_prefix}…
              </span>
            </div>
          </>
        )
      },
    },
    {
      key: 'access',
      label: t.access.tokensColAccess,
      sortable: true,
      render: (tok) => (
        <div className="space-y-1.5">
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={getTokenRoleBadgeVariant(tok.role)}>{roleLabel(tok.role)}</Badge>
            {renderScopePopover(tok)}
          </div>
          {tok.allowed_repos && tok.allowed_repos.length > 0 && (
            <div className="flex flex-wrap items-center gap-1" data-testid={`token-allowed-repos-${tok.id}`}>
              {tok.allowed_repos.map((pat) => (
                <Badge
                  key={pat}
                  variant="info"
                  truncate
                  className="max-w-[14rem] font-mono text-xs px-1.5 py-0"
                  title={pat}
                >
                  {pat}
                </Badge>
              ))}
            </div>
          )}
        </div>
      ),
    },
    {
      key: 'usage',
      label: t.access.tokensColUsage,
      sortable: true,
      render: (tok) => (
        <>
          <div className="font-mono text-xs font-medium text-[var(--app-fg)]">{tok.username}</div>
          <div className="text-xs text-[var(--app-fg-muted)] tabular-nums mt-0.5">
            {tok.last_used_at ? formatRelativeTime(tok.last_used_at, locale) : t.access.tokenNeverUsed}
          </div>
        </>
      ),
    },
    {
      key: 'expires',
      label: t.access.tokensColExpires,
      sortable: true,
      cellClassName: 'text-xs tabular-nums',
      render: (tok) => {
        const status = getTokenStatus(tok)
        return (
          <span className={getTokenExpiryTextClass(status)}>
            {tok.expires_at ? formatDateOnly(tok.expires_at, locale) : t.access.tokenExpiresNever}
          </span>
        )
      },
    },
    {
      key: 'actions',
      label: t.access.tokensColActions,
      align: 'right',
      pinned: true,
      render: (tok) =>
        tok.revoked_at ? (
          <span className="text-xs text-[var(--app-fg-faint)]">—</span>
        ) : (
          <div className="inline-flex items-center justify-end gap-1.5">
            {canRotate && (
              <Button
                type="button"
                size="sm"
                variant="outline"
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
              onClick={() => onRevoke(tok)}
              disabled={isRevoking || isRotating}
            >
              <Trash2 className="h-3.5 w-3.5" />
              <span>{t.access.tokenRevoke}</span>
            </Button>
          </div>
        ),
    },
  ]
}
