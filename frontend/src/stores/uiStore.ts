import { create } from 'zustand'
import { createAppearanceController, createToastChannel, type ToastKind } from '@gewuyou/gkit-ui'
import type { DisplayTimezonePreference } from '@gewuyou/gkit-ui/format'
import type { RealtimeConnectionStatus } from '@gewuyou/gkit-ui/realtime'
import type { ResolvedTheme, ThemePreference } from '@gewuyou/gkit-ui/theme'
import { isLocaleLoaded, loadLocaleMessages, type Locale } from '@/locales'

export type Theme = ThemePreference
export type AccentPreset = 'cobalt' | 'sakura' | 'astral' | 'emerald'
export type RealtimeTopic =
  'overview' | 'queues' | 'events' | 'audit' | 'analytics' | 'repos' | 'policies' | 'settings' | 'access' | 'update'

const VALID_ACCENTS: readonly AccentPreset[] = ['cobalt', 'sakura', 'astral', 'emerald']
const LOCALE_ORDER: readonly Locale[] = ['zh-CN', 'en']

export const toastChannel = createToastChannel()

export interface UIState {
  theme: Theme
  resolvedTheme: ResolvedTheme
  accent: AccentPreset
  locale: Locale
  displayTimezone: DisplayTimezonePreference
  sidebarCollapsed: boolean
  pageTabsEnabled: boolean
  updateModalOpen: boolean
  commandOpen: boolean
  shortcutsOpen: boolean
  notificationsOpen: boolean
  notificationsLastReadAt: string | null
  notificationsReadIds: string[]
  realtimeStatus: RealtimeConnectionStatus
  realtimePaused: boolean
  bufferedTopics: RealtimeTopic[]
  setTheme: (theme: Theme) => void
  toggleTheme: () => void
  setAccent: (accent: AccentPreset) => void
  setLocale: (locale: Locale) => void
  toggleLocale: () => void
  setDisplayTimezone: (timezone: DisplayTimezonePreference) => void
  setSidebarCollapsed: (collapsed: boolean) => void
  toggleSidebar: () => void
  setPageTabsEnabled: (enabled: boolean) => void
  togglePageTabs: () => void
  setUpdateModalOpen: (open: boolean) => void
  setCommandOpen: (open: boolean) => void
  setShortcutsOpen: (open: boolean) => void
  setNotificationsOpen: (open: boolean) => void
  markNotificationsRead: (iso?: string) => void
  markNotificationItemRead: (id: string) => void
  setRealtimeStatus: (status: RealtimeConnectionStatus) => void
  setRealtimePaused: (paused: boolean) => void
  setBufferedTopics: (topics: readonly RealtimeTopic[]) => void
  consumeBufferedTopics: () => RealtimeTopic[]
  showToast: (kind: ToastKind, text: string) => void
}

function safeStorageGet(key: string): string | null {
  try {
    return typeof window !== 'undefined' ? window.localStorage.getItem(key) : null
  } catch {
    return null
  }
}

function safeStorageSet(key: string, value: string): void {
  try {
    if (typeof window !== 'undefined') window.localStorage.setItem(key, value)
  } catch {
    // Ignore storage quota or private-mode failures.
  }
}

function normalizeLocale(raw: string): Locale {
  return raw === 'zh-CN' ? 'zh-CN' : 'en'
}

function initialNotificationReadIds(): string[] {
  const raw = safeStorageGet('mq_notifications_read_ids')
  if (!raw) return []
  try {
    const parsed: unknown = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      return parsed.filter((v): v is string => typeof v === 'string').slice(-100)
    }
  } catch {
    // Ignore malformed localStorage value.
  }
  return []
}

export function isNotificationEventRead(
  ev: { id: string; created_at: string },
  cutoffMs: number,
  readIdSet: ReadonlySet<string>,
): boolean {
  if (readIdSet.has(ev.id)) return true
  if (cutoffMs > 0) {
    const evMs = Date.parse(ev.created_at)
    if (!Number.isNaN(evMs) && evMs <= cutoffMs) return true
  }
  return false
}

const appearanceController = createAppearanceController<AccentPreset>({
  storagePrefix: 'mq',
  defaultTheme: 'light',
  defaultAccent: 'cobalt',
  validAccents: VALID_ACCENTS,
  defaultPageTabsEnabled: true,
  defaultSidebarCollapsed: false,
  defaultLocale: 'en',
  defaultDisplayTimezone: 'auto',
  faviconHref: (resolved, accent) => `/favicons/${resolved}-${accent}.svg`,
  faviconLinkId: 'app-favicon',
})

const initSnap = appearanceController.getSnapshot()

