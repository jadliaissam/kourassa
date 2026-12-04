import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Attempt, MyQuiz } from '../auth/student-quizzes-api'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The student's quizzes (M3-T07): the class page's card and the quiz screen.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }

const OPEN: MyQuiz = {
  id: 'z1',
  title: 'Quiz 1 : tris',
  state: 'open',
  opens_at: '2026-04-06T09:00:00Z',
  closes_at: '2026-04-06T11:00:00Z',
  extension_minutes: 0,
  time_limit_minutes: 20,
  max_attempts: 2,
  attempts_used: 0,
  questions: 6,
  attempt_id: null,
  attempt_deadline_at: null,
}
const LATER: MyQuiz = { ...OPEN, id: 'z2', title: 'Quiz 2', state: 'scheduled', opens_at: '2026-04-08T09:00:00Z', closes_at: '2026-04-08T11:00:00Z' }

const NOW = '2026-04-06T09:30:00Z'

const attemptOf = (navigation: 'free' | 'sequential', deadline = '2026-04-06T09:50:00Z'): Attempt => ({
  id: 'a1',
  quiz_id: 'z1',
  class_id: 'k1',
  title: 'Quiz 1 : tris',
  attempt_no: 1,
  max_attempts: 2,
  state: 'in_progress',
  navigation,
  started_at: NOW,
  deadline_at: deadline,
  submitted_at: null,
  server_time: NOW,
  answers: [],
  questions: [
    { question_id: 'q1', position: 0, kind: 'single', prompt_md: 'Complexité du **tri fusion** ?', points: 2, choices: [{ id: 'c1', text: 'O(n)' }, { id: 'c2', text: 'O(n log n)' }] },
    { question_id: 'q2', position: 1, kind: 'multiple', prompt_md: 'Tris stables ?', points: 1, choices: [{ id: 'c3', text: 'Fusion' }, { id: 'c4', text: 'Rapide' }, { id: 'c5', text: 'Insertion' }] },
    { question_id: 'q3', position: 2, kind: 'true_false', prompt_md: 'Un tas est complet.', points: 1 },
    { question_id: 'q4', position: 3, kind: 'numeric', prompt_md: '2 + 0,5 ?', points: 1 },
    { question_id: 'q5', position: 4, kind: 'short_text', prompt_md: 'Le tri en place le plus connu ?', points: 1 },
    { question_id: 'q6', position: 5, kind: 'word_bag', prompt_md: 'Le tri [[1]] est en O(n [[2]] n).', points: 2, blanks: 2, words: [{ id: 'w1', text: 'fusion' }, { id: 'w2', text: 'log' }, { id: 'w3', text: 'bulles' }] },
  ],
})

function backend(attempt: Attempt, quizzes: MyQuiz[] = [OPEN, LATER]) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: NOW } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes, server_time: NOW }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/absences': () => json(200, { absences: [] }),
      'POST /app/me/classes/k1/quizzes/z1/attempts': () => json(201, { attempt }),
      'POST /app/me/classes/k1/quizzes/z9/attempts': () => apiError(409, 'no_attempts_left'),
      'GET /app/attempts/a1': () => json(200, { attempt }),
    },
  })
}

beforeEach(() => sessionStorage.clear())

test('the class page lists the open and coming quizzes; starting one opens the quiz screen', async () => {
  const { calls } = backend(attemptOf('free'))
  const { container } = renderApp('/home/classes/k1?tab=quizzes')
  expect(await screen.findByTestId('student-quiz-z1-title')).toHaveTextContent('Quiz 1 : tris')
  expect(screen.getByTestId('student-quiz-z1-state')).toHaveTextContent('Ouvert')
  expect(screen.getByTestId('student-quiz-z1-facts')).toHaveTextContent('6 questions · 20 min · Tentatives restantes : 2/2')
  // A coming quiz says when it opens, with nothing to start yet.
  expect(screen.getByTestId('student-quiz-z2-state')).toHaveTextContent('Bientôt')
  expect(screen.getByTestId('student-quiz-z2-window')).toHaveTextContent('Ouvre le')
  expect(screen.queryByTestId('student-quiz-z2-start')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('student-quiz-z1-start'))
  expect(await screen.findByTestId('attempt-question-title')).toHaveTextContent('Question 1 / 6')
  expect(calls('POST /app/me/classes/k1/quizzes/z1/attempts')).toHaveLength(1)
  // The device id travels with the start.
  const [, init] = calls('POST /app/me/classes/k1/quizzes/z1/attempts')[0]!
  expect(new Headers(init?.headers).get('X-Kourassa-Device')).toMatch(/.{8,}/)
})

