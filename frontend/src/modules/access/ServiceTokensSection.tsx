import { useCallback, useMemo, useState } from 'react'
import {
  AppDataTable,
  AppFloatingBatchBar,
  AppSegmentedControl,
  Badge,
  Button,
  type AppDataTableSort,
  type DataTableColumn,
  type DataTableRowKey,
  DomainCard,
  EmptyState,
  Popover,
  PopoverContent,
  PopoverTrigger,
  useDataTableSelection,
} from '@gewuyou/gkit-ui'
import { ChevronDown, KeyRound, Plus, RefreshCw, Trash2 } from 'lucide-react'
import type { APITokenView, UserRole } from '@/api/client'
import { ExportMenuButton } from '@/components/data/DateTimeRangeFilter'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { sortRowsByAccessor } from '@/lib/tableExport'
import { cn, formatDateOnly, formatRelativeTime } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { getTokenStatus, type TokenHealthStatus } from './rbacCatalog'
import {
  exportApiTokensRows,
  getTokenRoleBadgeVariant,
  getTokenStatusDotClass,
  ServiceTokenConfirmDialogs,
  ServiceTokenMobileCard,
} from './ServiceTokenMobileCard'

export { getTokenStatus }

interface ServiceTokensSectionProps {
  tokens: readonly APITokenView[]
  isLoading?: boolean
  isError?: boolean
  onRetry?: () => void
  onCreateClick: () => void
  onRevokeToken: (id: string) => void | Promise<unknown>
  onRotateToken?: (id: string) => void | Promise<unknown>
  isRevoking?: boolean
  isRotating?: boolean
}

const getTokenRowKey = (tok: APITokenView) => tok.id

