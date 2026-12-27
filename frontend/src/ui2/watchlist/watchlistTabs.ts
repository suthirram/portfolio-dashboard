import type { WatchlistItem } from '../../types'

export type WatchlistTab = 'all' | 'holdings' | 'nil'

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

// parseTab reads the ?tab= query value; anything unknown is All.
export function parseTab(value: string | null): WatchlistTab {
  return value === 'holdings' || value === 'nil' ? value : 'all'
}
