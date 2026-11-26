import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import type { MockSocket } from '../test/mockSocket'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { AttendanceSession, ProjectorState, RosterState } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'

// Cancelling a session (H-T01s, H-T03): the dialog and its refusals, the
// cancelled state on the Presence tab, the live screen, the phone remote and
// the projector.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] })
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
// Far ahead: a session is cancellable until it ends.
const PLANNED: AttendanceSession = {
  id: 's1', group_id: null, group_name: '', group_kind: '', status: 'planned', planned_for: '2099-03-26T09:00:00Z', opened_at: null,
  ends_at: '2099-03-26T11:00:00Z', late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0,
}
const OPEN: AttendanceSession = { ...PLANNED, id: 's2', status: 'open', planned_for: null, opened_at: '2099-03-26T09:00:00Z' }
const cancelledOf = (s: AttendanceSession): AttendanceSession => ({ ...s, status: 'cancelled', cancelled_at: '2026-03-24T08:00:00Z', cancel_reason: 'Grève des transports' })

const cancelPath = (id: string) => `POST /app/classes/k/attendance/sessions/${id}/cancel`

function presence(list: AttendanceSession[], { account = PROF, refusal = '' } = {}) {
  const sessions = [...list]
  const cancel = (id: string) => () => {
    const at = sessions.findIndex((s) => s.id === id)
    if (refusal) {
      sessions.splice(at, 1)
      return apiError(409, refusal)
    }
    sessions[at] = cancelledOf(sessions[at]!)
    return json(200, { session: sessions[at] })
  }
  return fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': ORGS,
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions }),
      'GET /app/classes/k/timetable/slots': () => json(200, { slots: [], timezone: 'Africa/Casablanca' }),
      [cancelPath('s1')]: cancel('s1'),
      [cancelPath('s2')]: cancel('s2'),
    },
  })
}

test('a planned session is cancelled from its menu with a required reason, then stays listed with no action', async () => {
  const api = presence([PLANNED])
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  const id = 'attendance-session-s1'
  fireEvent.click(await screen.findByTestId(`${id}-menu`))
  fireEvent.click(await screen.findByTestId(`${id}-cancel`))
  const dialog = await screen.findByTestId(`${id}-cancel-dialog`)
  expect(within(dialog).getByTestId(`${id}-cancel-dialog-message`)).toHaveTextContent('définitive')
  expect(within(dialog).getByTestId(`${id}-cancel-dialog-message`)).toHaveTextContent('pas le motif')
  expect(within(dialog).getByTestId(`${id}-cancel-dialog-reason`)).toHaveAttribute('maxlength', '500')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // A blank reason sends nothing.
  fireEvent.change(within(dialog).getByTestId(`${id}-cancel-dialog-reason`), { target: { value: '   ' } })
  fireEvent.click(within(dialog).getByTestId(`${id}-cancel-dialog-submit`))
  expect(within(dialog).getByTestId(`${id}-cancel-dialog-reason-error`)).toHaveTextContent('Indiquez le motif')
  expect(api.calls(cancelPath('s1'))).toHaveLength(0)

  fireEvent.change(within(dialog).getByTestId(`${id}-cancel-dialog-reason`), { target: { value: ' Grève des transports ' } })
  fireEvent.click(within(dialog).getByTestId(`${id}-cancel-dialog-submit`))
  expect(await screen.findByText('Séance annulée.')).toBeInTheDocument()
  expect(JSON.parse(String(api.calls(cancelPath('s1'))[0]![1]!.body))).toEqual({ reason: 'Grève des transports' })
  expect(await screen.findByTestId(`${id}-cancel-reason`)).toHaveTextContent('Grève des transports')
  expect(screen.getByTestId(`${id}-status`)).toHaveTextContent('Annulée')
  expect(screen.getByTestId(`${id}-cancelled-at`)).toHaveTextContent('Annulée le')
  expect(screen.queryByTestId(`${id}-actions`)).not.toBeInTheDocument()
  expect(screen.queryByTestId(`${id}-cancel-dialog`)).not.toBeInTheDocument()
})

test('an open session is cancelled from its banner; a 409 says why and reads the list again', async () => {
  presence([OPEN], { refusal: 'session_ended' })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('attendance-session-s2-cancel'))
  const dialog = await screen.findByTestId('attendance-session-s2-cancel-dialog')
  fireEvent.change(within(dialog).getByTestId('attendance-session-s2-cancel-dialog-reason'), { target: { value: 'x' } })
  fireEvent.click(within(dialog).getByTestId('attendance-session-s2-cancel-dialog-submit'))
  expect(await screen.findByText(/elle ne peut plus être annulée/)).toBeInTheDocument()
  expect(await screen.findByTestId('attendance-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('attendance-session-s2-cancel-dialog')).not.toBeInTheDocument()
})

test('no cancel once the session has ended', async () => {
  presence([{ ...PLANNED, ends_at: '2020-03-26T11:00:00Z' }, { ...OPEN, ends_at: '2020-03-26T11:00:00Z' }])
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('attendance-session-s1-menu'))
  expect(await screen.findByTestId('attendance-session-s1-delete')).toBeInTheDocument()
  expect(screen.queryByTestId('attendance-session-s1-cancel')).not.toBeInTheDocument()
  expect(screen.getByTestId('attendance-session-s2-live')).toBeInTheDocument()
  expect(screen.queryByTestId('attendance-session-s2-cancel')).not.toBeInTheDocument()
})

