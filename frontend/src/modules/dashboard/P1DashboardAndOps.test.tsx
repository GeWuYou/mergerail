import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { api, type OverviewResponse, type RunnerTopologyResponse, type SystemSettings } from '@/api/client'
import { CreateTokenDialog } from '@/modules/access/CreateTokenDialog'
import { SettingsNotifySection } from '@/modules/settings/SettingsNotifySection'
import { useUIStore } from '@/stores/uiStore'
import { OnboardingWizardCard } from './OnboardingWizardCard'
import { RecommendationsCard } from './RecommendationsCard'
import { RunnerTopologyDrawer } from './RunnerTopologyDrawer'

describe('P1 Dashboard recommendations, onboarding, topology, RBAC token, and legacy notify migration', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('renders RecommendationsCard and 5-step OnboardingWizardCard with dismiss persistence', () => {
    const overview: OverviewResponse = {
      version: '1.0.0',
      forge_type: 'gitea',
      forge_url: 'https://git.example.com',
      bot_login: 'mergerail-bot',
      global_enabled: true,
      global_dry_run: false,
      managed_repos: 0,
      active_heads: 0,
      total_queued: 0,
      merged_24h: 0,
      ejected_24h: 0,
      pools: [],
    }

    render(
      <MemoryRouter>
        <OnboardingWizardCard overview={overview} />
        <RecommendationsCard
          isLoading={false}
          recommendations={[
            {
              code: 'webhook_signature_error',
              severity: 'action',
              title: 'Invalid webhook signatures detected',
              message: 'Verify HMAC secret alignment.',
              suggested_action: 'Inspect webhook diagnostics',
              repo: 'acme/demo-app',
            },
          ]}
        />
      </MemoryRouter>,
    )

    expect(screen.getByTestId('onboarding-wizard')).toBeInTheDocument()
    expect(screen.getByText('1 / 5 completed')).toBeInTheDocument()
    expect(screen.getByTestId('recommendations-cards')).toHaveTextContent('Invalid webhook signatures detected')

    fireEvent.click(screen.getByRole('button', { name: 'Dismiss guide' }))
    expect(screen.queryByTestId('onboarding-wizard')).not.toBeInTheDocument()
    expect(window.localStorage.getItem('mq_onboarding_wizard_dismissed_v1')).toBe('true')
  })

  it('renders RunnerTopologyDrawer with repo_backlogs and pool utilization', () => {
    const topology: RunnerTopologyResponse = {
      probe_scope: 'admin',
      observed_at: '2026-01-01T00:00:00Z',
      online_count: 2,
      offline_count: 0,
      stale_count: 0,
      waiting_jobs_total: 3,
      running_jobs_total: 1,
      max_wait_sec: 95,
      repo_backlogs: [{ repo_full_name: 'acme/demo-app', waiting_jobs: 3, running_jobs: 1, max_wait_sec: 95 }],
      label_backlogs: [],
      runners: [
        {
          id: 1,
          name: 'linux-runner-01',
          scope: 'global',
          status: 'online',
          busy: true,
          online: true,
          stale: false,
          ephemeral: false,
          observed_only: false,
          labels: ['ubuntu-latest'],
        },
      ],
    }

    render(
      <TooltipProvider>
        <RunnerTopologyDrawer
          open
          onOpenChange={vi.fn()}
          topology={topology}
          pools={[
            {
              name: 'default',
              max_active: 4,
              active_count: 2,
              queued_count: 1,
              enabled: true,
              repo_patterns: ['*'],
            },
          ]}
        />
      </TooltipProvider>,
    )

    expect(screen.getByTestId('runner-topology-drawer')).toBeInTheDocument()
    expect(screen.getByText('acme/demo-app')).toBeInTheDocument()
    expect(screen.getByText('linux-runner-01')).toBeInTheDocument()
    expect(screen.getByText('2 / 4')).toBeInTheDocument()
  })

  it('supports custom RBAC roles and granular capabilities in CreateTokenDialog', async () => {
    vi.spyOn(api, 'fetchRoles').mockResolvedValue({
      roles: [
        {
          id: 'r-custom',
          slug: 'release-bot',
          name: 'Release Bot',
          description: 'Custom role',
          is_system: false,
          rank: 2,
          permissions: ['queues.read', 'queues.operate'],
          user_count: 0,
          created_at: '2026-01-01T00:00:00Z',
          updated_at: '2026-01-01T00:00:00Z',
        },
      ],
    })
    vi.spyOn(api, 'fetchPermissions').mockResolvedValue({
      permissions: [
        { key: 'queues.read', domain: 'queues', description: '', is_destructive: false },
        { key: 'queues.operate', domain: 'queues', description: '', is_destructive: true },
      ],
    })
    const createSpy = vi.spyOn(api, 'createAPIToken').mockResolvedValue({
      token: {
        id: 'tok-1',
        name: 'custom-cap-bot',
        user_id: 'u1',
        username: 'admin',
        role: 'admin',
        scopes: ['queues.read'],
        token_prefix: 'mrk_abc',
        created_at: '2026-01-01T00:00:00Z',
      },
      plain_token: 'mrk_abc_secret',
    })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <CreateTokenDialog open onOpenChange={vi.fn()} isAdmin isOperatorOrAbove origin="http://localhost:8090" />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    await screen.findByTestId('create-token-dialog')
    fireEvent.change(screen.getByLabelText('Token Name'), { target: { value: 'custom-cap-bot' } })
    const scopeSelect = screen.getByRole('combobox', { name: /Scope/i })
    fireEvent.click(scopeSelect)
    fireEvent.click(await screen.findByRole('option', { name: 'Custom Granular Capabilities' }))

    const capCheckbox = await screen.findByRole('checkbox', { name: 'queues.read' })
    fireEvent.click(capCheckbox)

    fireEvent.click(screen.getByRole('button', { name: 'Generate API Token' }))
    await waitFor(() => {
      expect(createSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'custom-cap-bot',
          scopes: ['queues.read'],
        }),
      )
    })
  })

  it('shows legacy deprecation banner and migrates webhook into a generic_webhook notification channel', async () => {
    const migrateSpy = vi.spyOn(api, 'migrateLegacyNotificationChannel').mockResolvedValue({
      channel: {
        id: 'ch-1',
        name: 'Migrated Legacy Webhook',
        kind: 'generic_webhook',
        enabled: true,
        target_url: 'https://hooks.example.com/mergerail',
        has_secret: true,
        config: {},
        events: ['pr_ejected'],
        repo_patterns: [],
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      },
      settings_version: 5,
    })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const form = {
      notify_webhook_url: 'https://hooks.example.com/mergerail',
      notify_events: ['pr_ejected'],
    } as SystemSettings

    render(
      <QueryClientProvider client={client}>
        <SettingsNotifySection
          form={form}
          savedWebhookUrl="https://hooks.example.com/mergerail"
          locale="en"
          secretConfigured
          secretInput=""
          clearSecret={false}
          notifyTestResult={null}
          notifyTestPending={false}
          onChangeUrl={vi.fn()}
          onChangeSecretInput={vi.fn()}
          onChangeClearSecret={vi.fn()}
          onToggleEvent={vi.fn()}
          onTestNotify={vi.fn()}
        />
      </QueryClientProvider>,
    )

    expect(screen.getByTestId('legacy-notify-deprecation-banner')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Migrate to Notification Channels' }))
    const confirmBtn = await screen.findByRole('button', { name: 'Migrate & Disable Legacy' })
    fireEvent.click(confirmBtn)
    await waitFor(() => {
      expect(migrateSpy).toHaveBeenCalledWith({
        name: 'Migrated Legacy Webhook',
      })
    })
  })
})
