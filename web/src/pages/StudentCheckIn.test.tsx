import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { normalizeCode, parseCheckInUrl, peekTicket } from '../auth/student-attendance-api'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The student's check-in (M1-T13): the class page's section (typed code over
// the socket, REST fallback, errors), the QR deep link signed in and signed
// out (ticket, then login), and the confirmation.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const SID = '0b8f6c2e-1d3a-4c5b-9e7f-0123456789ab'
const OPEN = { id: SID, group_name: 'TD1', group_kind: 'td', opened_at: '2026-01-15T09:00:00Z', ends_at: '2026-01-15T11:00:00Z', late_after_minutes: 10, check_in: null }
const DONE = { session_id: SID, class_id: 'k1', class_title: 'L3 Info', group_name: 'TD1', status: 'present', checked_in_at: '2026-01-15T09:04:00Z', source: 'code' }
const TOKEN = 'abcDEF123_-xyz09'

afterEach(() => sessionStorage.clear())

type Routes = NonNullable<NonNullable<Parameters<typeof fakeApi>[0]>['routes']>

function classBackend(sessions: () => unknown[], extra: Routes = {}, absence: () => unknown = () => null) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: sessions(), absence: absence() }),
      ...extra,
    },
  })
}

test('the class page: no open session, then one opens live; the typed code checks in over the socket', async () => {
  let sessions: unknown[] = []
  classBackend(() => sessions)
  const r = renderApp('/home/classes/k1?tab=attendance')
  expect(await screen.findByTestId('student-attendance-none')).toHaveTextContent('Aucune séance en cours')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))

  // The professor starts a session: the class page follows.
  sessions = [OPEN]
  act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k1', seq: 1, data: { session: SID, status: 'open' } }))
  const card = `student-attendance-session-${SID}`
  expect(await screen.findByTestId(`${card}-group`)).toHaveTextContent('TD1')
  expect(screen.getByTestId(`${card}-until`)).toHaveTextContent('12:00')
  fireEvent.click(screen.getByTestId(`${card}-check-in`))

  const panel = `${card}-panel`
  // A wrong-length code: the submit stays enabled, says why and focuses the field (M8-T07).
  fireEvent.change(screen.getByTestId(`${panel}-code`), { target: { value: 'k7p' } })
  expect(screen.queryByTestId(`${panel}-code-error`)).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId(`${panel}-submit`))
  expect(screen.getByTestId(`${panel}-code`)).toHaveFocus()
  expect(screen.getByTestId(`${panel}-code-error`)).toHaveTextContent('6 caractères')
  expect(r.sockets.last.lastSent('attendance.check_in')).toBeUndefined()
  fireEvent.change(screen.getByTestId(`${panel}-code`), { target: { value: 'k7p 2qx' } })
  expect(screen.queryByTestId(`${panel}-code-error`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  fireEvent.click(screen.getByTestId(`${panel}-submit`))
  await waitFor(() => expect(r.sockets.last.lastSent('attendance.check_in')).toBeDefined())
  const msg = r.sockets.last.lastSent('attendance.check_in')!
  expect(msg.data).toEqual({ session_id: SID, code: 'K7P2QX', device: expect.stringMatching(/^[\w-]{16,64}$/) })

  sessions = [{ ...OPEN, check_in: { status: 'present', checked_in_at: DONE.checked_in_at, source: 'code' } }]
  act(() => r.sockets.last.receive({ type: 'ack', id: msg.id, ok: true, data: { check_in: DONE } }))
  const shown = await screen.findByTestId('checkin-confirmation')
  expect(shown).toHaveAttribute('data-status', 'present')
  expect(screen.getByTestId('checkin-confirmation-title')).toHaveTextContent('Présence enregistrée')
  expect(screen.getByTestId('checkin-confirmation-class')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('checkin-confirmation-group')).toHaveTextContent('TD1')
  // Org time (Casablanca, UTC+1 in January).
  expect(screen.getByTestId('checkin-confirmation-time')).toHaveTextContent('10:04')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // It stays until dismissed; then the session shows the record.
  fireEvent.click(screen.getByTestId('checkin-confirmation-dismiss'))
  expect(await screen.findByTestId(`${card}-status`)).toHaveTextContent('Présent · 10:04')
  expect(screen.queryByTestId(`${card}-check-in`)).not.toBeInTheDocument()
})

