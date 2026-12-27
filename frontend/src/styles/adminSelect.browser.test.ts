// @vitest-environment node
/// <reference types="node" />

// The admin pages' selects (Region, Interface) use the customizable select, so
// their picker is drawn by the page, anchored under the control, rather than an
// OS menu that can open far from it. Checked in real Chromium for each
// interface: the select opts in, and its open options sit right against it.
// Chromium opens the picker below a control high on the screen and flips it
// above one low on the screen, so both placements are checked.
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { ViteDevServer } from 'vite'
import { launchBrowser, startFixtureServer } from '../test/browser/harness'

const browser = await launchBrowser()

let server: ViteDevServer
let baseUrl: string

const INTERFACES = [['glass', 'v2'], ['ui2', 'ui2']] as const

describe.skipIf(!browser)('admin selects in a real browser', () => {
  beforeAll(async () => {
    ({ server, baseUrl } = await startFixtureServer())
  }, 60_000)

  afterAll(async () => {
    await browser?.close()
    await server?.close()
  })

  // Opens the select with `spacer` px above it and reports where its options landed.
  async function openAt(id: string, uiMode: string, spacer: number) {
    const page = await browser!.newPage({ viewport: { width: 390, height: 844 } })
    await page.goto(`${baseUrl}/src/test/browser/adminSelect.fixture.html`)
    await page.evaluate(([mode, height]) => {
      document.documentElement.dataset.ui = mode
      ;(document.body.firstElementChild as HTMLElement).style.height = `${height}px`
    }, [uiMode, spacer] as const)
    const select = page.locator(`#${id}`)
    await select.waitFor()
    const appearance = await select.evaluate(element => getComputedStyle(element).appearance)
    await select.click()
    const placement = await select.evaluate(element => {
      const control = element.getBoundingClientRect()
      const options = [...element.querySelectorAll('option')].map(option => option.getBoundingClientRect())
      const top = Math.min(...options.map(box => box.top))
      const bottom = Math.max(...options.map(box => box.bottom))
      return {
        open: element.matches(':open'),
        // Distance from the control to the nearer edge of the option list.
        gap: Math.round(top >= control.bottom ? top - control.bottom : control.top - bottom),
        side: top >= control.bottom ? 'below' : 'above',
        overlapsHorizontally: options[0].right > control.left && options[0].left < control.right,
      }
    })
    await page.close()
    return { appearance, ...placement }
  }

  it.each(INTERFACES)('%s: the picker opens against the select, high or low on the screen', async (id, uiMode) => {
    for (const spacer of [80, 520]) {
      const placement = await openAt(id, uiMode, spacer)
      expect(placement.appearance).toBe('base-select')
      expect(placement.open).toBe(true)
      expect(placement.gap).toBeGreaterThanOrEqual(0)
      expect(placement.gap).toBeLessThanOrEqual(24)
      expect(placement.overlapsHorizontally).toBe(true)
    }
  })
})
