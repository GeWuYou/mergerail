import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { api, type RepoDiagnostic } from '@/api/client'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { ReposPage } from './ReposPage'
import { useUIStore } from '@/stores/uiStore'

function makeRepos(count: number): RepoDiagnostic[] {
  return Array.from({ length: count }, (_, idx) => {
    const n = idx + 1
    const isUnprotected = n === 1
    const isBatchPending = n <= 2
    return {
      full_name: `acme/repo-${String(n).padStart(2, '0')}`,
      default_branch: 'main',
      default_merge_style: 'merge',
      managed: n !== 3,
      paused: n === 2,
      dry_run: n === 1,
      enrollment_mode: n % 2 === 0 ? 'auto_ready' : 'label',
      pool_name: 'default',
      has_branch_protection: !isUnprotected,
      status_check_enabled: !isUnprotected,
      block_on_outdated_branch: !isUnprotected,
      block_admin_merge_override: !isUnprotected,
      batch_compatible: !isBatchPending,
      required_approvals: 0,
      status_check_contexts: isUnprotected ? [] : ['ci/build'],
    }
  })
}

describe('ReposPage table restructure, filter chips & shared pagination', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
    vi.spyOn(api, 'getAuthStatus').mockResolvedValue({
      auth_required: true,
      authenticated: true,
      capabilities: ['repos.read', 'repos.write', 'policies.write'],
    })
    vi.spyOn(api, 'listRepos').mockResolvedValue({ repos: makeRepos(25) })
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('renders dedicated Enrollment & Status column, paginates 25 repos, and filters via status chips', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/repos']}>
          <QueryClientProvider client={client}>
            <ReposPage />
          </QueryClientProvider>
        </MemoryRouter>
      </TooltipProvider>,
    )

    // Wait for table header with selection column + 6 dedicated columns
    const table = await screen.findByRole('table')
    const headers = within(table)
      .getAllByRole('columnheader')
      .map((th) => (th.textContent ?? '').replace(/\s*\(Sort (?:ascending|descending)\)$/, '').trim())
      .filter(Boolean)
    expect(headers).toEqual([
      'Repository',
      'Enrollment & Status',
      'Branch / Merge',
      'Runner Pool',
      'Branch Protection',
      'Actions',
    ])

    // Default page size is 20: repo-01..20 visible, repo-21 not on page 1
    expect(within(table).getByText('acme/repo-01')).toBeInTheDocument()
    expect(within(table).getByText('acme/repo-20')).toBeInTheDocument()
    expect(within(table).queryByText('acme/repo-21')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('25 total')

    // Go to page 2 -> repo-21..25 visible
    fireEvent.click(screen.getByRole('button', { name: 'Page 2' }))
    await waitFor(() => {
      expect(within(table).getByText('acme/repo-21')).toBeInTheDocument()
      expect(within(table).getByText('acme/repo-25')).toBeInTheDocument()
      expect(within(table).queryByText('acme/repo-01')).not.toBeInTheDocument()
    })

    // Filter chip "Missing Protection (1)" resets to page 1 and shows only repo-01
    fireEvent.click(screen.getByRole('button', { name: 'Missing Protection (1)' }))
    await waitFor(() => {
      expect(within(table).getByText('acme/repo-01')).toBeInTheDocument()
      expect(within(table).queryByText('acme/repo-02')).not.toBeInTheDocument()
      expect(screen.getByRole('status')).toHaveTextContent('1 total')
    })

    // Open desktop overflow actions menu for acme/repo-01
    const moreBtn = screen.getByRole('button', { name: 'More actions: acme/repo-01' })
    fireEvent.pointerDown(moreBtn)
    fireEvent.click(moreBtn)
    expect(await screen.findByRole('menuitem', { name: 'Audit' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Copy repository' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Sync Labels' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Enable Batch Prereqs' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Unlink' })).toBeInTheDocument()
  })

  it('cycles tri-state sort back to default repo ascending and opens shared row context menu', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/repos']}>
          <QueryClientProvider client={client}>
            <ReposPage />
          </QueryClientProvider>
        </MemoryRouter>
      </TooltipProvider>,
    )

    const table = await screen.findByRole('table')
    const poolHeaderBtn = within(table).getByRole('button', { name: /Runner Pool/i })
    // 1st click: pool asc -> 2nd click: pool desc -> 3rd click: resets to default repo asc
    fireEvent.click(poolHeaderBtn)
    expect(poolHeaderBtn.closest('th')).toHaveAttribute('aria-sort', 'ascending')
    fireEvent.click(poolHeaderBtn)
    expect(poolHeaderBtn.closest('th')).toHaveAttribute('aria-sort', 'descending')
    fireEvent.click(poolHeaderBtn)
    expect(poolHeaderBtn.closest('th')).toHaveAttribute('aria-sort', 'none')
    expect(
      within(table)
        .getByRole('button', { name: /Repository/i })
        .closest('th'),
    ).toHaveAttribute('aria-sort', 'ascending')

    // Right-click row opens context menu with shared buildRepoRowActions items
    const row = within(table).getByText('acme/repo-01').closest('tr') as HTMLTableRowElement
    fireEvent.contextMenu(row, { clientX: 120, clientY: 120 })
    expect(await screen.findByRole('menuitem', { name: 'Setup check' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Copy repository' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Unlink' })).toBeInTheDocument()
  })
})
