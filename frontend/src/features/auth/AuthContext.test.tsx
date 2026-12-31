import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { api } from '../../lib/api/client'
import { AuthProvider, useAuth } from './AuthContext'
import { RequireAuth } from './guards'
import LoginPage from './LoginPage'

// The real client over a fake server, so the 401 path is covered end to end.
const account = { id: 'u1', username: 'alice', name: 'Alice', role: 'user', region: 'india', ui_mode: 'ui2' }
const server = { signedIn: true, meStatus: 200, meCalls: 0 }

function answer(path: string): Response {
  const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status })
  if (path === '/api/auth/me') {
    server.meCalls++
    if (server.meStatus !== 200) return json(server.meStatus, { error: 'unavailable' })
    return server.signedIn ? json(200, account) : json(401, { error: 'not logged in' })
  }
  if (path === '/api/auth/login') { server.signedIn = true; return json(200, account) }
  if (!server.signedIn) return json(401, { error: 'not logged in' })
  if (path === '/api/auth/password') return json(401, { error: 'current password is incorrect' })
  return json(200, [])
}

function DividendsPage() {
  const { search } = useLocation()
  const { refresh } = useAuth()
  const load = () => Promise.allSettled([api.listHoldings(), api.getSummary(), api.getPrices()])
  return (
    <>
      <h1>Dividends {search}</h1>
      <button onClick={() => { void load() }}>Load</button>
      <button onClick={() => { api.updatePassword({ current_password: 'wrong', new_password: 'longenough' }).catch(() => {}) }}>Change password</button>
      <button onClick={() => { void refresh() }}>Refresh account</button>
    </>
  )
}

async function openPage() {
  render(
    <MemoryRouter initialEntries={['/dividends?currency=EUR']}>
      <AuthProvider>
        <Routes>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/dividends" element={<RequireAuth><DividendsPage /></RequireAuth>} />
        </Routes>
      </AuthProvider>
    </MemoryRouter>,
  )
  await screen.findByRole('heading', { name: 'Dividends ?currency=EUR' })
}

describe('AuthProvider', () => {
  beforeEach(() => {
    Object.assign(server, { signedIn: true, meStatus: 200, meCalls: 0 })
    vi.stubGlobal('fetch', vi.fn(async (url: string) => answer(url)))
  })
  afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks() })

  it('sends an ended session to Login once, says why, and returns to the same view', async () => {
    await openPage()
    server.signedIn = false
    await userEvent.click(screen.getByRole('button', { name: 'Load' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Your session has ended')
    expect(server.meCalls).toBe(2) // Opening the page, then one check for three failed requests.

    await userEvent.type(screen.getByLabelText('Username'), 'alice')
    await userEvent.type(screen.getByLabelText('Password'), 'example-password')
    await userEvent.click(screen.getByRole('button', { name: 'Log in' }))
    expect(await screen.findByRole('heading', { name: 'Dividends ?currency=EUR' })).toBeInTheDocument()
  })

  it('stays signed in when a 401 only means a wrong current password', async () => {
    await openPage()
    await userEvent.click(screen.getByRole('button', { name: 'Change password' }))
    await waitFor(() => expect(server.meCalls).toBe(2))
    expect(screen.getByRole('heading', { name: /Dividends/ })).toBeInTheDocument()
  })

  it('stays signed in when refreshing the account fails for another reason', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    await openPage()
    server.meStatus = 503
    await userEvent.click(screen.getByRole('button', { name: 'Refresh account' }))
    await waitFor(() => expect(server.meCalls).toBe(2))
    expect(await screen.findByRole('heading', { name: /Dividends/ })).toBeInTheDocument()
  })
})
