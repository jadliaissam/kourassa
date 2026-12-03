import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import ar from '../i18n/ar.json'

// A section's or chapter's own page (UX6-T08).

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const CHAPTER = { id: 'c', parent_id: 'b', title: 'Rapide', position: 0, updated_at: '', items: 0 }
const TREE = [
  { id: 'a', parent_id: null, title: 'Introduction', position: 0, updated_at: '', items: 1, chapters: [] },
  { id: 'b', parent_id: null, title: 'Tris', position: 1, updated_at: '', items: 0, chapters: [CHAPTER] },
]

function backend(account: Account = PROF, extra: Record<string, (init: RequestInit | undefined, url: URL) => Response | Promise<Response>> = {}) {
  let sections = TREE
  return fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections }),
      'GET /app/courses/c1/sections/a/items': () => json(200, { items: [{ id: 'i1', section_id: 'a', kind: 'page', title: 'Page 1', url: null, position: 0, updated_at: '' }] }),
      'GET /app/courses/c1/sections/*/items': () => json(200, { items: [] }),
      'GET /app/courses/c1/sections/*/releases': () => json(200, { classes: [{ class_id: 'k1', title: 'Classe A', org_name: 'UH2' }] }),
      'GET /app/courses/c1/items/i1': () => json(200, { item: { id: 'i1', section_id: 'a', kind: 'page', title: 'Page 1', url: null, position: 0, updated_at: '', body_md: '' } }),
      'DELETE /app/courses/c1/sections/*': (_init, url) => {
        const id = url.pathname.split('/').pop()
        sections = sections.filter((s) => s.id !== id)
        return new Response(null, { status: 204 })
      },
      ...extra,
    },
  })
}

