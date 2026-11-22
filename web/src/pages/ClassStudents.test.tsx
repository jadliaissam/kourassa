import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { ClassGroup, Member } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}

const member = (id: string, name: string): Member => ({
  id, account_id: `a-${id}`, display_name: name, email: `${id}@uh2.ma`, status: 'active', joined_at: '2026-10-30T10:00:00Z', groups: [],
})

/** A class with groups and members, kept in memory like the server. */
function studentsBackend({ archived = false, chatReadOnly = '' } = {}) {
  const groups: ClassGroup[] = [
    { id: 'td1', kind: 'td', name: 'TD1', members: 0 },
    { id: 'td2', kind: 'td', name: 'TD2', members: 0 },
  ]
  const members = [member('m1', 'Amine'), member('m2', 'Salma'), member('m3', 'Youssef')]
  const count = () => groups.forEach((g) => (g.members = members.filter((m) => m.groups.some((x) => x.id === g.id)).length))
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T00:00:00Z' : null } }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: false, read_only: chatReadOnly, channels: [] } }),
      'GET /app/classes/k/groups': () => {
        count()
        return json(200, { groups })
      },
      'POST /app/classes/k/groups': (init) => {
        const b = JSON.parse(String(init!.body)) as ClassGroup
        if (groups.some((g) => g.kind === b.kind && g.name === b.name)) return apiError(409, 'group_exists')
        const g = { id: `g${groups.length + 1}`, kind: b.kind, name: b.name, members: 0 }
        groups.push(g)
        return json(201, { group: g })
      },
      'GET /app/classes/k/members': (_init, url) => {
        const f = url.searchParams.get('group')
        const rows = members.filter((m) => !f || (f === 'unassigned' ? m.groups.length === 0 : m.groups.some((g) => g.id === f)))
        return json(200, { members: rows, next: '' })
      },
      'POST /app/classes/k/members/move': (init) => {
        const b = JSON.parse(String(init!.body)) as { member_ids: string[]; group_id: string }
        const g = groups.find((x) => x.id === b.group_id)!
        for (const m of members.filter((x) => b.member_ids.includes(x.id))) m.groups = [...m.groups.filter((x) => x.kind !== g.kind), { id: g.id, kind: g.kind, name: g.name }]
        return json(200, { moved: b.member_ids.length })
      },
      'DELETE /app/classes/k/groups/td1': () => apiError(409, 'group_has_slots'),
      // The mute in the class's discussion (M8-T04b).
      'PUT /app/classes/k/members/*/chat-mute': (init, url) => {
        const m = members.find((x) => x.id === url.pathname.split('/')[5])!
        const { muted } = JSON.parse(String(init!.body)) as { muted: boolean }
        m.chat_muted_at = muted ? '2026-11-18T10:00:00Z' : null
        return json(200, { mute: { member_id: m.id, muted, muted_at: m.chat_muted_at } })
      },
      'POST /app/classes/k/members/*/remove': (_init, url) => {
        const i = members.findIndex((m) => m.id === url.pathname.split('/')[5])
        members.splice(i, 1)
        return new Response(null, { status: 204 })
      },
    },
  })
  return { ...api, groups, members }
}

