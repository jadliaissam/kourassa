import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import type { MyLab } from '../auth/student-labs-api'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { patchMark, type Lab, type LabFeedback, type LabGrid, type LabSubmissionSummary } from '../workspace/labs-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// Quick feedback (M4-T05): the professor marks an answer OK or à refaire
// with a comment from the answer under the grid; the grid shows the mark
// (pushed too) until a newer version clears it; the student sees the mark
// live (a stored lab.feedback event reads the lab again), cleared by a new
// version.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const NOW = '2026-12-01T09:30:00Z'
const LAB: Lab = {
  id: 'l1', kind: 'normal', title: 'TP Jointures', state: 'open', session_id: null, session_status: null, session_at: null, opens_at: null, closes_at: null,
  exercises: 1, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [{ id: 'e1', position: 0, title: 'Ex', body_md: '', file: null, released_at: null, updated_at: '' }],
}
const cell = (id: string, member: string, rev: number, name: string, feedback: LabSubmissionSummary['feedback'] = null): LabSubmissionSummary => ({
  id, exercise_id: 'e1', member_id: member, name, rev, files: 0, updated_at: '2026-12-01T09:10:00Z', feedback,
})

test('the professor marks an answer; the grid shows marks, pushed too, until a newer version', async () => {
  let detail: LabFeedback | null = null
  const grid: LabGrid = {
    students: [{ member_id: 'm1', name: 'Amina Benali' }, { member_id: 'm2', name: 'Badr Alaoui' }],
    submissions: [cell('s1', 'm1', 1, 'Amina Benali'), cell('s2', 'm2', 1, 'Badr Alaoui')],
  }
  const b = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/labs': () => json(200, { labs: [LAB] }),
      'GET /app/classes/k/labs/l1': () => json(200, { lab: LAB }),
      'GET /app/classes/k/labs/l1/submissions': () => json(200, grid),
      'GET /app/classes/k/labs/l1/submissions/s2': () =>
        json(200, { submission: { ...cell('s2', 'm2', 1, 'Badr Alaoui'), revisions: [{ rev: 1, text_md: 'SELECT 1;', files: [], created_at: NOW }], feedback: detail } }),
      'PUT /app/classes/k/labs/l1/submissions/s2/feedback': (init) => {
        const body = JSON.parse(String(init?.body)) as { status: 'ok' | 'redo'; comment: string; rev: number }
        if (body.comment.length > 500) return apiError(400, 'invalid_comment')
        detail = { status: body.status, comment: body.comment, rev: body.rev, cleared: false, updated_at: NOW }
        return json(200, { feedback: detail })
      },
      'DELETE /app/classes/k/labs/l1/submissions/s2/feedback': () => {
        detail = null
        return json(200, { feedback: null })
      },
    },
  })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  fireEvent.click(await screen.findByTestId('lab-grid-cell-m2-e1-open'))
  const reads = b.calls('GET /app/classes/k/labs/l1/submissions').length
  expect(await screen.findByTestId('lab-answer-s2-feedback-status')).toHaveTextContent('Pas encore de retour.')
  expect(screen.queryByTestId('lab-answer-s2-feedback-remove')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // À refaire with a comment, on the version read.
  fireEvent.change(screen.getByTestId('lab-answer-s2-feedback-comment'), { target: { value: 'Il manque la jointure.' } })
  fireEvent.click(screen.getByTestId('lab-answer-s2-feedback-redo'))
  await waitFor(() => expect(b.calls('PUT /app/classes/k/labs/l1/submissions/s2/feedback')).toHaveLength(1))
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/labs/l1/submissions/s2/feedback')[0]![1]!.body))).toEqual({ status: 'redo', comment: 'Il manque la jointure.', rev: 1 })
  expect(await screen.findByTestId('lab-answer-s2-feedback-badge')).toHaveTextContent('À refaire')
  expect(screen.getByTestId('lab-answer-s2-feedback-comment')).toHaveValue('Il manque la jointure.')
  // The cell is patched without a read of the grid.
  expect(screen.getByTestId('lab-grid-cell-m2-e1-mark-badge')).toHaveTextContent('À refaire')
  expect(b.calls('GET /app/classes/k/labs/l1/submissions')).toHaveLength(reads)
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // Removed.
  fireEvent.click(screen.getByTestId('lab-answer-s2-feedback-remove'))
  await waitFor(() => expect(screen.queryByTestId('lab-grid-cell-m2-e1-mark')).not.toBeInTheDocument())
  expect(await screen.findByTestId('lab-answer-s2-feedback-status')).toHaveTextContent('Pas encore de retour.')

  // Pushed from another screen of the owner: Amina's cell marked OK.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
  act(() => r.sockets.last.receive({ type: 'ack', id: r.sockets.last.lastSent('lab.grid_watch')!.id, ok: true, data: { lab_id: 'l1' } }))
  await waitFor(() => expect(b.calls('GET /app/classes/k/labs/l1/submissions').length).toBeGreaterThanOrEqual(2))
  await waitFor(() => expect(r.app.queryClient.isFetching()).toBe(0))
  act(() => r.sockets.last.receive({ type: 'lab.feedback_set', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', exercise_id: 'e1', member_id: 'm1', submission_id: 's1', status: 'ok', rev: 1 } }))
  await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m1-e1-mark-badge')).toHaveTextContent('OK'))
  expect(screen.getByTestId('lab-grid-cell-m1-e1-open')).toHaveAccessibleName(/OK$/)
  // A newer version from Amina: the mark no longer holds.
  act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', exercise_id: 'e1', member_id: 'm1', submission_id: 's1', rev: 2 } }))
  await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m1-e1-rev')).toHaveTextContent('v2'))
  expect(screen.queryByTestId('lab-grid-cell-m1-e1-mark')).not.toBeInTheDocument()
})

test('patchMark sets one cell and keeps the others', () => {
  const g: LabGrid = { students: [], submissions: [cell('s1', 'm1', 1, 'A'), cell('s2', 'm2', 1, 'B')] }
  const next = patchMark(g, 's1', { status: 'ok', rev: 1 })
  expect(next.submissions[0]!.feedback).toEqual({ status: 'ok', rev: 1 })
  expect(next.submissions[1]).toBe(g.submissions[1])
  expect(patchMark(next, 's1', { status: 'ok', rev: 1 })).toBe(next)
  expect(patchMark(next, 's9', null)).toBe(next)
  expect(patchMark(next, 's1', null).submissions[0]!.feedback).toBeNull()
})

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const MEMBER = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const answer = (rev: number, feedback: LabFeedback | null) => ({ id: 'sub1', rev, text_md: `réponse ${rev}`, files: [], updated_at: NOW, feedback })
const myLab = (a: ReturnType<typeof answer>): MyLab => ({
  id: 'l1', kind: 'normal', present: null, title: 'TP Index', body_md: '', state: 'open', opens_at: null, closes_at: null, files: [],
  exercises: [{ id: 'e1', position: 0, title: 'Créer la table', body_md: '', file: null, answer: a }], server_time: NOW,
})

test('the student sees the mark live and a new version clears it', async () => {
  let current = myLab(answer(1, null))
  const b = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [MEMBER] }),
      'GET /app/me/classes/k1': () => json(200, { class: MEMBER }),
      'GET /app/me/classes/k1/labs/l1': () => json(200, { lab: current }),
      'PUT /app/me/classes/k1/labs/l1/exercises/e1/submission': () => {
        current = myLab(answer(2, { status: 'redo', comment: 'Il manque la clé.', rev: 1, cleared: true, updated_at: NOW }))
        return json(200, { answer: current.exercises[0]!.answer })
      },
    },
  })
  const r = renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-exercise-e1-title')).toBeInTheDocument()
  expect(screen.queryByTestId('student-lab-exercise-e1-feedback')).not.toBeInTheDocument()

  // The professor's mark arrives as a stored event: the lab is read again.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  const reads = b.calls('GET /app/me/classes/k1/labs/l1').length
  current = myLab(answer(1, { status: 'redo', comment: 'Il manque la clé.', rev: 1, cleared: false, updated_at: NOW }))
  act(() =>
    r.sockets.last.receive({ type: 'lab.feedback', topic: 'user:s1', seq: 1, id: 'ev1', data: { class_id: 'k1', lab_id: 'l1', exercise_id: 'e1', submission_id: 'sub1', status: 'redo' } }),
  )
  expect(await screen.findByTestId('student-lab-exercise-e1-feedback-badge')).toHaveTextContent('À refaire')
  expect(screen.getByTestId('student-lab-exercise-e1-feedback-comment')).toHaveTextContent('Il manque la clé.')
  expect(b.calls('GET /app/me/classes/k1/labs/l1').length).toBe(reads + 1)
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  // Another lab's event does not read this one.
  act(() =>
    r.sockets.last.receive({ type: 'lab.feedback', topic: 'user:s1', seq: 2, id: 'ev2', data: { class_id: 'k1', lab_id: 'l9', exercise_id: 'e9', submission_id: 'sub9', status: 'ok' } }),
  )
  expect(b.calls('GET /app/me/classes/k1/labs/l1').length).toBe(reads + 1)

  // A new version: the badge clears.
  fireEvent.change(screen.getByTestId('student-lab-exercise-e1-answer-text'), { target: { value: 'réponse corrigée' } })
  fireEvent.click(screen.getByTestId('student-lab-exercise-e1-answer-save'))
  await waitFor(() => expect(screen.queryByTestId('student-lab-exercise-e1-feedback')).not.toBeInTheDocument())
})

