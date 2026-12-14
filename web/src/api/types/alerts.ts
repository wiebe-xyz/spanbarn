/** A deploy marker drawn on time series panels. */
export type Release = {
  id: number
  projectId: number
  version: string
  releasedAt: string
}

/** A configured alert rule. */
export type Alert = {
  id: number
  projectId: number
  service: string
  operation: string
  /** Limits a span alert to one deployment environment; empty evaluates every environment. */
  environment: string
  type: 'latency' | 'error_rate' | 'metric_threshold'
  threshold: number
  comparisonWindow: number
  /** metric_threshold: minutes the value has to stay over the threshold */
  forMinutes?: number
  cooldownMinutes: number
  webhookUrl: string
  email: string
  enabled: boolean
  metricName?: string
  metricAgg?: string
  labelFilters?: Record<string, string>
  lastTriggeredAt?: string
  createdAt: string
}
