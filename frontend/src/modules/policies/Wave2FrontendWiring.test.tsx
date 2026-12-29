import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { api, type PolicyRule, type SystemSettingsResponse, type UserProfile } from '@/api/client'
import { p2Api } from '@/api/p2'
import { getMessages } from '@/locales'
import { AccessUsersTab } from '@/modules/access/AccessUsersTab'
import { QueueHistoryTable } from '@/modules/queues/QueueHistoryTable'
import { QueuesPage } from '@/modules/queues/QueuesPage'
import { ChatOpsStatusCard } from '@/modules/settings/ChatOpsStatusCard'
import { OffsiteBackupsCard } from '@/modules/settings/OffsiteBackupsCard'
import { SettingsDiagnosticsSection } from '@/modules/settings/SettingsDiagnosticsSection'
import { SettingsMaintenanceSection } from '@/modules/settings/SettingsSecurityMaintenanceSections'
import { useUIStore } from '@/stores/uiStore'
import { PolicyRulesDryRunDialog } from './PolicyRulesDryRunDialog'
import { PolicyRulesEditor } from './RepoOverrideRulesEditor'

function LocationControls() {
  const loc = useLocation()
  const navigate = useNavigate()
  return (
    <>
      <div data-testid="test-loc">{`${loc.pathname}${loc.search}`}</div>
      <button type="button" data-testid="sim-back-btn" onClick={() => navigate('/queues')}>
        Back
      </button>
    </>
  )
}

function wrap(ui: React.ReactNode, initialEntries = ['/']) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return (
    <TooltipProvider>
      <MemoryRouter initialEntries={initialEntries}>
        <QueryClientProvider client={client}>{ui}</QueryClientProvider>
      </MemoryRouter>
    </TooltipProvider>
  )
}

