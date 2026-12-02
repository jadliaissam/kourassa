import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { meQuery, type Account } from '../auth/session'
import { writeLocaleCookie } from '../i18n/locale'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import type { MockSocket } from '../test/mockSocket'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { RosterState } from '../workspace/attendance-api'

// The live roster (M1-T14): the roster over the socket, pushed records,
// the filter and search, "Marquer présent", the close, and a reconnect.

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const PATH = '/workspace/org-a/classes/k/sessions/s1/live'
const STATE: RosterState = {
  session_id: 's1', class_id: 'k', class_title: 'L3 Info', group_name: 'TD1', status: 'open',
  opened_at: '2026-01-15T09:00:00Z', ends_at: '2026-01-15T11:00:00Z', late_after_minutes: 10, now: '2026-01-15T09:05:00Z',
  members: [
    { member_id: 'm1', name: 'Amina Benali', status: 'present', checked_in_at: '2026-01-15T09:02:00Z', source: 'qr' },
    { member_id: 'm2', name: 'Élodie Martin', status: null, checked_in_at: null, source: null },
    { member_id: 'm3', name: 'Omar Idrissi', status: null, checked_in_at: null, source: null },
  ],
}

async function answer(socket: MockSocket, reply: RosterState | { error: string }) {
  await waitFor(() => expect(socket.lastSent('attendance.roster')).toBeDefined())
  const msg = socket.lastSent('attendance.roster')!
  expect(msg.data).toEqual({ session_id: 's1' })
  act(() =>
    socket.receive('error' in reply ? { type: 'ack', id: msg.id, ok: false, error: { code: reply.error } } : { type: 'ack', id: msg.id, ok: true, data: reply }),
  )
}

async function open(routes: Parameters<typeof fakeApi>[0] extends infer O ? (O extends { routes?: infer R } ? R : never) : never = {}, state: RosterState | { error: string } = STATE) {
  const api = fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }), ...routes } })
  const r = renderApp(PATH)
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await answer(r.sockets.last, state)
  return { ...r, api }
}

