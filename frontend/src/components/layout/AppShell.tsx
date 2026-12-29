import { Suspense, useCallback, useEffect, useMemo, useRef, type MouseEvent, type ReactNode } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AppErrorBoundary,
  AppShortcutDialog,
  AppWorkbenchShell,
  Badge,
  Button,
  lazyWithChunkRecovery,
  Tooltip,
  useCommandBindings,
  useMediaQuery,
  useUnsavedChanges,
  type CommandDefinition,
  type ShellLinkRenderProps,
  type ShellNavGroup,
  type ShortcutBinding,
} from '@gewuyou/gkit-ui'
import { ArrowUpCircle, ChevronRight, Info, Keyboard } from 'lucide-react'
import { api, type UserProfile } from '@/api/client'
import { CONSOLE_ROUTES } from '@/app/routeManifest'
import { BrandMark } from '@/components/branding/BrandMark'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { useAdaptiveRefetchInterval, useRealtimeStream } from '@/lib/useRealtimeStream'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { AppearanceMenu } from './AppearanceMenu'
import { MobileMoreSheetFooter, SidebarBotFooter, SidebarBrandSlot } from './AppShellParts'
import { LocaleMenu } from './LocaleMenu'
import { NotificationCenterTrigger } from './NotificationCenterTrigger'
import { RealtimeStatusBadge } from './RealtimeStatusBadge'
import { CONSOLE_ROUTE_ICONS, MOBILE_PRIMARY_ROUTE_IDS } from './routeIcons'
import { UserAccountMenu } from './UserAccountMenu'
import { WorkspaceTabBar } from './WorkspaceTabBar'

const SHELL_CHUNK_OPT = { storageKey: 'mq_chunk_reload' } as const
const UpdateDialog = lazyWithChunkRecovery(
  () => import('./UpdateDialog').then((m) => ({ default: m.UpdateDialog })),
  SHELL_CHUNK_OPT,
)
const CommandPalette = lazyWithChunkRecovery(
  () => import('./CommandPalette').then((m) => ({ default: m.CommandPalette })),
  SHELL_CHUNK_OPT,
)
const NotificationCenterDrawer = lazyWithChunkRecovery(
  () => import('./NotificationCenterDrawer').then((m) => ({ default: m.NotificationCenterDrawer })),
  SHELL_CHUNK_OPT,
)

interface AppShellProps {
  authRequired: boolean
  user?: UserProfile
}

function SafeLazyOverlay({ open, children }: { open: boolean; children: ReactNode }) {
  if (!open) return null
  return (
    <AppErrorBoundary fallback={null}>
      <Suspense fallback={null}>{children}</Suspense>
    </AppErrorBoundary>
  )
}

const PRIMARY_ROUTE_SET = new Set<string>(MOBILE_PRIMARY_ROUTE_IDS)