test('an impersonation sees the cancelled state and no cancel', async () => {
  presence([OPEN, cancelledOf(PLANNED)], { account: { ...PROF, impersonator_id: 'admin-1' } as Account })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-session-s1-cancel-reason')).toBeInTheDocument()
  expect(screen.queryByTestId('attendance-session-s2-cancel')).not.toBeInTheDocument()
})

/* ----------------------- Live screen and phone remote ---------------------- */

const PATH = '/workspace/org-a/classes/k/sessions/s2/live'
const STATE: RosterState = {
  session_id: 's2', class_id: 'k', class_title: 'L3 Info', group_name: 'TD1', status: 'open',
  opened_at: '2099-03-26T09:00:00Z', ends_at: '2099-03-26T11:00:00Z', late_after_minutes: 10, now: '2099-03-26T09:05:00Z',
  members: [
    { member_id: 'm1', name: 'Amina Benali', status: 'present', checked_in_at: '2099-03-26T09:02:00Z', source: 'qr' },
    { member_id: 'm2', name: 'Élodie Martin', status: null, checked_in_at: null, source: null },
  ],
}

async function answer(socket: MockSocket, reply: RosterState, nth = 1) {
  await waitFor(() => expect(socket.sent.filter((m) => m.type === 'attendance.roster')).toHaveLength(nth))
  const msg = socket.lastSent('attendance.roster')!
  act(() => socket.receive({ type: 'ack', id: msg.id, ok: true, data: reply }))
}

async function live(path = PATH, state = STATE) {
  const api = presence([OPEN])
  const r = renderApp(path)
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await answer(r.sockets.last, state)
  return { ...r, api }
}

async function submitCancel() {
  fireEvent.click(await screen.findByTestId('live-cancel'))
  fireEvent.change(await screen.findByTestId('live-cancel-dialog-reason'), { target: { value: 'Grève des transports' } })
  fireEvent.click(screen.getByTestId('live-cancel-dialog-submit'))
}

async function expectCancelled() {
  expect(await screen.findByTestId('live-cancelled')).toHaveTextContent('Séance annulée')
  expect(await screen.findByTestId('live-cancel-reason')).toHaveTextContent('Grève des transports')
  expect(screen.getByTestId('live-cancelled-at')).toHaveTextContent('Annulée le')
  expect(screen.getByTestId('live-status')).toHaveTextContent('Annulée')
  for (const gone of ['live-cancel', 'live-close', 'live-project', 'live-remote', 'live-closed', 'live-row-m1-correct', 'live-row-m2-mark', 'live-step']) {
    expect(screen.queryByTestId(gone)).not.toBeInTheDocument()
  }
  expect(screen.getByTestId('live-row-m1-name')).toBeDisabled()
}

describe('on a laptop', () => {
  stubDesktopViewport()

  test('the live screen cancels, then shows the cancelled state with no action', async () => {
    const { sockets, container } = await live()
    await submitCancel()
    await answer(sockets.last, { ...STATE, status: 'cancelled' }, 2)
    await expectCancelled()
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })
})

test('the phone remote cancels too, and leaves its stepper', async () => {
  const { sockets } = await live(`${PATH}?remote=1`)
  expect(await screen.findByTestId('live-step')).toBeInTheDocument()
  await submitCancel()
  await answer(sockets.last, { ...STATE, status: 'cancelled' }, 2)
  await expectCancelled()
  expect(screen.queryByTestId('live-actions')).not.toBeInTheDocument()
})

test('a read-only or ended session offers no cancel', async () => {
  await live(PATH, { ...STATE, read_only: 'class_archived' })
  expect(await screen.findByTestId('live-closed')).toBeInTheDocument()
  expect(screen.queryByTestId('live-cancel')).not.toBeInTheDocument()
})

test('the projector follows a cancel made elsewhere: no code, it says cancelled', async () => {
  fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': ORGS } })
  const state: Omit<ProjectorState, 'fetched_at'> = {
    session_id: 's2', class_id: 'k', class_title: 'L3 Info', group_name: 'TD1', status: 'open',
    opened_at: STATE.opened_at, ends_at: STATE.ends_at, late_after_minutes: 10, show_names: true, present: 1, late: 0, ticker: [],
    code: { token: 'tok_tok_tok_tok_', code: 'K7P2QX', valid_until: '2099-03-26T09:05:20Z', step_seconds: 20 },
    url: 'https://kourassa.test/c/s2#t=tok_tok_tok_tok_', now: STATE.now,
  }
  const r = renderApp('/workspace/org-a/classes/k/sessions/s2/projector')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  const reply = async (data: typeof state, nth: number) => {
    await waitFor(() => expect(r.sockets.last.sent.filter((m) => m.type === 'attendance.projector')).toHaveLength(nth))
    const msg = r.sockets.last.lastSent('attendance.projector')!
    act(() => r.sockets.last.receive({ type: 'ack', id: msg.id, ok: true, data }))
  }
  await reply(state, 1)
  expect(await screen.findByTestId('projector-code')).toBeInTheDocument()
  act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k', seq: 1, data: { session: 's2', status: 'cancelled' } }))
  await reply({ ...state, status: 'cancelled', code: undefined, url: undefined }, 2)
  expect(await screen.findByTestId('projector-closed')).toHaveTextContent('Cette séance est annulée.')
  expect(screen.queryByTestId('projector-code')).not.toBeInTheDocument()
})