test('the roster: counts, rows, a pushed check-in, the filter and the search', async () => {
  const { container, sockets } = await open()
  expect(await screen.findByTestId('live-head-title')).toHaveTextContent('TD1')
  expect(screen.getByTestId('live-crumbs-item-class')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('live-subtitle')).toHaveTextContent('10:00 – 12:00 · retard après 10 min')
  expect(screen.getByTestId('live-auto-close')).toHaveTextContent('Clôture automatique à 12:00.')
  expect(screen.getByTestId('live-count-present-value')).toHaveTextContent('1')
  expect(screen.getByTestId('live-count-missing-value')).toHaveTextContent('2')
  expect(screen.getByTestId('live-row-m1-status')).toHaveTextContent('Présent')
  expect(screen.getByTestId('live-row-m1-arrival')).toHaveTextContent('10:02 · QR')
  expect(screen.getByTestId('live-row-m2-mark')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // A student checks in elsewhere: the row turns at once.
  act(() =>
    sockets.last.receive({ type: 'attendance.roster_update', topic: 'session:s1:staff', data: { session_id: 's1', member_id: 'm3', status: 'late', checked_in_at: '2026-01-15T09:12:00Z', source: 'code' } }),
  )
  expect(await screen.findByTestId('live-row-m3-status')).toHaveTextContent('En retard')
  expect(screen.getByTestId('live-row-m3-arrival')).toHaveTextContent('10:12 · Code')
  expect(screen.getByTestId('live-row-m3-name')).toHaveTextContent('Omar Idrissi')
  expect(screen.getByTestId('live-count-late-value')).toHaveTextContent('1')

  fireEvent.click(screen.getByTestId('live-filter-missing'))
  expect(screen.getByTestId('live-filter-missing')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.queryByTestId('live-row-m1')).not.toBeInTheDocument()
  expect(screen.getByTestId('live-row-m2')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('live-filter-all'))
  fireEvent.change(screen.getByTestId('live-search'), { target: { value: 'elodie' } })
  expect(screen.getAllByTestId(/^live-row-m\d$/)).toHaveLength(1)
  fireEvent.change(screen.getByTestId('live-search'), { target: { value: 'zzz' } })
  expect(screen.getByTestId('live-empty')).toHaveTextContent('Aucun étudiant ne correspond')
})

test('"Marquer présent" posts the mark and shows the record; a refusal says why', async () => {
  const posted: unknown[] = []
  await open({
    'POST /app/classes/k/attendance/sessions/s1/mark': (init) => {
      const body = JSON.parse(String(init?.body)) as { member_id: string }
      posted.push(body)
      return body.member_id === 'm3'
        ? apiError(400, 'invalid_member')
        : json(200, { record: { member_id: 'm2', name: 'Élodie Martin', status: 'present', checked_in_at: '2026-01-15T09:06:00Z', source: 'manual' } })
    },
  })
  fireEvent.click(await screen.findByTestId('live-row-m2-mark'))
  expect(await screen.findByTestId('live-row-m2-status')).toHaveTextContent('Présent')
  expect(screen.getByTestId('live-row-m2-arrival')).toHaveTextContent('10:06 · à la main')
  expect(posted).toEqual([{ member_id: 'm2' }])
  fireEvent.click(screen.getByTestId('live-row-m3-mark'))
  expect(await screen.findByText('Cet étudiant n’est pas attendu dans cette séance.')).toBeInTheDocument()
})

test('the close asks first, then the roster reads closed without mark buttons', async () => {
  const { sockets } = await open({ 'POST /app/classes/k/attendance/sessions/s1/close': () => json(200, { session: {} }) })
  fireEvent.click(await screen.findByTestId('live-close'))
  fireEvent.click(await screen.findByTestId('live-confirm-submit'))
  await waitFor(() => expect(sockets.last.sent.filter((m) => m.type === 'attendance.roster')).toHaveLength(2))
  await answer(sockets.last, { ...STATE, status: 'closed' })
  expect(await screen.findByTestId('live-closed')).toHaveTextContent('Cette séance est close')
  expect(screen.queryByTestId('live-row-m2-mark')).not.toBeInTheDocument()
  expect(screen.getByTestId('live-row-m2-status')).toHaveTextContent('Pas pointé')
  expect(screen.queryByTestId('live-close')).not.toBeInTheDocument()
})

test('the close elsewhere (stored event) and a reconnect ask again; leaving detaches; not found', async () => {
  const { sockets, unmount, app } = await open()
  await screen.findByTestId('live-head-title')
  act(() => sockets.last.receive({ type: 'attendance.session', topic: 'class:k', seq: 1, data: { session: 's1', status: 'closed' } }))
  await waitFor(() => expect(sockets.last.sent.filter((m) => m.type === 'attendance.roster')).toHaveLength(2))
  await answer(sockets.last, { ...STATE, status: 'closed' })
  expect(await screen.findByTestId('live-closed')).toBeInTheDocument()

  act(() => sockets.last.drop())
  await waitFor(() => expect(sockets.sockets).toHaveLength(2))
  act(() => sockets.last.accept(['user:p', 'class:k']))
  await answer(sockets.last, STATE)
  await waitFor(() => expect(screen.queryByTestId('live-closed')).not.toBeInTheDocument())
  await act(() => app.router.navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-a', classId: 'k' } }))
  await waitFor(() => expect(sockets.last.lastSent('attendance.roster_leave')).toBeDefined())
  unmount()

  await open({}, { error: 'not_found' })
  expect(await screen.findByTestId('live-not-found')).toHaveTextContent('Séance introuvable')
})

test('a language switch reconnects the socket and asks the roster again: the names come in the new language', async () => {
  onTestFinished(() => writeLocaleCookie('fr')) // the next tests start in French
  const { sockets, app } = await open()
  expect(await screen.findByTestId('live-row-m3-name')).toHaveTextContent('Omar Idrissi')
  const first = sockets.last
  // The account's language changes (another device): the app switches to Arabic.
  await waitFor(() => expect(app.queryClient.isMutating() + app.queryClient.isFetching()).toBe(0))
  act(() => app.queryClient.setQueryData<Account>(meQuery.queryKey, { ...PROF, locale: 'ar', prefs_saved: true }))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('lang', 'ar'))
  // The socket's language is its upgrade's: a new connection, then the ask.
  expect(first.closed).toEqual({ code: 1000, reason: 'reconnect' })
  expect(first.sent.filter((m) => m.type === 'attendance.roster')).toHaveLength(1)
  await waitFor(() => expect(sockets.sockets).toHaveLength(2))
  act(() => sockets.last.accept(['user:p', 'class:k']))
  await answer(sockets.last, { ...STATE, members: STATE.members.map((m) => (m.member_id === 'm3' ? { ...m, name: 'عمر الإدريسي' } : m)) })
  await waitFor(() => expect(screen.getByTestId('live-row-m3-name')).toHaveTextContent('عمر الإدريسي'))
})

test('back from the projector, the roster is asked again (the channel re-attaches)', async () => {
  const { sockets, app } = await open()
  await screen.findByTestId('live-head-title')
  fireEvent.click(screen.getByTestId('live-project'))
  await waitFor(() => expect(sockets.last.lastSent('attendance.roster_leave')).toBeDefined())
  await act(() => app.router.history.back())
  await waitFor(() => expect(sockets.last.sent.filter((m) => m.type === 'attendance.roster')).toHaveLength(2))
})

test('a push that arrives before the answer is kept', async () => {
  fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }) } })
  const r = renderApp(PATH)
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await waitFor(() => expect(r.sockets.last.lastSent('attendance.roster')).toBeDefined())
  act(() =>
    r.sockets.last.receive({ type: 'attendance.roster_update', topic: 'session:s1:staff', data: { session_id: 's1', member_id: 'm2', status: 'present', checked_in_at: '2026-01-15T09:03:00Z', source: 'qr' } }),
  )
  await answer(r.sockets.last, STATE)
  expect(await screen.findByTestId('live-row-m2-status')).toHaveTextContent('Présent')
  expect(screen.getByTestId('live-row-m2-arrival')).toHaveTextContent('10:03 · QR')
})

