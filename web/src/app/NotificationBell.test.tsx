import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, fakeApi, json, apiError } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Notification } from './notifications-api'

// The bell (M7-T01b): count, panel, sentences per kind (fr/ar), links, read
// state, live refresh, impersonation, the admin without a bell.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const at = (min: number) => new Date(Date.now() - min * 60_000).toISOString()
const n = (id: string, kind: string, over: Partial<Notification> = {}): Notification => ({
  id,
  kind,
  class_id: 'k1',
  payload: { class: 'k1', class_title: 'L3 Info' },
  created_at: at(5),
  read_at: null,
  ...over,
})

const BELL = 'home-shell-topbar-bell'

function setup(account: Account, { unread = 2, pages = [[n('n1', 'grades.published'), n('n2', 'join.approved')]] as Notification[][] } = {}) {
  const state = { unread, pages }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/*/grades': () => json(200, { rules: { scale: 20, pass_mark: 10, rattrapage_rule: 'best_of_two', final_rounding: 0.5 }, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: at(0) }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'C', syllabus_md: '', updated_at: at(0) } }),
      'GET /app/notifications/unread-count': () => json(200, { unread: state.unread }),
      'GET /app/notifications': (_init, url) => {
        const before = url.searchParams.get('before')
        const i = before ? Number(before) : 0
        return json(200, { notifications: state.pages[i] ?? [], next: i + 1 < state.pages.length ? String(i + 1) : '' })
      },
      'POST /app/notifications/*/read': () => {
        state.unread = Math.max(0, state.unread - 1)
        return json(200, { marked: 1 })
      },
      // A professor's absence alert names the student from the class's members (M7-T07).
      'GET /app/classes/k1/members/*': (_init, url) =>
        url.pathname.endsWith('/m1') ? json(200, { member: { member_id: 'm1', name: 'Yassine Alami', groups: [] } }) : apiError(404, 'not_found'),
      'POST /app/notifications/read-all': () => {
        state.unread = 0
        return json(200, { marked: 2 })
      },
    },
  })
  return { ...api, state }
}

test('unread: a dot on the bell, the count in its accessible name', async () => {
  setup(STUDENT, { unread: 3 })
  renderApp('/home')
  const bell = await screen.findByTestId(BELL)
  const dot = await screen.findByTestId(`${BELL}-badge`)
  // Main's dot: no number drawn, it is decorative; the name says the count.
  expect(dot).toHaveTextContent('')
  expect(dot).toHaveAttribute('aria-hidden', 'true')
  expect(dot).toHaveClass('bg-danger', 'size-2')
  expect(bell).toHaveAccessibleName('Notifications, 3 non lues')
  expect(bell).toHaveAttribute('aria-expanded', 'false')
})

test('more than 99 and the empty state', async () => {
  setup(STUDENT, { unread: 100, pages: [[]] })
  renderApp('/home')
  expect(await screen.findByTestId(`${BELL}-badge`)).toBeInTheDocument()
  expect(screen.getByTestId(BELL)).toHaveAccessibleName('Notifications, plus de 99 non lues')
  fireEvent.click(screen.getByTestId(BELL))
  expect(await screen.findByTestId(`${BELL}-empty-title`)).toHaveTextContent('Aucune notification')
})

test('no unread: no badge, a plain name', async () => {
  setup(STUDENT, { unread: 0 })
  renderApp('/home')
  const bell = await screen.findByTestId(BELL)
  await waitFor(() => expect(bell).toHaveAccessibleName('Notifications'))
  expect(screen.queryByTestId(`${BELL}-badge`)).not.toBeInTheDocument()
})

