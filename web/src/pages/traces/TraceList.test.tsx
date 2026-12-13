import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import type { TraceSummary } from '../../api/types'
import { TraceList } from './TraceList'
import { PAGE_SIZE } from './useTracesData'

const trace = (over: Partial<TraceSummary>): TraceSummary => ({
  traceId: 'a'.repeat(32),
  rootSpanName: 'GET /ok',
  rootService: 'web',
  durationUs: 1000,
  spanCount: 2,
  status: 'ok',
  startTime: '2026-10-01T10:00:00Z',
  hasRoot: true,
  orphanCount: 0,
  ...over,
})

function Where() {
  return <div data-testid="where">{useLocation().pathname}</div>
}

function renderList(props: Partial<React.ComponentProps<typeof TraceList>>) {
  return render(
    <MemoryRouter initialEntries={['/traces']}>
      <Routes>
        <Route
          path="*"
          element={<>
            <TraceList traces={[]} loading={false} offset={0} onPage={vi.fn()} onExclude={vi.fn()} {...props} />
            <Where />
          </>}
        />
      </Routes>
    </MemoryRouter>,
  )
}

describe('TraceList', () => {
  it('shows the loading and the empty row, and no pager without traces', () => {
    const { unmount } = renderList({ loading: true })
    expect(screen.getByText('Loading...')).toBeInTheDocument()
    unmount()
    renderList({})
    expect(screen.getByText('No traces found')).toBeInTheDocument()
    expect(screen.queryByText('Next')).toBeNull()
  })

  it('opens a trace on a row click, but not when retention evicted its spans', () => {
    renderList({ traces: [trace({}), trace({ traceId: 'b'.repeat(32), rootSpanName: 'GET /gone', spansAvailable: false })] })
    fireEvent.click(screen.getByText('GET /gone'))
    expect(screen.getByTestId('where')).toHaveTextContent('/traces')
    fireEvent.click(screen.getByText('GET /ok'))
    expect(screen.getByTestId('where')).toHaveTextContent(`/traces/${'a'.repeat(32)}`)
  })

  it('excludes the root span name without opening the trace', () => {
    const onExclude = vi.fn()
    renderList({ traces: [trace({})], onExclude })
    fireEvent.click(screen.getByTitle('Exclude "GET /ok" from results'))
    expect(onExclude).toHaveBeenCalledWith('GET /ok')
    expect(screen.getByTestId('where')).toHaveTextContent('/traces')
    expect(screen.getByTestId('where')).not.toHaveTextContent('/traces/')
  })

  it('pages by PAGE_SIZE and disables the ends', () => {
    const onPage = vi.fn()
    const full = Array.from({ length: PAGE_SIZE }, (_, i) => trace({ traceId: String(i).padStart(32, '0') }))
    renderList({ traces: full, offset: PAGE_SIZE, onPage })
    expect(screen.getByText(`Showing ${PAGE_SIZE + 1} - ${PAGE_SIZE * 2}`)).toBeInTheDocument()
    fireEvent.click(screen.getByText('Previous'))
    expect(onPage).toHaveBeenLastCalledWith(0)
    fireEvent.click(screen.getByText('Next'))
    expect(onPage).toHaveBeenLastCalledWith(PAGE_SIZE * 2)
  })

  it('disables Previous on the first page and Next on a short page', () => {
    renderList({ traces: [trace({})], offset: 0 })
    expect(screen.getByText('Previous')).toBeDisabled()
    expect(screen.getByText('Next')).toBeDisabled()
  })
})
