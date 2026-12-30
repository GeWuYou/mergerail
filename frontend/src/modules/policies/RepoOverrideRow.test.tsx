import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { getMessages } from '@/locales'
import { buildRepoOverrideContextActions } from './repoOverrideActions'
import { RepoOverrideRow } from './RepoOverrideRow'

describe('RepoOverrideRow lane badge', () => {
  afterEach(() => {
    cleanup()
  })

  it('shows compact lane count badge only when lanes are configured', () => {
    const t = getMessages('en')
    const { rerender } = render(
      <RepoOverrideRow
        override={{
          repo_full_name: 'acme/mono',
          paused: false,
          lanes: [
            { name: 'frontend', paths: ['web/**'] },
            { name: 'backend', paths: ['api/**'] },
          ],
        }}
        canWritePolicies={false}
        t={t}
        onEdit={vi.fn()}
        onDelete={vi.fn()}
      />,
    )

    expect(screen.getByText('2 lanes')).toBeInTheDocument()

    rerender(
      <RepoOverrideRow
        override={{
          repo_full_name: 'acme/plain',
          paused: false,
        }}
        canWritePolicies={false}
        t={t}
        onEdit={vi.fn()}
        onDelete={vi.fn()}
      />,
    )

    expect(screen.queryByText(/lanes/i)).not.toBeInTheDocument()
  })

  it('gates repo override context menu edit/delete actions by policies.write', () => {
    const baseOpts = {
      override: { repo_full_name: 'acme/mono', paused: false },
      locale: 'en' as const,
      onInspectPolicy: vi.fn(),
      onNavigateHistory: vi.fn(),
      onCopyRepo: vi.fn(),
      onEdit: vi.fn(),
      onDelete: vi.fn(),
    }
    const viewerKeys = buildRepoOverrideContextActions({ ...baseOpts, canWritePolicies: false }).map((a) => a.key)
    expect(viewerKeys).toEqual(['inspect-policy', 'view-history', 'copy-repo'])

    const writerActions = buildRepoOverrideContextActions({ ...baseOpts, canWritePolicies: true })
    expect(writerActions.map((a) => a.key)).toEqual(['inspect-policy', 'view-history', 'copy-repo', 'edit', 'delete'])
    writerActions.find((a) => a.key === 'delete')?.onSelect?.()
    expect(baseOpts.onDelete).toHaveBeenCalledWith({ owner: 'acme', repo: 'mono' })
  })
})
