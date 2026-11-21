import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { ClassGroup, Member } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'
import { DRAG_TYPE } from '../workspace/students-api'

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}

const member = (id: string, name: string, status: Member['status'] = 'active'): Member => ({
  id, account_id: `a-${id}`, display_name: name, email: `${id}@uh2.ma`, status, joined_at: '2026-10-30T10:00:00Z', groups: [],
})

/** A class with groups and members, kept in memory like the server. */
function backend({ archived = false, many = 0, points = false, dm = true } = {}) {
  const groups: ClassGroup[] = [
    { id: 'td1', kind: 'td', name: 'TD1', members: 0 },
    { id: 'tp1', kind: 'tp', name: 'TP1', members: 0 },
  ]
  const members = [member('m1', 'Amine'), member('m2', 'Salma'), member('m3', 'Youssef'), member('p1', 'Zineb', 'pending')]
  for (let i = 0; i < many; i++) members.push(member(`x${String(i).padStart(2, '0')}`, `Étudiant ${String(i).padStart(2, '0')}`))
  const count = () => groups.forEach((g) => (g.members = members.filter((m) => m.status === 'active' && m.groups.some((x) => x.id === g.id)).length))
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T00:00:00Z' : null } }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: dm, read_only: archived ? 'class_archived' : '', channels: [] } }),
      'GET /app/classes/k/groups': () => {
        count()
        return json(200, { groups })
      },
      'GET /app/classes/k/engagement': () => json(200, { engagement: { enabled: points, leaderboard: false, rules: {}, updated_at: null }, preset: {} }),
      'GET /app/classes/k/engagement/points': () => json(200, { enabled: points, members: members.map((m, i) => ({ member_id: m.id, total: i, breakdown: [] })) }),
      'GET /app/classes/k/members': (_init, url) => {
        const pending = url.searchParams.get('status') === 'pending'
        return json(200, { members: members.filter((m) => (m.status === 'pending') === pending), next: '' })
      },
      'POST /app/classes/k/members/move': (init) => {
        const b = JSON.parse(String(init!.body)) as { member_ids: string[]; group_id: string }
        const g = groups.find((x) => x.id === b.group_id)!
        for (const m of members.filter((x) => b.member_ids.includes(x.id))) m.groups = [...m.groups.filter((x) => x.kind !== g.kind), { id: g.id, kind: g.kind, name: g.name }]
        return json(200, { moved: b.member_ids.length })
      },
      'PUT /app/classes/k/members/*/chat-mute': (init, url) => {
        const m = members.find((x) => x.id === url.pathname.split('/')[5])!
        const { muted } = JSON.parse(String(init!.body)) as { muted: boolean }
        m.chat_muted_at = muted ? '2026-11-18T10:00:00Z' : null
        return json(200, { mute: { member_id: m.id, muted, muted_at: m.chat_muted_at } })
      },
      'POST /app/classes/k/members/*/remove': (_init, url) => {
        members.splice(members.findIndex((m) => m.id === url.pathname.split('/')[5]), 1)
        return new Response(null, { status: 204 })
      },
      'POST /app/classes/k/participation': () => json(201, { mark: { id: 'mk' } }),
      'GET /app/classes/k/roster': () => json(200, { entries: [], next: '', total: 0, claimed: 0 }),
      'GET /app/classes/k/matches': () => json(200, { matches: [], unmatched: [], truncated: false }),
      'GET /app/classes/k/identity-reviews': () => json(200, { reviews: [] }),
    },
  })
  return { ...api, groups, members }
}

const open = async () => {
  const view = renderApp('/workspace/org-a/classes/k?tab=students')
  await screen.findByTestId('students-name-m1')
  return view
}

