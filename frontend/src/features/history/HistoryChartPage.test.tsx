import { describe, expect, it, vi } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import type { HistoryRow } from '../../lib/api/client'

const mockApi = vi.hoisted(() => ({ listHistory: vi.fn() }))
vi.mock('../../lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('../../lib/api/client')>('../../lib/api/client')
  return { ...actual, api: mockApi }
})

import HistoryChartPage, { weekKey, fullSeries, goldFullSeries } from './HistoryChartPage'

const row = (date: string, inv: number, cur: number): HistoryRow => ({
  date,
  regions: { INR: { invested: inv, current: cur, source: 'cron' } },
  totals: { invested_total: inv, current_total: cur, pnl_pct: 0 },
})

const goldRow = (date: string, inv: number, cur: number): HistoryRow => ({
  ...row(date, 0, 0),
  gold: { invested: inv, current: cur, pnl_pct: 0, volatility_pct: 0 },
})

describe('weekKey', () => {
  it('maps any weekday to the Monday of its ISO week', () => {
    // 2024-01-01 is a Monday; the whole week collapses to it.
    expect(weekKey('2024-01-01')).toBe('2024-01-01') // Mon
    expect(weekKey('2024-01-03')).toBe('2024-01-01') // Wed
    expect(weekKey('2024-01-07')).toBe('2024-01-01') // Sun (ISO week end)
  })
  it('rolls Sunday back to the prior Monday, not forward', () => {
    // 2024-01-07 Sun → 2024-01-01 Mon; 2024-01-08 Mon starts a new bucket.
    expect(weekKey('2024-01-07')).toBe('2024-01-01')
    expect(weekKey('2024-01-08')).toBe('2024-01-08')
  })
  it('handles month/year boundaries', () => {
    // 2023-12-31 is a Sunday → Monday 2023-12-25.
    expect(weekKey('2023-12-31')).toBe('2023-12-25')
  })
})

describe('fullSeries', () => {
  it('sorts oldest-first and keeps the full ISO date (no MM-DD slicing)', () => {
    const series = fullSeries([row('2024-02-01', 1, 2), row('2024-01-01', 3, 4)], 'INR')
    expect(series.map(point => point.date)).toEqual(['2024-01-01', '2024-02-01'])
  })
  it('emits null (not 0) for a region absent on a row', () => {
    const series = fullSeries([row('2024-01-01', 5, 6)], 'EUR')
    expect(series[0]).toEqual({ date: '2024-01-01', invested: null, current: null })
  })
})

describe('goldFullSeries', () => {
  it('sorts oldest-first and keeps the full ISO date (no MM-DD slicing)', () => {
    const series = goldFullSeries([goldRow('2024-02-01', 1, 2), goldRow('2024-01-01', 3, 4)])
    expect(series.map(point => point.date)).toEqual(['2024-01-01', '2024-02-01'])
  })
  it('emits null (not 0) for a row without a gold overlay', () => {
    const series = goldFullSeries([row('2024-01-01', 5, 6)])
    expect(series[0]).toEqual({ date: '2024-01-01', invested: null, current: null })
  })
})

const renderAt = (region: string) =>
  render(
    <MemoryRouter initialEntries={[`/history/chart/${region}`]}>
      <Routes>
        <Route path="/history/chart/:region" element={<HistoryChartPage />} />
      </Routes>
    </MemoryRouter>,
  )

