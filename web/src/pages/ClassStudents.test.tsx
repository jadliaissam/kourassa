import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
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
      'GET /app/classes/k/members': (_init, url) => {
        const f = url.searchParams.get('group')
        const rows = members.filter((m) => !f || (f === 'unassigned' ? m.groups.length === 0 : m.groups.some((g) => g.id === f)))
        return json(200, { members: rows, next: '' })
      },
    },
  })
  return { ...api, groups, members }
}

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

