import { useCallback, useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '@/api/client'

export function useAuthCapabilities() {
  const { data } = useQuery({
    queryKey: ['auth'],
    queryFn: api.getAuthStatus,
    staleTime: 30_000,
  })
  const caps = useMemo(() => new Set(data?.capabilities ?? []), [data?.capabilities])
  const authRequired = Boolean(data?.auth_required)
  const can = useCallback((cap: string) => !authRequired || caps.has(cap), [authRequired, caps])
  const isReadOnly =
    authRequired &&
    Boolean(data?.authenticated) &&
    !can('queues.operate') &&
    !can('repos.write') &&
    !can('policies.write') &&
    !can('users.manage')
  return {
    auth: data,
    authRequired,
    user: data?.user,
    can,
    isAdmin: can('users.manage'),
    isReadOnly,
  }
}
