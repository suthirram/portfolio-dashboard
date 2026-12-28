import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import type { WatchlistItem } from '../../types'
import { Ui2WatchlistPage } from './Ui2WatchlistPage'
import { REFRESH_MS } from './useWatchlist'
import { expectRangeMeters, expectWatchlistColumns, rangeRows } from './watchlistTableExpectations'

const api = vi.hoisted(() => ({
  getWatchlist: vi.fn(),
  addWatchlistSymbol: vi.fn(),
  removeWatchlistSymbol: vi.fn(),
  getWatchlistHistory: vi.fn(),
  getMarketPrice: vi.fn(),
}))

vi.mock('../../lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('../../lib/api/client')>('../../lib/api/client')
  return { ...actual, api }
})

import { ApiError } from '../../lib/api/client'

const held: WatchlistItem = {
  symbol: 'TCS.NS', name: 'Tata Consultancy', held: true, currency: 'INR', price: 3200,
  day_change_pct: 1.2, day_low: 3150, day_high: 3250, fifty_two_week_low: 2800, fifty_two_week_high: 3500,
  pe: 28.4, change_since_added_pct: 4, quantity: 10, avg_cost_price: 2900, holding_currency: 'INR',
  unrealised_pnl_pct: 10.3,
}
// A USD listing held in a EUR holding: price in USD, average cost in EUR.
const crossCurrency: WatchlistItem = {
  symbol: 'AAPL', name: 'Apple', held: true, currency: 'USD', price: 190, quantity: 2.5,
  avg_cost_price: 150, holding_currency: 'EUR', unrealised_pnl_pct: -2.5, change_since_added_pct: -2.5,
}
const watchedOnly: WatchlistItem = {
  symbol: 'INFY.NS', name: 'Infosys', held: false, currency: 'INR', price: 1500, pe: 24,
}

const list = (items: WatchlistItem[], limit = 50) => ({ items, limit })

// Most cases need held and watched-only rows together, so they open on All;
// the default (Nil) tab has its own test.
function renderPage(initial = '/watchlist?tab=all') {
  return render(<MemoryRouter initialEntries={[initial]}><Ui2WatchlistPage /></MemoryRouter>)
}

beforeEach(() => {
  vi.resetAllMocks()
  api.getWatchlistHistory.mockResolvedValue({ symbol: '', points: [] })
})

