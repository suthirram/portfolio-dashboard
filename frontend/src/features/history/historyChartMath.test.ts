import { describe, expect, it } from 'vitest'
import {
  activePreset, buildTicks, clampWindow, decimate, fmtAxisCurrency, gainOf, panWindow, presetStartDate,
  presetWindow, renderSeries, shiftMonths, summarise, tickLabel, visibleDomain, weekKey, weeklyClose,
  zoomWindow, type ChartPoint,
} from './historyChartMath'

// syntheticSeries builds `count` consecutive daily snapshots ending 2026-12-18
// with a drifting, noisy value, a deposit every 30 days (invested steps up)
// and one deliberate spike and one deliberate crash.
function syntheticSeries(count: number): ChartPoint[] {
  const end = Date.UTC(2026, 11, 18)
  const points: ChartPoint[] = []
  let invested = 100_000
  for (let index = 0; index < count; index++) {
    const date = new Date(end - (count - 1 - index) * 86_400_000).toISOString().slice(0, 10)
    if (index > 0 && index % 30 === 0) invested += 10_000
    const noise = Math.sin(index / 7) * 4_000 + Math.cos(index / 31) * 9_000
    points.push({ date, invested, current: invested * 1.05 + index * 40 + noise })
  }
  points[Math.floor(count * 0.37)].current = 9_000_000 // peak
  points[Math.floor(count * 0.61)].current = 1_000 // trough
  return points
}

describe('range presets', () => {
  it('shiftMonths clamps to the end of a shorter month', () => {
    expect(shiftMonths('2026-05-31', 3)).toBe('2026-02-28')
    expect(shiftMonths('2024-03-31', 1)).toBe('2024-02-29')
    expect(shiftMonths('2026-12-18', 12)).toBe('2025-12-18')
  })

  it('computes the start date of each preset from the newest snapshot', () => {
    expect(presetStartDate('1M', '2026-12-18')).toBe('2026-11-18')
    expect(presetStartDate('3M', '2026-12-18')).toBe('2026-09-18')
    expect(presetStartDate('6M', '2026-12-18')).toBe('2026-06-18')
    expect(presetStartDate('YTD', '2026-12-18')).toBe('2026-01-01')
    expect(presetStartDate('1Y', '2026-12-18')).toBe('2025-12-18')
    expect(presetStartDate('3Y', '2026-12-18')).toBe('2023-12-18')
    expect(presetStartDate('5Y', '2026-12-18')).toBe('2021-12-18')
    expect(presetStartDate('ALL', '2026-12-18')).toBeNull()
  })

  it('maps a preset to inclusive indices ending at the last snapshot', () => {
    const series = syntheticSeries(1000)
    const all = presetWindow(series, 'ALL')
    expect(all).toEqual({ start: 0, end: 999 })
    const month = presetWindow(series, '1M')
    expect(series[month.start].date).toBe('2026-11-18')
    expect(month.end).toBe(999)
    const ytd = presetWindow(series, 'YTD')
    expect(series[ytd.start].date).toBe('2026-01-01')
  })

  it('starts at the first snapshot when history is shorter than the preset', () => {
    const series = syntheticSeries(40)
    expect(presetWindow(series, '5Y')).toEqual({ start: 0, end: 39 })
  })

  it('reports the active preset, or null for a custom window', () => {
    const series = syntheticSeries(800)
    expect(activePreset(series, presetWindow(series, '1Y'))).toBe('1Y')
    expect(activePreset(series, { start: 100, end: 300 })).toBeNull()
  })
})

