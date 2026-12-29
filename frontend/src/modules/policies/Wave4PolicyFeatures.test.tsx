import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { WorkbenchProviders } from '@gewuyou/gkit-ui'
import { api, type GlobalPolicy, type RepoEffectivePolicyResponse } from '@/api/client'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { LinkRepoDialog } from '@/modules/repos/LinkRepoDialog'
import { EffectivePolicyDrawer } from './EffectivePolicyDrawer'
import { GlobalPolicyCoreCards } from './GlobalPolicyCoreCards'
import { RepoOverrideDrawer } from './RepoOverrideDrawer'
import { useRepoOverrideForm } from './useRepoOverrideForm'

function makeGlobalPolicy(overrides: Partial<GlobalPolicy> = {}): GlobalPolicy {
  return {
    version: 3,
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
    priority_weights: {},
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

function makeEffectivePolicyResponse(): RepoEffectivePolicyResponse {
  return {
    repo_full_name: 'acme/app',
    base_branch: 'main',
    pool_name: 'gpu-pool',
    repo_file_present: true,
    effective_policy: makeGlobalPolicy({ enrollment_mode: 'auto_merge', batch_enabled: true }),
    provenance: [
      { field: 'ci_appear_timeout_sec', value: 120, source: 'default' },
      { field: 'merge_method', value: 'squash', source: 'global' },
      { field: 'batch_enabled', value: true, source: 'repo_file' },
      { field: 'enrollment_mode', value: 'auto_merge', source: 'repo_override' },
    ],
  }
}

function RepoOverrideDrawerHarness() {
  const draft = useRepoOverrideForm()
  return (
    <RepoOverrideDrawer
      open
      onOpenChange={vi.fn()}
      editingRepoName={null}
      draft={draft}
      canWritePolicies
      saving={false}
      locale="en"
      existingOverrides={[]}
      onSubmit={vi.fn()}
      onSimulateDraft={vi.fn()}
    />
  )
}

describe('Wave 4 Policy features: EffectivePolicyDrawer and auto_merge enrollment mode', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['policies.read', 'policies.write', 'repos.read', 'repos.write'],
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('filters provenance by source pill, search query, and Overrides Only toggle, and exposes Edit Repo Override', async () => {
    const getEffectiveSpy = vi.spyOn(api, 'getRepoEffectivePolicy').mockResolvedValue(makeEffectivePolicyResponse())
    const onEditRepoOverride = vi.fn()
    const onClose = vi.fn()
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    render(
      <WorkbenchProviders locale="en">
        <MemoryRouter>
          <QueryClientProvider client={client}>
            <EffectivePolicyDrawer repoFullName="acme/app" onClose={onClose} onEditRepoOverride={onEditRepoOverride} />
          </QueryClientProvider>
        </MemoryRouter>
      </WorkbenchProviders>,
    )

    expect(await screen.findByTestId('effective-policy-row-enrollment_mode')).toBeInTheDocument()
    expect(getEffectiveSpy).toHaveBeenCalledWith('acme', 'app', { include_repo_file: true })
    expect(screen.getByTestId('effective-policy-pool')).toHaveTextContent('Pool: gpu-pool')
    expect(screen.getByTestId('effective-policy-repo-file-status')).toHaveTextContent('.mergerail.toml loaded')

    // Overrides Only hides default fields
    fireEvent.click(screen.getByTestId('effective-policy-overrides-only'))
    expect(screen.queryByTestId('effective-policy-row-ci_appear_timeout_sec')).not.toBeInTheDocument()
    expect(screen.getByTestId('effective-policy-row-enrollment_mode')).toBeInTheDocument()

    // Source pill filter narrows to repo_file only
    fireEvent.click(screen.getByTestId('effective-policy-source-repo_file'))
    expect(screen.getByTestId('effective-policy-row-batch_enabled')).toBeInTheDocument()
    expect(screen.queryByTestId('effective-policy-row-enrollment_mode')).not.toBeInTheDocument()

    // Reset to all + search filter
    fireEvent.click(screen.getByTestId('effective-policy-source-all'))
    fireEvent.change(screen.getByTestId('effective-policy-search'), { target: { value: 'auto_merge' } })
    expect(screen.getByTestId('effective-policy-row-enrollment_mode')).toBeInTheDocument()
    expect(screen.queryByTestId('effective-policy-row-batch_enabled')).not.toBeInTheDocument()

    // Edit Repo Override triggers callback when policies.write is granted
    fireEvent.click(screen.getByTestId('effective-policy-edit-override-btn'))
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(onEditRepoOverride).toHaveBeenCalledWith('acme/app')
  })

  it('hides Edit Repo Override action when user lacks policies.write', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['policies.read'],
    })
    vi.spyOn(api, 'getRepoEffectivePolicy').mockResolvedValue(makeEffectivePolicyResponse())
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    render(
      <WorkbenchProviders locale="en">
        <MemoryRouter>
          <QueryClientProvider client={client}>
            <EffectivePolicyDrawer repoFullName="acme/app" onClose={vi.fn()} />
          </QueryClientProvider>
        </MemoryRouter>
      </WorkbenchProviders>,
    )

    expect(await screen.findByTestId('effective-policy-row-enrollment_mode')).toBeInTheDocument()
    expect(screen.queryByTestId('effective-policy-edit-override-btn')).not.toBeInTheDocument()
  })

  it('exposes auto_merge enrollment mode in GlobalPolicyCoreCards', () => {
    const onChangeForm = vi.fn()
    render(
      <WorkbenchProviders locale="en">
        <GlobalPolicyCoreCards
          form={makeGlobalPolicy()}
          canWritePolicies
          holdLabelsText="wip"
          wfText=""
          allowText="acme/*"
          denyText=""
          t={getMessages('en')}
          onChangeForm={onChangeForm}
          onChangeHoldLabels={vi.fn()}
          onChangeWf={vi.fn()}
          onChangeAllow={vi.fn()}
          onChangeDeny={vi.fn()}
        />
      </WorkbenchProviders>,
    )

    fireEvent.click(screen.getByRole('combobox', { name: 'PR Enrollment Mode' }))
    const option = screen.getByRole('option', { name: /auto_merge/i })
    expect(option).toBeInTheDocument()
    fireEvent.click(option)
    expect(onChangeForm).toHaveBeenCalledWith(expect.objectContaining({ enrollment_mode: 'auto_merge' }))
  })

  it('exposes auto_merge enrollment mode in RepoOverrideDrawer', async () => {
    vi.spyOn(api, 'listRepos').mockResolvedValue({ repos: [] })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <WorkbenchProviders locale="en">
        <MemoryRouter>
          <QueryClientProvider client={client}>
            <RepoOverrideDrawerHarness />
          </QueryClientProvider>
        </MemoryRouter>
      </WorkbenchProviders>,
    )

    fireEvent.click(screen.getByRole('combobox', { name: 'PR Enrollment Mode' }))
    expect(await screen.findByRole('option', { name: /auto_merge/i })).toBeInTheDocument()
  })

  it('exposes auto_merge enrollment mode in LinkRepoDialog and submits it cleanly', async () => {
    vi.spyOn(api, 'listAvailableRepos').mockResolvedValue({
      bot_login: 'mr-bot',
      oauth_token_available: true,
      repos: [],
    })
    vi.spyOn(api, 'listPools').mockResolvedValue({ pools: [] })
    const linkSpy = vi.spyOn(api, 'linkRepo').mockResolvedValue({
      ok: true,
      repo_full_name: 'acme/app',
      managed: true,
      bot_collaborator_granted: true,
      labels_created: [],
      batch_prerequisites_enabled: false,
      warnings: [],
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    render(
      <WorkbenchProviders locale="en">
        <MemoryRouter>
          <QueryClientProvider client={client}>
            <LinkRepoDialog open onOpenChange={vi.fn()} onLinked={vi.fn()} />
          </QueryClientProvider>
        </MemoryRouter>
      </WorkbenchProviders>,
    )

    fireEvent.change(screen.getByLabelText(/Or enter repository/i), { target: { value: 'acme/app' } })
    fireEvent.click(screen.getByRole('combobox', { name: /Enrollment Mode/i }))
    fireEvent.click(await screen.findByRole('option', { name: /auto_merge/i }))
    fireEvent.click(screen.getByRole('button', { name: /Link Repository/i }))

    await waitFor(() =>
      expect(linkSpy).toHaveBeenCalledWith('acme', 'app', expect.objectContaining({ enrollment_mode: 'auto_merge' })),
    )
  })
})
