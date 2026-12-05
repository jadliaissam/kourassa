import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { AssignmentList, AssignmentStats, AssignmentSummary } from '../workspace/assignments-api'

// The class's Devoirs tab (UX9-T02): header, quick create, filter chips with the list read's counts, the rows' figures.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (archived: string | null = null) => ({
  id: 'k', title: 'L3 Info', course_id: 'c2', semester_id: 's1', course_title: 'Systèmes', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: archived, purge_at: null, created_at: '', updated_at: '',
})
const stats = (o: Partial<AssignmentStats>): AssignmentStats => ({
  students: 38, submitted: 0, late: 0, graded: 0, to_grade: 0, not_submitted: 38, not_submitted_expired: 0, extensions: 0, average: null, averaged: 0, ...o,
})
const a = (id: string, title: string, o: Partial<AssignmentSummary>): AssignmentSummary => ({
  id, title, state: 'open', category_id: null, max_points: 20, opens_at: null, closes_at: '2099-11-23T23:59:00Z', published_at: null, submissions: 0, updated_at: '', ...o,
})
const LIST: AssignmentList = {
  assignments: [
    a('n', 'Rapport d’optimisation', { category_id: 'cat', opens_at: '2026-11-10T08:00:00Z', stats: stats({ submitted: 11, to_grade: 11 }), submissions: 11 }),
    a('p', 'Plan de sauvegarde', {
      category_id: 'cat', closes_at: '2020-11-06T23:59:00Z', published_at: '2020-11-10T08:00:00Z',
      stats: stats({ submitted: 28, graded: 17, to_grade: 11, late: 3, average: 14.6, averaged: 17 }), submissions: 28,
    }),
    a('d', 'Brouillon TP', { state: 'draft', stats: stats({}) }),
  ],
  counts: { all: 3, to_grade: 2, open: 1, past_due: 1, published: 1, drafts: 1 },
  late_penalty: null,
}

function backend(list: AssignmentList | Response = LIST, me: Account = PROF, archived: string | null = null, extra: Record<string, (init?: RequestInit) => Response> = {}) {
  return fakeApi({
    account: me,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls(archived) }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [{ id: 'cat', name: 'Contrôle continu', weight: 1, share: 1, position: 0 }] }),
      'GET /app/classes/k/assignments': () => (list instanceof Response ? list : json(200, list)),
      ...extra,
    },
  })
}
const open = () => renderApp('/workspace/org-a/classes/k?tab=assignments')
stubDesktopViewport()
function phone() {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
}
const rows = () => screen.getAllByTestId(/^assignments-a-[a-z0-9]+$/)

test('the header, the chips with the read’s counts and every row show the list read', async () => {
  backend()
  const { container } = open()
  expect(await screen.findByTestId('assignments-summary')).toHaveTextContent('3 devoirs · 39 rendus · 22 à noter')
  expect(screen.getByTestId('assignments-rubrics')).toHaveAttribute('href', '/workspace/org-a/rubrics')
  expect(screen.getByTestId('assignments-filter-all')).toHaveTextContent('Tous 3')
  expect(screen.getByTestId('assignments-filter-toGrade')).toHaveTextContent('À noter 2')
  expect(screen.getByTestId('assignments-filter-open')).toHaveTextContent('Ouverts 1')
  expect(screen.getByTestId('assignments-filter-pastDue')).toHaveTextContent('Date passée 1')
  expect(screen.getByTestId('assignments-filter-published')).toHaveTextContent('Notes publiées 1')
  // An open one ahead of its date.
  await waitFor(() => expect(screen.getByTestId('assignments-a-n-points')).toHaveTextContent('20 pts · Contrôle continu'))
  expect(screen.getByTestId('assignments-a-n-state')).toHaveTextContent('Ouvert')
  expect(screen.getByTestId('assignments-a-n-visible')).toHaveTextContent('Visible depuis')
  expect(screen.getByTestId('assignments-a-n-submitted')).toHaveTextContent(/11\s*\/ 38 rendus/)
  expect(screen.getByTestId('assignments-a-n-to-grade')).toHaveTextContent('11 à noter')
  expect(screen.getByTestId('assignments-a-n-no-grade')).toHaveTextContent('Aucune note')
  expect(screen.queryByTestId('assignments-a-n-late')).not.toBeInTheDocument()
  expect(screen.getByTestId('assignments-a-n-progress')).toHaveAttribute('aria-valuenow', '29')
  // Past its date, graded in part, published.
  expect(screen.getByTestId('assignments-a-p-state')).toHaveTextContent('Date passée')
  expect(screen.getByTestId('assignments-a-p-published')).toHaveTextContent('Notes publiées')
  expect(screen.getByTestId('assignments-a-p-average')).toHaveTextContent('Moyenne 14,6/20')
  expect(screen.getByTestId('assignments-a-p-late')).toHaveTextContent('3 en retard')
  expect(screen.getByTestId('assignments-a-p-progress')).toHaveAttribute('aria-valuenow', '74')
  expect(screen.getByTestId('assignments-a-p-open')).toHaveAttribute('href', '/workspace/org-a/classes/k/assignments/p')
  // A draft shows no figures.
  expect(screen.getByTestId('assignments-a-d-state')).toHaveTextContent('Brouillon')
  expect(screen.queryByTestId('assignments-a-d-progress')).not.toBeInTheDocument()
  expect(rows()).toHaveLength(3)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a chip narrows the list in the browser', async () => {
  backend()
  open()
  await screen.findByTestId('assignments-list')
  fireEvent.click(screen.getByTestId('assignments-filter-pastDue'))
  expect(rows().map((r) => r.dataset.testid)).toEqual(['assignments-a-p'])
  fireEvent.click(screen.getByTestId('assignments-filter-open'))
  expect(rows().map((r) => r.dataset.testid)).toEqual(['assignments-a-n'])
  fireEvent.click(screen.getByTestId('assignments-filter-toGrade'))
  expect(rows()).toHaveLength(2)
  fireEvent.click(screen.getByTestId('assignments-filter-published'))
  expect(rows().map((r) => r.dataset.testid)).toEqual(['assignments-a-p'])
  expect(screen.getByTestId('assignments-filter-published')).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByTestId('assignments-filter-all'))
  expect(rows()).toHaveLength(3)
})

