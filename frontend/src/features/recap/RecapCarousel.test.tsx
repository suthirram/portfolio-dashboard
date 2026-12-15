import { describe, expect, it, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { CardProps } from './recapCards'

const mockPop = vi.hoisted(() => ({ playChampagnePop: vi.fn() }))
vi.mock('./champagnePop', () => mockPop)

import RecapCarousel from './RecapCarousel'

const card = (index: number, label: string, extra: Partial<CardProps> = {}): CardProps =>
  ({ index, label, value: `₹${index + 1}.0K`, subLabel: 'sub', color: 'neutral', ...extra })

const threeCards = [card(0, 'First'), card(1, 'Second'), card(2, 'Third')]

const activeLabel = () => document.querySelector('.recap-card.active .card-label')?.textContent
const runningFill = () => document.querySelector('.story-bar-fill.running') as HTMLElement
const shell = () => document.querySelector('.recap-shell') as HTMLElement

// jsdom has no AnimationEvent, so React listens for the prefixed name; fire
// both so the progress segment "finishes" either way (React handles one).
const finishSegment = () => {
  const fill = runningFill()
  fireEvent.animationEnd(fill)
  fireEvent(fill, new Event('webkitAnimationEnd', { bubbles: true }))
}

describe('RecapCarousel', () => {
  beforeEach(() => mockPop.playChampagnePop.mockReset())

  it('advances when the active progress segment finishes and stops on the last card', () => {
    render(<RecapCarousel cards={threeCards} />)
    expect(activeLabel()).toBe('First')

    finishSegment()
    expect(activeLabel()).toBe('Second')

    finishSegment()
    expect(activeLabel()).toBe('Third')

    finishSegment()
    expect(activeLabel()).toBe('Third')
  })

  it('pauses on hover and resumes on leave', () => {
    render(<RecapCarousel cards={threeCards} />)
    fireEvent.mouseEnter(shell())
    expect(shell()).toHaveClass('is-paused')
    expect(screen.getByText('Paused')).toBeInTheDocument()

    fireEvent.pointerLeave(shell())
    expect(shell()).not.toHaveClass('is-paused')
    expect(screen.getByText('Playing')).toBeInTheDocument()
  })

  it('toggles pause with the space key', () => {
    render(<RecapCarousel cards={threeCards} />)
    fireEvent.keyDown(window, { key: ' ' })
    expect(shell()).toHaveClass('is-paused')
    fireEvent.keyDown(window, { key: ' ' })
    expect(shell()).not.toHaveClass('is-paused')
  })

  it('keeps a Space pause when the pointer leaves the card', () => {
    render(<RecapCarousel cards={threeCards} />)
    fireEvent.keyDown(window, { key: ' ' })
    fireEvent.mouseEnter(shell())
    fireEvent.pointerLeave(shell())
    expect(shell()).toHaveClass('is-paused')
  })

  it('lets Space press a focused control instead of toggling playback', () => {
    render(<RecapCarousel cards={threeCards} />)
    const nextButton = screen.getByLabelText('Next card')
    const event = fireEvent.keyDown(nextButton, { key: ' ' })
    expect(event).toBe(true) // default (button activation) not prevented
    expect(shell()).not.toHaveClass('is-paused')
  })

  it('navigates with arrow keys and buttons within the card bounds', () => {
    render(<RecapCarousel cards={threeCards} />)
    expect(screen.getByLabelText('Previous card')).toBeDisabled()

    fireEvent.keyDown(window, { key: 'ArrowLeft' })
    expect(activeLabel()).toBe('First')

    fireEvent.keyDown(window, { key: 'ArrowRight' })
    expect(activeLabel()).toBe('Second')

    fireEvent.click(screen.getByLabelText('Next card'))
    expect(activeLabel()).toBe('Third')
    expect(screen.getByLabelText('Next card')).toBeDisabled()

    fireEvent.keyDown(window, { key: 'ArrowRight' })
    expect(activeLabel()).toBe('Third')

    fireEvent.click(screen.getByLabelText('Card 1'))
    expect(activeLabel()).toBe('First')
  })

  it('taps the left third to go back and elsewhere to go forward', () => {
    render(<RecapCarousel cards={threeCards} />)
    const stage = document.querySelector('.card-stage') as HTMLElement
    stage.getBoundingClientRect = () => ({ left: 0, top: 0, width: 300, height: 400, right: 300, bottom: 400, x: 0, y: 0, toJSON: () => ({}) })

    fireEvent.click(stage, { clientX: 250, clientY: 200 })
    expect(activeLabel()).toBe('Second')

    fireEvent.click(stage, { clientX: 40, clientY: 200 })
    expect(activeLabel()).toBe('First')
  })

  it('celebrates only when the final card is the SIP projection', () => {
    const sipCards = [card(0, 'First'), card(1, 'SIP', { celebrate: true })]
    const { unmount } = render(<RecapCarousel cards={sipCards} />)
    expect(document.querySelector('.money-pop')).toBeNull()
    expect(mockPop.playChampagnePop).not.toHaveBeenCalled()

    finishSegment()
    expect(document.querySelectorAll('.money-pop i')).not.toHaveLength(0)
    expect(mockPop.playChampagnePop).toHaveBeenCalledTimes(1)
    unmount()

    mockPop.playChampagnePop.mockReset()
    render(<RecapCarousel cards={threeCards} />)
    fireEvent.click(screen.getByLabelText('Card 3'))
    expect(document.querySelector('.money-pop')).toBeNull()
    expect(mockPop.playChampagnePop).not.toHaveBeenCalled()
  })
})
