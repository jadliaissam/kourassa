import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { AiKey } from '../app/ai-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Suggestion } from '../workspace/ai-suggest-api'
import type { AssignmentGradeInput, GradingRow } from '../workspace/assignments-api'
import type { QueueAnswer } from '../workspace/attempt-review-api'
import type { AttachedRubric } from '../workspace/rubrics-api'

// AI grading suggestions in the speed graders (M9-T05b): "Suggérer" starts a
// request, the row's suggestion settles live on ai.request_done, "Appliquer"
// fills the form without saving (the grader's usual save follows); a stale
// suggestion cannot be applied; refusals named; hidden when AI is off, for an
// impersonating admin and on an archived class.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const RUBRIC: AttachedRubric = {
  source_id: 'r1', source_rev: 1, title: 'Rapport', description: '', total_points: 20, attached_at: '2026-04-06T09:00:00.123456Z', source: 'same',
  criteria: [
    { id: 'c1', title: 'Fond', description: '', levels: [{ id: 'l1', title: 'Faible', description: '', points: 0 }, { id: 'l2', title: 'Bien', description: '', points: 4 }, { id: 'l3', title: 'Très bien', description: '', points: 8 }] },
    { id: 'c2', title: 'Forme', description: '', levels: [{ id: 'l4', title: 'Faible', description: '', points: 0 }, { id: 'l5', title: 'Bien', description: '', points: 6 }, { id: 'l6', title: 'Excellent', description: '', points: 12 }] },
  ],
}
const KEY: AiKey = { provider: 'anthropic', label: '', model: 'claude-sonnet-5-5', base_url: null, last4: 'abcd', updated_at: '2026-04-01T10:00:00Z', price_in_per_mtok: null, price_out_per_mtok: null }

const row = (id: string, name: string, over: Partial<GradingRow> = {}): GradingRow => ({
  member_id: id, name, submission: { id: `sub-${id}`, rev: 2, text_md: `Rendu de ${name}`, files: [], updated_at: '2026-04-05T10:00:00Z' }, extension_until: null,
  value: null, graded_at: null, override: null, comment: '', rubric_scores: null, feedback_at: null, ungraded: true, ...over,
})
const sug = (id: string, over: Partial<Suggestion> = {}): Suggestion => ({
  id, member_id: 'm1', attempt_id: null, question_id: null, provider: 'anthropic', status: 'done', error_code: null, provider_code: null, language: 'fr',
  created_at: '2026-04-06T10:00:00Z', finished_at: '2026-04-06T10:00:05Z', expires_at: '2026-04-13T10:00:00Z', submission_rev: 2, max_points: 20,
  // Printed with another precision than the queue's: still the same snapshot.
  rubric: { source_id: 'r1', attached_at: '2026-04-06T09:00:00.123Z' },
  points: 18, criteria: [{ criterion_id: 'c1', level_id: 'l3', comment: 'Analyse solide.' }, { criterion_id: 'c2', level_id: 'l5', comment: 'Quelques fautes.' }], dropped: 1, comment: 'Bon travail dans l’ensemble.',
  ...over,
})

const GRADE = '/workspace/org-a/classes/k/assignments/a1/grade'
const SUGGEST = (m: string) => `POST /app/classes/k/assignments/a1/grades/${m}/ai/suggest`
const LIST = 'GET /app/classes/k/assignments/a1/ai/suggestions'

interface Opts {
  rows?: GradingRow[]
  rubric?: AttachedRubric | null
  suggestions?: Suggestion[]
  keys?: AiKey[]
  aiOff?: boolean
  archived?: boolean
  account?: Account
  onSuggest?: () => Response | undefined
}

