import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { emptyExpr } from '../../filters/model'
import { FilterActions } from './FilterActions'
import { defaultFilters } from './tracesFilters'

vi.mock('../../api/client', () => ({ api: { getExportUrl: vi.fn().mockReturnValue('/export') } }))

function renderActions(props: Partial<React.ComponentProps<typeof FilterActions>>) {
  return render(
    <MemoryRouter>
      <FilterActions
        filters={defaultFilters()}
        viewMode="grouped"
        projectId={1}
        savedExpr={emptyExpr()}
        canSave={false}
        savingQuery={false}
        onSearch={vi.fn()}
        onSave={vi.fn()}
        {...props}
      />
    </MemoryRouter>,
  )
}

describe('FilterActions', () => {
  it('offers export and save only in the detail view', () => {
    const { unmount } = renderActions({ viewMode: 'grouped' })
    expect(screen.queryByText('Export')).toBeNull()
    expect(screen.queryByText('Save Query')).toBeNull()
    unmount()
    renderActions({ viewMode: 'detail' })
    expect(screen.getByText('Export')).toHaveAttribute('href', '/export')
    expect(screen.getByText('Save Query')).toBeInTheDocument()
  })

  it('disables compare and save until there is something to save', () => {
    renderActions({ viewMode: 'detail', canSave: false })
    expect(screen.getByText('Compare attributes')).toBeDisabled()
    expect(screen.getByText('Save Query')).toBeDisabled()
  })

  it('searches and saves through the callbacks and shows the saving state', () => {
    const onSearch = vi.fn()
    const onSave = vi.fn()
    const { unmount } = renderActions({ viewMode: 'detail', canSave: true, onSearch, onSave })
    fireEvent.click(screen.getByText('Search'))
    fireEvent.click(screen.getByText('Save Query'))
    expect(onSearch).toHaveBeenCalledOnce()
    expect(onSave).toHaveBeenCalledOnce()
    unmount()
    renderActions({ viewMode: 'detail', canSave: true, savingQuery: true })
    expect(screen.getByText('Saving...')).toBeDisabled()
  })
})
