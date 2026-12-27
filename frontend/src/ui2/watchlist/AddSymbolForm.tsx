import { formatMoney } from '../../lib/currency'
import { fullHint, useAddSymbolForm } from './useAddSymbolForm'

// The UI_2.0 add form: ticker input, Test, Add and the n / limit counter. The
// flow lives in useAddSymbolForm, shared with the glass form.
export function AddSymbolForm({ count, limit, onAdd }: {
  count: number
  limit: number
  onAdd: (symbol: string) => Promise<string | null>
}) {
  const form = useAddSymbolForm({ count, limit, onAdd })

  return (
    <form className="wl-add" onSubmit={form.submit} aria-label="Add to watchlist">
      <div className="wl-add-row">
        <label htmlFor="wl-symbol" className="sr-only">Yahoo symbol</label>
        <input
          id="wl-symbol"
          type="text"
          value={form.symbol}
          onChange={event => form.edit(event.target.value)}
          placeholder="e.g. TCS.NS, AAPL"
          autoComplete="off"
          disabled={form.full}
        />
        <button type="button" className="ui2-btn" onClick={form.test} disabled={form.blank || form.testing || form.full}>
          {form.testing ? '…' : 'Test'}
        </button>
        <button type="submit" className="ui2-btn ui2-btn-primary" disabled={form.blank || form.adding || form.full}>
          {form.adding ? 'Adding…' : 'Add'}
        </button>
        <span className="wl-counter" aria-label="Watchlist size">{count} / {limit}</span>
      </div>
      {form.full && <p className="ui2-note" role="status">{fullHint(limit)}</p>}
      {!form.full && form.quote && (
        <p className={form.quote.error ? 'wl-msg wl-msg-error' : 'wl-msg wl-msg-ok'} role="status">
          {form.quote.error ?? `Quote found: ${formatMoney(form.quote.price, form.quote.currency)}`}
        </p>
      )}
      {form.error && <p className="wl-msg wl-msg-error" role="alert">{form.error}</p>}
    </form>
  )
}
