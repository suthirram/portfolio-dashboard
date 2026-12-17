import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useLocation } from 'react-router-dom'
import { getLogoMap, type LogoEntry } from '../api/client'

interface LogoMapValue {
  logos: Record<string, LogoEntry>
  refresh: () => Promise<void>
}

export const LogoMapContext = createContext<LogoMapValue>({ logos: {}, refresh: async () => {} })

// LogoMapProvider loads the viewer's symbol → logo map (DD-020 §6.2) and
// revalidates it with its ETag on navigation and when the tab is shown.
export function LogoMapProvider({ children }: { children: ReactNode }) {
  const [logos, setLogos] = useState<Record<string, LogoEntry>>({})
  const etag = useRef<string | null>(null)
  const { pathname } = useLocation()

  const refresh = useCallback(async () => {
    try {
      const result = await getLogoMap(etag.current)
      if (result) {
        etag.current = result.etag
        setLogos(result.logos)
      }
    } catch {
      // Letters stay; a missing map never breaks a page.
    }
  }, [])

  useEffect(() => { void refresh() }, [pathname, refresh])
  useEffect(() => {
    const onVisible = () => { if (document.visibilityState === 'visible') void refresh() }
    document.addEventListener('visibilitychange', onVisible)
    return () => document.removeEventListener('visibilitychange', onVisible)
  }, [refresh])

  const value = useMemo(() => ({ logos, refresh }), [logos, refresh])
  return <LogoMapContext.Provider value={value}>{children}</LogoMapContext.Provider>
}

// useLogo is symbol's entry in the viewer's map; undefined means letters.
export function useLogo(symbol: string | undefined): LogoEntry | undefined {
  const { logos } = useContext(LogoMapContext)
  return symbol ? logos[symbol.trim().toUpperCase()] : undefined
}

// useLogoRefresh re-reads the map after a logo write.
export function useLogoRefresh(): () => Promise<void> {
  return useContext(LogoMapContext).refresh
}
