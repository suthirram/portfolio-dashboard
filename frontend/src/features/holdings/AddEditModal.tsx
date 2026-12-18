import { useState, useEffect, useRef } from 'react'
import { createPortal } from 'react-dom'
import type { ChangeEvent, CSSProperties, FormEvent } from 'react'
import { api, ApiError } from '../../lib/api/client'
import type { Currency, Exchange, Holding, HoldingInput, HoldingType, HoldingWithPrice } from '../../types'
import ClassificationReview from './ClassificationReview'
import LogoField from './LogoField'
import ProfilePreview,{ previewSymbolKey } from './ProfilePreview'
import { classificationBucket } from './classification'
import { useDialogFocus } from '../../lib/useDialogFocus'
import { CheckIcon } from '../../components/Icon'
import { DecimalInput } from '../../components/DecimalInput'
import { parseDecimalInput, parseSeededDecimal } from '../../lib/formNumbers'
import { currencySymbol } from '../../lib/currency'

const EXCHANGES: Exchange[] = ['NSE', 'BSE', 'NYSE', 'NASDAQ', 'OTHER']
const TYPES: HoldingType[] = ['stock', 'etf', 'mutual_fund']

const CURRENCIES: Currency[] = ['INR', 'EUR']

interface FormState {
  script: string
  symbol: string
  exchange: Exchange
  type: HoldingType
  stocks_owned: number | string
  avg_cost_price: number | string
  realized_pnl: number | string
  notes: string
  currency: Currency
  scheme_code: string
}

const empty: FormState = {
  script: '', symbol: '', exchange: 'NSE', type: 'stock',
  stocks_owned: '', avg_cost_price: '', realized_pnl: '', notes: '', currency: 'INR',
  scheme_code: '',
}

function isIndianMFOrETF(symbol: string, type: HoldingType): boolean {
  return (type === 'mutual_fund' || type === 'etf') &&
    (symbol.endsWith('.BO') || symbol.endsWith('.NS'))
}

interface LivePrice {
  price?: number
  currency?: string
  error?: string
}

const INPUT: CSSProperties = {
  width: '100%', minWidth: 0, background: 'var(--bg-input)', border: '1px solid var(--border)',
  borderRadius: 'var(--radius-sm)', padding: '8px 12px', color: 'var(--text-primary)',
  outline: 'none', transition: 'border-color 0.15s',
}
const LABEL: CSSProperties = { display: 'block', color: 'var(--text-secondary)', fontSize: 11, fontWeight: 500, textTransform: 'uppercase', letterSpacing: '0.05em', marginBottom: 5 }
const ROW2: CSSProperties = { display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 14 }

interface AddEditModalProps {
  holding: HoldingWithPrice | null
  onClose: () => void
  onSaved: (holding?: Holding) => void
  onPersisted?: () => void
  ownerHoldings?: Holding[]
  /** Admin act-as: save into this user's portfolio instead of the caller's. */
  userId?: string
}

