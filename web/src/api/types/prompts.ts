import type { ErrorStats, LatencyPercentiles } from './common'

/** Aggregated metrics for a single prompt operation. */
export type PromptSummary = ErrorStats &
  LatencyPercentiles & {
    name: string
    genAiSystem: string
    model: string
    service: string
    /** Calls the stored records stand for. Above storedCount it is an estimate: sampling dropped calls. */
    callCount: number
    storedCount: number
    totalTimeUs: number
    inputTokens: number
    outputTokens: number
    totalCostUsd: number
    /** Spans lost before storage in the range, across all operations. Absent for an all-projects read or when the ledger read failed. */
    windowLostSpans?: number
  }

/** A single prompt record with full detail. */
export type PromptRecord = {
  id: number
  projectId: number
  traceId: string
  spanId: string
  parentSpanId: string
  service: string
  name: string
  genAiSystem: string
  model: string
  temperature: number | null
  maxTokens: number | null
  promptBody: string
  responseBody: string
  inputTokens: number
  outputTokens: number
  totalTokens: number
  cachedInputTokens: number
  reasoningOutputTokens: number
  costUsd: number
  inputCostUsd: number
  outputCostUsd: number
  durationUs: number
  status: string
  finishReason: string
  promptTemplate: string
  promptHash: string
  outcome: string
  qualityScore: number | null
  featureFlagKey: string
  featureFlagVariant: string
  startTimeUs: number
  ingestedAt: string
}
