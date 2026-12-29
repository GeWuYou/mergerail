import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { WorkbenchProviders } from '@gewuyou/gkit-ui'
import { api, type GlobalPolicy, type PolicySimulationResponse } from '@/api/client'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { PoliciesPage } from './PoliciesPage'
import { PolicySimulationDiffPanel } from './PolicySimulationDiffPanel'

function makeGlobalPolicy(overrides: Partial<GlobalPolicy> = {}): GlobalPolicy {
  return {
    version: 7,
    enabled: true,
    dry_run: false,
    enrollment_mode: 'label',
    merge_method: 'squash',
    update_style: 'merge',
    delete_branch_after_merge: 'repo_default',
    required_checks_mode: 'branch_protection',
    on_active_push: 'reverify',
    max_active_push_retries: 2,
    ci_appear_timeout_sec: 120,
    ci_timeout_min: 30,
    reconcile_active_sec: 10,
    reconcile_idle_sec: 60,
    cancel_superseded_main_ci: true,
    superseded_main_workflows: [],
    hold_labels: ['wip'],
    labels: { queue: 'merge-queue', failed: 'merge-queue:failed' },
    priority_weights: { 'priority/urgent': 0 },
    repo_allowlist: ['acme/*'],
    repo_denylist: [],
    batch_enabled: false,
    batch_max_size: 3,
    batch_min_wait_sec: 15,
    batch_fallback_strategy: 'bisect',
    batch_commit_style: 'merge',
    ...overrides,
  }
}

function makeSim(policyOverrides: Partial<GlobalPolicy>): PolicySimulationResponse {
  return {
    repo_full_name: 'acme/app',
    base_branch: 'main',
    freeze_active: false,
    open_prs_evaluated: 1,
    effective_policy: makeGlobalPolicy(policyOverrides),
    provenance: [
      { field: 'auto_pause_on_red_main', value: Boolean(policyOverrides.auto_pause_on_red_main), source: 'draft' },
    ],
    eligible_prs: [],
    rejected_prs: [],
    batch_preview: [],
  }
}

