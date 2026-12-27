import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useAuthOptional } from '../auth/AuthContext'
import { useTheme } from '../../lib/useTheme'
import ThemePicker from '../../components/ThemePicker'
import { ArrowLeftIcon } from '../../components/Icon'
import { useWatchlist } from '../../ui2/watchlist/useWatchlist'
import { filterByTab, parseTab, tabCounts, type WatchlistTab } from '../../ui2/watchlist/watchlistTabs'
import { AddSymbolGlassForm } from './AddSymbolGlassForm'
import { WatchlistGlassTable } from './WatchlistGlassTable'

const TAB_LABELS: [WatchlistTab, string][] = [['all', 'All'], ['holdings', 'Holdings'], ['nil', 'Nil']]

const PANEL = {
  background: 'var(--bg-secondary)', border: '1px solid var(--border)',
  borderRadius: 'var(--radius)', padding: '13px 14px',
} as const

// The glass Watchlist page: the same list, tabs and add form as the UI_2.0
// page (shared hooks), in the glass chrome. Tabs are client-side filters over
// the one list (at most 50 rows).
export default function WatchlistGlassPage() {
  const auth = useAuthOptional()
  const { theme, set: setTheme } = useTheme({ premium: auth?.user ? auth.user.premium : undefined })
  const [params, setParams] = useSearchParams()
  const tab = parseTab(params.get('tab'))
  const { items, limit, loading, error, add, remove } = useWatchlist()
  const [busySymbol, setBusySymbol] = useState('')
  const [removeError, setRemoveError] = useState('')

  const counts = tabCounts(items)
  const rows = filterByTab(items, tab)

  const handleRemove = async (symbol: string) => {
    setBusySymbol(symbol)
    setRemoveError(await remove(symbol) ?? '')
    setBusySymbol('')
  }

  return (
    <div className="page-art page-art-history" style={{ minHeight: '100dvh' }}>
      <header className="nav-glass page-nav">
        <div style={{ display: 'flex', alignItems: 'center', gap: 14 }}>
          <Link to="/" className="btn-icon" aria-label="Back to dashboard" title="Back to dashboard">
            <ArrowLeftIcon size={14} />
          </Link>
          <h1 style={{ fontSize: 17, fontWeight: 700, margin: 0 }}>Watchlist</h1>
        </div>
        <ThemePicker variant="inline" theme={theme} premium={auth?.user?.premium} onSelect={setTheme} />
      </header>

      <main className="page-main" style={{ width: '100%', maxWidth: 1600, margin: '0 auto', display: 'flex', flexDirection: 'column', gap: 16 }}>
        <p style={{ fontSize: 11, color: 'var(--text-muted)', margin: 0 }}>
          Symbols you follow, with live prices, ranges and P/E. Held ones show your position too.
        </p>

        <section style={PANEL}>
          <AddSymbolGlassForm count={items.length} limit={limit} onAdd={add} />
        </section>

        <section style={PANEL}>
          <div role="tablist" aria-label="Watchlist filter" style={{ display: 'flex', gap: 8, marginBottom: 12, flexWrap: 'wrap' }}>
            {TAB_LABELS.map(([key, label]) => (
              <button
                key={key}
                type="button"
                role="tab"
                aria-selected={tab === key}
                className={tab === key ? 'btn btn-sm btn-primary' : 'btn btn-sm'}
                onClick={() => setParams(key === 'all' ? {} : { tab: key }, { replace: true })}
              >
                {label} {counts[key]}
              </button>
            ))}
          </div>

          {error && <p role="alert" style={{ color: 'var(--red)', fontSize: 12 }}>{error}</p>}
          {removeError && <p role="alert" style={{ color: 'var(--red)', fontSize: 12 }}>{removeError}</p>}
          {loading && <p style={{ color: 'var(--text-muted)', fontSize: 12 }}>Loading…</p>}
          {!loading && !error && items.length === 0 && (
            <p style={{ color: 'var(--text-muted)', fontSize: 12 }}>Nothing on your watchlist yet. Add a symbol above.</p>
          )}
          {!loading && items.length > 0 && rows.length === 0 && (
            <p style={{ color: 'var(--text-muted)', fontSize: 12 }}>
              {tab === 'holdings' ? 'None of your watched symbols are held.' : 'Every watched symbol is held.'}
            </p>
          )}
          {rows.length > 0 && <WatchlistGlassTable items={rows} onRemove={handleRemove} busySymbol={busySymbol} />}
        </section>
      </main>
    </div>
  )
}
