import type { CSSProperties, ReactNode } from 'react'
import type { WatchlistItem } from '../../types'
import { StockIcon } from '../../components/StockIcon'
import { RangeMeter } from '../../ui2/watchlist/RangeMeter'
import { RangeStack } from '../../ui2/watchlist/RangeStack'
import { Sparkline } from '../../ui2/watchlist/Sparkline'
import { signColor, watchlistCells } from '../../ui2/watchlist/watchlistFormat'

const TH: CSSProperties = {
  padding: '9px 6px', textAlign: 'right', fontWeight: 500, fontSize: 10,
  color: 'var(--text-muted)', textTransform: 'uppercase', letterSpacing: '0.05em',
  // Multi-word headers (Since added, 52-week range) may take two lines, so the
  // header never makes a column wider than its figures at 1280px.
  whiteSpace: 'normal', lineHeight: 1.3, verticalAlign: 'bottom', borderBottom: '1px solid var(--border)',
}
const NOTE: CSSProperties = { display: 'block', fontSize: 10, color: 'var(--text-muted)' }

const Th = ({ children, left }: { children?: ReactNode; left?: boolean }) => (
  <th scope="col" style={{ ...TH, textAlign: left ? 'left' : 'right' }}>{children}</th>
)

const Td = ({ children, color, left }: { children?: ReactNode; color?: string; left?: boolean }) => (
  <td className="mono" style={{ padding: '9px 6px', textAlign: left ? 'left' : 'right', whiteSpace: 'nowrap', color }}>{children}</td>
)

// The glass watchlist table: one row per watched symbol, the same figures as
// the UI_2.0 table (both read watchlistCells) in the glass inline style.
// Position is left out where no row can be held (the Nil tab).
export function WatchlistGlassTable({ items, showPosition, onRemove, busySymbol }: {
  items: WatchlistItem[]
  showPosition: boolean
  onRemove: (symbol: string) => void
  busySymbol: string
}) {
  return (
    <div className="table-scroll" style={{ overflowX: 'auto' }}>
      <table aria-label="Watchlist" style={{ width: '100%', minWidth: 0, borderCollapse: 'collapse', fontSize: 13 }}>
        <thead>
          <tr>
            <Th left>Symbol</Th>
            <Th>Price</Th>
            <Th>Day</Th>
            <Th>Day range</Th>
            <Th>52-week range</Th>
            <Th>P/E</Th>
            <Th>P/B</Th>
            <Th>History</Th>
            {showPosition && <Th>Position</Th>}
            <Th>Since added</Th>
            <Th><span className="sr-only">Actions</span></Th>
          </tr>
        </thead>
        <tbody>
          {items.map(item => {
            const cells = watchlistCells(item)
            return (
              <tr key={item.symbol} style={{ borderBottom: '1px solid var(--border)' }}>
                <Td left>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                    <StockIcon symbol={item.symbol} />
                    <div>
                      <strong title={item.name || item.symbol} style={{ fontSize: 12, display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical', overflow: 'hidden', maxWidth: 160, whiteSpace: 'normal' }}>{item.name || item.symbol}</strong>
                      <small style={NOTE}>{item.symbol}</small>
                    </div>
                  </div>
                </Td>
                <Td>
                  <strong>{cells.price}</strong>
                  {cells.priceNote && <small style={NOTE}>{cells.priceNote}</small>}
                  {cells.listingCurrency && <small style={NOTE}>{cells.listingCurrency}</small>}
                </Td>
                <Td color={signColor(item.day_change_pct)}>{cells.dayChange}</Td>
                <Td><RangeStack range={cells.dayRange} /></Td>
                <Td>
                  <RangeStack range={cells.fiftyTwoWeekRange} />
                  <RangeMeter position={cells.fiftyTwoWeekPosition} range={cells.fiftyTwoWeekRange} price={cells.price} />
                </Td>
                <Td>{cells.pe}</Td>
                <Td>{cells.pb}</Td>
                <Td><Sparkline symbol={item.symbol} /></Td>
                {showPosition && (
                  <Td>
                    {cells.position}
                    {cells.avgCostCurrency && <small style={NOTE}>{cells.avgCostCurrency}</small>}
                    {cells.pnl && (
                      <strong style={{ display: 'block', marginTop: 2, color: signColor(item.unrealised_pnl_pct) }}>{cells.pnl}</strong>
                    )}
                  </Td>
                )}
                <Td color={signColor(item.change_since_added_pct)}>{cells.sinceAdded}</Td>
                <Td>
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    aria-label={`Remove ${item.symbol}`}
                    disabled={busySymbol === item.symbol}
                    onClick={() => onRemove(item.symbol)}
                  >
                    Remove
                  </button>
                </Td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
