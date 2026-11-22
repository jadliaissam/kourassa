import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { ClassGroup, StudentList, StudentRow } from '../workspace/class-members-api'
import type { MemberRisk } from '../workspace/risk-api'
import type { SchoolClass } from '../workspace/classes-api'
import { DRAG_TYPE } from '../workspace/students-api'

stubDesktopViewport()
beforeEach(() => localStorage.clear())

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}

// The rows have the shape GET /app/classes/{id}/students answers (docs/specs/class-members.md, UX4-T01s).
const student = (id: string, name: string, over: Partial<StudentRow> = {}): StudentRow => ({
  id, display_name: name, email: `${id}@uh2.ma`, status: 'active', joined_at: '2026-10-30T10:00:00Z', groups: [], muted: false, muted_at: null, muted_until: null,
  matched: null, attendance: { rate: null, attended: 0, counted: 0 }, average: null, participation: { plus: 0, minus: 0, net: 0 }, flags: [], account_active: true, ...over,
})

type Bulk = { member_ids: string[]; [k: string]: unknown }

/** The students server of T01s in memory: filters, sorts, an opaque keyset cursor, counts, and the bulk actions. */
function backend({ risk = [] as MemberRisk[], archived = false, many = 0, points = false, dm = true, roster = false } = {}) {
  const groups: ClassGroup[] = [
    { id: 'td1', kind: 'td', name: 'TD1', members: 0 },
    { id: 'tp1', kind: 'tp', name: 'TP1', members: 0 },
  ]
  let rows: StudentRow[] = [
    student('m1', 'Amine', { attendance: { rate: 44.4, attended: 4, counted: 9 }, average: 6.8, matched: roster ? false : null }),
    student('m2', 'Salma', { attendance: { rate: 94, attended: 16, counted: 17 }, average: 14.1, participation: { plus: 3, minus: 1, net: 2 }, matched: roster ? true : null }),
    student('m3', 'Youssef', { flags: ['absences'], participation: { plus: 0, minus: 1, net: -1 }, matched: roster ? true : null }),
    ...Array.from({ length: many }, (_, i) => student(`x${String(i).padStart(2, '0')}`, `Étudiant ${String(i).padStart(2, '0')}`)),
  ]
  const pendingRows = [{ id: 'p1', account_id: 'a-p1', display_name: 'Zineb', email: 'p1@uh2.ma', status: 'pending', joined_at: '2026-10-30T10:00:00Z', groups: [] }]
  const reads: URLSearchParams[] = []
  const fail: Record<string, Response> = {}
  const only = (b: Bulk) => rows.filter((r) => b.member_ids.includes(r.id))
  const counts = (): StudentList['counts'] => ({
    all: rows.length,
    pending: pendingRows.length,
    no_group: { cours: rows.length, td: rows.filter((r) => !r.groups.some((g) => g.kind === 'td')).length, tp: rows.filter((r) => !r.groups.some((g) => g.kind === 'tp')).length },
    low_attendance: rows.filter((r) => r.attendance.rate !== null && r.attendance.rate < 70).length,
    low_average: rows.filter((r) => r.average !== null && r.average < 10).length,
    muted: rows.filter((r) => r.muted).length,
    unmatched: rows.filter((r) => r.matched === false).length,
    flagged: rows.filter((r) => r.flags.length > 0).length,
  })
  const sync = () => groups.forEach((g) => (g.members = rows.filter((r) => r.groups.some((x) => x.id === g.id)).length))
  const body = (init: RequestInit | undefined) => JSON.parse(String(init!.body)) as Bulk
  const refuse = (action: string) => fail[action]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T00:00:00Z' : null } }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: dm, read_only: archived ? 'class_archived' : '', channels: [] } }),
      'GET /app/classes/k/groups': () => {
        sync()
        return json(200, { groups })
      },
      'GET /app/classes/k/engagement': () => json(200, { engagement: { enabled: points, leaderboard: false, rules: {}, updated_at: null }, preset: {} }),
      'GET /app/classes/k/engagement/points': () => json(200, { enabled: points, members: rows.map((m, i) => ({ member_id: m.id, total: i + 10, breakdown: [] })) }),
      'GET /app/classes/k/members': () => json(200, { members: pendingRows, next: '' }),
      'GET /app/classes/k/students': (_init, url) => {
        reads.push(url.searchParams)
        const q = url.searchParams
        const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
        let list = rows.filter(
          (r) =>
            (!q.get('group') || r.groups.some((g) => g.id === q.get('group'))) &&
            (!q.get('no_group') || !r.groups.some((g) => g.kind === q.get('no_group'))) &&
            (!q.get('low_attendance') || (r.attendance.rate !== null && r.attendance.rate < 70)) &&
            (!q.get('low_average') || (r.average !== null && r.average < 10)) &&
            (!q.get('muted') || r.muted) &&
            (!q.get('unmatched') || r.matched === false) &&
            (!q.get('flagged') || r.flags.length > 0) &&
            (!q.get('q') || fold(r.display_name + r.email).includes(fold(q.get('q')!))),
        )
        const dir = q.get('dir') === 'desc' ? -1 : 1
        const key = (r: StudentRow) => (q.get('sort') === 'attendance' ? r.attendance.rate : q.get('sort') === 'average' ? r.average : q.get('sort') === 'participation' ? r.participation.net : null)
        list = [...list].sort((a, b) => {
          const x = key(a)
          const y = key(b)
          if (x !== null && y !== null && x !== y) return (x - y) * dir
          if ((x === null) !== (y === null)) return x === null ? 1 : -1
          return a.display_name.localeCompare(b.display_name) * (q.get('sort') === 'name' || !q.get('sort') ? dir : 1)
        })
        const limit = Number(q.get('limit') ?? 10)
        const start = q.get('cursor') ? Number(atob(q.get('cursor')!)) : 0
        const page = list.slice(start, start + limit)
        const end = start + limit
        const out: StudentList = {
          students: page, next: end < list.length ? btoa(String(end)) : '', total: list.length, from: page.length ? start + 1 : 0, counts: counts(), groups: [...groups],
          has_roster: roster, risk_enabled: true, capped: false, low_attendance_threshold: 70, low_average_threshold: 10, server_time: '2026-11-21T10:00:00Z',
        }
        return json(200, out)
      },
      'POST /app/classes/k/students/bulk/group': (init) => {
        const b = body(init) as Bulk & { group_id: string }
        const g = groups.find((x) => x.id === b.group_id)!
        for (const r of only(b)) r.groups = [...r.groups.filter((x) => x.kind !== g.kind), { id: g.id, kind: g.kind, name: g.name }]
        return json(200, { moved: b.member_ids.length })
      },
      'POST /app/classes/k/students/bulk/points': (init) => refuse('points') ?? json(201, { awarded: body(init).member_ids.length, already: 0 }),
      'POST /app/classes/k/students/bulk/mute': (init) => {
        const b = body(init) as Bulk & { muted: boolean }
        for (const r of only(b)) r.muted = b.muted
        return json(200, { changed: b.member_ids.length, unchanged: 0 })
      },
      'POST /app/classes/k/students/bulk/remove': (init) => {
        const b = body(init)
        rows = rows.filter((r) => !b.member_ids.includes(r.id))
        return json(200, { removed: b.member_ids.length, unchanged: 0 })
      },
      'POST /app/classes/k/students/bulk/message': (init) => {
        const b = body(init)
        return refuse('message') ?? json(201, { sent: b.member_ids.length - 1, already: 0, skipped: [{ member_id: b.member_ids[0], reason: 'not_active' }] })
      },
      'GET /app/classes/k/roster': () => json(200, { entries: roster ? [{ id: 'e1' }] : [], next: '', total: roster ? 1 : 0, claimed: 0 }),
      'GET /app/classes/k/matches': () => json(200, { matches: [], unmatched: [], truncated: false }),
      'GET /app/classes/k/identity-reviews': () => json(200, { reviews: [] }),
      'GET /app/classes/k/risk': () => json(200, { enabled: true, rules: {}, server_time: '', members: risk }),
      'PUT /app/classes/k/members/*/risk/*/snooze': (init) => json(200, { snooze: JSON.parse(String(init!.body)) }),
      'DELETE /app/classes/k/members/*/risk/*/snooze': () => new Response(null, { status: 204 }),
    },
  })
  return { ...api, groups, reads, fail, rows: () => rows }
}

