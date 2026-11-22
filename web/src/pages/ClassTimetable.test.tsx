import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { AttendanceSession } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'
import type { TimetableSlot } from '../workspace/timetable-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The "Emploi du temps" section of the Présence tab (M7-T06b).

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

test('the slots by weekday and start, in the named zone; generated sessions are marked with their room', async () => {
  const b = timetableBackend({
    slots: [
      slot({ id: 't2', weekday: 3, starts_local: '14:00', minutes: 90, group_id: 'td1', room: 'B12', active_to: '2027-01-31' }),
      slot({ id: 't3', weekday: 1, starts_local: '10:45' }),
      slot({ id: 't1', weekday: 1, starts_local: '08:30' }),
    ],
    sessions: [planned({ id: 'g1', slot_id: 't2', room: 'B12' }), planned({ id: 'h1' })],
  })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  const section = await screen.findByTestId('timetable')
  expect(await within(section).findByTestId('timetable-zone')).toHaveTextContent('Heures dans le fuseau Africa/Casablanca')
  expect(within(section).getByTestId('timetable-day-1-name')).toHaveTextContent('lun.')
  expect(within(section).getByTestId('timetable-day-3-name')).toHaveTextContent('mer.')
  // Monday to Saturday always; Sunday only with a slot.
  expect(within(section).getByTestId('timetable-day-6-name')).toBeInTheDocument()
  expect(within(section).queryByTestId('timetable-day-7-name')).toBeNull()
  // The slots as blocks of the week grid, by day then start.
  const rows = [...section.querySelectorAll('li[data-testid^="timetable-slot-"]')].map((el) => el.getAttribute('data-testid'))
  expect(rows).toEqual(['timetable-slot-t1', 'timetable-slot-t3', 'timetable-slot-t2'])
  expect(screen.getByTestId('timetable-slot-t3-time')).toHaveTextContent('10:45–12:45')
  // The first slot is selected: its details with the edit and delete actions.
  expect(screen.getByTestId('timetable-slot-t1-when')).toHaveTextContent('lundi · 08:30–10:30 (120 min)')
  expect(screen.getByTestId('timetable-slot-t1-group')).toHaveTextContent('Toute la classe')
  expect(screen.getByTestId('timetable-slot-t1-dates')).toHaveTextContent('À partir du 16 nov. 2026')
  fireEvent.click(screen.getByTestId('timetable-slot-t2-select'))
  await waitFor(() => expect(screen.getByTestId('timetable-slot-t2-group')).toHaveTextContent('TD TD1'))
  expect(screen.getByTestId('timetable-slot-t2-when')).toHaveTextContent('mercredi · 14:00–15:30 (90 min)')
  expect(screen.getByTestId('timetable-slot-t2-room')).toHaveTextContent('Salle B12')
  expect(screen.getByTestId('timetable-slot-t2-dates')).toHaveTextContent('Du 16 nov. 2026 au 31 janv. 2027')
  // Its planned sessions to come, counted from the sessions list.
  expect(screen.getByTestId('timetable-slot-t2-generated')).toHaveTextContent('1 séance à venir')

  // In the sessions list: the generated one is marked, with its room; the hand-planned one is not.
  expect(await screen.findByTestId('attendance-session-g1-generated')).toHaveTextContent('Emploi du temps')
  expect(screen.getByTestId('attendance-session-g1-room')).toHaveTextContent('Salle B12')
  expect(screen.queryByTestId('attendance-session-h1-generated')).toBeNull()
  expect(screen.queryByTestId('attendance-session-h1-room')).toBeNull()
  // Deleting a generated session says it will not come back.
  fireEvent.click(screen.getByTestId('attendance-session-g1-menu'))
  fireEvent.click(await screen.findByTestId('attendance-session-g1-delete'))
  expect(await screen.findByTestId('attendance-session-g1-confirm-message')).toHaveTextContent('ne sera pas recréée')
  fireEvent.click(screen.getByTestId('attendance-session-g1-confirm-cancel'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  expect(b.calls('GET /app/classes/k/timetable/slots')).toHaveLength(1)
})

test('adding a slot: the defaults (class length, the org’s today), the body sent, the counts, the sessions read again', async () => {
  // 23:30 UTC is still the 16th in Casablanca (+00), already the 17th east of UTC.
  pinClock('2026-11-16T23:30:00Z')
  const b = timetableBackend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('timetable-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('timetable-add'))
  const dialog = await screen.findByTestId('timetable-modal')
  expect(within(dialog).getByTestId('timetable-form-zone')).toHaveTextContent('Africa/Casablanca')
  expect(within(dialog).getByTestId('timetable-minutes')).toHaveValue(120)
  expect(within(dialog).getByTestId('timetable-from')).toHaveValue('2026-11-16')
  expect(within(dialog).getByTestId('timetable-to')).toHaveValue('')
  expectEveryElementHasTestId(container)

  // The start is required: nothing is sent without it.
  fireEvent.click(within(dialog).getByTestId('timetable-modal-submit'))
  expect(await within(dialog).findByTestId('timetable-start-error')).toHaveTextContent('heure de début')
  expect(b.calls('POST /app/classes/k/timetable/slots')).toHaveLength(0)
  // An end before the start is refused here too.
  fireEvent.change(within(dialog).getByTestId('timetable-start'), { target: { value: '09:15' } })
  fireEvent.change(within(dialog).getByTestId('timetable-from'), { target: { value: '2026-12-01' } })
  fireEvent.change(within(dialog).getByTestId('timetable-to'), { target: { value: '2026-11-30' } })
  fireEvent.click(within(dialog).getByTestId('timetable-modal-submit'))
  expect(await within(dialog).findByTestId('timetable-to-error')).toBeInTheDocument()
  expect(b.calls('POST /app/classes/k/timetable/slots')).toHaveLength(0)

  fireEvent.change(within(dialog).getByTestId('timetable-to'), { target: { value: '' } })
  fireEvent.change(within(dialog).getByTestId('timetable-weekday'), { target: { value: '2' } })
  await waitFor(() => expect(within(dialog).getByRole('option', { name: 'TD · TD1' })).toBeInTheDocument())
  fireEvent.change(within(dialog).getByTestId('timetable-group'), { target: { value: 'td1' } })
  fireEvent.change(within(dialog).getByTestId('timetable-room'), { target: { value: '  Amphi A ' } })
  const sessionsBefore = b.calls('GET /app/classes/k/attendance/sessions').length
  fireEvent.click(within(dialog).getByTestId('timetable-modal-submit'))
  expect(await screen.findByText('Créneau ajouté. Séances planifiées créées : 2.')).toBeInTheDocument()
  expect(JSON.parse(String(b.calls('POST /app/classes/k/timetable/slots')[0]![1]!.body))).toEqual({
    weekday: 2, starts_local: '09:15', minutes: 120, group_id: 'td1', room: 'Amphi A', active_from: '2026-12-01', active_to: null,
  })
  expect(await screen.findByTestId('timetable-slot-t1')).toBeInTheDocument()
  expect(b.calls('GET /app/classes/k/attendance/sessions').length).toBeGreaterThan(sessionsBefore)
  expect(await screen.findByTestId('attendance-session-g1-generated')).toBeInTheDocument()
})

test('editing sends only what changed and shows both counts; deleting asks first', async () => {
  const b = timetableBackend({ slots: [slot({ id: 't1', room: 'B12' })] })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('timetable-slot-t1-edit'))
  const dialog = await screen.findByTestId('timetable-modal')
  expect(within(dialog).getByTestId('timetable-start')).toHaveValue('08:30')
  expect(within(dialog).getByTestId('timetable-room')).toHaveValue('B12')
  fireEvent.change(within(dialog).getByTestId('timetable-start'), { target: { value: '09:00' } })
  fireEvent.change(within(dialog).getByTestId('timetable-to'), { target: { value: '2027-01-31' } })
  fireEvent.click(within(dialog).getByTestId('timetable-modal-submit'))
  expect(await screen.findByText('Créneau enregistré. Séances planifiées créées : 2, retirées : 2.')).toBeInTheDocument()
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/timetable/slots/t1')[0]![1]!.body))).toEqual({ starts_local: '09:00', active_to: '2027-01-31' })

  // Clearing the end sends null (open-ended).
  fireEvent.click(await screen.findByTestId('timetable-slot-t1-edit'))
  const again = await screen.findByTestId('timetable-modal')
  fireEvent.change(within(again).getByTestId('timetable-to'), { target: { value: '' } })
  fireEvent.click(within(again).getByTestId('timetable-modal-submit'))
  await waitFor(() => expect(b.calls('PUT /app/classes/k/timetable/slots/t1')).toHaveLength(2))
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/timetable/slots/t1')[1]![1]!.body))).toEqual({ active_to: null })

  fireEvent.click(await screen.findByTestId('timetable-slot-t1-delete'))
  const confirm = await screen.findByTestId('timetable-delete')
  expect(b.calls('DELETE /app/classes/k/timetable/slots/t1')).toHaveLength(0)
  fireEvent.click(within(confirm).getByTestId('timetable-delete-submit'))
  expect(await screen.findByText('Créneau supprimé.')).toBeInTheDocument()
  expect(b.calls('DELETE /app/classes/k/timetable/slots/t1')).toHaveLength(1)
  expect(await screen.findByTestId('timetable-empty')).toBeInTheDocument()
})

test.each([
  ['too_many_slots', 409, null, '50 créneaux au plus'],
  ['class_read_only', 409, null, 'lecture seule'],
  ['read_only_impersonation', 403, null, 'Lecture seule'],
  ['invalid_room', 400, 'timetable-room-error', '60 caractères au plus'],
  ['invalid_starts_local', 400, 'timetable-start-error', 'heure de début'],
  ['invalid_active_to', 400, 'timetable-to-error', 'date de fin'],
  ['invalid_group', 400, 'timetable-group-error', 'groupe de cette classe'],
])('a %s answer is explained', async (code, status, testId, text) => {
  timetableBackend({ post: () => apiError(status, code) })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  await screen.findByTestId('timetable-empty')
  fireEvent.click(screen.getByTestId('timetable-add'))
  const dialog = await screen.findByTestId('timetable-modal')
  fireEvent.change(within(dialog).getByTestId('timetable-start'), { target: { value: '08:00' } })
  fireEvent.click(within(dialog).getByTestId('timetable-modal-submit'))
  expect(await within(dialog).findByTestId(testId ?? 'timetable-form-error')).toHaveTextContent(text)
})

test('at 50 slots "Ajouter" is disabled and explained', async () => {
  timetableBackend({ slots: Array.from({ length: 50 }, (_, i) => slot({ id: `t${i}`, weekday: (i % 7) + 1, starts_local: `${String(8 + Math.floor(i / 7)).padStart(2, '0')}:00` })) })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('timetable-full')).toHaveTextContent('50 créneaux au plus par classe')
  expect(screen.getByTestId('timetable-add')).toBeDisabled()
  expect(screen.getByTestId('timetable-add')).toHaveAttribute('aria-describedby', 'timetable-full')
})

test('a full sessions list (100) says that only the first ones are shown', async () => {
  timetableBackend({ sessions: Array.from({ length: 100 }, (_, i) => planned({ id: `p${i}` })) })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-capped')).toHaveTextContent('100 premières')
})

test.each([
  ['an archived class', { cls: { ...CLASS, archived_at: '2026-11-01T10:00:00Z' } }],
  ['an impersonation', { account: { ...PROF, impersonator_id: 'admin-1' } }],
])('read-only on %s: the slots are listed, with no add, edit or delete', async (_name, opts) => {
  timetableBackend({ slots: [slot({ id: 't1' })], ...opts })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('timetable-slot-t1')).toBeInTheDocument()
  expect(screen.getByTestId('timetable-zone')).toHaveTextContent('Africa/Casablanca')
  expect(screen.queryByTestId('timetable-add')).toBeNull()
  expect(screen.queryByTestId('timetable-slot-t1-actions')).toBeNull()
})

