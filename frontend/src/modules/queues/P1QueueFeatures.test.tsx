import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { api, type ActiveBatchView, type QueueItem } from '@/api/client'
import { useUIStore } from '@/stores/uiStore'
import { AnsiLogViewer, parseAnsiSegments } from './AnsiLogViewer'
import { BisectTree, QueueDependencyGraph, SpeculativeTrainGraph } from './BatchTopologyViews'
import { QueueItemDrawer, type QueueInspectTarget } from './QueueItemDrawer'

function makeBatch(overrides: Partial<ActiveBatchView> = {}): ActiveBatchView {
  return {
    id: 'batch-001',
    repo_full_name: 'acme/demo-app',
    base_branch: 'main',
    batch_branch: 'mq/batch-1',
    batch_pr_number: 501,
    batch_head_sha: 'abcdef1234567',
    state: 'WAITING_CI',
    member_prs: [101, 102],
    train_position: 0,
    candidate_kind: 'train',
    created_at: '2026-01-01T00:00:00Z',
    state_entered_at: '2026-01-01T00:05:00Z',
    ...overrides,
  }
}

function makeQueueItem(pr: number, overrides: Partial<QueueItem> = {}): QueueItem {
  return {
    id: `item-${pr}`,
    repo_full_name: 'acme/demo-app',
    pr_number: pr,
    base_branch: 'main',
    head_branch: `feat/pr-${pr}`,
    head_sha: '1234567890abcdef',
    title: `Feature PR #${pr}`,
    state: 'WAITING_CI',
    priority_weight: 100,
    branch_update_count: 0,
    enqueued_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:02:00Z',
    ...overrides,
  }
}