describe('Wave 2 frontend wiring and hardening regressions', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['queues.read', 'queues.operate', 'users.manage', 'policies.write'],
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('reorders rules via Move Up / Move Down and evaluates draft rules with explicit codeowners[]', async () => {
    const onChange = vi.fn()
    const rules: PolicyRule[] = [
      { name: 'first', enabled: true, match: { base_branches: ['main'] }, actions: { lane: 'a' } },
      { name: 'second', enabled: true, match: { paths: ['auth/**'] }, actions: { lane: 'b' } },
    ]
    render(wrap(<PolicyRulesEditor rules={rules} canWritePolicies t={getMessages('en')} onChangeRules={onChange} />))

    fireEvent.click(screen.getByRole('button', { name: 'Move up second' }))
    expect(onChange).toHaveBeenCalledTimes(1)
    const reordered = onChange.mock.calls[0]?.[0] as PolicyRule[]
    expect(reordered.map((r) => r.name)).toEqual(['second', 'first'])

    const evalSpy = vi.spyOn(p2Api, 'evaluatePolicyRules').mockResolvedValue({
      matched_rules: ['second'],
      explanations: [],
      extra_approvals: 0,
      required_checks: [],
      auto_hold: false,
      resolved_codeowners: ['@org/sec'],
    })
    render(wrap(<PolicyRulesDryRunDialog open onOpenChange={vi.fn()} draftRules={rules} />))
    expect(screen.getByTestId('policy-rules-draft-banner')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText(/Explicit CODEOWNERS/i), { target: { value: '@org/sec, @alice' } })
    fireEvent.click(screen.getByTestId('run-rules-eval-btn'))
    await waitFor(() =>
      expect(evalSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          rules,
          codeowners: ['@org/sec', '@alice'],
        }),
      ),
    )
  })

  it('renders HA/Storage/OTel diagnostics card and gates SQLite-only UI on postgres', () => {
    vi.spyOn(api, 'listWebhookDeliveries').mockResolvedValue({ deliveries: [], total: 0 })
    const listOffsiteSpy = vi.spyOn(p2Api, 'listOffsiteBackups').mockResolvedValue({
      status: { enabled: false, retention_count: 7, encrypted: false },
      objects: [],
    })
    const listBackupsSpy = vi.spyOn(api, 'listSystemBackups').mockResolvedValue({ backup_dir: '', backups: [] })
    const settings: SystemSettingsResponse = {
      version: 2,
      updated_at: '2026-12-20T00:00:00Z',
      notify_webhook_secret_configured: false,
      forge_type: 'github',
      forge_url: 'https://api.github.com',
      webhook_url: 'https://mr.example.com/webhook',
      oauth_callback_url: 'https://mr.example.com/callback',
      auth_mode: 'oauth',
      sqlite_path: '/var/lib/mergerail/db.sqlite',
      env_pr_status_repos: [],
      storage_driver: 'postgres',
      instance_id: 'node-1',
      is_leader: true,
      leader_id: 'node-1',
      fencing_token: 7,
      lease_expires_at: '2026-12-20T00:01:00Z',
      otel_enabled: true,
      otel_sample_rate: 0.5,
      settings: {
        access_token_ttl_min: 15,
        refresh_token_ttl_days: 14,
        cli_refresh_token_ttl_days: 30,
        default_oauth_role: 'viewer',
        webauthn_enabled: true,
        log_level: 'info',
        webhook_retention_days: 30,
        audit_retention_days: 90,
        security_audit_retention_days: 365,
        update_check_enabled: true,
        update_cleanup_old_artifacts: true,
        update_channel: 'stable',
        notify_webhook_url: '',
        notify_events: [],
      },
    }

    render(
      wrap(
        <>
          <SettingsDiagnosticsSection
            data={settings}
            locale="en"
            copiedKey={null}
            probeResult={null}
            probePending={false}
            onCopy={vi.fn()}
            onProbe={vi.fn()}
          />
          <SettingsMaintenanceSection
            form={settings.settings}
            locale="en"
            storageDriver="postgres"
            backupResult={null}
            backupPending={false}
            onChange={vi.fn()}
            onCreateBackup={vi.fn()}
          />
        </>,
      ),
    )

    expect(screen.getByTestId('ha-storage-otel-card')).toHaveTextContent('PostgreSQL (external HA)')
    expect(screen.getByTestId('ha-storage-otel-card')).toHaveTextContent('#7')
    expect(screen.getByTestId('ha-storage-otel-card')).toHaveTextContent('Enabled (50% sample)')
    expect(screen.queryByText('/var/lib/mergerail/db.sqlite')).not.toBeInTheDocument()
    expect(screen.getByTestId('postgres-backup-notice')).toBeInTheDocument()
    expect(listBackupsSpy).not.toHaveBeenCalled()
    expect(listOffsiteSpy).not.toHaveBeenCalled()
  })

  it('pre-provisions and deletes users in AccessUsersTab', async () => {
    const users: UserProfile[] = [
      {
        id: '0195b4e2-3d9a-7000-8000-000000000099',
        username: 'bob',
        display_name: 'Bob',
        role: 'operator',
        source: 'manual',
        disabled: false,
        created_at: '2026-12-01T00:00:00Z',
      },
    ]
    vi.spyOn(api, 'fetchRoles').mockResolvedValue({
      roles: [
        {
          id: '0195b4e2-3d9a-7000-8000-000000000010',
          slug: 'viewer',
          name: 'Viewer',
          description: '',
          rank: 10,
          is_system: true,
          user_count: 0,
          permissions: [],
          created_at: '2026-12-01T00:00:00Z',
          updated_at: '2026-12-01T00:00:00Z',
        },
        {
          id: '0195b4e2-3d9a-7000-8000-000000000011',
          slug: 'operator',
          name: 'Operator',
          description: '',
          rank: 20,
          is_system: true,
          user_count: 1,
          permissions: [],
          created_at: '2026-12-01T00:00:00Z',
          updated_at: '2026-12-01T00:00:00Z',
        },
      ],
    })
    const createSpy = vi.spyOn(api, 'createUser').mockResolvedValue({
      id: '0195b4e2-3d9a-7000-8000-000000000100',
      username: 'alice',
      display_name: 'Alice',
      role: 'viewer',
      source: 'manual',
      disabled: false,
      created_at: '2026-12-20T00:00:00Z',
    })
    const deleteSpy = vi.spyOn(api, 'deleteUser').mockResolvedValue({ ok: true, message: 'deleted' })

    render(wrap(<AccessUsersTab users={users} isLoading={false} />))

    fireEvent.click(screen.getByTestId('create-user-btn'))
    fireEvent.change(await screen.findByLabelText('Username'), { target: { value: 'alice' } })
    fireEvent.change(screen.getByLabelText('Display Name (optional)'), { target: { value: 'Alice' } })
    fireEvent.click(screen.getByTestId('create-user-submit-btn'))
    await waitFor(() =>
      expect(createSpy).toHaveBeenCalledWith(expect.objectContaining({ username: 'alice', role: 'viewer' })),
    )

    fireEvent.click(screen.getByTestId('delete-user-bob'))
    const alert = await screen.findByRole('alertdialog')
    const btns = alert.querySelectorAll('button')
    fireEvent.click(btns[btns.length - 1])
    await waitFor(() => expect(deleteSpy).toHaveBeenCalledWith('0195b4e2-3d9a-7000-8000-000000000099'))
  })

  it('sends server-side eject_category filter in QueueHistoryTable and renders error states in OffsiteBackupsCard & ChatOpsStatusCard', async () => {
    const historySpy = vi.spyOn(api, 'listQueueHistory').mockResolvedValue({ items: [], total: 0 })
    vi.spyOn(p2Api, 'listOffsiteBackups').mockRejectedValue(new Error('s3 unreachable'))
    vi.spyOn(p2Api, 'getChatOpsStatus').mockRejectedValue(new Error('chatops unavailable'))

    render(
      wrap(
        <>
          <QueueHistoryTable initialCategory="ci_failed" />
          <OffsiteBackupsCard locale="en" />
          <ChatOpsStatusCard locale="en" />
        </>,
        ['/queues?tab=history&category=ci_failed'],
      ),
    )

    await waitFor(() =>
      expect(historySpy).toHaveBeenCalledWith(expect.objectContaining({ eject_category: 'ci_failed' })),
    )
    await waitFor(() => {
      expect(screen.getAllByRole('button', { name: 'Retry' }).length).toBeGreaterThanOrEqual(2)
    })
  })

  it('keeps QueuesPage repo filter untouched when inspecting a PR and closes drawer on URL back navigation', async () => {
    vi.spyOn(api, 'listQueues').mockResolvedValue({
      queues: [
        {
          repo_full_name: 'acme/alpha',
          pool_name: 'default',
          paused: false,
          dry_run: false,
          enrollment_mode: 'label',
          active_head: {
            id: '0195b4e2-3d9a-7000-8000-000000000101',
            repo_full_name: 'acme/alpha',
            pr_number: 101,
            base_branch: 'main',
            head_branch: 'feat/a',
            head_sha: 'aaa111',
            title: 'Alpha PR',
            state: 'WAITING_CI',
            priority_weight: 10,
            enqueued_at: '2026-12-20T00:00:00Z',
            updated_at: '2026-12-20T00:01:00Z',
          },
          items: [],
        },
        {
          repo_full_name: 'acme/beta',
          pool_name: 'default',
          paused: false,
          dry_run: false,
          enrollment_mode: 'label',
          items: [],
        },
      ],
    })
    vi.spyOn(api, 'getAnalytics').mockResolvedValue({
      window: '30d',
      bucket_unit: 'day',
      generated_at: '2026-12-20T00:01:00Z',
      summary: {} as never,
      trends: [],
      repos: [],
      ejection_reasons: [],
      webhook: {} as never,
      runtime: {} as never,
    })
    vi.spyOn(api, 'getQueueItemDiagnostics').mockResolvedValue({
      attempt_id: '0195b4e2-3d9a-7000-8000-000000000101',
      repo_full_name: 'acme/alpha',
      pr_number: 101,
      state: 'WAITING_CI',
      reason: 'checks_running',
      observed_at: '2026-12-20T00:01:00Z',
      evidence: [],
      next_action: 'inspect_ci',
      held: false,
    })
    vi.spyOn(api, 'listEvents').mockResolvedValue({ events: [], total: 0 })

    render(
      wrap(
        <>
          <QueuesPage />
          <LocationControls />
        </>,
        ['/queues'],
      ),
    )

    expect(await screen.findByText('acme/alpha')).toBeInTheDocument()
    expect(screen.getByText('acme/beta')).toBeInTheDocument()

    // Clicking Inspect sets inspect_repo & pr without polluting repo search filter or hiding acme/beta.
    fireEvent.click(screen.getByRole('button', { name: /Inspect/i }))
    await waitFor(() => {
      expect(screen.getByTestId('test-loc')).toHaveTextContent('/queues?inspect_repo=acme%2Falpha&pr=101')
    })
    expect(screen.getByText('acme/beta')).toBeInTheDocument()
    expect(screen.getByLabelText('Search repo, pool, #PR, title, author, or branch...')).toHaveValue('')
    expect(await screen.findByTestId('queue-item-drawer-body')).toBeInTheDocument()

    // Simulating browser Back removing pr closes the drawer cleanly.
    fireEvent.click(screen.getByTestId('sim-back-btn'))
    await waitFor(() => {
      expect(screen.queryByTestId('queue-item-drawer-body')).not.toBeInTheDocument()
    })
  })
})
