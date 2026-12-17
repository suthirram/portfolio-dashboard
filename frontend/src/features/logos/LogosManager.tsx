import { useCallback, useEffect, useRef, useState, type ChangeEvent } from 'react'
import { api, ApiError, type LogoCompany, type LogoNewSymbol, type LogoState } from '../../lib/api/client'
import { useLogoRefresh } from '../../lib/logos/LogoMapContext'
import { StockTile } from '../../components/StockIcon'
import './logos.css'

const TABS: Array<[LogoState, string]> = [['new', 'New'], ['decided', 'Decided'], ['removed', 'Removed']]

// LogosManager is the super admin's Logos page body (DD-020 §6.4), shared by
// both UIs; buttonClass is the host UI's button style. Every action is one
// /api/logos call and its label says what it does: the backend steps a
// DELETE down by state (Remove logo on Decided, Delete company on Removed).
export function LogosManager({ buttonClass = 'btn' }: { buttonClass?: string }) {
  const [tab, setTab] = useState<LogoState>('new')
  const [companies, setCompanies] = useState<LogoCompany[]>([])
  const [newSymbols, setNewSymbols] = useState<LogoNewSymbol[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const uploadSymbol = useRef<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const refreshMap = useLogoRefresh()

  const load = useCallback(async (state: LogoState) => {
    setLoading(true)
    setError(null)
    try {
      const listing = await api.listLogoTab(state)
      setCompanies(listing.companies ?? [])
      setNewSymbols(listing.new_symbols ?? [])
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : 'Could not load logos')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { void load(tab) }, [tab, load])

  // run performs one write, then reloads the tab and the shared logo map so
  // every tile updates at once.
  const run = async (action: () => Promise<unknown>) => {
    setError(null)
    try {
      await action()
      await Promise.all([load(tab), refreshMap()])
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : 'Action failed')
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

  const saveDetails = (company: LogoCompany, name: string, symbols: string) => {
    const form = new FormData()
    form.append('name', name)
    symbols.split(',').map(symbol => symbol.trim()).filter(Boolean).forEach(symbol => form.append('symbols', symbol))
    setEditingId(null)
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
    void run(() => api.deleteLogo(company.symbols[0]))
  }

  const selectTab = (state: LogoState) => {
    setEditingId(null)
    setConfirmDeleteId(null)
    setTab(state)
  }

  return (
    <div className="logos-manager">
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
            <thead><tr><th scope="col">Symbol</th><th scope="col">Holders</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead>
            <tbody>
              {newSymbols.map(row => (
                <tr key={row.symbol}>
                  <td><span className="logos-who"><StockTile symbol={row.symbol} />{row.symbol}</span></td>
                  <td>{row.holders}</td>
                  <td><span className="logos-actions"><button type="button" className={buttonClass} onClick={() => chooseImage(row.symbol)}>Upload logo</button></span></td>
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
                <td><span className="logos-who"><StockTile symbol={company.symbols[0]} mediaId={company.media_id} /><b>{company.name}</b></span></td>
                <td>{editingId === company.id
                  ? <DetailsForm company={company} buttonClass={buttonClass}
                      onSave={(name, symbols) => saveDetails(company, name, symbols)} onCancel={() => setEditingId(null)} />
                  : company.symbols.join(' · ')}</td>
                <td>
                  <span className="logos-actions">
                    <button type="button" className={buttonClass} onClick={() => chooseImage(company.symbols[0])}>{tab === 'decided' ? 'Change logo' : 'Add logo'}</button>
                    <button type="button" className={buttonClass} onClick={() => setEditingId(company.id)}>Edit</button>
                    <button type="button" className={`${buttonClass} logos-danger`} onClick={() => remove(company)}>
                      {tab === 'decided' ? 'Remove logo' : confirmDeleteId === company.id ? 'Confirm delete' : 'Delete company'}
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

function DetailsForm({ company, buttonClass, onSave, onCancel }: {
  company: LogoCompany
  buttonClass: string
  onSave: (name: string, symbols: string) => void
  onCancel: () => void
}) {
  const [name, setName] = useState(company.name)
  const [symbols, setSymbols] = useState(company.symbols.join(', '))
  return (
    <form className="logos-form" onSubmit={e => { e.preventDefault(); onSave(name, symbols) }}>
      <input aria-label="Company name" value={name} onChange={e => setName(e.target.value)} />
      <input aria-label="Symbols, comma separated" value={symbols} onChange={e => setSymbols(e.target.value)} />
      <button type="submit" className={buttonClass}>Save</button>
      <button type="button" className={buttonClass} onClick={onCancel}>Cancel</button>
    </form>
  )
}