describe('window gestures (zoom and pan)', () => {
  const total = 1000

  it('clamps inside the series and keeps a minimum span', () => {
    expect(clampWindow({ start: -50, end: 100 }, total)).toEqual({ start: 0, end: 150 })
    expect(clampWindow({ start: 900, end: 1200 }, total)).toEqual({ start: 699, end: 999 })
    expect(clampWindow({ start: 500, end: 500 }, total)).toEqual({ start: 500, end: 504 })
  })

  it('zooms in around the anchor so the point under the cursor stays put', () => {
    const before = { start: 0, end: 999 }
    const after = zoomWindow(before, 0.5, 0.5, total)
    expect(after.end - after.start).toBe(500)
    const midBefore = before.start + (before.end - before.start) * 0.5
    const midAfter = after.start + (after.end - after.start) * 0.5
    expect(Math.abs(midAfter - midBefore)).toBeLessThanOrEqual(1)
  })

  it('zooming at the right edge keeps the newest day in view', () => {
    const after = zoomWindow({ start: 0, end: 999 }, 0.25, 1, total)
    expect(after.end).toBe(999)
    expect(after.end - after.start).toBe(250)
  })

  it('zooming out past the data stops at the full range', () => {
    expect(zoomWindow({ start: 200, end: 400 }, 100, 0.5, total)).toEqual({ start: 0, end: 999 })
  })

  it('never zooms in below the minimum span', () => {
    const tight = zoomWindow({ start: 10, end: 20 }, 0.001, 0.5, total)
    expect(tight.end - tight.start).toBe(4)
  })

  it('pans by whole points and stops at both ends', () => {
    expect(panWindow({ start: 100, end: 200 }, 50, total)).toEqual({ start: 150, end: 250 })
    expect(panWindow({ start: 100, end: 200 }, -500, total)).toEqual({ start: 0, end: 100 })
    expect(panWindow({ start: 800, end: 900 }, 500, total)).toEqual({ start: 899, end: 999 })
  })
})

describe('resolution', () => {
  it('weekKey maps a date to the Monday of its ISO week', () => {
    expect(weekKey('2024-01-03')).toBe('2024-01-01')
    expect(weekKey('2024-01-07')).toBe('2024-01-01')
    expect(weekKey('2023-12-31')).toBe('2023-12-25')
  })

  it('weeklyClose keeps the last snapshot of each week with its real date', () => {
    const weekly = weeklyClose([
      { date: '2024-01-01', invested: 100, current: 110 },
      { date: '2024-01-03', invested: 100, current: 120 },
      { date: '2024-01-05', invested: 100, current: 130 },
      { date: '2024-01-08', invested: 200, current: 250 },
    ])
    expect(weekly.map(point => point.date)).toEqual(['2024-01-05', '2024-01-08'])
    expect(weekly[0].current).toBe(130)
  })

  it('weeklyClose sorts unordered input and handles empty', () => {
    const unordered = [
      { date: '2024-01-08', invested: 1, current: 2 },
      { date: '2024-01-01', invested: 1, current: 1 },
    ]
    expect(weeklyClose(unordered).map(point => point.date)).toEqual(['2024-01-01', '2024-01-08'])
    expect(weeklyClose([])).toEqual([])
  })

  it('Auto shows every point while they fit the viewport', () => {
    const series = syntheticSeries(300)
    const rendered = renderSeries(series, 'auto', 800)
    expect(rendered.points).toHaveLength(300)
    expect(rendered.decimated).toBe(false)
    expect(rendered.resolution).toBe('daily')
  })

  it('Auto thins a long range to the viewport but keeps the real peak and trough', () => {
    const series = syntheticSeries(5000)
    const rendered = renderSeries(series, 'auto', 800)
    expect(rendered.points.length).toBeLessThan(5000)
    expect(rendered.points.length).toBeLessThanOrEqual(800 * 1.5 + 10)
    expect(rendered.decimated).toBe(true)
    const values = rendered.points.map(point => point.current as number)
    expect(Math.max(...values)).toBe(9_000_000)
    expect(Math.min(...values)).toBe(1_000)
  })

  it('Daily keeps more detail than Auto at the same width', () => {
    const series = syntheticSeries(5000)
    expect(renderSeries(series, 'day', 800).points.length)
      .toBeGreaterThan(renderSeries(series, 'auto', 800).points.length)
  })

  it('Weekly renders the weekly close', () => {
    const series = syntheticSeries(700)
    const rendered = renderSeries(series, 'week', 1200)
    expect(rendered.resolution).toBe('weekly')
    expect(rendered.points).toHaveLength(weeklyClose(series).length)
  })
})

