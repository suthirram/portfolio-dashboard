import type { WatchlistItem } from '../../types'
import { StockIcon } from '../../components/StockIcon'
import { canonicalCurrency, formatQuantity, formatMoney } from '../../lib/currency'
import { Sparkline } from './Sparkline'
import { formatSignedPct, priceCell, rangeCell, signClass } from './watchlistFormat'

const DASH = '—'

// The held columns (quantity, average cost, unrealised P&L) are blank for a
// symbol that is only watched; a position with zero cost has no P&L %.
function HeldCells({ item }: { item: WatchlistItem }) {
  if (!item.held) {
    return <><td>{DASH}</td><td>{DASH}</td><td>{DASH}</td></>
  }
  const holdingCurrency = canonicalCurrency(item.holding_currency)
  return (
    <>
      <td>{item.quantity != null ? formatQuantity(item.quantity) : DASH}</td>
      <td>
        {item.avg_cost_price != null ? formatMoney(item.avg_cost_price, holdingCurrency) : DASH}
        <small>{holdingCurrency} (holding)</small>
      </td>
      <td className={signClass(item.unrealised_pnl_pct)}>{formatSignedPct(item.unrealised_pnl_pct)}</td>
    </>
  )
}

// WatchlistTable renders one row per watched symbol. A row whose quote did not
// arrive still shows (with a dash for each market figure) and can be removed.
// Prices and ranges are in the listing currency, average cost in the holding's
// currency; each cell says which.
export function WatchlistTable({ items, onRemove, busySymbol }: {
  items: WatchlistItem[]
  onRemove: (symbol: string) => void
  busySymbol: string
}) {
  return (
    <div className="wl-scroll">
      <table className="ui2-table wl-table" aria-label="Watchlist">
        <thead>
          <tr>
            <th scope="col" className="u2-left">Symbol</th>
            <th scope="col">Price</th>
            <th scope="col">Day</th>
            <th scope="col">Day range</th>
            <th scope="col">52-week range</th>
            <th scope="col">P/E</th>
            <th scope="col">Since added</th>
            <th scope="col">History</th>
            <th scope="col">Qty</th>
            <th scope="col">Avg cost</th>
            <th scope="col">P&amp;L</th>
            <th scope="col"><span className="sr-only">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {items.map(item => (
            <tr key={item.symbol}>
              <td className="u2-left">
                <div className="u2-holding">
                  <StockIcon symbol={item.symbol} />
                  <div>
                    <strong>{item.name || item.symbol}</strong>
                    <small>{item.symbol}</small>
                  </div>
                </div>
              </td>
              <td>
                <strong>{priceCell(item.price, item.currency)}</strong>
                {item.price_error && <small>quote unavailable</small>}
                {item.price != null && item.currency && <small>{item.currency} (listing)</small>}
              </td>
              <td className={signClass(item.day_change_pct)}>{formatSignedPct(item.day_change_pct)}</td>
              <td>{rangeCell(item.day_low, item.day_high, item.currency)}</td>
              <td>{rangeCell(item.fifty_two_week_low, item.fifty_two_week_high, item.currency)}</td>
              <td>{item.pe != null ? item.pe.toFixed(1) : DASH}</td>
              <td className={signClass(item.change_since_added_pct)}>{formatSignedPct(item.change_since_added_pct)}</td>
              <td><Sparkline symbol={item.symbol} /></td>
              <HeldCells item={item} />
              <td className="u2-center">
                <button
                  type="button"
                  className="ui2-btn ui2-btn-danger"
                  aria-label={`Remove ${item.symbol}`}
                  disabled={busySymbol === item.symbol}
                  onClick={() => onRemove(item.symbol)}
                >
                  Remove
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
