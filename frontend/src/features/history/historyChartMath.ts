// Pure maths behind the full-history chart: range presets, the visible
// window, resolution (daily / weekly / peak-preserving decimation), adaptive
// axis ticks, compact currency labels and the gain summary. No React, no DOM,
// so every rule is unit-tested directly.

import { niceDomain } from './historyShared'

export interface ChartPoint {
  date: string // YYYY-MM-DD
  invested: number | null
  current: number | null
}

// ---- Range presets ----

export const RANGE_PRESETS = ['1M', '3M', '6M', 'YTD', '1Y', '3Y', '5Y', 'ALL'] as const
export type RangePreset = typeof RANGE_PRESETS[number]

// A visible window: inclusive indices into the full oldest-first daily series.
export interface ViewWindow { start: number; end: number }
type Window = ViewWindow

const MS_PER_DAY = 86_400_000

function parseUTC(iso: string): Date {
  return new Date(iso + 'T00:00:00Z')
}

function isoOf(date: Date): string {
  return date.toISOString().slice(0, 10)
}

export function daysBetween(fromIso: string, toIso: string): number {
  return Math.round((parseUTC(toIso).getTime() - parseUTC(fromIso).getTime()) / MS_PER_DAY)
}

// shiftMonths moves an ISO date back by whole calendar months, clamping the
// day so 31 May − 3M is 28/29 Feb rather than spilling into March.
export function shiftMonths(iso: string, months: number): string {
  const date = parseUTC(iso)
  const day = date.getUTCDate()
  date.setUTCDate(1)
  date.setUTCMonth(date.getUTCMonth() - months)
  const lastDay = new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 1, 0)).getUTCDate()
  date.setUTCDate(Math.min(day, lastDay))
  return isoOf(date)
}

// presetStartDate is the first calendar day a preset covers, ending at the
// newest snapshot. ALL has no start (null).
export function presetStartDate(preset: RangePreset, lastDate: string): string | null {
  switch (preset) {
    case '1M': return shiftMonths(lastDate, 1)
    case '3M': return shiftMonths(lastDate, 3)
    case '6M': return shiftMonths(lastDate, 6)
    case 'YTD': return `${lastDate.slice(0, 4)}-01-01`
    case '1Y': return shiftMonths(lastDate, 12)
    case '3Y': return shiftMonths(lastDate, 36)
    case '5Y': return shiftMonths(lastDate, 60)
    case 'ALL': return null
  }
}

// firstIndexOnOrAfter binary-searches the oldest-first series.
export function firstIndexOnOrAfter(points: { date: string }[], iso: string): number {
  let low = 0
  let high = points.length
  while (low < high) {
    const mid = (low + high) >> 1
    if (points[mid].date < iso) low = mid + 1
    else high = mid
  }
  return low
}

export function presetWindow(points: { date: string }[], preset: RangePreset): Window {
  const end = points.length - 1
  if (end < 0) return { start: 0, end: 0 }
  const startDate = presetStartDate(preset, points[end].date)
  if (startDate === null) return { start: 0, end }
  return { start: Math.min(firstIndexOnOrAfter(points, startDate), end), end }
}

export function sameWindow(left: Window, right: Window): boolean {
  return left.start === right.start && left.end === right.end
}

// activePreset names the preset whose window equals the current one, or null
// once the user has panned/zoomed to a custom range. A window spanning the
// whole history is ALL even when a longer preset (5Y over 3 years of data)
// would resolve to the same indices.
export function activePreset(points: { date: string }[], window: Window): RangePreset | null {
  const ordered = ['ALL', ...RANGE_PRESETS.filter(preset => preset !== 'ALL')] as RangePreset[]
  return ordered.find(preset => sameWindow(presetWindow(points, preset), window)) ?? null
}

// ---- Window gestures ----

export const MIN_WINDOW_POINTS = 5

export function clampWindow(window: Window, total: number): Window {
  if (total <= 0) return { start: 0, end: 0 }
  const maxSpan = total - 1
  const minSpan = Math.min(MIN_WINDOW_POINTS, total) - 1
  const span = Math.round(Math.min(maxSpan, Math.max(minSpan, window.end - window.start)))
  const start = Math.round(Math.max(0, Math.min(window.start, maxSpan - span)))
  return { start, end: start + span }
}

// panWindow slides the window by `delta` points, keeping its size.
export function panWindow(window: Window, delta: number, total: number): Window {
  return clampWindow({ start: window.start + delta, end: window.end + delta }, total)
}

// zoomWindow scales the window by `factor` (<1 zooms in, >1 out) around
// `anchor` (0..1, the cursor's position across the plot) so the point under
// the cursor stays put.
export function zoomWindow(window: Window, factor: number, anchor: number, total: number): Window {
  const span = window.end - window.start
  const nextSpan = Math.max(MIN_WINDOW_POINTS - 1, span * factor)
  const pivot = window.start + span * Math.min(1, Math.max(0, anchor))
  const start = pivot - nextSpan * Math.min(1, Math.max(0, anchor))
  return clampWindow({ start, end: start + nextSpan }, total)
}

