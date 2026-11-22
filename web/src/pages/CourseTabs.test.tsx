import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The course tabs and their counters, and the linked classes (UX6-T04).

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '', question_count: 24, class_count: 2 }
const CLASSES = [
  { id: 'k1', org_id: 'org-a', org_name: 'UH2', title: 'L3 Info', semester_label: 'S5', students: 31, archived: false },
  { id: 'k2', org_id: 'org-b', org_name: 'ENSA', title: 'L3 GI', semester_label: 'S6', students: 1, archived: true },
]

function backend(course: object = COURSE, classes = CLASSES) {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [] }),
      'GET /app/courses/c1/classes': () => json(200, { classes }),
      'GET /app/courses/c1/questions*': () => json(200, { questions: [], tags: [], next: '' }),
    },
  })
}

test('the tabs count the bank and the linked classes, and the subtitle says how many classes use the course', async () => {
  backend()
  const { container } = renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('course-tabs-tab-questions-badge')).toHaveTextContent('24')
  expect(screen.getByTestId('course-tabs-tab-classes-badge')).toHaveTextContent('2')
  expect(screen.getByTestId('course-header')).toHaveTextContent('utilisé par 2 classes')
  fireEvent.click(screen.getByTestId('course-tabs-tab-classes'))
  const list = await screen.findByTestId('course-classes-list')
  expect(within(list).getByTestId('course-class-k1-title')).toHaveTextContent('L3 Info')
  expect(within(list).getByTestId('course-class-k1-semester')).toHaveTextContent('S5 · UH2')
  expect(within(list).getByTestId('course-class-k1-students')).toHaveTextContent('31 étudiants')
  expect(within(list).getByTestId('course-class-k2-archived')).toBeInTheDocument()
  expect(screen.getByTestId('course-class-k2-link')).toHaveAttribute('href', '/workspace/org-b/classes/k2')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a course no class uses says so; a collaborator has no classes tab and no count', async () => {
  backend({ ...COURSE, class_count: 0 }, [])
  const view = renderApp('/workspace/org-a/courses/c1?tab=classes')
  expect(await screen.findByTestId('course-classes-empty')).toBeInTheDocument()
  expect(screen.getByTestId('course-header')).not.toHaveTextContent('utilisé par')
  view.unmount()
  backend({ ...COURSE, access: 'edit', owner: { id: 'p2', display_name: 'Colleague' }, class_count: undefined })
  renderApp('/workspace/org-a/courses/c1')
  expect(await screen.findByTestId('course-tabs-tab-questions-badge')).toHaveTextContent('24')
  expect(screen.queryByTestId('course-tabs-tab-classes')).not.toBeInTheDocument()
})

test('a failing classes read shows an error in the tab', async () => {
  const api = backend()
  void api
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/sections': () => json(200, { sections: [] }),
      'GET /app/courses/c1/classes': () => apiError(500, 'internal'),
    },
  })
  renderApp('/workspace/org-a/courses/c1?tab=classes')
  await waitFor(() => expect(screen.getByTestId('course-classes-error')).toBeInTheDocument())
})
