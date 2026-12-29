import { createLocaleRegistry } from '@gewuyou/gkit-ui/platform'
import type { en as enMessages } from './en'
import type { zhCN as zhCNMessages } from './zh-CN'

export type Locale = 'zh-CN' | 'en'
export type LocaleMessages = typeof enMessages | typeof zhCNMessages

const loadedCache: Partial<Record<Locale, LocaleMessages>> = {}

const localeRegistry = createLocaleRegistry<Locale, LocaleMessages>({
  supportedLocales: ['zh-CN', 'en'],
  defaultLocale: 'en',
  storageKey: 'mq_locale',
  syncDocumentLang: false,
  loaders: {
    en: async () => (await import('./en')).en,
    'zh-CN': async () => (await import('./zh-CN')).zhCN,
  },
})

export function registerLocaleMessages(locale: Locale, messages: LocaleMessages): void {
  loadedCache[locale] = messages
}

export function isLocaleLoaded(locale: Locale): boolean {
  return Boolean(loadedCache[locale] ?? localeRegistry.getMessages(locale))
}

export async function loadLocaleMessages(locale: Locale): Promise<LocaleMessages> {
  const existing = loadedCache[locale] ?? localeRegistry.getMessages(locale)
  if (existing) {
    loadedCache[locale] = existing
    return existing
  }
  const messages = await localeRegistry.loadLocale(locale)
  loadedCache[locale] = messages
  return messages
}

export function getMessages(locale: Locale): LocaleMessages {
  const msgs =
    loadedCache[locale] ??
    localeRegistry.getMessages(locale) ??
    loadedCache['zh-CN'] ??
    localeRegistry.getMessages('zh-CN') ??
    loadedCache.en ??
    localeRegistry.getMessages('en')
  if (!msgs) {
    throw new Error(`Locale "${locale}" has not been loaded yet`)
  }
  return msgs
}
