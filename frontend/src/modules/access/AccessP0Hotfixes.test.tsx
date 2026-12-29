import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { api } from '@/api/client'
import { AppShell } from '@/components/layout/AppShell'
import { TooltipProvider, WorkbenchUiProvider } from '@gewuyou/gkit-ui'
import { RunnerPoolsTab } from '@/modules/policies/RunnerPoolsTab'
import { useUIStore } from '@/stores/uiStore'
import { AccessSessionsTab } from './AccessSessionsTab'
import { AccessUsersTab } from './AccessUsersTab'

describe('Access, Pools, and AppShell P0 hotfixes', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('AccessUsersTab requires confirmation before changing user status', async () => {
    vi.spyOn(api, 'fetchRoles').mockResolvedValue({ roles: [] })
    const updateSpy = vi.spyOn(api, 'updateUser').mockResolvedValue({
      id: '0195b4e2-3d9a-7000-8000-000000000010',
      username: 'alice',
      display_name: 'Alice',
      role: 'operator',
      source: 'gitea_oauth',
      disabled: true,
      created_at: '2026-01-01T00:00:00Z',
    })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <AccessUsersTab
            users={[
              {
                id: '0195b4e2-3d9a-7000-8000-000000000010',
                username: 'alice',
                display_name: 'Alice',
                role: 'operator',
                source: 'gitea_oauth',
                disabled: false,
                created_at: '2026-01-01T00:00:00Z',
              },
            ]}
            isLoading={false}
          />
        </TooltipProvider>
      </QueryClientProvider>,
    )

    const statusSwitch = screen.getAllByRole('switch', { name: 'Status: alice' })[0]
    fireEvent.click(statusSwitch)

    expect(updateSpy).not.toHaveBeenCalled()
    expect(await screen.findByText('Disable this user?')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }))
    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledWith('0195b4e2-3d9a-7000-8000-000000000010', {
        role: 'operator',
        disabled: true,
      })
    })
  })

  it('AccessSessionsTab calls api.logout() and clears QueryClient cache when revoking current session', async () => {
    const revokeSpy = vi.spyOn(api, 'revokeAuthSession').mockResolvedValue({ ok: true, message: 'revoked' })
    const logoutSpy = vi.spyOn(api, 'logout').mockResolvedValue({ ok: true, message: 'logged out' })

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    client.setQueryData(['overview'], { managed_repos: 42 })
    const clearSpy = vi.spyOn(client, 'clear')

    render(
      <QueryClientProvider client={client}>
        <AccessSessionsTab
          sessions={[
            {
              family_id: 'fam-cur-1',
              user_id: '0195b4e2-3d9a-7000-8000-000000000001',
              username: 'admin',
              user_agent: 'Browser',
              ip: '127.0.0.1',
              created_at: '2026-12-20T00:00:00Z',
              expires_at: '2026-12-27T00:00:00Z',
              current: true,
              session_kind: 'web',
            },
          ]}
          roleLabel={(r) => r}
        />
      </QueryClientProvider>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }))
    const dialogRevokeBtns = await screen.findAllByRole('button', { name: 'Revoke' })
    fireEvent.click(dialogRevokeBtns[dialogRevokeBtns.length - 1])

    await waitFor(() => {
      expect(revokeSpy).toHaveBeenCalledWith('fam-cur-1')
      expect(logoutSpy).toHaveBeenCalledTimes(1)
      expect(clearSpy).toHaveBeenCalledTimes(1)
    })
    expect(client.getQueryData(['overview'])).toBeUndefined()
  })

  it('RunnerPoolsTab locks pool name field when editing an existing runner pool', async () => {
    vi.spyOn(api, 'listPools').mockResolvedValue({
      pools: [{ name: 'fast-ci', max_active: 2, repo_patterns: ['acme/*'], enabled: true }],
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <RunnerPoolsTab canWritePolicies />
      </QueryClientProvider>,
    )

    const nameInput = await screen.findByLabelText('Pool Name')
    expect(nameInput).not.toBeDisabled()

    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    expect(nameInput).toHaveValue('fast-ci')
    expect(nameInput).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: 'Cancel edit' }))
    expect(nameInput).not.toBeDisabled()
    expect(nameInput).toHaveValue('')
  })

  it('AppShell renders Viewer readOnlyHint banner for read-only Viewer users', async () => {
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      user: {
        id: '0195b4e2-3d9a-7000-8000-000000000009',
        username: 'viewer',
        display_name: 'Viewer',
        role: 'viewer',
        source: 'gitea_oauth',
        disabled: false,
        created_at: '2026-01-01T00:00:00Z',
      },
      capabilities: ['dashboard.read', 'queues.read', 'repos.read', 'policies.read', 'events.read'],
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
    vi.spyOn(api, 'getSystemUpdate').mockResolvedValue({
      current_version: 'v1.0.0',
      git_commit: 'abc',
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

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <WorkbenchUiProvider locale="en">
        <MemoryRouter initialEntries={['/']}>
          <QueryClientProvider client={client}>
            <Routes>
              <Route element={<AppShell authRequired />}>
                <Route path="/" element={<div>Viewer Home</div>} />
              </Route>
            </Routes>
          </QueryClientProvider>
        </MemoryRouter>
      </WorkbenchUiProvider>,
    )

    expect(await screen.findByTestId('viewer-readonly-banner')).toHaveTextContent(
      'Signed in with read-only Viewer role. Mutation controls are hidden.',
    )
  })
})
