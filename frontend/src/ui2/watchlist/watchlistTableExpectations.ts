import { expect } from 'vitest'
import { within } from '@testing-library/react'
import type { WatchlistItem } from '../../types'

// Rows that exercise the 52-week range meter, shared by the UI_2.0 and glass
// page tests so both tables are held to the same columns and meter rules.
export const rangeRows: WatchlistItem[] = [
  { symbol: 'LOW.NS', name: 'Near Low', held: false, currency: 'INR', price: 103, fifty_two_week_low: 100, fifty_two_week_high: 200, change_since_added_pct: 1 },
  { symbol: 'MID.NS', name: 'Mid Range', held: false, currency: 'INR', price: 150, fifty_two_week_low: 100, fifty_two_week_high: 200, change_since_added_pct: 2 },
  { symbol: 'HIGH.NS', name: 'Near High', held: false, currency: 'INR', price: 210, fifty_two_week_low: 100, fifty_two_week_high: 200, change_since_added_pct: 3 },
  { symbol: 'NONE.NS', name: 'No Range', held: false, currency: 'INR', price: 150 },
]

// expectWatchlistColumns (on the All tab): one Position column replaces Qty,
// Avg cost and P&L, and Since added is the last figure column, after it.
export function expectWatchlistColumns(table: HTMLElement) {
  const headers = within(table).getAllByRole('columnheader').map(header => header.textContent)
  expect(headers.slice(-4)).toEqual(['History', 'Position', 'Since added', 'Actions'])
}

// expectRangeMeters: every row with a range has a meter, only the rows within
// 5% of an end carry a tag, and a row without a range has none.
export function expectRangeMeters(table: HTMLElement) {
  const meterIn = (name: string) => {
    const row = within(table).getByRole('row', { name: new RegExp(name) })
    return within(row).queryByRole('img', { name: /52-week range/ })
  }
  expect(meterIn('Near Low')).toHaveAccessibleName('Price at 3% of its 52-week range, from low to high. Near the 52-week low')
  expect(meterIn('Near Low')).toHaveTextContent('Near low')
  expect(meterIn('Mid Range')).toHaveAccessibleName('Price at 50% of its 52-week range, from low to high')
  expect(meterIn('Mid Range')).toHaveTextContent('')
  expect(meterIn('Near High')).toHaveAccessibleName('Price at 100% of its 52-week range, from low to high. New 52-week high')
  expect(meterIn('Near High')).toHaveTextContent('New high')
  expect(meterIn('No Range')).toBeNull()
}
