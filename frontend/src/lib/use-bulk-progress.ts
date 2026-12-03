import { useCallback, useState } from 'react'

/**
 * Progress for a button that owns several requests at once. A mutation's own
 * isPending follows only the last call to start, so a list-wide button needs
 * its own count to stay disabled until the whole pool has finished.
 */
export function useBulkProgress() {
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null)

  const start = useCallback((total: number) => setProgress({ done: 0, total }), [])
  const tick = useCallback(() => {
    setProgress((state) => (state ? { ...state, done: state.done + 1 } : state))
  }, [])
  const clear = useCallback(() => setProgress(null), [])

  return { progress, start, tick, clear }
}
