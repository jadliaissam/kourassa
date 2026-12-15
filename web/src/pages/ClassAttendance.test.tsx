import { QueryClient } from '@tanstack/react-query'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { attendanceKeys, wallClock, type AttendanceSession } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}

/** The class's sessions, kept in memory like the server. */
function attendanceBackend() {
  const sessions: AttendanceSession[] = []
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [{ id: 'td1', kind: 'td', name: 'TD1', members: 2 }] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: sessions.filter((s) => s.status !== 'closed') }),
      'GET /app/classes/k/timetable/slots': () => json(200, { slots: [], timezone: 'Africa/Casablanca' }),
      'POST /app/classes/k/attendance/sessions': (init) => {
        const b = JSON.parse(String(init!.body)) as { group_id: string | null; minutes: number; late_after_minutes: number; planned_for?: string; held_at?: string }
        if (b.held_at) {
          const s: AttendanceSession = {
            id: `s${sessions.length + 1}`, group_id: b.group_id, group_name: '', group_kind: '', status: 'closed', planned_for: null,
            opened_at: '2026-03-20T08:00:00Z', ends_at: '2026-03-20T10:00:00Z', late_after_minutes: b.late_after_minutes, closed_at: '2026-03-20T10:00:00Z',
            present: 0, late: 0, absent: 2, excused: 0,
          }
          sessions.push(s)
          return json(201, { session: s })
        }
        if (sessions.some((s) => s.status === 'open' && s.group_id === b.group_id) && !b.planned_for) return apiError(409, 'session_open')
        const start = b.planned_for ? '2026-03-26T09:00:00Z' : '2026-03-24T09:00:00Z'
        const s: AttendanceSession = {
          id: `s${sessions.length + 1}`, group_id: b.group_id, group_name: b.group_id ? 'TD1' : '', group_kind: b.group_id ? 'td' : '',
          status: b.planned_for ? 'planned' : 'open', planned_for: b.planned_for ? start : null, opened_at: b.planned_for ? null : start,
          ends_at: new Date(Date.parse(start) + b.minutes * 60_000).toISOString(), late_after_minutes: b.late_after_minutes, closed_at: null,
          present: 0, late: 0, absent: 0, excused: 0,
        }
        sessions.push(s)
        return json(201, { session: s })
      },
      'PUT /app/classes/k/attendance/sessions/*': (init, url) => {
        const s = sessions.find((x) => x.id === url.pathname.split('/')[6])!
        Object.assign(s, JSON.parse(String(init!.body)))
        return json(200, { session: s })
      },
      'POST /app/classes/k/attendance/sessions/*/close': (_init, url) => {
        const s = sessions.find((x) => x.id === url.pathname.split('/')[6])!
        s.status = 'closed'
        return json(200, { session: s })
      },
    },
  })
  return { ...api, sessions }
}

test('starting a session from the class header: the group and the class defaults, then the Attendance tab lists it', async () => {
  const { calls } = attendanceBackend()
  const { container } = renderApp('/workspace/org-a/classes/k')
  fireEvent.click(await screen.findByTestId('attendance-start'))
  const dialog = await screen.findByTestId('attendance-modal')
  expect(within(dialog).getByTestId('attendance-minutes')).toHaveValue(120)
  expect(within(dialog).getByTestId('attendance-late')).toHaveValue(10)
  await waitFor(() => expect(within(dialog).getByRole('option', { name: 'TD · TD1' })).toBeInTheDocument())
  fireEvent.change(within(dialog).getByTestId('attendance-group'), { target: { value: 'td1' } })
  fireEvent.change(within(dialog).getByTestId('attendance-minutes'), { target: { value: '90' } })
  fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
  expect(await screen.findByText('Séance démarrée.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/classes/k/attendance/sessions')[0]![1]!.body))).toEqual({ group_id: 'td1', minutes: 90, late_after_minutes: 10 })

  // In the org's zone: Casablanca was +01 on 2026-03-24 (after Ramadan).
  const row = await screen.findByTestId('attendance-session-s1')
  expect(within(row).getByTestId('attendance-session-s1-group')).toHaveTextContent('TD1')
  expect(within(row).getByTestId('attendance-session-s1-status')).toHaveTextContent('En cours')
  expect(within(row).getByTestId('attendance-session-s1-when')).toHaveTextContent('10:00 – 11:30 · retard après 10 min')
  // An open session can be projected (M1-T12).
  expect(within(row).getByTestId('attendance-session-s1-project')).toHaveAttribute('href', '/workspace/org-a/classes/k/sessions/s1/projector')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Closing asks first.
  fireEvent.click(within(row).getByTestId('attendance-session-s1-close'))
  const confirm = await screen.findByTestId('attendance-session-s1-confirm')
  fireEvent.click(within(confirm).getByTestId('attendance-session-s1-confirm-submit'))
  expect(await screen.findByText('Séance close ; les absents sont notés.')).toBeInTheDocument()
  expect(calls('POST /app/classes/k/attendance/sessions/s1/close')).toHaveLength(1)
  expect(await screen.findByTestId('attendance-empty')).toBeInTheDocument()
})

