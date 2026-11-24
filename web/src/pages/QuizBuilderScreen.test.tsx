import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { Quiz, QuizItem } from '../workspace/quizzes-api'

// The redesigned quiz builder (UX8-T03): header and state line, rows with kind
// tiles and inline points, the "Avant de publier" checklist, the settings
// summary, the correction cards, the bank's chips and "Tirer N au hasard", the
// student preview, the read-only and error states, and the phone's tabs.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'GI2', course_id: 'c1', semester_id: 's1', course_title: 'Bases de données', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const BANK = [
  { id: 'qa', kind: 'single', excerpt: 'Quel niveau d’isolation ?', points: 1, tags: ['Transactions'], updated_at: '' },
  { id: 'qb', kind: 'true_false', excerpt: 'Un index B-tree sert un LIKE.', points: 1, tags: ['Index'], updated_at: '' },
  { id: 'qd', kind: 'essay', excerpt: 'Proposez une architecture de sauvegarde.', points: 6, tags: ['Sauvegarde'], updated_at: '' },
  ...[1, 2, 3, 4, 5].map((n) => ({ id: `qs${n}`, kind: 'numeric', excerpt: `Segment ${n} ?`, points: 1, tags: ['Sauvegarde'], updated_at: '' })),
]
const COUNTS = {
  total: 8, active: 8, retired: 0, kinds: {}, untagged: 0, never_used: 0,
  tags: [{ tag: 'Index', count: 1 }, { tag: 'Sauvegarde', count: 6 }, { tag: 'Transactions', count: 1 }],
}
const item = (id: string, points: number, position: number): QuizItem => {
  const b = BANK.find((x) => x.id === id)!
  return { question_id: id, kind: b.kind as QuizItem['kind'], excerpt: b.excerpt, tags: [...b.tags], points, position, has_rubric: false }
}
const QUIZ: Quiz = {
  id: 'z1', title: 'Examen blanc', state: 'draft', category_id: null, opens_at: null, closes_at: null, time_limit_minutes: 90, max_attempts: 1, questions: 3,
  max_points: 8, updated_at: '', scoring_policy: 'best', navigation: 'sequential', shuffle_questions: true, shuffle_choices: true, score_rounding: 0,
  published_at: null, review_mode: 'score', show_rubric: false, items: [item('qa', 1, 0), item('qb', 1, 1), item('qd', 6, 2)], pools: [],
  extensions: [{ member_id: 'm1', name: 'Yassine Amrani', minutes: 30 }],
}

function backend(over: { quiz?: Partial<Quiz>; archived?: boolean; quizError?: 404 | 500 } = {}) {
  let quiz: Quiz = { ...QUIZ, ...over.quiz }
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: over.archived ? '2026-01-01T00:00:00Z' : null } }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [{ id: 'g1', name: 'Examen', weight: 30, share: 1, position: 0, updated_at: '' }] }),
      'GET /app/classes/k/members': () => json(200, { members: [{ id: 'm1', account_id: 'a1', display_name: 'Yassine Amrani', email: '', status: 'active', joined_at: '', groups: [] }], next: '' }),
      'GET /app/courses/c1/questions': (_init, url) => {
        const tag = url.searchParams.get('tag')
        const kind = url.searchParams.get('kind')
        return json(200, { questions: BANK.filter((q) => (!tag || q.tags.includes(tag)) && (!kind || q.kind === kind)), tags: ['Index', 'Sauvegarde', 'Transactions'], counts: COUNTS })
      },
      'GET /app/courses/c1/questions/*': (_init, url) => {
        const q = BANK.find((b) => b.id === url.pathname.split('/').pop())!
        return json(200, {
          question: { ...q, prompt_md: q.excerpt, choices: [{ id: 'c1', text: 'Read committed', correct: true }, { id: 'c2', text: 'Serializable', correct: false }], partial_credit: false, pairs: [], items: [],
            value: null, number: null, tolerance: 0, accepted: [], distractors: [], max_words: 0, language: '', guidance: '', created_at: '', retired_at: null },
        })
      },
      'GET /app/classes/k/quizzes/z1': () => (over.quizError === 404 ? apiError(404, 'not_found') : over.quizError === 500 ? apiError(500, 'internal') : json(200, { quiz })),
      'GET /app/classes/k/quizzes/z1/progress': () => json(200, { students: [], server_time: '2026-04-06T12:00:00Z' }),
      'PUT /app/classes/k/quizzes/z1': (init) => {
        const s = JSON.parse(String(init!.body)) as { title: string }
        quiz = { ...quiz, title: s.title }
        return json(200, { quiz })
      },
    },
  })
}