test('the panel lists each kind in French and Arabic, unread styling, relative time, testids', async () => {
  setup(STUDENT, {
    pages: [
      [
        n('n1', 'grades.published'),
        n('n2', 'join.approved', { read_at: at(1) }),
        n('n3', 'join.rejected'),
        n('n4', 'join.requested'),
        n('n5', 'announcement.created'),
        n('n6', 'something.new', { class_id: null, payload: {} }),
      ],
    ],
  })
  renderApp('/home')
  fireEvent.click(await screen.findByTestId(BELL))
  const panel = await screen.findByTestId(`${BELL}-panel`)
  expect(panel).toHaveAttribute('role', 'dialog')
  await screen.findByTestId(`${BELL}-item-n1`)
  const text = (id: string) => screen.getByTestId(`${BELL}-item-${id}-text`).textContent?.replace(/[⁨⁩]/g, '')
  expect(text('n1')).toBe('Nouvelles notes publiées en L3 Info')
  expect(text('n2')).toBe('Votre inscription en L3 Info est acceptée')
  expect(text('n3')).toBe('Votre demande d’inscription en L3 Info est refusée')
  expect(text('n4')).toBe('Nouvelle demande d’inscription en L3 Info')
  expect(text('n5')).toBe('Du nouveau en L3 Info')
  expect(text('n6')).toBe('Nouvelle notification')
  expect(screen.getByTestId(`${BELL}-item-n1`)).toHaveAttribute('data-kind', 'grades.published')
  expect(screen.getByTestId(`${BELL}-item-n1`)).toHaveAttribute('data-unread', 'true')
  expect(screen.getByTestId(`${BELL}-item-n2`)).toHaveAttribute('data-unread', 'false')
  expect(screen.getByTestId(`${BELL}-item-n1-time`)).toHaveTextContent('il y a 5 minutes')
  expect(screen.getByTestId(`${BELL}-item-n1-dot`)).toHaveTextContent('Non lue')
  expect(screen.queryByTestId(`${BELL}-item-n2-dot`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(screen.getByTestId('home-shell-topbar'))
  expectNoDuplicateTestIds(document.body)

  // Arabic: the same items, the class title isolated inside the sentence.
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  expect(screen.getByTestId(`${BELL}-item-n1-text`)).toHaveTextContent('نُشرت نقط جديدة في ⁨L3 Info⁩')
  expect(text('n2')).toBe('تم قبول انضمامك إلى L3 Info')
  expect(text('n3')).toBe('تم رفض طلب انضمامك إلى L3 Info')
  expect(text('n6')).toBe('إشعار جديد')
  expect(screen.getByTestId(BELL)).toHaveAccessibleName('الإشعارات، إشعاران غير مقروءين')
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))
})

test('opening an item marks it read and goes to its place; a rejection only marks; "Voir plus" pages', async () => {
  const api = setup(STUDENT, { pages: [[n('n1', 'grades.published'), n('n3', 'join.rejected')], [n('n9', 'join.approved', { created_at: at(60) })]] })
  const r = renderApp('/home')
  fireEvent.click(await screen.findByTestId(BELL))
  await screen.findByTestId(`${BELL}-item-n1`)

  // More: the next page, through `before`.
  fireEvent.click(screen.getByTestId(`${BELL}-more`))
  await screen.findByTestId(`${BELL}-item-n9`)
  expect(api.calls('GET /app/notifications').some(([u]) => new URL(String(u), 'http://localhost').searchParams.get('before') === '1')).toBe(true)
  expect(screen.queryByTestId(`${BELL}-more`)).not.toBeInTheDocument()

  // A rejection: marked read, no navigation, the panel stays.
  fireEvent.click(screen.getByTestId(`${BELL}-item-n3`))
  await waitFor(() => expect(api.calls('POST /app/notifications/n3/read')).toHaveLength(1))
  expect(screen.getByTestId(`${BELL}-panel`)).toBeInTheDocument()

  // Grades: marked read, then the class's grades on the Grades tab.
  fireEvent.click(screen.getByTestId(`${BELL}-item-n1`))
  await waitFor(() => expect(api.calls('POST /app/notifications/n1/read')).toHaveLength(1))
  expect(await screen.findByTestId('grades-class-k1')).toHaveAttribute('id', 'grades-class-k1')
  expect(r.app.router.state.location.hash).toBe('grades-class-k1')

  // Approved: the class page. An item already read is not marked again.
  fireEvent.click(await screen.findByTestId('grades-shell-topbar-bell'))
  fireEvent.click(await screen.findByTestId('grades-shell-topbar-bell-item-n9'))
  expect(await screen.findByTestId('student-class-header')).toBeInTheDocument()
  await waitFor(() => expect(api.calls('POST /app/notifications/n9/read')).toHaveLength(1))
})