test('without a socket the check-in goes over REST; a late one is orange', async () => {
  const posted: unknown[] = []
  classBackend(() => [OPEN], {
    'POST /app/attendance/check-in': (init) => {
      posted.push(JSON.parse(String(init?.body)))
      return json(200, { check_in: { ...DONE, status: 'late', checked_in_at: '2026-01-15T09:15:00Z' } })
    },
  })
  renderApp('/home/classes/k1?tab=attendance')
  const card = `student-attendance-session-${SID}`
  fireEvent.click(await screen.findByTestId(`${card}-check-in`))
  fireEvent.change(screen.getByTestId(`${card}-panel-code`), { target: { value: 'K7P-2QX' } })
  fireEvent.click(screen.getByTestId(`${card}-panel-submit`))
  expect(await screen.findByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'late')
  expect(screen.getByTestId('checkin-confirmation-title')).toHaveTextContent('Enregistré en retard')
  expect(posted).toEqual([{ session_id: SID, code: 'K7P2QX', device: expect.stringMatching(/^[\w-]{16,64}$/) }])
})

test('errors: a wrong code, an expired one, the throttle with its wait, and no connection with a retry', async () => {
  const answers = [
    () => apiError(400, 'wrong_code'),
    () => apiError(400, 'code_expired'),
    () => apiError(429, 'rate_limited', { 'Retry-After': '42' }),
    () => Promise.reject(new TypeError('Failed to fetch')),
    () => json(200, { check_in: DONE }),
  ]
  let n = 0
  classBackend(() => [OPEN], { 'POST /app/attendance/check-in': () => answers[n++]!() })
  renderApp('/home/classes/k1?tab=attendance')
  const panel = `student-attendance-session-${SID}-panel`
  fireEvent.click(await screen.findByTestId(`student-attendance-session-${SID}-check-in`))
  fireEvent.change(screen.getByTestId(`${panel}-code`), { target: { value: 'K7P2QX' } })
  const submit = () => fireEvent.click(screen.getByTestId(`${panel}-submit`))

  submit()
  expect(await screen.findByTestId(`${panel}-error-message`)).toHaveTextContent('n’est pas celui de la séance')
  submit()
  await waitFor(() => expect(screen.getByTestId(`${panel}-error-message`)).toHaveTextContent('Code expiré'))
  submit()
  await waitFor(() => expect(screen.getByTestId(`${panel}-error-message`)).toHaveTextContent('Réessayez dans 42 s'))
  expect(screen.queryByTestId(`${panel}-error-retry`)).not.toBeInTheDocument()
  submit()
  await waitFor(() => expect(screen.getByTestId(`${panel}-error-message`)).toHaveTextContent('Pas de connexion'))
  fireEvent.click(screen.getByTestId(`${panel}-error-retry`))
  expect(await screen.findByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'present')
})

test("the socket's throttle answer shows the wait, and is not resent", async () => {
  classBackend(() => [OPEN])
  const r = renderApp('/home/classes/k1?tab=attendance')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))
  const panel = `student-attendance-session-${SID}-panel`
  fireEvent.click(await screen.findByTestId(`student-attendance-session-${SID}-check-in`))
  fireEvent.change(screen.getByTestId(`${panel}-code`), { target: { value: 'K7P2QX' } })
  fireEvent.click(screen.getByTestId(`${panel}-submit`))
  await waitFor(() => expect(r.sockets.last.lastSent('attendance.check_in')).toBeDefined())
  const msg = r.sockets.last.lastSent('attendance.check_in')!
  act(() => r.sockets.last.receive({ type: 'ack', id: msg.id, ok: false, error: { code: 'too_many_attempts', message: '37' } }))
  expect(await screen.findByTestId(`${panel}-error-message`)).toHaveTextContent('Réessayez dans 37 s')
  expect(r.sockets.last.sent.filter((m) => m.type === 'attendance.check_in')).toHaveLength(1)
})

test('the deep link, signed in: checks in with the token, drops it from the address, and the confirmation leads to the class', async () => {
  const posted: unknown[] = []
  classBackend(() => [], {
    'POST /app/attendance/check-in': (init) => {
      posted.push(JSON.parse(String(init?.body)))
      return json(200, { check_in: { ...DONE, source: 'qr' } })
    },
  })
  const r = renderApp(`/c/${SID}#t=${TOKEN}`)
  expect(await screen.findByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'present')
  expect(posted).toEqual([{ session_id: SID, token: TOKEN, device: expect.stringMatching(/^[\w-]{16,64}$/) }])
  expect(r.app.router.state.location.hash).toBe('')
  fireEvent.click(screen.getByTestId('checkin-confirmation-dismiss'))
  expect(await screen.findByTestId('student-class-header-title')).toHaveTextContent('L3 Info')
})