const open = async () => {
  const view = renderApp('/workspace/org-a/classes/k?tab=students')
  await screen.findByTestId('students-name-m1')
  return view
}
const lastBody = (calls: [RequestInfo | URL, RequestInit?][]) => JSON.parse(String(calls.at(-1)![1]!.body)) as Record<string, unknown>

test('the screen: heading, summary, groups sidebar, view counts, rows with the server figures, and a clean test-id audit', async () => {
  backend()
  const { container } = await open()
  expect(screen.getByTestId('students-summary')).toHaveTextContent('3 inscrits · 1 demande en attente')
  expect(screen.getByTestId('students-filter-all-count')).toHaveTextContent('3')
  expect(screen.getByTestId('students-filter-no-tp-label')).toHaveTextContent('Sans groupe TP')
  expect(screen.getByTestId('students-filter-no-tp-count')).toHaveTextContent('3')
  expect(screen.getByTestId('students-view-requests-count')).toHaveTextContent('1')
  expect(screen.getByTestId('students-groups-m1')).toHaveTextContent('Sans groupe')
  expect(screen.getByTestId('students-attendance-m1-value')).toHaveTextContent('44,4 %')
  expect(screen.getByTestId('students-attendance-m1-value')).toHaveClass('text-danger-fg')
  expect(screen.getByTestId('students-attendance-m1-bar')).toHaveAttribute('aria-valuenow', '44')
  expect(screen.getByTestId('students-attendance-m3')).toHaveTextContent('–')
  expect(screen.queryByTestId('students-average-m2')).not.toBeInTheDocument()
  expect(screen.queryByTestId('students-email-m1')).not.toBeInTheDocument()
  expect(screen.queryByText('m1@uh2.ma')).not.toBeInTheDocument()
  expect(screen.getByTestId('students-participation-m2')).toHaveTextContent('+2 pts')
  expect(screen.getByTestId('students-participation-m3')).toHaveTextContent('-1 pts')
  expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('1–3 sur 3')
  expect(screen.getByTestId('students-chip-attendance-count')).toHaveTextContent('1')
  expect(screen.getByTestId('students-chip-average-count')).toHaveTextContent('1')
  expect(screen.getByTestId('students-filter-risk-count')).toHaveTextContent('1')
  expect(screen.queryByTestId('students-chip-unmatched')).not.toBeInTheDocument()
  expect(screen.queryByTestId('students-capped')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the chips and the sidebar filter on the server, with the parameters of the contract', async () => {
  const { reads } = backend({ roster: true })
  await open()
  const last = () => Object.fromEntries(reads.at(-1)!)
  expect(last()).toMatchObject({ sort: 'name', dir: 'asc', limit: '10' })
  fireEvent.click(screen.getByTestId('students-chip-attendance'))
  await waitFor(() => expect(last()).toMatchObject({ low_attendance: '1' }))
  expect(await screen.findByTestId('students-name-m1')).toBeInTheDocument()
  expect(screen.queryByTestId('students-name-m2')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('students-chip-attendance'))
  fireEvent.click(screen.getByTestId('students-chip-unmatched'))
  await waitFor(() => expect(last()).toMatchObject({ unmatched: '1' }))
  expect(screen.getByTestId('students-status-unmatched-m1-trigger')).toHaveAccessibleName('Non rapproché')
  fireEvent.click(screen.getByTestId('students-chip-unmatched'))
  fireEvent.click(screen.getByTestId('students-filter-no-tp'))
  await waitFor(() => expect(last()).toMatchObject({ no_group: 'tp' }))
  fireEvent.click(screen.getByTestId('students-filter-no-tp'))
  fireEvent.click(screen.getByTestId('students-filter-risk'))
  await waitFor(() => expect(last()).toMatchObject({ flagged: '1' }))
  await waitFor(() => expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument())
  expect(screen.getByTestId('students-name-m3')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('students-filter-risk'))
  fireEvent.change(screen.getByTestId('students-group-filter'), { target: { value: 'td1' } })
  await waitFor(() => expect(last()).toMatchObject({ group: 'td1' }))
  expect(await screen.findByTestId('students-empty')).toBeInTheDocument()
})

test('the search is sent once typing pauses; an empty result offers the reset', async () => {
  const { reads } = backend()
  await open()
  const before = reads.length
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: 's' } })
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: 'sal' } })
  await waitFor(() => expect(reads.at(-1)!.get('q')).toBe('sal'))
  // One request for the pause, none for the first keystroke.
  expect(reads.slice(before).filter((p) => p.get('q') === 's')).toHaveLength(0)
  await waitFor(() => expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument())
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: 'zzz' } })
  fireEvent.click(await screen.findByTestId('students-empty-reset'))
  expect(await screen.findByTestId('students-name-m1')).toBeInTheDocument()
  expect(screen.getByTestId('students-search')).toHaveValue('')
})

