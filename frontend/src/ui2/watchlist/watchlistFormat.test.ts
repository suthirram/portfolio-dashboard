import { describe, expect, it } from 'vitest'
import { rangePosition, watchlistCells } from './watchlistFormat'

describe('watchlistCells valuation ratios', () => {
  it('shows P/E and P/B to one decimal', () => {
    const cells = watchlistCells({ symbol: 'TCS.NS', name: 'TCS', held: false, pe: 17.386, pb: 7.542 })
    expect(cells.pe).toBe('17.4')
    expect(cells.pb).toBe('7.5')
  })

  it('shows a dash for a fund without P/E or P/B, never 0', () => {
    const cells = watchlistCells({ symbol: 'GOLDBEES.NS', name: 'Gold BeES', held: false })
    expect(cells.pe).toBe('—')
    expect(cells.pb).toBe('—')
  })

  it('shows P/B on its own when Yahoo has no P/E', () => {
    const cells = watchlistCells({ symbol: 'LOSS.NS', name: 'Loss Maker', held: false, pb: 1.2 })
    expect(cells.pe).toBe('—')
    expect(cells.pb).toBe('1.2')
  })
})

describe('rangePosition', () => {
  it('places the price between the 52-week low (0) and high (1)', () => {
    expect(rangePosition(150, 100, 200)).toEqual({ fraction: 0.5, near: null, beyond: false })
  })

  it('flags a price within 5% of the low, in price terms', () => {
    expect(rangePosition(105, 100, 200)?.near).toBe('low')
    expect(rangePosition(105.5, 100, 200)?.near).toBeNull()
  })

  it('flags a price within 5% of the high, in price terms', () => {
    expect(rangePosition(190, 100, 200)?.near).toBe('high')
    expect(rangePosition(189, 100, 200)?.near).toBeNull()
  })

  it('does not flag a wide-range stock that is still far from its low in money', () => {
    // 10% of a 100 → 1000 range is 190: far above the low, so no tag, though
    // the dot sits near the left of the track.
    const position = rangePosition(190, 100, 1000)
    expect(position?.near).toBeNull()
    expect(position?.fraction).toBeCloseTo(0.1)
  })

  it('picks the closer end when a narrow range is near both', () => {
    expect(rangePosition(101, 100, 104)?.near).toBe('low')
    expect(rangePosition(103, 100, 104)?.near).toBe('high')
  })

  it('marks a price past an end as a new low or high and clamps the dot', () => {
    expect(rangePosition(90, 100, 200)).toEqual({ fraction: 0, near: 'low', beyond: true })
    expect(rangePosition(210, 100, 200)).toEqual({ fraction: 1, near: 'high', beyond: true })
  })

  it('has no position without a price or a real range', () => {
    expect(rangePosition(null, 100, 200)).toBeNull()
    expect(rangePosition(150, undefined, 200)).toBeNull()
    expect(rangePosition(150, 100, null)).toBeNull()
    expect(rangePosition(100, 100, 100)).toBeNull()
    expect(rangePosition(150, 200, 100)).toBeNull()
    expect(rangePosition(150, 0, 200)).toBeNull()
  })
})
