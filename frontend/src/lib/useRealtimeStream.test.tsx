import { act, render, renderHook } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { EventStreamClient, RealtimeConnectionStatus, RealtimeInvalidation } from '@gewuyou/gkit-ui/realtime'
import { useUIStore } from '@/stores/uiStore'
import {
  realtimeConnector,
  triggerRealtimeReconnect,
  useAdaptiveRefetchInterval,
  useRealtimePauseControls,
  useRealtimeStream,
} from './useRealtimeStream'

function StreamHarness() {
  useRealtimeStream(true)
  return null
}

describe('useRealtimeStream and useAdaptiveRefetchInterval', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    useUIStore.getState().setRealtimeStatus('idle')
    useUIStore.getState().setRealtimePaused(false)
    useUIStore.getState().consumeBufferedTopics()
  })

  it('switches polling interval to 60s when SSE is connected and disables polling when paused', () => {
    const { result } = renderHook(() => useAdaptiveRefetchInterval(5000))
    expect(result.current).toBe(5000)

    act(() => {
      useUIStore.getState().setRealtimeStatus('connected')
    })
    expect(result.current).toBe(60_000)

    act(() => {
      useUIStore.getState().setRealtimePaused(true)
    })
    expect(result.current).toBe(false)

    act(() => {
      useUIStore.getState().setRealtimePaused(false)
      useUIStore.getState().setRealtimeStatus('reconnecting')
    })
    expect(result.current).toBe(5000)
  })

  it('maps topics, buffers invalidations while paused, flushes on resume, and triggers recovery on reconnect', () => {
    const qc = new QueryClient()
    const invalidateSpy = vi.spyOn(qc, 'invalidateQueries').mockResolvedValue()

    const statusListeners = new Set<(s: RealtimeConnectionStatus) => void>()
    const invalidationListeners = new Set<(inv: RealtimeInvalidation) => void>()
    let currentStatus: RealtimeConnectionStatus = 'connected'
    const emitStatus = (next: RealtimeConnectionStatus) => {
      currentStatus = next
      for (const listener of statusListeners) listener(next)
    }
    const emitInvalidation = (inv: RealtimeInvalidation) => {
      for (const listener of invalidationListeners) listener(inv)
    }

    const destroySpy = vi.fn()
    const fakeClient: EventStreamClient = {
      start: vi.fn(),
      stop: vi.fn(),
      reconnect: vi.fn(),
      destroy: destroySpy,
      getStatus: () => currentStatus,
      getLastEventId: () => undefined,
      subscribeStatus: (l) => {
        statusListeners.add(l)
        return () => statusListeners.delete(l)
      },
      subscribeEvent: () => () => {},
      subscribeInvalidation: (l) => {
        invalidationListeners.add(l)
        return () => invalidationListeners.delete(l)
      },
    }
    const connectSpy = vi.spyOn(realtimeConnector, 'connect').mockImplementation(() => fakeClient)

    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    )
    render(<StreamHarness />, { wrapper })

    act(() => {
      emitInvalidation({
        topics: ['queues', 'events', 'audit', 'analytics', 'access', 'update', 'settings', 'policies'],
        scopes: [],
        events: [],
      })
    })
    const keys = invalidateSpy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])
    expect(keys).toEqual(
      expect.arrayContaining([
        'queues',
        'queue-history',
        'queue-item-diagnostics',
        'events',
        'security-audit-logs',
        'analytics',
        'runners',
        'access-users',
        'system-update',
        'system-settings',
        'policy-global',
      ]),
    )

    // Pause buffers topics instead of invalidating immediately; resume flushes them.
    invalidateSpy.mockClear()
    const { result: pauseCtrl } = renderHook(() => useRealtimePauseControls(), { wrapper })
    act(() => {
      pauseCtrl.current.pause()
    })
    act(() => {
      emitInvalidation({ topics: ['queues', 'events'], scopes: [], events: [] })
    })
    expect(invalidateSpy).not.toHaveBeenCalled()
    expect(pauseCtrl.current.bufferedCount).toBe(2)

    act(() => {
      pauseCtrl.current.resume()
    })
    expect(pauseCtrl.current.bufferedCount).toBe(0)
    expect(invalidateSpy.mock.calls.map((c) => (c[0] as { queryKey: string[] }).queryKey[0])).toEqual(
      expect.arrayContaining(['queues', 'events']),
    )

    // Reconnect from reconnecting -> connected invalidates active domain queries.
    invalidateSpy.mockClear()
    act(() => {
      emitStatus('reconnecting')
    })
    act(() => {
      emitStatus('connected')
    })
    expect(useUIStore.getState().realtimeStatus).toBe('connected')
    expect(invalidateSpy.mock.calls.length).toBeGreaterThan(0)
    expect(invalidateSpy.mock.calls.every((c) => (c[0] as { refetchType?: string }).refetchType === 'active')).toBe(
      true,
    )

    // Manual triggerRealtimeReconnect restarts the stream and triggers recovery.
    invalidateSpy.mockClear()
    act(() => {
      triggerRealtimeReconnect()
    })
    expect(destroySpy).toHaveBeenCalledTimes(1)
    expect(connectSpy).toHaveBeenCalledTimes(2)
    expect(invalidateSpy.mock.calls.length).toBeGreaterThanOrEqual(16)
  })
})