describe('desktop', () => {
  stubDesktopViewport()

  test('the header, the rows, the checklist, the summary, the correction and the extra time follow the artboard', async () => {
    backend()
    const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-title')).toHaveValue('Examen blanc')
    expect(screen.getByTestId('quiz-back')).toHaveTextContent('Quiz de la classe · Bases de données — GI2')
    expect(screen.getByTestId('quiz-state')).toHaveTextContent('Brouillon')
    expect(screen.getByTestId('quiz-header-meta-0')).toHaveTextContent('3 questions · 8 pts')
    expect(screen.getByTestId('quiz-header-meta-1')).toHaveTextContent('90 min · 1 tentative')
    expect(screen.getByTestId('quiz-header-meta-2')).toHaveTextContent('Enregistré')
    // Rows: inline points, preview, removal; the essay is marked as graded by hand.
    expect(screen.getByTestId('quiz-questions-count')).toHaveTextContent('3 · 8 pts')
    expect(screen.getByTestId('quiz-item-2-points')).toHaveValue('6')
    expect(screen.getByTestId('quiz-item-2-manual')).toHaveTextContent('Correction manuelle')
    expect(screen.queryByTestId('quiz-item-0-manual')).not.toBeInTheDocument()
    expect(screen.getByTestId('quiz-points-manual')).toHaveTextContent('6 pts en rédaction')
    expect(screen.getByTestId('quiz-item-0-preview')).toHaveAccessibleName('Aperçu de la question 1')
    expect(screen.getByTestId('quiz-item-0-remove')).toHaveAccessibleName('Retirer la question 1')
    // Avant de publier.
    expect(screen.getByTestId('quiz-checklist-questions')).toHaveTextContent('3 questions')
    await waitFor(() => expect(screen.getByTestId('quiz-checklist-category')).toHaveTextContent('Catégorie de notes : aucune — la note ne comptera pas'))
    expect(screen.getByTestId('quiz-checklist-window')).toHaveTextContent('Ouverture et fermeture non définies')
    expect(screen.getByTestId('quiz-checklist-manual')).toHaveTextContent('1 question corrigée à la main (6 pts)')
    // Settings summary.
    expect(screen.getByTestId('quiz-summary-opens-value')).toHaveTextContent('à définir')
    expect(screen.getByTestId('quiz-summary-duration-value')).toHaveTextContent('90 min')
    expect(screen.getByTestId('quiz-summary-attempts-value')).toHaveTextContent('1 · note retenue : la seule')
    expect(screen.getByTestId('quiz-summary-navigation-value')).toHaveTextContent('Séquentielle, sans retour')
    expect(screen.getByTestId('quiz-summary-shuffle-value')).toHaveTextContent('Questions et choix')
    expect(screen.getByTestId('quiz-summary-rounding-value')).toHaveTextContent('Deux décimales')
    // The checklist's "Définir" opens the settings.
    fireEvent.click(screen.getByTestId('quiz-checklist-window-action'))
    expect(await screen.findByTestId('quiz-settings')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('quiz-settings-reset'))
    await waitFor(() => expect(screen.queryByTestId('quiz-settings')).not.toBeInTheDocument())
    // Correction and extra time.
    expect(screen.getByTestId('quiz-review-settings-mode-score')).toBeChecked()
    expect(screen.getByTestId('quiz-extension-m1-minutes')).toHaveTextContent('+30 min')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })

  test('the title is edited in place and saved with the stored settings when it loses the focus', async () => {
    const { calls } = backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    const title = await screen.findByTestId('quiz-title')
    await waitFor(() => expect(title).toBeEnabled())
    fireEvent.change(title, { target: { value: 'Examen final' } })
    fireEvent.blur(title)
    await waitFor(() => expect(calls('PUT /app/classes/k/quizzes/z1')).toHaveLength(1))
    expect(JSON.parse(String(calls('PUT /app/classes/k/quizzes/z1')[0]![1]!.body))).toMatchObject({ title: 'Examen final', time_limit_minutes: 90, navigation: 'sequential', max_attempts: 1 })
    expect(await screen.findByText('Titre enregistré.')).toBeInTheDocument()
    // An emptied title is not sent: the stored one comes back.
    fireEvent.change(screen.getByTestId('quiz-title'), { target: { value: '  ' } })
    fireEvent.blur(screen.getByTestId('quiz-title'))
    expect(screen.getByTestId('quiz-title')).toHaveValue('Examen final')
    expect(calls('PUT /app/classes/k/quizzes/z1')).toHaveLength(1)
  })

  test('"Tirer N au hasard" adds a draw of the chosen tag; the type filter and the search narrow the bank', async () => {
    backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-bank')).toBeInTheDocument()
    expect(await screen.findByTestId('quiz-bank-count')).toHaveTextContent('8 questions')
    expect(screen.getByTestId('quiz-bank-tag-all-count')).toHaveTextContent('8')
    expect(screen.getByTestId('quiz-bank-draw')).toBeDisabled()
    // The quiz holds three questions: the five numeric ones are left. The type filter is a menu.
    expect(await screen.findByTestId('quiz-bank-q-qs1')).toBeInTheDocument()
    expect(screen.queryByTestId('quiz-bank-q-qa')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('quiz-bank-type'))
    fireEvent.click(await screen.findByTestId('quiz-bank-type-true_false'))
    expect(await screen.findByTestId('quiz-bank-empty')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('quiz-bank-type'))
    fireEvent.click(await screen.findByTestId('quiz-bank-type-numeric'))
    expect(await screen.findByTestId('quiz-bank-q-qs1')).toBeInTheDocument()
    // The search narrows the loaded rows.
    fireEvent.change(screen.getByTestId('quiz-bank-search'), { target: { value: 'SEGMENT 2' } })
    expect(await screen.findByTestId('quiz-bank-q-qs2')).toBeInTheDocument()
    expect(screen.queryByTestId('quiz-bank-q-qs3')).not.toBeInTheDocument()
    fireEvent.change(screen.getByTestId('quiz-bank-search'), { target: { value: 'zzz' } })
    expect(await screen.findByTestId('quiz-bank-empty')).toHaveTextContent('Aucune question ne correspond')
    fireEvent.change(screen.getByTestId('quiz-bank-search'), { target: { value: '' } })
    fireEvent.click(screen.getByTestId('quiz-bank-type'))
    fireEvent.click(await screen.findByTestId('quiz-bank-type-all'))
    // A tag, then its draw: three of its questions per attempt.
    fireEvent.click(screen.getByTestId('quiz-bank-tag-1'))
    await waitFor(() => expect(screen.getByTestId('quiz-bank-tag-1')).toHaveAttribute('aria-pressed', 'true'))
    expect(screen.getByTestId('quiz-bank-tag-1-count')).toHaveTextContent('6')
    await waitFor(() => expect(screen.getByTestId('quiz-bank-draw')).toBeEnabled())
    expect(screen.getByTestId('quiz-bank-draw')).toHaveTextContent('Tirer 3 au hasard')
    fireEvent.click(screen.getByTestId('quiz-bank-draw'))
    expect(await screen.findByTestId('quiz-pool-0')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-pool-0-title')).toHaveValue('Sauvegarde')
    expect(screen.getByTestId('quiz-pool-0-pick')).toHaveValue('3')
    expect(screen.getByTestId('quiz-pool-0-among')).toHaveTextContent('parmi 5')
    expect(screen.getByTestId('quiz-questions-save')).toBeEnabled()
  })

  test('the student preview shows the question and moves to the next', async () => {
    backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    fireEvent.click(await screen.findByTestId('quiz-preview-open'))
    expect(await screen.findByTestId('quiz-preview-stage')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-preview-prev')).toBeDisabled()
    expect(await screen.findByTestId('question-preview-choice-0')).toHaveTextContent('Read committed')
    fireEvent.click(screen.getByTestId('quiz-preview-next'))
    await waitFor(() => expect(screen.getByTestId('quiz-preview-prev')).toBeEnabled())
    // A row opens its own question.
    fireEvent.click(screen.getByTestId('quiz-preview-close'))
    await waitFor(() => expect(screen.queryByTestId('quiz-preview-stage')).not.toBeInTheDocument())
    fireEvent.click(screen.getByTestId('quiz-item-2-preview'))
    expect(await screen.findByTestId('quiz-row-preview-stage')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-row-preview-next')).toBeDisabled()
  })

  test('the publish dialog lists what is missing, and publishing is confirmed there', async () => {
    const { calls } = backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    fireEvent.click(await screen.findByTestId('quiz-publish'))
    const dialog = await screen.findByTestId('quiz-publish-dialog')
    expect(within(dialog).getByTestId('quiz-publish-checklist-window')).toHaveTextContent('Ouverture et fermeture non définies')
    expect(calls('POST /app/classes/k/quizzes/z1/publish')).toHaveLength(0)
    fireEvent.click(screen.getByTestId('quiz-publish-cancel'))
    await waitFor(() => expect(screen.queryByTestId('quiz-publish-confirm')).not.toBeInTheDocument())
  })

  test('an archived class shows the builder read-only', async () => {
    backend({ archived: true })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-title')).toBeDisabled()
    expect(screen.queryByTestId('quiz-publish')).not.toBeInTheDocument()
    expect(screen.queryByTestId('quiz-more')).not.toBeInTheDocument()
    expect(screen.queryByTestId('quiz-settings-edit')).not.toBeInTheDocument()
    expect(screen.queryByTestId('quiz-bank')).not.toBeInTheDocument()
    expect(screen.queryByTestId('quiz-checklist')).not.toBeInTheDocument()
    expect(screen.getByTestId('quiz-item-0-points')).toBeDisabled()
    expect(screen.queryByTestId('quiz-item-0-remove')).not.toBeInTheDocument()
    expect(screen.getByTestId('quiz-review-settings-mode-score')).toBeDisabled()
    // The preview stays available.
    expect(screen.getByTestId('quiz-item-0-preview')).toBeEnabled()
  })

  test('a missing quiz and a failing read are said', async () => {
    backend({ quizError: 404 })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-missing')).toBeInTheDocument()
  })

  test('a failing read shows its error', async () => {
    backend({ quizError: 500 })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-error')).toBeInTheDocument()
  })
})

describe('phone', () => {
  test('the sections are tabs under an app header, with a sticky "Publier…"', async () => {
    backend()
    const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-header-title')).toHaveTextContent('Examen blanc')
    expect(screen.getByTestId('quiz-header-context')).toHaveTextContent('Brouillon · 3 questions · 8 pts')
    expect(screen.getByTestId('quiz-header-back')).toHaveAccessibleName('Retour aux quiz de la classe')
    expect(screen.getByTestId('quiz-tabs-tab-questions')).toHaveAttribute('aria-selected', 'true')
    expect(['questions', 'settings', 'review', 'extra'].map((t) => screen.getByTestId(`quiz-tabs-tab-${t}`).textContent)).toEqual(['Questions', 'Réglages', 'Correction', 'Temps supp.'])
    // Questions: the checklist as a banner, the rows, "+ Depuis la banque" and "+ Créer".
    expect(screen.getByTestId('quiz-checklist-window')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-item-0-points')).toHaveValue('1')
    expect(screen.getByTestId('quiz-bank-open')).toHaveTextContent('+ Depuis la banque')
    expect(screen.getByTestId('quiz-question-create-phone')).toHaveTextContent('+ Créer')
    expect(screen.getByTestId('quiz-publish')).toHaveTextContent('Publier…')
    fireEvent.click(screen.getByTestId('quiz-bank-open'))
    expect(await screen.findByTestId('quiz-bank-q-qs1-add')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('quiz-bank-sheet-close'))
    await waitFor(() => expect(screen.queryByTestId('quiz-bank-q-qs1-add')).not.toBeInTheDocument())
    // Réglages: the title and the form; Correction; Temps supp.
    fireEvent.click(screen.getByTestId('quiz-tabs-tab-settings'))
    expect(await screen.findByTestId('quiz-title')).toHaveValue('Examen blanc')
    expect(await screen.findByTestId('quiz-limit')).toHaveValue('90')
    fireEvent.click(screen.getByTestId('quiz-tabs-tab-review'))
    expect(await screen.findByTestId('quiz-review-settings-mode-score')).toBeChecked()
    fireEvent.click(screen.getByTestId('quiz-tabs-tab-extra'))
    expect(await screen.findByTestId('quiz-extension-m1-minutes')).toHaveTextContent('+30 min')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })
})
