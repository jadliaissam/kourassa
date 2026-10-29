// WCAG contrast math for the design tokens: oklch -> linear sRGB -> relative
// luminance. Used by tokens.test.ts to keep the text/background pairs at AA.

/** Parses `oklch(L C H)` (optionally `/ alpha`); L may be a fraction or a percentage. */
export function parseOklch(value: string): { l: number; c: number; h: number } {
  const m = /^oklch\(\s*([\d.]+)(%?)\s+([\d.]+)\s+([\d.]+)(?:\s*\/\s*[\d.]+%?)?\s*\)$/.exec(value.trim())
  if (!m) throw new Error(`not an oklch() color: ${value}`)
  return { l: Number(m[1]) / (m[2] ? 100 : 1), c: Number(m[3]), h: Number(m[4]) }
}

/** Relative luminance (WCAG) of an oklch color, clamped to the sRGB gamut. */
export function luminance(value: string): number {
  const { l, c, h } = parseOklch(value)
  const a = c * Math.cos((h * Math.PI) / 180)
  const b = c * Math.sin((h * Math.PI) / 180)
  const l_ = (l + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m_ = (l - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s_ = (l - 0.0894841775 * a - 1.291485548 * b) ** 3
  const clamp = (x: number) => Math.min(1, Math.max(0, x))
  const r = clamp(4.0767416621 * l_ - 3.3077115913 * m_ + 0.2309699292 * s_)
  const g = clamp(-1.2684380046 * l_ + 2.6097574011 * m_ - 0.3413193965 * s_)
  const bl = clamp(-0.0041960863 * l_ - 0.7034186147 * m_ + 1.707614701 * s_)
  return 0.2126 * r + 0.7152 * g + 0.0722 * bl
}

/** WCAG contrast ratio between two oklch colors. */
export function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number]
  return (hi + 0.05) / (lo + 0.05)
}
