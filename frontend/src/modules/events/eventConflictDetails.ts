import type { AuditEvent } from '@/api/client'

export interface EventConflictDetails {
  batchRef?: string
  baseBranch?: string
  conflictFiles: string[]
  rawReason?: string
  fromStructuredJson: boolean
}

interface RawMergeConflictPayload {
  schema?: unknown
  type?: unknown
  batch_ref?: unknown
  base_branch?: unknown
  conflict_files?: unknown
  raw_reason?: unknown
}

const SAFE_GIT_BRANCH_RE = /^[A-Za-z0-9._/-]+$/

function cleanConflictPath(raw: string): string {
  const trimmed = raw
    .trim()
    .replace(/^["'`]+|["'`]+$/g, '')
    .trim()
  return trimmed.replace(/\.+$/, '').trim()
}

function extractPrefixedConflictPath(rest: string): string {
  if (rest.startsWith('Merge conflict in ')) {
    return cleanConflictPath(rest.slice('Merge conflict in '.length))
  }
  if (rest.startsWith('Cannot merge binary files: ')) {
    let p = rest.slice('Cannot merge binary files: '.length)
    const paren = p.indexOf(' (')
    if (paren >= 0) p = p.slice(0, paren)
    return cleanConflictPath(p)
  }
  if (rest.startsWith('directory in the way of ')) {
    let p = rest.slice('directory in the way of '.length)
    const fromIdx = p.indexOf(' from ')
    if (fromIdx >= 0) p = p.slice(0, fromIdx)
    return cleanConflictPath(p)
  }
  if (rest.startsWith('There is a directory with name ')) {
    let p = rest.slice('There is a directory with name '.length)
    const inIdx = p.indexOf(' in ')
    if (inIdx >= 0) p = p.slice(0, inIdx)
    return cleanConflictPath(p)
  }
  if (rest.startsWith('Rename ')) {
    const p = rest.slice('Rename '.length)
    const arrow = p.indexOf('->')
    if (arrow >= 0) return cleanConflictPath(p.slice(0, arrow))
  }
  return ''
}

function extractMarkerConflictPath(rest: string): string {
  let earliest = -1
  for (const marker of [' deleted in ', ' renamed to ', ' added in ']) {
    const pos = rest.indexOf(marker)
    if (pos > 0 && (earliest < 0 || pos < earliest)) {
      earliest = pos
    }
  }
  return earliest > 0 ? cleanConflictPath(rest.slice(0, earliest)) : ''
}

function parseConflictSegmentPath(segment: string): string {
  const idx = segment.indexOf(':')
  if (idx < 0) return ''
  const rest = segment.slice(idx + 1).trim()
  if (!rest) return ''
  return extractPrefixedConflictPath(rest) || extractMarkerConflictPath(rest)
}

function deduplicatePaths(paths: readonly string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of paths) {
    const p = raw.trim()
    if (!p || seen.has(p)) continue
    seen.add(p)
    out.push(p)
  }
  return out
}

function extractConflictFilesFromText(text: string): string[] {
  if (!text.includes('CONFLICT')) return []
  const extracted: string[] = []
  const chunks = text.split(/[\r\n;]+/)
  for (const rawChunk of chunks) {
    const idx = rawChunk.indexOf('CONFLICT')
    if (idx < 0) continue
    const segment = rawChunk.slice(idx).trim()
    const path = parseConflictSegmentPath(segment)
    if (path) extracted.push(path)
  }
  return deduplicatePaths(extracted)
}

function parseStructuredDetailsJson(rawJson: string): EventConflictDetails | null {
  let parsed: RawMergeConflictPayload
  try {
    parsed = JSON.parse(rawJson) as RawMergeConflictPayload
  } catch {
    return null
  }
  if (!parsed || typeof parsed !== 'object' || parsed.type !== 'merge_conflict') {
    return null
  }
  const files = Array.isArray(parsed.conflict_files)
    ? deduplicatePaths(parsed.conflict_files.filter((item): item is string => typeof item === 'string'))
    : []
  const batchRef = typeof parsed.batch_ref === 'string' && parsed.batch_ref.trim() ? parsed.batch_ref.trim() : undefined
  const baseBranch =
    typeof parsed.base_branch === 'string' && parsed.base_branch.trim() ? parsed.base_branch.trim() : undefined
  const rawReason =
    typeof parsed.raw_reason === 'string' && parsed.raw_reason.trim() ? parsed.raw_reason.trim() : undefined

  return {
    batchRef,
    baseBranch,
    conflictFiles: files,
    rawReason,
    fromStructuredJson: true,
  }
}

export function extractEventConflictDetails(ev: AuditEvent): EventConflictDetails | null {
  if (ev.details_json && ev.details_json.trim()) {
    const structured = parseStructuredDetailsJson(ev.details_json)
    if (structured) return structured
  }

  const rawText = [ev.message, ev.message_params?.reason].filter(Boolean).join('\n').trim()
  if (!rawText) return null

  const conflictFiles = extractConflictFilesFromText(rawText)
  const batchMatch = rawText.match(/\b(?:during|for)\s+([A-Z]-[0-9A-Za-z-]+)\b/i)
  const backtickBaseMatch = rawText.match(/\bagainst\s+`([^`]+)`/i)
  const plainBaseMatch = rawText.match(/\bagainst\s+([A-Za-z0-9._/-]+)(?=[:.,\s)]|$)/i)

  const batchRef = batchMatch?.[1] ?? ev.message_params?.ref?.trim() ?? undefined
  const baseBranch = backtickBaseMatch?.[1]?.trim() ?? plainBaseMatch?.[1]?.trim() ?? ev.message_params?.base?.trim()

  const isLegacyConflict =
    conflictFiles.length > 0 ||
    ev.message_key === 'event_msg.ejected_merge_conflict' ||
    ev.message_key === 'event_msg.ejected_merge_conflict_generic' ||
    ev.message_key === 'event_msg.batch_conflict_ejected' ||
    /\b(?:merge|git)\s+conflict\b/i.test(rawText)

  if (!isLegacyConflict) return null

  return {
    batchRef,
    baseBranch: baseBranch || undefined,
    conflictFiles,
    rawReason: ev.message.trim() || rawText,
    fromStructuredJson: false,
  }
}

export function buildLocalRebaseCommand(baseBranch: string): string {
  const cleaned = baseBranch.trim().replace(/^['"`]+|['"`]+$/g, '')
  const isSafe =
    cleaned.length > 0 &&
    SAFE_GIT_BRANCH_RE.test(cleaned) &&
    !cleaned.includes('..') &&
    !cleaned.startsWith('-') &&
    !cleaned.startsWith('/') &&
    !cleaned.endsWith('/')
  const safeBranch = isSafe ? cleaned : 'main'
  return `git fetch origin && git rebase origin/${safeBranch}`
}

