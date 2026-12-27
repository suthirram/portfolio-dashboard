import { useUiMode } from '../../lib/uiMode'
import WatchlistGlassPage from '../../features/watchlist/WatchlistGlassPage'
import { Ui2WatchlistPage } from './Ui2WatchlistPage'

// The one place the Watchlist's interface is chosen: the UI_2.0 page for a ui2
// account, the glass page for a glass account. Both read the same hooks, so
// they show the same list and behave the same.
export function WatchlistRoute() {
  return useUiMode() === 'ui2' ? <Ui2WatchlistPage /> : <WatchlistGlassPage />
}
