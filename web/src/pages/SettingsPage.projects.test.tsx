import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { SettingsPage } from './SettingsPage'

vi.mock('../components/ProjectAPIKeys', () => ({ ProjectAPIKeys: () => null }))

const SETTINGS = {
  'ingest.sample_ratio.default': '500',
  'ingest.sample_ratio.project.2': '20',
  'retention.max_hours.project.2': '72',
}

let puts: Record<string, string>[]

beforeEach(() => {
  puts = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url.startsWith('/api/v1/stats')) return Promise.resolve(new Response('{}', { status: 503 }))
      if (url === '/api/v1/projects') {
        return Promise.resolve(new Response(JSON.stringify([
          { id: 3, slug: 'zeta', name: 'Zeta', status: 'active', createdAt: '2026-10-01T10:00:00Z' },
          { id: 2, slug: 'alpha', name: 'Alpha', status: 'active', createdAt: '2026-10-01T10:00:00Z' },
          { id: 9, slug: 'gone', name: 'Gone', status: 'archived', createdAt: '2026-10-01T10:00:00Z' },
        ])))
      }
      if (url.startsWith('/api/v1/settings') && init?.method === 'PUT') {
        puts.push(JSON.parse(String(init.body)))
        return Promise.resolve(new Response('{}'))
      }
      if (url.startsWith('/api/v1/settings')) return Promise.resolve(new Response(JSON.stringify(SETTINGS)))
      return Promise.resolve(new Response('[]'))
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

async function renderPanel(title: string): Promise<HTMLElement> {
  render(
    <MemoryRouter>
      <SettingsPage />
    </MemoryRouter>,
  )
  const heading = await screen.findByText(title)
  return heading.closest('.card') as HTMLElement
}

describe('Ingest Sampling panel', () => {
  it('lists active projects by slug with stored ratios and the effective rate', async () => {
    const card = await renderPanel('Ingest Sampling')
    const rows = within(card).getAllByRole('row').slice(1)
    expect(rows).toHaveLength(2)
    expect(rows[0]).toHaveTextContent('alpha')
    expect(rows[0]).toHaveTextContent('1 in 20')
    expect(rows[1]).toHaveTextContent('zeta')
    expect(rows[1]).toHaveTextContent('1 in 500')
    expect((within(card).getAllByRole('spinbutton')[0] as HTMLInputElement).value).toBe('500')
  })

  it('saves one project ratio under its own key', async () => {
    const card = await renderPanel('Ingest Sampling')
    const row = within(card).getAllByRole('row')[2]
    fireEvent.change(within(row).getByRole('spinbutton'), { target: { value: '7' } })
    fireEvent.click(within(row).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(puts).toEqual([{ 'ingest.sample_ratio.project.3': '7' }]))
    expect(await within(row).findByRole('button', { name: '✓' })).toBeTruthy()
  })

  it('saves the global default', async () => {
    const card = await renderPanel('Ingest Sampling')
    const global = within(card).getAllByRole('spinbutton')[0]
    fireEvent.change(global, { target: { value: '250' } })
    fireEvent.click(global.parentElement!.querySelector('button')!)
    await waitFor(() => expect(puts).toEqual([{ 'ingest.sample_ratio.default': '250' }]))
  })
})

describe('Per-project Retention Caps panel', () => {
  it('sends both caps for the row in one PUT', async () => {
    const card = await renderPanel('Per-project Retention Caps')
    const row = within(card).getAllByRole('row')[1]
    expect(row).toHaveTextContent('alpha')
    const [hours, traces] = within(row).getAllByRole('spinbutton') as HTMLInputElement[]
    expect(hours.value).toBe('72')
    fireEvent.change(traces, { target: { value: '1000' } })
    fireEvent.click(within(row).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(puts).toEqual([{
        'retention.max_hours.project.2': '72',
        'retention.max_traces.project.2': '1000',
      }]),
    )
  })
})
