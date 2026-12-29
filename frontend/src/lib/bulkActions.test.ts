import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api/clientError'
import { reportSettledBulkResult, runSettledBulk } from './bulkActions'

describe('bulkActions (Promise.allSettled partial-failure reporting)', () => {
  it('reports success when every item settles fulfilled', async () => {
    const showToast = vi.fn()
    const result = await runSettledBulk(['a', 'b'], async (item) => item.toUpperCase())
    expect(result).toEqual({ succeeded: 2, failed: 0, firstError: null })

    reportSettledBulkResult(result, {
      showToast,
      successMessage: (count) => `Done ${count}`,
      partialMessageTemplate: 'Done {succeeded}, failed {failed}',
      apiErrors: {},
    })
    expect(showToast).toHaveBeenCalledWith('success', 'Done 2')
  })

  it('reports warning with succeeded and failed counts on partial failure', async () => {
    const showToast = vi.fn()
    const result = await runSettledBulk(['ok-1', 'bad', 'ok-2'], async (item) => {
      if (item === 'bad') throw new ApiError(403, 'forbidden', 'Denied')
      return item
    })
    expect(result.succeeded).toBe(2)
    expect(result.failed).toBe(1)

    reportSettledBulkResult(result, {
      showToast,
      successMessage: (count) => `Done ${count}`,
      partialMessageTemplate: 'Completed {succeeded}; {failed} failed.',
      apiErrors: { 'error.forbidden': 'Permission denied' },
    })
    expect(showToast).toHaveBeenCalledWith('warning', 'Completed 2; 1 failed.')
  })

  it('reports error with resolved API error message when all items fail', async () => {
    const showToast = vi.fn()
    const result = await runSettledBulk(['bad-1', 'bad-2'], async () => {
      throw new ApiError(403, 'forbidden', 'Denied')
    })
    expect(result.succeeded).toBe(0)
    expect(result.failed).toBe(2)

    reportSettledBulkResult(result, {
      showToast,
      successMessage: (count) => `Done ${count}`,
      partialMessageTemplate: 'Completed {succeeded}; {failed} failed.',
      apiErrors: { 'error.forbidden': 'Permission denied' },
    })
    expect(showToast).toHaveBeenCalledWith('error', 'Permission denied')
  })
})
