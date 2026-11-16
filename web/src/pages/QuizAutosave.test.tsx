import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Attempt } from '../auth/student-quizzes-api'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import type { MockSocket } from '../test/mockSocket'

// Saving answers (M3-T08): each change goes out over the socket with the
// next revision; the bar says when it is saved; a reload during an outage
// sends the unsaved answers again; a resume starts from the server's
// answers; the submit waits for every save.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const NOW = new Date(Date.now() + 60_000).toISOString()

const attemptOf = (patch: Partial<Attempt> = {}): Attempt => ({
  id: 'a1',
  quiz_id: 'z1',
  class_id: 'k1',
  title: 'Quiz 1',
  attempt_no: 1,
  max_attempts: 1,
  state: 'in_progress',
  navigation: 'free',
  started_at: NOW,
  deadline_at: new Date(Date.now() + 3_600_000).toISOString(),
  submitted_at: null,
  server_time: new Date().toISOString(),
  answers: [],
  questions: [
    { question_id: 'q1', position: 0, kind: 'single', prompt_md: 'Complexité ?', points: 1, choices: [{ id: 'c1', text: 'O(n)' }, { id: 'c2', text: 'O(n log n)' }] },
    { question_id: 'q2', position: 1, kind: 'short_text', prompt_md: 'Un tri en place ?', points: 1 },
  ],
  ...patch,
})

function backend(attempt: Attempt, submit: () => Response = () => json(200, { attempt: { ...attempt, state: 'submitted', submitted_at: NOW, answers: [] } })) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/attempts/a1': () => json(200, { attempt }),
      'POST /app/attempts/a1/submit': submit,
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: NOW } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [], server_time: NOW }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
}

const saves = (s: MockSocket) => s.sent.filter((m) => m.type === 'attempt.answer_save')
const ack = (s: MockSocket, id: string, data: unknown) =>
  act(async () => {
    s.receive({ type: 'ack', id, ok: true, data })
    await Promise.resolve()
  })

beforeEach(() => sessionStorage.clear())

