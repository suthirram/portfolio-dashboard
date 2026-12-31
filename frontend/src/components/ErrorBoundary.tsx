import { Component, Suspense, type ReactNode } from 'react'
import { Outlet, useLocation } from 'react-router-dom'
import { useAuthOptional } from '../features/auth/AuthContext'
import { PageSpinner } from './PageSpinner'

// React unmounts the whole tree when a render throws and nothing catches it,
// which leaves a blank page. ErrorBoundary shows ErrorScreen instead. A new
// resetKey clears the error, so moving to another page recovers without a
// reload.

interface Props {
  children: ReactNode
  resetKey?: string
}

export class ErrorBoundary extends Component<Props, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  componentDidUpdate(previous: Props) {
    if (this.state.failed && previous.resetKey !== this.props.resetKey) this.setState({ failed: false })
  }

  render() {
    return this.state.failed ? <ErrorScreen /> : this.props.children
  }
}

// Plain links and a full reload on purpose: the screen also covers a crash
// outside the router, where <Link> would throw again. The button classes of
// both interfaces are listed; each stylesheet only styles its own.
export function ErrorScreen() {
  return (
    <main className="error-screen" role="alert">
      <h1>This page couldn’t be shown</h1>
      <p>Something went wrong while displaying it. Reload to try again.</p>
      <div className="error-screen-actions">
        <button type="button" className="btn-primary ui2-btn ui2-btn-primary" onClick={() => window.location.reload()}>
          Reload page
        </button>
        <a href="/" className="btn-ghost ui2-btn">Go to Overview</a>
      </div>
    </main>
  )
}

// PageOutlet is the shells' <Outlet>: a page that is loading or has crashed
// shows that inside the shell, so the navigation stays usable. Signing out
// resets a crash too: the route guard that redirects to login sits inside the
// crashed outlet.
export function PageOutlet() {
  const { pathname } = useLocation()
  const userId = useAuthOptional()?.user?.id ?? ''
  return (
    <ErrorBoundary resetKey={`${userId} ${pathname}`}>
      <Suspense fallback={<PageSpinner />}><Outlet /></Suspense>
    </ErrorBoundary>
  )
}
