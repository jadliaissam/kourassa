// Markdown to safe HTML (M2-T01), in the lazy markdown chunk with the editor
// and the renderer component: never in the app shell.
//   - marked (GFM: tables, strikethrough, autolinks); raw HTML in the source
//     is shown as text, never parsed.
//   - Fenced code is highlighted at render time (highlight.js core with the
//     languages of a CS faculty; others are escaped as plain text).
//   - DOMPurify, a vetted sanitizer, has the last word on the HTML: a small
//     allow-list of tags and attributes. Its hooks give every block
//     dir="auto" (mixed fr/ar paragraphs), open links in a new tab with
//     rel="noopener noreferrer", and keep only images stored in Kourassa
//     (lazy, decoded async, with their size when the source gives one).
// Spec: docs/specs/markdown.md.
import DOMPurify from 'dompurify'
import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import c from 'highlight.js/lib/languages/c'
import cpp from 'highlight.js/lib/languages/cpp'
import csharp from 'highlight.js/lib/languages/csharp'
import css from 'highlight.js/lib/languages/css'
import go from 'highlight.js/lib/languages/go'
import java from 'highlight.js/lib/languages/java'
import javascript from 'highlight.js/lib/languages/javascript'
import json from 'highlight.js/lib/languages/json'
import php from 'highlight.js/lib/languages/php'
import python from 'highlight.js/lib/languages/python'
import r from 'highlight.js/lib/languages/r'
import sql from 'highlight.js/lib/languages/sql'
import typescript from 'highlight.js/lib/languages/typescript'
import xml from 'highlight.js/lib/languages/xml'
import { Marked, type Tokens } from 'marked'

const LANGUAGES = { bash, c, cpp, csharp, css, go, java, javascript, json, php, python, r, sql, typescript, xml }
for (const [name, lang] of Object.entries(LANGUAGES)) hljs.registerLanguage(name, lang)
hljs.registerAliases(['sh', 'shell'], { languageName: 'bash' })
hljs.registerAliases(['js'], { languageName: 'javascript' })
hljs.registerAliases(['ts'], { languageName: 'typescript' })
hljs.registerAliases(['py'], { languageName: 'python' })
hljs.registerAliases(['html', 'svg'], { languageName: 'xml' })
hljs.registerAliases(['c++'], { languageName: 'cpp' })
hljs.registerAliases(['cs', 'c#'], { languageName: 'csharp' })

function escapeHTML(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;')
}

/** Largest width or height an image may declare, in CSS pixels. */
const MAX_IMAGE_SIDE = 10000

/** The size the editor writes right after an image: `{width=800 height=600}`. */
const IMAGE_SIZE = /^\{width=(\d{1,5}) height=(\d{1,5})\}/

/**
 * An image with its size, as the editor inserts it after an upload:
 * `![alt](url){width=800 height=600}`. The size lets the browser reserve the
 * image's box before it loads (html/html), so the text below does not jump.
 * marked parses the image as usual; this pass takes the size from the text
 * token right after it (one look per image, so linear in the source). A plain
 * `![alt](url)` renders without a size.
 */
function takeImageSizes(node: unknown) {
  if (Array.isArray(node)) {
    node.forEach(takeImageSizes)
    return
  }
  if (node === null || typeof node !== 'object') return
  const tokens = (node as { tokens?: unknown }).tokens
  if (Array.isArray(tokens)) {
    for (let i = 0; i + 1 < tokens.length; i++) {
      const img = tokens[i] as Tokens.Image & { size?: { width: number; height: number } }
      const next = tokens[i + 1] as Tokens.Generic
      if (img.type !== 'image' || next.type !== 'text' || typeof next.text !== 'string' || next.tokens) continue
      const m = IMAGE_SIZE.exec(next.text)
      if (!m) continue
      img.size = { width: Number(m[1]), height: Number(m[2]) }
      next.text = next.text.slice(m[0].length)
      next.raw = next.raw.slice(m[0].length)
    }
  }
  for (const [key, value] of Object.entries(node)) {
    if (key !== 'raw' && key !== 'text' && value !== null && typeof value === 'object') takeImageSizes(value)
  }
}

const marked = new Marked({
  gfm: true,
  breaks: false,
  hooks: {
    processAllTokens(tokens) {
      takeImageSizes(tokens)
      return tokens
    },
  },
  renderer: {
    // An image with a size from takeImageSizes; any other image renders as usual.
    image(token: Tokens.Image & { size?: { width: number; height: number } }) {
      if (!token.size) return false
      const title = token.title ? ` title="${escapeHTML(token.title)}"` : ''
      return `<img src="${escapeHTML(token.href)}" alt="${escapeHTML(token.text)}"${title} width="${token.size.width}" height="${token.size.height}">`
    },
    // Raw HTML in the Markdown is text, not markup.
    html({ text }: Tokens.HTML | Tokens.Tag) {
      return escapeHTML(text)
    },
    code({ text, lang }: Tokens.Code) {
      const name = (lang ?? '').trim().split(/\s+/)[0]?.toLowerCase() ?? ''
      const known = name !== '' && hljs.getLanguage(name) !== undefined
      const body = known ? hljs.highlight(text, { language: name, ignoreIllegals: true }).value : escapeHTML(text)
      return `<pre><code class="hljs${known ? ` language-${escapeHTML(name)}` : ''}">${body}</code></pre>\n`
    },
  },
})

