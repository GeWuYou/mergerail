import { resolveApiErrorMessage } from '@/api/clientError'

export interface SettledBulkResult {
  succeeded: number
  failed: number
  firstError: unknown
}

export async function runSettledBulk<T>(
  items: readonly T[],
  fn: (item: T) => Promise<unknown>,
): Promise<SettledBulkResult> {
  const settled = await Promise.allSettled(items.map((item) => fn(item)))
  let succeeded = 0
  let failed = 0
  let firstError: unknown = null
  for (const entry of settled) {
    if (entry.status === 'fulfilled') {
      succeeded += 1
    } else {
      failed += 1
      if (firstError === null) firstError = entry.reason
    }
  }
  return { succeeded, failed, firstError }
}

export function reportSettledBulkResult(
  result: SettledBulkResult,
  opts: {
    showToast: (kind: 'success' | 'error' | 'warning' | 'info', text: string) => void
    successMessage: (count: number) => string
    partialMessageTemplate: string
    apiErrors: Readonly<Record<string, string>>
  },
): void {
  if (result.failed === 0) {
    opts.showToast('success', opts.successMessage(result.succeeded))
    return
  }
  if (result.succeeded > 0) {
    opts.showToast(
      'warning',
      opts.partialMessageTemplate
        .replace('{succeeded}', String(result.succeeded))
        .replace('{failed}', String(result.failed)),
    )
    return
  }
  opts.showToast('error', resolveApiErrorMessage(result.firstError, opts.apiErrors))
}
