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

  const { tabs, openTab, closeTab, closeOtherTabs, closeRightTabs, closeAllClosableTabs, reconcileTabs } =
    useWorkbenchTabs({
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
      const idx = tabs.findIndex((tab) => tab.id === id)
      if (idx === -1 || tabs[idx].pinned) return
      const remaining = tabs.filter((tab) => tab.id !== id)
      const fallback = remaining[Math.min(idx, remaining.length - 1)] ?? remaining[0] ?? HOME_TAB
      const leaving = activeRouteId === id
      runGuarded(leaving, () => {
        closeTab(id)
        if (leaving) navigate(tabUrl(fallback))
      })
    },
    [activeRouteId, closeTab, navigate, runGuarded, tabs],
  )

  const handleCloseOthers = useCallback(
    (id: string) => {
      const remaining = tabs.filter((tab) => tab.pinned || tab.id === id)
      const leaving = Boolean(activeRouteId && !remaining.some((tab) => tab.id === activeRouteId))
      runGuarded(leaving, () => {
        closeOtherTabs(id)
        if (leaving) {
          const target = remaining.find((tab) => tab.id === id) ?? remaining[0]
          if (target) navigate(tabUrl(target))
        }
      })
    },
    [activeRouteId, closeOtherTabs, navigate, runGuarded, tabs],
  )

  const handleCloseRight = useCallback(
    (id: string) => {
      const idx = tabs.findIndex((tab) => tab.id === id)
      const remaining = idx === -1 ? tabs : tabs.filter((tab, i) => tab.pinned || i <= idx)
      const leaving = Boolean(activeRouteId && !remaining.some((tab) => tab.id === activeRouteId))
      runGuarded(leaving, () => {
        closeRightTabs(id)
        if (leaving) {
          const target = remaining.find((tab) => tab.id === id) ?? remaining[remaining.length - 1]
          if (target) navigate(tabUrl(target))
        }
      })
    },
    [activeRouteId, closeRightTabs, navigate, runGuarded, tabs],
  )

  const handleCloseAll = useCallback(() => {
    const home = tabs.find((tab) => tab.pinned) ?? HOME_TAB
    const leaving = Boolean(activeRouteId && activeRouteId !== home.id)
    runGuarded(leaving, () => {
      closeAllClosableTabs()
      if (leaving) navigate(tabUrl(home))
    })
  }, [activeRouteId, closeAllClosableTabs, navigate, runGuarded, tabs])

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
