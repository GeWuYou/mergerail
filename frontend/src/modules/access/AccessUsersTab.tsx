import { useCallback, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, UserCheck, UserPlus, Users, UserX } from 'lucide-react'
import { api, type UserProfile } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import {
  AppAdaptiveFilterToolbar,
  AppDataTable,
  AppFloatingBatchBar,
  AppListPanel,
  AppTableColumnSettings,
  AppTableExportMenu,
  Button,
  EmptyState,
  exportRowsAsCsv,
  sortRowsByAccessor,
  useDebouncedValue,
  type AdaptiveFilterField,
  type AdaptiveFilterValue,
  type AppDataTableSort,
  type DataTableRowKey,
} from '@gewuyou/gkit-ui'
import { useTableColumnSettings } from '@/components/data/useTableColumnSettings'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { AccessUserCreateDialog } from './AccessUserCreateDialog'
import {
  AccessRoleFilterGrid,
  AccessUserConfirmDialogs,
  AccessUserMobileCard,
  buildAccessUserColumns,
  USERS_EXPORT_COLUMNS,
  type PendingBulkUserStatus,
  type PendingUserChange,
} from './AccessUsersParts'
import { buildFallbackRoles, getRoleDisplayName } from './rbacCatalog'

export interface AccessUsersTabProps {
  users: readonly UserProfile[]
  isLoading: boolean
  isError?: boolean
  onRetry?: () => void
}

const getUserRowKey = (u: UserProfile) => u.id