export function ServiceTokensSection({
  tokens,
  isLoading = false,
  isError = false,
  onRetry,
  onCreateClick,
  onRevokeToken,
  onRotateToken,
  isRevoking = false,
  isRotating = false,
}: ServiceTokensSectionProps) {
  const { locale, showToast } = useUIStore()
  const t = getMessages(locale)

  const [filter, setFilter] = useState<'active' | 'all'>('active')
  const [sort, setSort] = useState<AppDataTableSort | null>({ key: 'name', direction: 'asc' })
  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const clearSelection = useCallback(() => setSelectedKeys([]), [])
  const tableSelection = useMemo(
    () => ({ selectedKeys, onSelectionChange: setSelectedKeys, preserveOffPage: true }),
    [selectedKeys],
  )
  const [bulkRevoking, setBulkRevoking] = useState(false)
  const [pendingRevoke, setPendingRevoke] = useState<APITokenView | null>(null)
  const [pendingRotate, setPendingRotate] = useState<APITokenView | null>(null)
  const [pendingBulkRevoke, setPendingBulkRevoke] = useState<readonly APITokenView[] | null>(null)

  const activeTokens = useMemo(() => tokens.filter((tok) => !tok.revoked_at), [tokens])
  const visibleTokens = useMemo(
    () =>
      sortRowsByAccessor(filter === 'active' ? activeTokens : tokens, sort, {
        name: (tok) => tok.name,
        access: (tok) => tok.role,
        usage: (tok) => tok.last_used_at ?? '',
        expires: (tok) => tok.expires_at ?? '',
      }),
    [activeTokens, filter, sort, tokens],
  )
  const selectionCtrl = useDataTableSelection(visibleTokens, getTokenRowKey, tableSelection)
  const selectedRows = useMemo(() => selectionCtrl?.selectedRows ?? [], [selectionCtrl?.selectedRows])
  const selectedActiveTokens = useMemo(() => selectedRows.filter((tok) => !tok.revoked_at), [selectedRows])

  async function handleBulkRevoke(targets: readonly APITokenView[]) {
    if (targets.length === 0) return
    setBulkRevoking(true)
    try {
      const result = await runSettledBulk(targets, (tok) => Promise.resolve(onRevokeToken(tok.id)))
      reportSettledBulkResult(result, {
        showToast,
        successMessage: (count) => t.p1.bulkRevokeTokensDone.replace('{count}', String(count)),
        partialMessageTemplate: t.p1.bulkPartialResult,
        apiErrors: t.apiErrors,
      })
      if (result.succeeded > 0) {
        clearSelection()
      }
    } finally {
      setBulkRevoking(false)
      setPendingBulkRevoke(null)
    }
  }

  const roleLabel = (role: UserRole) =>
    role === 'admin'
      ? t.access.roleAdmin
      : role === 'operator'
        ? t.access.roleOperator
        : role === 'viewer'
          ? t.access.roleViewer
          : role

  const roleBadgeVariant = getTokenRoleBadgeVariant
  const statusDotClass = getTokenStatusDotClass

  const runAndClose = (fn: (() => void | Promise<unknown>) | undefined, close: () => void) => {
    void Promise.resolve(fn?.())
      .catch(() => {})
      .finally(close)
  }

  const scopeSummaryLabel = (scopes: string[]) =>
    scopes.length === 0
      ? t.access.scopeAllRole
      : scopes.length === 1 && scopes[0] === 'metrics.read'
        ? t.access.tokenPresetMetrics
        : t.access.tokenScopesCount.replace('{count}', String(scopes.length))

  const renderStatusBadge = (status: TokenHealthStatus) => {
    if (status === 'expiring') return <Badge variant="warning">{t.access.tokenStatusExpiring}</Badge>
    if (status === 'expired') return <Badge variant="danger">{t.access.tokenStatusExpired}</Badge>
    if (status === 'revoked') return <Badge variant="neutral">{t.access.tokenStatusRevoked}</Badge>
    return null
  }

  const renderScopePopover = (tok: APITokenView) => {
    const label = scopeSummaryLabel(tok.scopes)
    return (
      <Popover>
        <PopoverTrigger asChild>
          <button
            type="button"
            className="inline-flex items-center gap-1 rounded-md border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 px-2 py-0.5 text-[11px] font-medium text-[var(--app-fg-muted)] hover:text-[var(--app-fg)] hover:border-[var(--app-border-strong)] transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
          >
            <span>{label}</span>
            <ChevronDown className="h-3 w-3 shrink-0" />
          </button>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-72 space-y-2.5 p-3.5">
          <div className="text-xs font-semibold text-[var(--app-fg)]">{t.access.tokenScopesPopoverTitle}</div>
          {tok.scopes.length === 0 ? (
            <p className="text-xs text-[var(--app-fg-muted)]">{t.access.scopeAllRole}</p>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {tok.scopes.map((cap) => (
                <Badge key={cap} variant="neutral" className="font-mono text-[11px]">
                  {cap}
                </Badge>
              ))}
            </div>
          )}
        </PopoverContent>
      </Popover>
    )
  }

  const expiryTextClass = (status: TokenHealthStatus) => {
    if (status === 'expired') return 'text-[var(--app-danger)] font-medium'
    if (status === 'expiring') return 'text-[var(--app-warning)] font-medium'
    return 'text-[var(--app-fg-muted)]'
  }

  const columns: DataTableColumn<APITokenView>[] = [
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
                className={cn('inline-block h-2 w-2 rounded-full shrink-0', statusDotClass(status))}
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
              <span className="inline-flex rounded-md border border-[var(--app-border)] bg-[var(--app-surface-muted)]/60 px-1.5 py-0.5 font-mono text-[11px] text-[var(--app-fg-muted)]">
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
            <Badge variant={roleBadgeVariant(tok.role)}>{roleLabel(tok.role)}</Badge>
            {renderScopePopover(tok)}
          </div>
          {tok.allowed_repos && tok.allowed_repos.length > 0 && (
            <div className="flex flex-wrap items-center gap-1" data-testid={`token-allowed-repos-${tok.id}`}>
              {tok.allowed_repos.map((pat) => (
                <Badge key={pat} variant="info" className="font-mono text-[10px] px-1.5 py-0">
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
          <span className={expiryTextClass(status)}>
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
            {onRotateToken && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => setPendingRotate(tok)}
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
              onClick={() => setPendingRevoke(tok)}
              disabled={isRevoking || isRotating}
            >
              <Trash2 className="h-3.5 w-3.5" />
              <span>{t.access.tokenRevoke}</span>
            </Button>
          </div>
        ),
    },
  ]

  const emptyState =
    tokens.length === 0 ? (
      <EmptyState
        icon={KeyRound}
        title={t.access.noTokens}
        action={
          <Button type="button" size="sm" onClick={onCreateClick}>
            <Plus className="h-4 w-4" />
            <span>{t.access.createToken}</span>
          </Button>
        }
      />
    ) : (
      <EmptyState
        icon={KeyRound}
        title={t.access.allTokensRevokedHidden}
        action={
          <Button type="button" size="sm" variant="outline" onClick={() => setFilter('all')}>
            {t.access.tokensFilterAll.replace('{count}', String(tokens.length))}
          </Button>
        }
      />
    )

  return (
    <>
      <DomainCard
        title={t.access.tabTokens}
        description={t.access.tokensSectionDesc}
        icon={KeyRound}
        contentClassName="p-0 sm:p-0"
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {tokens.length > 0 && (
              <div data-testid="tokens-status-filter">
                <AppSegmentedControl
                  value={filter}
                  onValueChange={setFilter}
                  size="xs"
                  ariaLabel={t.access.tabTokens}
                  options={[
                    {
                      value: 'active',
                      label: t.access.tokensFilterActive.replace('{count}', String(activeTokens.length)),
                    },
                    {
                      value: 'all',
                      label: t.access.tokensFilterAll.replace('{count}', String(tokens.length)),
                    },
                  ]}
                />
              </div>
            )}
            <ExportMenuButton
              locale={locale}
              disabled={visibleTokens.length === 0}
              onExportCsv={() => {
                exportApiTokensRows('csv', visibleTokens)
                showToast('success', t.p1.exportedToast.replace('{count}', String(visibleTokens.length)))
              }}
              onExportJson={() => {
                exportApiTokensRows('json', visibleTokens)
                showToast('success', t.p1.exportedToast.replace('{count}', String(visibleTokens.length)))
              }}
            />
            <Button type="button" size="sm" onClick={onCreateClick} data-testid="open-create-token-btn">
              <Plus className="h-4 w-4" />
              <span>{t.access.createToken}</span>
            </Button>
          </div>
        }
      >
        <AppDataTable
          columns={columns}
          rows={visibleTokens}
          rowKey={getTokenRowKey}
          sort={sort ?? undefined}
          onSortChange={(key, direction) => setSort({ key, direction })}
          selection={tableSelection}
          loading={isLoading && tokens.length === 0}
          error={isError ? t.status.loadFailed : undefined}
          onRetry={onRetry}
          mobileCardsTestId="access-tokens-mobile-cards"
          responsiveBreakpoint="md"
          empty={emptyState}
          renderMobileCard={(tok) => (
            <ServiceTokenMobileCard
              token={tok}
              locale={locale}
              statusDotClass={statusDotClass}
              renderStatusBadge={renderStatusBadge}
              roleBadgeVariant={roleBadgeVariant}
              roleLabel={roleLabel}
              renderScopePopover={renderScopePopover}
              expiryTextClass={expiryTextClass}
              canRotate={Boolean(onRotateToken)}
              isRotating={isRotating}
              isRevoking={isRevoking}
              onRotate={setPendingRotate}
              onRevoke={setPendingRevoke}
            />
          )}
        />
      </DomainCard>

      <AppFloatingBatchBar
        visible={selectedKeys.length > 0}
        selectionLabel={t.p1.bulkSelected.replace('{count}', String(selectedKeys.length))}
        onClear={clearSelection}
        clearLabel={t.p1.bulkClear}
        primaryAction={
          selectedActiveTokens.length > 0
            ? {
                label: t.p1.bulkRevokeTokens,
                variant: 'danger',
                loading: bulkRevoking || isRevoking,
                onClick: () => setPendingBulkRevoke(selectedActiveTokens),
              }
            : undefined
        }
      />

      <ServiceTokenConfirmDialogs
        locale={locale}
        pendingRevoke={pendingRevoke}
        pendingRotate={pendingRotate}
        pendingBulkRevoke={pendingBulkRevoke}
        isRevoking={isRevoking}
        isRotating={isRotating}
        bulkRevoking={bulkRevoking}
        onCloseRevoke={() => setPendingRevoke(null)}
        onConfirmRevoke={(tok) =>
          runAndClose(
            () => onRevokeToken(tok.id),
            () => setPendingRevoke(null),
          )
        }
        onCloseRotate={() => setPendingRotate(null)}
        onConfirmRotate={(tok) =>
          runAndClose(onRotateToken ? () => onRotateToken(tok.id) : undefined, () => setPendingRotate(null))
        }
        onCloseBulkRevoke={() => setPendingBulkRevoke(null)}
        onConfirmBulkRevoke={(targets) => void handleBulkRevoke(targets)}
      />
    </>
  )
}
