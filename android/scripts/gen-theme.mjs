#!/usr/bin/env node
// Generates the app's colour tokens from android/theme/palette.css (smsgate's
// palette and the semantic roles) and android/theme/seeds.json (the primary
// and secondary colours, and the presets offered in Settings).
//
//   node android/scripts/gen-theme.mjs          write Tokens.kt and res/values*/tokens.xml
//   node android/scripts/gen-theme.mjs --check  exit 1 if any of them is stale
//
// The brand (primary) and accent (secondary) scales are built from each seed
// with smsgate's brand curve: the same lightness per step, chroma scaled to
// the seed's. Every colour is gamut-mapped to sRGB with the CSS Color 4
// algorithm (and gets a Display P3 value when it is outside sRGB). Contrast
// of the text roles is checked for every preset, light and dark: the script
// fails rather than ship an unreadable pair.

import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
export const CSS_PATH = resolve(here, '../theme/palette.css')
export const SEEDS_PATH = resolve(here, '../theme/seeds.json')
export const KT_PATH = resolve(here, '../app/src/main/java/online/kourassa/app/ui/theme/Tokens.kt')
export const XML_LIGHT_PATH = resolve(here, '../app/src/main/res/values/tokens.xml')
export const XML_DARK_PATH = resolve(here, '../app/src/main/res/values-night/tokens.xml')

// ---------------------------------------------------------------- colour math

function oklchToOklab([l, c, h]) {
  const r = (h * Math.PI) / 180
  return [l, c * Math.cos(r), c * Math.sin(r)]
}

function oklabToLinearSrgb([L, a, b]) {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3
  return [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ]
}

function linearSrgbToOklab([r, g, b]) {
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ]
}

const gamma = (x) => (x <= 0.0031308 ? 12.92 * x : 1.055 * x ** (1 / 2.4) - 0.055)
const inGamut = (rgb, eps = 1e-6) => rgb.every((v) => v >= -eps && v <= 1 + eps)
const clip = (rgb) => rgb.map((v) => Math.min(1, Math.max(0, v)))
const deltaEOK = (x, y) => Math.hypot(x[0] - y[0], x[1] - y[1], x[2] - y[2])

// Linear sRGB ↔ linear Display P3 (both D65; P3 uses the sRGB transfer curve).
const SRGB_TO_P3 = [
  [0.8224621209, 0.1775378791, 0],
  [0.0331941989, 0.9668058011, 0],
  [0.0170826307, 0.0723974407, 0.9105199286],
]
const P3_TO_SRGB = [
  [1.2249401763, -0.2249401763, 0],
  [-0.0420569547, 1.0420569547, 0],
  [-0.0196375546, -0.0786360456, 1.0982736002],
]
const mul = (m, v) => m.map((row) => row[0] * v[0] + row[1] * v[1] + row[2] * v[2])

/** A target RGB space: from/to linear sRGB (the OKLab matrices' native space). */
export const SPACES = {
  srgb: { fromSrgb: (v) => v, toSrgb: (v) => v },
  p3: { fromSrgb: (v) => mul(SRGB_TO_P3, v), toSrgb: (v) => mul(P3_TO_SRGB, v) },
}

const lchToLinear = (lch, space) => space.fromSrgb(oklabToLinearSrgb(oklchToOklab(lch)))
const linearToOklab = (rgb, space) => linearSrgbToOklab(space.toSrgb(rgb))

/** True when oklch(l c h) lies inside `space` without mapping. */
export function oklchInGamut([l, c, h], space = SPACES.srgb) {
  return l >= 1 || l <= 0 || inGamut(lchToLinear([l, c, h], space))
}