describe('decimate on large datasets', () => {
  it.each([3_500, 10_000])('handles %i points fast and only returns real snapshots', count => {
    const series = syntheticSeries(count)
    const started = performance.now()
    const thinned = decimate(series, 1200)
    expect(performance.now() - started).toBeLessThan(250)
    expect(thinned.length).toBeLessThanOrEqual(1200 + 5)
    const dates = new Set(series.map(point => point.date))
    for (const point of thinned) expect(dates.has(point.date)).toBe(true)
    // oldest-first, strictly increasing, endpoints retained
    for (let index = 1; index < thinned.length; index++) {
      expect(thinned[index].date > thinned[index - 1].date).toBe(true)
    }
    expect(thinned[0]).toBe(series[0])
    expect(thinned[thinned.length - 1]).toBe(series[count - 1])
  })

  it('leaves a short series untouched', () => {
    const series = syntheticSeries(50)
    expect(decimate(series, 1200)).toBe(series)
  })

  it('keeps the last snapshot of each bucket so invested steps stay exact', () => {
    const series = syntheticSeries(3_500)
    const thinned = decimate(series, 600)
    const finalInvested = series[series.length - 1].invested
    expect(thinned[thinned.length - 1].invested).toBe(finalInvested)
  })

  it('keeps a short-lived invested change and draws each step on its real date', () => {
    const series: ChartPoint[] = Array.from({ length: 3_000 }, (_, index) => ({
      date: new Date(Date.UTC(2018, 0, 1) + index * 86_400_000).toISOString().slice(0, 10),
      invested: 100, current: 200,
    }))
    // a deposit withdrawn two days later, and a permanent step
    series[1_510].invested = 500
    series[1_511].invested = 500
    for (let index = 2_000; index < series.length; index++) series[index].invested = 150
    const thinned = decimate(series, 300)
    expect(thinned.some(point => point.invested === 500)).toBe(true)
    expect(thinned.find(point => point.invested === 150)?.date).toBe(series[2_000].date)
    expect(thinned.length).toBeLessThanOrEqual(300 + 5)
  })

  it('ignores null gaps without throwing', () => {
    const series = syntheticSeries(2_000).map((point, index) => (index % 3 === 0 ? { ...point, current: null } : point))
    expect(() => decimate(series, 300)).not.toThrow()
  })
})

describe('axis ticks and labels', () => {
  const dailyDates = (count: number) => syntheticSeries(count).map(point => point.date)

  it('uses one label per day for a very short range', () => {
    const { ticks, unit } = buildTicks(dailyDates(7), 10)
    expect(unit).toBe('day')
    expect(ticks).toHaveLength(7)
  })

  it('steps up to weeks, months, quarters and years as the range grows', () => {
    expect(buildTicks(dailyDates(60), 10).unit).toBe('week')
    expect(buildTicks(dailyDates(365), 14).unit).toBe('month')
    expect(buildTicks(dailyDates(365 * 3), 16).unit).toBe('quarter')
    expect(buildTicks(dailyDates(365 * 10), 8).unit).toBe('year')
  })

  it('never exceeds the tick budget and never repeats a label', () => {
    for (const count of [30, 200, 900, 4000]) {
      const { ticks, unit } = buildTicks(dailyDates(count), 8)
      expect(ticks.length).toBeLessThanOrEqual(8)
      const labels = ticks.map(date => tickLabel(date, unit))
      expect(new Set(labels).size).toBe(labels.length)
    }
  })

  it('returns nothing for an empty series', () => {
    expect(buildTicks([], 8)).toEqual({ ticks: [], unit: 'day' })
  })

  it('formats labels short and horizontal', () => {
    expect(tickLabel('2026-03-09', 'day')).toBe('9 Mar')
    expect(tickLabel('2026-03-09', 'month')).toBe('Mar 26')
    expect(tickLabel('2026-03-09', 'year')).toBe('2026')
  })
})

