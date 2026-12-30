import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import type { ConsoleRouteId } from '@/app/routeManifest'
import * as browserPlatform from '@/platform/browser'
import { useUIStore } from '@/stores/uiStore'
import { WorkspaceTabBar } from './WorkspaceTabBar'

const ALL_ROUTES: ConsoleRouteId[] = [
  'dashboard',
  'queues',
  'repos',
  'policies',
  'events',
  'access',
  'audit',
  'settings',
]

function Harness({
  allowedRouteIds = ALL_ROUTES,
  liveQueueCount = 0,
}: {
  allowedRouteIds?: readonly ConsoleRouteId[]
  liveQueueCount?: number
}) {
  const location = useLocation()
  const navigate = useNavigate()

  return (
    <TooltipProvider>
      <div>
        <WorkspaceTabBar allowedRouteIds={allowedRouteIds} liveQueueCount={liveQueueCount} />
        <div data-testid="location">{`${location.pathname}${location.search}`}</div>
        <button type="button" onClick={() => navigate('/queues?tab=history')}>
          go-queues-history
        </button>
        <button type="button" onClick={() => navigate('/repos')}>
          go-repos
        </button>
        <button type="button" onClick={() => navigate('/audit')}>
          go-audit
        </button>
        <button type="button" onClick={() => navigate('/auth/cli?req=123')}>
          go-ceremony
        </button>
        <input aria-label="test-input" />
      </div>
    </TooltipProvider>
  )
}

function renderTabs(
  initialEntries: string[] = ['/'],
  allowedRouteIds: readonly ConsoleRouteId[] = ALL_ROUTES,
  queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  return {
    queryClient,
    ...render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={initialEntries}>
          <Routes>
            <Route path="*" element={<Harness allowedRouteIds={allowedRouteIds} liveQueueCount={3} />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    ),
  }
}

