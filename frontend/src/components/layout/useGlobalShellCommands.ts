import { useMemo } from 'react'
import { useCommandBindings, type CommandDefinition, type ShortcutBinding } from '@gewuyou/gkit-ui'
import type { getMessages } from '@/locales'

export function useGlobalShellCommands({
  isAdmin,
  t,
  navigateGuarded,
  setCommandOpen,
  setShortcutsOpen,
}: {
  isAdmin: boolean
  t: ReturnType<typeof getMessages>
  navigateGuarded: (to: string) => void
  setCommandOpen: (open: boolean) => void
  setShortcutsOpen: (open: boolean) => void
}) {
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
}
