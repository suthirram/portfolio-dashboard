import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { GlassPageHeader } from '../../components/shell/GlassPageHeader'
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
  const [params, setParams] = useSearchParams()
  const tab = parseTab(params.get('tab'))
  const { items, limit, loading, error, add, remove, retry, retrying } = useWatchlist()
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
      <GlassPageHeader title="Watchlist"
        description="Symbols you follow, with live prices, ranges and P/E. Held ones show your position too." />

      <main className="page-main" style={{ width: '100%', display: 'flex', flexDirection: 'column', gap: 16 }}>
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

          {error && (
            <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <p role="alert" style={{ color: 'var(--red)', fontSize: 12, margin: 0 }}>{error}</p>
              <button type="button" className="btn btn-sm" disabled={retrying} onClick={retry}>
                {retrying ? 'Retrying…' : 'Retry'}
              </button>
            </div>
          )}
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
