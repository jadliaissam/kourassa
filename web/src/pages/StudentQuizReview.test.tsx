import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { QuizReview, QuizResult } from '../auth/student-quizzes-api'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The review of a quiz's attempts (M5-T06): the link on the class page's
// results, the page in the "answers" and "key" modes, an essay waiting for
// its grade, the professor's comment and the rubric, a review not open.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const NOW = '2026-04-06T12:00:00Z'

const RESULT = (review: boolean): QuizResult => ({
  quiz_id: 'z1', title: 'Quiz 1 : tris', attempts: 2, grading: 0, released: true, score: 14.25, override: null, excused: false, scale: 20, scoring_policy: 'best',
  submitted_at: NOW, review,
})

const KEYED: QuizReview = {
  quiz_id: 'z1',
  title: 'Quiz 1 : tris',
  mode: 'key',
  attempts: [
    {
      id: 'a2', attempt_no: 2, state: 'grading', submitted_at: NOW, score: null,
      questions: [
        { question_id: 'q1', position: 0, kind: 'single', prompt_md: 'Complexité du **tri fusion** ?', points: 2, choices: [{ id: 'c1', text: 'O(n)' }, { id: 'c2', text: 'O(n log n)' }],
          answer: 'c1', earned: 0, key: { correct: ['c2'] } },
        { question_id: 'q2', position: 1, kind: 'true_false', prompt_md: 'Un tas est complet.', points: 1, answer: null, earned: 0, key: { value: true } },
        { question_id: 'q3', position: 2, kind: 'numeric', prompt_md: '2 + 0,5 ?', points: 1, answer: '2,5', earned: 1, key: { number: 2.5, tolerance: 0.1 } },
        { question_id: 'q4', position: 3, kind: 'word_bag', prompt_md: 'Le tri [[1]] est en O(n [[2]] n).', points: 2, blanks: 2,
          words: [{ id: 'w1', text: 'fusion' }, { id: 'w2', text: 'log' }, { id: 'w3', text: 'bulles' }], answer: ['w3', 'w2'], earned: 1, key: { blanks: ['w1', 'w2'] } },
        { question_id: 'q5', position: 4, kind: 'essay', prompt_md: 'Comparez les tris.', points: 5, max_words: 50, answer: 'Le tri fusion est stable.', earned: null },
        { question_id: 'q6', position: 5, kind: 'code', prompt_md: 'Écrivez tri().', points: 6, language: 'python', answer: 'def tri(t):\n    return sorted(t)', earned: 4,
          comment: 'Bien, mais\nexpliquez.', rubric: { title: 'Code', criteria: [{ title: 'Lisibilité', description: '', level: 'Bon', level_description: '', points: 4, max_points: 6, comment: 'Clair.' }], total: 4, capped: false } },
      ],
    },
    {
      id: 'a1', attempt_no: 1, state: 'scored', submitted_at: '2026-04-06T09:30:00Z', score: 12.5,
      questions: [{ question_id: 'q1', position: 0, kind: 'single', prompt_md: 'Complexité ?', points: 2, choices: [{ id: 'c9', text: 'O(n log n)' }], answer: 'c9', earned: 2, key: { correct: ['c9'] } }],
    },
  ],
}

/** The same attempts in the "answers" mode: no key anywhere. */
const ANSWERS: QuizReview = {
  ...KEYED,
  mode: 'answers',
  attempts: KEYED.attempts.map((a) => ({ ...a, questions: a.questions.map((q) => ({ ...q, key: undefined })) })),
}

function backend(review: () => Response, results: QuizResult[] = [RESULT(true)]) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: NOW } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [], server_time: NOW }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results }),
      'GET /app/me/classes/k1/quizzes/z1/review': review,
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/absences': () => json(200, { absences: [] }),
    },
  })
}

test('the results link to the review only once it is open', async () => {
  backend(() => json(200, { review: KEYED }), [RESULT(true), { ...RESULT(false), quiz_id: 'z2', title: 'Quiz 2' }])
  renderApp('/home/classes/k1?tab=quizzes')
  const link = await screen.findByTestId('student-result-z1-review')
  expect(link).toHaveTextContent('Revoir mes réponses')
  expect(link).toHaveAttribute('href', '/home/classes/k1/quizzes/z1/review')
  expect(screen.queryByTestId('student-result-z2-review')).not.toBeInTheDocument()
  fireEvent.click(link)
  expect(await screen.findByTestId('quiz-review-header')).toHaveTextContent('Quiz 1 : tris')
})

