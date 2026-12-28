import type { CSSProperties } from 'react'
import { Tooltip } from '../../components/Tooltip'
import type { RangeEnd, RangeLines, RangePosition } from './watchlistFormat'
import './RangeMeter.css'

// Near the low is amber, near the high blue: neither is red or green, which
// already mean the day's change and P&L in the same row, and a watched symbol
// near its low is often the entry the owner is waiting for, not bad news.
// Each interface's stylesheet sets --range-low/--range-high from its own
// palette (glass.css, ui2.css), so this shared component names no colour.
const END_COLOR: Record<RangeEnd, string> = { low: 'var(--range-low)', high: 'var(--range-high)' }

function endLabel(near: RangeEnd, beyond: boolean): string {
  return `${beyond ? 'New' : 'Near'} ${near}`
}

function endNote(near: RangeEnd, beyond: boolean): string {
  return `${beyond ? 'New' : 'Near the'} 52-week ${near}`
}

// RangeMeter places today's price on a track from the 52-week low (left) to the
// high (right). It is drawn on every row so the list can be scanned; only a
// price within 5% of an end gets a colour and a "Near low/high" tag (or "New
// low/high" past it), so the colour is never the only signal. On first paint
// the dot swings in and settles on the price (RangeMeter.css), so the meter
// catches the eye; reduced motion skips it.
// Hovering it shows the figures behind the dot in the app's tooltip at once.
// Inline styles keep it identical in both interfaces, as RangeStack does.
export function RangeMeter({ position, range, price }: {
  position: RangePosition | null
  range: RangeLines
  price: string
}) {
  if (!position) return null
  const { fraction, near, beyond } = position
  const color = near ? END_COLOR[near] : undefined
  const percent = Math.round(fraction * 100)
  const label = `Price at ${percent}% of its 52-week range, from low to high${near ? `. ${endNote(near, beyond)}` : ''}`
  const details = (
    <>
      <span className="app-tooltip-title">52-week range</span>
      <span className="app-tooltip-row"><span>Low</span><strong>{range.low}</strong></span>
      <span className="app-tooltip-row"><span>High</span><strong>{range.high}</strong></span>
      <span className="app-tooltip-row"><span>Now</span><strong>{price}</strong></span>
      <span className="app-tooltip-row"><span>Position</span><strong>{percent}% from the low</strong></span>
      {near && <span className="app-tooltip-note" style={{ color }}>{endNote(near, beyond)}</span>}
    </>
  )
  return (
    <Tooltip content={details}>
      <span role="img" aria-label={label} data-near={near ?? undefined}
        style={{ display: 'block', marginTop: 6, paddingBlock: 2, cursor: 'help' }}>
        <span style={{
          position: 'relative', display: 'block', height: 4, minWidth: 64, borderRadius: 2,
          background: 'color-mix(in srgb, currentColor 18%, transparent)',
        }}>
          <span className="range-meter-dot" style={{
            '--meter-at': `${fraction * 100}%`,
            position: 'absolute', top: '50%', left: 'var(--meter-at)', width: 8, height: 8,
            borderRadius: '50%', transform: 'translate(-50%, -50%)', background: color ?? 'currentColor',
            boxShadow: color ? `0 0 0 2px color-mix(in srgb, ${color} 30%, transparent)` : undefined,
          } as CSSProperties} />
        </span>
        {near && (
          <span className="range-meter-tag" style={{ display: 'block', marginTop: 4, fontSize: 10, fontWeight: 700, color }}>
            {endLabel(near, beyond)}
          </span>
        )}
      </span>
    </Tooltip>
  )
}
