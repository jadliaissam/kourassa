import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Section } from '../workspace/sections-api'

// The course outline (M2-T02): sections and chapters on the course page.

stubDesktopViewport()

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
      'GET /app/courses/c1/sections/*/items': () => json(200, { items: [] }),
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

const add = async (kind: 'section' | 'chapter', title: string, parent = 's1') => {
  fireEvent.click(screen.getByTestId(kind === 'section' ? 'outline-add-section' : `outline-item-${parent}-add-chapter`))
  fireEvent.change(screen.getByTestId(`outline-add-${kind}-title`), { target: { value: title } })
  fireEvent.click(screen.getByTestId(`outline-add-${kind}-submit`))
  await waitFor(() => expect(screen.queryByTestId(`outline-add-${kind}-form`)).not.toBeInTheDocument())
}

test('the outline: structure only, sections and chapters added, moved with the keyboard and renamed in place', async () => {
  const { calls } = outlineBackend()
  const { container } = renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('outline-empty')).toBeInTheDocument()
  await add('section', 'Introduction')
  await add('section', 'Tris')
  await add('chapter', 'Histoire', 's1')
  expect(within(screen.getByTestId('outline-chapters-s1')).getByTestId('outline-item-s3-title')).toHaveTextContent('Histoire')
  expect(screen.getByTestId('outline-counts')).toHaveTextContent('2 sections · 1 chapitre · 0 contenu')
  // The outline shows no editor, no item card: the content is on the section's page.
  expect(screen.queryByTestId('chapter')).not.toBeInTheDocument()
  expect(screen.queryByTestId('items-s1-area')).not.toBeInTheDocument()
  expect(screen.getByTestId('outline-item-s1-empty')).toHaveTextContent('Vide')
  // Every title and "Ouvrir" links to the page of the section or chapter.
  for (const id of ['s1', 's2', 's3']) {
    expect(screen.getByTestId(`outline-item-${id}-title`)).toHaveAttribute('href', `/workspace/org-a/courses/c1/sections/${id}`)
    expect(screen.getByTestId(`outline-item-${id}-open`)).toHaveAttribute('href', `/workspace/org-a/courses/c1/sections/${id}`)
  }
  // The programme card leads to its page; the syllabus is not edited here.
  expect(screen.getByTestId('syllabus-open')).toHaveAttribute('href', '/workspace/org-a/courses/c1/syllabus')
  expect(screen.getByTestId('syllabus-card-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('syllabus')).not.toBeInTheDocument()
  expect(screen.queryByTestId('course-outline-open')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // "Tris" up with the keyboard on its grip: the order is sent whole, and the focus stays on its grip.
  const grip = screen.getByTestId('outline-item-s2-grip')
  grip.focus()
  fireEvent.keyDown(grip, { key: 'ArrowUp' })
  await waitFor(() => expect(screen.getAllByTestId(/^outline-item-s[12]-title$/).map((e) => e.textContent)).toEqual(['Tris', 'Introduction']))
  expect(JSON.parse(String(calls('PUT /app/courses/c1/sections/order')[0]![1]!.body))).toEqual({ parent_id: null, ids: ['s2', 's1'] })
  await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('outline-item-s2-grip')))

  // Rename in place: saved on blur.
  fireEvent.click(screen.getByTestId('outline-item-s2-rename'))
  const input = screen.getByTestId('outline-item-s2-rename-input')
  fireEvent.change(input, { target: { value: 'Algorithmes de tri' } })
  fireEvent.blur(input)
  await waitFor(() => expect(screen.getByTestId('outline-item-s2-title')).toHaveTextContent('Algorithmes de tri'))
  expect(screen.queryByTestId('outline-item-s2-rename-input')).not.toBeInTheDocument()
})