test('the average column is off until the toggle turns it on, and the choice is remembered', async () => {
  const { reads } = backend()
  const first = await open()
  const toggle = screen.getByTestId('students-toggle-average')
  expect(toggle).toHaveAttribute('aria-pressed', 'false')
  expect(toggle).toHaveTextContent('Afficher la moyenne')
  expect(screen.queryByTestId('students-table-head-average-sort')).not.toBeInTheDocument()
  fireEvent.click(toggle)
  expect(screen.getByTestId('students-average-m2')).toHaveTextContent('14,1 /20')
  expect(screen.getByTestId('students-toggle-average')).toHaveAttribute('aria-pressed', 'true')
  // The filter chip works on its own.
  fireEvent.click(screen.getByTestId('students-chip-average'))
  await waitFor(() => expect(reads.at(-1)!.get('low_average')).toBe('1'))
  fireEvent.click(screen.getByTestId('students-chip-average'))
  first.unmount()
  await open()
  expect(screen.getByTestId('students-toggle-average')).toHaveAttribute('aria-pressed', 'true')
  expect(await screen.findByTestId('students-average-m2')).toBeInTheDocument()
  // Sorted by the average, turning it off falls back to the default sort.
  fireEvent.click(screen.getByTestId('students-table-head-average-sort'))
  await waitFor(() => expect(reads.at(-1)!.get('sort')).toBe('average'))
  fireEvent.click(screen.getByTestId('students-toggle-average'))
  expect(screen.queryByTestId('students-average-m2')).not.toBeInTheDocument()
  await waitFor(() => expect(reads.at(-1)!.get('sort')).toBe('name'))
  expect(localStorage.getItem('kourassa.students.average')).toBe('0')
})

