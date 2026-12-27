import { useState, type FormEvent } from 'react'
import { testSymbolQuote, type QuoteTest } from '../../lib/testSymbolQuote'
import { formatMoney } from '../../lib/currency'

export const fullHint = (limit: number) => `Watchlist is full (${limit}). Remove a symbol to add another.`

// AddSymbolForm adds a ticker to the watchlist: type it, Test it against Yahoo
// (the same check the holding form uses), then Add. The n / limit counter sits
// beside it; at the limit Add is disabled with the hint and comes back as soon
// as a remove succeeds. Add's own 400/409 text is shown inline too, since the
// server stays the authority.
export function AddSymbolForm({ count, limit, onAdd }: {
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
    if (!symbol.trim() || full) return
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

  return (
    <form className="wl-add" onSubmit={submit} aria-label="Add to watchlist">
      <div className="wl-add-row">
        <label htmlFor="wl-symbol" className="sr-only">Yahoo symbol</label>
        <input
          id="wl-symbol"
          type="text"
          value={symbol}
          onChange={event => edit(event.target.value)}
          placeholder="e.g. TCS.NS, AAPL"
          autoComplete="off"
          disabled={full}
        />
        <button type="button" className="ui2-btn" onClick={test} disabled={!symbol.trim() || testing || full}>
          {testing ? '…' : 'Test'}
        </button>
        <button type="submit" className="ui2-btn ui2-btn-primary" disabled={!symbol.trim() || adding || full}>
          {adding ? 'Adding…' : 'Add'}
        </button>
        <span className="wl-counter" aria-label="Watchlist size">{count} / {limit}</span>
      </div>
      {full && <p className="ui2-note" role="status">{fullHint(limit)}</p>}
      {!full && quote && (
        <p className={quote.error ? 'wl-msg wl-msg-error' : 'wl-msg wl-msg-ok'} role="status">
          {quote.error ?? `Quote found: ${formatMoney(quote.price, quote.currency)}`}
        </p>
      )}
      {error && <p className="wl-msg wl-msg-error" role="alert">{error}</p>}
    </form>
  )
}
