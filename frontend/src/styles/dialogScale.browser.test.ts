// @vitest-environment node
/// <reference types="node" />

// Desktop dialogs scale by 1.25 so their data reads at a comfortable size:
// width, height and text grow together, the 480px UI_2.0 dialog lands on the
// 600px email width, and the panel still fits the viewport. Phones keep the
// 1x layout. jsdom has no layout or CSS zoom, so this drives real Chromium
// over the modalScroll fixture's real app modals.
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { ViteDevServer } from 'vite'
import { launchBrowser, startFixtureServer } from '../test/browser/harness'

const browser = await launchBrowser()

let server: ViteDevServer
let baseUrl: string

// Opens a modal and reports its card's on-screen box and the visual size of
// its body text (computed font-size times the zoom the card applies).
async function measure(modal: string, width: number, height = 900) {
  const page = await browser!.newPage({ viewport: { width, height } })
  await page.goto(`${baseUrl}/src/test/browser/modalScroll.fixture.html?modal=${modal}`)
  await page.getByRole('dialog').waitFor()
  const result = await page.locator('[tabindex="-1"]').first().evaluate(card => {
    const box = card.getBoundingClientRect()
    const zoom = Number(getComputedStyle(card).zoom) || 1
    return { width: box.width, height: box.height, bottom: box.bottom, text: parseFloat(getComputedStyle(card).fontSize) * zoom }
  })
  await page.close()
  return result
}

describe.skipIf(!browser)('dialog scale in a real browser', () => {
  beforeAll(async () => {
    ({ server, baseUrl } = await startFixtureServer())
  }, 60_000)

  afterAll(async () => {
    await browser?.close()
    await server?.close()
  })

  it('UI_2.0 dialog is 600px wide with 17.5px text on a desktop', async () => {
    const dialog = await measure('ui2', 1440)
    expect(dialog.width).toBeCloseTo(600, 0)
    expect(dialog.text).toBeCloseTo(17.5, 1)
  })

  it.each(['delete-all', 'opening-date', 'add-row'])(
    '%s: the glass card grows 1.25x on a desktop', async modal => {
      const phone = await measure(modal, 390)
      const desktop = await measure(modal, 1440)
      expect(desktop.text).toBeCloseTo(phone.text * 1.25, 1)
    })

  it.each(['ui2', 'add-row'])(
    '%s: a scaled card stays inside a short desktop viewport', async modal => {
      const dialog = await measure(modal, 1280, 400)
      expect(dialog.bottom).toBeLessThanOrEqual(400)
      expect(dialog.height).toBeLessThanOrEqual(400 * 0.9 + 1)
    })

  it('UI_2.0 dialog keeps its 1x size on a phone', async () => {
    const dialog = await measure('ui2', 390)
    expect(dialog.width).toBeCloseTo(390 - 32 - 32, 0)
    expect(dialog.text).toBeCloseTo(14, 1)
  })
}, 60_000)
