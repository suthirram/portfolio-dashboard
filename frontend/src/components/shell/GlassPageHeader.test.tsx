import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { GlassPageHeader } from './GlassPageHeader'

// useAuthOptional returns null outside a provider, so no wrapper is needed.
const renderHeader = (node: ReactNode) => render(<MemoryRouter>{node}</MemoryRouter>)

describe('GlassPageHeader', () => {
  it('is bare when the page has no actions', () => {
    renderHeader(<GlassPageHeader title="Watchlist" description="Symbols you follow." />)
    expect(screen.getByRole('banner')).toHaveClass('page-nav', 'page-nav-bare')
    const title = screen.getByRole('heading', { level: 1, name: 'Watchlist' })
    expect(title).toHaveClass('page-title')
    expect(title).not.toHaveAttribute('style')
    expect(screen.getByText('Symbols you follow.')).toHaveClass('page-description')
  })

  it('keeps the toolbar when the page has actions', () => {
    renderHeader(<GlassPageHeader title="Gold" actions={<button>Add purchase</button>} />)
    expect(screen.getByRole('banner')).not.toHaveClass('page-nav-bare')
    expect(screen.getByRole('button', { name: 'Add purchase' }).parentElement).toHaveClass('page-actions')
  })

  it('links back where the page says, with the act-as badge', () => {
    renderHeader(<GlassPageHeader title="Dividends" backTo="/admin/users/42" badge="Asha" />)
    expect(screen.getByRole('link', { name: 'Back to dashboard' })).toHaveAttribute('href', '/admin/users/42')
    expect(screen.getByText('Asha')).toHaveClass('page-badge')
  })

  it('names a different back target when given one', () => {
    renderHeader(<GlassPageHeader title="Gold — Invested vs Current" backTo="/history" backLabel="Back to historical data" />)
    expect(screen.getByRole('link', { name: 'Back to historical data' })).toHaveAttribute('href', '/history')
  })

  it('keeps the theme picker, for phones where the sidebar folds away', () => {
    renderHeader(<GlassPageHeader title="History" />)
    expect(screen.getByRole('banner').querySelector('.theme-picker-inline')).not.toBeNull()
  })
})
