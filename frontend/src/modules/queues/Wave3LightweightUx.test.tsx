import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { WorkbenchProviders } from '@gewuyou/gkit-ui'
import { api, type GlobalPolicy, type RepoQueueView } from '@/api/client'
import { p2Api } from '@/api/p2'
import { FlakyJobsCard } from '@/modules/dashboard/FlakyJobsCard'
import { QuarantinedChecksEditor } from '@/modules/policies/QuarantinedChecksEditor'
import { useUIStore } from '@/stores/uiStore'
import { QueueItemDrawer } from './QueueItemDrawer'
import { QueuesPage } from './QueuesPage'

function wrap(ui: React.ReactNode, initialEntries = ['/queues']) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <WorkbenchProviders locale="en">
      <MemoryRouter initialEntries={initialEntries}>
        <QueryClientProvider client={client}>{ui}</QueryClientProvider>
      </MemoryRouter>
    </WorkbenchProviders>,
  )
}

const sampleQueues: RepoQueueView[] = [
  {
    repo_full_name: 'acme/core',
    pool_name: 'fast-ci',
    paused: true,
    red_main_paused: true,
    red_main_failed_sha: 'deadbeef123456',
    red_main_failed_url: 'https://git.example.com/acme/core/commit/deadbeef123456',
    dry_run: false,
    enrollment_mode: 'label',
    active_head: {
      id: '0195b4e2-3d9a-7000-8000-000000000701',
      repo_full_name: 'acme/core',
      pr_number: 701,
      base_branch: 'main',
      head_branch: 'feat/alice-pr',
      head_sha: 'aaaa11112222',
      title: 'feat: alice auth refactor',
      author: 'alice',
      state: 'WAITING_CI',
      priority_weight: 10,
      enqueued_at: '2026-12-20T00:00:00Z',
      updated_at: '2026-12-20T00:01:00Z',
    },
    items: [
      {
        id: '0195b4e2-3d9a-7000-8000-000000000702',
        repo_full_name: 'acme/core',
        pr_number: 702,
        base_branch: 'main',
        head_branch: 'fix/bob-cache',
        head_sha: 'bbbb11112222',
        title: 'fix: bob cache key',
        author: 'bob',
        state: 'QUEUED',
        held: true,
        hold_reason: 'Held for release',
        priority_weight: 50,
        enqueued_at: '2026-12-20T00:02:00Z',
        updated_at: '2026-12-20T00:03:00Z',
      },
      {
        id: '0195b4e2-3d9a-7000-8000-000000000703',
        repo_full_name: 'acme/core',
        pr_number: 703,
        base_branch: 'main',
        head_branch: 'feat/alice-docs',
        head_sha: 'cccc11112222',
        title: 'docs: alice readme',
        author: 'alice',
        state: 'QUEUED',
        held: false,
        priority_weight: 80,
        enqueued_at: '2026-12-20T00:04:00Z',
        updated_at: '2026-12-20T00:05:00Z',
      },
    ],
  },
]

