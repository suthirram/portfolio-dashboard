import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { WatchlistRoute } from './WatchlistRoute'

const mode = vi.hoisted(() => ({ value: 'ui2' }))
vi.mock('../../lib/uiMode', () => ({ useUiMode: () => mode.value }))
vi.mock('./Ui2WatchlistPage', () => ({ Ui2WatchlistPage: () => <div>ui2 watchlist</div> }))
vi.mock('../../features/watchlist/WatchlistGlassPage', () => ({ default: () => <div>glass watchlist</div> }))

const renderRoute = () => render(<MemoryRouter><WatchlistRoute /></MemoryRouter>)

describe('WatchlistRoute', () => {
  it('shows the UI_2.0 page for a ui2 account', () => {
    mode.value = 'ui2'
    renderRoute()
    expect(screen.getByText('ui2 watchlist')).toBeInTheDocument()
    expect(screen.queryByText('glass watchlist')).not.toBeInTheDocument()
  })

  it('shows the glass page for a glass account instead of hiding the feature', () => {
    mode.value = 'glass'
    renderRoute()
    expect(screen.getByText('glass watchlist')).toBeInTheDocument()
    expect(screen.queryByText('ui2 watchlist')).not.toBeInTheDocument()
  })
})
