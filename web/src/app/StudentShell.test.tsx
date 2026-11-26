import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { expect, test } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'

// The student navigation (PX-T07): Projects and PhD only for a student who has
// one, never hidden on their own pages, read once and again on a notification.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amal@etu.ma', display_name: 'Amal Alami' }

const WITHOUT = ['/home', '/home/grades', '/home/calendar', '/account']

const project = {
  id: 'p1',
  title: 'Projet',
  kind: 'pfe',
  state: 'active',
  supervisor_name: 'Nadia Prof',
  read_only: false,
}
const phd = { id: 'd1', title: 'Thèse', state: 'active', supervisor_name: 'Nadia Prof', enrollment_year: 2025, laboratory: '', specialty: '', read_only: false }

const hrefs = (testId: string) =>
  within(screen.getByTestId(testId))
    .getAllByRole('link')
    .map((a) => a.getAttribute('href'))

function api(lists: { projects?: () => Response; phds?: () => Response } = {}) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [] }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/projects': lists.projects ?? (() => json(200, { projects: [], next: '' })),
      'GET /app/me/phd': lists.phds ?? (() => json(200, { phds: [], next: '' })),
    },
  })
}

const calls = (fetchMock: ReturnType<typeof fakeApi>['fetchMock'], path: string) =>
  fetchMock.mock.calls.filter(([input]) => new URL(String(input), 'http://localhost').pathname === path).length

test('a student with no project and no PhD record has neither tab; a direct URL shows the tab of that page only', async () => {
  const { fetchMock } = api()
  const { app } = renderApp('/home')
  await screen.findByTestId('home-header-title')
  await waitFor(() => expect(calls(fetchMock, '/app/me/phd')).toBe(1))
  expect(hrefs('home-shell-tabbar')).toEqual(WITHOUT)
  expect(hrefs('home-shell-rail')).toEqual(WITHOUT)

  await act(() => app.router.navigate({ to: '/home/projects' }))
  expect(await screen.findByTestId('student-projects-empty')).toBeInTheDocument()
  expect(hrefs('student-projects-shell-tabbar')).toEqual(['/home', '/home/grades', '/home/calendar', '/home/projects', '/account'])

  await act(() => app.router.navigate({ to: '/home/phd' }))
  expect(await screen.findByTestId('student-phd-empty')).toBeInTheDocument()
  expect(hrefs('student-phd-shell-tabbar')).toEqual(['/home', '/home/grades', '/home/calendar', '/home/phd', '/account'])
})

test('each tab shows with its own records, and changing page does not read the lists again', async () => {
  const { fetchMock } = api({
    projects: () => json(200, { projects: [project], next: '' }),
    phds: () => json(200, { phds: [phd], next: '' }),
  })
  renderApp('/home')
  await screen.findByTestId('home-shell-tabbar-item-projects')
  await screen.findByTestId('home-shell-tabbar-item-phd')
  expect(hrefs('home-shell-tabbar')).toEqual(['/home', '/home/grades', '/home/calendar', '/home/projects', '/home/phd', '/account'])

  fireEvent.click(screen.getByTestId('home-shell-tabbar-item-me'))
  await screen.findByTestId('account-shell')
  // At once, from the cache.
  expect(screen.getByTestId('account-shell-tabbar-item-projects')).toBeInTheDocument()
  expect(screen.getByTestId('account-shell-tabbar-item-phd')).toBeInTheDocument()
  expect(calls(fetchMock, '/app/me/projects')).toBe(1)
  expect(calls(fetchMock, '/app/me/phd')).toBe(1)
})

test('a failed read hides the tabs, is not tried again on every page, and never hides the current one', async () => {
  const { fetchMock } = api({ projects: () => apiError(500, 'internal'), phds: () => apiError(500, 'internal') })
  const { app } = renderApp('/home')
  await screen.findByTestId('home-header-title')
  await waitFor(() => expect(calls(fetchMock, '/app/me/phd')).toBe(1))
  fireEvent.click(screen.getByTestId('home-shell-tabbar-item-me'))
  await screen.findByTestId('account-shell')
  expect(hrefs('account-shell-tabbar')).toEqual(WITHOUT)
  expect(calls(fetchMock, '/app/me/projects')).toBe(1)
  expect(calls(fetchMock, '/app/me/phd')).toBe(1)

  await act(() => app.router.navigate({ to: '/home/projects' }))
  expect(await screen.findByTestId('student-projects-error')).toBeInTheDocument()
  expect(screen.getByTestId('student-projects-shell-tabbar-item-projects')).toHaveAttribute('aria-current', 'page')
})

test('a project or PhD notification reads the list again and brings the tab', async () => {
  let linked = false
  api({
    projects: () => json(200, { projects: linked ? [project] : [], next: '' }),
    phds: () => json(200, { phds: linked ? [phd] : [], next: '' }),
  })
  const { sockets } = renderApp('/home')
  await screen.findByTestId('home-header-title')
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:s1']))
  expect(screen.queryByTestId('home-shell-tabbar-item-projects')).not.toBeInTheDocument()

  linked = true
  act(() => sockets.last.receive({ type: 'notification.created', topic: 'user:s1', seq: 1, data: { kind: 'project.milestone_created' } }))
  expect(await screen.findByTestId('home-shell-tabbar-item-projects')).toBeInTheDocument()
  act(() => sockets.last.receive({ type: 'notification.created', topic: 'user:s1', seq: 2, data: { kind: 'phd.stage' } }))
  expect(await screen.findByTestId('home-shell-tabbar-item-phd')).toBeInTheDocument()
})
