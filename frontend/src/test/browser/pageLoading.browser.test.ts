// @vitest-environment node
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { Page } from 'playwright'
import { launchBrowser, startFixtureServer } from './harness'

// Pages load on demand: what each visit downloads, and what the user sees when
// a page's file is gone because a new build was deployed.

const account = { id: 'u1', username: 'alice', name: 'Alice', role: 'user', region: 'india', ui_mode: 'ui2', premium: false }
const holding = {
  id: 'h1', script: 'TCS', symbol: 'TCS.NS', exchange: 'NSE', currency: 'INR',
  stocks_owned: 10, avg_cost_price: 3000, cost_price: 30000, current_value: 35000, current_price: 3500,
}

function reply(path: string): unknown {
  if (path === '/api/auth/me') return account
  if (path === '/api/branding') return { font: 'roboto', allowed_fonts: [] }
  if (path === '/api/holdings') return [holding]
  if (path === '/api/prices') return { holdings: [holding], eur_rate: 0.011 }
  if (path === '/api/summary') return { eur_rate: 0.011, total_current_value: 35000, total_cost: 30000 }
  if (path === '/api/xirr') return { as_of: '2026-11-20', currencies: [], holdings: [] }
  if (path === '/api/history/overall') return { points: [], gold_unavailable: false }
  if (path === '/api/history/fx-missing') return { dates: [] }
  if (path.startsWith('/api/history')) return { currency: 'INR', rows: [] }
  if (path === '/api/logos') return { logos: {} }
  return []
}

const browser = await launchBrowser()
describe.skipIf(!browser)('pages load on demand', () => {
  let fixture: Awaited<ReturnType<typeof startFixtureServer>>
  beforeAll(async () => { fixture = await startFixtureServer() })
  afterAll(async () => { await browser?.close(); await fixture?.server.close() })

  // Data saver is on, so the background warm-up does not hide what a visit
  // itself asks for.
  async function newPage({ signedIn }: { signedIn: boolean }) {
    const page = await browser!.newPage({ viewport: { width: 1280, height: 900 }, reducedMotion: 'reduce' })
    await page.addInitScript(() => Object.defineProperty(navigator, 'connection', { value: { saveData: true } }))
    await page.route(url => url.pathname.startsWith('/api/'), route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/auth/me' && !signedIn) return route.fulfill({ status: 401, json: { error: 'not logged in' } })
      return route.fulfill({ json: reply(path) })
    })
    await page.route('https://fonts.googleapis.com/**', route => route.fulfill({ contentType: 'text/css', body: '' }))
    return { page, requested: recordFiles(page) }
  }

  function recordFiles(page: Page) {
    const urls: string[] = []
    page.on('request', request => urls.push(request.url()))
    return (name: string) => urls.some(url => url.includes(name))
  }

  it('shows the login screen without downloading the signed-in pages', async () => {
    const { page, requested } = await newPage({ signedIn: false })
    try {
      await page.goto(`${fixture.baseUrl}/login`)
      await page.getByRole('heading', { name: 'Welcome back' }).waitFor()
      expect(requested('DashboardPage.tsx')).toBe(false)
      expect(requested('recharts')).toBe(false)
    } finally { await page.close() }
  }, 60_000)

  it('downloads the chart library only when a chart is opened', async () => {
    const { page, requested } = await newPage({ signedIn: true })
    try {
      await page.goto(fixture.baseUrl)
      await page.getByText('TCS').first().waitFor()
      expect(requested('recharts')).toBe(false)

      await page.getByRole('tab', { name: 'Performance' }).click()
      await page.getByRole('heading', { name: /performance/i }).first().waitFor()
      expect(requested('recharts')).toBe(true)
    } finally { await page.close() }
  }, 60_000)

  it('recovers by itself when a page’s file is gone after a deploy', async () => {
    const { page } = await newPage({ signedIn: true })
    let failures = 0
    await page.route('**/HistoryPage.tsx*', route => (failures++ === 0 ? route.abort() : route.continue()))
    try {
      await page.goto(fixture.baseUrl)
      await page.getByText('TCS').first().waitFor()
      await page.getByRole('link', { name: 'History' }).click()
      await page.getByRole('heading', { name: 'Your portfolio through time' }).waitFor()
      expect(new URL(page.url()).pathname).toBe('/history')
      expect(await page.getByRole('alert').count()).toBe(0)
    } finally { await page.close() }
  }, 60_000)

  it('explains a page that keeps failing, with the navigation still usable', async () => {
    const { page } = await newPage({ signedIn: true })
    await page.route('**/HistoryPage.tsx*', route => route.abort())
    try {
      await page.goto(fixture.baseUrl)
      await page.getByText('TCS').first().waitFor()
      await page.getByRole('link', { name: 'History' }).click()
      await page.getByRole('alert').getByText('This page couldn’t be shown').waitFor()
      await page.getByRole('link', { name: 'Overview' }).first().click()
      await page.getByText('TCS').first().waitFor()
    } finally { await page.close() }
  }, 60_000)
})