test('an attempt in progress is resumed; a refused start says why', async () => {
  backend(attemptOf('free'), [
    { ...OPEN, attempt_id: 'a1', attempt_deadline_at: '2026-04-06T09:50:00Z', attempts_used: 1 },
    { ...OPEN, id: 'z9', title: 'Quiz 9', attempts_used: 2 },
  ])
  renderApp('/home/classes/k1?tab=quizzes')
  expect(await screen.findByTestId('student-quiz-z1-start')).toHaveTextContent('Reprendre')
  expect(screen.getByTestId('student-quiz-z1-state')).toHaveTextContent('En cours')
  // No attempt left: the button is off (the server would refuse it too).
  expect(screen.getByTestId('student-quiz-z9-start')).toBeDisabled()
})

test('the quiz screen: each kind answered, the map, the timer from the server clock, the confirmation', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date('2026-04-06T09:30:00Z') })
  try {
    backend(attemptOf('free'))
    const { container } = renderApp('/home/attempts/a1')
    expect(await screen.findByTestId('attempt-question-title')).toHaveTextContent('Question 1 / 6')
    await screen.findByTestId('attempt-answer-prompt')
    expect(screen.getByTestId('attempt-timer-value')).toHaveTextContent('20:00')
    expect(screen.getByTestId('attempt-map')).toBeInTheDocument()
    expect(screen.getByTestId('attempt-previous')).toBeDisabled()
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)

    // Single.
    fireEvent.click(screen.getByTestId('attempt-answer-choice-c2-input'))
    expect(screen.getByTestId('attempt-map-1')).toHaveAttribute('aria-label', 'Question 1, répondue')
    fireEvent.click(screen.getByTestId('attempt-next'))
    // Multiple.
    expect(await screen.findByTestId('attempt-answer-multiple-hint')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('attempt-answer-choice-c3-input'))
    fireEvent.click(screen.getByTestId('attempt-answer-choice-c5-input'))
    expect(screen.getByTestId('attempt-answer-choice-c5-input')).toBeChecked()
    fireEvent.click(screen.getByTestId('attempt-next'))
    // True / false.
    fireEvent.click(await screen.findByTestId('attempt-answer-choice-true-input'))
    expect(screen.getByTestId('attempt-answer-choice-true')).toHaveTextContent('Vrai')
    fireEvent.click(screen.getByTestId('attempt-next'))
    // Numeric.
    fireEvent.change(await screen.findByTestId('attempt-answer-number'), { target: { value: '2,5' } })
    expect(screen.getByTestId('attempt-answer-number')).toHaveAttribute('inputmode', 'decimal')
    // The map jumps: back to the first, its answer kept.
    fireEvent.click(screen.getByTestId('attempt-map-1'))
    expect(screen.getByTestId('attempt-answer-choice-c2-input')).toBeChecked()
    fireEvent.click(screen.getByTestId('attempt-map-6'))
    // Word bag: tap a word into the first blank.
    fireEvent.click(await screen.findByTestId('attempt-answer-wordbag-word-w1'))
    expect(screen.getByTestId('attempt-answer-wordbag-blank-1')).toHaveTextContent('fusion')
    // One blank of two: not answered yet.
    expect(screen.getByTestId('attempt-progress')).toHaveTextContent('Question 6 sur 6 · 4 répondue(s)')
    expect(screen.getByTestId('attempt-map-6')).toHaveAttribute('aria-label', 'Question 6, sans réponse')

    // The answers survive a reload of this tab.
    expect(JSON.parse(sessionStorage.getItem('kourassa.attempt.a1')!)).toMatchObject({
      q1: { answer: 'c2', rev: 1, saved: false },
      q2: { answer: ['c3', 'c5'], rev: 2, saved: false },
      q3: { answer: 'true' },
      q4: { answer: '2,5' },
    })

    // Finish: the confirmation counts what is missing.
    fireEvent.click(screen.getByTestId('attempt-finish'))
    const modal = await screen.findByTestId('attempt-confirm')
    expect(within(modal).getByTestId('attempt-confirm-message')).toHaveTextContent('Questions sans réponse : 2 sur 6.')
    fireEvent.click(within(modal).getByTestId('attempt-confirm-cancel'))

    // The timer runs on, then the time is up: the answers lock.
    await act(async () => {
      vi.advanceTimersByTime(19 * 60_000 + 5_000)
    })
    expect(screen.getByTestId('attempt-timer')).toHaveClass('bg-warning-subtle')
    await act(async () => {
      vi.advanceTimersByTime(60_000)
    })
    expect(screen.getByTestId('attempt-timer-value')).toHaveTextContent('0:00')
    expect(screen.getByTestId('attempt-over')).toHaveTextContent('Le temps est écoulé')
    fireEvent.click(screen.getByTestId('attempt-map-1'))
    expect(screen.getByTestId('attempt-answer-choice-c1-input')).toBeDisabled()
  } finally {
    vi.useRealTimers()
  }
})