test('the Students tab: group chips, the unassigned filter, a bulk move in one request', async () => {
  const { calls } = studentsBackend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-name-m1')).toHaveTextContent('Amine')
  expect(await screen.findByTestId('students-group-td1')).toHaveTextContent('TD1')
  expect(screen.getByTestId('students-groups-m1')).toHaveTextContent('Sans groupe')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('students-select-m1'))
  fireEvent.click(screen.getByTestId('students-select-m2'))
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('2 étudiants sélectionnés')
  fireEvent.change(screen.getByTestId('students-bulk-target'), { target: { value: 'td2' } })
  fireEvent.click(screen.getByTestId('students-bulk-apply'))
  expect(await screen.findByText('2 étudiants mis à jour.')).toBeInTheDocument()
  expect(calls('POST /app/classes/k/members/move')).toHaveLength(1)
  expect(JSON.parse(String(calls('POST /app/classes/k/members/move')[0]![1]!.body))).toEqual({ member_ids: ['m1', 'm2'], group_id: 'td2' })
  expect(await screen.findByTestId('students-chip-m1-td2')).toHaveTextContent('TD2')
  expect(screen.queryByTestId('students-bulk')).not.toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('students-filter-td2-count')).toHaveTextContent('2'))

  fireEvent.click(screen.getByTestId('students-filter-unassigned'))
  await waitFor(() => expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument())
  expect(await screen.findByTestId('students-name-m3')).toHaveTextContent('Youssef')
  expect(screen.queryByTestId('students-name-m1')).not.toBeInTheDocument()
})

