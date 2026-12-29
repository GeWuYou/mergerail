import { useCallback, useEffect, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { WorkbenchTabStrip, type WorkbenchTabItem } from '@gewuyou/gkit-ui'
import type { ConsoleRouteId } from '@/app/routeManifest'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { matchConsoleRoute, useWorkspaceTabsStore, type WorkspaceTab } from '@/stores/workspaceTabsStore'
import { CONSOLE_ROUTE_ICONS } from './AppShellSidebar'

export interface WorkspaceTabBarProps {
  allowedRouteIds: readonly ConsoleRouteId[]
  liveQueueCount: number
}

function tabUrl(tab: WorkspaceTab): string {
  return `${tab.pathname}${tab.search}`
}

export function WorkspaceTabBar({ allowedRouteIds, liveQueueCount }: WorkspaceTabBarProps) {
  const { locale, pageTabsEnabled } = useUIStore()
  const { tabs, openOrUpdateTab, closeTab, closeOtherTabs, closeRightTabs, closeAllClosableTabs, reconcileTabs } =
    useWorkspaceTabsStore()
  const t = getMessages(locale)
  const location = useLocation()
  const navigate = useNavigate()

  const matchedRoute = matchConsoleRoute(location.pathname)
  const activeRouteId = matchedRoute?.id ?? null

  useEffect(() => {
    reconcileTabs(allowedRouteIds)
  }, [allowedRouteIds, reconcileTabs])

  useEffect(() => {
    if (!matchedRoute) return
    if (!allowedRouteIds.includes(matchedRoute.id)) return
    openOrUpdateTab(matchedRoute.id, location.pathname, location.search)
  }, [matchedRoute, allowedRouteIds, location.pathname, location.search, openOrUpdateTab])

  const handleSelectTab = useCallback(
    (id: string) => {
      const target = tabs.find((tab) => tab.id === id)
      if (target) {
        navigate(tabUrl(target))
      }
    },
    [tabs, navigate],
  )

  const handleCloseTab = useCallback(
    (id: string) => {
      const fallback = closeTab(id as ConsoleRouteId)
      if (fallback && activeRouteId === id) {
        navigate(tabUrl(fallback))
      }
    },
    [closeTab, activeRouteId, navigate],
  )

  const handleCloseOthers = useCallback(
    (id: string) => {
      const remaining = closeOtherTabs(id as ConsoleRouteId)
      if (activeRouteId && !remaining.some((tab) => tab.id === activeRouteId)) {
        const target = remaining.find((tab) => tab.id === id) ?? remaining[0]
        if (target) navigate(tabUrl(target))
      }
    },
    [closeOtherTabs, activeRouteId, navigate],
  )

  const handleCloseRight = useCallback(
    (id: string) => {
      const remaining = closeRightTabs(id as ConsoleRouteId)
      if (activeRouteId && !remaining.some((tab) => tab.id === activeRouteId)) {
        const target = remaining.find((tab) => tab.id === id) ?? remaining[remaining.length - 1]
        if (target) navigate(tabUrl(target))
      }
    },
    [closeRightTabs, activeRouteId, navigate],
  )

  const handleCloseAll = useCallback(() => {
    const home = closeAllClosableTabs()
    if (activeRouteId && activeRouteId !== home.id) {
      navigate(tabUrl(home))
    }
  }, [closeAllClosableTabs, activeRouteId, navigate])

  const tabItems = useMemo<WorkbenchTabItem[]>(
    () =>
      tabs.map((tab) => ({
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
