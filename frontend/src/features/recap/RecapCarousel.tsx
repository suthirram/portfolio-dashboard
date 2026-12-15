import { useEffect, useState, useCallback } from 'react'
import type { CardProps } from './recapCards'
import RecapCard from './RecapCard'

interface Props {
  cards: CardProps[]
}

export default function RecapCarousel({ cards }: Props) {
  const [index, setIndex] = useState(0)

  const prev = useCallback(() => setIndex(i => Math.max(0, i - 1)), [])
  const next = useCallback(() => setIndex(i => Math.min(cards.length - 1, i + 1)), [cards.length])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft') prev()
      else if (e.key === 'ArrowRight') next()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [prev, next])

  if (cards.length === 0) {
    return <div style={{ padding: 48, color: 'var(--text-muted)', fontSize: 14, textAlign: 'center' }}>No data for this year</div>
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', width: '100%' }}>
      <div className="card-stage">
        {cards.map((card, i) => (
          <RecapCard key={i} card={card} active={i === index} />
        ))}
      </div>
      <div className="recap-controls">
        <button type="button" className="btn btn-sm" onClick={prev} disabled={index === 0} aria-label="Previous card">‹</button>
        <div className="recap-dots">
          {cards.map((_, i) => (
            <button
              key={i}
              type="button"
              onClick={() => setIndex(i)}
              aria-label={`Card ${i + 1}`}
              className={`recap-dot${i === index ? ' active' : ''}`}
            />
          ))}
        </div>
        <button type="button" className="btn btn-sm" onClick={next} disabled={index === cards.length - 1} aria-label="Next card">›</button>
      </div>
      <p className="recap-hint">{index + 1} / {cards.length} · arrow keys to navigate</p>
    </div>
  )
}
