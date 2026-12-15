import { useEffect, useState, useCallback } from 'react'
import type { CardProps } from './recapCards'
import RecapCard from './RecapCard'

interface Props {
  cards: CardProps[]
}

export default function RecapCarousel({ cards }: Props) {
  const [index, setIndex] = useState(0)
  const [paused, setPaused] = useState(false)
  const lastIndex = cards.length - 1

  const prev = useCallback(() => setIndex(current => Math.max(0, current - 1)), [])
  const next = useCallback(() => setIndex(current => Math.min(lastIndex, current + 1)), [lastIndex])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft') prev()
      else if (e.key === 'ArrowRight') next()
      else if (e.key === ' ') {
        e.preventDefault()
        setPaused(wasPaused => !wasPaused)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [prev, next])

  if (cards.length === 0) {
    return <div className="recap-empty">No data for this year</div>
  }

  // Tap the left third to go back, anywhere else to go forward (story-style).
  const onStageClick = (e: React.MouseEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    if (e.clientX - rect.left < rect.width / 3) prev()
    else next()
  }

  const tone = cards[index]?.color ?? 'neutral'

  return (
    <div className="recap-carousel">
      <div
        className={`recap-shell tone-${tone}${paused ? ' is-paused' : ''}`}
        onMouseEnter={() => setPaused(true)}
        onMouseLeave={() => setPaused(false)}
      >
        <div className="recap-orb orb-one" aria-hidden="true" />
        <div className="recap-orb orb-two" aria-hidden="true" />
        <div className="recap-orb orb-three" aria-hidden="true" />
        <div className="story-bars" role="progressbar" aria-valuemin={1} aria-valuemax={cards.length} aria-valuenow={index + 1}>
          {cards.map((_, i) => (
            <div key={i} className="story-bar">
              <div
                // Remount on index change so the fill animation restarts from 0.
                key={i === index ? `active-${index}` : 'idle'}
                className={`story-bar-fill${i < index ? ' done' : i === index ? ' running' : ''}`}
                onAnimationEnd={i === index && index < lastIndex ? next : undefined}
              />
            </div>
          ))}
        </div>
        <div className="recap-shell-head" aria-hidden="true">
          <span className="recap-counter">{String(index + 1).padStart(2, '0')}<span> / {String(cards.length).padStart(2, '0')}</span></span>
          <span className={`recap-live${paused ? ' is-paused' : ''}`}>{paused ? 'Paused' : 'Playing'}</span>
        </div>
        <div className="card-stage" onClick={onStageClick}>
          {cards.map((card, i) => (
            <RecapCard key={i} card={card} position={i < index ? 'past' : i === index ? 'active' : 'future'} />
          ))}
        </div>
      </div>
      <div className="recap-controls">
        <button type="button" className="recap-nav" onClick={prev} disabled={index === 0} aria-label="Previous card">‹</button>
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
        <button type="button" className="recap-nav" onClick={next} disabled={index === lastIndex} aria-label="Next card">›</button>
      </div>
      <p className="recap-hint">{index + 1} / {cards.length} · {paused ? 'paused' : 'auto-plays'} · hover or space to pause</p>
    </div>
  )
}
