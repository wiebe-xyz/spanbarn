import type { Alert } from '../api/types'

export type AlertType = 'latency' | 'error_rate' | 'metric_threshold'

export type AlertFormState = {
  service: string
  operation: string
  // Not editable here: carried from the stored alert so a save keeps it (the API
  // replaces every field on update), empty for a new alert.
  environment: string
  type: AlertType
  threshold: string
  comparisonWindow: string
  forMinutes: string
  cooldownMinutes: string
  webhookUrl: string
  email: string
  enabled: boolean
  metricName: string
  metricAgg: string
  labelFilters: string // "key=value, key2=value2"
}

export const emptyForm = (): AlertFormState => ({
  service: '',
  operation: '',
  environment: '',
  type: 'latency',
  threshold: '',
  comparisonWindow: '10',
  forMinutes: '0',
  cooldownMinutes: '30',
  webhookUrl: '',
  email: '',
  enabled: true,
  metricName: '',
  metricAgg: 'last',
  labelFilters: '',
})

// formatLabelFilters renders a label map as "k=v, k2=v2" for the text input.
function formatLabelFilters(m?: Record<string, string>): string {
  if (!m) return ''
  return Object.entries(m).map(([k, v]) => `${k}=${v}`).join(', ')
}

// parseLabelFilters parses "k=v, k2=v2" back into a label map.
function parseLabelFilters(s: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const part of s.split(',')) {
    const [k, ...rest] = part.split('=')
    const key = k.trim()
    if (key && rest.length > 0) out[key] = rest.join('=').trim()
  }
  return out
}

export function alertToForm(a: Alert): AlertFormState {
  return {
    service: a.service,
    operation: a.operation,
    environment: a.environment,
    type: a.type,
    threshold: String(a.threshold),
    comparisonWindow: String(a.comparisonWindow),
    forMinutes: String(a.forMinutes ?? 0),
    cooldownMinutes: String(a.cooldownMinutes),
    webhookUrl: a.webhookUrl,
    email: a.email,
    enabled: a.enabled,
    metricName: a.metricName ?? '',
    metricAgg: a.metricAgg || 'last',
    labelFilters: formatLabelFilters(a.labelFilters),
  }
}

// validateAlertForm returns what is missing from a form that cannot be saved
// yet, or '' when it can.
export function validateAlertForm(form: AlertFormState, projectId: number): string {
  if (form.type === 'metric_threshold') {
    if (!form.metricName) return 'Metric name is required'
  } else if (!form.service) {
    return 'Service is required'
  }
  if (!form.threshold) return 'Threshold is required'
  if (!projectId) return 'Projects still loading — please wait a moment and try again'
  return ''
}

// alertPayload is the body the alert API takes. Metric-only fields are cleared
// for latency and error-rate alerts, so switching kind in the form cannot leave
// a stale metric on the stored alert.
export function alertPayload(form: AlertFormState, projectId: number): Omit<Alert, 'id' | 'createdAt' | 'lastTriggeredAt'> {
  const isMetric = form.type === 'metric_threshold'
  return {
    projectId,
    service: form.service,
    operation: form.operation,
    environment: form.environment,
    type: form.type,
    threshold: parseFloat(form.threshold),
    comparisonWindow: parseInt(form.comparisonWindow) || 10,
    forMinutes: isMetric ? parseInt(form.forMinutes) || 0 : 0,
    cooldownMinutes: parseInt(form.cooldownMinutes) || 30,
    webhookUrl: form.webhookUrl,
    email: form.email,
    enabled: form.enabled,
    metricName: isMetric ? form.metricName : '',
    metricAgg: isMetric ? form.metricAgg : '',
    labelFilters: isMetric ? parseLabelFilters(form.labelFilters) : {},
  }
}
