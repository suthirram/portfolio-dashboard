import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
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
      <StockIcon symbol="TCS.NS" />
      <StockIcon symbol="infy.ns" />
    </LogoMapProvider>
  </MemoryRouter>,
)

describe('LogoMapProvider', () => {
  // An admin's act-as view shows another user's holdings: symbols the held
  // map doesn't cover are fetched in one batch, held ones are not refetched.
  it('fetches logos for shown symbols the viewer does not hold, in one batch', async () => {
    const { container } = show()
    await waitFor(() => expect(container.querySelector('img[src="/api/media/other"]')).not.toBeNull())
    expect(container.querySelector('img[src="/api/media/held"]')).not.toBeNull()
    expect(client.getLogos).toHaveBeenCalledTimes(1)
    expect(client.getLogos).toHaveBeenCalledWith(['INFY.NS'])
  })

  it('keeps letters when the extra fetch fails', async () => {
    client.getLogos.mockRejectedValue(new Error('offline'))
    const { container, findByText } = show()
    expect(await findByText('infy')).toBeInTheDocument()
    await waitFor(() => expect(client.getLogos).toHaveBeenCalled())
    expect(container.querySelector('img[src="/api/media/other"]')).toBeNull()
  })
})
