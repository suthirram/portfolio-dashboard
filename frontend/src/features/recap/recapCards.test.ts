import { describe, expect, it } from 'vitest'
import type { components } from '../../lib/api/schema.gen'
import { buildCards } from './recapCards'

type CurrencyRecap = components['schemas']['CurrencyRecap']

// ₹10,000 at year end, ₹1,000 invested this year, 10% XIRR.
const eligible: CurrencyRecap = {
  currency: 'INR', start_value: 8000, end_value: 10000, capital_deployed: 1000,
  trade_count: 2, new_holdings: 0, dividend_income: 0, realized_pnl: 0, xirr: 10,
}

const labels = (recap: CurrencyRecap, year = 2024) => buildCards(recap, year).map(card => card.label)
const sipCard = (recap: CurrencyRecap) => buildCards(recap, 2024).find(card => card.celebrate)

describe('buildCards SIP projection', () => {
  it('adds the teaser and SIP cards for an eligible currency, naming the recap year', () => {
    const cards = buildCards(eligible, 2024)
    const teaser = cards.find(card => card.kind === 'teaser')
    expect(teaser?.label).toBe('Your 2024 · a foundation')
    expect(teaser?.subLabel).toContain('as in 2024')
    const last = cards[cards.length - 1]
    expect(last.celebrate).toBe(true)
    expect(last.label).toBe('SIP ₹1.0K/yr · 20 years')
  })

  it('projects the year-end value plus the same yearly investment at the XIRR', () => {
    const points = sipCard(eligible)?.chartData ?? []
    expect(points).toHaveLength(20)
    // Year 1: 10,000 × 1.1 + 1,000.
    expect(points[0].value).toBeCloseTo(12000, 6)
    // Year 20: 10,000 × 1.1^20 + 1,000 × (1.1^20 − 1) / 0.1 ≈ 1,24,550.
    expect(points[19].value).toBeCloseTo(124550, 0)
    expect(sipCard(eligible)?.value).toBe('₹1.2L')
  })

  it.each([
    ['the combined view', { ...eligible, currency: 'combined' }],
    ['a zero XIRR', { ...eligible, xirr: 0 }],
    ['a negative XIRR', { ...eligible, xirr: -4 }],
    ['no XIRR', { ...eligible, xirr: null }],
    ['nothing invested this year', { ...eligible, capital_deployed: 0 }],
  ])('omits the teaser and SIP cards for %s', (_, recap) => {
    expect(sipCard(recap as CurrencyRecap)).toBeUndefined()
    expect(labels(recap as CurrencyRecap)).not.toContain('Your 2024 · a foundation')
  })
})
