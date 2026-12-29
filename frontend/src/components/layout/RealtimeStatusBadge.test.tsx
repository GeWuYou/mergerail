import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { useUIStore } from '@/stores/uiStore'
import { RealtimeStatusBadge } from './RealtimeStatusBadge'

describe('RealtimeStatusBadge paused state and 1-click resume', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
    useUIStore.getState().setRealtimeStatus('connected')
    useUIStore.getState().setRealtimePaused(false)
    useUIStore.getState().consumeBufferedTopics()
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('shows paused badge with buffered count globally and resumes + flushes queries on 1 click', () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const invalidateSpy = vi.spyOn(client, 'invalidateQueries')

    useUIStore.getState().setRealtimePaused(true)
    useUIStore.getState().bufferRealtimeTopics(['queues', 'overview'])

    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <RealtimeStatusBadge />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    const badge = screen.getByTestId('realtime-status-badge')
    expect(badge.tagName).toBe('BUTTON')
    expect(badge).toHaveAttribute('data-status', 'paused')
    expect(badge).toHaveAttribute('data-buffered-count', '2')
    expect(badge.textContent).toContain('Paused (2)')

    fireEvent.click(badge)

    expect(useUIStore.getState().realtimePaused).toBe(false)
    expect(useUIStore.getState().bufferedTopics).toEqual([])
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['queues'] })
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['overview'] })
  })
})
