import { lazy, Suspense, useEffect, useState, useMemo, useRef, useCallback } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { Ui2PageIntro } from '../../ui2/shell/Ui2PageIntro'
import { Ui2ActAsBanner } from '../../ui2/shell/Ui2ActAsBanner'
import SummaryCards from '../../components/SummaryCards'
import { PortfolioHero } from '../../components/PortfolioHero'
import { useUiMode, useUiRevamp } from '../../lib/uiMode'
import { GOLD_LABEL, Ui2SummaryCards, type AssetLine } from '../../ui2/overview/Ui2SummaryCards'
import { nativeView } from '../holdings/currencyTotals'
import { Ui2HoldingDetailsDialog } from '../../ui2/overview/Ui2HoldingDetailsDialog'
import { xirrNote } from '../holdings/stockXirr'
import { Ui2Holdings } from '../../ui2/overview/Ui2Holdings'
import { Ui2Allocation } from '../../ui2/overview/Ui2Allocation'
import { notify } from '../../lib/toast'
import { type GoldMetrics } from '../../lib/api/client'
import HoldingsByCurrency, { type HoldingsLayout } from '../holdings/HoldingsByCurrency'
import type { HoldingView } from '../holdings/holdingViews'
import AddEditModal from '../holdings/AddEditModal'
import TransactionsModal from '../holdings/TransactionsModal'
import OpeningDateModal from '../holdings/OpeningDateModal'
import { useHoldings } from '../holdings/useHoldings'
import { useAuth } from '../auth/AuthContext'
import { loadPage } from '../../lib/lazyPage'
import { api, type Region } from '../../lib/api/client'
import { useTheme } from '../../lib/useTheme'
import ThemePicker from '../../components/ThemePicker'
import { useLightDismiss } from '../../lib/useLightDismiss'
import type { Holding, HoldingWithPrice } from '../../types'
import ClassificationReview from '../holdings/ClassificationReview'
import { classificationBucket, type SectorSelection } from '../holdings/classification'
import { sectorColorsByCurrency } from '../holdings/sectorColors'
import { canonicalCurrency } from '../../lib/currency'
import { computeGroupDayChange } from '../holdings/dashboardPriceMovement'
import { groupByCurrency, type CurrencyCode } from '../holdings/groupByCurrency'
import {
  ChartLineIcon, CoinsIcon, ListIcon, ShieldIcon, PinIcon, RefreshIcon, PlusIcon,
  UserCheckIcon, UserIcon, SettingsIcon, LogOutIcon, ArrowLeftIcon,
} from '../../components/Icon'

// The chart tab's contents, and the chart library with them, load when the tab
// is opened: the table is what most visits need.
const OverallPerformance = lazy(() => loadPage(() => import('../../ui2/overview/OverallPerformance')))
const Charts = lazy(() => loadPage(() => import('../../components/Charts')))

// dividendIncome sums ledger-derived dividends per native currency for the
// income card (PRD-005 §9). It buckets holdings like the backend's CurrencyOf
// (blank → INR), so a legacy USD holding lands in neither line instead of
// being added into the INR one, which keeps the card in step with the tabs.
export function dividendIncome(holdings: HoldingWithPrice[]): { inr: number; eur: number } {
  const income = { inr: 0, eur: 0 }
  for (const holding of holdings) {
    const currency = canonicalCurrency(holding.currency)
    if (currency === 'INR') income.inr += holding.total_dividends ?? 0
    else if (currency === 'EUR') income.eur += holding.total_dividends ?? 0
  }
  return income
}

// goldAssetLine is physical gold as a UI_2.0 summary line. A read that is
// still loading or failed (null), and gold that is held but has no price,
// leave the amounts unknown. An account with no gold at all (zero grams) has
// nothing to value, so it contributes zero instead of withholding the totals.
function goldAssetLine(metrics: GoldMetrics | null): AssetLine {
  const line = { label: GOLD_LABEL, currency: 'INR' as const, income: 0, realised: 0 }
  if (!metrics) return { ...line, invested: null, current: null, unrealised: null }
  const current = metrics.grams === 0 ? (metrics.current ?? 0) : metrics.current
  return { ...line, invested: metrics.invested, current,
    unrealised: current == null ? null : current - metrics.invested }
}

