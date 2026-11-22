import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The course content on a phone (UX6-T04; the default jsdom viewport is a phone):
// the outline is a sheet opened from the current chapter, and rows move with
// up and down buttons.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const S = (id: string, title: string, position: number) => ({ id, parent_id: null, title, position, updated_at: '', items: 1, chapters: [] })

test('the outline opens as a sheet, picking a chapter closes it, and sections move with the buttons', async () => {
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
  const open = await screen.findByTestId('course-outline-open')
  expect(screen.queryByTestId('outline')).not.toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('course-outline-open-current')).toHaveTextContent('Introduction'))
  fireEvent.click(open)
  const sheet = await screen.findByTestId('course-outline-sheet')
  fireEvent.click(within(sheet).getByTestId('outline-item-b-select'))
  await waitFor(() => expect(screen.getByTestId('course-outline-open-current')).toHaveTextContent('Tris'))
  expect(screen.getByTestId('chapter-title')).toHaveValue('Tris')
  // Reorder: no drag handle, two buttons; the first cannot go up.
  fireEvent.click(screen.getByTestId('course-outline-open'))
  expect(screen.queryByTestId('outline-item-b-grip-icon')).not.toBeInTheDocument()
  expect(screen.getByTestId('outline-item-a-grip-up')).toBeDisabled()
  fireEvent.click(screen.getByTestId('outline-item-b-grip-up'))
  await waitFor(() => expect(calls).toEqual([['b', 'a']]))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})