/** The tags a rendered text may hold; everything else is removed. */
const TAGS = [
  'p', 'br', 'hr', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'strong', 'em', 'del', 's', 'code', 'pre', 'blockquote',
  'ul', 'ol', 'li', 'a', 'img', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'span', 'input',
]
const ATTRS = ['href', 'src', 'alt', 'title', 'width', 'height', 'class', 'dir', 'align', 'start', 'type', 'checked', 'disabled']
/** The blocks that get dir="auto": each one takes the direction of its first strong character. */
const BLOCKS = new Set(['P', 'LI', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'BLOCKQUOTE', 'TD', 'TH'])

/** href resolved against the app: local (same origin), external (http(s) elsewhere, or mailto), or dropped. */
function linkKind(href: string): 'local' | 'external' | 'drop' {
  if (/^mailto:/i.test(href)) return 'external'
  let url: URL
  try {
    url = new URL(href, window.location.origin)
  } catch {
    return 'drop'
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return 'drop'
  // "//host" and "https://host" alike: another origin opens in a new tab.
  return url.origin === window.location.origin ? 'local' : 'external'
}

/** An image stored in Kourassa: /app/files/{id} on this origin, after normalization ("..", "%2e%2e"). */
const FILE_PATH = /^\/app\/files\/[A-Za-z0-9-]+$/
function storedImage(src: string): boolean {
  try {
    const url = new URL(src, window.location.origin)
    return url.origin === window.location.origin && FILE_PATH.test(url.pathname) && url.search === '' && url.hash === ''
  } catch {
    return false
  }
}

let hooked = false
function hook() {
  if (hooked) return
  hooked = true
  DOMPurify.addHook('afterSanitizeAttributes', (node) => {
    const el = node as Element
    if (BLOCKS.has(el.tagName)) el.setAttribute('dir', 'auto')
    if (el.tagName === 'A') {
      el.removeAttribute('target')
      el.removeAttribute('rel')
      const href = el.getAttribute('href')
      if (href !== null && !href.startsWith('#')) {
        const kind = linkKind(href)
        if (kind === 'external') {
          el.setAttribute('target', '_blank')
          el.setAttribute('rel', 'noopener noreferrer')
        } else if (kind === 'drop') {
          el.removeAttribute('href')
        }
      }
    }
    // Only images stored in Kourassa (M2-T04): no tracking pixel, no
    // outside host learning who reads.
    if (el.tagName === 'IMG' && !storedImage(el.getAttribute('src') ?? '')) el.remove()
    if (el.tagName !== 'IMG') {
      // A size is an image's only.
      el.removeAttribute('width')
      el.removeAttribute('height')
    } else {
      // Loaded when about to be seen, decoded off the main thread (html/html).
      el.setAttribute('loading', 'lazy')
      el.setAttribute('decoding', 'async')
      // A size is kept only as a pair of whole numbers in range, so the box keeps the image's ratio.
      const side = (name: string) => {
        const v = el.getAttribute(name) ?? ''
        return /^\d{1,5}$/.test(v) && Number(v) >= 1 && Number(v) <= MAX_IMAGE_SIDE
      }
      if (!side('width') || !side('height')) {
        el.removeAttribute('width')
        el.removeAttribute('height')
      }
    }
    // GFM task lists: a read-only checkbox only.
    if (el.tagName === 'INPUT' && (el.getAttribute('type') !== 'checkbox' || !el.hasAttribute('disabled'))) el.remove()
    if (el.tagName === 'CODE' || el.tagName === 'SPAN') {
      const cls = (el.getAttribute('class') ?? '').split(/\s+/).filter((c) => c === 'hljs' || c.startsWith('hljs-') || c.startsWith('language-'))
      if (cls.length) el.setAttribute('class', cls.join(' '))
      else el.removeAttribute('class')
    } else {
      el.removeAttribute('class')
    }
  })
}

/** Safe HTML for Markdown source. */
export function renderMarkdown(source: string): string {
  hook()
  const raw = marked.parse(source, { async: false })
  return DOMPurify.sanitize(raw, { ALLOWED_TAGS: TAGS, ALLOWED_ATTR: ATTRS, ALLOW_DATA_ATTR: false, ALLOW_ARIA_ATTR: false })
}
