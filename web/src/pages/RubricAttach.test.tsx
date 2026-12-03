import { QueryClient } from '@tanstack/react-query'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { assignmentKey, type Assignment } from '../workspace/assignments-api'
import { removeOverride, setGrade, setOverride } from '../workspace/gradebook-api'
import type { Question } from '../workspace/questions-api'
import type { AttachedRubric, RubricSummary } from '../workspace/rubrics-api'

// Attaching a rubric (M5-T03b): the section on the assignment page and on
// an essay or code question's page.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const DUE = new Date(Date.now() + 3 * 86_400_000).toISOString()
const A: Assignment = {
  id: 'a1', title: 'Rapport de TP', state: 'open', category_id: null, max_points: 20, opens_at: null, closes_at: DUE, published_at: null, submissions: 0,
  updated_at: '', body_md: '', created_at: '', rubric: null, graded: false, show_rubric: false,
}
const NO_USES = { assignments: 0, questions: 0, recent: [] }
const LIBRARY: RubricSummary[] = [
  { id: 'r1', title: 'Rapport écrit', criteria_count: 2, total_points: 16, updated_at: '', level_count: 4, uses: NO_USES },
  { id: 'r2', title: 'Grande grille', criteria_count: 3, total_points: 24, updated_at: '', level_count: 4, uses: NO_USES },
  { id: 'r3', title: 'Juste', criteria_count: 1, total_points: 20, updated_at: '', level_count: 4, uses: NO_USES },
]

/** The snapshot the fake server takes of a library rubric. */
function snapshot(id: string, source: AttachedRubric['source'] = 'same'): AttachedRubric {
  const r = LIBRARY.find((x) => x.id === id)!
  return {
    source_id: id, source_rev: 1, title: r.title, description: id === 'r1' ? 'Pour le rapport.' : '', total_points: r.total_points, attached_at: '2026-04-06T09:00:00Z', source,
    criteria: [
      { id: `${id}-c1`, title: 'Fond', description: '', levels: [{ id: `${id}-l1`, title: 'Faible', description: '', points: 0 }, { id: `${id}-l2`, title: 'Bien', description: 'Clair.', points: 4 }] },
      { id: `${id}-c2`, title: 'Forme', description: 'Orthographe.', levels: [{ id: `${id}-l3`, title: 'Faible', description: '', points: 0 }, { id: `${id}-l4`, title: 'Bien', description: '', points: r.total_points - 4 }] },
    ],
  }
}

function assignmentBackend(init: Partial<Assignment> = {}, opts: { archived?: boolean; inUse?: boolean } = {}) {
  let a: Assignment = { ...A, ...init }
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: opts.archived ? '2026-04-06T08:00:00Z' : null } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [] }),
      'GET /app/classes/k/assignments/a1': () => json(200, { assignment: a }),
      'GET /app/classes/k/assignments/a1/submissions': () => json(200, { students: [] }),
      'GET /app/classes/k/gradebook': () => json(200, { rules: {}, categories: [], columns: [], students: [], server_time: '' }),
      'GET /app/rubrics': () => json(200, { rubrics: LIBRARY }),
      'PUT /app/classes/k/assignments/a1/rubric': (req) => {
        if (opts.inUse) {
          a = { ...a, graded: true }
          return apiError(409, 'rubric_in_use')
        }
        const { rubric_id } = JSON.parse(String(req!.body)) as { rubric_id: string }
        a = { ...a, rubric: snapshot(rubric_id) }
        return json(200, { rubric: a.rubric, item_points: a.max_points, graded: a.graded })
      },
      'PUT /app/classes/k/assignments/a1/show-rubric': (req) => {
        if (opts.archived) return apiError(409, 'class_read_only')
        const { show_rubric } = JSON.parse(String(req!.body)) as { show_rubric: boolean }
        a = { ...a, show_rubric }
        return json(200, { assignment: a })
      },
      'DELETE /app/classes/k/assignments/a1/rubric': () => {
        a = { ...a, rubric: null }
        return json(200, { rubric: null, item_points: a.max_points, graded: a.graded })
      },
    },
  })
}

