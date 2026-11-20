import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { mergeRow, type ProgressRow } from '../workspace/quiz-progress-api'
import type { Quiz } from '../workspace/quizzes-api'

// The live progress panel (M3-T11): the students and their attempt, kept up
// to date by the staff channel; extra time on the spot; read again after a
// reconnect.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
// 09:30 UTC, 10:30 in Casablanca.
const NOW = '2026-04-06T09:30:00Z'
const QUIZ: Quiz = {
  id: 'z1', title: 'Quiz 1', state: 'open', category_id: null, opens_at: '2026-04-06T09:00:00Z', closes_at: '2026-04-06T11:00:00Z', time_limit_minutes: 20,
  max_attempts: 1, questions: 4, max_points: 4, updated_at: '', scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true,
  score_rounding: 0, published_at: '2026-04-05T10:00:00Z', review_mode: 'score', show_rubric: false, items: [], pools: [], extensions: [],
}
const AMAL: ProgressRow = {
  member_id: 'm1', name: 'Amal Idrissi', extension_minutes: 0, attempts_used: 1, attempt_id: 'a1', attempt_no: 1, state: 'in_progress',
  started_at: '2026-04-06T09:20:00Z', deadline_at: '2026-04-06T09:40:00Z', answered: 1, questions: 4,
}
const YASSINE: ProgressRow = { member_id: 'm2', name: 'Yassine Alami', extension_minutes: 0, attempts_used: 0, attempt_id: null, state: 'not_started' }

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date(NOW) }))
afterEach(() => vi.useRealTimers())

function backend() {
  let rows = [AMAL, YASSINE]
  return {
    set: (r: ProgressRow[]) => (rows = r),
    ...fakeApi({
      account: PROF,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
        'GET /app/classes/k': () => json(200, { class: CLASS }),
        'GET /app/classes/k/groups': () => json(200, { groups: [] }),
        'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [] }),
        'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
        'GET /app/courses/c1/questions': () => json(200, { questions: [], tags: [] }),
        'GET /app/classes/k/quizzes/z1': () => json(200, { quiz: QUIZ }),
        'GET /app/classes/k/quizzes/z1/progress': () => json(200, { students: rows, server_time: new Date().toISOString() }),
        'PUT /app/classes/k/quizzes/z1/extensions/*': () => {
          rows = rows.map((r) => (r.member_id === 'm1' ? { ...r, extension_minutes: 10, deadline_at: '2026-04-06T09:50:00Z' } : r))
          return json(200, { quiz: QUIZ })
        },
      },
    }),
  }
}

test('the time left counts down while rows are pushed every second', async () => {
  backend()
  const r = renderApp('/workspace/org-a/classes/k/quizzes/z1')
  expect(await screen.findByTestId('quiz-progress-m1-left')).toHaveTextContent(/^(10:00|9:5\d)$/)
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('quiz.progress_watch')).toBeDefined())
  const watch = r.sockets.last.lastSent('quiz.progress_watch')!
  act(() => r.sockets.last.receive({ type: 'ack', id: watch.id, ok: true, data: { quiz_id: 'z1' } }))
  await waitFor(() => expect(r.app.queryClient.isFetching({ queryKey: ['quiz-progress'] })).toBe(0))
  // 30 s of saves, one pushed row a second (a class answering): the clock
  // keeps running (it froze at the read's time before the fix).
  for (let i = 0; i < 30; i++) {
    await act(() => vi.advanceTimersByTimeAsync(1000))
    act(() => r.sockets.last.receive({ type: 'attempt.progress', topic: 'assessment:z1:staff', data: { member_id: 'm2', attempt_id: 'a2', attempt_no: 1, state: 'in_progress', answered: i % 4, questions: 4 } }))
  }
  await act(() => vi.advanceTimersByTimeAsync(1000))
  expect(screen.getByTestId('quiz-progress-m1-left')).toHaveTextContent(/^9:(2\d|3[01])$/)
})

