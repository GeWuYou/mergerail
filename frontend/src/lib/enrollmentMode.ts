import type { EnrollmentMode } from '@/api/client'
import type { getMessages } from '@/locales'

type Messages = ReturnType<typeof getMessages>

export function enrollmentModeBadgeVariant(mode?: EnrollmentMode | string): 'info' | 'primary' | 'neutral' {
  if (mode === 'auto_ready') return 'info'
  if (mode === 'auto_merge') return 'primary'
  return 'neutral'
}

export function enrollmentModeLabel(mode: EnrollmentMode | string | undefined, t: Messages): string {
  if (mode === 'auto_ready') return t.dashboard.enrollmentAutoReady
  if (mode === 'auto_merge') return t.dashboard.enrollmentAutoMerge
  return t.dashboard.enrollmentLabel
}

export function enrollmentIdleHint(mode: EnrollmentMode | string | undefined, t: Messages): string {
  if (mode === 'auto_ready') return t.dashboard.idleHintAutoReady
  if (mode === 'auto_merge') return t.dashboard.idleHintAutoMerge
  return t.dashboard.idleHint
}
