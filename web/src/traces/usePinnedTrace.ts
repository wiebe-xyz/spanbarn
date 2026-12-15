import { useEffect, useState } from 'react'
import { api } from '../api/client'

export interface PinnedTrace {
  pinned: boolean
  pinLabel: string
  pinning: boolean
  toggle: () => Promise<void>
}

// usePinnedTrace reads whether a trace is pinned and toggles it. A new pin is
// labelled with the trace name, or the first eight characters of the id.
export function usePinnedTrace(traceId: string | undefined, traceName: string | undefined): PinnedTrace {
  const [pinned, setPinned] = useState(false)
  const [pinLabel, setPinLabel] = useState('')
  const [pinning, setPinning] = useState(false)

  useEffect(() => {
    if (!traceId) return
    void api.getPinnedTraces().then((resp) => {
      const found = resp?.pinned?.find((p) => p.traceId === traceId)
      if (found) {
        setPinned(true)
        setPinLabel(found.label)
      }
    }).catch(() => {})
  }, [traceId])

  const toggle = async () => {
    if (!traceId) return
    setPinning(true)
    try {
      if (pinned) {
        await api.unpinTrace(traceId)
        setPinned(false)
        setPinLabel('')
      } else {
        const label = traceName || traceId.slice(0, 8)
        await api.pinTrace(traceId, label)
        setPinned(true)
        setPinLabel(label)
      }
    } catch {
      // ignore
    } finally {
      setPinning(false)
    }
  }

  return { pinned, pinLabel, pinning, toggle }
}
