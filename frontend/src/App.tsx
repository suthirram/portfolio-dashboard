import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom'
import CurrencySprinkle from './components/CurrencySprinkle'
import { AuthProvider } from './features/auth/AuthContext'
import { RedirectIfAuthed, RequireAdmin, RequireAuth, RequireGold, RequireSuperAdmin } from './features/auth/guards'
import LoginPage from './features/auth/LoginPage'
import SignupPage from './features/auth/SignupPage'
import ForgotPasswordPage from './features/auth/ForgotPasswordPage'
import OnboardingPage from './features/auth/OnboardingPage'
import ProfilePage from './features/auth/ProfilePage'
import DashboardPage from './features/dashboard/DashboardPage'
import HistoryPage from './features/history/HistoryPage'
import TransactionsPage from './features/transactions/TransactionsPage'
import { WatchlistRoute } from './ui2/watchlist/WatchlistRoute'
import InvestmentDeltaRoute from './features/transactions/InvestmentDeltaRoute'
import DividendsPage from './features/dividends/DividendsPage'
import HistoryChartPage from './features/history/HistoryChartPage'
import GoldPage from './features/gold/GoldPage'
import AdminUserList from './features/admin/AdminUserList'
import AdminUserView from './features/admin/AdminUserView'
import AdminUserTransactions from './features/admin/AdminUserTransactions'
import AdminUserDividends from './features/admin/AdminUserDividends'
import AdminManageAdmins from './features/admin/AdminManageAdmins'
import AdminBranding from './features/admin/AdminBranding'
import AdminLogos from './features/admin/AdminLogos'
import RecapPage from './features/recap/RecapPage'
import { BrandingProvider } from './lib/useBranding'
import { PageTitle } from './lib/pageTitle'
import { UiModeSync } from './lib/uiMode'
import { ShellLayout } from './components/shell/AppShell'

export default function App() {
  return (
    <BrowserRouter>
      <BrandingProvider>
        <AuthProvider>
          <PageTitle />
          <UiModeSync />
          <CurrencySprinkle />
          <Routes>
            <Route path="/login" element={<RedirectIfAuthed><LoginPage /></RedirectIfAuthed>} />
            <Route path="/signup" element={<RedirectIfAuthed><SignupPage /></RedirectIfAuthed>} />
            <Route path="/forgot-password" element={<RedirectIfAuthed><ForgotPasswordPage /></RedirectIfAuthed>} />
            <Route path="/onboarding" element={<OnboardingPage />} />

            {/* Signed-in pages: inside the glass shell for ui_revamp accounts
                (PD-054), on their own for everyone else. */}
            <Route element={<ShellLayout />}>
              <Route path="/" element={<RequireAuth><DashboardPage /></RequireAuth>} />
              <Route path="/history" element={<RequireAuth><HistoryPage /></RequireAuth>} />
              <Route path="/transactions" element={<RequireAuth><TransactionsPage /></RequireAuth>} />
              <Route path="/transactions/delta" element={<RequireAuth><InvestmentDeltaRoute /></RequireAuth>} />
              <Route path="/watchlist" element={<RequireAuth><WatchlistRoute /></RequireAuth>} />
              <Route path="/dividends" element={<RequireAuth><DividendsPage /></RequireAuth>} />
              <Route path="/history/chart/:region" element={<RequireAuth><HistoryChartPage /></RequireAuth>} />
              <Route path="/profile" element={<RequireAuth><ProfilePage /></RequireAuth>} />
              <Route path="/gold" element={<RequireGold><GoldPage /></RequireGold>} />
              <Route path="/recap/:year" element={<RequireAuth><RecapPage /></RequireAuth>} />

              <Route path="/admin" element={<RequireAdmin><AdminUserList /></RequireAdmin>} />
              <Route path="/admin/users/:id" element={<RequireAdmin><AdminUserView /></RequireAdmin>} />
              <Route path="/admin/users/:id/transactions" element={<RequireAdmin><AdminUserTransactions /></RequireAdmin>} />
              <Route path="/admin/users/:id/dividends" element={<RequireAdmin><AdminUserDividends /></RequireAdmin>} />
              <Route path="/admin/admins" element={<RequireSuperAdmin><AdminManageAdmins /></RequireSuperAdmin>} />
              <Route path="/admin/branding" element={<RequireSuperAdmin><AdminBranding /></RequireSuperAdmin>} />
              <Route path="/admin/logos" element={<RequireSuperAdmin><AdminLogos /></RequireSuperAdmin>} />
            </Route>

            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </AuthProvider>
      </BrandingProvider>
    </BrowserRouter>
  )
}
