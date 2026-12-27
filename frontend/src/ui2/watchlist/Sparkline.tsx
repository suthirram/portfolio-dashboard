import { sparklinePoints } from './watchlistFormat'
import { useInView, useSymbolHistory } from './useSymbolHistory'

const WIDTH = 96
const HEIGHT = 28

// Sparkline draws a watched symbol's stored closes as a small line. It loads
// lazily (when the cell first scrolls into view) and an empty or failed
// history shows a dash, so a row never waits on, or breaks because of, its
// history.
export function Sparkline({ symbol }: { symbol: string }) {
  const { ref, seen } = useInView<HTMLSpanElement>()
  const { points, loading } = useSymbolHistory(symbol, seen)
  const path = sparklinePoints(points.map(point => point.close), WIDTH, HEIGHT)
  const rising = points.length > 1 && points[points.length - 1].close >= points[0].close

  return (
    <span ref={ref} className="wl-spark" style={{ display: 'inline-block', minWidth: WIDTH, textAlign: 'center' }}>
      {path ? (
        <svg width={WIDTH} height={HEIGHT} role="img" aria-label={`${symbol} price history`}>
          {/* The UI_2.0 palette variable first, the glass one as its fallback,
              so one component draws in either interface. */}
          <polyline points={path} fill="none" strokeWidth="1.5"
            stroke={rising ? 'var(--u2-green, var(--green))' : 'var(--u2-red, var(--red))'} />
        </svg>
      ) : (
        <span aria-label={loading ? 'Loading history' : 'No history'}>{loading ? '…' : '—'}</span>
      )}
    </span>
  )
}
