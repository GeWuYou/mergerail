import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { WorkbenchProviders } from '@gewuyou/gkit-ui'
import { api, type UpdateInfoResponse } from '@/api/client'
import { p2Api } from '@/api/p2'
import { UpdateDialog } from '@/components/layout/UpdateDialog'
import { useUIStore } from '@/stores/uiStore'
import { OffsiteBackupsCard } from './OffsiteBackupsCard'
import { UpdatesSettingsCard } from './UpdatesSettingsCard'

function makeUpdateInfo(overrides: Partial<UpdateInfoResponse> = {}): UpdateInfoResponse {
  return {
    current_version: 'v0.14.0',
    latest_version: 'v0.14.0',
    git_commit: 'abc1234',
    build_time: '2026-12-29T00:00:00Z',
    channel: 'stable',
    check_enabled: true,
    cleanup_old_artifacts: true,
    update_available: false,
    manifest_verified: true,
    updater_manifest_verified: true,
    executor_mode: 'sidecar',
    executor_version: 'v0.13.0',
    executor_update_recommended: true,
    can_apply: false,
    active_heads: 0,
    ...overrides,
  }
}

describe('Wave 4 Settings & Update features: Updater self-update, Blue-Green staging, and MRBK key rotation', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    useUIStore.getState().setUpdateModalOpen(false)
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['dashboard.read', 'users.manage', 'system.update'],
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
    useUIStore.getState().setUpdateModalOpen(false)
  })

  it('renders 1-click Update Updater Sidecar button with ConfirmDialog and manual compose fallback in UpdatesSettingsCard', async () => {
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        executor_version: 'v0.13.0',
        current_version: 'v0.14.0',
        latest_version: 'v0.15.0',
        update_available: true,
      }),
    )
    const selfUpdateSpy = vi.spyOn(api, 'applyUpdaterSelfUpdate').mockResolvedValue({
      operation_id: '0195b4e2-3d9a-7000-8000-000000000010',
      state: 'pulling',
      progress: 30,
      from_version: 'v0.13.0',
      target_version: 'v0.15.0',
      message: 'Pulling updater image',
      strategy: 'blue_green',
      started_at: '2026-12-29T00:00:00Z',
      updated_at: '2026-12-29T00:00:05Z',
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    render(
      <WorkbenchProviders locale="en">
        <QueryClientProvider client={client}>
          <UpdatesSettingsCard updateCheckEnabled updateCleanupOldArtifacts updateChannel="stable" onChange={vi.fn()} />
        </QueryClientProvider>
      </WorkbenchProviders>,
    )

    expect(await screen.findByTestId('updater-sidecar-drift-warning')).toBeInTheDocument()
    expect(screen.getByTestId('update-strategy-badge')).toHaveTextContent('Blue-Green Staged')
    expect(screen.getByText(/docker compose --profile self-update pull mergerail-updater/i)).toBeInTheDocument()

    fireEvent.click(screen.getByTestId('updater-self-update-btn'))
    expect(await screen.findByText('Update MergeRail Updater Sidecar?')).toBeInTheDocument()
    expect(screen.getByText(/verified release v0\.15\.0/i)).toBeInTheDocument()
    const confirmButtons = screen.getAllByRole('button', { name: 'Update Updater Sidecar' })
    fireEvent.click(confirmButtons[confirmButtons.length - 1])

    await waitFor(() =>
      expect(selfUpdateSpy).toHaveBeenCalledWith({
        target_version: 'v0.15.0',
        cleanup_old_artifacts: true,
      }),
    )
  })

  it('hides one-click sidecar button and shows manual bootstrap hint when executor_self_update_supported is false', async () => {
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        executor_version: 'v0.29.0',
        current_version: 'v0.30.0',
        latest_version: 'v0.30.0',
        executor_self_update_supported: false,
      }),
    )
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <WorkbenchProviders locale="en">
        <QueryClientProvider client={client}>
          <UpdatesSettingsCard updateCheckEnabled updateCleanupOldArtifacts updateChannel="stable" onChange={vi.fn()} />
        </QueryClientProvider>
      </WorkbenchProviders>,
    )

    expect(await screen.findByTestId('updater-sidecar-drift-warning')).toBeInTheDocument()
    expect(screen.queryByTestId('updater-self-update-btn')).not.toBeInTheDocument()
    expect(screen.getByTestId('updater-self-update-unsupported-hint')).toHaveTextContent(/predates v0\.30\.0/i)
  })

  it('displays staging_green stage label, Blue-Green strategy badge, and updater self-update button in UpdateDialog', async () => {
    useUIStore.getState().setUpdateModalOpen(true)
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue(
      makeUpdateInfo({
        operation: {
          operation_id: '0195b4e2-3d9a-7000-8000-000000000011',
          state: 'staging_green',
          progress: 60,
          from_version: 'v0.13.0',
          target_version: 'v0.14.0',
          message: 'Staging green container',
          strategy: 'blue_green',
          started_at: '2026-12-29T00:00:00Z',
          updated_at: '2026-12-29T00:00:10Z',
        },
      }),
    )
    vi.spyOn(api, 'getSystemUpdateStatus').mockResolvedValue({
      operation_id: '0195b4e2-3d9a-7000-8000-000000000011',
      state: 'staging_green',
      progress: 60,
      from_version: 'v0.13.0',
      target_version: 'v0.14.0',
      message: 'Staging green container',
      strategy: 'blue_green',
      started_at: '2026-12-29T00:00:00Z',
      updated_at: '2026-12-29T00:00:10Z',
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    render(
      <WorkbenchProviders locale="en">
        <QueryClientProvider client={client}>
          <UpdateDialog />
        </QueryClientProvider>
      </WorkbenchProviders>,
    )

    expect(await screen.findByText('Staging Green Container')).toBeInTheDocument()
    expect(screen.getAllByTestId('update-strategy-badge')[0]).toHaveTextContent('Blue-Green Staged')
    expect(screen.getByTestId('updater-self-update-btn')).toBeInTheDocument()
  })

  it('shows key_id badge, dry-run key rotation, and ConfirmDialog-gated archive key rotation in OffsiteBackupsCard', async () => {
    vi.spyOn(p2Api, 'listOffsiteBackups').mockResolvedValue({
      status: {
        enabled: true,
        provider: 's3',
        bucket: 'mr-backups',
        retention_count: 14,
        encrypted: true,
        key_id: 'k_abcd1234',
        previous_keys_count: 2,
      },
      objects: [],
    })
    const rotateSpy = vi
      .spyOn(p2Api, 'rotateOffsiteBackupKeys')
      .mockResolvedValueOnce({
        dry_run: true,
        key_id: 'k_abcd1234',
        scanned: 5,
        rotated: 3,
        already_current: 2,
        failed: 0,
        completed_at: '2026-12-29T01:00:00Z',
      })
      .mockResolvedValueOnce({
        dry_run: false,
        key_id: 'k_abcd1234',
        scanned: 5,
        rotated: 3,
        already_current: 2,
        failed: 0,
        completed_at: '2026-12-29T01:00:05Z',
      })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <WorkbenchProviders locale="en">
        <QueryClientProvider client={client}>
          <OffsiteBackupsCard locale="en" />
        </QueryClientProvider>
      </WorkbenchProviders>,
    )

    expect(await screen.findByTestId('offsite-backup-key-id')).toHaveTextContent('Key ID: k_abcd1234')
    expect(screen.getByTestId('offsite-backup-fallback-keys')).toHaveTextContent('2 fallback key(s)')

    // Dry-run rotation
    fireEvent.click(screen.getByTestId('dry-run-rotate-keys-btn'))
    await waitFor(() => expect(rotateSpy).toHaveBeenCalledWith({ dry_run: true }))
    expect(await screen.findByTestId('offsite-key-rotation-summary')).toHaveTextContent(
      /Dry-run complete \(key k_abcd1234\): 5 scanned, 3 would rotate, 2 current, 0 failed/i,
    )

    // Live rotation gated by ConfirmDialog
    fireEvent.click(screen.getByTestId('rotate-keys-btn'))
    expect(await screen.findByText('Rotate encrypted offsite archive keys?')).toBeInTheDocument()
    const rotateButtons = screen.getAllByRole('button', { name: 'Rotate Archive Keys' })
    fireEvent.click(rotateButtons[rotateButtons.length - 1])

    await waitFor(() => expect(rotateSpy).toHaveBeenCalledWith({ dry_run: false }))
    expect(await screen.findByTestId('offsite-key-rotation-summary')).toHaveTextContent(
      /Key rotation complete \(key k_abcd1234\): 5 scanned, 3 rotated, 2 current, 0 failed/i,
    )
  })
})
