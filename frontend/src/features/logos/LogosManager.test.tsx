import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { LogosManager } from './LogosManager'

const client = vi.hoisted(() => ({
  listLogoTab: vi.fn(),
  putLogo: vi.fn(),
  deleteLogo: vi.fn(),
}))

vi.mock('../../lib/api/client', async importOriginal => ({
  ...(await importOriginal<typeof import('../../lib/api/client')>()),
  api: client,
}))

const decided = { id: 'c1', name: 'Jio Platforms', symbols: ['JPL.NS', 'JPL.BO'], state: 'decided', media_id: 'm1' }
const removed = { id: 'c2', name: 'HDFC Bank', symbols: ['HDFCBANK.NS'], state: 'removed' }
const tabs: Record<string, unknown> = {
  new: { new_symbols: [{ symbol: 'GOLDBEES.NS', holders: 2 }] },
  decided: { companies: [decided] },
  removed: { companies: [removed] },
}

beforeEach(() => {
  vi.clearAllMocks()
  client.listLogoTab.mockImplementation(async (state: string) => tabs[state] ?? {})
  client.deleteLogo.mockResolvedValue({ state: 'removed' })
  client.putLogo.mockResolvedValue({ state: 'decided', media_id: 'm1' })
})

describe('LogosManager', () => {
  it('lists held symbols without a logo on New', async () => {
    render(<LogosManager />)
    expect(await screen.findByText('GOLDBEES.NS')).toBeInTheDocument()
    expect(screen.getByText('2')).toBeInTheDocument()
    expect(client.listLogoTab).toHaveBeenCalledWith('new')
  })

  it('uploads a chosen image for a New symbol as one multipart PUT', async () => {
    render(<LogosManager />)
    fireEvent.click(await screen.findByRole('button', { name: 'Upload logo' }))
    const file = new File(['png'], 'logo.png', { type: 'image/png' })
    fireEvent.change(screen.getByLabelText('Logo image'), { target: { files: [file] } })
    await waitFor(() => expect(client.putLogo).toHaveBeenCalledWith('GOLDBEES.NS', expect.any(FormData)))
    expect((client.putLogo.mock.calls[0][1] as FormData).get('image')).toBeInstanceOf(File)
  })

  it('removes a decided logo with one DELETE', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Remove logo' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('JPL.NS'))
  })

  it('asks for a second click before deleting a company', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Removed' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete company' }))
    expect(client.deleteLogo).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Confirm delete' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('HDFCBANK.NS'))
  })

  it('saves name and symbols as one multipart PUT', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.change(screen.getByLabelText('Symbols, comma separated'), { target: { value: 'JPL.NS, JPL.BO, JIO.NS' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(client.putLogo).toHaveBeenCalled())
    const form = client.putLogo.mock.calls[0][1] as FormData
    expect(form.get('name')).toBe('Jio Platforms')
    expect(form.getAll('symbols')).toEqual(['JPL.NS', 'JPL.BO', 'JIO.NS'])
  })

  it('shows the server message when a write is refused', async () => {
    const { ApiError } = await import('../../lib/api/client')
    client.putLogo.mockRejectedValue(new ApiError(409, 'a symbol is already linked to another company'))
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Edit' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('a symbol is already linked to another company')
  })
})
