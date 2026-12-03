import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Item } from '../workspace/items-api'

// Page and link items (M2-T03): in the outline, and a page's editor.

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const SECTION = { id: 's1', parent_id: null, title: 'Tris', position: 0, updated_at: '', items: 0, chapters: [] }

function backend() {
  let items: Item[] = []
  let n = 0
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [{ ...SECTION, items: items.length }] }),
      'GET /app/courses/c1/sections/s1/items': () => json(200, { items: [...items].sort((a, b) => a.position - b.position) }),
      'POST /app/courses/c1/files': (init) => {
        const b = JSON.parse(String(init!.body)) as { name: string; size: number; image?: boolean }
        const id = b.image ? 'img1' : 'f1'
        return json(201, {
          file: { id, purpose: 'course_file', name: b.name, mime: b.image ? 'image/png' : 'application/pdf', size: b.size, url: `/app/files/${id}`, created_at: '' },
          upload: { method: 'PUT', url: `https://bucket.example/kourassa-files/professors/p/${id}`, headers: {}, expires_at: '' },
        })
      },
      'PUT /kourassa-files/professors/p/*': () => new Response(null, { status: 200 }),
      'POST /app/courses/c1/files/*/confirm': (_init, url) => {
        const id = url.pathname.split('/')[5]!
        return json(200, { file: { id, purpose: 'course_file', name: 'x', mime: 'application/pdf', size: 2048, url: `/app/files/${id}`, created_at: '' } })
      },
      'POST /app/courses/c1/sections/s1/items': (init) => {
        const b = JSON.parse(String(init!.body)) as { kind: 'page' | 'link' | 'file' | 'video'; title: string; url?: string; file_id?: string }
        if (b.kind === 'file') {
          const item: Item = { id: `i${++n}`, section_id: 's1', kind: 'file', title: b.title, url: null, position: items.length, updated_at: '',
            file: { id: b.file_id!, name: 'cours.pdf', mime: 'application/pdf', size: 2048, url: `/app/files/${b.file_id}` } }
          items.push(item)
          return json(201, { item })
        }
        if (b.kind === 'link' && !/^https?:\/\/./.test(b.url ?? '')) return apiError(400, 'invalid_url')
        if (b.kind === 'video') {
          const m = /[?&]v=([\w-]{11})/.exec(b.url ?? '')
          if (!m) return apiError(400, 'invalid_video')
          b.url = `https://www.youtube-nocookie.com/embed/${m[1]}`
        }
        const item: Item = { id: `i${++n}`, section_id: 's1', kind: b.kind, title: b.title, url: b.url ?? null, position: items.length, updated_at: '' }
        items.push(item)
        return json(201, { item })
      },
      'PUT /app/courses/c1/sections/s1/items/order': (init) => {
        const { ids } = JSON.parse(String(init!.body)) as { ids: string[] }
        ids.forEach((id, i) => (items.find((x) => x.id === id)!.position = i))
        return json(200, { items: [...items].sort((a, b) => a.position - b.position) })
      },
      'GET /app/courses/c1/items/*': (_init, url) => {
        const item = items.find((x) => x.id === url.pathname.split('/').pop())
        return item ? json(200, { item: { ...item, body_md: item.kind === 'page' ? '' : undefined } }) : apiError(404, 'not_found')
      },
      'PUT /app/courses/c1/items/*': (init, url) => {
        const item = items.find((x) => x.id === url.pathname.split('/').pop())!
        const b = JSON.parse(String(init!.body)) as { title: string; body_md?: string }
        Object.assign(item, { title: b.title })
        return json(200, { item: { ...item, body_md: b.body_md } })
      },
      'DELETE /app/courses/c1/items/*': (_init, url) => {
        items = items.filter((x) => x.id !== url.pathname.split('/').pop())
        return new Response(null, { status: 204 })
      },
    },
  })
  return api
}

