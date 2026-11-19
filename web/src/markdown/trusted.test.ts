// Trusted Types (M8-T09, security/trusted-types): the sanitize-html policy and
// the guard that every HTML sink of the app goes through it.
import { readFileSync, readdirSync } from 'node:fs'
import { join, relative } from 'node:path'
import { afterEach, expect, test, vi } from 'vitest'

afterEach(() => {
  vi.resetModules()
})

async function load() {
  const trusted = await import('./trusted')
  const { renderMarkdown } = await import('./render')
  return { ...trusted, renderMarkdown }
}

/** A stand-in for the browser's factory: a policy wraps what createHTML returns. */
function fakeTrustedTypes(fail = false) {
  const created: string[] = []
  const factory = {
    createPolicy: vi.fn((name: string, rules: { createHTML: (s: string) => string }) => {
      if (fail) throw new TypeError(`Policy ${name} disallowed.`)
      created.push(name)
      return { createHTML: (s: string) => ({ trusted: rules.createHTML(s) }) }
    }),
  }
  vi.stubGlobal('trustedTypes', factory)
  return { factory, created }
}

test('without Trusted Types (jsdom, an older browser) the sanitized string is used', async () => {
  const { markdownHTML, renderMarkdown } = await load()
  expect('trustedTypes' in globalThis).toBe(false)
  const src = '**gras** <img src=x onerror=alert(1)>'
  expect(markdownHTML(src)).toBe(renderMarkdown(src))
  expect(markdownHTML(src)).toContain('<strong>gras</strong>')
  expect(markdownHTML(src)).not.toContain('<img')
})

test('with Trusted Types, one sanitize-html policy renders and sanitizes the Markdown', async () => {
  const { factory, created } = fakeTrustedTypes()
  const { markdownHTML, renderMarkdown, POLICY_NAME } = await load()
  expect(POLICY_NAME).toBe('sanitize-html')
  const a = markdownHTML('*un*') as unknown as { trusted: string }
  const b = markdownHTML('[lien](javascript:alert(1)) <script>alert(1)</script>') as unknown as { trusted: string }
  expect(created).toEqual(['sanitize-html'])
  expect(factory.createPolicy).toHaveBeenCalledTimes(1)
  expect(a.trusted).toBe(renderMarkdown('*un*'))
  expect(b.trusted).not.toMatch(/javascript:|<script/)
})

test('a policy the browser refuses falls back to the string: the enforcing sink then refuses it (fails closed)', async () => {
  const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
  const { factory } = fakeTrustedTypes(true)
  const { markdownHTML, renderMarkdown } = await load()
  expect(markdownHTML('x')).toBe(renderMarkdown('x'))
  markdownHTML('y')
  // Tried once, not on every render.
  expect(factory.createPolicy).toHaveBeenCalledTimes(1)
  expect(warn).toHaveBeenCalledTimes(1)
})

// Every HTML sink of the app: dangerouslySetInnerHTML and innerHTML take
// markdownHTML's value only; the other string-to-HTML APIs are not used.
const SRC = join(process.cwd(), 'src')
const walk = (dir: string): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]))
const code = walk(SRC)
  .filter((f) => /\.tsx?$/.test(f) && !/\.test\.tsx?$/.test(f) && !f.includes('/src/test/'))
  .map((f) => ({ file: relative(SRC, f), src: readFileSync(f, 'utf8') }))

test('every HTML sink takes the sanitize-html policy', () => {
  const sinks: string[] = []
  for (const { file, src } of code) {
    for (const m of src.matchAll(/dangerouslySetInnerHTML=\{\{\s*__html:\s*([^}]+)\}\}/g)) sinks.push(`${file}: __html ${(m[1] ?? '').trim()}`)
    for (const m of src.matchAll(/\.innerHTML\s*=(?!=)\s*([^\n]+)/g)) sinks.push(`${file}: innerHTML ${(m[1] ?? '').trim()}`)
    if (/\.outerHTML\s*=(?!=)|insertAdjacentHTML|document\.write|srcdoc|parseFromString|createContextualFragment|setHTMLUnsafe/.test(src)) {
      sinks.push(`${file}: another HTML sink`)
    }
  }
  expect(sinks.length).toBeGreaterThan(0)
  const allowed = (s: string) => /: __html (markdownHTML\(\w+\)|html|previewHTML)$/.test(s) || /: innerHTML markdownHTML\(\w+\)( as string)?$/.test(s)
  expect(sinks.filter((s) => !allowed(s))).toEqual([])
  // `__html: html` / `previewHTML` hold markdownHTML's value, memoised.
  for (const s of sinks.filter((x) => x.endsWith('__html previewHTML'))) {
    const file = s.split(':')[0]
    expect(code.find((c) => c.file === file)?.src).toMatch(/const previewHTML = useMemo\(\(\) => \(value\.trim\(\) \? markdownHTML\(value\)/)
  }
  for (const s of sinks.filter((x) => x.endsWith('__html html'))) {
    const file = s.split(':')[0]
    expect(code.find((c) => c.file === file)?.src).toMatch(/const html = useMemo\(\(\) => markdownHTML\(/)
  }
})

// A TrustedHTML is an object: a new one on every render would make React
// rewrite innerHTML each time (images reload, the selection goes). The
// editor's preview keeps its nodes across a render that does not change the
// text (M8-T09 review).
test('the editor preview is not rewritten by an unrelated re-render', async () => {
  vi.stubGlobal('trustedTypes', {
    createPolicy: (_name: string, rules: { createHTML: (s: string) => string }) => ({
      createHTML: (s: string) => {
        const html = rules.createHTML(s)
        return { toString: () => html }
      },
    }),
  })
  const { render, screen } = await import('@testing-library/react')
  const { createElement } = await import('react')
  const { I18nProvider } = await import('../i18n/I18nProvider')
  const { default: MarkdownEditor } = await import('./MarkdownEditor')
  const ui = (label: string, value: string) =>
    createElement(I18nProvider, { initialLocale: 'fr', children: createElement(MarkdownEditor, { testId: 'ed', label, value, maxLength: 1000, onChange: () => {} }) })
  const { rerender } = render(ui('Texte', 'Un **gras**'))
  const first = screen.getByTestId('ed-preview').firstChild
  expect(screen.getByTestId('ed-preview').innerHTML).toContain('<strong>gras</strong>')
  rerender(ui('Autre libellé', 'Un **gras**'))
  expect(screen.getByTestId('ed-preview').firstChild).toBe(first)
  rerender(ui('Autre libellé', 'Un *autre*'))
  expect(screen.getByTestId('ed-preview').firstChild).not.toBe(first)
  expect(screen.getByTestId('ed-preview').innerHTML).toContain('<em>autre</em>')
})