test('a professor: the join request leads to the class in the active org', async () => {
  const api = setup(PROF, { pages: [[n('n4', 'join.requested')]] })
  const r = renderApp('/workspace/org-a')
  const bell = await screen.findByTestId('prof-shell-topbar-bell')
  fireEvent.click(bell)
  fireEvent.click(await screen.findByTestId('prof-shell-topbar-bell-item-n4'))
  await waitFor(() => expect(api.calls('POST /app/notifications/n4/read')).toHaveLength(1))
  await waitFor(() => expect(r.app.router.state.location.pathname).toBe('/workspace/org-a/classes/k1'))
})

// M7-T07: the absence alerts' sentences (count and limit, fr/ar), the
// student's name looked up at display time, its link.
test('the absence alerts: the student is warned then told; the professor sees the student by name', async () => {
  setup(STUDENT, {
    pages: [[n('a1', 'absence.warning', { payload: { class: 'k1', class_title: 'L3 Info', count: 3, limit: 4 } }), n('a2', 'absence.limit', { payload: { class: 'k1', class_title: 'L3 Info', count: 4, limit: 4 } })]],
  })
  const { unmount } = renderApp('/home')
  fireEvent.click(await screen.findByTestId(BELL))
  await screen.findByTestId(`${BELL}-item-a1`)
  const text = (shell: string, id: string) => screen.getByTestId(`${shell}-item-${id}-text`).textContent?.replace(/[⁨⁩]/g, '')
  expect(text(BELL, 'a1')).toBe('Attention, 3 absences non justifiées en L3 Info : la limite est de 4')
  expect(text(BELL, 'a2')).toBe('Limite d’absences atteinte en L3 Info : 4 absences non justifiées (limite : 4)')
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  expect(text(BELL, 'a2')).toBe('بلغت حد الغياب في L3 Info. عدد الغيابات غير المبررة: 4 (الحد: 4)')
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))
  unmount()

  const PBELL = 'prof-shell-topbar-bell'
  const api = setup(PROF, {
    pages: [
      [
        n('p1', 'absence.limit_reached', { payload: { class: 'k1', class_title: 'L3 Info', member: 'm1', count: 4, limit: 4 } }),
        n('p2', 'absence.limit_reached', { payload: { class: 'k1', class_title: 'L3 Info', member: 'gone', count: 5, limit: 4 } }),
      ],
    ],
  })
  const r = renderApp('/workspace/org-a')
  fireEvent.click(await screen.findByTestId(PBELL))
  await waitFor(() => expect(text(PBELL, 'p1')).toBe('Yassine Alami a atteint la limite d’absences en L3 Info : 4 absences non justifiées (limite : 4)'))
  // A member the class no longer has (or a failed read): "Un étudiant".
  await waitFor(() => expect(api.calls('GET /app/classes/k1/members/gone')).toHaveLength(1))
  expect(text(PBELL, 'p2')).toBe('Un étudiant a atteint la limite d’absences en L3 Info : 5 absences non justifiées (limite : 4)')
  // The "not found" is cached like a name: closing and opening the bell asks nothing again.
  fireEvent.click(screen.getByTestId(PBELL))
  fireEvent.click(screen.getByTestId(PBELL))
  await screen.findByTestId(`${PBELL}-item-p2`)
  await new Promise((r) => setTimeout(r, 20))
  expect(api.calls('GET /app/classes/k1/members/gone')).toHaveLength(1)
  expect(api.calls('GET /app/classes/k1/members/m1')).toHaveLength(1)
  expectEveryElementHasTestId(screen.getByTestId(`${PBELL}-panel`))
  fireEvent.click(screen.getByTestId('prof-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  // The switch resets the queries (NAMES.md decision 6): the member names are read again.
  await waitFor(() => expect(text(PBELL, 'p1')).toBe('بلغ Yassine Alami حد الغياب في L3 Info. عدد الغيابات غير المبررة: 4 (الحد: 4)'))
  expect(text(PBELL, 'p2')).toBe('بلغ أحد الطلبة حد الغياب في L3 Info. عدد الغيابات غير المبررة: 5 (الحد: 4)')
  fireEvent.click(screen.getByTestId('prof-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))
  // The item leads to that student's page in the class.
  fireEvent.click(screen.getByTestId(`${PBELL}-item-p1`))
  await waitFor(() => expect(r.app.router.state.location.pathname).toBe('/workspace/org-a/classes/k1/students/m1'))
})

test('"Tout marquer comme lu" marks all and the badge goes', async () => {
  const api = setup(STUDENT)
  renderApp('/home')
  fireEvent.click(await screen.findByTestId(BELL))
  fireEvent.click(await screen.findByTestId(`${BELL}-mark-all`))
  await waitFor(() => expect(api.calls('POST /app/notifications/read-all')).toHaveLength(1))
  await waitFor(() => expect(screen.queryByTestId(`${BELL}-badge`)).not.toBeInTheDocument())
  expect(screen.queryByTestId(`${BELL}-mark-all`)).not.toBeInTheDocument()
})

test('under impersonation the list shows and nothing is ever marked', async () => {
  const api = setup({ ...STUDENT, impersonator_id: 'admin-1' }, { pages: [[n('n2', 'join.approved')]] })
  renderApp('/home')
  fireEvent.click(await screen.findByTestId(BELL))
  expect(await screen.findByTestId(`${BELL}-read-only`)).toBeInTheDocument()
  expect(screen.queryByTestId(`${BELL}-mark-all`)).not.toBeInTheDocument()
  fireEvent.click(await screen.findByTestId(`${BELL}-item-n2`))
  expect(await screen.findByTestId('student-class-header')).toBeInTheDocument()
  expect(api.fetchMock.mock.calls.filter(([u, init]) => init?.method === 'POST' && String(u).includes('/app/notifications'))).toHaveLength(0)
})

test('live: notification.created and notification.read refresh the count and an open list', async () => {
  const api = setup(STUDENT, { unread: 1, pages: [[n('n1', 'grades.published')]] })
  const r = renderApp('/home')
  expect(await screen.findByTestId(`${BELL}-badge`)).toBeInTheDocument()
  expect(screen.getByTestId(BELL)).toHaveAccessibleName('Notifications, 1 non lue')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  fireEvent.click(screen.getByTestId(BELL))
  await screen.findByTestId(`${BELL}-item-n1`)

  api.state.unread = 2
  api.state.pages = [[n('n7', 'join.approved', { created_at: at(0) }), n('n1', 'grades.published')]]
  act(() => r.sockets.last.receive({ type: 'notification.created', topic: 'user:s1', seq: 1, data: { kind: 'join.approved' } }))
  expect(await screen.findByTestId(`${BELL}-item-n7`)).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId(BELL)).toHaveAccessibleName('Notifications, 2 non lues'))

  // Read in another tab.
  api.state.unread = 0
  api.state.pages = [[n('n7', 'join.approved', { read_at: at(0) }), n('n1', 'grades.published', { read_at: at(0) })]]
  act(() => r.sockets.last.receive({ type: 'notification.read', topic: 'user:s1', seq: 2, data: {} }))
  await waitFor(() => expect(screen.queryByTestId(`${BELL}-badge`)).not.toBeInTheDocument())
  expect(screen.getByTestId(`${BELL}-item-n7`)).toHaveAttribute('data-unread', 'false')
})

