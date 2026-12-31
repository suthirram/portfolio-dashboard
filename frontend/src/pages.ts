import { matchPath } from 'react-router-dom'
import { lazyPage, type LazyPage } from './lib/lazyPage'

// Every page except Login loads on demand. Login stays in the main bundle: it
// is what a signed-out visitor sees first.
export const SignupPage = lazyPage(() => import('./features/auth/SignupPage'))
export const ForgotPasswordPage = lazyPage(() => import('./features/auth/ForgotPasswordPage'))
export const OnboardingPage = lazyPage(() => import('./features/auth/OnboardingPage'))
export const ProfilePage = lazyPage(() => import('./features/auth/ProfilePage'))
export const DashboardPage = lazyPage(() => import('./features/dashboard/DashboardPage'))
export const HistoryPage = lazyPage(() => import('./features/history/HistoryPage'))
export const HistoryChartPage = lazyPage(() => import('./features/history/HistoryChartPage'))
export const TransactionsPage = lazyPage(() => import('./features/transactions/TransactionsPage'))
export const InvestmentDeltaRoute = lazyPage(() => import('./features/transactions/InvestmentDeltaRoute'))
export const WatchlistRoute = lazyPage(() =>
  import('./ui2/watchlist/WatchlistRoute').then(module => ({ default: module.WatchlistRoute })))
export const DividendsPage = lazyPage(() => import('./features/dividends/DividendsPage'))
export const GoldPage = lazyPage(() => import('./features/gold/GoldPage'))
export const RecapPage = lazyPage(() => import('./features/recap/RecapPage'))
export const AdminUserList = lazyPage(() => import('./features/admin/AdminUserList'))
export const AdminUserView = lazyPage(() => import('./features/admin/AdminUserView'))
export const AdminUserTransactions = lazyPage(() => import('./features/admin/AdminUserTransactions'))
export const AdminUserDividends = lazyPage(() => import('./features/admin/AdminUserDividends'))
export const AdminManageAdmins = lazyPage(() => import('./features/admin/AdminManageAdmins'))
export const AdminBranding = lazyPage(() => import('./features/admin/AdminBranding'))
export const AdminLogos = lazyPage(() => import('./features/admin/AdminLogos'))

// The daily pages, the ones worth fetching before they are asked for.
const DAILY_PAGES: Record<string, LazyPage> = {
  '/': DashboardPage,
  '/history': HistoryPage,
  '/transactions': TransactionsPage,
  '/watchlist': WatchlistRoute,
  '/dividends': DividendsPage,
}

// preloadPage fetches the opening page's file while /auth/me is still
// answering, instead of after it.
export function preloadPage(pathname: string) {
  const match = Object.keys(DAILY_PAGES).find(path => matchPath(path, pathname))
  if (match) void DAILY_PAGES[match].preload()
}

// warmDailyPages fetches the rest once the browser is idle, so moving between
// them does not wait on the network. Skipped when the user saves data.
export function warmDailyPages(): () => void {
  const connection = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection
  if (connection?.saveData) return () => {}
  const warm = () => { Object.values(DAILY_PAGES).forEach(page => { void page.preload() }) }
  // Safari has no requestIdleCallback.
  if (typeof window.requestIdleCallback !== 'function') {
    const timer = window.setTimeout(warm, 2_000)
    return () => window.clearTimeout(timer)
  }
  const handle = window.requestIdleCallback(warm, { timeout: 5_000 })
  return () => window.cancelIdleCallback(handle)
}