describe('Ui2WatchlistPage', () => {
  it('shows tab counts and filters rows by tab', async () => {
    api.getWatchlist.mockResolvedValue(list([held, watchedOnly, { ...watchedOnly, symbol: 'MSFT', name: 'Microsoft' }]))
    renderPage()
    expect(await screen.findByRole('tab', { name: 'All 3' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Holdings 1' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Nil 2' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('tab', { name: 'Holdings 1' }))
    const rows = within(screen.getByRole('table', { name: 'Watchlist' })).getAllByRole('row')
    expect(rows).toHaveLength(2) // header + the one held row
    expect(screen.queryByText('Infosys')).not.toBeInTheDocument()
  })

  it('opens on Nil without the Position column; Holdings brings it back', async () => {
    api.getWatchlist.mockResolvedValue(list([held, watchedOnly]))
    renderPage('/watchlist')
    const tabs = await screen.findAllByRole('tab')
    expect(tabs.map(tab => tab.textContent)).toEqual(['Nil 1', 'Holdings 1', 'All 2'])
    expect(screen.getByRole('tab', { name: 'Nil 1' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByText('Infosys')).toBeInTheDocument()
    expect(screen.queryByText('Tata Consultancy')).not.toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: 'Position' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('tab', { name: 'Holdings 1' }))
    expect(screen.getByRole('columnheader', { name: 'Position' })).toBeInTheDocument()
  })

  it('a held row shows its position in one column; a watched-only row one dash', async () => {
    api.getWatchlist.mockResolvedValue(list([held, watchedOnly]))
    renderPage()
    const heldRow = (await screen.findByText('Tata Consultancy')).closest('tr') as HTMLElement
    const headers = screen.getAllByRole('columnheader').map(header => header.textContent)
    expect(headers).not.toContain('Qty')
    expect(headers).not.toContain('Avg cost')
    expect(headers).not.toContain('P&L')
    const position = within(heldRow).getByText('10 @ ₹2,900.00').closest('td') as HTMLElement
    expect(within(position).getByText('INR (holding)')).toBeInTheDocument()
    expect(within(position).getByText('+10.3%')).toBeInTheDocument()
    expect(within(heldRow).getByText('28.4')).toBeInTheDocument()

    const nilRow = screen.getByText('Infosys').closest('tr') as HTMLElement
    expect(within(nilRow).queryByText(/@/)).not.toBeInTheDocument()
    expect(within(nilRow).queryByText(/holding\)/)).not.toBeInTheDocument()
  })

  it('labels a USD listing and its EUR holding separately', async () => {
    api.getWatchlist.mockResolvedValue(list([crossCurrency]))
    renderPage()
    const row = (await screen.findByText('Apple')).closest('tr') as HTMLElement
    expect(within(row).getByText('USD (listing)')).toBeInTheDocument()
    expect(within(row).getByText('EUR (holding)')).toBeInTheDocument()
  })

  it('ends with Since added and marks each row on its 52-week range', async () => {
    api.getWatchlist.mockResolvedValue(list(rangeRows))
    renderPage()
    const table = await screen.findByRole('table', { name: 'Watchlist' })
    expectWatchlistColumns(table)
    expectRangeMeters(table)
  })

  it('renders change since added signed, and a dash when there is none', async () => {
    api.getWatchlist.mockResolvedValue(list([held, crossCurrency, watchedOnly]))
    renderPage()
    expect(await screen.findAllByText('+4.0%')).not.toHaveLength(0)
    expect(screen.getAllByText('−2.5%').length).toBeGreaterThan(0)
    const nilRow = screen.getByText('Infosys').closest('tr') as HTMLElement
    expect(within(nilRow).queryByText(/%/)).not.toBeInTheDocument()
  })

  it('draws the sparkline from stored history; a failing history shows a dash and the row stays', async () => {
    api.getWatchlist.mockResolvedValue(list([held, watchedOnly]))
    api.getWatchlistHistory.mockImplementation(async (symbol: string) => {
      if (symbol === 'INFY.NS') throw new ApiError(500, 'boom')
      return { symbol, points: [
        { date: '2026-12-01', close: 3000, high: 3010, low: 2990 },
        { date: '2026-12-02', close: 3100, high: 3110, low: 3090 },
      ] }
    })
    renderPage()
    expect(await screen.findByRole('img', { name: 'TCS.NS price history' })).toBeInTheDocument()
    const failedRow = screen.getByText('Infosys').closest('tr') as HTMLElement
    await waitFor(() => expect(within(failedRow).getByLabelText('No history')).toBeInTheDocument())
    expect(within(failedRow).getByText('₹1,500.00')).toBeInTheDocument()
  })

  it('shows the server message when the symbol is already watched', async () => {
    api.getWatchlist.mockResolvedValue(list([held]))
    api.addWatchlistSymbol.mockRejectedValue(new ApiError(409, 'Already on your watchlist.'))
    renderPage()
    await screen.findByText('Tata Consultancy')
    await userEvent.type(screen.getByLabelText('Yahoo symbol'), 'TCS.NS')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(await screen.findByText('Already on your watchlist.')).toBeInTheDocument()
  })

  it('Test shows the quote, then Add posts the symbol and reloads the list', async () => {
    api.getWatchlist.mockResolvedValueOnce(list([])).mockResolvedValue(list([watchedOnly]))
    api.getMarketPrice.mockResolvedValue({ symbol: 'INFY.NS', price: 1500, currency: 'INR' })
    api.addWatchlistSymbol.mockResolvedValue(watchedOnly)
    renderPage()
    await screen.findByText(/Nothing on your watchlist yet/)
    await userEvent.type(screen.getByLabelText('Yahoo symbol'), 'INFY.NS')
    await userEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText(/Quote found: ₹1,500.00/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(api.addWatchlistSymbol).toHaveBeenCalledWith('INFY.NS')
    expect(await screen.findByText('Infosys')).toBeInTheDocument()
  })

  it('Remove issues a DELETE for that symbol and reloads', async () => {
    api.getWatchlist.mockResolvedValueOnce(list([held, watchedOnly])).mockResolvedValue(list([held]))
    api.removeWatchlistSymbol.mockResolvedValue({})
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'Remove INFY.NS' }))
    expect(api.removeWatchlistSymbol).toHaveBeenCalledWith('INFY.NS')
    await waitFor(() => expect(screen.queryByText('Infosys')).not.toBeInTheDocument())
  })

  it('at 50 symbols the counter reads 50 / 50, Add is disabled with the hint, and a remove re-enables it', async () => {
    const full = Array.from({ length: 50 }, (_, index) => ({ ...watchedOnly, symbol: `S${index}.NS`, name: `Company ${index}` }))
    api.getWatchlist.mockResolvedValueOnce(list(full)).mockResolvedValue(list(full.slice(1)))
    api.removeWatchlistSymbol.mockResolvedValue({})
    renderPage()
    expect(await screen.findByText('50 / 50')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add' })).toBeDisabled()
    expect(screen.getByText('Watchlist is full (50). Remove a symbol to add another.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Remove S0.NS' }))
    expect(await screen.findByText('49 / 50')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Yahoo symbol'), 'AAPL')
    expect(screen.getByRole('button', { name: 'Add' })).toBeEnabled()
  })

  it('a stale page that still submits at the cap shows the server 400 text', async () => {
    api.getWatchlist.mockResolvedValue(list([held]))
    api.addWatchlistSymbol.mockRejectedValue(new ApiError(400, 'Watchlist is full (50). Remove a symbol to add another.'))
    renderPage()
    await screen.findByText('Tata Consultancy')
    await userEvent.type(screen.getByLabelText('Yahoo symbol'), 'AAPL')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Watchlist is full (50). Remove a symbol to add another.')
  })

  describe('while the page stays open', () => {
    afterEach(() => { vi.useRealTimers() })

    it('reloads the list every five minutes so quotes do not freeze', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      api.getWatchlist
        .mockResolvedValueOnce(list([{ ...held, price: 3200 }]))
        .mockResolvedValue(list([{ ...held, price: 3300 }]))
      renderPage()
      expect(await screen.findByText('₹3,200.00')).toBeInTheDocument()
      await act(async () => { await vi.advanceTimersByTimeAsync(REFRESH_MS) })
      expect(await screen.findByText('₹3,300.00')).toBeInTheDocument()
      expect(api.getWatchlist).toHaveBeenCalledTimes(2)
    })

    it('keeps the rows on screen when a background reload fails', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      api.getWatchlist.mockResolvedValueOnce(list([held])).mockRejectedValue(new ApiError(500, 'boom'))
      renderPage()
      await screen.findByText('Tata Consultancy')
      await act(async () => { await vi.advanceTimersByTimeAsync(REFRESH_MS) })
      expect(api.getWatchlist).toHaveBeenCalledTimes(2)
      expect(screen.getByText('Tata Consultancy')).toBeInTheDocument()
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    })

    it('stops reloading once the page is left', async () => {
      vi.useFakeTimers({ shouldAdvanceTime: true })
      api.getWatchlist.mockResolvedValue(list([held]))
      const view = renderPage()
      await screen.findByText('Tata Consultancy')
      view.unmount()
      await act(async () => { await vi.advanceTimersByTimeAsync(REFRESH_MS * 2) })
      expect(api.getWatchlist).toHaveBeenCalledTimes(1)
    })
  })
})