test('an OK mark shows without the redo hint', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: MEMBER }),
      'GET /app/me/classes/k1/labs/l1': () => json(200, { lab: myLab(answer(1, { status: 'ok', comment: '', rev: 1, cleared: false, updated_at: NOW })) }),
    },
  })
  renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-exercise-e1-feedback-badge')).toHaveTextContent('OK')
  expect(screen.queryByTestId('student-lab-exercise-e1-feedback-comment')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-lab-exercise-e1-feedback-hint')).not.toBeInTheDocument()
})

/** The professor's side with one answer (s2, Badr), its feedback and the class's archive date. */
function profBackend(opts: { archived?: boolean; feedback?: LabFeedback | null; put?: () => Response }) {
  const answer = { rev: 1, feedback: opts.feedback ?? null }
  const grid: LabGrid = { students: [{ member_id: 'm2', name: 'Badr Alaoui' }], submissions: [cell('s2', 'm2', 1, 'Badr Alaoui', answer.feedback)] }
  return {
    answer,
    ...fakeApi({
      account: PROF,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
        'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: opts.archived ? NOW : null } }),
        'GET /app/classes/k/groups': () => json(200, { groups: [] }),
        'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
        'GET /app/classes/k/labs': () => json(200, { labs: [LAB] }),
        'GET /app/classes/k/labs/l1': () => json(200, { lab: LAB }),
        'GET /app/classes/k/labs/l1/submissions': () => json(200, grid),
        'GET /app/classes/k/labs/l1/submissions/s2': () =>
          json(200, {
            submission: {
              ...cell('s2', 'm2', answer.rev, 'Badr Alaoui'),
              revisions: Array.from({ length: answer.rev }, (_, i) => ({ rev: answer.rev - i, text_md: `v${answer.rev - i}`, files: [], created_at: NOW })),
              feedback: answer.feedback,
            },
          }),
        'PUT /app/classes/k/labs/l1/submissions/s2/feedback': () => opts.put?.() ?? json(500, {}),
      },
    }),
  }
}

