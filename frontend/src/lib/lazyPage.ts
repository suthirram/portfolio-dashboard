import { lazy, type ComponentType, type LazyExoticComponent } from 'react'

// Pages load as separate files. After a deploy an open tab still asks for the
// previous build's files, which are gone, so a failed load reloads the app
// once to pick up the new build. If that already happened moments ago, or the
// device is offline, the error goes to ErrorBoundary instead of looping.

const RELOADED_AT_KEY = 'pd_page_reload'
const RELOAD_WINDOW_MS = 60_000

type PageModule = { default: ComponentType }
export type LazyPage = LazyExoticComponent<ComponentType> & { preload: () => Promise<unknown> }

function mayReload(): boolean {
  if (navigator.onLine === false) return false
  try {
    const reloadedAt = Number(window.sessionStorage.getItem(RELOADED_AT_KEY))
    if (Date.now() - reloadedAt < RELOAD_WINDOW_MS) return false
    window.sessionStorage.setItem(RELOADED_AT_KEY, String(Date.now()))
    return true
  } catch {
    return false // Without storage a second failure could not be told from the first.
  }
}

export async function loadPage<Module>(
  load: () => Promise<Module>,
  reload: () => void = () => window.location.reload(),
): Promise<Module> {
  try {
    return await load()
  } catch (error) {
    if (!mayReload()) throw error
    reload()
    return new Promise<Module>(() => {}) // Keep the spinner until the reload lands.
  }
}

// lazyPage is React.lazy plus preload(), which fetches the file early and
// ignores failures: rendering the page is what reports them.
export function lazyPage(load: () => Promise<PageModule>): LazyPage {
  return Object.assign(lazy(() => loadPage(load)), { preload: () => load().catch(() => undefined) })
}
