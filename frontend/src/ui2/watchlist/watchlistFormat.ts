import type { WatchlistItem } from '../../types'
import { canonicalCurrency, formatMoney, formatQuantity } from '../../lib/currency'

const DASH = '—'

// formatSignedPct renders a percentage with an explicit sign (+4.0% / −2.5%),
// or a dash when the server sent none. Zero is "0.0%", not a dash: a flat
// symbol is a real answer.
export function formatSignedPct(value: number | null | undefined): string {
  if (value == null || Number.isNaN(value)) return DASH
  const rounded = Math.abs(value).toFixed(1)
  if (Number(rounded) === 0) return '0.0%'
  return `${value < 0 ? '−' : '+'}${rounded}%`
}

// priceCell is a price in its own currency, or a dash.
export function priceCell(amount: number | null | undefined, currency: string | null | undefined): string {
  return amount == null ? DASH : formatMoney(amount, currency)
}

// RangeLines is a range shown on two rows, high above low, in the listing
// currency; an end the server did not send is a dash.
export interface RangeLines {
  high: string
  low: string
}

export function rangeLines(
  low: number | null | undefined,
  high: number | null | undefined,
  currency: string | null | undefined,
): RangeLines {
  return { high: priceCell(high, currency), low: priceCell(low, currency) }
}

// signClass colours a signed figure; null and zero stay neutral.
export function signClass(value: number | null | undefined): string {
  if (value == null || value === 0) return ''
  return value > 0 ? 'u2-positive' : 'u2-negative'
}

// sparklinePath turns closes into the "x,y x,y" points of an SVG polyline
// inside a width × height box (1 px padding). Fewer than two points draw
// nothing, since a single close has no direction.
export function sparklinePoints(closes: number[], width: number, height: number): string {
  if (closes.length < 2) return ''
  const low = Math.min(...closes)
  const high = Math.max(...closes)
  const span = high - low || 1
  const step = (width - 2) / (closes.length - 1)
  return closes
    .map((close, index) => `${(1 + index * step).toFixed(1)},${(height - 1 - ((close - low) / span) * (height - 2)).toFixed(1)}`)
    .join(' ')
}

// NEAR_RANGE_END is how close, in price terms, a price must be to its 52-week
// low or high to be flagged: within 5% of that end. Measured on the price, not
// as a share of the range, so a stock with a very wide range is not flagged
// while it is still far from the end in money.
export const NEAR_RANGE_END = 0.05

export type RangeEnd = 'low' | 'high'

// RangePosition places a price in its 52-week range: fraction runs from 0 at
// the low to 1 at the high (clamped), near names the end it is close to, and
// beyond marks a price past that end (a fresh 52-week low or high).
export interface RangePosition {
  fraction: number
  near: RangeEnd | null
  beyond: boolean
}

export function rangePosition(
  price: number | null | undefined,
  low: number | null | undefined,
  high: number | null | undefined,
): RangePosition | null {
  // No meter without a price and a real range (a flat or new listing has none).
  if (price == null || low == null || high == null || !(low > 0) || !(high > low)) return null
  const fraction = Math.min(1, Math.max(0, (price - low) / (high - low)))
  if (price < low) return { fraction, near: 'low', beyond: true }
  if (price > high) return { fraction, near: 'high', beyond: true }
  const fromLow = (price - low) / low
  const fromHigh = (high - price) / high
  const nearLow = fromLow <= NEAR_RANGE_END
  const nearHigh = fromHigh <= NEAR_RANGE_END
  // A narrow range can be near both ends: the closer one wins.
  if (nearLow && nearHigh) return { fraction, near: fromLow <= fromHigh ? 'low' : 'high', beyond: false }
  return { fraction, near: nearLow ? 'low' : nearHigh ? 'high' : null, beyond: false }
}

// signColor is signClass for the glass interface, which colours inline with
// its own palette instead of the UI_2.0 classes.
export function signColor(value: number | null | undefined): string | undefined {
  if (value == null || value === 0) return undefined
  return value > 0 ? 'var(--green)' : 'var(--red)'
}

// WatchlistCells is one row as display text. Both interfaces render it, so the
// figures (and which are blank for a watched-only symbol) are decided once.
export interface WatchlistCells {
  price: string
  priceNote: string
  listingCurrency: string
  dayChange: string
  dayRange: RangeLines
  fiftyTwoWeekRange: RangeLines
  fiftyTwoWeekPosition: RangePosition | null
  pe: string
  pb: string
  sinceAdded: string
  // position is "quantity @ average cost" for a held row, else a dash. The
  // Position column stacks it over avgCostCurrency and the unrealised pnl.
  position: string
  avgCostCurrency: string
  pnl: string
}

// ratioCell is a valuation ratio (P/E, P/B) to one decimal; the server leaves
// it out for funds and when Yahoo had none, which shows a dash.
function ratioCell(ratio: number | undefined): string {
  return ratio != null ? ratio.toFixed(1) : DASH
}

// positionLine is a holding as "15 @ ₹2,066.67"; an end the server did not
// send is a dash, and a row that is not held (or has neither) is one dash.
function positionLine(item: WatchlistItem, holdingCurrency: string): string {
  if (!item.held || (item.quantity == null && item.avg_cost_price == null)) return DASH
  const quantity = item.quantity != null ? formatQuantity(item.quantity) : DASH
  const avgCost = item.avg_cost_price != null ? formatMoney(item.avg_cost_price, holdingCurrency) : DASH
  return `${quantity} @ ${avgCost}`
}

export function watchlistCells(item: WatchlistItem): WatchlistCells {
  const holdingCurrency = canonicalCurrency(item.holding_currency)
  return {
    price: priceCell(item.price, item.currency),
    priceNote: item.price_error ? 'quote unavailable' : '',
    listingCurrency: item.price != null && item.currency ? `${item.currency} (listing)` : '',
    dayChange: formatSignedPct(item.day_change_pct),
    dayRange: rangeLines(item.day_low, item.day_high, item.currency),
    fiftyTwoWeekRange: rangeLines(item.fifty_two_week_low, item.fifty_two_week_high, item.currency),
    fiftyTwoWeekPosition: rangePosition(item.price, item.fifty_two_week_low, item.fifty_two_week_high),
    pe: ratioCell(item.pe),
    pb: ratioCell(item.pb),
    sinceAdded: formatSignedPct(item.change_since_added_pct),
    position: positionLine(item, holdingCurrency),
    avgCostCurrency: item.held ? `${holdingCurrency} (holding)` : '',
    pnl: item.held ? formatSignedPct(item.unrealised_pnl_pct) : '',
  }
}
