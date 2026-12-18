import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, waitFor } from '@testing-library/react'
import { Link, MemoryRouter } from 'react-router-dom'
import { StockIcon } from '../../components/StockIcon'
import { LogoMapProvider } from './LogoMapContext'

const client = vi.hoisted(() => ({ getLogoMap: vi.fn(), getLogos: vi.fn() }))
vi.mock('../api/client', async importOriginal => ({
  ...(await importOriginal<typeof import('../api/client')>()),
  getLogoMap: client.getLogoMap,
  getLogos: client.getLogos,
}))

beforeEach(() => {
  vi.clearAllMocks()
  client.getLogoMap.mockResolvedValue({ logos: { 'TCS.NS': { state: 'decided', media_id: 'held' } }, etag: 'W/"1"' })
  client.getLogos.mockResolvedValue({ 'INFY.NS': { state: 'decided', media_id: 'other' } })
})

const show = () => render(
  <MemoryRouter>
    <LogoMapProvider>
      <Link to="/admin/users/another">Another portfolio</Link>
      <StockIcon symbol="TCS.NS" />
      <StockIcon symbol="infy.ns" />
    </LogoMapProvider>
  </MemoryRouter>,
)

describe('LogoMapProvider', () => {
  for (const trigger of ['navigation', 'visibility'] as const) {
    for (const change of ['added', 'replaced', 'removed'] as const) {
      it(`refreshes an on-demand logo ${change} after ${trigger}, even with an unchanged held map`, async () => {
        client.getLogos.mockResolvedValue(change === 'added' ? {} : { 'INFY.NS': { state: 'decided', media_id: 'old' } })
        const { container, getByText } = show()
        await waitFor(() => expect(client.getLogos).toHaveBeenCalledTimes(1))
        if (change !== 'added') {
          await waitFor(() => expect(container.querySelector('img[src="/api/media/old"]')).not.toBeNull())
        }
        client.getLogoMap.mockResolvedValue(null)
        client.getLogos.mockResolvedValue(change === 'removed' ? {} : { 'INFY.NS': { state: 'decided', media_id: 'new' } })
        if (trigger === 'navigation') fireEvent.click(getByText('Another portfolio'))
        else fireEvent(document, new Event('visibilitychange'))

        await waitFor(() => expect(client.getLogos).toHaveBeenCalledTimes(2))
        expect(client.getLogos).toHaveBeenLastCalledWith(['INFY.NS'])
        await waitFor(() => {
          expect(container.querySelector('img[src="/api/media/old"]')).toBeNull()
          if (change === 'removed') expect(getByText('infy')).toBeInTheDocument()
          else expect(container.querySelector('img[src="/api/media/new"]')).not.toBeNull()
        })
        expect(container.querySelector('img[src="/api/media/held"]')).not.toBeNull()
      })
    }
  }

  // An admin's act-as view shows another user's holdings: symbols the held
  // map doesn't cover are fetched in one batch, held ones are not refetched.
  it('fetches logos for shown symbols the viewer does not hold, in one batch', async () => {
    const { container } = show()
    await waitFor(() => expect(container.querySelector('img[src="/api/media/other"]')).not.toBeNull())
    expect(container.querySelector('img[src="/api/media/held"]')).not.toBeNull()
    expect(client.getLogos).toHaveBeenCalledTimes(1)
    expect(client.getLogos).toHaveBeenCalledWith(['INFY.NS'])
  })

  // A slow older read must not restore a logo a newer read already removed.
  it('ignores an older held-map response that arrives after a newer one', async () => {
    let resolveOlder: (value: unknown) => void = () => {}
    client.getLogoMap
      .mockImplementationOnce(() => new Promise(resolve => { resolveOlder = resolve }))
      .mockResolvedValueOnce({ logos: {}, etag: 'W/"2"' })
    const { container, getByText } = show()
    fireEvent.click(getByText('Another portfolio'))
    await waitFor(() => expect(client.getLogoMap).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(getByText('TCS')).toBeInTheDocument())
    resolveOlder({ logos: { 'TCS.NS': { state: 'decided', media_id: 'held' } }, etag: 'W/"1"' })
    await new Promise(resolve => setTimeout(resolve, 0))
    expect(container.querySelector('img[src="/api/media/held"]')).toBeNull()
    expect(getByText('TCS')).toBeInTheDocument()
  })

  // Batches for different symbols don't supersede each other: the first
  // response still applies after a second batch started.
  it('applies a slower extra batch even when a later batch covers other symbols', async () => {
    let resolveFirst: (value: unknown) => void = () => {}
    client.getLogoMap.mockResolvedValue({ logos: {}, etag: 'W/"1"' })
    client.getLogos
      .mockImplementationOnce(() => new Promise(resolve => { resolveFirst = resolve }))
      .mockResolvedValueOnce({ 'WIPRO.NS': { state: 'decided', media_id: 'second' } })
    const tiles = (symbols: string[]) => (
      <MemoryRouter>
        <LogoMapProvider>{symbols.map(symbol => <StockIcon key={symbol} symbol={symbol} />)}</LogoMapProvider>
      </MemoryRouter>
    )
    const { container, rerender } = render(tiles(['INFY.NS']))
    await waitFor(() => expect(client.getLogos).toHaveBeenCalledTimes(1))
    rerender(tiles(['INFY.NS', 'WIPRO.NS']))
    await waitFor(() => expect(client.getLogos).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(container.querySelector('img[src="/api/media/second"]')).not.toBeNull())
    resolveFirst({ 'INFY.NS': { state: 'decided', media_id: 'first' } })
    await waitFor(() => expect(container.querySelector('img[src="/api/media/first"]')).not.toBeNull())
    expect(container.querySelector('img[src="/api/media/second"]')).not.toBeNull()
  })

  it('keeps letters when the extra fetch fails', async () => {
    client.getLogos.mockRejectedValue(new Error('offline'))
    const { container, findByText } = show()
    expect(await findByText('infy')).toBeInTheDocument()
    await waitFor(() => expect(client.getLogos).toHaveBeenCalled())
    expect(container.querySelector('img[src="/api/media/other"]')).toBeNull()
  })
})
