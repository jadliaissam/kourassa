import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The student app shell (M1-T06): Classes · Grades · Me, the classes home
// and the student's class page.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const TD2 = { id: 'g1', kind: 'td' as const, name: 'TD2' }
const ACTIVE = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [TD2] }
const PENDING = { member_id: 'm2', class_id: 'k2', title: 'L2 Réseaux', professor_name: 'Omar Prof', status: 'pending', joined_at: '2026-10-31T11:00:00Z', groups: [], read_only: false }

test('the classes home: cards with group and status open the class page; the tabs lead to Grades and Me', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [ACTIVE, PENDING] }),
      'GET /app/me/classes/k1': () => json(200, { class: ACTIVE }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
  const { container } = renderApp('/home')
  expect(await screen.findByTestId('home-class-title-k1')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('home-header-title')).toHaveTextContent('Mes classes')
  expect(screen.getByTestId('home-class-groups-k1-g1')).toHaveTextContent('TD TD2')
  expect(screen.getByTestId('home-class-groups-k1-g1')).toHaveAttribute('title', 'TD')
  expect(screen.queryByTestId('home-class-groups-k2')).not.toBeInTheDocument()
  expect(screen.getByTestId('home-class-status-k2')).toHaveTextContent('En attente')
  expect(screen.getByTestId('home-join')).toHaveAttribute('href', '/join')
  // Tabs in the bar (phones) and the sidebar (laptops), Classes current.
  const bar = screen.getByTestId('home-shell-tabbar')
  expect(within(bar).getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual(['/home', '/home/grades', '/account'])
  expect(screen.getByTestId('home-shell-tabbar-item-classes')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('home-shell-sidebar-nav-item-grades')).toBeInTheDocument()
  expect(screen.queryByTestId('home-shell-menu')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('home-class-link-k1'))
  expect(await screen.findByTestId('student-class-header-title')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('student-class-header-description')).toHaveTextContent('Nadia Prof')
  expect(screen.getByTestId('student-class-groups-g1')).toHaveTextContent('TD2')
  // One heading per section; no nested empty-state headings.
  expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual(['Présence', 'Supports', 'Notes'])
  expect(screen.getByTestId('student-class-section-attendance-title')).toHaveTextContent('Présence')
  expect(screen.getByTestId('student-class-shell-tabbar-item-classes')).toHaveAttribute('aria-current', 'page')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-class-shell-tabbar-item-grades'))
  expect(await screen.findByTestId('grades-empty-title')).toHaveTextContent('Pas encore de notes')
  expect(screen.getByTestId('grades-shell-tabbar-item-grades')).toHaveAttribute('aria-current', 'page')

  // Me is the account page, in the student shell.
  fireEvent.click(screen.getByTestId('grades-shell-tabbar-item-me'))
  expect(await screen.findByTestId('account-header')).toBeInTheDocument()
  expect(screen.getByTestId('account-shell-tabbar-item-me')).toHaveAttribute('aria-current', 'page')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a pending class shows only its header and a note; a class that is not theirs is not found', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k2': () => json(200, { class: PENDING }),
      'GET /app/me/classes/zz': () => apiError(404, 'not_found'),
    },
  })
  const { unmount } = renderApp('/home/classes/k2')
  expect(await screen.findByTestId('student-class-pending')).toHaveTextContent('attend la validation')
  expect(screen.getByTestId('student-class-status')).toHaveTextContent('En attente')
  expect(screen.queryByTestId('student-class-sections')).not.toBeInTheDocument()
  unmount()

  renderApp('/home/classes/zz')
  expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent('Classe introuvable')
  expect(screen.getByTestId('student-class-back')).toHaveAttribute('href', '/home')
})

test('removed while on the class page: it turns into "not found" live', async () => {
  let removed = false
  fakeApi({
    account: STUDENT,
    routes: { 'GET /app/me/classes/k1': () => (removed ? apiError(404, 'not_found') : json(200, { class: ACTIVE })) },
  })
  const { sockets } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-class-sections')).toBeInTheDocument()
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:s1', 'class:k1']))
  removed = true
  act(() => sockets.last.receive({ type: 'membership.changed', topic: 'user:s1', seq: 1, data: { class: 'k1', status: 'removed' } }))
  expect(await screen.findByTestId('student-class-missing')).toBeInTheDocument()
})

test('Arabic: the shell is right-to-left and the tabs are translated', async () => {
  fakeApi({ account: STUDENT, routes: { 'GET /app/me/classes': () => json(200, { classes: [] }) } })
  renderApp('/home')
  expect(await screen.findByTestId('home-classes-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  // The bar is a flow-column grid: RTL mirrors it, Classes at the right.
  expect(screen.getByTestId('home-shell-tabbar')).toHaveClass('grid-flow-col')
  expect(screen.getByTestId('home-shell-tabbar-item-grades')).toHaveTextContent('النقط')
  expect(screen.getByTestId('home-shell-tabbar-item-me')).toHaveTextContent('أنا')
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  expect(document.documentElement).toHaveAttribute('dir', 'ltr')
})

test('a professor on the account page keeps the professor shell', async () => {
  fakeApi({ account: PROFESSOR, routes: { 'GET /app/me/sessions': () => json(200, { sessions: [] }) } })
  renderApp('/account')
  expect(await screen.findByTestId('account-header')).toBeInTheDocument()
  expect(screen.queryByTestId('account-shell-tabbar')).not.toBeInTheDocument()
  expect(screen.getByTestId('account-shell-menu')).toBeInTheDocument()
})

test("the class page shows the course syllabus, rendered (M2-T01)", async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: { ...ACTIVE, read_only: false } }),
      'GET /app/me/classes/k1/syllabus': () =>
        json(200, { syllabus: { course_title: 'Algo', syllabus_md: '## Semaine 1\n\n[Moodle](https://moodle.test) <script>alert(1)</script>', updated_at: '' } }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
    },
  })
  const { container } = renderApp('/home/classes/k1')
  const content = await screen.findByTestId('student-class-syllabus-content')
  expect(content.querySelector('h2')).toHaveTextContent('Semaine 1')
  expect(content.querySelector('a')).toHaveAttribute('rel', 'noopener noreferrer')
  expect(content.querySelector('script')).toBeNull()
  expectEveryElementHasTestId(container)
})
