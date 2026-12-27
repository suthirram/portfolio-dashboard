import { Navigate } from 'react-router-dom'
import { useUiMode } from '../../lib/uiMode'
import { Ui2WatchlistPage } from './Ui2WatchlistPage'

// The Watchlist is built for the UI_2.0 interface (its styles are scoped to
// it). An account on the glass interface does not see it in its navigation, and
// a typed or bookmarked /watchlist sends it home instead of an unstyled page.
export function WatchlistRoute() {
  return useUiMode() === 'ui2' ? <Ui2WatchlistPage /> : <Navigate to="/" replace />
}
