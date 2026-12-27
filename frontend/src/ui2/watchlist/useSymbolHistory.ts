import { useEffect, useRef, useState } from 'react'
import { api } from '../../lib/api/client'
import type { WatchlistHistoryPoint } from '../../types'

// useInView is true once the element has been on screen. Without
// IntersectionObserver (old browsers, jsdom) it is true at once, so the data
// still loads. It never goes back to false: a row that scrolled away keeps its
// sparkline.
export function useInView<T extends Element>() {
  const ref = useRef<T | null>(null)
  const [seen, setSeen] = useState(typeof IntersectionObserver === 'undefined')
  useEffect(() => {
    const node = ref.current
    if (seen || !node) return
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) {
        setSeen(true)
        observer.disconnect()
      }
    })
    observer.observe(node)
    return () => observer.disconnect()
  }, [seen])
  return { ref, seen }
}

// useSymbolHistory loads a watched symbol's stored daily history once enabled.
// A failure is reported as failed and never throws: the row renders without
// its sparkline.
export function useSymbolHistory(symbol: string, enabled: boolean) {
  const [points, setPoints] = useState<WatchlistHistoryPoint[]>([])
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!enabled) return
    let cancelled = false
    setLoading(true)
    setFailed(false)
    api.getWatchlistHistory(symbol)
      .then(history => { if (!cancelled) setPoints(history.points) })
      .catch(() => { if (!cancelled) { setPoints([]); setFailed(true) } })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [symbol, enabled])

  return { points, loading, failed }
}
