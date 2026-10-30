// Logical-CSS scanner (Roadmap 2.7). Arabic mirrors the layout, so spacing,
// alignment, position and borders must use start/end utilities (ms-, me-, ps-,
// pe-, text-start, border-s, rounded-s, start-, end-), never left/right.
// Shared by `npm run lint` (scripts/check-logical-css.mjs) and
// src/logical-css.test.ts, so a physical utility fails both.
//
// Opt-out for a line that really is physical (a media-player scrubber, say):
// put `logical-css-ok: <reason>` in a comment on that line or on the line
// above. The reason is required.
//
// Not covered: translate-x-* / `transform: translateX()` do not flip in RTL
// (Tailwind has no logical variant); review them by hand or pair them with
// `rtl:` variants.
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'

const SIDE = '(?:left|right)'

/** Physical Tailwind utilities in class strings (any variant prefix, `-` negation allowed). */
const UTILITY = new RegExp(
  '(?<![\\w-])-?(?:' +
    // always followed by a value: ml-2, left-0
    '(?:m[lr]|p[lr]|left|right|scroll-m[lr]|scroll-p[lr])-' +
    '|' +
    // also valid bare: border-l, rounded-tl, text-left, float-right, origin-top-left, bg-left-top
    `(?:text-${SIDE}|float-${SIDE}|clear-${SIDE}|border-[lr]|rounded-[lr]|rounded-t[lr]|rounded-b[lr]|` +
    `origin-(?:(?:top|bottom)-)?${SIDE}|(?:bg|object)-${SIDE}(?:-(?:top|bottom))?|(?:bg|object)-(?:top|bottom)-${SIDE})` +
    '(?:-|(?![\\w-]))' +
    ')',
)

/** Tailwind arbitrary properties: [margin-left:4px], [text-align:left]. */
const ARBITRARY = new RegExp(
  `\\[(?:(?:margin|padding|border|scroll-margin|scroll-padding)-${SIDE}|${SIDE})\\s*:` +
    `|\\[(?:float|clear|text-align|background-position|object-position|transform-origin)\\s*:[^\\]]*(?<![a-z])${SIDE}(?![a-z])`,
)

/** Physical properties in .css files. */
const CSS_PROPERTY = new RegExp(
  `(?:margin|padding|border|scroll-margin|scroll-padding)-${SIDE}\\b` +
    `|border-(?:top|bottom)-${SIDE}-radius` +
    `|(?<![\\w-])${SIDE}\\s*:` +
    `|(?:float|clear|text-align)\\s*:\\s*${SIDE}\\b` +
    `|(?:background-position|object-position|transform-origin|perspective-origin)\\s*:[^;}]*\\b${SIDE}\\b`,
)

/** Four-value shorthands: `margin: 0 0 0 1px` is asymmetric when the right and left values differ. */
const SHORTHAND =
  /(?:margin|padding|inset|scroll-margin|scroll-padding|border-width)\s*:\s*([^\s;}!]+)\s+([^\s;}!]+)\s+([^\s;}!]+)\s+([^\s;}!]+)\s*(?:;|}|!|$)/

/** Physical properties in inline style objects. */
const STYLE_PROPERTY = new RegExp(
  `\\b(?:margin|padding|border|scrollMargin|scrollPadding)(?:Left|Right)\\b` +
    `|\\bborder(?:Top|Bottom)(?:Left|Right)Radius\\b` +
    `|['"](?:margin|padding|border|scroll-margin|scroll-padding)-${SIDE}['"]\\s*:` +
    `|\\b(?:textAlign|float|clear|backgroundPosition|objectPosition|transformOrigin)\\s*:\\s*['"][^'"]*\\b${SIDE}\\b` +
    `|\\bstyle=\\{\\{[^}]*\\b${SIDE}\\s*:`,
)

const OPT_OUT = /logical-css-ok:\s*\S/

/** @param {string} file @returns {'ts' | 'css' | null} */
export function kindOf(file) {
  if (/\.test\.[jt]sx?$/.test(file)) return null
  if (/\.[jt]sx?$/.test(file)) return 'ts'
  if (/\.css$/.test(file)) return 'css'
  return null
}

/**
 * Source with comments blanked out (line numbers and strings kept), so prose
 * such as "left to right" is not flagged. String-aware: a `/*` inside a quoted
 * string does not start a comment.
 * @param {string} source @param {'ts' | 'css'} kind
 */
export function stripComments(source, kind) {
  const blank = (s) => s.replace(/[^\n]/g, ' ')
  const quotes = kind === 'ts' ? '\'"`' : '\'"'
  let out = ''
  let i = 0
  while (i < source.length) {
    const c = source[i]
    const next = source[i + 1]
    if (quotes.includes(c)) {
      let j = i + 1
      while (j < source.length && source[j] !== c) {
        if (source[j] === '\\') j++
        else if (source[j] === '\n' && c !== '`') break // unterminated: stop at the line end
        j++
      }
      out += source.slice(i, j + 1)
      i = j + 1
    } else if (c === '/' && next === '*') {
      const end = source.indexOf('*/', i + 2)
      const stop = end === -1 ? source.length : end + 2
      out += blank(source.slice(i, stop))
      i = stop
    } else if (kind === 'ts' && c === '/' && next === '/') {
      const end = source.indexOf('\n', i)
      const stop = end === -1 ? source.length : end
      out += blank(source.slice(i, stop))
      i = stop
    } else {
      out += c
      i++
    }
  }
  return out
}

/**
 * Offending lines of `source`, as `line: text`; empty when the file is logical-only.
 * @param {string} source @param {'ts' | 'css'} kind @returns {string[]}
 */
export function findPhysical(source, kind) {
  const original = source.split('\n')
  const optedOut = (i) => OPT_OUT.test(original[i]) || (i > 0 && OPT_OUT.test(original[i - 1]))
  const test = (line) => {
    if (kind === 'css') {
      const m = SHORTHAND.exec(line)
      return CSS_PROPERTY.test(line) || (m !== null && m[2] !== m[4]) || (/@apply\b/.test(line) && UTILITY.test(line))
    }
    return UTILITY.test(line) || ARBITRARY.test(line) || STYLE_PROPERTY.test(line)
  }
  return stripComments(source, kind)
    .split('\n')
    .flatMap((line, i) => (test(line) && !optedOut(i) ? [`${i + 1}: ${original[i].trim()}`] : []))
}

function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)],
  )
}

/** Every offending line under `root` (non-test ts, tsx, css), as `path:line: text`. */
export function scanTree(root) {
  return walk(root).flatMap((f) => {
    const kind = kindOf(f)
    if (!kind) return []
    return findPhysical(readFileSync(f, 'utf8'), kind).map((hit) => `${relative(root, f)}:${hit}`)
  })
}
