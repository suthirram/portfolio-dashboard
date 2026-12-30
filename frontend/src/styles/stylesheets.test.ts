/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { basename } from 'node:path'
import { expect, it } from 'vitest'

// A stylesheet missing from the list would load with its page, so its place in
// the cascade would depend on which page was opened first.
it('lists every stylesheet a component imports', () => {
  const listed = readFileSync('src/styles/stylesheets.ts', 'utf8')
  const sources = import.meta.glob(['../**/*.{ts,tsx}', '!./stylesheets*.ts', '!../test/**', '!../main.tsx'], {
    query: '?raw', import: 'default', eager: true,
  }) as Record<string, string>
  const imported = Object.values(sources)
    .flatMap(source => [...source.matchAll(/^import '([^']+\.css)'/gm)])
    .map(match => basename(match[1]))
  expect(imported.length).toBeGreaterThan(20)
  expect(imported.filter(name => !listed.includes(`/${name}'`))).toEqual([])
})
