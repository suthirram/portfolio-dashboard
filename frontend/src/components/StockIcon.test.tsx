import { describe, expect, it } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import type { LogoEntry } from '../lib/api/client'
import { LogoMapContext } from '../lib/logos/LogoMapContext'
import { StockIcon } from './StockIcon'

const withMap = (logos: Record<string, LogoEntry>, ui: ReactNode) =>
  render(<LogoMapContext.Provider value={{ logos, refresh: async () => {}, register: () => {} }}>{ui}</LogoMapContext.Provider>)

describe('StockIcon', () => {
  it('shows the logo when the map has one, matching the symbol in any case', () => {
    const { container } = withMap({ 'JPL.NS': { state: 'decided', media_id: 'abc' } }, <StockIcon symbol="jpl.ns" />)
    expect(container.querySelector('img')?.getAttribute('src')).toBe('/api/media/abc')
  })

  it('shows the ticker letters when the map has no entry', () => {
    withMap({}, <StockIcon symbol="HDFCBANK.NS" />)
    expect(screen.getByText('HDFC')).toBeInTheDocument()
  })

  it('shows letters for a removed logo', () => {
    const { container } = withMap({ 'TCS.NS': { state: 'removed' } }, <StockIcon symbol="TCS.NS" />)
    expect(container.querySelector('img')).toBeNull()
    expect(screen.getByText('TCS')).toBeInTheDocument()
  })

  it('falls back to letters when the image fails to load', () => {
    const { container } = withMap({ 'TCS.NS': { state: 'decided', media_id: 'gone' } }, <StockIcon symbol="TCS.NS" />)
    fireEvent.error(container.querySelector('img')!)
    expect(screen.getByText('TCS')).toBeInTheDocument()
  })
})