test('the zone named is the org’s (Pacific/Honolulu), and today is its day', async () => {
  // 05:00 UTC on the 17th is 19:00 on the 16th in Honolulu.
  pinClock('2026-11-17T05:00:00Z')
  timetableBackend({ zone: 'Pacific/Honolulu' })
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('timetable-zone')).toHaveTextContent('Heures dans le fuseau Pacific/Honolulu')
  fireEvent.click(screen.getByTestId('timetable-add'))
  const dialog = await screen.findByTestId('timetable-modal')
  expect(within(dialog).getByTestId('timetable-from')).toHaveValue('2026-11-16')
})

test('a slot deleted elsewhere: the edit and the delete say so, and the list is read again without it', async () => {
  const b = timetableBackend({ slots: [slot({ id: 't1' }), slot({ id: 't2', weekday: 2 })], gone: true })
  renderApp('/workspace/org-a/classes/k?tab=attendance')

  fireEvent.click(await screen.findByTestId('timetable-slot-t1-edit'))
  const dialog = await screen.findByTestId('timetable-modal')
  fireEvent.change(within(dialog).getByTestId('timetable-room'), { target: { value: 'C3' } })
  fireEvent.click(within(dialog).getByTestId('timetable-modal-submit'))
  expect(await within(dialog).findByTestId('timetable-form-error')).toHaveTextContent('Ce créneau n’existe plus')
  await waitFor(() => expect(screen.queryByTestId('timetable-slot-t1')).toBeNull())
  fireEvent.click(within(dialog).getByTestId('timetable-modal-cancel'))

  fireEvent.click(await screen.findByTestId('timetable-slot-t2-delete'))
  fireEvent.click(within(await screen.findByTestId('timetable-delete')).getByTestId('timetable-delete-submit'))
  expect(await screen.findByText('Ce créneau n’existe plus (supprimé ailleurs) ; la liste est à jour.')).toBeInTheDocument()
  expect(await screen.findByTestId('timetable-empty')).toBeInTheDocument()
  expect(b.calls('GET /app/classes/k/timetable/slots').length).toBe(3)
})
