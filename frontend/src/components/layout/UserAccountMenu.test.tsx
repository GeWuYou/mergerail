import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { AppAvatar } from '@gewuyou/gkit-ui'
import { getUserInitials, UserAccountMenu } from './UserAccountMenu'
import { useUIStore } from '@/stores/uiStore'
import type { UserProfile } from '@/api/client'

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="loc">{`${loc.pathname}${loc.search}`}</div>
}

const sampleUser: UserProfile = {
  id: '0195b4e2-3d9a-7000-8000-000000000001',
  username: 'gewuyou',
  display_name: 'Ge WuYou',
  avatar_url: 'https://example.com/avatar.png',
  source: 'gitea_oauth',
  role: 'admin',
  disabled: false,
  created_at: '2026-01-01T00:00:00Z',
}

describe('AppAvatar & UserAccountMenu', () => {
  beforeEach(() => {
    useUIStore.getState().setLocale('en')
  })

  afterEach(() => {
    cleanup()
    vi.restoreAllMocks()
  })

  it('computes initials and falls back cleanly when avatar image errors', () => {
    expect(getUserInitials('Ge WuYou', 'gewuyou')).toBe('GW')
    const { rerender, container } = render(
      <AppAvatar src="https://example.com/broken.png" alt="Ge WuYou" fallback="GW" size="md" />,
    )

    const img = container.querySelector('img')
    expect(img).not.toBeNull()
    fireEvent.error(img!)

    expect(container.querySelector('img')).toBeNull()
    expect(screen.getByText('GW')).toBeInTheDocument()

    rerender(<AppAvatar src="https://example.com/fresh.png" alt="Ge WuYou" fallback="GW" size="md" />)
    const freshImg = container.querySelector('img')
    expect(freshImg).not.toBeNull()
    expect(freshImg?.getAttribute('src')).toBe('https://example.com/fresh.png')
  })

  it('renders account menu identity header, quick navigation links, and destructive sign out', async () => {
    const onLogout = vi.fn()
    render(
      <MemoryRouter initialEntries={['/']}>
        <UserAccountMenu user={sampleUser} onLogout={onLogout} />
        <LocationProbe />
      </MemoryRouter>,
    )

    const trigger = screen.getByRole('button', { name: 'Account menu' })
    expect(trigger).toHaveTextContent('Ge WuYou')

    fireEvent.pointerDown(trigger)
    fireEvent.click(trigger)

    await waitFor(() => {
      expect(screen.getByText('@gewuyou')).toBeInTheDocument()
      expect(screen.getByText('Admin')).toBeInTheDocument()
      expect(screen.getByText('Gitea OAuth2')).toBeInTheDocument()
    })

    const passkeysItem = screen.getByRole('menuitem', { name: 'Passkeys' })
    fireEvent.click(passkeysItem)
    await waitFor(() => {
      expect(screen.getByTestId('loc')).toHaveTextContent('/access?tab=passkeys')
    })

    fireEvent.pointerDown(trigger)
    fireEvent.click(trigger)
    const signOutItem = await screen.findByRole('menuitem', { name: 'Sign Out' })
    fireEvent.click(signOutItem)
    expect(onLogout).toHaveBeenCalledTimes(1)
  })
})
