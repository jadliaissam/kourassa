import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { QuizList, QuizSummary } from '../workspace/quizzes-api'

// The Quizzes tab (UX8-T02): KPIs, state chips with counts, search, the rows' figures, the menu.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (archived: string | null = null) => ({
  id: 'k', title: 'L3 Info', course_id: 'c2', semester_id: 's1', course_title: 'Systèmes', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: archived, purge_at: null, created_at: '', updated_at: '',
})
const quiz = (id: string, title: string, state: QuizSummary['state'], extra: Partial<QuizSummary> = {}): QuizSummary => ({
  id, title, state, category_id: null, opens_at: null, closes_at: null, time_limit_minutes: null, max_attempts: 1, questions: 8, max_points: 10, updated_at: '', ...extra,
})
const stats = (submitted: number, average: number | null, to_grade = 0, published = false) => ({ submitted, total: 38, to_grade, average, published })
const LIST: QuizList = {
  quizzes: [
    quiz('d', 'Examen blanc', 'draft', { questions: 11, max_points: 18.5, time_limit_minutes: 90, stats: stats(0, null) }),
    quiz('c2', 'Contrôle continu 2', 'closed', { opens_at: '2026-11-19T09:00:00Z', closes_at: '2026-11-19T10:30:00Z', time_limit_minutes: 90, stats: stats(36, 11.4) }),
    quiz('t', 'Quiz d’entraînement', 'closed', { stats: stats(31, 9.6, 6, true) }),
  ],
  counts: { total: 3, draft: 1, scheduled: 0, open: 0, closed: 2, to_grade: 6 },
  kpis: { participation_avg: 0.91, class_average: 12.1, to_grade: 6, next_quiz: null },
}

function backend(list: QuizList | Response = LIST, me: Account = PROF, archived: string | null = null, extra: Record<string, () => Response> = {}) {
  return fakeApi({
    account: me,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls(archived) }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/quizzes': () => (list instanceof Response ? list : json(200, list)),
      'DELETE /app/classes/k/quizzes/d': () => new Response(null, { status: 204 }),
      ...extra,
    },
  })
}
const open = () => renderApp('/workspace/org-a/classes/k?tab=quizzes')
stubDesktopViewport()
function phone() {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
}
const rows = () => screen.getAllByTestId(/^quizzes-q-[a-z0-9]+$/)

