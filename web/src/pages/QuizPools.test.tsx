import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { layoutOf, layoutProblem, perAttempt, pickOf, poolAdvice, requestOf, totalPoints, type PoolEntry } from '../workspace/quiz-layout'
import type { LayoutEntry, Quiz, QuizItem } from '../workspace/quizzes-api'

// Draws in the quiz builder (M10-T01c): a draw added to the layout, its
// candidates picked from the bank, the advice, the checks before the
// request, the layout saved whole and in order, and the locked state.

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const BANK = [
  { id: 'qa', kind: 'single', excerpt: 'Complexité du tri fusion ?', points: 2, tags: ['Tris'], updated_at: '' },
  { id: 'qb', kind: 'true_false', excerpt: 'Un tas est complet.', points: 1, tags: ['Structures'], updated_at: '' },
  { id: 'qc', kind: 'numeric', excerpt: 'log2(1024) ?', points: 1, tags: ['Tris'], updated_at: '' },
  { id: 'qd', kind: 'essay', excerpt: 'Discutez la stabilité.', points: 4, tags: ['Essais'], updated_at: '' },
  { id: 'qe', kind: 'single', excerpt: 'Le tri rapide est-il stable ?', points: 1, tags: ['Tris'], updated_at: '' },
  { id: 'qf', kind: 'single', excerpt: 'Le tri par tas ?', points: 1, tags: ['Tris'], updated_at: '' },
] as const

const item = (id: string, points: number, position: number): QuizItem => {
  const b = BANK.find((x) => x.id === id)!
  return { question_id: id, kind: b.kind, excerpt: b.excerpt, tags: [...b.tags], points, position, has_rubric: false }
}

const quizOf = (over: Partial<Quiz> = {}): Quiz => ({
  id: 'z1', title: 'Quiz 1', state: 'draft', category_id: null, opens_at: null, closes_at: null, time_limit_minutes: null, max_attempts: 1, questions: 0,
  max_points: 0, updated_at: '', scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0, published_at: null,
  review_mode: 'score', show_rubric: false, items: [], pools: [], extensions: [], ...over,
})

function backend(start: Quiz) {
  let quiz = start
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [] }),
      'GET /app/classes/k/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/classes/k/quizzes/z1': () => json(200, { quiz }),
      'GET /app/classes/k/quizzes/z1/progress': () => json(200, { students: [], server_time: '2026-04-06T12:00:00Z' }),
      'GET /app/courses/c1/questions': (_init, url) => {
        const tag = url.searchParams.get('tag')
        return json(200, { questions: BANK.filter((q) => !tag || (q.tags as readonly string[]).includes(tag)), tags: ['Essais', 'Structures', 'Tris'] })
      },
      'PUT /app/classes/k/quizzes/z1/items': (init) => {
        const { items } = JSON.parse(String(init!.body)) as { items: LayoutEntry[] }
        const next: Quiz = { ...quiz, items: [], pools: [] }
        let k = 0
        let picks = 0
        let max = 0
        for (const e of items) {
          if ('pool' in e) {
            next.pools.push({
              id: `p${k}`, title: e.pool.title, pick_count: e.pool.pick_count, points: e.pool.points, position: k,
              questions: e.pool.question_ids.map((id) => item(id, e.pool.points, 0)),
            })
            picks += e.pool.pick_count
            max += e.pool.pick_count * e.pool.points
          } else {
            next.items.push(item(e.question_id, e.points, k))
            picks++
            max += e.points
          }
          k++
        }
        next.questions = picks
        next.max_points = max
        quiz = next
        return json(200, { quiz })
      },
    },
  })
}

const body = (call: Parameters<typeof fetch> | undefined) => JSON.parse(String(call![1]!.body)) as Record<string, unknown>

