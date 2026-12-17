// Glass gains the same tile as UI_2.0 (DD-020 D11): the company logo from
// the shared map, else the ticker letters.
import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { HoldingWithPrice } from '../../types'
import { LogoMapContext } from '../../lib/logos/LogoMapContext'
import HoldingsTable from './HoldingsTable'

const holding = {
  id: 'one', script: 'Jio Platforms', symbol: 'JPL.NS', currency: 'INR', stocks_owned: 5,
  avg_cost_price: 10, current_price: 12,
} as HoldingWithPrice

describe('HoldingsTable tile (glass)', () => {
  it('shows the company logo from the shared map', () => {
    const { container } = render(
      <LogoMapContext.Provider value={{ logos: { 'JPL.NS': { state: 'decided', media_id: 'abc' } }, refresh: async () => {}, register: () => {} }}>
        <HoldingsTable holdings={[holding]} loading={false} onEdit={() => {}} onDelete={() => {}} />
      </LogoMapContext.Provider>,
    )
    expect(container.querySelector('img[src="/api/media/abc"]')).not.toBeNull()
  })

  it('shows the ticker letters without a provider', () => {
    const { getByText } = render(<HoldingsTable holdings={[holding]} loading={false} onEdit={() => {}} onDelete={() => {}} />)
    expect(getByText('JPL')).toBeInTheDocument()
  })
})