test('the header, the KPIs, the chips with counts and every row show the list read', async () => {
  backend()
  const { container } = open()
  expect(await screen.findByTestId('quizzes-summary')).toHaveTextContent('3 quiz · 1 brouillon · 6 réponses à corriger')
  expect(screen.getByTestId('quizzes-kpi-participation-value')).toHaveTextContent('91 %')
  expect(screen.getByTestId('quizzes-kpi-participation-note')).toHaveTextContent('sur les 2 quiz fermés')
  expect(screen.getByTestId('quizzes-kpi-average-value')).toHaveTextContent('12,1/20')
  expect(screen.getByTestId('quizzes-kpi-to-grade-value')).toHaveTextContent('6')
  expect(screen.getByTestId('quizzes-kpi-next-value')).toHaveTextContent('—')
  expect(screen.getByTestId('quizzes-kpi-next-note')).toHaveTextContent('aucun quiz programmé')
  expect(screen.getByTestId('quizzes-filter-all')).toHaveTextContent('Tous 3')
  expect(screen.getByTestId('quizzes-filter-draft')).toHaveTextContent('Brouillons 1')
  expect(screen.getByTestId('quizzes-filter-open')).toHaveTextContent('Ouverts 0')
  expect(screen.getByTestId('quizzes-filter-closed')).toHaveTextContent('Fermés 2')
  // A draft: no opening yet, "Continuer".
  expect(screen.getByTestId('quizzes-q-d-questions')).toHaveTextContent('11 questions · 18,5 pts')
  expect(screen.getByTestId('quizzes-q-d-limit')).toHaveTextContent('90 min')
  expect(screen.getByTestId('quizzes-q-d-unpublished')).toHaveTextContent('Pas encore publié · ouverture non définie')
  expect(screen.getByTestId('quizzes-q-d-primary')).toHaveTextContent('Continuer')
  // Closed: submissions, average, to grade, published, "Résultats".
  expect(screen.getByTestId('quizzes-q-c2-window')).toHaveTextContent(/19\/11 · \d\d:\d\d → \d\d:\d\d/)
  expect(screen.getByTestId('quizzes-q-c2-submitted')).toHaveTextContent(/36\s*\/ 38 rendus/)
  expect(screen.getByTestId('quizzes-q-c2-average')).toHaveTextContent('11,4/20')
  expect(screen.getByTestId('quizzes-q-c2-published')).toHaveTextContent('Notes non publiées')
  expect(screen.queryByTestId('quizzes-q-c2-to-grade')).not.toBeInTheDocument()
  expect(screen.getByTestId('quizzes-q-c2-primary')).toHaveTextContent('Résultats')
  expect(screen.getByTestId('quizzes-q-t-to-grade')).toHaveTextContent('6 réponses à corriger')
  expect(screen.getByTestId('quizzes-q-t-published')).toHaveTextContent('Notes publiées')
  expect(screen.getByTestId('quizzes-q-t-limit')).toHaveTextContent('sans limite')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a state chip and the search narrow the list; nothing found offers to clear', async () => {
  backend()
  open()
  await screen.findByTestId('quizzes-list')
  fireEvent.click(screen.getByTestId('quizzes-filter-closed'))
  expect(screen.getByTestId('quizzes-filter-closed')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.queryByTestId('quizzes-q-d')).not.toBeInTheDocument()
  expect(rows()).toHaveLength(2)
  // Accents and case are ignored.
  fireEvent.change(screen.getByTestId('quizzes-search'), { target: { value: 'ENTRAINEMENT' } })
  expect(rows()).toHaveLength(1)
  expect(screen.getByTestId('quizzes-q-t')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quizzes-filter-draft'))
  expect(await screen.findByTestId('quizzes-nomatch')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quizzes-clear'))
  expect(rows()).toHaveLength(3)
  expect(screen.getByTestId('quizzes-search')).toHaveValue('')
})

test('an older answer without stats, counts or KPIs still lists the quizzes', async () => {
  backend({ quizzes: [quiz('d', 'Examen blanc', 'draft')] })
  open()
  expect(await screen.findByTestId('quizzes-q-d')).toHaveTextContent('Examen blanc')
  expect(screen.queryByTestId('quizzes-kpis')).not.toBeInTheDocument()
  expect(screen.getByTestId('quizzes-summary')).toHaveTextContent('1 quiz · 1 brouillon')
})

test('an empty class shows the empty state with the new and import actions', async () => {
  backend({ quizzes: [] })
  open()
  expect(await screen.findByTestId('quizzes-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-kpis')).not.toBeInTheDocument()
  expect(screen.getByTestId('quizzes-new-open')).toBeInTheDocument()
  expect(screen.getByTestId('quizzes-import-open')).toBeInTheDocument()
})

test('a failed read says why and can be tried again', async () => {
  backend(apiError(500, 'internal'))
  open()
  expect(await screen.findByTestId('quizzes-error')).toBeInTheDocument()
  expect(screen.getByTestId('quizzes-retry')).toBeInTheDocument()
})

test('an archived class reads only: no new, import or delete', async () => {
  backend(LIST, PROF, '2026-01-01T00:00:00Z')
  open()
  expect(await screen.findByTestId('quizzes-read-only')).toHaveTextContent('archivée')
  await screen.findByTestId('quizzes-list')
  expect(screen.queryByTestId('quizzes-new-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-import-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-new-floating')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quizzes-q-d-menu'))
  expect(screen.queryByTestId('quizzes-q-d-menu-delete')).not.toBeInTheDocument()
})

test('a draft is deleted from its menu after a confirmation; a closed quiz has no delete', async () => {
  const { calls } = backend()
  open()
  fireEvent.click(await screen.findByTestId('quizzes-q-c2-menu'))
  expect(await screen.findByTestId('quizzes-q-c2-menu-open')).toHaveTextContent('Résultats')
  expect(screen.queryByTestId('quizzes-q-c2-menu-delete')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quizzes-q-d-menu'))
  fireEvent.click(await screen.findByTestId('quizzes-q-d-menu-delete'))
  const confirm = await screen.findByTestId('quizzes-q-d-delete-confirm')
  expect(confirm).toHaveTextContent('Supprimer « Examen blanc » ?')
  fireEvent.click(within(confirm).getByTestId('quizzes-q-d-delete-confirm-submit'))
  await waitFor(() => expect(calls('DELETE /app/classes/k/quizzes/d')).toHaveLength(1))
})

test('a new quiz is asked for its title in a dialog', async () => {
  backend()
  open()
  fireEvent.click(await screen.findByTestId('quizzes-new-open'))
  expect(await screen.findByTestId('quizzes-new-submit')).toBeDisabled()
  fireEvent.change(screen.getByTestId('quizzes-new-title'), { target: { value: 'Quiz 1' } })
  expect(screen.getByTestId('quizzes-new-submit')).toBeEnabled()
})

test('an impersonation reads only', async () => {
  backend(LIST, { ...PROF, impersonator_id: 'admin-1' })
  open()
  await screen.findByTestId('quizzes-list')
  expect(await screen.findByTestId('quizzes-read-only')).toHaveTextContent('lecture seule')
  expect(screen.queryByTestId('quizzes-new-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-import-open')).not.toBeInTheDocument()
})

test('the next quiz shows its day and its title', async () => {
  backend({ ...LIST, kpis: { ...LIST.kpis!, next_quiz: { id: 's', title: 'Quiz de rentrée', opens_at: '2026-12-02T09:00:00Z' } } })
  open()
  expect(await screen.findByTestId('quizzes-kpi-next-value')).toHaveTextContent('02/12')
  expect(screen.getByTestId('quizzes-kpi-next-title')).toHaveTextContent('Quiz de rentrée')
})

test('closed quizzes of a class without students are left out of the participation note', async () => {
  const none = (id: string) => quiz(id, id, 'closed', { stats: { submitted: 0, total: 0, to_grade: 0, average: null, published: false } })
  backend({ quizzes: [none('a'), quiz('b', 'b', 'closed', { stats: stats(30, 12) })], kpis: { participation_avg: 0.8, class_average: 12, to_grade: 0, next_quiz: null } })
  open()
  expect(await screen.findByTestId('quizzes-kpi-participation-note')).toHaveTextContent('sur le quiz fermé')
})

test('the retry button reads the list again', async () => {
  let n = 0
  const { calls } = backend(LIST, PROF, null, { 'GET /app/classes/k/quizzes': () => (++n === 1 ? apiError(500, 'internal') : json(200, LIST)) })
  open()
  fireEvent.click(await screen.findByTestId('quizzes-retry'))
  expect(await screen.findByTestId('quizzes-list')).toBeInTheDocument()
  expect(calls('GET /app/classes/k/quizzes').length).toBeGreaterThanOrEqual(2)
})

test('a scheduled quiz says Continuer and an open one shows its empty bar', async () => {
  backend({
    quizzes: [
      quiz('s', 'Programmé', 'scheduled', { opens_at: '2026-12-02T09:00:00Z', closes_at: '2026-12-05T18:00:00Z', stats: stats(0, null) }),
      quiz('o', 'Ouvert', 'open', { opens_at: '2026-11-20T09:00:00Z', closes_at: '2026-11-30T18:00:00Z', stats: stats(0, null) }),
    ],
  })
  open()
  expect(await screen.findByTestId('quizzes-q-s-primary')).toHaveTextContent('Continuer')
  // Several days: both days with their times, no dot between day and time.
  expect(screen.getByTestId('quizzes-q-s-window-text')).toHaveTextContent(/^02\/12 \d\d:\d\d → 05\/12 \d\d:\d\d$/)
  expect(screen.getByTestId('quizzes-q-o-primary')).toHaveTextContent('Résultats')
  expect(screen.getByTestId('quizzes-q-o-progress')).toHaveAttribute('aria-valuenow', '0')
  expect(screen.getByTestId('quizzes-q-o-submitted')).toHaveTextContent(/0\s*\/ 38 rendus/)
  expect(screen.queryByTestId('quizzes-q-o-published')).not.toBeInTheDocument()
})

test('a refused delete shows its error in the confirmation', async () => {
  backend(LIST, PROF, null, { 'DELETE /app/classes/k/quizzes/d': () => apiError(409, 'quiz_locked') })
  open()
  fireEvent.click(await screen.findByTestId('quizzes-q-d-menu'))
  fireEvent.click(await screen.findByTestId('quizzes-q-d-menu-delete'))
  fireEvent.click(await screen.findByTestId('quizzes-q-d-delete-confirm-submit'))
  expect(await screen.findByTestId('quizzes-q-d-delete-confirm-error')).toHaveTextContent('page est à jour')
})

test('a phone gets the artboard rows: grey pills, a whole-card link, no import, no empty chips', async () => {
  phone()
  backend()
  const { container } = open()
  await screen.findByTestId('quizzes-list')
  expect(screen.queryByTestId('quizzes-import-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-filter-scheduled')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quizzes-filter-open')).not.toBeInTheDocument()
  expect(screen.getByTestId('quizzes-filter-closed')).toBeInTheDocument()
  expect(screen.getByTestId('quizzes-new-floating')).toBeInTheDocument()
  expect(screen.getByTestId('quizzes-q-d-phone-line')).toHaveTextContent('11 questions · 18,5 pts · 90 min')
  expect(screen.getByTestId('quizzes-q-d-unpublished')).toHaveTextContent('Ouverture non définie')
  expect(screen.getByTestId('quizzes-q-c2-phone-line')).toHaveTextContent(/^19\/11 · \d\d:\d\d → \d\d:\d\d$/)
  expect(screen.getByTestId('quizzes-q-c2-submitted')).toHaveTextContent('36 / 38 rendus')
  expect(screen.getByTestId('quizzes-q-c2-average')).toHaveTextContent('moy. 11,4')
  expect(screen.getByTestId('quizzes-q-t-to-grade')).toHaveTextContent('6 à corriger')
  expect(screen.queryByTestId('quizzes-q-d-primary')).not.toBeInTheDocument()
  expect(screen.getByTestId('quizzes-q-d-open')).toHaveClass('max-md:after:absolute', 'max-md:after:inset-0')
  expect(screen.getByTestId('quizzes-q-d-menu')).toHaveClass('max-md:size-11')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('in Arabic the page is right to left and the counts take their plural forms', async () => {
  backend(LIST, { ...PROF, locale: 'ar', prefs_saved: true })
  open()
  expect(await screen.findByTestId('quizzes-summary')).toHaveTextContent('3 اختبارات · مسودة واحدة · 6 إجابات للتصحيح')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(screen.getByTestId('quizzes-filter-closed')).toHaveTextContent('مغلقة')
})
