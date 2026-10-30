// Logical CSS only (Roadmap 2.7): Arabic mirrors the layout, so spacing,
// alignment and borders use start/end utilities (ms-, me-, ps-, pe-, text-start,
// border-s, rounded-s, start-, end-), never left/right. The scanner lives in
// scripts/logical-css.mjs and also runs in `npm run lint`; this test covers its
// rules and runs it over every non-test .ts, .tsx and .css file in src/.
import { join } from 'node:path'
import { findPhysical, kindOf, scanTree, stripComments } from '../scripts/logical-css.mjs'

// vitest runs from web/
const SRC = join(process.cwd(), 'src')

const flagged = (cls: string) => findPhysical(`<div className="${cls}" />`, 'ts').length > 0

test.each([
  'ml-2',
  'mr-4',
  'pl-3',
  'pr-3',
  'left-0',
  'right-4',
  '-left-1',
  'text-left',
  'text-right',
  'border-r',
  'border-l-2',
  'rounded-l-md',
  'rounded-tr-lg',
  'sm:-ml-1',
  'hover:ml-auto',
  'float-left',
  'clear-right',
  'scroll-ml-2',
  'origin-left',
  'origin-top-left',
  'origin-bottom-right',
  'bg-left-top',
  'object-right',
  'flex ml-2 gap-1',
  '[margin-left:4px]',
  '[left:4px]',
  '[text-align:left]',
  '[transform-origin:top_left]',
  '[background-position:right_center]',
])('flags %s', (cls) => {
  expect(flagged(cls)).toBe(true)
})

test.each([
  'ms-2',
  'me-4',
  'ps-3',
  'pe-3',
  'text-start',
  'text-end',
  'border-s',
  'border-e-2',
  'rounded-s-md',
  'rounded-ss-lg',
  'rounded-lg',
  'start-0',
  'end-4',
  'inset-x-0',
  'mt-2',
  'px-4',
  'min-h-14',
  'ms-auto',
  'tabular-nums',
  'origin-center',
  'origin-top',
  '[margin-inline-start:4px]',
  '[text-align:start]',
])('accepts %s', (cls) => {
  expect(flagged(cls)).toBe(false)
})

