import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { AlertRow } from './AlertRow'
import type { Alert } from '../../api/types'

const stored = (over: Partial<Alert>): Alert => ({
  id: 7,
  projectId: 1,
  service: 'api',
  operation: 'GET /users',
  environment: '',
  type: 'latency',
  threshold: 250,
  comparisonWindow: 15,
  cooldownMinutes: 30,
  webhookUrl: '',
  email: 'ops@example.com',
  enabled: true,
  createdAt: '2026-12-14T00:00:00Z',
  ...over,
})

const renderRow = (a: Alert, handlers = { onToggleEnabled: vi.fn(), onEdit: vi.fn(), onDelete: vi.fn() }) => {
  render(<table><tbody><AlertRow alert={a} {...handlers} /></tbody></table>)
  return handlers
}

describe('AlertRow', () => {
  it('shows a service alert with its operation, kind badge and condition', () => {
    renderRow(stored({}))
    expect(screen.getByText('api')).toBeTruthy()
    expect(screen.getByText(/GET \/users/)).toBeTruthy()
    expect(screen.getByText('Latency')).toBeTruthy()
    expect(screen.getByText(/> 250 ms/)).toBeTruthy()
    expect(screen.getByText('over 15m')).toBeTruthy()
    expect(screen.getByText('ops@example.com')).toBeTruthy()
  })

  it('shows a metric alert by its metric name and how long it has to hold', () => {
    renderRow(stored({ type: 'metric_threshold', service: '', operation: '', metricName: 'queue.depth', metricAgg: 'p95', threshold: 100, forMinutes: 5 }))
    expect(screen.getByText('queue.depth')).toBeTruthy()
    expect(screen.getByText('Metric')).toBeTruthy()
    expect(screen.getByText(/p95 > 100/)).toBeTruthy()
    expect(screen.getByText('for 5m')).toBeTruthy()
  })

  it('hands the alert to the toggle, edit and delete handlers', () => {
    const a = stored({})
    const h = renderRow(a)
    fireEvent.click(screen.getByTitle('Click to disable'))
    fireEvent.click(screen.getByTitle('Edit'))
    fireEvent.click(screen.getByTitle('Delete'))
    expect(h.onToggleEnabled).toHaveBeenCalledWith(a)
    expect(h.onEdit).toHaveBeenCalledWith(a)
    expect(h.onDelete).toHaveBeenCalledWith(7)
  })

  it('reads a paused alert as paused', () => {
    renderRow(stored({ enabled: false }))
    expect(screen.getByText('Paused')).toBeTruthy()
    expect(screen.getByTitle('Click to enable')).toBeTruthy()
  })
})