test('a mark on a version the student replaced meanwhile: the error shows and the comment stays', async () => {
  const b = profBackend({
    put: () => {
      // The student saved version 2 meanwhile.
      b.answer.rev = 2
      return apiError(409, 'submission_changed')
    },
  })
  renderApp('/workspace/org-a/classes/k/labs/l1')
  fireEvent.click(await screen.findByTestId('lab-grid-cell-m2-e1-open'))
  fireEvent.change(await screen.findByTestId('lab-answer-s2-feedback-comment'), { target: { value: 'Revoir la clé étrangère.' } })
  fireEvent.click(screen.getByTestId('lab-answer-s2-feedback-ok'))
  expect(await screen.findByTestId('lab-answer-s2-feedback-error')).toHaveTextContent('L’étudiant a enregistré une nouvelle version entre-temps')
  // The answer was read again (version 2 shown); the draft and the error stay.
  expect(await screen.findByTestId('lab-answer-s2-rev-2')).toBeInTheDocument()
  expect(screen.getByTestId('lab-answer-s2-feedback-error')).toBeInTheDocument()
  expect(screen.getByTestId('lab-answer-s2-feedback-comment')).toHaveValue('Revoir la clé étrangère.')
})

test('a cleared mark offers no removal', async () => {
  const b = profBackend({ feedback: { status: 'redo', comment: 'x', rev: 1, cleared: true, updated_at: NOW } })
  b.answer.rev = 2
  renderApp('/workspace/org-a/classes/k/labs/l1')
  fireEvent.click(await screen.findByTestId('lab-grid-cell-m2-e1-open'))
  expect(await screen.findByTestId('lab-answer-s2-feedback-badge-none')).toHaveTextContent('version 1')
  expect(screen.getByTestId('lab-answer-s2-feedback-ok')).toBeInTheDocument()
  expect(screen.queryByTestId('lab-answer-s2-feedback-remove')).not.toBeInTheDocument()
})

test('in an archived class the answer detail is read only: the mark and comment as text, no buttons', async () => {
  profBackend({ archived: true, feedback: { status: 'redo', comment: 'Il manque la jointure.', rev: 1, cleared: false, updated_at: NOW } })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  fireEvent.click(await screen.findByTestId('lab-grid-cell-m2-e1-open'))
  expect(await screen.findByTestId('lab-answer-s2-feedback-badge')).toHaveTextContent('À refaire')
  expect(screen.getByTestId('lab-answer-s2-feedback-comment-text')).toHaveTextContent('Il manque la jointure.')
  for (const b of ['comment', 'ok', 'redo', 'remove', 'actions']) expect(screen.queryByTestId(`lab-answer-s2-feedback-${b}`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})
