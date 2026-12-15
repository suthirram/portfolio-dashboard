import { useEffect, useMemo, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import {
  ComposedChart, Line, XAxis, YAxis, CartesianGrid, Tooltip, Legend, ResponsiveContainer,
} from 'recharts'
import { api, type HistoryRow } from '../../lib/api/client'
import { useTheme } from '../../lib/useTheme'
import { formatDate, todayIST } from '../../lib/formDates'
import ThemePicker from '../../components/ThemePicker'
import { ArrowLeftIcon } from '../../components/Icon'
import { useAuthOptional } from '../auth/AuthContext'
import { useUiMode } from '../../lib/uiMode'
import { Ui2PageIntro } from '../../ui2/shell/Ui2PageIntro'
import '../../ui2/history/history.css'
import {
  REGIONS, REGION_LABELS, REGION_COLOURS, CURRENCY_BY_REGION, CURRENCY_SYMBOL,
  GOLD_PALETTE, chartTooltipProps, fmtCurrency, fmtAxisAmount, niceDomain,
  type RegionKey,
} from './historyShared'

// Full-history chart: the entire dataset for one currency, invested vs
// current, from 2000-01-01 to today. Rendered at a fixed pixel-per-point
// width inside a horizontally-scrollable container so every plotted day is
// visible regardless of how many snapshots exist. Reached by clicking the
// "Invested vs Current" mini-chart on the History page.

export const HISTORY_START = '2000-01-01'
// Zoom = pixels of chart width per data point. Higher = more horizontal
// room per plot (zoom in), lower = denser (zoom out). Clamped to [ZOOM_MIN,
// ZOOM_MAX]; the container scrolls horizontally past the viewport.
const ZOOM_MIN = 4
const ZOOM_MAX = 48
const ZOOM_STEP = 4
const ZOOM_DEFAULT = 14
const MIN_CHART_WIDTH = 900

type Granularity = 'day' | 'week'

// weekKey returns the Monday (ISO week start) of a YYYY-MM-DD date as its
// own YYYY-MM-DD, so all days in a week collapse to one bucket keyed by that
// Monday.
export function weekKey(iso: string): string {
  const day = new Date(iso + 'T00:00:00Z')
  const dow = (day.getUTCDay() + 6) % 7 // Mon=0 … Sun=6
  day.setUTCDate(day.getUTCDate() - dow)
  return day.toISOString().slice(0, 10)
}

// toWeekly collapses a daily oldest-first series to one point per ISO week,
// keeping the LAST (most recent) day's invested/current in each week —
// weekly close, the natural down-sample for a value series.
export function toWeekly(daily: { date: string; invested: number | null; current: number | null }[]) {
  const byWeek = new Map<string, { date: string; invested: number | null; current: number | null }>()
  for (const point of daily) byWeek.set(weekKey(point.date), { ...point, date: weekKey(point.date) })
  return [...byWeek.values()].sort((left, right) => left.date.localeCompare(right.date))
}

// fullSeries builds an oldest-first invested/current series for one region
// using the FULL ISO date (unlike HistoryPage's perCurrencyChartData, which
// formats to dd-MM — that collides across years on a multi-year view).
export function fullSeries(rows: HistoryRow[], region: RegionKey) {
  const oldestFirst = rows.toSorted((left, right) => left.date.localeCompare(right.date))
  return oldestFirst.map(row => {
    const rs = row.regions[region]
    return {
      date: row.date,
      invested: rs ? rs.invested : null,
      current: rs ? rs.current : null,
    }
  })
}

// goldFullSeries mirrors fullSeries for the gold overlay, keeping the FULL
// ISO date (unlike historyShared's goldChartData, which formats to dd-MM for
// the History page's mini chart).
export function goldFullSeries(rows: HistoryRow[]) {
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

const zoomBtnStyle: React.CSSProperties = {
  width: 28, height: 28, fontSize: 16, lineHeight: 1, cursor: 'pointer',
  border: '1px solid var(--border)', borderRadius: 6,
  background: 'var(--bg-card)', color: 'var(--text-primary)',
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
  const [granularity, setGranularity] = useState<Granularity>('day')
  const [zoom, setZoom] = useState(ZOOM_DEFAULT)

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

  // UI_2.0 (PD-059 slice 14, owner: restyle with UI_2.0 parts, no new
  // layout): its intro, panel and buttons, and the handoff's chart colours.
  const ui2 = useUiMode() === 'ui2'
  const cur = isGold ? 'INR' : CURRENCY_BY_REGION[region]
  const sym = CURRENCY_SYMBOL[cur]
  const palette = ui2
    ? { invested: 'var(--u2-muted)', current: 'var(--u2-accent)' }
    : isGold ? GOLD_PALETTE[theme] : REGION_COLOURS[theme][region]
  const label = isGold ? 'Gold' : REGION_LABELS[region]

  const daily = useMemo(
    () => isGold ? goldFullSeries(rows) : fullSeries(rows, region),
    [rows, region, isGold],
  )
  const data = useMemo(
    () => granularity === 'week' ? toWeekly(daily) : daily,
    [daily, granularity],
  )
  const amountDomain = useMemo(
    () => niceDomain(data.flatMap(point => [point.invested, point.current])),
    [data],
  )
  // Width grows with the number of points × the zoom factor so every plot
  // gets horizontal room; the wrapping div scrolls when it exceeds the
  // viewport.
  const chartWidth = Math.max(MIN_CHART_WIDTH, data.length * zoom)
  const hasData = data.some(point => (point.invested ?? 0) !== 0 || (point.current ?? 0) !== 0)
  const firstDate = data.length ? data[0].date : null
  const lastDate = data.length ? data[data.length - 1].date : null

  const datasetNote = `Full dataset ${firstDate && lastDate ? `(${formatDate(firstDate)} → ${formatDate(lastDate)})` : '(2000 → today)'}. `
    + 'Scroll horizontally to see every plotted day.'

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
          <div className={ui2 ? 'ui2-panel u2h-chart-page-panel' : undefined} style={ui2 ? undefined : {
            background: 'var(--bg-secondary)', border: '1px solid var(--border)',
            borderRadius: 8, padding: 16,
          }}>
            <div style={{ display: 'flex', gap: 16, alignItems: 'center',
              flexWrap: 'wrap', marginBottom: 12 }}>
              <div className={ui2 ? 'u2h-filters' : 'seg-group'} role="group" aria-label="Granularity">
                {(['week', 'day'] as Granularity[]).map(option => (
                  <button key={option} type="button" onClick={() => setGranularity(option)}
                    className={ui2 ? (granularity === option ? 'active' : undefined) : 'seg-btn'}
                    aria-pressed={granularity === option}>
                    {option === 'week' ? 'Weekly' : 'Daily'}
                  </button>
                ))}
              </div>
              <div style={{ display: 'inline-flex', gap: 6, alignItems: 'center' }}>
                <span style={{ fontSize: 12, color: ui2 ? 'var(--u2-muted)' : 'var(--text-secondary)' }}>Zoom</span>
                <button onClick={() => setZoom(previousZoom => Math.max(ZOOM_MIN, previousZoom - ZOOM_STEP))}
                  disabled={zoom <= ZOOM_MIN} className={ui2 ? 'ui2-btn u2h-zoom' : undefined}
                  style={ui2 ? undefined : zoomBtnStyle} aria-label="Zoom out (shrink)">−</button>
                <button onClick={() => setZoom(previousZoom => Math.min(ZOOM_MAX, previousZoom + ZOOM_STEP))}
                  disabled={zoom >= ZOOM_MAX} className={ui2 ? 'ui2-btn u2h-zoom' : undefined}
                  style={ui2 ? undefined : zoomBtnStyle} aria-label="Zoom in">+</button>
              </div>
              <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                {data.length} points · {granularity === 'week' ? 'weekly close' : 'daily'}
              </span>
            </div>
            <div style={{ overflowX: 'auto' }}>
              <div style={{ width: chartWidth, height: 460 }}>
                <ResponsiveContainer width="100%" height="100%">
                  <ComposedChart data={data} margin={{ top: 8, right: 24, bottom: 48, left: 8 }}>
                    <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" />
                    <XAxis dataKey="date" tick={{ fontSize: 10 }} angle={-45}
                      textAnchor="end" height={60} interval="preserveStartEnd" minTickGap={8}
                      tickFormatter={formatDate} />
                    <YAxis tick={{ fontSize: 11 }} domain={amountDomain ?? ['auto', 'auto']}
                      tickFormatter={fmtAxisAmount} width={72} />
                    <Tooltip {...chartTooltipProps} formatter={(value) => fmtCurrency(Number(value), sym)}
                      labelFormatter={(label) => formatDate(typeof label === 'string' ? label : String(label ?? ''))} />
                    <Legend wrapperStyle={{ fontSize: 12 }} />
                    <Line dataKey="invested" name={`Invested (${cur})`} stroke={palette.invested}
                      strokeWidth={2} strokeDasharray="4 2" dot={false} connectNulls />
                    <Line dataKey="current" name={`Current (${cur})`} stroke={palette.current}
                      strokeWidth={2} dot={false} connectNulls />
                  </ComposedChart>
                </ResponsiveContainer>
              </div>
            </div>
          </div>
        )}
      </main>
    </div>
  )
}
