import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { LogosManager } from './LogosManager'
import { forgetUserNames } from '../admin/userNames'

const client = vi.hoisted(() => ({
  listLogoTab: vi.fn(),
  putLogo: vi.fn(),
  deleteLogo: vi.fn(),
  adminListUsers: vi.fn(),
}))

vi.mock('../../lib/api/client', async importOriginal => ({
  ...(await importOriginal<typeof import('../../lib/api/client')>()),
  api: client,
}))

const decided = { id: 'c1', name: 'Jio Platforms', symbols: ['JPL.NS', 'JPL.BO'], state: 'decided', media_id: 'm1' }
const removed = { id: 'c2', name: 'HDFC Bank', symbols: ['HDFCBANK.NS'], state: 'removed' }
const tabs: Record<string, unknown> = {
  new: { new_symbols: [{ symbol: 'GOLDBEES.NS', holders: 2, name: 'Goldbees' }] },
  decided: { companies: [decided] },
  removed: { companies: [removed] },
}

beforeEach(() => {
  vi.clearAllMocks()
  forgetUserNames()
  client.adminListUsers.mockResolvedValue([{ id: 'user-7', username: 'priya' }])
  client.listLogoTab.mockImplementation(async (state: string) => tabs[state] ?? {})
  client.deleteLogo.mockResolvedValue({ state: 'removed' })
  client.putLogo.mockResolvedValue({ state: 'decided', media_id: 'm1' })
})

