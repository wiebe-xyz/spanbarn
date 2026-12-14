import { describe, expect, it } from 'vitest'
import {
  LOG_LIST_COLORS,
  TRACE_PANEL_COLORS,
  severityColor,
  severityLabel,
  severityLevel,
} from './severity'

describe('severityLevel', () => {
  it.each([
    [0, 'trace'],
    [4, 'trace'],
    [5, 'debug'],
    [8, 'debug'],
    [9, 'info'],
    [12, 'info'],
    [13, 'warn'],
    [16, 'warn'],
    [17, 'error'],
    [24, 'error'],
  ])('maps %i to %s', (n, level) => {
    expect(severityLevel(n)).toBe(level)
  })
})

describe('severityLabel', () => {
  it('prefers the severity text, cut to five characters in upper case', () => {
    expect(severityLabel(9, 'warning')).toBe('WARNI')
    expect(severityLabel(17, 'err')).toBe('ERR')
  })

  it('falls back to the number', () => {
    expect(severityLabel(17, '')).toBe('ERROR')
    expect(severityLabel(13, '')).toBe('WARN')
    expect(severityLabel(9, '')).toBe('INFO')
    expect(severityLabel(5, '')).toBe('DEBUG')
    expect(severityLabel(1, '')).toBe('TRACE')
  })
})

describe('severityColor', () => {
  it('keeps the log list on its fixed hex colours', () => {
    expect(severityColor(17, LOG_LIST_COLORS)).toBe('#ef4444')
    expect(severityColor(13, LOG_LIST_COLORS)).toBe('#f59e0b')
    expect(severityColor(9, LOG_LIST_COLORS)).toBe('#6366f1')
    expect(severityColor(5, LOG_LIST_COLORS)).toBe('#6b7280')
    expect(severityColor(1, LOG_LIST_COLORS)).toBe('#6b7280')
  })

  it('keeps the trace panel on its theme colours', () => {
    expect(severityColor(17, TRACE_PANEL_COLORS)).toBe('var(--error, #ef4444)')
    expect(severityColor(13, TRACE_PANEL_COLORS)).toBe('var(--warning, #f59e0b)')
    expect(severityColor(9, TRACE_PANEL_COLORS)).toBe('var(--accent, #6366f1)')
    expect(severityColor(5, TRACE_PANEL_COLORS)).toBe('var(--text-muted)')
    expect(severityColor(1, TRACE_PANEL_COLORS)).toBe('var(--text-muted)')
  })
})
