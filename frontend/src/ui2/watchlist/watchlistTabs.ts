import type { WatchlistItem } from '../../types'

export type WatchlistTab = 'all' | 'holdings' | 'nil'

// The page opens on Nil (symbols watched but not held: what the watchlist is
// for), then Holdings, then All. Both interfaces draw the tabs in this order.
export const DEFAULT_TAB: WatchlistTab = 'nil'
export const TAB_LABELS: [WatchlistTab, string][] = [['nil', 'Nil'], ['holdings', 'Holdings'], ['all', 'All']]

// filterByTab: Holdings are the watched symbols the user also holds; Nil are
// the watched symbols they do not.
export function filterByTab(items: WatchlistItem[], tab: WatchlistTab): WatchlistItem[] {
  if (tab === 'holdings') return items.filter(item => item.held)
  if (tab === 'nil') return items.filter(item => !item.held)
  return items
}

export function tabCounts(items: WatchlistItem[]): Record<WatchlistTab, number> {
  const held = items.filter(item => item.held).length
  return { all: items.length, holdings: held, nil: items.length - held }
}

// parseTab reads the ?tab= query value; anything unknown is the default tab.
export function parseTab(value: string | null): WatchlistTab {
  return value === 'holdings' || value === 'nil' || value === 'all' ? value : DEFAULT_TAB
}

// tabParams is the query for a tab: the default tab keeps a clean URL.
export function tabParams(tab: WatchlistTab): Record<string, string> {
  return tab === DEFAULT_TAB ? {} : { tab }
}

// showsPosition: no Nil row is held, so the Position column is left out there.
export function showsPosition(tab: WatchlistTab): boolean {
  return tab !== 'nil'
}
