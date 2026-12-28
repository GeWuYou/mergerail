import { useCallback, useEffect, useLayoutEffect, useMemo, useRef } from 'react'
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
  const hostRef = useRef<HTMLDivElement | null>(null)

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

  const tabItems = useMemo<WorkbenchTabItem[]>(
    () =>
      tabs.map((tab) => ({
        id: tab.id,
        label: t.nav[tab.id],
        icon: CONSOLE_ROUTE_ICONS[tab.id],
        pinned: tab.pinned,
        closable: !tab.pinned,
        badgeCount: tab.id === 'queues' ? liveQueueCount : undefined,
      })),
    [tabs, t.nav, liveQueueCount],
  )

  useLayoutEffect(() => {
    const host = hostRef.current
    if (!host) return
    for (const el of host.querySelectorAll<HTMLElement>('[data-workbench-tab]')) {
      const id = el.getAttribute('data-workbench-tab')
      if (id) el.setAttribute('data-workspace-tab', id)
    }
  }, [tabItems, pageTabsEnabled])

  const handleSelect = useCallback(
    (id: string) => {
      const target = tabs.find((tab) => tab.id === id)
      if (target) navigate(tabUrl(target))
    },
    [tabs, navigate],
  )

  const handleCloseTab = useCallback(
    (id: string) => {
      const routeId = id as ConsoleRouteId
      const fallback = closeTab(routeId)
      if (fallback && activeRouteId === routeId) {
        navigate(tabUrl(fallback))
      }
    },
    [closeTab, activeRouteId, navigate],
  )

  const handleCloseOthers = useCallback(
    (id: string) => {
      closeOtherTabs(id as ConsoleRouteId)
    },
    [closeOtherTabs],
  )

  const handleCloseRight = useCallback(
    (id: string) => {
      closeRightTabs(id as ConsoleRouteId)
    },
    [closeRightTabs],
  )

  const handleCloseAll = useCallback(() => {
    const home = closeAllClosableTabs()
    if (activeRouteId && activeRouteId !== home.id) {
      navigate(tabUrl(home))
    }
  }, [closeAllClosableTabs, activeRouteId, navigate])

  if (!pageTabsEnabled) return null

  return (
    <div ref={hostRef} className="contents">
      <WorkbenchTabStrip
        tabs={tabItems}
        activeId={activeRouteId}
        onSelect={handleSelect}
        onClose={handleCloseTab}
        onCloseOthers={handleCloseOthers}
        onCloseRight={handleCloseRight}
        onCloseAll={handleCloseAll}
        enableShortcuts
        ariaLabel={t.workspaceTabs.ariaLabel}
        testId="workspace-tab-bar"
      />
    </div>
  )
}
