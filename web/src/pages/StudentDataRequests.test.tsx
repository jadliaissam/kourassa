import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { DataRequest } from '../workspace/data-requests-api'

// The professor's requests about a student's data (DR-T02): the section of the student's page and the page the bell leads to.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = { id: 'k', title: 'L3 Info', course_id: null, semester_id: 's1', semester_label: 'S1', archived_at: null }
const MEMBER = {
  member: { member_id: 'm1', name: 'Achraf Naciri', email: 'a@etu.test', status: 'active', joined_at: '2026-10-11T10:00:00Z', institutional_id: null, institutional_id_confirmed: false, institutional_email: null, roster_matched: false, groups: [] },
  attendance: { rate: null, groups: [], records: [] },
  participation: { plus: 0, minus: 0, net: 0 },
  note: null,
}
const zero = { done: 0, total: 0 }
const PROFILE = {
  member: { id: 'm1', account_id: 'acc1', display_name: 'Achraf Naciri', email: 'a@etu.test', joined_at: '2026-10-11T10:00:00Z', groups: [], matched: null, muted: false, account_active: true },
  alert: { risk_enabled: false, flags: [], snoozed: [], consecutive_absences: { count: 0, since: null }, rate_threshold: 0, rate: null, average: null, pass_mark: 10 },
  attendance: { rate: null, attended: 0, counted: 0, sessions: 0, present: 0, late: 0, absent: 0, excused: 0, groups: [] },
  grades: { final: null, final_rounded: null, passed: null, categories: [], columns: [] },
  progress: { materials: zero, assignments: zero, labs: zero, quizzes: zero, percent: null },
  activity: [],
  last_activity_at: null,
  discussion: { semester: 'S1', messages: 0, reports: 0, last_message_at: null, muted: false },
  reminder: { last_sent_at: null, next_at: null, can_send: true },
  server_time: '2026-11-26T10:00:00Z',
}
const request = (over: Partial<DataRequest> & Pick<DataRequest, 'id'>): DataRequest => ({
  kind: 'export',
  state: 'open',
  student: { id: 'acc1', display_name: 'Achraf Naciri' },
  reason: 'Demande de la faculté',
  decision_note: null,
  created_at: '2026-11-20T10:00:00Z',
  decided_at: null,
  cancelled_at: null,
  ...over,
})
const REJECTED = request({ id: 'r1', kind: 'deletion', state: 'rejected', decision_note: 'Pas assez précis', decided_at: '2026-11-21T10:00:00Z' })

type Routes = Record<string, (init: RequestInit | undefined, url: URL) => Response>

function setup({ requests = [], routes = {}, account = PROF, readOnly = '' }: { requests?: DataRequest[]; routes?: Routes; account?: Account; readOnly?: string } = {}) {
  const store = { requests: [...requests] }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: false, read_only: readOnly, channels: [], upload: null } }),
      'GET /app/classes/k/members/m1': () => json(200, MEMBER),
      'GET /app/classes/k/students/m1/profile': () => json(200, PROFILE),
      'GET /app/classes/k/members/m1/grades': () => json(200, { listed: true, rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final: null, final_rounded: null, passed: null, quizzes: [] }),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
      'GET /app/data-requests': () => json(200, { requests: store.requests, next: '' }),
      ...routes,
    },
  })
  return { api, store }
}

const PAGE = '/workspace/org-a/classes/k/students/m1'
const body = (init: RequestInit | undefined) => JSON.parse(String(init?.body)) as unknown

test('the history with its states, then an export asked with a reason', async () => {
  const sent: unknown[] = []
  const { api, store } = setup({
    requests: [REJECTED],
    routes: {
      'POST /app/data-requests': (init) => {
        sent.push(body(init))
        store.requests = [request({ id: 'r2' }), ...store.requests]
        return json(201, { request: store.requests[0] })
      },
    },
  })
  renderApp(PAGE)
  // The first render loads the lazy page.
  expect(await screen.findByTestId('data-request-r1-state', {}, { timeout: 10_000 })).toHaveTextContent('Refusée')
  expect(screen.getByTestId('data-request-r1-note')).toHaveTextContent('Pas assez précis')
  expect(screen.queryByTestId('data-request-r1-withdraw')).not.toBeInTheDocument()
  expect(String(api.calls('GET /app/data-requests')[0]![0])).toContain('student=acc1')

  fireEvent.click(await screen.findByTestId('data-requests-export'))
  const dialog = screen.getByTestId('data-request-dialog')
  expect(within(dialog).getByTestId('data-request-submit')).toBeDisabled()
  fireEvent.change(within(dialog).getByTestId('data-request-reason'), { target: { value: '  Demande écrite  ' } })
  fireEvent.click(within(dialog).getByTestId('data-request-submit'))
  expect(await screen.findByTestId('data-request-r2-state')).toHaveTextContent('En attente')
  expect(sent).toEqual([{ student_id: 'acc1', kind: 'export', reason: 'Demande écrite' }])
  await waitFor(() => expect(screen.queryByTestId('data-request-dialog-panel')).not.toBeInTheDocument())
  // One open request per kind.
  expect(screen.getByTestId('data-requests-export')).toBeDisabled()
  expect(screen.getByTestId('data-requests-deletion')).toBeEnabled()
})

