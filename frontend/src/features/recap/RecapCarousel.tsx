import { useEffect, useRef, useState, useCallback } from 'react'
import type { CardProps } from './recapCards'
import RecapCard from './RecapCard'
import { MoneyPop } from './RecapGraphic'
import { playChampagnePop } from './champagnePop'

interface Props {
  cards: CardProps[]
}

// Where the incoming card's circular reveal starts, as % of the stage.
interface Origin { x: number; y: number }
const FROM_RIGHT: Origin = { x: 88, y: 50 }
const FROM_LEFT: Origin = { x: 12, y: 50 }

// Space on a focused control must press it, not toggle playback.
function isInteractive(target: EventTarget | null): boolean {
  return target instanceof HTMLElement &&
    (target.isContentEditable || !!target.closest('button, a, input, select, textarea, [role="button"], [role="tab"]'))
}

export default function RecapCarousel({ cards }: Props) {
  const [index, setIndex] = useState(0)
  // Hover and Space pause independently, so leaving the card never cancels a
  // keyboard pause.
  const [hoverPaused, setHoverPaused] = useState(false)
  const [keyPaused, setKeyPaused] = useState(false)
  const paused = hoverPaused || keyPaused
  const [origin, setOrigin] = useState<Origin>(FROM_RIGHT)
  const shellRef = useRef<HTMLDivElement>(null)
  const lastIndex = cards.length - 1

  const goTo = useCallback((target: number, from?: Origin) => {
    const clamped = Math.max(0, Math.min(lastIndex, target))
    if (clamped === index) return
    setOrigin(from ?? (clamped > index ? FROM_RIGHT : FROM_LEFT))
    setIndex(clamped)
  }, [index, lastIndex])

  const prev = useCallback((from?: Origin) => goTo(index - 1, from), [goTo, index])
  const next = useCallback((from?: Origin) => goTo(index + 1, from), [goTo, index])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft') prev()
      else if (e.key === 'ArrowRight') next()
      else if (e.key === ' ' && !isInteractive(e.target)) {
        e.preventDefault()
        setKeyPaused(wasPaused => !wasPaused)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [prev, next])

  // Pop + cash only when the final card is the SIP projection.
  const celebrate = index === lastIndex && !!cards[index]?.celebrate

  useEffect(() => {
    if (celebrate) playChampagnePop()
  }, [celebrate])

  if (cards.length === 0) {
    return <div className="recap-empty">No data for this year</div>
  }

  // Tap the left third to go back, anywhere else to go forward (story-style);
  // the next card reveals from the tap point.
  const onStageClick = (e: React.MouseEvent<HTMLDivElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    const from = {
      x: ((e.clientX - rect.left) / rect.width) * 100,
      y: ((e.clientY - rect.top) / rect.height) * 100,
    }
    if (e.clientX - rect.left < rect.width / 3) prev(from)
    else next(from)
  }

  // Tilt toward the pointer via CSS vars so mouse moves never re-render.
  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const shell = shellRef.current
    if (!shell || e.pointerType !== 'mouse') return
    const rect = shell.getBoundingClientRect()
    const offsetX = (e.clientX - rect.left) / rect.width - 0.5
    const offsetY = (e.clientY - rect.top) / rect.height - 0.5
    shell.style.setProperty('--tilt-x', `${offsetX * 8}deg`)
    shell.style.setProperty('--tilt-y', `${offsetY * -8}deg`)
    shell.style.setProperty('--glare-x', `${(offsetX + 0.5) * 100}%`)
    shell.style.setProperty('--glare-y', `${(offsetY + 0.5) * 100}%`)
  }
  const onPointerLeave = () => {
    setHoverPaused(false)
    shellRef.current?.style.setProperty('--tilt-x', '0deg')
    shellRef.current?.style.setProperty('--tilt-y', '0deg')
  }

  const tone = cards[index]?.color ?? 'neutral'

  return (
    <div className="recap-carousel">
      <div
        ref={shellRef}
        className={`recap-shell tone-${tone}${paused ? ' is-paused' : ''}`}
        onMouseEnter={() => setHoverPaused(true)}
        onPointerMove={onPointerMove}
        onPointerLeave={onPointerLeave}
      >
        <div className="recap-orb orb-one" aria-hidden="true" />
        <div className="recap-orb orb-two" aria-hidden="true" />
        <div className="recap-orb orb-three" aria-hidden="true" />
        <div className="recap-glare" aria-hidden="true" />
        <div className="story-bars" role="progressbar" aria-valuemin={1} aria-valuemax={cards.length} aria-valuenow={index + 1}>
          {cards.map((_, i) => (
            <div key={i} className="story-bar">
              <div
                // Remount on index change so the fill animation restarts from 0.
                key={i === index ? `active-${index}` : 'idle'}
                className={`story-bar-fill${i < index ? ' done' : i === index ? ' running' : ''}`}
                onAnimationEnd={i === index && index < lastIndex ? () => next() : undefined}
              />
            </div>
          ))}
        </div>
        <div className="recap-shell-head" aria-hidden="true">
          <span className="recap-counter">{String(index + 1).padStart(2, '0')}<span> / {String(cards.length).padStart(2, '0')}</span></span>
          <span className={`recap-live${paused ? ' is-paused' : ''}`}>{paused ? 'Paused' : 'Playing'}</span>
        </div>
        <div className="card-stage" onClick={onStageClick}
          style={{ '--rx': `${origin.x}%`, '--ry': `${origin.y}%` } as React.CSSProperties}>
          {cards.map((card, i) => (
            <RecapCard key={i} card={card} position={i < index ? 'past' : i === index ? 'active' : 'future'} />
          ))}
        </div>
        {celebrate && <MoneyPop />}
      </div>
      <div className="recap-controls">
        <button type="button" className="recap-nav" onClick={() => prev()} disabled={index === 0} aria-label="Previous card">‹</button>
        <div className="recap-dots">
          {cards.map((_, i) => (
            <button
              key={i}
              type="button"
              onClick={() => goTo(i)}
              aria-label={`Card ${i + 1}`}
              className={`recap-dot${i === index ? ' active' : ''}`}
            />
          ))}
        </div>
        <button type="button" className="recap-nav" onClick={() => next()} disabled={index === lastIndex} aria-label="Next card">›</button>
      </div>
      <p className="recap-hint">{index + 1} / {cards.length} · {paused ? 'paused' : 'auto-plays'} · hover or space to pause</p>
    </div>
  )
}
