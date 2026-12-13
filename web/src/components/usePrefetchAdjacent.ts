import { useEffect } from 'react'
import { useLocation } from 'react-router-dom'

/** Asks the service worker to prefetch the pages next to the one now open. */
export function usePrefetchAdjacent(): void {
  const { pathname } = useLocation()

  useEffect(() => {
    if (navigator.serviceWorker?.controller) {
      navigator.serviceWorker.controller.postMessage({
        type: 'PREFETCH_ADJACENT',
        path: pathname,
      })
    }
  }, [pathname])
}
