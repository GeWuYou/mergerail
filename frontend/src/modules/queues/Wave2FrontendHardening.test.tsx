import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { api, ApiError, type QueueHistoryItem } from '@/api/client'
import { p2Api } from '@/api/p2'
import { AuthGate } from '@/components/layout/AuthGate'
import { OnboardingWizardCard } from '@/modules/dashboard/OnboardingWizardCard'
import { RecommendationsCard } from '@/modules/dashboard/RecommendationsCard'
import { CsvListInput } from '@/modules/policies/CsvListInput'
import { PolicyRulesDryRunDialog } from '@/modules/policies/PolicyRulesDryRunDialog'
import { SettingsNotifySection } from '@/modules/settings/SettingsNotifySection'
import { useUIStore } from '@/stores/uiStore'
import { parseAnsiSegments, stripAnsi } from './AnsiLogViewer'
import { QueueItemDrawer } from './QueueItemDrawer'
import { RepoQueueCard } from './RepoQueueCard'
import { RevertHistoryConfirmDialog } from './RevertCommitDialog'

function renderWrap(ui: React.ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <TooltipProvider>
      <MemoryRouter>
        <QueryClientProvider client={client}>{ui}</QueryClientProvider>
      </MemoryRouter>
    </TooltipProvider>,
  )
}

