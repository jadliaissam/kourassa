import { fireEvent, screen, waitFor } from '@testing-library/react'
import { vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { SchoolClass } from '../workspace/classes-api'
import type { RosterPreview } from '../workspace/roster-api'

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
const IMPORT = {
  id: 'imp1', file_name: 'liste.xlsx', headers: ['N° Apogée', 'Nom', 'Prénom', 'Email', 'Groupe TD', 'Téléphone'], row_count: 38,
  sample: [['R13001026', 'NACIRI', 'Achraf', 'a.naciri@etu.ma', 'TD2', '06']],
  mapping: { institutional_id: 0, name: [1, 2], email: 3, cours: null, td: 4, tp: null },
}
const PREVIEW: RosterPreview = {
  rows: [
    { line: 2, institutional_id: 'R13001026', name: 'Naciri Achraf', email: 'a@etu.ma', groups: { td: 'TD3' }, status: 'new', errors: [], near_match: true },
    { line: 3, institutional_id: 'R2', name: 'Alaoui Salma', email: 's@etu.ma', groups: {}, status: 'update', errors: [] },
  ],
  counts: { new: 1, update: 1, error: 0 },
  unknown_groups: [{ kind: 'td', name: 'TD3', exists: false, students: 4 }],
  summary: { already_enrolled: 34, new: 2, to_check: 2, absent: 3, invitable: 2 },
  absent: [
    { entry_id: 'e1', member_id: 'm1', institutional_id: 'R1', name: 'Asmae Benali' },
    { entry_id: null, member_id: 'm2', institutional_id: null, name: 'Douae Idrissi' },
  ],
}

function backend(over: { preview?: RosterPreview | (() => Response | Promise<Response>); commit?: () => Response; joinEnabled?: boolean; imported?: unknown } = {}) {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, join_enabled: over.joinEnabled ?? true } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
      'POST /app/files': () =>
        json(201, {
          file: { id: 'f1', purpose: 'roster', name: 'liste.xlsx', mime: 'x', size: 10, url: '/app/files/f1', created_at: '' },
          upload: { method: 'PUT', url: 'http://bucket.test/orgs/f1', headers: { 'Content-Type': 'x' }, expires_at: '' },
        }),
      'PUT /orgs/f1': () => new Response(null, { status: 200 }),
      'POST /app/classes/k/roster-imports': () => json(201, { import: over.imported ?? IMPORT }),
      'POST /app/classes/k/roster-imports/imp1/preview': () => (typeof over.preview === 'function' ? over.preview() : json(200, { preview: over.preview ?? PREVIEW })),
      'POST /app/classes/k/roster-imports/imp1/commit': over.commit ?? (() => json(200, { summary: { created: 2, updated: 1, skipped: 0, groups_created: 1, removed: 3, removed_members: 2, invited: 2, not_invited: 0, invite_cap_reached: false } })),
      'POST /app/classes/k/roster-imports/imp1/discard': () => new Response(null, { status: 204 }),
      'GET /app/classes/k/roster': () => json(200, { entries: [], next: '', total: 0, claimed: 0 }),
    },
  })
}

async function toColumns() {
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-import'))
  fireEvent.change(await screen.findByTestId('roster-import-file'), { target: { files: [new File(['x'.repeat(10)], 'liste.xlsx')] } })
  await screen.findByTestId('roster-map-name')
}
async function toCheck() {
  await toColumns()
  fireEvent.click(screen.getByTestId('roster-import-preview'))
  await screen.findByTestId('roster-summary-enrolled')
}
const body = (calls: ReturnType<typeof backend>['calls']) => JSON.parse(String(calls('POST /app/classes/k/roster-imports/imp1/commit')[0]![1]!.body)) as Record<string, unknown>

