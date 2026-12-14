import { describe, it, expect } from 'vitest'
import { sourceOf } from './dataSource'

describe('sourceOf', () => {
  it('has no source for an empty list', () => {
    expect(sourceOf([])).toBeUndefined()
  })

  it('has no source when no row names one', () => {
    expect(sourceOf([{}, { source: undefined }])).toBeUndefined()
  })

  it('names the store every row agrees on', () => {
    expect(sourceOf([{ source: 'rollups' }, { source: 'rollups' }])).toBe('rollups')
  })

  it('reads past a first row that carries no source', () => {
    expect(sourceOf([{}, { source: 'spans' }])).toBe('spans')
  })

  it('is mixed when rows name different stores, wherever the difference sits', () => {
    expect(sourceOf([{ source: 'rollups' }, { source: 'spans' }])).toBe('mixed')
    expect(sourceOf([{ source: 'spans' }, { source: 'spans' }, { source: 'aggregates' }])).toBe('mixed')
  })
})