test('an assignment without a rubric: the picker attaches one (title and total), the warning says the rubric is under the points', async () => {
  const { calls } = assignmentBackend()
  const r = renderApp('/workspace/org-a/classes/k/assignments/a1')
  expect(await screen.findByTestId('assignment-rubric-title')).toHaveTextContent("Grille d'évaluation")
  expect(screen.getByTestId('assignment-rubric-library')).toHaveAttribute('href', '/workspace/org-a/rubrics')
  const picker = await screen.findByTestId('assignment-rubric-picker')
  expect(screen.getByTestId('assignment-rubric-picker-option-r1')).toHaveTextContent('Rapport écrit · 16 pts')
  expect(screen.getByTestId('assignment-rubric-submit')).toBeDisabled()
  fireEvent.change(picker, { target: { value: 'r1' } })
  fireEvent.click(screen.getByTestId('assignment-rubric-submit'))
  await waitFor(() => expect(calls('PUT /app/classes/k/assignments/a1/rubric')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/assignments/a1/rubric')[0]![1]!.body))).toEqual({ rubric_id: 'r1' })
  // Attached: read only, criteria × levels, the total and the warning.
  expect(await screen.findByTestId('assignment-rubric-name')).toHaveTextContent('Rapport écrit')
  expect(screen.getByTestId('assignment-rubric-total')).toHaveTextContent('Total : 16 pts')
  expect(screen.getByTestId('assignment-rubric-c0-title')).toHaveTextContent('Fond')
  expect(screen.getByTestId('assignment-rubric-c0-max')).toHaveTextContent('Max : 4 pts')
  expect(screen.getByTestId('assignment-rubric-c0-l1-points')).toHaveTextContent('4 pts')
  expect(screen.getByTestId('assignment-rubric-c1-description')).toHaveTextContent('Orthographe.')
  expect(screen.getByTestId('assignment-rubric-mismatch')).toHaveTextContent('La grille vaut 16 pts, le devoir est noté sur 20 : avec la grille, la note ne dépassera pas 16.')
  expect(screen.queryByTestId('assignment-rubric-source')).toBeNull()
  expect(screen.getByTestId('assignment-rubric-replace-open')).toBeEnabled()
  expect(screen.getByTestId('assignment-rubric-detach')).toBeEnabled()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('a rubric above the points warns of the cap; replace takes another; remove asks first', async () => {
  const { calls } = assignmentBackend({ rubric: snapshot('r2') })
  const r = renderApp('/workspace/org-a/classes/k/assignments/a1')
  expect(await screen.findByTestId('assignment-rubric-mismatch')).toHaveTextContent('La grille vaut 24 pts, le devoir est noté sur 20 : la note sera plafonnée à 20.')
  // Replace: the attached one (the same version) is not offered again.
  fireEvent.click(screen.getByTestId('assignment-rubric-replace-open'))
  const picker = await screen.findByTestId('assignment-rubric-replace-picker')
  expect(within(picker).queryByTestId('assignment-rubric-replace-picker-option-r2')).toBeNull()
  fireEvent.change(picker, { target: { value: 'r3' } })
  fireEvent.click(screen.getByTestId('assignment-rubric-replace-submit'))
  await waitFor(() => expect(screen.getByTestId('assignment-rubric-name')).toHaveTextContent('Juste'))
  expect(JSON.parse(String(calls('PUT /app/classes/k/assignments/a1/rubric')[0]![1]!.body))).toEqual({ rubric_id: 'r3' })
  // Equal totals: no warning.
  expect(screen.queryByTestId('assignment-rubric-mismatch')).toBeNull()
  // Remove: confirmed first.
  fireEvent.click(screen.getByTestId('assignment-rubric-detach'))
  expect(await screen.findByTestId('assignment-rubric-detach-message')).toHaveTextContent("La grille de votre bibliothèque n'est pas modifiée.")
  expectEveryElementHasTestId(r.container)
  fireEvent.click(screen.getByTestId('assignment-rubric-detach-submit'))
  await waitFor(() => expect(calls('DELETE /app/classes/k/assignments/a1/rubric')).toHaveLength(1))
  expect(await screen.findByTestId('assignment-rubric-picker')).toBeInTheDocument()
})

test('once graded, replace and remove are disabled with the reason; a refusal reads the assignment again', async () => {
  assignmentBackend({ rubric: snapshot('r1', 'changed'), graded: true })
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  const locked = await screen.findByTestId('assignment-rubric-locked')
  expect(locked).toHaveTextContent('Des notes ont été données pour ce devoir')
  expect(screen.getByTestId('assignment-rubric-replace-open')).toBeDisabled()
  expect(screen.getByTestId('assignment-rubric-detach')).toBeDisabled()
  expect(screen.getByTestId('assignment-rubric-detach')).toHaveAttribute('aria-describedby', 'assignment-rubric-locked')
  // The library's version changed: said, but no newer version taken once graded.
  expect(screen.getByTestId('assignment-rubric-source-text')).toHaveTextContent('La grille de votre bibliothèque a été modifiée depuis')
  expect(screen.queryByTestId('assignment-rubric-refresh')).toBeNull()
})

test('a refused replace (graded meanwhile) shows why and locks the section', async () => {
  const { calls } = assignmentBackend({ rubric: snapshot('r1', 'changed') }, { inUse: true })
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  // The newer version of the same rubric, offered while ungraded.
  fireEvent.click(await screen.findByTestId('assignment-rubric-refresh'))
  await waitFor(() => expect(calls('PUT /app/classes/k/assignments/a1/rubric')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/assignments/a1/rubric')[0]![1]!.body))).toEqual({ rubric_id: 'r1' })
  expect(await screen.findByTestId('assignment-rubric-error')).toHaveTextContent('Une note a été donnée')
  await waitFor(() => expect(screen.getByTestId('assignment-rubric-detach')).toBeDisabled())
})

test('an archived class shows the rubric without its actions; a deleted library rubric is said', async () => {
  assignmentBackend({ rubric: snapshot('r1', 'deleted') }, { archived: true })
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  expect(await screen.findByTestId('assignment-rubric-source-text')).toHaveTextContent('La grille a été supprimée de votre bibliothèque')
  expect(screen.queryByTestId('assignment-rubric-actions')).toBeNull()
  expect(screen.queryByTestId('assignment-rubric-library')).toBeNull()
})

test('an archived class without a rubric says none', async () => {
  assignmentBackend({}, { archived: true })
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  expect(await screen.findByTestId('assignment-rubric-none')).toHaveTextContent("Aucune grille n'est attachée.")
  expect(screen.queryByTestId('assignment-rubric-picker')).toBeNull()
})

const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const ESSAY: Question = {
  id: 'q1', kind: 'essay', prompt_md: 'Comparez les tris.', choices: [], partial_credit: false, value: null, number: null, tolerance: 0, accepted: [], distractors: [], pairs: [], items: [],
  max_words: 0, language: '', guidance: '', points: 2, tags: [], created_at: '', updated_at: '', retired_at: null, rubric: null, graded: false,
}

function questionBackend(init: Partial<Question> = {}, library: RubricSummary[] = LIBRARY) {
  let q: Question = { ...ESSAY, ...init }
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/courses/c1': () => json(200, { course: COURSE }),
      'GET /app/courses/c1/questions/q1': () => json(200, { question: q }),
      'GET /app/rubrics': () => json(200, { rubrics: library }),
      'PUT /app/courses/c1/questions/q1/rubric': (req) => {
        const { rubric_id } = JSON.parse(String(req!.body)) as { rubric_id: string }
        q = { ...q, rubric: snapshot(rubric_id) }
        return json(200, { rubric: q.rubric, item_points: q.points, graded: false })
      },
      'DELETE /app/courses/c1/questions/q1/rubric': () => {
        q = { ...q, rubric: null }
        return json(200, { rubric: null, item_points: q.points, graded: false })
      },
    },
  })
}

test('an essay question: attach a rubric, the warning against its default points and the quiz note, then remove it', async () => {
  const { calls } = questionBackend()
  const r = renderApp('/workspace/org-a/courses/c1/questions/q1')
  expect(await screen.findByTestId('question-rubric-hint')).toHaveTextContent('Une copie de la grille est attachée à la question')
  fireEvent.change(await screen.findByTestId('question-rubric-picker'), { target: { value: 'r1' } })
  fireEvent.click(screen.getByTestId('question-rubric-submit'))
  await waitFor(() => expect(calls('PUT /app/courses/c1/questions/q1/rubric')).toHaveLength(1))
  expect(await screen.findByTestId('question-rubric-mismatch')).toHaveTextContent(
    'La grille vaut 16 pts, la question vaut 2 pts par défaut : la note sera plafonnée aux points de la question.',
  )
  expect(screen.getByTestId('question-rubric-mismatch-quiz')).toHaveTextContent("Un quiz peut donner d'autres points à la question")
  expect(screen.getByTestId('question-rubric-description')).toHaveTextContent('Pour le rapport.')
  // The section sits beside the form, not inside it.
  expect(screen.getByTestId('question-form')).not.toContainElement(screen.getByTestId('question-rubric'))
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  fireEvent.click(screen.getByTestId('question-rubric-detach'))
  fireEvent.click(await screen.findByTestId('question-rubric-detach-submit'))
  await waitFor(() => expect(calls('DELETE /app/courses/c1/questions/q1/rubric')).toHaveLength(1))
  expect(await screen.findByTestId('question-rubric-picker')).toBeInTheDocument()
})

test('a graded code question: replace and remove disabled; an empty library says where to make one', async () => {
  questionBackend({ kind: 'code', language: 'python', rubric: snapshot('r1'), graded: true })
  renderApp('/workspace/org-a/courses/c1/questions/q1')
  expect(await screen.findByTestId('question-rubric-locked')).toHaveTextContent('Une réponse à cette question a été notée')
  expect(screen.getByTestId('question-rubric-replace-open')).toBeDisabled()
  expect(screen.getByTestId('question-rubric-detach')).toBeDisabled()
})

test('an empty library: the link to the rubrics', async () => {
  questionBackend({}, [])
  renderApp('/workspace/org-a/courses/c1/questions/q1')
  expect(await screen.findByTestId('question-rubric-empty')).toHaveTextContent('Votre bibliothèque')
  expect(screen.getByTestId('question-rubric-library')).toHaveTextContent('Mes grilles')
})

test('a single-choice question has no rubric section', async () => {
  questionBackend({ kind: 'single', choices: [{ id: 'a', text: 'A', correct: true }, { id: 'b', text: 'B', correct: false }] })
  renderApp('/workspace/org-a/courses/c1/questions/q1')
  expect(await screen.findByTestId('question-form')).toBeInTheDocument()
  expect(screen.queryByTestId('question-rubric')).toBeNull()
})

test('"Montrer la grille" (M5-T05): shown with a rubric, saved when ticked and unticked', async () => {
  const { calls } = assignmentBackend({ rubric: snapshot('r1') })
  const r = renderApp('/workspace/org-a/classes/k/assignments/a1')
  const box = await screen.findByTestId('assignment-show-rubric')
  expect(screen.getByTestId('assignment-show-rubric-label')).toHaveTextContent('Montrer la grille aux étudiants')
  expect(screen.getByTestId('assignment-show-rubric-hint')).toHaveTextContent('le niveau, les points et le commentaire de chaque critère')
  expect(box).not.toBeChecked()
  fireEvent.click(box)
  await waitFor(() => expect(calls('PUT /app/classes/k/assignments/a1/show-rubric')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/assignments/a1/show-rubric')[0]![1]!.body))).toEqual({ show_rubric: true })
  await waitFor(() => expect(screen.getByTestId('assignment-show-rubric')).toBeChecked())
  await waitFor(() => expect(screen.getByTestId('assignment-show-rubric')).toBeEnabled())
  fireEvent.click(screen.getByTestId('assignment-show-rubric'))
  await waitFor(() => expect(calls('PUT /app/classes/k/assignments/a1/show-rubric')).toHaveLength(2))
  expect(JSON.parse(String(calls('PUT /app/classes/k/assignments/a1/show-rubric')[1]![1]!.body))).toEqual({ show_rubric: false })
  await waitFor(() => expect(screen.getByTestId('assignment-show-rubric')).not.toBeChecked())
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('"Montrer la grille" is absent without a rubric, disabled in an archived class', async () => {
  assignmentBackend()
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  await screen.findByTestId('assignment-rubric-picker')
  expect(screen.queryByTestId('assignment-show-rubric')).toBeNull()
})

test('"Montrer la grille" in an archived class: shown as set, not changed', async () => {
  assignmentBackend({ rubric: snapshot('r1'), show_rubric: true }, { archived: true })
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  const box = await screen.findByTestId('assignment-show-rubric')
  await waitFor(() => expect(box).toBeDisabled())
  expect(box).toBeChecked()
})

test('the "Montrer la grille" strings exist in French and Arabic', () => {
  for (const k of ['assignments.showRubric', 'assignments.showRubricHint']) {
    expect(typeof (fr as Record<string, unknown>)[k], k).toBe('string')
    expect(typeof (ar as Record<string, unknown>)[k], k).toBe('string')
  }
})

test('the strings exist in French and Arabic with the same placeholders', () => {
  const keys = Object.keys(fr).filter((k) => k.startsWith('rubricAttach.'))
  expect(keys.length).toBeGreaterThan(20)
  const holes = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort()
  for (const k of keys) {
    const a = (ar as Record<string, unknown>)[k]
    expect(typeof a, k).toBe('string')
    expect(holes(a as string), k).toEqual(holes((fr as Record<string, unknown>)[k] as string))
  }
})

test('a grade or an override written from the gradebook reads that assignment again (its graded state)', async () => {
  const answer = () => json(200, { student: { member_id: 'm1', name: 'Amina', group_ids: [], cells: [], averages: [], final: null, final_rounded: null, passed: null }, column: { id: 'a1' }, column_ids: ['a1'] })
  fakeApi({
    account: PROF,
    routes: {
      'PUT /app/classes/k/gradebook/columns/a1/grades/m1': answer,
      'PUT /app/classes/k/gradebook/columns/a1/overrides/m1': answer,
      'DELETE /app/classes/k/gradebook/columns/a1/overrides/m1': answer,
    },
  })
  const qc = new QueryClient()
  const writes = [
    () => setGrade(qc, 'k', 'a1', 'm1', 12),
    () => setOverride(qc, 'k', 'a1', 'm1', { value: null, excused: true, reason: 'Malade' }),
    () => removeOverride(qc, 'k', 'a1', 'm1'),
  ]
  for (const write of writes) {
    qc.setQueryData(assignmentKey('k', 'a1'), A)
    qc.setQueryData(assignmentKey('k', 'a2'), { ...A, id: 'a2' })
    await write()
    expect(qc.getQueryState(assignmentKey('k', 'a1'))?.isInvalidated).toBe(true)
    // Another assignment of the class is left alone.
    expect(qc.getQueryState(assignmentKey('k', 'a2'))?.isInvalidated).toBe(false)
  }
})
