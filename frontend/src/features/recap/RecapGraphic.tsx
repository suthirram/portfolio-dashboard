import type { CSSProperties } from 'react'
import type { GraphicKind } from './recapCards'

type VarStyle = CSSProperties & Record<`--${string}`, string | number>

// Deterministic spread so particles look scattered but don't jump between renders.
const spread = (i: number, seed: number) => {
  const hashed = Math.sin(i * 12.9898 + seed * 78.233) * 43758.5453
  return hashed - Math.floor(hashed)
}

export default function RecapGraphic({ kind, metric = 0 }: { kind: GraphicKind; metric?: number }) {
  switch (kind) {
    case 'portfolio': return <GrowthLine rising={metric >= 0} />
    case 'invested': return <CoinStack />
    case 'trades': return <TradeDots count={Math.min(Math.max(Math.round(metric), 1), 48)} />
    case 'dividends': return <CoinRain />
    case 'realized': return <Chevrons rising={metric >= 0} />
    case 'star': return <StarBurst />
    case 'watch': return <Radar />
    case 'xirr': return <Gauge pct={metric} />
    case 'teaser': return <JourneyPath />
  }
}

function GrowthLine({ rising }: { rising: boolean }) {
  const line = rising
    ? 'M6 78 C 40 74, 52 52, 82 58 S 128 34, 156 40 S 204 12, 234 10'
    : 'M6 14 C 40 18, 52 40, 82 34 S 128 58, 156 52 S 204 76, 234 80'
  return (
    <svg className="rg rg-growth" viewBox="0 0 240 90" aria-hidden="true">
      <defs>
        <linearGradient id="rg-growth-fill" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" style={{ stopColor: 'var(--tone)', stopOpacity: 0.45 }} />
          <stop offset="100%" style={{ stopColor: 'var(--tone)', stopOpacity: 0 }} />
        </linearGradient>
      </defs>
      <path className="rg-growth-area" d={`${line} L234 90 L6 90 Z`} fill="url(#rg-growth-fill)" />
      <path className="rg-draw" d={line} pathLength={1} />
      <circle className="rg-growth-dot" cx="234" cy={rising ? 10 : 80} r="5" />
    </svg>
  )
}

function CoinStack() {
  return (
    <svg className="rg rg-coins" viewBox="0 0 240 90" aria-hidden="true">
      {[0, 1, 2, 3, 4, 5].map(level => (
        <g key={level} className="rg-coin" style={{ animationDelay: `${0.15 + level * 0.12}s` } as VarStyle}>
          <ellipse cx="120" cy={78 - level * 11} rx="34" ry="9" />
          <ellipse className="rg-coin-top" cx="120" cy={74 - level * 11} rx="34" ry="9" />
        </g>
      ))}
    </svg>
  )
}

function TradeDots({ count }: { count: number }) {
  const perRow = 12
  return (
    <svg className="rg rg-dots" viewBox="0 0 240 90" aria-hidden="true">
      {Array.from({ length: count }, (_, i) => (
        <circle key={i} cx={21 + (i % perRow) * 18} cy={14 + Math.floor(i / perRow) * 18} r="6"
          style={{ animationDelay: `${0.1 + i * 0.035}s` }} />
      ))}
    </svg>
  )
}

function CoinRain() {
  return (
    <div className="rg rg-rain" aria-hidden="true">
      {Array.from({ length: 9 }, (_, i) => (
        <span key={i} style={{
          '--x': `${8 + spread(i, 3) * 84}%`,
          '--delay': `${spread(i, 7) * 1.6}s`,
          '--dur': `${1.6 + spread(i, 11) * 1.2}s`,
        } as VarStyle} />
      ))}
    </div>
  )
}

function Chevrons({ rising }: { rising: boolean }) {
  return (
    <svg className={`rg rg-chevrons${rising ? '' : ' falling'}`} viewBox="0 0 240 90" aria-hidden="true">
      {[0, 1, 2].map(step => (
        <path key={step} d={`M92 ${62 - step * 18} L120 ${40 - step * 18} L148 ${62 - step * 18}`}
          style={{ animationDelay: `${step * 0.18}s` }} />
      ))}
    </svg>
  )
}

function StarBurst() {
  return (
    <div className="rg rg-star" aria-hidden="true">
      <div className="rg-rays" />
      <svg viewBox="0 0 24 24" className="rg-star-icon">
        <path d="M12 2l2.9 6.6 7.1.6-5.4 4.7 1.6 7L12 17.3 5.8 20.9l1.6-7L2 9.2l7.1-.6z" />
      </svg>
      <Confetti />
    </div>
  )
}

function Radar() {
  return (
    <div className="rg rg-radar" aria-hidden="true">
      <span /><span /><span />
      <i />
    </div>
  )
}

function Gauge({ pct }: { pct: number }) {
  const fill = Math.max(0, Math.min(1, Math.abs(pct) / 40))
  return (
    <svg className="rg rg-gauge" viewBox="0 0 240 100" aria-hidden="true">
      <defs>
        <linearGradient id="rg-gauge-grad" x1="0" y1="0" x2="1" y2="0">
          <stop offset="0%" style={{ stopColor: 'var(--tone)' }} />
          <stop offset="100%" style={{ stopColor: 'var(--tone-2)' }} />
        </linearGradient>
      </defs>
      <path className="rg-gauge-track" d="M40 92 A80 80 0 0 1 200 92" pathLength={1} />
      <path className="rg-gauge-fill" d="M40 92 A80 80 0 0 1 200 92" pathLength={1}
        style={{ '--fill': fill } as VarStyle} />
    </svg>
  )
}

function JourneyPath() {
  const route = 'M10 80 C 60 80, 70 20, 120 40 S 190 70, 230 12'
  return (
    <div className="rg rg-journey" aria-hidden="true">
      <svg viewBox="0 0 240 90">
        <path className="rg-draw rg-dashed" d={route} pathLength={1} />
      </svg>
      <span className="rg-traveller" style={{ offsetPath: `path('${route}')` }} />
      <Confetti />
    </div>
  )
}

function Confetti() {
  return (
    <div className="rg-confetti" aria-hidden="true">
      {Array.from({ length: 28 }, (_, i) => {
        const angle = spread(i, 5) * Math.PI * 2
        const distance = 70 + spread(i, 13) * 110
        return (
          <span key={i} style={{
            '--tx': `${Math.cos(angle) * distance}px`,
            '--ty': `${Math.sin(angle) * distance - 30}px`,
            '--rot': `${spread(i, 17) * 720 - 360}deg`,
            '--delay': `${spread(i, 19) * 0.25}s`,
          } as VarStyle} className={`c${i % 3}`} />
        )
      })}
    </div>
  )
}

const MONEY = ['💸', '💵', '💰', '🤑', '💶', '💵']

// Party-popper shot: cash fires once from the bottom-left corner, arcs up and
// across the card, then falls away.
export function MoneyPop() {
  return (
    <div className="money-pop" aria-hidden="true">
      {Array.from({ length: 24 }, (_, i) => (
        <span key={i} style={{
          '--tx': `${160 + spread(i, 3) * 300}px`,
          '--peak': `${240 + spread(i, 7) * 220}px`,
          '--spin': `${(spread(i, 11) - 0.5) * 900}deg`,
          '--size': `${20 + spread(i, 13) * 14}px`,
          '--dur': `${1.7 + spread(i, 17) * 0.8}s`,
          '--delay': `${spread(i, 19) * 0.18}s`,
        } as VarStyle}>
          <i>{MONEY[i % MONEY.length]}</i>
        </span>
      ))}
    </div>
  )
}
