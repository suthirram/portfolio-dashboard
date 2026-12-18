import { useCallback, useEffect, useId, useMemo, useRef, useState, type CSSProperties, type PointerEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { ComposedChart, Area, Line, XAxis, YAxis, CartesianGrid, Tooltip } from 'recharts'
import { api, type HistoryRow } from '../../lib/api/client'
import { useTheme } from '../../lib/useTheme'
import { formatDate, todayIST } from '../../lib/formDates'
import ThemePicker from '../../components/ThemePicker'
import { ArrowLeftIcon } from '../../components/Icon'
import { useAuthOptional } from '../auth/AuthContext'
import { useUiMode } from '../../lib/uiMode'
import { Ui2PageIntro } from '../../ui2/shell/Ui2PageIntro'
import '../../ui2/history/history.css'
import './historyChart.css'
import HistoryChartNavigator from './HistoryChartNavigator'
import {
  REGIONS, REGION_LABELS, REGION_COLOURS, CURRENCY_BY_REGION, CURRENCY_SYMBOL,
  GOLD_PALETTE, fmtCurrency, regionHasData, type RegionKey,
} from './historyShared'
import {
  RANGE_PRESETS, activePreset, buildTicks, fmtAxisCurrency, gainOf, panWindow, presetWindow,
  renderSeries, summarise, tickLabel, visibleDomain, zoomWindow, weekKey, weeklyClose,
  type ChartPoint, type RangePreset, type Resolution, type ViewWindow,
} from './historyChartMath'

// Full-history chart: invested vs current for one currency (or gold) across
// every snapshot. The whole range fits the viewport; a range selector, the
// overview navigator, drag-to-pan and wheel/pinch zoom move the visible
// window, and the Y axis refits to what is on screen. Reached from the
// "Invested vs Current" mini-chart on the History page.

export const HISTORY_START = '2000-01-01'

// Kept exported: the overview page groups its weekly series with the same key.
export { weekKey, weeklyClose }

const Y_AXIS_WIDTH = 64
const CHART_HEIGHT = 380
const CHART_MARGIN = { top: 12, right: 16, bottom: 4, left: 0 }
const FALLBACK_WIDTH = 800
const WHEEL_ZOOM_STEP = 0.0015
const BUTTON_ZOOM_STEP = 0.5

const RESOLUTION_LABELS: Record<Resolution, string> = { auto: 'Auto', day: 'Daily', week: 'Weekly' }

// fullSeries builds an oldest-first invested/current series for one region
// using the FULL ISO date (unlike HistoryPage's perCurrencyChartData, which
// formats to dd-MM — that collides across years on a multi-year view).
export function fullSeries(rows: HistoryRow[], region: RegionKey): ChartPoint[] {
  const oldestFirst = rows.toSorted((left, right) => left.date.localeCompare(right.date))
  return oldestFirst.map(row => {
    const bucket = row.regions[region]
    return {
      date: row.date,
      invested: bucket ? bucket.invested : null,
      current: bucket ? bucket.current : null,
    }
  })
}

// goldFullSeries mirrors fullSeries for the gold overlay.
export function goldFullSeries(rows: HistoryRow[]): ChartPoint[] {
  const oldestFirst = rows.toSorted((left, right) => left.date.localeCompare(right.date))
  return oldestFirst.map(row => ({
    date: row.date,
    invested: row.gold ? row.gold.invested : null,
    current: row.gold ? row.gold.current : null,
  }))
}

function isRegionKey(value: string | undefined): value is RegionKey {
  return !!value && (REGIONS as readonly string[]).includes(value)
}

function signed(amount: number, sym: string): string {
  return `${amount < 0 ? '-' : '+'}${fmtCurrency(Math.abs(amount), sym)}`
}

function signedPct(pct: number): string {
  return `${pct < 0 ? '-' : '+'}${Math.abs(pct).toFixed(2)}%`
}

const toneClass = (value: number | null) => (value === null ? '' : value < 0 ? 'hc-neg' : 'hc-pos')

// useElementWidth tracks an element's content width; jsdom (no layout) and
// the first paint fall back to a sane default.
function useElementWidth() {
  // A state-held element (callback ref) so measuring starts when the plot
  // mounts, which is after the history has loaded.
  const [element, setElement] = useState<HTMLDivElement | null>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    if (!element) return
    const measure = () => setWidth(Math.floor(element.clientWidth))
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => observer.disconnect()
  }, [element])
  return [setElement, width || FALLBACK_WIDTH] as const
}