// ---- Resolution ----

export type Resolution = 'auto' | 'day' | 'week'

export const AUTO_POINTS_PER_PIXEL = 1.5
export const DAILY_POINTS_PER_PIXEL = 4

// weekKey returns the Monday (ISO week start) of a YYYY-MM-DD date.
export function weekKey(iso: string): string {
  const day = parseUTC(iso)
  const dow = (day.getUTCDay() + 6) % 7 // Mon=0 … Sun=6
  day.setUTCDate(day.getUTCDate() - dow)
  return isoOf(day)
}

// weeklyClose collapses a daily oldest-first series to one point per ISO
// week: the LAST snapshot of the week, with its real date (so a tooltip still
// names a day that has a snapshot).
export function weeklyClose<Point extends { date: string }>(daily: Point[]): Point[] {
  const byWeek = new Map<string, Point>()
  for (const point of daily) byWeek.set(weekKey(point.date), point)
  return [...byWeek.values()].sort((left, right) => left.date.localeCompare(right.date))
}

// decimate shrinks a series to roughly `maxPoints` while keeping the shape
// honest. Each bucket keeps its lowest and highest `current` snapshot and its
// last snapshot; every invested-level change is kept too (see below); the very
// first and last points always survive. Kept points are real snapshots,
// never averaged or interpolated, so peaks and troughs are not shaved.
export function decimate(points: ChartPoint[], maxPoints: number): ChartPoint[] {
  if (points.length <= maxPoints || maxPoints < 6) return points
  const kept = new Set<number>([0, points.length - 1])
  // Every change of the invested level is kept with the snapshot before it, so
  // a deposit or withdrawal never vanishes or drifts, even a short-lived one.
  // The changes come out of the point budget; a series that changes its
  // invested level too often to afford that falls back to bucket edges only.
  const changeBudget = Math.floor(maxPoints / 3)
  const changeIndexes: number[] = []
  for (let index = 1; index < points.length; index++) {
    if (points[index].invested !== points[index - 1].invested) changeIndexes.push(index)
  }
  const reserved = changeIndexes.length * 2 <= changeBudget ? changeIndexes.length * 2 : 0
  if (reserved > 0) {
    for (const index of changeIndexes) { kept.add(index); kept.add(index - 1) }
  }
  const bucketCount = Math.max(1, Math.floor((maxPoints - reserved) / 3))
  const bucketSize = points.length / bucketCount
  for (let bucket = 0; bucket < bucketCount; bucket++) {
    const from = Math.floor(bucket * bucketSize)
    const to = Math.min(points.length, Math.floor((bucket + 1) * bucketSize))
    let lowIndex = -1
    let highIndex = -1
    for (let index = from; index < to; index++) {
      const value = points[index].current
      if (value === null) continue
      if (lowIndex < 0 || value < (points[lowIndex].current as number)) lowIndex = index
      if (highIndex < 0 || value > (points[highIndex].current as number)) highIndex = index
    }
    if (lowIndex >= 0) kept.add(lowIndex)
    if (highIndex >= 0) kept.add(highIndex)
    if (to > from) kept.add(to - 1)
  }
  return [...kept].sort((left, right) => left - right).map(index => points[index])
}

export interface RenderedSeries {
  points: ChartPoint[]
  resolution: 'daily' | 'weekly'
  decimated: boolean
}

// renderSeries turns the visible daily slice into what is drawn. Auto and
// Daily show daily snapshots; Auto thins to ~1.5 points per pixel, Daily only
// above ~4, both peak-preserving. Weekly is the weekly close.
export function renderSeries(visible: ChartPoint[], resolution: Resolution, widthPx: number): RenderedSeries {
  const width = Math.max(1, widthPx)
  if (resolution === 'week') {
    const weekly = weeklyClose(visible)
    const points = decimate(weekly, Math.round(width * AUTO_POINTS_PER_PIXEL))
    return { points, resolution: 'weekly', decimated: points.length < weekly.length }
  }
  const perPixel = resolution === 'auto' ? AUTO_POINTS_PER_PIXEL : DAILY_POINTS_PER_PIXEL
  const points = decimate(visible, Math.round(width * perPixel))
  return { points, resolution: 'daily', decimated: points.length < visible.length }
}

// ---- Axes ----

export type TickUnit = 'day' | 'week' | 'month' | 'quarter' | 'year'

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

function periodKey(iso: string, unit: TickUnit): string {
  switch (unit) {
    case 'day': return iso
    case 'week': return weekKey(iso)
    case 'month': return iso.slice(0, 7)
    case 'quarter': return `${iso.slice(0, 4)}-Q${Math.floor((Number(iso.slice(5, 7)) - 1) / 3)}`
    case 'year': return iso.slice(0, 4)
  }
}

const TICK_UNITS: TickUnit[] = ['day', 'week', 'month', 'quarter', 'year']

