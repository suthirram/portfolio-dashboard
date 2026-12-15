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
    <div className="currency-tabs" role="tablist" aria-label="Currency">
      {tabs.map(tab => {
        if (tab !== 'combined' && !hasData(stats.by_currency, tab)) return null
        return (
          <button
            key={tab}
            type="button"
            role="tab"
            aria-selected={tab === active}
            className={`currency-tab${tab === active ? ' active' : ''}`}
            onClick={() => onSelect(tab)}
          >
            {tab === 'combined' ? 'Combined' : tab}
          </button>
        )
      })}
    </div>
  )
}
