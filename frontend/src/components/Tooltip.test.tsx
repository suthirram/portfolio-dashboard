import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { Tooltip, placeTooltip } from './Tooltip'

const viewport = { width: 1280, height: 800 }
const tooltip = { width: 200, height: 100 }

describe('placeTooltip', () => {
  it('centres the tooltip above its trigger', () => {
    const trigger = { top: 400, bottom: 410, left: 600, width: 80 }
    expect(placeTooltip(trigger, tooltip, viewport)).toEqual({ top: 292, left: 540, side: 'above' })
  })

  it('goes below when the top of the window has no room', () => {
    const trigger = { top: 60, bottom: 70, left: 600, width: 80 }
    expect(placeTooltip(trigger, tooltip, viewport)).toEqual({ top: 78, left: 540, side: 'below' })
  })

  it('stays inside the window at either side', () => {
    expect(placeTooltip({ top: 400, bottom: 410, left: 0, width: 20 }, tooltip, viewport).left).toBe(8)
    expect(placeTooltip({ top: 400, bottom: 410, left: 1270, width: 10 }, tooltip, viewport).left).toBe(1072)
  })

  it('stays above when neither side fits, rather than below the window', () => {
    expect(placeTooltip({ top: 50, bottom: 760, left: 600, width: 80 }, tooltip, viewport).side).toBe('above')
  })
})

describe('Tooltip', () => {
  afterEach(() => { vi.useRealTimers() })

  const renderTooltip = () => render(<Tooltip content="Low ₹100"><span>meter</span></Tooltip>)
  const trigger = () => screen.getByText('meter').parentElement as HTMLElement

  it('shows on pointer over at once, with no browser title tooltip', () => {
    renderTooltip()
    expect(screen.queryByText('Low ₹100')).not.toBeInTheDocument()
    fireEvent.pointerEnter(trigger())
    expect(screen.getByText('Low ₹100')).toHaveClass('app-tooltip')
    expect(document.querySelector('[title]')).toBeNull()
  })

  it('stays while the pointer crosses onto it, and closes once it has left', () => {
    vi.useFakeTimers()
    renderTooltip()
    fireEvent.pointerEnter(trigger())
    fireEvent.pointerLeave(trigger())
    fireEvent.pointerEnter(trigger()) // back within the grace period
    act(() => { vi.advanceTimersByTime(500) })
    expect(screen.getByText('Low ₹100')).toBeInTheDocument()

    fireEvent.pointerLeave(trigger())
    act(() => { vi.advanceTimersByTime(500) })
    expect(screen.queryByText('Low ₹100')).not.toBeInTheDocument()
  })

  it('opens on focus and closes on Escape', () => {
    renderTooltip()
    fireEvent.focus(trigger())
    expect(screen.getByText('Low ₹100')).toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByText('Low ₹100')).not.toBeInTheDocument()
  })
})
