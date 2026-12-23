import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { LoginPage } from './LoginPage'
import { signinErrorMessage, generalSigninError } from '../signinError'

vi.mock('../api/client', () => ({
  api: { login: vi.fn() },
  ApiError: class ApiError extends Error {},
}))

function visit(search: string) {
  window.history.pushState({}, '', '/login' + search)
  return render(
    <MemoryRouter>
      <LoginPage />
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(JSON.stringify({ oidc: { enabled: true, loginURL: '/api/v1/oidc/login' } }))),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.pushState({}, '', '/')
})

describe('sign-in error codes', () => {
  it.each(['expired', 'failed', 'unavailable', 'access_denied'])('shows a fixed message and a retry button for %s', (code) => {
    visit(`?error=${code}`)
    expect(screen.getByRole('alert').textContent).toBe(signinErrorMessage(code))
    const link = screen.getByRole('link', { name: 'Sign in again' })
    expect(link.getAttribute('href')).toBe('/api/v1/oidc/login')
  })

  it('gives an unknown code the general message and never shows URL text', () => {
    visit('?error=%3Cb%3Ehacked%3C%2Fb%3E')
    expect(screen.getByRole('alert').textContent).toBe(generalSigninError)
    expect(document.body.textContent).not.toContain('hacked')
  })

  it('does not restart OIDC on its own', () => {
    visit('?error=expired')
    expect(fetch).not.toHaveBeenCalled()
  })
})