function backend(opts: Opts = {}) {
  const rows = opts.rows ?? [row('m1', 'Amal'), row('m2', 'Bilal')]
  const rubric = opts.rubric === undefined ? RUBRIC : opts.rubric
  const state = { suggestions: opts.suggestions ?? [] }
  const api = fakeApi({
    account: opts.account ?? PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: opts.archived ? '2026-04-06T08:00:00Z' : null } }),
      'GET /app/ai/keys': () => (opts.aiOff ? apiError(503, 'ai_unavailable') : opts.account?.impersonator_id ? apiError(404, 'not_found') : json(200, { keys: opts.keys ?? [KEY] })),
      'GET /app/classes/k/assignments/a1/grading': () =>
        json(200, { assignment: { id: 'a1', title: 'Rapport de TP', state: 'open', max_points: 20, closes_at: null }, rubric, students: rows, ungraded: rows.filter((r) => r.ungraded).length }),
      [LIST]: () => json(200, { suggestions: state.suggestions }),
      'POST /app/classes/k/assignments/a1/grades/*/ai/suggest': (_init, url) => {
        const hook = opts.onSuggest?.()
        if (hook) return hook
        const m = url.pathname.split('/').at(-3)!
        state.suggestions = [sug('r9', { member_id: m, status: 'queued', points: null, criteria: null, comment: null, dropped: 0, finished_at: null }), ...state.suggestions.filter((s) => s.member_id !== m)]
        return json(202, { id: 'r9', status: 'queued' })
      },
      'PUT /app/classes/k/assignments/a1/grades/*': (init, url) => {
        const id = url.pathname.split('/').pop()!
        const body = JSON.parse(String(init!.body)) as AssignmentGradeInput
        const r = rows.find((x) => x.member_id === id)!
        Object.assign(r, { value: 14, rubric_scores: body.rubric_scores ?? null, comment: body.comment.trim(), ungraded: false })
        return json(200, { student: { ...r }, ungraded: rows.filter((x) => x.ungraded).length })
      },
    },
  })
  const puts = () => api.fetchMock.mock.calls.filter((c) => String(c[1]?.method) === 'PUT' && String(c[0]).includes('/grades/'))
  return { ...api, state, puts }
}

const done = (app: ReturnType<typeof renderApp>, id: string) =>
  act(() => events.apply({ type: 'ai.request_done', topic: 'user:p1', seq: 1, ts: '', data: { id } }, app.app.queryClient))

