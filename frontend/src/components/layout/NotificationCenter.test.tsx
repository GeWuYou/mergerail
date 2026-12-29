import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { WorkbenchProviders } from '@gewuyou/gkit-ui'
import { api, type AuditEvent } from '@/api/client'
import { useUIStore } from '@/stores/uiStore'
import { NotificationCenterDrawer } from './NotificationCenterDrawer'
import { NotificationCenterTrigger } from './NotificationCenterTrigger'

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="notif-loc">{loc.pathname}</div>
}

function makeSampleEvents(): AuditEvent[] {
  const now = new Date()
  const tenMinAgo = new Date(now.getTime() - 10 * 60_000).toISOString()
  const twoDaysAgo = new Date(now.getTime() - 48 * 3600_000).toISOString()
  return [
    {
      id: '0195b4e2-3d9a-7000-8000-000000000201',
      repo_full_name: 'acme/core',
      pr_number: 42,
      kind: 'main_ci_failed',
      message: 'Main branch main CI run #88 (ci.yml) failed; auto-paused merge queue',
      message_key: 'event_msg.main_ci_failed',
      message_params: { branch: 'main', run: '88', path: 'ci.yml' },
      created_at: tenMinAgo,
    },
    {
      id: '0195b4e2-3d9a-7000-8000-000000000202',
      repo_full_name: 'acme/core',
      pr_number: 43,
      kind: 'revert_pr_created',
      message: 'Created revert PR #44 for commit deadbeef',
      message_key: 'event_msg.revert_pr_created',
      message_params: { sha: 'deadbeef', pr: '44' },
      created_at: twoDaysAgo,
    },
  ]
}

function renderNotificationCenter(capabilities: string[] = ['events.read']) {
  vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
    auth_required: true,
    authenticated: true,
    capabilities,
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <WorkbenchProviders locale="en">
      <MemoryRouter initialEntries={['/']}>
        <QueryClientProvider client={client}>
          <NotificationCenterTrigger />
          <NotificationCenterDrawer />
          <LocationProbe />
        </QueryClientProvider>
      </MemoryRouter>
    </WorkbenchProviders>,
  )
}

describe('NotificationCenter (GKit v0.9.0)', () => {
  beforeEach(() => {
    window.localStorage.clear()
    useUIStore.setState({
      locale: 'en',
      notificationsOpen: false,
      notificationsLastReadAt: null,
      notificationsReadIds: [],
    })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('shows unread count on trigger, opens drawer with notification-center-list, supports unread filter and mark-all-read', async () => {
    vi.spyOn(api, 'listEvents').mockResolvedValue({
      events: makeSampleEvents(),
      total: 2,
    })

    renderNotificationCenter(['events.read'])

    const triggerWrap = await screen.findByTestId('notification-center-trigger')
    await waitFor(() => {
      expect(triggerWrap).toHaveTextContent('2')
    })

    // Click trigger button to open AppNotificationDrawer
    fireEvent.click(screen.getByRole('button', { name: /Notifications/i }))

    const list = await screen.findByTestId('notification-center-list')
    expect(list).toHaveTextContent('acme/core#42')
    expect(list).toHaveTextContent('acme/core#43')
    expect(list).toHaveTextContent('Main Branch CI Failed')
    expect(list).toHaveTextContent('Revert PR Created')

    // Mark first notification read individually
    const markReadBtns = screen.getAllByRole('button', { name: /Mark read/i })
    expect(markReadBtns).toHaveLength(2)
    fireEvent.click(markReadBtns[0])

    await waitFor(() => {
      expect(triggerWrap).toHaveTextContent('1')
    })

    // Toggle unread-only switch -> hides the read item (#42), keeps unread item (#43)
    const unreadSwitch = screen.getByRole('switch', { name: /Unread only/i })
    fireEvent.click(unreadSwitch)
    await waitFor(() => {
      expect(screen.getByTestId('notification-center-list')).not.toHaveTextContent('acme/core#42')
      expect(screen.getByTestId('notification-center-list')).toHaveTextContent('acme/core#43')
    })

    // Mark all read -> clears badge count and shows empty unread state
    fireEvent.click(screen.getByRole('button', { name: /Mark all read/i }))
    await waitFor(() => {
      expect(triggerWrap.querySelector('[data-slot="notification-badge"]')).toBeNull()
    })

    // Footer button navigates to /events and closes drawer
    fireEvent.click(screen.getByRole('button', { name: /View all events/i }))
    await waitFor(() => {
      expect(screen.getByTestId('notif-loc')).toHaveTextContent('/events')
    })
  })

  it('hides NotificationCenterTrigger when events.read capability is missing', async () => {
    vi.spyOn(api, 'listEvents').mockResolvedValue({ events: makeSampleEvents(), total: 2 })
    renderNotificationCenter(['dashboard.read'])

    await waitFor(() => {
      expect(screen.queryByTestId('notification-center-trigger')).not.toBeInTheDocument()
    })
  })
})
