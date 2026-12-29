import { AppSelect, Badge, Button, ConfirmDialog, Switch, type DataTableColumn } from '@gewuyou/gkit-ui'
import { Trash2 } from 'lucide-react'
import type { RoleRecord, UserProfile } from '@/api/client'
import { exportRowsAsCsv, exportRowsAsJson } from '@/lib/tableExport'
import { cn, formatRelativeTime } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { formatUserSource } from '@/locales/runtimeMessages'
import { getRoleBadgeVariant, getRoleDescription, getRoleDisplayName } from './rbacCatalog'

export function buildAccessUserColumns({
  locale,
  roleOptions,
  onPendingChange,
  onDeleteUser,
}: {
  locale: Locale
  roleOptions: readonly RoleOption[]
  onPendingChange: (change: PendingUserChange) => void
  onDeleteUser: (user: UserProfile) => void
}): DataTableColumn<UserProfile>[] {
  const t = getMessages(locale)
  return [
    {
      key: 'user',
      label: t.access.colUser,
      pinned: true,
      sortable: true,
      render: (u) => (
        <>
          <div className="font-mono font-semibold text-[var(--app-fg)]">{u.username}</div>
          <div className="text-xs text-[var(--app-fg-muted)]">{u.display_name}</div>
        </>
      ),
    },
    {
      key: 'source',
      label: t.access.colSource,
      sortable: true,
      render: (u) => <Badge variant="neutral">{formatUserSource(u.source, t)}</Badge>,
    },
    {
      key: 'role',
      label: t.access.colRole,
      sortable: true,
      cellClassName: 'w-48',
      render: (u) => (
        <AppSelect
          layout="inline"
          value={u.role}
          ariaLabel={`${t.access.colRole}: ${u.username}`}
          onValueChange={(nextRole) => {
            if (nextRole !== u.role) {
              onPendingChange({ user: u, nextRole, nextDisabled: u.disabled, kind: 'role' })
            }
          }}
          options={[...roleOptions]}
          className="h-9 text-xs"
        />
      ),
    },
    {
      key: 'status',
      label: t.access.colStatus,
      sortable: true,
      render: (u) => (
        <label className="inline-flex items-center gap-2 text-xs text-[var(--app-fg-muted)] cursor-pointer">
          <Switch
            checked={!u.disabled}
            aria-label={`${t.access.colStatus}: ${u.username}`}
            onCheckedChange={(enabled) => {
              const nextDisabled = !enabled
              if (nextDisabled !== u.disabled) {
                onPendingChange({ user: u, nextRole: u.role, nextDisabled, kind: 'status' })
              }
            }}
          />
          <span>{u.disabled ? t.access.disabled : t.access.enabled}</span>
        </label>
      ),
    },
    {
      key: 'last_login',
      label: t.access.colLastLogin,
      sortable: true,
      cellClassName: 'text-xs text-[var(--app-fg-muted)] tabular-nums whitespace-nowrap',
      render: (u) => (u.last_login_at ? formatRelativeTime(u.last_login_at, locale) : '—'),
    },
    {
      key: 'actions',
      label: t.access.tokensColActions,
      pinned: true,
      align: 'right',
      render: (u) => (
        <Button
          type="button"
          size="iconSm"
          variant="ghost"
          data-testid={`delete-user-${u.username}`}
          aria-label={`${t.access.deleteUserBtn} ${u.username}`}
          onClick={() => onDeleteUser(u)}
        >
          <Trash2 className="h-4 w-4 text-[var(--app-danger)]" />
        </Button>
      ),
    },
  ]
}

export function exportUsersRows(format: 'csv' | 'json', rows: readonly UserProfile[]): void {
  if (format === 'json') {
    exportRowsAsJson('mergerail-users.json', rows)
    return
  }
  exportRowsAsCsv('mergerail-users.csv', rows, [
    { key: 'username', header: 'Username', value: (u) => u.username },
    { key: 'display_name', header: 'Display Name', value: (u) => u.display_name },
    { key: 'source', header: 'Source', value: (u) => u.source },
    { key: 'role', header: 'Role', value: (u) => u.role },
    { key: 'disabled', header: 'Disabled', value: (u) => u.disabled },
    { key: 'last_login_at', header: 'Last Login', value: (u) => u.last_login_at ?? '' },
  ])
}