test('the deep link, signed out: the token becomes a ticket, the login comes back and redeems it once', async () => {
  const posted: unknown[] = []
  const api = fakeApi({
    account: null,
    routes: {
      'POST /public/attendance/tickets': (init) => {
        expect(JSON.parse(String(init?.body))).toEqual({ session_id: SID, token: TOKEN })
        return json(200, { ticket: '1730365200.mac', expires_at: '2099-01-01T00:00:00Z' })
      },
      'POST /app/auth/login': () => {
        api.state.account = STUDENT
        return json(200, { account: STUDENT })
      },
      'POST /app/attendance/check-in': (init) => {
        posted.push(JSON.parse(String(init?.body)))
        return json(200, { check_in: { ...DONE, source: 'qr' } })
      },
    },
  })
  const r = renderApp(`/c/${SID}#t=${TOKEN}`)
  expect(await screen.findByTestId('login-form', {}, { timeout: 3000 })).toBeInTheDocument()
  expect(r.app.router.state.location.search).toEqual({ returnTo: `/c/${SID}` })
  expect(peekTicket(SID)).toBe('1730365200.mac')

  fireEvent.change(screen.getByTestId('login-email'), { target: { value: 'amina@etu.test' } })
  fireEvent.change(screen.getByTestId('login-password'), { target: { value: 'correct horse' } })
  fireEvent.click(screen.getByTestId('login-submit'))
  expect(await screen.findByTestId('checkin-confirmation', {}, { timeout: 3000 })).toBeInTheDocument()
  expect(posted).toEqual([{ session_id: SID, ticket: '1730365200.mac', device: expect.stringMatching(/^[\w-]{16,64}$/) }])
  expect(peekTicket(SID)).toBeNull()
})

test('the deep link: an expired token signed out, no code signed in, and a professor', async () => {
  fakeApi({ account: null, routes: { 'POST /public/attendance/tickets': () => apiError(400, 'code_expired') } })
  const { unmount } = renderApp(`/c/${SID}#t=${TOKEN}`)
  expect(await screen.findByTestId('checkin-error-message')).toHaveTextContent('Code expiré')
  unmount()

  fakeApi({ account: STUDENT })
  const second = renderApp(`/c/${SID}`)
  expect(await screen.findByTestId('checkin-no-code-hint')).toHaveTextContent('scannez à nouveau')
  expectEveryElementHasTestId(second.container)
  second.unmount()

  fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a' } })
  renderApp(`/c/${SID}#t=${TOKEN}`)
  expect(await screen.findByTestId('checkin-not-student')).toHaveTextContent('réservé aux étudiants')
})

test('scanned links and typed codes', () => {
  expect(parseCheckInUrl(`https://kourassa.test/c/${SID}#t=${TOKEN}`)).toEqual({ sessionId: SID, token: TOKEN })
  expect(parseCheckInUrl(`https://kourassa.test/c/${SID.toUpperCase()}#t=${TOKEN}`)).toEqual({ sessionId: SID, token: TOKEN })
  expect(parseCheckInUrl(`https://kourassa.test/join?code=ABCDEFGH`)).toBeNull()
  expect(parseCheckInUrl(`https://kourassa.test/c/${SID}#t=short`)).toBeNull()
  expect(normalizeCode(' k7p-2qx ')).toBe('K7P2QX')
})

test('the confirmation stays when the session closes meanwhile, and Esc dismisses it', async () => {
  let sessions: unknown[] = [OPEN]
  classBackend(() => sessions, { 'POST /app/attendance/check-in': () => json(200, { check_in: DONE }) })
  const r = renderApp('/home/classes/k1?tab=attendance')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))
  const card = `student-attendance-session-${SID}`
  fireEvent.click(await screen.findByTestId(`${card}-check-in`))
  fireEvent.change(screen.getByTestId(`${card}-panel-code`), { target: { value: 'K7P2QX' } })
  fireEvent.click(screen.getByTestId(`${card}-panel-submit`))
  await waitFor(() => expect(r.sockets.last.lastSent('attendance.check_in')).toBeDefined())
  const msg = r.sockets.last.lastSent('attendance.check_in')!
  sessions = [{ ...OPEN, check_in: { status: 'present', checked_in_at: DONE.checked_in_at, source: 'code' } }]
  act(() => r.sockets.last.receive({ type: 'ack', id: msg.id, ok: true, data: { check_in: DONE } }))
  const dialog = await screen.findByTestId('checkin-confirmation')
  // The record is in the list at once (no second round trip).
  expect(screen.getByTestId(`${card}-status`)).toHaveTextContent('Présent')

  sessions = []
  act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k1', seq: 1, data: { session: SID, status: 'closed' } }))
  expect(await screen.findByTestId('student-attendance-none')).toBeInTheDocument()
  expect(screen.getByTestId('checkin-confirmation')).toBe(dialog)
  act(() => {
    dialog.dispatchEvent(new Event('close'))
  })
  await waitFor(() => expect(screen.queryByTestId('checkin-confirmation')).not.toBeInTheDocument())
  expect(screen.getByTestId('student-attendance')).toHaveFocus()
})

