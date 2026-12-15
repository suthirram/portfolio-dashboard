import type { CardProps } from './recapCards'

interface Props {
  card: CardProps
  active: boolean
}

export default function RecapCard({ card, active }: Props) {
  const colorClass = card.color === 'gain' ? 'gain' : card.color === 'loss' ? 'loss' : card.color === 'gold' ? 'gold' : ''

  return (
    <div className={`recap-card${active ? ' active' : ''}`} data-index={card.index}>
      <div className="card-label">{card.label}</div>
      <div className={`card-value${colorClass ? ` ${colorClass}` : ''}`}>{card.value}</div>
      <div className={`card-accent-bar${colorClass ? ` ${colorClass}` : ''}`} />
      <div className={`card-sublabel${colorClass ? ` ${colorClass}` : ''}`}>{card.subLabel}</div>
      {card.chartData && card.chartData.length > 0 && (
        <CompoundChart data={card.chartData} />
      )}
    </div>
  )
}

function CompoundChart({ data }: { data: Array<{ year: number; value: number }> }) {
  const max = Math.max(...data.map(d => d.value), 1)
  const milestones = new Set([5, 10, 15, 20])
  return (
    <div className="compound-chart" aria-label="20-year compounding projection">
      <div className="comp-bars">
        {data.map(d => (
          <div
            key={d.year}
            className={`comp-bar${milestones.has(d.year) ? ' milestone' : ''}`}
            style={{ height: `${(d.value / max) * 100}%` }}
          />
        ))}
      </div>
      <div className="comp-axis">
        <span>Y1</span><span>Y5</span><span>Y10</span><span>Y15</span><span>Y20</span>
      </div>
    </div>
  )
}
