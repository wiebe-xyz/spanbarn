import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { SavedQuery } from '../../api/types'
import { ExclusionChips, SavedQueryChips } from './Chips'

const saved = { id: 4, projectId: 1, name: 'slow checkout', filters: null } as unknown as SavedQuery

describe('SavedQueryChips', () => {
  it('applies a query on its name and deletes it on the cross', () => {
    const onApply = vi.fn()
    const onDelete = vi.fn()
    render(<SavedQueryChips queries={[saved]} onApply={onApply} onDelete={onDelete} />)
    fireEvent.click(screen.getByText('slow checkout'))
    expect(onApply).toHaveBeenCalledWith(saved)
    fireEvent.click(screen.getByTitle('Delete'))
    expect(onDelete).toHaveBeenCalledWith(4)
  })
})

describe('ExclusionChips', () => {
  it('lists the excluded operations and removes one by id', () => {
    const onRemove = vi.fn()
    render(<ExclusionChips exclusions={[{ id: 9, operation: 'GET /health' }, { id: 10, operation: 'GET /ready' }]} onRemove={onRemove} />)
    expect(screen.getByText('GET /ready')).toBeInTheDocument()
    fireEvent.click(screen.getAllByTitle('Remove exclusion')[0])
    expect(onRemove).toHaveBeenCalledWith(9)
  })
})
