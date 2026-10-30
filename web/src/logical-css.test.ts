// Logical CSS only (Roadmap 2.7): Arabic mirrors the layout, so spacing,
// alignment and borders use start/end utilities (ms-, me-, ps-, pe-, text-start,
// border-s, rounded-s, start-, end-), never left/right. The scanner lives in
// test/logical-css.ts; this test runs it over every non-test source file in
// src/ (TypeScript, TSX and CSS), so a physical utility fails `npm test` in CI.
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'
import { findPhysical, kindOf } from './test/logical-css'

// vitest runs from web/
const SRC = join(process.cwd(), 'src')

function walk(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)],
  )
}

const flagged = (cls: string) => findPhysical(`<div className="${cls}" />`, 'ts').length > 0

test.each([
  'ml-2',
  'mr-4',
  'pl-3',
  'pr-3',
  'left-0',
  'right-4',
  'text-left',
  'text-right',
  'border-r',
  'border-l-2',
  'rounded-l-md',
  'rounded-tr-lg',
  'sm:-ml-1',
  'hover:ml-auto',
  'float-left',
  'scroll-ml-2',
  'origin-left',
  'flex ml-2 gap-1',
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
  'start-0',
  'end-4',
  'inset-x-0',
  'mt-2',
  'px-4',
  'min-h-14',
  'ms-auto',
  'tabular-nums',
])('accepts %s', (cls) => {
  expect(flagged(cls)).toBe(false)
})

describe('findPhysical', () => {
  test('reports the line of an ml-* class in a component', () => {
    const src = ["export const A = () => (", '  <div className="flex">', '    <span className="ml-2">x</span>', '  </div>', ')'].join('\n')
    expect(findPhysical(src, 'ts')).toEqual(['3: <span className="ml-2">x</span>'])
  })

  test('ignores comments', () => {
    const src = '// text runs left to right here\n/* margin-left is physical */\nconst a = 1 // pr-2'
    expect(findPhysical(src, 'ts')).toEqual([])
    expect(findPhysical('/* margin-left: 1px */\n.a { margin-inline-start: 1px }', 'css')).toEqual([])
  })

  test('keeps URLs with // in strings intact', () => {
    expect(findPhysical('const u = "http://x.test/a"; const c = "ml-2"', 'ts')).toHaveLength(1)
  })

  test('flags physical CSS properties and inline style properties', () => {
    for (const css of ['.a { margin-left: 1px }', '.a { padding-right: 0 }', '.a { left: 0 }', '.a { text-align: right }', '.a { float:left }', '.a { border-top-left-radius: 2px }']) {
      expect(findPhysical(css, 'css'), css).toHaveLength(1)
    }
    for (const css of ['.a { margin-inline-start: 1px }', '.a { inset-inline-start: 0 }', '.a { text-align: start }', '.a { border-start-start-radius: 2px }']) {
      expect(findPhysical(css, 'css'), css).toEqual([])
    }
    expect(findPhysical('const s = { marginLeft: 4 }', 'ts')).toHaveLength(1)
    expect(findPhysical('const s = { paddingRight: 4 }', 'ts')).toHaveLength(1)
    expect(findPhysical('const s = { marginInlineStart: 4 }', 'ts')).toEqual([])
  })

  test('test files are not scanned', () => {
    expect(kindOf('a/Button.test.tsx')).toBeNull()
    expect(kindOf('a/Button.tsx')).toBe('ts')
    expect(kindOf('a/index.css')).toBe('css')
    expect(kindOf('a/data.json')).toBeNull()
  })
})

test('src/ uses logical utilities only', () => {
  const offenders = walk(SRC)
    .filter((f) => !relative(SRC, f).startsWith('test/') && kindOf(f) !== null)
    .flatMap((f) => findPhysical(readFileSync(f, 'utf8'), kindOf(f)!).map((hit) => `${relative(SRC, f)}:${hit}`))
  expect(offenders).toEqual([])
})
