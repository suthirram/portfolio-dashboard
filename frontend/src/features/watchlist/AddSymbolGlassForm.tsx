import type { CSSProperties } from 'react'
import { formatMoney } from '../../lib/currency'
import { fullHint, useAddSymbolForm } from '../../ui2/watchlist/useAddSymbolForm'

const INPUT: CSSProperties = {
  flex: 1, minWidth: 180, background: 'var(--bg-input)', border: '1px solid var(--border)',
  borderRadius: 'var(--radius-sm)', padding: '7px 10px',
  color: 'var(--text-primary)', outline: 'none', fontSize: 13,
}
const MESSAGE: CSSProperties = { margin: '8px 0 0', fontSize: 12 }

// The glass add form: same flow as the UI_2.0 one (useAddSymbolForm), styled
// with the glass buttons and inline palette.
export function AddSymbolGlassForm({ count, limit, onAdd }: {
  count: number
  limit: number
  onAdd: (symbol: string) => Promise<string | null>
}) {
  const form = useAddSymbolForm({ count, limit, onAdd })

  return (
    <form onSubmit={form.submit} aria-label="Add to watchlist">
      <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
        <label htmlFor="wl-glass-symbol" className="sr-only">Yahoo symbol</label>
        <input
          id="wl-glass-symbol"
          type="text"
          style={INPUT}
          value={form.symbol}
          onChange={event => form.edit(event.target.value)}
          placeholder="e.g. TCS.NS, AAPL"
          autoComplete="off"
          disabled={form.full}
        />
        <button type="button" className="btn btn-sm" onClick={form.test} disabled={form.blank || form.testing || form.full}>
          {form.testing ? '…' : 'Test'}
        </button>
        <button type="submit" className="btn btn-sm btn-primary" disabled={form.blank || form.adding || form.full}>
          {form.adding ? 'Adding…' : 'Add'}
        </button>
        <span aria-label="Watchlist size" className="mono" style={{ marginLeft: 'auto', color: 'var(--text-secondary)', fontSize: 12 }}>
          {count} / {limit}
        </span>
      </div>
      {form.full && <p role="status" style={{ ...MESSAGE, color: 'var(--text-muted)' }}>{fullHint(limit)}</p>}
      {!form.full && form.quote && (
        <p role="status" style={{ ...MESSAGE, color: form.quote.error ? 'var(--red)' : 'var(--green)' }}>
          {form.quote.error ?? `Quote found: ${formatMoney(form.quote.price, form.quote.currency)}`}
        </p>
      )}
      {form.error && <p role="alert" style={{ ...MESSAGE, color: 'var(--red)' }}>{form.error}</p>}
    </form>
  )
}
