import { useCallback, useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import { usePageBounds, type PageBoundsPagination } from '@gewuyou/gkit-ui'

export function useUrlPagination(pageSizes: readonly number[], defaultPageSize: number) {
  const [searchParams, setSearchParams] = useSearchParams()
  const pageRaw = Number.parseInt(searchParams.get('page') ?? '1', 10)
  const page = Number.isFinite(pageRaw) && pageRaw > 0 ? pageRaw : 1
  const pageSizeRaw = Number.parseInt(searchParams.get('pageSize') ?? String(defaultPageSize), 10)
  const pageSize = pageSizes.includes(pageSizeRaw) ? pageSizeRaw : defaultPageSize

  const updateParams = useCallback(
    (patch: Record<string, string | null>) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          for (const [k, v] of Object.entries(patch)) {
            if (!v) next.delete(k)
            else next.set(k, v)
          }
          return next
        },
        { replace: true },
      )
    },
    [setSearchParams],
  )

  const setPage = useCallback((p: number) => updateParams({ page: p <= 1 ? null : String(p) }), [updateParams])

  const buildPagination = (total: number) => ({
    mode: 'server' as const,
    page,
    pageSize,
    total,
    pageSizes,
    onPageChange: setPage,
    onPageSizeChange: (size: number) =>
      updateParams({
        pageSize: size === defaultPageSize ? null : String(size),
        page: null,
      }),
  })

  return { searchParams, page, pageSize, setPage, updateParams, buildPagination }
}

/**
 * Clamps a server-paginated view's active `page` when the authoritative server `total`
 * shrinks (for example after merges, cancellations, or deletions), ignoring placeholder data.
 */
export function useServerPageBounds(
  page: number,
  pageSize: number,
  total: number | undefined,
  onPageChange: (page: number) => void,
  isPlaceholder = false,
) {
  const pagination = useMemo<PageBoundsPagination | undefined>(
    () => (total === undefined || isPlaceholder ? undefined : { page, pageSize, total }),
    [isPlaceholder, page, pageSize, total],
  )
  usePageBounds({ page, pageSize, pagination, onPageChange })
}
