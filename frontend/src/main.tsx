import React from 'react'
import ReactDOM from 'react-dom/client'
import './styles/stylesheets'
import App from './App'
import { ErrorBoundary } from './components/ErrorBoundary'
import { initBranding } from './lib/useBranding'
import { initTheme } from './lib/useTheme'
import { initUiMode } from './lib/uiMode'
import { preloadPage } from './pages'
import './index.css'

// Apply the stored theme and UI mode before first paint so unauthenticated
// pages (login/signup) render in the chosen theme and look too.
initTheme()
initUiMode()
initBranding()
preloadPage(window.location.pathname)

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <ErrorBoundary><App /></ErrorBoundary>
  </React.StrictMode>,
)