test('the key mode: the answers, the right ones marked with a word and an icon, the points, the pending essay, the comment and the rubric', async () => {
  backend(() => json(200, { review: KEYED }))
  const { container } = renderApp('/home/classes/k1/quizzes/z1/review')
  const q = (n: number) => `quiz-review-attempt-2-q-${n}`
  expect(await screen.findByTestId(`${q(0)}-prompt`)).toBeInTheDocument()
  expect(screen.getByTestId('quiz-review-header')).toHaveTextContent('Vos réponses, les bonnes réponses')
  // The latest attempt first; still grading.
  expect(screen.getByTestId('quiz-review-attempt-2-grading')).toHaveTextContent('En attente de correction')
  // Single: the chosen (wrong) choice and the right one, each with its word and icon.
  expect(screen.getByTestId(`${q(0)}-choice-c1-chosen`)).toHaveTextContent('Votre choix')
  expect(screen.getByTestId(`${q(0)}-choice-c1-chosen-icon`)).toBeInTheDocument()
  expect(screen.queryByTestId(`${q(0)}-choice-c1-right`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${q(0)}-choice-c2-right`)).toHaveTextContent('Bonne réponse')
  expect(screen.getByTestId(`${q(0)}-choice-c2-right-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${q(0)}-earned`)).toHaveTextContent('0 / 2')
  // Unanswered true/false, with the key.
  expect(screen.getByTestId(`${q(1)}-none`)).toHaveTextContent('Pas de réponse')
  expect(screen.getByTestId(`${q(1)}-expected`)).toHaveTextContent('Vrai')
  expect(screen.getByTestId(`${q(2)}-expected-text`)).toHaveTextContent('2,5 (± 0,1)')
  expect(screen.getByTestId(`${q(3)}-blank-0-given`)).toHaveTextContent('Trou 1 : bulles')
  expect(screen.getByTestId(`${q(3)}-blank-0-key-text`)).toHaveTextContent('fusion')
  // The essay waits for its grade.
  expect(screen.getByTestId(`${q(4)}-pending`)).toHaveTextContent('En attente de correction')
  expect(screen.getByTestId(`${q(4)}-essay`)).toHaveTextContent('Le tri fusion est stable.')
  // Code highlighted (never run), the comment as typed, the rubric's detail.
  await waitFor(() => expect(within(screen.getByTestId(`${q(5)}-code`)).getByText(/sorted/)).toBeInTheDocument())
  expect(screen.getByTestId(`${q(5)}-feedback-comment-text`).textContent).toBe('Bien, mais\nexpliquez.')
  expect(screen.getByTestId(`${q(5)}-feedback-criterion-0-level`)).toHaveTextContent('Bon')
  expect(screen.getByTestId(`${q(5)}-earned`)).toHaveTextContent('4 / 6')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // The earlier attempt, picked.
  fireEvent.change(screen.getByTestId('quiz-review-attempt'), { target: { value: 'a1' } })
  expect(await screen.findByTestId('quiz-review-attempt-1-score')).toHaveTextContent('12,5 / 20')
})

test('the answers mode: the student’s answers without any right answer', async () => {
  backend(() => json(200, { review: ANSWERS }))
  const { container } = renderApp('/home/classes/k1/quizzes/z1/review')
  const q = (n: number) => `quiz-review-attempt-2-q-${n}`
  expect(await screen.findByTestId(`${q(0)}-choice-c1-chosen`)).toBeInTheDocument()
  expect(screen.getByTestId('quiz-review-header')).toHaveTextContent('Vos réponses, les points obtenus')
  expect(container.querySelector('[data-testid$="-right"]')).toBeNull()
  expect(container.querySelector('[data-testid$="-expected"]')).toBeNull()
  expect(screen.queryByText('Bonne réponse')).not.toBeInTheDocument()
  expect(screen.getByTestId(`${q(2)}-given`)).toHaveTextContent('Réponse : 2,5')
  expect(screen.getByTestId(`${q(4)}-pending`)).toBeInTheDocument()
})

test('a review that is not open says so; it follows a withdrawal live', async () => {
  let open = true
  const r = backend(() => (open ? json(200, { review: ANSWERS }) : apiError(404, 'not_found')))
  const view = renderApp('/home/classes/k1/quizzes/z1/review')
  expect(await screen.findByTestId('quiz-review-header')).toBeInTheDocument()
  await waitFor(() => expect(view.sockets.sockets).toHaveLength(1))
  act(() => view.sockets.last.accept(['user:s1']))
  open = false
  const before = r.calls('GET /app/me/classes/k1/quizzes/z1/review').length
  act(() => view.sockets.last.receive({ type: 'grade.unpublished', topic: 'user:s1', seq: 1, id: 'e1', data: { class: 'k1' } }))
  await waitFor(() => expect(r.calls('GET /app/me/classes/k1/quizzes/z1/review').length).toBeGreaterThan(before))
  expect(await screen.findByTestId('quiz-review-missing')).toHaveTextContent('Cette correction n’est pas disponible')
})

test('the review is flat cards under one h1, and renders right to left in Arabic', async () => {
  fakeApi({
    account: { ...STUDENT, locale: 'ar', prefs_saved: true },
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/quizzes/z1/review': () => json(200, { review: KEYED }),
    },
  })
  const { container } = renderApp('/home/classes/k1/quizzes/z1/review')
  const card = await screen.findByTestId('quiz-review-attempt-2-q-0-card')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(card).not.toHaveClass('shadow-sm')
  expect(screen.getByTestId('quiz-review-attempt-2-summary')).not.toHaveClass('shadow-sm')
  expect(container.querySelectorAll('h1')).toHaveLength(1)
})

test('in Arabic', async () => {
  fakeApi({
    account: { ...STUDENT, locale: 'ar', prefs_saved: true },
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/quizzes/z1/review': () => json(200, { review: KEYED }),
    },
  })
  renderApp('/home/classes/k1/quizzes/z1/review')
  expect(await screen.findByTestId('quiz-review-attempt-2-q-0-choice-c2-right')).toHaveTextContent('الإجابة الصحيحة')
  expect(screen.getByTestId('quiz-review-attempt-2-q-0-choice-c1-chosen')).toHaveTextContent('اختيارك')
})

const MATCH_REVIEW = (mode: 'answers' | 'key'): QuizReview => ({
  quiz_id: 'z1',
  title: 'Quiz 1 : tris',
  mode,
  attempts: [
    {
      id: 'a1', attempt_no: 1, state: 'scored', submitted_at: NOW, score: 10,
      questions: [
        { question_id: 'm1', position: 0, kind: 'matching', prompt_md: 'Associez.', points: 2,
          premises: [{ id: 'p1', text: 'Rabat' }, { id: 'p2', text: 'Tunis' }],
          responses: [{ id: 'r1', text: 'Maroc' }, { id: 'r2', text: 'Tunisie' }, { id: 'r3', text: 'Libye' }],
          answer: { p1: 'r1', p2: 'r3' }, earned: 1, key: mode === 'key' ? { pairs: { p1: 'r1', p2: 'r2' } } : undefined },
        { question_id: 'o1', position: 1, kind: 'ordering', prompt_md: 'Classez.', points: 3,
          items: [{ id: 'i1', text: 'Un' }, { id: 'i2', text: 'Deux' }, { id: 'i3', text: 'Trois' }],
          answer: ['i1', 'i3', 'i2'], earned: 1, key: mode === 'key' ? { order: ['i1', 'i2', 'i3'] } : undefined },
      ],
    },
  ],
})

test('matching and ordering in the key mode: each pair and position marked by a word and an icon, the right answers shown', async () => {
  document.cookie = 'kourassa-locale=fr; path=/'
  backend(() => json(200, { review: MATCH_REVIEW('key') }))
  const { container } = renderApp('/home/classes/k1/quizzes/z1/review')
  const m = 'quiz-review-attempt-1-q-0'
  expect(await screen.findByTestId(`${m}-match-0-mark`)).toHaveTextContent('Juste')
  expect(screen.getByTestId(`${m}-match-0-mark-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${m}-match-1-mark`)).toHaveTextContent('Faux')
  expect(screen.getByTestId(`${m}-match-1-given`)).toHaveTextContent('Libye')
  expect(screen.getByTestId(`${m}-match-1-key-text`)).toHaveTextContent('Tunisie')
  const o = 'quiz-review-attempt-1-q-1-order'
  expect([0, 1, 2].map((i) => screen.getByTestId(`${o}-given-${i}-text`).textContent)).toEqual(['Un', 'Trois', 'Deux'])
  // Marks follow the scoring: neighbouring pairs, not positions. The first item has none.
  expect(screen.queryByTestId(`${o}-given-0-mark`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${o}-given-1-mark`)).toHaveTextContent('Ne suit pas le précédent')
  expect(screen.getByTestId(`${o}-given-2-mark`)).toHaveTextContent('Ne suit pas le précédent')
  expect(screen.getByTestId(`${o}-given-1-mark-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${o}-hint`)).toHaveTextContent('paires')
  expect([0, 1, 2].map((i) => screen.getByTestId(`${o}-key-${i}-text`).textContent)).toEqual(['Un', 'Deux', 'Trois'])
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('matching and ordering in the answers mode show no right answer', async () => {
  document.cookie = 'kourassa-locale=fr; path=/'
  backend(() => json(200, { review: MATCH_REVIEW('answers') }))
  renderApp('/home/classes/k1/quizzes/z1/review')
  expect(await screen.findByTestId('quiz-review-attempt-1-q-0-match-1-given')).toHaveTextContent('Libye')
  expect(screen.queryByTestId('quiz-review-attempt-1-q-0-match-1-key')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quiz-review-attempt-1-q-0-match-0-mark')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quiz-review-attempt-1-q-1-order-key')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quiz-review-attempt-1-q-1-order-hint')).not.toBeInTheDocument()
})

test('a matching question with no answer says so, as the other kinds do', async () => {
  document.cookie = 'kourassa-locale=fr; path=/'
  const review = MATCH_REVIEW('answers')
  review.attempts[0]!.questions[0]!.answer = null
  backend(() => json(200, { review }))
  renderApp('/home/classes/k1/quizzes/z1/review')
  expect(await screen.findByTestId('quiz-review-attempt-1-q-0-none')).toHaveTextContent('Pas de réponse.')
  expect(screen.queryByTestId('quiz-review-attempt-1-q-0-matches')).not.toBeInTheDocument()
})

const CLOZE_REVIEW = (mode: 'answers' | 'key'): QuizReview => ({
  quiz_id: 'z1',
  title: 'Quiz 1 : tris',
  mode,
  attempts: [
    {
      id: 'a1', attempt_no: 1, state: 'scored', submitted_at: NOW, score: 10,
      questions: [
        { question_id: 'c1', position: 0, kind: 'cloze', prompt_md: 'Capitale {{1}}, ville {{2}}.', points: 2,
          cloze: [{ kind: 'text' }, { kind: 'list', options: [{ id: 'o1', text: 'Fès' }, { id: 'o2', text: 'Rabat' }] }],
          answer: ['الرباط', 'o1'], earned: 1, key: mode === 'key' ? { cloze: [{ accepted: ['Rabat', 'الرباط'] }, { correct: 'o2' }] } : undefined },
      ],
    },
  ],
})

test('a cloze in the key mode: each blank marked by a word and an icon, with the accepted answers or the right option', async () => {
  document.cookie = 'kourassa-locale=fr; path=/'
  backend(() => json(200, { review: CLOZE_REVIEW('key') }))
  const { container } = renderApp('/home/classes/k1/quizzes/z1/review')
  const c = 'quiz-review-attempt-1-q-0-cloze'
  expect(await screen.findByTestId(`${c}-1-mark`)).toHaveTextContent('Juste')
  expect(screen.getByTestId(`${c}-1-mark-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${c}-1-label`)).toHaveTextContent('Trou 1 :')
  expect(screen.getByTestId(`${c}-1-answer`)).toHaveTextContent('الرباط')
  expect(screen.getByTestId(`${c}-1-key-text`)).toHaveTextContent('Rabat / الرباط')
  expect(screen.getByTestId(`${c}-2-mark`)).toHaveTextContent('Faux')
  expect(screen.getByTestId(`${c}-2-mark-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${c}-2-answer`)).toHaveTextContent('Fès')
  expect(screen.getByTestId(`${c}-2-key-text`)).toHaveTextContent('Rabat')
  expect(screen.getByTestId(`${c}-2-key-mark`)).toHaveTextContent('Bonne réponse')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a cloze in the answers mode shows the answers only: no mark, no right answer', async () => {
  document.cookie = 'kourassa-locale=fr; path=/'
  backend(() => json(200, { review: CLOZE_REVIEW('answers') }))
  renderApp('/home/classes/k1/quizzes/z1/review')
  const c = 'quiz-review-attempt-1-q-0-cloze'
  expect(await screen.findByTestId(`${c}-2-answer`)).toHaveTextContent('Fès')
  expect(screen.queryByTestId(`${c}-1-mark`)).not.toBeInTheDocument()
  expect(screen.queryByTestId(`${c}-1-key`)).not.toBeInTheDocument()
  expect(screen.queryByTestId(`${c}-2-key`)).not.toBeInTheDocument()
})

test('a cloze with no answer says so', async () => {
  document.cookie = 'kourassa-locale=fr; path=/'
  const review = CLOZE_REVIEW('answers')
  review.attempts[0]!.questions[0]!.answer = null
  backend(() => json(200, { review }))
  renderApp('/home/classes/k1/quizzes/z1/review')
  expect(await screen.findByTestId('quiz-review-attempt-1-q-0-none')).toHaveTextContent('Pas de réponse.')
  expect(screen.queryByTestId('quiz-review-attempt-1-q-0-cloze')).not.toBeInTheDocument()
})
