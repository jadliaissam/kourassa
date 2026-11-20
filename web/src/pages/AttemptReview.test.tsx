import { fireEvent, screen, waitFor } from '@testing-library/react'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Review } from '../workspace/attempt-review-api'

// Grading essay and code answers (M5-T01c): the attempt as its professor
// reads it (answers, right answers, points earned), an essay graded with
// points and a comment, the attempt scored once each is graded.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const URL_ = '/workspace/org-a/classes/k/quizzes/z1/attempts/a1'
const API = '/app/classes/k/quizzes/z1/attempts/a1'

const REVIEW: Review = {
  id: 'a1', member_id: 'm1', name: 'Amal Idrissi', attempt_no: 1, state: 'grading', started_at: '2026-04-06T09:20:00Z', submitted_at: '2026-04-06T09:40:00Z',
  score: 3, max_points: 14, ungraded: 2,
  questions: [
    { question_id: 'q1', position: 0, kind: 'single', prompt_md: 'Complexité ?', points: 1, data: { choices: [{ id: 'c1', text: 'O(n)' }, { id: 'c2', text: 'O(n log n)' }] }, key: { correct: ['c2'] }, answer: 'c1', earned: 0, grade: null, pool_title: null },
    { question_id: 'q2', position: 1, kind: 'true_false', prompt_md: 'Un tas est complet.', points: 3, data: {}, key: { value: true }, answer: 'true', earned: 3, grade: null, pool_title: null },
    { question_id: 'q3', position: 2, kind: 'essay', prompt_md: 'Comparez.', points: 5, data: { max_words: 50 }, key: { guidance: 'Stabilité.' }, answer: 'Le tri fusion est stable.', earned: null, grade: null, pool_title: null },
    { question_id: 'q4', position: 3, kind: 'code', prompt_md: 'Écrivez tri().', points: 5, data: { language: 'python' }, key: {}, answer: 'def tri(t):\n    return sorted(t)', earned: null, grade: null, pool_title: null },
  ],
}

const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}

function backend(archived = false, seed: Review = REVIEW) {
  let review = seed
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T10:00:00Z' : null } }),
      [`GET ${API}`]: () => json(200, { attempt: review }),
      [`PUT ${API}/grades/*`]: (init, url) => {
        const q = url.pathname.split('/').pop()!
        const { points, comment } = JSON.parse(String(init!.body)) as { points: number; comment: string }
        if (points > 5) return apiError(400, 'invalid_points')
        const questions = review.questions.map((x) => (x.question_id === q ? { ...x, earned: points, grade: { points, comment, rubric_scores: null, graded_at: '2026-04-06T10:00:00Z' } } : x))
        const ungraded = questions.filter((x) => (x.kind === 'essay' || x.kind === 'code') && !x.grade).length
        review = { ...review, questions, ungraded, state: ungraded === 0 ? 'scored' : 'grading', score: questions.reduce((s, x) => s + (x.earned ?? 0), 0) }
        return json(200, { attempt: review })
      },
    },
  })
}

