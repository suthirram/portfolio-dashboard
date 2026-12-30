/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter } from 'react-router-dom'
import { PageTitle, pageTitle } from './pageTitle'

it('follows the route', async () => {
  render(<MemoryRouter initialEntries={['/']}><PageTitle /><Link to="/dividends?currency=EUR">Dividends</Link></MemoryRouter>)
  expect(document.title).toBe('Overview · Portfolio Dashboard')
  await userEvent.click(screen.getByRole('link', { name: 'Dividends' }))
  expect(document.title).toBe('Dividends · Portfolio Dashboard')
})

it.each([
  ['/history/chart/EUR', 'EUR history chart · Portfolio Dashboard'],
  ['/recap/2026', '2026 in review · Portfolio Dashboard'],
  ['/admin/users/u1/dividends', 'User dividends · Portfolio Dashboard'],
  ['/no-such-page', 'Portfolio Dashboard'],
])('names %s', (pathname, title) => {
  expect(pageTitle(pathname)).toBe(title)
})

it('names every route the app has, each differently', () => {
  const paths = [...readFileSync('src/App.tsx', 'utf8').matchAll(/<Route path="(\/[^"]*)"/g)].map(match => match[1])
  expect(paths.length).toBeGreaterThan(20)
  const titles = paths.map(pageTitle)
  expect(paths.filter((_, i) => titles[i] === 'Portfolio Dashboard')).toEqual([])
  expect(new Set(titles).size).toBe(paths.length)
})
