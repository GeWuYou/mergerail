import type { QueueItem, RepoQueueView } from '@/api/client'
import { getActiveBatches, isRepoQueueActive } from './RepoQueueCard'

export type QueueStatusFilter = 'all' | 'active' | 'paused'

export const BUILT_IN_QUEUE_VIEWS = ['all', 'active', 'held', 'blocked_deps', 'urgent'] as const
export type BuiltInQueueViewId = (typeof BUILT_IN_QUEUE_VIEWS)[number]

export interface CustomQueueSavedView {
  id: string
  name: string
  baseView: BuiltInQueueViewId
  statusFilter: QueueStatusFilter
  repoQuery: string
}

export const QUEUE_SAVED_VIEWS_STORAGE_KEY = 'mergerail.queue-saved-views.v1'

export function isItemLevelQueueView(viewId: BuiltInQueueViewId): boolean {
  return viewId === 'held' || viewId === 'blocked_deps' || viewId === 'urgent'
}

export function isBuiltInQueueView(value: string | null): value is BuiltInQueueViewId {
  return value !== null && (BUILT_IN_QUEUE_VIEWS as readonly string[]).includes(value)
}

export function loadCustomQueueViews(): CustomQueueSavedView[] {
  if (typeof window === 'undefined') return []
  try {
    const raw = window.localStorage.getItem(QUEUE_SAVED_VIEWS_STORAGE_KEY)
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const out: CustomQueueSavedView[] = []
    for (const entry of parsed) {
      if (!entry || typeof entry !== 'object') continue
      const rec = entry as Record<string, unknown>
      if (typeof rec.id !== 'string' || typeof rec.name !== 'string') continue
      const name = rec.name.trim()
      if (!name) continue
      const baseView: BuiltInQueueViewId =
        typeof rec.baseView === 'string' && isBuiltInQueueView(rec.baseView) ? rec.baseView : 'all'
      const statusFilter: QueueStatusFilter =
        rec.statusFilter === 'active' || rec.statusFilter === 'paused' ? rec.statusFilter : 'all'
      const repoQuery = typeof rec.repoQuery === 'string' ? rec.repoQuery : ''
      out.push({ id: rec.id, name, baseView, statusFilter, repoQuery })
    }
    return out
  } catch {
    return []
  }
}

export function saveCustomQueueViews(views: readonly CustomQueueSavedView[]): void {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(QUEUE_SAVED_VIEWS_STORAGE_KEY, JSON.stringify(views))
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}

export function buildCustomViewSlug(name: string, existingIds: ReadonlySet<string>): string {
  const baseSlug =
    name
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9\u4e00-\u9fff]+/g, '-')
      .replace(/^-+|-+$/g, '') || 'view'
  const prefix = `custom:${baseSlug}`
  if (!existingIds.has(prefix)) return prefix
  let suffix = 2
  while (existingIds.has(`${prefix}-${suffix}`)) {
    suffix += 1
  }
  return `${prefix}-${suffix}`
}

function isItemBlockedByDeps(item: QueueItem): boolean {
  return item.state === 'WAITING_DEP' || (item.depends_on?.length ?? 0) > 0
}

function isItemUrgent(item: QueueItem): boolean {
  return item.priority_weight <= 10 || /urgent/i.test(item.priority_label ?? '')
}

function filterRepoByItemPredicate(
  queues: readonly RepoQueueView[],
  predicate: (item: QueueItem) => boolean,
): RepoQueueView[] {
  const out: RepoQueueView[] = []
  for (const q of queues) {
    const matchedHead = q.active_head && predicate(q.active_head) ? q.active_head : undefined
    const matchedItems = q.items.filter(predicate)
    if (matchedHead || matchedItems.length > 0) {
      out.push({
        ...q,
        active_head: matchedHead,
        active_batch: undefined,
        active_batches: [],
        items: matchedItems,
      })
    }
  }
  return out
}

export function filterQueuesBySavedView(queues: readonly RepoQueueView[], viewId: BuiltInQueueViewId): RepoQueueView[] {
  switch (viewId) {
    case 'all':
      return [...queues]
    case 'active':
      return queues.filter(isRepoQueueActive)
    case 'held':
      return filterRepoByItemPredicate(queues, (item) => Boolean(item.held))
    case 'blocked_deps':
      return filterRepoByItemPredicate(queues, isItemBlockedByDeps)
    case 'urgent':
      return filterRepoByItemPredicate(queues, isItemUrgent)
  }
}

export function countBuiltInViewMatches(queues: readonly RepoQueueView[]): Record<BuiltInQueueViewId, number> {
  let active = 0
  let held = 0
  let blockedDeps = 0
  let urgent = 0
  for (const q of queues) {
    const allItems = [...(q.active_head ? [q.active_head] : []), ...q.items]
    if (isRepoQueueActive(q) || getActiveBatches(q).length > 0) active += 1
    for (const item of allItems) {
      if (item.held) held += 1
      if (isItemBlockedByDeps(item)) blockedDeps += 1
      if (isItemUrgent(item)) urgent += 1
    }
  }
  return {
    all: queues.length,
    active,
    held,
    blocked_deps: blockedDeps,
    urgent,
  }
}
