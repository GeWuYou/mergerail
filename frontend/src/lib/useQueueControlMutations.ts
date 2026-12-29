import { useMutation } from '@tanstack/react-query'
import { api } from '@/api/client'
import { resolveApiErrorMessage } from '@/api/clientError'
import { splitRepoPath } from '@/lib/utils'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'

interface UseQueueControlMutationsOptions {
  reconcileAllDoneLabel: string
  reconcileRepoDoneLabel: string
  onRefresh: () => void
  onEjected: () => void
}

export function useQueueControlMutations({
  reconcileAllDoneLabel,
  reconcileRepoDoneLabel,
  onRefresh,
  onEjected,
}: UseQueueControlMutationsOptions) {
  const showToast = useUIStore((s) => s.showToast)
  const locale = useUIStore((s) => s.locale)
  const t = getMessages(locale)

  const reconcileAllMut = useMutation({
    mutationFn: api.reconcileAll,
    onSuccess: () => {
      showToast('success', reconcileAllDoneLabel)
      onRefresh()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const reconcileMut = useMutation({
    mutationFn: (full: string) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return api.reconcileRepo(parsed.owner, parsed.repo)
    },
    onSuccess: () => {
      showToast('success', reconcileRepoDoneLabel)
      onRefresh()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  const ejectMut = useMutation({
    mutationFn: ({ full, pr, reason }: { full: string; pr: number; reason?: string }) => {
      const parsed = splitRepoPath(full)
      if (!parsed) throw new Error(t.policies.invalidRepoFormat)
      return api.ejectItem(parsed.owner, parsed.repo, pr, reason)
    },
    onSuccess: () => {
      onEjected()
      onRefresh()
    },
    onError: (e: Error) => showToast('error', resolveApiErrorMessage(e, t.apiErrors)),
  })

  return { reconcileAllMut, reconcileMut, ejectMut }
}
