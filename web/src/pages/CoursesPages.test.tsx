import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Course } from '../workspace/courses-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }]

const course = (over: Partial<Course> & Pick<Course, 'id' | 'title'>): Course => ({
  description: '', language: 'fr', created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z', ...over,
})

function coursesBackend(initial: Course[]) {
  const courses = structuredClone(initial)
  const bodies: unknown[] = []
  let n = 0
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/courses': (_init, url) => {
        // Two per page, to exercise "load more".
        const start = Number(url.searchParams.get('cursor') ?? 0)
        return json(200, { courses: courses.slice(start, start + 2), next: start + 2 < courses.length ? String(start + 2) : '' })
      },
      'POST /app/courses': (init) => {
        const b = JSON.parse(String(init!.body)) as Course
        bodies.push(b)
        if (!b.title.trim()) return apiError(400, 'invalid_title')
        const c = course({ ...b, id: `c${++n}` })
        courses.unshift(c)
        return json(201, { course: c })
      },
      'GET /app/courses/*': (_init, url) => {
        const c = courses.find((x) => x.id === url.pathname.split('/')[3])
        return c ? json(200, { course: c }) : apiError(404, 'not_found')
      },
      'PUT /app/courses/*': (init, url) => {
        const c = courses.find((x) => x.id === url.pathname.split('/')[3])!
        Object.assign(c, JSON.parse(String(init!.body)), { updated_at: '2026-10-30T11:00:00Z' })
        return json(200, { course: c })
      },
    },
  })
  return { courses, bodies, calls }
}

test('the courses list pages, and a new course returns to the list', async () => {
  coursesBackend([course({ id: 'a', title: 'Algorithmique' }), course({ id: 'b', title: 'Bases de données', language: 'ar' }), course({ id: 'c', title: 'Compilation' })])
  const { container } = renderApp('/workspace/org-a/courses')
  expect(await screen.findByTestId('courses-link-a')).toHaveTextContent('Algorithmique')
  expect(screen.getByTestId('courses-language-b')).toHaveTextContent('Arabe')
  expect(screen.queryByTestId('courses-link-c')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('courses-load-more'))
  expect(await screen.findByTestId('courses-link-c')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('courses-new'))
  // The teaching language starts at the interface's.
  expect(await screen.findByTestId('course-new-language')).toHaveValue('fr')
  // Spaces pass the browser's required check; the server refuses them.
  fireEvent.change(screen.getByTestId('course-new-title'), { target: { value: '   ' } })
  fireEvent.click(screen.getByTestId('course-create-submit'))
  expect(await screen.findByTestId('course-new-title-error')).toHaveTextContent('Un titre de 1 à 200 caractères')

  fireEvent.change(screen.getByTestId('course-new-title'), { target: { value: 'Réseaux' } })
  fireEvent.change(screen.getByTestId('course-new-language'), { target: { value: 'en' } })
  fireEvent.click(screen.getByTestId('course-create-submit'))
  expect(await screen.findByText('Cours créé.')).toBeInTheDocument()
  expect(await screen.findByTestId('courses-link-c1')).toHaveTextContent('Réseaux')
  expect(screen.queryByTestId('course-new-title')).not.toBeInTheDocument()
  expect(screen.getByTestId('courses-header')).toBeInTheDocument()
})

test('editing a course stays on its page; an unknown course says so', async () => {
  const { bodies, calls } = coursesBackend([course({ id: 'a', title: 'Algo', description: 'Tri' })])
  renderApp('/workspace/org-a/courses/a')
  expect(await screen.findByTestId('course-header')).toHaveTextContent('Algo')
  expect(screen.getByTestId('course-save')).toBeDisabled()

  fireEvent.change(screen.getByTestId('course-title'), { target: { value: 'Algorithmique' } })
  fireEvent.change(screen.getByTestId('course-description'), { target: { value: 'Tri et graphes' } })
  fireEvent.click(screen.getByTestId('course-save'))
  expect(await screen.findByText('Cours enregistré.')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('course-header')).toHaveTextContent('Algorithmique'))
  expect(screen.getByTestId('course-save')).toBeDisabled()
  expect(calls('PUT /app/courses/a')).toHaveLength(1)
  expect(bodies).toEqual([])

  fireEvent.click(screen.getByTestId('course-back'))
  expect(await screen.findByTestId('courses-link-a')).toHaveTextContent('Algorithmique')
})

test('a course that is not mine is a not-found message', async () => {
  coursesBackend([])
  renderApp('/workspace/org-a/courses/nope')
  expect(await screen.findByTestId('course-missing')).toHaveTextContent("Ce cours n'existe pas")
})

test('a server error on the course page is not a not-found message', async () => {
  fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': () => json(200, { orgs: ORGS }), 'GET /app/courses/*': () => apiError(500, 'internal') } })
  renderApp('/workspace/org-a/courses/a')
  expect(await screen.findByTestId('course-error')).toBeInTheDocument()
  expect(screen.queryByTestId('course-missing')).not.toBeInTheDocument()
})
