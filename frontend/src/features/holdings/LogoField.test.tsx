import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { LogoEntry } from '../../lib/api/client'
import { LogoMapContext } from '../../lib/logos/LogoMapContext'
import LogoField from './LogoField'

const client = vi.hoisted(() => ({
  putLogo: vi.fn(),
  deleteLogo: vi.fn(),
}))

vi.mock('../../lib/api/client', async importOriginal => ({
  ...(await importOriginal<typeof import('../../lib/api/client')>()),
  api: client,
}))

const refresh = vi.fn(async () => {})

function renderField(entry?: LogoEntry) {
  const logos: Record<string, LogoEntry> = entry ? { 'JPL.NS': entry } : {}
  return render(
    <LogoMapContext.Provider value={{ logos, refresh, register: () => {} }}>
      <LogoField symbol="JPL.NS" />
    </LogoMapContext.Provider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  URL.createObjectURL = vi.fn(() => 'blob:preview')
  URL.revokeObjectURL = vi.fn()
  client.putLogo.mockResolvedValue({ state: 'pending', mine: true })
  client.deleteLogo.mockResolvedValue({ state: 'new' })
})

describe('LogoField', () => {
  it('stages a chosen image with a preview and uploads only on Upload', async () => {
    renderField()
    expect(screen.getByText('Logo (optional)')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Choose image…' })).toBeInTheDocument()
    const file = new File(['png'], 'logo.png', { type: 'image/png' })
    fireEvent.change(screen.getByLabelText('Logo image'), { target: { files: [file] } })
    expect(await screen.findByAltText('Logo preview')).toHaveAttribute('src', 'blob:preview')
    expect(client.putLogo).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Upload' }))
    await waitFor(() => expect(client.putLogo).toHaveBeenCalledWith('JPL.NS', expect.any(FormData)))
    expect((client.putLogo.mock.calls[0][1] as FormData).get('image')).toBeInstanceOf(File)
    await waitFor(() => expect(refresh).toHaveBeenCalled())
    expect(screen.queryByAltText('Logo preview')).not.toBeInTheDocument()
  })

  it('sends nothing when the staged image is cancelled', async () => {
    renderField()
    const file = new File(['png'], 'logo.png', { type: 'image/png' })
    fireEvent.change(screen.getByLabelText('Logo image'), { target: { files: [file] } })
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    expect(client.putLogo).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Choose image…' })).toBeInTheDocument()
  })

  it('offers Replace and Withdraw on the viewer\'s own suggestion', async () => {
    renderField({ state: 'pending', media_id: 'm1', mine: true })
    expect(screen.getByText('Awaiting review')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Replace…' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Withdraw' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('JPL.NS', 'pending'))
    await waitFor(() => expect(refresh).toHaveBeenCalled())
  })

  it('shows no buttons when someone else\'s suggestion is awaiting review', () => {
    renderField({ state: 'pending' })
    expect(screen.getByText('A logo for this company is awaiting review.')).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('shows a decided logo read-only', () => {
    renderField({ state: 'decided', media_id: 'm1' })
    expect(screen.getByText('Set by the super admin.')).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('renders nothing when the logo was removed', () => {
    const { container } = renderField({ state: 'removed' })
    expect(container).toBeEmptyDOMElement()
  })

  it('shows the server message inline when the upload is refused', async () => {
    const { ApiError } = await import('../../lib/api/client')
    client.putLogo.mockRejectedValue(new ApiError(413, 'image too large'))
    renderField()
    const file = new File(['png'], 'logo.png', { type: 'image/png' })
    fireEvent.change(screen.getByLabelText('Logo image'), { target: { files: [file] } })
    fireEvent.click(await screen.findByRole('button', { name: 'Upload' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('image too large')
  })

  it('refuses a non-PNG/JPEG/WebP file before staging it', () => {
    renderField()
    const file = new File(['svg'], 'logo.svg', { type: 'image/svg+xml' })
    fireEvent.change(screen.getByLabelText('Logo image'), { target: { files: [file] } })
    expect(screen.getByRole('alert')).toHaveTextContent('Choose a PNG, JPEG or WebP image')
    expect(screen.queryByAltText('Logo preview')).not.toBeInTheDocument()
    expect(client.putLogo).not.toHaveBeenCalled()
  })
})
