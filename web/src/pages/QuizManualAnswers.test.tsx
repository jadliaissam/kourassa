import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import type { Attempt } from '../auth/student-quizzes-api'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import type { MockSocket } from '../test/mockSocket'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// Essay and code answers (M5-T01b): typed in the quiz screen, saved like
// any answer; an essay over its word limit stays, marked, and is not sent;
// code is typed left to right with a highlighted preview, never run; the
// class page says "En attente de correction" until the professor grades it.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const NOW = new Date(Date.now() + 60_000).toISOString()

const ATTEMPT: Attempt = {
  id: 'a1', quiz_id: 'z1', class_id: 'k1', title: 'Quiz 1', attempt_no: 1, max_attempts: 1, state: 'in_progress', navigation: 'free',
  started_at: NOW, deadline_at: new Date(Date.now() + 3_600_000).toISOString(), submitted_at: null, server_time: new Date().toISOString(), answers: [],
  questions: [
    { question_id: 'q1', position: 0, kind: 'essay', prompt_md: 'Comparez les tris.', points: 4, max_words: 5 },
    { question_id: 'q2', position: 1, kind: 'code', prompt_md: 'Écrivez tri().', points: 5, language: 'python' },
  ],
}

function backend(results: unknown[] = []) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/attempts/a1': () => json(200, { attempt: ATTEMPT }),
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: NOW } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [], server_time: NOW }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
}

const saves = (s: MockSocket) => s.sent.filter((m) => m.type === 'attempt.answer_save')

test('an essay counts its words; over the limit it is kept, marked and not sent', async () => {
  backend()
  const r = renderApp('/home/attempts/a1')
  const text = await screen.findByTestId('attempt-answer-essay-text')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  expect(screen.getByTestId('attempt-answer-essay-count')).toHaveTextContent('0 mot sur 5')
  fireEvent.change(text, { target: { value: 'Le tri fusion est stable.' } })
  expect(screen.getByTestId('attempt-answer-essay-count')).toHaveTextContent('5 mots sur 5')
  expect(saves(r.sockets.last).map((m) => m.data)).toEqual([{ attempt_id: 'a1', question_id: 'q1', rev: 1, answer: 'Le tri fusion est stable.' }])
  // Six words: shown, marked, not sent.
  fireEvent.change(text, { target: { value: 'Le tri fusion est très stable.' } })
  expect(text).toHaveValue('Le tri fusion est très stable.')
  expect(text).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByTestId('attempt-answer-essay-text-error')).toHaveTextContent('Au-delà de la limite')
  expect(saves(r.sockets.last)).toHaveLength(1)
  // Spaces are counted as the server counts them: a NEL separates two words.
  fireEvent.change(text, { target: { value: 'un\u0085deux' } })
  expect(screen.getByTestId('attempt-answer-essay-count')).toHaveTextContent('2 mots sur 5')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('code is typed left to right without spelling, previewed highlighted, saved as text', async () => {
  backend()
  const r = renderApp('/home/attempts/a1')
  await screen.findByTestId('attempt-answer-essay-text')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  fireEvent.click(screen.getByTestId('attempt-next'))
  const code = await screen.findByTestId('attempt-answer-code-text')
  expect(code).toHaveAttribute('dir', 'ltr')
  expect(code).toHaveAttribute('spellcheck', 'false')
  expect(screen.queryByTestId('attempt-answer-code-preview')).not.toBeInTheDocument()
  const src = 'def tri(t):\n    return sorted(t)  # ``` dans un commentaire\n'
  fireEvent.change(code, { target: { value: src } })
  expect(saves(r.sockets.last).at(-1)!.data).toEqual({ attempt_id: 'a1', question_id: 'q2', rev: 1, answer: src })
  // The preview, once opened, renders the code as a code block (a fence longer than its backticks).
  expect(screen.queryByTestId('attempt-answer-code-preview-code')).not.toBeInTheDocument()
  const details = screen.getByTestId('attempt-answer-code-preview') as HTMLDetailsElement
  details.open = true
  fireEvent(details, new Event('toggle'))
  expect(await screen.findByTestId('attempt-answer-code-preview-code')).toHaveTextContent('return sorted(t)')
  expect(screen.getByTestId('attempt-answer-code-preview-code').querySelector('code')).not.toBeNull()
  expectEveryElementHasTestId(r.container)
})

test('the class page: a quiz waiting for its grading says so, never a score', async () => {
  backend([{ quiz_id: 'z1', title: 'Quiz 1', attempts: 0, grading: 1, released: true, score: null, override: null, excused: false, scale: 20, scoring_policy: 'best', submitted_at: NOW }])
  renderApp('/home/classes/k1?tab=quizzes')
  expect(await screen.findByTestId('student-result-z1-grading')).toHaveTextContent('En attente de correction')
  expect(screen.queryByTestId('student-result-z1-score')).not.toBeInTheDocument()
})

test('the new keys exist in both languages', () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => ['take.grading', 'take.yourCode', 'take.codeHint', 'take.codePreview', 'take.wordsOf', 'take.overWords', 'progress.state.grading', 'details.attemptState.grading'].includes(k))
  expect(keys(ar)).toEqual(keys(fr))
  expect(keys(fr)).toHaveLength(8)
})