/** CSS Color 4 §13.2 gamut mapping (OKLCH chroma reduction) to linear RGB of `space`, in [0, 1]. */
export function oklchToLinear([l, c, h], space = SPACES.srgb) {
  if (l >= 1) return [1, 1, 1]
  if (l <= 0) return [0, 0, 0]
  const origin = lchToLinear([l, c, h], space)
  if (inGamut(origin)) return clip(origin)
  const JND = 0.02
  const EPS = 0.0001
  let clipped = clip(origin)
  if (deltaEOK(linearToOklab(clipped, space), oklchToOklab([l, c, h])) < JND) return clipped
  let min = 0
  let max = c
  let minInGamut = true
  while (max - min > EPS) {
    const chroma = (min + max) / 2
    const current = lchToLinear([l, chroma, h], space)
    if (minInGamut && inGamut(current)) {
      min = chroma
      continue
    }
    clipped = clip(current)
    const e = deltaEOK(linearToOklab(clipped, space), oklchToOklab([l, chroma, h]))
    if (e < JND) {
      if (JND - e < EPS) return clipped
      minInGamut = false
      min = chroma
    } else {
      max = chroma
    }
  }
  return clipped
}

const to8 = (v) => Math.round(gamma(v) * 255)

/**
 * oklch(L C H [/ A]) → { r, g, b, a } (8-bit sRGB) plus, when the colour is
 * outside sRGB, `p3: [r, g, b]` (8-bit Display P3).
 */
export function oklchToRgba(l, c, h, alpha = 1) {
  const [r, g, b] = oklchToLinear([l, c, h]).map(to8)
  const out = { r, g, b, a: Math.round(alpha * 255) }
  if (!oklchInGamut([l, c, h])) out.p3 = oklchToLinear([l, c, h], SPACES.p3).map(to8)
  return out
}

export function rgbaToHex({ r, g, b, a }) {
  const h2 = (n) => n.toString(16).padStart(2, '0').toUpperCase()
  return a === 255 ? `#${h2(r)}${h2(g)}${h2(b)}` : `#${h2(r)}${h2(g)}${h2(b)}${h2(a)}`
}

// ---------------------------------------------------------------- scales

/** smsgate's brand curve: lightness per step, and chroma relative to the 600 step. */
export const STEPS = [50, 100, 200, 300, 400, 500, 600, 700, 800, 900, 950]
const CURVE_L = [0.97, 0.942, 0.89, 0.81, 0.71, 0.62, 0.55, 0.48, 0.41, 0.35, 0.25]
const CURVE_C = [0.018, 0.037, 0.068, 0.11, 0.163, 0.2, 0.22, 0.205, 0.175, 0.14, 0.1].map((c) => c / 0.22)

/** A seed { hue, chroma } → { 50: rgba, …, 950: rgba }. */
export function scale({ hue, chroma }) {
  if (!(hue >= 0 && hue < 360) || !(chroma > 0 && chroma <= 0.4)) throw new Error(`bad seed ${JSON.stringify({ hue, chroma })}`)
  const out = {}
  STEPS.forEach((s, i) => {
    out[s] = oklchToRgba(CURVE_L[i], chroma * CURVE_C[i], hue)
  })
  return out
}

// ---------------------------------------------------------------- CSS parsing

const num = (s) => (s.trim().endsWith('%') ? parseFloat(s) / 100 : parseFloat(s))

/** oklch(...) → rgba, or var(--color-x) → a reference { ref: 'x' }. */
export function parseValue(value) {
  const v = value.trim()
  const ref = /^var\(\s*--color-([a-z0-9-]+)\s*\)$/.exec(v)
  if (ref) return { ref: ref[1] }
  const m = /^oklch\(\s*([^\s/]+)\s+([^\s/]+)\s+([^\s/)]+)\s*(?:\/\s*([^\s)]+)\s*)?\)$/.exec(v)
  if (!m) throw new Error(`unsupported colour value "${v}"`)
  return oklchToRgba(num(m[1]), parseFloat(m[2]), parseFloat(m[3]), m[4] === undefined ? 1 : num(m[4]))
}

