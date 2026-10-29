// Logical CSS only (Roadmap 2.7): Arabic mirrors the layout, so spacing,
// alignment and borders use start/end utilities (ms-, me-, ps-, pe-, text-start,
// border-s, rounded-s, start-, end-), never left/right. M0-T07 replaces this
// guard with the ESLint rule.
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'

// vitest runs from web/
const SRC = join(process.cwd(), 'src')
const PHYSICAL =
  /(?<![\w-])-?(?:m[lr]|p[lr]|left|right|text-left|text-right|float-left|float-right|clear-left|clear-right|border-[lr]|rounded-[lr]|rounded-t[lr]|rounded-b[lr]|scroll-m[lr]|scroll-p[lr])(?:-|(?![\w-]))/

function walk(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)],
  )
}

test.each(['ml-2', 'mr-4', 'pl-3', 'pr-3', 'left-0', 'right-4', 'text-left', 'border-r', 'rounded-l-md', 'sm:-ml-1'])(
  'flags %s',
  (cls) => {
    expect(` ${cls} `).toMatch(PHYSICAL)
  },
)

test.each(['ms-2', 'me-4', 'ps-3', 'pe-3', 'text-start', 'border-s', 'rounded-s-md', 'end-4', 'inset-x-0', 'mt-2', 'px-4'])(
  'accepts %s',
  (cls) => {
    expect(` ${cls} `).not.toMatch(PHYSICAL)
  },
)

test('components and pages use logical utilities only', () => {
  const offenders = walk(SRC)
    .filter((f) => /\.tsx$/.test(f) && !/\.test\.tsx$/.test(f))
    .flatMap((f) =>
      readFileSync(f, 'utf8')
        .split('\n')
        .flatMap((line, i) => (PHYSICAL.test(line) ? [`${relative(SRC, f)}:${i + 1}: ${line.trim()}`] : [])),
    )
  expect(offenders).toEqual([])
})