test('keyboard: Escape closes and gives the focus back, arrows move between items', async () => {
  setup(STUDENT, { pages: [[n('n1', 'grades.published'), n('n3', 'join.rejected')]] })
  renderApp('/home')
  const bell = await screen.findByTestId(BELL)
  fireEvent.click(bell)
  const panel = await screen.findByTestId(`${BELL}-panel`)
  expect(panel).toHaveFocus()
  expect(bell).toHaveAttribute('aria-expanded', 'true')
  await screen.findByTestId(`${BELL}-item-n1`)
  fireEvent.keyDown(panel, { key: 'ArrowDown' })
  expect(screen.getByTestId(`${BELL}-item-n1`)).toHaveFocus()
  fireEvent.keyDown(panel, { key: 'ArrowDown' })
  expect(screen.getByTestId(`${BELL}-item-n3`)).toHaveFocus()
  fireEvent.keyDown(panel, { key: 'ArrowDown' })
  expect(screen.getByTestId(`${BELL}-item-n1`)).toHaveFocus()
  fireEvent.keyDown(panel, { key: 'End' })
  expect(screen.getByTestId(`${BELL}-item-n3`)).toHaveFocus()
  fireEvent.keyDown(panel, { key: 'Escape' })
  expect(screen.queryByTestId(`${BELL}-panel`)).not.toBeInTheDocument()
  expect(bell).toHaveFocus()
  // The button toggles it; a click outside closes it.
  fireEvent.click(bell)
  expect(screen.getByTestId(`${BELL}-panel`)).toBeInTheDocument()
  fireEvent.click(bell)
  expect(screen.queryByTestId(`${BELL}-panel`)).not.toBeInTheDocument()
  fireEvent.click(bell)
  fireEvent.mouseDown(document.body)
  expect(screen.queryByTestId(`${BELL}-panel`)).not.toBeInTheDocument()
})

