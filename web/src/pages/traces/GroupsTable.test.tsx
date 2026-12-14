import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { TraceGroupSummary } from '../../api/types'
import { GroupsTable } from './GroupsTable'

const group = (over: Partial<TraceGroupSummary>): TraceGroupSummary => ({
  operation: 'GET /ok',
  service: 'web',
  count: 1200,
  errorCount: 0,
  errorRate: 0,
  p50Us: 1000,
  p95Us: 2000,
  p99Us: 3000,
  ...over,
})

describe('GroupsTable source label', () => {
  const render2 = (groups: TraceGroupSummary[]) =>
    render(<GroupsTable groups={groups} loading={false} onOpen={vi.fn()} onExclude={vi.fn()} />)

  it('labels nothing for an empty result', () => {
    render2([])
    expect(screen.queryByTestId('source-label')).toBeNull()
  })

  it('reads the source from every row, not the first', () => {
    render2([group({}), group({ operation: 'GET /two', source: 'spans' })])
    expect(screen.getByTestId('source-label')).toHaveTextContent('stored spans')
  })

  it('says mixed when the rows come from different stores', () => {
    render2([group({ source: 'rollups' }), group({ operation: 'GET /two', source: 'spans' })])
    expect(screen.getByTestId('source-label')).toHaveTextContent('mixed sources')
  })
})

describe('GroupsTable', () => {
  it('shows the loading row instead of the groups while loading', () => {
    render(<GroupsTable groups={[group({})]} loading onOpen={vi.fn()} onExclude={vi.fn()} />)
    expect(screen.getByText('Loading...')).toBeInTheDocument()
    expect(screen.queryByText('GET /ok')).toBeNull()
  })

  it('says so when there are no groups', () => {
    render(<GroupsTable groups={[]} loading={false} onOpen={vi.fn()} onExclude={vi.fn()} />)
    expect(screen.getByText('No traces found')).toBeInTheDocument()
  })

  it('formats a group and opens it on a row click', () => {
    const onOpen = vi.fn()
    render(<GroupsTable groups={[group({ errorCount: 3, errorRate: 0.0025 })]} loading={false} onOpen={onOpen} onExclude={vi.fn()} />)
    expect(screen.getByText('1,200')).toBeInTheDocument()
    expect(screen.getByText('0.3%')).toBeInTheDocument()
    fireEvent.click(screen.getByText('GET /ok'))
    expect(onOpen).toHaveBeenCalledWith('GET /ok', 'web')
  })

  it('excludes an operation without opening it', () => {
    const onOpen = vi.fn()
    const onExclude = vi.fn()
    render(<GroupsTable groups={[group({})]} loading={false} onOpen={onOpen} onExclude={onExclude} />)
    fireEvent.click(screen.getByTitle('Exclude "GET /ok" from results'))
    expect(onExclude).toHaveBeenCalledWith('GET /ok')
    expect(onOpen).not.toHaveBeenCalled()
  })
})
