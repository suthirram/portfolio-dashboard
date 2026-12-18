import { useCallback, useEffect, useRef, useState, type ChangeEvent } from 'react'
import { api, ApiError, type LogoCompany, type LogoNewSymbol, type LogoState } from '../../lib/api/client'
import { useLogoRefresh } from '../../lib/logos/LogoMapContext'
import { StockTile } from '../../components/StockIcon'
import { cachedUserName, resolveUserNames } from '../admin/userNames'
import './logos.css'

const TABS: Array<[LogoState, string]> = [['new', 'New'], ['pending', 'Pending'], ['decided', 'Decided'], ['removed', 'Removed']]

// LogosManager is the super admin's Logos page body (DD-020 §6.4), shared by
// both UIs; buttonClass is the host UI's button style. Every action is one
// /api/logos call and its label says what it does: the backend steps a
// DELETE down by state (Remove logo on Decided, Delete company on Removed),
// and the page sends the state it shows so a stale view gets a 409 instead
// of stepping a company down twice.
export function LogosManager({ buttonClass = 'btn' }: { buttonClass?: string }) {
  const [tab, setTab] = useState<LogoState>('new')
  const [companies, setCompanies] = useState<LogoCompany[]>([])
  const [newSymbols, setNewSymbols] = useState<LogoNewSymbol[]>([])
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [linkingSymbol, setLinkingSymbol] = useState<string | null>(null)
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const shownTab = useRef<LogoState>('new')
  const latestLoad = useRef(0)
  const writing = useRef(false)
  const uploadSymbol = useRef<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const refreshMap = useLogoRefresh()

  // load lists one tab. Only the latest request may update the page, so a
  // slow earlier tab can't overwrite the one shown. A quiet reload (after a
  // write) keeps the table mounted, so open edits survive and nothing flickers.
  const load = useCallback(async (state: LogoState, quiet = false) => {
    const token = ++latestLoad.current
    if (!quiet) setLoading(true)
    try {
      const listing = await api.listLogoTab(state)
      if (token !== latestLoad.current) return
      // Names are resolved before the rows render, so a suggestion never
      // flashes a raw user id.
      await resolveUserNames((listing.companies ?? []).flatMap(company => company.pending ? [company.pending.submitted_by] : []))
      if (token !== latestLoad.current) return
      setCompanies(listing.companies ?? [])
      setNewSymbols(listing.new_symbols ?? [])
      setError(null)
    } catch (failure) {
      if (token !== latestLoad.current) return
      setError(failure instanceof ApiError ? failure.message : 'Could not load logos')
    } finally {
      if (token === latestLoad.current) setLoading(false)
    }
  }, [])

  useEffect(() => { void load(tab) }, [tab, load])

  // run performs one write at a time: every action is disabled until it and
  // the reload finish, so a double click can't send a second step-down.
  // It reloads the tab shown when the write finishes, and the shared logo
  // map so every tile updates. Resolves to whether the write succeeded.
  const run = async (action: () => Promise<unknown>): Promise<boolean> => {
    if (writing.current) return false
    writing.current = true
    setBusy(true)
    setError(null)
    try {
      await action()
      await Promise.all([load(shownTab.current, true), refreshMap()])
      return true
    } catch (failure) {
      // A refused write usually means the row is stale (a 409), so reload it
      // before showing the message: load clears the error on success.
      await load(shownTab.current, true)
      setError(failure instanceof ApiError ? failure.message : 'Action failed')
      return false
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  const chooseImage = (symbol: string) => {
    uploadSymbol.current = symbol
    fileInput.current?.click()
  }

  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    const symbol = uploadSymbol.current
    e.target.value = ''
    if (!file || !symbol) return
    const form = new FormData()
    form.append('image', file)
    void run(() => api.putLogo(symbol, form))
  }

  // saveDetails closes the form only once the server accepted it, so a 409
  // (a symbol linked elsewhere) keeps what was typed.
  const rename = async (company: LogoCompany, name: string) => {
    const form = new FormData()
    form.append('name', name)
    if (await run(() => api.putLogo(company.symbols[0], form))) setEditingId(null)
  }

  // unlink takes one symbol off a company that has several (one PUT of the
  // remaining list); the symbol goes back to New with letters. A company's
  // symbols are otherwise fixed: they are added from the New tab.
  const unlink = (company: LogoCompany, symbol: string) => {
    const form = new FormData()
    for (const linked of company.symbols.filter(other => other !== symbol)) form.append('symbols', linked)
    void run(() => api.putLogo(company.symbols[0], form))
  }

  // linkSymbol adds a New symbol to an existing company (one PUT of that
  // company's full symbol list), rather than creating a second company.
  const linkSymbol = async (symbol: string, company: LogoCompany) => {
    const form = new FormData()
    for (const linked of [...company.symbols, symbol]) form.append('symbols', linked)
    if (await run(() => api.putLogo(company.symbols[0], form))) setLinkingSymbol(null)
  }

  // approve applies exactly the suggestion shown: the backend answers 409 if
  // the pending image changed since this page loaded.
  const approve = (company: LogoCompany) => {
    if (!company.pending) return
    const form = new FormData()
    form.append('media_id', company.pending.media_id)
    void run(() => api.putLogo(company.symbols[0], form))
  }

  // remove asks for a second click before deleting a company, since that
  // unlinks every one of its symbols.
  const remove = (company: LogoCompany) => {
    if (tab === 'removed' && confirmDeleteId !== company.id) {
      setConfirmDeleteId(company.id)
      return
    }
    setConfirmDeleteId(null)
    void run(() => api.deleteLogo(company.symbols[0], tab))
  }

  const selectTab = (state: LogoState) => {
    setEditingId(null)
    setLinkingSymbol(null)
    setConfirmDeleteId(null)
    setCompanies([])
    setNewSymbols([])
    setError(null)
    setLoading(true)
    shownTab.current = state
    setTab(state)
  }

  return (
    <div className="logos-manager" aria-busy={busy}>
      <input ref={fileInput} type="file" accept="image/png,image/jpeg,image/webp" hidden onChange={onFile} aria-label="Logo image" />
      <div role="tablist" aria-label="Logo states" className="logos-tabs">
        {TABS.map(([state, label]) => (
          <button key={state} type="button" role="tab" aria-selected={tab === state} className="logos-tab" onClick={() => selectTab(state)}>
            {label}
          </button>
        ))}
      </div>
      {error && <div role="alert" className="logos-error">{error}</div>}
      {loading ? <p className="logos-empty">Loading…</p> : tab === 'new' ? (
        newSymbols.length === 0 ? <p className="logos-empty">Every held symbol has a logo decision.</p> : (
          <table className="logos-table">
            <thead><tr><th scope="col">Company</th><th scope="col">Symbol</th><th scope="col">Holders</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
            <tbody>
              {newSymbols.map(row => (
                <tr key={row.symbol}>
                  <td><span className="logos-who"><StockTile symbol={row.symbol} /><b>{row.name || row.symbol}</b></span></td>
                  <td>{row.symbol}</td>
                  <td>{row.holders}</td>
                  <td>
                    {linkingSymbol === row.symbol
                      ? <LinkForm symbol={row.symbol} buttonClass={buttonClass} busy={busy}
                          onLink={company => linkSymbol(row.symbol, company)} onCancel={() => setLinkingSymbol(null)} />
                      : (
                        <span className="logos-actions">
                          <button type="button" className={buttonClass} disabled={busy} onClick={() => chooseImage(row.symbol)}>Upload logo</button>
                          <button type="button" className={buttonClass} disabled={busy} onClick={() => setLinkingSymbol(row.symbol)}>Link to company</button>
                        </span>
                      )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )
      ) : companies.length === 0 ? <p className="logos-empty">Nothing here.</p> : (
        <table className="logos-table">
          <thead><tr><th scope="col">Company</th><th scope="col">Symbols</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
          <tbody>
            {companies.map(company => (
              <tr key={company.id}>
                <td>
                  {editingId === company.id
                    ? <RenameForm company={company} buttonClass={buttonClass} busy={busy}
                        onSave={name => rename(company, name)} onCancel={() => setEditingId(null)} />
                    : (
                      <span className="logos-who">
                        <StockTile symbol={company.symbols[0]} mediaId={tab === 'pending' ? company.pending?.media_id : company.media_id} />
                        <b>{company.name}</b>
                      </span>
                    )}
                  {tab === 'pending' && company.pending && (
                    <div className="logos-meta">Suggested by {cachedUserName(company.pending.submitted_by) ?? company.pending.submitted_by} on {new Date(company.pending.submitted_at).toLocaleDateString()}</div>
                  )}
                </td>
                <td>
                  <span className="logos-symbols">
                    {company.symbols.map(symbol => (
                      <span key={symbol} className="logos-symbol">
                        {symbol}
                        {company.symbols.length > 1 && tab !== 'pending' && (
                          <button type="button" className="logos-unlink" disabled={busy} aria-label={`Unlink ${symbol}`} onClick={() => unlink(company, symbol)}>×</button>
                        )}
                      </span>
                    ))}
                  </span>
                </td>
                <td>
                  <span className="logos-actions">
                    {tab === 'pending' && <button type="button" className={buttonClass} disabled={busy} onClick={() => approve(company)}>Approve</button>}
                    <button type="button" className={buttonClass} disabled={busy} onClick={() => chooseImage(company.symbols[0])}>
                      {tab === 'pending' ? 'Replace' : tab === 'decided' ? 'Change logo' : 'Add logo'}
                    </button>
                    {tab !== 'pending' && <button type="button" className={buttonClass} disabled={busy} onClick={() => setEditingId(company.id)}>Rename</button>}
                    <button type="button" className={`${buttonClass} logos-danger`} disabled={busy} onClick={() => remove(company)}>
                      {tab === 'pending' ? 'Reject' : tab === 'decided' ? 'Remove logo' : confirmDeleteId === company.id ? 'Confirm delete' : 'Delete company'}
                    </button>
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

function RenameForm({ company, buttonClass, busy, onSave, onCancel }: {
  company: LogoCompany
  buttonClass: string
  busy: boolean
  onSave: (name: string) => void
  onCancel: () => void
}) {
  const [name, setName] = useState(company.name)
  return (
    <form className="logos-form" onSubmit={e => { e.preventDefault(); onSave(name) }}>
      <input aria-label="Company name" value={name} onChange={e => setName(e.target.value)} />
      <button type="submit" className={buttonClass} disabled={busy}>Save</button>
      <button type="button" className={buttonClass} onClick={onCancel}>Cancel</button>
    </form>
  )
}

// LinkForm picks the company a New symbol belongs to, from every company
// that has a logo decision (Decided or Removed).
function LinkForm({ symbol, buttonClass, busy, onLink, onCancel }: {
  symbol: string
  buttonClass: string
  busy: boolean
  onLink: (company: LogoCompany) => void
  onCancel: () => void
}) {
  const [choices, setChoices] = useState<LogoCompany[] | null>(null)
  const [chosenId, setChosenId] = useState('')
  useEffect(() => {
    let current = true
    void Promise.all([api.listLogoTab('decided'), api.listLogoTab('removed')]).then(([decided, removed]) => {
      if (!current) return
      const all = [...(decided.companies ?? []), ...(removed.companies ?? [])].sort((left, right) => left.name.localeCompare(right.name))
      setChoices(all)
      setChosenId(all[0]?.id ?? '')
    }, () => { if (current) setChoices([]) })
    return () => { current = false }
  }, [])
  const chosen = choices?.find(company => company.id === chosenId)
  return (
    <form className="logos-form" onSubmit={e => { e.preventDefault(); if (chosen) onLink(chosen) }}>
      {choices === null ? <span className="logos-empty">Loading companies…</span> : choices.length === 0
        ? <span>No companies yet; upload a logo instead.</span>
        : (
          <select aria-label={`Company for ${symbol}`} value={chosenId} onChange={e => setChosenId(e.target.value)}>
            {choices.map(company => <option key={company.id} value={company.id}>{company.name} ({company.symbols.join(', ')})</option>)}
          </select>
        )}
      <button type="submit" className={buttonClass} disabled={busy || !chosen}>Link</button>
      <button type="button" className={buttonClass} onClick={onCancel}>Cancel</button>
    </form>
  )
}
