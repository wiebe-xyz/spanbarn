import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { OperationsPage } from './OperationsPage'

const mocked = vi.hoisted(() => ({
  getOperations: vi.fn(),
  getTimeseries: vi.fn(),
}))

vi.mock('../api/client', () => ({ api: mocked }))
vi.mock('../components/ServiceVersions', () => ({ ServiceVersions: () => null }))
vi.mock('recharts', () => ({
  AreaChart: () => null, Area: () => null, XAxis: () => null, YAxis: () => null,
  Tooltip: () => null, ResponsiveContainer: () => null, CartesianGrid: () => null,
}))

function Search() {
  return <div data-testid="search">{useLocation().search}</div>
}

function renderAt(url: string) {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <Routes>
        <Route path="/services/:service" element={<><OperationsPage /><Search /></>} />
      </Routes>
    </MemoryRouter>,
  )
}

const kindOf = (call: unknown[]) => call[3]

beforeEach(() => {
  mocked.getOperations.mockReset().mockResolvedValue([])
  mocked.getTimeseries.mockReset().mockResolvedValue([])
})

describe('OperationsPage kind filter', () => {
  it('starts on the entry points without a kind param', async () => {
    renderAt('/services/api')
    await waitFor(() => expect(mocked.getOperations).toHaveBeenCalled())
    expect(kindOf(mocked.getOperations.mock.calls[0])).toBe('server')
    expect(screen.getByRole('combobox', { name: 'Span kind' })).toHaveValue('server')
  })

  it('reads every kind from kind=all and a named kind from the param', async () => {
    const { unmount } = renderAt('/services/api?kind=all')
    await waitFor(() => expect(mocked.getOperations).toHaveBeenCalled())
    expect(kindOf(mocked.getOperations.mock.calls[0])).toBe('')
    unmount()
    mocked.getOperations.mockClear()
    renderAt('/services/api?kind=client')
    await waitFor(() => expect(mocked.getOperations).toHaveBeenCalled())
    expect(kindOf(mocked.getOperations.mock.calls[0])).toBe('client')
  })

  it('refetches and writes the choice to the URL', async () => {
    renderAt('/services/api')
    await waitFor(() => expect(mocked.getOperations).toHaveBeenCalledTimes(1))
    fireEvent.change(screen.getByRole('combobox', { name: 'Span kind' }), { target: { value: '' } })
    await waitFor(() => expect(screen.getByTestId('search')).toHaveTextContent('?kind=all'))
    await waitFor(() => expect(kindOf(mocked.getOperations.mock.calls.at(-1)!)).toBe(''))
    fireEvent.change(screen.getByRole('combobox', { name: 'Span kind' }), { target: { value: 'producer' } })
    await waitFor(() => expect(screen.getByTestId('search')).toHaveTextContent('?kind=producer'))
  })
})
