import { useMemo } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { AppCommandPalette, type CommandPaletteItem } from '@gewuyou/gkit-ui'
import { ArrowUpCircle, Languages, Moon, PanelTop, RefreshCw, Sun } from 'lucide-react'
import { api } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { CONSOLE_ROUTES } from '@/app/routeManifest'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { CONSOLE_ROUTE_ICONS } from './AppShellSidebar'

export function CommandPalette() {
  const {
    locale,
    theme,
    commandOpen,
    setCommandOpen,
    toggleTheme,
    toggleLocale,
    togglePageTabs,
    setUpdateModalOpen,
    showToast,
  } = useUIStore()
  const t = getMessages(locale)
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { authRequired, isAdmin, can } = useAuthCapabilities()

  const commands = useMemo<CommandPaletteItem[]>(() => {
    const navCommands: CommandPaletteItem[] = CONSOLE_ROUTES.filter(
      (route) => (!route.requiresAuth || authRequired) && (!route.requiresAdmin || isAdmin),
    ).map((route) => ({
      id: `nav-${route.id}`,
      group: t.command.groupNav,
      label: t.nav[route.navKey],
      icon: CONSOLE_ROUTE_ICONS[route.id],
      onSelect: () => navigate(route.path),
    }))

    return [
      ...navCommands,
      ...(can('queues.operate')
        ? [
            {
              id: 'act-reconcile-all',
              group: t.command.groupActions,
              label: t.command.reconcileAll,
              icon: RefreshCw,
              onSelect: () => {
                void api
                  .reconcileAll()
                  .then(() => {
                    showToast('success', t.dashboard.reconcileAllDone)
                    void qc.invalidateQueries({ queryKey: ['overview'] })
                    void qc.invalidateQueries({ queryKey: ['queues'] })
                    void qc.invalidateQueries({ queryKey: ['analytics'] })
                  })
                  .catch((e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)))
              },
            },
          ]
        : []),
      {
        id: 'act-update',
        group: t.command.groupActions,
        label: t.command.openUpdate,
        icon: ArrowUpCircle,
        onSelect: () => setUpdateModalOpen(true),
      },
      {
        id: 'act-page-tabs',
        group: t.command.groupActions,
        label: t.command.togglePageTabs,
        icon: PanelTop,
        onSelect: () => togglePageTabs(),
      },
      {
        id: 'act-theme',
        group: t.command.groupActions,
        label: t.command.toggleTheme,
        icon: theme === 'dark' ? Sun : Moon,
        onSelect: () => toggleTheme(),
      },
      {
        id: 'act-locale',
        group: t.command.groupActions,
        label: t.command.toggleLocale,
        icon: Languages,
        onSelect: () => toggleLocale(),
      },
    ]
  }, [
    t,
    theme,
    authRequired,
    isAdmin,
    can,
    navigate,
    qc,
    showToast,
    setUpdateModalOpen,
    togglePageTabs,
    toggleTheme,
    toggleLocale,
  ])

  return (
    <AppCommandPalette
      open={commandOpen}
      onOpenChange={setCommandOpen}
      items={commands}
      title={t.command.title}
      placeholder={t.command.placeholder}
      emptyText={t.command.empty}
    />
  )
}
