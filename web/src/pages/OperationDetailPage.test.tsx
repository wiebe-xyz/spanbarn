import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { OperationDetailPage } from './OperationDetailPage'
import { TimeRangeProvider } from '../contexts/TimeRangeContext'
import { api } from '../api/client'
import type { TimeseriesBucket, TraceSummary } from '../api/types'

vi.mock('../api/client', () => ({
  api: {
    getTimeseries: vi.fn(),
    searchTraces: vi.fn(),
  },
}))

// recharts does not lay out in jsdom; render each line's name so the tests can see which series are drawn.
vi.mock('recharts', () => {
  const Wrap = ({ children }: { children?: React.ReactNode }) => <div>{children}</div>
  return {
    LineChart: Wrap,
    BarChart: Wrap,
    AreaChart: Wrap,
    ResponsiveContainer: Wrap,
    Line: ({ name }: { name?: string }) => <span data-testid="line">{name}</span>,
    Bar: () => null,
    Area: () => null,
    XAxis: () => null,
    YAxis: () => null,
    Tooltip: () => null,
    Legend: () => null,
    CartesianGrid: () => null,
  }
})

const mockedTimeseries = vi.mocked(api.getTimeseries)
const mockedSearch = vi.mocked(api.searchTraces)

const bucket: TimeseriesBucket = {
  bucket: '2026-12-14T10:00:00Z',
  count: 10,
  errorCount: 1,
  p50Us: 1000,
  p95Us: 2000,
  p99Us: 3000,
}

function trace(id: string): TraceSummary {
  return {
    traceId: id,
    rootSpanName: `root-${id}`,
    rootService: 'api',
    durationUs: 1500,
    spanCount: 3,
    status: 'ok',
    startTime: '2026-12-14T10:00:00Z',
  }
}

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/services/api/operations/GET%20%2Fusers']}>
      <TimeRangeProvider>
        <Routes>
          <Route path="/services/:service/operations/:operation" element={<OperationDetailPage />} />
        </Routes>
      </TimeRangeProvider>
    </MemoryRouter>,
  )
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((res) => {
    resolve = res
  })
  return { promise, resolve }
}

const hasSkeleton = (container: HTMLElement) => container.querySelector('.skeleton') !== null

describe('OperationDetailPage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockedTimeseries.mockResolvedValue([bucket])
    mockedSearch.mockResolvedValue([trace('aaaaaaaaaaaaaaaaaaaa')])
  })

  it('shows the skeleton until the first fetch settles, then the traces', async () => {
    const pending = deferred<TraceSummary[]>()
    mockedSearch.mockReturnValueOnce(pending.promise)

    const { container } = renderPage()
    expect(hasSkeleton(container)).toBe(true)

    pending.resolve([trace('aaaaaaaaaaaaaaaaaaaa')])
    expect(await screen.findByText('root-aaaaaaaaaaaaaaaaaaaa')).toBeDefined()
    expect(hasSkeleton(container)).toBe(false)
    expect(mockedTimeseries).toHaveBeenCalledTimes(1)
    expect(mockedSearch.mock.calls[0][0]).toMatchObject({ service: 'api', operation: 'GET /users', limit: 20 })
  })

  it('fetches the previous window of the same length when Compare is on', async () => {
    renderPage()
    await screen.findByText('root-aaaaaaaaaaaaaaaaaaaa')
    expect(screen.queryByText('prev p50')).toBeNull()

    fireEvent.click(screen.getByText('Compare'))

    await screen.findByText('prev p50')
    // One call for the first load, then the current and the previous window.
    expect(mockedTimeseries).toHaveBeenCalledTimes(3)
    const [, , from, to] = mockedTimeseries.mock.calls[1]
    const [, , prevFrom, prevTo] = mockedTimeseries.mock.calls[2]
    expect(prevTo).toBe(from)
    expect(new Date(to).getTime() - new Date(from).getTime()).toBe(new Date(prevTo).getTime() - new Date(prevFrom).getTime())
  })

  it('shows the skeleton again when the range changes and queries the new window', async () => {
    const { container } = renderPage()
    await screen.findByText('root-aaaaaaaaaaaaaaaaaaaa')

    const pending = deferred<TraceSummary[]>()
    mockedSearch.mockReturnValueOnce(pending.promise)
    fireEvent.click(screen.getByText('4h'))

    await waitFor(() => expect(hasSkeleton(container)).toBe(true))
    const [, , from, to] = mockedTimeseries.mock.calls[1]
    expect(new Date(to).getTime() - new Date(from).getTime()).toBe(4 * 3600_000)

    pending.resolve([trace('bbbbbbbbbbbbbbbbbbbb')])
    expect(await screen.findByText('root-bbbbbbbbbbbbbbbbbbbb')).toBeDefined()
    expect(hasSkeleton(container)).toBe(false)
  })
})
