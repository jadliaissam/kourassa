import { fireEvent, screen, waitFor } from '@testing-library/react'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { QueueAnswer } from '../workspace/attempt-review-api'
import type { AttachedRubric, RubricScores } from '../workspace/rubrics-api'

// The speed grader of a quiz's essay or code question (M5-T04c): the answers
// of every attempt, the keyboard, the rubric or points, a grade never
// cleared, a comment stored with its grade.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const RUBRIC: AttachedRubric = {
  source_id: 'r1', source_rev: 1, title: 'Rédaction', description: '', total_points: 20, attached_at: '2026-04-06T09:00:00.123Z', source: 'same',
  criteria: [
    { id: 'c1', title: 'Fond', description: '', levels: [{ id: 'l1', title: 'Faible', description: '', points: 0 }, { id: 'l2', title: 'Bien', description: '', points: 2 }, { id: 'l3', title: 'Très bien', description: '', points: 8 }] },
    { id: 'c2', title: 'Forme', description: '', levels: [{ id: 'l4', title: 'Faible', description: '', points: 0 }, { id: 'l5', title: 'Bien', description: '', points: 1 }, { id: 'l6', title: 'Excellent', description: '', points: 12 }] },
  ],
}
type Body = { points?: number; comment: string; rubric_scores?: RubricScores }
const ans = (id: string, name: string, over: Partial<QueueAnswer> = {}): QueueAnswer => ({
  attempt_id: id, member_id: `m-${id}`, name, attempt_no: 1, latest: true, state: 'grading', submitted_at: '2026-04-05T10:00:00Z', points: 5, answer: `Réponse de ${name}`, grade: null, ...over,
})
const THREE = () => [ans('a1', 'Amal'), ans('a2', 'Bilal'), ans('a3', 'Chama')]
const PUT = (a: string) => `PUT /app/classes/k/quizzes/z1/attempts/${a}/grades/q1`
const QUEUE = 'GET /app/classes/k/quizzes/z1/questions/q1/grading'
const GRADE = '/workspace/org-a/classes/k/quizzes/z1/questions/q1/grade'

interface Opts {
  rubric?: AttachedRubric | null
  kind?: 'essay' | 'code'
  archived?: boolean
  queue?: () => Response
  onPut?: (attemptId: string, body: Body) => Response | Promise<void> | undefined
}

function backend(rows: QueueAnswer[], opts: Opts = {}) {
  let rubric = opts.rubric ?? null
  const kind = opts.kind ?? 'essay'
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: opts.archived ? '2026-04-06T08:00:00Z' : null } }),
      [QUEUE]: () =>
        opts.queue?.() ??
        json(200, {
          question: { id: 'q1', kind, prompt_md: 'Comparez **les tris**.', data: kind === 'code' ? { language: 'python' } : { max_words: 50 }, key: { guidance: 'Stabilité attendue.' } },
          rubric,
          answers: rows,
          ungraded: rows.filter((r) => !r.grade).length,
        }),
      'PUT /app/classes/k/quizzes/z1/attempts/*/grades/q1': async (init, url) => {
        const id = url.pathname.split('/').at(-3)!
        const body = JSON.parse(String(init!.body)) as Body
        const hook = await opts.onPut?.(id, body)
        if (hook) return hook
        const r = rows.find((x) => x.attempt_id === id)
        if (!r) return apiError(404, 'not_found')
        if (body.points === undefined && !body.rubric_scores) return apiError(400, 'invalid_points')
        const points = body.rubric_scores
          ? Math.min(r.points, body.rubric_scores.criteria.reduce((t, c) => t + (c.points ?? rubric!.criteria.flatMap((x) => x.levels).find((l) => l.id === c.level_id)!.points), 0))
          : body.points!
        r.grade = { points, comment: body.comment.trim(), rubric_scores: body.rubric_scores ?? null, graded_at: '2026-04-06T10:00:00Z' }
        r.state = 'scored'
        return json(200, {
          attempt: {
            id, member_id: r.member_id, name: r.name, attempt_no: r.attempt_no, state: 'scored', started_at: '', submitted_at: r.submitted_at, score: points, max_points: r.points, ungraded: 0,
            questions: [{ question_id: 'q1', position: 0, kind, prompt_md: '', points: r.points, data: {}, key: {}, answer: r.answer, earned: points, grade: { ...r.grade } }],
          },
        })
      },
    },
  })
  const bodies = (a: string) => api.calls(PUT(a)).map((c) => JSON.parse(String(c[1]!.body)) as Body)
  return { ...api, bodies, setRubric: (r: AttachedRubric | null) => (rubric = r) }
}

const key = (k: string) => fireEvent.keyDown(document.body, { key: k })

