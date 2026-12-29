import { useCallback, useEffect, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useWorkbenchTabs, WorkbenchTabStrip, type WorkbenchTabItem, type WorkbenchTabRecord } from '@gewuyou/gkit-ui'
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
      const target = tabs.find((tab) => tab.id === id)
      if (target) {
        navigate(tabUrl(target))
      }
    },
    [tabs, navigate],
  )

  const handleCloseTab = useCallback(
    (id: string) => {
      const idx = tabs.findIndex((tab) => tab.id === id)
      if (idx === -1 || tabs[idx].pinned) return
      const remaining = tabs.filter((tab) => tab.id !== id)
      const fallback = remaining[Math.min(idx, remaining.length - 1)] ?? remaining[0] ?? HOME_TAB
      closeTab(id)
      if (activeRouteId === id) {
        navigate(tabUrl(fallback))
      }
    },
    [tabs, closeTab, activeRouteId, navigate],
  )

  const handleCloseOthers = useCallback(
    (id: string) => {
      const remaining = tabs.filter((tab) => tab.pinned || tab.id === id)
      closeOtherTabs(id)
      if (activeRouteId && !remaining.some((tab) => tab.id === activeRouteId)) {
        const target = remaining.find((tab) => tab.id === id) ?? remaining[0]
        if (target) navigate(tabUrl(target))
      }
    },
    [tabs, closeOtherTabs, activeRouteId, navigate],
  )

  const handleCloseRight = useCallback(
    (id: string) => {
      const idx = tabs.findIndex((tab) => tab.id === id)
      const remaining = idx === -1 ? tabs : tabs.filter((tab, i) => tab.pinned || i <= idx)
      closeRightTabs(id)
      if (activeRouteId && !remaining.some((tab) => tab.id === activeRouteId)) {
        const target = remaining.find((tab) => tab.id === id) ?? remaining[remaining.length - 1]
        if (target) navigate(tabUrl(target))
      }
    },
    [tabs, closeRightTabs, activeRouteId, navigate],
  )

  const handleCloseAll = useCallback(() => {
    const home = tabs.find((tab) => tab.pinned) ?? HOME_TAB
    closeAllClosableTabs()
    if (activeRouteId && activeRouteId !== home.id) {
      navigate(tabUrl(home))
    }
  }, [tabs, closeAllClosableTabs, activeRouteId, navigate])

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