test('sequential: no map and no way back', async () => {
  backend(attemptOf('sequential'))
  renderApp('/home/attempts/a1')
  expect(await screen.findByTestId('attempt-question-title')).toHaveTextContent('Question 1 / 6')
  expect(screen.queryByTestId('attempt-map')).not.toBeInTheDocument()
  expect(screen.queryByTestId('attempt-previous')).not.toBeInTheDocument()
  expect(screen.queryByTestId('attempt-finish-early')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('attempt-next'))
  await waitFor(() => expect(screen.getByTestId('attempt-question-title')).toHaveTextContent('Question 2 / 6'))
})

test('the screen follows the server clock, not the phone', async () => {
  // The phone is ten minutes ahead: the server's 09:30 still leaves 20 minutes.
  vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date('2026-04-06T09:40:00Z') })
  try {
    backend(attemptOf('free'))
    renderApp('/home/attempts/a1')
    await screen.findByTestId('attempt-question-title')
    await act(async () => {
      vi.advanceTimersByTime(1_000)
    })
    expect(screen.getByTestId('attempt-timer-value')).toHaveTextContent(/^(20:00|19:5\d)$/)
  } finally {
    vi.useRealTimers()
  }
})

test('an attempt that is not the student’s is not found', async () => {
  fakeApi({ account: STUDENT, routes: { 'GET /app/attempts/zz': () => apiError(404, 'not_found') } })
  renderApp('/home/attempts/zz')
  expect(await screen.findByTestId('attempt-missing-title')).toHaveTextContent('Tentative introuvable')
})

test('results: the score on 20 once released, a note otherwise; refreshed when an attempt is scored', async () => {
  let released = false
  const { calls } = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: NOW } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [], server_time: NOW }),
      'GET /app/me/classes/k1/quiz-results': () =>
        json(200, {
          results: [
            { quiz_id: 'z1', title: 'Quiz 1 : tris', attempts: 2, released, score: released ? 14.25 : null, override: null, excused: false, scale: 20, scoring_policy: 'best', submitted_at: NOW },
            // A draft says nothing of an override either; published, the student sees their result and the professor's grade.
            ...(released
              ? [
                  { quiz_id: 'z2', title: 'Quiz 2', attempts: 1, released, score: 9, override: 14, excused: false, scale: 20, scoring_policy: 'best', submitted_at: NOW },
                  { quiz_id: 'z3', title: 'Quiz 3', attempts: 0, released, score: null, override: null, excused: true, scale: 20, scoring_policy: 'best', submitted_at: null },
                ]
              : []),
          ],
        }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
  const r = renderApp('/home/classes/k1?tab=quizzes')
  expect(await screen.findByTestId('student-result-z1-pending')).toHaveTextContent('Note pas encore publiée')
  expect(screen.getByTestId('student-result-z1-attempts')).toHaveTextContent('2 tentatives')
  expect(screen.queryByTestId('student-result-z1-score')).not.toBeInTheDocument()
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  released = true
  const before = calls('GET /app/me/classes/k1/quiz-results').length
  // M3-T16: the professor publishes the class's grades; another class's publication reads nothing here.
  act(() => r.sockets.last.receive({ type: 'grade.published', topic: 'user:s1', seq: 1, id: 'e1', data: { class: 'other' } }))
  expect(calls('GET /app/me/classes/k1/quiz-results')).toHaveLength(before)
  act(() => r.sockets.last.receive({ type: 'grade.published', topic: 'user:s1', seq: 2, id: 'e2', data: { class: 'k1' } }))
  expect(await screen.findByTestId('student-result-z1-score')).toHaveTextContent('14,25 / 20')
  expect(calls('GET /app/me/classes/k1/quiz-results').length).toBeGreaterThan(before)
  // Both: the professor's grade, and the student's own result under it.
  expect(screen.getByTestId('student-result-z2-override')).toHaveTextContent('14 / 20')
  expect(screen.getByTestId('student-result-z2-override-note')).toHaveTextContent('Note fixée par l’enseignant')
  expect(screen.getByTestId('student-result-z2-score')).toHaveTextContent('Votre résultat au quiz : 9 / 20')
  // Excused from a quiz not taken: said, with no result to show.
  expect(screen.getByTestId('student-result-z3-excused')).toHaveTextContent('Dispensé')
  expect(screen.queryByTestId('student-result-z3-score')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  // The professor withdraws the publication: the score goes at once.
  released = false
  act(() => r.sockets.last.receive({ type: 'grade.unpublished', topic: 'user:s1', seq: 3, id: 'e3', data: { class: 'k1' } }))
  expect(await screen.findByTestId('student-result-z1-pending')).toBeInTheDocument()
  expect(screen.queryByTestId('student-result-z1-score')).not.toBeInTheDocument()
  // An attempt scored (the sweeper at its deadline) reads them again too.
  const then = calls('GET /app/me/classes/k1/quiz-results').length
  act(() => r.sockets.last.receive({ type: 'attempt.scored', topic: 'user:s1', seq: 4, id: 'e4', data: {} }))
  await waitFor(() => expect(calls('GET /app/me/classes/k1/quiz-results').length).toBeGreaterThan(then))
})