export function blockDeclarations(css, selector) {
  const clean = css.replace(/\/\*[\s\S]*?\*\//g, '')
  const re = new RegExp(`(^|[\\s}])${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*\\{`)
  const start = re.exec(clean)
  if (!start) throw new Error(`block "${selector}" not found in palette.css`)
  let i = start.index + start[0].length
  let depth = 1
  let text = ''
  for (; i < clean.length && depth > 0; i++) {
    const ch = clean[i]
    if (ch === '{') depth++
    else if (ch === '}') depth--
    else if (depth === 1) text += ch
  }
  const out = {}
  for (const stmt of text.split(';')) {
    const m = /^\s*--([a-z0-9-]+)\s*:\s*([\s\S]+?)\s*$/.exec(stmt)
    if (m) out[m[1]] = m[2]
  }
  return out
}

const roleName = (k) => (k.startsWith('color-') ? k.slice(6) : k)

/** { palette: name → rgba, light: role → value, dark: role → value } (values: rgba or { ref }). */
export function readPalette(css) {
  const theme = blockDeclarations(css, '@theme')
  const palette = {}
  for (const [k, v] of Object.entries(theme)) palette[k.replace(/^color-/, '')] = parseValue(v)
  const roles = (decls) => Object.fromEntries(Object.entries(decls).map(([k, v]) => [roleName(k), parseValue(v)]))
  const light = roles(blockDeclarations(css, ':root'))
  const darkOnly = roles(blockDeclarations(css, '.dark'))
  const unknown = Object.keys(darkOnly).filter((k) => !(k in light))
  if (unknown.length) throw new Error(`.dark defines roles the light theme lacks: ${unknown.join(', ')}`)
  return { palette, light, dark: { ...light, ...darkOnly } }
}

/** A role value with brand-/accent- references resolved against the given scales. */
export function resolveRole(v, palette, brand, accent) {
  if (!v.ref) return v
  const s = /^(brand|accent)-(\d+)$/.exec(v.ref)
  if (s) {
    const c = (s[1] === 'brand' ? brand : accent)[s[2]]
    if (!c) throw new Error(`unknown step ${v.ref}`)
    return c
  }
  const c = palette[v.ref]
  if (!c) throw new Error(`unknown colour ${v.ref}`)
  return c
}

// ---------------------------------------------------------------- contrast

const lin = (c) => {
  const x = c / 255
  return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4
}
const luminance = ({ r, g, b }) => 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
/** Composites a translucent colour over an opaque one. */
const over = (fg, bg) => {
  const a = fg.a / 255
  return { r: Math.round(fg.r * a + bg.r * (1 - a)), g: Math.round(fg.g * a + bg.g * (1 - a)), b: Math.round(fg.b * a + bg.b * (1 - a)), a: 255 }
}
export function contrast(fg, bg) {
  const [x, y] = [luminance(over(fg, bg)), luminance(bg)]
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

/** Text role on background role, and the minimum ratio (WCAG AA). */
export const PAIRS = [
  ['fg', 'canvas', 4.5],
  ['fg', 'surface', 4.5],
  ['fg-muted', 'surface', 4.5],
  ['fg-muted', 'canvas', 4.5],
  ['fg-on-brand', 'primary', 4.5],
  ['fg-on-accent', 'accent', 3],
  ['fg-on-danger', 'danger', 4.5],
  ['primary-fg', 'primary-subtle', 4.5],
  ['primary-fg', 'surface', 4.5],
  ['accent-fg', 'accent-subtle', 4.5],
  ['success-fg', 'success-subtle', 4.5],
  ['warning-fg', 'warning-subtle', 4.5],
  ['danger-fg', 'danger-subtle', 4.5],
  ['danger-fg', 'surface', 4.5],
  ['focus-ring', 'surface', 3],
]

export function checkContrast(roles, label) {
  const bad = []
  for (const [f, b, min] of PAIRS) {
    const r = contrast(roles[f], roles[b])
    if (r < min) bad.push(`${label}: ${f} on ${b} is ${r.toFixed(2)}:1, needs ${min}:1`)
  }
  return bad
}

// ---------------------------------------------------------------- Kotlin output

const pascal = (s) => s.split('-').map((p) => p[0].toUpperCase() + p.slice(1)).join('')
const camel = (s) => {
  const p = pascal(s)
  return p[0].toLowerCase() + p.slice(1)
}
const f4 = (n) => `${(n / 255).toFixed(4)}f`
const kColor = ({ r, g, b, a, p3 }) =>
  p3
    ? `Color(${p3.map(f4).join(', ')}, ${f4(a)}, ColorSpaces.DisplayP3)`
    : `Color(0x${[a, r, g, b].map((n) => n.toString(16).padStart(2, '0').toUpperCase()).join('')})`
const kComment = (c) => (c.p3 ? `${rgbaToHex(c)} in sRGB; P3 ${rgbaToHex({ r: c.p3[0], g: c.p3[1], b: c.p3[2], a: c.a })}` : rgbaToHex(c))
const kNum = (n) => (Number.isInteger(n) ? `${n}.0` : `${n}`)

/** A role value as Kotlin: a palette constant, a scale step, or a literal. */
function kRole(v) {
  if (!v.ref) return kColor(v)
  const s = /^(brand|accent)-(\d+)$/.exec(v.ref)
  if (s) return `${s[1]}.s${s[2]}`
  return `Palette.${pascal(v.ref)}`
}

function kScale(sc) {
  return `Scale(${STEPS.map((s) => `\n        s${s} = ${kColor(sc[s])},`).join('')}\n    )`
}

export function renderKotlin(p, seeds) {
  const roleNames = Object.keys(p.light)
  const L = []
  L.push('// GENERATED by android/scripts/gen-theme.mjs from android/theme/palette.css and seeds.json. Do not edit.')
  L.push('// Regenerate with: node android/scripts/gen-theme.mjs')
  L.push('package online.kourassa.app.ui.theme')
  L.push('')
  L.push('import androidx.compose.runtime.Immutable')
  L.push('import androidx.compose.ui.graphics.Color')
  L.push('import androidx.compose.ui.graphics.colorspace.ColorSpaces')
  L.push('')
  L.push("/** Fixed palettes (smsgate's ink, success, warning, danger). UI code uses [SemanticColors] where a role exists. */")
  L.push('object Palette {')
  for (const [name, c] of Object.entries(p.palette)) L.push(`    val ${pascal(name)} = ${kColor(c)} // ${kComment(c)}`)
  L.push('}')
  L.push('')
  L.push('/** One colour scale, 50 (lightest) to 950 (darkest). */')
  L.push('@Immutable')
  L.push('data class Scale(')
  for (const s of STEPS) L.push(`    val s${s}: Color,`)
  L.push(')')
  L.push('')
  L.push('/** A theme seed: OKLCH hue in degrees and chroma at the 600 step. */')
  L.push('@Immutable')
  L.push('data class Seed(val hue: Double, val chroma: Double)')
  L.push('')
  L.push('/** A primary and secondary pair with their scales, built at build time. */')
  L.push('@Immutable')
  L.push('data class ThemePreset(val id: String, val primary: Seed, val secondary: Seed, val brand: Scale, val accent: Scale)')
  L.push('')
  L.push('/** The pairs offered in Settings; the first is the default (seeds.json). */')
  L.push('val ThemePresets: List<ThemePreset> = listOf(')
  for (const pr of seeds.presets) {
    L.push('    ThemePreset(')
    L.push(`        id = "${pr.id}",`)
    L.push(`        primary = Seed(${kNum(pr.primary.hue)}, ${kNum(pr.primary.chroma)}),`)
    L.push(`        secondary = Seed(${kNum(pr.secondary.hue)}, ${kNum(pr.secondary.chroma)}),`)
    L.push(`        brand = ${kScale(scale(pr.primary)).replace(/\n/g, '\n    ')},`)
    L.push(`        accent = ${kScale(scale(pr.secondary)).replace(/\n/g, '\n    ')},`)
    L.push('    ),')
  }
  L.push(')')
  L.push('')
  L.push('/** The app\'s colours: seeds.json primary and secondary. */')
  L.push('val DefaultPreset: ThemePreset = ThemePreset(')
  L.push('    id = "default",')
  L.push(`    primary = Seed(${kNum(seeds.primary.hue)}, ${kNum(seeds.primary.chroma)}),`)
  L.push(`    secondary = Seed(${kNum(seeds.secondary.hue)}, ${kNum(seeds.secondary.chroma)}),`)
  L.push(`    brand = ${kScale(scale(seeds.primary))},`)
  L.push(`    accent = ${kScale(scale(seeds.secondary))},`)
  L.push(')')
  L.push('')
  L.push('/** Semantic colour roles (palette.css :root and .dark). */')
  L.push('@Immutable')
  L.push('data class SemanticColors(')
  for (const n of roleNames) L.push(`    val ${camel(n)}: Color,`)
  L.push(')')
  for (const [fn, set] of [
    ['lightRoles', p.light],
    ['darkRoles', p.dark],
  ]) {
    L.push('')
    L.push(`fun ${fn}(brand: Scale, accent: Scale): SemanticColors = SemanticColors(`)
    for (const n of roleNames) L.push(`    ${camel(n)} = ${kRole(set[n])},`)
    L.push(')')
  }
  return L.join('\n') + '\n'
}

const xHex = ({ r, g, b, a }) => `#${[a, r, g, b].map((n) => n.toString(16).padStart(2, '0').toUpperCase()).join('')}`

/** Colour resources for XML (window background, launcher icon, splash). */
export function renderXml(roles, brand) {
  const entries = [
    ['token_canvas', roles.canvas],
    ['token_surface', roles.surface],
    ['token_brand_400', brand[400]],
    ['token_brand_600', brand[600]],
    ['token_brand_800', brand[800]],
    ['token_white', { r: 255, g: 255, b: 255, a: 255 }],
  ]
  return [
    '<?xml version="1.0" encoding="utf-8"?>',
    '<!-- GENERATED by android/scripts/gen-theme.mjs. Do not edit. -->',
    '<resources>',
    ...entries.map(([n, c]) => `    <color name="${n}">${xHex(c)}</color>`),
    '</resources>',
    '',
  ].join('\n')
}

/** All generated files: path → content. Throws on a failed contrast check. */
export function generate(css = readFileSync(CSS_PATH, 'utf8'), seeds = JSON.parse(readFileSync(SEEDS_PATH, 'utf8'))) {
  const p = readPalette(css)
  if (!seeds.presets?.length) throw new Error('seeds.json needs at least one preset')
  const bad = []
  for (const pr of [{ id: 'default', primary: seeds.primary, secondary: seeds.secondary }, ...seeds.presets]) {
    const brand = scale(pr.primary)
    const accent = scale(pr.secondary)
    for (const [mode, set] of [
      ['light', p.light],
      ['dark', p.dark],
    ]) {
      const roles = Object.fromEntries(Object.entries(set).map(([k, v]) => [k, resolveRole(v, p.palette, brand, accent)]))
      bad.push(...checkContrast(roles, `${pr.id} ${mode}`))
    }
  }
  if (bad.length) throw new Error(`contrast too low:\n${bad.join('\n')}`)
  const brand = scale(seeds.primary)
  const res = (set) => Object.fromEntries(Object.entries(set).map(([k, v]) => [k, resolveRole(v, p.palette, brand, scale(seeds.secondary))]))
  return {
    [KT_PATH]: renderKotlin(p, seeds),
    [XML_LIGHT_PATH]: renderXml(res(p.light), brand),
    [XML_DARK_PATH]: renderXml(res(p.dark), brand),
  }
}

// ---------------------------------------------------------------- CLI

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  const files = generate()
  if (process.argv.includes('--check')) {
    const stale = Object.entries(files).filter(([path, content]) => {
      try {
        return readFileSync(path, 'utf8') !== content
      } catch {
        return true
      }
    })
    if (stale.length) {
      for (const [path] of stale) console.error(`stale: ${path}`)
      console.error('Theme tokens are out of date. Run `node android/scripts/gen-theme.mjs` and commit the result.')
      process.exit(1)
    }
    console.log('Theme tokens are up to date.')
  } else {
    for (const [path, content] of Object.entries(files)) {
      mkdirSync(dirname(path), { recursive: true })
      writeFileSync(path, content)
      console.log(`wrote ${path}`)
    }
  }
}
