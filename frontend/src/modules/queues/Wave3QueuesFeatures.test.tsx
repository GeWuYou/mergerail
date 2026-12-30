import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { WorkbenchProviders } from '@gewuyou/gkit-ui'
import { api, type QueueHistoryItem, type RepoQueueView } from '@/api/client'
import { p2Api } from '@/api/p2'
import { useUIStore } from '@/stores/uiStore'
import { QueueHistoryTable } from './QueueHistoryTable'
import { QueuesPage } from './QueuesPage'
import { QUEUE_SAVED_VIEWS_STORAGE_KEY } from './queueSavedViews'

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="wave3-queues-loc">{`${loc.pathname}${loc.search}`}</div>
}

const sampleQueues: RepoQueueView[] = [
  {
    repo_full_name: 'acme/core',
    pool_name: 'fast-ci',
    paused: true,
    red_main_paused: true,
    dry_run: false,
    enrollment_mode: 'label',
    active_head: {
      id: '0195b4e2-3d9a-7000-8000-000000000501',
      repo_full_name: 'acme/core',
      pr_number: 501,
      base_branch: 'main',
      head_branch: 'feat/urgent',
      head_sha: 'aaaa11112222',
      title: 'fix: critical hotfix',
      state: 'WAITING_CI',
      priority_weight: 5,
      priority_label: 'priority/urgent',
      enqueued_at: '2026-12-20T00:00:00Z',
      updated_at: '2026-12-20T00:01:00Z',
    },
    items: [
      {
        id: '0195b4e2-3d9a-7000-8000-000000000502',
        repo_full_name: 'acme/core',
        pr_number: 502,
        base_branch: 'main',
        head_branch: 'feat/held',
        head_sha: 'bbbb11112222',
        title: 'chore: held migration',
        state: 'QUEUED',
        held: true,
        hold_reason: 'Waiting for maintenance window',
        priority_weight: 50,
        enqueued_at: '2026-12-20T00:02:00Z',
        updated_at: '2026-12-20T00:03:00Z',
      },
      {
        id: '0195b4e2-3d9a-7000-8000-000000000503',
        repo_full_name: 'acme/core',
        pr_number: 503,
        base_branch: 'main',
        head_branch: 'feat/dep',
        head_sha: 'cccc11112222',
        title: 'feat: depends on 501',
        state: 'WAITING_DEP',
        depends_on: [501],
        priority_weight: 50,
        enqueued_at: '2026-12-20T00:04:00Z',
        updated_at: '2026-12-20T00:05:00Z',
      },
    ],
  },
  {
    repo_full_name: 'acme/docs',
    pool_name: 'default',
    paused: false,
    dry_run: false,
    enrollment_mode: 'label',
    items: [],
  },
]

function renderWithProviders(ui: React.ReactNode, initialEntries = ['/queues']) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <WorkbenchProviders locale="en">
      <MemoryRouter initialEntries={initialEntries}>
        <QueryClientProvider client={client}>
          {ui}
          <LocationProbe />
        </QueryClientProvider>
      </MemoryRouter>
    </WorkbenchProviders>,
  )
}

