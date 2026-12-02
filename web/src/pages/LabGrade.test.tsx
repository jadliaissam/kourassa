import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { completeBook, type BookColumnInput } from '../test/gradebook'
import { publishGrades, type BookCell, type Gradebook } from '../workspace/gradebook-api'
import type { Lab, LabGrid } from '../workspace/labs-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The lab's grade (M4-T07): "Noter ce TP sur 20" on the lab's editor, the
// grades typed in the progress grid's grade column (the gradebook's cell
// write), and the lab's column in the gradebook.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const RULES = { scale: 20, pass_mark: 10, rattrapage_rule: 'best_of_two', final_rounding: 0, grade_release: 'manual' } as const
const CATEGORIES = [{ id: 'cat-tp', name: 'TP', weight: 1, position: 0, drop_lowest: 0 }, { id: 'cat-ex', name: 'Examen', weight: 2, position: 1, drop_lowest: 0 }]
const LAB: Lab = {
  id: 'l1', kind: 'normal', title: 'TP Jointures', state: 'open', session_id: null, session_status: null, session_at: null, opens_at: null, closes_at: null,
  exercises: 1, updated_at: '', body_md: '', created_at: '', files: [],
  exercises_list: [{ id: 'e1', position: 0, title: 'Ex 1', body_md: '', file: null, released_at: null, updated_at: '' }], grade: null,
}
const GRID: LabGrid = {
  students: [{ member_id: 'm1', name: 'Amina Benali', extension_until: null }, { member_id: 'm2', name: 'Badr Alaoui', extension_until: null }, { member_id: 'm3', name: 'Chaïma Idrissi', extension_until: null }],
  submissions: [],
  extensions: [],
}

/**
 * A lab and its class's gradebook: grading the lab adds its column (over
 * 20, in the category); a grade typed is stored in the column. Removing the
 * grade is refused while a grade is held (unless `allowRemove`).
 */
function backend({ graded = false, archived = false, overridden = [] as string[], bookFails = false } = {}) {
  let lab: Lab = graded ? { ...LAB, grade: { column_id: 'col', category_id: 'cat-tp', published_at: null } } : LAB
  const grades = new Map<string, number>()
  const names = GRID.students.map((s) => ({ member_id: s.member_id, name: s.name, group_ids: [] as string[] }))
  const column = (): BookColumnInput | null =>
    lab.grade ? { id: 'col', kind: 'manual', title: lab.title, category_id: lab.grade.category_id, replaces_id: null, max_points: 20, state: 'open', closes_at: null, published_at: null, lab_id: 'l1', graded: grades.size, mean: null } : null
  const cell = (m: string): BookCell => {
    if (overridden.includes(m)) return { status: 'graded', value: 12, points: 12, overridden: true, reason: 'r', raw: 8 }
    const g = grades.get(m)
    return g === undefined ? { status: 'pending', value: null } : { status: 'graded', value: g, points: g }
  }
  const row = (s: (typeof names)[number]) => {
    const c = column()
    return { ...s, cells: c ? [cell(s.member_id)] : [], averages: [null, null], final: null, final_rounded: null, passed: null }
  }
  const book = (): Gradebook => {
    const c = column()
    return completeBook({
      rules: RULES,
      categories: CATEGORIES,
      columns: c ? [c] : [],
      students: names.map(row),
      server_time: '2026-11-12T10:00:00Z',
    })
  }
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T10:00:00Z' : null } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/grading': () => json(200, { rules: RULES, categories: CATEGORIES }),
      'GET /app/classes/k/labs': () => json(200, { labs: [lab] }),
      'GET /app/classes/k/labs/l1': () => json(200, { lab }),
      'GET /app/classes/k/labs/l1/submissions': () => json(200, GRID),
      'GET /app/classes/k/gradebook': () => (bookFails ? apiError(500, 'internal') : json(200, book())),
      'POST /app/classes/k/gradebook/publish': () => {
        lab = { ...lab, grade: lab.grade && { ...lab.grade, published_at: '2026-11-12T10:00:00Z' } }
        return json(200, { ...book(), published: 1, notified: 0 })
      },
      'PUT /app/classes/k/labs/l1/grade': (init) => {
        const { category_id } = JSON.parse(String(init!.body)) as { category_id: string | null }
        lab = { ...lab, grade: { column_id: 'col', category_id, published_at: null } }
        return json(200, { lab })
      },
      'DELETE /app/classes/k/labs/l1/grade': () => {
        if (grades.size > 0) return apiError(409, 'has_grades')
        lab = { ...lab, grade: null }
        return json(200, { lab })
      },
      'PUT /app/classes/k/gradebook/columns/col/grades/*': (init, url) => {
        const m = url.pathname.split('/').pop()!
        const { value } = JSON.parse(String(init!.body)) as { value: number | null }
        if (value === null) grades.delete(m)
        else grades.set(m, value)
        return json(200, { student: row(names.find((s) => s.member_id === m)!), column: column(), column_ids: ['col'] })
      },
    },
  })
  return { ...api, grades, get lab() { return lab } }
}

