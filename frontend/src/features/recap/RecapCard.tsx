import type { CardProps } from './recapCards'
import AnimatedValue from './AnimatedValue'
import RecapGraphic from './RecapGraphic'

interface Props {
  card: CardProps
  position: 'past' | 'active' | 'future'
}

export default function RecapCard({ card, position }: Props) {
  const colorClass = card.color === 'gain' ? 'gain' : card.color === 'loss' ? 'loss' : card.color === 'gold' ? 'gold' : ''
  const tone = colorClass ? ` ${colorClass}` : ''
  const active = position === 'active'

  return (
    <div className={`recap-card ${position}`} data-index={card.index} aria-hidden={!active}>
      {/* Mount graphics only while active so their entrance animations replay. */}
      {card.kind && <div className="card-graphic">{active && <RecapGraphic kind={card.kind} metric={card.metric} />}</div>}
      <div className="card-label">{card.label}</div>
      <div className={`card-value${tone}${/\d/.test(card.value) ? '' : ' is-text'}`}>
        <AnimatedValue value={card.value} active={active} />
      </div>
      <div className={`card-accent-bar${tone}`} />
      <div className={`card-sublabel${tone}`}>{card.subLabel}</div>
      {card.chartData && card.chartData.length > 0 && (
        <CompoundChart data={card.chartData} />
      )}
    </div>
  )
}

function CompoundChart({ data }: { data: Array<{ year: number; value: number }> }) {
  const max = Math.max(...data.map(point => point.value), 1)
  const milestones = new Set([5, 10, 15, 20])
  return (
    <div className="compound-chart" aria-label="20-year compounding projection">
      <div className="comp-bars">
        {data.map((point, i) => (
          <div
            key={point.year}
            className={`comp-bar${milestones.has(point.year) ? ' milestone' : ''}`}
            style={{ height: `${(point.value / max) * 100}%`, animationDelay: `${0.35 + i * 0.03}s` }}
          />
        ))}
      </div>
      <div className="comp-axis">
        <span>Y1</span><span>Y5</span><span>Y10</span><span>Y15</span><span>Y20</span>
      </div>
    </div>
  )
}