test('a record the professor already set (excused) is shown as it stands, not "Présent"', async () => {
  classBackend(() => [OPEN], { 'POST /app/attendance/check-in': () => json(200, { check_in: { ...DONE, status: 'excused', source: 'manual' } }) })
  renderApp('/home/classes/k1?tab=attendance')
  const card = `student-attendance-session-${SID}`
  fireEvent.click(await screen.findByTestId(`${card}-check-in`))
  fireEvent.change(screen.getByTestId(`${card}-panel-code`), { target: { value: 'K7P2QX' } })
  fireEvent.click(screen.getByTestId(`${card}-panel-submit`))
  expect(await screen.findByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'excused')
  expect(screen.getByTestId('checkin-confirmation-title')).toHaveTextContent('fixée par l’enseignant : Excusé')
})

// M7-T07: the student's unexcused absences against the class's limit, in
// their Présence section; live with the session events (a close counts).
test('the absence count against the limit: nothing without a limit, a warning at limit − 1, stronger at the limit', async () => {
  let absence: unknown = null
  classBackend(() => [], {}, () => absence)
  const r = renderApp('/home/classes/k1?tab=attendance')
  await screen.findByTestId('student-attendance-none')
  expect(screen.queryByTestId('student-absence')).not.toBeInTheDocument()
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))

  const close = (seq: number) => act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k1', seq, data: { session: SID, status: 'closed' } }))
  absence = { count: 2, limit: 4 }
  close(1)
  expect(await screen.findByTestId('student-absence-count')).toHaveTextContent('Absences non justifiées : 2 / 4')
  expect(screen.getByTestId('student-absence')).toHaveAttribute('data-level', 'ok')
  expect(screen.queryByTestId('student-absence-note')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  absence = { count: 3, limit: 4 }
  close(2)
  await waitFor(() => expect(screen.getByTestId('student-absence')).toHaveAttribute('data-level', 'warning'))
  expect(screen.getByTestId('student-absence')).toHaveClass('bg-warning-subtle')
  expect(screen.getByTestId('student-absence-note')).toHaveTextContent('Encore une absence non justifiée')

  absence = { count: 5, limit: 4 }
  close(3)
  await waitFor(() => expect(screen.getByTestId('student-absence')).toHaveAttribute('data-level', 'limit'))
  expect(screen.getByTestId('student-absence')).toHaveClass('bg-danger-subtle')
  expect(screen.getByTestId('student-absence-count')).toHaveTextContent('5 / 4')
  expect(screen.getByTestId('student-absence-note')).toHaveTextContent('Vous avez atteint la limite')
  // The section is the bell's #attendance target.
  expect(screen.getByTestId('student-class-section-attendance')).toHaveAttribute('id', 'attendance')

  // Arabic: count-neutral.
  fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  // The switch resets the queries (NAMES.md decision 6): the screen reloads before it reads.
  expect(await screen.findByTestId('student-absence-count')).toHaveTextContent('عدد الغيابات غير المبررة: 5 / 4')
  fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))

  // Limit 1: the first absence is the limit, no warning level before it.
  absence = { count: 0, limit: 1 }
  close(4)
  await waitFor(() => expect(screen.getByTestId('student-absence')).toHaveAttribute('data-level', 'ok'))
  // The limit turned off: nothing.
  absence = null
  close(5)
  await waitFor(() => expect(screen.queryByTestId('student-absence')).not.toBeInTheDocument())
})

