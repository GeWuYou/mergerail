import { cn, formatNumber as gkitFormatNumber } from '@gewuyou/gkit-ui'
import {
  AUTO_TIMEZONE,
  formatBytes as gkitFormatBytes,
  formatDateOnly as gkitFormatDateOnly,
  formatDateTime as gkitFormatDateTime,
  formatDuration,
  formatElapsedSince,
  formatPercent,
  formatRelativeTime as gkitFormatRelativeTime,
  formatTimeOnly as gkitFormatTimeOnly,
} from '@gewuyou/gkit-ui/format'
import type { Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export { cn, formatDuration, formatElapsedSince, formatPercent }

function resolveDisplayTimeZone(override?: string): string | undefined {
  if (override) return override
  const pref = useUIStore.getState().displayTimezone
  return pref && pref !== AUTO_TIMEZONE ? pref : undefined
}

export function shortSha(sha?: string | null): string {
  if (!sha) return '—'
  return sha.slice(0, 7)
}

export function formatDateTime(
  input?: string | number | Date | null,
  locale: Locale = 'en',
  timeZone?: string,
): string {
  return gkitFormatDateTime(input, { locale, timeZone: resolveDisplayTimeZone(timeZone) })
}

export function formatDateOnly(
  input?: string | number | Date | null,
  locale: Locale = 'en',
  timeZone?: string,
): string {
  return gkitFormatDateOnly(input, { locale, timeZone: resolveDisplayTimeZone(timeZone) })
}

export function formatTimeOnly(
  input?: string | number | Date | null,
  locale: Locale = 'en',
  timeZone?: string,
): string {
  return gkitFormatTimeOnly(input, { locale, timeZone: resolveDisplayTimeZone(timeZone) })
}

export function formatRelativeTime(iso: string | null | undefined, locale: Locale): string {
  return gkitFormatRelativeTime(iso, locale)
}

export function formatNumber(n?: number | null, locale: Locale = 'en'): string {
  return gkitFormatNumber(n, locale)
}

export function formatBytes(bytes?: number | null, locale: Locale = 'en'): string {
  return gkitFormatBytes(bytes, locale)
}

/**
 * Splits a repository full name ("owner/repo" or nested GitLab "group/sub/project")
 * on the last "/" so subgroup paths remain intact inside owner.
 */
export function splitRepoPath(full: string): { owner: string; repo: string } | null {
  const trimmed = full.trim().replace(/^\/+|\/+$/g, '')
  if (!trimmed || /\s/.test(trimmed)) return null
  const idx = trimmed.lastIndexOf('/')
  if (idx <= 0 || idx >= trimmed.length - 1) return null
  const owner = trimmed.slice(0, idx).trim()
  const repo = trimmed.slice(idx + 1).trim()
  if (!owner || !repo) return null
  if (owner.split('/').some((segment) => segment.trim() === '')) return null
  return { owner, repo }
}
