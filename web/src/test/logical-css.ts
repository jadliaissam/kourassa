// Logical-CSS scanner behind src/logical-css.test.ts (Roadmap 2.7). Arabic
// mirrors the layout, so spacing, alignment, position and borders must use
// start/end utilities (ms-, me-, ps-, pe-, text-start, border-s, rounded-s,
// start-, end-), never left/right.

/** Physical Tailwind utilities in class strings (any variant prefix, `-` negation allowed). */
const UTILITY =
  /(?<![\w-])-?(?:m[lr]|p[lr]|left|right|text-left|text-right|float-left|float-right|clear-left|clear-right|border-[lr]|rounded-[lr]|rounded-t[lr]|rounded-b[lr]|scroll-m[lr]|scroll-p[lr]|(?:origin|bg|object)-(?:left|right)|(?:top|bottom)-(?:left|right))(?:-|(?![\w-]))/

/** Physical properties in .css files. */
const CSS_PROPERTY =
  /(?:margin|padding|border|scroll-margin|scroll-padding)-(?:left|right)\b|border-(?:top|bottom)-(?:left|right)-radius|(?<![\w-])(?:left|right)\s*:|(?:float|clear|text-align)\s*:\s*(?:left|right)\b/

/** Physical properties in inline style objects (camelCase). */
const STYLE_PROPERTY =
  /\b(?:margin|padding|border|scrollMargin|scrollPadding)(?:Left|Right)\b|\bborder(?:Top|Bottom)(?:Left|Right)Radius\b/

export type SourceKind = 'ts' | 'css'

export function kindOf(file: string): SourceKind | null {
  if (/\.test\.[jt]sx?$/.test(file)) return null
  if (/\.[jt]sx?$/.test(file)) return 'ts'
  if (/\.css$/.test(file)) return 'css'
  return null
}

/** Source with comments blanked out (line numbers preserved), so prose such as "left to right" is not flagged. */
function withoutComments(source: string, kind: SourceKind): string {
  const blank = (m: string) => m.replace(/[^\n]/g, ' ')
  let out = source.replace(/\/\*[\s\S]*?\*\//g, blank)
  if (kind === 'ts') out = out.replace(/(^|[^:])\/\/.*$/gm, (m, pre: string) => pre + blank(m.slice(pre.length)))
  return out
}

/** Offending lines of `source`, as `line: text`; empty when the file is logical-only. */
export function findPhysical(source: string, kind: SourceKind): string[] {
  const patterns = kind === 'css' ? [CSS_PROPERTY] : [UTILITY, STYLE_PROPERTY]
  const original = source.split('\n')
  return withoutComments(source, kind)
    .split('\n')
    .flatMap((line, i) => (patterns.some((p) => p.test(line)) ? [`${i + 1}: ${original[i]!.trim()}`] : []))
}