test('a change is saved over the socket with its revision; the bar says when it is saved', async () => {
  backend(attemptOf())
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  expect(screen.getByTestId('attempt-save-state')).toHaveTextContent('Enregistré')

  fireEvent.click(screen.getByTestId('attempt-answer-choice-c1-input'))
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c2-input'))
  expect(screen.getByTestId('attempt-save-state')).toHaveTextContent('Pas encore enregistré')
  // One save per question in flight: rev 2 waits for rev 1's ack.
  expect(saves(r.sockets.last).map((m) => m.data)).toEqual([{ attempt_id: 'a1', question_id: 'q1', rev: 1, answer: 'c1' }])
  await ack(r.sockets.last, saves(r.sockets.last)[0]!.id, { question_id: 'q1', rev: 1 })
  expect(screen.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saving')
  expect(saves(r.sockets.last)[1]!.data).toEqual({ attempt_id: 'a1', question_id: 'q1', rev: 2, answer: 'c2' })
  await ack(r.sockets.last, saves(r.sockets.last)[1]!.id, { question_id: 'q1', rev: 2 })
  expect(screen.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
})

test('a reload during an outage loses nothing: the unsaved answers go out again with their revision', async () => {
  backend(attemptOf())
  const first = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  // Offline: the socket never connects.
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c2-input'))
  fireEvent.click(screen.getByTestId('attempt-map-2'))
  fireEvent.change(await screen.findByTestId('attempt-answer-text'), { target: { value: 'rapide' } })
  expect(saves(first.sockets.sockets[0]!)).toHaveLength(0)
  expect(screen.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saving')
  cleanup()

  // The reload: the server has nothing, this tab has both.
  backend(attemptOf())
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  expect(screen.getByTestId('attempt-answer-text')).toHaveValue('rapide')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  await waitFor(() => expect(saves(r.sockets.last)).toHaveLength(2))
  const data = saves(r.sockets.last).map((m) => m.data)
  expect(data).toContainEqual({ attempt_id: 'a1', question_id: 'q1', rev: 1, answer: 'c2' })
  expect(data).toContainEqual({ attempt_id: 'a1', question_id: 'q2', rev: 1, answer: 'rapide' })
  for (const m of saves(r.sockets.last)) await ack(r.sockets.last, m.id, m.data)
  expect(screen.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
})

test('a resume on another device starts from the server’s answers', async () => {
  backend(attemptOf({ answers: [{ question_id: 'q1', rev: 4, answer: 'c2' }] }))
  const r = renderApp('/home/attempts/a1')
  expect(await screen.findByTestId('attempt-answer-choice-c2-input')).toBeChecked()
  expect(screen.getByTestId('attempt-map-1')).toHaveAttribute('aria-label', 'Question 1, répondue')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  // Nothing to send again; the next change is rev 5.
  expect(saves(r.sockets.last)).toHaveLength(0)
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c1-input'))
  expect(saves(r.sockets.last)[0]!.data).toMatchObject({ question_id: 'q1', rev: 5, answer: 'c1' })
})

test('sequential: a resume opens at the last answered question', async () => {
  backend(attemptOf({ navigation: 'sequential', answers: [{ question_id: 'q2', rev: 1, answer: 'rapide' }] }))
  renderApp('/home/attempts/a1')
  expect(await screen.findByTestId('attempt-question-title')).toHaveTextContent('Question 2 / 2')
})

test('the submit waits for the saves, sends the revisions, then goes back to the class', async () => {
  let calls = 0
  const { calls: requests } = backend(attemptOf(), () => {
    calls++
    // The first time, the server is behind: it says so, and the client tries again.
    return calls === 1 ? apiError(409, 'unsaved_answers') : json(200, { attempt: { ...attemptOf(), state: 'submitted', submitted_at: NOW, answers: [] } })
  })
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c2-input'))
  fireEvent.click(screen.getByTestId('attempt-finish-early'))
  const modal = await screen.findByTestId('attempt-confirm')
  expect(within(modal).getByTestId('attempt-confirm-unsaved')).toBeInTheDocument()
  fireEvent.click(within(modal).getByTestId('attempt-confirm-submit'))
  // Not sent while an answer waits for its ack.
  await new Promise((resolve) => setTimeout(resolve, 20))
  expect(requests('POST /app/attempts/a1/submit')).toHaveLength(0)
  const m = saves(r.sockets.last)[0]!
  await ack(r.sockets.last, m.id, { question_id: 'q1', rev: 1 })
  await waitFor(() => expect(requests('POST /app/attempts/a1/submit')).toHaveLength(2))
  const [, init] = requests('POST /app/attempts/a1/submit')[1]!
  expect(JSON.parse(String(init?.body))).toEqual({ revs: { q1: 1 } })
  expect(await screen.findByText('Tentative remise.')).toBeInTheDocument()
  await waitFor(() => expect(r.app.router.state.location.pathname).toBe('/home/classes/k1'))
  expect(sessionStorage.getItem('kourassa.attempt.a1')).toBeNull()
})

test('a save refused because the attempt is closed locks the screen', async () => {
  backend(attemptOf())
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c1-input'))
  const m = saves(r.sockets.last)[0]!
  act(() => r.sockets.last.receive({ type: 'ack', id: m.id, ok: false, error: { code: 'attempt_closed', message: 'closed' } }))
  expect(await screen.findByTestId('attempt-over')).toBeInTheDocument()
  expect(screen.getByTestId('attempt-answer-choice-c2-input')).toBeDisabled()
})

test('typing while offline costs one save, not one per key', async () => {
  backend(attemptOf())
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  fireEvent.click(screen.getByTestId('attempt-map-2'))
  const input = await screen.findByTestId('attempt-answer-text')
  for (const v of ['r', 'ra', 'rap', 'rapi', 'rapide']) fireEvent.change(input, { target: { value: v } })
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  await waitFor(() => expect(saves(r.sockets.last)).toHaveLength(1))
  await ack(r.sockets.last, saves(r.sockets.last)[0]!.id, { question_id: 'q2', rev: 1 })
  // Then the latest only.
  expect(saves(r.sockets.last)).toHaveLength(2)
  expect(saves(r.sockets.last)[1]!.data).toMatchObject({ rev: 5, answer: 'rapide' })
})

test('a later revision stored by another device: this tab’s answer goes again above it', async () => {
  backend(attemptOf())
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c1-input'))
  await ack(r.sockets.last, saves(r.sockets.last)[0]!.id, { question_id: 'q1', rev: 4 })
  expect(screen.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saving')
  expect(saves(r.sockets.last)[1]!.data).toMatchObject({ question_id: 'q1', rev: 5, answer: 'c1' })
  await ack(r.sockets.last, saves(r.sockets.last)[1]!.id, { question_id: 'q1', rev: 5 })
  expect(screen.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
})

test('a save refused for good puts the server’s answer back, and the submit goes through', async () => {
  let reads = 0
  const { calls } = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/attempts/a1': () => {
        reads++
        return json(200, { attempt: attemptOf({ answers: reads > 1 ? [{ question_id: 'q1', rev: 3, answer: 'c2' }] : [] }) })
      },
      'POST /app/attempts/a1/submit': () => json(200, { attempt: { ...attemptOf(), state: 'submitted', submitted_at: NOW } }),
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: NOW } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [], server_time: NOW }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c1-input'))
  const m = saves(r.sockets.last)[0]!
  act(() => r.sockets.last.receive({ type: 'ack', id: m.id, ok: false, error: { code: 'sequential_locked', message: 'locked' } }))
  expect(await screen.findByTestId('attempt-save-refused')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('attempt-answer-choice-c2-input')).toBeChecked())
  expect(screen.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
  fireEvent.click(screen.getByTestId('attempt-finish-early'))
  fireEvent.click(within(await screen.findByTestId('attempt-confirm')).getByTestId('attempt-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/attempts/a1/submit')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/attempts/a1/submit')[0]![1]?.body))).toEqual({ revs: { q1: 3 } })
})

test('a save that failed on the server is tried again', async () => {
  backend(attemptOf())
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-question-title')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  fireEvent.click(screen.getByTestId('attempt-answer-choice-c1-input'))
  const m = saves(r.sockets.last)[0]!
  act(() => r.sockets.last.receive({ type: 'ack', id: m.id, ok: false, error: { code: 'internal', message: 'db' } }))
  await waitFor(() => expect(saves(r.sockets.last)).toHaveLength(2), { timeout: 3_000 })
  expect(saves(r.sockets.last)[1]!.data).toMatchObject({ rev: 1, answer: 'c1' })
})
