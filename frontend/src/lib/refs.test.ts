import { describe, expect, it } from 'vitest'
import { formatCandidateRef, formatShortCandidateRef } from './refs'

describe('candidate ref formatting', () => {
  it('preserves canonical full reference in formatCandidateRef', () => {
    expect(formatCandidateRef('01a2c107-d00d-705c-b4a7-085caa4c75bf')).toBe('B-01a2c107-d00d-705c-b4a7-085caa4c75bf')
    expect(formatCandidateRef('11')).toBe('B-11')
  })

  it('abbreviates long UUIDv7 IDs in formatShortCandidateRef while keeping short IDs verbatim', () => {
    expect(formatShortCandidateRef('01a2c107-d00d-705c-b4a7-085caa4c75bf')).toBe('B-01a2c107…75bf')
    expect(formatShortCandidateRef('11')).toBe('B-11')
    expect(formatShortCandidateRef('batch-t0')).toBe('B-batch-t0')
  })
})