export interface RoleOption {
  value: string
  label: string
}

export interface PendingUserChange {
  user: UserProfile
  nextRole: string
  nextDisabled: boolean
  kind: 'role' | 'status'
}

export interface PendingBulkUserStatus {
  targets: readonly UserProfile[]
  disabled: boolean
}

export function AccessUserConfirmDialogs({
  locale,
  roleOptions,
  pendingChange,
  onCloseChange,
  onConfirmChange,
  updatingSingle,
  pendingDeleteUser,
  onCloseDeleteUser,
  onConfirmDeleteUser,
  deletingUser,
  pendingBulkStatus,
  onCloseBulkStatus,
  onConfirmBulkStatus,
  updatingBulk,
}: {
  locale: Locale
  roleOptions: readonly RoleOption[]
  pendingChange: PendingUserChange | null
  onCloseChange: () => void
  onConfirmChange: (change: PendingUserChange) => void
  updatingSingle: boolean
  pendingDeleteUser?: UserProfile | null
  onCloseDeleteUser?: () => void
  onConfirmDeleteUser?: (user: UserProfile) => void
  deletingUser?: boolean
  pendingBulkStatus: PendingBulkUserStatus | null
  onCloseBulkStatus: () => void
  onConfirmBulkStatus: (bulk: PendingBulkUserStatus) => void
  updatingBulk: boolean
}) {
  const t = getMessages(locale)
  return (
    <>
      <ConfirmDialog
        open={Boolean(pendingChange)}
        onOpenChange={(open) => !open && onCloseChange()}
        danger={pendingChange?.kind === 'status' ? pendingChange.nextDisabled : pendingChange?.user.role === 'admin'}
        loading={updatingSingle}
        title={
          pendingChange?.kind === 'role'
            ? t.access.userChangeRoleConfirmTitle
            : pendingChange?.nextDisabled
              ? t.access.userDisableConfirmTitle
              : t.access.userEnableConfirmTitle
        }
        description={
          pendingChange
            ? pendingChange.kind === 'role'
              ? t.access.userChangeRoleConfirmDesc
                  .replace('{user}', pendingChange.user.username)
                  .replace(
                    '{from}',
                    roleOptions.find((o) => o.value === pendingChange.user.role)?.label ?? pendingChange.user.role,
                  )
                  .replace(
                    '{to}',
                    roleOptions.find((o) => o.value === pendingChange.nextRole)?.label ?? pendingChange.nextRole,
                  )
              : (pendingChange.nextDisabled ? t.access.userDisableConfirmDesc : t.access.userEnableConfirmDesc).replace(
                  '{user}',
                  pendingChange.user.username,
                )
            : ''
        }
        confirmLabel={t.status.confirm}
        cancelLabel={t.status.cancel}
        onConfirm={() => pendingChange && onConfirmChange(pendingChange)}
      />

      <ConfirmDialog
        open={Boolean(pendingBulkStatus)}
        onOpenChange={(open) => !open && onCloseBulkStatus()}
        danger={Boolean(pendingBulkStatus?.disabled)}
        loading={updatingBulk}
        title={pendingBulkStatus?.disabled ? t.p1.bulkDisableUsersConfirmTitle : t.p1.bulkEnableUsersConfirmTitle}
        description={
          pendingBulkStatus
            ? (pendingBulkStatus.disabled ? t.p1.bulkDisableUsersConfirmDesc : t.p1.bulkEnableUsersConfirmDesc).replace(
                '{count}',
                String(pendingBulkStatus.targets.length),
              )
            : ''
        }
        confirmLabel={t.status.confirm}
        cancelLabel={t.status.cancel}
        onConfirm={() => pendingBulkStatus && onConfirmBulkStatus(pendingBulkStatus)}
      />

      {onCloseDeleteUser && onConfirmDeleteUser && (
        <ConfirmDialog
          open={Boolean(pendingDeleteUser)}
          onOpenChange={(open) => !open && onCloseDeleteUser()}
          danger
          loading={Boolean(deletingUser)}
          title={t.access.deleteUserConfirmTitle}
          description={
            pendingDeleteUser ? t.access.deleteUserConfirmDesc.replace('{user}', pendingDeleteUser.username) : ''
          }
          confirmLabel={t.access.deleteUserBtn}
          cancelLabel={t.status.cancel}
          onConfirm={() => pendingDeleteUser && onConfirmDeleteUser(pendingDeleteUser)}
        />
      )}
    </>
  )
}

