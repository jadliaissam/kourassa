// Contrast of the design tokens (WCAG 2.2 AA, UX0-T01): every text/background
// pair the kit renders, in both themes. Body text 4.5:1 (1.4.3); large text
// (24px and up, or 18.66px bold: titles, KPI figures) and UI graphics such as
// the focus ring 3:1 (1.4.3, 1.4.11). The dark theme is derived (the mockups
// are light only), so this is what keeps it legible.
import { contrast } from './test/contrast'
import { resolve, type Theme } from './test/tokens-css'

const THEMES: Theme[] = ['light', 'dark']

// [foreground, background]
const TEXT: [string, string][] = [
  ...['--fg', '--fg-secondary', '--fg-muted'].flatMap((fg) =>
    ['--canvas', '--surface', '--surface-muted', '--surface-subtle'].map((bg): [string, string] => [fg, bg]),
  ),
  ['--fg', '--accent-subtle'],
  // The neutral badge (UX0-T04).
  ['--fg-secondary', '--neutral-subtle'],
  ['--fg-muted', '--accent-subtle'],
  ['--accent', '--canvas'],
  ['--accent', '--surface'],
  ['--accent', '--surface-muted'],
  ['--accent', '--surface-subtle'],
  ['--accent', '--accent-subtle'],
  ['--accent', '--brand-subtle'],
  ['--accent-hover', '--surface'],
  ['--link', '--canvas'],
  ['--link', '--surface'],
  ['--link', '--surface-muted'],
  ['--link-hover', '--surface'],
  ['--accent-fg-strong', '--accent-subtle'],
  ['--accent-fg-strong', '--accent-soft'],
  ['--brand-fg', '--brand'],
  ['--brand-fg', '--brand-strong'],
  ['--brand-fg', '--brand-hover'],
  ['--brand-fg', '--danger'],
  ['--brand-fg', '--danger-hover'],
  ['--inverse-fg', '--inverse'],
  ['--success-fg', '--surface'],
  ['--success-fg', '--success-subtle'],
  ['--success-fg', '--success-soft'],
  ['--warning-fg', '--surface'],
  ['--warning-fg', '--warning-subtle'],
  ['--todo-fg', '--surface'],
  ['--todo-fg', '--todo-subtle'],
  ['--danger-fg', '--canvas'],
  ['--danger-fg', '--surface'],
  ['--danger-fg', '--danger-subtle'],
  ['--danger-fg', '--danger-subtle-alt'],
  ['--teal-fg', '--surface'],
  ['--fg', '--danger-faint'],
  ['--danger-fg', '--danger-faint'],
  ['--warning-banner-fg', '--warning-banner'],
  ['--warning-banner-fg', '--surface'],
  ['--cyan-fg', '--cyan-subtle'],
  ['--cyan-fg', '--surface'],
  ...['peach', 'green', 'indigo', 'pink', 'blue', 'sand'].map((t): [string, string] => [`--avatar-${t}-fg`, `--avatar-${t}`]),
  ['--projection-fg', '--projection-bg'],
  ['--projection-fg', '--projection-surface'],
  ['--projection-fg-muted', '--projection-bg'],
  ['--projection-fg-muted', '--projection-surface'],
]

// Solid status and accent colors drawn as large figures or as UI graphics
// (dots, bars, stripes, rings) on the surfaces. The mockups' warning amber
// (#D97706) is 3.2:1 on white cards but 2.9:1 on the canvas: it is drawn only
// inside cards (dots, late bars), never straight on the page background.
const LARGE: [string, string][] = [
  ...['--accent-bright', '--success', '--warning', '--danger', '--orange', '--teal', '--category-cc', '--category-tp', '--category-exam'].flatMap((fg) =>
    ['--surface', '--canvas'].filter((bg) => fg !== '--warning' || bg !== '--canvas').map((bg): [string, string] => [fg, bg]),
  ),
  ['--projection-ring', '--projection-bg'],
  ...['--surface', '--surface-muted', '--surface-subtle', '--canvas'].map((bg): [string, string] => ['--ring', bg]),
]

function failures(pairs: [string, string][], theme: Theme, min: number) {
  return pairs.flatMap(([fg, bg]) => {
    const ratio = contrast(resolve(theme, fg), resolve(theme, bg))
    return ratio >= min ? [] : [`${fg} on ${bg}: ${ratio.toFixed(2)}:1`]
  })
}

test.each(THEMES)('%s theme: text pairs meet 4.5:1', (theme) => {
  expect(failures(TEXT, theme, 4.5)).toEqual([])
})

test.each(THEMES)('%s theme: large text and UI graphics meet 3:1', (theme) => {
  expect(failures(LARGE, theme, 3)).toEqual([])
})

test('the mockup pairs keep their measured contrast in light', () => {
  // #5F5E66 on #FFFFFF is the mockups' meta text: about 6.3:1.
  expect(contrast(resolve('light', '--fg-muted'), resolve('light', '--surface'))).toBeGreaterThan(6)
  // White on #4F46E5 (primary buttons): about 6.3:1.
  expect(contrast(resolve('light', '--brand-fg'), resolve('light', '--brand'))).toBeGreaterThan(6)
})

test('the contrast helper matches known WCAG values', () => {
  expect(contrast('oklch(1 0 0)', 'oklch(0 0 0)')).toBeCloseTo(21, 0)
  expect(contrast('oklch(0.5 0 0)', 'oklch(0.5 0 0)')).toBeCloseTo(1, 5)
  // #767676 on white is the classic 4.54:1 AA boundary.
  expect(contrast('oklch(0.5681 0 0)', 'oklch(1 0 0)')).toBeGreaterThan(4.4)
  expect(contrast('oklch(0.5681 0 0)', 'oklch(1 0 0)')).toBeLessThan(4.7)
})
