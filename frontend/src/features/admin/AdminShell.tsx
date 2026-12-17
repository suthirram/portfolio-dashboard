import type { ReactNode } from 'react'
import { Link, NavLink } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { useTheme } from '../../lib/useTheme'
import ThemePicker from '../../components/ThemePicker'
import { ShieldIcon, ArrowLeftIcon, LogOutIcon, UsersIcon, SettingsIcon } from '../../components/Icon'

export function AdminShell({ children }: { children: ReactNode }) {
  const { user, logout } = useAuth()
  const { theme, set: setTheme } = useTheme({ premium: user ? user.premium : undefined })
  const isSuper = user?.role === 'superadmin'

  return (
    <div className="page-art page-art-admin page-art-users" style={{ minHeight: '100vh' }}>
      {/* The glass shell (PD-054) already has the brand, account, theme and
          log out, so it hides this header (.shell-dup) and keeps the tabs. */}
      <header className="nav-glass page-nav shell-dup">

        <div style={{ display: 'flex', alignItems: 'center', gap: 16 }}>
          <Link to="/" style={{ display: 'flex', alignItems: 'center', gap: 12, textDecoration: 'none', color: 'inherit' }}>
            <div className="brand-tile" style={{ width: 32, height: 32 }}><ShieldIcon size={18} /></div>
            <span style={{ fontSize: 16, fontWeight: 700, letterSpacing: '-0.02em' }}>Admin</span>
          </Link>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <span style={{ fontSize: 13, color: 'var(--text-secondary)' }}>{user?.name || user?.username}</span>
          <ThemePicker variant="inline" theme={theme} premium={user?.premium} onSelect={setTheme} />
          <button onClick={logout} className="btn">
            <LogOutIcon size={14} /> Log out
          </button>
        </div>
      </header>

      <div className="nav-glass admin-tabs">
        <div style={{ maxWidth: 1400, margin: '0 auto', padding: '12px 28px', display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
          <Link to="/" className="btn-icon shell-dup" aria-label="My portfolio" title="My portfolio">
            <ArrowLeftIcon size={14} />
          </Link>
          <h1 className="shell-only page-title">Admin</h1>
          {/* NavLink stamps aria-current="page" when active; the shared
              .btn[aria-current="page"] rule paints the pill. */}
          <NavLink to="/admin" end className="btn">
            <UsersIcon size={14} /> Users
          </NavLink>
          {isSuper && (
            <NavLink to="/admin/admins" className="btn">
              <ShieldIcon size={14} /> Admins
            </NavLink>
          )}
          {isSuper && (
            <NavLink to="/admin/branding" className="btn">
              <SettingsIcon size={14} /> Branding
            </NavLink>
          )}
          {isSuper && (
            <NavLink to="/admin/logos" className="btn">
              <SettingsIcon size={14} /> Logos
            </NavLink>
          )}
        </div>
      </div>

      <main className="page-main" style={{ maxWidth: 1400, margin: '0 auto' }}>
        {children}
      </main>
    </div>
  )
}