test('removing a student asks first; a new group with a taken name is refused', async () => {
  const { calls } = studentsBackend()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-select-m3'))
  fireEvent.click(screen.getByTestId('students-select-m2'))
  fireEvent.click(screen.getByTestId('students-remove-m3'))
  const dialog = await screen.findByTestId('students-remove-confirm-m3')
  expect(within(dialog).getByTestId('students-remove-confirm-m3-title')).toHaveTextContent('Retirer Youssef')
  fireEvent.click(within(dialog).getByTestId('students-remove-confirm-m3-submit'))
  expect(await screen.findByText('Youssef a été retiré de la classe.')).toBeInTheDocument()
  expect(calls('POST /app/classes/k/members/m3/remove')).toHaveLength(1)
  await waitFor(() => expect(screen.queryByTestId('students-name-m3')).not.toBeInTheDocument())
  // The removed student left the selection: the next move sends only Salma.
  expect(screen.getByTestId('students-bulk-count')).toHaveTextContent('1 étudiant sélectionné')
  fireEvent.change(screen.getByTestId('students-bulk-target'), { target: { value: 'td1' } })
  fireEvent.click(screen.getByTestId('students-bulk-apply'))
  await waitFor(() => expect(calls('POST /app/classes/k/members/move')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/members/move')[0]![1]!.body))).toEqual({ member_ids: ['m2'], group_id: 'td1' })

  fireEvent.click(screen.getByTestId('students-group-new'))
  fireEvent.change(await screen.findByTestId('students-group-name'), { target: { value: 'TD1' } })
  fireEvent.click(screen.getByTestId('students-group-save'))
  expect(await screen.findByTestId('students-group-name-error')).toHaveTextContent('déjà un groupe')
  fireEvent.change(screen.getByTestId('students-group-kind'), { target: { value: 'tp' } })
  fireEvent.click(screen.getByTestId('students-group-save'))
  expect(await screen.findByText('Groupe créé.')).toBeInTheDocument()
  expect(await screen.findByTestId('students-kind-tp')).toHaveTextContent('TD1')
})

test('deleting a group with timetable slots is refused with the reason', async () => {
  const { calls } = studentsBackend()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-group-edit-td1'))
  fireEvent.click(await screen.findByTestId('students-group-delete'))
  fireEvent.click(within(await screen.findByTestId('students-group-confirm')).getByTestId('students-group-confirm-submit'))
  expect(await screen.findByText(/créneaux dans l'emploi du temps/)).toBeInTheDocument()
  expect(calls('DELETE /app/classes/k/groups/td1')).toHaveLength(1)
})

test('no students yet points to the join code', async () => {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
    },
  })
  renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-empty-description')).toHaveTextContent("code ou le QR code d'inscription")
})

test('importing a roster: file, columns, preview with errors, confirm new groups, then the list', async () => {
  const entries: unknown[] = []
  const imp = {
    id: 'imp1', file_name: 'liste.xlsx', headers: ['N° Apogée', 'Nom', 'Prénom', 'Email', 'Groupe TD'], row_count: 3,
    sample: [['20000001', 'Alaoui', 'Salma', 's@uh2.ma', 'TD3']],
    mapping: { institutional_id: 0, name: [1, 2], email: 3, cours: null, td: 4, tp: null },
  }
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
      'POST /app/files': () =>
        json(201, {
          file: { id: 'f1', purpose: 'roster', name: 'liste.xlsx', mime: 'x', size: 10, url: '/app/files/f1', created_at: '' },
          upload: { method: 'PUT', url: 'http://bucket.test/orgs/f1', headers: { 'Content-Type': 'x' }, expires_at: '' },
        }),
      'PUT /orgs/f1': () => new Response(null, { status: 200 }),
      'POST /app/classes/k/roster-imports': () => json(201, { import: imp }),
      'POST /app/classes/k/roster-imports/imp1/preview': () =>
        json(200, {
          preview: {
            rows: [
              { line: 2, institutional_id: '20000001', name: 'Alaoui Salma', email: 's@uh2.ma', groups: { td: 'TD3' }, status: 'new', errors: [] },
              { line: 3, institutional_id: '', name: '', email: '', groups: {}, status: 'error', errors: ['missing_name', 'missing_key'] },
            ],
            counts: { new: 1, update: 0, error: 1 },
            unknown_groups: [{ kind: 'td', name: 'TD3', exists: false, students: 1 }],
            summary: { already_enrolled: 0, new: 1, to_check: 1, absent: 0, invitable: 1 },
            absent: [],
          },
        }),
      'POST /app/classes/k/roster-imports/imp1/commit': () => {
        entries.push({ id: 'e1', institutional_id: '20000001', name: 'Alaoui Salma', email: 's@uh2.ma', claimed: false, groups: [{ id: 'g3', kind: 'td', name: 'TD3' }] })
        return json(200, { summary: { created: 1, updated: 0, skipped: 1, groups_created: 1 } })
      },
      'GET /app/classes/k/roster': () => json(200, { entries, next: '', total: entries.length, claimed: 0 }),
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-import'))
  const file = new File(['x'.repeat(10)], 'liste.xlsx')
  fireEvent.change(await screen.findByTestId('roster-import-file'), { target: { files: [file] } })
  // The suggested mapping is filled in.
  expect(await screen.findByTestId('roster-map-name')).toHaveValue('1')
  expect(screen.getByTestId('roster-map-name2')).toHaveValue('2')
  expect(screen.getByTestId('roster-map-institutional-id')).toHaveValue('0')
  expect(screen.getByTestId('roster-import-summary')).toHaveTextContent('3 lignes lues')
  expectNoDuplicateTestIds(document.body)

  fireEvent.click(screen.getByTestId('roster-import-preview'))
  expect(await screen.findByTestId('roster-error-3')).toHaveTextContent('Ligne 3 : nom manquant · ni numéro ni e-mail')
  expect(screen.getByTestId('roster-summary-check-value')).toHaveTextContent('1')
  expect(screen.getByTestId('roster-group-td-TD3')).toHaveTextContent('TD · TD3 · 1 étudiant')
  expect(screen.getByTestId('roster-import-commit')).toBeDisabled()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  expect(await screen.findByText('Liste importée : 1 ajoutés, 0 mis à jour, 1 ignorés.')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('students-view-roster'))
  expect(await screen.findByTestId('roster-name-e1')).toHaveTextContent('Alaoui Salma')
  expect(screen.getByTestId('roster-status-e1')).toHaveTextContent('Pas encore inscrit')
  expectEveryElementHasTestId(container)
})

test('a file of the wrong type is refused before any upload', async () => {
  const { calls } = studentsBackend()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-import'))
  fireEvent.change(await screen.findByTestId('roster-import-file'), { target: { files: [new File(['x'], 'liste.pdf')] } })
  expect(await screen.findByTestId('roster-import-error')).toHaveTextContent('CSV ou XLSX')
  expect(calls('POST /app/files')).toHaveLength(0)
})

test('closing the import while the file uploads discards the late draft', async () => {
  let finish: (r: Response) => void = () => {}
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
      'POST /app/files': () =>
        json(201, {
          file: { id: 'f1', purpose: 'roster', name: 'l.csv', mime: 'text/csv', size: 3, url: '', created_at: '' },
          upload: { method: 'PUT', url: 'http://bucket.test/orgs/f1', headers: {}, expires_at: '' },
        }),
      'PUT /orgs/f1': () => new Response(null, { status: 200 }),
      'POST /app/classes/k/roster-imports': () => new Promise<Response>((r) => (finish = r)),
      'POST /app/classes/k/roster-imports/late/discard': () => new Response(null, { status: 204 }),
    },
  })
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-import'))
  fireEvent.change(await screen.findByTestId('roster-import-file'), { target: { files: [new File(['a,b'], 'l.csv')] } })
  await waitFor(() => expect(calls('POST /app/classes/k/roster-imports')).toHaveLength(1))
  fireEvent.click(screen.getByTestId('roster-import-close'))
  finish(json(201, { import: { id: 'late', file_name: 'l.csv', headers: ['Nom'], row_count: 1, sample: [], mapping: { institutional_id: null, name: [0], email: null, cours: null, td: null, tp: null } } }))
  await waitFor(() => expect(calls('POST /app/classes/k/roster-imports/late/discard')).toHaveLength(1))
  // Reopening starts from the file step.
  fireEvent.click(screen.getByTestId('students-import'))
  expect(await screen.findByTestId('roster-import-file')).toBeInTheDocument()
})

