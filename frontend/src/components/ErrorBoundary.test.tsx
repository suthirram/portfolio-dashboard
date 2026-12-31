import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { AuthProvider } from '../features/auth/AuthContext'
import { RequireAuth } from '../features/auth/guards'
import { api, type User } from '../lib/api/client'
import { ShellLayout } from './shell/AppShell'
import { ErrorBoundary } from './ErrorBoundary'

vi.mock('../lib/api/client', async importOriginal => ({
  ...await importOriginal<typeof import('../lib/api/client')>(),
  api: { me: vi.fn(), logout: vi.fn() },
}))
vi.mock('../lib/logos/LogoMapContext', () => ({
  LogoMapProvider: ({ children }: { children: React.ReactNode }) => children,
}))

function BrokenPage(): never {
  throw new Error('bad data')
}

// The app's own nesting: the guard sits inside the shell's outlet.
async function openBrokenPage(uiMode: string) {
  vi.mocked(api.me).mockResolvedValue({ id: 'u1', username: 'alice', name: 'Alice', role: 'user', ui_mode: uiMode } as User)
  vi.mocked(api.logout).mockResolvedValue(undefined)
  render(
    <MemoryRouter initialEntries={['/history']}>
      <AuthProvider>
        <Routes>
          <Route path="/login" element={<h1>Login page</h1>} />
          <Route element={<ShellLayout />}>
            <Route path="/history" element={<RequireAuth><BrokenPage /></RequireAuth>} />
            <Route path="/dividends" element={<RequireAuth><h1>Dividends page</h1></RequireAuth>} />
          </Route>
        </Routes>
      </AuthProvider>
    </MemoryRouter>,
  )
  await screen.findByRole('alert')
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
    await openBrokenPage(uiMode)
    await userEvent.click(screen.getAllByRole('link', { name: 'Dividends' })[0])
    expect(screen.getByRole('heading', { name: 'Dividends page' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it.each(['ui2', 'glass'])('returns to login when the %s user logs out from a crashed page', async uiMode => {
    await openBrokenPage(uiMode)
    if (uiMode === 'ui2') await userEvent.click(screen.getByRole('button', { name: /Alice/ }))
    await userEvent.click(screen.getByRole(uiMode === 'ui2' ? 'menuitem' : 'button', { name: 'Log out' }))
    expect(await screen.findByRole('heading', { name: 'Login page' })).toBeInTheDocument()
  })
})