export function AccessRoleFilterGrid({
  roles,
  roleFilter,
  locale,
  onToggleRole,
}: {
  roles: readonly RoleRecord[]
  roleFilter: string
  locale: Locale
  onToggleRole: (slug: string) => void
}) {
  const t = getMessages(locale)
  return (
    <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
      {roles.map((role) => {
        const active = roleFilter === role.slug
        const label = getRoleDisplayName(role, t.access)
        const hint = getRoleDescription(role, t.access)
        return (
          <button
            key={role.id}
            type="button"
            data-testid={`role-filter-card-${role.slug}`}
            aria-pressed={active}
            onClick={() => onToggleRole(role.slug)}
            className={cn(
              'app-surface-card p-3.5 space-y-1.5 text-left transition-all cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]',
              active
                ? 'border-[var(--app-primary)] bg-[var(--app-primary-soft)]/45 shadow-xs'
                : 'hover:border-[var(--app-border-strong)]',
            )}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant={getRoleBadgeVariant(role.slug)}>{label}</Badge>
                {!role.is_system && (
                  <Badge variant="neutral" className="text-xs px-1.5 py-0">
                    {t.access.roleCustomBadge}
                  </Badge>
                )}
              </div>
              <div className="flex items-center gap-1.5">
                {active && (
                  <Badge variant="primary" className="text-xs px-1.5 py-0">
                    {t.access.roleFilterActive}
                  </Badge>
                )}
                <Badge variant="neutral" className="tabular-nums">
                  {t.access.roleMemberCount.replace('{count}', String(role.user_count))}
                </Badge>
              </div>
            </div>
            {hint && <p className="text-xs text-[var(--app-fg-muted)] leading-relaxed">{hint}</p>}
          </button>
        )
      })}
    </div>
  )
}

export function AccessUserMobileCard({
  user: u,
  locale,
  roleOptions,
  onChangeRole,
  onToggleStatus,
  onDeleteUser,
}: {
  user: UserProfile
  locale: Locale
  roleOptions: readonly RoleOption[]
  onChangeRole: (user: UserProfile, nextRole: string) => void
  onToggleStatus: (user: UserProfile, nextDisabled: boolean) => void
  onDeleteUser?: (user: UserProfile) => void
}) {
  const t = getMessages(locale)
  return (
    <article className="rounded-xl border border-[var(--app-border)] bg-[var(--app-surface-muted)]/35 p-3.5 space-y-3">
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <div className="font-mono text-sm font-semibold text-[var(--app-fg)] truncate">{u.username}</div>
          <div className="text-xs text-[var(--app-fg-muted)] truncate">{u.display_name}</div>
        </div>
        <div className="flex items-center gap-1.5 shrink-0">
          <Badge variant="neutral">{formatUserSource(u.source, t)}</Badge>
          {onDeleteUser && (
            <Button
              type="button"
              size="iconSm"
              variant="ghost"
              aria-label={`${t.access.deleteUserBtn} ${u.username}`}
              onClick={() => onDeleteUser(u)}
            >
              <Trash2 className="h-4 w-4 text-[var(--app-danger)]" />
            </Button>
          )}
        </div>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <AppSelect
          layout="inline"
          value={u.role}
          ariaLabel={`${t.access.colRole}: ${u.username}`}
          onValueChange={(nextRole) => onChangeRole(u, nextRole)}
          options={[...roleOptions]}
          className="h-9 text-xs"
        />
        <label className="inline-flex items-center gap-2 text-xs text-[var(--app-fg-muted)] cursor-pointer shrink-0">
          <Switch
            checked={!u.disabled}
            aria-label={`${t.access.colStatus}: ${u.username}`}
            onCheckedChange={(enabled) => onToggleStatus(u, !enabled)}
          />
          <span>{u.disabled ? t.access.disabled : t.access.enabled}</span>
        </label>
      </div>
      <div className="text-xs text-[var(--app-fg-faint)] tabular-nums">
        {t.access.colLastLogin}: {u.last_login_at ? formatRelativeTime(u.last_login_at, locale) : '—'}
      </div>
    </article>
  )
}