test('a draw is added, filled with a tag, checked before the request and saved after the items, in order', async () => {
  const { calls } = backend(quizOf({ items: [item('qb', 1, 0)], questions: 1, max_points: 1 }))
  const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
  expect(await screen.findByTestId('quiz-item-0')).toBeInTheDocument()
  expect(screen.getByTestId('quiz-total')).toHaveTextContent('Total : 1 pts, 1 question par tentative')
  fireEvent.click(screen.getByTestId('quiz-pool-add'))
  expect(screen.getByTestId('quiz-pool-0')).toBeInTheDocument()
  expect(screen.getByTestId('quiz-pool-0-error')).toHaveTextContent('Un tirage a besoin de questions candidates.')
  expect(screen.getByTestId('quiz-questions-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('quiz-pool-0-title'), { target: { value: 'Tris' } })
  fireEvent.click(screen.getByTestId('quiz-pool-0-picker-toggle'))
  // A question already in the quiz is not offered to the draw.
  expect(await screen.findByTestId('quiz-pool-0-bank-q-qa-add')).toBeInTheDocument()
  expect(screen.queryByTestId('quiz-pool-0-bank-q-qb')).not.toBeInTheDocument()
  expect(screen.getByTestId('quiz-pool-0-add-tag')).toBeDisabled()
  // One by hand, then every question of a tag (the first one is not added twice).
  fireEvent.click(screen.getByTestId('quiz-pool-0-bank-q-qd-add'))
  expect(screen.getByTestId('quiz-pool-0-candidates')).toHaveTextContent('Discutez la stabilité.')
  fireEvent.change(screen.getByTestId('quiz-pool-0-bank-tag'), { target: { value: 'Tris' } })
  await waitFor(() => expect(screen.queryByTestId('quiz-pool-0-bank-q-qd')).not.toBeInTheDocument())
  fireEvent.click(screen.getByTestId('quiz-pool-0-add-tag'))
  expect(await screen.findByText('4 questions du tag « Tris » ajoutées.')).toBeInTheDocument()
  expect(screen.getByTestId('quiz-pool-0-among')).toHaveTextContent('question parmi 5')
  // The main picker does not offer the draw's candidates either.
  expect(screen.queryByTestId('quiz-bank-q-qa')).not.toBeInTheDocument()
  // Drawing 3 of 5: the advice. 6 of 5: named before any request. 2 of 5: 5 candidates are twice enough, no advice.
  fireEvent.change(screen.getByTestId('quiz-pool-0-pick'), { target: { value: '3' } })
  expect(screen.getByTestId('quiz-pool-0-advice')).toHaveTextContent('Conseil : au moins deux fois plus de questions que le tirage')
  expect(screen.getByTestId('quiz-pool-0-among')).toHaveTextContent('questions parmi 5')
  fireEvent.change(screen.getByTestId('quiz-pool-0-pick'), { target: { value: '6' } })
  expect(screen.getByTestId('quiz-pool-0-error')).toHaveTextContent('Tirez de 1 à 5 questions')
  expect(screen.getByTestId('quiz-pool-0-pick')).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByTestId('quiz-questions-save')).toBeDisabled()
  expect(calls('PUT /app/classes/k/quizzes/z1/items')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('quiz-pool-0-pick'), { target: { value: '2' } })
  fireEvent.change(screen.getByTestId('quiz-pool-0-points'), { target: { value: '1,5' } })
  expect(screen.queryByTestId('quiz-pool-0-advice')).not.toBeInTheDocument()
  expect(screen.queryByTestId('quiz-pool-0-error')).not.toBeInTheDocument()
  // 1 + 2 × 1.5, over 3 questions per attempt.
  expect(screen.getByTestId('quiz-total')).toHaveTextContent('Total : 4 pts, 3 questions par tentative')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('quiz-questions-save'))
  expect(await screen.findByText('Questions enregistrées.')).toBeInTheDocument()
  expect(body(calls('PUT /app/classes/k/quizzes/z1/items')[0])).toEqual({
    items: [
      { question_id: 'qb', points: 1 },
      { pool: { title: 'Tris', pick_count: 2, points: 1.5, question_ids: ['qd', 'qa', 'qc', 'qe', 'qf'] } },
    ],
  })
  // The stored layout is shown again, in the same order; the header counts what an attempt holds.
  await waitFor(() => expect(screen.getByTestId('quiz-pool-0-title')).toHaveValue('Tris'))
  expect(screen.getByTestId('quiz-header-meta-0')).toHaveTextContent('3 questions · 4 pts')
  expect(screen.getByTestId('quiz-questions-save')).toBeDisabled()
  // The bank is read without the retired ones.
  expect(calls('GET /app/courses/c1/questions').every((c) => !String(c[0]).includes('retired'))).toBe(true)
})

