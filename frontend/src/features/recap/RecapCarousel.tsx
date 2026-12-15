import { useEffect, useState, useCallback } from 'react'
import type { CSSProperties } from 'react'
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
    return <div style={empty}>No data for this year</div>
  }

  const card = cards[index]

  return (
    <div style={wrap}>
      <div style={cardArea}>
        <RecapCard card={card} />
      </div>
      <div style={controls}>
        <button type="button" className="btn btn-sm" onClick={prev} disabled={index === 0} aria-label="Previous card">‹</button>
        <div style={dots}>
          {cards.map((_, i) => (
            <button
              key={i}
              type="button"
              onClick={() => setIndex(i)}
              aria-label={`Card ${i + 1}`}
              style={{ ...dot, background: i === index ? 'var(--accent)' : 'var(--border)' }}
            />
          ))}
        </div>
        <button type="button" className="btn btn-sm" onClick={next} disabled={index === cards.length - 1} aria-label="Next card">›</button>
      </div>
      <p style={hint}>{index + 1} / {cards.length} · arrow keys to navigate</p>
    </div>
  )
}

const wrap: CSSProperties = { display: 'flex', flexDirection: 'column', alignItems: 'center', width: '100%' }
const cardArea: CSSProperties = {
  width: '100%', maxWidth: 520, minHeight: 280,
  display: 'flex', alignItems: 'center', justifyContent: 'center',
}
const controls: CSSProperties = {
  display: 'flex', alignItems: 'center', gap: 16, marginTop: 24,
}
const dots: CSSProperties = { display: 'flex', gap: 6 }
const dot: CSSProperties = { width: 8, height: 8, borderRadius: '50%', border: 'none', cursor: 'pointer', padding: 0 }
const empty: CSSProperties = { padding: 48, color: 'var(--text-muted)', fontSize: 14, textAlign: 'center' }
const hint: CSSProperties = { fontSize: 11, color: 'var(--text-muted)', marginTop: 12 }