test('the status shows as icons whose tooltip and accessible name carry the text', async () => {
  backend({ roster: true })
  await open()
  fireEvent.click(screen.getByTestId('students-table-actions-m3'))
  fireEvent.click(await screen.findByTestId('students-mute-m3'))
  const muted = await screen.findByTestId('students-status-muted-m3-trigger')
  expect(muted).toHaveAccessibleName('Muet')
  expect(muted).toHaveTextContent('')
  fireEvent.focus(muted)
  expect(await screen.findByTestId('students-status-muted-m3-panel')).toHaveTextContent('Muet')
  expect(screen.getByTestId('students-status-no-tp-m1-trigger')).toHaveAccessibleName('Sans TP')
  expect(screen.getByTestId('students-status-unmatched-m1-trigger')).toHaveAccessibleName('Non rapproché')
  expect(screen.queryByTestId('students-status-unmatched-m2-trigger')).not.toBeInTheDocument()
})

test('sorting asks the server, by name and by a figure', async () => {
  const { reads } = backend()
  await open()
  const names = () => screen.getAllByTestId(/^students-name-/).map((e) => e.textContent)
  expect(names()).toEqual(['Amine', 'Salma', 'Youssef'])
  fireEvent.click(screen.getByTestId('students-table-head-name-sort'))
  await waitFor(() => expect(names()).toEqual(['Youssef', 'Salma', 'Amine']))
  expect(reads.at(-1)!.get('dir')).toBe('desc')
  fireEvent.click(screen.getByTestId('students-table-head-attendance-sort'))
  await waitFor(() => expect(reads.at(-1)!.get('sort')).toBe('attendance'))
  await waitFor(() => expect(names()).toEqual(['Amine', 'Salma', 'Youssef']))
})

