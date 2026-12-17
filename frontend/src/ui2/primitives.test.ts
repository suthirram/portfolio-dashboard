/// <reference types="node" />

import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const primitivesCss = readFileSync(resolve(process.cwd(), 'src/ui2/primitives.css'), 'utf8')

const declarationsFor = (selector: string) => {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return Array.from<RegExpMatchArray>(primitivesCss.matchAll(new RegExp(`${escaped}\\s*\\{([^}]*)\\}`, 'g')))
    .map(match => match[1])
    .join('\n')
}

describe('ui2 dialog styles', () => {
  it('sizes the standard dialog to the 600px email width, narrowing on a phone', () => {
    expect(declarationsFor(':root[data-ui="ui2"] .ui2-dialog')).toContain('width: min(600px, calc(100% - 32px));')
  })
})