export function AccessUsersTab({ users, isLoading, isError, onRetry }: AccessUsersTabProps) {
  const locale = useUIStore((s) => s.locale)
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const qc = useQueryClient()

  const [search, setSearch] = useState('')
  const debouncedSearch = useDebouncedValue(search, 200)
  const [roleFilter, setRoleFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [sort, setSort] = useState<AppDataTableSort | null>(null)
  const [selectedKeys, setSelectedKeys] = useState<DataTableRowKey[]>([])
  const [selectedRows, setSelectedRows] = useState<readonly UserProfile[]>([])
  const clearSelection = useCallback(() => {
    setSelectedKeys([])
    setSelectedRows([])
  }, [])
  const tableSelection = useMemo(
    () => ({
      selectedKeys,
      onSelectionChange: setSelectedKeys,
      onSelectedRowsChange: setSelectedRows,
      preserveOffPage: true,
    }),
    [selectedKeys],
  )
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [createOpen, setCreateOpen] = useState(false)
  const [pendingChange, setPendingChange] = useState<PendingUserChange | null>(null)
  const [pendingDeleteUser, setPendingDeleteUser] = useState<UserProfile | null>(null)
  const [pendingBulkStatus, setPendingBulkStatus] = useState<PendingBulkUserStatus | null>(null)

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
      for (const key of ['access-users', 'roles', 'auth']) {
        void qc.invalidateQueries({ queryKey: [key] })
      }
    },
    onError: (e: Error) => {
      setPendingChange(null)
      showToast('error', resolveApiErrorMessage(e, t.apiErrors))
    },
  })

  const deleteUserMut = useMutation({
    mutationFn: (user: UserProfile) => api.deleteUser(user.id),
    onSuccess: (_res, user) => {
      setPendingDeleteUser(null)
      showToast('success', t.access.userDeletedToast.replace('{user}', user.username))
      void qc.invalidateQueries({ queryKey: ['access-users'] })
      void qc.invalidateQueries({ queryKey: ['roles'] })
    },
    onError: (e: Error) => {
      setPendingDeleteUser(null)
      showToast('error', resolveApiErrorMessage(e, t.apiErrors))
    },
  })

  const bulkStatusMut = useMutation({
    mutationFn: ({ targets, disabled }: PendingBulkUserStatus) =>
      runSettledBulk(targets, (u) => api.updateUser(u.id, { role: u.role, disabled })),
    onSuccess: (result) => {
      setPendingBulkStatus(null)
      reportSettledBulkResult(result, {
        showToast,
        successMessage: (count) => t.p1.bulkUsersUpdated.replace('{count}', String(count)),
        partialMessageTemplate: t.p1.bulkPartialResult,
        apiErrors: t.apiErrors,
      })
      if (result.succeeded > 0) {
        clearSelection()
        void qc.invalidateQueries({ queryKey: ['access-users'] })
        void qc.invalidateQueries({ queryKey: ['roles'] })
      }
    },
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
    const q = debouncedSearch.trim().toLowerCase()
    return users.filter((u) => {
      if (roleFilter && u.role !== roleFilter) return false
      if (statusFilter === 'enabled' && u.disabled) return false
      if (statusFilter === 'disabled' && !u.disabled) return false
      if (!q) return true
      return u.username.toLowerCase().includes(q) || (u.display_name || '').toLowerCase().includes(q)
    })
  }, [debouncedSearch, roleFilter, statusFilter, users])

  const sortedUsers = useMemo(
    () =>
      sortRowsByAccessor(filteredUsers, sort, {
        user: (u) => u.username,
        source: (u) => u.source,
        role: (u) => u.role,
        status: (u) => (u.disabled ? 1 : 0),
        last_login: (u) => (u.last_login_at ? Date.parse(u.last_login_at) : null),
      }),
    [filteredUsers, sort],
  )

  const filterFields = useMemo<AdaptiveFilterField[]>(
    () => [
      {
        key: 'role',
        label: t.access.colRole,
        control: 'select',
        value: roleFilter,
        defaultValue: '',
        options: [{ value: '', label: t.access.filterRoleAll }, ...roleOptions],
      },
      {
        key: 'status',
        label: t.access.colStatus,
        control: 'select',
        value: statusFilter,
        defaultValue: '',
        options: [
          { value: '', label: t.access.filterStatusAll },
          { value: 'enabled', label: t.access.enabled },
          { value: 'disabled', label: t.access.disabled },
        ],
      },
    ],
    [roleFilter, roleOptions, statusFilter, t.access],
  )

  const applyFilterPatch = useCallback((changes: Readonly<Record<string, AdaptiveFilterValue>>) => {
    if ('role' in changes) setRoleFilter(typeof changes.role === 'string' ? changes.role : '')
    if ('status' in changes) setStatusFilter(typeof changes.status === 'string' ? changes.status : '')
    setPage(1)
  }, [])

  const columns = useMemo(
    () =>
      buildAccessUserColumns({
        locale,
        roleOptions,
        onPendingChange: setPendingChange,
        onDeleteUser: setPendingDeleteUser,
      }),
    [locale, roleOptions],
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
          <AppAdaptiveFilterToolbar
            label={t.access.tabUsers}
            fields={filterFields}
            onFieldChange={(key, value) => applyFilterPatch({ [key]: value })}
            onCommit={applyFilterPatch}
            searchValue={search}
            onSearchChange={(val) => {
              setSearch(val)
              setPage(1)
            }}
            searchPlaceholder={t.access.searchUsersPlaceholder}
            trailing={
              <div className="flex flex-wrap items-center gap-1.5">
                <AppTableExportMenu
                  rows={sortedUsers}
                  columns={USERS_EXPORT_COLUMNS}
                  filename="mergerail-users"
                  label={t.p1.export}
                  csvLabel={t.p1.exportCsv}
                  jsonLabel={t.p1.exportJson}
                  disabled={sortedUsers.length === 0}
                  onExport={() =>
                    showToast('success', t.p1.exportedToast.replace('{count}', String(sortedUsers.length)))
                  }
                />
                <AppTableColumnSettings controller={columnSettings} hideBelow="md" />
                <Button type="button" size="sm" data-testid="create-user-btn" onClick={() => setCreateOpen(true)}>
                  <UserPlus className="h-3.5 w-3.5" />
                  <span>{t.access.createUserBtn}</span>
                </Button>
              </div>
            }
            onResetAll={() => {
              setSearch('')
              setRoleFilter('')
              setStatusFilter('')
              setSort(null)
              setPage(1)
            }}
          />
        }
      >
        <AppDataTable
          columns={columns}
          columnSettings={columnSettings}
          rows={sortedUsers}
          rowKey={getUserRowKey}
          sort={sort}
          defaultSort={null}
          onSortModelChange={setSort}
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
              onDeleteUser={setPendingDeleteUser}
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
          onClick: () => setPendingBulkStatus({ targets: selectedRows, disabled: true }),
        }}
        secondaryActions={[
          {
            key: 'enable',
            label: t.p1.bulkEnableUsers,
            icon: <UserCheck className="h-3.5 w-3.5" />,
            loading: bulkStatusMut.isPending,
            onClick: () => setPendingBulkStatus({ targets: selectedRows, disabled: false }),
          },
          {
            key: 'export',
            label: t.p1.exportCsv,
            icon: <Download className="h-3.5 w-3.5" />,
            onClick: () => {
              if (selectedRows.length === 0) return
              exportRowsAsCsv(selectedRows, { filename: 'mergerail-users', columns: USERS_EXPORT_COLUMNS })
              showToast('success', t.p1.exportedToast.replace('{count}', String(selectedRows.length)))
            },
          },
        ]}
        onClear={clearSelection}
        clearLabel={t.p1.bulkClear}
      />

      <AccessUserConfirmDialogs
        locale={locale}
        roleOptions={roleOptions}
        pendingChange={pendingChange}
        onCloseChange={() => setPendingChange(null)}
        onConfirmChange={(change) =>
          updateUserMut.mutate({
            id: change.user.id,
            role: change.nextRole,
            disabled: change.nextDisabled,
          })
        }
        updatingSingle={updateUserMut.isPending}
        pendingDeleteUser={pendingDeleteUser}
        onCloseDeleteUser={() => setPendingDeleteUser(null)}
        onConfirmDeleteUser={(user) => deleteUserMut.mutate(user)}
        deletingUser={deleteUserMut.isPending}
        pendingBulkStatus={pendingBulkStatus}
        onCloseBulkStatus={() => setPendingBulkStatus(null)}
        onConfirmBulkStatus={(bulk) => bulkStatusMut.mutate(bulk)}
        updatingBulk={bulkStatusMut.isPending}
      />

      <AccessUserCreateDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        locale={locale}
        roleOptions={roleOptions}
      />
    </div>
  )
}