test('the steps follow the import: file, columns, check, import', async () => {
  backend()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-import'))
  expect(await screen.findByTestId('roster-import-title')).toHaveTextContent("Importer une liste d'étudiants")
  expect(screen.getByTestId('roster-import-step-file')).toHaveAttribute('aria-current', 'step')
  expect(screen.getByTestId('roster-import-file')).toHaveAttribute('accept', '.csv,.xlsx')
  fireEvent.change(screen.getByTestId('roster-import-file'), { target: { files: [new File(['x'.repeat(10)], 'liste.xlsx')] } })
  await screen.findByTestId('roster-map-name')
  expect(screen.getByTestId('roster-import-step-columns')).toHaveAttribute('aria-current', 'step')
  expect(screen.getByTestId('roster-import-file-name')).toHaveTextContent('liste.xlsx')
  expect(screen.getByTestId('roster-import-file-meta')).toHaveTextContent('Lignes : 38 · Colonnes : 6')
  fireEvent.click(screen.getByTestId('roster-import-preview'))
  await screen.findByTestId('roster-summary-enrolled')
  expect(screen.getByTestId('roster-import-step-check')).toHaveAttribute('aria-current', 'step')
  expectNoDuplicateTestIds(document.body)
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  await screen.findByTestId('roster-import-result')
  expect(screen.getByTestId('roster-import-step-import')).toHaveAttribute('aria-current', 'step')
})

test('a server mapping with no name columns (null list) opens the columns step without crashing', async () => {
  backend({ imported: { ...IMPORT, mapping: { ...IMPORT.mapping, name: null } } })
  await toColumns()
  expect(screen.getByTestId('roster-import-preview')).toBeDisabled()
})

test('columns: "Ne pas importer" unmaps a field and the example shows the first row', async () => {
  const { calls } = backend()
  await toColumns()
  expect(screen.getByTestId('roster-map-email-hint')).toHaveTextContent('Exemple : a.naciri@etu.ma')
  expect(screen.getByTestId('roster-map-tp-placeholder')).toHaveTextContent('Ne pas importer')
  expect(screen.getByTestId('roster-import-map-title')).toHaveTextContent('5 sur 6 importées')
  fireEvent.change(screen.getByTestId('roster-map-email'), { target: { value: '' } })
  expect(screen.getByTestId('roster-import-map-title')).toHaveTextContent('4 sur 6 importées')
  fireEvent.click(screen.getByTestId('roster-import-preview'))
  await screen.findByTestId('roster-summary-enrolled')
  const sent = JSON.parse(String(calls('POST /app/classes/k/roster-imports/imp1/preview')[0]![1]!.body)) as { mapping: Record<string, unknown> }
  expect(sent.mapping.email).toBeNull()
})

test('the summary tiles, near matches and the new groups with their counts', async () => {
  backend()
  await toCheck()
  expect(screen.getByTestId('roster-summary-enrolled-value')).toHaveTextContent('34')
  expect(screen.getByTestId('roster-summary-new-value')).toHaveTextContent('2')
  expect(screen.getByTestId('roster-summary-check-value')).toHaveTextContent('2')
  expect(screen.getByTestId('roster-summary-absent-value')).toHaveTextContent('3')
  expect(screen.getByTestId('roster-near-2')).toHaveTextContent('Naciri Achraf')
  expect(screen.getByTestId('roster-near-flag-2')).toHaveTextContent('Nom ou n° proche')
  expect(screen.getByTestId('roster-import-near-hint')).toHaveTextContent('Correspondances')
  expect(screen.getByTestId('roster-group-td-TD3')).toHaveTextContent('4 étudiants')
  // The new group must be confirmed before the import.
  expect(screen.getByTestId('roster-import-commit')).toBeDisabled()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  expect(screen.getByTestId('roster-import-commit')).toBeEnabled()
})

test('by default nothing is removed or invited', async () => {
  const { calls } = backend()
  await toCheck()
  expect(screen.getByTestId('roster-import-invite')).not.toBeChecked()
  expect(screen.getByTestId('roster-import-remove')).not.toBeChecked()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  await screen.findByTestId('roster-import-result')
  expect(body(calls)).toMatchObject({ create_groups: true, invite_new: false, remove_absent: false })
  expect(body(calls)).not.toHaveProperty('expected_absent')
})

