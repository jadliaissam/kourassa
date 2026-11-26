# Markdown: editor and renderer (M2-T01)

Code: `web/src/markdown/` — `render.ts` (Markdown to safe HTML), `Markdown.tsx` (the renderer component), `MarkdownEditor.tsx` (the editor), `edit.ts` (toolbar edits), `prose.ts` (typography). Dependencies: `marked` (MIT), `dompurify` (MPL-2.0/Apache-2.0), `highlight.js` (BSD-3), pinned.

## Bundle
- One lazy chunk (`trusted-*.js` since M8-T09, about 54 KB gzip) holds the parser, the sanitizer, the highlighter and the Trusted Types policy. `Markdown` and `MarkdownEditor` are loaded with `React.lazy` where used (the course page, the student's class page).
- `npm run budget` fails if the app shell holds `DOMPurify` or highlight.js (the "Markdown editor is lazy" gate, like the QR scanner's).

## Rendering (`renderMarkdown`)
- **Parser:** `marked`, GFM (tables, strikethrough, autolinks, task lists), no `breaks`. Raw HTML in the source is escaped: shown as text, never parsed.
- **Code:** fenced code is highlighted at render time by highlight.js core with bash, c, cpp, csharp, css, go, java, javascript, json, php, python, r, sql, typescript, xml (and the aliases sh, js, ts, py, html, c++, cs). An unknown language is escaped plain text. Highlight tokens are styled with theme tokens (no CSS file).
- **Sanitizer:** DOMPurify has the last word, with an allow-list.
  - Tags: `p br hr h1–h6 strong em del s code pre blockquote ul ol li a img table thead tbody tr th td span input`.
  - Attributes: `href src alt title class dir align start type checked disabled`. No `style`, no `data-*`, no ARIA, no handlers; DOMPurify's URI rules drop `javascript:`, `data:` and the like.
- **Hooks:**
  - Every block (`p li h1–h6 blockquote td th`) gets `dir="auto"`, so a mixed fr/ar text sets each paragraph's direction from its first strong letter. Code blocks stay left-to-right.
  - **Links** are resolved against the app's origin (`new URL`). Another origin (including protocol-relative `//host`) or `mailto:` opens in a new tab with `rel="noopener noreferrer"`, which the hook sets: an author's `target` and `rel` are removed. The same origin or `#…` stays in the tab. Anything that is not http(s) loses its `href`.
  - **Images:** only `/app/files/{id}` on this origin, checked after normalization: `..` and `%2e%2e` cannot climb out, and no query or fragment is allowed. Any other image is removed, so no tracking pixel and no cookie-bearing GET to another path. Kept images get `loading="lazy"` and `decoding="async"`, and keep `width`/`height` only as a pair of whole numbers from 1 to 10000; the source gives them as `![alt](url){width=W height=H}` (inserted by the editor after an upload, M8-T08).
  - A task-list `input` must be a disabled checkbox.
  - `class` is kept only as `hljs*` / `language-*` on `code` and `span`.
- **Trusted Types (M8-T09):** the components never put `renderMarkdown`'s string in the DOM; they go through `markdownHTML` (`trusted.ts`), the `sanitize-html` policy wrapping it, which yields a `TrustedHTML` for the enforcing CSP (`web-app.md`, "Trusted Types and security headers").
- **Testids:** the container carries the testid and `data-user-content`. The nodes inside come from a person's text and are exempt from the testid rule (ROADMAP issue 19; the test helper skips them).

## Editor
- A textarea (`dir="auto"`, monospace) with a toolbar: bold, list, link, code (a multi-line selection becomes a fenced block). The edits are pure functions (`edit.ts`), and the selection is restored after each.
- A live preview. Two layouts (the `layout` prop):
  - `split` (default: questions, announcements, assignments, labs): side by side on large screens; on small ones a "Aperçu / Écrire" switch shows one pane at a time.
  - `stacked` (the course's content: a chapter's page, a page item, the syllabus): the textarea, then the preview under it, both at the full content width and at every screen width (no switch). Each is half the viewport high (at least 16rem) and scrolls inside; the textarea cannot be resized. The preview pane is focusable, for keyboard scrolling, and named "Aperçu · <field label>".

## Tests
- `web/src/markdown/render.test.ts`: an XSS corpus of 30 payloads (script, handlers, `javascript:`/`data:`/`vbscript:` URLs with case and whitespace tricks, SVG/MathML, frames, forms, styles, base/meta, template/noscript mutation, payloads in tables, code and task lists, outside images, protocol-relative links, image paths climbing out of `/app/files/`). Every corpus link is checked against its origin. Positive cases show a stored image and local links survive. Also raw HTML as text, `dir="auto"` on mixed fr/ar blocks, tables, links, task lists, highlighted and unknown-language code, and the toolbar edits.
- The page tests (`CoursesPages.test.tsx`, `StudentAppPages.test.tsx`) and the bundle gate.