describe('HistoryChartPage', () => {
  it('loads the full 2000→today range and renders the region header', async () => {
    mockApi.listHistory.mockResolvedValueOnce({
      currency: 'INR',
      rows: [row('2024-01-01', 100, 110), row('2024-01-08', 200, 250)],
    })
    renderAt('INR')
    await waitFor(() => expect(screen.getByRole('heading', { level: 1 }))
      .toHaveTextContent('India (INR) — Invested vs Current'))
    // Requested from the year-2000 floor, not a single month.
    expect(mockApi.listHistory).toHaveBeenCalledWith('2000-01-01', expect.any(String))
  })

  it('shows the range summary with unrealised gain on invested', async () => {
    mockApi.listHistory.mockResolvedValueOnce({
      currency: 'INR',
      rows: [row('2024-01-01', 100000, 110000), row('2024-01-08', 200000, 250000)],
    })
    renderAt('INR')
    await waitFor(() => expect(screen.getByLabelText('Selected range summary')).toBeInTheDocument())
    const region = screen.getByLabelText('Selected range summary')
    expect(region).toHaveTextContent('₹2,50,000.00')
    expect(region).toHaveTextContent('+₹50,000.00')
    expect(region).toHaveTextContent('+25.00% on invested')
    expect(region).toHaveTextContent('01-01-2024 → 08-01-2024')
  })

  it('defaults to ALL and narrows the summary range with a preset', async () => {
    const rows = Array.from({ length: 120 }, (_, index) => {
      const date = new Date(Date.UTC(2024, 0, 1 + index)).toISOString().slice(0, 10)
      return row(date, 1000, 1000 + index)
    })
    mockApi.listHistory.mockResolvedValueOnce({ currency: 'INR', rows })
    renderAt('INR')
    await waitFor(() => expect(screen.getByRole('button', { name: 'ALL' })).toHaveAttribute('aria-pressed', 'true'))
    expect(screen.getByText(/120 snapshots/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '1M' }))
    expect(screen.getByRole('button', { name: '1M' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByLabelText('Selected range summary')).toHaveTextContent('→ 29-04-2024')
    expect(screen.getByText(/\d+ snapshots/)).not.toHaveTextContent('120')
    fireEvent.click(screen.getByRole('button', { name: 'Reset zoom' }))
    expect(screen.getByRole('button', { name: 'ALL' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('zoom buttons narrow the window and Reset zoom restores it', async () => {
    const rows = Array.from({ length: 200 }, (_, index) => {
      const date = new Date(Date.UTC(2024, 0, 1 + index)).toISOString().slice(0, 10)
      return row(date, 1000, 1000 + index)
    })
    mockApi.listHistory.mockResolvedValueOnce({ currency: 'INR', rows })
    renderAt('INR')
    await screen.findByLabelText('Selected range summary')
    const reset = screen.getByRole('button', { name: 'Reset zoom' })
    expect(reset).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Zoom in' }))
    expect(screen.getByText(/of 200 snapshots|1\d\d snapshots/)).toBeInTheDocument()
    expect(reset).toBeEnabled()
    fireEvent.click(reset)
    expect(screen.getByText(/200 snapshots/)).toBeInTheDocument()
  })

  it('switches resolution to weekly close', async () => {
    // Two rows in the same ISO week collapse to one weekly point.
    mockApi.listHistory.mockResolvedValueOnce({
      currency: 'INR',
      rows: [row('2024-01-01', 100, 110), row('2024-01-03', 100, 130)],
    })
    renderAt('INR')
    await waitFor(() => expect(screen.getByText(/2 snapshots · daily/)).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Weekly' }))
    expect(screen.getByText(/1 of 2 snapshots · weekly close/)).toBeInTheDocument()
  })

  it('legend toggles a series off and on', async () => {
    mockApi.listHistory.mockResolvedValueOnce({
      currency: 'INR', rows: [row('2024-01-01', 100, 110), row('2024-01-03', 100, 130)],
    })
    renderAt('INR')
    const invested = await screen.findByRole('button', { name: /Invested \(INR\)/ })
    expect(invested).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(invested)
    expect(invested).toHaveAttribute('aria-pressed', 'false')
    fireEvent.click(invested)
    expect(invested).toHaveAttribute('aria-pressed', 'true')
  })

  it('shows no horizontal scroller and stays responsive on a 10,000-snapshot history', async () => {
    const rows = Array.from({ length: 10_000 }, (_, index) => {
      const date = new Date(Date.UTC(1999, 0, 1) + index * 86_400_000).toISOString().slice(0, 10)
      return row(date, 100_000 + index, 120_000 + index * 2 + (index % 50) * 100)
    })
    mockApi.listHistory.mockResolvedValueOnce({ currency: 'INR', rows })
    const started = performance.now()
    const { container } = renderAt('INR')
    await screen.findByLabelText('Selected range summary')
    expect(performance.now() - started).toBeLessThan(3000)
    expect(screen.getByText(/of 10,000 snapshots/)).toBeInTheDocument() // thinned, peaks kept
    expect(container.querySelector('[style*="overflow-x"]')).toBeNull()
    expect(screen.getByLabelText('Range navigator')).toBeInTheDocument()
  })

  it('falls back to INR for an unknown region param', async () => {
    mockApi.listHistory.mockResolvedValueOnce({ currency: 'INR', rows: [row('2024-01-01', 1, 2)] })
    renderAt('ZZZ')
    await waitFor(() => expect(screen.getByRole('heading', { level: 1 }))
      .toHaveTextContent('India (INR)'))
  })

  it('renders the gold full-history chart at the /gold route, INR-denominated', async () => {
    mockApi.listHistory.mockResolvedValueOnce({
      currency: 'INR',
      rows: [goldRow('2024-01-01', 7200, 14400)],
    })
    renderAt('gold')
    await waitFor(() => expect(screen.getByRole('heading', { level: 1 }))
      .toHaveTextContent('Gold — Invested vs Current'))
    // Requested from the year-2000 floor like every other region.
    expect(mockApi.listHistory).toHaveBeenCalledWith('2000-01-01', expect.any(String))
  })
})