test('an attempt read by its professor: answers, the right ones, points; an essay and the code graded, then scored', async () => {
  const { calls } = backend()
  const r = renderApp(URL_)
  expect(await screen.findByTestId('review-header-title')).toHaveTextContent('Amal Idrissi')
  expect(screen.getByTestId('review-state')).toHaveTextContent('À corriger')
  expect(screen.getByTestId('review-score')).toHaveTextContent('3 / 14 points · 2 réponses à corriger')
  // A wrong pick and the right one, marked.
  expect(screen.getByTestId('review-q-q1-choice-c1-chosen')).toHaveTextContent('Choisie')
  expect(screen.getByTestId('review-q-q1-choice-c2-right')).toHaveTextContent('Bonne réponse')
  expect(screen.getByTestId('review-q-q1-earned')).toHaveTextContent('0 / 1 pts')
  expect(screen.getByTestId('review-q-q3-essay')).toHaveTextContent('Le tri fusion est stable.')
  expect(screen.getByTestId('review-q-q3-earned')).toHaveTextContent('Non corrigée · sur 5 pts')
  expect(screen.getByTestId('review-q-q3-guidance-text')).toHaveTextContent('Stabilité.')
  // The way to every attempt's answer to this question (M5-T04c), opened on this attempt; not on an auto-graded one.
  expect(screen.getByTestId('review-q-q3-grade-all')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1/questions/q3/grade?attempt=a1')
  expect(screen.queryByTestId('review-q-q1-grade-all')).toBeNull()
  expect(await screen.findByTestId('review-q-q4-code-block')).toHaveTextContent('return sorted(t)')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // Out of range: said before any request.
  fireEvent.change(screen.getByTestId('review-q-q3-grade-points'), { target: { value: '6' } })
  fireEvent.click(screen.getByTestId('review-q-q3-grade-save'))
  expect(screen.getByTestId('review-q-q3-grade-points-error')).toHaveTextContent('Des points de 0')
  expect(calls(`PUT ${API}/grades/q3`)).toHaveLength(0)
  fireEvent.change(screen.getByTestId('review-q-q3-grade-points'), { target: { value: '4,5' } })
  fireEvent.change(screen.getByTestId('review-q-q3-grade-comment'), { target: { value: 'Bien.' } })
  fireEvent.click(screen.getByTestId('review-q-q3-grade-save'))
  await waitFor(() => expect(screen.getByTestId('review-q-q3-earned')).toHaveTextContent('4,5 / 5 pts'))
  expect(JSON.parse(String(calls(`PUT ${API}/grades/q3`)[0]![1]!.body))).toEqual({ points: 4.5, comment: 'Bien.' })
  expect(screen.getByTestId('review-q-q3-grade-at')).toBeInTheDocument()
  expect(screen.getByTestId('review-state')).toHaveTextContent('À corriger')

  fireEvent.change(screen.getByTestId('review-q-q4-grade-points'), { target: { value: '5' } })
  fireEvent.click(screen.getByTestId('review-q-q4-grade-save'))
  expect(await screen.findByText('Note enregistrée : la copie est entièrement corrigée.')).toBeInTheDocument()
  expect(screen.getByTestId('review-state')).toHaveTextContent('Remis')
  expect(screen.getByTestId('review-score')).toHaveTextContent('12,5 / 14 points')
})

test('an archived class shows the attempt, its grading closed', async () => {
  backend(true)
  renderApp(URL_)
  expect(await screen.findByTestId('review-q-q3-essay')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('review-q-q3-grade-save')).toBeDisabled())
  expect(screen.getByTestId('review-q-q3-grade-points')).toBeDisabled()
})

test('an attempt of another class is missing', async () => {
  fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }), [`GET ${API}`]: () => apiError(404, 'not_found') } })
  renderApp(URL_)
  expect(await screen.findByTestId('review-missing')).toBeInTheDocument()
})

test('the review keys exist in both languages', () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('review.') || k === 'progress.grade' || k === 'progress.review')
  expect(keys(ar)).toEqual(keys(fr))
  expect(keys(fr).length).toBeGreaterThan(20)
})