describe('LogosManager', () => {
  it('lists held symbols without a logo on New', async () => {
    render(<LogosManager />)
    expect(await screen.findByText('GOLDBEES.NS')).toBeInTheDocument()
    expect(screen.getByText('Goldbees')).toBeInTheDocument()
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
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('JPL.NS', 'decided'))
  })

  it('asks for a second click before deleting a company', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Removed' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete company' }))
    expect(client.deleteLogo).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Confirm delete' }))
    await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('HDFCBANK.NS', 'removed'))
  })

  // A double click must not send a second DELETE: the backend would step the
  // company down again, deleting it without the confirm click.
  it('sends one write at a time and disables actions until it finishes', async () => {
    let finish: (value: unknown) => void = () => {}
    client.deleteLogo.mockImplementation(() => new Promise(resolve => { finish = resolve }))
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    const remove = await screen.findByRole('button', { name: 'Remove logo' })
    fireEvent.click(remove)
    fireEvent.click(remove)
    await waitFor(() => expect(remove).toBeDisabled())
    expect(client.deleteLogo).toHaveBeenCalledTimes(1)
    finish({ state: 'removed' })
    await waitFor(() => expect(screen.getByRole('button', { name: 'Remove logo' })).toBeEnabled())
  })

  // Only the latest tab request may fill the page: a slow earlier one can't
  // overwrite the tab shown.
  it('ignores a tab response that arrives after a newer one', async () => {
    let finishNew: (value: unknown) => void = () => {}
    client.listLogoTab.mockImplementation((state: string) =>
      state === 'new' ? new Promise(resolve => { finishNew = resolve }) : Promise.resolve(tabs[state]))
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    expect(await screen.findByText('Jio Platforms')).toBeInTheDocument()
    finishNew(tabs.new)
    await waitFor(() => expect(client.listLogoTab).toHaveBeenCalledTimes(2))
    expect(screen.getByText('Jio Platforms')).toBeInTheDocument()
    expect(screen.queryByText('GOLDBEES.NS')).not.toBeInTheDocument()
  })

  it('hides the previous tab rows when the new tab fails to load', async () => {
    client.listLogoTab.mockImplementation(async (state: string) => {
      if (state === 'removed') return tabs.removed
      throw new Error('offline')
    })
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Removed' }))
    expect(await screen.findByText('HDFC Bank')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    await waitFor(() => expect(screen.queryByText('HDFC Bank')).not.toBeInTheDocument())
    expect(screen.getByRole('alert')).toHaveTextContent('Could not load logos')
  })

  it('keeps the Rename form and what was typed when the save is refused', async () => {
    const { ApiError } = await import('../../lib/api/client')
    client.putLogo.mockRejectedValue(new ApiError(500, 'could not save'))
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Rename' }))
    fireEvent.change(screen.getByLabelText('Company name'), { target: { value: 'Jio' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('could not save')
    expect(screen.getByLabelText('Company name')).toHaveValue('Jio')
  })

  // Linking adds the New symbol to an existing company's full list, instead
  // of creating a second company with an upload.
  it('links a New symbol to an existing company', async () => {
    render(<LogosManager />)
    fireEvent.click(await screen.findByRole('button', { name: 'Link to company' }))
    const picker = await screen.findByLabelText('Company for GOLDBEES.NS')
    fireEvent.change(picker, { target: { value: 'c1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Link' }))
    await waitFor(() => expect(client.putLogo).toHaveBeenCalledWith('JPL.NS', expect.any(FormData)))
    expect((client.putLogo.mock.calls[0][1] as FormData).getAll('symbols')).toEqual(['JPL.NS', 'JPL.BO', 'GOLDBEES.NS'])
  })

  // Symbols are fixed once linked: Rename changes the name only and leaves
  // the symbol list alone.
  it('renames with a name-only PUT and offers no symbol editing', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Rename' }))
    expect(screen.queryByLabelText('Symbols, comma separated')).not.toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Company name'), { target: { value: 'Jio' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(client.putLogo).toHaveBeenCalledWith('JPL.NS', expect.any(FormData)))
    const form = client.putLogo.mock.calls[0][1] as FormData
    expect(form.get('name')).toBe('Jio')
    expect(form.getAll('symbols')).toEqual([])
  })

  it('unlinks one symbol of a multi-symbol company and keeps the rest', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Unlink JPL.NS' }))
    await waitFor(() => expect(client.putLogo).toHaveBeenCalledWith('JPL.NS', expect.any(FormData)))
    expect((client.putLogo.mock.calls[0][1] as FormData).getAll('symbols')).toEqual(['JPL.BO'])
  })

  it('offers no unlink on a company with a single symbol', async () => {
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Removed' }))
    expect(await screen.findByText('HDFCBANK.NS')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Unlink/ })).not.toBeInTheDocument()
  })

  describe('Pending tab', () => {
    const suggested = {
      id: 'c3', name: 'Zomato', symbols: ['ZOMATO.NS'], state: 'pending',
      pending: { media_id: 'm9', submitted_by: 'user-7', submitted_at: '2026-12-01T10:00:00Z' },
    }
    beforeEach(() => { tabs.pending = { companies: [suggested] } })

    it('approves exactly the suggestion shown', async () => {
      render(<LogosManager />)
      fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
      expect(await screen.findByText(/Suggested by priya/)).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Approve' }))
      await waitFor(() => expect(client.putLogo).toHaveBeenCalledWith('ZOMATO.NS', expect.any(FormData)))
      expect((client.putLogo.mock.calls[0][1] as FormData).get('media_id')).toBe('m9')
    })

    // Hidden accounts are included in the lookup, so a suggestion from one
    // still shows a name; the list is fetched once and then cached.
    it('shows the submitter\'s username and fetches the users list once', async () => {
      render(<LogosManager />)
      fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
      expect(await screen.findByText(/Suggested by priya/)).toBeInTheDocument()
      expect(client.adminListUsers).toHaveBeenCalledWith(true)
      fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
      fireEvent.click(await screen.findByRole('tab', { name: 'Pending' }))
      expect(await screen.findByText(/Suggested by priya/)).toBeInTheDocument()
      expect(client.adminListUsers).toHaveBeenCalledTimes(1)
    })

    it('falls back to the user id when the users list cannot be loaded', async () => {
      client.adminListUsers.mockRejectedValue(new Error('offline'))
      render(<LogosManager />)
      fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
      expect(await screen.findByText(/Suggested by user-7/)).toBeInTheDocument()
    })

    it('rejects with the pending state expected', async () => {
      render(<LogosManager />)
      fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
      fireEvent.click(await screen.findByRole('button', { name: 'Reject' }))
      await waitFor(() => expect(client.deleteLogo).toHaveBeenCalledWith('ZOMATO.NS', 'pending'))
    })

    it('shows the server message when the suggestion changed under the page', async () => {
      const { ApiError } = await import('../../lib/api/client')
      client.putLogo.mockRejectedValue(new ApiError(409, 'the suggestion changed; review it again'))
      render(<LogosManager />)
      fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
      fireEvent.click(await screen.findByRole('button', { name: 'Approve' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('the suggestion changed')
    })

    // After a stale approval the page must show the replacement, so the next
    // Approve sends its media id instead of repeating the refused one.
    it('reloads the suggestion after a refused approval and approves the new image', async () => {
      const { ApiError } = await import('../../lib/api/client')
      const replaced = { ...suggested, pending: { ...suggested.pending, media_id: 'm10' } }
      client.putLogo.mockRejectedValueOnce(new ApiError(409, 'the suggestion changed; review it again'))
      render(<LogosManager />)
      fireEvent.click(screen.getByRole('tab', { name: 'Pending' }))
      tabs.pending = { companies: [replaced] }
      fireEvent.click(await screen.findByRole('button', { name: 'Approve' }))
      expect(await screen.findByRole('alert')).toHaveTextContent('the suggestion changed')
      await waitFor(() => expect(client.listLogoTab).toHaveBeenCalledTimes(3))
      fireEvent.click(screen.getByRole('button', { name: 'Approve' }))
      await waitFor(() => expect(client.putLogo).toHaveBeenCalledTimes(2))
      expect((client.putLogo.mock.calls[1][1] as FormData).get('media_id')).toBe('m10')
    })
  })

  it('shows the server message when a write is refused', async () => {
    const { ApiError } = await import('../../lib/api/client')
    client.putLogo.mockRejectedValue(new ApiError(409, 'a symbol is already linked to another company'))
    render(<LogosManager />)
    fireEvent.click(screen.getByRole('tab', { name: 'Decided' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Rename' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('a symbol is already linked to another company')
  })
})
