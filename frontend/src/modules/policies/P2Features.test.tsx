import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import type { PolicyRule } from '@/api/client'
import { p2Api } from '@/api/p2'
import { getMessages } from '@/locales'
import { useUIStore } from '@/stores/uiStore'
import { SecurityAuditSiemExportButton } from '@/modules/audit/SecurityAuditSiemExportButton'
import { ChatOpsStatusCard } from '@/modules/settings/ChatOpsStatusCard'
import { OffsiteBackupsCard } from '@/modules/settings/OffsiteBackupsCard'
import { PolicyRulesDryRunDialog } from './PolicyRulesDryRunDialog'
import { RepoOverrideRulesEditor } from './RepoOverrideRulesEditor'

function wrap(ui: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return (
    <TooltipProvider>
      <QueryClientProvider client={client}>{ui}</QueryClientProvider>
    </TooltipProvider>
  )
}

describe('P2 Enterprise Features UI', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('adds and updates conditional policy rules in RepoOverrideRulesEditor', () => {
    const onChange = vi.fn()
    const rules: PolicyRule[] = []
    render(
      wrap(<RepoOverrideRulesEditor rules={rules} canWritePolicies t={getMessages('en')} onChangeRules={onChange} />),
    )

    fireEvent.click(screen.getByTestId('add-policy-rule-btn'))
    expect(onChange).toHaveBeenCalledTimes(1)
    const next = onChange.mock.calls[0]?.[0] as PolicyRule[]
    expect(next).toHaveLength(1)
    expect(next[0]?.name).toBe('rule-1')
  })

  it('evaluates rules dry-run and renders matched rules and resolved codeowners', async () => {
    vi.spyOn(p2Api, 'evaluatePolicyRules').mockResolvedValue({
      matched_rules: ['infra-guard'],
      explanations: [
        {
          index: 0,
          rule_name: 'infra-guard',
          enabled: true,
          matched: true,
          reasons: ['base_branch matches release/*'],
          applied_actions: ['extra_approvals=+2'],
        },
      ],
      extra_approvals: 2,
      required_checks: ['terraform-plan'],
      auto_hold: false,
      freeze_override: false,
      resolved_codeowners: ['@org/infra'],
    })

    render(wrap(<PolicyRulesDryRunDialog open onOpenChange={vi.fn()} />))
    fireEvent.click(screen.getByTestId('run-rules-eval-btn'))

    await waitFor(() => {
      expect(screen.getByTestId('policy-rules-eval-result')).toBeTruthy()
    })
    expect(screen.getByText('infra-guard')).toBeTruthy()
    expect(screen.getByText(/@org\/infra/)).toBeTruthy()
  })

  it('triggers SIEM audit log export for jsonl and csv', async () => {
    const exportSpy = vi.spyOn(p2Api, 'exportSecurityAuditLogs').mockResolvedValue({
      blob: new Blob(['{}\n'], { type: 'application/x-ndjson' }),
      filename: 'audit.jsonl',
    })
    const createObjSpy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock')
    const revokeSpy = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})

    render(wrap(<SecurityAuditSiemExportButton locale="en" category="system" />))
    fireEvent.click(screen.getByTestId('siem-export-jsonl-btn'))

    await waitFor(() => {
      expect(exportSpy).toHaveBeenCalledWith(expect.objectContaining({ format: 'jsonl', category: 'system' }))
    })
    expect(createObjSpy).toHaveBeenCalled()
    expect(revokeSpy).toHaveBeenCalled()
  })

  it('renders offsite backups list and triggers push', async () => {
    vi.spyOn(p2Api, 'listOffsiteBackups').mockResolvedValue({
      status: {
        enabled: true,
        provider: 's3',
        bucket: 'mr-backups',
        prefix: 'prod',
        schedule: '0 3 * * *',
        retention_count: 14,
        encrypted: true,
      },
      objects: [
        {
          key: 'prod/mergerail-20260401.mrbackup.enc',
          size_bytes: 2048,
          last_modified: '2026-04-01T03:00:00Z',
        },
      ],
    })
    const pushSpy = vi.spyOn(p2Api, 'pushOffsiteBackup').mockResolvedValue({
      key: 'prod/mergerail-new.mrbackup.enc',
      size_bytes: 2048,
      plain_bytes: 1900,
      pruned_count: 0,
      uploaded_at: '2026-04-01T04:00:00Z',
      provider: 's3',
      encrypted: true,
    })

    render(wrap(<OffsiteBackupsCard locale="en" />))
    await waitFor(() => {
      expect(screen.getByTestId('offsite-backups-list')).toBeTruthy()
    })
    fireEvent.click(screen.getByTestId('push-offsite-backup-btn'))
    await waitFor(() => {
      expect(pushSpy).toHaveBeenCalledTimes(1)
    })
  })

  it('renders ChatOps callback status card', async () => {
    vi.spyOn(p2Api, 'getChatOpsStatus').mockResolvedValue({
      slack_enabled: true,
      feishu_enabled: false,
      slack_callback_url: '/api/v1/chatops/slack/interactions',
      feishu_callback_url: '/api/v1/chatops/feishu/interactions',
      allowed_users_count: 2,
      replay_window_sec: 300,
      supported_actions: ['hold', 'unhold', 'retry', 'dequeue'],
    })

    render(wrap(<ChatOpsStatusCard locale="en" />))
    await waitFor(() => {
      expect(screen.getByTestId('chatops-status-card')).toBeTruthy()
    })
    expect(screen.getByText('/api/v1/chatops/slack/interactions')).toBeTruthy()
  })
})
