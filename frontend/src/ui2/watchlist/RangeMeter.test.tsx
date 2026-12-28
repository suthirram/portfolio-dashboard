import { describe, expect, it } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { RangeMeter } from './RangeMeter'
import { rangePosition } from './watchlistFormat'

const range = { low: '₹100.00', high: '₹200.00' }

describe('RangeMeter', () => {
  it('shows the figures behind the dot in the app tooltip on hover', () => {
    render(<RangeMeter position={rangePosition(195, 100, 200)} range={range} price="₹195.00" />)
    const meter = screen.getByRole('img', { name: /52-week range/ })
    expect(meter).not.toHaveAttribute('title')
    fireEvent.pointerEnter(meter.parentElement as HTMLElement)
    const tooltip = document.querySelector('.app-tooltip') as HTMLElement
    expect(tooltip).toHaveTextContent('Low₹100.00')
    expect(tooltip).toHaveTextContent('High₹200.00')
    expect(tooltip).toHaveTextContent('Now₹195.00')
    expect(tooltip).toHaveTextContent('95% from the low')
    expect(tooltip).toHaveTextContent('Near the 52-week high')
  })

  it('leaves out the near-end note in the middle of the range', () => {
    render(<RangeMeter position={rangePosition(150, 100, 200)} range={range} price="₹150.00" />)
    fireEvent.pointerEnter(screen.getByRole('img', { name: /52-week range/ }).parentElement as HTMLElement)
    expect(document.querySelector('.app-tooltip')).not.toHaveTextContent('52-week high')
    expect(document.querySelector('.app-tooltip')).not.toHaveTextContent('52-week low')
  })

  it('gives the settle animation the dot\'s final position', () => {
    render(<RangeMeter position={rangePosition(150, 100, 200)} range={range} price="₹150.00" />)
    const dot = document.querySelector('.range-meter-dot') as HTMLElement
    expect(dot.style.getPropertyValue('--meter-at')).toBe('50%')
    expect(dot.style.left).toBe('var(--meter-at)')
  })

  it('draws nothing without a range', () => {
    const { container } = render(<RangeMeter position={null} range={range} price="₹150.00" />)
    expect(container).toBeEmptyDOMElement()
  })
})