test('a section page: header, items, add tiles, chapters as links, previous and next', async () => {
  backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/sections/b')
  expect(await screen.findByTestId('chapter-title')).toHaveValue('Tris')
  expect(screen.getByTestId('chapter-where')).toHaveTextContent('Section 2 sur 2')
  expect(await screen.findByTestId('chapter-class-k1')).toHaveTextContent('Classe A')
  // The breadcrumb: courses > course > this section; and the way back to the outline.
  expect(screen.getByTestId('section-crumbs-item-course')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  expect(screen.getByTestId('section-crumbs-item-current')).toHaveTextContent('Section 2 · Tris')
  expect(screen.getByTestId('section-back')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  // Add tiles, with the copy tile of the owner.
  for (const kind of ['page', 'file', 'video', 'link', 'copy']) expect(screen.getByTestId(`items-b-add-${kind}`)).toBeInTheDocument()
  // Its chapters, as links, with the add and import actions.
  expect(screen.getByTestId('chapter-link-c-open')).toHaveAttribute('href', '/workspace/org-a/courses/c1/sections/c')
  expect(screen.getByTestId('chapter-add')).toBeInTheDocument()
  expect(screen.getByTestId('chapter-import')).toBeInTheDocument()
  expect(screen.getByTestId('chapter-next')).toBeEnabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Previous goes to the section before.
  fireEvent.click(screen.getByTestId('chapter-prev'))
  await waitFor(() => expect(screen.getByTestId('chapter-title')).toHaveValue('Introduction'))
  expect(screen.getByTestId('chapter-prev')).toBeDisabled()
  expect(screen.queryByTestId('chapter-chapters')).toBeInTheDocument()
})

test('a chapter shows its section in the breadcrumb and has no chapters block', async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/sections/c')
  expect(await screen.findByTestId('chapter-title')).toHaveValue('Rapide')
  expect(screen.getByTestId('chapter-where')).toHaveTextContent('Section 2 · Tris')
  expect(screen.getByTestId('section-crumbs-item-section')).toHaveAttribute('href', '/workspace/org-a/courses/c1/sections/b')
  expect(screen.getByTestId('section-crumbs-item-current')).toHaveTextContent('Rapide')
  expect(screen.queryByTestId('chapter-chapters')).not.toBeInTheDocument()
})

test('a section of another course, or a deleted one, is not found with the back link', async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/sections/zzz')
  expect(await screen.findByTestId('section-missing')).toHaveTextContent('Section introuvable')
  expect(screen.getByTestId('section-back')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  expect(screen.queryByTestId('chapter')).not.toBeInTheDocument()
})

test('a course that does not exist is not found', async () => {
  backend(PROF, { 'GET /app/courses/c1': () => apiError(404, 'not_found'), 'GET /app/courses/c1/sections': () => apiError(404, 'not_found') })
  renderApp('/workspace/org-a/courses/c1/sections/a')
  expect(await screen.findByTestId('course-missing')).toBeInTheDocument()
})

test('deleting the open section returns to the outline', async () => {
  const api = backend()
  renderApp('/workspace/org-a/courses/c1/sections/a')
  fireEvent.click(await screen.findByTestId('outline-item-a-delete'))
  expect(await screen.findByTestId('outline-delete-message')).toHaveTextContent('Classe A (UH2)')
  fireEvent.click(screen.getByTestId('outline-delete-submit'))
  expect(await screen.findByTestId('outline')).toBeInTheDocument()
  expect(api.calls('DELETE /app/courses/c1/sections/a')).toHaveLength(1)
  await waitFor(() => expect(screen.queryByTestId('outline-item-a-title')).not.toBeInTheDocument())
})

test('deleting what is already gone says so', async () => {
  backend(PROF, { 'DELETE /app/courses/c1/sections/*': () => apiError(404, 'not_found') })
  renderApp('/workspace/org-a/courses/c1/sections/a')
  fireEvent.click(await screen.findByTestId('outline-item-a-delete'))
  fireEvent.click(await screen.findByTestId('outline-delete-submit'))
  expect(await screen.findByTestId('outline-delete-error')).toHaveTextContent('Déjà supprimé')
})

test('an empty page shows the dashed AI prompt, its button disabled until AI-T02', async () => {
  backend()
  renderApp('/workspace/org-a/courses/c1/sections/a')
  expect(await screen.findByTestId('item-i1-ai-prompt')).toHaveTextContent("Page vide")
  const button = screen.getByTestId('item-i1-ai-generate')
  expect(button).toBeDisabled()
  expect(button).toHaveAttribute('title', 'Bientôt disponible')
})

test('an impersonation reads only: no add, no delete, no rename', async () => {
  backend({ ...PROF, impersonator_id: 'admin-1' })
  renderApp('/workspace/org-a/courses/c1/sections/b')
  expect(await screen.findByTestId('chapter-title')).toHaveTextContent('Tris')
  for (const id of ['items-b-add', 'chapter-add', 'chapter-import', 'outline-item-b-delete', 'chapter-title-input']) expect(screen.queryByTestId(id)).not.toBeInTheDocument()
  expect(screen.getByTestId('chapter-link-c-open')).toBeInTheDocument()
})

test('in Arabic the page is right to left and in Arabic', async () => {
  backend({ ...PROF, locale: 'ar', prefs_saved: true })
  const { container } = renderApp('/workspace/org-a/courses/c1/sections/b')
  expect(await screen.findByTestId('chapter-title')).toBeInTheDocument()
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(within(screen.getByTestId('section-back')).getByText(ar['section.backToOutline'])).toBeInTheDocument()
  expectEveryElementHasTestId(container)
})

test('the item page has the breadcrumb course > section > item', async () => {
  backend()
  const { container } = renderApp('/workspace/org-a/courses/c1/items/i1')
  expect(await screen.findByTestId('item-crumbs-item-item')).toHaveTextContent('Page 1')
  await waitFor(() => expect(screen.getByTestId('item-crumbs-item-chapter')).toHaveAttribute('href', '/workspace/org-a/courses/c1/sections/a'))
  expect(screen.getByTestId('item-crumbs-item-course')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  expectEveryElementHasTestId(container)
})