export function AppShell({ authRequired, user }: AppShellProps) {
  const locale = useUIStore((s) => s.locale)
  const sidebarCollapsed = useUIStore((s) => s.sidebarCollapsed)
  const toggleSidebar = useUIStore((s) => s.toggleSidebar)
  const updateModalOpen = useUIStore((s) => s.updateModalOpen)
  const setUpdateModalOpen = useUIStore((s) => s.setUpdateModalOpen)
  const commandOpen = useUIStore((s) => s.commandOpen)
  const setCommandOpen = useUIStore((s) => s.setCommandOpen)
  const notificationsOpen = useUIStore((s) => s.notificationsOpen)
  const shortcutsOpen = useUIStore((s) => s.shortcutsOpen)
  const setShortcutsOpen = useUIStore((s) => s.setShortcutsOpen)
  const t = getMessages(locale)
  const qc = useQueryClient()
  const location = useLocation()
  const navigate = useNavigate()
  const { isAdmin, isReadOnly } = useAuthCapabilities()
  const { hasUnsavedChanges, confirmNavigation } = useUnsavedChanges()
  const isDesktop = useMediaQuery('(min-width: 1024px)', true)
  const mainScrollRef = useRef<HTMLDivElement | null>(null)

  const navigateGuarded = useCallback(
    (to: string) => {
      if (to === location.pathname) return
      if (!hasUnsavedChanges) {
        navigate(to)
        return
      }
      void confirmNavigation().then((ok) => {
        if (ok) navigate(to)
      })
    },
    [confirmNavigation, hasUnsavedChanges, location.pathname, navigate],
  )

  const handleGuardedLinkClick = useCallback(
    (to: string, e: MouseEvent<HTMLAnchorElement>, onClick?: ShellLinkRenderProps['onClick']) => {
      if (hasUnsavedChanges && to !== location.pathname && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
        e.preventDefault()
        void confirmNavigation().then((ok) => {
          if (ok) {
            onClick?.()
            navigate(to)
          }
        })
        return
      }
      onClick?.()
    },
    [confirmNavigation, hasUnsavedChanges, location.pathname, navigate],
  )

  useEffect(() => {
    mainScrollRef.current?.scrollTo({ top: 0 })
  }, [location.pathname])

  useRealtimeStream(true)
  const overviewRefetchMs = useAdaptiveRefetchInterval(5000)

  const { data: overview } = useQuery({
    queryKey: ['overview'],
    queryFn: api.getOverview,
    refetchInterval: overviewRefetchMs,
  })

  const { data: updateInfo } = useQuery({
    queryKey: ['system-update'],
    queryFn: api.getSystemUpdate,
    staleTime: 60_000,
    refetchInterval: 10 * 60_000,
  })

  const globalCommands = useMemo<CommandDefinition[]>(
    () => [
      {
        id: 'nav.dashboard',
        label: t.shortcuts.goDashboard,
        group: t.shortcuts.groupNav,
        execute: () => navigateGuarded('/'),
      },
      {
        id: 'nav.queues',
        label: t.shortcuts.goQueues,
        group: t.shortcuts.groupNav,
        execute: () => navigateGuarded('/queues'),
      },
      {
        id: 'nav.repos',
        label: t.shortcuts.goRepos,
        group: t.shortcuts.groupNav,
        execute: () => navigateGuarded('/repos'),
      },
      {
        id: 'nav.policies',
        label: t.shortcuts.goPolicies,
        group: t.shortcuts.groupNav,
        execute: () => navigateGuarded('/policies'),
      },
      {
        id: 'nav.events',
        label: t.shortcuts.goEvents,
        group: t.shortcuts.groupNav,
        execute: () => navigateGuarded('/events'),
      },
      ...(isAdmin
        ? [
            {
              id: 'nav.audit',
              label: t.shortcuts.goAudit,
              group: t.shortcuts.groupNav,
              execute: () => navigateGuarded('/audit'),
            },
            {
              id: 'nav.settings',
              label: t.shortcuts.goSettings,
              group: t.shortcuts.groupNav,
              execute: () => navigateGuarded('/settings'),
            },
          ]
        : []),
      {
        id: 'global.command',
        label: t.shortcuts.openCommand,
        group: t.shortcuts.groupGlobal,
        execute: () => setCommandOpen(true),
      },
      {
        id: 'global.shortcuts',
        label: t.shortcuts.openShortcuts,
        group: t.shortcuts.groupGlobal,
        execute: () => setShortcutsOpen(true),
      },
    ],
    [isAdmin, navigateGuarded, setCommandOpen, setShortcutsOpen, t.shortcuts],
  )

  const globalBindings = useMemo<ShortcutBinding[]>(
    () => [
      { command: 'nav.dashboard', keys: ['g d'], category: 'navigation' },
      { command: 'nav.queues', keys: ['g q'], category: 'navigation' },
      { command: 'nav.repos', keys: ['g r'], category: 'navigation' },
      { command: 'nav.policies', keys: ['g p'], category: 'navigation' },
      { command: 'nav.events', keys: ['g e'], category: 'navigation' },
      ...(isAdmin
        ? [
            { command: 'nav.audit', keys: ['g a'], category: 'navigation' as const },
            { command: 'nav.settings', keys: ['g s'], category: 'navigation' as const },
          ]
        : []),
      { command: 'global.command', keys: ['mod+k'], category: 'essential' },
      { command: 'global.shortcuts', keys: ['?'], category: 'essential' },
    ],
    [isAdmin],
  )

  useCommandBindings({ id: 'mergerail-global', kind: 'global' }, globalCommands, globalBindings)

  async function handleLogout() {
    await api.logout()
    qc.clear()
    await qc.invalidateQueries({ queryKey: ['auth'] })
  }

  const liveQueueCount = (overview?.active_heads ?? 0) + (overview?.total_queued ?? 0)

  const visibleRoutes = useMemo(
    () => CONSOLE_ROUTES.filter((route) => (!route.requiresAuth || authRequired) && (!route.requiresAdmin || isAdmin)),
    [authRequired, isAdmin],
  )

  const allowedRouteIds = useMemo(() => visibleRoutes.map((route) => route.id), [visibleRoutes])

  const navGroups = useMemo<ShellNavGroup[]>(() => {
    const visible = visibleRoutes.map((route) => ({
      id: route.id,
      to: route.path,
      label: t.nav[route.navKey],
      icon: CONSOLE_ROUTE_ICONS[route.id],
      exact: Boolean(route.exact),
      badgeCount: route.id === 'queues' ? liveQueueCount : undefined,
      mobilePrimary: PRIMARY_ROUTE_SET.has(route.id),
      group: route.group,
    }))

    return [
      { id: 'ops', title: t.nav.groupOps, items: visible.filter((item) => item.group === 'ops') },
      { id: 'gov', title: t.nav.groupGov, items: visible.filter((item) => item.group === 'gov') },
    ]
  }, [visibleRoutes, t.nav, liveQueueCount])

  const currentPageLabel = useMemo(() => {
    if (location.pathname.startsWith('/cli/authorize') || location.pathname.startsWith('/auth/cli')) {
      return t.access.cliAuth.title
    }
    for (const g of navGroups) {
      for (const item of g.items) {
        if (item.exact ? location.pathname === item.to : location.pathname.startsWith(item.to)) {
          return item.label
        }
      }
    }
    return t.nav.dashboard
  }, [navGroups, location.pathname, t.access.cliAuth.title, t.nav.dashboard])

  const displayVersion = updateInfo?.current_version || overview?.version || 'dev'
  const hasUpdate = Boolean(updateInfo?.update_available)
  const botInitial = (overview?.bot_login || 'M').slice(0, 1).toUpperCase()
  const railCollapsed = isDesktop ? sidebarCollapsed : true

  useEffect(() => {
    document.title = `${currentPageLabel} — ${t.brand}`
  }, [currentPageLabel, t.brand])

  const navLabelByPath = useMemo(() => {
    const map = new Map<string, string>()
    for (const group of navGroups) {
      for (const item of group.items) map.set(item.to, item.label)
    }
    return map
  }, [navGroups])

  const renderLink = useCallback(
    ({ to, className, ariaCurrent, active, onClick, children }: ShellLinkRenderProps) => (
      <NavLink
        to={to}
        className={className}
        aria-current={ariaCurrent}
        aria-label={railCollapsed ? navLabelByPath.get(to) : undefined}
        data-active={active ? 'true' : 'false'}
        onClick={(e) => handleGuardedLinkClick(to, e, onClick)}
      >
        {children}
      </NavLink>
    ),
    [handleGuardedLinkClick, navLabelByPath, railCollapsed],
  )

  return (
    <>
      <AppWorkbenchShell
        navGroups={navGroups}
        pathname={location.pathname}
        sidebarCollapsed={sidebarCollapsed}
        onToggleSidebar={toggleSidebar}
        onOpenCommandPalette={() => setCommandOpen(true)}
        commandPaletteShortcut="⌘K"
        hasMoreIndicator={hasUpdate}
        renderLink={renderLink}
        mainViewportRef={mainScrollRef}
        mainClassName="max-w-[92rem]"
        brand={
          <SidebarBrandSlot
            collapsed={railCollapsed}
            displayVersion={displayVersion}
            hasUpdate={hasUpdate}
            latestTag={updateInfo?.latest_tag}
            onOpenUpdateModal={() => setUpdateModalOpen(true)}
          />
        }
        sidebarFooter={
          <SidebarBotFooter
            collapsed={railCollapsed}
            botInitial={botInitial}
            botLogin={overview?.bot_login}
            dryRun={overview?.global_dry_run}
            displayVersion={displayVersion}
            hasUpdate={hasUpdate}
            onOpenUpdateModal={() => setUpdateModalOpen(true)}
          />
        }
        headerLeading={
          <Link
            to="/"
            aria-label={`${t.brand} - ${t.nav.dashboard}`}
            onClick={(e) => handleGuardedLinkClick('/', e)}
            className="md:hidden shrink-0 rounded-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--app-ring)]"
          >
            <BrandMark className="h-7 w-7 rounded-lg shadow-2xs" />
          </Link>
        }
        pageTitle={
          <div className="flex items-center gap-1.5 text-sm min-w-0">
            <Link
              to="/"
              onClick={(e) => handleGuardedLinkClick('/', e)}
              className="hidden xl:inline text-[var(--app-fg-muted)] hover:text-[var(--app-fg)] transition-colors truncate font-normal"
            >
              {t.brand}
            </Link>
            <ChevronRight className="hidden xl:inline h-3.5 w-3.5 text-[var(--app-fg-faint)] shrink-0" />
            <span className="font-semibold text-[var(--app-fg)] truncate">{currentPageLabel}</span>
            {overview?.global_dry_run && (
              <Badge variant="warning" className="ml-1 shrink-0">
                {t.status.dryRun}
              </Badge>
            )}
          </div>
        }
        headerTrailing={
          <>
            <RealtimeStatusBadge />
            <NotificationCenterTrigger />
            <Tooltip content={t.shortcuts.triggerAria} side="bottom">
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="hidden lg:inline-flex"
                aria-label={t.shortcuts.triggerAria}
                onClick={() => setShortcutsOpen(true)}
              >
                <Keyboard className="h-4 w-4" aria-hidden="true" />
              </Button>
            </Tooltip>
            <Button
              variant={hasUpdate ? 'secondary' : 'ghost'}
              size="icon"
              className="hidden sm:inline-flex md:hidden relative"
              onClick={() => setUpdateModalOpen(true)}
              aria-label={t.update.title}
            >
              <ArrowUpCircle className="h-4.5 w-4.5" />
              {hasUpdate && (
                <span className="absolute top-1.5 right-1.5 h-2 w-2 rounded-full bg-[var(--app-primary)]" />
              )}
            </Button>
            <AppearanceMenu showWorkspaceOptions triggerClassName="hidden sm:inline-flex" />
            <LocaleMenu triggerClassName="hidden sm:inline-flex" />
            {authRequired && <UserAccountMenu user={user} onLogout={handleLogout} />}
          </>
        }
        tabStrip={<WorkspaceTabBar allowedRouteIds={allowedRouteIds} liveQueueCount={liveQueueCount} />}
        moreSheetFooter={
          <MobileMoreSheetFooter
            botInitial={botInitial}
            botLogin={overview?.bot_login}
            dryRun={overview?.global_dry_run}
            displayVersion={displayVersion}
            hasUpdate={hasUpdate}
            latestTag={updateInfo?.latest_tag}
            onOpenUpdateModal={() => setUpdateModalOpen(true)}
          />
        }
      >
        {isReadOnly && (
          <div
            role="status"
            data-testid="viewer-readonly-banner"
            className="mb-4 rounded-xl border border-[var(--app-info-border)] bg-[var(--app-info-soft)] px-3.5 py-2.5 flex items-center gap-2 text-xs text-[var(--app-fg)]"
          >
            <Info className="h-4 w-4 text-[var(--app-info)] shrink-0" aria-hidden="true" />
            <span>{t.access.readOnlyHint}</span>
          </div>
        )}
        <AppErrorBoundary
          resetKey={location.pathname}
          title={t.status.unexpectedErrorTitle}
          retryLabel={t.status.retry}
        >
          <Outlet />
        </AppErrorBoundary>
      </AppWorkbenchShell>

      <SafeLazyOverlay open={updateModalOpen}>
        <UpdateDialog />
      </SafeLazyOverlay>
      <SafeLazyOverlay open={commandOpen}>
        <CommandPalette />
      </SafeLazyOverlay>
      <SafeLazyOverlay open={notificationsOpen}>
        <NotificationCenterDrawer />
      </SafeLazyOverlay>
      {shortcutsOpen && (
        <AppShortcutDialog
          open={shortcutsOpen}
          onOpenChange={setShortcutsOpen}
          title={t.shortcuts.title}
          description={t.shortcuts.description}
        />
      )}
    </>
  )
}
