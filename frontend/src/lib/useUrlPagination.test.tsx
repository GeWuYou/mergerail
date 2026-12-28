import type { ReactNode } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, renderHook, waitFor } from '@testing-library/react'
import { useServerPageBounds, useUrlPagination } from './useUrlPagination'

const PAGE_SIZES = [10, 20, 50] as const

function createWrapper(initialEntry: string) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <MemoryRouter initialEntries={[initialEntry]}>{children}</MemoryRouter>
  }
}

describe('useUrlPagination + useServerPageBounds', () => {
  afterEach(() => {
    cleanup()
  })

  it('clamps stale URL page when authoritative server total shrinks', async () => {
    const { result, rerender } = renderHook(
      ({ total, isPlaceholder }: { total: number | undefined; isPlaceholder: boolean }) => {
        const state = useUrlPagination(PAGE_SIZES, 20)
        useServerPageBounds(state.page, state.pageSize, total, state.setPage, isPlaceholder)
        return state
      },
      {
        initialProps: { total: 100 as number | undefined, isPlaceholder: false },
        wrapper: createWrapper('/events?page=4&pageSize=20'),
      },
    )

    expect(result.current.page).toBe(4)

    // Placeholder data from an earlier query must not clamp prematurely.
    rerender({ total: 15, isPlaceholder: true })
    expect(result.current.page).toBe(4)

    // Fresh server response shrinks total to 35 items (2 pages of 20) -> clamps to page 2.
    rerender({ total: 35, isPlaceholder: false })
    await waitFor(() => {
      expect(result.current.page).toBe(2)
      expect(result.current.searchParams.get('page')).toBe('2')
    })

    // Further shrink to 5 items (1 page) -> clamps to page 1 and removes redundant ?page param.
    rerender({ total: 5, isPlaceholder: false })
    await waitFor(() => {
      expect(result.current.page).toBe(1)
      expect(result.current.searchParams.get('page')).toBeNull()
    })
  })
})
