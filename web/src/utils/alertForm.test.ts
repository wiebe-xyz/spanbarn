import { describe, it, expect } from 'vitest'
import { alertPayload, alertToForm, emptyForm, validateAlertForm } from './alertForm'
import type { Alert } from '../api/types'

const stored = (over: Partial<Alert>): Alert => ({
  id: 4,
  projectId: 9,
  service: 'api',
  operation: 'GET /users',
  environment: 'staging',
  type: 'latency',
  threshold: 250,
  comparisonWindow: 15,
  cooldownMinutes: 45,
  webhookUrl: 'https://hook.example/x',
  email: 'ops@example.com',
  enabled: false,
  createdAt: '2026-12-14T00:00:00Z',
  ...over,
})

// The fields an edit sends back are the fields the stored alert had, so a save
// that changes nothing changes nothing.
describe('alertToForm and alertPayload', () => {
  it('round-trips a latency alert, environment included', () => {
    const a = stored({})
    const payload = alertPayload(alertToForm(a), a.projectId)
    expect(payload).toEqual({
      projectId: 9, service: 'api', operation: 'GET /users', environment: 'staging', type: 'latency',
      threshold: 250, comparisonWindow: 15, forMinutes: 0, cooldownMinutes: 45,
      webhookUrl: 'https://hook.example/x', email: 'ops@example.com', enabled: false,
      metricName: '', metricAgg: '', labelFilters: {},
    })
  })

  it('round-trips a metric alert with its label filters', () => {
    const a = stored({
      type: 'metric_threshold', service: '', metricName: 'queue.depth', metricAgg: 'max', forMinutes: 5,
      labelFilters: { queue: 'recent', 'url': 'a=b' },
    })
    const payload = alertPayload(alertToForm(a), a.projectId)
    expect(payload).toMatchObject({ metricName: 'queue.depth', metricAgg: 'max', forMinutes: 5, labelFilters: { queue: 'recent', url: 'a=b' } })
  })

  it('clears the metric fields when the kind is not a metric', () => {
    const form = { ...alertToForm(stored({ type: 'metric_threshold', metricName: 'm', metricAgg: 'max', forMinutes: 3, labelFilters: { a: 'b' } })), type: 'error_rate' as const }
    expect(alertPayload(form, 9)).toMatchObject({ forMinutes: 0, metricName: '', metricAgg: '', labelFilters: {} })
  })

  it('falls back to the defaults for blank numbers', () => {
    const form = { ...emptyForm(), service: 'api', threshold: '1', comparisonWindow: '', cooldownMinutes: '' }
    expect(alertPayload(form, 1)).toMatchObject({ comparisonWindow: 10, cooldownMinutes: 30 })
  })
})

describe('validateAlertForm', () => {
  it('names what is missing, in order', () => {
    expect(validateAlertForm(emptyForm(), 1)).toBe('Service is required')
    expect(validateAlertForm({ ...emptyForm(), type: 'metric_threshold' }, 1)).toBe('Metric name is required')
    expect(validateAlertForm({ ...emptyForm(), service: 'api' }, 1)).toBe('Threshold is required')
    expect(validateAlertForm({ ...emptyForm(), service: 'api', threshold: '1' }, 0)).toMatch(/Projects still loading/)
    expect(validateAlertForm({ ...emptyForm(), service: 'api', threshold: '1' }, 1)).toBe('')
  })

  it('does not ask a metric alert for a service', () => {
    expect(validateAlertForm({ ...emptyForm(), type: 'metric_threshold', metricName: 'm', threshold: '1' }, 1)).toBe('')
  })
})
