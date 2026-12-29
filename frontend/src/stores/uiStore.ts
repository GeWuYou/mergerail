import { create } from 'zustand'
import { createToastChannel, type ToastKind } from '@gewuyou/gkit-ui'
import type { RealtimeConnectionStatus } from '@gewuyou/gkit-ui/realtime'
import {
  applyAppearanceToElement,
  resolveThemePreference,
  type ResolvedTheme,
  type ThemePreference,
} from '@gewuyou/gkit-ui/theme'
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
  bufferRealtimeTopics: (topics: readonly RealtimeTopic[]) => void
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

function getSystemPrefersDark(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches
  } catch {
    return false
  }
}

function initialTheme(): Theme {
  const saved = safeStorageGet('mq_theme')
  if (saved === 'dark' || saved === 'light' || saved === 'system') return saved
  return 'light'
}

function initialAccent(): AccentPreset {
  const saved = safeStorageGet('mq_accent')
  if (saved && (VALID_ACCENTS as readonly string[]).includes(saved)) {
    return saved as AccentPreset
  }
  return 'cobalt'
}

function initialLocale(): Locale {
  const saved = safeStorageGet('mq_locale')
  if (saved === 'en' || saved === 'zh-CN') return saved
  if (typeof navigator !== 'undefined' && navigator.language.toLowerCase().startsWith('zh')) {
    return 'zh-CN'
  }
  return 'en'
}

function initialSidebarCollapsed(): boolean {
  return safeStorageGet('mq_sidebar_collapsed') === 'true'
}

function initialPageTabsEnabled(): boolean {
  return safeStorageGet('mq_page_tabs_enabled') !== 'false'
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

function syncDynamicFavicon(resolved: ResolvedTheme, accent: AccentPreset): void {
  if (typeof document === 'undefined' || !document.head) return
  try {
    const href = `/favicons/${resolved}-${accent}.svg`
    const allIcons = Array.from(
      document.head.querySelectorAll<HTMLLinkElement>('link[rel*="icon"]:not([rel="apple-touch-icon"])'),
    )
    let link =
      document.head.querySelector<HTMLLinkElement>('link#app-favicon') ??
      allIcons.find((el) => el.rel === 'icon') ??
      null
    for (const extra of allIcons) {
      if (extra !== link) extra.remove()
    }
    if (!link) {
      link = document.createElement('link')
      link.id = 'app-favicon'
      link.rel = 'icon'
      document.head.appendChild(link)
    }
    link.id = 'app-favicon'
    link.rel = 'icon'
    link.type = 'image/svg+xml'
    if (link.getAttribute('href') !== href) {
      link.setAttribute('href', href)
    }
  } catch {
    // Safely ignore in restricted DOM/SSR environments.
  }
}

function applyAppearance(theme: Theme, accent: AccentPreset): ResolvedTheme {
  const resolved = resolveThemePreference(theme, getSystemPrefersDark())
  if (typeof document !== 'undefined') {
    applyAppearanceToElement(document.documentElement, { theme: resolved, themePreference: theme, accent }, true)
    syncDynamicFavicon(resolved, accent)
  }
  return resolved
}

function applyLocale(locale: Locale) {
  if (typeof document === 'undefined') return
  document.documentElement.lang = locale
}

const initTheme = initialTheme()
const initAccent = initialAccent()
const initLocale = initialLocale()
const initResolvedTheme = applyAppearance(initTheme, initAccent)
applyLocale(initLocale)

export const useUIStore = create<UIState>((set, get) => ({
  theme: initTheme,
  resolvedTheme: initResolvedTheme,
  accent: initAccent,
  locale: initLocale,
  sidebarCollapsed: initialSidebarCollapsed(),
  pageTabsEnabled: initialPageTabsEnabled(),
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
    const resolvedTheme = applyAppearance(theme, get().accent)
    safeStorageSet('mq_theme', theme)
    set({ theme, resolvedTheme })
  },
  toggleTheme: () => {
    const next: Theme = get().resolvedTheme === 'dark' ? 'light' : 'dark'
    get().setTheme(next)
  },
  setAccent: (accent) => {
    const resolvedTheme = applyAppearance(get().theme, accent)
    safeStorageSet('mq_accent', accent)
    set({ accent, resolvedTheme })
  },
  setLocale: (locale) => {
    applyLocale(locale)
    safeStorageSet('mq_locale', locale)
    if (isLocaleLoaded(locale)) {
      set({ locale })
      return
    }
    void loadLocaleMessages(locale).then(() => {
      if (safeStorageGet('mq_locale') === locale) {
        set({ locale })
      }
    })
  },
  toggleLocale: () => {
    const idx = LOCALE_ORDER.indexOf(get().locale)
    const next = LOCALE_ORDER[(idx + 1) % LOCALE_ORDER.length]
    get().setLocale(next)
  },
  setSidebarCollapsed: (collapsed) => {
    safeStorageSet('mq_sidebar_collapsed', String(collapsed))
    set({ sidebarCollapsed: collapsed })
  },
  toggleSidebar: () => {
    get().setSidebarCollapsed(!get().sidebarCollapsed)
  },
  setPageTabsEnabled: (enabled) => {
    safeStorageSet('mq_page_tabs_enabled', String(enabled))
    set({ pageTabsEnabled: enabled })
  },
  togglePageTabs: () => {
    get().setPageTabsEnabled(!get().pageTabsEnabled)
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
  bufferRealtimeTopics: (topics) => {
    if (topics.length === 0) return
    set((state) => {
      const next = new Set(state.bufferedTopics)
      for (const t of topics) next.add(t)
      return { bufferedTopics: [...next] }
    })
  },
  consumeBufferedTopics: () => {
    const current = get().bufferedTopics
    if (current.length > 0) set({ bufferedTopics: [] })
    return current
  },
  showToast: (kind, text) => {
    toastChannel.toast(kind, text)
  },
}))

if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
  try {
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    mq.addEventListener?.('change', () => {
      const state = useUIStore.getState()
      if (state.theme === 'system') {
        const resolvedTheme = applyAppearance('system', state.accent)
        useUIStore.setState({ resolvedTheme })
      }
    })
  } catch {
    // Ignore in environments without matchMedia listener support.
  }
}
