import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, inZone, json, wallToInstant } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Quiz, QuizSettings } from '../workspace/quizzes-api'

// The quiz builder (M3-T05): a quiz created from the Quizzes tab, its
// questions picked from the course's bank, its settings and states, and
// extensions.

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const BANK = [
  { id: 'qa', kind: 'single', excerpt: 'Complexité du **tri fusion** ?', points: 2, tags: ['Tris'], updated_at: '' },
  { id: 'qb', kind: 'true_false', excerpt: 'Un tas est complet.', points: 1, tags: ['Structures'], updated_at: '' },
  { id: 'qc', kind: 'numeric', excerpt: 'log2(1024) ?', points: 1, tags: ['Tris'], updated_at: '' },
  { id: 'qd', kind: 'essay', excerpt: 'Discutez la stabilité.', points: 4, tags: ['Essais'], updated_at: '' },
]

function backend(zone = '') {
  let quiz: Quiz | null = null
  const summary = (q: Quiz) => ({ id: q.id, title: q.title, state: q.state, category_id: q.category_id, opens_at: q.opens_at, closes_at: q.closes_at,
    time_limit_minutes: q.time_limit_minutes, max_attempts: q.max_attempts, questions: q.items.length, max_points: q.max_points, updated_at: '' })
  // Casablanca, outside Ramadan: UTC+1.
  // With a zone (M7-T09): the server's reading of the wall clock in it.
  const utc = (local: string) => (!local ? null : zone ? wallToInstant(local, zone) : new Date(`${local}:00+01:00`).toISOString().replace('.000Z', 'Z'))
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [{ id: 'g1', name: 'Quiz', weight: 30, share: 1, position: 0, updated_at: '' }] }),
      'GET /app/classes/k/members': () =>
        json(200, { members: [{ id: 'm1', account_id: 'a1', display_name: 'Amal Idrissi', email: '', status: 'active', joined_at: '', groups: [] }], next: '' }),
      'GET /app/courses/c1/questions': (_init, url) => {
        const tag = url.searchParams.get('tag')
        return json(200, { questions: BANK.filter((q) => !tag || q.tags.includes(tag)), tags: ['Structures', 'Tris'] })
      },
      'GET /app/classes/k/quizzes': () => json(200, { quizzes: quiz ? [summary(quiz)] : [] }),
      'POST /app/classes/k/quizzes': (init) => {
        const { title } = JSON.parse(String(init!.body)) as { title: string }
        quiz = { id: 'z1', title, state: 'draft', category_id: null, opens_at: null, closes_at: null, time_limit_minutes: null, max_attempts: 1, questions: 0,
          max_points: 0, updated_at: '', scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0, published_at: null, review_mode: 'score', show_rubric: false, items: [], pools: [], extensions: [] }
        return json(201, { quiz })
      },
      'GET /app/classes/k/quizzes/z1': () => (quiz ? json(200, { quiz }) : apiError(404, 'not_found')),
      'PUT /app/classes/k/quizzes/z1': (init) => {
        const s = JSON.parse(String(init!.body)) as QuizSettings
        quiz = { ...quiz!, title: s.title, category_id: s.category_id, opens_at: utc(s.opens_at), closes_at: utc(s.closes_at), time_limit_minutes: s.time_limit_minutes,
          max_attempts: s.max_attempts, scoring_policy: s.scoring_policy, navigation: s.navigation, shuffle_questions: s.shuffle_questions, shuffle_choices: s.shuffle_choices, score_rounding: s.score_rounding }
        return json(200, { quiz })
      },
      'PUT /app/classes/k/quizzes/z1/items': (init) => {
        const { items } = JSON.parse(String(init!.body)) as { items: { question_id: string; points: number }[] }
        const all = items.map((i) => ({ question_id: i.question_id, points: i.points, kind: BANK.find((b) => b.id === i.question_id)!.kind, excerpt: BANK.find((b) => b.id === i.question_id)!.excerpt, tags: [], has_rubric: false, position: 0 }))
        quiz = { ...quiz!, items: all as Quiz['items'], max_points: items.reduce((s, i) => s + i.points, 0) }
        return json(200, { quiz })
      },
      'POST /app/classes/k/quizzes/z1/publish': () => {
        if (quiz!.items.length === 0) return apiError(409, 'no_questions')
        quiz = { ...quiz!, state: 'scheduled', published_at: '2026-04-01T10:00:00Z' }
        return json(200, { quiz })
      },
      'POST /app/classes/k/quizzes/z1/unpublish': () => {
        quiz = { ...quiz!, state: 'draft', published_at: null }
        return json(200, { quiz })
      },
      'PUT /app/classes/k/quizzes/z1/extensions/*': (init, url) => {
        const { minutes } = JSON.parse(String(init!.body)) as { minutes: number }
        const id = url.pathname.split('/').pop()!
        const rest = quiz!.extensions.filter((e) => e.member_id !== id)
        quiz = { ...quiz!, extensions: minutes ? [...rest, { member_id: id, name: 'Amal Idrissi', minutes }] : rest }
        return json(200, { quiz })
      },
      'DELETE /app/classes/k/quizzes/z1': () => {
        quiz = null
        return new Response(null, { status: 204 })
      },
    },
  })
}