type ModalState = 'add' | HoldingWithPrice | null
type Tab = 'table' | 'charts'

interface Props {
  /** When set, this dashboard is showing the portfolio of another user
   * (admin act-as flow). All CRUD targets that user's holdings. */
  actAsUserId?: string
  /** Friendly label shown in the act-as banner ("alice's portfolio"). */
  actAsLabel?: string
}

export default function DashboardPage({ actAsUserId, actAsLabel }: Props) {
  const { user, logout } = useAuth()
  const { theme, set: setTheme } = useTheme({ premium: user ? user.premium : undefined })
  const {
    holdings,
    enriched,
    summary,
    xirr,
    loadingHoldings,
    loadingPrices,
    lastRefresh,
    refresh,
    fetchPrices,
    remove,
  } = useHoldings(actAsUserId)

  const [modal, setModal] = useState<ModalState>(null)
  const [txnModal, setTxnModal] = useState<HoldingWithPrice | null>(null)
  const [reviewQueue, setReviewQueue] = useState<Holding[] | null>(null)
  const advanceReviewQueue = () => setReviewQueue(queue => queue && queue.length > 1 ? queue.slice(1) : null)
  const reviewReturnFocus = useRef<HTMLElement | null>(null)
  const [goldMetrics, setGoldMetrics] = useState<GoldMetrics | null>(null)
  const [tab, setTab] = useState<Tab>('table')
  const [positionView, setPositionView] = useState<HoldingView>('active')
  const [holdingsLayout, setHoldingsLayout] = useState<HoldingsLayout>('holding')
  const [sectorTarget, setSectorTarget] = useState<SectorSelection | null>(null)
  const clearSectorTarget = useCallback(() => setSectorTarget(null), [])
  const [filter, setFilter] = useState('')
  const [menuOpen, setMenuOpen] = useState(false)
  // Escape and a press outside close the user menu, so keyboard and touch
  // users are not left with it open (mouse users also close it on leave).
  const userMenuRoot = useRef<HTMLDivElement>(null)
  useLightDismiss(userMenuRoot, menuOpen, () => setMenuOpen(false))
  const [regionLabel, setRegionLabel] = useState<string>('')
  const [openingPromptSkipped, setOpeningPromptSkipped] = useState(false)
  const revamp = useUiRevamp()
  const ui2 = useUiMode() === 'ui2'
  const location = useLocation()
  const navigate = useNavigate()
  // In the glass shell (PD-054) the brand, page links and user menu live in
  // the sidebar, so the header's copies are hidden there. In act-as the page
  // links stay: they point at the target user's pages, the sidebar's don't.
  // UI_2.0 act-as moves between the target's pages through the shell's nav
  // and the act-as banner, so these header shortcuts stay hidden there.
  const shellDup = actAsUserId && !ui2 ? '' : ' shell-dup'

  // The shell's "Add holding" (sidebar button, command palette) lands here
  // with state.openAdd; open the modal once and clear the state so a reload
  // or back navigation doesn't reopen it.
  const openAdd = Boolean((location.state as { openAdd?: boolean } | null)?.openAdd)
  useEffect(() => {
    if (!openAdd || actAsUserId) return
    setModal('add')
    navigate(location.pathname, { replace: true, state: null })
  }, [openAdd, actAsUserId, navigate, location.pathname])

  // Holdings with an opening balance but no opening date set yet. Only prompt on
  // the caller's own dashboard (the admin act-as holdings endpoint isn't
  // enriched with opening status).
  const needsOpeningDate = actAsUserId ? [] : holdings.filter(holding => holding.has_opening && !holding.opening_date)
  const showOpeningPrompt = needsOpeningDate.length > 0 && !openingPromptSkipped && !loadingHoldings
  const needsReview = holdings.filter(holding => classificationBucket(holding).key === 'needs_review')
  const previousOwner = useRef(actAsUserId)
  useEffect(() => {
    if (previousOwner.current !== actAsUserId) {
      setReviewQueue(null); setModal(null); setSectorTarget(null)
      setPositionView('active'); setHoldingsLayout('holding'); setSelection(null); setTab('table')
    }
    previousOwner.current = actAsUserId
  }, [actAsUserId])

  useEffect(() => {
    if (!user?.gold_enabled || actAsUserId) return
    void api.getGoldMetrics().then(setGoldMetrics).catch(() => null)
  }, [user?.gold_enabled, actAsUserId])

  // Look up the friendly region label for the badge.
  useEffect(() => {
    if (!user?.region) { setRegionLabel(''); return }
    void api.getRegions().then((regions: Region[]) => {
      setRegionLabel(regions.find(region => region.id === user.region)?.label ?? user.region)
    }).catch(() => setRegionLabel(user.region))
  }, [user?.region])

  // Keep the open transactions modal's position footer in sync with the
  // recomputed holding after a ledger write (matched by id).
  useEffect(() => {
    if (!txnModal) return
    const fresh = enriched.find(holding => holding.id === txnModal.id)
    if (fresh && fresh !== txnModal) setTxnModal(fresh)
  }, [enriched, txnModal])

  const handleSaved = async () => {
    setModal(null)
    await refresh()
  }
  const handleDelete = async (id: string) => {
    if (!confirm('Delete this holding?')) return
    try { await remove(id); return true }
    catch (e) { notify('Delete failed: ' + (e instanceof Error ? e.message : String(e))) }
  }

  // Display enriched if available, else fall back to plain holdings
  const displayHoldings: HoldingWithPrice[] = enriched.length > 0 ? enriched : holdings.map(holding => ({
    ...holding,
    cost_price: (holding.stocks_owned ?? 0) * (holding.avg_cost_price ?? 0),
  }))

  const [selection, setSelection] = useState<{owner?: string; id: string} | null>(null)
  const selected = ui2 && selection && selection.owner === actAsUserId
    ? displayHoldings.find(holding => holding.id === selection.id) : undefined
  // The details dialog's XIRR comes from the same /xirr index the Classic
  // holdings table reads.
  const selectedXirr = selected?.id ? xirr?.byHolding[selected.id] : undefined
  const selectHolding = (id: string) => setSelection({owner: actAsUserId, id})

  const filtered = displayHoldings.filter(holding =>
    !filter || holding.script?.toLowerCase().includes(filter.toLowerCase()) || holding.symbol?.toLowerCase().includes(filter.toLowerCase())
  )

  // The summary card's day change per currency: the same group sum as the
  // currency cards, over the same groups. Each holding's close is its
  // snapshot's, else Yahoo's (act-as always reads Yahoo's: the owner's
  // History is not loaded there). A currency with a holding that has neither
  // gets null and shows "—"; one with no shares held gets no line.
  const computedDayChangeByCurrency = useMemo(() => {
    const groups = groupByCurrency(enriched)
    const changeOf = (currency: CurrencyCode) => {
      const group = groups.find(candidate => candidate.currency === currency)
      if (!group?.holdings.some(holding => (holding.stocks_owned ?? 0) > 0)) return undefined
      return computeGroupDayChange(group.holdings)
    }
    return { INR: changeOf('INR'), EUR: changeOf('EUR') }
  }, [enriched])
  const income = useMemo(() => dividendIncome(enriched), [enriched])
  // One sector-colour map per currency for the whole portfolio, shared by the
  // tables and the pie, so a search or view filter never repaints sectors.
  const sectorColors = useMemo(() => sectorColorsByCurrency(enriched, theme), [enriched, theme])

  const assets: AssetLine[] = []
  if (ui2) {
    for (const {currency, holdings: rows} of groupByCurrency(displayHoldings)) {
      if (currency === 'OTHER') continue
      const sum = (read: (holding: HoldingWithPrice) => number | undefined) => {
        let total = 0
        for (const holding of rows) {
          const amount = read(holding)
          if (amount == null || !Number.isFinite(amount)) return null
          total += amount
        }
        return total
      }
      assets.push({ label: currency + ' equities', currency,
        invested: sum(holding => nativeView(currency, holding.cost_price, holding.cost_price_eur).primary),
        current: sum(holding => (holding.stocks_owned ?? 0) === 0 ? 0 : holding.price_error
          ? nativeView(currency, holding.cost_price, holding.cost_price_eur).primary
          : nativeView(currency, holding.current_value, holding.current_value_eur).primary),
        unrealised: sum(holding => (holding.stocks_owned ?? 0) === 0 ? 0 : holding.price_error ? 0
          : nativeView(currency, holding.unrealized_pnl, holding.unrealized_pnl_eur).primary),
        realised: sum(holding => holding.realized_pnl ?? 0),
        income: sum(holding => holding.total_dividends ?? 0) })
    }
    if (user?.gold_enabled && !actAsUserId) assets.push(goldAssetLine(goldMetrics))
  }

  const navigateSector = (selection: SectorSelection) => {
    setHoldingsLayout('sector')
    setSectorTarget(selection)
    setTab('table')
  }

  const TAB = (key: Tab, label: string) => (
    <button id={`dashboard-${key}-tab`} className={ui2 ? 'u2-overview-tab' : 'seg-btn'}
      role={ui2 ? 'tab' : undefined} aria-selected={ui2 ? tab === key : undefined}
      aria-pressed={ui2 ? undefined : tab === key} onClick={() => setTab(key)}>
      {label}{ui2 && key === 'table' && <span className="u2-overview-count">{filtered.length}</span>}
    </button>
  )

  const roleBadge = user && (() => {
    const map = {
      user: { label: 'User', bg: 'var(--blue-dim)', color: 'var(--blue)' },
      admin: { label: 'Admin', bg: 'var(--green-dim)', color: 'var(--green)' },
      superadmin: { label: 'Super Admin', bg: 'rgba(167,139,250,0.12)', color: 'var(--purple)' },
    }[user.role]
    if (!map) return null
    return <span style={{
      background: map.bg, color: map.color, padding: '3px 8px',
      borderRadius: 'var(--radius-sm)', fontSize: 11, fontWeight: 600,
    }}>{map.label}</span>
  })()

  const isAdmin = user?.role === 'admin' || user?.role === 'superadmin'

  return (
    <div className="page-art page-art-dashboard" style={{ minHeight: '100dvh' }}>
      <header className="dash-nav page-nav nav-glass">
          <Link to="/" className="shell-dup" style={{ display: 'flex', alignItems: 'center', gap: 12, textDecoration: 'none', color: 'inherit' }}>
            <div className="brand-tile" style={{ width: 32, height: 32 }}><ChartLineIcon size={18} /></div>
            <span style={{ fontSize: 16, fontWeight: 700, letterSpacing: '-0.02em', whiteSpace: 'nowrap' }}>Portfolio Dashboard</span>
          </Link>
          {!ui2 && <h1 className="shell-only page-title">{actAsLabel ? `${actAsLabel}'s portfolio` : 'Portfolio'}</h1>}
          {roleBadge}
          {regionLabel && (
            <span style={{
              background: 'var(--bg-card)', color: 'var(--text-secondary)',
              padding: '3px 8px', borderRadius: 'var(--radius-sm)',
              fontSize: 11, border: '1px solid var(--border)',
              display: 'inline-flex', alignItems: 'center', gap: 4, whiteSpace: 'nowrap',
            }}><PinIcon size={12} /> {regionLabel}</span>
          )}
          <span aria-hidden className={shellDup} style={{ width: 1, height: 20, background: 'var(--border)', flexShrink: 0 }} />
          <Link to="/history" className={`btn dash-nav-btn${shellDup}`}>
            <ChartLineIcon size={14} /> <span className="dash-nav-label-sm">History</span>
          </Link>
          {/* Target-aware: this header is also what AdminUserView renders in
              act-as mode, so a hard-coded "/transactions" would drop
              actAsUserId and show the admin's OWN ledger under the target
              user's name. */}
          <Link to={actAsUserId ? `/admin/users/${actAsUserId}/transactions` : '/transactions'}
            className={`btn dash-nav-btn${shellDup}`}>
            <ListIcon size={14} /> <span className="dash-nav-label-sm">Transactions</span>
          </Link>
          {/* Target-aware for act-as, same rule as Transactions above. */}
          <Link to={actAsUserId ? `/admin/users/${actAsUserId}/dividends` : '/dividends'}
            className={`btn dash-nav-btn${shellDup}`}>
            <CoinsIcon size={14} /> <span className="dash-nav-label-sm">Dividends</span>
          </Link>
          {!actAsUserId && user?.gold_enabled && (
            <Link to="/gold" className="btn dash-nav-btn shell-dup">
              <CoinsIcon size={14} /> <span className="dash-nav-label-sm">Gold</span>
            </Link>
          )}
          {isAdmin && (
            <Link to="/admin" className="btn dash-nav-btn shell-dup">
              <ShieldIcon size={14} /> <span className="dash-nav-label-sm">Admin Panel</span>
            </Link>
          )}
          <span className="dash-nav-spacer" aria-hidden />
          {lastRefresh && (
            <span className="dash-nav-hide-sm" style={{ fontSize: 11, color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
              Updated {lastRefresh.toLocaleTimeString()}
            </span>
          )}
          {/* UI_2.0 carries Refresh and Add holding in its page intro, as the handoff does. */}
          {!ui2 && <>
            <button onClick={fetchPrices} disabled={loadingPrices} className="btn dash-nav-btn"
              style={{ opacity: loadingPrices ? 0.6 : 1 }}>
              {loadingPrices ? <span className="spinner" style={{ width: 12, height: 12 }} /> : <RefreshIcon size={14} />} <span className="dash-nav-label-sm">Refresh</span>
            </button>
            <button onClick={() => setModal('add')} aria-label="Add Holding" className="btn-primary dash-nav-btn">
              <PlusIcon size={14} /> <span className="dash-nav-label-sm">Add Holding</span>
            </button>
          </>}
          <div ref={userMenuRoot} className="dash-nav-user shell-dup" style={{ position: 'relative' }}>
            <button onClick={() => setMenuOpen(wasOpen => !wasOpen)} className="btn dash-nav-btn"
              aria-expanded={menuOpen}
              style={{ padding: '6px 12px', color: 'var(--text-primary)' }}>
              <UserIcon size={14} /> <span className="dash-nav-label-sm">{user?.name || user?.username}</span>
            </button>
            {menuOpen && (
              <div className="menu-pop" onMouseLeave={() => setMenuOpen(false)} style={{
                position: 'absolute', top: 'calc(100% + 6px)', right: 0,
                background: 'var(--bg-card)', border: '1px solid var(--border)',
                borderRadius: 'var(--radius-sm)', minWidth: 180, boxShadow: 'var(--shadow)', zIndex: 100,
              }}>
                <Link to="/profile" onClick={() => setMenuOpen(false)}
                  style={{
                    display: 'flex', alignItems: 'center', gap: 8,
                    padding: '8px 12px', color: 'var(--text-primary)', textDecoration: 'none', fontSize: 13,
                  }}>
                  <SettingsIcon size={14} /> Account settings
                </Link>
                <button onClick={logout} style={{
                  display: 'flex', alignItems: 'center', gap: 8,
                  width: '100%', textAlign: 'left', padding: '8px 12px',
                  background: 'transparent', color: 'var(--text-primary)', fontSize: 13,
                }}>
                  <LogOutIcon size={14} /> Log out
                </button>
                <ThemePicker theme={theme} premium={user?.premium} onSelect={setTheme} />
              </div>
            )}
          </div>
          {/* The glass shell hides the user menu above (its sidebar has the theme
              picker), so on phones, where that sidebar folds away, this header copy
              is the theme control. glass.css hides it whenever the sidebar shows. */}
          {!ui2 && <ThemePicker variant="inline" theme={theme} premium={user?.premium} onSelect={setTheme} />}
      </header>

      <main className="dash-main page-main" style={{ maxWidth: 1600, margin: '0 auto' }}>
        {ui2 && actAsLabel && <Ui2ActAsBanner label={actAsLabel} />}
        {ui2 && <Ui2PageIntro title={actAsLabel ? `${actAsLabel}, at a glance` : 'Your portfolio, at a glance'}
          subtitle="A little clarity for every investment decision."
          actions={<>
            <button type="button" className="ui2-btn" aria-label="Refresh" onClick={fetchPrices} disabled={loadingPrices}>
              <RefreshIcon size={15} /> <span className="u2-refresh-text">Refresh</span>
            </button>
            <button type="button" className="ui2-btn ui2-btn-primary" onClick={() => setModal('add')}>
              <span aria-hidden="true">＋</span> Add holding
            </button>
          </>} />}
        {actAsUserId && !ui2 && (
          <div style={{ display: 'flex', gap: 10, alignItems: 'center', marginBottom: 16, flexWrap: 'wrap' }}>
            <Link to="/admin" aria-label="Back to admin" title="Back to admin" style={{
              color: 'var(--blue)', textDecoration: 'none',
              display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
              background: 'var(--blue-dim)', border: '1px solid var(--blue)',
              borderRadius: 'var(--radius-sm)', padding: '0 14px', alignSelf: 'stretch',
            }}>
              <ArrowLeftIcon size={14} />
            </Link>
            <div style={{
              background: 'var(--blue-dim)', border: '1px solid var(--blue)',
              color: 'var(--blue)', padding: '10px 14px', borderRadius: 'var(--radius-sm)',
              display: 'flex', alignItems: 'center', flex: 1,
            }}>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <UserCheckIcon size={14} /> Acting as <strong>{actAsLabel || 'user'}</strong> — all changes will save to their portfolio.
              </span>
            </div>
          </div>
        )}

        {revamp && (
          <PortfolioHero summary={summary} loading={loadingPrices} holdings={enriched}
            dayChange={computedDayChangeByCurrency} />
        )}

        {ui2 ? <Ui2SummaryCards summary={summary} assets={assets} daily={computedDayChangeByCurrency} /> : <SummaryCards
          summary={summary}
          loading={loadingPrices}
          goldCurrentInr={goldMetrics?.current ?? null}
          goldInvestedInr={goldMetrics?.invested ?? null}
          goldNettPL={goldMetrics?.nett_in_bees ?? null}
          stocksInvestedInr={enriched.filter(holding => holding.currency === 'INR').reduce((sum, holding) => sum + (holding.cost_price ?? 0), 0)}
          dividendsInr={income.inr}
          dividendsEur={income.eur}
          stocksInvestedEur={enriched.filter(holding => holding.currency === 'EUR').reduce((sum, holding) => sum + (holding.cost_price_eur ?? 0), 0)}
          stocksCurrentInr={enriched.filter(holding => holding.currency === 'INR').reduce((sum, holding) => sum + (holding.cost_price ?? 0) + (holding.unrealized_pnl ?? 0), 0)}
          stocksCurrentEur={enriched.filter(holding => holding.currency === 'EUR').reduce((sum, holding) => sum + (holding.cost_price_eur ?? 0) + (holding.unrealized_pnl_eur ?? 0), 0)}
          stocksUnrealisedInr={enriched.filter(holding => holding.currency === 'INR').reduce((sum, holding) => sum + (holding.unrealized_pnl ?? 0), 0)}
          stocksUnrealisedEur={enriched.filter(holding => holding.currency === 'EUR').reduce((sum, holding) => sum + (holding.unrealized_pnl_eur ?? 0), 0)}
          computedDayChangeInr={computedDayChangeByCurrency.INR}
          computedDayChangeEur={computedDayChangeByCurrency.EUR}
        />}

        {enriched.some(holding => (holding.stocks_owned ?? 0) > 0 && !!holding.price_error) && (
          <aside className="classification-banner price-error-banner" role="alert" aria-label="Price fetch error">
            <span>⚠ Price unavailable: <strong>{enriched.filter(holding => (holding.stocks_owned ?? 0) > 0 && !!holding.price_error).map(holding => holding.symbol).join(', ')}</strong> — current value shown at cost</span>
          </aside>
        )}

        {needsReview.length > 0 && <aside className="classification-banner" aria-label="Classification review">
          <span>{needsReview.length} {needsReview.length === 1 ? 'holding needs' : 'holdings need'} review</span>
          <button className="btn" onClick={event => { reviewReturnFocus.current = event.currentTarget; setReviewQueue(needsReview) }}>Review</button>
        </aside>}

        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', margin: '24px 0 16px', flexWrap: 'wrap', gap: 10 }}>
          <div className={ui2 ? 'u2-overview-tabs' : 'seg-group'} role={ui2 ? 'tablist' : undefined} aria-label={ui2 ? 'Portfolio views' : undefined}>
            {TAB('table', 'Holdings')}
            {(!ui2 || !actAsUserId) && TAB('charts', ui2 ? 'Performance' : 'Charts')}
          </div>
          {!ui2 && tab === 'table' && (
            <input
              value={filter}
              onChange={e => setFilter(e.target.value)}
              placeholder="Filter by script or symbol…"
              style={{
                background: 'var(--bg-card)', border: '1px solid var(--border)',
                borderRadius: 'var(--radius-sm)', padding: '6px 12px',
                color: 'var(--text-primary)', outline: 'none', width: 220, fontSize: 13,
              }}
            />
          )}
        </div>

        <div className={ui2 ? 'u2-workspace' : undefined}>
          <div role={ui2 ? 'tabpanel' : undefined} aria-labelledby={ui2 ? `dashboard-${tab}-tab` : undefined}
            tabIndex={ui2 ? 0 : undefined}>
            {(tab === 'table' || (ui2 && actAsUserId)) && (
              <HoldingsByCurrency
                renderRows={ui2 ? rows => <Ui2Holdings rows={rows} select={selectHolding} xirr={xirr} /> : undefined}
                holdings={filtered}
                searchActive={Boolean(filter)}
                view={positionView} onViewChange={setPositionView}
                layout={holdingsLayout} onLayoutChange={setHoldingsLayout}
                sectorTarget={sectorTarget} onSectorTargetHandled={clearSectorTarget}
                loading={loadingHoldings || loadingPrices}
                onEdit={holding => setModal(holding)}
                onDelete={handleDelete}
                // Transaction endpoints target the caller's own portfolio (no
                // admin act-as variant yet), so hide the ledger in act-as mode.
                onTransactions={actAsUserId ? undefined : (holding => setTxnModal(holding))}
                xirr={xirr}
                sectorColors={sectorColors}
                ui2Panel={ui2}
                searchValue={ui2 ? filter : undefined}
                onSearch={ui2 ? setFilter : undefined}
              />
            )}
            {tab === 'charts' && (
              <Suspense fallback={<span className="spinner" role="status" aria-label="Loading charts" />}>
                {ui2 ? (!actAsUserId && <OverallPerformance />) :
                  <Charts holdings={enriched} sectorColors={sectorColors} onSelectSector={navigateSector} />}
              </Suspense>
            )}
          </div>
          {ui2 && <Ui2Allocation holdings={enriched} onSelectSector={navigateSector} />}
        </div>
      </main>

      {selected && <Ui2HoldingDetailsDialog holding={selected} close={() => setSelection(null)}
        xirr={selectedXirr?.xirr} xirrNote={selectedXirr && xirr ? xirrNote(selectedXirr.since, xirr.asOf, selectedXirr.undated_opening) : ''}
        edit={() => { setSelection(null); setModal(selected) }}
        ledger={actAsUserId ? undefined : () => { setSelection(null); setTxnModal(selected) }}
        remove={async () => { if (selected.id && await handleDelete(selected.id)) setSelection(null) }} />}

      {modal && (
        <AddEditModal
          holding={modal === 'add' ? null : modal}
          onClose={() => setModal(null)}
          onSaved={handleSaved}
          onPersisted={() => { void refresh() }}
          ownerHoldings={holdings}
          userId={actAsUserId}
        />
      )}

      {txnModal && (
        <TransactionsModal
          holding={txnModal}
          onClose={() => setTxnModal(null)}
          onChanged={() => { void refresh() }}
        />
      )}

      {reviewQueue?.[0] && <ClassificationReview key={reviewQueue[0].id} holding={reviewQueue[0]} ownerHoldings={holdings}
        restoreFocusTo={reviewReturnFocus.current}
        userId={actAsUserId} onClose={() => setReviewQueue(null)}
        // Review later skips this holding (it stays needs-review) and moves on;
        // Escape or the backdrop ends the whole review.
        onReviewLater={advanceReviewQueue}
        onConfirmed={async () => {
          await refresh()
          const last = reviewQueue.length === 1
          advanceReviewQueue()
          if (last) requestAnimationFrame(() => document.getElementById(`dashboard-${tab}-tab`)?.focus())
        }} />}

      {showOpeningPrompt && !modal && !reviewQueue && !selected && !txnModal && (
        <OpeningDateModal
          holdings={needsOpeningDate}
          userId={actAsUserId}
          onSkip={() => setOpeningPromptSkipped(true)}
          onSaved={() => { void refresh() }}
        />
      )}

      <footer style={{
        padding: '16px 24px',
        textAlign: 'center',
        fontSize: 12,
        color: 'var(--text-secondary)',
        borderTop: '1px solid var(--border)',
      }}>
        © {new Date().getUTCFullYear()} Suthir. All rights reserved.
      </footer>
    </div>
  )
}