test('the panel lists the students, follows the staff channel, gives extra time, and reads again after a reconnect', async () => {
  const b = backend()
  const r = renderApp('/workspace/org-a/classes/k/quizzes/z1')
  expect(await screen.findByTestId('quiz-progress-m1-name')).toHaveTextContent('Amal Idrissi')
  expect(screen.getByTestId('quiz-progress-m1-state')).toHaveTextContent('En cours')
  expect(screen.getByTestId('quiz-progress-m1-answered')).toHaveTextContent('1/4 réponses')
  expect(screen.getByTestId('quiz-progress-m1-left')).toHaveTextContent(/^(10:00|9:5\d)$/)
  expect(screen.getByTestId('quiz-progress-m2-state')).toHaveTextContent('Pas commencé')
  expect(screen.getByTestId('quiz-progress-counts')).toHaveTextContent('1 en cours · 0 remis · 1 pas commencé')

  // Online: the panel attaches to the staff channel.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('quiz.progress_watch')).toBeDefined())
  const watch = r.sockets.last.lastSent('quiz.progress_watch')!
  expect(watch.data).toEqual({ quiz_id: 'z1' })
  act(() => r.sockets.last.receive({ type: 'ack', id: watch.id, ok: true, data: { quiz_id: 'z1' } }))
  // Attached: the list is read again (what was pushed meanwhile is in it).
  await waitFor(() => expect(b.calls('GET /app/classes/k/quizzes/z1/progress')).toHaveLength(2))
  await waitFor(() => expect(r.app.queryClient.isFetching({ queryKey: ['quiz-progress'] })).toBe(0))

  // Pushed rows: a save, a start, a submit.
  act(() => r.sockets.last.receive({ type: 'attempt.progress', topic: 'assessment:z1:staff', data: { member_id: 'm1', attempt_id: 'a1', state: 'in_progress', answered: 3, questions: 4 } }))
  await waitFor(() => expect(screen.getByTestId('quiz-progress-m1-answered')).toHaveTextContent('3/4 réponses'))
  act(() =>
    r.sockets.last.receive({
      type: 'attempt.progress',
      topic: 'assessment:z1:staff',
      data: { member_id: 'm2', attempt_id: 'a2', attempt_no: 1, state: 'in_progress', answered: 0, questions: 4, deadline_at: '2026-04-06T09:50:00Z' },
    }),
  )
  await waitFor(() => expect(screen.getByTestId('quiz-progress-m2-state')).toHaveTextContent('En cours'))
  expect(screen.getByTestId('quiz-progress-m2-name')).toHaveTextContent('Yassine Alami')
  act(() => r.sockets.last.receive({ type: 'attempt.progress', topic: 'assessment:z1:staff', data: { member_id: 'm2', attempt_id: 'a2', state: 'scored' } }))
  await waitFor(() => expect(screen.getByTestId('quiz-progress-m2-state')).toHaveTextContent('Remis'))
  // Another quiz's channel: not this list.
  act(() => r.sockets.last.receive({ type: 'attempt.progress', topic: 'assessment:z9:staff', data: { member_id: 'm1', attempt_id: 'a9', state: 'in_progress', answered: 0, questions: 2 } }))
  await act(() => vi.advanceTimersByTimeAsync(50))
  expect(screen.getByTestId('quiz-progress-m1-answered')).toHaveTextContent('3/4 réponses')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // Extra time for Amal: +10.
  fireEvent.click(screen.getByTestId('quiz-progress-m1-extend'))
  const form = screen.getByTestId('quiz-progress-m1-extend-form')
  fireEvent.click(within(form).getByTestId('quiz-progress-m1-extend-10'))
  fireEvent.click(within(form).getByTestId('quiz-progress-m1-extend-submit'))
  expect(await screen.findByText('Amal Idrissi : 10 minutes de plus.')).toBeInTheDocument()
  const put = b.calls('PUT /app/classes/k/quizzes/z1/extensions/m1')
  expect(JSON.parse(String(put[0]![1]!.body))).toEqual({ minutes: 10 })
  await waitFor(() => expect(screen.getByTestId('quiz-progress-m1-extension')).toHaveTextContent('+10 min'))
  expect(screen.getByTestId('quiz-progress-m1-left')).toHaveTextContent(/^(20:00|19:5\d)$/)

  // A drop: a new connection attaches again and the list is read again.
  b.set([{ ...AMAL, answered: 4, extension_minutes: 10 }, { ...YASSINE, attempt_id: 'a2', state: 'scored', attempts_used: 1 }])
  const reads = b.calls('GET /app/classes/k/quizzes/z1/progress').length
  act(() => r.sockets.last.drop())
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(2), { timeout: 3_000 })
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('quiz.progress_watch')).toBeDefined())
  act(() => r.sockets.last.receive({ type: 'ack', id: r.sockets.last.lastSent('quiz.progress_watch')!.id, ok: true, data: {} }))
  await waitFor(() => expect(b.calls('GET /app/classes/k/quizzes/z1/progress').length).toBeGreaterThan(reads))
  await waitFor(() => expect(screen.getByTestId('quiz-progress-m1-answered')).toHaveTextContent('4/4 réponses'))
})

