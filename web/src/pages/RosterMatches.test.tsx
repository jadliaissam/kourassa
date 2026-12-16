import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { IdentityReview, Match, MatchMember } from '../workspace/roster-api'
import type { SchoolClass } from '../workspace/classes-api'

// The Students tab's "Correspondances" view (M1-T09).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
const mem = (id: string, name: string, inst: string | null, alt: string | null = null): MatchMember => ({
  id, account_id: `a-${id}`, display_name: name, alt_name: alt, email: `${id}@gmail.test`, institutional_id: inst, institutional_email: null,
})

function backend(opts: { confirm?: () => Response; entryEmail?: string } = {}) {
  let matches: Match[] = [
    { member: mem('m1', 'Amina', 'R130045', 'أمينة'), entry: { id: 'e1', name: 'Benali Amina', alt_name: 'بنعلي أمينة', institutional_id: 'R13-0045', email: opts.entryEmail ?? null, groups: [{ id: 'td1', kind: 'td', name: 'TD1' }] }, by: 'id' },
  ]
  let unmatched = [mem('m2', 'Youssef', null)]
  let reviews: IdentityReview[] = [
    { id: 'r1', member_id: 'm3', account_id: 'a-m3', display_name: 'Nora', alt_name: 'نورا', email: 'n@gmail.test', old_institutional_id: 'A1000', new_institutional_id: 'B2000', created_at: '2026-10-31T10:00:00Z' },
  ]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
      'GET /app/classes/k/matches': () => json(200, { matches, unmatched }),
      'GET /app/classes/k/identity-reviews': () => json(200, { reviews }),
      'POST /app/classes/k/matches/confirm': () => {
        if (opts.confirm) return opts.confirm()
        matches = []
        return json(200, { matched: { member_id: 'm1', entry_id: 'e1' } })
      },
      'POST /app/classes/k/identity-reviews/r1/approve': () => {
        reviews = []
        return new Response(null, { status: 204 })
      },
    },
  })
  return { ...api, clearAll: () => ((matches = []), (unmatched = []), (reviews = [])) }
}

test('the other name version shows under each name (member, entry, review) and is absent when null', async () => {
  backend()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  await screen.findByTestId('matches-row-m1-e1')
  for (const id of ['matches-row-m1-e1-member-alt-name', 'matches-row-m1-e1-entry-alt-name', 'matches-review-r1-alt-name']) {
    expect(screen.getByTestId(id).tagName).toBe('BDI')
  }
  expect(screen.getByTestId('matches-row-m1-e1-member-alt-name')).toHaveTextContent('أمينة')
  expect(screen.getByTestId('matches-review-r1-alt-name')).toHaveTextContent('نورا')
  expect(screen.queryByTestId('matches-unmatched-m2-alt-name')).toBeNull()
})

test('suggestions, unmatched students and ID reviews; confirming and approving', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  const row = await screen.findByTestId('matches-row-m1-e1')
  expect(within(row).getByTestId('matches-row-m1-e1-member-key')).toHaveTextContent('R130045')
  expect(within(row).getByTestId('matches-row-m1-e1-entry-key')).toHaveTextContent('R13-0045')
  expect(within(row).getByTestId('matches-row-m1-e1-entry-groups')).toHaveTextContent('TD1')
  expect(within(row).getByTestId('matches-row-m1-e1-by')).toHaveTextContent('par code')
  expect(screen.getByTestId('matches-unmatched-m2-id')).toHaveTextContent('sans code')
  expect(screen.getByTestId('matches-review-r1-change')).toHaveTextContent('Code A1000 → B2000')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('matches-row-m1-e1-confirm'))
  expect(await screen.findByTestId('matches-suggested-none')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/classes/k/matches/confirm')[0]![1]!.body))).toEqual({ member_id: 'm1', entry_id: 'e1' })

  fireEvent.click(screen.getByTestId('matches-review-r1-approve'))
  await waitFor(() => expect(screen.queryByTestId('matches-reviews')).not.toBeInTheDocument())
  // Sent as shown: the request's date.
  expect(JSON.parse(String(calls('POST /app/classes/k/identity-reviews/r1/approve')[0]![1]!.body))).toEqual({ created_at: '2026-10-31T10:00:00Z' })
})

test('a suggestion taken meanwhile is explained and the list refetched', async () => {
  const { calls } = backend({ confirm: () => apiError(409, 'entry_claimed') })
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  fireEvent.click(await screen.findByTestId('matches-row-m1-e1-confirm'))
  expect(await screen.findByText('Un autre étudiant est déjà rattaché à cette ligne de la liste.')).toBeInTheDocument()
  await waitFor(() => expect(calls('GET /app/classes/k/matches').length).toBeGreaterThan(1))
})

