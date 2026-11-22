import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { recentMonths } from '../attendance/months'
import { sessionRate } from '../attendance/months'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { cursorBefore, type AttendanceSession } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'

// The redesigned Presence tab (UX5-T02): live banner, upcoming list, past
// sessions with the to-verify filter, the auto-open card.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null, attendance_auto_open: false,
}
const base = { group_id: null, group_name: '', group_kind: '' as const, late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0 }
const open: AttendanceSession = { ...base, id: 'o1', status: 'open', planned_for: null, opened_at: new Date(Date.now() - 3 * 60_000).toISOString(), ends_at: new Date(Date.now() + 90 * 60_000).toISOString(), present: 20, late: 2, slot_id: 't1', room: 'RC3' }
const planned: AttendanceSession = { ...base, id: 'p1', status: 'planned', planned_for: '2030-12-02T14:00:00Z', opened_at: null, ends_at: '2030-12-02T16:00:00Z', slot_id: 't1', room: 'RC3' }
const manual: AttendanceSession = { ...planned, id: 'p2', slot_id: null, room: '' }
const closed = (id: string, over: Partial<AttendanceSession> = {}): AttendanceSession => ({ ...base, id, status: 'closed', planned_for: null, opened_at: '2026-11-19T12:48:00Z', ends_at: '2026-11-19T14:48:00Z', closed_at: '2026-11-19T14:48:00Z', absent: 40, ...over })

function backend({ cls = CLASS, account = PROF, sessions = [] as AttendanceSession[], past = [] as AttendanceSession[] } = {}) {
  let toVerify = past.filter((s) => s.to_verify)
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions }),
      'GET /app/classes/k/attendance/past': (_i, url) => {
        const only = url.searchParams.get('to_verify') === 'true'
        const rows = past.filter((s) => !only || toVerify.some((t) => t.id === s.id))
        return json(200, { sessions: rows.map((s) => ({ ...s, to_verify: toVerify.some((t) => t.id === s.id) })), next: '', to_verify_count: toVerify.length })
      },
      'GET /app/classes/k/timetable/slots': () => json(200, { slots: [], timezone: 'Africa/Casablanca' }),
      'POST /app/classes/k/attendance/sessions/*/verify': (_i, url) => {
        toVerify = toVerify.filter((s) => s.id !== url.pathname.split('/')[6])
        return json(200, { session: past[0] })
      },
      'PUT /app/classes/k/attendance-settings': (init) => json(200, { class: { ...cls, ...JSON.parse(String(init!.body)) } }),
    },
  })
  return api
}

