// @vitest-environment node
/// <reference types="node" />

// PD-066 glass scale, checked in real Chromium on the real components and
// stylesheet. Each theme case seeds the stored theme before the page loads (the
// header's useTheme reads it and writes it to <html>), then asserts the theme
// it actually got, so a light or cyber case cannot silently test dark.
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { Page } from 'playwright'
import type { ViteDevServer } from 'vite'
import { launchBrowser, startFixtureServer } from '../test/browser/harness'

const browser = await launchBrowser()

let server: ViteDevServer
let baseUrl: string

const THEMES = ['light', 'dark', 'cyberpunk'] as const
type Theme = (typeof THEMES)[number]

async function openView(view: string, theme: Theme, width = 1280) {
  const page = await browser!.newPage({ viewport: { width, height: 900 } })
  // Before any page script: the stored choice useTheme reads on mount.
  await page.addInitScript(chosen => {
    localStorage.setItem('pd_theme', chosen)
    localStorage.setItem('pd_theme_chosen', '1')
  }, theme)
  await page.goto(`${baseUrl}/src/test/browser/glassScale.fixture.html?view=${view}`)
  await page.locator('header.page-nav').waitFor()
  // The theme actually applied, not the one asked for.
  expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe(theme)
  return page
}

const headerLook = (page: Page) => page.locator('header.page-nav').evaluate(element => {
  const header = getComputedStyle(element)
  const title = getComputedStyle(element.querySelector('h1')!)
  return {
    background: header.backgroundColor, image: header.backgroundImage, border: header.borderTopWidth,
    titleSize: parseFloat(title.fontSize), titleWeight: title.fontWeight,
  }
})

describe.skipIf(!browser)('glass page headers in a real browser', () => {
  beforeAll(async () => {
    ({ server, baseUrl } = await startFixtureServer())
  }, 60_000)

  afterAll(async () => {
    await browser?.close()
    await server?.close()
  })

  it.each(THEMES)('%s: a title-only header is bare, with the 27px page title', async theme => {
    const page = await openView('bare', theme)
    const look = await headerLook(page)
    await page.close()
    expect(look.background).toBe('rgba(0, 0, 0, 0)')
    expect(look.image).toBe('none')
    expect(look.border).toBe('0px')
    expect(look.titleSize).toBe(27)
    expect(look.titleWeight).toBe('800')
  })

  it.each(THEMES)('%s: a header with actions keeps its toolbar and the 18px toolbar title', async theme => {
    const page = await openView('toolbar', theme)
    const look = await headerLook(page)
    await page.close()
    expect(look.background).not.toBe('rgba(0, 0, 0, 0)')
    expect(look.border).toBe('1px')
    expect(look.titleSize).toBe(18)
    expect(look.titleWeight).toBe('700')
  })

  it('on a phone, the action and the theme icon sit together on the right of the toolbar', async () => {
    const page = await openView('toolbar', 'light', 390)
    const layout = await page.evaluate(() => {
      const box = (selector: string) => document.querySelector(selector)!.getBoundingClientRect()
      const header = box('header.page-nav')
      const action = box('.page-actions')
      const picker = box('.theme-picker-inline')
      return { gap: Math.round(picker.left - action.right), rightInset: Math.round(header.right - picker.right), pickerWidth: Math.round(picker.width) }
    })
    await page.close()
    expect(layout.pickerWidth).toBe(36)
    expect(layout.gap).toBeGreaterThanOrEqual(0)
    expect(layout.gap).toBeLessThanOrEqual(12)
    expect(layout.rightInset).toBeLessThanOrEqual(16)
  })
})
