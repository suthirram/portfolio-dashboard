import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { ShellLayout } from './shell/AppShell'
import { ErrorBoundary } from './ErrorBoundary'

const account = vi.hoisted(() => ({ uiMode: 'ui2' }))
vi.mock('../features/auth/AuthContext', () => ({
  useAuthOptional: () => ({
    user: { id: 'u1', username: 'alice', name: 'Alice', role: 'user', ui_mode: account.uiMode },
    logout: vi.fn(),
  }),
}))
vi.mock('../lib/logos/LogoMapContext', () => ({
  LogoMapProvider: ({ children }: { children: React.ReactNode }) => children,
}))

function BrokenPage(): never {
  throw new Error('bad data')
}

describe('ErrorBoundary', () => {
  // React reports a caught render error on console.error and as a window
  // error event, which jsdom prints; keep the log clean.
  const silence = (e: ErrorEvent) => e.preventDefault()
  beforeEach(() => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    window.addEventListener('error', silence)
  })
  afterEach(() => {
    vi.restoreAllMocks()
    window.removeEventListener('error', silence)
  })

  it('shows a recoverable message instead of a blank page', () => {
    render(<ErrorBoundary><BrokenPage /></ErrorBoundary>)
    expect(screen.getByRole('alert')).toHaveTextContent('This page couldn’t be shown')
    expect(screen.getByRole('button', { name: 'Reload page' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Go to Overview' })).toHaveAttribute('href', '/')
  })

  it.each(['ui2', 'glass'])('keeps the %s navigation and recovers on the next page', async uiMode => {
    account.uiMode = uiMode
    render(
      <MemoryRouter initialEntries={['/history']}>
        <Routes>
          <Route element={<ShellLayout />}>
            <Route path="/history" element={<BrokenPage />} />
            <Route path="/dividends" element={<h1>Dividends page</h1>} />
          </Route>
        </Routes>
      </MemoryRouter>,
    )
    expect(screen.getByRole('alert')).toBeInTheDocument()

    await userEvent.click(screen.getAllByRole('link', { name: 'Dividends' })[0])
    expect(screen.getByRole('heading', { name: 'Dividends page' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
