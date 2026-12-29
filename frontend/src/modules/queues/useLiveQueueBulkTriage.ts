import { useCallback, useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { api, type RepoQueueView } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { reportSettledBulkResult, runSettledBulk } from '@/lib/bulkActions'
import { splitRepoPath } from '@/lib/utils'
import { getMessages, type Locale } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

export type BulkTriageAction = 'hold' | 'unhold' | 'promote' | 'eject'

export interface LiveQueueBulkTarget {
  key: string
  repoFullName: string
  prNumber: number
  title: string
  held?: boolean
}

export function buildWaitingItemSelectionKey(repoFullName: string, prNumber: number): string {
  return `${repoFullName}#${prNumber}`
}

export function useLiveQueueBulkTriage({
  queues,
  canOperate,
  locale,
  onRefresh,
}: {
  queues: readonly RepoQueueView[]
  canOperate: boolean
  locale: Locale
  onRefresh: () => void
}) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const [selectedKeys, setSelectedKeys] = useState<string[]>([])
  const [pendingAction, setPendingAction] = useState<BulkTriageAction | null>(null)

  const waitingByKey = useMemo(() => {
    const map = new Map<string, LiveQueueBulkTarget>()
    for (const q of queues) {
      for (const item of q.items) {
        const key = buildWaitingItemSelectionKey(q.repo_full_name, item.pr_number)
        map.set(key, {
          key,
          repoFullName: q.repo_full_name,
          prNumber: item.pr_number,
          title: item.title,
          held: item.held,
        })
      }
    }
    return map
  }, [queues])

  const selectedTargets = useMemo<LiveQueueBulkTarget[]>(() => {
    if (!canOperate) return []
    const out: LiveQueueBulkTarget[] = []
    for (const key of selectedKeys) {
      const target = waitingByKey.get(key)
      if (target) out.push(target)
    }
    return out
  }, [canOperate, selectedKeys, waitingByKey])

  const selectedKeySet = useMemo(() => new Set(selectedTargets.map((item) => item.key)), [selectedTargets])

  const toggleSelect = useCallback((key: string, checked: boolean) => {
    setSelectedKeys((prev) => {
      if (checked) return prev.includes(key) ? prev : [...prev, key]
      return prev.filter((item) => item !== key)
    })
  }, [])

  const toggleSelectMany = useCallback((keys: readonly string[], checked: boolean) => {
    setSelectedKeys((prev) => {
      const next = new Set(prev)
      for (const k of keys) {
        if (checked) next.add(k)
        else next.delete(k)
      }
      return [...next]
    })
  }, [])

  const clearSelection = useCallback(() => {
    setSelectedKeys([])
    setPendingAction(null)
  }, [])

  const bulkMut = useMutation({
    mutationFn: ({
      action,
      targets,
      reason,
    }: {
      action: BulkTriageAction
      targets: readonly LiveQueueBulkTarget[]
      reason?: string
    }) =>
      runSettledBulk(targets, (target) => {
        const parsed = splitRepoPath(target.repoFullName)
        if (!parsed) return Promise.reject(new Error(t.policies.invalidRepoFormat))
        switch (action) {
          case 'hold':
            return api.holdItem(parsed.owner, parsed.repo, target.prNumber)
          case 'unhold':
            return api.unholdItem(parsed.owner, parsed.repo, target.prNumber)
          case 'promote':
            return api.promoteItem(parsed.owner, parsed.repo, target.prNumber)
          case 'eject':
            return api.ejectItem(parsed.owner, parsed.repo, target.prNumber, reason)
        }
      }),
    onSuccess: (result, variables) => {
      setPendingAction(null)
      const msgMap: Record<BulkTriageAction, string> = {
        hold: t.queues.bulkTriage.holdDone,
        unhold: t.queues.bulkTriage.unholdDone,
        promote: t.queues.bulkTriage.promoteDone,
        eject: t.queues.bulkTriage.ejectDone,
      }
      reportSettledBulkResult(result, {
        showToast,
        successMessage: (count) => msgMap[variables.action].replace('{count}', String(count)),
        partialMessageTemplate: t.p1.bulkPartialResult,
        apiErrors: t.apiErrors,
      })
      if (result.succeeded > 0) {
        clearSelection()
        onRefresh()
      }
    },
  })

  const executeAction = useCallback(
    (reason?: string) => {
      if (!pendingAction || selectedTargets.length === 0) return
      bulkMut.mutate({ action: pendingAction, targets: selectedTargets, reason: reason?.trim() || undefined })
    },
    [bulkMut, pendingAction, selectedTargets],
  )

  return {
    selectedKeySet,
    selectedTargets,
    toggleSelect,
    toggleSelectMany,
    clearSelection,
    pendingAction,
    requestAction: setPendingAction,
    closeAction: () => setPendingAction(null),
    executeAction,
    isPending: bulkMut.isPending,
  }
}

export function useLiveQueueRepoMutations({
  locale,
  onRefresh,
  onAbortedBatch,
}: {
  locale: Locale
  onRefresh: () => void
  onAbortedBatch: () => void
}) {
  const showToast = useUIStore((s) => s.showToast)
  const t = getMessages(locale)
  const handleError = (err: Error) => {
    showToast('error', resolveApiErrorMessage(err, t.apiErrors))
  }

  const pauseToggleMut = useMutation({
    mutationFn: ({ full, paused }: { full: string; paused: boolean }) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return paused ? api.resumeRepo(parsed.owner, parsed.repo) : api.pauseRepo(parsed.owner, parsed.repo)
    },
    onSuccess: onRefresh,
    onError: handleError,
  })

  const promoteMut = useMutation({
    mutationFn: ({ full, pr }: { full: string; pr: number }) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return api.promoteItem(parsed.owner, parsed.repo, pr)
    },
    onSuccess: onRefresh,
    onError: handleError,
  })

  const abortBatchMut = useMutation({
    mutationFn: (full: string) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return api.abortRepoBatch(parsed.owner, parsed.repo)
    },
    onSuccess: () => {
      onAbortedBatch()
      showToast('success', t.queues.batchAborted)
      onRefresh()
    },
    onError: handleError,
  })

  return { pauseToggleMut, promoteMut, abortBatchMut }
}