test('pagination follows the opaque cursor forward and back, and starts again when a filter changes', async () => {
  const { reads } = backend({ many: 9 })
  await open()
  expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('1–10 sur 12')
  expect(screen.getByTestId('students-pagination-previous')).toBeDisabled()
  fireEvent.click(screen.getByTestId('students-pagination-next'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('11–12 sur 12'))
  expect(reads.at(-1)!.get('cursor')).toBe(btoa('10'))
  expect(screen.getByTestId('students-pagination-next')).toBeDisabled()
  fireEvent.click(screen.getByTestId('students-pagination-previous'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('1–10 sur 12'))
  fireEvent.click(screen.getByTestId('students-pagination-next'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('11–12 sur 12'))
  fireEvent.click(screen.getByTestId('students-chip-muted'))
  await waitFor(() => expect(screen.getByTestId('students-empty')).toBeInTheDocument())
  expect(reads.at(-1)!.get('cursor')).toBeNull()
})

test('"Ajouter au groupe": one audited request for the selection; the lists are read again; the selection clears', async () => {
  const { calls, reads } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 sélectionnés')
  fireEvent.click(screen.getByTestId('students-bulk-move'))
  const dialog = await screen.findByTestId('students-move')
  const before = reads.length
  fireEvent.change(within(dialog).getByTestId('students-move-target'), { target: { value: 'td1' } })
  fireEvent.click(within(dialog).getByTestId('students-move-apply'))
  expect(await screen.findAllByText('2 étudiants mis à jour.')).not.toHaveLength(0)
  expect(lastBody(calls('POST /app/classes/k/students/bulk/group'))).toEqual({ member_ids: ['m1', 'm2'], group_id: 'td1' })
  await waitFor(() => expect(reads.length).toBeGreaterThan(before))
  await waitFor(() => expect(screen.queryByTestId('students-bulk')).not.toBeInTheDocument())
  expect(await screen.findByTestId('students-chip-m1-td1')).toHaveTextContent('TD1')
})

test('the header box selects the page; the clear button empties the selection', async () => {
  backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-all'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('3 sélectionnés')
  fireEvent.click(screen.getByTestId('students-bulk-clear'))
  expect(screen.queryByTestId('students-bulk')).not.toBeInTheDocument()
})

test('dragging a student onto a group moves it; the selection travels together', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m3'))
  const store: Record<string, string> = {}
  const dataTransfer = { setData: (k: string, v: string) => (store[k] = v), getData: (k: string) => store[k] ?? '', types: [DRAG_TYPE], effectAllowed: '' }
  fireEvent.dragStart(screen.getByTestId('students-person-m1'), { dataTransfer })
  expect(JSON.parse(store[DRAG_TYPE]!)).toEqual(['m1', 'm3'])
  const target = screen.getByTestId('students-group-td1')
  fireEvent.dragOver(target, { dataTransfer })
  fireEvent.drop(target, { dataTransfer })
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/group')).toHaveLength(1))
  expect(lastBody(calls('POST /app/classes/k/students/bulk/group'))).toEqual({ member_ids: ['m1', 'm3'], group_id: 'td1' })
  fireEvent.dragStart(screen.getByTestId('students-person-m2'), { dataTransfer })
  expect(JSON.parse(store[DRAG_TYPE]!)).toEqual(['m2'])
})

test('the row menu opens with the arrow key; "Changer de groupe" is the drag alternative', async () => {
  const { calls } = backend()
  await open()
  const trigger = screen.getByTestId('students-table-actions-m2')
  trigger.focus()
  fireEvent.keyDown(trigger, { key: 'ArrowDown' })
  const menu = await screen.findByRole('menu')
  expect(within(menu).getAllByRole('menuitem').map((i) => i.textContent)).toEqual([
    'Voir le profil', 'Message privé', 'Changer de groupe', 'Points de participation', 'Rendre muet dans la discussion', 'Retirer de la classe',
  ])
  fireEvent.click(screen.getByTestId('students-menu-move-m2'))
  const dialog = await screen.findByTestId('students-move')
  fireEvent.change(within(dialog).getByTestId('students-move-target'), { target: { value: 'tp1' } })
  fireEvent.click(within(dialog).getByTestId('students-move-apply'))
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/group')).toHaveLength(1))
  expect(lastBody(calls('POST /app/classes/k/students/bulk/group'))).toEqual({ member_ids: ['m2'], group_id: 'tp1' })
})

test('muting from the row menu is immediate and shows the status; the bulk mute asks first', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-actions-m3'))
  fireEvent.click(await screen.findByTestId('students-mute-m3'))
  expect(await screen.findByTestId('students-status-muted-m3-trigger')).toHaveAccessibleName('Muet')
  expect(lastBody(calls('POST /app/classes/k/students/bulk/mute'))).toEqual({ member_ids: ['m3'], muted: true })
  await waitFor(() => expect(screen.getByTestId('students-chip-muted-count')).toHaveTextContent('1'))

  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-mute'))
  const confirm = await screen.findByTestId('students-mute-confirm')
  expect(within(confirm).getByTestId('students-mute-confirm-title')).toHaveTextContent('Rendre muet 1 étudiant')
  expect(calls('POST /app/classes/k/students/bulk/mute')).toHaveLength(1)
  fireEvent.click(within(confirm).getByTestId('students-mute-confirm-submit'))
  expect(await screen.findByTestId('students-muted-m1')).toBeInTheDocument()
  expect(lastBody(calls('POST /app/classes/k/students/bulk/mute'))).toEqual({ member_ids: ['m1'], muted: true })
})

test('removing asks first, once for the whole selection', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  fireEvent.click(screen.getByTestId('students-bulk-remove'))
  const confirm = await screen.findByTestId('students-remove-confirm')
  expect(within(confirm).getByTestId('students-remove-confirm-title')).toHaveTextContent('Retirer 2 étudiants de la classe ?')
  expect(calls('POST /app/classes/k/students/bulk/remove')).toHaveLength(0)
  fireEvent.click(within(confirm).getByTestId('students-remove-confirm-submit'))
  expect(await screen.findAllByText('2 étudiants retirés de la classe.')).not.toHaveLength(0)
  expect(lastBody(calls('POST /app/classes/k/students/bulk/remove'))).toEqual({ member_ids: ['m1', 'm2'] })
  await waitFor(() => expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument())
  expect(screen.getByTestId('students-name-m3')).toBeInTheDocument()
})

