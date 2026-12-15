import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { TraceLogsPanel } from './TraceLogsPanel'
import { api } from '../api/client'

vi.mock('../api/client', () => ({ api: { getLogs: vi.fn() } }))

const log = (id: number, body: string) => ({
  id,
  ingestedAt: '2026-12-01T10:00:00Z',
  severityNumber: 17,
  severityText: 'ERROR',
  body,
  attributes: { 'k.v': `attr-${id}` },
})

describe('TraceLogsPanel', () => {
  beforeEach(() => vi.clearAllMocks())

  it('asks for the logs of the trace over a 30 day window', async () => {
    vi.mocked(api.getLogs).mockResolvedValue({ logs: [], total: 0 } as never)
    render(<TraceLogsPanel traceId="t1" />)
    await waitFor(() => expect(api.getLogs).toHaveBeenCalled())
    const params = vi.mocked(api.getLogs).mock.calls[0][0] as { traceId: string; from: string; to: string; limit: number }
    expect(params.traceId).toBe('t1')
    expect(params.limit).toBe(200)
    const days = (Date.parse(params.to) - Date.parse(params.from)) / 86400000
    expect(days).toBeCloseTo(30, 3)
    expect(await screen.findByText('No logs found for this trace.')).toBeTruthy()
    expect(screen.getByText('none found')).toBeTruthy()
  })

  it('lists the logs with their total and expands one to show its attributes', async () => {
    vi.mocked(api.getLogs).mockResolvedValue({ logs: [log(1, 'first'), log(2, 'second')], total: 2 } as never)
    render(<TraceLogsPanel traceId="t1" />)
    expect(await screen.findByText('first')).toBeTruthy()
    expect(screen.getByText('2 matching')).toBeTruthy()
    expect(screen.queryByText(/attr-1/)).toBeNull()
    fireEvent.click(screen.getByText('first'))
    expect(screen.getByText(/attr-1/)).toBeTruthy()
    expect(screen.queryByText(/attr-2/)).toBeNull()
    fireEvent.click(screen.getByText('first'))
    expect(screen.queryByText(/attr-1/)).toBeNull()
  })

  it('shows an empty body marker', async () => {
    vi.mocked(api.getLogs).mockResolvedValue({ logs: [log(1, '')], total: 1 } as never)
    render(<TraceLogsPanel traceId="t1" />)
    expect(await screen.findByText('(empty)')).toBeTruthy()
  })
})
