import type { RangeScope } from './common'

/** Project, range and optional filters for attribute discovery. */
export type AttributeScope = RangeScope & {
  spanName?: string
  service?: string
  /** Restrict to one key and return up to 100 values for it. */
  key?: string
  /** Keep 1 span in N. Unset samples 1 in 20 above 24h. */
  sample?: number
  maxSpans?: number
  /** Values kept per key: 5 by default, up to 20, or up to 100 with `key`. */
  top?: number
}

export type AttributeValue = { value: string; count: number }

export type AttributeKey = {
  key: string
  spans: number
  /** Share of scanned spans that populate the key, 0 to 1. */
  coverage: number
  distinct: number
  distinctCapped: boolean
  top: AttributeValue[]
}

export type AttributeDiscovery = {
  scanned: number
  sample: number
  truncated: boolean
  maxSpans: number
  keys: AttributeKey[]
}

/** Project, range and the two filter expressions (JSON) for an attribute comparison. */
export type AttributeCompareScope = RangeScope & {
  /** The spans to explain, as serialized filter JSON. Required. */
  selection: string
  /** The spans to compare with. Empty compares with every span in the range. */
  baseline?: string
  /** Keep 1 span in N. Unset samples 1 in 20 above 24h. */
  sample?: number
  maxSpans?: number
  limit?: number
  top?: number
}

export type AttributeValueShare = {
  value: string
  /** The bucket of spans that do not set the attribute. */
  missing?: boolean
  selectionCount: number
  selectionShare: number
  baselineCount: number
  baselineShare: number
}

export type AttributeDifference = {
  key: string
  /** Total variation distance between the two value distributions, 0 to 1. */
  score: number
  selectionCoverage: number
  baselineCoverage: number
  values: AttributeValueShare[]
}

type AttributeSetSummary = { scanned: number; truncated: boolean }

export type AttributeComparison = {
  selection: AttributeSetSummary
  baseline: AttributeSetSummary
  sample: number
  maxSpans: number
  attributes: AttributeDifference[]
}
