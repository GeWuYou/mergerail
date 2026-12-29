import { cn, formatNumber as gkitFormatNumber } from '@gewuyou/gkit-ui'
import {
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

export { cn, formatDuration, formatElapsedSince, formatPercent }

export function shortSha(sha?: string | null): string {
  if (!sha) return '—'
  return sha.slice(0, 7)
}

export function formatDateTime(input?: string | number | Date | null, locale: Locale = 'en'): string {
  return gkitFormatDateTime(input, { locale })
}

export function formatDateOnly(input?: string | number | Date | null, locale: Locale = 'en'): string {
  return gkitFormatDateOnly(input, { locale })
}

export function formatTimeOnly(input?: string | number | Date | null, locale: Locale = 'en'): string {
  return gkitFormatTimeOnly(input, { locale })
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
