import { useRef, useState, type ChangeEvent } from 'react'
import { api, ApiError } from '../../lib/api/client'
import { StockTile } from '../../components/StockIcon'
import { useLogo, useLogoRefresh } from '../../lib/logos/LogoMapContext'

// LogoField is the optional logo section of the holding Edit dialog (DD-020
// §6.3). It never touches the holding's own Save: every action is its own
// /api/logos call, and a failure shows here without blocking the dialog.
export default function LogoField({ symbol }: { symbol: string }) {
  const entry = useLogo(symbol)
  const refreshMap = useLogoRefresh()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const writing = useRef(false)
  const fileInput = useRef<HTMLInputElement>(null)

  // run performs one write at a time, then re-reads the logo map so the tile
  // and every other view update.
  const run = async (action: () => Promise<unknown>) => {
    if (writing.current) return
    writing.current = true
    setBusy(true)
    setError(null)
    try {
      await action()
      await refreshMap()
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : 'Could not update the logo')
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    const form = new FormData()
    form.append('image', file)
    void run(() => api.putLogo(symbol, form))
  }

  if (entry?.state === 'removed') return null

  const choose = (label: string) => (
    <button type="button" className="btn" disabled={busy} onClick={() => fileInput.current?.click()}>{label}</button>
  )

  let body
  if (entry?.state === 'decided') {
    body = <span>Set by the super admin.</span>
  } else if (entry?.state === 'pending' && entry.mine) {
    body = (
      <>
        <span>Awaiting review</span>
        {choose('Replace…')}
        <button type="button" className="btn" disabled={busy} onClick={() => void run(() => api.deleteLogo(symbol, 'pending'))}>Withdraw</button>
      </>
    )
  } else if (entry?.state === 'pending') {
    body = <span>A logo for this company is awaiting review.</span>
  } else {
    body = <>{choose('Choose image…')}</>
  }

  return (
    <div style={{ marginTop: 14 }}>
      <input ref={fileInput} type="file" accept="image/png,image/jpeg,image/webp" hidden onChange={onFile} aria-label="Logo image" />
      <div style={{ color: 'var(--text-secondary)', fontSize: 11, fontWeight: 500, textTransform: 'uppercase', letterSpacing: '0.05em', marginBottom: 5 }}>
        Logo (optional)
      </div>
      <div style={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 10, fontSize: 13 }}>
        <StockTile symbol={symbol} mediaId={entry?.media_id} />
        {body}
      </div>
      {error && <div role="alert" style={{ color: 'var(--red)', fontSize: 12, marginTop: 6 }}>{error}</div>}
    </div>
  )
}
