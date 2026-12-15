import { describe, expect, it, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

const mockApi = vi.hoisted(() => ({ getRecap: vi.fn() }))
vi.mock('../../lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('../../lib/api/client')>('../../lib/api/client')
  return { ...actual, api: mockApi }
})

import RecapPage from './RecapPage'

const inrRecap = {
  currency: 'INR', start_value: 1000000, end_value: 1420000,
  capital_deployed: 300000, trade_count: 12, new_holdings: 2,
  dividend_income: 15000, realized_pnl: 8000,
  best_performer: { script: 'TCS', symbol: 'TCS.NS', currency: 'INR', pct_change: 42.3 },
  worst_performer: { script: 'IDEA', symbol: 'IDEA.NS', currency: 'INR', pct_change: -18.5 },
  xirr: null,
}
const eurRecap = {
  currency: 'EUR', start_value: 5000, end_value: 6200,
  capital_deployed: 1200, trade_count: 0, new_holdings: 0,
  dividend_income: 180, realized_pnl: 0,
  best_performer: { script: 'VWCE', symbol: 'VWCE.AS', currency: 'EUR', pct_change: 24.0 },
  worst_performer: undefined, xirr: null,
}
const fixture = {
  year: 2025,
  currencies: ['INR', 'EUR'],
  by_currency: {
    combined: { ...inrRecap, currency: 'combined' },
    INR: inrRecap,
    EUR: eurRecap,
  },
}

function renderRecap() {
  return render(
    <MemoryRouter initialEntries={['/recap/2025']}>
      <Routes><Route path="/recap/:year" element={<RecapPage />} /></Routes>
    </MemoryRouter>
  )
}

beforeEach(() => vi.clearAllMocks())

describe('RecapPage', () => {
  it('renders loading state', () => {
    mockApi.getRecap.mockReturnValue(new Promise(() => {}))
    renderRecap()
    expect(screen.getByRole('status')).toBeInTheDocument()
  })

  it('renders Combined tab by default', async () => {
    mockApi.getRecap.mockResolvedValue(fixture)
    renderRecap()
    expect(await screen.findByRole('tab', { name: 'Combined', selected: true })).toBeInTheDocument()
    expect(screen.getByText('Your portfolio')).toBeInTheDocument()
  })

  it('renders INR and EUR tabs', async () => {
    mockApi.getRecap.mockResolvedValue(fixture)
    renderRecap()
    await screen.findByRole('tab', { name: 'Combined' })
    expect(screen.getByRole('tab', { name: 'INR' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'EUR' })).toBeInTheDocument()
  })

  it('switches to EUR cards on tab click', async () => {
    mockApi.getRecap.mockResolvedValue(fixture)
    renderRecap()
    const eurTab = await screen.findByRole('tab', { name: 'EUR' })
    fireEvent.click(eurTab)
    // EUR portfolio card shows +24.0% growth (not the INR combined value)
    expect(await screen.findByText('+24.0% since Jan 1')).toBeInTheDocument()
  })

  it('skips xirr card when xirr is null', async () => {
    mockApi.getRecap.mockResolvedValue(fixture)
    renderRecap()
    await screen.findByText('Your portfolio')
    expect(screen.queryByText('Your XIRR')).not.toBeInTheDocument()
  })
})