describe('Wave 3 Queues: Saved Views, Bulk Triage, Red-Main Badge, and Revert PR', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    vi.spyOn(api, 'getAnalytics').mockResolvedValue({
      window: '30d',
      bucket_unit: 'day',
      generated_at: '2026-12-20T01:00:00Z',
      summary: {} as never,
      trends: [],
      repos: [],
      ejection_reasons: [],
      webhook: {} as never,
      runtime: {} as never,
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('supports built-in URL-synced saved views, custom saved view localStorage persistence, and Red-Main Paused badge', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['queues.read', 'queues.operate'],
    })
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: sampleQueues })

    renderWithProviders(<QueuesPage />)

    expect(await screen.findByTestId('red-main-paused-badge')).toHaveTextContent('Red-Main Paused')
    expect(screen.getByText('acme/docs')).toBeInTheDocument()

    // Filter by Held view -> keeps #502, hides #503 and acme/docs
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-view-held'))
    await waitFor(() => {
      expect(screen.getByTestId('wave3-queues-loc')).toHaveTextContent('/queues?view=held')
      expect(screen.getByText('chore: held migration')).toBeInTheDocument()
      expect(screen.queryByText('feat: depends on 501')).not.toBeInTheDocument()
      expect(screen.queryByText('acme/docs')).not.toBeInTheDocument()
    })

    // Filter by Blocked by Deps -> keeps #503
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-view-blocked_deps'))
    await waitFor(() => {
      expect(screen.getByTestId('wave3-queues-loc')).toHaveTextContent('/queues?view=blocked_deps')
      expect(screen.getByText('feat: depends on 501')).toBeInTheDocument()
      expect(screen.queryByText('chore: held migration')).not.toBeInTheDocument()
    })

    // Filter by Urgent -> keeps #501
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-view-urgent'))
    await waitFor(() => {
      expect(screen.getByTestId('wave3-queues-loc')).toHaveTextContent('/queues?view=urgent')
      expect(screen.getByText('fix: critical hotfix')).toBeInTheDocument()
    })

    // Save current filter as custom view and verify localStorage persistence + deletion
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-save-open'))
    const nameInput = screen.getByPlaceholderText(/View name/i)
    fireEvent.change(nameInput, { target: { value: 'Urgent Core' } })
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-save-confirm'))

    const customBtn = await screen.findByTestId('queue-saved-views-bar-custom-custom:urgent-core')
    expect(customBtn).toHaveTextContent('Urgent Core')
    expect(window.localStorage.getItem(QUEUE_SAVED_VIEWS_STORAGE_KEY)).toContain('Urgent Core')

    // Delete custom view
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-delete-custom:urgent-core'))
    await waitFor(() => {
      expect(screen.queryByTestId('queue-saved-views-bar-custom-custom:urgent-core')).not.toBeInTheDocument()
    })
  })

  it('mounts AppFloatingBatchDock for operators on waiting PR selection and executes confirmed Hold/Unhold/Promote/Eject', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['queues.read', 'queues.operate'],
    })
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: sampleQueues })
    const holdSpy = vi.spyOn(api, 'holdItem').mockResolvedValue({ ok: true, message: 'held' })
    const ejectSpy = vi.spyOn(api, 'ejectItem').mockResolvedValue({ ok: true, message: 'ejected' })

    renderWithProviders(<QueuesPage />)

    const cb502 = await screen.findByRole('checkbox', { name: 'Select acme/core #502 for bulk triage' })
    const cb503 = screen.getByRole('checkbox', { name: 'Select acme/core #503 for bulk triage' })
    expect(screen.queryByTestId('live-queue-bulk-dock')).not.toBeInTheDocument()

    fireEvent.click(cb502)
    fireEvent.click(cb503)

    const dock = await screen.findByTestId('live-queue-bulk-dock')
    expect(dock).toHaveTextContent('2 selected')

    // Bulk Hold via ConfirmDialog
    fireEvent.click(within(dock).getByRole('button', { name: 'Hold' }))
    const holdDialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(holdDialog).getByRole('button', { name: 'Hold' }))

    await waitFor(() => {
      expect(holdSpy).toHaveBeenCalledWith('acme', 'core', 502)
      expect(holdSpy).toHaveBeenCalledWith('acme', 'core', 503)
    })

    // Re-select #502 and execute Bulk Eject with custom reason
    await waitFor(() => {
      expect(screen.queryByTestId('live-queue-bulk-dock')).not.toBeInTheDocument()
    })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select acme/core #502 for bulk triage' }))
    const dock2 = await screen.findByTestId('live-queue-bulk-dock')
    fireEvent.click(within(dock2).getByRole('button', { name: 'Eject' }))
    const ejectDialog = await screen.findByRole('alertdialog')
    fireEvent.change(within(ejectDialog).getByLabelText('Reason (optional)'), { target: { value: 'Batch cleanup' } })
    fireEvent.click(within(ejectDialog).getByRole('button', { name: 'Eject' }))

    await waitFor(() => {
      expect(ejectSpy).toHaveBeenCalledWith('acme', 'core', 502, 'Batch cleanup')
    })
  })

  it('hides bulk checkboxes, batch dock, and revert triggers for read-only viewers', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['queues.read'],
    })
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: sampleQueues })

    renderWithProviders(<QueuesPage />)

    expect(await screen.findByText('acme/core')).toBeInTheDocument()
    expect(screen.queryAllByRole('checkbox')).toHaveLength(0)
    expect(screen.queryByTestId('live-queue-bulk-dock')).not.toBeInTheDocument()
    expect(screen.queryByTestId('repo-revert-btn-acme/core')).not.toBeInTheDocument()
  })

  it('triggers Revert PR from QueueHistoryTable MERGED row and RepoQueueCard Revert commit dialog', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['queues.read', 'queues.operate'],
    })
    const historyItems: QueueHistoryItem[] = [
      {
        id: '0195b4e2-3d9a-7000-8000-000000000601',
        repo_full_name: 'acme/core',
        pr_number: 601,
        base_branch: 'main',
        head_branch: 'feat/release',
        head_sha: 'deadbeef1234567890',
        merge_commit_sha: 'aa11bb22cc33dd44ee55',
        title: 'feat: release v2',
        state: 'MERGED',
        branch_update_count: 1,
        merged_by_queue: true,
        enqueued_at: '2026-12-20T00:00:00Z',
        completed_at: '2026-12-20T00:10:00Z',
      },
      {
        id: '0195b4e2-3d9a-7000-8000-000000000602',
        repo_full_name: 'acme/core',
        pr_number: 602,
        base_branch: 'main',
        head_branch: 'fix/broken',
        head_sha: 'cafebabe1234567890',
        title: 'fix: broken test',
        state: 'EJECTED',
        branch_update_count: 0,
        merged_by_queue: false,
        enqueued_at: '2026-12-20T00:11:00Z',
        completed_at: '2026-12-20T00:12:00Z',
      },
    ]
    vi.spyOn(api, 'listQueueHistory').mockResolvedValue({ items: historyItems, total: 2 })
    const revertSpy = vi.spyOn(p2Api, 'revertRepoMerge').mockResolvedValue({
      repo_full_name: 'acme/core',
      base_branch: 'main',
      reverted_sha: 'deadbeef1234567890',
      revert_branch: 'mq-revert-deadbeef',
      revert_commit_sha: '9999aaaa',
      pr_number: 699,
      pr_url: 'https://git.example.com/acme/core/pulls/699',
      title: 'Revert "feat: release v2"',
    })

    const { unmount } = renderWithProviders(<QueueHistoryTable />)

    const revertBtn = await screen.findByTestId('revert-pr-601')
    expect(screen.queryByTestId('revert-pr-602')).not.toBeInTheDocument()

    fireEvent.click(revertBtn)
    const confirmDialog = await screen.findByRole('alertdialog')
    fireEvent.change(within(confirmDialog).getByLabelText('Reason (optional)'), {
      target: { value: 'Regression in checkout' },
    })
    fireEvent.click(within(confirmDialog).getByRole('button', { name: 'Create Revert PR' }))

    await waitFor(() => {
      expect(revertSpy).toHaveBeenCalledWith('acme', 'core', {
        commit_sha: 'aa11bb22cc33dd44ee55',
        pr_number: 601,
        reason: 'Regression in checkout',
      })
    })
    const banner = await screen.findByTestId('created-revert-pr-banner')
    expect(banner).toHaveTextContent('Open Revert PR #699')

    unmount()

    // Also test RepoQueueCard "Revert commit" dialog
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: sampleQueues })
    renderWithProviders(<QueuesPage />)

    fireEvent.click(await screen.findByTestId('repo-revert-btn-acme/core'))
    const dlg = await screen.findByTestId('repo-revert-commit-dialog')
    fireEvent.change(within(dlg).getByLabelText('Commit SHA'), { target: { value: '1234abcd' } })
    fireEvent.change(within(dlg).getByLabelText('Original PR Number (optional)'), { target: { value: '700' } })
    fireEvent.change(within(dlg).getByLabelText('Reason (optional)'), { target: { value: 'Emergency rollback' } })
    fireEvent.click(within(dlg).getByRole('button', { name: 'Create Revert PR' }))

    await waitFor(() => {
      expect(revertSpy).toHaveBeenLastCalledWith('acme', 'core', {
        commit_sha: '1234abcd',
        pr_number: 700,
        reason: 'Emergency rollback',
      })
    })
  })

  it('clears live queue search via inline clear button and syncs QueueHistoryTable server sort with URL while resetting page', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['queues.read', 'queues.operate'],
    })
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: sampleQueues })
    const historySpy = vi.spyOn(api, 'listQueueHistory').mockResolvedValue({
      items: [
        {
          id: 'hist-sort-1',
          repo_full_name: 'acme/core',
          pr_number: 801,
          base_branch: 'main',
          head_branch: 'feat/sort',
          head_sha: 'abc1234567890',
          title: 'feat: sortable history item',
          state: 'EJECTED',
          eject_category: 'ci_failed',
          branch_update_count: 2,
          merged_by_queue: false,
          lead_time_sec: 95,
          enqueued_at: '2026-12-20T00:00:00Z',
          completed_at: '2026-12-20T00:10:00Z',
        },
      ],
      total: 40,
    })

    const { unmount } = renderWithProviders(<QueuesPage />, ['/queues?repo=core'])
    const searchInput = await screen.findByLabelText('Search repo, pool, #PR, title, author, or branch...')
    expect(searchInput).toHaveValue('core')
    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }))
    await waitFor(() => {
      expect(searchInput).toHaveValue('')
      expect(screen.getByTestId('wave3-queues-loc')).toHaveTextContent('/queues')
    })
    unmount()

    renderWithProviders(<QueueHistoryTable />, ['/queues?tab=history&page=2'])
    await waitFor(() => {
      expect(historySpy).toHaveBeenCalledWith(
        expect.objectContaining({ sort_by: 'completed', sort_dir: 'desc', offset: 20 }),
      )
    })

    // Clicking Lead Time header sorts descending first (defaultSortDirection: 'desc') and resets page=1
    fireEvent.click(await screen.findByRole('button', { name: /Lead Time/i }))
    await waitFor(() => {
      expect(screen.getByTestId('wave3-queues-loc')).toHaveTextContent(
        '/queues?tab=history&sort_by=duration&sort_dir=desc',
      )
      expect(historySpy).toHaveBeenLastCalledWith(
        expect.objectContaining({ sort_by: 'duration', sort_dir: 'desc', offset: 0 }),
      )
    })
  })
})
