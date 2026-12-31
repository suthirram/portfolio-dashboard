import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { lazyPage, loadPage } from './lazyPage'

const page = { default: () => null }
const missingFile = () => Promise.reject(new TypeError('Failed to fetch dynamically imported module'))

describe('loadPage', () => {
  beforeEach(() => { window.sessionStorage.clear() })
  afterEach(() => { vi.restoreAllMocks() })

  it('returns the page without reloading when it loads', async () => {
    const reload = vi.fn()
    await expect(loadPage(() => Promise.resolve(page), reload)).resolves.toBe(page)
    expect(reload).not.toHaveBeenCalled()
  })

  it('reloads once for a missing file, then reports the error', async () => {
    const reload = vi.fn()
    void loadPage(missingFile, reload)
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1))

    await expect(loadPage(missingFile, reload)).rejects.toThrow('Failed to fetch')
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('may reload again for a later deploy', async () => {
    const reload = vi.fn()
    void loadPage(missingFile, reload)
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1))

    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 120_000)
    void loadPage(missingFile, reload)
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(2))
  })

  it('never reloads while offline', async () => {
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    const reload = vi.fn()
    await expect(loadPage(missingFile, reload)).rejects.toThrow('Failed to fetch')
    expect(reload).not.toHaveBeenCalled()
  })

  it('preload swallows a failure and leaves the reload allowance alone', async () => {
    await expect(lazyPage(missingFile).preload()).resolves.toBeUndefined()
    expect(window.sessionStorage).toHaveLength(0)
  })
})