test('points: a refusal keeps the dialog open and the resend reuses its client id; a new dialog gets a new one', async () => {
  const { calls, fail } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  fireEvent.click(screen.getByTestId('students-bulk-points'))
  fireEvent.click(await screen.findByTestId('students-points-value-1'))
  fail.points = apiError(400, 'invalid_note')
  fireEvent.click(screen.getByTestId('students-points-submit'))
  expect(await screen.findAllByText('La note ne peut pas dépasser 200 caractères.')).not.toHaveLength(0)
  expect(screen.getByTestId('students-points')).toBeInTheDocument()
  const first = lastBody(calls('POST /app/classes/k/students/bulk/points'))
  expect(first).toMatchObject({ member_ids: ['m1', 'm2'], value: 1 })
  expect(String(first.client_id)).toMatch(/^[A-Za-z0-9_-]{1,64}$/)
  delete fail.points
  fireEvent.click(screen.getByTestId('students-points-submit'))
  expect(await screen.findAllByText('Points enregistrés pour 2 étudiants.')).not.toHaveLength(0)
  expect(calls('POST /app/classes/k/students/bulk/points')).toHaveLength(2)
  expect(lastBody(calls('POST /app/classes/k/students/bulk/points')).client_id).toBe(first.client_id)
  expect(screen.queryByTestId('students-bulk')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-points'))
  fireEvent.click(await screen.findByTestId('students-points-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/points')).toHaveLength(3))
  expect(lastBody(calls('POST /app/classes/k/students/bulk/points')).client_id).not.toBe(first.client_id)
})

test('the message: sent to all but one is a partial result with the reason; the selection clears', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  fireEvent.click(screen.getByTestId('students-bulk-message'))
  fireEvent.change(await screen.findByTestId('students-message-text'), { target: { value: 'Bonjour' } })
  fireEvent.click(screen.getByTestId('students-message-submit'))
  expect(await screen.findByTestId('students-message-result-summary')).toHaveTextContent('1 envoyé, 1 ignoré')
  expect(screen.getByTestId('students-message-skipped-m1')).toHaveTextContent('Amine : n’est plus inscrit')
  expect(lastBody(calls('POST /app/classes/k/students/bulk/message'))).toMatchObject({ member_ids: ['m1', 'm2'], body: 'Bonjour' })
  fireEvent.click(screen.getByTestId('students-message-done'))
  expect(screen.queryByTestId('students-bulk')).not.toBeInTheDocument()
})

test.each([
  ['no_recipients', 409, 'Aucun de ces étudiants ne peut recevoir le message.'],
  ['invalid_members', 400, 'La sélection n’est plus à jour : actualisez la liste.'],
  ['chat_disabled', 403, 'Les messages privés sont désactivés pour cette classe (Réglages).'],
  ['class_read_only', 409, 'La classe est en lecture seule : rien ne peut être modifié.'],
])('a refused message (%s) says why and keeps the selection', async (code, status, text) => {
  const { fail } = backend()
  fail.message = apiError(status as number, code as string)
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-message'))
  fireEvent.change(await screen.findByTestId('students-message-text'), { target: { value: 'Bonjour' } })
  fireEvent.click(screen.getByTestId('students-message-submit'))
  expect(await screen.findAllByText(text)).not.toHaveLength(0)
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('1 sélectionné')
})

test('a rate-limited message says when to try again', async () => {
  const { fail } = backend()
  fail.message = apiError(429, 'rate_limited', { 'Retry-After': '42' })
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-message'))
  fireEvent.change(await screen.findByTestId('students-message-text'), { target: { value: 'Bonjour' } })
  fireEvent.click(screen.getByTestId('students-message-submit'))
  expect(await screen.findAllByText('Trop de messages. Réessayez dans 42 s.')).not.toHaveLength(0)
})

test('the message dialog says when private messages are off', async () => {
  backend({ dm: false })
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-message'))
  expect(await screen.findByTestId('students-message-off')).toBeInTheDocument()
  expect(screen.getByTestId('students-message-submit')).toBeDisabled()
})

test('past 100 selected a message is refused up front, past 200 nothing else is offered', async () => {
  backend({ many: 120 })
  await open()
  // Ten rows a page: select them all, page on, select more (the selection spans pages).
  for (let p = 0; p < 11; p++) {
    fireEvent.click(screen.getByTestId('students-table-select-all'))
    const next = screen.getByTestId('students-pagination-next')
    if (p < 10) {
      fireEvent.click(next)
      await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent(new RegExp(`^${(p + 1) * 10 + 1}–`)))
    }
  }
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('110 sélectionnés')
  expect(screen.getByTestId('students-bulk-message')).toBeDisabled()
  expect(screen.getByTestId('students-bulk-move')).toBeEnabled()
  expect(screen.getByTestId('students-bulk-limit')).toHaveTextContent('100')
})

