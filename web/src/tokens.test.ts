// Design-token guard: colors are defined once, in src/index.css, as oklch
// values behind semantic aliases. Anything else (hex, rgb(), a palette step in
// a class name) fails the build. Contrast of the text pairs: contrast.test.ts.
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { compile } from '@tailwindcss/node'
import { block, css, DARK, LIGHT, names, SRC, values } from './test/tokens-css'

const RAW_HEX = /(?<![\w&#])#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})\b/
const COLOR_FN = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix)\(/
// Tailwind color utilities that name a palette step or a default-palette color
// instead of a semantic alias (bg-surface, text-fg-muted, ...).
const PALETTE_CLASS =
  /(?<![\w-])(?:bg|text|border|ring|fill|stroke|from|to|via|outline|divide|accent|shadow|decoration|caret|placeholder)-(?:(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|brand|ink|sand|lilac)-\d{2,3}|white|black)(?![\w-])/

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
    ['palette step class', '<div className="text-indigo-600" />'],
    ['neutral step class', '<div className="bg-stone-75" />'],
    ['avatar step class', '<div className="bg-sand-100" />'],
    ['status palette class', '<div className="hover:border-red-600" />'],
    ['white', '<div className="bg-white" />'],
  ])('flags %s', (_name, source) => {
    expect(findRawColors(source)).not.toEqual([])
  })

  test.each([
    '<div className="bg-surface text-fg-muted border-border" />',
    '<div className="bg-brand-subtle text-brand hover:bg-brand-hover text-brand-fg" />',
    '<div className="bg-danger-subtle text-danger-fg border-success-fg" />',
    '<div className="bg-avatar-peach text-avatar-peach-fg bg-accent-soft-strong text-todo-fg" />',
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

// The design-spec aliases (docs/ui-redesign/design-spec.md §1.2, UX0-T01).
const SPEC_ALIASES = [
  '--canvas',
  '--surface',
  '--surface-muted',
  '--surface-subtle',
  '--border',
  '--divider',
  '--border-strong',
  '--border-input-strong',
  // The neutral badge fill (UX0-T04).
  '--neutral-subtle',
  // The text-control border, one token (UX0-T04 review: a documented contrast exception).
  '--border-input',
  '--fg',
  '--fg-secondary',
  '--fg-muted',
  '--inverse',
  '--inverse-fg',
  '--accent',
  '--accent-hover',
  '--link',
  '--link-hover',
  '--accent-fg-strong',
  '--accent-subtle',
  '--accent-soft',
  '--accent-soft-strong',
  '--accent-bright',
  '--success',
  '--success-fg',
  '--success-subtle',
  '--success-soft',
  '--warning',
  '--warning-fg',
  '--warning-subtle',
  '--todo-fg',
  '--todo-subtle',
  '--danger',
  '--danger-fg',
  '--danger-subtle',
  '--danger-border',
  '--danger-faint',
  '--warning-banner',
  '--warning-banner-fg',
  '--warning-banner-border',
  // The kit additions (UX0-T05).
  '--danger-banner-fg',
  '--inverse-danger',
  '--inverse-danger-fg',
  '--segmented-track',
  '--accent-muted',
  '--switch-on',
  '--switch-off',
  '--radio-ring',
  '--cyan-fg',
  '--cyan-subtle',
  '--draft',
  '--orange',
  '--count-alert',
  '--teal',
  ...['peach', 'green', 'indigo', 'pink', 'blue', 'sand'].flatMap((t) => [`--avatar-${t}`, `--avatar-${t}-fg`]),
  '--category-cc',
  '--category-tp',
  '--category-exam',
  '--projection-bg',
  '--projection-surface',
  '--projection-fg',
  '--projection-code',
  '--scrim',
]
// Names the pages used before the redesign: they must keep working until
// their screens are restyled (UX1+).
const LEGACY_ALIASES = ['--brand', '--brand-strong', '--brand-hover', '--brand-subtle', '--brand-fg', '--ring', '--danger-hover']

describe('index.css', () => {
  test('drops the default palette', () => {
    expect(css).toContain('--color-*: initial;')
  })

  test('palette and shadows are oklch only', () => {
    expect(css).not.toMatch(RAW_HEX)
    expect(css).not.toMatch(/\b(?:rgba?|hsla?|hwb|lab|lch|color-mix)\(/)
    const palette = [...values(block('@theme'))].filter(([n]) => n.startsWith('--color-') && n !== '--color-*')
    expect(palette.length).toBeGreaterThan(20)
    for (const [name, value] of palette) expect(value, `${name} is oklch`).toMatch(/^oklch\(/)
    // Aliases point at palette steps or are oklch themselves (alpha lines).
    for (const b of [LIGHT, DARK]) {
      for (const [name, value] of values(block(b))) {
        if (name.startsWith('--elevation')) continue
        expect(value, `${name} in ${b}`).toMatch(/^(?:var\(--color-[\w-]+\)|oklch\([^)]*\))$/)
      }
    }
  })

  test('semantic aliases exist in light and dark', () => {
    const light = names(block(LIGHT))
    const dark = names(block(DARK))
    for (const alias of [...SPEC_ALIASES, ...LEGACY_ALIASES]) {
      expect(light, `${alias} in :root`).toContain(alias)
      expect(dark, `${alias} in .dark`).toContain(alias)
    }
    // Every themed alias is overridden for dark mode, and nothing extra.
    expect(light.filter((n) => !dark.includes(n))).toEqual([])
    expect(dark.filter((n) => !light.includes(n))).toEqual([])
  })

  test('every alias is exposed as a color utility', () => {
    const exposed = block('@theme inline')
    for (const alias of names(block(LIGHT)).filter((n) => !n.startsWith('--elevation'))) {
      expect(exposed, alias).toContain(`--color-${alias.slice(2)}: var(${alias});`)
    }
  })

  // design-spec §1.5: flat surfaces, borders instead of layered shadows.
  test('elevation tokens are flat and have a dark override', () => {
    const light = values(block(LIGHT))
    const dark = values(block(DARK))
    for (const s of ['xs', 'sm', 'md', 'lg', 'fab', 'glow']) {
      for (const [theme, b] of [['light', light], ['dark', dark]] as const) {
        const value = b.get(`--elevation-${s}`)
        expect(value, `--elevation-${s} (${theme})`).toBeDefined()
        expect(value, `--elevation-${s} has no inset highlight`).not.toContain('inset')
        // One shadow layer each (commas inside oklch() don't count); glow is a 1px line plus a soft ring.
        const layers = value!.replace(/\([^)]*\)/g, '').split(',').length
        expect(layers, `--elevation-${s} layers`).toBe(s === 'glow' ? 2 : 1)
      }
    }
    // Cards are flat: shadow-sm draws nothing.
    expect(light.get('--elevation-sm')).toBe('0 0 0 0 oklch(0 0 0 / 0)')
  })

  // Behaviour, not text: compile the stylesheet with Tailwind. A shadow utility
  // that copied the light value would make the dark overrides dead.
  test('shadow utilities reference the elevation variables, so dark values apply', async () => {
    const compiler = await compile(css, { base: SRC, onDependency: () => {} })
    const out = compiler.build(['shadow-xs', 'shadow-sm', 'shadow-md', 'shadow-lg', 'shadow-fab', 'shadow-glow', 'bg-surface'])
    for (const s of ['xs', 'sm', 'md', 'lg', 'fab', 'glow']) {
      const rule = new RegExp(`\\.shadow-${s} \\{([^}]*)\\}`).exec(out)?.[1] ?? ''
      expect(rule, `.shadow-${s}`).toContain(`--tw-shadow: var(--elevation-${s});`)
      expect(rule, `.shadow-${s} must not inline a color`).not.toContain('oklch(')
    }
    const darkBlock = /\.dark \{([^}]*)\}/.exec(out)?.[1] ?? ''
    expect(darkBlock).toContain('--elevation-md: 0 16px 40px 0 oklch(0 0 0 / 0.45)')
    // The semantic colors are references too, so .dark re-points them.
    expect(/\.bg-surface \{([^}]*)\}/.exec(out)?.[1]).toContain('var(--surface)')
  })

  // The /dev/kit gallery forces either theme on a subtree.
  test('a .light element gets the light tokens', async () => {
    const compiler = await compile(css, { base: SRC, onDependency: () => {} })
    const out = compiler.build(['bg-canvas'])
    expect(out).toMatch(/:root, \.light \{[^}]*--canvas: var\(--color-stone-75\);/)
  })

  test('type scale utilities set size, line height, tracking and weight', async () => {
    const compiler = await compile(css, { base: SRC, onDependency: () => {} })
    // The initials steps size the avatar letters (UX0-T04).
    const steps = ['display', 'title-1', 'title-1-m', 'title-2', 'title-dialog', 'title-3', 'heading-lg', 'heading', 'body', 'body-sm', 'caption', 'micro', 'overline', 'overline-date', 'initials-xs', 'initials-sm', 'initials', 'initials-xl']
    const out = compiler.build(steps.map((s) => `text-${s}`))
    for (const s of steps) {
      const rule = new RegExp(`\\.text-${s} \\{([^}]*)\\}`).exec(out)?.[1] ?? ''
      expect(rule, `.text-${s}`).toContain(`font-size: var(--text-${s});`)
      expect(rule, `.text-${s} line height`).toContain(`--text-${s}--line-height`)
    }
    const title = /\.text-title-1 \{([^}]*)\}/.exec(out)?.[1] ?? ''
    expect(title).toContain('--text-title-1--letter-spacing')
    expect(title).toContain('--text-title-1--font-weight')
    expect(out).toContain('--text-title-1: 1.75rem;')
    expect(out).toContain('--text-display: 2rem;')
    expect(out).toContain('--text-initials-sm: 0.5625rem;')
  })

  // The dashed "create" boxes draw a 1.5px line (UX0-T04): a width token, not an arbitrary value.
  test('the create-box line width is a token', async () => {
    expect(values(block('@theme')).get('--border-width-create')).toBe('1.5px')
    const compiler = await compile(css, { base: SRC, onDependency: () => {} })
    const out = compiler.build(['border-create'])
    expect(/\.border-create \{([^}]*)\}/.exec(out)?.[1]).toContain('border-width: var(--border-width-create);')
  })

  test('radii follow the design spec', () => {
    const theme = values(block('@theme'))
    const px = (n: string) => Number(theme.get(n)!.replace('rem', '')) * 16
    expect({
      '4xs': px('--radius-4xs'),
      '3xs': px('--radius-3xs'),
      '2xs': px('--radius-2xs'),
      code: px('--radius-code'),
      'tile-sm': px('--radius-tile-sm'),
      dialog: px('--radius-dialog'),
      xs: px('--radius-xs'),
      sm: px('--radius-sm'),
      'control-sm': px('--radius-control-sm'),
      md: px('--radius-md'),
      control: px('--radius-control'),
      lg: px('--radius-lg'),
      'control-lg': px('--radius-control-lg'),
      xl: px('--radius-xl'),
      '2xl': px('--radius-2xl'),
      '3xl': px('--radius-3xl'),
      sheet: px('--radius-sheet'),
    }).toEqual({ '4xs': 2, '3xs': 3, '2xs': 4, code: 5, 'tile-sm': 7, dialog: 22, xs: 6, sm: 8, 'control-sm': 9, md: 10, control: 11, lg: 12, 'control-lg': 13, xl: 14, '2xl': 16, '3xl': 18, sheet: 24 })
    expect(theme.get('--radius-pill')).toBe('999px')
  })

  test('the stylesheet ignores test fixtures as class sources', async () => {
    const compiler = await compile(css, { base: SRC, onDependency: () => {} })
    const sources = compiler.sources as { pattern: string; negated: boolean }[]
    expect(sources.some((s) => s.negated && s.pattern.includes('.test.'))).toBe(true)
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

  // visual-design/visually-stable-font-fallbacks (M8-T08; fonts of UX decision 2).
  test('each web font is followed by its metric-matched fallback', () => {
    // font-size-adjust would rescale Arabic too and undo its fallback's match.
    expect(css).not.toMatch(/font-size-adjust:/)
    expect(css).not.toMatch(/"Poppins|poppins-latin/)
    expect(css).toContain('--font-sans: "Inter", "Inter Fallback", "Kourassa Arabic", "Kourassa Arabic Fallback",')
    expect(css).toContain('--font-display: "Space Grotesk", "Space Grotesk Fallback", "Kourassa Arabic", "Kourassa Arabic Fallback",')
    expect(css).toContain('--font-mono: "JetBrains Mono", "JetBrains Mono Fallback", ui-monospace,')
    const faces = [...css.matchAll(/@font-face \{([^}]*)\}/g)].map((m) => m[1]!)
    for (const family of ['Inter Fallback', 'Space Grotesk Fallback', 'JetBrains Mono Fallback', 'Kourassa Arabic Fallback']) {
      const own = faces.filter((f) => f.includes(`font-family: "${family}"`))
      expect(own, family).toHaveLength(2)
      for (const face of own) {
        for (const d of ['src: local(', 'size-adjust:', 'ascent-override:', 'descent-override:', 'line-gap-override:', 'unicode-range:']) {
          expect(face, `${family} ${d}`).toContain(d)
        }
      }
    }
    // The web fonts: Inter 400-700 and Space Grotesk 500-700 (variable), JetBrains Mono 500 and 700.
    const web = faces.filter((f) => /src: url\(/.test(f))
    const weights = web.map((f) => `${/font-family: "([^"]+)"/.exec(f)![1]} ${/font-weight: ([\d ]+);/.exec(f)![1]}`)
    expect(weights).toEqual(['Inter 400 700', 'Space Grotesk 500 700', 'JetBrains Mono 500', 'JetBrains Mono 700'])
    for (const f of web) {
      expect(f).toContain('font-display: swap;')
      expect(f).toContain('unicode-range: U+0000-00FF')
    }
  })

  test('each self-hosted font file ships with its licence', () => {
    const dir = join(SRC, 'fonts')
    const files = readdirSync(dir)
    for (const [prefix, licence] of [
      ['inter-', 'OFL-Inter.txt'],
      ['space-grotesk-', 'OFL-SpaceGrotesk.txt'],
      ['jetbrains-mono-', 'OFL-JetBrainsMono.txt'],
      ['cairo-', 'OFL-Cairo.txt'],
    ] as const) {
      expect(files.some((f) => f.startsWith(prefix) && f.endsWith('.woff2')), prefix).toBe(true)
      expect(readFileSync(join(dir, licence), 'utf8')).toContain('SIL Open Font License, Version 1.1')
    }
    expect(files.filter((f) => /poppins/i.test(f))).toEqual([])
  })

  // Same limits as scripts/check-bundle.mjs (which checks the built assets).
  test('the Latin font files are within budget', () => {
    const dir = join(SRC, 'fonts')
    const latin = readdirSync(dir).filter((f) => f.endsWith('.woff2') && !f.startsWith('cairo-'))
    expect(latin.sort()).toEqual(['inter-latin-wght.woff2', 'jetbrains-mono-latin-500.woff2', 'jetbrains-mono-latin-700.woff2', 'space-grotesk-latin-wght.woff2'])
    const sizes = latin.map((f) => readFileSync(join(dir, f)).length)
    for (const [i, size] of sizes.entries()) expect(size, latin[i]).toBeLessThanOrEqual(56 * 1024)
    expect(sizes.reduce((a, b) => a + b, 0)).toBeLessThanOrEqual(128 * 1024)
  })
})
