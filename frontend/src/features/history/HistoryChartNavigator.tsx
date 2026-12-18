import { useId, useMemo, useRef, type KeyboardEvent, type PointerEvent } from 'react'
import {
  MIN_WINDOW_POINTS, clampWindow, decimate, panWindow,
  type ChartPoint, type ViewWindow as Window,
} from './historyChartMath'

// Slim overview under the main chart: the whole series as a faint area, the
// selected window as a bright band with two drag handles. Drag a handle to
// resize, the band to pan, or click the track to recentre. Handles are
// keyboard sliders (←/→, Shift for 10×).

const HEIGHT = 44
const OVERVIEW_POINTS = 240
const HANDLE_WIDTH = 8

type Drag = { kind: 'start' | 'end' | 'band'; originX: number; origin: Window }

interface NavigatorProps {
  points: ChartPoint[] // full oldest-first daily series
  window: Window
  width: number
  onChange: (next: Window) => void
}

export default function HistoryChartNavigator({ points, window, width, onChange }: NavigatorProps) {
  const gradientId = useId()
  const drag = useRef<Drag | null>(null)
  const total = points.length

  const outline = useMemo(() => {
    const thinned = decimate(points, OVERVIEW_POINTS)
    const values = thinned.map(point => point.current).filter((value): value is number => value !== null)
    if (values.length === 0) return null
    const low = Math.min(...values)
    const high = Math.max(...values)
    const span = high - low || 1
    const indexByDate = new Map(points.map((point, index) => [point.date, index]))
    const coords = thinned
      .filter(point => point.current !== null)
      .map(point => {
        const posX = (total > 1 ? (indexByDate.get(point.date) as number) / (total - 1) : 0) * width
        const posY = HEIGHT - 4 - (((point.current as number) - low) / span) * (HEIGHT - 10)
        return [posX, posY] as const
      })
    const line = coords.map(([posX, posY], index) => `${index === 0 ? 'M' : 'L'}${posX.toFixed(1)},${posY.toFixed(1)}`).join(' ')
    const last = coords[coords.length - 1]
    const first = coords[0]
    return { line, area: `${line} L${last[0].toFixed(1)},${HEIGHT} L${first[0].toFixed(1)},${HEIGHT} Z` }
  }, [points, total, width])

  if (total < 2 || width <= 0) return null

  const stepPx = width / (total - 1)
  const left = window.start * stepPx
  const right = window.end * stepPx

  const begin = (kind: Drag['kind']) => (event: PointerEvent<SVGElement>) => {
    event.stopPropagation()
    event.currentTarget.setPointerCapture(event.pointerId)
    drag.current = { kind, originX: event.clientX, origin: window }
  }
  const move = (event: PointerEvent<SVGElement>) => {
    const active = drag.current
    if (!active) return
    const delta = Math.round((event.clientX - active.originX) / stepPx)
    if (active.kind === 'band') onChange(panWindow(active.origin, delta, total))
    else if (active.kind === 'start') {
      const start = Math.min(active.origin.start + delta, active.origin.end - (MIN_WINDOW_POINTS - 1))
      onChange(clampWindow({ start, end: active.origin.end }, total))
    } else {
      const end = Math.max(active.origin.end + delta, active.origin.start + (MIN_WINDOW_POINTS - 1))
      onChange(clampWindow({ start: active.origin.start, end }, total))
    }
  }
  const finish = () => { drag.current = null }

  const recentre = (event: PointerEvent<SVGRectElement>) => {
    const bounds = event.currentTarget.getBoundingClientRect()
    const centre = Math.round((event.clientX - bounds.left) / stepPx)
    const half = (window.end - window.start) / 2
    onChange(clampWindow({ start: centre - half, end: centre + half }, total))
  }

  const nudge = (edge: 'start' | 'end') => (event: KeyboardEvent<SVGElement>) => {
    const direction = event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowRight' ? 1 : 0
    if (!direction) return
    event.preventDefault()
    const delta = direction * (event.shiftKey ? 10 : 1)
    onChange(clampWindow(edge === 'start'
      ? { start: Math.min(window.start + delta, window.end - (MIN_WINDOW_POINTS - 1)), end: window.end }
      : { start: window.start, end: Math.max(window.end + delta, window.start + (MIN_WINDOW_POINTS - 1)) }, total))
  }

  return (
    <svg className="hc-navigator" width={width} height={HEIGHT} role="group" aria-label="Range navigator"
      style={{ touchAction: 'none' }}>
      <defs>
        <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="var(--hc-accent)" stopOpacity={0.35} />
          <stop offset="100%" stopColor="var(--hc-accent)" stopOpacity={0.02} />
        </linearGradient>
      </defs>
      <rect x={0} y={0} width={width} height={HEIGHT} fill="transparent" onPointerDown={recentre} />
      {outline && <path d={outline.area} fill={`url(#${gradientId})`} pointerEvents="none" />}
      {outline && <path d={outline.line} fill="none" stroke="var(--hc-accent)" strokeWidth={1} opacity={0.7} pointerEvents="none" />}
      <rect x={0} y={0} width={left} height={HEIGHT} className="hc-nav-dim" pointerEvents="none" />
      <rect x={right} y={0} width={Math.max(0, width - right)} height={HEIGHT} className="hc-nav-dim" pointerEvents="none" />
      <rect x={left} y={0} width={Math.max(1, right - left)} height={HEIGHT} className="hc-nav-band"
        onPointerDown={begin('band')} onPointerMove={move} onPointerUp={finish} onPointerCancel={finish} />
      {(['start', 'end'] as const).map(edge => {
        const edgeX = edge === 'start' ? left : right
        return (
          <rect key={edge} x={edgeX - HANDLE_WIDTH / 2} y={0} width={HANDLE_WIDTH} height={HEIGHT} rx={3}
            className="hc-nav-handle" tabIndex={0} role="slider"
            aria-label={edge === 'start' ? 'Range start' : 'Range end'}
            aria-valuemin={0} aria-valuemax={total - 1} aria-valuenow={edge === 'start' ? window.start : window.end}
            onPointerDown={begin(edge)} onPointerMove={move} onPointerUp={finish} onPointerCancel={finish}
            onKeyDown={nudge(edge)} />
        )
      })}
    </svg>
  )
}