test('a list that fails shows an error and a retry', async () => {
  let fail = true
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [] }),
      'GET /app/notifications/unread-count': () => json(200, { unread: 1 }),
      'GET /app/notifications': () => (fail ? apiError(500, 'internal') : json(200, { notifications: [n('n1', 'grades.published')], next: '' })),
    },
  })
  renderApp('/home')
  fireEvent.click(await screen.findByTestId(BELL))
  expect(await screen.findByTestId(`${BELL}-error`)).toBeInTheDocument()
  fail = false
  fireEvent.click(screen.getByTestId(`${BELL}-retry`))
  expect(await screen.findByTestId(`${BELL}-item-n1`)).toBeInTheDocument()
})

test('the platform admin has no bell and never asks for a count', async () => {
  const api = fakeApi({ account: ADMIN })
  renderApp('/admin')
  const actions = await screen.findByTestId('admin-shell-topbar-actions')
  await within(actions).findByTestId('admin-shell-topbar-user')
  expect(screen.queryByTestId('admin-shell-topbar-bell')).not.toBeInTheDocument()
  expect(api.calls('GET /app/notifications/unread-count')).toHaveLength(0)
})

test('an org switch reads the bell again in the new org', async () => {
  let org = 'org-a'
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'A' }, { id: 'org-b', name: 'B' }] }),
      'POST /app/me/active-org': () => {
        org = 'org-b'
        return json(200, { account: { ...PROF, active_org_id: 'org-b' } })
      },
      'GET /app/notifications/unread-count': () => json(200, { unread: org === 'org-a' ? 1 : 4 }),
    },
  })
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('prof-shell-topbar-bell-badge')).toBeInTheDocument()
  expect(screen.getByTestId('prof-shell-topbar-bell')).toHaveAccessibleName('Notifications, 1 non lue')
  fireEvent.click(await screen.findByTestId('prof-shell-topbar-org'))
  fireEvent.click(screen.getByTestId('prof-shell-topbar-org-option-org-b'))
  await waitFor(() => expect(screen.getByTestId('prof-shell-topbar-bell')).toHaveAccessibleName('Notifications, 4 non lues'))
  expect(api.calls('GET /app/notifications/unread-count').length).toBeGreaterThanOrEqual(2)
})

// H-T03: the cancelled session's sentence carries its start, formatted.
test('a cancelled session: the sentence names the class and the start', async () => {
  setup(STUDENT, { unread: 1, pages: [[n('n1', 'attendance.session_cancelled', { payload: { class: 'k1', class_title: 'L3 Info', session: 's1', starts_at: '2026-11-27T09:00:00Z' } })]] })
  renderApp('/home')
  fireEvent.click(await screen.findByTestId(BELL))
  const text = await screen.findByTestId(`${BELL}-item-n1-text`)
  expect(text.textContent).toMatch(/^La séance du ⁨.*27.*⁩ en ⁨L3 Info⁩ est annulée$/)
})
