import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { useState } from 'react'
import { AlertFormModal } from './AlertFormModal'
import { emptyForm, type AlertFormState } from '../../utils/alertForm'

vi.mock('../ServiceSelect', () => ({
  ServiceSelect: ({ value }: { value: string }) => <div data-testid="service-select">{value}</div>,
}))

function Harness({ initial, editing = false, error = '', onClose = vi.fn(), onSubmit = vi.fn().mockResolvedValue(undefined) }: {
  initial?: Partial<AlertFormState>; editing?: boolean; error?: string; onClose?: () => void; onSubmit?: () => Promise<void>
}) {
  const [form, setForm] = useState<AlertFormState>({ ...emptyForm(), ...initial })
  return <AlertFormModal editing={editing} form={form} setForm={setForm} error={error} saving={false} range="1h" onSubmit={onSubmit} onClose={onClose} />
}

describe('AlertFormModal', () => {
  it('offers the three kinds in selector order', () => {
    render(<Harness />)
    const options = Array.from(screen.getAllByRole('combobox')[0].querySelectorAll('option')).map((o) => o.textContent)
    expect(options).toEqual(['Error rate', 'Latency (p99)', 'Metric threshold'])
  })

  it('offers service fields for a latency alert and metric fields for a metric alert', () => {
    render(<Harness initial={{ type: 'latency' }} />)
    expect(screen.getByTestId('service-select')).toBeTruthy()
    expect(screen.getByText('Comparison window (min)')).toBeTruthy()
    expect(screen.getByText('Threshold (ms) *')).toBeTruthy()
    expect(screen.queryByText('Metric name *')).toBeNull()

    fireEvent.change(screen.getAllByRole('combobox')[0], { target: { value: 'metric_threshold' } })
    expect(screen.getByText('Metric name *')).toBeTruthy()
    expect(screen.getByText('For (min)')).toBeTruthy()
    expect(screen.getByText('Threshold *')).toBeTruthy()
    expect(screen.queryByTestId('service-select')).toBeNull()
  })

  it('titles the dialog by mode and shows the error', () => {
    const { rerender } = render(<Harness error="Service is required" />)
    expect(screen.getByText('New alert')).toBeTruthy()
    expect(screen.getByText('Service is required')).toBeTruthy()
    rerender(<Harness editing />)
    expect(screen.getByText('Edit alert')).toBeTruthy()
    expect(screen.getByText('Save changes')).toBeTruthy()
  })

  it('closes from the cancel button and from a click on the backdrop', () => {
    const onClose = vi.fn()
    const { container } = render(<Harness onClose={onClose} />)
    fireEvent.click(screen.getByText('Cancel'))
    fireEvent.click(container.firstElementChild as Element)
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})