describe('findPhysical', () => {
  test('reports the line of an ml-* class in a component', () => {
    const src = ['export const A = () => (', '  <div className="flex">', '    <span className="ml-2">x</span>', '  </div>', ')'].join('\n')
    expect(findPhysical(src, 'ts')).toEqual(['3: <span className="ml-2">x</span>'])
  })

  test('ignores comments', () => {
    const src = '// text runs left to right here\n/* margin-left is physical */\nconst a = 1 // pr-2'
    expect(findPhysical(src, 'ts')).toEqual([])
    expect(findPhysical('/* margin-left: 1px */\n.a { margin-inline-start: 1px }', 'css')).toEqual([])
  })

  test('a "/*" inside a string does not hide later violations', () => {
    expect(findPhysical('const s = "/*"; const c = "ml-2"; /* x */', 'ts')).toHaveLength(1)
    expect(findPhysical("const s = '/*'\nconst c = \"ml-2\"\n/* x */", 'ts')).toHaveLength(1)
    expect(findPhysical('const s = `//`; const c = "pl-2"', 'ts')).toHaveLength(1)
    expect(findPhysical('.a::before { content: "/*" }\n.b { margin-left: 1px }\n/* x */', 'css')).toEqual(['2: .b { margin-left: 1px }'])
  })

  test('comment markers inside strings stay in the output; real comments are blanked', () => {
    expect(stripComments('a("/*") /* ml-2 */ // pr-2\nb', 'ts')).toBe('a("/*")           ' + '        \nb')
  })

  test('keeps URLs with // in strings intact', () => {
    expect(findPhysical('const u = "http://x.test/a"; const c = "ml-2"', 'ts')).toHaveLength(1)
  })

  describe('does not flag code that merely uses the words left and right', () => {
    test.each([
      'const { left, right } = el.getBoundingClientRect()',
      'const x = rect.left + rect.right',
      'let left = 0',
      "type Side = 'left' | 'right'",
      "if (side === 'left') return 1",
      'const a = "left" as const',
      'function pr() { return ml }',
    ])('%s', (line) => {
      expect(findPhysical(line, 'ts')).toEqual([])
    })

    test('JSX prose', () => {
      expect(findPhysical('<p className="text-start">Tournez à gauche, puis à droite: left or right?</p>', 'ts')).toEqual([])
    })
  })

  test('flags physical CSS properties', () => {
    for (const css of [
      '.a { margin-left: 1px }',
      '.a { padding-right: 0 }',
      '.a { left: 0 }',
      '.a { text-align: right }',
      '.a { float:left }',
      '.a { border-top-left-radius: 2px }',
      '.a { background-position: left center }',
      '.a { transform-origin: top left }',
      '.a { object-position: right }',
      '.a { margin: 0 0 0 1px }',
      '.a { padding: 1px 2px 3px 4px; }',
      '.a { inset: 0 0 0 4px }',
      '.a { @apply ml-2 }',
    ]) {
      expect(findPhysical(css, 'css'), css).toHaveLength(1)
    }
  })

  test('accepts logical and symmetric CSS', () => {
    for (const css of [
      '.a { margin-inline-start: 1px }',
      '.a { inset-inline-start: 0 }',
      '.a { text-align: start }',
      '.a { border-start-start-radius: 2px }',
      '.a { margin: 0 auto }',
      '.a { margin: 1px 2px 3px 2px }',
      '.a { padding: 0 1px 0 1px; }',
      '.a { --gutter-left-width: 1px }',
      '.a { @apply ms-2 }',
    ]) {
      expect(findPhysical(css, 'css'), css).toEqual([])
    }
  })

  test('flags physical inline style properties, camelCase or quoted', () => {
    for (const src of [
      'const s = { marginLeft: 4 }',
      'const s = { paddingRight: 4 }',
      "const s = { 'margin-left': 4 }",
      'const s = { borderTopLeftRadius: 4 }',
      "const s = { textAlign: 'left' }",
      "const s = { backgroundPosition: 'right center' }",
      "const s = { transformOrigin: 'top left' }",
      '<div style={{ left: 4 }} />',
    ]) {
      expect(findPhysical(src, 'ts'), src).toHaveLength(1)
    }
    expect(findPhysical('const s = { marginInlineStart: 4 }', 'ts')).toEqual([])
    expect(findPhysical("const s = { textAlign: 'start' }", 'ts')).toEqual([])
  })

  describe('logical-css-ok opt-out', () => {
    test('on the same line, with a reason', () => {
      expect(findPhysical('<div className="ml-2" /> // logical-css-ok: scrubber is always LTR', 'ts')).toEqual([])
    })

    test('on the line above', () => {
      const src = '{/* logical-css-ok: waveform is not mirrored */}\n<div className="left-0" />'
      expect(findPhysical(src, 'ts')).toEqual([])
      expect(findPhysical('/* logical-css-ok: legacy widget */\n.a { margin-left: 1px }', 'css')).toEqual([])
    })

    test('needs a reason', () => {
      expect(findPhysical('<div className="ml-2" /> // logical-css-ok:', 'ts')).toHaveLength(1)
      expect(findPhysical('<div className="ml-2" /> // logical-css-ok', 'ts')).toHaveLength(1)
    })

    test('covers only its own line and the next', () => {
      const src = '// logical-css-ok: first only\n<a className="ml-2" />\n<b className="mr-2" />'
      expect(findPhysical(src, 'ts')).toEqual(['3: <b className="mr-2" />'])
    })
  })

  test('test files are not scanned', () => {
    expect(kindOf('a/Button.test.tsx')).toBeNull()
    expect(kindOf('a/Button.tsx')).toBe('ts')
    expect(kindOf('a/index.css')).toBe('css')
    expect(kindOf('a/data.json')).toBeNull()
  })
})

test('src/ uses logical utilities only', () => {
  expect(scanTree(SRC)).toEqual([])
})