export default function AddEditModal({ holding, onClose, onSaved, userId, ownerHoldings = [], onPersisted }: AddEditModalProps) {
  const isEdit = Boolean(holding)
  const [form, setForm] = useState<FormState>(empty)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState('')
  const [lookupLoading, setLookupLoading] = useState(false)
  const [livePrice, setLivePrice] = useState<LivePrice | null>(null)
  const [savedHolding, setSavedHolding] = useState<Holding | null>(null)
  // The symbol the sector preview looks up, committed on blur or Test so
  // typing never sends a lookup per keystroke.
  const [previewSymbol, setPreviewSymbol] = useState('')
  const root = useRef<HTMLDivElement>(null)
  const returnFocus = useRef(document.activeElement as HTMLElement | null)
  useDialogFocus(root, () => { if (!loading) onClose() }, !savedHolding, returnFocus.current)

  useEffect(() => {
    if (holding) {
      setForm({
        script: holding.script || '',
        symbol: holding.symbol || '',
        exchange: holding.exchange || 'NSE',
        type: holding.type || 'stock',
        stocks_owned: holding.stocks_owned ?? '',
        avg_cost_price: holding.avg_cost_price ?? '',
        realized_pnl: holding.realized_pnl ?? '',
        notes: holding.notes || '',
        currency: holding.currency || 'INR',
        scheme_code: holding.scheme_code != null ? String(holding.scheme_code) : '',
      })
    } else {
      setForm(empty)
    }
    setLivePrice(null)
    setPreviewSymbol('')
  }, [holding])

  const set = (key: keyof FormState) => (e: ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) =>
    setForm(previousForm => ({ ...previousForm, [key]: e.target.value }))

  const handleLookup = async () => {
    if (!form.symbol) return
    setPreviewSymbol(form.symbol)
    setLookupLoading(true)
    try {
      const data = await api.getMarketPrice(form.symbol)
      setLivePrice(data.price != null && Number.isFinite(data.price) && data.price > 0
        ? data : { error: 'No valid quote found for this symbol.' })
    } catch (error) {
      setLivePrice({ error: error instanceof ApiError
        ? "Couldn't get a quote for this symbol. Check it (for example TCS.NS) and try again."
        : "Couldn't reach the server. Check your connection and try again." })
    } finally {
      setLookupLoading(false)
    }
  }

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setErr('')
    if (!form.script.trim()) { setErr('Script name is required'); return }

    const stocksOwned = parseDecimalInput(String(form.stocks_owned), { singleSeparator: 'decimal' })
    if (!Number.isFinite(stocksOwned) || stocksOwned < 0) { setErr('Enter a valid shares owned value'); return }
    const avgCostPrice = parseDecimalInput(String(form.avg_cost_price), { singleSeparator: 'decimal' })
    if (!Number.isFinite(avgCostPrice) || avgCostPrice < 0) { setErr('Enter a valid average cost price'); return }
    // Untouched, the stored number is kept: re-parsing String(1.234) under
    // the default rule would save the grouped integer 1234.
    const realizedPnL = parseSeededDecimal(String(form.realized_pnl), holding?.realized_pnl, { allowNegative: true })
    if (!Number.isFinite(realizedPnL)) { setErr('Enter a valid realised P&L'); return }

    setLoading(true)
    try {
      const schemeCodeNum = form.scheme_code.trim() !== '' ? parseInt(form.scheme_code, 10) : undefined
      const payload: HoldingInput = {
        script: form.script.trim(),
        symbol: form.symbol.trim(),
        exchange: form.exchange,
        type: form.type,
        // On create these seed the opening balance. On update the backend
        // ignores them (position is derived from the ledger), so the derived
        // values pre-filled in the form are inert here — the opening balance is
        // edited in the Transactions modal instead.
        stocks_owned: stocksOwned,
        avg_cost_price: avgCostPrice,
        realized_pnl: realizedPnL,
        currency: form.currency,
        notes: form.notes.trim(),
        ...(isEdit && schemeCodeNum != null && !Number.isNaN(schemeCodeNum) ? { scheme_code: schemeCodeNum } : {}),
      }
      const saved = holding?.id ? await api.updateHolding(holding.id, payload, userId) : await api.createHolding(payload, userId)
      onPersisted?.()
      const reviewRequested = (e.nativeEvent as SubmitEvent).submitter?.getAttribute('name') === 'reviewClassification'
      if (saved?.id && (classificationBucket(saved).key === 'needs_review' || reviewRequested)) setSavedHolding(saved)
      else onSaved(saved)
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e))
    } finally {
      setLoading(false)
    }
  }

  if (savedHolding) return <ClassificationReview holding={savedHolding} ownerHoldings={ownerHoldings} userId={userId}
    onClose={() => onSaved(savedHolding)} onConfirmed={updated => onSaved(updated)} restoreFocusTo={returnFocus.current} />

  return createPortal(
    <div className="modal-overlay" style={{
      position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.7)',
      display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 100,
      padding: 12,
    }} onClick={(e) => { if (!loading && e.target === e.currentTarget) onClose() }}>
      <div ref={root} role="dialog" aria-modal="true" aria-label={isEdit ? 'Edit Holding' : 'Add Holding'} tabIndex={-1} className="modal-card holding-form-card" style={{
        background: 'var(--bg-card)', border: '1px solid var(--border)',
        borderRadius: 'var(--radius)', padding: 28, width: '100%', maxWidth: 520,
      }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 22 }}>
          <h2 style={{ fontSize: 16, fontWeight: 600 }}>{isEdit ? 'Edit Holding' : 'Add Holding'}</h2>
          <button onClick={onClose} aria-label="Close holding form" disabled={loading} style={{ background: 'none', color: 'var(--text-muted)', fontSize: 20, padding: '0 4px' }}>✕</button>
        </div>

        <form onSubmit={handleSubmit}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>

            <div style={ROW2}>
              <div>
                <label htmlFor="holding-script" style={LABEL}>Script Name *</label>
                <input id="holding-script" style={INPUT} value={form.script} onChange={set('script')} placeholder="e.g. TCS, GOLD BEES" />
              </div>
              <div>
                <label htmlFor="holding-symbol" style={LABEL}>Yahoo Symbol</label>
                <div style={{ display: 'flex', gap: 6 }}>
                  <input id="holding-symbol" style={{ ...INPUT, flex: 1 }} value={form.symbol} onChange={set('symbol')}
                    onBlur={() => setPreviewSymbol(form.symbol)} placeholder="e.g. TCS.NS, AAPL" />
                  {/* Pressing Test must not blur the symbol first: the blur shows
                      the sector preview, the centred modal grows and moves the
                      button before mouseup, so the click can miss it. */}
                  <button type="button" className="btn btn-sm" onClick={handleLookup} disabled={!form.symbol || lookupLoading}
                    onMouseDown={e => e.preventDefault()} style={{ alignSelf: 'stretch' }}>
                    {lookupLoading ? '…' : 'Test'}
                  </button>
                </div>
                {livePrice && (
                  <div style={{
                    marginTop: 4, fontSize: 11,
                    color: livePrice.error ? 'var(--red)' : 'var(--green)',
                    display: 'inline-flex', alignItems: 'center', gap: 4,
                  }}>
                    {livePrice.error
                      ? <>Error: {livePrice.error}</>
                      : <><CheckIcon size={11} /> {livePrice.price?.toLocaleString('en-IN')} {livePrice.currency || ''}</>}
                  </div>
                )}
              </div>
            </div>

            {/* Hidden while the symbol is being edited, so a preview never describes another ticker. */}
            {previewSymbol && previewSymbolKey(previewSymbol) === previewSymbolKey(form.symbol) && <ProfilePreview symbol={previewSymbol} />}
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, minmax(0, 1fr))', gap: 14 }}>
              <div>
                <label htmlFor="holding-exchange" style={LABEL}>Exchange</label>
                <select id="holding-exchange" style={{ ...INPUT, cursor: 'pointer' }} value={form.exchange} onChange={set('exchange')}>
                  {EXCHANGES.map(exchange => <option key={exchange} value={exchange}>{exchange}</option>)}
                </select>
              </div>
              <div>
                <label htmlFor="holding-type" style={LABEL}>Type</label>
                <select id="holding-type" style={{ ...INPUT, cursor: 'pointer' }} value={form.type} onChange={set('type')}>
                  {TYPES.map(holdingType => <option key={holdingType} value={holdingType}>{holdingType === 'mutual_fund' ? 'Mutual fund' : holdingType.toUpperCase()}</option>)}
                </select>
              </div>
              <div>
                <label htmlFor="holding-currency" style={LABEL}>Currency</label>
                <select id="holding-currency" style={{ ...INPUT, cursor: 'pointer' }} value={form.currency} onChange={set('currency')}>
                  {CURRENCIES.map(currency => <option key={currency} value={currency}>{currency}</option>)}
                </select>
              </div>
            </div>

            {isEdit ? (
              <div style={{ borderTop: '1px solid var(--border)', paddingTop: 12, marginTop: 2, fontSize: 11, color: 'var(--text-muted)' }}>
                Shares, average cost and realised P&L are derived from this holding's
                ledger. Edit the opening balance or record buys/sells in the
                <strong> Transactions</strong> view.
              </div>
            ) : (
              <>
                <div style={{ borderTop: '1px solid var(--border)', paddingTop: 12, marginTop: 2 }}>
                  <div style={{ fontSize: 11, fontWeight: 600, color: 'var(--text-secondary)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>
                    Opening balance <span style={{ textTransform: 'none', fontWeight: 400, color: 'var(--text-muted)' }}>(optional)</span>
                  </div>
                  <div style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 3 }}>
                    Only for shares you held before you started tracking.
                    For a new purchase (incl. an IPO), leave these blank and add a
                    dated <strong>Buy</strong> in the holding's <strong>Transactions</strong> ledger
                    so History shows the investment on the right day.
                  </div>
                </div>

                <div style={ROW2}>
                  <div>
                    <label style={LABEL}>Shares Owned</label>
                    <DecimalInput style={INPUT} value={form.stocks_owned} onValueChange={value => setForm(previousForm => ({ ...previousForm, stocks_owned: value }))} placeholder="0" />
                  </div>
                  <div>
                    <label style={LABEL}>Avg Cost Price ({currencySymbol(form.currency)})</label>
                    <DecimalInput style={INPUT} value={form.avg_cost_price} onValueChange={value => setForm(previousForm => ({ ...previousForm, avg_cost_price: value }))} placeholder="0.00" />
                  </div>
                </div>

                <div>
                  <label style={LABEL}>Realised P&L ({currencySymbol(form.currency)})</label>
                  <DecimalInput style={INPUT} value={form.realized_pnl} allowNegative onValueChange={value => setForm(previousForm => ({ ...previousForm, realized_pnl: value }))} placeholder="Profit/loss from shares already sold" />
                </div>
              </>
            )}

            <div>
              <label htmlFor="holding-notes" style={LABEL}>Notes</label>
              <textarea id="holding-notes" style={{ ...INPUT, resize: 'vertical', minHeight: 60 }} value={form.notes} onChange={set('notes')} placeholder="Optional notes…" />
            </div>

            {isEdit && isIndianMFOrETF(form.symbol, form.type) && (
              <div>
                <label htmlFor="holding-scheme-code" style={LABEL}>AMFI Scheme Code</label>
                <input
                  id="holding-scheme-code"
                  type="number"
                  style={{ ...INPUT, ...(holding?.scheme_code != null ? { color: 'var(--text-muted)', cursor: 'default' } : {}) }}
                  value={form.scheme_code}
                  onChange={set('scheme_code')}
                  placeholder="e.g. 140088"
                  readOnly={holding?.scheme_code != null}
                />
                {holding?.scheme_code == null && (
                  <div style={{ fontSize: 11, color: 'var(--text-muted)', marginTop: 4 }}>
                    Look up: <code style={{ userSelect: 'all' }}>api.mfapi.in/mf/search?q=fund+name</code>
                  </div>
                )}
              </div>
            )}
          </div>

          {isEdit && !userId && holding?.symbol && <LogoField symbol={holding.symbol} />}

          {err && <div style={{ color: 'var(--red)', fontSize: 12, marginTop: 10 }}>{err}</div>}

          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10, justifyContent: 'flex-end', marginTop: 22 }}>
            <button type="button" onClick={onClose} className="btn btn-lg">
              Cancel
            </button>
            {isEdit && <button type="submit" name="reviewClassification" className="btn btn-lg" disabled={loading}>Save and review classification</button>}
            <button type="submit" disabled={loading} className="btn-primary btn-lg"
              style={{ opacity: loading ? 0.7 : 1 }}>
              {loading ? 'Saving…' : isEdit ? 'Update' : 'Add Holding'}
            </button>
          </div>
        </form>
      </div>
    </div>, document.body
  )
}
