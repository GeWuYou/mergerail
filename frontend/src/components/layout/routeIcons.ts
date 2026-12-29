import type { ComponentType } from 'react'
import {
  FolderGit2,
  GitMerge,
  KeyRound,
  LayoutDashboard,
  ScrollText,
  Settings,
  ShieldCheck,
  Sliders,
} from 'lucide-react'
import { CONSOLE_ROUTES, type ConsoleRouteId, type ConsoleRouteMeta } from '@/app/routeManifest'

export const CONSOLE_ROUTE_ICONS: Record<ConsoleRouteId, ComponentType<{ className?: string }>> = {
  dashboard: LayoutDashboard,
  queues: GitMerge,
  repos: FolderGit2,
  policies: Sliders,
  events: ScrollText,
  access: KeyRound,
  audit: ShieldCheck,
  settings: Settings,
}

export const MOBILE_PRIMARY_ROUTE_IDS: readonly ConsoleRouteId[] = ['dashboard', 'queues', 'repos', 'policies']

export function matchConsoleRoute(pathname: string): ConsoleRouteMeta | null {
  if (pathname.startsWith('/auth/cli') || pathname.startsWith('/cli/authorize')) {
    return null
  }
  for (const route of CONSOLE_ROUTES) {
    if (route.exact ? pathname === route.path : pathname === route.path || pathname.startsWith(`${route.path}/`)) {
      return route
    }
  }
  return null
}
