import { useEffect, useState } from 'react'
import { api } from '../../lib/api/client'
import type { components } from '../../lib/api/schema.gen'

type RecapResponse = components['schemas']['RecapResponse']

interface RecapState {
  data: RecapResponse | null
  loading: boolean
  error: string | null
}

export function useRecapData(year: number, userId?: string): RecapState {
  const [state, setState] = useState<RecapState>({ data: null, loading: true, error: null })

  useEffect(() => {
    setState({ data: null, loading: true, error: null })
    api.getRecap(year, userId)
      .then(data => setState({ data, loading: false, error: null }))
      .catch((err: unknown) => {
        const msg = err instanceof Error ? err.message : 'Failed to load recap'
        setState({ data: null, loading: false, error: msg })
      })
  }, [year, userId])

  return state
}
