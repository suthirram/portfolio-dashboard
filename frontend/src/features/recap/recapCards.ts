import type { components } from '../../lib/api/schema.gen'

type CurrencyRecap = components['schemas']['CurrencyRecap']

export type GraphicKind =
  | 'portfolio' | 'invested' | 'trades' | 'dividends' | 'realized'
  | 'star' | 'watch' | 'xirr' | 'teaser'

export interface CardProps {
  index: number
  label: string
  value: string
  subLabel: string
  color?: 'gain' | 'loss' | 'neutral' | 'gold'
  kind?: GraphicKind
  metric?: number
  celebrate?: boolean
  chartData?: Array<{ year: number; value: number }>
}

function fmt(amount: number, currency: string): string {
  if (currency === 'EUR') {
    if (amount >= 1_000_000_000) return `€${(amount / 1_000_000_000).toFixed(2)}B`
    if (amount >= 1_000_000)     return `€${(amount / 1_000_000).toFixed(2)}M`
    if (amount >= 1_000)         return `€${(amount / 1_000).toFixed(1)}k`
    return `€${Math.round(amount).toLocaleString('en-US')}`
  }
  if (currency === 'USD') return `$${amount.toLocaleString('en-US', { maximumFractionDigits: 0 })}`
  if (amount >= 10000000) return `₹${(amount / 10000000).toFixed(2)} Cr`
  if (amount >= 100000) return `₹${(amount / 100000).toFixed(1)}L`
  if (amount >= 1000) return `₹${(amount / 1000).toFixed(1)}K`
  return `₹${Math.round(amount).toLocaleString('en-IN')}`
}

export function buildCards(recap: CurrencyRecap, year: number): CardProps[] {
  const cards: CardProps[] = []
  const cur = recap.currency === 'combined' ? 'INR' : (recap.currency ?? 'INR')

  if ((recap.start_value ?? 0) > 0 || (recap.end_value ?? 0) > 0) {
    const startVal = recap.start_value ?? 0
    const endVal = recap.end_value ?? 0
    const pct = startVal > 0 ? ((endVal - startVal) / startVal * 100) : 0
    cards.push({
      index: cards.length,
      label: 'Your portfolio',
      kind: 'portfolio',
      metric: pct,
      value: fmt(endVal, cur),
      subLabel: `${pct >= 0 ? '+' : ''}${pct.toFixed(1)}% since Jan 1`,
      color: pct >= 0 ? 'gain' : 'loss',
    })
  }

  if ((recap.capital_deployed ?? 0) > 0) {
    cards.push({
      index: cards.length,
      label: 'You invested',
      kind: 'invested',
      value: fmt(recap.capital_deployed!, cur),
      subLabel: (recap.trade_count ?? 0) > 0 ? `across ${recap.trade_count} trades` : 'this year',
      color: 'neutral',
    })
  }

  if ((recap.trade_count ?? 0) > 0) {
    cards.push({
      index: cards.length,
      label: 'Trades made',
      kind: 'trades',
      metric: recap.trade_count,
      value: String(recap.trade_count),
      subLabel: (recap.new_holdings ?? 0) > 0 ? `${recap.new_holdings} new holdings added` : 'buy + sell events',
      color: 'neutral',
    })
  }

  if ((recap.dividend_income ?? 0) > 0) {
    cards.push({
      index: cards.length,
      label: 'Dividends received',
      kind: 'dividends',
      value: fmt(recap.dividend_income!, cur),
      subLabel: 'passive income',
      color: 'gain',
    })
  }

  if ((recap.realized_pnl ?? 0) !== 0) {
    cards.push({
      index: cards.length,
      label: 'Realized gains',
      kind: 'realized',
      metric: recap.realized_pnl,
      value: fmt(Math.abs(recap.realized_pnl!), cur),
      subLabel: (recap.realized_pnl ?? 0) >= 0 ? 'booked profit' : 'booked loss',
      color: (recap.realized_pnl ?? 0) >= 0 ? 'gain' : 'loss',
    })
  }

  if (recap.best_performer?.script) {
    const best = recap.best_performer
    cards.push({
      index: cards.length,
      label: 'Star performer',
      kind: 'star',
      value: best.script!,
      subLabel: `${(best.pct_change ?? 0) >= 0 ? '+' : ''}${(best.pct_change ?? 0).toFixed(1)}% return`,
      color: 'gold',
    })
  }

  if (recap.worst_performer?.script && recap.worst_performer.script !== recap.best_performer?.script) {
    const worst = recap.worst_performer
    cards.push({
      index: cards.length,
      label: 'One to watch',
      kind: 'watch',
      value: worst.script!,
      subLabel: `${(worst.pct_change ?? 0).toFixed(1)}% return`,
      color: (worst.pct_change ?? 0) < 0 ? 'loss' : 'neutral',
    })
  }

  if (recap.xirr != null) {
    const yearsToDouble = recap.xirr > 0 ? Math.round(72 / recap.xirr) : null
    cards.push({
      index: cards.length,
      label: 'Your XIRR',
      kind: 'xirr',
      metric: recap.xirr,
      value: `${recap.xirr.toFixed(1)}%`,
      subLabel: yearsToDouble != null
        ? `annualised return · doubles in ~${yearsToDouble} yrs`
        : 'annualised return',
      color: recap.xirr >= 0 ? 'gain' : 'loss',
    })
  }

  if (recap.xirr != null && recap.xirr > 0 && (recap.end_value ?? 0) > 0) {
    const endVal = recap.end_value!
    cards.push({
      index: cards.length,
      label: 'If this continues · 20 years',
      value: fmt(endVal * Math.pow(1 + recap.xirr / 100, 20), cur),
      subLabel: 'illustrative · assumes rate holds',
      color: 'gain',
      chartData: Array.from({ length: 20 }, (_, i) => ({
        year: i + 1,
        value: endVal * Math.pow(1 + recap.xirr! / 100, i + 1),
      })),
    })
  }

  // Teaser + SIP projection — only for per-currency tabs (not combined),
  // only when XIRR is positive and there was new capital deployed this year.
  const showSip =
    recap.currency !== 'combined' &&
    recap.xirr != null &&
    recap.xirr > 0 &&
    (recap.capital_deployed ?? 0) > 0 &&
    (recap.end_value ?? 0) > 0

  if (showSip) {
    cards.push({
      index: cards.length,
      label: `Your ${year} · a foundation`,
      kind: 'teaser',
      value: 'Keep going →',
      subLabel:
        `Your investment journey does not end here. If you continue investing with the same discipline as in ${year}, every year compounds the last.`,
      color: 'neutral',
    })

    const rate = recap.xirr! / 100
    const annualSip = recap.capital_deployed!
    const presentValue = recap.end_value!
    const futureValue = (years: number) =>
      presentValue * Math.pow(1 + rate, years) + annualSip * (Math.pow(1 + rate, years) - 1) / rate
    cards.push({
      index: cards.length,
      label: `SIP ${fmt(annualSip, cur)}/yr · 20 years`,
      value: fmt(futureValue(20), cur),
      subLabel: `same annual investment at ${recap.xirr!.toFixed(1)}% XIRR`,
      color: 'gain',
      celebrate: true,
      chartData: Array.from({ length: 20 }, (_, i) => ({ year: i + 1, value: futureValue(i + 1) })),
    })
  }

  return cards
}
