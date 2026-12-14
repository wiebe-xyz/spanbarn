import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { AlertsPage } from './AlertsPage'
import type { Alert } from '../api/types'

vi.mock('../api/client', () => ({
  api: {
    listAlerts: vi.fn(),
    listProjects: vi.fn(),
    getServices: vi.fn(),
    updateAlert: vi.fn(),
  },
}))

import { api } from '../api/client'

const alert = (environment: string): Alert => ({
  id: 3,
  projectId: 7,
  service: 'checkout',
  operation: '',
  environment,
  type: 'latency',
  threshold: 500,
  comparisonWindow: 10,
  cooldownMinutes: 30,
  webhookUrl: '',
  email: '',
  enabled: true,
  createdAt: '2026-12-01T00:00:00Z',
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listProjects).mockResolvedValue([{ id: 7, slug: 'shop', name: 'Shop', status: 'active' }])
  vi.mocked(api.getServices).mockResolvedValue([])
  vi.mocked(api.updateAlert).mockResolvedValue(undefined as never)
})

describe('AlertsPage environment', () => {
  // The update API replaces every field, so an edit that dropped the
  // environment would widen a production-only alert to every environment.
  it('keeps the stored environment when an alert is edited', async () => {
    vi.mocked(api.listAlerts).mockResolvedValue([alert('production')])
    render(<AlertsPage />)
    fireEvent.click(await screen.findByTitle('Edit'))
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(api.updateAlert).toHaveBeenCalled())
    expect(vi.mocked(api.updateAlert).mock.calls[0][1]).toMatchObject({ environment: 'production' })
  })
})
