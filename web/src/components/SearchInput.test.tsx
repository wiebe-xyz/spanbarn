import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { SearchInput } from './SearchInput'

describe('SearchInput', () => {
  it('shows the value and placeholder and reports typed text', () => {
    const onChange = vi.fn()
    render(<SearchInput value="ab" onChange={onChange} placeholder="Filter things..." />)
    const input = screen.getByPlaceholderText('Filter things...') as HTMLInputElement
    expect(input.value).toBe('ab')
    fireEvent.change(input, { target: { value: 'abc' } })
    expect(onChange).toHaveBeenCalledWith('abc')
  })
})