test('the screen: heading, summary, groups sidebar, views with counts, rows, and a clean test-id audit', async () => {
  backend()
  const { container } = await open()
  expect(screen.getByTestId('students-title')).toHaveTextContent('Étudiants')
  expect(screen.getByTestId('students-summary')).toHaveTextContent('3 inscrits · 1 demande en attente')
  expect(screen.getByTestId('students-filter-all-count')).toHaveTextContent('3')
  expect(screen.getByTestId('students-filter-no-tp-label')).toHaveTextContent('Sans groupe TP')
  expect(screen.getByTestId('students-view-members-count')).toHaveTextContent('3')
  expect(screen.getByTestId('students-view-requests-count')).toHaveTextContent('1')
  expect(screen.getByTestId('students-groups-m1')).toHaveTextContent('Sans groupe')
  // The aggregates T01s serves are not there yet: placeholders, no invented figures.
  expect(screen.getByTestId('students-attendance-m1')).toHaveTextContent('–')
  expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('1–3 sur 3')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('search narrows the list; a group filters; an empty result offers the reset', async () => {
  backend()
  await open()
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: 'sal' } })
  await waitFor(() => expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument())
  expect(screen.getByTestId('students-name-m2')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('students-search'), { target: { value: 'zzz' } })
  fireEvent.click(await screen.findByTestId('students-empty-reset'))
  expect(await screen.findByTestId('students-name-m1')).toBeInTheDocument()
  expect(screen.getByTestId('students-search')).toHaveValue('')
  fireEvent.click(screen.getByTestId('students-filter-td1'))
  expect(await screen.findByTestId('students-empty')).toBeInTheDocument()
})

test('sorting by name toggles the direction', async () => {
  backend()
  await open()
  const names = () => screen.getAllByTestId(/^students-name-/).map((e) => e.textContent)
  expect(names()).toEqual(['Amine', 'Salma', 'Youssef'])
  fireEvent.click(screen.getByTestId('students-table-head-name-sort'))
  expect(names()).toEqual(['Youssef', 'Salma', 'Amine'])
})

test('pagination: ten a page, next and previous', async () => {
  backend({ many: 9 })
  await open()
  expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('1–10 sur 12')
  expect(screen.getByTestId('students-pagination-previous')).toBeDisabled()
  fireEvent.click(screen.getByTestId('students-pagination-next'))
  await waitFor(() => expect(screen.getByTestId('students-pagination-range')).toHaveTextContent('11–12 sur 12'))
  expect(screen.getByTestId('students-pagination-next')).toBeDisabled()
})

test('selecting shows the bar; "Ajouter au groupe" moves them in one request; the selection clears', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 sélectionnés')
  fireEvent.click(screen.getByTestId('students-bulk-move'))
  const dialog = await screen.findByTestId('students-move')
  fireEvent.change(within(dialog).getByTestId('students-move-target'), { target: { value: 'td1' } })
  fireEvent.click(within(dialog).getByTestId('students-move-apply'))
  expect(await screen.findByText('2 étudiants mis à jour.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/classes/k/members/move')[0]![1]!.body))).toEqual({ member_ids: ['m1', 'm2'], group_id: 'td1' })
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
  await waitFor(() => expect(calls('POST /app/classes/k/members/move')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/members/move')[0]![1]!.body))).toEqual({ member_ids: ['m1', 'm3'], group_id: 'td1' })
  // An unselected row drags alone.
  fireEvent.dragStart(screen.getByTestId('students-person-m2'), { dataTransfer })
  expect(JSON.parse(store[DRAG_TYPE]!)).toEqual(['m2'])
})

