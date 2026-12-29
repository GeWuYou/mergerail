import { useCallback, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AppCommandPalette, useUnsavedChanges, type CommandPaletteItem } from '@gewuyou/gkit-ui'
import {
  ArrowUpCircle,
  FolderGit2,
  GitMerge,
  GitPullRequest,
  Keyboard,
  Languages,
  Moon,
  PanelTop,
  RefreshCw,
  Sun,
} from 'lucide-react'
import { api } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { CONSOLE_ROUTES } from '@/app/routeManifest'
import { useAuthCapabilities } from '@/lib/useAuthCapabilities'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { CONSOLE_ROUTE_ICONS } from './routeIcons'

export function CommandPalette() {
  const {
    locale,
    resolvedTheme,
    commandOpen,
    setCommandOpen,
    toggleTheme,
    toggleLocale,
    togglePageTabs,
    setUpdateModalOpen,
    setShortcutsOpen,
    showToast,
  } = useUIStore()
  const t = getMessages(locale)
  const location = useLocation()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { hasUnsavedChanges, confirmNavigation } = useUnsavedChanges()
  const { authRequired, isAdmin, can } = useAuthCapabilities()
  const canReadQueues = can('queues.read')
  const canReadRepos = can('repos.read')

  const navigateGuarded = useCallback(
    (to: string) => {
      if (to === `${location.pathname}${location.search}`) return
      if (!hasUnsavedChanges) {
        navigate(to)
        return
      }
      void confirmNavigation().then((ok) => {
        if (ok) navigate(to)
      })
    },
    [confirmNavigation, hasUnsavedChanges, location.pathname, location.search, navigate],
  )

  const { data: queuesData } = useQuery({
    queryKey: ['queues'],
    queryFn: api.listQueues,
    enabled: commandOpen && canReadQueues,
    staleTime: 10_000,
  })

  const { data: reposData } = useQuery({
    queryKey: ['repos'],
    queryFn: api.listRepos,
    enabled: commandOpen && canReadRepos,
    staleTime: 30_000,
  })

  const commands = useMemo<CommandPaletteItem[]>(() => {
    const navCommands: CommandPaletteItem[] = CONSOLE_ROUTES.filter(
      (route) => (!route.requiresAuth || authRequired) && (!route.requiresAdmin || isAdmin),
    ).map((route) => ({
      id: `nav-${route.id}`,
      group: t.command.groupNav,
      label: t.nav[route.navKey],
      icon: CONSOLE_ROUTE_ICONS[route.id],
      onSelect: () => navigateGuarded(route.path),
    }))

    const repoCommands: CommandPaletteItem[] = (reposData?.repos ?? []).slice(0, 20).map((repo) => ({
      id: `repo-${repo.full_name}`,
      group: t.nav.repos,
      label: repo.full_name,
      keywords: [repo.pool_name || '', repo.default_branch],
      icon: FolderGit2,
      onSelect: () => navigateGuarded(`/queues?repo=${encodeURIComponent(repo.full_name)}`),
    }))

    const queueAndPrCommands: CommandPaletteItem[] = []
    for (const q of queuesData?.queues ?? []) {
      const items = [...(q.active_head ? [q.active_head] : []), ...q.items]
      if (items.length > 0) {
        queueAndPrCommands.push({
          id: `queue-${q.repo_full_name}`,
          group: t.nav.queues,
          label: `${q.repo_full_name} (${items.length})`,
          keywords: [q.pool_name || ''],
          icon: GitMerge,
          onSelect: () => navigateGuarded(`/queues?repo=${encodeURIComponent(q.repo_full_name)}`),
        })
      }
      for (const item of items.slice(0, 8)) {
        queueAndPrCommands.push({
          id: `pr-${q.repo_full_name}-${item.pr_number}`,
          group: t.queues.tabLive,
          label: `${q.repo_full_name}#${item.pr_number} · ${item.title}`,
          keywords: [String(item.pr_number), item.author || '', item.head_branch],
          icon: GitPullRequest,
          onSelect: () => navigateGuarded(`/queues?repo=${encodeURIComponent(q.repo_full_name)}&pr=${item.pr_number}`),
        })
      }
    }

    return [
      ...navCommands,
      ...queueAndPrCommands,
      ...repoCommands,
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
        id: 'act-shortcuts',
        group: t.command.groupActions,
        label: t.shortcuts.openShortcuts,
        icon: Keyboard,
        onSelect: () => setShortcutsOpen(true),
      },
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
        icon: resolvedTheme === 'dark' ? Sun : Moon,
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
    resolvedTheme,
    authRequired,
    isAdmin,
    can,
    navigateGuarded,
    qc,
    queuesData?.queues,
    reposData?.repos,
    showToast,
    setShortcutsOpen,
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
