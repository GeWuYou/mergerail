import { useCallback, useEffect, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import {
  useUnsavedChanges,
  useWorkbenchTabs,
  WorkbenchTabStrip,
  type WorkbenchTabItem,
  type WorkbenchTabRecord,
} from '@gewuyou/gkit-ui'
import type { ConsoleRouteId } from '@/app/routeManifest'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { CONSOLE_ROUTE_ICONS, matchConsoleRoute } from './routeIcons'

const STORAGE_KEY = 'mq_workspace_tabs_v2'

export interface WorkspaceTabBarProps {
  allowedRouteIds: readonly ConsoleRouteId[]
  liveQueueCount: number
}

function tabUrl(tab: WorkbenchTabRecord): string {
  return `${tab.path}${tab.search ?? ''}`
}

const HOME_TAB: WorkbenchTabRecord = {
  id: 'dashboard',
  path: '/',
  label: 'Dashboard',
  pinned: true,
  closable: false,
}

export function WorkspaceTabBar({ allowedRouteIds, liveQueueCount }: WorkspaceTabBarProps) {
  const { locale, pageTabsEnabled } = useUIStore()
  const t = getMessages(locale)
  const location = useLocation()
  const navigate = useNavigate()
  const { hasUnsavedChanges, confirmNavigation } = useUnsavedChanges()

  const runGuarded = useCallback(
    (leavingActive: boolean, action: () => void) => {
      if (!leavingActive || !hasUnsavedChanges) {
        action()
        return
      }
      void confirmNavigation().then((ok) => {
        if (ok) action()
      })
    },
    [confirmNavigation, hasUnsavedChanges],
  )

  const {
    tabs,
    getCloseImpact,
    openTab,
    closeTab,
    closeOtherTabs,
    closeRightTabs,
    closeAllClosableTabs,
    reconcileTabs,
  } = useWorkbenchTabs({
    homeTab: HOME_TAB,
    storageKey: STORAGE_KEY,
    storage: typeof window !== 'undefined' ? window.sessionStorage : null,
    pinnedFirst: true,
  })

  const matchedRoute = matchConsoleRoute(location.pathname)
  const activeRouteId = matchedRoute?.id ?? null

  useEffect(() => {
    reconcileTabs(['dashboard', ...allowedRouteIds])
  }, [allowedRouteIds, reconcileTabs])

  useEffect(() => {
    if (!matchedRoute) return
    if (!allowedRouteIds.includes(matchedRoute.id)) return
    openTab({
      id: matchedRoute.id,
      path: location.pathname,
      search: location.search,
      label: t.nav[matchedRoute.navKey],
      pinned: matchedRoute.id === 'dashboard',
      closable: matchedRoute.id !== 'dashboard',
    })
  }, [matchedRoute, allowedRouteIds, location.pathname, location.search, openTab, t.nav])

  const handleSelectTab = useCallback(
    (id: string) => {
      if (id === activeRouteId) return
      const target = tabs.find((tab) => tab.id === id)
      if (target) {
        runGuarded(true, () => navigate(tabUrl(target)))
      }
    },
    [activeRouteId, navigate, runGuarded, tabs],
  )

  const handleCloseTab = useCallback(
    (id: string) => {
      const impact = getCloseImpact({ type: 'close', id })
      if (impact.closedTabs.length === 0) return
      const leaving = Boolean(activeRouteId && impact.closedTabs.some((tab) => tab.id === activeRouteId))
      const fallback = impact.nextActiveTab ?? HOME_TAB
      runGuarded(leaving, () => {
        closeTab(id)
        if (leaving) navigate(tabUrl(fallback))
      })
    },
    [activeRouteId, closeTab, getCloseImpact, navigate, runGuarded],
  )

  const handleCloseOthers = useCallback(
    (id: string) => {
      const impact = getCloseImpact({ type: 'closeOthers', id })
      if (impact.closedTabs.length === 0) return
      const leaving = Boolean(activeRouteId && impact.closedTabs.some((tab) => tab.id === activeRouteId))
      const fallback = impact.nextActiveTab ?? HOME_TAB
      runGuarded(leaving, () => {
        closeOtherTabs(id)
        if (leaving) navigate(tabUrl(fallback))
      })
    },
    [activeRouteId, closeOtherTabs, getCloseImpact, navigate, runGuarded],
  )

  const handleCloseRight = useCallback(
    (id: string) => {
      const impact = getCloseImpact({ type: 'closeRight', id })
      if (impact.closedTabs.length === 0) return
      const leaving = Boolean(activeRouteId && impact.closedTabs.some((tab) => tab.id === activeRouteId))
      const fallback = impact.nextActiveTab ?? HOME_TAB
      runGuarded(leaving, () => {
        closeRightTabs(id)
        if (leaving) navigate(tabUrl(fallback))
      })
    },
    [activeRouteId, closeRightTabs, getCloseImpact, navigate, runGuarded],
  )

  const handleCloseAll = useCallback(() => {
    const impact = getCloseImpact({ type: 'closeAll' })
    if (impact.closedTabs.length === 0) return
    const leaving = Boolean(activeRouteId && impact.closedTabs.some((tab) => tab.id === activeRouteId))
    const fallback = impact.nextActiveTab ?? HOME_TAB
    runGuarded(leaving, () => {
      closeAllClosableTabs()
      if (leaving) navigate(tabUrl(fallback))
    })
  }, [activeRouteId, closeAllClosableTabs, getCloseImpact, navigate, runGuarded])

  const tabItems = useMemo<WorkbenchTabItem[]>(
    () =>
      tabs
        .filter((tab): tab is WorkbenchTabRecord & { id: ConsoleRouteId } => tab.id in CONSOLE_ROUTE_ICONS)
        .map((tab) => ({
          id: tab.id,
          label: t.nav[tab.id],
          icon: CONSOLE_ROUTE_ICONS[tab.id],
          pinned: tab.pinned,
          badgeCount: tab.id === 'queues' ? liveQueueCount : undefined,
        })),
    [tabs, t.nav, liveQueueCount],
  )

  const getTabDataAttributes = useCallback(
    (tab: WorkbenchTabItem) => ({
      'data-workspace-tab': tab.id,
    }),
    [],
  )

  if (!pageTabsEnabled) return null

  return (
    <WorkbenchTabStrip
      testId="workspace-tab-bar"
      ariaLabel={t.workspaceTabs.ariaLabel}
      getTabDataAttributes={getTabDataAttributes}
      tabs={tabItems}
      activeId={activeRouteId}
      onSelect={handleSelectTab}
      onClose={handleCloseTab}
      onCloseOthers={handleCloseOthers}
      onCloseRight={handleCloseRight}
      onCloseAll={handleCloseAll}
      enableShortcuts={pageTabsEnabled}
    />
  )
}