test('a drop reorders the siblings, and only inside their own list', async () => {
  const { calls } = outlineBackend()
  renderApp('/workspace/org-a/courses/c1')
  await screen.findByTestId('outline-empty')
  await add('section', 'A')
  await add('section', 'B')
  const data: Record<string, string> = {}
  const dataTransfer = { types: ['text/plain'], effectAllowed: '', dropEffect: '', setData: (k: string, v: string) => (data[k] = v), setDragImage: () => {} }
  const rowB = screen.getByTestId('outline-item-s2')
  fireEvent.dragStart(screen.getByTestId('outline-item-s2-grip'), { dataTransfer })
  // Dropped on the upper half of A: before it.
  rowB.getBoundingClientRect = () => ({ top: 0, height: 10 }) as DOMRect
  const rowA = screen.getByTestId('outline-item-s1')
  rowA.getBoundingClientRect = () => ({ top: 0, height: 10 }) as DOMRect
  fireEvent.dragOver(rowA, { dataTransfer, clientY: 1 })
  expect(rowA).toHaveAttribute('data-drop', 'before')
  fireEvent.drop(rowA, { dataTransfer, clientY: 1 })
  await waitFor(() => expect(JSON.parse(String(calls('PUT /app/courses/c1/sections/order')[0]![1]!.body))).toEqual({ parent_id: null, ids: ['s2', 's1'] }))
  await waitFor(() => expect(screen.getAllByTestId(/^outline-item-s[12]-title$/).map((e) => e.textContent)).toEqual(['B', 'A']))
})

test('a stale order refetches the outline', async () => {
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
      'GET /app/courses/c1/sections/*/items': () => json(200, { items: [] }),
      'PUT /app/courses/c1/sections/order': () => apiError(400, 'invalid_order'),
      'DELETE /app/courses/c1/sections/*': () => apiError(404, 'not_found'),
    },
  })
  renderApp('/workspace/org-a/courses/c1')
  const grip = await screen.findByTestId('outline-item-b-grip')
  fireEvent.keyDown(grip, { key: 'ArrowUp' })
  expect(await screen.findByTestId('outline-move-error')).toHaveTextContent('Le plan a changé')
  await waitFor(() => expect(calls('GET /app/courses/c1/sections').length).toBeGreaterThan(1))

})

test('copy from another course: pick a course, tick a section (its chapters with it) and a chapter alone, copy', async () => {
  const source: Section[] = [
    { id: 'x', parent_id: null, title: 'Tris', items: 2, position: 0, updated_at: '', chapters: [{ id: 'x1', parent_id: 'x', title: 'Rapide', items: 1, position: 0, updated_at: '' }] },
    { id: 'y', parent_id: null, title: 'Graphes', items: 0, position: 1, updated_at: '', chapters: [{ id: 'y1', parent_id: 'y', title: 'Parcours', items: 3, position: 0, updated_at: '' }] },
  ]
  let target: Section[] = []
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses': () => json(200, { courses: [COURSE, { ...COURSE, id: 'c2', title: 'Algo 1' }], next: '' }),
      'GET /app/courses/c1/sections': () => json(200, { sections: target }),
      'GET /app/courses/c2/sections': () => json(200, { sections: source }),
      'POST /app/courses/c1/sections/copy': () => {
        target = [
          { ...source[0]!, id: 'n1', chapters: [{ ...source[0]!.chapters![0]!, id: 'n2', parent_id: 'n1' }] },
          { ...source[1]!.chapters![0]!, id: 'n3', parent_id: null, position: 1, chapters: [] },
        ]
        return json(200, { sections: target, copied: { sections: 2, chapters: 1, items: 6, files: 1 } })
      },
    },
  })
  renderApp('/workspace/org-a/courses/c1')
  fireEvent.click(await screen.findByTestId('outline-copy'))
  const select = await screen.findByTestId('copy-sections-source')
  // The current course is not offered.
  expect(screen.queryByTestId('copy-sections-source-option-c1')).not.toBeInTheDocument()
  expect(screen.getByTestId('copy-sections-submit')).toBeDisabled()
  fireEvent.change(select, { target: { value: 'c2' } })
  fireEvent.click(await screen.findByTestId('copy-sections-section-x'))
  // A ticked section takes its chapters.
  expect(screen.getByTestId('copy-sections-chapter-x1')).toBeChecked()
  expect(screen.getByTestId('copy-sections-chapter-x1')).toBeDisabled()
  fireEvent.click(screen.getByTestId('copy-sections-chapter-y1'))
  expect(screen.getByTestId('copy-sections-section-y')).not.toBeChecked()
  expectEveryElementHasTestId(screen.getByTestId('copy-sections'))
  fireEvent.click(screen.getByTestId('copy-sections-submit'))
  expect(await screen.findByTestId('outline-item-n3-title')).toHaveTextContent('Parcours')
  expect(JSON.parse(String(calls('POST /app/courses/c1/sections/copy')[0]![1]!.body))).toEqual({ source_id: 'c2', section_ids: ['x', 'y1'] })
  expect(screen.getByTestId('outline-item-n2-title')).toHaveTextContent('Rapide')
  await waitFor(() => expect(screen.queryByTestId('copy-sections-panel')).not.toBeInTheDocument())
})

