import type { en as enMessages } from './en'
import type { zhCN as zhCNMessages } from './zh-CN'

export type Locale = 'zh-CN' | 'en'
export type LocaleMessages = typeof enMessages | typeof zhCNMessages

const loadedLocales: Partial<Record<Locale, LocaleMessages>> = {}

export function registerLocaleMessages(locale: Locale, messages: LocaleMessages): void {
  loadedLocales[locale] = messages
}

export function isLocaleLoaded(locale: Locale): boolean {
  return Boolean(loadedLocales[locale])
}

export async function loadLocaleMessages(locale: Locale): Promise<LocaleMessages> {
  const existing = loadedLocales[locale]
  if (existing) return existing
  const messages: LocaleMessages = locale === 'en' ? (await import('./en')).en : (await import('./zh-CN')).zhCN
  loadedLocales[locale] = messages
  return messages
}

export function getMessages(locale: Locale): LocaleMessages {
  const msgs = loadedLocales[locale] ?? loadedLocales['zh-CN'] ?? loadedLocales.en
  if (!msgs) {
    throw new Error(`Locale "${locale}" has not been loaded yet`)
  }
  return msgs
}