test("a section's content: a page and a link added, the link opens a new tab without opener, moved and deleted", async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/sections/s1')
  expect(await screen.findByTestId('items-s1-empty')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('items-s1-add-page'))
  fireEvent.change(screen.getByTestId('items-s1-add-title-input'), { target: { value: 'Tri fusion' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  // A new page opens its editor in the card.
  expect(await screen.findByTestId('item-i1-open')).toHaveAttribute('aria-expanded', 'true')
  expect(await screen.findByTestId('item-i1-body')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('items-s1-add-link'))
  fireEvent.change(screen.getByTestId('items-s1-add-title-input'), { target: { value: 'Visualgo' } })
  fireEvent.change(screen.getByTestId('items-s1-add-url'), { target: { value: 'ftp://x' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  expect(await screen.findByTestId('items-s1-add-error')).toHaveTextContent('adresse http(s)')
  fireEvent.change(screen.getByTestId('items-s1-add-url'), { target: { value: 'https://visualgo.net' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  const link = await screen.findByTestId('item-i2-open')
  expect(link).toHaveAttribute('href', 'https://visualgo.net')
  expect(link).toHaveAttribute('target', '_blank')
  expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  await waitFor(() => expect(screen.getByTestId('chapter-count')).toHaveTextContent('2 éléments'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.keyDown(screen.getByTestId('item-i2-grip'), { key: 'ArrowUp' })
  await waitFor(() => expect(JSON.parse(String(calls('PUT /app/courses/c1/sections/s1/items/order')[0]![1]!.body))).toEqual({ ids: ['i2', 'i1'] }))
  fireEvent.click(screen.getByTestId('item-i1-delete'))
  // M10-T06b: a section opening after this item goes back to hidden.
  expect(await screen.findByTestId('items-s1-delete-message')).toHaveTextContent('elle repassera masquée')
  fireEvent.click(await screen.findByTestId('items-s1-delete-submit'))
  await waitFor(() => expect(screen.queryByTestId('item-i1')).not.toBeInTheDocument())
})

test("a page's editor: the title and the Markdown with its preview, saved in place", async () => {
  const { calls } = backend()
  renderApp('/workspace/org-a/courses/c1/sections/s1')
  fireEvent.click(await screen.findByTestId('items-s1-add-page'))
  fireEvent.change(screen.getByTestId('items-s1-add-title-input'), { target: { value: 'Tri fusion' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  const body = await screen.findByTestId('item-i1-body')
  fireEvent.change(body, { target: { value: '## Principe\n\nDiviser pour régner.' } })
  expect(screen.getByTestId('item-i1-body-preview').querySelector('h2')).toHaveTextContent('Principe')
  expect(screen.getByTestId('item-i1-body-preview-pane')).toHaveAttribute('tabindex', '0')
  expect(screen.queryByTestId('item-i1-body-toggle')).not.toBeInTheDocument()
  expect(screen.getByTestId('item-i1-reading')).toHaveTextContent('≈ 1 min de lecture')
  // Saved by itself: on leaving the editor (or after a pause).
  expect(screen.getByTestId('item-i1-autosave')).toHaveAttribute('data-status', 'dirty')
  fireEvent.blur(body)
  await waitFor(() => expect(screen.getByTestId('item-i1-autosave')).toHaveAttribute('data-status', 'saved'))
  expect(screen.getByTestId('item-i1-autosave')).toHaveTextContent('Enregistré automatiquement')
  expect(JSON.parse(String(calls('PUT /app/courses/c1/items/i1')[0]![1]!.body))).toEqual({ title: 'Tri fusion', body_md: '## Principe\n\nDiviser pour régner.' })
})

test('a file item: the file uploaded (signed, sent, confirmed) then the item; it downloads in a new tab', async () => {
  const { calls } = backend()
  renderApp('/workspace/org-a/courses/c1/sections/s1')
  fireEvent.click(await screen.findByTestId('items-s1-add-file'))
  const file = new File(['%PDF'], 'Chapitre 1.pdf', { type: 'application/pdf' })
  fireEvent.change(screen.getByTestId('items-s1-add-file-input'), { target: { files: [file] } })
  expect(screen.getByTestId('items-s1-add-title-input')).toHaveValue('Chapitre 1')
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  const open = await screen.findByTestId('item-i1-open')
  expect(open).toHaveAttribute('href', '/app/files/f1')
  expect(open).toHaveAttribute('rel', 'noopener noreferrer')
  expect(screen.getByTestId('item-i1-facts')).toHaveTextContent('2 Ko')
  expect(calls('POST /app/courses/c1/files/f1/confirm')).toHaveLength(1)
  expect(JSON.parse(String(calls('POST /app/courses/c1/sections/s1/items')[0]![1]!.body))).toEqual({ kind: 'file', title: 'Chapitre 1', file_id: 'f1' })
})

test("the editor's image button uploads an image and inserts it as Markdown", async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/sections/s1')
  fireEvent.click(await screen.findByTestId('items-s1-add-page'))
  fireEvent.change(screen.getByTestId('items-s1-add-title-input'), { target: { value: 'Tri' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  const body = await screen.findByTestId('item-i1-body')
  fireEvent.change(body, { target: { value: 'Avant' } })
  const image = new File(['png'], 'schéma [tri].png', { type: 'image/png' })
  const button = screen.getByTestId('item-i1-body-image')
  button.focus()
  fireEvent.change(screen.getByTestId('item-i1-body-image-input'), { target: { files: [image] } })
  // Busy while it uploads, not disabled: the focus and the toolbar's tab stop stay on it (UX0-T04).
  expect(button).toHaveAttribute('aria-busy', 'true')
  expect(screen.getByTestId('item-i1-body-image-spinner')).toBeInTheDocument()
  expect(button).toBeEnabled()
  expect(button).toHaveFocus()
  await waitFor(() => expect(body).toHaveValue('Avant\n\n![schéma tri](/app/files/img1)'))
  expect(button).not.toHaveAttribute('aria-busy')
  expect(screen.getByTestId('item-i1-body-image-icon')).toBeInTheDocument()
})

test("the editor inserts the image's size when the browser can read it (M8-T08)", async () => {
  backend()
  const close = vi.fn()
  vi.stubGlobal('createImageBitmap', vi.fn(async () => ({ width: 1200, height: 800, close })))
  renderApp('/workspace/org-a/courses/c1/sections/s1')
  fireEvent.click(await screen.findByTestId('items-s1-add-page'))
  fireEvent.change(screen.getByTestId('items-s1-add-title-input'), { target: { value: 'Tri' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  const body = await screen.findByTestId('item-i1-body')
  const image = new File(['png'], 'plan.png', { type: 'image/png' })
  fireEvent.change(screen.getByTestId('item-i1-body-image-input'), { target: { files: [image] } })
  await waitFor(() => expect(body).toHaveValue('![plan](/app/files/img1){width=1200 height=800}'))
  expect(close).toHaveBeenCalled()
})

test('a video item: the address checked, then its page shows the sandboxed 16:9 player', async () => {
  backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/sections/s1')
  fireEvent.click(await screen.findByTestId('items-s1-add-video'))
  fireEvent.change(screen.getByTestId('items-s1-add-title-input'), { target: { value: 'Le tri rapide' } })
  fireEvent.change(screen.getByTestId('items-s1-add-url'), { target: { value: 'https://evil.test/v' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  expect(await screen.findByTestId('items-s1-add-error')).toHaveTextContent('YouTube, Vimeo ou Google Drive')
  fireEvent.change(screen.getByTestId('items-s1-add-url'), { target: { value: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ' } })
  fireEvent.click(screen.getByTestId('items-s1-add-submit'))
  fireEvent.click(await screen.findByTestId('item-i1-open'))
  const frame = await screen.findByTestId('item-i1-video-frame')
  expect(frame).toHaveAttribute('src', 'https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ')
  expect(frame.getAttribute('sandbox')).toBe('allow-scripts allow-same-origin allow-presentation allow-popups allow-popups-to-escape-sandbox')
  expect(frame.getAttribute('sandbox')).not.toContain('allow-top-navigation')
  expect(frame).toHaveAttribute('allow', 'encrypted-media; fullscreen; picture-in-picture')
  expect(frame).toHaveAttribute('title', 'Le tri rapide')
  expect(screen.getByTestId('item-i1-video')).toHaveClass('aspect-video')
  expectEveryElementHasTestId(container)
})
