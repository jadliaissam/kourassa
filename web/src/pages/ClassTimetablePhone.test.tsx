import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { AttendanceSession } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'
import type { TimetableSlot } from '../workspace/timetable-api'

// The timetable on a phone (UX5-T04): jsdom's matchMedia matches nothing, which is a phone.

// Only Date is faked where a test pins the clock: the queries' timers stay real.
afterEach(() => vi.useRealTimers())
const pinClock = (iso: string) => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(iso))
}

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}

const slot = (over: Partial<TimetableSlot>): TimetableSlot => ({
  id: 'x', group_id: null, weekday: 1, starts_local: '08:30', minutes: 120, room: '', active_from: '2026-11-16', active_to: null, ...over,
})

const planned = (over: Partial<AttendanceSession>): AttendanceSession => ({
  id: 's', group_id: null, group_name: '', group_kind: '', status: 'planned', planned_for: '2026-12-07T08:30:00Z', opened_at: null,
  ends_at: '2026-12-07T10:30:00Z', late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0, slot_id: null, room: '', ...over,
})

function timetableBackend({ slots = [] as TimetableSlot[], sessions = [] as AttendanceSession[], cls = CLASS, account = PROF, zone = 'Africa/Casablanca', post = undefined as (() => Response) | undefined, gone = false } = {}) {
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: zone }] }),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/classes/k/groups': () => json(200, { groups: [{ id: 'td1', kind: 'td', name: 'TD1', members: 2 }] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions }),
      'GET /app/classes/k/timetable/slots': () => json(200, { slots, timezone: zone }),
      'POST /app/classes/k/timetable/slots': (init) => {
        if (post) return post()
        const b = JSON.parse(String(init!.body)) as TimetableSlot
        const s = { ...b, id: `t${slots.length + 1}` }
        slots.push(s)
        sessions.push(planned({ id: `g${sessions.length + 1}`, slot_id: s.id, room: s.room }))
        return json(201, { slot: s, created: 2 })
      },
      'PUT /app/classes/k/timetable/slots/*': (init, url) => {
        // Deleted elsewhere: this slot is gone from the server.
        if (gone) {
          slots.splice(slots.findIndex((x) => x.id === url.pathname.split('/').pop()), 1)
          return apiError(404, 'not_found')
        }
        const s = slots.find((x) => x.id === url.pathname.split('/').pop())!
        Object.assign(s, JSON.parse(String(init!.body)))
        return json(200, { slot: s, created: 2, removed: 2 })
      },
      'DELETE /app/classes/k/timetable/slots/*': (_init, url) => {
        const i = slots.findIndex((x) => x.id === url.pathname.split('/').pop())
        slots.splice(i, 1)
        if (gone) return apiError(404, 'not_found')
        return new Response(null, { status: 204 })
      },
    },
  })
  return { ...api, slots, sessions }
}


