import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { SettingsPage } from './SettingsPage'

vi.mock('../components/ProjectAPIKeys', () => ({ ProjectAPIKeys: () => null }))

type Call = { method: string; url: string }
let calls: Call[]
const projectReads = () => calls.filter((c) => c.url === '/api/v1/projects').length
let setupStatus: number

beforeEach(() => {
  calls = []
  setupStatus = 201
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const method = init?.method ?? 'GET'
      calls.push({ method, url })
      if (url.startsWith('/api/v1/stats')) return Promise.resolve(new Response('{}', { status: 503 }))
      if (url === '/api/v1/projects/stats') {
        return Promise.resolve(new Response(JSON.stringify([{ projectId: 2, spanCount: 1500, errorCount: 30 }])))
      }
      if (url === '/api/v1/projects') {
        return Promise.resolve(new Response(JSON.stringify([
          { id: 1, slug: 'waiting', name: 'Waiting', status: 'pending', createdAt: '2026-10-01T10:00:00Z' },
          { id: 2, slug: 'live', name: 'Live', status: 'active', createdAt: '2026-10-01T10:00:00Z' },
        ])))
      }
      if (url.startsWith('/api/v1/setup/') && method === 'POST') {
        return Promise.resolve(new Response('# Guide', { status: setupStatus }))
      }
      if (url.startsWith('/api/v1/settings')) return Promise.resolve(new Response('{}'))
      return Promise.resolve(new Response('{}'))
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderPage() {
  return render(
    <MemoryRouter>
      <SettingsPage />
    </MemoryRouter>,
  )
}

describe('SettingsPage project approval', () => {
  it('lists pending and active projects apart, with counts for the active one', async () => {
    renderPage()
    expect(await screen.findByText('Pending Projects')).toBeInTheDocument()
    expect(screen.getByText('Waiting')).toBeInTheDocument()
    expect(screen.getByText('Live')).toBeInTheDocument()
    expect(screen.getByText('1,500')).toBeInTheDocument()
    expect(screen.getByText('(2.0%)')).toBeInTheDocument()
  })

  it('approves a pending project and reloads the list', async () => {
    renderPage()
    const approve = await screen.findByRole('button', { name: 'Approve' })
    const before = projectReads()
    fireEvent.click(approve)
    await waitFor(() => expect(calls).toContainEqual({ method: 'POST', url: '/api/v1/projects/1/approve' }))
    await waitFor(() => expect(projectReads()).toBeGreaterThan(before))
  })

  it('rejects a pending project', async () => {
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Reject' }))
    await waitFor(() => expect(calls).toContainEqual({ method: 'DELETE', url: '/api/v1/projects/1' }))
  })
})

describe('SettingsPage quick setup', () => {
  it('creates a project from the slug, shows its guide and reloads the list', async () => {
    renderPage()
    const input = await screen.findByLabelText('Project slug')
    const create = screen.getByRole('button', { name: 'Create project' })
    expect(create).toBeDisabled()
    fireEvent.change(input, { target: { value: ' new-app ' } })
    const before = projectReads()
    fireEvent.click(create)
    await waitFor(() => expect(calls).toContainEqual({ method: 'POST', url: '/api/v1/setup/new-app' }))
    await waitFor(() => expect(projectReads()).toBeGreaterThan(before))
    expect(input).toHaveValue('')
  })

  it('shows the failure and keeps the slug when setup is refused', async () => {
    setupStatus = 403
    renderPage()
    const input = await screen.findByLabelText('Project slug')
    fireEvent.change(input, { target: { value: 'nope' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create project' }))
    expect(await screen.findByText(/Setup failed: Error: HTTP 403/)).toBeInTheDocument()
    expect(input).toHaveValue('nope')
  })
})
