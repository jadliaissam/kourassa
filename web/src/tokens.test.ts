// Design-token guard: colors are defined once, in src/index.css, as oklch
// values behind semantic aliases. Anything else (hex, rgb(), a palette step in
// a class name) fails the build.
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'
import { compile } from '@tailwindcss/node'
import { contrast } from './test/contrast'

// vitest runs from web/
const SRC = join(process.cwd(), 'src')

const RAW_HEX = /(?<![\w&#])#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})\b/
const COLOR_FN = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix)\(/
// Tailwind color utilities that name a palette step or a default-palette color
// instead of a semantic alias (bg-surface, text-fg-muted, ...).
const PALETTE_CLASS =
  /(?<![\w-])(?:bg|text|border|ring|fill|stroke|from|to|via|outline|divide|accent|shadow|decoration|caret|placeholder)-(?:(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|brand|ink)-\d{2,3}|white|black)(?![\w-])/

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
    .filter((f) => /\.(ts|tsx|css)$/.test(f) && !/\.test\.tsx?$/.test(f) && !f.includes('/src/test/') && !f.endsWith('index.css'))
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
    for (const alias of names(block(':root')).filter((n) => !n.startsWith('--elevation'))) {
      expect(exposed, alias).toContain(`--color-${alias.slice(2)}: var(${alias});`)
    }
  })

  test('elevation tokens are layered and have a dark override', () => {
    const light = block(':root')
    const dark = block('.dark')
    for (const s of ['xs', 'sm', 'md', 'lg']) {
      expect(light).toContain(`--elevation-${s}:`)
      expect(dark).toContain(`--elevation-${s}:`)
    }
    expect(light).toMatch(/--elevation-lg:[^;]*,[^;]*,[^;]*;/)
  })

  // Behaviour, not text: compile the stylesheet with Tailwind. A shadow utility
  // that copied the light value would make the dark overrides dead.
  test('shadow utilities reference the elevation variables, so dark values apply', async () => {
    const compiler = await compile(css, { base: SRC, onDependency: () => {} })
    const out = compiler.build(['shadow-xs', 'shadow-sm', 'shadow-md', 'shadow-lg', 'shadow-glow', 'bg-surface'])
    for (const s of ['xs', 'sm', 'md', 'lg', 'glow']) {
      const rule = new RegExp(`\\.shadow-${s} \\{([^}]*)\\}`).exec(out)?.[1] ?? ''
      expect(rule, `.shadow-${s}`).toContain(`--tw-shadow: var(--elevation-${s});`)
      expect(rule, `.shadow-${s} must not inline a color`).not.toContain('oklch(')
    }
    const darkBlock = /\.dark \{([^}]*)\}/.exec(out)?.[1] ?? ''
    expect(darkBlock).toContain('--elevation-md: inset 0 1px 0 0 oklch(1 0 0 / 0.05)')
    // The semantic colors are references too, so .dark re-points them.
    expect(/\.bg-surface \{([^}]*)\}/.exec(out)?.[1]).toContain('var(--surface)')
  })

  test('the stylesheet ignores test fixtures as class sources', async () => {
    const compiler = await compile(css, { base: SRC, onDependency: () => {} })
    const sources = compiler.sources as { pattern: string; negated: boolean }[]
    expect(sources.some((s) => s.negated && s.pattern.includes('.test.'))).toBe(true)
  })

  describe('contrast (WCAG AA: 4.5:1 for text)', () => {
    const palette = new Map<string, string>()
    for (const [, name, value] of block('@theme').matchAll(/^\s*(--color-[\w-]+):\s*(.+);/gm)) {
      if (name !== '--color-*') palette.set(name!, value!)
    }
    const aliasValues = (selector: string) => new Map([...block(selector).matchAll(/^\s*(--[\w-]+):\s*(.+);/gm)].map((m) => [m[1]!, m[2]!]))
    const resolve = (theme: 'light' | 'dark', name: string): string => {
      const light = aliasValues(':root')
      const dark = aliasValues('.dark')
      let value = (theme === 'dark' ? dark.get(name) : undefined) ?? light.get(name) ?? palette.get(name)
      while (value && value.startsWith('var(')) {
        const ref = /^var\((--[\w-]+)\)$/.exec(value)![1]!
        value = (theme === 'dark' ? dark.get(ref) : undefined) ?? light.get(ref) ?? palette.get(ref)
      }
      if (!value) throw new Error(`cannot resolve ${name} in ${theme}`)
      return value
    }

    // [foreground, background]: pairs the components actually render.
    const PAIRS: [string, string][] = [
      ['--fg', '--canvas'],
      ['--fg', '--surface'],
      ['--fg', '--surface-muted'],
      ['--fg-muted', '--canvas'],
      ['--fg-muted', '--surface'],
      ['--fg-muted', '--surface-muted'],
      ['--accent', '--canvas'],
      ['--accent', '--surface'],
      ['--accent', '--surface-muted'],
      ['--accent', '--brand-subtle'],
      ['--brand-fg', '--brand'],
      ['--brand-fg', '--brand-strong'],
      ['--brand-fg', '--brand-hover'],
      ['--brand-fg', '--danger'],
      ['--brand-fg', '--danger-hover'],
      ['--danger-fg', '--surface'],
      ['--danger-fg', '--danger-subtle'],
      ['--success-fg', '--surface'],
      ['--success-fg', '--success-subtle'],
      ['--warning-fg', '--surface'],
      ['--warning-fg', '--warning-subtle'],
    ]

    test.each(['light', 'dark'] as const)('%s theme text pairs meet 4.5:1', (theme) => {
      const failures = PAIRS.flatMap(([fg, bg]) => {
        const ratio = contrast(resolve(theme, fg), resolve(theme, bg))
        return ratio >= 4.5 ? [] : [`${fg} on ${bg}: ${ratio.toFixed(2)}:1`]
      })
      expect(failures).toEqual([])
    })

    // The focus ring (menu and notification items, M8-T07): 3:1 against what it sits on (WCAG 1.4.11).
    test.each(['light', 'dark'] as const)('%s theme focus ring meets 3:1', (theme) => {
      const failures = ['--surface', '--surface-muted', '--canvas'].flatMap((bg) => {
        const ratio = contrast(resolve(theme, '--ring'), resolve(theme, bg))
        return ratio >= 3 ? [] : [`--ring on ${bg}: ${ratio.toFixed(2)}:1`]
      })
      expect(failures).toEqual([])
    })

    test('the contrast helper matches known WCAG values', () => {
      expect(contrast('oklch(1 0 0)', 'oklch(0 0 0)')).toBeCloseTo(21, 0)
      expect(contrast('oklch(0.5 0 0)', 'oklch(0.5 0 0)')).toBeCloseTo(1, 5)
      // #767676 on white is the classic 4.54:1 AA boundary.
      expect(contrast('oklch(0.5681 0 0)', 'oklch(1 0 0)')).toBeGreaterThan(4.4)
      expect(contrast('oklch(0.5681 0 0)', 'oklch(1 0 0)')).toBeLessThan(4.7)
    })
  })

  // ui-behaviors/prevent-page-scroll-under-modal-dialog (Modal and Drawer, M8-T07).
  test('a modal dialog and its backdrop contain overscroll', () => {
    expect(css).toMatch(/dialog:modal \{\s*overscroll-behavior: contain;/)
    expect(css).toMatch(/dialog::backdrop \{[^}]*overflow: hidden;[^}]*overscroll-behavior: contain;/)
  })

  test('dark mode is class based', () => {
    expect(css).toContain('@custom-variant dark (&:where(.dark, .dark *));')
  })

  // ui-behaviors/motion (M8-T08): reduced motion is handled per use, by the
  // motion-reduce: pairs that motion.test.ts checks, never by a global reset.
  test('no global reduced-motion reset', () => {
    expect(css).not.toMatch(/prefers-reduced-motion/)
    expect(css).not.toMatch(/animation-duration:\s*0\.01ms/)
  })

  // visual-design/visually-stable-font-fallbacks (M8-T08).
  test('each web font is followed by its metric-matched fallback', () => {
    // font-size-adjust would rescale Arabic too and undo its fallback's match.
    expect(css).not.toMatch(/font-size-adjust:/)
    expect(css).toContain('--font-sans: "Poppins", "Poppins Fallback", "Kourassa Arabic", "Kourassa Arabic Fallback",')
    for (const family of ['Poppins Fallback', 'Kourassa Arabic Fallback']) {
      const faces = [...css.matchAll(/@font-face \{([^}]*)\}/g)].map((m) => m[1]!).filter((f) => f.includes(`font-family: "${family}"`))
      expect(faces, family).toHaveLength(2)
      for (const face of faces) {
        for (const d of ['src: local(', 'size-adjust:', 'ascent-override:', 'descent-override:', 'line-gap-override:', 'unicode-range:']) {
          expect(face, `${family} ${d}`).toContain(d)
        }
      }
    }
  })
})