test('phone: the week is a strip of day columns, the selected slot opens the bottom sheet, the sheet saves with the same rules', async () => {
  pinClock('2026-11-16T23:30:00Z')
  const b = timetableBackend({ slots: [slot({ id: 't1', weekday: 1, starts_local: '14:00', minutes: 120, room: 'RC3' })] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  const week = await screen.findByTestId('timetable-phone-week')
  expect(screen.queryByTestId('timetable-scroll')).toBeNull()
  expect(within(week).getByTestId('timetable-slot-t1-select')).toHaveAttribute('aria-pressed', 'true')
  expect(within(week).getByTestId('timetable-slot-t1-time')).toHaveTextContent('14:00')
  expect(screen.getByTestId('timetable-slot-t1-when')).toHaveTextContent('lundi · 14:00–16:00 (120 min)')
  // Edit: the sheet (a dialog) holds the weekday chips; an empty start is refused locally.
  fireEvent.click(screen.getByTestId('timetable-slot-t1-edit'))
  const sheet = await screen.findByTestId('timetable-modal')
  expect(sheet.tagName).toBe('DIALOG')
  expect(within(sheet).getByTestId('timetable-weekday-1')).toHaveAttribute('aria-checked', 'true')
  expect(within(sheet).getByTestId('timetable-start')).toHaveValue('14:00')
  fireEvent.click(within(sheet).getByTestId('timetable-weekday-3'))
  expect(within(sheet).getByTestId('timetable-weekday-3')).toHaveAttribute('aria-checked', 'true')
  fireEvent.change(within(sheet).getByTestId('timetable-start'), { target: { value: '' } })
  fireEvent.click(within(sheet).getByTestId('timetable-modal-submit'))
  expect(await within(sheet).findByText('Choisissez une heure de début (HH:MM).')).toBeInTheDocument()
  expect(b.calls('PUT /app/classes/k/timetable/slots/t1')).toHaveLength(0)
  fireEvent.change(within(sheet).getByTestId('timetable-start'), { target: { value: '15:00' } })
  fireEvent.click(within(sheet).getByTestId('timetable-modal-submit'))
  await waitFor(() => expect(b.calls('PUT /app/classes/k/timetable/slots/t1')).toHaveLength(1))
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/timetable/slots/t1')[0]![1]!.body))).toEqual({ weekday: 3, starts_local: '15:00' })
  await waitFor(() => expect(screen.queryByTestId('timetable-modal')).toBeNull())
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('phone: adding a slot sends the chips weekday; deleting goes through the sheet and a confirmation', async () => {
  pinClock('2026-11-16T23:30:00Z')
  const b = timetableBackend({ slots: [slot({ id: 't1', weekday: 2, starts_local: '10:00' })] })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  await screen.findByTestId('timetable-phone-week')
  fireEvent.click(await screen.findByTestId('timetable-add'))
  const sheet = await screen.findByTestId('timetable-modal')
  expect(within(sheet).queryByTestId('timetable-modal-delete')).toBeNull()
  fireEvent.click(within(sheet).getByTestId('timetable-weekday-4'))
  fireEvent.change(within(sheet).getByTestId('timetable-start'), { target: { value: '08:00' } })
  fireEvent.click(within(sheet).getByTestId('timetable-modal-submit'))
  await waitFor(() => expect(b.calls('POST /app/classes/k/timetable/slots')).toHaveLength(1))
  expect(JSON.parse(String(b.calls('POST /app/classes/k/timetable/slots')[0]![1]!.body))).toMatchObject({ weekday: 4, starts_local: '08:00', minutes: 120 })
  await waitFor(() => expect(screen.queryByTestId('timetable-modal')).toBeNull())
  // Delete from the sheet of the selected slot.
  fireEvent.click(screen.getByTestId('timetable-slot-t1-select'))
  fireEvent.click(screen.getByTestId('timetable-slot-t1-edit'))
  fireEvent.click(await screen.findByTestId('timetable-modal-delete'))
  await waitFor(() => expect(screen.queryByTestId('timetable-modal')).toBeNull())
  fireEvent.click(await screen.findByTestId('timetable-delete-submit'))
  await waitFor(() => expect(b.calls('DELETE /app/classes/k/timetable/slots/t1')).toHaveLength(1))
})

test('phone: the live card offers Ouvrir and Télécommande (the remote), not Projeter; the view switch fills the width', async () => {
  timetableBackend({
    sessions: [planned({ id: 'o1', status: 'open', planned_for: null, opened_at: '2026-11-22T10:00:00Z', ends_at: '2026-11-22T12:00:00Z', present: 3 })],
  })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  const remote = await screen.findByTestId('attendance-session-o1-remote')
  expect(remote).toHaveAttribute('href', expect.stringContaining('/sessions/o1/live?remote=true'))
  expect(screen.getByTestId('attendance-session-o1-live')).toHaveAttribute('href', expect.stringMatching(/\/sessions\/o1\/live$/))
  expect(remote).toHaveClass('md:hidden')
  expect(screen.getByTestId('attendance-session-o1-project')).toHaveClass('max-md:hidden')
  expect(screen.getByTestId('attendance-view')).toHaveClass('w-full')
  expectEveryElementHasTestId(container)
})