describe('Wave 3 Policies: AppTextDiff, Wave 3 Global & RepoOverride controls, and AppKeyValueEditor', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['policies.read', 'policies.write', 'repos.read'],
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('renders AppTextDiff in PolicySimulationDiffPanel and switches between Unified and Split modes', () => {
    const t = getMessages('en')
    render(
      <WorkbenchProviders locale="en">
        <PolicySimulationDiffPanel
          baseline={makeSim({ auto_pause_on_red_main: false, max_preemptions_per_pr: 0 })}
          draft={makeSim({ auto_pause_on_red_main: true, max_preemptions_per_pr: 3 })}
          t={t}
        />
      </WorkbenchProviders>,
    )

    const diffBox = screen.getByTestId('policy-simulation-text-diff')
    const textDiffRoot = diffBox.querySelector('[data-slot="text-diff"]')
    expect(textDiffRoot).toHaveAttribute('data-diff-mode', 'unified')
    expect(diffBox).toHaveTextContent('"auto_pause_on_red_main": true')
    expect(diffBox).toHaveTextContent('"max_preemptions_per_pr": 3')

    fireEvent.click(within(diffBox).getByRole('button', { name: 'Split' }))
    expect(textDiffRoot).toHaveAttribute('data-diff-mode', 'split')
  })

  it('edits and saves all Wave 3 GlobalPolicy fields and CODEOWNERS/author AppKeyValueEditor entries', async () => {
    vi.spyOn(api, 'getGlobalPolicy').mockResolvedValue(makeGlobalPolicy())
    vi.spyOn(api, 'listPools').mockResolvedValue({ pools: [] })
    vi.spyOn(api, 'listRepoOverrides').mockResolvedValue({ overrides: [] })
    vi.spyOn(api, 'listRepos').mockResolvedValue({ repos: [] })
    const updateGlobalSpy = vi.spyOn(api, 'updateGlobalPolicy').mockImplementation(async (p) => p)

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <WorkbenchProviders locale="en">
        <MemoryRouter initialEntries={['/policies']}>
          <QueryClientProvider client={client}>
            <PoliciesPage />
          </QueryClientProvider>
        </MemoryRouter>
      </WorkbenchProviders>,
    )

    const wave3Card = await screen.findByTestId('global-policy-wave3-section')
    expect(wave3Card).toBeInTheDocument()

    // Commit Status
    fireEvent.click(screen.getByRole('switch', { name: 'Publish PR Commit Status' }))
    fireEvent.change(screen.getByLabelText('Commit Status Context'), { target: { value: 'ci/mergerail' } })

    // Two-Stage CI
    const preEnqueue = screen.getByLabelText('Pre-Enqueue Required Checks')
    fireEvent.change(preEnqueue, { target: { value: 'lint, unit' } })
    fireEvent.blur(preEnqueue)
    const queueChecks = screen.getByLabelText('Queue Verification Checks')
    fireEvent.change(queueChecks, { target: { value: 'e2e, integration' } })
    fireEvent.blur(queueChecks)

    // CODEOWNERS Approval & team member AppKeyValueEditor
    fireEvent.click(screen.getByRole('switch', { name: 'Require CODEOWNERS Approval' }))
    fireEvent.click(screen.getByRole('switch', { name: 'Dismiss Stale Approvals on Head Change' }))
    const teamEditor = screen.getByTestId('global-codeowners-team-editor')
    fireEvent.click(within(teamEditor).getByRole('button', { name: 'Add team mapping' }))
    fireEvent.change(within(teamEditor).getByLabelText('Team (@org/team) 1'), { target: { value: '@org/platform' } })
    fireEvent.change(within(teamEditor).getByLabelText('Members (comma-separated) 1'), {
      target: { value: 'alice, bob' },
    })

    // Red-Main Circuit Breaker
    fireEvent.click(screen.getByRole('switch', { name: 'Auto-Pause on Red Main' }))
    fireEvent.click(screen.getByRole('switch', { name: 'Auto-Resume on Green Main' }))
    const redMainWf = screen.getByLabelText('Monitored Main Workflows')
    fireEvent.change(redMainWf, { target: { value: 'ci.yml' } })
    fireEvent.blur(redMainWf)

    // Starvation Protection
    fireEvent.change(screen.getByLabelText('Priority Aging (sec / point)'), { target: { value: '300' } })
    fireEvent.change(screen.getByLabelText('Max Preemptions per PR'), { target: { value: '4' } })

    // Author Priority Weights via AppKeyValueEditor inside Advanced section
    fireEvent.click(screen.getByTestId('toggle-advanced-policy'))
    const authorEditor = screen.getByTestId('author-priority-weights-editor')
    fireEvent.click(within(authorEditor).getByRole('button', { name: 'Add weight' }))
    fireEvent.change(within(authorEditor).getByLabelText('Author 1'), { target: { value: 'renovate[bot]' } })
    fireEvent.change(within(authorEditor).getByLabelText('Weight 1'), { target: { value: '95' } })

    fireEvent.click(screen.getByRole('button', { name: 'Save Global Policy' }))
    await waitFor(() => {
      expect(updateGlobalSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          pr_commit_status_enabled: true,
          pr_commit_status_context: 'ci/mergerail',
          pre_enqueue_required_checks: ['lint', 'unit'],
          queue_required_checks: ['e2e', 'integration'],
          require_codeowners_approval: true,
          dismiss_stale_approvals_on_head_change: true,
          codeowners_team_members: { '@org/platform': ['alice', 'bob'] },
          auto_pause_on_red_main: true,
          auto_resume_on_green_main: true,
          red_main_workflows: ['ci.yml'],
          priority_aging_sec_per_point: 300,
          max_preemptions_per_pr: 4,
          author_priority_weights: { 'renovate[bot]': 95 },
        }),
      )
    })
  })

  it('edits and saves Wave 3 RepoOverride fields in RepoOverrideDrawer', async () => {
    vi.spyOn(api, 'getGlobalPolicy').mockResolvedValue(makeGlobalPolicy())
    vi.spyOn(api, 'listPools').mockResolvedValue({ pools: [] })
    vi.spyOn(api, 'listRepos').mockResolvedValue({ repos: [] })
    vi.spyOn(api, 'listRepoOverrides').mockResolvedValue({
      overrides: [
        {
          repo_full_name: 'acme/core',
          paused: false,
          auto_pause_on_red_main: true,
          require_codeowners_approval: true,
          pr_commit_status_context: 'custom/mq',
          priority_aging_sec_per_point: 120,
          max_preemptions_per_pr: 2,
          codeowners_team_members: { '@org/sec': ['carol'] },
        },
      ],
    })
    const upsertSpy = vi.spyOn(api, 'upsertRepoOverride').mockImplementation(async (_o, _r, ov) => ov)

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <WorkbenchProviders locale="en">
        <MemoryRouter initialEntries={['/policies?tab=repos']}>
          <QueryClientProvider client={client}>
            <PoliciesPage />
          </QueryClientProvider>
        </MemoryRouter>
      </WorkbenchProviders>,
    )

    expect(await screen.findByText('acme/core')).toBeInTheDocument()
    fireEvent.click(screen.getAllByRole('button', { name: 'Edit' })[0])

    const wave3Box = await screen.findByTestId('repo-override-wave3-fields')
    expect(within(wave3Box).getByLabelText('Commit Status Context')).toHaveValue('custom/mq')
    expect(within(wave3Box).getByLabelText('Priority Aging (sec / point)')).toHaveValue(120)
    expect(within(wave3Box).getByLabelText('Max Preemptions per PR')).toHaveValue(2)

    fireEvent.change(within(wave3Box).getByLabelText('Max Preemptions per PR'), { target: { value: '5' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save Repo Override' }))

    await waitFor(() => {
      expect(upsertSpy).toHaveBeenCalledWith(
        'acme',
        'core',
        expect.objectContaining({
          repo_full_name: 'acme/core',
          auto_pause_on_red_main: true,
          require_codeowners_approval: true,
          pr_commit_status_context: 'custom/mq',
          priority_aging_sec_per_point: 120,
          max_preemptions_per_pr: 5,
          codeowners_team_members: { '@org/sec': ['carol'] },
        }),
      )
    })
  })
})
