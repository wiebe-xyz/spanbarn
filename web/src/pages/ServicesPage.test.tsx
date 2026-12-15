import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { ServicesPage } from './ServicesPage'

const mocked = vi.hoisted(() => ({ getServices: vi.fn() }))

vi.mock('../api/client', () => ({ api: mocked }))

function Where() {
  const loc = useLocation()
  return <div data-testid="where">{loc.pathname + loc.search}</div>
}

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/services']}>
      <Routes>
        <Route path="/services" element={<ServicesPage />} />
        <Route path="/services/:service" element={<Where />} />
      </Routes>
    </MemoryRouter>,
  )
}

const svc = (service: string, spanCount: number) => ({
  service, spanCount, errorCount: 0, errorRate: 0, p50Us: 1000, p95Us: 2000, p99Us: 3000,
})

beforeEach(() => {
  mocked.getServices.mockReset().mockResolvedValue([svc('alpha', 10), svc('beta', 50), svc('gamma', 30)])
})

const order = () => screen.getAllByRole('row').slice(1).map((r) => r.querySelector('td')?.textContent)

describe('ServicesPage', () => {
  it('lists the services by request count, busiest first', async () => {
    renderPage()
    await screen.findByText('beta')
    expect(order()).toEqual(['beta', 'gamma', 'alpha'])
  })

  it('sorts by the clicked header, flipping the direction on a second click', async () => {
    renderPage()
    await screen.findByText('beta')
    fireEvent.click(screen.getByRole('columnheader', { name: /^Service/ }))
    expect(order()).toEqual(['alpha', 'beta', 'gamma'])
    fireEvent.click(screen.getByRole('columnheader', { name: /^Service/ }))
    expect(order()).toEqual(['gamma', 'beta', 'alpha'])
  })

  it('filters by the search text and explains an empty result', async () => {
    renderPage()
    await screen.findByText('beta')
    const box = screen.getByPlaceholderText('Filter services...')
    fireEvent.change(box, { target: { value: 'AL' } })
    expect(order()).toEqual(['alpha'])
    fireEvent.change(box, { target: { value: 'zzz' } })
    expect(screen.getByText('No services match your filter')).toBeTruthy()
  })

  it('says so when the range has no services', async () => {
    mocked.getServices.mockResolvedValue([])
    renderPage()
    expect(await screen.findByText('No services found for this time range')).toBeTruthy()
  })

  it('opens the service with the entry point kind when its row is clicked', async () => {
    renderPage()
    fireEvent.click(await screen.findByText('gamma'))
    await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('/services/gamma?kind=server'))
  })

  it('carries the all-spans choice to the service page', async () => {
    renderPage()
    await screen.findByText('gamma')
    fireEvent.click(screen.getByRole('button', { name: 'Entry points' }))
    fireEvent.click(await screen.findByText('gamma'))
    await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('/services/gamma?kind=all'))
  })

  it('leaves the trend header unsortable', async () => {
    renderPage()
    await screen.findByText('beta')
    fireEvent.click(screen.getByRole('columnheader', { name: 'Trend' }))
    expect(order()).toEqual(['beta', 'gamma', 'alpha'])
    expect(screen.getByRole('columnheader', { name: 'Trend' }).style.cursor).toBe('')
  })
})
