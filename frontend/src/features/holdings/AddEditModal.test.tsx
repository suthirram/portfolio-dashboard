import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import AddEditModal from './AddEditModal'
import { api, ApiError } from '../../lib/api/client'
import type { HoldingWithPrice } from '../../types'

vi.mock('../../lib/api/client', async () => ({
  ...await vi.importActual<typeof import('../../lib/api/client')>('../../lib/api/client'),
  api: {
    createHolding: vi.fn().mockResolvedValue({}),
    updateHolding: vi.fn().mockResolvedValue({}),
    getMarketPrice: vi.fn(),
    getMarketProfile: vi.fn().mockResolvedValue(null),
  },
}))

describe('AddEditModal numeric input', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('shows a valid Yahoo quote after Test', async () => {
    vi.mocked(api.getMarketPrice).mockResolvedValueOnce({ price: 123.45, currency: 'USD' })
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.change(screen.getByLabelText('Yahoo Symbol'), { target: { value: 'AAPL' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText(/123.45 USD/)).toBeVisible()
  })

  it('keeps the symbol focused when Test is pressed, so nothing moves before the click', async () => {
    vi.mocked(api.getMarketPrice).mockResolvedValueOnce({ price: 350.5, currency: 'INR' })
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    const symbol = screen.getByLabelText('Yahoo Symbol')
    symbol.focus()
    fireEvent.change(symbol, { target: { value: 'TCS.NS' } })
    const test = screen.getByRole('button', { name: 'Test' })
    // A cancelled mousedown keeps focus on the input: no blur, no sector
    // preview, no layout shift between mousedown and mouseup.
    expect(fireEvent.mouseDown(test)).toBe(false)
    expect(symbol).toHaveFocus()
    fireEvent.click(test)
    expect(await screen.findByText(/350.5 INR/)).toBeVisible()
    expect(api.getMarketProfile).toHaveBeenCalledTimes(1)
  })

  it('shows a quote hint for a Yahoo server error without raw upstream text', async () => {
    vi.mocked(api.getMarketPrice).mockRejectedValueOnce(new ApiError(502, 'raw Yahoo upstream response'))
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.change(screen.getByLabelText('Yahoo Symbol'), { target: { value: 'BAD-SYMBOL' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText("Error: Couldn't get a quote for this symbol. Check it (for example TCS.NS) and try again.")).toBeVisible()
    expect(screen.queryByText(/raw Yahoo upstream response/)).toBeNull()
  })

  it('shows a connection hint when Test cannot reach the server', async () => {
    vi.mocked(api.getMarketPrice).mockRejectedValueOnce(new TypeError('Failed to fetch'))
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.change(screen.getByLabelText('Yahoo Symbol'), { target: { value: 'AAPL' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText("Error: Couldn't reach the server. Check your connection and try again.")).toBeVisible()
    expect(screen.queryByText(/Failed to fetch/)).toBeNull()
  })

  it.each([undefined, NaN, Infinity, 0, -1])('rejects a successful response with unusable price %s', async price => {
    vi.mocked(api.getMarketPrice).mockResolvedValueOnce({ price })
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.change(screen.getByLabelText('Yahoo Symbol'), { target: { value: 'BAD-SYMBOL' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText('Error: No valid quote found for this symbol.')).toBeVisible()
  })

  it('uses the generic quote hint for other HTTP errors', async () => {
    vi.mocked(api.getMarketPrice).mockRejectedValueOnce(new ApiError(400, 'raw internal details'))
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.change(screen.getByLabelText('Yahoo Symbol'), { target: { value: 'BAD-SYMBOL' } })
    fireEvent.click(screen.getByRole('button', { name: 'Test' }))
    expect(await screen.findByText("Error: Couldn't get a quote for this symbol. Check it (for example TCS.NS) and try again.")).toBeVisible()
    expect(screen.queryByText(/raw internal details/)).toBeNull()
  })

  it('submits comma decimal costs as numbers', async () => {
    const onSaved = vi.fn()
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={onSaved} />)

    fireEvent.change(screen.getByPlaceholderText('e.g. TCS, GOLD BEES'), { target: { value: 'VWCE' } })
    fireEvent.change(screen.getByPlaceholderText('0'), { target: { value: '1,5' } })
    fireEvent.change(screen.getByPlaceholderText('0.00'), { target: { value: '30,68' } })
    fireEvent.change(screen.getByPlaceholderText(/Profit\/loss/), { target: { value: '-1,50' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add Holding' }))

    await waitFor(() => expect(api.createHolding).toHaveBeenCalledTimes(1))
    expect(api.createHolding).toHaveBeenCalledWith(expect.objectContaining({
      stocks_owned: 1.5,
      avg_cost_price: 30.68,
      realized_pnl: -1.5,
    }), undefined)
  })

  it('keeps a stored 1.234 realised P&L on a notes-only edit', async () => {
    const holding: HoldingWithPrice = { id: 'h1', script: 'TCS', symbol: 'TCS.NS', currency: 'INR', stocks_owned: 10, avg_cost_price: 100, realized_pnl: 1.234 }
    render(<AddEditModal holding={holding} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.change(screen.getByPlaceholderText('Optional notes…'), { target: { value: 'kept' } })
    fireEvent.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(api.updateHolding).toHaveBeenCalledWith('h1', expect.objectContaining({ realized_pnl: 1.234, notes: 'kept' }), undefined))
  })

  // A new purchase must not become an opening event (it would be backdated to
  // the opening-date default): the opening section reads as optional, and
  // leaving it blank submits a zero position so the backend seeds no opening.
  it('marks the opening balance optional and submits blanks as zero', async () => {
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    expect(screen.getByText('(optional)')).toBeInTheDocument()
    expect(screen.getByText(/For a new purchase/)).toBeInTheDocument()

    fireEvent.change(screen.getByPlaceholderText('e.g. TCS, GOLD BEES'), { target: { value: 'Jio Platforms' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add Holding' }))

    await waitFor(() => expect(api.createHolding).toHaveBeenCalledTimes(1))
    expect(api.createHolding).toHaveBeenCalledWith(expect.objectContaining({
      stocks_owned: 0,
      avg_cost_price: 0,
      realized_pnl: 0,
    }), undefined)
  })

  // PD-045 design-system contract: modals carry the shared chrome classes so
  // the stylesheet supplies backdrop blur and the enter animation.
  it('renders the modal-overlay / modal-card chrome classes', () => {
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    const overlay = screen.getByRole('dialog', { name: 'Add Holding' }).closest('.modal-overlay')
    expect(overlay).not.toBeNull()
    expect(overlay!.querySelector('.modal-card')).not.toBeNull()
  })

  // Theme contract: the footer uses the shared button classes (gradient
  // brand primary + neutral secondary) instead of flat --blue + white text,
  // which loses contrast on the cyberpunk palette's cyan --blue.
  it('renders footer actions with the shared btn classes', () => {
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)
    expect(screen.getByRole('button', { name: 'Add Holding' })).toHaveClass('btn-primary', 'btn-lg')
    expect(screen.getByRole('button', { name: 'Cancel' })).toHaveClass('btn', 'btn-lg')
  })

  it('rejects malformed cost text instead of coercing it', async () => {
    render(<AddEditModal holding={null} onClose={() => {}} onSaved={() => {}} />)

    fireEvent.change(screen.getByPlaceholderText('e.g. TCS, GOLD BEES'), { target: { value: 'VWCE' } })
    fireEvent.change(screen.getByPlaceholderText('0.00'), { target: { value: '1,,2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add Holding' }))

    expect(await screen.findByText('Enter a valid average cost price')).toBeInTheDocument()
    expect(api.createHolding).not.toHaveBeenCalled()
  })
})

describe('AddEditModal scheme_code AMFI field', () => {
  beforeEach(() => { vi.clearAllMocks() })

  const mfHolding = (schemeCode?: number): HoldingWithPrice => ({
    id: 'h-mf',
    script: 'ICICI Nifty Next 50',
    symbol: '0p0000xuys.BO',
    type: 'mutual_fund',
    currency: 'INR',
    stocks_owned: 100,
    avg_cost_price: 64,
    realized_pnl: 0,
    ...(schemeCode != null ? { scheme_code: schemeCode } : {}),
  })

  it('renders read-only when scheme_code is already set', () => {
    render(<AddEditModal holding={mfHolding(120716)} onClose={() => {}} onSaved={() => {}} />)
    const input = screen.getByLabelText('AMFI Scheme Code') as HTMLInputElement
    expect(input.readOnly).toBe(true)
    expect(input).toHaveValue(120716)
    expect(screen.queryByText(/api\.mfapi\.in/)).toBeNull()
  })

  it('renders editable with lookup guide when scheme_code is absent', () => {
    render(<AddEditModal holding={mfHolding()} onClose={() => {}} onSaved={() => {}} />)
    const input = screen.getByLabelText('AMFI Scheme Code') as HTMLInputElement
    expect(input.readOnly).toBe(false)
    expect(screen.getByText(/api\.mfapi\.in/)).toBeInTheDocument()
  })

  it('submits the existing code unchanged when field is read-only', async () => {
    render(<AddEditModal holding={mfHolding(120716)} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(api.updateHolding).toHaveBeenCalledOnce())
    expect(api.updateHolding).toHaveBeenCalledWith('h-mf',
      expect.objectContaining({ scheme_code: 120716 }), undefined)
  })

  it('submits a user-entered code when field was blank', async () => {
    render(<AddEditModal holding={mfHolding()} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.change(screen.getByLabelText('AMFI Scheme Code'), { target: { value: '120716' } })
    fireEvent.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(api.updateHolding).toHaveBeenCalledOnce())
    expect(api.updateHolding).toHaveBeenCalledWith('h-mf',
      expect.objectContaining({ scheme_code: 120716 }), undefined)
  })

  it('omits scheme_code from the payload when the field is left blank', async () => {
    render(<AddEditModal holding={mfHolding()} onClose={() => {}} onSaved={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Update' }))
    await waitFor(() => expect(api.updateHolding).toHaveBeenCalledOnce())
    const [, payload] = vi.mocked(api.updateHolding).mock.calls[0]
    expect(payload).not.toHaveProperty('scheme_code')
  })

  it('is hidden for non-Indian holdings', () => {
    const stock: HoldingWithPrice = { id: 'h2', script: 'Apple', symbol: 'AAPL', type: 'stock', currency: 'INR', stocks_owned: 1, avg_cost_price: 150, realized_pnl: 0 }
    render(<AddEditModal holding={stock} onClose={() => {}} onSaved={() => {}} />)
    expect(screen.queryByLabelText('AMFI Scheme Code')).toBeNull()
  })

  it('is hidden for Indian stocks (not ETF/MF)', () => {
    const stock: HoldingWithPrice = { id: 'h3', script: 'TCS', symbol: 'TCS.NS', type: 'stock', currency: 'INR', stocks_owned: 10, avg_cost_price: 3400, realized_pnl: 0 }
    render(<AddEditModal holding={stock} onClose={() => {}} onSaved={() => {}} />)
    expect(screen.queryByLabelText('AMFI Scheme Code')).toBeNull()
  })
})