test('suggest with a rubric: the start sent, running, settled live; Appliquer fills the levels and comments without saving; moving on saves', async () => {
  const api = backend()
  const app = renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai')).toBeInTheDocument()
  expect(screen.getByTestId('grader-ai-hint')).toHaveTextContent('Le nom de l’étudiant n’est pas envoyé')
  // The own key's provider comes first and is chosen.
  expect(screen.getByTestId('grader-ai-provider')).toHaveValue('anthropic')
  expect(screen.queryByTestId('grader-ai-org-hint')).toBeNull()
  fireEvent.click(screen.getByTestId('grader-ai-suggest'))
  await waitFor(() => expect(api.calls(SUGGEST('m1'))).toHaveLength(1))
  expect(JSON.parse(String(api.calls(SUGGEST('m1'))[0]![1]!.body))).toEqual({ provider: 'anthropic' })
  expect(await screen.findByTestId('grader-ai-state')).toHaveAttribute('data-state', 'running')
  expect(screen.getByTestId('grader-ai-suggest')).toBeDisabled()

  api.state.suggestions = [sug('r9')]
  done(app, 'r9')
  expect(await screen.findByTestId('grader-ai-suggestion')).toHaveAttribute('data-state', 'ok')
  expect(screen.getByTestId('grader-ai-points')).toHaveTextContent('Note proposée : 18 / 20')
  expect(screen.getByTestId('grader-ai-c0-level')).toHaveTextContent('Fond : Très bien (8 pts)')
  expect(screen.getByTestId('grader-ai-c1-comment')).toHaveTextContent('Quelques fautes.')
  expect(screen.getByTestId('grader-ai-dropped')).toHaveTextContent('1 proposition écartée')
  expect(screen.getByTestId('grader-ai-meta')).toHaveTextContent('Anthropic')
  expect(screen.queryByTestId('grader-ai-stale')).toBeNull()
  expectEveryElementHasTestId(app.container)
  expectNoDuplicateTestIds(app.container)

  fireEvent.click(screen.getByTestId('grader-ai-apply'))
  await waitFor(() => expect(screen.getByTestId('grader-c0-l2')).toHaveAttribute('aria-pressed', 'true'))
  expect(screen.getByTestId('grader-c1-l1')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('grader-c0-note')).toHaveValue('Analyse solide.')
  expect(screen.getByTestId('grader-comment')).toHaveValue('Bon travail dans l’ensemble.')
  expect(screen.getByTestId('grader-total')).toHaveTextContent('14')
  // Nothing saved by the AI: the form waits for the professor.
  expect(screen.getByTestId('grader-status')).toHaveTextContent('Modifications en attente')
  expect(api.puts()).toHaveLength(0)

  // The grader's usual save: moving on sends the grade with the queue's snapshot.
  fireEvent.click(screen.getByTestId('grader-next'))
  await waitFor(() => expect(api.puts()).toHaveLength(1))
  const body = JSON.parse(String(api.puts()[0]![1]!.body)) as AssignmentGradeInput
  expect(body.comment).toBe('Bon travail dans l’ensemble.')
  expect(body.rubric_scores).toEqual({
    source_id: 'r1',
    attached_at: '2026-04-06T09:00:00.123456Z',
    criteria: [
      { criterion_id: 'c1', level_id: 'l3', points: null, comment: 'Analyse solide.' },
      { criterion_id: 'c2', level_id: 'l5', points: null, comment: 'Quelques fautes.' },
    ],
  })
  // Bilal has no suggestion: the panel offers one.
  expect(await screen.findByTestId('grader-name')).toHaveTextContent('Bilal')
  expect(screen.queryByTestId('grader-ai-suggestion')).toBeNull()
  expect(screen.getByTestId('grader-ai-suggest')).toHaveTextContent('Suggérer')
})