interface TooltipProps {
  active?: boolean
  payload?: { payload: ChartPoint }[]
  sym: string
  show: { invested: boolean; current: boolean }
}

function ChartTooltip({ active, payload, sym, show }: TooltipProps) {
  const point = active && payload?.length ? payload[0].payload : null
  if (!point) return null
  const { gain, gainPct } = gainOf(point)
  return (
    <div className="hc-tooltip" role="status">
      <div className="hc-tooltip-date">{formatDate(point.date)}</div>
      {show.current && point.current !== null && (
        <div className="hc-tooltip-row"><span>Portfolio value</span><b>{fmtCurrency(point.current, sym)}</b></div>
      )}
      {show.invested && point.invested !== null && (
        <div className="hc-tooltip-row"><span>Invested</span><b>{fmtCurrency(point.invested, sym)}</b></div>
      )}
      {gain !== null && (
        <div className={`hc-tooltip-row ${toneClass(gain)}`}>
          <span>Unrealised</span>
          <b>{signed(gain, sym)}{gainPct !== null && ` (${signedPct(gainPct)})`}</b>
        </div>
      )}
    </div>
  )
}

export default function HistoryChartPage() {
  const auth = useAuthOptional()
  const { theme, set: setTheme } = useTheme({ premium: auth?.user ? auth.user.premium : undefined })
  const params = useParams<{ region: string }>()
  const isGold = params.region === 'gold'
  const region: RegionKey = isRegionKey(params.region) ? params.region : 'INR'

  const [rows, setRows] = useState<HistoryRow[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [resolution, setResolution] = useState<Resolution>('auto')
  const [zoomed, setZoomed] = useState<ViewWindow | null>(null) // null = ALL
  const [show, setShow] = useState({ invested: true, current: true })
  const [dragging, setDragging] = useState(false)
  const gradientId = useId().replace(/:/g, '')

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setError(null)
    // Up to the IST day so a late-night visit still includes today's row.
    api.listHistory(HISTORY_START, todayIST())
      .then(list => { if (!cancelled) setRows(list.rows) })
      .catch(e => { if (!cancelled) setError(e instanceof Error ? e.message : String(e)) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [])

  // UI_2.0 (PD-059 slice 14): its intro, panel and buttons, and the handoff's
  // chart colours.
  const ui2 = useUiMode() === 'ui2'
  const cur = isGold ? 'INR' : CURRENCY_BY_REGION[region]
  const sym = CURRENCY_SYMBOL[cur]
  const palette = isGold ? GOLD_PALETTE[theme] : REGION_COLOURS[theme][region]
  const accent = ui2 ? 'var(--u2-accent)' : palette.current
  const label = isGold ? 'Gold' : REGION_LABELS[region]

  const daily = useMemo(
    () => isGold ? goldFullSeries(rows) : fullSeries(rows, region),
    [rows, region, isGold],
  )
  const total = daily.length
  const hasData = regionHasData(daily)

  const full = useMemo<ViewWindow>(() => ({ start: 0, end: Math.max(0, total - 1) }), [total])
  const view = zoomed ?? full
  const visible = useMemo(() => daily.slice(view.start, view.end + 1), [daily, view.start, view.end])

  const [plotRef, panelWidth] = useElementWidth()
  const plotWidth = Math.max(120, panelWidth - Y_AXIS_WIDTH - CHART_MARGIN.right)
  const rendered = useMemo(() => renderSeries(visible, resolution, plotWidth), [visible, resolution, plotWidth])
  const domain = useMemo(() => visibleDomain(visible, show), [visible, show])
  const { ticks, unit } = useMemo(
    () => buildTicks(rendered.points.map(point => point.date), Math.max(2, Math.floor(plotWidth / 84))),
    [rendered.points, plotWidth],
  )
  const summary = useMemo(() => summarise(visible), [visible])
  const selected = activePreset(daily, view)

  const setView = useCallback((next: ViewWindow) => {
    setZoomed(sameAsFull(next, total) ? null : next)
  }, [total])

  // ---- gestures on the plot ----
  const pointers = useRef(new Map<number, number>()) // pointerId → clientX (touch pinch)
  const gesture = useRef<{ x: number; origin: ViewWindow; pinch: number | null } | null>(null)
  const surface = useRef<HTMLDivElement | null>(null)

  const anchorAt = (clientX: number) => {
    const bounds = surface.current?.getBoundingClientRect()
    if (!bounds) return 0.5
    return (clientX - bounds.left - Y_AXIS_WIDTH) / plotWidth
  }

  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.pointerType === 'mouse' && event.button !== 0) return
    if (event.pointerType === 'touch') {
      pointers.current.set(event.pointerId, event.clientX)
      if (pointers.current.size === 2) {
        const [first, second] = [...pointers.current.values()]
        gesture.current = { x: 0, origin: view, pinch: Math.abs(first - second) || 1 }
        setDragging(true)
      }
      return
    }
    event.currentTarget.setPointerCapture(event.pointerId)
    gesture.current = { x: event.clientX, origin: view, pinch: null }
  }
  const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const active = gesture.current
    if (event.pointerType === 'touch') {
      if (!pointers.current.has(event.pointerId)) return
      pointers.current.set(event.pointerId, event.clientX)
      if (!active || active.pinch === null || pointers.current.size < 2) return
      const [first, second] = [...pointers.current.values()]
      const ratio = active.pinch / (Math.abs(first - second) || 1)
      setView(zoomWindow(active.origin, ratio, anchorAt((first + second) / 2), total))
      return
    }
    if (!active) return
    const stepPx = plotWidth / Math.max(1, active.origin.end - active.origin.start)
    const delta = Math.round((event.clientX - active.x) / stepPx)
    if (delta === 0 && !dragging) return
    if (!dragging) setDragging(true)
    setView(panWindow(active.origin, -delta, total))
  }
  const endGesture = (event: PointerEvent<HTMLDivElement>) => {
    pointers.current.delete(event.pointerId)
    if (event.pointerType !== 'touch' || pointers.current.size < 2) gesture.current = null
    if (pointers.current.size === 0) setDragging(false)
  }

  // Ctrl/⌘ + wheel (also a trackpad pinch) zooms around the cursor, a
  // horizontal wheel pans; plain vertical wheel still scrolls the page.
  const wheelState = useRef({ view, total, plotWidth })
  wheelState.current = { view, total, plotWidth }
  useEffect(() => {
    const element = surface.current
    if (!element) return
    const onWheel = (event: WheelEvent) => {
      const current = wheelState.current
      if (event.ctrlKey || event.metaKey) {
        event.preventDefault()
        const bounds = element.getBoundingClientRect()
        const anchor = (event.clientX - bounds.left - Y_AXIS_WIDTH) / current.plotWidth
        setView(zoomWindow(current.view, Math.exp(event.deltaY * WHEEL_ZOOM_STEP * 6), anchor, current.total))
      } else if (Math.abs(event.deltaX) > Math.abs(event.deltaY)) {
        event.preventDefault()
        const stepPx = current.plotWidth / Math.max(1, current.view.end - current.view.start)
        setView(panWindow(current.view, Math.round(event.deltaX / stepPx), current.total))
      }
    }
    element.addEventListener('wheel', onWheel, { passive: false })
    return () => element.removeEventListener('wheel', onWheel)
  }, [setView, hasData, loading])

  const zoomBy = (factor: number) => setView(zoomWindow(view, factor, 0.5, total))
  const choosePreset = (preset: RangePreset) => setView(presetWindow(daily, preset))

  const rangeText = summary.fromDate && summary.toDate
    ? `${formatDate(summary.fromDate)} → ${formatDate(summary.toDate)}` : '—'
  const datasetNote = `Every daily snapshot, ${daily.length ? `${formatDate(daily[0].date)} → ${formatDate(daily[total - 1].date)}` : 'none yet'}. `
    + 'Pick a range, drag the chart to pan, Ctrl/⌘ + scroll or pinch to zoom.'

  const segClass = ui2 ? 'u2h-filters' : 'seg-group'
  const segButton = (isActive: boolean) => ui2 ? (isActive ? 'active' : undefined) : 'seg-btn'
  const rootStyle = {
    '--hc-accent': accent,
    '--hc-muted-line': ui2 ? 'var(--u2-muted)' : palette.invested,
  } as CSSProperties

  return (
    <div style={{ minHeight: '100dvh' }}>
      {ui2
        ? (
          <Ui2PageIntro title={`${label} · invested vs current`} subtitle={datasetNote}
            actions={<Link to="/history" className="ui2-btn">‹ Back to History</Link>} />
        )
        : (
          <header className="nav-glass page-nav">
            <div style={{ display: 'flex', alignItems: 'center', gap: 14 }}>
              <Link to="/history" className="btn-icon" aria-label="Back to historical data" title="Back to historical data">
                <ArrowLeftIcon size={14} />
              </Link>
              <h1 style={{ fontSize: 17, fontWeight: 700, margin: 0 }}>
                {label} — Invested vs Current
              </h1>
            </div>
            <ThemePicker variant="inline" theme={theme} premium={auth?.user?.premium} onSelect={setTheme} />
          </header>
        )}

      <main className={ui2 ? undefined : 'page-main'} style={ui2 ? undefined : { maxWidth: 1400, margin: '0 auto' }}>
        {!ui2 && (
          <p style={{ color: 'var(--text-secondary)', fontSize: 13, marginTop: 0 }}>{datasetNote}</p>
        )}

        {error && <div className={ui2 ? 'u2h-alert' : 'alert-danger'}>Error: {error}</div>}
        {loading && <div style={{ color: 'var(--text-secondary)' }}>Loading full history…</div>}

        {!loading && !error && !hasData && (
          <div style={{
            padding: 32, textAlign: 'center', background: 'var(--bg-secondary)',
            border: '1px solid var(--border)', borderRadius: 8, color: 'var(--text-secondary)',
          }}>
            No {label} history recorded yet.
          </div>
        )}

        {!loading && !error && hasData && (
          <div className={`hc-panel ${ui2 ? 'ui2-panel u2h-chart-page-panel' : 'hc-panel-classic'}`} style={rootStyle}>
            <dl className="hc-summary" aria-label="Selected range summary">
              <div>
                <dt>Portfolio value</dt>
                <dd className="hc-big">{summary.current !== null ? fmtCurrency(summary.current, sym) : '—'}</dd>
              </div>
              <div>
                <dt>Invested</dt>
                <dd>{summary.invested !== null ? fmtCurrency(summary.invested, sym) : '—'}</dd>
              </div>
              <div>
                <dt>Unrealised gain / loss</dt>
                <dd className={toneClass(summary.gain)}>
                  {summary.gain !== null ? signed(summary.gain, sym) : '—'}
                  {summary.gainPct !== null && <small> {signedPct(summary.gainPct)} on invested</small>}
                </dd>
              </div>
              <div>
                <dt>Range</dt>
                <dd className="hc-range">{rangeText}</dd>
              </div>
            </dl>

            <div className="hc-controls">
              <div className={segClass} role="group" aria-label="Date range">
                {RANGE_PRESETS.map(preset => (
                  <button key={preset} type="button" className={segButton(selected === preset)}
                    aria-pressed={selected === preset} onClick={() => choosePreset(preset)}>
                    {preset}
                  </button>
                ))}
              </div>
              <div className="hc-controls-end">
                <div className={segClass} role="group" aria-label="Resolution">
                  {(Object.keys(RESOLUTION_LABELS) as Resolution[]).map(option => (
                    <button key={option} type="button" className={segButton(resolution === option)}
                      aria-pressed={resolution === option} onClick={() => setResolution(option)}>
                      {RESOLUTION_LABELS[option]}
                    </button>
                  ))}
                </div>
                <button type="button" className={ui2 ? 'ui2-btn u2h-zoom' : 'hc-icon-btn'}
                  onClick={() => zoomBy(BUTTON_ZOOM_STEP)} aria-label="Zoom in">+</button>
                <button type="button" className={ui2 ? 'ui2-btn u2h-zoom' : 'hc-icon-btn'}
                  onClick={() => zoomBy(1 / BUTTON_ZOOM_STEP)} aria-label="Zoom out">−</button>
                <button type="button" className={ui2 ? 'ui2-btn' : 'hc-text-btn'}
                  onClick={() => setZoomed(null)} disabled={zoomed === null}>Reset zoom</button>
              </div>
            </div>

            <div className="hc-legend" role="group" aria-label="Series">
              <button type="button" aria-pressed={show.current}
                onClick={() => setShow(previous => ({ ...previous, current: !previous.current }))}>
                <i className="hc-swatch hc-swatch-current" />Portfolio value ({cur})
              </button>
              <button type="button" aria-pressed={show.invested}
                onClick={() => setShow(previous => ({ ...previous, invested: !previous.invested }))}>
                <i className="hc-swatch hc-swatch-invested" />Invested ({cur})
              </button>
              <span className="hc-count">
                {rendered.points.length === visible.length
                  ? `${visible.length.toLocaleString('en-IN')} snapshots`
                  : `${rendered.points.length.toLocaleString('en-IN')} of ${visible.length.toLocaleString('en-IN')} snapshots`}
                {' · '}{rendered.resolution === 'weekly' ? 'weekly close' : 'daily'}
                {rendered.decimated && ' · peaks kept'}
              </span>
            </div>

            <div className="hc-plot" ref={plotRef}>
              <div ref={surface} className={`hc-surface${dragging ? ' hc-dragging' : ''}`}
                onPointerDown={onPointerDown} onPointerMove={onPointerMove}
                onPointerUp={endGesture} onPointerCancel={endGesture}
                onDoubleClick={() => setZoomed(null)}
                role="img" aria-label={`${label} invested versus current, ${rangeText}`}>
                <ComposedChart width={panelWidth} height={CHART_HEIGHT} data={rendered.points} margin={CHART_MARGIN}>
                  <defs>
                    <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="var(--hc-accent)" stopOpacity={0.28} />
                      <stop offset="100%" stopColor="var(--hc-accent)" stopOpacity={0} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid vertical={false} stroke="var(--border)" strokeOpacity={0.55} />
                  <XAxis dataKey="date" ticks={ticks} interval={0} tickFormatter={date => tickLabel(date, unit)}
                    tick={{ fontSize: 11 }} tickLine={false} axisLine={{ stroke: 'var(--border)' }}
                    tickMargin={8} padding={{ left: 4, right: 4 }} height={28} />
                  <YAxis orientation="left" width={Y_AXIS_WIDTH} tick={{ fontSize: 11 }} tickLine={false} axisLine={false}
                    domain={domain ?? ['auto', 'auto']} tickCount={5} allowDataOverflow
                    tickFormatter={value => fmtAxisCurrency(Number(value), sym)} />
                  <Tooltip active={dragging ? false : undefined} isAnimationActive={false}
                    cursor={{ stroke: 'var(--text-muted)', strokeWidth: 1, strokeDasharray: '3 3' }}
                    content={<ChartTooltip sym={sym} show={show} />} />
                  {show.current && (
                    <Area dataKey="current" name={`Portfolio value (${cur})`} type="linear" stroke="var(--hc-accent)"
                      strokeWidth={2.25} fill={`url(#${gradientId})`} dot={false} connectNulls
                      activeDot={{ r: 4, strokeWidth: 2, stroke: 'var(--bg-card)' }} isAnimationActive={false} />
                  )}
                  {show.invested && (
                    <Line dataKey="invested" name={`Invested (${cur})`} type="stepAfter" stroke="var(--hc-muted-line)"
                      strokeWidth={1.25} strokeDasharray="5 4" strokeOpacity={0.85} dot={false} connectNulls
                      activeDot={false} isAnimationActive={false} />
                  )}
                </ComposedChart>
              </div>
            </div>

            <div className="hc-nav-wrap" style={{ paddingLeft: Y_AXIS_WIDTH, paddingRight: CHART_MARGIN.right }}>
              <HistoryChartNavigator points={daily} window={view} width={plotWidth} onChange={setView} />
            </div>
          </div>
        )}
      </main>
    </div>
  )
}

function sameAsFull(next: ViewWindow, total: number): boolean {
  return next.start === 0 && next.end === Math.max(0, total - 1)
}