test('a capped class shows the notice', async () => {
  const b = backend()
  const before = b.fetchMock.getMockImplementation()!
  b.fetchMock.mockImplementation(async (input, init) => {
    const res = await before(input, init)
    if (new URL(String(input), 'http://localhost').pathname !== '/app/classes/k/students') return res
    return json(200, { ...((await res.json()) as object), capped: true })
  })
  await open()
  expect(await screen.findByTestId('students-capped')).toHaveTextContent('2 000')
})

test('the participation column and, where points are on, their own column keep their test ids', async () => {
  backend({ points: true })
  await open()
  expect(screen.getByTestId('students-table-head-points')).toHaveTextContent('Points')
  await waitFor(() => expect(screen.getByTestId('students-points-m2')).toHaveTextContent(/^11$/))
  expect(screen.getByTestId('students-table-head-participation')).toHaveTextContent('Participation')
})

test('an archived class: no writes (no drag, no import, no bulk, no group edit, a profile-only row menu)', async () => {
  backend({ archived: true })
  await open()
  await waitFor(() => expect(screen.getByTestId('students-import')).toBeDisabled())
  expect(screen.queryByTestId('students-group-new')).not.toBeInTheDocument()
  expect(screen.queryByTestId('students-group-edit-td1')).not.toBeInTheDocument()
  expect(screen.getByTestId('students-person-m1')).not.toHaveAttribute('draggable', 'true')
  fireEvent.click(screen.getByTestId('students-table-actions-m1'))
  const menu = await screen.findByRole('menu')
  expect(within(menu).getAllByRole('menuitem')).toHaveLength(1)
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  expect(screen.getByTestId('students-bulk-remove')).toBeDisabled()
})

test('the Demandes view shows the queue', async () => {
  backend()
  await open()
  fireEvent.click(screen.getByTestId('students-view-requests'))
  expect(await screen.findByTestId('join-queue')).toBeInTheDocument()
})

test('a failed read shows the error and a retry', async () => {
  backend()
  const before = (globalThis.fetch as typeof fetch).bind(globalThis)
  let fail = true
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) =>
    fail && new URL(String(input), 'http://localhost').pathname === '/app/classes/k/students' ? apiError(500, 'internal') : before(input, init))
  renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-error')).toBeInTheDocument()
  fail = false
  fireEvent.click(screen.getByTestId('students-retry'))
  expect(await screen.findByTestId('students-name-m1')).toBeInTheDocument()
})