test('a stale suggestion cannot be applied: another rubric snapshot, none, or other points', async () => {
  backend({ suggestions: [sug('r1', { rubric: { source_id: 'r1', attached_at: '2026-04-07T09:00:00Z' } }), sug('r2', { member_id: 'm2', rubric: null, criteria: [], points: 12 })] })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai-stale')).toHaveTextContent('La grille a changé')
  expect(screen.getByTestId('grader-ai-apply')).toBeDisabled()
  fireEvent.click(screen.getByTestId('grader-next'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(await screen.findByTestId('grader-ai-stale')).toHaveTextContent('La grille a changé')
  expect(screen.getByTestId('grader-ai-apply')).toBeDisabled()
})

test('without a rubric: the points applied as typed; a suggestion on an older revision is said; other points are stale', async () => {
  const api = backend({ rubric: null, suggestions: [sug('r1', { rubric: null, criteria: [], points: 14.5, submission_rev: 1, dropped: 0 }), sug('r2', { member_id: 'm2', rubric: null, criteria: [], max_points: 10 })] })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai-points')).toHaveTextContent('14,5 / 20')
  expect(screen.getByTestId('grader-ai-older')).toHaveTextContent('version 1')
  expect(screen.queryByTestId('grader-ai-dropped')).toBeNull()
  fireEvent.click(screen.getByTestId('grader-ai-apply'))
  await waitFor(() => expect(screen.getByTestId('grader-points')).toHaveValue('14,5'))
  expect(api.puts()).toHaveLength(0)
  fireEvent.click(screen.getByTestId('grader-next'))
  await waitFor(() => expect(api.puts()).toHaveLength(1))
  expect(JSON.parse(String(api.puts()[0]![1]!.body))).toEqual({ points: 14.5, comment: 'Bon travail dans l’ensemble.' })
  expect(await screen.findByTestId('grader-ai-stale')).toHaveTextContent('Le barème a changé')
})

test('a failed suggestion names why and the provider code; another can be asked', async () => {
  backend({ suggestions: [sug('r1', { status: 'failed', error_code: 'ai_key_rejected', provider_code: 'invalid_api_key', points: null, criteria: null, comment: null })] })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai-state')).toHaveAttribute('data-state', 'failed')
  expect(screen.getByTestId('grader-ai-failure')).toHaveTextContent('Échec')
  expect(screen.getByTestId('grader-ai-provider-code-value')).toHaveTextContent('invalid_api_key')
  expect(screen.getByTestId('grader-ai-suggest')).toHaveTextContent('Suggérer à nouveau')
  expect(screen.getByTestId('grader-ai-suggest')).toBeEnabled()
})

test('no text: files only or no submission, nothing to send', async () => {
  backend({ rows: [row('m1', 'Amal', { submission: { id: 's', rev: 1, text_md: '  ', files: [{ id: 'f', name: 'r.pdf', size: 1, mime: 'application/pdf', url: '/f' }], updated_at: '2026-04-05T10:00:00Z' } }), row('m2', 'Bilal', { submission: null, ungraded: false })] })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai-hint')).toHaveTextContent('les fichiers ne sont pas envoyés')
  expect(screen.getByTestId('grader-ai-suggest')).toBeDisabled()
})

test.each([
  ['ai_no_key', 409, 'Aucune clé utilisable'],
  ['ai_cap_reached', 429, 'La limite mensuelle'],
  ['no_text', 400, 'Aucun texte à analyser'],
  ['class_read_only', 409, 'lecture seule'],
])('a refused start (%s) is named in the panel', async (code, status, text) => {
  backend({ keys: [], onSuggest: () => apiError(status, code) })
  renderApp(GRADE)
  // No own key: the org's key may serve, said under the choice. The grader and
  // the keys load first: more than the default wait on a slow runner.
  expect(await screen.findByTestId('grader-ai-org-hint', {}, { timeout: 5000 })).toBeInTheDocument()
  expect(screen.getByTestId('grader-ai-provider')).toHaveValue('openai')
  fireEvent.click(screen.getByTestId('grader-ai-suggest'))
  expect(await screen.findByTestId('grader-ai-error')).toHaveTextContent(text)
  // The refusal belongs to that student.
  fireEvent.click(screen.getByTestId('grader-next'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(screen.queryByTestId('grader-ai-error')).toBeNull()
})

test('an overridden student: the suggestion shown, nothing to apply', async () => {
  backend({ rows: [row('m1', 'Amal', { override: { value: 12, excused: false }, ungraded: false })], suggestions: [sug('r1')] })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai-suggestion')).toBeInTheDocument()
  expect(screen.queryByTestId('grader-ai-apply')).toBeNull()
})

test.each([
  ['AI off', { aiOff: true }],
  ['an impersonating admin', { account: { ...PROF, impersonator_id: 'admin-1' } }],
  ['an archived class', { archived: true }],
])('hidden for %s, with no suggestions read', async (_name, opts: Opts) => {
  const api = backend(opts)
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-name')).toHaveTextContent('Amal')
  await waitFor(() => expect(screen.getByTestId('grader-grade')).toBeInTheDocument())
  expect(screen.queryByTestId('grader-ai')).toBeNull()
  expect(api.calls(LIST)).toHaveLength(0)
})

// A quiz's essay question: the answers' rows are attempts.
const QGRADE = '/workspace/org-a/classes/k/quizzes/z1/questions/q1/grade'
const ans = (id: string, name: string, over: Partial<QueueAnswer> = {}): QueueAnswer => ({
  attempt_id: id, member_id: `m-${id}`, name, attempt_no: 1, latest: true, state: 'grading', submitted_at: '2026-04-05T10:00:00Z', points: 5, answer: `Réponse de ${name}`, grade: null, ...over,
})

test('a quiz answer: suggested on the attempt, its points applied, no save before the professor', async () => {
  const answers = [ans('t1', 'Amal'), ans('t2', 'Bilal', { answer: '' })]
  let suggestions: Suggestion[] = []
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/ai/keys': () => json(200, { keys: [KEY] }),
      'GET /app/classes/k/quizzes/z1/questions/q1/grading': () =>
        json(200, { question: { id: 'q1', kind: 'essay', prompt_md: 'Comparez.', data: { max_words: 50 }, key: { guidance: '' } }, rubric: null, answers, ungraded: 2 }),
      'GET /app/classes/k/quizzes/z1/questions/q1/ai/suggestions': () => json(200, { suggestions }),
      'POST /app/classes/k/quizzes/z1/attempts/t1/grades/q1/ai/suggest': () => {
        suggestions = [sug('r5', { member_id: 'm-t1', attempt_id: 't1', question_id: 'q1', status: 'running', rubric: null, criteria: null, points: null, comment: null, submission_rev: null, max_points: 5 })]
        return json(202, { id: 'r5', status: 'running' })
      },
    },
  })
  const app = renderApp(QGRADE)
  fireEvent.click(await screen.findByTestId('grader-ai-suggest'))
  expect(await screen.findByTestId('grader-ai-state')).toHaveAttribute('data-state', 'running')
  suggestions = [{ ...suggestions[0]!, status: 'done', points: 4.25, comment: 'Comparaison correcte.', dropped: 0 }]
  done(app, 'r5')
  expect(await screen.findByTestId('grader-ai-points')).toHaveTextContent('4,25 / 5')
  fireEvent.click(screen.getByTestId('grader-ai-apply'))
  await waitFor(() => expect(screen.getByTestId('grader-points')).toHaveValue('4,25'))
  expect(screen.getByTestId('grader-comment')).toHaveValue('Comparaison correcte.')
  expect(api.fetchMock.mock.calls.filter((c) => String(c[1]?.method) === 'PUT' && String(c[0]).includes('/grades/'))).toHaveLength(0)
  // An empty answer: nothing to send.
  fireEvent.click(screen.getByTestId('grader-student-t2'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(screen.getByTestId('grader-ai-suggest')).toBeDisabled()
})

test('a partial suggestion keeps the professor’s other levels and notes; an empty AI comment keeps theirs', async () => {
  const stored = {
    source_id: 'r1',
    attached_at: '2026-04-06T09:00:00.123456Z',
    criteria: [
      { criterion_id: 'c1', level_id: 'l1', points: null, comment: 'À revoir.' },
      { criterion_id: 'c2', level_id: 'l6', points: null, comment: 'Très soigné.' },
    ],
  }
  const api = backend({
    rows: [row('m1', 'Amal', { value: 12, rubric_scores: stored, comment: 'Mon commentaire.', ungraded: false })],
    suggestions: [sug('r1', { points: null, criteria: [{ criterion_id: 'c1', level_id: 'l3', comment: 'Analyse solide.' }], comment: '' })],
  })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai-points')).toHaveTextContent('grille incomplète')
  fireEvent.click(screen.getByTestId('grader-ai-apply'))
  await waitFor(() => expect(screen.getByTestId('grader-c0-l2')).toHaveAttribute('aria-pressed', 'true'))
  // C2 was not suggested: the professor's level and note stay.
  expect(screen.getByTestId('grader-c1-l2')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('grader-c1-note')).toHaveValue('Très soigné.')
  expect(screen.getByTestId('grader-c0-note')).toHaveValue('Analyse solide.')
  expect(screen.getByTestId('grader-comment')).toHaveValue('Mon commentaire.')
  expect(api.puts()).toHaveLength(0)
})

test('a run-time failure reads as one sentence', async () => {
  backend({ suggestions: [sug('r1', { status: 'failed', error_code: 'ai_no_text', points: null, criteria: null, comment: null })] })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-ai-failure')).toHaveTextContent('Échec : le travail n’a plus de texte à analyser.')
})
