import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import ThemePicker from '../ThemePicker'
import { ArrowLeftIcon } from '../Icon'
import { useTheme } from '../../lib/useTheme'
import { useAuthOptional } from '../../features/auth/AuthContext'

// GlassPageHeader is the glass interface's page header (PD-066): a back link,
// the page title with an optional badge and description, the page's actions,
// and the theme picker (shown only at 860px and below, #515). Without actions
// it is bare: the title sits on the page instead of in an empty glass bar.
export function GlassPageHeader({ title, backTo = '/', backLabel = 'Back to dashboard', badge, description, actions }: {
  title: ReactNode
  backTo?: string
  backLabel?: string
  badge?: ReactNode
  description?: ReactNode
  actions?: ReactNode
}) {
  // Same calls the pages made; useTheme instances agree through the pd:theme event.
  const auth = useAuthOptional()
  const { theme, set: setTheme } = useTheme({ premium: auth?.user ? auth.user.premium : undefined })
  return (
    <header className={`nav-glass page-nav${actions ? '' : ' page-nav-bare'}`}>
      <div className="page-heading">
        <Link to={backTo} className="btn-icon" aria-label={backLabel} title={backLabel}>
          <ArrowLeftIcon size={14} />
        </Link>
        <div className="page-heading-text">
          <h1 className="page-title">{title}{badge && <span className="pill page-badge">{badge}</span>}</h1>
          {description && <p className="page-description">{description}</p>}
        </div>
      </div>
      {actions && <div className="page-actions">{actions}</div>}
      <ThemePicker variant="inline" theme={theme} premium={auth?.user?.premium} onSelect={setTheme} />
    </header>
  )
}
