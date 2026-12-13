import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { AccountMenu } from './AccountMenu'
import { MobileTabBar } from './MobileTabBar'

const state = vi.hoisted(() => ({
  oidc: false,
  profile: null as { name: string; email: string; picture: string } | null,
  logout: vi.fn(),
}))

vi.mock('../api/iambarnWidget', () => ({
  useIambarnSession: () => null,
  useIambarnProfile: () => state.profile,
  iambarnLogout: state.logout,
}))
vi.mock('../api/clientConfig', () => ({ isOIDCSession: () => state.oidc }))

beforeEach(() => {
  state.oidc = false
  state.profile = null
  state.logout.mockReset()
})

describe('AccountMenu in the sidebar', () => {
  it('shows a Logout button for a local session and logs out', () => {
    render(<MemoryRouter><AccountMenu /></MemoryRouter>)
    fireEvent.click(screen.getByRole('button', { name: /logout/i }))
    expect(state.logout).toHaveBeenCalledTimes(1)
  })

  it('shows the profile name and opens the profile menu for an OIDC session', () => {
    state.oidc = true
    state.profile = { name: 'Wiebe', email: 'w@example.test', picture: '' }
    render(<MemoryRouter><AccountMenu /></MemoryRouter>)
    expect(screen.queryByText('Account settings')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /Wiebe/ }))
    expect(screen.getByText('Account settings')).toBeInTheDocument()
    // Initial of the name stands in for a missing picture.
    expect(screen.getByText('W')).toBeInTheDocument()
  })

  it('falls back to the email, then to "Account", and draws the picture when there is one', () => {
    state.oidc = true
    state.profile = { name: '', email: 'e@example.test', picture: 'https://pics.example.test/a.png' }
    const { container, rerender } = render(<MemoryRouter><AccountMenu /></MemoryRouter>)
    expect(screen.getByText('e@example.test')).toBeInTheDocument()
    expect(container.querySelector('img')).toHaveAttribute('src', 'https://pics.example.test/a.png')
    state.profile = null
    rerender(<MemoryRouter><AccountMenu /></MemoryRouter>)
    expect(screen.getByText('Account')).toBeInTheDocument()
    expect(screen.getByText('?')).toBeInTheDocument()
  })

  it('closes the profile menu on logout', () => {
    state.oidc = true
    state.profile = { name: 'Wiebe', email: '', picture: '' }
    render(<MemoryRouter><AccountMenu /></MemoryRouter>)
    fireEvent.click(screen.getByRole('button', { name: /Wiebe/ }))
    fireEvent.click(screen.getByRole('button', { name: /^logout$/i }))
    expect(state.logout).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Account settings')).toBeNull()
  })
})

describe('AccountMenu in the phone More menu', () => {
  it('closes the More menu and opens the profile menu from the account row', () => {
    state.oidc = true
    state.profile = { name: 'Wiebe', email: '', picture: '' }
    render(<MemoryRouter><MobileTabBar /></MemoryRouter>)
    fireEvent.click(screen.getByRole('button', { name: /more/i }))
    fireEvent.click(screen.getByRole('button', { name: /Wiebe/ }))
    // The More menu unmounts, the profile menu stays up.
    expect(screen.queryByRole('link', { name: 'Boards' })).toBeNull()
    expect(screen.getByText('Account settings')).toBeInTheDocument()
  })

  it('closes the More menu and logs out from the Logout row', () => {
    render(<MemoryRouter><MobileTabBar /></MemoryRouter>)
    fireEvent.click(screen.getByRole('button', { name: /more/i }))
    fireEvent.click(screen.getByRole('button', { name: /logout/i }))
    expect(state.logout).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('link', { name: 'Boards' })).toBeNull()
  })
})
