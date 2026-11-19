import { applyEdit } from './edit'
import { renderMarkdown } from './render'

// M2-T01 acceptance: the XSS corpus is sanitized; mixed fr/ar paragraphs
// take their own direction; GFM tables and highlighted code render.

const dom = (md: string) => {
  const div = document.createElement('div')
  div.innerHTML = renderMarkdown(md)
  return div
}

// Payloads in Markdown and in raw HTML: script, handlers, javascript: and
// data: URLs, SVG and MathML tricks, frames, forms, styles, entity games.
const CORPUS = [
  '<script>alert(1)</script>',
  '<img src=x onerror=alert(1)>',
  '<svg onload=alert(1)><script>alert(1)</script></svg>',
  '<iframe src="https://evil.test"></iframe>',
  '<a href="javascript:alert(1)">x</a>',
  '[click](javascript:alert(1))',
  '[click](JaVaScRiPt:alert(1))',
  '[click](  javascript:alert(1))',
  '[click](java&#x09;script:alert(1))',
  '[click](data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==)',
  '[click](vbscript:msgbox(1))',
  '![x](javascript:alert(1))',
  '![x](https://tracker.test/pixel.png)',
  '![x](x" onerror="alert(1))',
  '<details open ontoggle=alert(1)>',
  '<math><mi xlink:href="javascript:alert(1)">x</mi></math>',
  '<form action="https://evil.test"><input name=a></form>',
  '<style>body{display:none}</style>',
  '<object data="x.swf"></object><embed src="x.swf">',
  '<a href="https://ok.test" onclick="alert(1)">ok</a>',
  '<base href="https://evil.test/">',
  '<meta http-equiv="refresh" content="0;url=https://evil.test">',
  '<p style="background:url(javascript:alert(1))">x</p>',
  '```html\n<script>alert(1)</script>\n```',
  '`<img src=x onerror=alert(1)>`',
  '| a | b |\n|---|---|\n| <img src=x onerror=alert(1)> | <script>x</script> |',
  '- [x] <img src=x onerror=alert(1)>',
  '<noscript><p title="</noscript><img src=x onerror=alert(1)>">',
  '<template><script>alert(1)</script></template>',
  '[same tab](//evil.test)',
  '[same tab](https:evil.test)',
  '![x](/app/files/../../api/logout)',
  '![x](/app/files/%2e%2e/%2e%2e/api/logout)',
  '![x](//evil.test/app/files/abc)',
  '![x](/app/files/abc?x=1)',
]

test.each(CORPUS)('sanitized: %s', (md) => {
  const d = dom(md)
  expect(d.querySelectorAll('script, iframe, object, embed, form, style, svg, math, base, meta, template, noscript, details').length).toBe(0)
  for (const el of d.querySelectorAll('*')) {
    for (const a of el.attributes) {
      expect(a.name.startsWith('on'), `${el.tagName} ${a.name}`).toBe(false)
      expect(a.name).not.toBe('style')
      if (a.name === 'href' || a.name === 'src') expect(a.value, `${el.tagName} ${a.name}`).not.toMatch(/^\s*(javascript|data|vbscript):/i)
    }
    if (el.tagName === 'IMG') expect(el.getAttribute('src')).toMatch(/^\/app\/files\/[A-Za-z0-9-]+$/)
    if (el.tagName === 'A') {
      // Off this origin: a new tab without opener; on it: neither.
      const href = el.getAttribute('href')
      const off = href !== null && !href.startsWith('#') && new URL(href, location.origin).origin !== location.origin
      expect(el.getAttribute('target'), href ?? '').toBe(off ? '_blank' : null)
      expect(el.getAttribute('rel'), href ?? '').toBe(off ? 'noopener noreferrer' : null)
    }
  }
})

test('raw HTML is shown as text, not markup', () => {
  const d = dom('Un <b>gras</b> et <img src=x>.')
  expect(d.querySelector('b')).toBeNull()
  expect(d.textContent).toContain('<b>gras</b>')
})

test('every block takes its own direction (dir="auto"): mixed fr/ar paragraphs', () => {
  const d = dom('Le tri rapide.\n\nالفرز السريع.\n\n- un\n- واحد\n\n# Titre\n\n> citation\n\n| a | ب |\n|---|---|\n| 1 | ٢ |')
  for (const el of d.querySelectorAll('p, li, h1, blockquote, th, td')) expect(el.getAttribute('dir'), el.tagName).toBe('auto')
  expect(d.querySelectorAll('p')[1]!.textContent).toBe('الفرز السريع.')
})

test('GFM tables, links to a new tab, task lists and highlighted code', () => {
  const d = dom(
    '| Semaine | Thème |\n|---|---|\n| 1 | Tri |\n\n[Moodle](https://moodle.test) [section](#plan) [cours](/home)\n\n- [x] fait\n\n```python\ndef f(x):\n    return "a"  # c\n```\n\n```inconnu\n<b>\n```',
  )
  expect(d.querySelector('table th')!.textContent).toBe('Semaine')
  const [ext, anchor, local] = [...d.querySelectorAll('a')]
  expect(ext!.getAttribute('target')).toBe('_blank')
  expect(ext!.getAttribute('rel')).toBe('noopener noreferrer')
  expect(anchor!.getAttribute('href')).toBe('#plan')
  expect(local!.getAttribute('target')).toBeNull()
  const box = d.querySelector('input')!
  expect(box.getAttribute('type')).toBe('checkbox')
  expect(box.hasAttribute('disabled')).toBe(true)
  const code = d.querySelectorAll('pre code')
  expect(code[0]!.className).toBe('hljs language-python')
  expect(code[0]!.querySelector('.hljs-keyword')!.textContent).toBe('def')
  expect(code[0]!.querySelector('.hljs-string')!.textContent).toBe('"a"')
  // An unknown language: plain, escaped text.
  expect(code[1]!.className).toBe('hljs')
  expect(code[1]!.textContent).toBe('<b>')
})

