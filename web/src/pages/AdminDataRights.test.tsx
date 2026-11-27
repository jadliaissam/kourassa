import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { AdminDataRequest, StudentDataRights } from '../admin/data-requests-api'
import type { Org } from '../admin/orgs-api'
import { ADMIN, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The admin's data requests and one student's data rights (DR-T02).

const ORG: Org = {
  id: 'org-a', name: 'Université Hassan II', slug: 'uh2', timezone: 'Africa/Casablanca', locale_default: 'fr', upload_max_bytes: null, upload_types: null,
  grade_email_enabled: true, logo_file_id: null, archived_at: null, created_at: '2026-10-30T08:00:00Z',
}
const request = (over: Partial<AdminDataRequest> & Pick<AdminDataRequest, 'id'>): AdminDataRequest => ({
  kind: 'export',
  state: 'open',
  student: { id: 's1', display_name: 'Amina Bennani', email: 'amina@etu.test', status: 'active' },
  requester: { id: 'p1', display_name: 'Karim Idrissi', email: 'karim@univ.test' },
  reason: 'Demande écrite de l’étudiante',
  decision_note: null,
  created_at: '2026-11-20T10:00:00Z',
  decided_at: null,
  cancelled_at: null,
  ...over,
})
const EXPORT = request({ id: 'r1' })
const DELETION = request({ id: 'r2', kind: 'deletion' })
const rights = (over: Partial<StudentDataRights['student']> = {}, requests: AdminDataRequest[] = []): StudentDataRights => ({
  student: { id: 's1', display_name: 'Amina Bennani', email: 'amina@etu.test', status: 'active', deletion_at: null, deletion_by: null, ...over },
  requests,
})

type Routes = Record<string, (init: RequestInit | undefined, url: URL) => Response>

function setup(routes: Routes = {}) {
  return fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/orgs/org-a': () => json(200, { org: ORG }),
      'GET /app/admin/orgs/org-a/data-requests': () => json(200, { requests: [EXPORT, DELETION], next: '' }),
      'GET /app/admin/orgs/org-a/students/s1/data-rights': () => json(200, rights()),
      'POST /app/auth/reauth': () => new Response(null, { status: 204 }),
      ...routes,
    },
  })
}

const LIST = '/admin/orgs/org-a/data-requests'
const STUDENT = '/admin/orgs/org-a/students/s1/data-rights'
const body = (init: RequestInit | undefined) => (init?.body ? (JSON.parse(String(init.body)) as unknown) : undefined)
const confirm = (dialog: string, password = 'secret-password') => {
  fireEvent.change(screen.getByTestId(`${dialog}-password`), { target: { value: password } })
  fireEvent.click(screen.getByTestId(`${dialog}-submit`))
}
const zip = () => new Response('PK', { status: 200, headers: { 'Content-Type': 'application/zip', 'Content-Disposition': 'attachment; filename="kourassa-export-2026-11-26.zip"' } })

const saved: string[] = []
beforeEach(() => {
  saved.length = 0
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    if (this.download) saved.push(this.download)
  })
  URL.createObjectURL = vi.fn(() => 'blob:x')
  URL.revokeObjectURL = vi.fn()
})
afterEach(() => vi.restoreAllMocks())

