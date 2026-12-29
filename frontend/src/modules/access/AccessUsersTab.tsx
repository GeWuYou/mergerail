import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, UserCheck, Users, UserX } from 'lucide-react'
import { api, type UserProfile } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import {
  AppDataTable,
  type AppDataTableSort,
  AppFloatingBatchBar,
  type AppliedFilterChip,
  AppListFilterToolbar,
  AppListPanel,
  AppSelect,
  AppTableColumnSettings,
  Badge,
  ConfirmDialog,
  type DataTableColumn,
  EmptyState,
  Switch,
} from '@gewuyou/gkit-ui'
import { ExportMenuButton } from '@/components/data/DateTimeRangeFilter'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { sortRowsByAccessor, useTableSelection } from '@/lib/tableExport'
import { formatRelativeTime } from '@/lib/utils'
import { getMessages } from '@/locales'
import { formatUserSource } from '@/locales/runtimeMessages'
import { useUIStore } from '@/stores/uiStore'
import { AccessRoleFilterGrid, AccessUserMobileCard, exportUsersRows } from './AccessUsersParts'
import { buildFallbackRoles, getRoleDisplayName } from './rbacCatalog'

export interface AccessUsersTabProps {
  users: readonly UserProfile[]
  isLoading: boolean
  isError?: boolean
  onRetry?: () => void
}

interface PendingUserChange {
  user: UserProfile
  nextRole: string
  nextDisabled: boolean
  kind: 'role' | 'status'
}

