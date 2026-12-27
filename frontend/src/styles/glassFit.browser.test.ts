// @vitest-environment node
/// <reference types="node" />

// The glass Overview and Watchlist fit a 1280px window, checked in real
// Chromium on the real components: no summary-card amount runs under its label
// (the Profit & Loss card's six-digit rupee figures did), and the watchlist
// table needs no sideways scroll (its P&L and Remove columns were cut off).
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { ViteDevServer } from 'vite'
import { launchBrowser, startFixtureServer } from '../test/browser/harness'

const browser = await launchBrowser()

let server: ViteDevServer
let baseUrl: string

async function openView(view: string) {
  const page = await browser!.newPage({ viewport: { width: 1280, height: 900 } })
  await page.goto(`${baseUrl}/src/test/browser/glassFit.fixture.html?view=${view}`)
  return page
}

describe.skipIf(!browser)('glass layout at 1280px in a real browser', () => {
  beforeAll(async () => {
    ({ server, baseUrl } = await startFixtureServer())
  }, 60_000)

  afterAll(async () => {
    await browser?.close()
    await server?.close()
  })

  it('no summary-card amount overlaps its label', async () => {
    const page = await openView('summary')
    await page.getByText('Profit & Loss').waitFor()
    const overlaps = await page.evaluate(() => {
      // Every card row is a label on the left and an amount on the right.
      const rows = [...document.querySelectorAll<HTMLElement>('.card > div')]
        .filter(row => row.children.length === 2 && getComputedStyle(row).display === 'flex')
      // The rendered text, not the element box: an amount that does not fit
      // spills out of its shrunken box over the label.
      const inkOf = (element: Element) => {
        const range = document.createRange()
        range.selectNodeContents(element)
        return range.getBoundingClientRect()
      }
      return {
        checked: rows.length,
        overlapping: rows.filter(row => {
          const label = inkOf(row.children[0])
          const amount = inkOf(row.children[1])
          return label.right > amount.left && label.left < amount.right
            && label.bottom > amount.top && label.top < amount.bottom
        }).map(row => row.textContent),
      }
    })
    await page.close()

    // The Profit & Loss card's Unrealised and Realised rows.
    expect(overlaps.checked).toBeGreaterThanOrEqual(2)
    expect(overlaps.overlapping).toEqual([])
  })

  it('the watchlist table fits without a sideways scroll', async () => {
    const page = await openView('watchlist')
    await page.getByRole('table', { name: 'Watchlist' }).waitFor()
    const fit = await page.locator('.table-scroll').evaluate(element => ({
      scrollWidth: element.scrollWidth, clientWidth: element.clientWidth,
    }))
    await page.close()

    expect(fit.scrollWidth).toBeLessThanOrEqual(fit.clientWidth)
  })
})
