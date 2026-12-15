import { useState } from 'react'
import type { CSSProperties } from 'react'
import { useParams, useSearchParams, Link } from 'react-router-dom'
import { useRecapData } from './useRecapData'
import RecapCurrencyTabs from './RecapCurrencyTabs'
import RecapCarousel from './RecapCarousel'
import { buildCards } from './recapCards'
import './recap.css'

export default function RecapPage() {
  const { year } = useParams<{ year: string }>()
  const [searchParams] = useSearchParams()
  const yearNum = parseInt(year ?? '0', 10)
  const userId = searchParams.get('userId') ?? undefined
  const { data, loading, error } = useRecapData(yearNum, userId)
  const [activeCurrency, setActiveCurrency] = useState('combined')

  const handleTabSelect = (currency: string) => {
    setActiveCurrency(currency)
  }

  const cards = data?.by_currency?.[activeCurrency]
    ? buildCards(data.by_currency[activeCurrency], yearNum)
    : []

  return (
    <div style={overlay}>
      <div className="recap-page" style={container}>
        <div style={header}>
          <Link to="/transactions" style={backLink}>← Back</Link>
          <h1 style={title}>{yearNum} · Year in Review</h1>
        </div>
        {loading && (
          <div style={centred}>
            <span className="spinner" role="status" />
          </div>
        )}
        {error && (
          <div style={errBox}>{error}</div>
        )}
        {data && (
          <>
            <RecapCurrencyTabs
              stats={data}
              active={activeCurrency}
              onSelect={handleTabSelect}
            />
            <RecapCarousel key={activeCurrency} cards={cards} />
          </>
        )}
      </div>
    </div>
  )
}

const overlay: CSSProperties = {
  position: 'fixed', inset: 0, zIndex: 100,
  background: 'var(--bg-primary)', display: 'flex',
  overflowY: 'auto',
}
// margin: auto centres within the flex overlay but, unlike align-items:
// center, lets overflow grow downward so the header stays reachable.
const container: CSSProperties = {
  width: '100%', maxWidth: 600, padding: '32px 16px', margin: 'auto',
  display: 'flex', flexDirection: 'column', alignItems: 'center',
}
const header: CSSProperties = {
  width: '100%', display: 'flex', alignItems: 'center', gap: 16, marginBottom: 24,
}
const title: CSSProperties = {
  fontSize: 20, fontWeight: 700, margin: 0,
}
const backLink: CSSProperties = {
  fontSize: 13, color: 'var(--text-secondary)', textDecoration: 'none',
}
const centred: CSSProperties = { padding: 48 }
const errBox: CSSProperties = {
  padding: '12px 16px', borderRadius: 6, background: 'var(--red-bg, rgba(239,68,68,.1))',
  color: 'var(--red)', fontSize: 13,
}
