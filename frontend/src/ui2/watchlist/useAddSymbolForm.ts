import { useState, type FormEvent } from 'react'
import { testSymbolQuote, type QuoteTest } from '../../lib/testSymbolQuote'

export const fullHint = (limit: number) => `Watchlist is full (${limit}). Remove a symbol to add another.`

// useAddSymbolForm is the add flow both interfaces share: type a ticker, Test
// it against Yahoo (the same check the holding form uses), then Add. At the
// limit Add is off with the hint, and it comes back as soon as a remove
// succeeds. Add's own 400/409 text is kept for inline display, since the server
// stays the authority.
export function useAddSymbolForm({ count, limit, onAdd }: {
  count: number
  limit: number
  onAdd: (symbol: string) => Promise<string | null>
}) {
  const [symbol, setSymbol] = useState('')
  const [quote, setQuote] = useState<QuoteTest | null>(null)
  const [testing, setTesting] = useState(false)
  const [adding, setAdding] = useState(false)
  const [error, setError] = useState('')
  const full = count >= limit
  const blank = !symbol.trim()

  const edit = (value: string) => {
    setSymbol(value)
    setQuote(null)
    setError('')
  }

  const test = async () => {
    setTesting(true)
    setError('')
    setQuote(await testSymbolQuote(symbol.trim()))
    setTesting(false)
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (blank || full) return
    setAdding(true)
    const failure = await onAdd(symbol.trim())
    setAdding(false)
    if (failure) {
      setError(failure)
      return
    }
    setSymbol('')
    setQuote(null)
    setError('')
  }

  return { symbol, quote, testing, adding, error, full, blank, edit, test, submit }
}
