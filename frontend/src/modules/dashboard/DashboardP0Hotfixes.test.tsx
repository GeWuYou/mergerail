import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { api } from '@/api/client'
import { TooltipProvider } from '@/components/ui/controls'
import { useUIStore } from '@/stores/uiStore'
import { DashboardPage } from './DashboardPage'
import { EjectionBreakdownCard } from './EjectionBreakdownCard'
import { EnginePulseCard } from './EnginePulseCard'
import { FlakyJobsCard } from './FlakyJobsCard'
import { PlatformImpactCard } from './PlatformImpactCard'

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="loc">{`${loc.pathname}${loc.search}`}</div>
}

describe('Dashboard P0 hotfixes', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('PlatformImpactCard clarifies global scope on KPI #5 when repo filter is active and renders error state on failure', () => {
    const { rerender } = render(
      <PlatformImpactCard
        analytics={{
          window: '7d',
          bucket_unit: 'day',
          generated_at: '2026-12-20T00:00:00Z',
          summary: {
            merged_by_queue: 5,
            merged_externally: 1,
            branch_updates: 3,
            ejected_total: 1,
            removed_total: 0,
            enqueued_total: 6,
            cancelled_main_ci: 2,
            automated_actions: 11,
            lead_time_samples: 5,
          },
          trends: [],
          repos: [],
          ejection_reasons: [],
          webhook: { received_24h: 1, accepted_24h: 1, ignored_24h: 0, invalid_sig_24h: 0, failed_24h: 0 },
          runtime: {
            started_at: '2026-12-19T00:00:00Z',
            managed_repos: 3,
            paused_repos: 0,
            unprotected_repos: 0,
            uptime_sec: 100,
          },
        }}
        overview={{
          bot_login: 'bot',
          forge_type: 'gitea',
          forge_url: 'https://forge.example.com',
          global_enabled: true,
          global_dry_run: false,
          active_heads: 1,
          total_queued: 4,
          managed_repos: 3,
          merged_24h: 5,
          ejected_24h: 1,
          uptime_sec: 100,
          version: 'v1.0.0',
          pools: [],
        }}
        isLoading={false}
        selectedRepo="acme/demo-app"
        windowLabel="Last 7d"
      />,
    )

    expect(screen.getByTestId('kpi-live-load-scope')).toHaveTextContent('Global')

    const retry = vi.fn()
    rerender(
      <PlatformImpactCard
        analytics={undefined}
        overview={undefined}
        isLoading={false}
        isError
        onRetry={retry}
        windowLabel="Last 7d"
      />,
    )
    expect(screen.getByRole('alert')).toHaveTextContent('Failed to load data. Please retry.')
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(retry).toHaveBeenCalledTimes(1)
  })

  it('EjectionBreakdownCard supports category drilldown and surfaces query errors instead of healthy empty state', () => {
    const retry = vi.fn()
    const { rerender } = render(
      <MemoryRouter initialEntries={['/']}>
        <EjectionBreakdownCard
          reasons={[{ category: 'ci_failed', count: 3, percentage: 100 }]}
          selectedRepo="acme/demo-app"
          isLoading={false}
        />
        <LocationProbe />
      </MemoryRouter>,
    )

    fireEvent.click(screen.getByRole('button', { name: /CI Check Failed/i }))
    expect(screen.getByTestId('loc')).toHaveTextContent(
      '/queues?tab=history&state=EJECTED&repo=acme%2Fdemo-app&category=ci_failed',
    )

    rerender(
      <MemoryRouter initialEntries={['/']}>
        <EjectionBreakdownCard reasons={[]} selectedRepo="" isLoading={false} isError onRetry={retry} />
      </MemoryRouter>,
    )
    expect(screen.queryByText('Zero ejections in window')).not.toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('Failed to load data. Please retry.')
  })

  it('FlakyJobsCard renders QueryErrorAlert when query fails instead of empty state', async () => {
    vi.spyOn(api, 'getFlakyJobs').mockRejectedValue(new Error('backend down'))
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <FlakyJobsCard timeWindow="7d" selectedRepo="" refetchInterval={60_000} />
      </QueryClientProvider>,
    )

    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to load data. Please retry.')
    expect(screen.queryByText('No flaky CI jobs detected in this window.')).not.toBeInTheDocument()
  })

  it('DashboardPage routes webhook-signature alert link to /settings?section=diagnostics', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: false,
      authenticated: true,
      capabilities: ['dashboard.read', 'queues.read', 'events.read'],
    })
    vi.spyOn(api, 'getOverview').mockResolvedValue({
      bot_login: 'bot',
      forge_type: 'gitea',
      forge_url: 'https://forge.example.com',
      global_enabled: true,
      global_dry_run: false,
      active_heads: 0,
      total_queued: 0,
      managed_repos: 1,
      merged_24h: 0,
      ejected_24h: 0,
      uptime_sec: 100,
      version: 'v1.0.0',
      pools: [],
    })
    vi.spyOn(api, 'getAnalytics').mockResolvedValue({
      window: '7d',
      bucket_unit: 'day',
      generated_at: '2026-12-20T00:00:00Z',
      summary: {
        merged_by_queue: 0,
        merged_externally: 0,
        branch_updates: 0,
        ejected_total: 0,
        removed_total: 0,
        enqueued_total: 0,
        cancelled_main_ci: 0,
        automated_actions: 0,
        lead_time_samples: 0,
      },
      trends: [],
      repos: [],
      ejection_reasons: [],
      webhook: { received_24h: 3, accepted_24h: 1, ignored_24h: 0, invalid_sig_24h: 2, failed_24h: 0 },
      runtime: {
        started_at: '2026-12-19T00:00:00Z',
        managed_repos: 1,
        paused_repos: 0,
        unprotected_repos: 0,
        uptime_sec: 100,
      },
    })
    vi.spyOn(api, 'listQueues').mockResolvedValue({ queues: [] })
    vi.spyOn(api, 'listEvents').mockResolvedValue({ events: [], total: 0 })
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue({
      current_version: 'v1.0.0',
      git_commit: 'abc1234',
      build_time: '2026-12-20T00:00:00Z',
      channel: 'stable',
      check_enabled: false,
      cleanup_old_artifacts: true,
      update_available: false,
      manifest_verified: false,
      executor_mode: 'disabled',
      can_apply: false,
      active_heads: 0,
    })
    vi.spyOn(api, 'listRunners').mockResolvedValue({
      probe_scope: 'unavailable',
      online_count: 0,
      offline_count: 0,
      stale_count: 0,
      waiting_jobs_total: 0,
      running_jobs_total: 0,
      max_wait_sec: 0,
      runners: [],
      label_backlogs: [],
      repo_backlogs: [],
      observed_at: '2026-12-20T00:00:00Z',
    })
    vi.spyOn(api, 'getFlakyJobs').mockResolvedValue({
      window: '7d',
      generated_at: '2026-12-20T00:00:00Z',
      jobs: [],
    })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <MemoryRouter initialEntries={['/']}>
        <TooltipProvider>
          <QueryClientProvider client={client}>
            <DashboardPage />
          </QueryClientProvider>
        </TooltipProvider>
      </MemoryRouter>,
    )

    const diagLink = await screen.findByRole('link', { name: /Open Diagnostics/i })
    expect(diagLink).toHaveAttribute('href', '/settings?section=diagnostics')
  })

  it('EnginePulseCard gates update CTA by system.update capability', async () => {
    const overview = {
      bot_login: 'bot',
      forge_type: 'gitea',
      forge_url: 'https://forge.example.com',
      global_enabled: true,
      global_dry_run: false,
      active_heads: 0,
      total_queued: 0,
      managed_repos: 1,
      merged_24h: 0,
      ejected_24h: 0,
      uptime_sec: 60,
      version: 'v1.0.0',
      pools: [],
    }
    const updateInfo = {
      current_version: 'v1.0.0',
      git_commit: 'abc',
      build_time: '2026-12-20T00:00:00Z',
      channel: 'stable' as const,
      check_enabled: true,
      cleanup_old_artifacts: true,
      update_available: true,
      latest_tag: 'v1.1.0',
      manifest_verified: true,
      executor_mode: 'sidecar' as const,
      can_apply: true,
      active_heads: 0,
    }

    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['dashboard.read'],
    })
    const viewerClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { unmount } = render(
      <QueryClientProvider client={viewerClient}>
        <EnginePulseCard overview={overview} updateInfo={updateInfo} />
      </QueryClientProvider>,
    )
    await waitFor(() => {
      expect(screen.getByText('v1.1.0')).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /Update to v1\.1\.0/i })).not.toBeInTheDocument()
    })
    unmount()

    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['dashboard.read', 'system.update'],
    })
    const adminClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={adminClient}>
        <EnginePulseCard overview={overview} updateInfo={updateInfo} />
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('button', { name: /Update to v1\.1\.0/i })).toBeInTheDocument()
  })
})
