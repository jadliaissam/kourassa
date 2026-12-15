import { act, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import type { MyGrades } from '../auth/student-grades-api'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The student's grades (M3-T17): the Grades tab and the class page's
// section, from GET /app/me/classes/{id}/grades.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const NOW = '2026-11-12T10:00:00Z'
const RULES = { scale: 20, pass_mark: 10, rattrapage_rule: 'best_of_two', final_rounding: 0.5 }
const EMPTY: MyGrades = { rules: RULES, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: NOW }
const col = (id: string, over: Partial<MyGrades['columns'][number]>): MyGrades['columns'][number] => ({
  id, kind: 'manual', title: id, category_id: 'cc', replaces_id: null, max_points: 20, published_at: NOW, cell: { status: 'graded', value: 12 }, stats: null, ...over,
})
// Some grades published: the CC category waits for a draft, the exam is whole.
const SOME: MyGrades = {
  rules: RULES,
  categories: [
    { id: 'cc', name: 'Contrôle continu', weight: 40, complete: false, average: null },
    { id: 'ex', name: 'Examen', weight: 60, complete: true, average: 15 },
  ],
  columns: [
    col('q1', { kind: 'quiz', title: 'Quiz 1', cell: { status: 'graded', value: 14, overridden: true, raw: 9 }, stats: { count: 5, mean: 10.5, median: 11, distribution: [1, 1, 2, 1] } }),
    col('q2', { kind: 'quiz', title: 'Quiz 2', cell: { status: 'missing', value: 0 } }),
    col('q3', { kind: 'quiz', title: 'Quiz 3', cell: { status: 'excused', value: null, overridden: true, raw: 7 } }),
    col('m1', { title: 'Oral', cell: { status: 'pending', value: null } }),
    col('e1', { title: 'Examen écrit', category_id: 'ex', max_points: 40, cell: { status: 'graded', value: 6.25, points: 12.5, counts: 15 } }),
    col('r1', { title: 'Rattrapage', category_id: 'ex', replaces_id: 'e1', cell: { status: 'graded', value: 15, points: 15 } }),
    col('b1', { title: 'Bonus', category_id: null, cell: { status: 'graded', value: 18, points: 18 } }),
  ],
  final_ready: false,
  final: null,
  passed: null,
  server_time: NOW,
}
const ALL: MyGrades = {
  ...SOME,
  categories: [{ ...SOME.categories[0]!, complete: true, average: 7 }, SOME.categories[1]!],
  final_ready: true,
  final: 12,
  passed: true,
}

function setup(first: MyGrades, account: Account = STUDENT) {
  let grades = first
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/classes/k1/grades': () => json(200, grades),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
  return { ...api, set: (g: MyGrades) => (grades = g) }
}

test('the Grades tab: published grades by category, each state, the class numbers, averages and final once everything is published, live', async () => {
  const api = setup(SOME)
  const r = renderApp('/home/grades')
  const id = 'grades-k1'
  expect(await screen.findByTestId(`${id}-col-q1-value`)).toHaveTextContent('14 / 20')
  expect(screen.getByTestId('grades-class-k1-link')).toHaveTextContent('L3 Info')
  // By category, in the server's order; the column without a category apart.
  expect(screen.getByTestId(`${id}-category-cc-name`)).toHaveTextContent('Contrôle continu')
  expect([...screen.getByTestId(`${id}-category-cc-list`).children].map((li) => li.getAttribute('data-testid'))).toEqual(['q1', 'q2', 'q3', 'm1'].map((c) => `${id}-col-${c}`))
  expect([...screen.getByTestId(`${id}-category-ex-list`).children].map((li) => li.getAttribute('data-testid'))).toEqual([`${id}-col-e1`, `${id}-col-r1`])
  expect(screen.getByTestId(`${id}-loose-name`)).toHaveTextContent('Hors catégorie (ne compte pas)')
  expect(screen.getByTestId(`${id}-col-b1-value`)).toHaveTextContent('18 / 20')
  // An override on a quiz: the professor's grade and the student's own result.
  expect(screen.getByTestId(`${id}-col-q1-override`)).toHaveTextContent('Note fixée par l’enseignant')
  expect(screen.getByTestId(`${id}-col-q1-own`)).toHaveTextContent('Votre résultat au quiz : 9 / 20')
  // Missing counts 0; excused; pending: said, never a number.
  expect(screen.getByTestId(`${id}-col-q2-status`)).toHaveTextContent('Absent · compte 0')
  expect(screen.getByTestId(`${id}-col-q3-status`)).toHaveTextContent('Dispensé')
  expect(screen.getByTestId(`${id}-col-q3-override`)).toHaveTextContent('Ce quiz ne compte pas pour vous')
  expect(screen.getByTestId(`${id}-col-m1-status`)).toHaveTextContent('En attente')
  expect(screen.queryByTestId(`${id}-col-m1-value`)).not.toBeInTheDocument()
  // A manual grade in its points, with its value on 20; under the pass mark even with the rattrapage? No: 15 counts.
  expect(screen.getByTestId(`${id}-col-e1-value`)).toHaveTextContent('12,5 / 40')
  expect(screen.getByTestId(`${id}-col-e1-on20`)).toHaveTextContent('soit 6,25 / 20')
  expect(screen.getByTestId(`${id}-col-e1-counts`)).toHaveTextContent('Avec le rattrapage, compte 15 / 20')
  expect(screen.getByTestId(`${id}-col-e1-value`)).not.toHaveClass('text-danger-fg')
  expect(screen.getByTestId(`${id}-col-r1-replaces`)).toHaveTextContent('Rattrapage de « Examen écrit »')
  // The class's numbers from five grades; a note under five.
  expect(screen.getByTestId(`${id}-col-q1-stats-text`)).toHaveTextContent('Classe : moyenne 10,5 / 20 · médiane 11 · notes comptées : 5')
  expect([0, 1, 2, 3].map((i) => screen.getByTestId(`${id}-col-q1-stats-bucket-${i}-count`).textContent)).toEqual(['1', '1', '2', '1'])
  expect(screen.getByTestId(`${id}-col-q1-stats-bucket-2-bar`)).toHaveStyle({ height: '100%' })
  expect(screen.getByTestId(`${id}-col-q1-stats-bucket-0`)).toHaveAttribute('title', 'De 0 à 5 : 1')
  expect(screen.getByTestId(`${id}-col-q2-stats-hidden`)).toHaveTextContent('Pas assez de notes pour afficher les statistiques de la classe.')
  expect(screen.queryByTestId(`${id}-col-q2-stats`)).not.toBeInTheDocument()
  // The averages: the whole category has one, the other waits; no final yet.
  expect(screen.getByTestId(`${id}-category-ex-average`)).toHaveTextContent('Moyenne : 15 / 20')
  expect(screen.getByTestId(`${id}-category-cc-average`)).toHaveTextContent('Moyenne une fois toutes les notes publiées')
  expect(screen.getByTestId(`${id}-final-pending`)).toHaveTextContent('La moyenne générale s’affichera une fois toutes les notes publiées.')
  expect(screen.queryByTestId(`${id}-final-value`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // Live: another class's publication reads nothing; this class's reads again and the final appears.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  api.set(ALL)
  const before = api.calls('GET /app/me/classes/k1/grades').length
  act(() => r.sockets.last.receive({ type: 'grade.published', topic: 'user:s1', seq: 1, id: 'e1', data: { class: 'other' } }))
  expect(api.calls('GET /app/me/classes/k1/grades')).toHaveLength(before)
  act(() => r.sockets.last.receive({ type: 'grade.published', topic: 'user:s1', seq: 2, id: 'e2', data: { class: 'k1' } }))
  expect(await screen.findByTestId(`${id}-final-value`)).toHaveTextContent('12 / 20')
  expect(screen.getByTestId(`${id}-final-passed`)).toHaveTextContent('Validé')
  expect(screen.getByTestId(`${id}-category-cc-average`)).toHaveTextContent('Moyenne : 7 / 20')
  expectEveryElementHasTestId(r.container)
  // A withdrawn publication: everything goes at once.
  api.set(EMPTY)
  act(() => r.sockets.last.receive({ type: 'grade.unpublished', topic: 'user:s1', seq: 3, id: 'e3', data: { class: 'k1' } }))
  expect(await screen.findByTestId(`${id}-none`)).toHaveTextContent('Aucune note publiée pour l’instant.')
  expect(screen.queryByTestId(`${id}-col-q1`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
})

test('a failed final is marked; a final without a counted grade says so', async () => {
  const api = setup({ ...ALL, final: 8.5, passed: false })
  const r = renderApp('/home/grades')
  expect(await screen.findByTestId('grades-k1-final-value')).toHaveTextContent('8,5 / 20')
  expect(screen.getByTestId('grades-k1-final-value')).toHaveClass('text-danger-fg')
  expect(screen.getByTestId('grades-k1-final-passed')).toHaveTextContent('Non validé')
  // A missing grade is under the pass mark: no value to colour, a red badge.
  expect(screen.getByTestId('grades-k1-col-q2')).toHaveAttribute('data-status', 'missing')
  api.set({ ...ALL, final: null, passed: null, categories: ALL.categories.map((c) => ({ ...c, average: null })) })
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  act(() => r.sockets.last.receive({ type: 'grade.published', topic: 'user:s1', seq: 1, id: 'e1', data: { class: 'k1' } }))
  expect(await screen.findByTestId('grades-k1-final-pending')).toHaveTextContent('Aucune note comptée pour l’instant.')
  expect(screen.getByTestId('grades-k1-category-cc-average')).toHaveTextContent('Aucune note comptée')
})

test('the class page shows the same grades in its section; the Grades tab is empty without a class', async () => {
  setup(SOME)
  const r = renderApp('/home/classes/k1?tab=grades')
  expect(await screen.findByTestId('student-class-grades-col-q1-value')).toHaveTextContent('14 / 20')
  expect(screen.getByTestId('student-class-section-grades-title')).toHaveTextContent('Notes')
  expect(screen.getByTestId('student-class-grades-col-q2-stats-hidden')).toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  r.unmount()

  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [{ ...CLASS, status: 'pending' }] }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
  const again = renderApp('/home/grades')
  expect(await screen.findByTestId('grades-empty-title')).toHaveTextContent('Pas encore de notes')
  expect(screen.queryByTestId('grades-class-k1')).not.toBeInTheDocument()
  expectEveryElementHasTestId(again.container)
})

test('the grades in Arabic; the new keys exist in both languages', async () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('myGrades.') || k.startsWith('details.'))
  expect(keys(ar).sort()).toEqual(keys(fr).sort())
  expect(keys(fr).filter((k) => k.startsWith('myGrades.')).length).toBeGreaterThan(15)
  setup(SOME, { ...STUDENT, locale: 'ar', prefs_saved: true })
  const r = renderApp('/home/grades')
  await screen.findByTestId('grades-k1-col-q2-status')
  await waitFor(() => expect(screen.getByTestId('grades-k1-col-q2-status')).toHaveTextContent('غائب · تُحتسب 0'))
  expect(screen.getByTestId('grades-k1-col-q2-stats-hidden')).toHaveTextContent('عدد النقط غير كافٍ لعرض إحصائيات القسم.')
  expect(screen.getByTestId('grades-k1-final-pending')).toHaveTextContent('سيظهر المعدل العام بعد نشر جميع النقط.')
  expectEveryElementHasTestId(r.container)
})

test('the categories and the final are flat cards (no shadow), also in Arabic', async () => {
  setup({ ...ALL, final: 8.5, passed: false }, { ...STUDENT, locale: 'ar', prefs_saved: true })
  const r = renderApp('/home/grades')
  const card = await screen.findByTestId('grades-k1-category-cc')
  expect(card).toHaveClass('border')
  expect(card.className).not.toMatch(/shadow/)
  expect(screen.getByTestId('grades-k1-final').className).not.toMatch(/shadow/)
  expect(screen.getByTestId('grades-k1-final-value')).toHaveClass('text-danger-fg')
  expect(r.container.innerHTML).not.toMatch(/ (ml|mr|pl|pr|left|right)-\d/)
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

// The student's feedback (M5-T05): an assignment's comment under its grade,
// the rubric's detail when the professor shows it.
const FEEDBACK: MyGrades = {
  ...EMPTY,
  columns: [
    col('a1', {
      title: 'Rapport',
      max_points: 10,
      category_id: null,
      cell: { status: 'graded', value: 20, points: 10 },
      feedback: {
        comment: 'Bon travail.\nRevoyez la conclusion.',
        rubric: {
          title: 'Rapport écrit',
          total: 13.5,
          capped: true,
          criteria: [
            { title: 'Fond', description: '', level: 'Bien', level_description: 'Clair et juste.', points: 4, max_points: 4, comment: 'Solide.' },
            { title: 'Forme', description: '', level: 'Moyen', level_description: '', points: 9.5, max_points: 12, comment: '' },
          ],
        },
      },
    }),
    col('a2', { title: 'Exposé', category_id: null, cell: { status: 'graded', value: 14, points: 14 }, feedback: { comment: 'Clair.', rubric: null } }),
    col('a3', { title: 'Mémoire', category_id: null, cell: { status: 'graded', value: 11, points: 11 } }),
  ],
}

test('an assignment feedback: the comment as typed, the rubric criteria when shown, nothing when none; live', async () => {
  const api = setup(FEEDBACK, { ...STUDENT, locale: 'fr', prefs_saved: true })
  const r = renderApp('/home/grades')
  const id = 'grades-k1-col-a1-feedback'
  await waitFor(() => expect(screen.getByTestId(`${id}-comment-label`)).toHaveTextContent('Commentaire de l’enseignant'))
  // Plain text, line breaks kept (never Markdown).
  expect(screen.getByTestId(`${id}-comment-text`).textContent).toBe('Bon travail.\nRevoyez la conclusion.')
  expect(screen.getByTestId(`${id}-comment-text`)).toHaveClass('whitespace-pre-wrap')
  expect(screen.getByTestId(`${id}-rubric-toggle`)).toHaveTextContent('Détail de la grille « Rapport écrit »')
  expect(screen.getByTestId(`${id}-criterion-0-title`)).toHaveTextContent('Fond')
  expect(screen.getByTestId(`${id}-criterion-0-points`)).toHaveTextContent('4 / 4')
  expect(screen.getByTestId(`${id}-criterion-0-level`)).toHaveTextContent('Bien : Clair et juste.')
  expect(screen.getByTestId(`${id}-criterion-0-comment`)).toHaveTextContent('Solide.')
  expect(screen.getByTestId(`${id}-criterion-1-points`)).toHaveTextContent('9,5 / 12')
  expect(screen.getByTestId(`${id}-criterion-1-level`)).toHaveTextContent('Moyen')
  expect(screen.queryByTestId(`${id}-criterion-1-comment`)).toBeNull()
  expect(screen.getByTestId(`${id}-rubric-total`)).toHaveTextContent('Total de la grille : 13,5 pts, note plafonnée à 10')
  // The comment only (the rubric not shown); no feedback at all.
  expect(screen.getByTestId('grades-k1-col-a2-feedback-comment-text')).toHaveTextContent('Clair.')
  expect(screen.queryByTestId('grades-k1-col-a2-feedback-rubric')).toBeNull()
  expect(screen.queryByTestId('grades-k1-col-a3-feedback')).toBeNull()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  // Withdrawn: the feedback goes with the grade.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  api.set(EMPTY)
  act(() => r.sockets.last.receive({ type: 'grade.unpublished', topic: 'user:s1', seq: 1, id: 'e1', data: { class: 'k1' } }))
  expect(await screen.findByTestId('grades-k1-none')).toBeInTheDocument()
  expect(screen.queryByTestId(id)).toBeNull()
})

test('an uncapped rubric total in Arabic', async () => {
  const f = FEEDBACK.columns[0]!.feedback!
  setup({ ...FEEDBACK, columns: [{ ...FEEDBACK.columns[0]!, feedback: { ...f, rubric: { ...f.rubric!, capped: false, total: 8 } } }] }, { ...STUDENT, locale: 'ar', prefs_saved: true })
  const r = renderApp('/home/grades')
  await waitFor(() => expect(screen.getByTestId('grades-k1-col-a1-feedback-comment-label')).toHaveTextContent('تعليق الأستاذ'))
  expect(screen.getByTestId('grades-k1-col-a1-feedback-rubric-total')).toHaveTextContent('مجموع الشبكة')
  expectEveryElementHasTestId(r.container)
})

test('a cell the category left out is marked "non comptée" with its grade struck', async () => {
  setup({
    ...ALL,
    columns: [col('q1', { kind: 'quiz', title: 'Quiz 1', cell: { status: 'graded', value: 4, dropped: true } }), col('q2', { kind: 'quiz', title: 'Quiz 2', cell: { status: 'graded', value: 14 } })],
  }, { ...STUDENT, locale: 'fr', prefs_saved: true })
  const { container } = renderApp('/home/grades')
  const id = 'grades-k1'
  expect(await screen.findByTestId(`${id}-col-q1-dropped`)).toHaveTextContent('non comptée')
  expect(screen.getByTestId(`${id}-col-q1-dropped-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${id}-col-q1-value`)).toHaveClass('line-through')
  expect(screen.queryByTestId(`${id}-col-q2-dropped`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a published grade not counted yet is marked provisional (GF-T01)', async () => {
  setup({
    ...ALL,
    columns: [col('q1', { kind: 'quiz', title: 'Quiz 1', provisional: true, cell: { status: 'graded', value: 9 } }), col('q2', { kind: 'quiz', title: 'Quiz 2', cell: { status: 'graded', value: 14 } })],
  }, { ...STUDENT, locale: 'fr', prefs_saved: true })
  const { container } = renderApp('/home/grades')
  const id = 'grades-k1'
  expect(await screen.findByTestId(`${id}-col-q1-provisional`)).toHaveTextContent('ne compte pas encore dans votre moyenne')
  expect(screen.queryByTestId(`${id}-col-q2-provisional`)).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})
