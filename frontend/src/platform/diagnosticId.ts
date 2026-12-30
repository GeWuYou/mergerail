import { extractRequestId, isDiagnosticId as gkitIsDiagnosticId } from '@gewuyou/gkit-ui/platform'
import { BUSINESS_ID_SOURCE } from './businessId'

export { extractRequestId }

/**
 * Canonical lowercase UUIDv7 diagnostic / request identifier validation and extraction.
 * Delegates to `@gewuyou/gkit-ui/platform` to match RFC 9562 UUIDv7 values emitted by
 * the Go backend (`backend/internal/diagnostics`).
 */
export const DIAGNOSTIC_ID_PATTERN = new RegExp(`^${BUSINESS_ID_SOURCE}$`)

export function isDiagnosticId(value: unknown): value is string {
  return typeof value === 'string' && gkitIsDiagnosticId(value)
}