test('in StrictMode the channel stays attached (no leave after the ask)', async () => {
  fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }) } })
  const r = renderApp(PATH, { strict: true })
  await waitFor(() => expect(r.sockets.sockets.length).toBeGreaterThan(0))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await answer(r.sockets.last, STATE)
  await screen.findByTestId('live-head-title')
  await new Promise((res) => setTimeout(res, 20))
  const sent = r.sockets.last.sent.map((m) => m.type).filter((t) => t.startsWith('attendance.roster'))
  expect(sent.at(-1)).toBe('attendance.roster')
})

test("the session's page lists its justifications, a decided one included", async () => {
  const { api } = await open({
    'GET /app/classes/k/justifications': () =>
      json(200, {
        justifications: [
          {
            id: 'j1', member_id: 'm2', name: 'Élodie Martin', session_id: 's1', opened_at: '2026-01-15T09:00:00Z', group_name: 'TD1', record_status: 'excused',
            note: 'Grippe', file_name: null, file_url: null, status: 'approved', decision_note: 'Bon rétablissement', created_at: '', decided_at: '2026-01-16T09:00:00Z',
          },
        ],
      }),
  })
  expect(await screen.findByTestId('justifications-session')).toBeInTheDocument()
  expect(screen.getByTestId('justification-j1-what')).toHaveTextContent('Élodie Martin')
  expect(screen.getByTestId('justification-j1-what')).not.toHaveTextContent('TD1')
  expect(screen.getByTestId('justification-j1-status')).toHaveTextContent('Justificatif accepté')
  expect(screen.getByTestId('justification-j1-decision')).toHaveTextContent('Bon rétablissement')
  expect(api.calls('GET /app/classes/k/justifications')[0]![0]).toContain('session_id=s1')
})

test('the excused count and filter, and the remote button is not offered on a desktop', async () => {
  await open({}, { ...STATE, members: [...STATE.members, { member_id: 'm4', name: 'Zoé Petit', status: 'excused', checked_in_at: null, source: 'manual' }] })
  expect(await screen.findByTestId('live-count-excused-value')).toHaveTextContent('1')
  expect(screen.getByTestId('live-count-missing-value')).toHaveTextContent('2')
  fireEvent.click(screen.getByTestId('live-filter-excused'))
  expect(screen.getAllByTestId(/^live-row-m\d$/)).toHaveLength(1)
  expect(screen.getByTestId('live-row-m4-arrival')).toHaveTextContent('à la main')
  expect(screen.queryByTestId('live-remote')).not.toBeInTheDocument()
})

test('a closed session the system closed asks to be verified; "Confirmer" posts the verify route', async () => {
  const { sockets, api } = await open({ 'POST /app/classes/k/attendance/sessions/s1/verify': () => json(200, { session: {} }) }, { ...STATE, status: 'closed', to_verify: true })
  expect(await screen.findByTestId('live-verify')).toHaveTextContent('À vérifier')
  fireEvent.click(screen.getByTestId('live-verify-confirm'))
  await waitFor(() => expect(api.calls('POST /app/classes/k/attendance/sessions/s1/verify')).toHaveLength(1))
  await waitFor(() => expect(sockets.last.sent.filter((m) => m.type === 'attendance.roster')).toHaveLength(2))
  await answer(sockets.last, { ...STATE, status: 'closed', to_verify: false })
  await waitFor(() => expect(screen.queryByTestId('live-verify')).not.toBeInTheDocument())
})

test('a read-only session offers no write: no close, mark, correction or confirm', async () => {
  await open({}, { ...STATE, status: 'closed', to_verify: true, read_only: 'class_archived' })
  expect(await screen.findByTestId('live-closed')).toHaveTextContent('lecture seule')
  expect(screen.queryByTestId('live-close')).not.toBeInTheDocument()
  expect(screen.queryByTestId('live-verify-confirm')).not.toBeInTheDocument()
  expect(screen.queryByTestId('live-row-m2-mark')).not.toBeInTheDocument()
  expect(screen.queryByTestId('live-row-m2-correct')).not.toBeInTheDocument()
})

test('an impersonation reads: the open session shows no write either', async () => {
  const api = fakeApi({ account: { ...PROF, impersonator_id: 'admin-1' } as Account, routes: { 'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }) } })
  const r = renderApp(PATH)
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await answer(r.sockets.last, STATE)
  expect(await screen.findByTestId('live-row-m2')).toBeInTheDocument()
  expect(screen.queryByTestId('live-close')).not.toBeInTheDocument()
  expect(screen.queryByTestId('live-row-m2-mark')).not.toBeInTheDocument()
  expect(api).toBeDefined()
})