test('an open session: the live banner with arrived, the late countdown and the way to the live screen', async () => {
  backend({ sessions: [open] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-session-o1-arrived')).toHaveTextContent('22')
  expect(screen.getByTestId('attendance-session-o1-counts')).toHaveTextContent('20 présents · 2 en retard')
  expect(screen.getByTestId('attendance-session-o1-late-countdown')).toHaveTextContent(/Retard dans \d+:\d\d/)
  expect(screen.getByTestId('attendance-session-o1-live')).toHaveAttribute('href', '/workspace/org-a/classes/k/sessions/o1/live')
  expect(screen.getByTestId('attendance-session-o1-room')).toHaveTextContent('Salle RC3')
  expect(screen.getByTestId('attendance-session-o1-when')).toHaveTextContent('créée par l’emploi du temps')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the upcoming list: manual vs timetable, the auto-open time follows the class switch, "Ouvrir maintenant"', async () => {
  const b = backend({ sessions: [planned, manual] })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-session-p1-generated')).toHaveTextContent('Emploi du temps')
  expect(screen.getByTestId('attendance-session-p2-manual')).toHaveTextContent('Manuelle')
  expect(screen.queryByTestId('attendance-session-p1-auto')).toBeNull()
  // The switch card turns the auto-open on; the rows then say when each opens.
  const sw = screen.getByTestId('attendance-auto-open')
  expect(sw).not.toBeChecked()
  expect(screen.getByTestId('attendance-auto-close')).toHaveTextContent('se ferme toujours d’elle-même')
  expect(screen.queryByText(/Clore automatiquement/)).toBeNull()
  fireEvent.click(sw)
  await waitFor(() => expect(b.calls('PUT /app/classes/k/attendance-settings')).toHaveLength(1))
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/attendance-settings')[0]![1]!.body))).toEqual({ attendance_auto_open: true })
  expect(await screen.findByTestId('attendance-session-p1-auto')).toHaveTextContent('Auto · ouvre à 14:00')
  expect(screen.getByTestId('attendance-session-p1-open')).toBeInTheDocument()
})

test('past sessions: the to-verify chip and its count, the flag, and "Confirmer" calls the verify route', async () => {
  const b = backend({ past: [closed('c1', { to_verify: true }), closed('c2', { present: 29, late: 4, absent: 6, excused: 1 })] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  await waitFor(() => expect(screen.getByTestId('attendance-past-verify-count')).toHaveTextContent('1'))
  expect(screen.getByTestId('attendance-past-c1-flag')).toHaveTextContent('Aucun check-in · à vérifier')
  expect(screen.queryByTestId('attendance-past-c2-flag')).toBeNull()
  expect(screen.getByTestId('attendance-past-c2-rate')).toHaveTextContent('83')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('attendance-past-verify'))
  expect(await screen.findByTestId('attendance-past-c1')).toBeInTheDocument()
  expect(screen.queryByTestId('attendance-past-c2')).toBeNull()
  expect(b.calls('GET /app/classes/k/attendance/past').some(([u]) => String(u).includes('to_verify=true'))).toBe(true)

  fireEvent.click(screen.getByTestId('attendance-past-c1-verify'))
  expect(await screen.findByText('Séance confirmée.')).toBeInTheDocument()
  expect(b.calls('POST /app/classes/k/attendance/sessions/c1/verify')).toHaveLength(1)
  expect(await screen.findByTestId('attendance-past-empty')).toHaveTextContent('Aucune séance à vérifier.')
})

test.each([
  ['an archived class', { cls: { ...CLASS, archived_at: '2026-11-01T10:00:00Z' } }],
  ['an impersonation', { account: { ...PROF, impersonator_id: 'admin-1' } }],
])('read-only on %s: no write is offered', async (_name, opts) => {
  backend({ sessions: [open, planned], past: [closed('c1', { to_verify: true })], ...opts })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-session-o1-live')).toBeInTheDocument()
  expect(await screen.findByTestId('attendance-past-c1-flag')).toBeInTheDocument()
  expect(screen.queryByTestId('attendance-session-o1-close')).toBeNull()
  expect(screen.queryByTestId('attendance-session-p1-open')).toBeNull()
  expect(screen.queryByTestId('attendance-session-p1-menu')).toBeNull()
  expect(screen.queryByTestId('attendance-plan')).toBeNull()
  expect(screen.queryByTestId('attendance-past-c1-verify')).toBeNull()
  expect(screen.getByTestId('attendance-auto-open')).toBeDisabled()
})

test('the view switch: segmented control, grid view on demand', async () => {
  backend()
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('attendance-view-grid'))
  expect(await screen.findByTestId('attendance-grid-section')).toBeInTheDocument()
  expect(within(screen.getByTestId('attendance-view')).getAllByRole('tab')).toHaveLength(3)
})

test('month helpers: months in the org zone, a cursor that sorts after every id, the session rate', () => {
  const months = recentMonths(Date.parse('2026-11-22T10:00:00Z'), 'Africa/Casablanca', 'fr', 3)
  expect(months.map((m) => m.value)).toEqual(['2026-11', '2026-10', '2026-09'])
  expect(months[0]!.label).toBe('Novembre 2026')
  expect(months[0]!.endMs).toBe(months[0]!.startMs + 30 * 86_400_000)
  expect(cursorBefore(1_000)).toBe('1000000_ffffffff-ffff-ffff-ffff-ffffffffffff')
  expect(sessionRate({ present: 29, late: 4, absent: 6, excused: 1 })).toBeCloseTo(82.5)
  expect(sessionRate({ present: 0, late: 0, absent: 0, excused: 0 })).toBeNull()
})
