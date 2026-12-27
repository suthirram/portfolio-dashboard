import { useState } from 'react'
import type { Holding, TransactionType } from '../../types'
import { DecimalInput } from '../../components/DecimalInput'
import { formatDate } from '../../lib/formDates'
import { NEW_TYPES, TYPE_LABEL, useHoldingLedger, type LedgerProps } from '../../features/holdings/useHoldingLedger'
import { Ui2Dialog } from '../shell/Ui2Dialog'
import { useAuthOptional } from '../../features/auth/AuthContext'
import { useTheme } from '../../lib/useTheme'
import { CurrencyPill } from './TransactionCurrency'
import './ledger.css'

export function Ui2HoldingLedger({ holding, onClose, onChanged, userId }: LedgerProps) {
  const auth = useAuthOptional()
  const { theme: activeTheme } = useTheme({ premium: auth?.user?.premium })
  const [editor, setEditor] = useState(false)
  const { currencySign, transactions, loading, err, form, setForm, editingId, saving, confirm, setConfirm, resetForm,
    recompute, startEdit, submit, remove, money, formatQuantity, isCorporate, isMergerOrDemerger, isOpening, impliedCostPerShare,
    allHoldings, setLeg, initLegs,
  } = useHoldingLedger({ holding, userId, onChanged })
  const ledgerForm = <form className="ui2-form ui2-asset-form" onSubmit={async event => {
    if (await submit(event)) setEditor(false)
  }}>
      <label>Event type<select value={form.type} disabled={isOpening} onChange={event =>
        setForm(previousForm => ({ ...previousForm, type: event.target.value as TransactionType }))}>
        {(isOpening ? ['opening'] : NEW_TYPES).map(type => <option key={type} value={type}>{TYPE_LABEL[type]}</option>)}
      </select></label>
      <label>Date<input type="date" required value={form.date} onChange={event => setForm(previousForm => ({ ...previousForm, date: event.target.value }))} /></label>
    {!isCorporate && !isMergerOrDemerger && <>
      {form.type !== 'dividend' && <>
        <label>Shares (not used for dividends)<DecimalInput value={form.quantity} onValueChange={quantity => recompute({ quantity })} /></label>
      </>}
      <label>Total amount · {currencySign}<DecimalInput value={form.amount} onValueChange={amount => setForm(previousForm => ({ ...previousForm, amount }))} /></label>
      {form.type !== 'dividend' && <label>Price / share ({currencySign}, optional)<DecimalInput value={form.price} onValueChange={price => recompute({ price })} /></label>}
      {impliedCostPerShare !== null && <p className="ui2-note ui2-form-full">Implied cost/share: {money(impliedCostPerShare)}</p>}
    </>}
    {isCorporate && <label>Ratio (e.g. 2 = 2:1 bonus, 1 new share per 2 held)<DecimalInput value={form.ratio} onValueChange={ratio => setForm(previousForm => ({ ...previousForm, ratio }))} /></label>}
    {isOpening && <label>Realised P&amp;L seed ({currencySign})<DecimalInput allowNegative value={form.realized}
      onValueChange={realized => setForm(previousForm => ({ ...previousForm, realized }))} /></label>}
    {isMergerOrDemerger && <Ui2MergerLegsForm
      type={form.type} legs={form.legs} allHoldings={allHoldings}
      sourceHoldingId={holding.id} setLeg={setLeg} initLegs={initLegs}
    />}
    <label className="ui2-form-full">Notes<input value={form.notes} onChange={event => setForm(previousForm => ({ ...previousForm, notes: event.target.value }))} /></label>
    <p className="ui2-note ui2-form-full">A buy is the total debited and a sell the total credited, fees included.</p>
    {err && <p role="alert" className="ui2-form-error ui2-form-full">{err}</p>}
    <div className="ui2-dialog-actions ui2-form-full">
      <button type="button" className="ui2-btn" disabled={saving} onClick={() => { resetForm(); setConfirm(null); setEditor(false) }}>Cancel</button>
      {editingId && (confirm === editingId
        ? <>
            <button type="button" className="ui2-btn" disabled={saving} onClick={() => setConfirm(null)}>Keep event</button>
            <button type="button" className="ui2-btn ui2-btn-danger" disabled={saving} onClick={async () => {
              if (await remove(editingId)) { resetForm(); setEditor(false) }
            }}>Confirm delete</button>
          </>
        : <button type="button" className="ui2-btn ui2-btn-quiet-danger" disabled={saving} onClick={() => setConfirm(editingId)}>Delete event</button>)}
      <button className="ui2-btn ui2-btn-primary" disabled={saving}>Save event</button>
    </div>
  </form>
  const title = editor ? `${editingId ? 'Edit' : 'Add'} event · ${holding.script}` : 'Transaction ledger'
  // The list's actions live in a footer that never scrolls away: Close for
  // leaving, Add event for the one thing you do here. Only the events scroll.
  const footer = editor ? undefined : <>
    <p className="u2-ledger-footer-note">Opening balances are managed on the holding. These events belong to this holding.</p>
    <div className="u2-ledger-footer-actions">
      <button type="button" className="ui2-btn" disabled={saving} onClick={onClose}>Close</button>
      <button type="button" className="ui2-btn ui2-btn-primary" onClick={() => { resetForm(); setEditor(true) }}>Add event</button>
    </div>
  </>
  return <Ui2Dialog key={editor ? 'editor' : 'list'} title={title} busy={saving} onClose={onClose}
    className="u2-ledger-dialog" footer={footer}>
    {!editor && err && <p role="alert" className="ui2-form-error">{err}</p>}
    {editor ? ledgerForm : <>
      <p className="u2-ledger-meta">
        <span>Holding: <strong>{holding.symbol || holding.script}</strong></span>
        <span>Currency: <strong><CurrencyPill currency={holding.currency} theme={activeTheme} /></strong></span>
      </p>
      <div role="region" aria-label="Transaction events" tabIndex={0} className="u2-ledger-scroll">
        <table className="ui2-table ui2-ledger-table">
        <thead><tr>{['Date', 'Type', 'Shares', 'Amount', ''].map(label => <th scope="col" key={label}>{label}</th>)}</tr></thead>
        <tbody>{transactions.toSorted((left, right) => (right.date || '').localeCompare(left.date || '')).map(transaction =>
          <tr key={transaction.id}>
            <td>{transaction.date ? formatDate(transaction.date) : '—'}</td><td>{(TYPE_LABEL[transaction.type || ''] || transaction.type)}</td>
            <td>{formatQuantity(transaction.quantity)}</td><td>{money(transaction.amount)}</td>
            <td>{transaction.type === 'merger' || transaction.type === 'demerger' ? (
              confirm === transaction.id
                ? <>
                    <button className="ui2-btn ui2-btn-sm" disabled={saving} onClick={() => setConfirm(null)}>Keep</button>
                    <button className="ui2-btn ui2-btn-sm ui2-btn-danger" disabled={saving} onClick={async () => {
                      if (await remove(transaction.id!)) setConfirm(null)
                    }}>Delete</button>
                  </>
                : <button className="ui2-btn ui2-btn-sm ui2-btn-quiet-danger" onClick={() => setConfirm(transaction.id!)}
                    aria-label={`Delete ${(TYPE_LABEL[transaction.type || ''] || transaction.type)} on ${transaction.date ? formatDate(transaction.date) : 'unknown date'}`}>Delete</button>
            ) : (
              <button className="ui2-btn ui2-btn-sm" onClick={() => { startEdit(transaction); setEditor(true) }}
                aria-label={`Edit ${(TYPE_LABEL[transaction.type || ''] || transaction.type)} on ${transaction.date ? formatDate(transaction.date) : 'unknown date'}`}>Edit</button>
            )}</td>
          </tr>)}</tbody>
        </table>
        {loading ? <p className="u2-ledger-empty">Loading…</p> : !err && !transactions.length && <p className="u2-ledger-empty">No transactions yet.</p>}
      </div>
    </>}
  </Ui2Dialog>
}