export function hasExpandableEventDetails(
  ev: AuditEvent,
  resolvedMessage: string,
  conflictDetails?: EventConflictDetails | null,
): boolean {
  const details = conflictDetails === undefined ? extractEventConflictDetails(ev) : conflictDetails
  if (details && details.conflictFiles.length > 0) return true
  if (ev.details_json && ev.details_json.trim().length > 0) return true
  if (details?.rawReason && details.rawReason.trim() !== resolvedMessage.trim()) return true
  if (resolvedMessage.length > 90 || resolvedMessage.includes('\n')) return true
  return false
}

export function formatCompactEventSummary(
  ev: AuditEvent,
  resolvedMessage: string,
  conflictDetails: EventConflictDetails | null,
  labels: {
    legacyConflictSummary: string
    legacyConflictSummaryNoBase: string
  },
): string {
  if (
    (!ev.message_key || ev.message_key === 'queue_err.raw_detail') &&
    conflictDetails &&
    conflictDetails.conflictFiles.length > 0
  ) {
    const count = String(conflictDetails.conflictFiles.length)
    if (conflictDetails.baseBranch) {
      return labels.legacyConflictSummary.replace('{base}', conflictDetails.baseBranch).replace('{count}', count)
    }
    return labels.legacyConflictSummaryNoBase.replace('{count}', count)
  }
  return resolvedMessage
}