export function AccessUsersTab({ users, isLoading, isError, onRetry }: AccessUsersTabProps) {
  const { locale, showToast } = useUIStore()
  const t = getMessages(locale)
  const qc = useQueryClient()

  const [search, setSearch] = useState('')
  const [roleFilter, setRoleFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [sort, setSort] = useState<AppDataTableSort | null>(null)
  const { selectedKeys, selectedRows, clearSelection, tableSelection } = useTableSelection<UserProfile>()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [pendingChange, setPendingChange] = useState<PendingUserChange | null>(null)

  const rolesQuery = useQuery({
    queryKey: ['roles'],
    queryFn: api.fetchRoles,
    retry: false,
  })

  const roles = useMemo(() => {
    const live = rolesQuery.data?.roles
    return live && live.length > 0 ? live : buildFallbackRoles(users)
  }, [rolesQuery.data?.roles, users])

  const updateUserMut = useMutation({
    mutationFn: ({ id, role, disabled }: { id: string; role: string; disabled: boolean }) =>
      api.updateUser(id, { role, disabled }),
    onSuccess: () => {
      setPendingChange(null)
      showToast('success', t.access.userUpdated)
      void qc.invalidateQueries({ queryKey: ['access-users'] })
      void qc.invalidateQueries({ queryKey: ['roles'] })
      void qc.invalidateQueries({ queryKey: ['auth'] })
    },
    onError: (e: Error) => {
      setPendingChange(null)
      showToast('error', resolveApiErrorMessage(e, t.apiErrors))
    },
  })

  const bulkStatusMut = useMutation({
    mutationFn: async ({ targets, disabled }: { targets: readonly UserProfile[]; disabled: boolean }) => {
      await Promise.all(targets.map((u) => api.updateUser(u.id, { role: u.role, disabled })))
    },
    onSuccess: () => {
      clearSelection()
      showToast('success', t.access.userUpdated)
      void qc.invalidateQueries({ queryKey: ['access-users'] })
      void qc.invalidateQueries({ queryKey: ['roles'] })
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const roleOptions = useMemo(() => {
    const opts = roles.map((role) => ({
      value: role.slug,
      label: getRoleDisplayName(role, t.access),
    }))
    const seen = new Set(opts.map((o) => o.value))
    for (const u of users) {
      if (!seen.has(u.role)) {
        seen.add(u.role)
        opts.push({ value: u.role, label: u.role })
      }
    }
    return opts
  }, [roles, t.access, users])

  const filteredUsers = useMemo(() => {
    const q = search.trim().toLowerCase()
    return users.filter((u) => {
      if (roleFilter && u.role !== roleFilter) return false
      if (statusFilter === 'enabled' && u.disabled) return false
      if (statusFilter === 'disabled' && !u.disabled) return false
      if (!q) return true
      return u.username.toLowerCase().includes(q) || (u.display_name || '').toLowerCase().includes(q)
    })
  }, [roleFilter, search, statusFilter, users])

  const sortedUsers = useMemo(
    () =>
      sortRowsByAccessor(filteredUsers, sort, {
        user: (u) => u.username,
        source: (u) => u.source,
        role: (u) => u.role,
        status: (u) => (u.disabled ? 1 : 0),
        last_login: (u) => (u.last_login_at ? Date.parse(u.last_login_at) : 0),
      }),
    [filteredUsers, sort],
  )

  const handleExport = (format: 'csv' | 'json', rows: readonly UserProfile[]) => {
    exportUsersRows(format, rows)
    showToast('success', t.p1.exportedToast.replace('{count}', String(rows.length)))
  }

  const appliedFilters = useMemo<AppliedFilterChip[]>(() => {
    const chips: AppliedFilterChip[] = []
    if (search.trim()) {
      chips.push({
        key: 'search',
        label: t.access.colUser,
        value: search.trim(),
        onRemove: () => {
          setSearch('')
          setPage(1)
        },
      })
    }
    if (roleFilter) {
      const opt = roleOptions.find((o) => o.value === roleFilter)
      chips.push({
        key: 'role',
        label: t.access.colRole,
        value: opt?.label ?? roleFilter,
        onRemove: () => {
          setRoleFilter('')
          setPage(1)
        },
      })
    }
    if (statusFilter) {
      chips.push({
        key: 'status',
        label: t.access.colStatus,
        value: statusFilter === 'disabled' ? t.access.disabled : t.access.enabled,
        onRemove: () => {
          setStatusFilter('')
          setPage(1)
        },
      })
    }
    return chips
  }, [roleFilter, roleOptions, search, statusFilter, t.access])

  const columns = useMemo<DataTableColumn<UserProfile>[]>(
    () => [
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
                setPendingChange({ user: u, nextRole, nextDisabled: u.disabled, kind: 'role' })
              }
            }}
            options={roleOptions}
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
                  setPendingChange({ user: u, nextRole: u.role, nextDisabled, kind: 'status' })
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
    ],
    [locale, roleOptions, t],
  )

  const columnSettings = useTableColumnSettings('access-users', columns)

  return (
    <div className="space-y-4">
      <AccessRoleFilterGrid
        roles={roles}
        roleFilter={roleFilter}
        locale={locale}
        onToggleRole={(slug) => {
          setRoleFilter((prev) => (prev === slug ? '' : slug))
          setPage(1)
        }}
      />

      <AppListPanel
        toolbar={
          <AppListFilterToolbar
            searchValue={search}
            onSearchChange={(val) => {
              setSearch(val)
              setPage(1)
            }}
            searchPlaceholder={t.access.searchUsersPlaceholder}
            filters={
              <>
                <AppSelect
                  layout="compact"
                  value={roleFilter}
                  onValueChange={(v) => {
                    setRoleFilter(v)
                    setPage(1)
                  }}
                  ariaLabel={t.access.colRole}
                  options={[{ value: '', label: t.access.filterRoleAll }, ...roleOptions]}
                />
                <AppSelect
                  layout="compact"
                  value={statusFilter}
                  onValueChange={(v) => {
                    setStatusFilter(v)
                    setPage(1)
                  }}
                  ariaLabel={t.access.colStatus}
                  options={[
                    { value: '', label: t.access.filterStatusAll },
                    { value: 'enabled', label: t.access.enabled },
                    { value: 'disabled', label: t.access.disabled },
                  ]}
                />
              </>
            }
            countBadge={`${sortedUsers.length} / ${users.length}`}
            trailing={
              <>
                <ExportMenuButton
                  locale={locale}
                  disabled={sortedUsers.length === 0}
                  onExportCsv={() => handleExport('csv', sortedUsers)}
                  onExportJson={() => handleExport('json', sortedUsers)}
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="lg" />
              </>
            }
            appliedFilters={appliedFilters}
            onResetAll={() => {
              setSearch('')
              setRoleFilter('')
              setStatusFilter('')
              setPage(1)
            }}
          />
        }
      >
        <AppDataTable
          columns={columns}
          columnSettings={columnSettings}
          rows={sortedUsers}
          rowKey={(u) => u.id}
          sort={sort ?? undefined}
          onSortChange={(key, direction) => setSort({ key, direction })}
          selection={tableSelection}
          loading={isLoading && users.length === 0}
          error={isError ? t.status.loadFailed : undefined}
          onRetry={onRetry}
          empty={<EmptyState icon={Users} title={t.access.emptyUsers} />}
          responsiveBreakpoint="md"
          mobileCardsTestId="access-users-mobile-cards"
          renderMobileCard={(u) => (
            <AccessUserMobileCard
              user={u}
              locale={locale}
              roleOptions={roleOptions}
              onChangeRole={(user, nextRole) => {
                if (nextRole !== user.role)
                  setPendingChange({ user, nextRole, nextDisabled: user.disabled, kind: 'role' })
              }}
              onToggleStatus={(user, nextDisabled) => {
                if (nextDisabled !== user.disabled)
                  setPendingChange({ user, nextRole: user.role, nextDisabled, kind: 'status' })
              }}
            />
          )}
          pagination={{
            mode: 'client',
            page,
            pageSize,
            onPageChange: setPage,
            onPageSizeChange: (nextSize) => {
              setPageSize(nextSize)
              setPage(1)
            },
          }}
        />
      </AppListPanel>

      <AppFloatingBatchBar
        visible={selectedKeys.length > 0}
        selectionLabel={t.p1.bulkSelected.replace('{count}', String(selectedKeys.length))}
        primaryAction={{
          label: t.p1.bulkDisableUsers,
          icon: <UserX className="h-3.5 w-3.5" />,
          variant: 'danger',
          loading: bulkStatusMut.isPending,
          onClick: () => bulkStatusMut.mutate({ targets: selectedRows, disabled: true }),
        }}
        secondaryActions={[
          {
            key: 'enable',
            label: t.p1.bulkEnableUsers,
            icon: <UserCheck className="h-3.5 w-3.5" />,
            loading: bulkStatusMut.isPending,
            onClick: () => bulkStatusMut.mutate({ targets: selectedRows, disabled: false }),
          },
          {
            key: 'export',
            label: t.p1.exportCsv,
            icon: <Download className="h-3.5 w-3.5" />,
            onClick: () => handleExport('csv', selectedRows),
          },
        ]}
        onClear={clearSelection}
        clearLabel={t.p1.bulkClear}
      />

      <ConfirmDialog
        open={Boolean(pendingChange)}
        onOpenChange={(open) => !open && setPendingChange(null)}
        danger={pendingChange?.kind === 'status' ? pendingChange.nextDisabled : pendingChange?.user.role === 'admin'}
        loading={updateUserMut.isPending}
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
        onConfirm={() => {
          if (pendingChange) {
            updateUserMut.mutate({
              id: pendingChange.user.id,
              role: pendingChange.nextRole,
              disabled: pendingChange.nextDisabled,
            })
          }
        }}
      />
    </div>
  )
}