function Ui2MergerLegsForm({ type, legs, allHoldings, sourceHoldingId, setLeg, initLegs }: {
  type: string
  legs: Array<{ holdingId: string; quantity: string; amount: string }>
  allHoldings: Holding[]
  sourceHoldingId?: string
  setLeg: (index: number, patch: { holdingId?: string; quantity?: string; amount?: string }) => void
  initLegs: (count: number) => void
}) {
  const legCount = type === 'merger' ? 1 : 2
  // Merger: source always ceases — exclude from picker.
  // Demerger: source may continue (A→A+B shape) — include in picker.
  const pickableHoldings = type === 'merger'
    ? allHoldings.filter(holding => holding.id !== sourceHoldingId)
    : allHoldings
  if (legs.length !== legCount) { initLegs(legCount); return null }
  return <>
    <p className="ui2-note ui2-form-full">
      {type === 'merger'
        ? 'Source position zeroes. Target receives an opening entry with these shares and cost.'
        : 'Source position zeroes. Each leg receives an opening entry. Pick this holding for a leg if the source continues (A→A+B).'}
    </p>
    {legs.map((leg, index) => (
      <fieldset key={index} className="ui2-form-full" style={{ border: '1px solid var(--ui2-border)', borderRadius: 6, padding: 8, margin: 0 }}>
        <legend style={{ fontSize: 11, padding: '0 4px' }}>Target {legCount > 1 ? index + 1 : ''}</legend>
        <label>Holding
          <select value={leg.holdingId} onChange={e => setLeg(index, { holdingId: e.target.value })}>
            <option value="">— select —</option>
            {pickableHoldings.map(holding => (
              <option key={holding.id} value={holding.id ?? ''}>{holding.script}{holding.symbol ? ` (${holding.symbol})` : ''}{holding.id === sourceHoldingId ? ' — this holding' : ''}</option>
            ))}
          </select>
        </label>
        <label>Shares received<DecimalInput value={leg.quantity} onValueChange={value => setLeg(index, { quantity: value })} /></label>
        <label>Cost basis<DecimalInput value={leg.amount} onValueChange={value => setLeg(index, { amount: value })} /></label>
      </fieldset>
    ))}
  </>
}