test('a stored layout is shown in order, kept whole when a draw moves, and its essay candidates are graded', async () => {
  const { calls } = backend(
    quizOf({
      questions: 5,
      max_points: 7.5,
      items: [item('qa', 2, 0), item('qb', 1, 2)],
      pools: [
        {
          id: 'p1', title: 'Rédaction', pick_count: 3, points: 1.5, position: 1,
          questions: [item('qc', 1.5, 0), item('qd', 1.5, 1), item('qe', 1.5, 2), item('qf', 1.5, 3)],
        },
      ],
    }),
  )
  const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
  const list = await screen.findByTestId('quiz-questions-list')
  expect([...list.children].map((li) => li.getAttribute('data-testid'))).toEqual(['quiz-item-0', 'quiz-pool-0', 'quiz-item-1'])
  expect(screen.getByTestId('quiz-pool-0-title')).toHaveValue('Rédaction')
  expect(screen.getByTestId('quiz-pool-0-pick')).toHaveValue('3')
  expect(screen.getByTestId('quiz-pool-0-points')).toHaveValue('1.5')
  expect(screen.getByTestId('quiz-pool-0-among')).toHaveTextContent('questions parmi 4')
  expect(screen.getByTestId('quiz-pool-0-advice')).toBeInTheDocument()
  expect(screen.getByTestId('quiz-total')).toHaveTextContent('Total : 7,5 pts, 5 questions par tentative')
  // Its essay candidate has the speed grader's entry.
  expect(screen.getByTestId('quiz-pool-0-c-1-grade')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1/questions/qd/grade')
  expect(screen.queryByTestId('quiz-pool-0-c-0-grade')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // A candidate out, the draw down: the whole layout is sent, in the new order.
  fireEvent.click(screen.getByTestId('quiz-pool-0-c-3-remove'))
  expect(screen.getByTestId('quiz-pool-0-among')).toHaveTextContent('questions parmi 3')
  fireEvent.click(screen.getByTestId('quiz-pool-0-down'))
  expect(screen.getByTestId('quiz-pool-0-down')).toBeDisabled()
  fireEvent.click(screen.getByTestId('quiz-questions-save'))
  await screen.findByText('Questions enregistrées.')
  expect(body(calls('PUT /app/classes/k/quizzes/z1/items')[0])).toEqual({
    items: [
      { question_id: 'qa', points: 2 },
      { question_id: 'qb', points: 1 },
      { pool: { title: 'Rédaction', pick_count: 3, points: 1.5, question_ids: ['qc', 'qd', 'qe'] } },
    ],
  })
  // Removing the draw is part of the same save.
  fireEvent.click(screen.getByTestId('quiz-pool-0-remove'))
  expect(screen.queryByTestId('quiz-pool-0')).not.toBeInTheDocument()
  expect(screen.getByTestId('quiz-total')).toHaveTextContent('Total : 3 pts, 2 questions par tentative')
})

test('once the quiz is open its draws are locked like its questions', async () => {
  backend(
    quizOf({
      state: 'open', questions: 3, max_points: 3, items: [item('qb', 1, 0)],
      pools: [{ id: 'p1', title: 'Tris', pick_count: 2, points: 1, position: 1, questions: [item('qa', 1, 0), item('qc', 1, 1), item('qe', 1, 2), item('qf', 1, 3)] }],
    }),
  )
  const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
  // An open quiz is its results screen (UX8-T04): its questions are in the "Questions" tab, read only.
  fireEvent.click(await screen.findByTestId('qres-tabs-tab-questions'))
  expect(await screen.findByTestId('quiz-pool-0')).toBeInTheDocument()
  for (const f of ['title', 'pick', 'points']) expect(screen.getByTestId(`quiz-pool-0-${f}`)).toBeDisabled()
  for (const gone of ['quiz-pool-add', 'quiz-pool-0-up', 'quiz-pool-0-down', 'quiz-pool-0-remove', 'quiz-pool-0-c-0-remove', 'quiz-pool-0-picker-toggle', 'quiz-questions-save']) {
    expect(screen.queryByTestId(gone)).not.toBeInTheDocument()
  }
  expect(screen.getByTestId('quiz-total')).toHaveTextContent('Total : 3 pts, 3 questions par tentative')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the layout helpers: order by position, the checks, and the body sent', () => {
  const quiz = quizOf({
    items: [item('qa', 2, 0), item('qb', 1, 3)],
    pools: [{ id: 'p1', title: ' Tirage ', pick_count: 2, points: 1.5, position: 2, questions: [item('qc', 1.5, 0), item('qe', 1.5, 1), item('qf', 1.5, 2)] }],
  })
  const entries = layoutOf(quiz)
  expect(entries.map((e) => e.type)).toEqual(['item', 'pool', 'item'])
  expect(perAttempt(entries)).toBe(4)
  expect(totalPoints(entries)).toBe(6)
  expect(layoutProblem(entries)).toBeNull()
  expect(requestOf(entries)[1]).toEqual({ pool: { title: 'Tirage', pick_count: 2, points: 1.5, question_ids: ['qc', 'qe', 'qf'] } })
  const pool = entries[1] as PoolEntry
  expect(poolAdvice(pool)).toBe(true)
  expect(poolAdvice({ ...pool, pick: '1' })).toBe(false)
  expect(pickOf('٣')).toBe(3)
  expect(pickOf('0')).toBeNull()
  expect(pickOf('2,5')).toBeNull()
  expect(pickOf('101')).toBeNull()
  expect(layoutProblem([{ ...pool, pick: '4' }])).toBe('pool')
  expect(layoutProblem([{ ...pool, points: '0' }])).toBe('points')
  expect(layoutProblem([{ ...pool, title: 'x'.repeat(61) }])).toBe('pool')
  // Over 100 questions per attempt.
  expect(layoutProblem([{ ...pool, candidates: Array.from({ length: 101 }, (_, i) => ({ question_id: `x${i}`, kind: 'single' as const, excerpt: '' })), pick: '100' }, entries[0]!])).toBe('tooMany')
})