test('open requests first, the filter by state, and older ones', async () => {
  const states: (string | null)[] = []
  setup({
    'GET /app/admin/orgs/org-a/data-requests': (_i, url) => {
      states.push(url.searchParams.get('state'))
      if (url.searchParams.get('state') === 'rejected') return json(200, { requests: [], next: '' })
      return json(200, url.searchParams.get('before') ? { requests: [DELETION], next: '' } : { requests: [EXPORT], next: 'c1' })
    },
  })
  const { container } = renderApp(LIST)
  expect(await screen.findByTestId('admin-request-r1-requester')).toHaveTextContent('Karim Idrissi')
  expect(states).toEqual(['open'])
  fireEvent.click(screen.getByTestId('admin-data-more'))
  expect(await screen.findByTestId('admin-request-r2-delete')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('admin-data-filter-rejected'))
  expect(await screen.findByTestId('admin-data-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('admin-data-filter-all'))
  expect(await screen.findByTestId('admin-request-r1')).toBeInTheDocument()
  expect(states.at(-1)).toBeNull()
})

test('an export request is approved by the download: password, POST, the file saved', async () => {
  let wrong = true
  const reauth: unknown[] = []
  const api = setup({
    'POST /app/auth/reauth': (init) => {
      reauth.push(body(init))
      return wrong ? apiError(403, 'wrong_password') : new Response(null, { status: 204 })
    },
    'POST /app/admin/orgs/org-a/students/s1/export': zip,
  })
  renderApp(LIST)
  fireEvent.click(await screen.findByTestId('admin-request-r1-export'))
  confirm('admin-export-dialog', 'nope')
  expect(await screen.findByTestId('admin-export-dialog-error')).toHaveTextContent('Mot de passe incorrect.')
  expect(api.calls('POST /app/admin/orgs/org-a/students/s1/export')).toHaveLength(0)
  wrong = false
  confirm('admin-export-dialog')
  await waitFor(() => expect(saved).toEqual(['kourassa-export-2026-11-26.zip']))
  expect(reauth.at(-1)).toEqual({ password: 'secret-password' })
  await waitFor(() => expect(screen.queryByTestId('admin-export-dialog-panel')).not.toBeInTheDocument())
})

test('an expired confirmation on the export saves nothing', async () => {
  setup({ 'POST /app/admin/orgs/org-a/students/s1/export': () => apiError(403, 'reauth_required') })
  renderApp(LIST)
  fireEvent.click(await screen.findByTestId('admin-request-r1-export'))
  confirm('admin-export-dialog')
  expect(await screen.findByTestId('admin-export-dialog-error')).toHaveTextContent('Votre confirmation a expiré')
  expect(saved).toEqual([])
})

test('a deletion request is approved by scheduling it, with what it does said first', async () => {
  const api = setup({ 'POST /app/admin/orgs/org-a/students/s1/deletion': () => json(202, { deletion_at: '2026-12-03T10:00:00Z', previous: 'active' }) })
  renderApp(LIST)
  fireEvent.click(await screen.findByTestId('admin-request-r2-delete'))
  expect(screen.getByTestId('admin-delete-dialog-delay')).toHaveTextContent('7 jours')
  expect(screen.getByTestId('admin-delete-dialog-signin')).toHaveTextContent('ne peut plus se connecter')
  expect(screen.getByTestId('admin-delete-dialog-email')).toHaveTextContent('e-mail')
  expect(screen.getByTestId('admin-delete-dialog-submit')).toBeDisabled()
  confirm('admin-delete-dialog')
  expect(await screen.findByText('Suppression programmée pour le 3 décembre 2026.')).toBeInTheDocument()
  expect(api.calls('POST /app/auth/reauth')).toHaveLength(1)
  await waitFor(() => expect(api.calls('GET /app/admin/orgs/org-a/data-requests').length).toBeGreaterThan(1))
})

test.each([
  [409, 'deletion_scheduled', 'a déjà programmé'],
  [409, 'deletion_due', 'Les 7 jours sont écoulés'],
  [409, 'account_not_active', 'Ce compte n’est pas actif.'],
  [403, 'reauth_required', 'Votre confirmation a expiré'],
  [404, 'not_found', 'n’existe plus'],
])('a refused deletion (%i %s) says why', async (status, code, message) => {
  setup({ 'POST /app/admin/orgs/org-a/students/s1/deletion': () => apiError(status, code) })
  renderApp(STUDENT)
  fireEvent.click(await screen.findByTestId('admin-student-data-schedule'))
  confirm('admin-delete-dialog')
  expect(await screen.findByTestId('admin-delete-dialog-error')).toHaveTextContent(message)
})

test('a request is rejected with a note, or refused when already decided', async () => {
  const notes: unknown[] = []
  let closed = false
  setup({
    'POST /app/admin/orgs/org-a/data-requests/r1/reject': (init) => {
      notes.push(body(init))
      return closed ? apiError(409, 'request_closed') : json(200, { request: { ...EXPORT, state: 'rejected' } })
    },
  })
  renderApp(LIST)
  fireEvent.click(await screen.findByTestId('admin-request-r1-reject'))
  fireEvent.change(screen.getByTestId('admin-reject-dialog-note'), { target: { value: ' Motif à préciser ' } })
  fireEvent.click(screen.getByTestId('admin-reject-dialog-submit'))
  await waitFor(() => expect(screen.queryByTestId('admin-reject-dialog-panel')).not.toBeInTheDocument())
  closed = true
  fireEvent.click(screen.getByTestId('admin-request-r1-reject'))
  fireEvent.click(screen.getByTestId('admin-reject-dialog-submit'))
  expect(await screen.findByTestId('admin-reject-dialog-error')).toHaveTextContent('plus en attente')
  expect(notes).toEqual([{ note: 'Motif à préciser' }, {}])
})

test.each([
  [{ status: 'active', deletion_by: null }, 'Suppression annulée : le compte est de nouveau actif.'],
  [{ status: 'pending_deletion', deletion_by: 'student' }, 'Retrait effectué : la suppression demandée par l’étudiant reste en cours à sa date.'],
])('a staff deletion is cancelled: %o', async (answer, message) => {
  const api = setup({
    'GET /app/admin/orgs/org-a/students/s1/data-rights': () => json(200, rights({ status: 'pending_deletion', deletion_by: 'staff', deletion_at: '2026-12-03T10:00:00Z' })),
    'DELETE /app/admin/orgs/org-a/students/s1/deletion': () => json(200, answer),
  })
  renderApp(STUDENT)
  expect(await screen.findByTestId('admin-student-data-deletion')).toHaveTextContent('programmée par l’établissement')
  expect(screen.queryByTestId('admin-student-data-schedule')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('admin-student-data-cancel'))
  fireEvent.click(screen.getByTestId('admin-cancel-dialog-submit'))
  expect(await screen.findByText(message)).toBeInTheDocument()
  // No password: a cancellation deletes nothing.
  expect(api.calls('POST /app/auth/reauth')).toHaveLength(0)
})

test.each([
  ['no_deletion', 'Aucune suppression'],
  ['not_staff_deletion', 'lui seul peut l’annuler'],
  ['deletion_due', 'Les 7 jours sont écoulés'],
])('a refused cancellation (%s) says why', async (code, message) => {
  setup({
    'GET /app/admin/orgs/org-a/students/s1/data-rights': () => json(200, rights({ status: 'pending_deletion', deletion_by: 'staff', deletion_at: '2026-12-03T10:00:00Z' })),
    'DELETE /app/admin/orgs/org-a/students/s1/deletion': () => apiError(409, code),
  })
  renderApp(STUDENT)
  fireEvent.click(await screen.findByTestId('admin-student-data-cancel'))
  fireEvent.click(screen.getByTestId('admin-cancel-dialog-submit'))
  expect(await screen.findByTestId('admin-cancel-dialog-error')).toHaveTextContent(message)
})

test('the student’s own deletion: said as such, takeover offered, no cancel', async () => {
  setup({ 'GET /app/admin/orgs/org-a/students/s1/data-rights': () => json(200, rights({ status: 'pending_deletion', deletion_by: 'student', deletion_at: '2026-12-01T10:00:00Z' }, [EXPORT])) })
  const { container } = renderApp(STUDENT)
  expect(await screen.findByTestId('admin-student-data-deletion')).toHaveTextContent('demandée par l’étudiant')
  expect(screen.queryByTestId('admin-student-data-cancel')).not.toBeInTheDocument()
  expect(within(screen.getByTestId('admin-student-data-requests-list')).getByTestId('admin-request-r1-reason')).toHaveTextContent('Demande écrite')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('admin-student-data-schedule'))
  expect(screen.getByTestId('admin-delete-dialog-takeover')).toHaveTextContent('ne l’annulera plus')
})

test('a student without a request is found by the look-up, and exported directly', async () => {
  setup({
    'GET /app/admin/orgs/org-a/data-requests': () => json(200, { requests: [], next: '' }),
    'GET /app/admin/orgs/org-a/students': () =>
      json(200, { students: [{ id: 's1', display_name: 'Amina Bennani', email: 'amina@etu.test', status: 'active', institutional_id: null, created_at: '2026-09-01T08:00:00Z', last_seen_at: null, classes: 1 }] }),
    'POST /app/admin/orgs/org-a/students/s1/export': zip,
  })
  const { app } = renderApp(LIST)
  fireEvent.change(await screen.findByTestId('admin-data-lookup-query'), { target: { value: 'Amina' } })
  fireEvent.click(screen.getByTestId('admin-data-lookup-search'))
  fireEvent.click(await screen.findByTestId('admin-data-hit-s1-open'))
  expect(await screen.findByTestId('admin-student-data-deletion')).toHaveTextContent('Aucune suppression')
  expect(app.router.state.location.pathname).toBe(STUDENT)
  fireEvent.click(screen.getByTestId('admin-student-data-export'))
  confirm('admin-export-dialog')
  await waitFor(() => expect(saved).toHaveLength(1))
})

test('an unknown student is said so', async () => {
  setup({ 'GET /app/admin/orgs/org-a/students/s1/data-rights': () => apiError(404, 'not_found') })
  renderApp(STUDENT)
  expect(await screen.findByTestId('admin-student-data-missing')).toBeInTheDocument()
})