describe('currency axis formatting', () => {
  it('abbreviates INR with K / L / Cr', () => {
    expect(fmtAxisCurrency(500, '₹')).toBe('₹500')
    expect(fmtAxisCurrency(5_000, '₹')).toBe('₹5K')
    expect(fmtAxisCurrency(100_000, '₹')).toBe('₹1L')
    expect(fmtAxisCurrency(500_000, '₹')).toBe('₹5L')
    expect(fmtAxisCurrency(1_000_000, '₹')).toBe('₹10L')
    expect(fmtAxisCurrency(1_250_000, '₹')).toBe('₹12.5L')
    expect(fmtAxisCurrency(150_000, '₹')).toBe('₹1.5L')
    expect(fmtAxisCurrency(10_000_000, '₹')).toBe('₹1Cr')
    expect(fmtAxisCurrency(25_000_000, '₹')).toBe('₹2.5Cr')
  })

  it('abbreviates EUR with K / M', () => {
    expect(fmtAxisCurrency(10_000, '€')).toBe('€10K')
    expect(fmtAxisCurrency(1_500, '€')).toBe('€1.5K')
    expect(fmtAxisCurrency(2_000_000, '€')).toBe('€2M')
  })

  it('keeps the sign for negatives and renders zero plainly', () => {
    expect(fmtAxisCurrency(-100_000, '₹')).toBe('-₹1L')
    expect(fmtAxisCurrency(0, '€')).toBe('€0')
  })
})

describe('visible Y domain', () => {
  it('refits to the visible slice, not the whole history', () => {
    const series = syntheticSeries(1000)
    const all = visibleDomain(series, { invested: true, current: true }) as [number, number]
    const recent = visibleDomain(series.slice(-30), { invested: true, current: true }) as [number, number]
    expect(all[1]).toBeGreaterThanOrEqual(9_000_000) // the spike sets the full-range ceiling
    expect(recent[1]).toBeLessThan(all[1])
    expect(recent[0]).toBeGreaterThan(all[0])
  })

  it('never dips below zero for an all-positive series', () => {
    const series: ChartPoint[] = [
      { date: '2026-01-01', invested: 100, current: 105 },
      { date: '2026-01-02', invested: 100, current: 400 },
    ]
    const [low] = visibleDomain(series, { invested: true, current: true }) as [number, number]
    expect(low).toBeGreaterThanOrEqual(0)
  })

  it('ignores a hidden series', () => {
    const series: ChartPoint[] = [{ date: '2026-01-01', invested: 100, current: 1_000_000 }]
    const [, high] = visibleDomain(series, { invested: true, current: false }) as [number, number]
    expect(high).toBeLessThan(1_000)
  })

  it('is undefined when nothing is visible', () => {
    expect(visibleDomain([], { invested: true, current: true })).toBeUndefined()
  })
})

describe('gain summary', () => {
  it('computes unrealised gain and percentage on invested', () => {
    expect(gainOf({ invested: 200, current: 250 })).toEqual({ gain: 50, gainPct: 25 })
    expect(gainOf({ invested: 200, current: 150 })).toEqual({ gain: -50, gainPct: -25 })
  })

  it('has no percentage when nothing is invested, and no gain on a gap', () => {
    expect(gainOf({ invested: 0, current: 10 })).toEqual({ gain: 10, gainPct: null })
    expect(gainOf({ invested: null, current: 10 })).toEqual({ gain: null, gainPct: null })
  })

  it('summarises the newest valued snapshot of the visible range', () => {
    const summary = summarise([
      { date: '2026-01-01', invested: 100, current: 110 },
      { date: '2026-01-02', invested: 100, current: 120 },
      { date: '2026-01-03', invested: null, current: null },
    ])
    expect(summary).toMatchObject({
      invested: 100, current: 120, gain: 20, fromDate: '2026-01-01', toDate: '2026-01-03',
    })
  })

  it('is empty for an empty range', () => {
    expect(summarise([])).toMatchObject({ current: null, gain: null, fromDate: null })
  })
})
