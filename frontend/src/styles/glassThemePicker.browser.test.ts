// @vitest-environment node
/// <reference types="node" />

// The glass shell keeps exactly one theme control on screen: the sidebar's on
// a wide window, and the page header's once the sidebar folds away (860px and
// below), where it is the only way to change the theme. Checked on the styles
// Chromium computes over the real stylesheet.
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { ViteDevServer } from 'vite'
import { launchBrowser, startFixtureServer } from '../test/browser/harness'

const browser = await launchBrowser()

let server: ViteDevServer
let baseUrl: string

// Whether the sidebar and the header picker are displayed at a viewport width.
async function visibleAt(width: number) {
  const page = await browser!.newPage({ viewport: { width, height: 800 } })
  await page.goto(`${baseUrl}/src/test/browser/glassTheme.fixture.html`)
  await page.locator('#header-picker').waitFor({ state: 'attached' })
  const shown = await page.evaluate(() => ({
    sidebar: getComputedStyle(document.querySelector('.shell-sidebar')!).display !== 'none',
    header: getComputedStyle(document.getElementById('header-picker')!).display !== 'none',
  }))
  await page.close()
  return shown
}

describe.skipIf(!browser)('glass theme picker in a real browser', () => {
  beforeAll(async () => {
    ({ server, baseUrl } = await startFixtureServer())
  }, 60_000)

  afterAll(async () => {
    await browser?.close()
    await server?.close()
  })

  it.each([390, 768, 860])('%ipx: the sidebar folds away and the header picker shows', async width => {
    expect(await visibleAt(width)).toEqual({ sidebar: false, header: true })
  })

  it.each([861, 1280])('%ipx: the sidebar shows and the header copy hides', async width => {
    expect(await visibleAt(width)).toEqual({ sidebar: true, header: false })
  })

  it('shows the phone trigger as a round icon button, without the theme name', async () => {
    const page = await browser!.newPage({ viewport: { width: 390, height: 800 } })
    await page.goto(`${baseUrl}/src/test/browser/glassTheme.fixture.html`)
    const trigger = page.locator('#header-picker > button')
    await trigger.waitFor()
    const shape = await trigger.evaluate(button => {
      const box = button.getBoundingClientRect()
      const name = button.querySelector('.theme-picker-name')!
      return { width: Math.round(box.width), height: Math.round(box.height), nameShown: getComputedStyle(name).display !== 'none' }
    })
    await page.close()
    expect(shape).toEqual({ width: 36, height: 36, nameShown: false })
  })
})