test('a cloze question (M10-T03b): typed and picked blanks in the text, one string per blank saved, answered once every blank is', async () => {
  const base = attemptOf('free')
  const attempt: Attempt = {
    ...base,
    questions: [
      {
        question_id: 'q1', position: 0, kind: 'cloze', prompt_md: 'La capitale est {{1}} (ville : {{2}}).', points: 2,
        cloze: [{ kind: 'text' }, { kind: 'list', options: [{ id: 'o1', text: 'Fès' }, { id: 'o2', text: 'Rabat' }] }],
      },
    ],
  }
  backend(attempt)
  const { container } = renderApp('/home/attempts/a1')
  const input = (await screen.findByTestId('answer-cloze-1')) as HTMLInputElement
  expect(screen.getByTestId('attempt-question')).toHaveAttribute('data-kind', 'cloze')
  expect(screen.getByTestId('attempt-map-1')).toHaveAttribute('aria-label', 'Question 1, sans réponse')
  fireEvent.change(input, { target: { value: 'Rabat' } })
  // One blank of two: not answered yet; the saved answer is the array, an empty string for the blank left.
  expect(screen.getByTestId('attempt-map-1')).toHaveAttribute('aria-label', 'Question 1, sans réponse')
  expect(JSON.parse(sessionStorage.getItem('kourassa.attempt.a1')!)).toMatchObject({ q1: { answer: ['Rabat', ''], saved: false } })
  fireEvent.change(screen.getByTestId('answer-cloze-2'), { target: { value: 'o2' } })
  expect(screen.getByTestId('attempt-map-1')).toHaveAttribute('aria-label', 'Question 1, répondue')
  expect(JSON.parse(sessionStorage.getItem('kourassa.attempt.a1')!)).toMatchObject({ q1: { answer: ['Rabat', 'o2'] } })
  // Every blank emptied: unanswered, saved as null.
  fireEvent.change(input, { target: { value: '' } })
  fireEvent.change(screen.getByTestId('answer-cloze-2'), { target: { value: '' } })
  expect(JSON.parse(sessionStorage.getItem('kourassa.attempt.a1')!)).toMatchObject({ q1: { answer: null } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the question is a flat card, and the attempt renders right to left in Arabic', async () => {
  fakeApi({
    account: { ...STUDENT, locale: 'ar', prefs_saved: true },
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/attempts/a1': () => json(200, { attempt: attemptOf('free') }),
    },
  })
  renderApp('/home/attempts/a1')
  const card = await screen.findByTestId('attempt-question')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(card).not.toHaveClass('shadow-sm')
  expect(screen.getByTestId('attempt-question-title')).toHaveClass('text-heading')
})