test('the Students tab shows a member muted in the discussion and mutes or unmutes her (M8-T04b)', async () => {
  const { calls, members } = studentsBackend()
  members[1]!.chat_muted_at = '2026-11-17T10:00:00Z'
  const { container } = renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-status-muted-m2-trigger')).toHaveAccessibleName('Muet dans la discussion')
  expect(screen.queryByTestId('students-email-m2')).not.toBeInTheDocument()
  expect(screen.queryByTestId('students-muted-m1')).not.toBeInTheDocument()
  expect(await screen.findByTestId('students-mute-m2')).toHaveTextContent('Rétablir l’écriture')
  // The accessible name starts with the visible text.
  expect(screen.getByTestId('students-mute-m2')).toHaveAccessibleName('Rétablir l’écriture de Salma')
  expect(screen.getByTestId('students-mute-m1')).toHaveAccessibleName('Rendre muet Amine')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('students-mute-m1'))
  await waitFor(() => expect(calls('PUT /app/classes/k/members/m1/chat-mute')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/members/m1/chat-mute')[0]![1]!.body))).toEqual({ muted: true })
  expect(await screen.findByTestId('students-muted-m1')).toBeInTheDocument()
  expect(screen.getByTestId('students-mute-m1')).toHaveTextContent('Rétablir l’écriture')
  fireEvent.click(screen.getByTestId('students-mute-m2'))
  await waitFor(() => expect(screen.queryByTestId('students-muted-m2')).not.toBeInTheDocument())
  expect(JSON.parse(String(calls('PUT /app/classes/k/members/m2/chat-mute')[0]![1]!.body))).toEqual({ muted: false })
})

test.each([
  ['an archived class', { archived: true }],
  ['an archived org', { chatReadOnly: 'org_archived' }],
])('the Students tab offers no mute on %s, and still shows the mark', async (_name, opts) => {
  const { members } = studentsBackend(opts)
  members[1]!.chat_muted_at = '2026-11-17T10:00:00Z'
  renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-muted-m2')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('students-actions-m1')).toBeInTheDocument())
  expect(screen.queryByTestId('students-mute-m1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('students-mute-m2')).not.toBeInTheDocument()
})
