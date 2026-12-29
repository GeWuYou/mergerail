import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { TooltipProvider, UnsavedChangesProvider } from '@gewuyou/gkit-ui'
import { api, ApiError, type UserProfile } from '@/api/client'
import { useUIStore } from '@/stores/uiStore'
import { AccessUsersTab } from '@/modules/access/AccessUsersTab'
import { RepoOverrideDrawer } from '@/modules/policies/RepoOverrideDrawer'
import { useRepoOverrideForm } from '@/modules/policies/useRepoOverrideForm'

function DrawerHarness({ onOpenChange }: { onOpenChange: (open: boolean) => void }) {
  const draft = useRepoOverrideForm()
  return (
    <RepoOverrideDrawer
      open
      onOpenChange={onOpenChange}
      editingRepoName={null}
      draft={draft}
      canWritePolicies
      saving={false}
      locale="en"
      existingOverrides={[]}
      onSubmit={(e) => e.preventDefault()}
      onSimulateDraft={() => {}}
    />
  )
}

describe('Frontend safety nets: dirty drawer guard & bulk confirm dialogs', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('guards closing dirty RepoOverrideDrawer via UnsavedChangesProvider confirmNavigation', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    vi.spyOn(api, 'listRepos').mockResolvedValue({ repos: [] })
    const onConfirm = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true)
    const onOpenChange = vi.fn()

    render(
      <TooltipProvider>
        <UnsavedChangesProvider warnOnBeforeUnload onConfirmNavigation={onConfirm}>
          <QueryClientProvider client={client}>
            <DrawerHarness onOpenChange={onOpenChange} />
          </QueryClientProvider>
        </UnsavedChangesProvider>
      </TooltipProvider>,
    )

    const repoInput = screen.getByPlaceholderText('acme/core-engine')
    fireEvent.change(repoInput, { target: { value: 'group/sub/project' } })

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1))
    expect(onOpenChange).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
  })

  it('requires ConfirmDialog for bulk user disable and reports partial failures via Promise.allSettled', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    vi.spyOn(api, 'fetchRoles').mockResolvedValue({ roles: [] })
    const updateSpy = vi
      .spyOn(api, 'updateUser')
      .mockResolvedValueOnce({
        id: 'u1',
        username: 'alice',
        display_name: 'Alice',
        source: 'manual',
        role: 'operator',
        disabled: true,
        created_at: '2026-01-01T00:00:00Z',
      })
      .mockRejectedValueOnce(new ApiError(403, 'forbidden', 'Cannot disable self'))
    const toastSpy = vi.fn()
    vi.spyOn(useUIStore.getState(), 'showToast').mockImplementation(toastSpy)

    const users: UserProfile[] = [
      {
        id: 'u1',
        username: 'alice',
        display_name: 'Alice',
        source: 'manual',
        role: 'operator',
        disabled: false,
        created_at: '2026-01-01T00:00:00Z',
      },
      {
        id: 'u2',
        username: 'bob',
        display_name: 'Bob',
        source: 'manual',
        role: 'admin',
        disabled: false,
        created_at: '2026-01-01T00:00:00Z',
      },
    ]

    render(
      <TooltipProvider>
        <QueryClientProvider client={client}>
          <AccessUsersTab users={users} isLoading={false} />
        </QueryClientProvider>
      </TooltipProvider>,
    )

    const checkboxes = screen.getAllByRole('checkbox')
    fireEvent.click(checkboxes[0])

    fireEvent.click(await screen.findByRole('button', { name: 'Disable selected' }))
    expect(updateSpy).not.toHaveBeenCalled()
    expect(await screen.findByText('Disable selected users?')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Confirm' }))
    await waitFor(() => expect(updateSpy).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(toastSpy).toHaveBeenCalledWith('warning', 'Completed 1 item(s); 1 failed.'))
  })
})
