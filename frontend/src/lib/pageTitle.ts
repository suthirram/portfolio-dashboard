import { useEffect } from 'react'
import { matchPath, useLocation } from 'react-router-dom'

// Each page names itself in the browser tab, the history list and bookmarks.

const APP_NAME = 'Portfolio Dashboard'

const TITLES: [path: string, title: (params: Record<string, string | undefined>) => string][] = [
  ['/', () => 'Overview'],
  ['/history', () => 'History'],
  ['/history/chart/:region', params => `${params.region} history chart`],
  ['/transactions', () => 'Transactions'],
  ['/transactions/delta', () => 'Investment delta'],
  ['/watchlist', () => 'Watchlist'],
  ['/dividends', () => 'Dividends'],
  ['/gold', () => 'Gold'],
  ['/recap/:year', params => `${params.year} in review`],
  ['/profile', () => 'Profile & security'],
  ['/admin', () => 'Administration'],
  ['/admin/admins', () => 'Administrators'],
  ['/admin/branding', () => 'Branding'],
  ['/admin/logos', () => 'Logos'],
  ['/admin/users/:id', () => 'User portfolio'],
  ['/admin/users/:id/transactions', () => 'User transactions'],
  ['/admin/users/:id/dividends', () => 'User dividends'],
  ['/login', () => 'Log in'],
  ['/signup', () => 'Create account'],
  ['/forgot-password', () => 'Reset password'],
  ['/onboarding', () => 'Set up your account'],
]

export function pageTitle(pathname: string): string {
  for (const [path, title] of TITLES) {
    const match = matchPath(path, pathname)
    if (match) return `${title(match.params)} · ${APP_NAME}`
  }
  return APP_NAME
}

// PageTitle keeps document.title in step with the route.
export function PageTitle() {
  const { pathname } = useLocation()
  useEffect(() => { document.title = pageTitle(pathname) }, [pathname])
  return null
}