// buildTicks picks the finest calendar unit whose label count fits in
// `maxTicks`, then returns the first rendered date of each period, so labels
// land on real points and never repeat ("Jan 25" ×20).
export function buildTicks(dates: string[], maxTicks: number): { ticks: string[]; unit: TickUnit } {
  if (dates.length === 0) return { ticks: [], unit: 'day' }
  const limit = Math.max(2, maxTicks)
  for (const unit of TICK_UNITS) {
    const seen = new Set<string>()
    const ticks: string[] = []
    const indices: number[] = []
    dates.forEach((date, index) => {
      const key = periodKey(date, unit)
      if (!seen.has(key)) { seen.add(key); ticks.push(date); indices.push(index) }
    })
    dropCrowdedFirst(ticks, indices)
    if (ticks.length <= limit || unit === 'year') {
      return { ticks: unit === 'year' ? thin(ticks, limit) : ticks, unit }
    }
  }
  return { ticks: thin(dates, limit), unit: 'year' }
}

// dropCrowdedFirst removes the first tick when the range starts late in a
// period, so its label would sit on top of the next period's ("2016" over
// "2017" for a series starting 21 Dec).
function dropCrowdedFirst(ticks: string[], indices: number[]) {
  if (ticks.length < 3) return
  const averageGap = (indices[indices.length - 1] - indices[1]) / (indices.length - 2)
  if (indices[1] - indices[0] < averageGap * 0.4) { ticks.shift(); indices.shift() }
}

function thin(ticks: string[], limit: number): string[] {
  if (ticks.length <= limit) return ticks
  const step = Math.ceil(ticks.length / limit)
  return ticks.filter((_, index) => index % step === 0)
}

// tickLabel formats a tick horizontally and short: "12 Mar", "Mar 25", "2025".
export function tickLabel(iso: string, unit: TickUnit): string {
  const month = MONTHS[Number(iso.slice(5, 7)) - 1] ?? ''
  switch (unit) {
    case 'day':
    case 'week': return `${Number(iso.slice(8, 10))} ${month}`
    case 'month':
    case 'quarter': return `${month} ${iso.slice(2, 4)}`
    case 'year': return iso.slice(0, 4)
  }
}

// fmtAxisCurrency abbreviates an axis value with its currency: INR uses the
// Indian K / L (lakh) / Cr (crore) ladder, EUR the K / M ladder.
export function fmtAxisCurrency(value: number, symbol: string): string {
  const abs = Math.abs(value)
  const sign = value < 0 ? '-' : ''
  const scaled = (divisor: number, suffix: string) => {
    const quotient = abs / divisor
    const text = Number.isInteger(quotient) ? String(quotient) : quotient.toFixed(quotient < 100 ? 1 : 0).replace(/\.0$/, '')
    return `${sign}${symbol}${text}${suffix}`
  }
  if (symbol === '₹') {
    if (abs >= 1e7) return scaled(1e7, 'Cr')
    if (abs >= 1e5) return scaled(1e5, 'L')
    if (abs >= 1e3) return scaled(1e3, 'K')
  } else {
    if (abs >= 1e9) return scaled(1e9, 'B')
    if (abs >= 1e6) return scaled(1e6, 'M')
    if (abs >= 1e3) return scaled(1e3, 'K')
  }
  return `${sign}${symbol}${Math.round(abs)}`
}

// visibleDomain is the Y domain for the visible window only, over the series
// that are switched on.
export function visibleDomain(
  visible: ChartPoint[], show: { invested: boolean; current: boolean },
): [number, number] | undefined {
  const values: (number | null)[] = []
  for (const point of visible) {
    if (show.invested) values.push(point.invested)
    if (show.current) values.push(point.current)
  }
  const domain = niceDomain(values)
  // Padding must not push an all-positive series below zero.
  const nonNegative = values.every(value => value === null || value >= 0)
  return domain && nonNegative ? [Math.max(0, domain[0]), domain[1]] : domain
}

// ---- Summary ----

export interface GainSummary {
  invested: number | null
  current: number | null
  gain: number | null
  gainPct: number | null // gain / invested × 100; null when nothing was invested
  fromDate: string | null
  toDate: string | null
}

// gainOf is the unrealised gain of one snapshot: current − invested, and as a
// percentage of invested. It is not a time-weighted return.
export function gainOf(point: { invested: number | null; current: number | null }):
  { gain: number | null; gainPct: number | null } {
  if (point.invested === null || point.current === null) return { gain: null, gainPct: null }
  const gain = point.current - point.invested
  return { gain, gainPct: point.invested > 0 ? (gain / point.invested) * 100 : null }
}

// summarise reports the newest snapshot inside the window that carries values.
export function summarise(visible: ChartPoint[]): GainSummary {
  const fromDate = visible.length ? visible[0].date : null
  const toDate = visible.length ? visible[visible.length - 1].date : null
  for (let index = visible.length - 1; index >= 0; index--) {
    const point = visible[index]
    if (point.invested !== null && point.current !== null) {
      return { invested: point.invested, current: point.current, ...gainOf(point), fromDate, toDate }
    }
  }
  return { invested: null, current: null, gain: null, gainPct: null, fromDate, toDate }
}