export const useUIStore = create<UIState>((set, get) => ({
  theme: initSnap.theme,
  resolvedTheme: initSnap.resolvedTheme,
  accent: initSnap.accent,
  locale: normalizeLocale(initSnap.locale),
  displayTimezone: initSnap.displayTimezone,
  sidebarCollapsed: initSnap.sidebarCollapsed,
  pageTabsEnabled: initSnap.pageTabsEnabled,
  updateModalOpen: false,
  commandOpen: false,
  shortcutsOpen: false,
  notificationsOpen: false,
  notificationsLastReadAt: safeStorageGet('mq_notifications_read_at'),
  notificationsReadIds: initialNotificationReadIds(),
  realtimeStatus: 'idle',
  realtimePaused: false,
  bufferedTopics: [],
  setTheme: (theme) => {
    appearanceController.setTheme(theme)
    const snap = appearanceController.getSnapshot()
    set({ theme: snap.theme, resolvedTheme: snap.resolvedTheme })
  },
  toggleTheme: () => {
    appearanceController.toggleTheme()
    const snap = appearanceController.getSnapshot()
    set({ theme: snap.theme, resolvedTheme: snap.resolvedTheme })
  },
  setAccent: (accent) => {
    appearanceController.setAccent(accent)
    const snap = appearanceController.getSnapshot()
    set({ accent: snap.accent, resolvedTheme: snap.resolvedTheme })
  },
  setLocale: (locale) => {
    appearanceController.setLocale(locale)
    if (typeof document !== 'undefined') document.documentElement.lang = locale
    if (isLocaleLoaded(locale)) {
      set({ locale })
      return
    }
    void loadLocaleMessages(locale).then(() => {
      if (normalizeLocale(appearanceController.getSnapshot().locale) === locale) {
        set({ locale })
      }
    })
  },
  toggleLocale: () => {
    const idx = LOCALE_ORDER.indexOf(get().locale)
    const next = LOCALE_ORDER[(idx + 1) % LOCALE_ORDER.length]
    get().setLocale(next)
  },
  setDisplayTimezone: (timezone) => {
    if (appearanceController.setDisplayTimezone(timezone)) {
      set({ displayTimezone: appearanceController.getSnapshot().displayTimezone })
    }
  },
  setSidebarCollapsed: (collapsed) => {
    appearanceController.setSidebarCollapsed(collapsed)
    set({ sidebarCollapsed: appearanceController.getSnapshot().sidebarCollapsed })
  },
  toggleSidebar: () => {
    appearanceController.toggleSidebar()
    set({ sidebarCollapsed: appearanceController.getSnapshot().sidebarCollapsed })
  },
  setPageTabsEnabled: (enabled) => {
    appearanceController.setPageTabsEnabled(enabled)
    set({ pageTabsEnabled: appearanceController.getSnapshot().pageTabsEnabled })
  },
  togglePageTabs: () => {
    appearanceController.togglePageTabs()
    set({ pageTabsEnabled: appearanceController.getSnapshot().pageTabsEnabled })
  },
  setUpdateModalOpen: (open) => set({ updateModalOpen: open }),
  setCommandOpen: (open) => set({ commandOpen: open }),
  setShortcutsOpen: (open) => set({ shortcutsOpen: open }),
  setNotificationsOpen: (open) => set({ notificationsOpen: open }),
  markNotificationsRead: (iso) => {
    const stamp = iso ?? new Date().toISOString()
    safeStorageSet('mq_notifications_read_at', stamp)
    safeStorageSet('mq_notifications_read_ids', '[]')
    set({ notificationsLastReadAt: stamp, notificationsReadIds: [] })
  },
  markNotificationItemRead: (id) => {
    const current = get().notificationsReadIds
    if (current.includes(id)) return
    const next = [...current, id].slice(-100)
    safeStorageSet('mq_notifications_read_ids', JSON.stringify(next))
    set({ notificationsReadIds: next })
  },
  setRealtimeStatus: (realtimeStatus) => set({ realtimeStatus }),
  setRealtimePaused: (realtimePaused) => set({ realtimePaused }),
  setBufferedTopics: (topics) => set({ bufferedTopics: [...new Set(topics)] }),
  consumeBufferedTopics: () => {
    const current = get().bufferedTopics
    if (current.length > 0) set({ bufferedTopics: [] })
    return current
  },
  showToast: (kind, text) => {
    toastChannel.toast(kind, text)
  },
}))

appearanceController.subscribe(() => {
  const snap = appearanceController.getSnapshot()
  const nextLocale = normalizeLocale(snap.locale)
  const patch: Partial<UIState> = {
    theme: snap.theme,
    resolvedTheme: snap.resolvedTheme,
    accent: snap.accent,
    displayTimezone: snap.displayTimezone,
    sidebarCollapsed: snap.sidebarCollapsed,
    pageTabsEnabled: snap.pageTabsEnabled,
  }
  if (isLocaleLoaded(nextLocale)) {
    patch.locale = nextLocale
  }
  useUIStore.setState(patch)
})