test('removing the absent: the list, the history wording, an explicit confirmation, expected_absent', async () => {
  const { calls } = backend()
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-remove'))
  expect(screen.getByTestId('roster-import-absent-title')).toHaveTextContent('3 étudiants seront retirés')
  expect(screen.getByTestId('roster-absent-name-0')).toHaveTextContent('Asmae Benali')
  expect(screen.getByTestId('roster-absent-id-0')).toHaveTextContent('R1')
  // 2 of 3 listed (the server lists at most 200): the rest is counted.
  expect(screen.getByTestId('roster-import-absent-more')).toHaveTextContent('et 1 autre')
  expect(screen.getByTestId('roster-import-absent-history')).toHaveTextContent('historique')
  expect(screen.getByTestId('roster-import-commit')).toBeDisabled()
  fireEvent.click(screen.getByTestId('roster-import-remove-confirm'))
  expect(screen.getByTestId('roster-import-commit')).toBeEnabled()
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  await screen.findByTestId('roster-import-result')
  expect(body(calls)).toMatchObject({ remove_absent: true, expected_absent: 3 })
  expect(screen.getByTestId('roster-result-removed')).toHaveTextContent('3')
  expect(screen.getByTestId('roster-result-history')).toBeInTheDocument()
  expect(screen.getByTestId('roster-result-created')).toHaveTextContent('2')
  expect(await screen.findByText('Liste importée : 2 ajoutés, 1 mis à jour, 0 ignorés.')).toBeInTheDocument()
})

test('unchecking the removal drops the confirmation', async () => {
  backend()
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-remove'))
  fireEvent.click(screen.getByTestId('roster-import-remove-confirm'))
  fireEvent.click(screen.getByTestId('roster-import-remove'))
  fireEvent.click(screen.getByTestId('roster-import-remove'))
  expect(screen.getByTestId('roster-import-remove-confirm')).not.toBeChecked()
  expect(screen.getByTestId('roster-import-commit')).toBeDisabled()
})

test('inviting the new students sends invite_new; nothing to invite or joining closed disables it', async () => {
  const { calls } = backend()
  await toCheck()
  expect(screen.getByTestId('roster-import-invite-label')).toHaveTextContent('Inviter les 2 nouveaux étudiants par e-mail')
  fireEvent.click(screen.getByTestId('roster-import-invite'))
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  await screen.findByTestId('roster-import-result')
  expect(body(calls)).toMatchObject({ invite_new: true, remove_absent: false })
  expect(screen.getByTestId('roster-result-invited')).toHaveTextContent('2')
})

test('no invitable student: the invitation is disabled and says why', async () => {
  backend({ preview: { ...PREVIEW, summary: { ...PREVIEW.summary, invitable: 0 }, absent: [] } })
  await toCheck()
  expect(screen.getByTestId('roster-import-invite')).toBeDisabled()
  expect(screen.getByTestId('roster-import-invite-hint')).toHaveTextContent("Aucun nouvel étudiant n'a d'e-mail")
})

test('joining closed: the invitation is disabled and says why', async () => {
  backend({ joinEnabled: false })
  await toCheck()
  expect(screen.getByTestId('roster-import-invite')).toBeDisabled()
  expect(screen.getByTestId('roster-import-invite-hint')).toHaveTextContent("L'inscription à la classe est fermée")
})

test('nobody absent: the removal is disabled', async () => {
  backend({ preview: { ...PREVIEW, summary: { ...PREVIEW.summary, absent: 0 }, absent: [] } })
  await toCheck()
  expect(screen.getByTestId('roster-import-remove')).toBeDisabled()
})

test('the invitation cap is reported in the result', async () => {
  backend({ commit: () => json(200, { summary: { created: 2, updated: 0, skipped: 0, groups_created: 0, invited: 1, not_invited: 1, invite_cap_reached: true } }) })
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-invite'))
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  expect(await screen.findByTestId('roster-result-cap')).toHaveTextContent("limite d'invitations")
  expect(screen.getByTestId('roster-result-notInvited')).toHaveTextContent('1')
})

