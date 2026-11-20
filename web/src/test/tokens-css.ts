// Reads the design tokens out of src/index.css for tokens.test.ts and
// contrast.test.ts: the @theme palette, the light (`:root, .light`) and dark
// (`.dark`) alias blocks, and an alias's final oklch value in either theme.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

// vitest runs from web/
export const SRC = join(process.cwd(), 'src')
export const css = readFileSync(join(SRC, 'index.css'), 'utf8')

export const LIGHT = ':root,\n.light'
export const DARK = '.dark'

/** The body of the top-level block opened by `selector {`. */
export function block(selector: string): string {
  const start = css.indexOf(`\n${selector} {`)
  if (start < 0) throw new Error(`no ${JSON.stringify(selector)} block in index.css`)
  return css.slice(start, css.indexOf('\n}', start))
}

/** Custom property names declared in a block, in order. */
export const names = (b: string) => [...b.matchAll(/^\s*(--[\w-]+):/gm)].map((m) => m[1]!)

/** Custom property values declared in a block (comments after the `;` dropped). */
export const values = (b: string) => new Map([...b.matchAll(/^\s*(--[\w-]+):\s*(.+?);/gm)].map((m) => [m[1]!, m[2]!]))

const palette = values(block('@theme'))
const light = values(block(LIGHT))
const dark = values(block(DARK))

export type Theme = 'light' | 'dark'

/** The oklch() value an alias (or palette step) ends at in a theme. */
export function resolve(theme: Theme, name: string): string {
  const look = (n: string) => (theme === 'dark' ? dark.get(n) : undefined) ?? light.get(n) ?? palette.get(n)
  let value = look(name)
  for (let hops = 0; value?.startsWith('var(') && hops < 10; hops++) {
    value = look(/^var\((--[\w-]+)\)$/.exec(value)![1]!)
  }
  if (!value || !value.startsWith('oklch(')) throw new Error(`cannot resolve ${name} in ${theme}: ${value}`)
  return value
}