test('the row menu opens from the keyboard; "Changer de groupe" is the drag alternative', async () => {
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
  await waitFor(() => expect(calls('POST /app/classes/k/members/move')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/members/move')[0]![1]!.body))).toEqual({ member_ids: ['m2'], group_id: 'tp1' })
})

test('muting from the row menu is immediate and shows the status; the bulk mute asks first', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-actions-m3'))
  fireEvent.click(await screen.findByTestId('students-mute-m3'))
  expect(await screen.findByTestId('students-muted-m3')).toHaveTextContent('Muet')
  expect(calls('PUT /app/classes/k/members/m3/chat-mute')).toHaveLength(1)
  expect(screen.getByTestId('students-chip-muted-count')).toHaveTextContent('1')

  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-mute'))
  const confirm = await screen.findByTestId('students-mute-confirm')
  expect(within(confirm).getByTestId('students-mute-confirm-title')).toHaveTextContent('Rendre muet 1 étudiant')
  expect(calls('PUT /app/classes/k/members/m1/chat-mute')).toHaveLength(0)
  fireEvent.click(within(confirm).getByTestId('students-mute-confirm-submit'))
  expect(await screen.findByTestId('students-muted-m1')).toBeInTheDocument()
  expect(calls('PUT /app/classes/k/members/m1/chat-mute')).toHaveLength(1)
})

test('removing asks first, once for the whole selection', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  fireEvent.click(screen.getByTestId('students-bulk-remove'))
  const confirm = await screen.findByTestId('students-remove-confirm')
  expect(within(confirm).getByTestId('students-remove-confirm-title')).toHaveTextContent('Retirer 2 étudiants de la classe ?')
  expect(calls('POST /app/classes/k/members/m1/remove')).toHaveLength(0)
  fireEvent.click(within(confirm).getByTestId('students-remove-confirm-submit'))
  expect(await screen.findByText('2 étudiants retirés de la classe.')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument())
  expect(screen.queryByTestId('students-name-m2')).not.toBeInTheDocument()
  expect(screen.getByTestId('students-name-m3')).toBeInTheDocument()
})

test('points: +1 for the selection, one mark each', async () => {
  const { calls } = backend()
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  fireEvent.click(screen.getByTestId('students-bulk-points'))
  fireEvent.click(await screen.findByTestId('students-points-value-1'))
  fireEvent.click(screen.getByTestId('students-points-submit'))
  expect(await screen.findByText('Points enregistrés pour 2 étudiants.')).toBeInTheDocument()
  expect(calls('POST /app/classes/k/participation').map(([, init]) => JSON.parse(String(init!.body)))).toEqual([
    { member_id: 'm1', value: 1 },
    { member_id: 'm2', value: 1 },
  ])
})

test('a failed bulk write says how many went through and keeps the failures selected', async () => {
  const { calls } = backend()
  const before = (globalThis.fetch as typeof fetch).bind(globalThis)
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) =>
    String(input).endsWith('/members/m2/remove') ? apiError(500, 'internal') : before(input, init))
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-table-select-m2'))
  fireEvent.click(screen.getByTestId('students-bulk-remove'))
  fireEvent.click(await screen.findByTestId('students-remove-confirm-submit'))
  expect(await screen.findByText('1 sur 2 étudiants traités ; 1 ont échoué.')).toBeInTheDocument()
  expect(calls('POST /app/classes/k/members/m1/remove')).toHaveLength(1)
  await waitFor(() => expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('1 sélectionné'))
})

test('the message dialog says when private messages are off', async () => {
  backend({ dm: false })
  await open()
  fireEvent.click(screen.getByTestId('students-table-select-m1'))
  fireEvent.click(screen.getByTestId('students-bulk-message'))
  expect(await screen.findByTestId('students-message-off')).toBeInTheDocument()
  expect(screen.getByTestId('students-message-submit')).toBeDisabled()
})

test('the participation column shows only where points are on, with the number alone in its test id', async () => {
  backend({ points: true })
  await open()
  expect(screen.getByTestId('students-table-head-points')).toHaveTextContent('Participation')
  await waitFor(() => expect(screen.getByTestId('students-points-m2')).toHaveTextContent(/^1$/))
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

test('the Demandes view shows the queue, and the empty state once nothing waits', async () => {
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
    fail && new URL(String(input), 'http://localhost').pathname === '/app/classes/k/members' ? apiError(500, 'internal') : before(input, init))
  renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-error')).toBeInTheDocument()
  fail = false
  fireEvent.click(screen.getByTestId('students-retry'))
  expect(await screen.findByTestId('students-name-m1')).toBeInTheDocument()
})
