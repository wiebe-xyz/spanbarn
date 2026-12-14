import type { Alert } from '../api/types'
import type { AlertType } from './alertForm'

// What the alerts page shows for each alert kind: the badge, the threshold
// field, which fields the form offers and how a stored alert reads in the list.
// Adding a kind means one entry here and the matching AlertType.
type AlertKind = {
  badge: { label: string; bg: string; color: string }
  optionLabel: string
  // 'service' alerts watch a service and operation, 'metric' alerts a named metric.
  scope: 'service' | 'metric'
  thresholdLabel: string
  thresholdStep: string
  thresholdPlaceholder: string
  // The minutes field next to the cooldown: a comparison window for latency and
  // error rate, how long a metric has to stay over its threshold for the rest.
  window: 'comparison' | 'for'
  condition: (a: Alert) => string
  // What the minutes next to a threshold mean in the list.
  duration: (a: Alert) => string
}

const overComparisonWindow = (a: Alert) => `over ${a.comparisonWindow}m`

export const ALERT_KINDS: Record<AlertType, AlertKind> = {
  error_rate: {
    badge: { label: 'Error rate', bg: 'rgba(239,68,68,0.15)', color: '#f87171' },
    optionLabel: 'Error rate',
    scope: 'service',
    thresholdLabel: 'Threshold (%)',
    thresholdStep: '0.1',
    thresholdPlaceholder: '5',
    window: 'comparison',
    condition: (a) => `> ${a.threshold}%`,
    duration: overComparisonWindow,
  },
  latency: {
    badge: { label: 'Latency', bg: 'rgba(99,102,241,0.15)', color: '#818cf8' },
    optionLabel: 'Latency (p99)',
    scope: 'service',
    thresholdLabel: 'Threshold (ms)',
    thresholdStep: '1',
    thresholdPlaceholder: '500',
    window: 'comparison',
    condition: (a) => `> ${a.threshold} ms`,
    duration: overComparisonWindow,
  },
  metric_threshold: {
    badge: { label: 'Metric', bg: 'rgba(34,197,94,0.15)', color: '#4ade80' },
    optionLabel: 'Metric threshold',
    scope: 'metric',
    thresholdLabel: 'Threshold',
    thresholdStep: '1',
    thresholdPlaceholder: '100',
    window: 'for',
    condition: (a) => `${a.metricAgg ?? ''} > ${a.threshold}`,
    duration: (a) => (a.forMinutes ? `for ${a.forMinutes}m` : ''),
  },
}

// ALERT_KIND_ORDER is the order the kind selector lists them in.
export const ALERT_KIND_ORDER: AlertType[] = ['error_rate', 'latency', 'metric_threshold']
