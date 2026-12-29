import type { QueueItem, RepoQueueView } from '@/api/client'
import { getActiveBatches, isRepoQueueActive } from './RepoQueueCard'

export type QueueStatusFilter = 'all' | 'active' | 'paused'

export const BUILT_IN_QUEUE_VIEWS = ['all', 'mine', 'active', 'held', 'blocked_deps', 'urgent'] as const
export type BuiltInQueueViewId = (typeof BUILT_IN_QUEUE_VIEWS)[number]

export interface QueueSavedViewFilters {
  baseView: BuiltInQueueViewId
  statusFilter: QueueStatusFilter
  repoQuery: string
}

export const QUEUE_SAVED_VIEWS_STORAGE_KEY = 'mergerail.queue-saved-views.v2'

export function isItemLevelQueueView(viewId: BuiltInQueueViewId): boolean {
  return viewId === 'mine' || viewId === 'held' || viewId === 'blocked_deps' || viewId === 'urgent'
}

export function isBuiltInQueueView(value: string | null): value is BuiltInQueueViewId {
  return value !== null && (BUILT_IN_QUEUE_VIEWS as readonly string[]).includes(value)
}

export function parseQueueSavedViewFilters(raw: unknown): QueueSavedViewFilters | null {
  if (!raw || typeof raw !== 'object') return null
  const rec = raw as Record<string, unknown>
  const baseView: BuiltInQueueViewId =
    typeof rec.baseView === 'string' && isBuiltInQueueView(rec.baseView) ? rec.baseView : 'all'
  const statusFilter: QueueStatusFilter =
    rec.statusFilter === 'active' || rec.statusFilter === 'paused' ? rec.statusFilter : 'all'
  const repoQuery = typeof rec.repoQuery === 'string' ? rec.repoQuery : ''
  return { baseView, statusFilter, repoQuery }
}

function isItemAuthoredBy(item: QueueItem, username?: string | null): boolean {
  const user = username?.trim().toLowerCase()
  const author = item.author?.trim().toLowerCase()
  return Boolean(user && author && user === author)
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

export function filterQueuesBySearch(queues: readonly RepoQueueView[], rawQuery: string): RepoQueueView[] {
  const q = rawQuery.trim().toLowerCase()
  if (!q) return [...queues]
  const numQuery = q.startsWith('#') ? q.slice(1) : q
  const out: RepoQueueView[] = []
  for (const repo of queues) {
    const repoMatches =
      repo.repo_full_name.toLowerCase().includes(q) || (repo.pool_name || '').toLowerCase().includes(q)
    if (repoMatches) {
      out.push(repo)
      continue
    }
    const itemMatches = (item: QueueItem): boolean => {
      const prStr = String(item.pr_number)
      return (
        (numQuery.length > 0 && prStr === numQuery) ||
        `#${prStr}`.includes(q) ||
        item.title.toLowerCase().includes(q) ||
        (item.author || '').toLowerCase().includes(q) ||
        item.head_branch.toLowerCase().includes(q) ||
        item.base_branch.toLowerCase().includes(q)
      )
    }
    const matchedHead = repo.active_head && itemMatches(repo.active_head) ? repo.active_head : undefined
    const matchedItems = repo.items.filter(itemMatches)
    const matchedBatches = getActiveBatches(repo).filter(
      (b) =>
        b.batch_branch.toLowerCase().includes(q) ||
        b.member_prs.some((pr) => String(pr) === numQuery || `#${pr}`.includes(q)),
    )
    if (matchedHead || matchedItems.length > 0 || matchedBatches.length > 0) {
      out.push({
        ...repo,
        active_head: matchedHead,
        active_batch: matchedBatches[0],
        active_batches: matchedBatches,
        items: matchedItems,
      })
    }
  }
  return out
}

export function filterQueuesBySavedView(
  queues: readonly RepoQueueView[],
  viewId: BuiltInQueueViewId,
  currentUsername?: string | null,
): RepoQueueView[] {
  switch (viewId) {
    case 'all':
      return [...queues]
    case 'mine':
      return filterRepoByItemPredicate(queues, (item) => isItemAuthoredBy(item, currentUsername))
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

export function countBuiltInViewMatches(
  queues: readonly RepoQueueView[],
  currentUsername?: string | null,
): Record<BuiltInQueueViewId, number> {
  let mine = 0
  let active = 0
  let held = 0
  let blockedDeps = 0
  let urgent = 0
  for (const q of queues) {
    const allItems = [...(q.active_head ? [q.active_head] : []), ...q.items]
    if (isRepoQueueActive(q) || getActiveBatches(q).length > 0) active += 1
    for (const item of allItems) {
      if (isItemAuthoredBy(item, currentUsername)) mine += 1
      if (item.held) held += 1
      if (isItemBlockedByDeps(item)) blockedDeps += 1
      if (isItemUrgent(item)) urgent += 1
    }
  }
  return {
    all: queues.length,
    mine,
    active,
    held,
    blocked_deps: blockedDeps,
    urgent,
  }
}
