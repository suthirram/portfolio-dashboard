import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Ui2PageIntro } from '../shell/Ui2PageIntro'
import { AddSymbolForm } from './AddSymbolForm'
import { WatchlistTable } from './WatchlistTable'
import { filterByTab, parseTab, tabCounts, type WatchlistTab } from './watchlistTabs'
import { useWatchlist } from './useWatchlist'
import './watchlist.css'

const TAB_LABELS: [WatchlistTab, string][] = [['all', 'All'], ['holdings', 'Holdings'], ['nil', 'Nil']]

// The Watchlist page (PRD-021): the caller's private list of watched symbols
// with live market figures. Tabs are client-side filters over the one list
// (at most 50 rows): All, Holdings (also held) and Nil (watched only).
export function Ui2WatchlistPage() {
  const [params, setParams] = useSearchParams()
  const tab = parseTab(params.get('tab'))
  const { items, limit, loading, error, add, remove, retry, retrying } = useWatchlist()
  const [busySymbol, setBusySymbol] = useState('')
  const [removeError, setRemoveError] = useState('')

  const counts = tabCounts(items)
  const rows = filterByTab(items, tab)

  const selectTab = (next: WatchlistTab) => {
    setParams(next === 'all' ? {} : { tab: next }, { replace: true })
  }

  const handleRemove = async (symbol: string) => {
    setBusySymbol(symbol)
    setRemoveError(await remove(symbol) ?? '')
    setBusySymbol('')
  }

  return (
    <div className="wl-page">
      <Ui2PageIntro
        title="Keep an eye on it."
        subtitle="Symbols you follow, with live prices, ranges and P/E. Held ones show your position too."
      />

      <section className="ui2-panel">
        <AddSymbolForm count={items.length} limit={limit} onAdd={add} />
      </section>

      <section className="ui2-panel wl-panel">
        <div className="wl-tabs" role="tablist" aria-label="Watchlist filter">
          {TAB_LABELS.map(([key, label]) => (
            <button
              key={key}
              type="button"
              role="tab"
              aria-selected={tab === key}
              className={tab === key ? 'ui2-btn ui2-btn-primary' : 'ui2-btn'}
              onClick={() => selectTab(key)}
            >
              {label} {counts[key]}
            </button>
          ))}
        </div>

        {error && (
          <div className="wl-retry">
            <p className="wl-msg wl-msg-error" role="alert">{error}</p>
            <button type="button" className="ui2-btn" disabled={retrying} onClick={retry}>
              {retrying ? 'Retrying…' : 'Retry'}
            </button>
          </div>
        )}
        {removeError && <p className="wl-msg wl-msg-error" role="alert">{removeError}</p>}
        {loading && <p className="ui2-note">Loading…</p>}
        {!loading && !error && items.length === 0 && (
          <p className="ui2-note">Nothing on your watchlist yet. Add a symbol above.</p>
        )}
        {!loading && items.length > 0 && rows.length === 0 && (
          <p className="ui2-note">{tab === 'holdings' ? 'None of your watched symbols are held.' : 'Every watched symbol is held.'}</p>
        )}
        {rows.length > 0 && <WatchlistTable items={rows} onRemove={handleRemove} busySymbol={busySymbol} />}
      </section>
    </div>
  )
}
