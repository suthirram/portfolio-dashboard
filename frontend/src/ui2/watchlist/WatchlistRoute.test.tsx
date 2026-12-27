import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { WatchlistRoute } from './WatchlistRoute'

const mode = vi.hoisted(() => ({ value: 'ui2' }))
vi.mock('../../lib/uiMode', () => ({ useUiMode: () => mode.value }))
vi.mock('./Ui2WatchlistPage', () => ({ Ui2WatchlistPage: () => <div>watchlist page</div> }))

function renderAt() {
  return render(
    <MemoryRouter initialEntries={['/watchlist']}>
      <Routes>
        <Route path="/watchlist" element={<WatchlistRoute />} />
        <Route path="/" element={<div>home</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('WatchlistRoute', () => {
  it('shows the page on the UI_2.0 interface', () => {
    mode.value = 'ui2'
    renderAt()
    expect(screen.getByText('watchlist page')).toBeInTheDocument()
  })

  it('sends a glass account home instead of an unstyled page', () => {
    mode.value = 'glass'
    renderAt()
    expect(screen.getByText('home')).toBeInTheDocument()
    expect(screen.queryByText('watchlist page')).not.toBeInTheDocument()
  })
})
