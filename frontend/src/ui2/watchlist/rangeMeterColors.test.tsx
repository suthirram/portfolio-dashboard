/// <reference types="node" />

import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { render, screen } from '@testing-library/react'
import { RangeMeter } from './RangeMeter'
import { rangePosition } from './watchlistFormat'

// The range meter is shared by both interfaces, so it names no colour of its
// own: it reads --range-low/--range-high, and each interface's stylesheet
// points them at its own palette. UI_2.0 must never fall back to glass tokens.
const ui2Css = readFileSync(resolve(process.cwd(), 'src/ui2/ui2.css'), 'utf8')
const glassCss = readFileSync(resolve(process.cwd(), 'src/styles/glass.css'), 'utf8')

const blockFor = (css: string, selector: string) => {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return css.match(new RegExp(`${escaped}\\s*\\{([^}]*)\\}`))?.[1] ?? ''
}

const range = { low: '₹100.00', high: '₹200.00' }

describe('range meter colours', () => {
  it('reads only the shared range tokens', () => {
    render(<RangeMeter position={rangePosition(101, 100, 200)} range={range} price="₹101.00" />)
    expect(screen.getByText('Near low')).toHaveStyle({ color: 'var(--range-low)' })
  })

  it('points UI_2.0 at its own palette, defined in every theme', () => {
    const base = blockFor(ui2Css, ':root[data-ui="ui2"]')
    expect(base).toContain('--range-low: var(--u2-amber);')
    expect(base).toContain('--range-high: var(--u2-blue);')
    for (const selector of [':root[data-ui="ui2"]', ':root[data-ui="ui2"][data-theme="dark"]', ':root[data-ui="ui2"][data-theme="cyberpunk"]']) {
      expect(blockFor(ui2Css, selector)).toMatch(/--u2-amber: #[0-9a-f]{6};/)
      expect(blockFor(ui2Css, selector)).toMatch(/--u2-blue: #[0-9a-f]{6};/)
    }
  })

  it('keeps glass on its existing yellow and blue', () => {
    const glass = blockFor(glassCss, ':root[data-ui="v2"]')
    expect(glass).toContain('--range-low: var(--yellow);')
    expect(glass).toContain('--range-high: var(--blue);')
  })
})