describe('Wave 3 Lightweight Personal-Use UX Features', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      user: {
        id: '0195b4e2-3d9a-7000-8000-000000000999',
        username: 'alice',
        display_name: 'Alice',
        role: 'admin',
        source: 'gitea_oauth',
        disabled: false,
        created_at: '2026-12-01T00:00:00Z',
      },
      capabilities: ['dashboard.read', 'queues.read', 'queues.operate', 'policies.read', 'policies.write'],
    })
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
    vi.spyOn(api, 'listQueueHistory').mockResolvedValue({
      items: [
        {
          id: '0195b4e2-3d9a-7000-8000-000000000801',
          repo_full_name: 'acme/core',
          pr_number: 699,
          base_branch: 'main',
          head_branch: 'feat/recent',
          head_sha: 'aaaa0000',
          merge_commit_sha: 'deadbeef123456',
          title: 'feat: recent release',
          state: 'MERGED',
          branch_update_count: 0,
          merged_by_queue: true,
          enqueued_at: '2026-12-20T00:00:00Z',
          completed_at: '2026-12-20T00:10:00Z',
        },
      ],
      total: 1,
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('supports My PRs view, PR#/title/author/branch live search, Select-All Waiting, and smart-disabled Hold/Unhold', async () => {
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: sampleQueues })
    wrap(<QueuesPage />)

    // Red-Main incident banner renders failing commit link & 1-click actions
    const banner = await screen.findByTestId('red-main-incident-banner')
    expect(within(banner).getByTestId('red-main-failed-link')).toHaveAttribute(
      'href',
      'https://git.example.com/acme/core/commit/deadbeef123456',
    )

    // "My PRs" filters to author === 'alice' (#701 and #703, hiding bob's #702)
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-view-mine'))
    await waitFor(() => {
      expect(screen.getByText('docs: alice readme')).toBeInTheDocument()
      expect(screen.queryByText('fix: bob cache key')).not.toBeInTheDocument()
    })

    // Return to All Queues and search by branch/author/#PR
    fireEvent.click(screen.getByTestId('queue-saved-views-bar-view-all'))
    const searchInput = screen.getByLabelText('Search repo, pool, #PR, title, author, or branch...')
    fireEvent.change(searchInput, { target: { value: 'fix/bob-cache' } })
    await waitFor(() => {
      expect(screen.getByText('fix: bob cache key')).toBeInTheDocument()
      expect(screen.queryByText('docs: alice readme')).not.toBeInTheDocument()
    })
    fireEvent.change(searchInput, { target: { value: '' } })

    // Selecting ONLY held item #702 disables Hold and enables Unhold
    const cb702 = await screen.findByRole('checkbox', { name: 'Select acme/core #702 for bulk triage' })
    fireEvent.click(cb702)
    const dock = await screen.findByTestId('live-queue-bulk-dock')
    expect(within(dock).getByRole('button', { name: 'Hold' })).toBeDisabled()
    expect(within(dock).getByRole('button', { name: 'Unhold' })).toBeEnabled()

    // Select-all waiting selects both #702 (held) and #703 (unheld) -> enables BOTH Hold and Unhold
    fireEvent.click(screen.getByTestId('select-all-waiting-acme/core'))
    await waitFor(() => {
      expect(within(dock).getByRole('button', { name: 'Hold' })).toBeEnabled()
      expect(within(dock).getByRole('button', { name: 'Unhold' })).toBeEnabled()
    })
  })

  it('supports Manual Enqueue PR modal, Priority Weight Quick-Adjust, and Red-Main Revert prefill', async () => {
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: sampleQueues })
    vi.spyOn(p2Api, 'listRepoOpenPulls').mockResolvedValue({
      repo_full_name: 'acme/core',
      pulls: [
        {
          pr_number: 710,
          title: 'feat: brand new PR',
          author: 'alice',
          head_branch: 'feat/new',
          base_branch: 'main',
          head_sha: '9999aaaa',
          draft: false,
          already_queued: false,
        },
      ],
    })
    const enqueueSpy = vi.spyOn(p2Api, 'enqueuePullRequest').mockResolvedValue({ ok: true, message: 'enqueued' })
    const prioritySpy = vi.spyOn(p2Api, 'setPullRequestPriority').mockResolvedValue({ ok: true, message: 'updated' })

    wrap(<QueuesPage />)

    // Manual Enqueue PR modal picking from open PRs
    fireEvent.click(await screen.findByTestId('repo-enqueue-btn-acme/core'))
    const enqueueDlg = await screen.findByTestId('enqueue-pr-dialog')
    fireEvent.click(await within(enqueueDlg).findByTestId('open-pr-option-710'))
    fireEvent.click(within(enqueueDlg).getByRole('button', { name: 'Enqueue PR' }))
    await waitFor(() => expect(enqueueSpy).toHaveBeenCalledWith('acme', 'core', 710))

    // Priority Weight Quick-Adjust dialog
    fireEvent.click(screen.getByTestId('adjust-priority-btn-703'))
    const prioDlg = await screen.findByTestId('priority-weight-dialog')
    fireEvent.click(within(prioDlg).getByTestId('priority-preset-urgent'))
    fireEvent.click(within(prioDlg).getByRole('button', { name: 'Update Priority' }))
    await waitFor(() => expect(prioritySpy).toHaveBeenCalledWith('acme', 'core', 703, { weight: 0, tier: 'urgent' }))

    // Red-Main 1-click Create Revert PR prefills failing commit SHA & shows recent merged picker
    fireEvent.click(screen.getByTestId('red-main-revert-btn-acme/core'))
    const revertDlg = await screen.findByTestId('repo-revert-commit-dialog')
    expect(within(revertDlg).getByLabelText('Commit SHA')).toHaveValue('deadbeef123456')
    expect(await within(revertDlg).findByTestId('revert-recent-merged-picker')).toBeInTheDocument()
  })

  it('renders full Check-Run Matrix with Quarantined badges inside QueueItemDrawer', async () => {
    vi.spyOn(api, 'getQueueItemDiagnostics').mockResolvedValue({
      attempt_id: '0195b4e2-3d9a-7000-8000-000000000701',
      repo_full_name: 'acme/core',
      pr_number: 701,
      state: 'WAITING_CI',
      reason: 'checks_running',
      observed_at: '2026-12-20T00:01:00Z',
      evidence: [],
      next_action: 'inspect_ci',
      check_runs: [
        {
          name: 'e2e-flaky',
          status: 'completed',
          conclusion: 'failure',
          url: 'https://git.example.com/runs/1/jobs/2',
          runner_name: 'runner-02',
          quarantined: true,
        },
        {
          name: 'unit-tests',
          status: 'completed',
          conclusion: 'success',
          runner_name: 'runner-01',
        },
      ],
      failed_jobs: [
        {
          id: 2,
          name: 'e2e-flaky',
          conclusion: 'failure',
          quarantined: true,
          log_tail: 'Error: flaky timeout',
        },
      ],
    })

    wrap(
      <QueueItemDrawer
        target={{ repo: 'acme/core', pr: 701, item: sampleQueues[0].active_head }}
        allTargets={[]}
        onSelectTarget={vi.fn()}
        onEject={vi.fn()}
        onRefresh={vi.fn()}
      />,
    )

    const matrix = await screen.findByTestId('check-runs-matrix')
    expect(within(matrix).getByTestId('check-run-row-0')).toHaveTextContent('e2e-flaky')
    expect(within(matrix).getByTestId('check-run-quarantined-0')).toHaveTextContent('Quarantined')
    expect(within(matrix).getByTestId('check-run-row-1')).toHaveTextContent('unit-tests')
    expect(within(matrix).getByTestId('ansi-log-2')).toBeInTheDocument()
  })

  it('edits QuarantinedChecksEditor rules and triggers 1-click Quarantine from FlakyJobsCard', async () => {
    const onChange = vi.fn()
    const { unmount } = wrap(<QuarantinedChecksEditor checks={[]} canWritePolicies locale="en" onChange={onChange} />)

    fireEvent.change(screen.getByLabelText('Check / Job Name or Glob'), { target: { value: 'e2e-*' } })
    fireEvent.change(screen.getByLabelText('Reason (optional)'), { target: { value: 'Transient timeout' } })
    fireEvent.click(screen.getByTestId('quarantine-editor-submit'))

    expect(onChange).toHaveBeenCalledWith([
      expect.objectContaining({
        name: 'e2e-*',
        reason: 'Transient timeout',
        expires_at: expect.any(String),
      }),
    ])
    unmount()

    vi.spyOn(api, 'getFlakyJobs').mockResolvedValue({
      window: '7d',
      generated_at: '2026-12-20T00:00:00Z',
      jobs: [
        {
          job_name: 'e2e-checkout',
          repo_full_name: 'acme/core',
          retry_count: 4,
          failed_count: 2,
          suggested_glob: 'e2e-checkout*',
          last_seen_at: '2026-12-20T00:00:00Z',
          quarantined: false,
        },
      ],
    })
    const basePolicy = {
      version: 3,
      enabled: true,
      dry_run: false,
      enrollment_mode: 'label',
      merge_method: 'auto',
      update_style: 'merge',
      required_checks_mode: 'branch_protection',
      on_active_push: 'reverify',
      max_active_push_retries: 2,
      ci_appear_timeout_sec: 120,
      ci_timeout_min: 40,
      reconcile_active_sec: 15,
      reconcile_idle_sec: 120,
      cancel_superseded_main_ci: true,
      repo_allowlist: [],
      repo_denylist: [],
      superseded_main_workflows: [],
      labels: { queue: 'merge-queue', failed: 'merge-queue:failed' },
      priority_weights: {},
      quarantined_checks: [],
    } as unknown as GlobalPolicy
    vi.spyOn(api, 'getGlobalPolicy').mockResolvedValue(basePolicy)
    const updateSpy = vi.spyOn(api, 'updateGlobalPolicy').mockResolvedValue(basePolicy)

    wrap(<FlakyJobsCard timeWindow="7d" selectedRepo="" refetchInterval={false} />)
    const trigger = await screen.findByTestId('flaky-quarantine-btn-e2e-checkout')
    fireEvent.pointerDown(trigger)
    fireEvent.click(trigger)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Quarantine 24h' }))

    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          quarantined_checks: [expect.objectContaining({ name: 'e2e-checkout*' })],
        }),
      )
    })
  })
})
