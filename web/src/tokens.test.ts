// Design-token guard: colors are defined once, in src/index.css, as oklch
// values behind semantic aliases. Anything else (hex, rgb(), a palette step in
// a class name) fails the build.
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'

// vitest runs from web/
const SRC = join(process.cwd(), 'src')

const RAW_HEX = /(?<![\w&#])#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})\b/
const COLOR_FN = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix)\(/
// Tailwind color utilities that name a palette step or a default-palette color
// instead of a semantic alias (bg-surface, text-fg-muted, ...).
const PALETTE_CLASS =
  /(?<![\w-])(?:bg|text|border|ring|fill|stroke|from|to|via|outline|divide|accent|shadow|decoration|caret|placeholder)-(?:(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|brand)-\d{2,3}|white|black)(?![\w-])/

/** Raw color usages found in a source file's text. */
function findRawColors(source: string): string[] {
  const found: string[] = []
  for (const re of [RAW_HEX, COLOR_FN, PALETTE_CLASS]) {
    const m = re.exec(source)
    if (m) found.push(m[0])
  }
  return found
}

function walk(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)],
  )
}

describe('findRawColors', () => {
  test.each([
    ['hex', 'color: #fff;'],
    ['long hex', 'background: #0a1B2c;'],
    ['rgb()', 'color: rgb(0 0 0 / 50%)'],
    ['oklch() outside index.css', 'color: oklch(0.5 0.1 200)'],
    ['default palette class', '<div className="bg-gray-100" />'],
    ['palette step class', '<div className="text-brand-500" />'],
    ['status palette class', '<div className="hover:border-red-600" />'],
    ['white', '<div className="bg-white" />'],
  ])('flags %s', (_name, source) => {
    expect(findRawColors(source)).not.toEqual([])
  })

  test.each([
    '<div className="bg-surface text-fg-muted border-border" />',
    '<div className="bg-brand-subtle text-brand hover:bg-brand-hover text-brand-fg" />',
    '<div className="bg-danger-subtle text-danger-fg border-success-fg" />',
    "document.getElementById('root') // #root and &#39; are not colors",
    '<a href="#main">skip</a>',
  ])('accepts %s', (source) => {
    expect(findRawColors(source)).toEqual([])
  })
})

test('no source file outside index.css uses a raw color', () => {
  const offenders = walk(SRC)
    .filter((f) => /\.(ts|tsx|css)$/.test(f) && !/\.test\.tsx?$/.test(f) && !f.endsWith('index.css'))
    .flatMap((f) => findRawColors(readFileSync(f, 'utf8')).map((c) => `${relative(SRC, f)}: ${c}`))
  expect(offenders).toEqual([])
})

describe('index.css', () => {
  const css = readFileSync(join(SRC, 'index.css'), 'utf8')
  const block = (selector: string) => {
    const start = css.indexOf(`${selector} {`)
    expect(start, `${selector} block`).toBeGreaterThan(-1)
    return css.slice(start, css.indexOf('\n}', start))
  }
  const names = (b: string) => [...b.matchAll(/^\s*(--[\w-]+):/gm)].map((m) => m[1]!)

  test('drops the default palette', () => {
    expect(css).toContain('--color-*: initial;')
  })

  test('palette and shadows are oklch only', () => {
    expect(css).not.toMatch(RAW_HEX)
    expect(css).not.toMatch(/\b(?:rgba?|hsla?|hwb|lab|lch|color-mix)\(/)
    const values = [...block('@theme').matchAll(/^\s*--color-(?!\*)[\w-]+:\s*(.+);/gm)].map((m) => m[1]!)
    expect(values.length).toBeGreaterThan(20)
    for (const value of values) expect(value, 'palette values are oklch').toMatch(/^oklch\(/)
  })

  test('semantic aliases exist in light and dark', () => {
    const light = names(block(':root'))
    const dark = names(block('.dark'))
    for (const alias of ['--canvas', '--surface', '--border', '--fg', '--fg-muted', '--brand', '--danger']) {
      expect(light, `${alias} in :root`).toContain(alias)
      expect(dark, `${alias} in .dark`).toContain(alias)
    }
    // Every themed alias is overridden for dark mode.
    expect(light.filter((n) => !dark.includes(n))).toEqual([])
  })

  test('every alias is exposed as a color utility', () => {
    const exposed = block('@theme inline')
    for (const alias of names(block(':root'))) {
      expect(exposed, alias).toContain(`--color-${alias.slice(2)}: var(${alias});`)
    }
  })

  test('shadows are layered tokens with a dark override', () => {
    const theme = block('@theme')
    const dark = block('.dark')
    for (const s of ['--shadow-xs', '--shadow-sm', '--shadow-md', '--shadow-lg']) {
      expect(theme).toContain(`${s}:`)
      expect(dark).toContain(`${s}:`)
    }
    expect(theme).toMatch(/--shadow-lg:[^;]*,[^;]*,[^;]*;/)
  })

  test('dark mode is class based and motion is reduced on request', () => {
    expect(css).toContain('@custom-variant dark (&:where(.dark, .dark *));')
    expect(css).toContain('prefers-reduced-motion: reduce')
  })
})
