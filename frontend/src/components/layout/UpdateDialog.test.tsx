import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { api, type UpdateInfoResponse } from '@/api/client'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { UpdateDialog } from './UpdateDialog'
import { useUIStore } from '@/stores/uiStore'

function makeUpdateInfo(overrides?: Partial<UpdateInfoResponse>): UpdateInfoResponse {
  return {
    current_version: 'v0.1.0',
    git_commit: 'abc1234',
    build_time: '2026-12-19T00:00:00Z',
    channel: 'stable',
    check_enabled: true,
    cleanup_old_artifacts: true,
    update_available: true,
    latest_version: '0.2.0',
    latest_tag: 'v0.2.0',
    manifest_verified: true,
    executor_mode: 'sidecar',
    can_apply: true,
    active_heads: 0,
    operation: {
      operation_id: '',
      state: 'idle',
      progress: 0,
      from_version: 'v0.1.0',
      target_version: '',
      message: 'idle',
      updated_at: '2026-12-19T00:00:00Z',
    },
    ...overrides,
  }
}

describe('UpdateDialog cleanup controls and summary', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
    useUIStore.getState().setUpdateModalOpen(true)
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      user: {
        id: '0195b4e2-3d9a-7000-8000-000000000001',
        username: 'admin',
        display_name: 'Admin',
        role: 'admin',
        source: 'gitea_oauth',
        disabled: false,
        created_at: '2026-01-01T00:00:00Z',
      },
      capabilities: ['dashboard.read', 'system.update'],
    })
  })

  afterEach(() => {
    useUIStore.getState().setUpdateModalOpen(false)
    cleanup()
    vi.restoreAllMocks()
  })

  it('defaults cleanup checkbox from info and sends toggled override to applySystemUpdate', async () => {
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(makeUpdateInfo({ cleanup_old_artifacts: true }))
    const applySpy = vi.spyOn(api, 'applySystemUpdate').mockResolvedValue({
      operation_id: 'op-1',
      state: 'pulling',
      progress: 25,
      from_version: 'v0.1.0',
      target_version: '0.2.0',
      message: 'Pulling image',
      updated_at: '2026-12-19T00:00:00Z',
    })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <UpdateDialog />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    const checkbox = await screen.findByTestId('update-cleanup-checkbox')
    expect(checkbox).toHaveAttribute('aria-checked', 'true')

    fireEvent.click(checkbox)
    expect(checkbox).toHaveAttribute('aria-checked', 'false')

    fireEvent.click(screen.getByRole('button', { name: /Update to v0\.2\.0/i }))
    await waitFor(() => {
      expect(applySpy).toHaveBeenCalledWith({
        target_version: '0.2.0',
        force_when_busy: false,
        cleanup_old_artifacts: false,
        strategy: 'blue_green',
      })
    })
  })

  it('displays cleanup summary for removed, empty, and skipped outcomes', async () => {
    const cases: Array<{
      summary: NonNullable<NonNullable<UpdateInfoResponse['operation']>['cleanup_summary']>
      expectedText: string
    }> = [
      {
        summary: { skipped: false, removed_containers: 2, removed_images: 1 },
        expectedText: 'Cleaned up 2 old container(s) and 1 old image(s).',
      },
      {
        summary: { skipped: false, removed_containers: 0, removed_images: 0 },
        expectedText: 'No stale containers or old images needed cleanup.',
      },
      {
        summary: { skipped: true, removed_containers: 0, removed_images: 0 },
        expectedText: 'Retained previous rollback container and image per cleanup setting.',
      },
    ]

    for (const tc of cases) {
      vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
        makeUpdateInfo({
          update_available: false,
          can_apply: false,
          operation: {
            operation_id: 'op-done',
            state: 'succeeded',
            progress: 100,
            from_version: 'v0.1.0',
            target_version: '0.2.0',
            message: 'Successfully updated to v0.2.0',
            updated_at: '2026-12-19T00:01:00Z',
            cleanup_summary: tc.summary,
          },
        }),
      )

      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      render(
        <TooltipProvider>
          <QueryClientProvider client={client}>
            <UpdateDialog />
          </QueryClientProvider>
        </TooltipProvider>,
      )

      const summaryEl = await screen.findByTestId('update-cleanup-summary')
      expect(summaryEl).toHaveTextContent(tc.expectedText)
      expect(screen.getByText('Self-Update Completed')).toBeInTheDocument()
      cleanup()
    }
  })

  it('renders gold-shimmer latest version without Update badge and uses sticky header/body/footer layout', async () => {
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        update_available: true,
        latest_version: '0.2.0',
        latest_tag: 'v0.2.0',
        release_notes: '## Highlights\n- Faster updates\n- Better layout',
      }),
    )

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <UpdateDialog />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    const dialog = await screen.findByRole('dialog')
    await waitFor(() => {
      const shimmerEl = dialog.querySelector('[data-emphasis="gold-shimmer"]')
      expect(shimmerEl).not.toBeNull()
      expect(shimmerEl).toHaveTextContent('v0.2.0')
    })

    // Overflowing "Update" / "可更新" badge must not be rendered inside the Latest Release stat card.
    expect(screen.queryByText(/^Update$/)).not.toBeInTheDocument()
    expect(screen.queryByText(/^可更新$/)).not.toBeInTheDocument()

    // Sticky header, scrollable DialogBody, and sticky footer are present.
    expect(dialog.querySelectorAll('[data-sticky="true"]').length).toBe(2)
    expect(dialog.querySelector('[data-slot="dialog-body"]')).not.toBeNull()
  })

  it('renders semantic rolled_back and failed progress titles, badges without 100%, and failedStepKey highlights', async () => {
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        operation: {
          operation_id: 'op-rb',
          state: 'rolled_back',
          progress: 100,
          from_version: 'v0.1.0',
          target_version: '0.2.0',
          failed_stage: 'verifying',
          message: 'Rolled back',
          error: 'health probe returned 500',
          updated_at: '2026-12-19T00:02:00Z',
        },
      }),
    )

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <UpdateDialog />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    expect(await screen.findByText('Update Rolled Back')).toBeInTheDocument()
    expect(screen.getByText('Rolled back')).toBeInTheDocument()
    expect(screen.queryByText('100%')).not.toBeInTheDocument()
    const rbDialog = screen.getByRole('dialog')
    const rbSteps = Array.from(rbDialog.querySelectorAll('[data-step-state]')).map((el) =>
      el.getAttribute('data-step-state'),
    )
    expect(rbSteps).toEqual(['done', 'done', 'done', 'warning'])
    cleanup()

    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        operation: {
          operation_id: 'op-fail',
          state: 'failed',
          progress: 100,
          from_version: 'v0.1.0',
          target_version: '0.2.0',
          failed_stage: 'pulling',
          message: 'Pull failed',
          error: 'registry timeout',
          updated_at: '2026-12-19T00:03:00Z',
        },
      }),
    )

    const client2 = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client2}>
          <UpdateDialog />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    expect(await screen.findByText('Self-Update Failed')).toBeInTheDocument()
    expect(screen.getByText('Failed')).toBeInTheDocument()
    expect(screen.queryByText('100%')).not.toBeInTheDocument()
    const failSteps = Array.from(screen.getByRole('dialog').querySelectorAll('[data-step-state]')).map((el) =>
      el.getAttribute('data-step-state'),
    )
    expect(failSteps).toEqual(['done', 'failed', 'pending', 'pending'])
  })

  it('ignores stale persisted succeeded operation from an earlier version when a newer update is available', async () => {
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        current_version: 'v0.2.0',
        update_available: true,
        latest_version: '0.3.0',
        latest_tag: 'v0.3.0',
        can_apply: true,
        operation: {
          operation_id: 'op-old',
          state: 'succeeded',
          progress: 100,
          from_version: 'v0.1.0',
          target_version: '0.2.0',
          message: 'Successfully updated to v0.2.0',
          updated_at: '2026-12-18T00:01:00Z',
          cleanup_summary: { skipped: false, removed_containers: 1, removed_images: 1 },
        },
      }),
    )

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <UpdateDialog />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    await screen.findByRole('button', { name: /Update to v0\.3\.0/i })
    expect(screen.queryByText('Self-Update Completed')).not.toBeInTheDocument()
    expect(screen.queryByTestId('update-cleanup-summary')).not.toBeInTheDocument()
  })

  it('preserves user cleanup checkbox toggle across background system-update refetches', async () => {
    const getSpy = vi
      .spyOn(api, 'getSystemUpdate')
      .mockResolvedValueOnce(makeUpdateInfo({ cleanup_old_artifacts: true }))
      .mockResolvedValueOnce(makeUpdateInfo({ cleanup_old_artifacts: true, active_heads: 0 }))

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <UpdateDialog />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    const checkbox = await screen.findByTestId('update-cleanup-checkbox')
    expect(checkbox).toHaveAttribute('aria-checked', 'true')

    fireEvent.click(checkbox)
    expect(checkbox).toHaveAttribute('aria-checked', 'false')

    await act(async () => {
      await client.invalidateQueries({ queryKey: ['system-update'] })
    })
    await waitFor(() => {
      expect(getSpy).toHaveBeenCalledTimes(2)
    })
    expect(screen.getByTestId('update-cleanup-checkbox')).toHaveAttribute('aria-checked', 'false')
  })

  it('hides busy-warning and apply controls when user lacks system.update capability', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      user: {
        id: '0195b4e2-3d9a-7000-8000-000000000002',
        username: 'viewer',
        display_name: 'Viewer',
        role: 'viewer',
        source: 'gitea_oauth',
        disabled: false,
        created_at: '2026-01-01T00:00:00Z',
      },
      capabilities: ['dashboard.read'],
    })
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        can_apply: true,
        active_heads: 2,
        update_available: true,
      }),
    )

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <UpdateDialog />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    await screen.findByRole('dialog')
    await waitFor(() => {
      expect(screen.getByText('v0.1.0')).toBeInTheDocument()
    })
    expect(screen.queryByText(/Active head PRs in progress/i)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Update to v0\.2\.0/i })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Check now/i })).not.toBeInTheDocument()
  })
})