test('planning a session sends a local date and time; a second open session of a group is explained', async () => {
  const { calls } = attendanceBackend()
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-empty')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('attendance-plan'))
  let dialog = await screen.findByTestId('attendance-modal')
  fireEvent.click(within(dialog).getByTestId('attendance-when-planned'))
  fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
  // The date is required: nothing is sent without it.
  expect(calls('POST /app/classes/k/attendance/sessions')).toHaveLength(0)
  fireEvent.change(within(dialog).getByTestId('attendance-planned-for'), { target: { value: '2026-11-02T09:00' } })
  fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
  expect(await screen.findByText('Séance planifiée.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/classes/k/attendance/sessions')[0]![1]!.body))).toEqual({
    group_id: null, minutes: 120, late_after_minutes: 10, planned_for: '2026-11-02T09:00',
  })
  const row = await screen.findByTestId('attendance-session-s1')
  expect(within(row).getByTestId('attendance-session-s1-status')).toHaveTextContent('Planifiée')
  expect(within(row).getByTestId('attendance-session-s1-group')).toHaveTextContent('Toute la classe')
  expect(within(row).getByTestId('attendance-session-s1-open')).toBeInTheDocument()

  // Editing sends only what changed: never the start read back through this browser's tzdata.
  fireEvent.click(within(row).getByTestId('attendance-session-s1-menu'))
  fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
  dialog = await screen.findByTestId('attendance-modal')
  fireEvent.change(within(dialog).getByTestId('attendance-late'), { target: { value: '5' } })
  fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
  expect(await screen.findByText('Séance enregistrée.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('PUT /app/classes/k/attendance/sessions/s1')[0]![1]!.body))).toEqual({ late_after_minutes: 5 })

  // Two open sessions for the whole class: the server refuses the second.
  for (let i = 0; i < 2; i++) {
    fireEvent.click(screen.getByTestId('attendance-plan'))
    dialog = await screen.findByTestId('attendance-modal')
    fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
    if (i === 0) expect(await screen.findByText('Séance démarrée.')).toBeInTheDocument()
  }
  expect(await within(dialog).findByTestId('attendance-form-error')).toHaveTextContent('Une séance est déjà en cours')
})

test('recording a past session sends held_at and creates it closed', async () => {
  const { calls } = attendanceBackend()
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-empty')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('attendance-plan'))
  const dialog = await screen.findByTestId('attendance-modal')
  fireEvent.click(within(dialog).getByTestId('attendance-when-past'))
  expect(within(dialog).getByTestId('attendance-modal-submit')).toHaveTextContent('Enregistrer la séance')
  fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
  // The date is required: nothing is sent without it.
  expect(calls('POST /app/classes/k/attendance/sessions')).toHaveLength(0)
  fireEvent.change(within(dialog).getByTestId('attendance-held-at'), { target: { value: '2026-03-20T08:00' } })
  fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
  expect(await screen.findByText('Séance passée enregistrée.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/classes/k/attendance/sessions')[0]![1]!.body))).toEqual({
    group_id: null, minutes: 120, late_after_minutes: 10, held_at: '2026-03-20T08:00',
  })
})

test('an attendance.session event on a class topic refetches that class sessions', () => {
  const qc = new QueryClient()
  const spy = vi.spyOn(qc, 'invalidateQueries')
  events.apply({ type: 'attendance.session', topic: 'class:k', seq: 3, ts: '2026-10-31T09:00:00Z', data: { session: 's1', status: 'closed' } }, qc)
  expect(spy).toHaveBeenCalledWith({ queryKey: attendanceKeys.current('k') })
})

test('wallClock gives the org-zone wall time a datetime-local input shows', () => {
  // +00 during Ramadan 2026, +01 after (the dates every tzdata agrees on).
  expect(wallClock('2026-03-10T09:00:00Z', 'Africa/Casablanca')).toBe('2026-03-10T09:00')
  expect(wallClock('2026-03-24T09:00:00Z', 'Africa/Casablanca')).toBe('2026-03-24T10:00')
})

// M7-T09: an org far from UTC. 09:00 in Honolulu (UTC−10) is 19:00 UTC: the
// default zone (Casablanca) would show 19:00 and send it as a change.
test('a planned session in a Pacific/Honolulu org reads 09:00 Honolulu; only what changed is sent', async () => {
  const b = attendanceBackend()
  inZone(b, 'Pacific/Honolulu')
  b.sessions.push({
    id: 's1', group_id: null, group_name: '', group_kind: '', status: 'planned', planned_for: '2026-12-01T19:00:00Z', opened_at: null,
    ends_at: '2026-12-01T21:00:00Z', late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0,
  })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('attendance-session-s1-menu'))
  fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
  const dialog = await screen.findByTestId('attendance-modal')
  expect(within(dialog).getByTestId('attendance-planned-for')).toHaveValue('2026-12-01T09:00')
  expect(within(dialog).getByTestId('attendance-planned-for-label')).toHaveTextContent('Date et heure (Pacific/Honolulu)')
  fireEvent.change(within(dialog).getByTestId('attendance-late'), { target: { value: '5' } })
  fireEvent.click(within(dialog).getByTestId('attendance-modal-submit'))
  expect(await screen.findByText('Séance enregistrée.')).toBeInTheDocument()
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/attendance/sessions/s1')[0]![1]!.body))).toEqual({ late_after_minutes: 5 })
})
