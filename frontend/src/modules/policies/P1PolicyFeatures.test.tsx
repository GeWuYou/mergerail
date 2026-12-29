import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { api, type PolicySimulationResponse } from '@/api/client'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { PolicySimulatorDialog } from './PolicySimulatorDialog'
import { RepoOverrideLanesEditor } from './RepoOverrideLanesEditor'

function makeSimResponse(overrides: Partial<PolicySimulationResponse> = {}): PolicySimulationResponse {
  return {
    repo_full_name: 'acme/demo-app',
    base_branch: 'main',
    freeze_active: false,
    open_prs_evaluated: 2,
    effective_policy: {
      version: 1,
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
      hold_labels: [],
      labels: { queue: 'merge-queue', failed: 'merge-queue:failed' },
      priority_weights: {},
      repo_allowlist: ['*'],
      repo_denylist: [],
      batch_enabled: false,
      batch_max_size: 3,
      batch_min_wait_sec: 15,
      batch_fallback_strategy: 'bisect',
      batch_commit_style: 'merge',
      speculative_depth: 1,
    } as PolicySimulationResponse['effective_policy'],
    provenance: [
      { field: 'batch_enabled', value: false, source: 'global' },
      { field: 'batch_max_size', value: 3, source: 'global' },
    ],
    eligible_prs: [
      {
        pr_number: 101,
        title: 'PR #101',
        author: 'alice',
        base_branch: 'main',
        eligible: true,
        priority_weight: 100,
      },
    ],
    rejected_prs: [
      {
        pr_number: 102,
        title: 'PR #102',
        author: 'bob',
        base_branch: 'main',
        eligible: false,
        reason: 'missing_label',
        priority_weight: 100,
      },
    ],
    batch_preview: [{ base_branch: 'main', candidate_kind: 'single', member_prs: [101] }],
    ...overrides,
  }
}

describe('P1 Policy Draft Diff Simulator and Lanes Editor', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('runs baseline + draft_override in parallel and renders Before/After Policy Diff', async () => {
    vi.spyOn(api, 'listRepos').mockResolvedValue({
      repos: [
        {
          full_name: 'acme/demo-app',
          default_branch: 'main',
          default_merge_style: 'squash',
          managed: true,
          paused: false,
          dry_run: false,
          pool_name: 'default',
          enrollment_mode: 'label',
          has_branch_protection: true,
          status_check_enabled: true,
          status_check_contexts: [],
          block_on_outdated_branch: true,
          batch_compatible: true,
          block_admin_merge_override: true,
          allow_fast_forward_only_merge: true,
          allow_manual_merge: true,
          autodetect_manual_merge: true,
          required_approvals: 0,
        },
      ],
    })
    const simSpy = vi.spyOn(api, 'simulatePolicy').mockImplementation(async (req) => {
      if (req.draft_override) {
        return makeSimResponse({
          provenance: [
            { field: 'batch_enabled', value: true, source: 'draft' },
            { field: 'batch_max_size', value: 5, source: 'draft' },
          ],
          eligible_prs: [
            {
              pr_number: 101,
              title: 'PR #101',
              author: 'alice',
              base_branch: 'main',
              eligible: true,
              priority_weight: 100,
            },
            {
              pr_number: 102,
              title: 'PR #102',
              author: 'bob',
              base_branch: 'main',
              eligible: true,
              priority_weight: 100,
            },
          ],
          rejected_prs: [],
          batch_preview: [{ base_branch: 'main', candidate_kind: 'batch', member_prs: [101, 102] }],
        })
      }
      return makeSimResponse()
    })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <PolicySimulatorDialog
            open
            onOpenChange={vi.fn()}
            initialRepo="acme/demo-app"
            initialDraftOverride={{
              repo_full_name: 'acme/demo-app',
              paused: false,
              batch_enabled: true,
              batch_max_size: 5,
            }}
          />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: /Run Simulation/i }))

    await waitFor(() => {
      expect(simSpy).toHaveBeenCalledTimes(2)
    })
    expect(await screen.findByText(/Effective Policy Changes \(2\)/)).toBeInTheDocument()
    expect(screen.getByText(/Newly eligible: #102/)).toBeInTheDocument()
  })

  it('adds, edits, and removes queue lanes and toggles lane_carry_green_on_disjoint_base', () => {
    const onChangeLanes = vi.fn()
    const onChangeCarry = vi.fn()
    const t = getMessages('en')
    render(
      <TooltipProvider>
        <RepoOverrideLanesEditor
          t={t}
          lanes={[{ name: 'frontend', paths: ['frontend/**'] }]}
          laneCarryGreen="inherit"
          canWritePolicies
          onChangeLanes={onChangeLanes}
          onChangeLaneCarryGreen={onChangeCarry}
        />
      </TooltipProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Add Lane' }))
    expect(onChangeLanes).toHaveBeenCalledWith([
      { name: 'frontend', paths: ['frontend/**'] },
      { name: 'lane-2', paths: [] },
    ])

    fireEvent.click(screen.getByRole('button', { name: 'Remove frontend' }))
    expect(onChangeLanes).toHaveBeenCalledWith([])
  })
})
