import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { api, type AuditEvent } from '@/api/client'
import { TooltipProvider } from '@gewuyou/gkit-ui'
import { ALL_EVENT_KINDS, getEventMeta } from '@/lib/eventMeta'
import { useUIStore } from '@/stores/uiStore'
import { AuditLogPage } from './AuditLogPage'
import { buildLocalRebaseCommand, extractEventConflictDetails, hasExpandableEventDetails } from './eventConflictDetails'

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="audit-loc">{`${loc.pathname}${loc.search}`}</div>
}

function renderAuditLog(initialEntry = '/events') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <AuditLogPage />
          <LocationProbe />
        </TooltipProvider>
      </QueryClientProvider>
    </MemoryRouter>,
  )
}

describe('AuditLogPage URL-synced AppPagination & expandable conflict details', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('updates pageSize and resets page to 1 atomically when changing page size from page 2', async () => {
    const listEventsSpy = vi.spyOn(api, 'listEvents').mockResolvedValue({
      total: 120,
      events: [
        {
          id: '0195b4e2-3d9a-7000-8000-000000000101',
          repo_full_name: 'acme/app',
          pr_number: 42,
          kind: 'merged',
          message: 'Auto-merged PR #42',
          created_at: '2026-12-19T10:00:00Z',
        },
      ],
    })

    renderAuditLog('/events?page=2')

    const pageSizeTrigger = await screen.findByRole('combobox', { name: 'Items per page' })
    expect(screen.queryByRole('button', { name: /^Refresh$/i })).not.toBeInTheDocument()
    expect(listEventsSpy).toHaveBeenCalledWith(expect.objectContaining({ limit: 50, offset: 50 }))
    expect(screen.getByTestId('audit-loc')).toHaveTextContent('/events?page=2')

    fireEvent.click(pageSizeTrigger)
    const opt20 = await screen.findByRole('option', { name: '20 / page' })
    fireEvent.click(opt20)

    await waitFor(() => {
      expect(screen.getByTestId('audit-loc')).toHaveTextContent('/events?pageSize=20')
      expect(listEventsSpy).toHaveBeenCalledWith(expect.objectContaining({ limit: 20, offset: 0 }))
    })
  })

  it('parses structured details_json and legacy conflict prose, and sanitizes rebase commands', () => {
    const structuredEv: AuditEvent = {
      id: 'ev-structured',
      repo_full_name: 'acme/app',
      pr_number: 18,
      kind: 'ejected',
      message: 'Merge conflict against `release/v2` (2 files) during B-12',
      message_key: 'event_msg.ejected_merge_conflict',
      message_params: { base: 'release/v2', file_count: '2', first_file: 'pkg/a.go', ref: 'B-12' },
      details_json: JSON.stringify({
        schema: 1,
        type: 'merge_conflict',
        batch_ref: 'B-12',
        base_branch: 'release/v2',
        conflict_files: ['pkg/a.go', 'pkg/b.go', 'pkg/a.go'],
        raw_reason: 'CONFLICT (content): Merge conflict in pkg/a.go\nCONFLICT (content): Merge conflict in pkg/b.go',
      }),
      created_at: '2026-12-20T10:00:00Z',
    }

    const structured = extractEventConflictDetails(structuredEv)
    expect(structured).toEqual({
      batchRef: 'B-12',
      baseBranch: 'release/v2',
      conflictFiles: ['pkg/a.go', 'pkg/b.go'],
      rawReason: 'CONFLICT (content): Merge conflict in pkg/a.go\nCONFLICT (content): Merge conflict in pkg/b.go',
      fromStructuredJson: true,
    })
    expect(hasExpandableEventDetails(structuredEv, 'Merge conflict against release/v2 (2 files)', structured)).toBe(
      true,
    )

    const legacyEv: AuditEvent = {
      id: 'ev-legacy',
      repo_full_name: 'acme/app',
      pr_number: 19,
      kind: 'ejected',
      message:
        'Merge conflict during B-77 against `main`: CONFLICT (content): Merge conflict in src/alpha.ts; CONFLICT (modify/delete): src/beta.ts deleted in HEAD and modified in topic',
      created_at: '2026-12-20T10:05:00Z',
    }
    const legacy = extractEventConflictDetails(legacyEv)
    expect(legacy).toEqual({
      batchRef: 'B-77',
      baseBranch: 'main',
      conflictFiles: ['src/alpha.ts', 'src/beta.ts'],
      rawReason: legacyEv.message,
      fromStructuredJson: false,
    })
    expect(hasExpandableEventDetails(legacyEv, legacyEv.message, legacy)).toBe(true)

    expect(buildLocalRebaseCommand('release/v2.1')).toBe('git fetch origin && git rebase origin/release/v2.1')
    expect(buildLocalRebaseCommand('main; rm -rf /')).toBe('git fetch origin && git rebase origin/main')
    expect(buildLocalRebaseCommand('../bad')).toBe('git fetch origin && git rebase origin/main')
  })

  it('renders bounded single-line summaries with conflict file badges and expandable detail panels on desktop and mobile', async () => {
    useUIStore.getState().setLocale('zh-CN')
    vi.spyOn(api, 'listEvents').mockResolvedValue({
      total: 3,
      events: [
        {
          id: 'ev-1',
          repo_full_name: 'acme/app',
          pr_number: 101,
          kind: 'ejected',
          message: 'Merge conflict against `main` (2 files) during B-42',
          message_key: 'event_msg.ejected_merge_conflict',
          message_params: { base: 'main', file_count: '2', first_file: 'src/core.ts', ref: 'B-42' },
          details_json: JSON.stringify({
            schema: 1,
            type: 'merge_conflict',
            batch_ref: 'B-42',
            base_branch: 'main',
            conflict_files: ['src/core.ts', 'src/utils.ts'],
            raw_reason:
              'CONFLICT (content): Merge conflict in src/core.ts\nCONFLICT (content): Merge conflict in src/utils.ts',
          }),
          created_at: '2026-12-20T10:00:00Z',
        },
        {
          id: 'ev-2',
          repo_full_name: 'acme/app',
          pr_number: 102,
          kind: 'ejected',
          message:
            'Merge conflict during B-41 against `develop`: CONFLICT (content): Merge conflict in docs/guide.md; CONFLICT (content): Merge conflict in README.md',
          created_at: '2026-12-20T09:50:00Z',
        },
        {
          id: 'ev-3',
          repo_full_name: 'acme/app',
          pr_number: 103,
          kind: 'merged',
          message: 'Auto-merged PR #103',
          created_at: '2026-12-20T09:40:00Z',
        },
      ],
    })

    renderAuditLog('/events')

    // Structured event renders localized concise summary + conflict files badge
    expect((await screen.findAllByText('与 main 合并冲突（2 个文件）')).length).toBeGreaterThanOrEqual(1)
    expect(screen.getAllByText('2 个冲突文件').length).toBeGreaterThanOrEqual(1)

    // Legacy event renders concise localized summary in table instead of raw 150-char wall
    expect(screen.getAllByText('与 develop 合并冲突（2 个文件）').length).toBeGreaterThanOrEqual(1)

    // Desktop table: only the 2 conflict rows are expandable (not short ev-3)
    const table = screen.getByRole('table')
    const expandBtns = within(table).getAllByRole('button', { name: '查看详情' })
    expect(expandBtns).toHaveLength(2)

    // Expand structured row in desktop table -> shows conflict files list, rebase command, and raw output
    fireEvent.click(expandBtns[0])
    const expandedPanel = within(table).getByTestId('event-detail-panel')
    expect(expandedPanel).toHaveTextContent('src/core.ts')
    expect(expandedPanel).toHaveTextContent('src/utils.ts')
    expect(expandedPanel).toHaveTextContent('git fetch origin && git rebase origin/main')
    expect(expandedPanel).toHaveTextContent('CONFLICT (content): Merge conflict in src/core.ts')

    // Mobile card view on narrow viewport renders inline expandable conflict cards
    cleanup()
    vi.spyOn(window, 'matchMedia').mockImplementation(
      (query: string) =>
        ({
          matches: false,
          media: query,
          onchange: null,
          addListener: vi.fn(),
          removeListener: vi.fn(),
          addEventListener: vi.fn(),
          removeEventListener: vi.fn(),
          dispatchEvent: vi.fn(),
        }) as unknown as MediaQueryList,
    )
    renderAuditLog('/events')
    const mobileCards = await screen.findByTestId('audit-events-mobile-cards')
    const mobileDetailBtns = within(mobileCards).getAllByRole('button', { name: '查看详情' })
    expect(mobileDetailBtns).toHaveLength(2)
    fireEvent.click(mobileDetailBtns[1])
    expect(within(mobileCards).getByTestId('event-detail-panel')).toHaveTextContent('docs/guide.md')
    expect(mobileCards).toHaveTextContent('git fetch origin && git rebase origin/develop')
  })

  it('exposes pure queue event kinds without dead or security audit entries', () => {
    expect(ALL_EVENT_KINDS).toContain('merge_reconciled')
    expect(ALL_EVENT_KINDS).toContain('dry_run_check')
    expect(ALL_EVENT_KINDS).not.toContain('dry_run_skip')
    expect(ALL_EVENT_KINDS).not.toContain('auth_login')
    expect(getEventMeta('merge_reconciled', 'en').label).toBe('Merge Reconciled')
    expect(getEventMeta('merge_reconciled', 'zh-CN').label).toBe('合入状态对账确认')
  })

  it('syncs server sort_by/sort_dir to URL, resets page on sort change, and supports rowContextMenu filter actions', async () => {
    const listEventsSpy = vi.spyOn(api, 'listEvents').mockResolvedValue({
      total: 80,
      events: [
        {
          id: '0195b4e2-3d9a-7000-8000-000000000201',
          repo_full_name: 'acme/api',
          pr_number: 77,
          kind: 'ejected',
          head_sha: 'abcdef1234567890',
          message: 'CI failed',
          created_at: '2026-12-20T10:00:00Z',
        },
      ],
    })

    renderAuditLog('/events?page=2')

    const repoHeaderBtn = await screen.findByRole('button', { name: /Repo \/ PR/i })
    fireEvent.click(repoHeaderBtn)

    await waitFor(() => {
      expect(screen.getByTestId('audit-loc')).toHaveTextContent('/events?sort_by=repo&sort_dir=asc')
      expect(listEventsSpy).toHaveBeenCalledWith(
        expect.objectContaining({ sort_by: 'repo', sort_dir: 'asc', offset: 0 }),
      )
    })

    const table = screen.getByRole('table')
    const dataRow = within(table).getAllByRole('row')[1]
    fireEvent.contextMenu(dataRow)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Filter by PR' }))

    await waitFor(() => {
      expect(screen.getByTestId('audit-loc')).toHaveTextContent('pr=77')
    })
  })
})