test('a drawn question says which draw it came from, a hand-picked one says nothing (M10-T01c)', async () => {
  backend(false, {
    ...REVIEW,
    questions: REVIEW.questions.map((q) => (q.question_id === 'q2' ? { ...q, pool_title: 'Structures' } : q.question_id === 'q1' ? { ...q, pool_title: '' } : q)),
  })
  const r = renderApp(URL_)
  expect(await screen.findByTestId('review-q-q2-pool')).toHaveTextContent('Tirage : Structures')
  expect(screen.getByTestId('review-q-q1-pool')).toHaveTextContent(/^Tirage$/)
  expect(screen.queryByTestId('review-q-q3-pool')).toBeNull()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('matching and ordering as the professor reads them (M10-T02b): pairs with the right response, ordering marked by neighbouring pairs, the hint', async () => {
  backend(false, {
    ...REVIEW,
    questions: [
      { question_id: 'm1', position: 0, kind: 'matching', prompt_md: 'Associez.', points: 2, data: { premises: [{ id: 'p1', text: 'Rabat' }, { id: 'p2', text: 'Tunis' }], responses: [{ id: 'r1', text: 'Maroc' }, { id: 'r2', text: 'Tunisie' }, { id: 'r3', text: 'Libye' }] }, key: { pairs: { p1: 'r1', p2: 'r2' } }, answer: { p1: 'r1', p2: 'r3' }, earned: 1, grade: null, pool_title: null },
      { question_id: 'o1', position: 1, kind: 'ordering', prompt_md: 'Classez.', points: 4, data: { items: ['a', 'b', 'c', 'd', 'e'].map((x) => ({ id: x, text: x.toUpperCase() })) }, key: { order: ['a', 'b', 'c', 'd', 'e'] }, answer: ['e', 'a', 'b', 'c', 'd'], earned: 3, grade: null, pool_title: null },
    ],
  })
  const r = renderApp(URL_)
  expect(await screen.findByTestId('review-q-m1-match-0-mark')).toHaveTextContent('Juste')
  expect(screen.getByTestId('review-q-m1-match-0-text')).toHaveTextContent('Rabat')
  expect(screen.getByTestId('review-q-m1-match-1-mark')).toHaveTextContent('Faux')
  expect(screen.getByTestId('review-q-m1-match-1-expected')).toHaveTextContent('Tunisie')
  const o = 'review-q-o1-order-given'
  // The last of five moved to the front: 3 of 4 neighbouring pairs kept; the first item has no mark.
  expect(screen.queryByTestId(`${o}-0-mark`)).toBeNull()
  expect([1, 2, 3, 4].map((i) => screen.getByTestId(`${o}-${i}-mark`).textContent)).toEqual([
    'Ne suit pas le précédent',
    'Suit bien le précédent',
    'Suit bien le précédent',
    'Suit bien le précédent',
  ])
  expect(screen.getByTestId('review-q-o1-order-hint')).toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('a cloze as the professor reads it (M10-T03b): each blank with its answer, a word and an icon, the accepted answers or the right option', async () => {
  backend(false, {
    ...REVIEW,
    questions: [
      {
        question_id: 'z1', position: 0, kind: 'cloze', prompt_md: 'Capitale {{1}}, ville {{2}}, pays {{3}}.', points: 3,
        data: {
          cloze: [
            { kind: 'text' },
            { kind: 'list', options: [{ id: 'o1', text: 'Fès' }, { id: 'o2', text: 'Rabat' }] },
            { kind: 'text' },
          ],
        },
        key: { cloze: [{ accepted: ['Rabat', 'الرباط'] }, { correct: 'o2' }, { accepted: ['Maroc'] }] },
        answer: ['الرِّباط', 'o1', ''], earned: 1, grade: null, pool_title: null,
      },
    ],
  })
  const r = renderApp(URL_)
  const id = 'review-q-z1-cloze'
  // A typed answer right once normalized (diacritics ignored), as the server scores it.
  expect(await screen.findByTestId(`${id}-1-mark`)).toHaveTextContent('Juste')
  expect(screen.getByTestId(`${id}-1-mark-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${id}-1-given`)).toHaveTextContent('Trou 1 : الرِّباط')
  expect(screen.getByTestId(`${id}-1-expected`)).toHaveTextContent('Rabat / الرباط')
  expect(screen.getByTestId(`${id}-2-mark`)).toHaveTextContent('Faux')
  expect(screen.getByTestId(`${id}-2-given`)).toHaveTextContent('Fès')
  expect(screen.getByTestId(`${id}-2-expected`)).toHaveTextContent('Rabat')
  // An empty blank shows a dash and counts wrong.
  expect(screen.getByTestId(`${id}-3-given`)).toHaveTextContent('Trou 3 : —')
  expect(screen.getByTestId(`${id}-3-mark`)).toHaveTextContent('Faux')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})