describe('MergeRail Wave 2 P0/P1/P2 frontend hardening', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: [
        'dashboard.read',
        'queues.read',
        'queues.operate',
        'repos.write',
        'policies.write',
        'users.manage',
      ],
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('P0 #1: RevertHistoryConfirmDialog opens RepoRevertCommitDialog pre-filled with PR# when merge_commit_sha is empty', async () => {
    const revertSpy = vi.spyOn(p2Api, 'revertRepoMerge').mockResolvedValue({
      repo_full_name: 'acme/app',
      base_branch: 'main',
      reverted_sha: '99887766',
      revert_branch: 'mq-revert-99887766',
      revert_commit_sha: '11223344',
      pr_number: 99,
      pr_url: 'https://git.example.com/acme/app/pulls/99',
      title: 'Revert PR #42',
    })
    const legacyRow: QueueHistoryItem = {
      id: 'hist-legacy',
      repo_full_name: 'acme/app',
      pr_number: 42,
      base_branch: 'main',
      head_branch: 'feat/x',
      head_sha: 'headsha123456',
      merge_commit_sha: '',
      title: 'feat: legacy merge',
      state: 'MERGED',
      branch_update_count: 0,
      merged_by_queue: true,
      enqueued_at: '2026-12-20T00:00:00Z',
      completed_at: '2026-12-20T00:05:00Z',
    }

    renderWrap(<RevertHistoryConfirmDialog target={legacyRow} locale="en" onClose={vi.fn()} onCreated={vi.fn()} />)

    const dlg = await screen.findByTestId('repo-revert-commit-dialog')
    expect(within(dlg).getByTestId('revert-missing-sha-notice')).toBeInTheDocument()
    const prInput = within(dlg).getByLabelText('Original PR Number (optional)') as HTMLInputElement
    expect(prInput.value).toBe('42')
    const shaInput = within(dlg).getByLabelText('Commit SHA') as HTMLInputElement
    expect(shaInput.value).toBe('')
    expect(revertSpy).not.toHaveBeenCalled()

    fireEvent.change(shaInput, { target: { value: '99887766' } })
    fireEvent.click(within(dlg).getByRole('button', { name: 'Create Revert PR' }))
    await waitFor(() => {
      expect(revertSpy).toHaveBeenCalledWith('acme', 'app', {
        commit_sha: '99887766',
        pr_number: 42,
        reason: undefined,
      })
    })
  })

  it('P0 #2: OnboardingWizardCard stays visible when managed_repos > 0 until all 5 steps complete and hasActivity is true', () => {
    const baseOverview = {
      version: 'v0.27.0',
      forge_type: 'gitea',
      forge_url: 'https://git.example.com',
      bot_login: 'mq-bot',
      global_enabled: true,
      global_dry_run: false,
      managed_repos: 2,
      active_heads: 0,
      total_queued: 0,
      merged_24h: 0,
      ejected_24h: 0,
      webhook_received_24h: 0,
      pools: [
        { name: 'default', max_active: 2, enabled: true, active_count: 0, queued_count: 0, repo_patterns: ['*'] },
      ],
    }

    const { rerender } = renderWrap(<OnboardingWizardCard overview={baseOverview} />)
    const wizard = screen.getByTestId('onboarding-wizard')
    expect(wizard).toBeInTheDocument()
    expect(wizard.className).toContain('xl:grid-cols-5')

    // Once all 5 steps are done AND hasActivity is true, wizard hides
    rerender(
      <TooltipProvider>
        <MemoryRouter>
          <QueryClientProvider client={new QueryClient()}>
            <OnboardingWizardCard overview={{ ...baseOverview, webhook_received_24h: 5, merged_24h: 1 }} />
          </QueryClientProvider>
        </MemoryRouter>
      </TooltipProvider>,
    )
    expect(screen.queryByTestId('onboarding-wizard')).not.toBeInTheDocument()
  })

  it('P1 #8: QueueItemDrawer renders evidence links, metadata, gates terminal MERGED footer to Revert, and activates DAG', async () => {
    const onActivateDag = vi.fn()
    const onRevertPr = vi.fn()
    vi.spyOn(api, 'getQueueItemDiagnostics').mockResolvedValue({
      attempt_id: 'att-1',
      repo_full_name: 'acme/app',
      pr_number: 77,
      state: 'MERGED',
      reason: 'waiting_dependencies',
      next_action: 'review_dependencies',
      observed_at: '2026-12-20T12:00:00Z',
      since: '2026-12-20T11:55:00Z',
      dependencies: [75, 76],
      candidate_sha: 'cafebabe123456',
      candidate_pr_number: 80,
      evidence: [
        {
          kind: 'ci',
          message: 'CI passed on candidate',
          url: 'https://ci.example.com/runs/1',
          observed_at: '2026-12-20T11:59:00Z',
        },
      ],
    })

    renderWrap(
      <QueueItemDrawer
        target={{ repo: 'acme/app', pr: 77 }}
        allTargets={[{ repo: 'acme/app', pr: 77 }]}
        onSelectTarget={vi.fn()}
        onEject={vi.fn()}
        onRevertPr={onRevertPr}
        onActivateDag={onActivateDag}
        onRefresh={vi.fn()}
      />,
    )

    const meta = await screen.findByTestId('diagnostic-metadata-list')
    expect(meta).toHaveTextContent('#75, #76')
    expect(meta).toHaveTextContent('cafebabe123456')
    const link = screen.getByRole('link', { name: 'Open evidence' })
    expect(link).toHaveAttribute('href', 'https://ci.example.com/runs/1')

    // Terminal MERGED footer hides live Hold/Dequeue/Eject and exposes Revert
    expect(screen.queryByTestId('drawer-hold-btn')).not.toBeInTheDocument()
    const revertBtn = screen.getByTestId('drawer-revert-btn')
    fireEvent.click(revertBtn)
    expect(onRevertPr).toHaveBeenCalledWith('acme/app', 77)

    // Clicking review_dependencies CTA triggers onActivateDag
    fireEvent.click(screen.getByRole('button', { name: 'Take Action' }))
    expect(onActivateDag).toHaveBeenCalledWith('acme/app')
  })

  it('P1 #9: RepoQueueCard suppresses idle green banner when isFilteredView is active', () => {
    renderWrap(
      <RepoQueueCard
        queue={{
          repo_full_name: 'acme/app',
          pool_name: 'default',
          paused: false,
          dry_run: false,
          enrollment_mode: 'label',
          batch_enabled: true,
          items: [],
        }}
        nowMs={Date.now()}
        locale="en"
        canOperate={false}
        reconcilePending={false}
        isFilteredView
        onReconcile={vi.fn()}
        onTogglePause={vi.fn()}
        onPromote={vi.fn()}
        onEject={vi.fn()}
        onAbortBatch={vi.fn()}
      />,
    )
    expect(screen.queryByText(/No active PR/i)).not.toBeInTheDocument()
  })

  it('P1 #10: SettingsNotifySection confirms atomic migration preserving HMAC secret and localizes default name in zh-CN', async () => {
    useUIStore.getState().setLocale('zh-CN')
    const migrateSpy = vi.spyOn(api, 'migrateLegacyNotificationChannel').mockResolvedValue({
      channel: {
        id: 'ch-1',
        name: '已迁移的旧版 Webhook',
        kind: 'generic_webhook',
        enabled: true,
        target_url: 'https://hooks.example.com/a',
        has_secret: true,
        config: {},
        repo_patterns: [],
        events: ['pr_ejected'],
        created_at: '2026-12-20T00:00:00Z',
        updated_at: '2026-12-20T00:00:00Z',
      },
      settings_version: 5,
    })

    renderWrap(
      <SettingsNotifySection
        form={{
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
          notify_webhook_url: 'https://hooks.example.com/a',
          notify_events: ['pr_ejected'],
        }}
        savedWebhookUrl="https://hooks.example.com/a"
        locale="zh-CN"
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
      />,
    )

    fireEvent.click(screen.getByTestId('migrate-legacy-notify-btn'))
    expect(migrateSpy).not.toHaveBeenCalled()
    const dlg = await screen.findByRole('alertdialog')
    fireEvent.click(within(dlg).getByRole('button', { name: '确认迁移并停用旧版' }))
    await waitFor(() => {
      expect(migrateSpy).toHaveBeenCalledWith({
        name: '已迁移的旧版 Webhook',
      })
    })
  })

  it('P1 #11: CsvListInput emits parsed changes immediately on typing without blur', () => {
    const onChangeValues = vi.fn()
    renderWrap(<CsvListInput id="csv-test" values={[]} onChangeValues={onChangeValues} />)
    const input = document.getElementById('csv-test') as HTMLInputElement
    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: 'ci/lint, ' } })
    expect(onChangeValues).toHaveBeenCalledWith(['ci/lint'])
    expect(input.value).toBe('ci/lint, ')
  })

  it('P1 #14: AuthGate maps 429 errors via resolveApiErrorMessage instead of Invalid token', async () => {
    vi.spyOn(api, 'login').mockRejectedValue(new ApiError(429, 'rate_limited', 'too many attempts'))
    renderWrap(<AuthGate adminTokenEnabled onAuthenticated={vi.fn()} />)
    const input = document.getElementById('admin-token-input') as HTMLInputElement
    fireEvent.change(input, { target: { value: 'secret-token' } })
    fireEvent.submit(input.form!)
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).not.toContain('Invalid token')
    expect(alert.textContent?.toLowerCase()).toContain('too many')
  })

  it('P1 #15: RecommendationsCard localizes rec.* keys and severity badge in zh-CN', () => {
    useUIStore.getState().setLocale('zh-CN')
    renderWrap(
      <RecommendationsCard
        isLoading={false}
        recommendations={[
          {
            severity: 'action',
            code: 'webhook_signature_failures',
            title: 'Webhook HMAC signature failures detected',
            title_key: 'rec.webhook_signature_failures.title',
            message: '3 webhook delivery(ies) failed',
            message_key: 'rec.webhook_signature_failures.message',
            message_params: { count: '3' },
            suggested_action: 'Verify secret',
            suggested_action_key: 'rec.webhook_signature_failures.action',
          },
        ]}
      />,
    )
    const cards = screen.getByTestId('recommendations-cards')
    expect(cards).toHaveTextContent('需立即处理')
    expect(cards).toHaveTextContent('检测到 Webhook HMAC 签名校验失败')
    expect(cards).toHaveTextContent('过去 24 小时内有 3 次 Webhook 投递未通过 HMAC 签名校验。')
  })

  it('P2: stripAnsi & parseAnsiSegments strip SGR and OSC hyperlinks cleanly, and PolicyRulesDryRunDialog honors empty draftRules []', async () => {
    const raw = '\u001b]8;;https://example.com\u0007\u001b[31mFAIL\u001b[0m\u001b]8;;\u0007 line'
    expect(stripAnsi(raw)).toBe('FAIL line')
    const segs = parseAnsiSegments(raw)
    expect(segs.map((s) => s.text).join('')).toBe('FAIL line')

    const evalSpy = vi.spyOn(p2Api, 'evaluatePolicyRules').mockResolvedValue({
      matched_rules: [],
      required_checks: [],
      extra_approvals: 0,
      auto_hold: false,
      resolved_codeowners: [],
      explanations: [],
    })
    renderWrap(<PolicyRulesDryRunDialog open onOpenChange={vi.fn()} draftRules={[]} initialRepo="acme/app" />)
    fireEvent.click(screen.getByTestId('run-rules-eval-btn'))
    await waitFor(() => {
      expect(evalSpy).toHaveBeenCalledWith(expect.objectContaining({ rules: [] }))
    })
  })
})
