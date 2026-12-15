import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { SortableTable, type Column } from './SortableTable'

interface Row { name: string; calls: number }
type Key = 'name' | 'calls'

const columns: Column<Row, Key>[] = [
  { id: 'name', header: 'Name', sortKey: 'name', skeletonWidth: 120, render: (r) => r.name },
  {
    id: 'calls', header: 'Calls', sortKey: 'calls', align: 'right', skeletonWidth: 60, className: 'mono',
    cellStyle: (r) => ({ color: r.calls > 5 ? 'red' : 'green' }),
    cellTitle: (r) => `${r.calls} calls`,
    render: (r) => String(r.calls),
  },
  { id: 'note', header: 'Note', skeletonWidth: 60, render: () => 'x' },
]

const rows: Row[] = [{ name: 'a', calls: 9 }, { name: 'b', calls: 1 }]

function setup(over: Partial<React.ComponentProps<typeof SortableTable<Row, Key>>> = {}) {
  const sort = { handleSort: vi.fn(), sortIcon: vi.fn((k: Key) => (k === 'calls' ? ' ▼' : '')) }
  const onRowClick = vi.fn()
  const view = render(
    <SortableTable<Row, Key>
      columns={columns}
      rows={rows}
      loading={false}
      sort={sort}
      emptyMessage="Nothing here"
      rowKey={(r) => r.name}
      onRowClick={onRowClick}
      {...over}
    />,
  )
  return { sort, onRowClick, view }
}

describe('SortableTable', () => {
  it('toggles the sort key of a sortable header and shows its icon', () => {
    const { sort } = setup()
    fireEvent.click(screen.getByText(/^Calls/))
    expect(sort.handleSort).toHaveBeenCalledWith('calls')
    expect(screen.getByText('Calls ▼')).toBeTruthy()
  })

  it('leaves a header without a sort key inert', () => {
    const { sort } = setup()
    const th = screen.getByText('Note')
    fireEvent.click(th)
    expect(sort.handleSort).not.toHaveBeenCalled()
    expect(th.style.cursor).toBe('')
    expect(screen.getByText(/^Calls/).style.cursor).toBe('pointer')
  })

  it('renders one row per item with the column class, style, title and alignment', () => {
    setup()
    const cell = screen.getByText('9')
    expect(cell.className).toBe('mono')
    expect(cell.style.color).toBe('red')
    expect(cell.style.textAlign).toBe('right')
    expect(cell.title).toBe('9 calls')
    expect(screen.getByText('1').style.color).toBe('green')
    expect(screen.getAllByRole('row')).toHaveLength(3)
  })

  it('passes the clicked row to onRowClick', () => {
    const { onRowClick } = setup()
    fireEvent.click(screen.getByText('b'))
    expect(onRowClick).toHaveBeenCalledWith(rows[1])
  })

  it('shows five skeleton rows with each column width while loading', () => {
    const { view } = setup({ loading: true })
    expect(view.container.querySelectorAll('tbody tr')).toHaveLength(5)
    const bars = view.container.querySelectorAll<HTMLElement>('tbody tr:first-child .skeleton')
    expect([...bars].map((b) => b.style.width)).toEqual(['120px', '60px', '60px'])
    expect(screen.queryByText('a')).toBeNull()
  })

  it('shows the empty message across every column', () => {
    setup({ rows: [] })
    const msg = screen.getByText('Nothing here')
    expect(msg.getAttribute('colspan')).toBe('3')
  })

  it('applies a minimum width to the table only when given', () => {
    const { view } = setup({ minWidth: 700 })
    expect(view.container.querySelector('table')!.style.minWidth).toBe('700px')
    view.unmount()
    const second = setup()
    expect(second.view.container.querySelector('table')!.style.minWidth).toBe('')
  })
})