const body = (call: Parameters<typeof fetch> | undefined) => JSON.parse(String(call![1]!.body)) as Record<string, unknown>

test('a quiz is created from the tab, gets questions from the bank, cannot be published empty, then is published', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=quizzes')
  expect(await screen.findByTestId('quizzes-empty')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('quizzes-new-open'))
  fireEvent.change(await screen.findByTestId('quizzes-new-title'), { target: { value: 'Quiz 1 : tris' } })
  fireEvent.click(screen.getByTestId('quizzes-new-submit'))

  // The builder: a draft, no questions; publishing it says why not.
  expect(await screen.findByTestId('quiz-state')).toHaveTextContent('Brouillon')
  expect(screen.getByTestId('quiz-questions-empty')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quiz-publish'))
  expect(await screen.findByTestId('quiz-publish-checklist-questions')).toHaveTextContent('Aucune question')
  fireEvent.click(screen.getByTestId('quiz-publish-confirm'))
  expect(await screen.findByTestId('quiz-action-error')).toHaveTextContent('au moins une question')
  await waitFor(() => expect(screen.queryByTestId('quiz-publish-confirm')).not.toBeInTheDocument())

  // The bank: filtered by tag, a question added with its default points, then another.
  expect(await screen.findByTestId('quiz-bank-q-qa-text')).toHaveTextContent('Complexité du tri fusion ?')
  // An essay joins quizzes like any question (M5-T01b).
  expect(screen.getByTestId('quiz-bank-q-qd-add')).toBeEnabled()
  fireEvent.click(screen.getByTestId('quiz-bank-tag-1'))
  await waitFor(() => expect(screen.queryByTestId('quiz-bank-q-qb')).not.toBeInTheDocument())
  fireEvent.click(screen.getByTestId('quiz-bank-q-qa-add'))
  // Unsaved questions: publishing waits for them.
  expect(screen.getByTestId('quiz-publish')).toBeDisabled()
  expect(screen.getByTestId('quiz-save-first')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quiz-bank-q-qc-add'))
  // An added question leaves the picker.
  expect(screen.queryByTestId('quiz-bank-q-qa')).not.toBeInTheDocument()
  expect(screen.getByTestId('quiz-item-0-points')).toHaveValue('2')
  expect(screen.getByTestId('quiz-total')).toHaveTextContent('3 pts')
  // Points with a decimal comma; the order changed.
  fireEvent.change(screen.getByTestId('quiz-item-1-points'), { target: { value: '0' } })
  expect(screen.getByTestId('quiz-questions-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('quiz-item-1-points'), { target: { value: '1,5' } })
  fireEvent.click(screen.getByTestId('quiz-item-1-up'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('quiz-questions-save'))
  expect(await screen.findByText('Questions enregistrées.')).toBeInTheDocument()
  expect(body(calls('PUT /app/classes/k/quizzes/z1/items')[0])).toEqual({
    items: [
      { question_id: 'qc', points: 1.5 },
      { question_id: 'qa', points: 2 },
    ],
  })

  // An essay of the stored quiz links to its answers' speed grader (M5-T04c); not before it is saved, never another kind.
  fireEvent.click(screen.getByTestId('quiz-bank-tag-all'))
  fireEvent.click(await screen.findByTestId('quiz-bank-q-qd-add'))
  expect(screen.getByTestId('quiz-item-2-kind')).toHaveTextContent('Rédaction')
  expect(screen.queryByTestId('quiz-item-2-grade')).toBeNull()
  fireEvent.click(screen.getByTestId('quiz-questions-save'))
  expect(await screen.findByTestId('quiz-item-2-grade')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1/questions/qd/grade')
  expect(screen.getByTestId('quiz-item-2-grade')).toHaveAccessibleName('Noter les réponses à la question 3')
  expect(screen.queryByTestId('quiz-item-0-grade')).toBeNull()
  expectEveryElementHasTestId(container)
  fireEvent.click(screen.getByTestId('quiz-item-2-remove'))
  fireEvent.click(screen.getByTestId('quiz-questions-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k/quizzes/z1/items')).toHaveLength(3))
  await waitFor(() => expect(screen.getByTestId('quiz-questions-save')).toBeDisabled())
  fireEvent.click(screen.getByTestId('quiz-bank-tag-1'))

  // Settings, from the summary's "Modifier": the window in the org's wall clock, a time limit, attempts, a category.
  expect(screen.getByTestId('quiz-summary-opens-value')).toHaveTextContent('à définir')
  expect(screen.getByTestId('quiz-checklist-window')).toHaveTextContent('Ouverture et fermeture non définies')
  fireEvent.click(screen.getByTestId('quiz-settings-edit'))
  fireEvent.change(await screen.findByTestId('quiz-opens'), { target: { value: '2026-04-06T10:00' } })
  fireEvent.change(screen.getByTestId('quiz-closes'), { target: { value: '2026-04-06T09:00' } })
  expect(screen.getByTestId('quiz-closes-error')).toHaveTextContent('après l’ouverture')
  expect(screen.getByTestId('quiz-settings-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('quiz-closes'), { target: { value: '2026-04-06T12:00' } })
  fireEvent.change(screen.getByTestId('quiz-limit'), { target: { value: '20' } })
  expect(screen.getByTestId('quiz-policy')).toBeDisabled()
  fireEvent.change(screen.getByTestId('quiz-attempts'), { target: { value: '2' } })
  expect(screen.getByTestId('quiz-policy')).toBeEnabled()
  fireEvent.change(screen.getByTestId('quiz-navigation'), { target: { value: 'sequential' } })
  fireEvent.change(screen.getByTestId('quiz-category'), { target: { value: 'g1' } })
  // The score: two decimals unless the professor picks another rounding.
  expect(screen.getByTestId('quiz-rounding')).toHaveValue('0')
  fireEvent.change(screen.getByTestId('quiz-rounding'), { target: { value: '0.5' } })
  fireEvent.click(screen.getByTestId('quiz-settings-save'))
  expect(await screen.findByText('Réglages enregistrés.')).toBeInTheDocument()
  expect(body(calls('PUT /app/classes/k/quizzes/z1')[0])).toEqual({
    title: 'Quiz 1 : tris', category_id: 'g1', opens_at: '2026-04-06T10:00', closes_at: '2026-04-06T12:00', time_limit_minutes: 20, max_attempts: 2,
    scoring_policy: 'best', navigation: 'sequential', shuffle_questions: true, shuffle_choices: true, score_rounding: 0.5,
  })
  // Saved: the dialog closes, the summary and the checklist follow, and the form shows the stored window in the org's zone.
  await waitFor(() => expect(screen.queryByTestId('quiz-settings')).not.toBeInTheDocument())
  expect(screen.getByTestId('quiz-summary-attempts-value')).toHaveTextContent('2 · note retenue : la meilleure')
  expect(screen.getByTestId('quiz-summary-navigation-value')).toHaveTextContent('Séquentielle, sans retour')
  expect(screen.getByTestId('quiz-checklist-window')).toHaveTextContent('Ouverture et fermeture définies')
  expect(screen.getByTestId('quiz-checklist-category')).toHaveTextContent('Catégorie de notes : Quiz')
  fireEvent.click(screen.getByTestId('quiz-settings-edit'))
  expect(await screen.findByTestId('quiz-opens')).toHaveValue('2026-04-06T10:00')
  expect(screen.getByTestId('quiz-settings-save')).toBeDisabled()
  fireEvent.click(screen.getByTestId('quiz-settings-reset'))
  await waitFor(() => expect(screen.queryByTestId('quiz-settings')).not.toBeInTheDocument())

  fireEvent.click(screen.getByTestId('quiz-publish'))
  fireEvent.click(await screen.findByTestId('quiz-publish-confirm'))
  expect(await screen.findByTestId('quiz-unpublish')).toBeInTheDocument()
  expect(screen.getByTestId('quiz-state')).toHaveTextContent('Programmé')
  fireEvent.click(screen.getByTestId('quiz-unpublish'))
  expect(await screen.findByTestId('quiz-publish')).toBeInTheDocument()
})

test('extensions: one student gets extra minutes, then loses them; a quiz is deleted', async () => {
  const { calls } = backend()
  renderApp('/workspace/org-a/classes/k?tab=quizzes')
  fireEvent.click(await screen.findByTestId('quizzes-new-open'))
  fireEvent.change(await screen.findByTestId('quizzes-new-title'), { target: { value: 'Q' } })
  fireEvent.click(screen.getByTestId('quizzes-new-submit'))
  const member = await screen.findByTestId('quiz-extension-member')
  await waitFor(() => expect(within(member).getByText('Amal Idrissi')).toBeInTheDocument())
  fireEvent.change(member, { target: { value: 'm1' } })
  fireEvent.change(screen.getByTestId('quiz-extension-minutes'), { target: { value: '500' } })
  expect(screen.getByTestId('quiz-extension-submit')).toBeDisabled()
  fireEvent.change(screen.getByTestId('quiz-extension-minutes'), { target: { value: '15' } })
  fireEvent.click(screen.getByTestId('quiz-extension-submit'))
  expect(await screen.findByTestId('quiz-extension-m1-minutes')).toHaveTextContent('+15 min')
  // A student with an extension is not offered again.
  expect(within(screen.getByTestId('quiz-extension-member')).queryByText('Amal Idrissi')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('quiz-extension-m1-remove'))
  await waitFor(() => expect(screen.queryByTestId('quiz-extension-m1')).not.toBeInTheDocument())
  expect(body(calls('PUT /app/classes/k/quizzes/z1/extensions/m1')[1])).toEqual({ minutes: 0 })

  fireEvent.click(screen.getByTestId('quiz-more'))
  fireEvent.click(await screen.findByTestId('quiz-delete'))
  fireEvent.click(await screen.findByTestId('quiz-delete-confirm-submit'))
  expect(await screen.findByTestId('quizzes-empty')).toBeInTheDocument()
})

test('what students see after the publication (M5-T06): changed in a closed quiz, with "Montrer la grille" for a rubric', async () => {
  let quiz: Quiz = {
    id: 'z1', title: 'Quiz 1', state: 'closed', category_id: null, opens_at: '2026-04-06T09:00:00Z', closes_at: '2026-04-06T11:00:00Z', time_limit_minutes: null,
    max_attempts: 1, questions: 2, max_points: 6, updated_at: '', scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true,
    score_rounding: 0, published_at: '2026-04-05T10:00:00Z', review_mode: 'score', show_rubric: false, pools: [], extensions: [],
    items: [
      { question_id: 'qa', kind: 'single', excerpt: 'Complexité ?', tags: [], points: 2, position: 0, has_rubric: false },
      { question_id: 'qd', kind: 'essay', excerpt: 'Discutez.', tags: [], points: 4, position: 1, has_rubric: false },
    ],
  }
  let refuse = false
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [] }),
      'GET /app/classes/k/quizzes/z1': () => json(200, { quiz }),
      'GET /app/classes/k/quizzes/z1/progress': () => json(200, { students: [], server_time: '2026-04-06T12:00:00Z' }),
      'GET /app/courses/c1/questions': () => json(200, { questions: [], tags: [] }),
      'PUT /app/classes/k/quizzes/z1/review': (init) => {
        if (refuse) return apiError(409, 'class_read_only')
        const b = JSON.parse(String(init!.body)) as Partial<Quiz>
        quiz = { ...quiz, ...b }
        return json(200, { quiz })
      },
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
  // An open or a closed quiz is its results screen (UX8-T04): the correction is in its "Réglages" tab.
  fireEvent.click(await screen.findByTestId('qres-tabs-tab-settings'))
  const mode = await screen.findByTestId('quiz-review-settings-mode')
  expect(screen.getByTestId('quiz-review-settings-hint')).toHaveTextContent('Visible une fois le quiz fermé pour tous et les notes publiées.')
  expect(screen.getByTestId('quiz-review-settings-mode-score')).toBeChecked()
  expect(screen.getByTestId('quiz-review-settings-mode-score')).toBeEnabled()
  expect(['score', 'answers', 'key'].map((m) => screen.getByTestId('quiz-review-settings-mode-' + m + '-title').textContent)).toEqual(['Note seulement', 'Note et réponses de l’étudiant', 'Correction complète'])
  expect(within(mode).getAllByRole('radio')).toHaveLength(3)
  // No rubric on its essay: no "Montrer la grille".
  expect(screen.queryByTestId('quiz-review-settings-rubric')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('quiz-review-settings-mode-key'))
  await waitFor(() => expect(calls('PUT /app/classes/k/quizzes/z1/review')).toHaveLength(1))
  expect(body(calls('PUT /app/classes/k/quizzes/z1/review')[0])).toEqual({ review_mode: 'key' })
  await waitFor(() => expect(screen.getByTestId('quiz-review-settings-mode-key')).toBeChecked())
  // Its essay gets a rubric: the checkbox appears and saves on its own.
  quiz = { ...quiz, items: quiz.items.map((i) => (i.kind === 'essay' ? { ...i, has_rubric: true } : i)) }
  fireEvent.click(screen.getByTestId('quiz-review-settings-mode-answers'))
  const box = await screen.findByTestId('quiz-review-settings-rubric')
  expect(box).not.toBeChecked()
  fireEvent.click(box)
  await waitFor(() => expect(calls('PUT /app/classes/k/quizzes/z1/review')).toHaveLength(3))
  expect(body(calls('PUT /app/classes/k/quizzes/z1/review')[2])).toEqual({ show_rubric: true })
  await waitFor(() => expect(screen.getByTestId('quiz-review-settings-rubric')).toBeChecked())
  // A refusal is said.
  refuse = true
  fireEvent.click(screen.getByTestId('quiz-review-settings-mode-score'))
  expect(await screen.findByTestId('quiz-review-settings-error')).toHaveTextContent('lecture seule')
})

// M7-T09: an org far from UTC. 09:00 in Honolulu (UTC−10) is 19:00 UTC: the
// default zone (Casablanca) would show and send 19:00.
test('a quiz window in a Pacific/Honolulu org: 09:00 stored as 09:00 Honolulu, shown again, sent back unchanged', async () => {
  const api = inZone(backend('Pacific/Honolulu'), 'Pacific/Honolulu')
  renderApp('/workspace/org-a/classes/k?tab=quizzes')
  fireEvent.click(await screen.findByTestId('quizzes-new-open'))
  fireEvent.change(await screen.findByTestId('quizzes-new-title'), { target: { value: 'Quiz HNL' } })
  fireEvent.click(screen.getByTestId('quizzes-new-submit'))
  fireEvent.click(await screen.findByTestId('quiz-settings-edit'))
  expect(await screen.findByTestId('quiz-opens-label')).toHaveTextContent('Ouverture (Pacific/Honolulu)')
  expect(screen.getByTestId('quiz-closes-label')).toHaveTextContent('Fermeture (Pacific/Honolulu)')
  fireEvent.change(screen.getByTestId('quiz-opens'), { target: { value: '2026-12-01T09:00' } })
  fireEvent.change(screen.getByTestId('quiz-closes'), { target: { value: '2026-12-01T11:00' } })
  fireEvent.click(screen.getByTestId('quiz-settings-save'))
  await waitFor(() => expect(api.calls('PUT /app/classes/k/quizzes/z1')).toHaveLength(1))
  expect(body(api.calls('PUT /app/classes/k/quizzes/z1')[0])).toMatchObject({ opens_at: '2026-12-01T09:00', closes_at: '2026-12-01T11:00' })
  // Stored as 19:00 UTC: the dialog closes; the form reads 09:00 again, nothing left to save.
  await waitFor(() => expect(screen.queryByTestId('quiz-settings')).not.toBeInTheDocument())
  fireEvent.click(screen.getByTestId('quiz-settings-edit'))
  await waitFor(() => expect(screen.getByTestId('quiz-settings-save')).toBeDisabled())
  expect(screen.getByTestId('quiz-opens')).toHaveValue('2026-12-01T09:00')
  expect(screen.getByTestId('quiz-closes')).toHaveValue('2026-12-01T11:00')
  // Another setting changed: the window goes back as the same wall clock.
  fireEvent.change(screen.getByTestId('quiz-limit'), { target: { value: '30' } })
  fireEvent.click(screen.getByTestId('quiz-settings-save'))
  await waitFor(() => expect(api.calls('PUT /app/classes/k/quizzes/z1')).toHaveLength(2))
  expect(body(api.calls('PUT /app/classes/k/quizzes/z1')[1])).toMatchObject({ opens_at: '2026-12-01T09:00', closes_at: '2026-12-01T11:00', time_limit_minutes: 30 })
})