describe('WorkspaceTabBar (useWorkbenchTabs)', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
    window.localStorage.clear()
    useUIStore.getState().setLocale('en')
    useUIStore.getState().setPageTabsEnabled(true)
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
    window.sessionStorage.clear()
    window.localStorage.clear()
  })

  it('defaults pageTabsEnabled to true and pins Dashboard as non-closable index 0', () => {
    expect(useUIStore.getState().pageTabsEnabled).toBe(true)
    renderTabs(['/'])

    const homeTab = screen.getByRole('button', { name: /Dashboard/i })
    expect(homeTab).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByRole('button', { name: /Close Dashboard tab/i })).not.toBeInTheDocument()
  })

  it('opens visited routes with query strings, ignores ceremony routes, and switches back preserving search', () => {
    const { container } = renderTabs(['/'])

    fireEvent.click(screen.getByText('go-queues-history'))
    expect(screen.getByRole('button', { name: /^Live Queues/i })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByText('3')).toBeInTheDocument()

    fireEvent.click(screen.getByText('go-repos'))
    expect(screen.getByRole('button', { name: /^Repositories$/i })).toHaveAttribute('aria-current', 'page')

    // Ceremony routes must not open workspace tabs.
    fireEvent.click(screen.getByText('go-ceremony'))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(3)

    // Clicking the Live Queues tab restores its saved ?tab=history query string.
    fireEvent.click(screen.getByRole('button', { name: /^Live Queues/i }))
    expect(screen.getByTestId('location')).toHaveTextContent('/queues?tab=history')
  })

  it('closes active tab via sibling close button or middle click and navigates to neighbor', () => {
    const { container } = renderTabs(['/'])

    fireEvent.click(screen.getByText('go-queues-history'))
    fireEvent.click(screen.getByText('go-repos'))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(3)

    fireEvent.click(screen.getByRole('button', { name: 'Close Repositories tab' }))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(2)
    expect(screen.getByTestId('location')).toHaveTextContent('/queues?tab=history')

    const queuesTab = screen.getByRole('button', { name: /^Live Queues/i })
    fireEvent(queuesTab.parentElement as HTMLElement, new MouseEvent('auxclick', { bubbles: true, button: 1 }))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(1)
    expect(screen.getByTestId('location')).toHaveTextContent('/')
  })

  it('prunes unauthorized routes via reconcileTabs and supports keyboard shortcuts except in inputs', () => {
    const { rerender, queryClient } = renderTabs(['/'])

    fireEvent.click(screen.getByText('go-queues-history'))
    fireEvent.click(screen.getByText('go-audit'))
    expect(screen.getByRole('button', { name: /^Security Audit$/i })).toBeInTheDocument()

    rerender(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/audit']}>
          <Routes>
            <Route path="*" element={<Harness allowedRouteIds={['dashboard', 'queues']} liveQueueCount={3} />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(screen.queryByRole('button', { name: /^Security Audit$/i })).not.toBeInTheDocument()

    fireEvent.keyDown(window, { altKey: true, code: 'Digit1' })
    expect(screen.getByTestId('location')).toHaveTextContent('/')

    fireEvent.keyDown(window, { altKey: true, code: 'Digit2' })
    expect(screen.getByTestId('location')).toHaveTextContent('/queues?tab=history')

    const input = screen.getByLabelText('test-input')
    fireEvent.keyDown(input, { altKey: true, shiftKey: true, code: 'KeyW' })
    expect(screen.getByRole('button', { name: /^Live Queues/i })).toBeInTheDocument()

    fireEvent.keyDown(window, { altKey: true, shiftKey: true, code: 'KeyW' })
    expect(screen.queryByRole('button', { name: /^Live Queues/i })).not.toBeInTheDocument()
    expect(screen.getByTestId('location')).toHaveTextContent('/')
  })

  it('supports Close Left, Close Others, Close Right, Close All, Reopen Closed, and hides when toggled off', async () => {
    const { container } = renderTabs(['/'])

    fireEvent.click(screen.getByText('go-queues-history'))
    fireEvent.click(screen.getByText('go-repos'))
    fireEvent.click(screen.getByText('go-audit'))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(4)

    fireEvent.click(screen.getByRole('button', { name: /^Repositories$/i }))
    const actionsBtn = screen.getByRole('button', { name: 'Tab bar actions' })
    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Close tabs to the right' }))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(3)
    expect(screen.queryByRole('button', { name: /^Security Audit$/i })).not.toBeInTheDocument()

    // Reopen last closed tab (Security Audit)
    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Reopen closed tab' }))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(4)
    expect(screen.getByTestId('location')).toHaveTextContent('/audit')

    // Close tabs to the left of Security Audit (closes Live Queues and Repositories; keeps pinned Dashboard)
    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Close tabs to the left' }))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(2)
    expect(screen.queryByRole('button', { name: /^Repositories$/i })).not.toBeInTheDocument()

    fireEvent.click(screen.getByText('go-queues-history'))
    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Close other tabs' }))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(2)

    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Close all tabs' }))
    expect(container.querySelectorAll('[data-workspace-tab]')).toHaveLength(1)
    expect(screen.getByTestId('location')).toHaveTextContent('/')

    useUIStore.getState().setPageTabsEnabled(false)
    await waitFor(() => {
      expect(screen.queryByTestId('workspace-tab-bar')).not.toBeInTheDocument()
    })
  })

  it('preserves user-pinned non-dashboard tabs across route revisits and supports refresh/open-in-new-tab', async () => {
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const invalidateSpy = vi.spyOn(queryClient, 'invalidateQueries').mockResolvedValue()
    const openSpy = vi.spyOn(browserPlatform, 'openExternalUrl').mockImplementation(() => {})

    renderTabs(['/'], ALL_ROUTES, queryClient)

    fireEvent.click(screen.getByText('go-repos'))
    const actionsBtn = screen.getByRole('button', { name: 'Tab bar actions' })

    // Pin Repositories tab
    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Pin Repositories tab' }))
    expect(screen.queryByRole('button', { name: 'Close Repositories tab' })).not.toBeInTheDocument()

    // Navigate away and back to /repos — pin state MUST survive openTab!
    fireEvent.click(screen.getByText('go-queues-history'))
    fireEvent.click(screen.getByText('go-repos'))
    expect(screen.queryByRole('button', { name: 'Close Repositories tab' })).not.toBeInTheDocument()

    // Refresh active tab invalidates active queries
    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Refresh view' }))
    expect(invalidateSpy).toHaveBeenCalledWith({ type: 'active' })

    // Open in new tab delegates to approved browser adapter
    fireEvent.pointerDown(actionsBtn)
    fireEvent.click(actionsBtn)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Open in new browser tab' }))
    expect(openSpy).toHaveBeenCalledWith(expect.stringContaining('/repos'))
  })
})