test('an attempt to grade links to its page (M5-T01c); a scored one to its copy', async () => {
  const b = backend()
  b.set([
    { ...AMAL, state: 'grading', submitted_at: '2026-04-06T09:35:00Z' },
    { ...YASSINE, attempt_id: 'a2', attempt_no: 1, state: 'scored', submitted_at: '2026-04-06T09:36:00Z' },
  ])
  renderApp('/workspace/org-a/classes/k/quizzes/z1')
  const grade = await screen.findByTestId('quiz-progress-m1-review')
  expect(grade).toHaveTextContent('Corriger')
  expect(grade).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1/attempts/a1')
  expect(screen.getByTestId('quiz-progress-m1-state')).toHaveTextContent('À corriger')
  expect(screen.getByTestId('quiz-progress-m2-review')).toHaveTextContent('Voir la copie')
})

test('a pushed row: a partial patch, a later attempt, and an older one scored late', () => {
  const list = { students: [{ ...AMAL, attempt_no: 2, attempt_id: 'a2', attempts_used: 2 }], server_time: NOW }
  // The professor's change: the deadline and the extension only.
  const moved = mergeRow(list, { member_id: 'm1', attempt_id: 'a2', deadline_at: '2026-04-06T09:45:00Z', extension_minutes: 5 })
  expect(moved.students[0]).toMatchObject({ state: 'in_progress', answered: 1, deadline_at: '2026-04-06T09:45:00Z', extension_minutes: 5, attempts_used: 2 })
  // The sweeper scoring attempt 1 after attempt 2 started: ignored.
  expect(mergeRow(list, { member_id: 'm1', attempt_id: 'a1', attempt_no: 1, state: 'scored', submitted_at: NOW }).students[0]).toEqual(list.students[0])
  // A deadline of another attempt than the one shown: ignored.
  expect(mergeRow(list, { member_id: 'm1', attempt_id: 'a1', deadline_at: NOW }).students[0]).toEqual(list.students[0])
  // A new attempt: shown, one more used.
  expect(mergeRow(list, { member_id: 'm1', attempt_id: 'a3', attempt_no: 3, state: 'in_progress', answered: 0, questions: 4 }).students[0]).toMatchObject({ attempt_id: 'a3', attempts_used: 3, answered: 0 })
  // A later attempt scored (its start missed): taken.
  expect(mergeRow(list, { member_id: 'm1', attempt_id: 'a3', attempt_no: 3, state: 'scored' }).students[0]).toMatchObject({ attempt_id: 'a3', state: 'scored' })
})
