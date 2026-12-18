import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import { getLogoMap, getLogos, type LogoEntry } from '../api/client'

interface LogoMapValue {
  logos: Record<string, LogoEntry>
  refresh: () => Promise<void>
  register: (symbol: string) => void
}

export const LogoMapContext = createContext<LogoMapValue>({ logos: {}, refresh: async () => {}, register: () => {} })

const symbolKey = (symbol: string) => symbol.trim().toUpperCase()

// LogoMapProvider loads the viewer's symbol → logo map (DD-020 §6.2): the
// symbols they hold, revalidated with its ETag on navigation and when the
// tab is shown, plus any symbol a tile shows that the held map doesn't
// cover (an admin's act-as views), fetched in batches and revalidated too.
export function LogoMapProvider({ children }: { children: ReactNode }) {
  const [held, setHeld] = useState<Record<string, LogoEntry>>({})
  const [extra, setExtra] = useState<Record<string, LogoEntry>>({})
  const etag = useRef<string | null>(null)
  const heldKeys = useRef<Set<string>>(new Set())
  const heldLoaded = useRef(false)
  const asked = useRef<Set<string>>(new Set())
  const queued = useRef<Set<string>>(new Set())
  const flushTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const { pathname } = useLocation()

  // Navigation, visibility and writes overlap fetches; only the latest
  // request may apply its answer, so a slow older one can't bring back a
  // logo a newer read already showed as removed. The held map has one
  // request in flight that counts; extra batches cover different symbols, so
  // each symbol tracks its own latest request instead.
  const latestHeld = useRef(0)
  const latestExtra = useRef(0)
  const latestExtraBySymbol = useRef<Map<string, number>>(new Map())

  const fetchExtra = useCallback(async (symbols: string[]) => {
    if (symbols.length === 0) return
    const token = ++latestExtra.current
    for (const symbol of symbols) latestExtraBySymbol.current.set(symbol, token)
    try {
      const logos = await getLogos(symbols)
      const current = symbols.filter(symbol => latestExtraBySymbol.current.get(symbol) === token)
      if (current.length === 0) return
      setExtra(previous => {
        const next = { ...previous }
        for (const symbol of current) {
          if (logos[symbol]) next[symbol] = logos[symbol]
          else delete next[symbol]
        }
        return next
      })
    } catch {
      // Letters stay; a missing map never breaks a page.
    }
  }, [])

  // flush asks for queued symbols the held map doesn't cover. It waits for
  // the first held load so held symbols are never fetched twice.
  const flush = useCallback(() => {
    if (!heldLoaded.current) return
    const batch = [...queued.current].filter(key => !heldKeys.current.has(key))
    queued.current.clear()
    void fetchExtra(batch)
  }, [fetchExtra])

  const revalidateHeld = useCallback(async () => {
    const token = ++latestHeld.current
    try {
      const result = await getLogoMap(etag.current)
      if (token !== latestHeld.current) return
      if (result) {
        etag.current = result.etag
        heldKeys.current = new Set(Object.keys(result.logos))
        setHeld(result.logos)
      }
    } catch {
      // Letters stay; a missing map never breaks a page.
    } finally {
      heldLoaded.current = true
      flush()
    }
  }, [flush])

  const register = useCallback((symbol: string) => {
    const key = symbolKey(symbol)
    if (!key || asked.current.has(key)) return
    asked.current.add(key)
    queued.current.add(key)
    if (flushTimer.current === null) {
      flushTimer.current = setTimeout(() => {
        flushTimer.current = null
        flush()
      }, 0)
    }
  }, [flush])

  // Re-read both maps on navigation, visibility, and after a logo write.
  // Newly queued symbols are handled by flush during the held load.
  const refresh = useCallback(async () => {
    const existing = [...asked.current].filter(key => !queued.current.has(key))
    await revalidateHeld()
    await fetchExtra(existing.filter(key => !heldKeys.current.has(key)))
  }, [revalidateHeld, fetchExtra])

  useEffect(() => { void refresh() }, [pathname, refresh])
  useEffect(() => {
    const onVisible = () => { if (document.visibilityState === 'visible') void refresh() }
    document.addEventListener('visibilitychange', onVisible)
    return () => document.removeEventListener('visibilitychange', onVisible)
  }, [refresh])
  useEffect(() => () => { if (flushTimer.current !== null) clearTimeout(flushTimer.current) }, [])

  const logos = useMemo(() => ({ ...extra, ...held }), [extra, held])
  const value = useMemo(() => ({ logos, refresh, register }), [logos, refresh, register])
  return <LogoMapContext.Provider value={value}>{children}</LogoMapContext.Provider>
}

// useLogo is symbol's entry in the viewer's map; undefined means letters. It
// registers the symbol so one the viewer doesn't hold is fetched too.
export function useLogo(symbol: string | undefined): LogoEntry | undefined {
  const { logos, register } = useContext(LogoMapContext)
  useEffect(() => { if (symbol) register(symbol) }, [symbol, register])
  return symbol ? logos[symbolKey(symbol)] : undefined
}

// useLogoRefresh re-reads the map after a logo write.
export function useLogoRefresh(): () => Promise<void> {
  return useContext(LogoMapContext).refresh
}