const body = (call: [unknown, RequestInit?] | undefined) => JSON.parse(String(call![1]!.body)) as unknown
const focused = () => document.activeElement as HTMLElement

test('grading on and off on the lab editor', async () => {
  const b = backend()
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  const on = await screen.findByTestId('lab-grade-on')
  expect(screen.getByTestId('lab-grade-on-label')).toHaveTextContent('Noter ce TP sur 20')
  expect(on).not.toBeChecked()
  // The class's categories, the first by default, and "none".
  fireEvent.click(await screen.findByTestId('lab-tabs-tab-settings'))
  const select = screen.getByTestId('lab-grade-category') as HTMLSelectElement
  await waitFor(() => expect(select.value).toBe('cat-tp'))
  expect(within(select).getAllByRole('option').map((o) => o.textContent)).toEqual(['TP', 'Examen', 'Hors catégorie (ne compte pas)'])
  // Not graded: no grade column in the grid, no gradebook link.
  await screen.findByTestId('lab-grid-table')
  expect(screen.queryByTestId('lab-grid-col-grade')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-grade-gradebook')).not.toBeInTheDocument()

  fireEvent.change(select, { target: { value: 'cat-ex' } })
  fireEvent.click(on)
  await waitFor(() => expect(b.calls('PUT /app/classes/k/labs/l1/grade')).toHaveLength(1))
  expect(body(b.calls('PUT /app/classes/k/labs/l1/grade')[0])).toEqual({ category_id: 'cat-ex' })
  await waitFor(() => expect(screen.getByTestId('lab-grade-on')).toBeChecked())
  expect(screen.getByTestId('lab-grade-published')).toHaveTextContent('Notes en brouillon')
  expect(screen.getByTestId('lab-grade-gradebook')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=grades')
  expect(await screen.findByTestId('lab-grid-col-grade')).toHaveTextContent('Note /20')

  // Moved to another category.
  fireEvent.change(screen.getByTestId('lab-grade-category'), { target: { value: 'cat-tp' } })
  await waitFor(() => expect(b.calls('PUT /app/classes/k/labs/l1/grade')).toHaveLength(2))
  expect(body(b.calls('PUT /app/classes/k/labs/l1/grade')[1])).toEqual({ category_id: 'cat-tp' })

  // A grade held: removal refused, with its message; the lab stays graded.
  b.grades.set('m1', 12)
  fireEvent.click(screen.getByTestId('lab-grade-on'))
  expect(await screen.findByTestId('lab-grade-error')).toHaveTextContent('Des notes sont saisies pour ce TP')
  expect(screen.getByTestId('lab-grade-on')).toBeChecked()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // Nothing held: removed.
  b.grades.clear()
  fireEvent.click(screen.getByTestId('lab-grade-on'))
  await waitFor(() => expect(b.calls('DELETE /app/classes/k/labs/l1/grade')).toHaveLength(2))
  await waitFor(() => expect(screen.getByTestId('lab-grade-on')).not.toBeChecked())
  expect(screen.queryByTestId('lab-grade-error')).not.toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('lab-grid-col-grade')).not.toBeInTheDocument())
})