test('a copy refused past the bounds says so', async () => {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses': () => json(200, { courses: [{ ...COURSE, id: 'c2', title: 'Algo 1' }], next: '' }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [] }),
      'GET /app/courses/c2/sections': () => json(200, { sections: [{ id: 'x', parent_id: null, title: 'Tris', items: 0, position: 0, updated_at: '', chapters: [] }] }),
      'POST /app/courses/c1/sections/copy': () => apiError(400, 'too_large'),
    },
  })
  renderApp('/workspace/org-a/courses/c1')
  fireEvent.click(await screen.findByTestId('outline-copy'))
  fireEvent.change(await screen.findByTestId('copy-sections-source'), { target: { value: 'c2' } })
  fireEvent.click(await screen.findByTestId('copy-sections-section-x'))
  fireEvent.click(screen.getByTestId('copy-sections-submit'))
  expect(await screen.findByTestId('copy-sections-error')).toHaveTextContent('Trop à copier')
})

test('the copy dialog: over 100 picked is held back, cannot be closed while copying, and a gone file says so', async () => {
  const chapters: Section[] = Array.from({ length: 100 }, (_, i) => ({ id: `x${i}`, parent_id: 'x', title: `C${i}`, items: 0, position: i, updated_at: '' }))
  let answer: (r: Response) => void = () => {}
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses': () => json(200, { courses: [{ ...COURSE, id: 'c2', title: 'Algo 1' }], next: '' }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [] }),
      'GET /app/courses/c2/sections': () =>
        json(200, {
          sections: [
            { id: 'x', parent_id: null, title: 'Gros', items: 0, position: 0, updated_at: '', chapters },
            { id: 'y', parent_id: null, title: 'Petit', items: 0, position: 1, updated_at: '', chapters: [] },
          ],
        }),
      'POST /app/courses/c1/sections/copy': () => new Promise<Response>((resolve) => (answer = resolve)),
    },
  })
  renderApp('/workspace/org-a/courses/c1')
  fireEvent.click(await screen.findByTestId('outline-copy'))
  fireEvent.change(await screen.findByTestId('copy-sections-source'), { target: { value: 'c2' } })
  // The section and its 100 chapters: 101, over the cap.
  fireEvent.click(await screen.findByTestId('copy-sections-section-x'))
  expect(screen.getByTestId('copy-sections-too-many')).toHaveTextContent('101 sections et chapitres choisis')
  expect(screen.getByTestId('copy-sections-submit')).toBeDisabled()
  fireEvent.click(screen.getByTestId('copy-sections-section-x'))
  fireEvent.click(screen.getByTestId('copy-sections-section-y'))
  expect(screen.queryByTestId('copy-sections-too-many')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('copy-sections-submit'))
  await waitFor(() => expect(screen.getByTestId('copy-sections-cancel')).toBeDisabled())
  expect(screen.getByTestId('copy-sections-close')).toBeDisabled()
  const sourceReads = calls('GET /app/courses/c2/sections').length
  answer(apiError(409, 'file_gone'))
  expect(await screen.findByTestId('copy-sections-error')).toHaveTextContent("n'est plus disponible")
  // Both outlines are read again.
  await waitFor(() => expect(calls('GET /app/courses/c2/sections').length).toBeGreaterThan(sourceReads))
  expect(screen.getByTestId('copy-sections-cancel')).toBeEnabled()
})
