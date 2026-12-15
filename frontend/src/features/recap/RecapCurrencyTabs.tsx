import type { CSSProperties } from 'react'
import type { components } from '../../lib/api/schema.gen'

type RecapResponse = components['schemas']['RecapResponse']

interface Props {
  stats: RecapResponse
  active: string
  onSelect: (currency: string) => void
}

function hasData(byCurrency: RecapResponse['by_currency'], key: string): boolean {
  const recap = byCurrency?.[key]
  if (!recap) return false
  return (recap.start_value ?? 0) > 0 || (recap.end_value ?? 0) > 0 ||
    (recap.capital_deployed ?? 0) > 0 || (recap.trade_count ?? 0) > 0
}

export default function RecapCurrencyTabs({ stats, active, onSelect }: Props) {
  const tabs = ['combined', ...(stats.currencies ?? [])]

  return (
    <div style={bar} role="tablist">
      {tabs.map(tab => {
        if (tab !== 'combined' && !hasData(stats.by_currency, tab)) return null
        return (
          <button
            key={tab}
            role="tab"
            type="button"
            aria-selected={tab === active}
            onClick={() => onSelect(tab)}
            style={{ ...tabBtn, ...(tab === active ? activeTabBtn : {}) }}
          >
            {tab === 'combined' ? 'Combined' : tab}
          </button>
        )
      })}
    </div>
  )
}

const bar: CSSProperties = {
  display: 'flex', gap: 4, padding: '0 0 16px',
}
const tabBtn: CSSProperties = {
  padding: '6px 16px', borderRadius: 999, border: '1px solid var(--border)',
  background: 'transparent', cursor: 'pointer', fontSize: 13, fontWeight: 500,
  color: 'var(--text-secondary)',
}
const activeTabBtn: CSSProperties = {
  background: 'var(--accent)', border: '1px solid var(--accent)', color: '#fff',
}
