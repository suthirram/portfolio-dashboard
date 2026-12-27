import { describe, expect, it } from 'vitest'
import type { WatchlistItem } from '../../types'
import { filterByTab, parseTab, tabCounts } from './watchlistTabs'
import { formatSignedPct, rangeLines, sparklinePoints } from './watchlistFormat'

const item = (symbol: string, held: boolean): WatchlistItem => ({ symbol, name: symbol, held })
const list = [item('TCS.NS', true), item('AAPL', false), item('INFY.NS', false)]

describe('watchlist tabs', () => {
  it('Holdings keeps the held symbols and Nil the rest', () => {
    expect(filterByTab(list, 'holdings').map(row => row.symbol)).toEqual(['TCS.NS'])
    expect(filterByTab(list, 'nil').map(row => row.symbol)).toEqual(['AAPL', 'INFY.NS'])
    expect(filterByTab(list, 'all')).toHaveLength(3)
  })

  it('counts every tab from the one list', () => {
    expect(tabCounts(list)).toEqual({ all: 3, holdings: 1, nil: 2 })
  })

  it('reads an unknown ?tab= as All', () => {
    expect(parseTab('holdings')).toBe('holdings')
    expect(parseTab('nil')).toBe('nil')
    expect(parseTab('bogus')).toBe('all')
    expect(parseTab(null)).toBe('all')
  })
})

describe('watchlist formatting', () => {
  it('signs a change and shows a dash when there is none', () => {
    expect(formatSignedPct(4)).toBe('+4.0%')
    expect(formatSignedPct(-2.5)).toBe('−2.5%')
    expect(formatSignedPct(0)).toBe('0.0%')
    expect(formatSignedPct(undefined)).toBe('—')
  })

  it('draws nothing for fewer than two closes and a line otherwise', () => {
    expect(sparklinePoints([100], 96, 28)).toBe('')
    const points = sparklinePoints([100, 110, 105], 96, 28).split(' ')
    expect(points).toHaveLength(3)
    // The highest close sits at the top edge, the lowest at the bottom.
    expect(points[1].split(',')[1]).toBe('1.0')
    expect(points[0].split(',')[1]).toBe('27.0')
  })
})

describe('range rows', () => {
  it('splits a range into a high row and a low row, with a dash for a missing end', () => {
    expect(rangeLines(3150, 3250, 'INR')).toEqual({ high: '₹3,250.00', low: '₹3,150.00' })
    expect(rangeLines(undefined, 3250, 'INR')).toEqual({ high: '₹3,250.00', low: '—' })
    expect(rangeLines(undefined, undefined, 'INR')).toEqual({ high: '—', low: '—' })
  })
})
