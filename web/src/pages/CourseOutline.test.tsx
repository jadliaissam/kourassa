import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Section } from '../workspace/sections-api'

// The course outline (M2-T02): sections and chapters on the course page.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }

function outlineBackend() {
  let rows: Section[] = []
  let n = 0
  const tree = () =>
    rows
      .filter((r) => r.parent_id === null)
      .sort((a, b) => a.position - b.position)
      .map((s) => ({ ...s, chapters: rows.filter((r) => r.parent_id === s.id).sort((a, b) => a.position - b.position) }))
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections: tree() }),
      'POST /app/courses/c1/sections': (init) => {
        const b = JSON.parse(String(init!.body)) as { title: string; parent_id?: string }
        if (!b.title.trim()) return apiError(400, 'invalid_title')
        const parent = b.parent_id ?? null
        const s: Section = { id: `s${++n}`, parent_id: parent, title: b.title.trim(), items: 0, position: rows.filter((r) => r.parent_id === parent).length, updated_at: '' }
        rows.push(s)
        return json(201, { section: s })
      },
      'PUT /app/courses/c1/sections/order': (init) => {
        const b = JSON.parse(String(init!.body)) as { ids: string[] }
        b.ids.forEach((id, i) => (rows.find((r) => r.id === id)!.position = i))
        return json(200, { sections: tree() })
      },
      'PUT /app/courses/c1/sections/*': (init, url) => {
        const s = rows.find((r) => r.id === url.pathname.split('/').pop())!
        s.title = (JSON.parse(String(init!.body)) as { title: string }).title
        return json(200, { section: s })
      },
      'DELETE /app/courses/c1/sections/*': (_init, url) => {
        const id = url.pathname.split('/').pop()!
        rows = rows.filter((r) => r.id !== id && r.parent_id !== id)
        return new Response(null, { status: 204 })
      },
    },
  })
  return api
}

const add = async (form: string, title: string) => {
  fireEvent.change(screen.getByTestId(`${form}-title`), { target: { value: title } })
  fireEvent.click(screen.getByTestId(`${form}-submit`))
  await waitFor(() => expect(screen.getByTestId(`${form}-title`)).toHaveValue(''))
}

test('the outline: sections and chapters added, moved with the keyboard, renamed and deleted', async () => {
  const { calls } = outlineBackend()
  const { container } = renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('outline-empty')).toBeInTheDocument()
  await add('outline-add-section', 'Introduction')
  await add('outline-add-section', 'Tris')
  await add('outline-add-chapter-s1', 'Histoire')
  expect(within(screen.getByTestId('outline-chapters-s1')).getByTestId('outline-item-s3-title')).toHaveTextContent('Histoire')
  expect(screen.getByTestId('outline-item-s1-up')).toBeDisabled()
  expect(screen.getByTestId('outline-item-s2-down')).toBeDisabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // "Tris" up: the order is sent whole, and the focus stays on its row.
  screen.getByTestId('outline-item-s2-up').focus()
  fireEvent.click(screen.getByTestId('outline-item-s2-up'))
  await waitFor(() => expect(screen.getAllByTestId(/^outline-item-s[12]-title$/).map((e) => e.textContent)).toEqual(['Tris', 'Introduction']))
  expect(JSON.parse(String(calls('PUT /app/courses/c1/sections/order')[0]![1]!.body))).toEqual({ parent_id: null, ids: ['s2', 's1'] })
  await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('outline-item-s2-down')))

  // Rename in place.
  fireEvent.click(screen.getByTestId('outline-item-s2-edit'))
  fireEvent.change(screen.getByTestId('outline-item-s2-title-input'), { target: { value: 'Algorithmes de tri' } })
  fireEvent.click(screen.getByTestId('outline-item-s2-rename-save'))
  expect(await screen.findByTestId('outline-item-s2-title')).toHaveTextContent('Algorithmes de tri')

  // Delete "Introduction" and its chapter, after a confirmation that says so.
  fireEvent.click(screen.getByTestId('outline-item-s1-delete'))
  expect(await screen.findByTestId('outline-delete-message')).toHaveTextContent('Son chapitre et son contenu seront supprimés aussi.')
  fireEvent.click(screen.getByTestId('outline-delete-submit'))
  await waitFor(() => expect(screen.queryByTestId('outline-section-s1')).not.toBeInTheDocument())
  expect(screen.getByTestId('outline-section-s2')).toBeInTheDocument()
})

test('a stale order refetches the outline; deleting what is already gone says so', async () => {
  const sections: Section[] = [
    { id: 'a', parent_id: null, title: 'A', items: 0, position: 0, updated_at: '', chapters: [] },
    { id: 'b', parent_id: null, title: 'B', items: 0, position: 1, updated_at: '', chapters: [] },
  ]
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections }),
      'PUT /app/courses/c1/sections/order': () => apiError(400, 'invalid_order'),
      'DELETE /app/courses/c1/sections/*': () => apiError(404, 'not_found'),
    },
  })
  renderApp('/workspace/org-a/courses/c1')
  fireEvent.click(await screen.findByTestId('outline-item-b-up'))
  expect(await screen.findByTestId('outline-item-b-error')).toHaveTextContent('Le plan a changé')
  await waitFor(() => expect(calls('GET /app/courses/c1/sections').length).toBeGreaterThan(1))

  fireEvent.click(screen.getByTestId('outline-item-a-delete'))
  fireEvent.click(await screen.findByTestId('outline-delete-submit'))
  expect(await screen.findByTestId('outline-delete-error')).toHaveTextContent('Déjà supprimé')
})
