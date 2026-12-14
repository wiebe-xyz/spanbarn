import { describe, it, expect } from 'vitest'
import { ALERT_KINDS, ALERT_KIND_ORDER } from './alertKinds'
import type { Alert } from '../api/types'

const stored = (over: Partial<Alert>): Alert => ({
  id: 1,
  projectId: 1,
  service: 'api',
  operation: '',
  environment: '',
  type: 'latency',
  threshold: 250,
  comparisonWindow: 15,
  cooldownMinutes: 30,
  webhookUrl: '',
  email: '',
  enabled: true,
  createdAt: '2026-12-14T00:00:00Z',
  ...over,
})

describe('ALERT_KINDS', () => {
  it('lists every kind once in the selector order', () => {
    expect([...ALERT_KIND_ORDER].sort()).toEqual(Object.keys(ALERT_KINDS).sort())
    expect(ALERT_KIND_ORDER).toEqual(['error_rate', 'latency', 'metric_threshold'])
  })

  it('reads a latency alert as milliseconds over the comparison window', () => {
    const a = stored({})
    expect(ALERT_KINDS.latency.condition(a)).toBe('> 250 ms')
    expect(ALERT_KINDS.latency.duration(a)).toBe('over 15m')
  })

  it('reads an error-rate alert as a percentage over the comparison window', () => {
    const a = stored({ type: 'error_rate', threshold: 5 })
    expect(ALERT_KINDS.error_rate.condition(a)).toBe('> 5%')
    expect(ALERT_KINDS.error_rate.duration(a)).toBe('over 15m')
  })

  it('reads a metric alert as its aggregation and how long it has to hold', () => {
    const held = stored({ type: 'metric_threshold', threshold: 100, metricAgg: 'p95', forMinutes: 5 })
    expect(ALERT_KINDS.metric_threshold.condition(held)).toBe('p95 > 100')
    expect(ALERT_KINDS.metric_threshold.duration(held)).toBe('for 5m')
    const instant = stored({ type: 'metric_threshold', threshold: 100, forMinutes: 0 })
    expect(ALERT_KINDS.metric_threshold.condition(instant)).toBe(' > 100')
    expect(ALERT_KINDS.metric_threshold.duration(instant)).toBe('')
  })

  it('gives the form the threshold field and windows each kind uses', () => {
    expect(ALERT_KINDS.error_rate).toMatchObject({ scope: 'service', window: 'comparison', thresholdStep: '0.1', thresholdPlaceholder: '5', thresholdLabel: 'Threshold (%)' })
    expect(ALERT_KINDS.latency).toMatchObject({ scope: 'service', window: 'comparison', thresholdStep: '1', thresholdPlaceholder: '500', thresholdLabel: 'Threshold (ms)' })
    expect(ALERT_KINDS.metric_threshold).toMatchObject({ scope: 'metric', window: 'for', thresholdStep: '1', thresholdPlaceholder: '100', thresholdLabel: 'Threshold' })
  })
})