test('grades typed from the lab: Enter saves and goes down, a wrong entry stays marked, an override is shown', async () => {
  const b = backend({ graded: true, overridden: ['m3'] })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  const first = await screen.findByTestId('lab-grid-grade-m1-input')
  expect(first).toHaveAccessibleName('Note de Amina Benali sur 20')
  first.focus()
  fireEvent.change(first, { target: { value: '14,5' } })
  fireEvent.keyDown(first, { key: 'Enter' })
  await waitFor(() => expect(focused()).toHaveAttribute('data-testid', 'lab-grid-grade-m2-input'))
  await waitFor(() => expect(b.calls('PUT /app/classes/k/gradebook/columns/col/grades/m1')).toHaveLength(1))
  expect(body(b.calls('PUT /app/classes/k/gradebook/columns/col/grades/m1')[0])).toEqual({ value: 14.5 })
  await waitFor(() => expect(screen.getByTestId('lab-grid-grade-m1-input')).toHaveValue('14,5'))

  // Over 20: not sent, marked, the focus stays.
  const second = screen.getByTestId('lab-grid-grade-m2-input')
  fireEvent.change(second, { target: { value: '25' } })
  fireEvent.keyDown(second, { key: 'Enter' })
  expect(second).toHaveAttribute('aria-invalid', 'true')
  expect(focused()).toBe(second)
  // Escape gives it up.
  fireEvent.keyDown(second, { key: 'Escape' })
  expect(second).toHaveValue('')
  expect(second).not.toHaveAttribute('aria-invalid')
  // The same grade again is not sent; emptying a grade removes it.
  first.focus()
  fireEvent.change(first, { target: { value: '14.5' } })
  fireEvent.blur(first)
  fireEvent.change(first, { target: { value: '' } })
  fireEvent.blur(first)
  await waitFor(() => expect(b.calls('PUT /app/classes/k/gradebook/columns/col/grades/m1')).toHaveLength(2))
  expect(body(b.calls('PUT /app/classes/k/gradebook/columns/col/grades/m1')[1])).toEqual({ value: null })

  // An overridden grade is shown, not typed in.
  expect(screen.queryByTestId('lab-grid-grade-m3-input')).not.toBeInTheDocument()
  expect(screen.getByTestId('lab-grid-grade-m3-text')).toHaveTextContent('12')
  expect(screen.getByTestId('lab-grid-grade-m3-overridden')).toBeInTheDocument()
  expect(screen.getByTestId('lab-grid-grade-hint')).toHaveTextContent('Entrée enregistre')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('an archived class shows the lab grade read only', async () => {
  const b = backend({ graded: true, archived: true })
  b.grades.set('m1', 9)
  renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grade-on')).toBeDisabled()
  expect(screen.getByTestId('lab-grade-category')).toBeDisabled()
  expect(await screen.findByTestId('lab-grid-grade-m1-text')).toHaveTextContent('9')
  expect(screen.queryByTestId('lab-grid-grade-m2-input')).not.toBeInTheDocument()
})

test('a failed gradebook read is said below the grid; the grade cells wait no more', async () => {
  backend({ graded: true, bookFails: true })
  renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grid-grades-load-error')).toBeInTheDocument()
  expect(screen.getByTestId('lab-grid-grade-m1-none')).toBeInTheDocument()
  expect(screen.queryByTestId('lab-grid-grade-m1-loading')).not.toBeInTheDocument()
})

test('a pushed close reads the gradebook again; a publication refreshes the lab badge', async () => {
  const b = backend({ graded: true })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  await screen.findByTestId('lab-grid-grade-m1-input')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
  const reads = b.calls('GET /app/classes/k/gradebook').length
  act(() => r.sockets.last.receive({ type: 'lab.state_changed', topic: 'lab:l1', ts: '2026-11-12T10:00:00Z', data: { lab_id: 'l1', state: 'closed' } }))
  await waitFor(() => expect(b.calls('GET /app/classes/k/gradebook').length).toBeGreaterThan(reads))

  expect(screen.getByTestId('lab-grade-published')).toHaveTextContent('Notes en brouillon')
  await act(() => publishGrades(r.app.queryClient, 'k', ['col']))
  await waitFor(() => expect(screen.getByTestId('lab-grade-published')).toHaveTextContent('Notes publiées'))
})

test('the gradebook shows the lab column, linked to its lab', async () => {
  backend({ graded: true })
  const r = renderApp('/workspace/org-a/classes/k?tab=grades')
  const link = await screen.findByTestId('gradebook-col-col-lab')
  expect(link).toHaveAttribute('href', '/workspace/org-a/classes/k/labs/l1')
  expect(link).toHaveTextContent('TP Jointures')
  expect(screen.getByTestId('gradebook-col-col-lab-badge')).toHaveTextContent('TP')
  expect(screen.getByTestId('gradebook-col-col')).toHaveAttribute('data-lab', 'true')
  // Its form is the lab's: no edit button.
  expect(screen.queryByTestId('gradebook-col-col-edit')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
})

test('the lab grade in Arabic; the new keys exist in both languages', async () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('labs.grade.') || k.startsWith('gradebook.lab') || k === 'gradebook.error.labColumn')
  expect(keys(ar).sort()).toEqual(keys(fr).sort())
  expect(keys(fr).length).toBeGreaterThanOrEqual(20)
  // The professor reads Arabic.
  const b = backend({ graded: true })
  b.state.account = { ...PROF, locale: 'ar', prefs_saved: true }
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grade-on-label')).toHaveTextContent('تنقيط هذه الأعمال التطبيقية على 20')
  expect(await screen.findByTestId('lab-grid-col-grade')).toHaveTextContent('النقطة /20')
  expectEveryElementHasTestId(r.container)
})