test('with nothing in a filter the list says so and offers every assignment', async () => {
  backend({ ...LIST, assignments: [LIST.assignments[2]!], counts: { ...LIST.counts, all: 1, published: 0, to_grade: 0 } })
  open()
  await screen.findByTestId('assignments-list')
  fireEvent.click(screen.getByTestId('assignments-filter-published'))
  expect(screen.getByTestId('assignments-nomatch')).toHaveTextContent('Aucun devoir dans ce filtre.')
  fireEvent.click(within(screen.getByTestId('assignments-nomatch')).getByTestId('assignments-clear'))
  expect(rows()).toHaveLength(1)
})

test('quick create posts the title, points and due date and shows the server’s refusal', async () => {
  const { calls } = backend(LIST, PROF, null, {
    'POST /app/classes/k/assignments': () => apiError(400, 'invalid_dates'),
  })
  open()
  const submit = await screen.findByTestId('assignments-new-submit')
  expect(submit).toBeDisabled()
  fireEvent.change(screen.getByTestId('assignments-new-title'), { target: { value: 'Exposé' } })
  fireEvent.change(screen.getByTestId('assignments-new-points'), { target: { value: '10' } })
  fireEvent.change(screen.getByTestId('assignments-new-due'), { target: { value: '2099-12-08T09:00' } })
  fireEvent.click(submit)
  expect(await screen.findByTestId('assignments-new-error')).toHaveTextContent('date limite')
  expect(JSON.parse(String(calls('POST /app/classes/k/assignments')[0]![1]!.body))).toEqual({
    title: 'Exposé', max_points: 10, category_id: null, opens_at: '', closes_at: '2099-12-08T09:00', body_md: '',
  })
})

test('an archived class has no quick create', async () => {
  backend(LIST, PROF, '2026-04-06T08:00:00Z')
  open()
  await screen.findByTestId('assignments-list')
  expect(screen.getByTestId('assignments-read-only')).toBeInTheDocument()
  expect(screen.queryByTestId('assignments-new')).not.toBeInTheDocument()
  expect(screen.queryByTestId('assignments-new-open')).not.toBeInTheDocument()
})

test('an empty class shows the empty state', async () => {
  backend({ assignments: [], counts: { all: 0, to_grade: 0, open: 0, past_due: 0, published: 0, drafts: 0 }, late_penalty: null })
  open()
  expect(await screen.findByTestId('assignments-empty')).toBeInTheDocument()
})

test('a phone draws cards with the figures as pills and opens the box from the floating button', async () => {
  phone()
  backend()
  const { container } = open()
  await screen.findByTestId('assignments-list')
  expect(screen.queryByTestId('assignments-new')).not.toBeInTheDocument()
  expect(screen.getByTestId('assignments-a-p-submitted')).toHaveTextContent('28 / 38 rendus')
  expect(screen.getByTestId('assignments-a-p-to-grade')).toHaveTextContent('11 à noter')
  expect(screen.getByTestId('assignments-a-p-average')).toHaveTextContent('moy. 14,6')
  expect(screen.getByTestId('assignments-a-p-late')).toHaveTextContent('3 en retard')
  expect(screen.queryByTestId('assignments-a-p-progress')).not.toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('assignments-a-p-phone-line')).toHaveTextContent('20 pts · Contrôle continu'))
  expect(screen.getByTestId('assignments-a-p-open')).toHaveClass('max-md:after:absolute', 'max-md:after:inset-0')
  fireEvent.click(screen.getByTestId('assignments-new-floating'))
  expect(await screen.findByTestId('assignments-new')).toBeInTheDocument()
  expect(screen.queryByTestId('assignments-new-floating')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('in Arabic the page is right to left and the counts take their plural forms', async () => {
  backend(LIST, { ...PROF, locale: 'ar', prefs_saved: true })
  open()
  expect(await screen.findByTestId('assignments-summary')).toHaveTextContent('3 فروض')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(screen.getByTestId('assignments-filter-all')).toHaveTextContent('الكل')
})

test('an assignment closed by hand says Fermé in place of past due (owner 2026-12-05)', async () => {
  backend({ ...LIST, assignments: [a('c', 'Fermé tôt', { closes_at: '2020-11-06T23:59:00Z', closed_at: '2020-11-06T23:59:00Z', stats: stats({}) })] })
  open()
  expect(await screen.findByTestId('assignments-a-c-state')).toHaveTextContent('Fermé')
})