test('a new absence alert in the bell refreshes the count (an excuse or a limit change tells nothing: stale until a reload or a session event)', async () => {
  let absence: unknown = { count: 3, limit: 4 }
  const api = classBackend(() => [], {}, () => absence)
  const r = renderApp('/home/classes/k1?tab=attendance')
  expect(await screen.findByTestId('student-absence-count')).toHaveTextContent('3 / 4')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))
  const reads = api.calls('GET /app/me/classes/k1/attendance').length
  // Another kind: the count is not read again.
  act(() => r.sockets.last.receive({ type: 'notification.created', topic: 'user:s1', seq: 1, data: { kind: 'grades.published' } }))
  await new Promise((res) => setTimeout(res, 20))
  expect(api.calls('GET /app/me/classes/k1/attendance')).toHaveLength(reads)
  absence = { count: 4, limit: 3 }
  act(() => r.sockets.last.receive({ type: 'notification.created', topic: 'user:s1', seq: 2, data: { kind: 'absence.limit' } }))
  await waitFor(() => expect(screen.getByTestId('student-absence-count')).toHaveTextContent('4 / 3'))
})

test('a check-in keeps the absence count', async () => {
  classBackend(() => [OPEN], { 'POST /app/attendance/check-in': () => json(200, { check_in: DONE }) }, () => ({ count: 1, limit: 3 }))
  renderApp('/home/classes/k1?tab=attendance')
  expect(await screen.findByTestId('student-absence-count')).toHaveTextContent('1 / 3')
  const card = `student-attendance-session-${SID}`
  fireEvent.click(await screen.findByTestId(`${card}-check-in`))
  fireEvent.change(screen.getByTestId(`${card}-panel-code`), { target: { value: 'K7P2QX' } })
  fireEvent.click(screen.getByTestId(`${card}-panel-submit`))
  await screen.findByTestId('checkin-confirmation')
  expect(screen.getByTestId('student-absence-count')).toHaveTextContent('1 / 3')
})

// H-T03: a cancel while the page is open is said, with no reason; the confirmation follows.
test('a session cancelled while open: the card goes, the page and the confirmation say it is cancelled', async () => {
  let sessions: unknown[] = [OPEN]
  classBackend(() => sessions, { 'POST /app/attendance/check-in': () => json(200, { check_in: DONE }) })
  const r = renderApp('/home/classes/k1?tab=attendance')
  const card = `student-attendance-session-${SID}`
  await screen.findByTestId(`${card}-check-in`)
  fireEvent.click(screen.getByTestId(`${card}-check-in`))
  fireEvent.change(screen.getByTestId(`${card}-panel-code`), { target: { value: 'K7P2QX' } })
  fireEvent.click(screen.getByTestId(`${card}-panel-submit`))
  expect(await screen.findByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'present')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))

  sessions = []
  act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k1', seq: 1, data: { session: SID, status: 'cancelled' } }))
  expect(await screen.findByTestId(`student-attendance-cancelled-${SID}`)).toHaveTextContent('TD1 · Séance annulée')
  await waitFor(() => expect(screen.queryByTestId(card)).not.toBeInTheDocument())
  expect(screen.queryByTestId('student-attendance-none')).not.toBeInTheDocument()
  expect(screen.getByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'cancelled')
  expect(screen.getByTestId('checkin-confirmation-title')).toHaveTextContent('Séance annulée')
  expect(screen.queryByTestId('checkin-confirmation-time')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test("a cancel of a session this student never had listed (another group's) says nothing", async () => {
  classBackend(() => [])
  const r = renderApp('/home/classes/k1?tab=attendance')
  expect(await screen.findByTestId('student-attendance-none')).toBeInTheDocument()
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))
  act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k1', seq: 1, data: { session: SID, status: 'cancelled' } }))
  expect(screen.queryByTestId(`student-attendance-cancelled-${SID}`)).not.toBeInTheDocument()
  expect(screen.getByTestId('student-attendance-none')).toBeInTheDocument()
})

test('checking in to a cancelled session says so', async () => {
  classBackend(() => [OPEN], { 'POST /app/attendance/check-in': () => apiError(409, 'session_cancelled') })
  renderApp('/home/classes/k1?tab=attendance')
  const card = `student-attendance-session-${SID}`
  fireEvent.click(await screen.findByTestId(`${card}-check-in`))
  fireEvent.change(screen.getByTestId(`${card}-panel-code`), { target: { value: 'K7P2QX' } })
  fireEvent.click(screen.getByTestId(`${card}-panel-submit`))
  expect(await screen.findByText('Cette séance a été annulée.')).toBeInTheDocument()
})

test('the session is a flat card, and the page renders right to left in Arabic', async () => {
  fakeApi({
    account: { ...STUDENT, locale: 'ar', prefs_saved: true },
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [OPEN], absence: null }),
    },
  })
  renderApp('/home/classes/k1?tab=attendance')
  const card = await screen.findByTestId(`student-attendance-session-${SID}-card`)
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(card).not.toHaveClass('shadow-sm')
  expect(card).toHaveClass('border')
})