test('absent_changed: the message offers to run the check again, and the confirmation starts over', async () => {
  let attempts = 0
  const { calls } = backend({ commit: () => (attempts++ === 0 ? apiError(409, 'absent_changed') : json(200, { summary: { created: 0, updated: 0, skipped: 0, groups_created: 0 } })) })
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-remove'))
  fireEvent.click(screen.getByTestId('roster-import-remove-confirm'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  expect(await screen.findByTestId('roster-import-error')).toHaveTextContent('Relancez la vérification')
  fireEvent.click(screen.getByTestId('roster-import-rerun'))
  await waitFor(() => expect(calls('POST /app/classes/k/roster-imports/imp1/preview')).toHaveLength(2))
  await waitFor(() => expect(screen.queryByTestId('roster-import-error')).not.toBeInTheDocument())
  expect(screen.getByTestId('roster-import-remove-confirm')).not.toBeChecked()
})

test.each([
  ['empty_file_no_removal', 'aucune ligne valide'],
  ['no_overlap', 'pas la bonne liste'],
  ['expected_absent_required', 'Relancez la vérification'],
  ['join_disabled', "L'inscription à la classe est fermée"],
  ['roster_too_large', '20 000 étudiants'],
])('commit error %s reads in French', async (code, text) => {
  backend({ commit: () => apiError(409, code) })
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  expect(await screen.findByTestId('roster-import-error')).toHaveTextContent(text)
})

test('Changer drops the draft and returns to the file step', async () => {
  const { calls } = backend()
  await toColumns()
  fireEvent.click(screen.getByTestId('roster-import-change'))
  expect(await screen.findByTestId('roster-import-file')).toBeInTheDocument()
  await waitFor(() => expect(calls('POST /app/classes/k/roster-imports/imp1/discard')).toHaveLength(1))
})

test('closing a draft discards it; a finished import is not discarded', async () => {
  const { calls } = backend()
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-close'))
  await waitFor(() => expect(calls('POST /app/classes/k/roster-imports/imp1/discard')).toHaveLength(1))
})

test('after the import the result offers Correspondances when rows looked like students', async () => {
  const { calls } = backend()
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  await screen.findByTestId('roster-import-result')
  fireEvent.click(screen.getByTestId('roster-import-matches'))
  expect(calls('POST /app/classes/k/roster-imports/imp1/discard')).toHaveLength(0)
  expect(await screen.findByTestId('students-view-matches')).toBeInTheDocument()
  expect(screen.queryByTestId('roster-import-result')).not.toBeInTheDocument()
})

test('on a phone the import is a bottom sheet', async () => {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
  backend()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-import'))
  expect(await screen.findByTestId('roster-import-grabber')).toBeInTheDocument()
  expect(screen.getByTestId('roster-import-file')).toBeInTheDocument()
})

test('a preview that ends after the dialog was closed does not reach the next import', async () => {
  let finish: (r: Response) => void = () => {}
  backend({ preview: () => new Promise<Response>((r) => (finish = r)) })
  await toColumns()
  fireEvent.click(screen.getByTestId('roster-import-preview'))
  // The mapping cannot change while the check runs.
  await waitFor(() => expect(screen.getByTestId('roster-map-name')).toBeDisabled())
  fireEvent.click(screen.getByTestId('roster-import-close'))
  fireEvent.click(await screen.findByTestId('students-import'))
  fireEvent.change(await screen.findByTestId('roster-import-file'), { target: { files: [new File(['x'.repeat(10)], 'liste.xlsx')] } })
  await screen.findByTestId('roster-map-name')
  finish(json(200, { preview: PREVIEW }))
  await new Promise((r) => setTimeout(r, 50))
  expect(screen.queryByTestId('roster-summary-enrolled')).not.toBeInTheDocument()
  expect(screen.getByTestId('roster-import-step-columns')).toHaveAttribute('aria-current', 'step')
})

test('the commit waits for a check that is running again, and a toggle clears an old commit error', async () => {
  let attempts = 0
  let finish: (r: Response) => void = () => {}
  backend({
    commit: () => apiError(409, 'absent_changed'),
    preview: () => (attempts++ === 0 ? json(200, { preview: PREVIEW }) : new Promise<Response>((r) => (finish = r))),
  })
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  await screen.findByTestId('roster-import-error')
  // Toggling an option clears the stale error.
  fireEvent.click(screen.getByTestId('roster-import-invite'))
  await waitFor(() => expect(screen.queryByTestId('roster-import-error')).not.toBeInTheDocument())
  fireEvent.click(screen.getByTestId('roster-import-commit'))
  fireEvent.click(await screen.findByTestId('roster-import-rerun'))
  await waitFor(() => expect(screen.getByTestId('roster-import-commit')).toBeDisabled())
  finish(json(200, { preview: PREVIEW }))
  // The new check asks for the groups' confirmation again.
  fireEvent.click(await screen.findByTestId('roster-import-create-groups'))
  await waitFor(() => expect(screen.getByTestId('roster-import-commit')).toBeEnabled())
})

test('finished steps are announced', async () => {
  backend()
  await toColumns()
  expect(screen.getByTestId('roster-import-step-file-sr')).toHaveTextContent('terminée')
})

const AR_IMPORT = {
  ...IMPORT,
  headers: ['N° Apogée', 'Nom', 'Prénom', 'Email', 'Groupe TD', 'الاسم'],
  sample: [['R13001026', 'NACIRI', 'Achraf', 'a.naciri@etu.ma', 'TD2', 'الناصري']],
  mapping: { ...IMPORT.mapping, name_ar: [5] },
}
const optionValues = (testId: string) => Array.from((screen.getByTestId(testId) as HTMLSelectElement).options).map((o) => o.value)

test('the Arabic name mapping: the suggestion shows, a column is in one name only, the mapping is sent', async () => {
  const { calls } = backend({ imported: AR_IMPORT })
  await toColumns()
  expect((screen.getByTestId('roster-map-name-ar') as HTMLSelectElement).value).toBe('5')
  expect(screen.getByTestId('roster-map-name-ar-hint')).toHaveTextContent('الناصري')
  // A column mapped to the Arabic name is not offered to the Latin one, and the reverse.
  expect(optionValues('roster-map-name')).not.toContain('5')
  expect(optionValues('roster-map-name-ar')).not.toContain('1')
  expect(optionValues('roster-map-name-ar')).not.toContain('2')
  // A second Arabic column can be added (up to 3), then removed with the first.
  expect(screen.getByTestId('roster-map-name-ar2')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('roster-map-name-ar'), { target: { value: '' } })
  expect(screen.queryByTestId('roster-map-name-ar2')).toBeNull()
  fireEvent.change(screen.getByTestId('roster-map-name-ar'), { target: { value: '5' } })
  fireEvent.click(screen.getByTestId('roster-import-preview'))
  await screen.findByTestId('roster-summary-enrolled')
  const sent = JSON.parse(String(calls('POST /app/classes/k/roster-imports/imp1/preview')[0]![1]!.body)) as { mapping: Record<string, unknown> }
  expect(sent.mapping).toMatchObject({ name: [1, 2], name_ar: [5] })
})

test('no Arabic column: name_ar is an empty list, the Latin name is unchanged', async () => {
  const { calls } = backend()
  await toColumns()
  expect((screen.getByTestId('roster-map-name-ar') as HTMLSelectElement).value).toBe('')
  fireEvent.click(screen.getByTestId('roster-import-preview'))
  await screen.findByTestId('roster-summary-enrolled')
  const sent = JSON.parse(String(calls('POST /app/classes/k/roster-imports/imp1/preview')[0]![1]!.body)) as { mapping: Record<string, unknown> }
  expect(sent.mapping).toMatchObject({ name: [1, 2], name_ar: [] })
})

test('the absent list and the roster show the other name version only when there is one', async () => {
  backend({ preview: { ...PREVIEW, absent: [{ entry_id: 'e1', member_id: 'm1', institutional_id: 'R1', name: 'Asmae Benali', alt_name: 'أسماء بنعلي' }, { entry_id: null, member_id: 'm2', institutional_id: null, name: 'Douae Idrissi', alt_name: null }] } })
  await toCheck()
  fireEvent.click(screen.getByTestId('roster-import-create-groups'))
  fireEvent.click(screen.getByTestId('roster-import-remove'))
  expect(screen.getByTestId('roster-absent-alt-name-0').tagName).toBe('BDI')
  expect(screen.getByTestId('roster-absent-alt-name-0')).toHaveTextContent('أسماء بنعلي')
  expect(screen.queryByTestId('roster-absent-alt-name-1')).toBeNull()
})
