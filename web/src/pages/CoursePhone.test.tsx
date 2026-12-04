import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The course content on a phone (UX6-T04, UX6-T08; the default jsdom viewport
// is a phone): the outline is a plain list (no sheet), rows move with up and
// down buttons, and a section's page is one column with a way back.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const S = (id: string, title: string, position: number) => ({ id, parent_id: null, title, position, updated_at: '', items: 1, chapters: [] })

test('the outline is a plain list whose rows move with the buttons, and a section page has a back link', async () => {
  let sections = [S('a', 'Introduction', 0), S('b', 'Tris', 1)]
  const calls: string[][] = []
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections }),
      'GET /app/courses/c1/sections/*/items': () => json(200, { items: [] }),
      'PUT /app/courses/c1/sections/order': (init) => {
        const ids = (JSON.parse(String(init!.body)) as { ids: string[] }).ids
        calls.push(ids)
        sections = ids.map((id, i) => ({ ...sections.find((s) => s.id === id)!, position: i }))
        return json(200, { sections })
      },
    },
  })
  const { container } = renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('outline-item-a-title')).toHaveTextContent('Introduction')
  // No bottom sheet and no bar of the current chapter: the outline is the page.
  expect(screen.queryByTestId('course-outline-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('course-outline-sheet')).not.toBeInTheDocument()
  // Reorder: no drag handle, two buttons; the first cannot go up.
  expect(screen.queryByTestId('outline-item-b-grip-icon')).not.toBeInTheDocument()
  expect(screen.getByTestId('outline-item-a-grip-up')).toBeDisabled()
  fireEvent.click(screen.getByTestId('outline-item-b-grip-up'))
  await waitFor(() => expect(calls).toEqual([['b', 'a']]))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a section page is one column with a back link to the outline', async () => {
  const sections = [S('a', 'Introduction', 0), S('b', 'Tris', 1)]
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections }),
      'GET /app/courses/c1/sections/*/items': () => json(200, { items: [] }),
    },
  })
  const { container } = renderApp('/workspace/org-a/courses/c1/sections/b')
  expect(await screen.findByTestId('chapter-title')).toHaveValue('Tris')
  expect(screen.getByTestId('section-back')).toHaveAttribute('href', '/workspace/org-a/courses/c1')
  expect(within(screen.getByTestId('section-back')).getByTestId('section-back-icon')).toBeInTheDocument()
  expect(screen.queryByTestId('outline')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})
