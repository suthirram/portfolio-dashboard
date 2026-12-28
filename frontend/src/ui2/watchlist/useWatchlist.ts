import { useCallback, useEffect, useState } from 'react'
import { api, ApiError } from '../../lib/api/client'
import type { WatchlistItem } from '../../types'

// The server's cap, used until the first response says otherwise. The server
// stays the authority: a stale page that still submits gets its 400 text.
const DEFAULT_LIMIT = 50
// Quotes go stale while the page stays open, so the list reloads on the app's
// price cadence (the History page's live rows refresh every five minutes too).
export const REFRESH_MS = 5 * 60 * 1000

function messageOf(error: unknown): string {
  return error instanceof ApiError ? error.message : "Couldn't reach the server. Check your connection and try again."
}

// useWatchlist owns the caller's list: load, add, remove. add and remove
// resolve to an error message (or null on success) so the form can show it
// inline.
export function useWatchlist() {
  const [items, setItems] = useState<WatchlistItem[]>([])
  const [limit, setLimit] = useState(DEFAULT_LIMIT)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [retrying, setRetrying] = useState(false)

  // A background reload that fails keeps the rows on screen instead of
  // replacing them with an error; only the first load and explicit reloads
  // report one.
  const refresh = useCallback(async (background = false) => {
    try {
      const list = await api.getWatchlist()
      setItems(list.items)
      setLimit(list.limit)
      setError('')
    } catch (loadError) {
      if (!background) setError(messageOf(loadError))
    } finally {
      setLoading(false)
    }
  }, [])

  const retry = useCallback(async () => {
    setRetrying(true)
    try {
      await refresh()
    } finally {
      setRetrying(false)
    }
  }, [refresh])

  useEffect(() => { void refresh() }, [refresh])

  useEffect(() => {
    const timer = setInterval(() => { void refresh(true) }, REFRESH_MS)
    return () => clearInterval(timer)
  }, [refresh])

  const add = useCallback(async (symbol: string): Promise<string | null> => {
    try {
      await api.addWatchlistSymbol(symbol)
    } catch (addError) {
      return messageOf(addError)
    }
    await refresh()
    return null
  }, [refresh])

  const remove = useCallback(async (symbol: string): Promise<string | null> => {
    try {
      await api.removeWatchlistSymbol(symbol)
    } catch (removeError) {
      return messageOf(removeError)
    }
    await refresh()
    return null
  }, [refresh])

  return { items, limit, loading, error, add, remove, refresh, retry, retrying }
}