describe('P1 Queue visualizations, ANSI logs, and QueueItemDrawer', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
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
      capabilities: ['queues.read', 'queues.operate'],
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('parses ANSI SGR escape sequences and expands/collapses AnsiLogViewer', () => {
    const esc = String.fromCharCode(0x1b)
    const segments = parseAnsiSegments(`normal ${esc}[31;1mFAIL${esc}[0m ok`)
    expect(segments).toHaveLength(3)
    expect(segments[1]?.text).toBe('FAIL')
    expect(segments[1]?.className).toContain('font-semibold')
    expect(segments[1]?.className).toContain('app-danger')

    render(
      <AnsiLogViewer
        locale="en"
        defaultExpanded={false}
        job={{
          id: 42,
          name: 'ci / unit-tests',
          conclusion: 'failure',
          log_tail: `${esc}[31mAssertion failed${esc}[0m`,
        }}
      />,
    )

    const toggle = screen.getByRole('button', { expanded: false })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('Assertion failed')).toBeInTheDocument()
  })

  it('renders SpeculativeTrainGraph, BisectTree, and QueueDependencyGraph with stacks API', async () => {
    vi.spyOn(api, 'listRepoStacks').mockResolvedValue({
      repo_full_name: 'acme/demo-app',
      stacks: [
        {
          id: 'stack-1',
          repo_full_name: 'acme/demo-app',
          root_base_branch: 'main',
          tip_pr_number: 202,
          member_prs: [201, 202],
          state: 'ACTIVE',
          created_at: '2026-01-01T00:00:00Z',
          updated_at: '2026-01-01T00:05:00Z',
        },
      ],
    })
    const onInspect = vi.fn()
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const batches = [
      makeBatch({ id: 'batch-t0', train_position: 0, member_prs: [101] }),
      makeBatch({ id: 'batch-t1', train_position: 1, parent_batch_id: 'batch-t0', member_prs: [102] }),
      makeBatch({
        id: 'batch-b1',
        candidate_kind: 'bisect',
        bisect_parent_id: 'batch-t0',
        bisect_side: 'left',
        bisect_depth: 1,
        member_prs: [103],
      }),
    ]

    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <SpeculativeTrainGraph repo="acme/demo-app" batches={batches} locale="en" onInspectPR={onInspect} />
          <BisectTree repo="acme/demo-app" batches={batches} locale="en" onInspectPR={onInspect} />
          <QueueDependencyGraph
            repo="acme/demo-app"
            items={[makeQueueItem(202, { depends_on: [201] })]}
            locale="en"
            onInspectPR={onInspect}
          />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    expect(screen.getByTestId('speculative-train-graph')).toBeInTheDocument()
    expect(screen.getByTestId('bisect-tree')).toBeInTheDocument()
    expect(await screen.findByText('#202 waits on #201')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '#101' }))
    expect(onInspect).toHaveBeenCalledWith('acme/demo-app', 101)
  })

  it('supports j/k keyboard stepping and contextual hold/unhold/dequeue controls in QueueItemDrawer', async () => {
    const diagSpy = vi.spyOn(api, 'getQueueItemDiagnostics').mockResolvedValue({
      attempt_id: 'att-101',
      repo_full_name: 'acme/demo-app',
      pr_number: 101,
      state: 'WAITING_CI',
      reason: 'checks_running',
      observed_at: '2026-01-01T00:05:00Z',
      waiting_for_runner: false,
      next_action: 'inspect_ci',
      held: false,
      pool: { name: 'default', active: 2, max_active: 4 },
      failed_jobs: [],
      evidence: [],
    })
    const holdSpy = vi.spyOn(api, 'holdItem').mockResolvedValue({ ok: true, message: 'held' })
    const unholdSpy = vi.spyOn(api, 'unholdItem').mockResolvedValue({ ok: true, message: 'unheld' })
    const dequeueSpy = vi.spyOn(api, 'dequeueItem').mockResolvedValue({ ok: true, message: 'dequeued' })

    const targets: QueueInspectTarget[] = [
      { repo: 'acme/demo-app', pr: 101, item: makeQueueItem(101) },
      {
        repo: 'acme/demo-app',
        pr: 102,
        item: makeQueueItem(102, { held: true, hold_reason: 'DBA sign-off required' }),
      },
    ]
    const onSelect = vi.fn()
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    const { rerender } = render(
      <TooltipProvider>
        <MemoryRouter>
          <QueryClientProvider client={client}>
            <QueueItemDrawer
              target={targets[0]}
              allTargets={targets}
              onSelectTarget={onSelect}
              onEject={vi.fn()}
              onRefresh={vi.fn()}
            />
          </QueryClientProvider>
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(await screen.findByText('Queue Item #101')).toBeInTheDocument()
    expect(await screen.findByText(/2 \/ 4 active slots/)).toBeInTheDocument()

    fireEvent.keyDown(window, { key: 'j' })
    expect(onSelect).toHaveBeenCalledWith(targets[1])

    // Non-held item shows Hold (not Unhold)
    expect(screen.queryByRole('button', { name: 'Unhold' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Hold' }))
    await waitFor(() => expect(holdSpy).toHaveBeenCalledWith('acme', 'demo-app', 101))

    fireEvent.click(screen.getByRole('button', { name: 'Dequeue' }))
    const alertDialog = await screen.findByRole('alertdialog')
    const confirmBtns = alertDialog.querySelectorAll('button')
    fireEvent.click(confirmBtns[confirmBtns.length - 1])
    await waitFor(() => expect(dequeueSpy).toHaveBeenCalledWith('acme', 'demo-app', 101))

    // Held item displays Held badge + hold_reason and toggles to Unhold button
    diagSpy.mockResolvedValueOnce({
      attempt_id: 'att-102',
      repo_full_name: 'acme/demo-app',
      pr_number: 102,
      state: 'QUEUED',
      reason: 'unknown',
      observed_at: '2026-01-01T00:05:00Z',
      held: true,
      hold_reason: 'DBA sign-off required',
      next_action: 'inspect_events',
      failed_jobs: [],
      evidence: [],
    })
    rerender(
      <TooltipProvider>
        <MemoryRouter>
          <QueryClientProvider client={client}>
            <QueueItemDrawer
              target={targets[1]}
              allTargets={targets}
              onSelectTarget={onSelect}
              onEject={vi.fn()}
              onRefresh={vi.fn()}
            />
          </QueryClientProvider>
        </MemoryRouter>
      </TooltipProvider>,
    )
    expect(await screen.findByTestId('drawer-held-badge')).toBeInTheDocument()
    expect(screen.getByText(/DBA sign-off required/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Hold' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Unhold' }))
    await waitFor(() => expect(unholdSpy).toHaveBeenCalledWith('acme', 'demo-app', 102))
  })
})
