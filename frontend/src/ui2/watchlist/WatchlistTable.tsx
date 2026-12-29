import type { WatchlistItem } from '../../types'
import { StockIcon } from '../../components/StockIcon'
import { RangeMeter } from './RangeMeter'
import { RangeStack } from './RangeStack'
import { Sparkline } from './Sparkline'
import { signClass, watchlistCells } from './watchlistFormat'

// One row per watched symbol. A row whose quote did not arrive still shows
// (a dash for each market figure) and can be removed. Prices and ranges are in
// the listing currency, average cost in the holding's; each cell says which.
// The figures come from watchlistCells, shared with the glass interface.
// Position (quantity @ average cost, then the unrealised P&L) is one column,
// left out where no row can be held (the Nil tab).
export function WatchlistTable({ items, showPosition, onRemove, busySymbol }: {
  items: WatchlistItem[]
  showPosition: boolean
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
            <th scope="col">P/B</th>
            <th scope="col">History</th>
            {showPosition && <th scope="col">Position</th>}
            <th scope="col">Since added</th>
            <th scope="col"><span className="sr-only">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {items.map(item => {
            const cells = watchlistCells(item)
            return (
              <tr key={item.symbol}>
                <td className="u2-left">
                  <div className="u2-holding">
                    <StockIcon symbol={item.symbol} />
                    <div>
                      <strong className="wl-name" title={item.name || item.symbol}>{item.name || item.symbol}</strong>
                      <small>{item.symbol}</small>
                    </div>
                  </div>
                </td>
                <td>
                  <strong>{cells.price}</strong>
                  {cells.priceNote && <small>{cells.priceNote}</small>}
                  {cells.listingCurrency && <small>{cells.listingCurrency}</small>}
                </td>
                <td className={signClass(item.day_change_pct)}>{cells.dayChange}</td>
                <td><RangeStack range={cells.dayRange} /></td>
                <td>
                  <RangeStack range={cells.fiftyTwoWeekRange} />
                  <RangeMeter position={cells.fiftyTwoWeekPosition} range={cells.fiftyTwoWeekRange} price={cells.price} />
                </td>
                <td>{cells.pe}</td>
                <td>{cells.pb}</td>
                <td><Sparkline symbol={item.symbol} /></td>
                {showPosition && (
                  <td>
                    {cells.position}
                    {cells.avgCostCurrency && <small>{cells.avgCostCurrency}</small>}
                    {cells.pnl && <strong className={`wl-pnl ${signClass(item.unrealised_pnl_pct)}`}>{cells.pnl}</strong>}
                  </td>
                )}
                <td className={signClass(item.change_since_added_pct)}>{cells.sinceAdded}</td>
                <td className="u2-center">
                  <button
                    type="button"
                    className="ui2-btn ui2-btn-quiet-danger"
                    aria-label={`Remove ${item.symbol}`}
                    disabled={busySymbol === item.symbol}
                    onClick={() => onRemove(item.symbol)}
                  >
                    Remove
                  </button>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
