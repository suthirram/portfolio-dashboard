// @vitest-environment node
/// <reference types="node" />

// The watchlist range meter's settle animation, in real Chromium: the dot
// swings away from the price while it plays and ends exactly on it, and a
// user who asks for reduced motion gets the still meter. jsdom runs no CSS
// animations, so only a real browser can check this. It reuses the glass fit
// fixture's watchlist (prices at 0.8 to 1.35 of the range, so the dot rests at
// 36.4%).
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { Page } from 'playwright'
import type { ViteDevServer } from 'vite'
import { launchBrowser, startFixtureServer } from '../test/browser/harness'

const browser = await launchBrowser()

let server: ViteDevServer
let baseUrl: string

async function openWatchlist(reducedMotion: 'reduce' | 'no-preference') {
  const page = await browser!.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion })
  await page.goto(`${baseUrl}/src/test/browser/glassFit.fixture.html?view=watchlist`)
  await page.locator('.range-meter-dot').first().waitFor()
  return page
}

// dotState is the first dot's animation and its offset along the track, as a
// percentage of the track width.
const dotState = (page: Page) => page.evaluate(() => {
  const dot = document.querySelector<HTMLElement>('.range-meter-dot')!
  const track = dot.parentElement!.getBoundingClientRect()
  const centre = dot.getBoundingClientRect().left + dot.getBoundingClientRect().width / 2
  return {
    animation: getComputedStyle(dot).animationName,
    offset: ((centre - track.left) / track.width) * 100,
  }
})

describe.skipIf(!browser)('range meter motion in a real browser', () => {
  beforeAll(async () => {
    ({ server, baseUrl } = await startFixtureServer())
  }, 60_000)

  afterAll(async () => {
    await browser?.close()
    await server?.close()
  })

  it('swings while it plays and settles on the price', async () => {
    const page = await openWatchlist('no-preference')
    const playing = await dotState(page)
    await page.waitForTimeout(1500)
    const settled = await dotState(page)
    await page.close()

    expect(playing.animation).toBe('range-meter-settle')
    expect(Math.abs(playing.offset - 36.4)).toBeGreaterThan(1)
    expect(settled.offset).toBeCloseTo(36.4, 0)
  })

  it('stands still for reduced motion', async () => {
    const page = await openWatchlist('reduce')
    const still = await dotState(page)
    await page.close()

    expect(still.animation).toBe('none')
    expect(still.offset).toBeCloseTo(36.4, 0)
  })
})
