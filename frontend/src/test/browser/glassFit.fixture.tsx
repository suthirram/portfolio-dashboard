// Browser fixture for glassFit.browser.test.ts: the glass Overview summary
// cards and the glass Watchlist table at the widths they get in a 1280px
// window (content column 988px; the watchlist card's inner width 958px), with
// realistic six-digit rupee amounts and the demo watchlist. ?view= picks one.
import ReactDOM from 'react-dom/client'
import '../../index.css'
import SummaryCards from '../../components/SummaryCards'
import { WatchlistGlassTable } from '../../features/watchlist/WatchlistGlassTable'
import type { Summary, WatchlistItem } from '../../types'

document.documentElement.dataset.ui = 'v2'
document.documentElement.dataset.theme = 'light'

const summary = {
  total_cost: 238669.7, total_current_value: 439489.89, total_unrealized: 200820.19, total_realized: 1200,
  total_cost_eur: 2400.71, total_current_value_eur: 4420.69, total_unrealized_eur: 2019.99, total_realized_eur: 12.07,
  eur_rate: 0.01005869, previous_close_date: '2026-12-24',
  // Two currencies held: the change card shows, so five cards share the row.
  per_currency: [
    { currency: 'INR', current: 60176.18, previous_close: 60176.18, change_value: 0, change_pct: 0 },
    { currency: 'EUR', current: 3815.4, previous_close: 3815.4, change_value: 0, change_pct: 0 },
  ],
} as Summary

const watched = (symbol: string, name: string, currency: string, price: number, held?: Partial<WatchlistItem>): WatchlistItem => ({
  symbol, name, currency, price, previous_close: price * 1.01, day_change_pct: -1.0,
  day_high: price * 1.01, day_low: price * 0.99, fifty_two_week_high: price * 1.35, fifty_two_week_low: price * 0.8,
  pe: 17.35, pb: 44.82, added_price: price, added_currency: currency, change_since_added_pct: 0, held: false, ...held,
})

const items: WatchlistItem[] = [
  watched('TCS.NS', 'Tata Consultancy Services Limited', 'INR', 2474.9,
    { held: true, quantity: 15, avg_cost_price: 2066.67, holding_currency: 'INR', unrealised_pnl_pct: 19.75 }),
  watched('INFY.NS', 'Infosys Limited', 'INR', 1083.5,
    { held: true, quantity: 20, avg_cost_price: 1400, holding_currency: 'INR', unrealised_pnl_pct: -22.61 }),
  watched('AAPL', 'Apple Inc.', 'USD', 345.67, { held: true, quantity: 4, avg_cost_price: 180, holding_currency: 'INR' }),
  watched('MSFT', 'Microsoft Corporation', 'USD', 466.63),
]

const views = {
  summary: <div style={{ width: 988 }}><SummaryCards summary={summary} loading={false} /></div>,
  watchlist: <div data-testid="watchlist" style={{ width: 958 }}><WatchlistGlassTable items={items} showPosition onRemove={() => {}} busySymbol="" /></div>,
}
const chosen = new URLSearchParams(window.location.search).get('view') as keyof typeof views

ReactDOM.createRoot(document.getElementById('root')!).render(views[chosen])
