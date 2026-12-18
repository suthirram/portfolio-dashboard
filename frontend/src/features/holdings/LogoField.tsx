import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { api, ApiError } from '../../lib/api/client'
import { StockTile } from '../../components/StockIcon'
import { useLogo, useLogoRefresh } from '../../lib/logos/LogoMapContext'

const LOGO_TYPES = ['image/png', 'image/jpeg', 'image/webp']

// LogoField is the optional logo section of the holding Edit dialog (DD-020
// §6.3). It never touches the holding's own Save: every action is its own
// /api/logos call, and a failure shows here without blocking the dialog. A
// chosen image is only staged, with a preview, until Upload is pressed, so
// cancelling the edit never leaves a suggestion behind.
export default function LogoField({ symbol }: { symbol: string }) {
  const entry = useLogo(symbol)
  const refreshMap = useLogoRefresh()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [staged, setStaged] = useState<File | null>(null)
  const [previewUrl, setPreviewUrl] = useState<string | null>(null)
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

  // The preview URL lives only as long as the staged file.
  useEffect(() => {
    if (!staged) { setPreviewUrl(null); return }
    const url = URL.createObjectURL(staged)
    // Only a blob: URL we just minted is ever shown, never a value read back
    // from the DOM.
    setPreviewUrl(url.startsWith('blob:') ? url : null)
    return () => URL.revokeObjectURL(url)
  }, [staged])

  const onFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    // The picker's accept list is only a hint; the server still decides.
    if (!LOGO_TYPES.includes(file.type)) {
      setError('Choose a PNG, JPEG or WebP image')
      return
    }
    setError(null)
    setStaged(file)
  }

  const upload = () => {
    if (!staged) return
    const form = new FormData()
    form.append('image', staged)
    void run(async () => {
      await api.putLogo(symbol, form)
      setStaged(null)
    })
  }

  if (entry?.state === 'removed') return null

  const choose = (label: string) => (
    <button type="button" className="btn" disabled={busy} onClick={() => fileInput.current?.click()}>{label}</button>
  )

  let body
  if (staged) {
    body = (
      <>
        {previewUrl && <img src={previewUrl} alt="Logo preview" width={28} height={28} style={{ objectFit: 'contain', borderRadius: 6 }} />}
        <span>{staged.name}</span>
        <button type="button" className="btn" disabled={busy} onClick={upload}>Upload</button>
        <button type="button" className="btn" disabled={busy} onClick={() => setStaged(null)}>Cancel</button>
      </>
    )
  } else if (entry?.state === 'decided') {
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
      <input ref={fileInput} type="file" accept={LOGO_TYPES.join(',')} hidden onChange={onFile} aria-label="Logo image" />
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
