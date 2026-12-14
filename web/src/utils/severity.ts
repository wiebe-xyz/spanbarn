// OpenTelemetry severity numbers: TRACE 1-4, DEBUG 5-8, INFO 9-12, WARN 13-16,
// ERROR 17-24. The log list and the trace detail page both classify a log by
// its number; they differ only in the colours they paint with.

export type SeverityLevel = 'error' | 'warn' | 'info' | 'debug' | 'trace'

export type SeverityPalette = Record<SeverityLevel, string>

// Fixed hex colours used by the log list.
export const LOG_LIST_COLORS: SeverityPalette = {
  error: '#ef4444',
  warn: '#f59e0b',
  info: '#6366f1',
  debug: '#6b7280',
  trace: '#6b7280',
}

// Theme colours used by the logs panel on the trace detail page.
export const TRACE_PANEL_COLORS: SeverityPalette = {
  error: 'var(--error, #ef4444)',
  warn: 'var(--warning, #f59e0b)',
  info: 'var(--accent, #6366f1)',
  debug: 'var(--text-muted)',
  trace: 'var(--text-muted)',
}

export function severityLevel(n: number): SeverityLevel {
  if (n >= 17) return 'error'
  if (n >= 13) return 'warn'
  if (n >= 9) return 'info'
  if (n >= 5) return 'debug'
  return 'trace'
}

export function severityColor(n: number, palette: SeverityPalette): string {
  return palette[severityLevel(n)]
}

// The record's own severity text wins (first five characters, upper case);
// without it the label comes from the number.
export function severityLabel(n: number, text: string): string {
  if (text) return text.slice(0, 5).toUpperCase()
  return severityLevel(n).toUpperCase()
}