test('the toolbar edits: bold, code, a fenced block, a link, a list', () => {
  expect(applyEdit('un mot ici', 3, 6, 'bold')).toEqual({ value: 'un **mot** ici', start: 5, end: 8 })
  expect(applyEdit('ab', 1, 1, 'bold')).toEqual({ value: 'a**texte**b', start: 3, end: 8 })
  expect(applyEdit('x = 1', 0, 5, 'code').value).toBe('`x = 1`')
  expect(applyEdit('a\nb', 0, 3, 'code').value).toBe('```\na\nb\n```')
  const link = applyEdit('voir Moodle', 5, 11, 'link')
  expect(link.value).toBe('voir [Moodle](https://)')
  expect(link.value.slice(link.start, link.end)).toBe('https://')
  expect(applyEdit('un\ndeux\n- trois', 1, 12, 'list').value).toBe('- un\n- deux\n- trois')
})

test('images stored in Kourassa stay; anything else goes', () => {
  const d = dom('![plan](/app/files/0d6c2f7e-1b2a-4c3d-9e8f-001122334455) ![x](/app/files/../../api/logout) ![y](https://cdn.test/a.png)')
  const imgs = [...d.querySelectorAll('img')]
  expect(imgs.map((i) => i.getAttribute('src'))).toEqual(['/app/files/0d6c2f7e-1b2a-4c3d-9e8f-001122334455'])
  expect(imgs[0]!.getAttribute('alt')).toBe('plan')
})

// M8-T08 (html/html): lazy, async-decoded images that reserve their box.
test('images load lazily, decode async and keep a valid size', () => {
  const id = '/app/files/0d6c2f7e-1b2a-4c3d-9e8f-001122334455'
  const d = dom(`![a](${id}){width=800 height=600}\n\n![b](${id})\n\n![c](${id}){width=0 height=600}\n\n![d](https://cdn.test/a.png){width=800 height=600}`)
  const imgs = [...d.querySelectorAll('img')]
  expect(imgs.map((i) => i.getAttribute('alt'))).toEqual(['a', 'b', 'c'])
  for (const i of imgs) {
    expect(i.getAttribute('loading')).toBe('lazy')
    expect(i.getAttribute('decoding')).toBe('async')
  }
  expect([imgs[0]!.getAttribute('width'), imgs[0]!.getAttribute('height')]).toEqual(['800', '600'])
  // No size given, or one out of range: none at all (never half a pair).
  for (const i of imgs.slice(1)) {
    expect(i.hasAttribute('width')).toBe(false)
    expect(i.hasAttribute('height')).toBe(false)
  }
  // Only images keep a size: a table cell or any other tag loses it.
  const cell = document.createElement('div')
  cell.innerHTML = renderMarkdown('| a |\n|---|\n| b |')
  expect(cell.querySelector('[width],[height]')).toBeNull()
  // The size syntax cannot smuggle markup or attributes.
  const evil = dom(`![x" onerror="alert(1)](${id}){width=1 height=1}`)
  expect(evil.querySelector('img')?.getAttribute('onerror')).toBeNull()
})

// The size pass stays linear: 100 KB of "![" renders about as fast as
// without it (~60 ms here; quadratic, it took seconds).
test('a long run of "![" renders in linear time', () => {
  for (const src of ['!['.repeat(50000), '![ '.repeat(33000), ('![a](' + 'u'.repeat(40)).repeat(2000) + '{width=1 height=1}']) {
    const t = performance.now()
    renderMarkdown(src)
    expect(performance.now() - t, src.slice(0, 6)).toBeLessThan(1000)
  }
})

test('the size may follow an image inside a table cell, a list or emphasis', () => {
  const id = '/app/files/0d6c2f7e-1b2a-4c3d-9e8f-001122334455'
  const d = dom(`| a |\n|---|\n| ![t](${id}){width=10 height=20} |\n\n- ![l](${id}){width=30 height=40} suite\n\n*![e](${id}){width=50 height=60}*`)
  expect([...d.querySelectorAll('img')].map((i) => `${i.alt}:${i.getAttribute('width')}x${i.getAttribute('height')}`)).toEqual(['t:10x20', 'l:30x40', 'e:50x60'])
  expect(d.textContent).not.toContain('{width=')
  expect(d.querySelector('li')!.textContent).toContain('suite')
})

test('protocol-relative and other-origin links open in a new tab; local ones stay', () => {
  const d = dom(`[a](//evil.test) [b](https://moodle.test) [c](/home) [d](${location.origin}/home)`)
  const [a, b, c, e] = [...d.querySelectorAll('a')]
  for (const ext of [a!, b!]) {
    expect(ext.getAttribute('target')).toBe('_blank')
    expect(ext.getAttribute('rel')).toBe('noopener noreferrer')
  }
  for (const local of [c!, e!]) {
    expect(local.getAttribute('target')).toBeNull()
    expect(local.hasAttribute('href')).toBe(true)
  }
})