test.each([
  [409, 'request_open', 'Une demande de ce type est déjà en attente pour cet étudiant.'],
  [409, 'deletion_pending', 'La suppression de ce compte est déjà en cours.'],
  [409, 'account_not_active', 'Le compte de cet étudiant n’est pas actif.'],
  [400, 'invalid_reason', 'Saisissez un motif de 1 à 500 caractères.'],
  [404, 'not_found', 'Cet étudiant ou cette demande n’est plus accessible.'],
])('a refused request (%i %s) says why in the dialog', async (status, code, message) => {
  setup({ routes: { 'POST /app/data-requests': () => apiError(status, code) } })
  renderApp(PAGE)
  await waitFor(() => expect(screen.getByTestId('data-requests-deletion')).toBeEnabled())
  fireEvent.click(screen.getByTestId('data-requests-deletion'))
  fireEvent.change(screen.getByTestId('data-request-reason'), { target: { value: 'x' } })
  fireEvent.click(screen.getByTestId('data-request-submit'))
  expect(await screen.findByTestId('data-request-error')).toHaveTextContent(message)
})

test('an open request is withdrawn; the section carries test ids', async () => {
  const { api, store } = setup({
    requests: [request({ id: 'r2' })],
    routes: {
      'POST /app/data-requests/r2/withdraw': () => {
        store.requests = [request({ id: 'r2', state: 'withdrawn', decided_at: '2026-11-26T10:00:00Z' })]
        return json(200, { request: store.requests[0] })
      },
    },
  })
  const { container } = renderApp(PAGE)
  fireEvent.click(await screen.findByTestId('data-request-r2-withdraw'))
  await waitFor(() => expect(screen.getByTestId('data-request-r2-state')).toHaveTextContent('Retirée'))
  expect(api.calls('POST /app/data-requests/r2/withdraw')).toHaveLength(1)
  expect(screen.queryByTestId('data-request-r2-withdraw')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('an older page of requests', async () => {
  setup({ routes: { 'GET /app/data-requests': (_i, url) => json(200, url.searchParams.get('before') ? { requests: [REJECTED], next: '' } : { requests: [request({ id: 'r2' })], next: 'c1' }) } })
  renderApp(PAGE)
  fireEvent.click(await screen.findByTestId('data-requests-more'))
  expect(await screen.findByTestId('data-request-r1')).toBeInTheDocument()
  expect(screen.queryByTestId('data-requests-more')).not.toBeInTheDocument()
})

test('under impersonation the history is read and nothing can be written', async () => {
  setup({ requests: [request({ id: 'r2' })], account: { ...PROF, impersonator_id: 'admin-1' } })
  renderApp(PAGE)
  expect(await screen.findByTestId('data-request-r2')).toBeInTheDocument()
  expect(screen.queryByTestId('data-requests-actions')).not.toBeInTheDocument()
  expect(screen.queryByTestId('data-request-r2-withdraw')).not.toBeInTheDocument()
})

test('a read-only class with no request shows no section', async () => {
  const { api } = setup({ readOnly: 'archived' })
  renderApp(PAGE)
  expect(await screen.findByTestId('student-details-kpis')).toBeInTheDocument()
  await waitFor(() => expect(api.calls('GET /app/data-requests')).toHaveLength(1))
  await waitFor(() => expect(screen.queryByTestId('data-requests')).not.toBeInTheDocument())
})

const hit = (id: string, classId: string) => ({ id, name: 'Achraf Naciri', email: 'a@etu.test', institutional_id: null, class_id: classId, class_title: 'L3', class_archived: false })
const DECIDED = request({ id: 'r9', state: 'approved', decided_at: '2026-11-26T10:00:00Z' })
const EMPTY_SEARCH = { q: '', students: [], assignments: [], quizzes: [], labs: [], materials: [], classes: [] }

test('the decision page leads to the student whose account the request names, not a namesake', async () => {
  setup({
    requests: [DECIDED],
    routes: {
      'GET /app/orgs/org-a/search': () => json(200, { ...EMPTY_SEARCH, students: [hit('m0', 'k'), hit('m1', 'k')] }),
      'GET /app/classes/k/students/m0/profile': () => json(200, { ...PROFILE, member: { ...PROFILE.member, id: 'm0', account_id: 'other' } }),
    },
  })
  const { app } = renderApp('/workspace/org-a/data-requests/r9')
  await waitFor(() => expect(app.router.state.location.pathname).toBe(PAGE))
  expect(await screen.findByTestId('data-request-r9-state')).toHaveTextContent('Export réalisé')
})

test('the decision page shows the request when no class has the student', async () => {
  setup({ requests: [DECIDED], routes: { 'GET /app/orgs/org-a/search': () => json(200, EMPTY_SEARCH) } })
  const { container } = renderApp('/workspace/org-a/data-requests/r9')
  expect(await screen.findByTestId('data-request-page-student')).toHaveTextContent('Achraf Naciri')
  expect(screen.getByTestId('data-request-r9-state')).toHaveTextContent('Export réalisé')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('an unknown request is said so', async () => {
  setup()
  renderApp('/workspace/org-a/data-requests/zzz')
  expect(await screen.findByTestId('data-request-page-missing')).toBeInTheDocument()
})
