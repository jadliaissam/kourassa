// Motion guard (ROADMAP §2.7, owner rule): animations are handled entirely by
// Tailwind. Keyframes and --animate-* tokens live in @theme in index.css;
// components use utilities only, and every one honors prefers-reduced-motion.
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'

// vitest runs from web/
const ROOT = process.cwd()
const SRC = join(ROOT, 'src')

function walk(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)],
  )
}

const sources = walk(SRC)
  .filter((f) => /\.(tsx?|css)$/.test(f) && !/\.test\.tsx?$/.test(f) && !f.includes('/src/test/'))
  .map((f) => ({ file: relative(SRC, f), src: readFileSync(f, 'utf8') }))
const code = sources.filter((s) => !s.file.endsWith('.css'))

/** Animation libraries the app must not depend on. */
const BANNED_PACKAGES = /^(?:framer-motion|motion|react-spring|@react-spring\/.*|gsap|animejs|react-transition-group|@formkit\/auto-animate|react-motion)$/

/** Inline style objects that animate (`style={{ transition: ... }}` or `{{ transform }}`). */
const INLINE_MOTION = /style=\{\{[^}]*\b(?:animation|transition|transform)\w*\b/
/** Motion driven from script: Web Animations API, direct style writes. */
const SCRIPT_MOTION = [
  /\.animate\(/,
  /new (?:KeyframeEffect|Animation)\(/,
  /\.style\.(?:transform|transition|animation)\w*\s*=/,
  /\.style\.setProperty\(\s*['"`](?:transform|transition|animation)/,
]
/** A class name built at runtime cannot be checked (or seen by Tailwind's scanner). */
const DYNAMIC_ANIMATE = /animate-\$\{/

// Tokens already gated by motion-safe: or that are motion-reduce: resets do
// not count as motion use.
const withoutGated = (src: string) => src.replace(/[^\s'"`]*motion-(?:reduce|safe):[^\s'"`]+/g, '')

// A reset like motion-reduce:scale-none cannot beat a state-variant transform
// such as active:scale-[0.97] (higher specificity), so transforms on
// hover/active/focus/open/checked/aria-*/data-*/group-*/peer-* must be gated
// with motion-safe: instead.
const PSEUDO_TRANSFORM =
  /(?:^|[\s'"`])((?:[\w-]+:)*(?:hover|active|focus|focus-visible|focus-within|open|checked|aria-[\w-]+|data-[\w-]+|group-[\w-]+|peer-[\w-]+):(?:[\w-]+:)*-?(?:translate-[xyz]|scale|rotate)-[^\s'"`]+)/g
const ungatedPseudoTransforms = (src: string) =>
  [...src.matchAll(PSEUDO_TRANSFORM)].map((m) => m[1]!).filter((t) => !t.includes('motion-safe:'))

// A reset may carry the same variants as the use (`motion-reduce:open:animate-none`
// for `open:animate-pop-in`), so it matches the use's specificity.
const RULES: { name: string; use: RegExp; reset: RegExp }[] = [
  {
    name: 'keyframe animation',
    use: /(?:^|[\s'"`:])animate-(?!none\b)[\w[\]-]+/,
    reset: /motion-reduce:(?:[\w-]+:)*animate-none/,
  },
  {
    name: 'transition',
    use: /(?:^|[\s'"`:])transition(?:-\[[^\]\s]+\]|-[\w-]+)?(?=[\s'"`])/,
    reset: /motion-reduce:(?:[\w-]+:)*transition-none/,
  },
]

/** String literals: each class list is checked on its own. */
const LITERAL = /'[^'\n]*'|"[^"\n]*"|`[^`]*`/g

/** Every way a source file breaks the motion rules; empty means it complies. */
export function motionProblems(src: string): string[] {
  const problems: string[] = []
  if (INLINE_MOTION.test(src)) problems.push('inline style animation')
  if (SCRIPT_MOTION.some((re) => re.test(src))) problems.push('motion driven from script')
  if (DYNAMIC_ANIMATE.test(src)) problems.push('animate-* class built at runtime')
  // Per literal, so one reset cannot cover every class list in the file.
  for (const [literal] of src.matchAll(LITERAL)) {
    const ungated = withoutGated(literal)
    for (const r of RULES) {
      if (r.use.test(ungated) && !r.reset.test(literal)) problems.push(`${r.name} without a motion-reduce: reset in ${literal}`)
    }
  }
  for (const t of ungatedPseudoTransforms(src)) problems.push(`${t} must be gated with motion-safe:`)
  return problems
}

describe('motionProblems', () => {
  test.each([
    ['an animation without its reset', '<p className="animate-pop-in" />'],
    ['a transition without its reset', "cn('transition-colors duration-150')"],
    ['an arbitrary transition without its reset', '<a className="transition-[color,scale]" />'],
    ['an ungated press transform', '<b className="active:scale-95 motion-reduce:transition-none" />'],
    ['an inline style animation', '<div style={{ transition: "opacity 1s" }} />'],
    ['an inline transform', '<div style={{ transform: `translateX(${x}px)` }} />'],
    ['the Web Animations API', 'el.animate([{ opacity: 0 }], 200)'],
    ['the Web Animations API with a variable', 'el.animate(frames, opts)'],
    ['a shorthand inline style', '<div style={{ transition }} />'],
    ['a style write', 'node.style.transform = `scale(${s})`'],
    ['a KeyframeEffect', 'new KeyframeEffect(el, frames, 200)'],
    ['a runtime animate class', 'cn(`animate-${name}`)'],
    ['one reset covering another class list', "cn('animate-pop-in motion-reduce:animate-none'); cn('animate-fade-in')"],
    ['an ungated open: transform', '<dialog className="open:scale-100 motion-reduce:transition-none" />'],
  ])('flags %s', (_name, src) => {
    expect(motionProblems(src)).not.toEqual([])
  })

  test.each([
    '<p className="animate-pop-in motion-reduce:animate-none" />',
    '<b className="transition-[scale] motion-safe:active:scale-[0.97] motion-reduce:transition-none" />',
    '<i className="motion-safe:animate-spin" />',
    '<div className="animate-none" />',
    '<dialog className="open:animate-pop-in motion-reduce:open:animate-none" />',
    '<div style={{ width: 4 }} />',
  ])('accepts %s', (src) => {
    expect(motionProblems(src)).toEqual([])
  })
})

test('no source file breaks the motion rules', () => {
  const offenders = code.flatMap(({ file, src }) => motionProblems(src).map((p) => `${file}: ${p}`))
  expect(offenders).toEqual([])
})

test('keyframes and animation tokens live only in index.css', () => {
  const css = sources.filter((s) => s.file.endsWith('.css') && s.file !== 'index.css')
  expect(css.filter(({ src }) => /@keyframes|\banimation\s*:|\btransition\s*:/.test(src)).map((s) => s.file)).toEqual([])
  const index = readFileSync(join(SRC, 'index.css'), 'utf8')
  // Every --animate-* token names a keyframe defined in the same file.
  for (const [, name, keyframes] of index.matchAll(/--animate-([\w-]+):\s*([\w-]+)\s/g)) {
    expect(index, `--animate-${name}`).toContain(`@keyframes ${keyframes} {`)
  }
})

test('no animation library is a dependency', () => {
  const pkg = JSON.parse(readFileSync(join(ROOT, 'package.json'), 'utf8')) as Record<string, Record<string, string> | undefined>
  const deps = [...Object.keys(pkg.dependencies ?? {}), ...Object.keys(pkg.devDependencies ?? {})]
  expect(deps.filter((d) => BANNED_PACKAGES.test(d))).toEqual([])
})