test('the official list\'s email: a hint, then what became of it on confirmation', async () => {
  backend({ entryEmail: 'amina.benali@uh2.ac.ma', confirm: () => json(200, { matched: { member_id: 'm1', entry_id: 'e1', login_email: 'added' } }) })
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  expect(await screen.findByTestId('matches-login-email-hint')).toHaveTextContent('proposé à l’étudiant(e)')
  fireEvent.click(screen.getByTestId('matches-row-m1-e1-confirm'))
  expect(await screen.findByText(/amina\.benali@uh2\.ac\.ma proposée/)).toBeInTheDocument()
})

test('an official list email another account uses is not added, and the professor is told', async () => {
  backend({ entryEmail: 'amina.benali@uh2.ac.ma', confirm: () => json(200, { matched: { member_id: 'm1', entry_id: 'e1', login_email: 'taken' } }) })
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  fireEvent.click(await screen.findByTestId('matches-row-m1-e1-confirm'))
  expect(await screen.findByText(/déjà utilisée : non ajoutée/)).toBeInTheDocument()
})

test('no email on the list: no hint', async () => {
  backend()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  await screen.findByTestId('matches-row-m1-e1')
  expect(screen.queryByTestId('matches-login-email-hint')).toBeNull()
})

test('nothing to match: an empty state', async () => {
  const b = backend()
  b.clearAll()
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  expect(await screen.findByTestId('matches-empty-title')).toHaveTextContent('Tout est rattaché')
})

test('the list’s remaining students: accounts created for the picked ones with an email; a prepared account merged into a student', async () => {
  let entries = [
    { id: 'e5', name: 'Idrissi Nora', alt_name: null, institutional_id: 'R130050', email: 'nora@uh2.test', groups: [] },
    { id: 'e6', name: 'Alaoui Karim', alt_name: null, institutional_id: null, email: null, groups: [] },
  ]
  let prepared = [{ id: 'p1', account_id: 'a-p1', display_name: 'Benali Amina', alt_name: null, email: 'amina@uh2.test', institutional_id: 'R130045' }]
  let unmatched = [mem('m2', 'Amina', null)]
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
      'GET /app/classes/k/matches': () => json(200, { matches: [], unmatched, unclaimed_entries: entries, prepared }),
      'GET /app/classes/k/identity-reviews': () => json(200, { reviews: [] }),
      'POST /app/classes/k/roster/accounts': () => {
        entries = entries.filter((e) => e.id !== 'e5')
        return json(200, { result: { created: 1, enrolled: 0, skipped: [] } })
      },
      'POST /app/classes/k/prepared-merges': () => {
        prepared = []
        unmatched = []
        return json(200, { kept_id: 'a-m2', counts: {}, login_emails: ['amina@uh2.test'] })
      },
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-view-matches'))
  await screen.findByTestId('matches-unclaimed')
  expect(screen.getByTestId('matches-unclaimed-e6-pick')).toBeDisabled()
  expect(screen.getByTestId('matches-unclaimed-e6-pick-hint')).toHaveTextContent('E-mail manquant')
  expect(screen.getByTestId('matches-unclaimed-create')).toBeDisabled()
  expect(screen.getByTestId('matches-prepared-p1-badge')).toHaveTextContent('Non activé')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('matches-unclaimed-all'))
  expect(screen.getByTestId('matches-unclaimed-create')).toHaveTextContent('Créer les comptes (1)')
  fireEvent.click(screen.getByTestId('matches-unclaimed-create'))
  expect(await screen.findByTestId('matches-unclaimed-dialog-text')).toHaveTextContent('Aucun e-mail n’est envoyé')
  fireEvent.click(screen.getByTestId('matches-unclaimed-dialog-confirm'))
  await waitFor(() => expect(calls('POST /app/classes/k/roster/accounts')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/roster/accounts')[0]![1]?.body))).toEqual({ entry_ids: ['e5'] })
  await waitFor(() => expect(screen.queryByTestId('matches-unclaimed-e5')).toBeNull())

  fireEvent.click(screen.getByTestId('matches-unmatched-m2-merge'))
  fireEvent.change(await screen.findByTestId('matches-unmatched-m2-merge-select'), { target: { value: 'p1' } })
  fireEvent.click(screen.getByTestId('matches-unmatched-m2-merge-confirm'))
  await waitFor(() => expect(calls('POST /app/classes/k/prepared-merges')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/prepared-merges')[0]![1]?.body))).toEqual({ prepared_member_id: 'p1', member_id: 'm2' })
  await waitFor(() => expect(screen.queryByTestId('matches-prepared')).toBeNull())
})
