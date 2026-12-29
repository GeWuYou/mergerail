const REF_PREFIX_CANDIDATE = 'B'
const SHORT_REF_THRESHOLD = 14

export function formatCandidateRef(id: string, prefix = REF_PREFIX_CANDIDATE): string {
  return `${prefix}-${id}`
}

/**
 * Formats long UUIDv7 candidate/batch identifiers into a compact, collision-resistant display ref
 * (`B-01a2c107…75bf`) while preserving short sequential/symbolic IDs (`B-11`, `B-batch-t1`) verbatim.
 */
export function formatShortCandidateRef(id: string, prefix = REF_PREFIX_CANDIDATE): string {
  const trimmed = id.trim()
  if (trimmed.length > SHORT_REF_THRESHOLD) {
    return `${prefix}-${trimmed.slice(0, 8)}…${trimmed.slice(-4)}`
  }
  return `${prefix}-${trimmed}`
}