test('the queue: every attempt’s answer in order, the question and its notes, next and previous, the attempt kept in the URL', async () => {
  const rows = [ans('a1', 'Amal', { attempt_no: 1, latest: false }), ans('a2', 'Amal', { attempt_no: 2, answer: null }), ans('a3', 'Bilal', { grade: { points: 3, comment: 'Vu', rubric_scores: null, graded_at: '2026-04-06T09:00:00Z' }, state: 'scored' })]
  backend(rows)
  const r = renderApp(GRADE)
  expect(await screen.findByTestId('grader-name')).toHaveTextContent('Amal')
  expect(screen.getByTestId('grader-header')).toHaveTextContent('Noter les réponses : Rédaction')
  expect(screen.getByTestId('grader-header')).toHaveTextContent('2 réponses à noter')
  expect(screen.getByTestId('grader-list-title')).toHaveTextContent('Réponses')
  expect(screen.getByTestId('grader-position')).toHaveTextContent('1 / 3')
  expect(screen.getByTestId('grader-student-a1')).toHaveAttribute('aria-current', 'true')
  expect(screen.getByTestId('grader-student-a1-attempt')).toHaveTextContent('Tentative 1 (ancienne)')
  expect(screen.getByTestId('grader-student-a2-attempt')).toHaveTextContent('Tentative 2')
  expect(screen.queryByTestId('grader-student-a3-attempt')).toBeNull()
  expect(screen.getByTestId('grader-student-a1-state')).toHaveTextContent('À noter')
  expect(screen.getByTestId('grader-student-a3-state')).toHaveTextContent('Noté')
  // The question once, its grading notes, the answer as typed, the way to the whole attempt.
  await waitFor(() => expect(screen.getByTestId('grader-prompt').querySelector('strong')).toHaveTextContent('les tris'))
  expect(screen.getByTestId('grader-guidance-text')).toHaveTextContent('Stabilité attendue.')
  expect(screen.getByTestId('grader-essay')).toHaveTextContent('Réponse de Amal')
  expect(screen.getByTestId('grader-attempt')).toHaveTextContent('Tentative 1 (ancienne)')
  expect(screen.getByTestId('grader-attempt-link')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1/attempts/a1')
  expect(screen.getByTestId('grader-points-label')).toHaveTextContent('Note sur 5')
  expect(screen.getByTestId('grader-back')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  // j: the next answer (left empty: still to grade); then a graded one, shown as stored.
  key('j')
  expect(await screen.findByTestId('grader-none')).toHaveTextContent('Pas de réponse.')
  expect(r.app.router.state.location.search).toEqual({ attempt: 'a2' })
  expectEveryElementHasTestId(r.container)
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(screen.getByTestId('grader-stored')).toHaveTextContent('Note enregistrée : 3 / 5')
  expect(screen.getByTestId('grader-points')).toHaveValue('3')
  expect(screen.getByTestId('grader-comment')).toHaveValue('Vu')
  key('k')
  await waitFor(() => expect(screen.getByTestId('grader-position')).toHaveTextContent('2 / 3'))
})

test('each attempt has its own most: points over one attempt’s are refused there and taken on another; the attempt is announced; the help names answers', async () => {
  const rows = [ans('a1', 'Amal', { points: 2, latest: false }), ans('a2', 'Amal', { attempt_no: 2, points: 6 })]
  const { bodies } = backend(rows)
  renderApp(GRADE)
  const input = await screen.findByTestId('grader-points')
  expect(screen.getByTestId('grader-points-label')).toHaveTextContent('Note sur 2')
  expect(screen.getByTestId('grader-announce')).toHaveTextContent('Amal (Tentative 1 (ancienne)), 1 sur 2')
  fireEvent.change(input, { target: { value: '5' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(await screen.findByTestId('grader-points-error')).toHaveTextContent('barème de la question')
  fireEvent.change(input, { target: { value: '2' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  await waitFor(() => expect(bodies('a1')).toEqual([{ points: 2, comment: '' }]))
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-points-label')).toHaveTextContent('Note sur 6'))
  expect(screen.getByTestId('grader-announce')).toHaveTextContent('Amal (Tentative 2), 2 sur 2')
  fireEvent.change(screen.getByTestId('grader-points'), { target: { value: '5' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  await waitFor(() => expect(bodies('a2')).toEqual([{ points: 5, comment: '' }]))
  expect(screen.getByTestId('grader-nav')).toHaveAccessibleName('Changer de réponse')
  key('?')
  expect(await screen.findByTestId('grader-shortcuts-0-label')).toHaveTextContent('Réponse suivante')
  expect(screen.getByTestId('grader-shortcuts-1-label')).toHaveTextContent('Réponse précédente')
})

test('a reload keeps the place; a code answer is shown highlighted', async () => {
  backend([ans('a1', 'Amal'), ans('a2', 'Bilal', { answer: 'def tri(t):\n    return sorted(t)' })], { kind: 'code' })
  const r = renderApp(`${GRADE}?attempt=a2&ungraded=true`)
  expect(await screen.findByTestId('grader-name')).toHaveTextContent('Bilal')
  expect(screen.getByTestId('grader-filter')).toBeChecked()
  expect(screen.getByTestId('grader-header')).toHaveTextContent('Noter les réponses : Code')
  expect(await screen.findByTestId('grader-code-block')).toHaveTextContent('return sorted(t)')
  expect(screen.getByTestId('grader-code-block').querySelector('pre')).not.toBeNull()
  expectEveryElementHasTestId(r.container)
})

test('points: saved on Enter, placed in the queue; over the question’s points refused; a grade is never cleared', async () => {
  const { bodies, calls } = backend(THREE())
  renderApp(GRADE)
  const input = await screen.findByTestId('grader-points')
  key('g')
  expect(input).toHaveFocus()
  fireEvent.change(input, { target: { value: '6' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(await screen.findByTestId('grader-points-error')).toHaveTextContent('barème de la question')
  expect(bodies('a1')).toHaveLength(0)
  fireEvent.change(input, { target: { value: '4,5' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  await waitFor(() => expect(bodies('a1')).toEqual([{ points: 4.5, comment: '' }]))
  await waitFor(() => expect(screen.getByTestId('grader-status')).toHaveTextContent('Enregistré'))
  expect(screen.getByTestId('grader-student-a1-state')).toHaveTextContent('Noté')
  expect(screen.getByTestId('grader-header')).toHaveTextContent('2 réponses à noter')
  expect(screen.getByTestId('grader-stored')).toHaveTextContent('Note enregistrée : 4,5 / 5')
  // Emptied: no grade to store (an answer's grade is not removed); said as such, the page holds.
  fireEvent.change(input, { target: { value: '' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(await screen.findByTestId('grader-points-error')).toHaveTextContent('ne s’efface pas : tapez 0')
  fireEvent.click(screen.getByTestId('grader-next'))
  expect(await screen.findByTestId('grader-blocked')).toHaveTextContent('avant de changer de réponse')
  expect(bodies('a1')).toHaveLength(1)
  fireEvent.change(input, { target: { value: '0' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  await waitFor(() => expect(bodies('a1')).toEqual([{ points: 4.5, comment: '' }, { points: 0, comment: '' }]))
  expect(calls(QUEUE)).toHaveLength(1)
})

test('a comment without a grade waits on the page, and is stored with the grade; leaving meanwhile asks', async () => {
  const { bodies } = backend(THREE())
  const r = renderApp(GRADE)
  const comment = await screen.findByTestId('grader-comment')
  fireEvent.change(comment, { target: { value: 'Trop court.' } })
  fireEvent.blur(comment)
  expect(await screen.findByTestId('grader-status')).toHaveTextContent('Le commentaire sera enregistré avec la note')
  expect(screen.getByTestId('grader-student-a1-mark')).toHaveTextContent('Non enregistré')
  // The next answer and back: the comment is kept, nothing was sent.
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(bodies('a1')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('grader-back'))
  expect(await screen.findByTestId('grader-leave-message')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('grader-leave-cancel'))
  expect(r.app.router.state.location.pathname).toBe(GRADE)
  key('k')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal'))
  expect(screen.getByTestId('grader-comment')).toHaveValue('Trop court.')
  fireEvent.change(screen.getByTestId('grader-points'), { target: { value: '2' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  await waitFor(() => expect(bodies('a1')).toEqual([{ points: 2, comment: 'Trop court.' }]))
  // Graded: a comment alone is then saved with the stored grade.
  fireEvent.change(screen.getByTestId('grader-comment'), { target: { value: 'Trop court, revoir.' } })
  fireEvent.blur(screen.getByTestId('grader-comment'))
  await waitFor(() => expect(bodies('a1')[1]).toEqual({ points: 2, comment: 'Trop court, revoir.' }))
})

test('the rubric from the keyboard: sent once complete, the total capped at the question’s points in that attempt', async () => {
  const rows = THREE()
  rows[1]!.points = 2
  const { bodies } = backend(rows, { rubric: RUBRIC })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  key('2')
  expect(await screen.findByTestId('grader-incomplete')).toBeInTheDocument()
  expect(bodies('a1')).toHaveLength(0)
  key('2')
  await waitFor(() => expect(bodies('a1')).toHaveLength(1))
  expect(bodies('a1')[0]).toEqual({
    comment: '',
    rubric_scores: { source_id: 'r1', attached_at: RUBRIC.attached_at, criteria: [{ criterion_id: 'c1', level_id: 'l2', points: null, comment: '' }, { criterion_id: 'c2', level_id: 'l5', points: null, comment: '' }] },
  })
  expect(screen.getByTestId('grader-total')).toHaveTextContent('Total : 3 / 5')
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  // This attempt holds the question on 2 points: 8 + 12 capped at 2.
  key('3')
  key('3')
  expect(await screen.findByTestId('grader-capped')).toHaveTextContent('Plafonnée à 2')
  await waitFor(() => expect(rows[1]!.grade?.points).toBe(2))
  // Plain points with a rubric attached.
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Chama'))
  fireEvent.click(screen.getByTestId('grader-mode-points'))
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '1' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  await waitFor(() => expect(bodies('a3')).toEqual([{ points: 1, comment: '' }]))
  await waitFor(() => expect(screen.getByTestId('grader-header')).toHaveTextContent('0 réponse à noter'))
})

test('the rubric replaced meanwhile: the refusal is said and the queue read again', async () => {
  const { calls } = backend(THREE(), { rubric: RUBRIC, onPut: () => apiError(409, 'rubric_changed') })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  key('1')
  key('1')
  expect(await screen.findByTestId('grader-rubric-changed')).toHaveTextContent('La grille de cette question a été remplacée')
  expect(screen.getByTestId('grader-error')).toHaveTextContent('La grille de cette question a changé')
  await waitFor(() => expect(calls(QUEUE)).toHaveLength(2))
})

test('"to grade only": the answers waiting, the one just graded staying reachable', async () => {
  const rows = THREE()
  rows[1]!.grade = { points: 1, comment: '', rubric_scores: null, graded_at: '' }
  backend(rows)
  const r = renderApp(GRADE)
  await screen.findByTestId('grader-name')
  fireEvent.click(screen.getByTestId('grader-filter'))
  await waitFor(() => expect(screen.getByTestId('grader-position')).toHaveTextContent('1 / 2'))
  expect(r.app.router.state.location.search).toEqual({ ungraded: true })
  fireEvent.change(screen.getByTestId('grader-points'), { target: { value: '5' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Chama'))
  await waitFor(() => expect(screen.getByTestId('grader-student-a1-state')).toHaveTextContent('Noté'))
  key('k')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal'))
})

test('an archived class is read only; another class’s question is not found; another kind is said; no attempt yet', async () => {
  backend(THREE(), { archived: true })
  const a = renderApp(GRADE)
  expect(await screen.findByTestId('grader-readonly')).toBeInTheDocument()
  expect(screen.getByTestId('grader-points')).toBeDisabled()
  expect(screen.getByTestId('grader-comment')).toBeDisabled()
  a.unmount()
  backend([], { queue: () => apiError(404, 'not_found') })
  const b = renderApp(GRADE)
  expect(await screen.findByTestId('grader-missing')).toHaveTextContent('Cette question n’existe pas')
  b.unmount()
  backend([], { queue: () => apiError(400, 'not_manual') })
  const c = renderApp(GRADE)
  expect(await screen.findByTestId('grader-not-manual')).toHaveTextContent('rédaction et de code')
  c.unmount()
  backend([])
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-empty')).toHaveTextContent('Aucune copie remise')
})

test('a save refused because the attempt is gone is said and the queue read again', async () => {
  const { calls } = backend(THREE(), { onPut: () => apiError(404, 'not_found') })
  renderApp(GRADE)
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '1' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  expect(await screen.findByTestId('grader-error')).toHaveTextContent('n’existe plus')
  await waitFor(() => expect(calls(QUEUE)).toHaveLength(2))
})

test('sixty answers graded from the keyboard alone, each one saved once, the queue read once', async () => {
  const rows = Array.from({ length: 60 }, (_, i) => ans(`a${String(i).padStart(2, '0')}`, `Étudiant ${String(i).padStart(2, '0')}`, { points: 20 }))
  const { calls } = backend(rows, { rubric: RUBRIC })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  for (let i = 0; i < 60; i++) {
    await waitFor(() => expect(screen.getByTestId('grader-position')).toHaveTextContent(`${i + 1} / 60`))
    key(String((i % 3) + 1))
    key('2')
    key('j')
  }
  await waitFor(() => expect(screen.getByTestId('grader-header')).toHaveTextContent('0 réponse à noter'))
  expect(calls(QUEUE)).toHaveLength(1)
  for (const r of rows) {
    expect(calls(PUT(r.attempt_id)), r.attempt_id).toHaveLength(1)
    expect(r.grade).not.toBeNull()
  }
  expect(rows[0]!.grade!.points).toBe(1)
  expect(rows[2]!.grade!.points).toBe(9)
  expect(screen.queryByTestId('grader-failed')).toBeNull()
}, 30_000)

test('the question grader keys exist in both languages', () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('qgrader.') || k === 'grader.status.held')
  expect(keys(ar)).toEqual(keys(fr))
  expect(keys(fr).length).toBeGreaterThan(15)
})
