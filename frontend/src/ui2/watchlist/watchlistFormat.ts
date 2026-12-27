import { formatMoney } from '../../lib/currency'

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

// rangeCell is "low – high" in the listing currency, or a dash when either end
// is missing.
export function rangeCell(
  low: number | null | undefined,
  high: number | null | undefined,
  currency: string | null | undefined,
): string {
  if (low == null || high == null) return DASH
  return `${formatMoney(low, currency)} – ${formatMoney(high, currency)}`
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