test('the selection spans search, sort and pages; a row action leaves it alone, except removing that row', async () => {
  const { calls } = backend({ many: 9 })
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: 'sal' } })
  await waitFor(() => expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument())
  fireEvent.click(await screen.findByTestId('students-table-select-m2'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 sélectionnés')
  fireEvent.click(screen.getByTestId('students-table-head-name-sort'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 sélectionnés')
  fireEvent.click(screen.getByTestId('students-table-head-name-sort'))
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: '' } })
  await screen.findByTestId('students-name-m1')
  fireEvent.click(screen.getByTestId('students-pagination-next'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('11–12 sur 12'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 sélectionnés')
  // A single-row action (mute) leaves the selection alone.
  fireEvent.click(screen.getByTestId('students-table-actions-m3'))
  fireEvent.click(await screen.findByTestId('students-mute-m3'))
  await waitFor(() => expect(calls('POST /app/classes/k/students/bulk/mute')).toHaveLength(1))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 sélectionnés')
  // Removing a selected row drops only that id.
  fireEvent.click(screen.getByTestId('students-table-actions-m2'))
  fireEvent.click(await screen.findByTestId('students-menu-remove-m2'))
  fireEvent.click(await screen.findByTestId('students-remove-confirm-submit'))
  await waitFor(() => expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('1 sélectionné'))
  expect(lastBody(calls('POST /app/classes/k/students/bulk/remove'))).toEqual({ member_ids: ['m2'] })
  expect(screen.getByTestId('students-live')).toHaveTextContent('1 étudiant retiré de la classe.')
})

test('a partial message result names the students seen, and never shows an id', async () => {
  backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-message'))
  fireEvent.change(await screen.findByTestId('students-message-text'), { target: { value: 'Bonjour' } })
  // The only recipient is skipped: it is named from what the list showed.
  fireEvent.click(screen.getByTestId('students-message-submit'))
  expect(await screen.findByTestId('students-message-skipped-m1')).toHaveTextContent('Amine : n’est plus inscrit')
  expect(screen.getByTestId('students-message-result')).not.toHaveTextContent(/\bm1\b/)
})

test('going back to an earlier filter starts at page 1, and an emptied last page goes back one page', async () => {
  const { reads, rows } = backend({ many: 9 })
  await open()
  fireEvent.click(screen.getByTestId('students-pagination-next'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('11–12 sur 12'))
  fireEvent.click(screen.getByTestId('students-chip-muted'))
  await waitFor(() => expect(screen.getByTestId('students-empty')).toBeInTheDocument())
  fireEvent.click(screen.getByTestId('students-chip-muted'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('1–10 sur 12'))
  expect(reads.at(-1)!.get('cursor')).toBeNull()
  // Page 2 holds two students; both are removed elsewhere: the screen steps back to page 1, never "no students".
  fireEvent.click(screen.getByTestId('students-pagination-next'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('11–12 sur 12'))
  expect(rows().map((r) => r.id)).toContain('m2')
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  fireEvent.click(screen.getByTestId('students-table-select-m3'))
  fireEvent.click(screen.getByTestId('students-bulk-remove'))
  fireEvent.click(await screen.findByTestId('students-remove-confirm-submit'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('1–10 sur 10'))
  expect(screen.queryByTestId('students-empty')).not.toBeInTheDocument()
})

test('the Demandes view cannot decide on an archived class', async () => {
  backend({ archived: true })
  await open()
  fireEvent.click(screen.getByTestId('students-view-requests'))
  expect(await screen.findByTestId('join-queue-approve')).toBeDisabled()
  expect(screen.getByTestId('join-queue-approve-p1')).toBeDisabled()
})

const ABSENCES = { rule: 'absences' as const, reasons: ['count'], numbers: { absent: 2, count: 2 }, records: [{ kind: 'session' as const, id: 's1', at: '2026-11-03T09:00:00Z' }] }

test('risk flags are icons beside the name, and the row menu snoozes a flag with the existing dialog and lifts a snooze', async () => {
  const { calls } = backend({
    risk: [
      { member_id: 'm3', flags: [ABSENCES], snoozed: [{ rule: 'deadlines', until: '2026-12-04T10:00:00Z', note: null }] },
    ],
  })
  await open()
  // On the identity line, compact: icons only, the text is not in the row.
  const wrap = screen.getByTestId('students-risk-wrap-m3')
  expect(screen.getByTestId('students-identity-m3')).toContainElement(wrap)
  expect(within(wrap).getByTestId('students-risk-m3-flag-absences-trigger')).toHaveAccessibleName(/Absences non justifiées : 2/)
  expect(within(wrap).getByTestId('students-risk-m3-snoozed-deadlines-trigger')).toBeInTheDocument()
  expect(wrap).not.toHaveTextContent('Absences non justifiées')
  fireEvent.click(screen.getByTestId('students-table-actions-m3'))
  expect(screen.getByTestId('students-menu-snooze-m3-absences')).toHaveTextContent('Mettre en pause « Absences »')
  expect(screen.getByTestId('students-menu-lift-m3-deadlines')).toHaveTextContent('Réactiver « Travaux dépassés »')
  fireEvent.click(screen.getByTestId('students-menu-snooze-m3-absences'))
  fireEvent.change(await screen.findByTestId('students-risk-m3-flag-absences-snooze-dialog-note'), { target: { value: 'Justificatif attendu' } })
  fireEvent.click(screen.getByTestId('students-risk-m3-flag-absences-snooze-dialog-confirm'))
  await waitFor(() => expect(lastBody(calls('PUT /app/classes/k/members/m3/risk/absences/snooze'))).toEqual({ note: 'Justificatif attendu' }))
  fireEvent.click(screen.getByTestId('students-table-actions-m3'))
  fireEvent.click(await screen.findByTestId('students-menu-lift-m3-deadlines'))
  await waitFor(() => expect(calls('DELETE /app/classes/k/members/m3/risk/deadlines/snooze')).toHaveLength(1))
  // A row with no flag has no icons and no risk items.
  expect(screen.getByTestId('students-risk-wrap-m1')).toBeEmptyDOMElement()
  fireEvent.click(screen.getByTestId('students-table-actions-m1'))
  expect(screen.queryByTestId('students-menu-risk-separator-m1')).toBeNull()
})

test('a class that is read-only: the icons show, the row menu has no snooze items', async () => {
  backend({ archived: true, risk: [{ member_id: 'm3', flags: [ABSENCES], snoozed: [] }] })
  await open()
  expect(screen.getByTestId('students-risk-m3-flag-absences-trigger')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('students-table-actions-m3'))
  expect(screen.getByTestId('students-menu-profile-m3')).toBeInTheDocument()
  expect(screen.queryByTestId('students-menu-snooze-m3-absences')).toBeNull()
})
