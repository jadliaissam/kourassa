import { vi } from 'vitest'
import { stubDesktopViewport } from '../test/viewport'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { zonedDayStart } from '../i18n/format'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { completeBook, type BookColumnInput } from '../test/gradebook'
import { entryOf, pointsOf, type BookCell, type BookStudent, type Gradebook } from '../workspace/gradebook-api'

stubDesktopViewport()

// The gradebook grid (M3-T14): keyboard entry of a manual column's grades,
// manual columns, overrides with their marker, the markers for missing and
// below-pass grades, the group filter.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const RULES = { scale: 20, pass_mark: 10, rattrapage_rule: 'best_of_two', final_rounding: 0, grade_release: 'manual' } as const

interface Override {
  value: number | null
  excused: boolean
  reason: string
}

/**
 * A small gradebook server: one category ("Examens") holding a quiz (scores
 * given per student) and the manual columns; the final is the mean of the
 * counted cells. `missing` students have no quiz score after its close.
 */
function backend({ students = 3, archived = false, quiz = {} as Record<string, number>, missing = [] as string[], groups = false, toGrade = [] as string[], dropped = [] as string[], provisional = [] as string[], presentation = {} as Record<string, BookCell> } = {}) {
  const names = Array.from({ length: students }, (_, i) => ({ member_id: `m${i + 1}`, name: `Étudiant ${String(i + 1).padStart(2, '0')}`, group_ids: groups && i % 2 === 0 ? ['g-td1'] : [] }))
  let columns: Omit<BookColumnInput, 'graded' | 'mean'>[] = [
    { id: 'q1', kind: 'quiz', title: 'Quiz 1', category_id: 'cat', replaces_id: null, max_points: 10, state: 'closed', closes_at: '2026-11-01T10:00:00Z', published_at: null },
    { id: 'x1', kind: 'manual', title: 'Examen écrit', category_id: 'cat', replaces_id: null, max_points: 40, state: 'open', closes_at: null, published_at: null },
  ]
  // A presentation column: its cells come from the presentations' marks (`presentation`, by member).
  if (Object.keys(presentation).length) columns.push({ id: 'p1', kind: 'manual', title: 'Exposés', category_id: 'cat', replaces_id: null, max_points: 20, state: 'open', closes_at: null, published_at: null, presentation: true })
  // Provisional columns (GF-T01): counted in no average until added to the gradebook.
  columns = columns.map((c) => (provisional.includes(c.id) ? { ...c, final_at: null } : c))
  const grades = new Map<string, number>()
  const excluded = new Set<string>()
  const overrides = new Map<string, Override>()
  let n = 1
  const cell = (c: (typeof columns)[number], m: string): BookCell => {
    const key = `${m}:${c.id}`
    let out: BookCell = { status: 'pending', value: null }
    if (c.presentation) out = presentation[m] ?? out
    else if (c.kind === 'manual') {
      const g = grades.get(key)
      if (g !== undefined) out = { status: 'graded', value: (g / c.max_points) * 20, points: g }
    } else if (quiz[m] !== undefined) out = { status: 'graded', value: quiz[m] }
    else if (missing.includes(m)) out = { status: 'missing', value: 0 }
    // Handed in and not graded (`member:column`): pending, marked.
    if (out.status === 'pending' && toGrade.includes(key)) out = { ...out, to_grade: true }
    // Left out of the category's average (`member:column`).
    if (dropped.includes(key)) out = { ...out, dropped: true }
    const o = overrides.get(key)
    if (!o) return out
    const raw = out.status === 'pending' ? {} : { raw: out.value ?? 0 }
    if (o.excused) return { status: 'excused', value: null, overridden: true, reason: o.reason, ...raw }
    const v = o.value!
    return c.kind === 'manual'
      ? { status: 'graded', value: (v / c.max_points) * 20, points: v, overridden: true, reason: o.reason, ...raw }
      : { status: 'graded', value: v, overridden: true, reason: o.reason, ...raw }
  }
  // A rattrapage grade: the replaced column counts for the better of the two (the class's rule here).
  const row = (s: (typeof names)[number]): BookStudent => {
    const cells = columns.map((c) => cell(c, s.member_id))
    columns.forEach((c, j) => {
      const r = columns.findIndex((x) => x.replaces_id === c.id)
      if (r >= 0 && cells[r]!.status === 'graded') cells[j] = { ...cells[j]!, counts: Math.max(cells[j]!.value ?? 0, cells[r]!.value ?? 0) }
    })
    const counted = cells.filter((c, j) => columns[j]!.category_id === 'cat' && !columns[j]!.replaces_id && columns[j]!.final_at !== null && (c.counts !== undefined || c.status === 'graded' || c.status === 'missing'))
    const final = counted.length ? counted.reduce((sum, c) => sum + (c.counts ?? c.value ?? 0), 0) / counted.length : null
    return { ...s, cells, averages: [final], final, final_rounded: final === null ? null : Math.round(final * 100) / 100, passed: final === null ? null : final >= 10 }
  }
  const col = (c: (typeof columns)[number]): BookColumnInput => {
    const values = names.map((s) => cell(c, s.member_id)).filter((x) => x.status === 'graded')
    const waiting = names.filter((s) => cell(c, s.member_id).to_grade).length
    return { ...c, graded: values.length, mean: values.length ? values.reduce((sum, x) => sum + (x.value ?? 0), 0) / values.length : null, to_grade: waiting }
  }
  const book = (): Gradebook => completeBook({
    rules: RULES,
    categories: [{ id: 'cat', name: 'Examens', weight: 1, position: 0, drop_lowest: 0 }],
    columns: columns.map(col),
    students: names.map(row),
    excluded: [...excluded],
    server_time: '2026-11-12T10:00:00Z',
  })
  const target = (url: URL) => {
    const p = url.pathname.split('/')
    return { c: columns.find((x) => x.id === p[6])!, m: p[8]! }
  }
  const answer = (c: (typeof columns)[number], m: string) => {
    const b = book()
    return json(200, { student: b.students.find((s) => s.member_id === m)!, column: b.columns.find((x) => x.id === c.id)!, column_ids: columns.map((x) => x.id), summary: b.summary })
  }
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T10:00:00Z' : null } }),
      'GET /app/classes/k/groups': () => json(200, { groups: groups ? [{ id: 'g-td1', kind: 'td', name: 'TD1', members: 2 }] : [] }),
      'GET /app/classes/k/grading': () => json(200, { rules: RULES, categories: [{ id: 'cat', name: 'Examens', weight: 1, share: 1, position: 0, updated_at: '' }] }),
      'GET /app/classes/k/gradebook': () => json(200, book()),
      'POST /app/classes/k/gradebook/columns': (init) => {
        const b = JSON.parse(String(init!.body)) as { title: string; category_id: string | null; max_points: number; closes_at: string | null; replaces_id?: string }
        if (b.replaces_id && columns.some((c) => c.replaces_id === b.replaces_id)) return apiError(409, 'rattrapage_exists')
        const made = { id: `x${++n}`, kind: 'manual' as const, state: 'open' as const, ...b, replaces_id: b.replaces_id ?? null, published_at: null }
        // As the server lists it: right after the column it replaces, under its category.
        const at = columns.findIndex((c) => c.id === b.replaces_id)
        if (at >= 0) columns.splice(at + 1, 0, { ...made, category_id: columns[at]!.category_id })
        else columns.push(made)
        return json(201, book())
      },
      'POST /app/classes/k/gradebook/publish': (init) => {
        const b = JSON.parse(String(init!.body)) as { all?: boolean; assessment_ids?: string[]; confirm_ungraded?: boolean }
        if (!b.confirm_ungraded && columns.some((c) => c.published_at === null && (b.all || b.assessment_ids!.includes(c.id)) && (col(c).to_grade ?? 0) > 0)) return apiError(409, 'ungraded_work')
        const before = columns.filter((c) => c.published_at === null).length
        columns = columns.map((c) => (c.published_at === null && (b.all || b.assessment_ids!.includes(c.id)) ? { ...c, published_at: '2026-11-12T10:00:00Z' } : c))
        const published = before - columns.filter((c) => c.published_at === null).length
        return json(200, { ...book(), published, notified: published ? names.length : 0 })
      },
      'POST /app/classes/k/gradebook/finalize': (init) => {
        const b = JSON.parse(String(init!.body)) as { assessment_ids: string[]; confirm_ungraded?: boolean }
        if (!b.confirm_ungraded && columns.some((c) => c.final_at === null && b.assessment_ids.includes(c.id) && (col(c).to_grade ?? 0) > 0)) return apiError(409, 'ungraded_work')
        const changed = columns.filter((c) => c.final_at === null && b.assessment_ids.includes(c.id)).length
        columns = columns.map((c) => (c.final_at === null && b.assessment_ids.includes(c.id) ? { ...c, final_at: '2026-11-12T10:00:00Z' } : c))
        return json(200, { ...book(), changed })
      },
      'POST /app/classes/k/gradebook/unfinalize': (init) => {
        const b = JSON.parse(String(init!.body)) as { assessment_ids: string[] }
        const changed = columns.filter((c) => c.final_at !== null && b.assessment_ids.includes(c.id)).length
        columns = columns.map((c) => (b.assessment_ids.includes(c.id) ? { ...c, final_at: null } : c))
        return json(200, { ...book(), changed })
      },
      'POST /app/classes/k/gradebook/unpublish': (init) => {
        const b = JSON.parse(String(init!.body)) as { assessment_ids: string[] }
        columns = columns.map((c) => (b.assessment_ids.includes(c.id) ? { ...c, published_at: null } : c))
        return json(200, { ...book(), published: b.assessment_ids.length, notified: 0 })
      },
      'PUT /app/classes/k/gradebook/columns/*': (init, url) => {
        const b = JSON.parse(String(init!.body)) as { title: string; category_id: string | null; max_points: number; closes_at: string | null }
        columns = columns.map((c) => (c.id === url.pathname.split('/').pop() ? { ...c, ...b } : c))
        return json(200, book())
      },
      'DELETE /app/classes/k/gradebook/columns/*': (_init, url) => {
        if (columns.some((c) => c.replaces_id === url.pathname.split('/').pop())) return apiError(409, 'has_rattrapage')
        columns = columns.filter((c) => c.id !== url.pathname.split('/').pop())
        return json(200, book())
      },
      'PUT /app/classes/k/gradebook/columns/*/excluded': (init, url) => {
        const { excluded: on } = JSON.parse(String(init!.body)) as { excluded: boolean }
        const id = url.pathname.split('/')[6]!
        if (columns.some((c) => c.id === id && c.replaces_id)) return apiError(409, 'rattrapage_column')
        if (on) excluded.add(id)
        else excluded.delete(id)
        return json(200, book())
      },
      'PUT /app/classes/k/gradebook/columns/*/grades/*': (init, url) => {
        const { c, m } = target(url)
        const { value } = JSON.parse(String(init!.body)) as { value: number | null }
        if (value !== null && value > c.max_points) return apiError(400, 'invalid_value')
        if (value === null) grades.delete(`${m}:${c.id}`)
        else grades.set(`${m}:${c.id}`, value)
        return answer(c, m)
      },
      'PUT /app/classes/k/gradebook/columns/*/overrides/*': (init, url) => {
        const { c, m } = target(url)
        overrides.set(`${m}:${c.id}`, JSON.parse(String(init!.body)) as Override)
        return answer(c, m)
      },
      'DELETE /app/classes/k/gradebook/columns/*/overrides/*': (_init, url) => {
        const { c, m } = target(url)
        overrides.delete(`${m}:${c.id}`)
        return answer(c, m)
      },
    },
  })
  const sent = (method: string, suffix: RegExp) =>
    api.fetchMock.mock.calls
      .filter(([i, init]) => (init?.method ?? 'GET') === method && suffix.test(new URL(String(i), 'http://localhost').pathname))
      .map(([i, init]) => ({ path: new URL(String(i), 'http://localhost').pathname, body: init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : null }))
  return { ...api, sent }
}

const cellId = (m: string, c: string) => `gradebook-cell-${m}-${c}`
const focused = () => document.activeElement as HTMLElement
const key = (k: string, more: Partial<KeyboardEventInit> = {}) => fireEvent.keyDown(focused(), { key: k, ...more })
const focusIs = (id: string) => waitFor(() => expect(focused()).toHaveAttribute('data-testid', id))

test('keyboard only: 40 grades typed down a manual column, each saved in order', async () => {
  const { sent } = backend({ students: 45 })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  const first = await screen.findByTestId(cellId('m1', 'q1'), {}, { timeout: 15000 })
  // One cell is in the tab order; the arrows go to the manual column.
  expect(first).toHaveAttribute('tabindex', '0')
  expect(screen.getByTestId(cellId('m2', 'q1'))).toHaveAttribute('tabindex', '-1')
  first.focus()
  key('ArrowRight')
  await focusIs(cellId('m1', 'x1'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  for (let i = 1; i <= 40; i++) {
    const m = `m${i}`
    // A digit starts the entry; the rest is typed; Enter saves and goes down.
    key(String((i % 9) + 1))
    const input = await screen.findByTestId(`${cellId(m, 'x1')}-input`)
    expect(input).toHaveFocus()
    expect(input).toHaveValue(String((i % 9) + 1))
    fireEvent.change(input, { target: { value: i % 2 ? `${i},5` : String(i) } })
    key('Enter')
    await focusIs(cellId(`m${i + 1}`, 'x1'))
  }
  // The grid is virtualized: a row below the first screen is not rendered, the one holding the focus is.
  expect(screen.queryByTestId('gradebook-row-m35')).not.toBeInTheDocument()
  expect(screen.getByTestId('gradebook-row-m41')).toBeInTheDocument()
  await waitFor(() => expect(sent('PUT', /\/grades\//)).toHaveLength(40))
  const puts = sent('PUT', /\/grades\//)
  expect(puts.map((p) => p.path.split('/').pop())).toEqual(Array.from({ length: 40 }, (_, i) => `m${i + 1}`))
  expect(puts[0]!.body).toEqual({ value: 1.5 })
  expect(puts[39]!.body).toEqual({ value: 40 })
  // The answers are in: the grade in the column's points, the final on 20.
  await waitFor(() => expect(screen.getByTestId(`${cellId('m1', 'x1')}-value`)).toHaveTextContent('1,5'))
  expect(screen.getByTestId('gradebook-final-m1')).toHaveTextContent('0,75')
  key('ArrowUp')
  await focusIs(cellId('m40', 'x1'))
  await waitFor(() => expect(screen.getByTestId(`${cellId('m40', 'x1')}-value`)).toHaveTextContent('40'))
  expect(screen.getByTestId('gradebook-final-m40')).toHaveTextContent('20')
  key('ArrowUp')
  await focusIs(cellId('m39', 'x1'))
  expect(screen.getByTestId('gradebook-final-m39')).toHaveTextContent('19,75')
  expect(screen.getByTestId('gradebook-col-x1-mean')).toHaveTextContent('moy.')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
}, 90000)

test('an entry that is not a grade stays open; Escape gives up; Tab saves and goes to the next column; an emptied cell is cleared', async () => {
  const { sent } = backend()
  renderApp('/workspace/org-a/classes/k?tab=grades')
  ;(await screen.findByTestId(cellId('m1', 'x1'))).focus()
  key('Enter')
  const input = await screen.findByTestId(`${cellId('m1', 'x1')}-input`)
  fireEvent.change(input, { target: { value: '41' } })
  key('Enter')
  expect(screen.getByTestId(`${cellId('m1', 'x1')}-input`)).toHaveAttribute('aria-invalid', 'true')
  fireEvent.change(screen.getByTestId(`${cellId('m1', 'x1')}-input`), { target: { value: 'abc' } })
  key('Enter')
  expect(screen.getByTestId(`${cellId('m1', 'x1')}-input`)).toHaveAttribute('aria-invalid', 'true')
  key('Escape')
  await focusIs(cellId('m1', 'x1'))
  expect(sent('PUT', /\/grades\//)).toHaveLength(0)

  // 30 / 40 is 15 on 20: with the quiz not taken, the final too.
  key('3')
  fireEvent.change(await screen.findByTestId(`${cellId('m1', 'x1')}-input`), { target: { value: '30' } })
  key('Tab')
  await waitFor(() => expect(sent('PUT', /\/grades\//)).toEqual([{ path: '/app/classes/k/gradebook/columns/x1/grades/m1', body: { value: 30 } }]))
  await waitFor(() => expect(screen.getByTestId('gradebook-final-m1')).toHaveTextContent('15'))
  expect(screen.getByTestId('gradebook-avg-m1-cat')).toHaveTextContent('15')
  // The same value again sends nothing; emptied, the grade is removed.
  ;(await screen.findByTestId(cellId('m1', 'x1'))).focus()
  key('Enter')
  expect(await screen.findByTestId(`${cellId('m1', 'x1')}-input`)).toHaveValue('30')
  key('Enter')
  await focusIs(cellId('m2', 'x1'))
  expect(sent('PUT', /\/grades\//)).toHaveLength(1)
  key('ArrowUp')
  await focusIs(cellId('m1', 'x1'))
  key('Backspace')
  expect(await screen.findByTestId(`${cellId('m1', 'x1')}-input`)).toHaveValue('')
  key('Enter')
  await waitFor(() => expect(sent('PUT', /\/grades\//)[1]!.body).toEqual({ value: null }))
  await waitFor(() => expect(screen.getByTestId('gradebook-final-m1')).toHaveTextContent('–'))
})

test('a refused grade is told and the cell goes back to what is stored', async () => {
  const api = backend()
  renderApp('/workspace/org-a/classes/k?tab=grades')
  ;(await screen.findByTestId(cellId('m1', 'x1'))).focus()
  key('5')
  await screen.findByTestId(`${cellId('m1', 'x1')}-input`)
  const impl = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation(async (input, init) => (init?.method === 'PUT' ? apiError(409, 'class_read_only') : impl(input, init)))
  key('Enter')
  expect(await screen.findByText(/lecture seule/i)).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId(`${cellId('m1', 'x1')}-value`)).toHaveTextContent('·'))
})

test('an answer computed over other columns than the ones shown is not placed: the gradebook is read again', async () => {
  const api = backend()
  renderApp('/workspace/org-a/classes/k?tab=grades')
  ;(await screen.findByTestId(cellId('m1', 'x1'))).focus()
  const reads = () => api.calls('GET /app/classes/k/gradebook').length
  const before = reads()
  // A column was added elsewhere: the server's line has one more cell.
  const impl = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation(async (input, init) => {
    const res = await impl(input, init)
    if (init?.method !== 'PUT') return res
    const a = (await res.json()) as { student: { cells: unknown[] }; column: unknown; column_ids: string[] }
    return json(200, { ...a, student: { ...a.student, cells: [...a.student.cells, { status: 'pending', value: null }] }, column_ids: [...a.column_ids, 'elsewhere'] })
  })
  key('8')
  await screen.findByTestId(`${cellId('m1', 'x1')}-input`)
  key('Enter')
  await waitFor(() => expect(reads()).toBe(before + 1))
  // The read brings the saved grade.
  await waitFor(() => expect(screen.getByTestId(`${cellId('m1', 'x1')}-value`)).toHaveTextContent('8'))
})

test('a quiz cell is read-only: Enter opens its override; the override is marked, explained, changed to an excusal and removed', async () => {
  const { sent } = backend({ quiz: { m1: 8, m2: 14 } })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  const cell = await screen.findByTestId(cellId('m1', 'q1'))
  expect(cell).toHaveAttribute('aria-readonly', 'true')
  // Below the pass mark: marked, and so is the final.
  expect(cell).toHaveAttribute('data-below', 'true')
  expect(screen.getByTestId(cellId('m2', 'q1'))).not.toHaveAttribute('data-below')
  expect(screen.getByTestId('gradebook-final-m1-below')).toBeInTheDocument()
  expect(screen.getByTestId('gradebook-final-m1')).toHaveAttribute('data-passed', 'false')
  expect(screen.getByTestId('gradebook-final-m2')).toHaveAttribute('data-passed', 'true')
  cell.focus()
  // Typing does not edit a quiz's cell.
  key('5')
  expect(screen.queryByTestId(`${cellId('m1', 'q1')}-input`)).not.toBeInTheDocument()
  key('Enter')
  const dialog = await screen.findByTestId('gradebook-override-dialog')
  expect(within(dialog).getByTestId('gradebook-override-dialog-title')).toHaveTextContent('Étudiant 01, Quiz 1')
  expect(screen.getByTestId('gradebook-override-current')).toHaveTextContent('8 / 20')
  expect(screen.getByTestId('gradebook-override-value')).toHaveValue('8')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // A reason is required; a value over 20 is not a grade.
  fireEvent.change(screen.getByTestId('gradebook-override-value'), { target: { value: '21' } })
  fireEvent.click(screen.getByTestId('gradebook-override-save'))
  expect(screen.getByTestId('gradebook-override-value-error')).toBeInTheDocument()
  expect(screen.getByTestId('gradebook-override-reason-error')).toBeInTheDocument()
  expect(sent('PUT', /\/overrides\//)).toHaveLength(0)
  fireEvent.change(screen.getByTestId('gradebook-override-value'), { target: { value: '12,5' } })
  fireEvent.change(screen.getByTestId('gradebook-override-reason'), { target: { value: 'Erreur de barème' } })
  fireEvent.click(screen.getByTestId('gradebook-override-save'))
  await waitFor(() => expect(screen.getByTestId(cellId('m1', 'q1'))).toHaveAttribute('data-overridden', 'true'))
  expect(sent('PUT', /\/overrides\//)).toEqual([{ path: '/app/classes/k/gradebook/columns/q1/overrides/m1', body: { value: 12.5, excused: false, reason: 'Erreur de barème' } }])
  // The marker, the new value, and the reason under the grid once the cell is active again.
  expect(screen.getByTestId(`${cellId('m1', 'q1')}-override`)).toBeInTheDocument()
  expect(screen.getByTestId(`${cellId('m1', 'q1')}-value`)).toHaveTextContent('12,5')
  expect(screen.getByTestId(cellId('m1', 'q1'))).not.toHaveAttribute('data-below')
  await focusIs(cellId('m1', 'q1'))
  expect(screen.getByTestId('gradebook-active-override')).toHaveTextContent('au lieu de 8 / 20')
  expect(screen.getByTestId('gradebook-active-override')).toHaveTextContent('Erreur de barème')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Changed to an excusal with the button under the grid: the cell no longer counts.
  fireEvent.click(screen.getByTestId('gradebook-override'))
  expect(await screen.findByTestId('gradebook-override-reason')).toHaveValue('Erreur de barème')
  fireEvent.change(screen.getByTestId('gradebook-override-mode'), { target: { value: 'excused' } })
  expect(screen.queryByTestId('gradebook-override-value')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('gradebook-override-reason'), { target: { value: 'Certificat médical' } })
  fireEvent.click(screen.getByTestId('gradebook-override-save'))
  await waitFor(() => expect(screen.getByTestId(cellId('m1', 'q1'))).toHaveAttribute('data-status', 'excused'))
  expect(sent('PUT', /\/overrides\//)[1]!.body).toEqual({ value: null, excused: true, reason: 'Certificat médical' })
  expect(screen.getByTestId(`${cellId('m1', 'q1')}-value`)).toHaveTextContent('Disp.')
  expect(screen.getByTestId('gradebook-final-m1')).toHaveTextContent('–')
  // Removed: back to the quiz's score.
  await focusIs(cellId('m1', 'q1'))
  key('Enter')
  fireEvent.click(await screen.findByTestId('gradebook-override-remove'))
  await waitFor(() => expect(screen.getByTestId(cellId('m1', 'q1'))).not.toHaveAttribute('data-overridden'))
  expect(sent('DELETE', /\/overrides\//)).toHaveLength(1)
  expect(screen.getByTestId(`${cellId('m1', 'q1')}-value`)).toHaveTextContent('8')
})

test('a manual cell is excused with Shift+Enter; overridden, it is no longer typed in', async () => {
  const { sent } = backend()
  renderApp('/workspace/org-a/classes/k?tab=grades')
  ;(await screen.findByTestId(cellId('m2', 'x1'))).focus()
  key('Enter', { shiftKey: true })
  expect(await screen.findByTestId('gradebook-override-current')).toHaveTextContent('Pas de note')
  // In the column's points.
  expect(screen.getByTestId('gradebook-override-value-label')).toHaveTextContent('sur 40')
  fireEvent.change(screen.getByTestId('gradebook-override-value'), { target: { value: '36' } })
  fireEvent.change(screen.getByTestId('gradebook-override-reason'), { target: { value: 'Copie retrouvée' } })
  fireEvent.click(screen.getByTestId('gradebook-override-save'))
  await waitFor(() => expect(screen.getByTestId(`${cellId('m2', 'x1')}-value`)).toHaveTextContent('36'))
  expect(sent('PUT', /\/overrides\//)[0]!.body).toEqual({ value: 36, excused: false, reason: 'Copie retrouvée' })
  await focusIs(cellId('m2', 'x1'))
  key('7')
  expect(screen.queryByTestId(`${cellId('m2', 'x1')}-input`)).not.toBeInTheDocument()
  key('Enter')
  expect(await screen.findByTestId('gradebook-override-remove')).toBeInTheDocument()
})

test('a presentation column: its grades come from the presentations, so none is typed; a student with no presentation there is outside', async () => {
  const { sent } = backend({ presentation: { m1: { status: 'graded', value: 16, points: 16 }, m2: { status: 'pending', value: null, to_grade: true }, m3: { status: 'pending', value: null, outside: true } } })
  renderApp('/workspace/org-a/classes/k?tab=grades')
  const cell = await screen.findByTestId(cellId('m1', 'p1'))
  expect(screen.getByTestId('gradebook-col-p1')).toHaveAttribute('data-presentation', 'true')
  expect(screen.getByTestId('gradebook-col-p1-kind')).toHaveTextContent('Exposé')
  expect(cell).toHaveAttribute('aria-readonly', 'true')
  expect(screen.getByTestId(cellId('m3', 'p1'))).toHaveAttribute('data-outside', 'true')
  expect(screen.getByTestId(cellId('m1', 'p1'))).not.toHaveAttribute('data-outside')
  cell.focus()
  key('5')
  expect(screen.queryByTestId(`${cellId('m1', 'p1')}-input`)).not.toBeInTheDocument()
  // Enter opens its override, as for a quiz.
  key('Enter')
  expect(await screen.findByTestId('gradebook-override-dialog')).toBeInTheDocument()
  expect(sent('PUT', /\/grades\//)).toHaveLength(0)
})

test('a missing grade counts 0 and is marked; the group filter keeps its students', async () => {
  backend({ students: 4, quiz: { m1: 15 }, missing: ['m2'], groups: true })
  renderApp('/workspace/org-a/classes/k?tab=grades')
  const cell = await screen.findByTestId(cellId('m2', 'q1'))
  expect(cell).toHaveAttribute('data-status', 'missing')
  expect(screen.getByTestId(`${cellId('m2', 'q1')}-missing`)).toHaveTextContent('abs.')
  expect(screen.getByTestId(`${cellId('m2', 'q1')}-value`)).toHaveTextContent('0')
  expect(screen.getByTestId('gradebook-final-m2')).toHaveTextContent('0')
  expect(screen.getByTestId('gradebook-final-m2-below')).toBeInTheDocument()
  // Not due yet: empty, and no final.
  expect(screen.getByTestId(cellId('m3', 'q1'))).toHaveAttribute('data-status', 'pending')
  expect(screen.getByTestId('gradebook-final-m3')).toHaveTextContent('–')
  // The columns sit under their category, with its average, then the final.
  expect(screen.getByTestId('gradebook-band-cat')).toHaveTextContent('Examens')
  expect(screen.getByTestId('gradebook-avg-m1-cat')).toHaveTextContent('15')
  expect(screen.getByTestId('gradebook-corner')).toHaveTextContent('4 étudiants')

  fireEvent.change(await screen.findByTestId('gradebook-group'), { target: { value: 'g-td1' } })
  expect(screen.getByTestId('gradebook-corner')).toHaveTextContent('2 étudiants')
  expect(screen.getByTestId('gradebook-row-m1')).toBeInTheDocument()
  expect(screen.getByTestId('gradebook-row-m3')).toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-row-m2')).not.toBeInTheDocument()
  // The arrows stay inside the group.
  screen.getByTestId(cellId('m1', 'q1')).focus()
  key('ArrowDown')
  await focusIs(cellId('m3', 'q1'))
})

test('a cell the category leaves out is marked "non comptée" with its grade struck, and said when active', async () => {
  backend({ students: 2, quiz: { m1: 15, m2: 8 }, dropped: ['m2:q1'] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  const id = cellId('m2', 'q1')
  const cell = await screen.findByTestId(id)
  expect(cell).toHaveAttribute('data-dropped', 'true')
  expect(screen.getByTestId(`${id}-dropped`)).toHaveTextContent('non comptée')
  expect(screen.getByTestId(`${id}-value`)).toHaveTextContent('8')
  expect(screen.getByTestId(`${id}-value`)).toHaveClass('line-through')
  expect(cell).toHaveAttribute('aria-label', expect.stringContaining('Non comptée'))
  expect(screen.getByTestId(cellId('m1', 'q1'))).not.toHaveAttribute('data-dropped')
  expect(screen.queryByTestId(`${cellId('m1', 'q1')}-dropped`)).not.toBeInTheDocument()
  cell.focus()
  expect(await screen.findByTestId('gradebook-active-dropped')).toHaveTextContent('Non comptée')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a manual column is added, changed and deleted', async () => {
  const { sent } = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  fireEvent.click(await screen.findByTestId('gradebook-add-column'))
  expect(await screen.findByTestId('gradebook-column-points')).toHaveValue('20')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // A title is required, and points above 0.
  fireEvent.change(screen.getByTestId('gradebook-column-points'), { target: { value: '0' } })
  fireEvent.click(screen.getByTestId('gradebook-column-save'))
  expect(screen.getByTestId('gradebook-column-title-error')).toBeInTheDocument()
  expect(screen.getByTestId('gradebook-column-points-error')).toBeInTheDocument()
  expect(sent('POST', /\/columns$/)).toHaveLength(0)
  fireEvent.change(screen.getByTestId('gradebook-column-title'), { target: { value: 'Oral' } })
  fireEvent.change(screen.getByTestId('gradebook-column-points'), { target: { value: '10' } })
  fireEvent.change(screen.getByTestId('gradebook-column-category'), { target: { value: 'cat' } })
  // The day starts on the institution's calendar (Casablanca, UTC+1).
  fireEvent.change(screen.getByTestId('gradebook-column-date'), { target: { value: '2026-12-01' } })
  fireEvent.click(screen.getByTestId('gradebook-column-save'))
  expect(await screen.findByTestId('gradebook-col-x2-title')).toHaveTextContent('Oral')
  // The instant comes from the runtime's zone data (Node versions disagree on
  // Morocco's offset for late 2026): the day's start in Casablanca, not UTC's.
  const dayStart = zonedDayStart('2026-12-01', 'Africa/Casablanca')!.toISOString()
  expect(sent('POST', /\/columns$/)[0]!.body).toEqual({ title: 'Oral', category_id: 'cat', max_points: 10, closes_at: dayStart })
  expect(screen.getByTestId('gradebook-col-x2-over')).toHaveTextContent('/10')
  expect(screen.getByTestId('gradebook-col-q1-kind')).toHaveTextContent('Quiz')
  expect(screen.queryByTestId('gradebook-col-q1-over')).not.toBeInTheDocument()
  // A quiz's header has no form; a manual column's opens it filled.
  expect(screen.queryByTestId('gradebook-col-q1-edit')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('gradebook-col-x2-edit'))
  expect(await screen.findByTestId('gradebook-column-title')).toHaveValue('Oral')
  expect(screen.getByTestId('gradebook-column-date')).toHaveValue('2026-12-01')
  fireEvent.change(screen.getByTestId('gradebook-column-category'), { target: { value: '' } })
  fireEvent.change(screen.getByTestId('gradebook-column-date'), { target: { value: '' } })
  fireEvent.click(screen.getByTestId('gradebook-column-save'))
  await waitFor(() => expect(sent('PUT', /\/columns\/x2$/)[0]!.body).toEqual({ title: 'Oral', category_id: null, max_points: 10, closes_at: null }))
  // Without a category it is shown apart.
  expect(await screen.findByTestId('gradebook-band-none')).toHaveTextContent('Hors catégorie')
  // The active cell is in the column that goes: the grid keeps a cell in the tab order.
  screen.getByTestId(cellId('m2', 'x2')).focus()
  await waitFor(() => expect(screen.getByTestId(cellId('m2', 'x2'))).toHaveAttribute('tabindex', '0'))
  fireEvent.click(screen.getByTestId('gradebook-col-x2-edit'))
  fireEvent.click(await screen.findByTestId('gradebook-column-delete'))
  fireEvent.click(await screen.findByTestId('gradebook-column-delete-confirm-submit'))
  await waitFor(() => expect(screen.queryByTestId('gradebook-col-x2')).not.toBeInTheDocument())
  expect(sent('DELETE', /\/columns\/x2$/)).toHaveLength(1)
  expect(screen.getByTestId(cellId('m1', 'q1'))).toHaveAttribute('tabindex', '0')
})

test('a rattrapage column follows its exam; a rattrapage grade changes what the exam counts for', async () => {
  const { sent } = backend({ quiz: { m1: 12, m2: 12 } })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  // 12 / 40 at the exam: 6 on 20; with the quiz at 12 the final is 9.
  ;(await screen.findByTestId(cellId('m1', 'x1'))).focus()
  key('1')
  fireEvent.change(await screen.findByTestId(`${cellId('m1', 'x1')}-input`), { target: { value: '12' } })
  key('Enter')
  await waitFor(() => expect(screen.getByTestId('gradebook-final-m1')).toHaveTextContent('9'))

  fireEvent.click(screen.getByTestId('gradebook-add-column'))
  // The exam and the closed quiz can have a rattrapage.
  const replaces = await screen.findByTestId('gradebook-column-replaces')
  expect(within(replaces).getAllByRole('option').map((o) => o.textContent)).toEqual(['Aucune (colonne ordinaire)', 'Quiz 1', 'Examen écrit'])
  fireEvent.change(replaces, { target: { value: 'x1' } })
  // It counts through the exam: no category and no date of its own.
  expect(screen.queryByTestId('gradebook-column-category')).not.toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-column-date')).not.toBeInTheDocument()
  expect(screen.getByTestId('gradebook-column-replaces-hint')).toHaveTextContent('règle de la classe')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.change(screen.getByTestId('gradebook-column-title'), { target: { value: 'Rattrapage' } })
  fireEvent.click(screen.getByTestId('gradebook-column-save'))
  const head = await screen.findByTestId('gradebook-col-x2')
  expect(sent('POST', /\/columns$/)[0]!.body).toEqual({ title: 'Rattrapage', category_id: null, max_points: 20, closes_at: null, replaces_id: 'x1' })
  expect(head).toHaveAttribute('data-rattrapage', 'true')
  expect(screen.getByTestId('gradebook-col-x2-kind')).toHaveTextContent('Ratt.')
  expect(screen.getByTestId('gradebook-col-x2-over')).toHaveTextContent('/20')
  // Right after its exam, before the category's average.
  const order = Array.from(screen.getByTestId('gradebook-columns').children).map((e) => e.getAttribute('data-testid'))
  expect(order.slice(1)).toEqual(['gradebook-col-q1', 'gradebook-col-x1', 'gradebook-col-x2', 'gradebook-avg-head-cat', 'gradebook-final-head'])

  // Every student can have a rattrapage grade: 14 for the first, with the keyboard.
  screen.getByTestId(cellId('m1', 'x1')).focus()
  key('ArrowRight')
  await focusIs(cellId('m1', 'x2'))
  key('1')
  fireEvent.change(await screen.findByTestId(`${cellId('m1', 'x2')}-input`), { target: { value: '14' } })
  key('Enter')
  // The exam keeps its grade, crossed out, next to what it counts for; the final follows: (12 + 14) / 2.
  await waitFor(() => expect(screen.getByTestId(`${cellId('m1', 'x1')}-counts`)).toHaveTextContent('14/20'))
  expect(screen.getByTestId(`${cellId('m1', 'x1')}-value`)).toHaveTextContent('12')
  expect(screen.getByTestId(cellId('m1', 'x1'))).not.toHaveAttribute('data-below')
  expect(screen.getByTestId('gradebook-final-m1')).toHaveTextContent('13')
  expect(screen.getByTestId('gradebook-final-m1')).toHaveAttribute('data-passed', 'true')
  // Without a rattrapage grade, nothing changes for the other student.
  expect(screen.queryByTestId(`${cellId('m2', 'x1')}-counts`)).not.toBeInTheDocument()
  expect(screen.getByTestId(cellId('m2', 'x2'))).toHaveAttribute('data-status', 'pending')
  screen.getByTestId(cellId('m1', 'x1')).focus()
  expect(await screen.findByTestId('gradebook-active-counts')).toHaveTextContent('Avec le rattrapage, compte 14 / 20')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // The exam has its rattrapage: no second one; its form says what it replaces; the exam is not deleted before it.
  fireEvent.click(screen.getByTestId('gradebook-add-column'))
  expect(within(await screen.findByTestId('gradebook-column-replaces')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Aucune (colonne ordinaire)', 'Quiz 1'])
  fireEvent.click(screen.getByTestId('gradebook-column-cancel'))
  fireEvent.click(screen.getByTestId('gradebook-col-x2-edit'))
  expect(await screen.findByTestId('gradebook-column-replaced')).toHaveTextContent('Rattrapage de « Examen écrit »')
  expect(screen.queryByTestId('gradebook-column-replaces')).not.toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-column-category')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('gradebook-column-cancel'))
  fireEvent.click(screen.getByTestId('gradebook-col-x1-edit'))
  fireEvent.click(await screen.findByTestId('gradebook-column-delete'))
  fireEvent.click(await screen.findByTestId('gradebook-column-delete-confirm-submit'))
  expect(await screen.findByTestId('gradebook-column-delete-confirm-error')).toHaveTextContent('supprimez-le d’abord')
})

test('work handed in and not graded is marked, and publishing it is confirmed', async () => {
  const { sent } = backend({ quiz: { m1: 12 }, toGrade: ['m2:x1', 'm3:x1'] })
  renderApp('/workspace/org-a/classes/k?tab=grades')
  // The grid marks the cells that wait for a grade; the others are plain.
  const waiting = await screen.findByTestId(cellId('m2', 'x1'))
  expect(waiting).toHaveAttribute('data-to-grade', 'true')
  expect(screen.getByTestId(`${cellId('m2', 'x1')}-to-grade`)).toHaveTextContent('À noter')
  expect(waiting).toHaveAccessibleName(/rendu, à noter/)
  expect(screen.getByTestId(cellId('m1', 'x1'))).not.toHaveAttribute('data-to-grade')
  expect(screen.queryByTestId(`${cellId('m1', 'x1')}-to-grade`)).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('gradebook-publish'))
  // Both drafts ticked: the column with work to grade is named, and the publication waits for the confirmation.
  expect(await screen.findByTestId('gradebook-publish-ungraded-note')).toHaveTextContent('ne comptent ni dans la moyenne ni dans la note finale')
  expect(screen.getByTestId('gradebook-publish-ungraded-x1')).toHaveTextContent('Examen écrit : 2 travaux à noter')
  expect(screen.queryByTestId('gradebook-publish-ungraded-q1')).not.toBeInTheDocument()
  expect(screen.getByTestId('gradebook-publish-submit')).toBeDisabled()
  // Without that column, nothing to confirm.
  fireEvent.click(screen.getByTestId('gradebook-publish-column-x1'))
  expect(screen.queryByTestId('gradebook-publish-ungraded')).not.toBeInTheDocument()
  expect(screen.getByTestId('gradebook-publish-submit')).toBeEnabled()
  fireEvent.click(screen.getByTestId('gradebook-publish-column-x1'))
  expect(screen.getByTestId('gradebook-publish-submit')).toBeDisabled()
  fireEvent.click(screen.getByTestId('gradebook-publish-confirm'))
  fireEvent.click(screen.getByTestId('gradebook-publish-submit'))
  await waitFor(() => expect(screen.getByTestId('gradebook-col-x1-published')).toHaveTextContent('Publiée'))
  expect(sent('POST', /\/publish$/)[0]!.body).toEqual({ assessment_ids: ['q1', 'x1'], confirm_ungraded: true })
})

test('grades are a draft until published: one column, then the rest', async () => {
  const { sent } = backend({ quiz: { m1: 12 } })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  expect(await screen.findByTestId('gradebook-col-q1-published')).toHaveTextContent('Brouillon')
  expect(screen.getByTestId('gradebook-col-x1-published')).toHaveAttribute('data-published', 'false')
  // The export (M3-T22): a plain download in the page's language.
  fireEvent.click(screen.getByTestId('gradebook-export-menu'))
  expect(screen.getByTestId('gradebook-export')).toHaveAttribute('href', '/app/classes/k/gradebook/export?format=xlsx&lang=fr')
  expect(screen.getByTestId('gradebook-export')).toHaveTextContent('Exporter (Excel)')
  expect(screen.getByTestId('gradebook-export-csv')).toHaveAttribute('href', '/app/classes/k/gradebook/export?format=csv&lang=fr')
  expect(screen.getByTestId('gradebook-export')).toHaveAttribute('download')
  fireEvent.click(screen.getByTestId('gradebook-publish'))
  // The drafts, all ticked; what publishing does is said.
  expect(await screen.findByTestId('gradebook-publish-hint')).toHaveTextContent('un seul e-mail, sans aucune note')
  expect(screen.getByTestId('gradebook-publish-column-q1')).toBeChecked()
  expect(screen.getByTestId('gradebook-publish-column-x1')).toBeChecked()
  expect(screen.getByTestId('gradebook-publish-submit')).toHaveTextContent('Publier 2 colonnes')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Only the quiz.
  fireEvent.click(screen.getByTestId('gradebook-publish-column-x1'))
  expect(screen.getByTestId('gradebook-publish-submit')).toHaveTextContent('Publier 1 colonne')
  fireEvent.click(screen.getByTestId('gradebook-publish-submit'))
  expect(await screen.findByText('1 colonne publiée ; étudiants prévenus : 3.')).toBeInTheDocument()
  expect(sent('POST', /\/publish$/)[0]!.body).toEqual({ assessment_ids: ['q1'] })
  expect(screen.getByTestId('gradebook-col-q1-published')).toHaveTextContent('Publiée')
  expect(screen.getByTestId('gradebook-col-x1-published')).toHaveTextContent('Brouillon')
  // The rest: still by name, never the server's "all".
  fireEvent.click(screen.getByTestId('gradebook-publish'))
  expect(await screen.findByTestId('gradebook-publish-column-x1')).toBeChecked()
  expect(screen.queryByTestId('gradebook-publish-column-q1')).not.toBeInTheDocument()
  // Nothing ticked: nothing to send.
  fireEvent.click(screen.getByTestId('gradebook-publish-column-x1'))
  expect(screen.getByTestId('gradebook-publish-submit')).toBeDisabled()
  fireEvent.click(screen.getByTestId('gradebook-publish-column-x1'))
  fireEvent.click(screen.getByTestId('gradebook-publish-submit'))
  await waitFor(() => expect(screen.getByTestId('gradebook-col-x1-published')).toHaveTextContent('Publiée'))
  expect(sent('POST', /\/publish$/)[1]!.body).toEqual({ assessment_ids: ['x1'] })
  // Everything is published: nothing left to publish.
  expect(screen.getByTestId('gradebook-publish')).toBeDisabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Undone at any time: the "Publiée" badge withdraws the publication, after a confirmation.
  fireEvent.click(screen.getByTestId('gradebook-col-x1-published'))
  expect(await screen.findByTestId('gradebook-withdraw-message')).toHaveTextContent('redevient un brouillon')
  expect(screen.getByTestId('gradebook-withdraw-message')).toHaveTextContent('Aucun e-mail')
  fireEvent.click(screen.getByTestId('gradebook-withdraw-submit'))
  await waitFor(() => expect(screen.getByTestId('gradebook-col-x1-published')).toHaveTextContent('Brouillon'))
  expect(sent('POST', /\/unpublish$/)).toEqual([{ path: '/app/classes/k/gradebook/unpublish', body: { assessment_ids: ['x1'] } }])
  expect(screen.getByTestId('gradebook-col-q1-published')).toHaveTextContent('Publiée')
  // A draft again: it can be published again.
  expect(screen.getByTestId('gradebook-publish')).toBeEnabled()
})

test('counting in the gradebook is its own switch: provisional columns stay out of the averages, added without publishing', async () => {
  const { sent } = backend({ quiz: { m1: 12 }, provisional: ['q1', 'x1'] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  expect(await screen.findByTestId('gradebook-col-q1-final')).toHaveTextContent('Provisoire')
  expect(screen.getByTestId('gradebook-col-q1')).toHaveAttribute('data-provisional', 'true')
  expect(screen.getByTestId('gradebook-kpi-provisional')).toHaveTextContent('2 colonnes')
  // Not counted: no final yet, though the quiz is graded.
  expect(screen.getByTestId('gradebook-finalize-count')).toHaveTextContent('2')
  expect(screen.getByTestId('gradebook-publish-count')).toHaveTextContent('2')
  fireEvent.click(screen.getByTestId('gradebook-finalize'))
  expect(await screen.findByTestId('gradebook-finalize-form')).toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-finalize-hint')).toBeNull()
  expect(screen.getByTestId('gradebook-finalize-column-q1')).toBeChecked()
  fireEvent.click(screen.getByTestId('gradebook-finalize-column-x1'))
  expect(screen.getByTestId('gradebook-finalize-submit')).toHaveTextContent('Ajouter au carnet')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('gradebook-finalize-submit'))
  expect(await screen.findByText('Notes ajoutées au carnet.')).toBeInTheDocument()
  expect(sent('POST', /\/finalize$/)[0]!.body).toEqual({ assessment_ids: ['q1'] })
  // Counted, still a draft: nothing was published, nobody was told.
  expect(screen.getByTestId('gradebook-col-q1-final')).toHaveTextContent('Comptée')
  expect(screen.getByTestId('gradebook-col-q1-published')).toHaveTextContent('Brouillon')
  expect(sent('POST', /\/publish$/)).toEqual([])
  expect(screen.queryByTestId('gradebook-kpi-provisional')).toHaveTextContent('1 colonne')
  // The header's badge: a provisional column opens the dialog for it alone.
  fireEvent.click(screen.getByTestId('gradebook-col-x1-final'))
  expect(await screen.findByTestId('gradebook-finalize-column-x1')).toBeChecked()
  fireEvent.click(screen.getByTestId('gradebook-finalize-cancel'))
  await waitFor(() => expect(screen.queryByTestId('gradebook-finalize-dialog')).not.toBeInTheDocument())
  // Taken back out after a confirmation; the grades stay.
  fireEvent.click(screen.getByTestId('gradebook-col-q1-final'))
  expect(await screen.findByTestId('gradebook-unfinalize-message')).toHaveTextContent('Les notes ne comptent plus.')
  fireEvent.click(screen.getByTestId('gradebook-unfinalize-submit'))
  await waitFor(() => expect(screen.getByTestId('gradebook-col-q1-final')).toHaveTextContent('Provisoire'))
  expect(sent('POST', /\/unfinalize$/)).toEqual([{ path: '/app/classes/k/gradebook/unfinalize', body: { assessment_ids: ['q1'] } }])
})

test('an archived class: the grid is read, nothing is typed or overridden', async () => {
  const { sent } = backend({ archived: true, quiz: { m1: 12 } })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  const cell = await screen.findByTestId(cellId('m1', 'x1'))
  expect(screen.queryByTestId('gradebook-add-column')).not.toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-col-x1-edit')).not.toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-publish')).not.toBeInTheDocument()
  // The export stays: the grades to keep before the class is purged.
  fireEvent.click(screen.getByTestId('gradebook-export-menu'))
  expect(screen.getByTestId('gradebook-export')).toBeInTheDocument()
  cell.focus()
  key('5')
  key('Enter')
  key('Enter', { shiftKey: true })
  expect(screen.queryByTestId(`${cellId('m1', 'x1')}-input`)).not.toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-override')).not.toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-override-form')).not.toBeInTheDocument()
  // The arrows still move.
  key('ArrowLeft')
  await focusIs(cellId('m1', 'q1'))
  expect(sent('PUT', /gradebook/)).toHaveLength(0)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('grades and points as typed', () => {
  expect(['12', '12,5', ' 0 ', '40', '٧٫٢٥'].map((s) => entryOf(s, 40))).toEqual([12, 12.5, 0, 40, 7.25])
  expect(['', '  '].map((s) => entryOf(s, 20))).toEqual([null, null])
  expect(['-1', '20,5', '10.125', 'abc', '1e1'].map((s) => entryOf(s, 20))).toEqual([undefined, undefined, undefined, undefined, undefined])
  expect(['20', '0,5', '1000'].map(pointsOf)).toEqual([20, 0.5, 1000])
  expect(['0', '1000,5', '10.125', ''].map(pointsOf)).toEqual([null, null, null, null])
})

// M7-T09: an org far from UTC. A day of Honolulu's calendar starts at 10:00
// UTC: the default zone (Casablanca) would send 00:00 UTC.
test("a column's day in a Pacific/Honolulu org starts at Honolulu's midnight and reads back the same day", async () => {
  const { sent } = inZone(backend(), 'Pacific/Honolulu')
  renderApp('/workspace/org-a/classes/k?tab=grades')
  fireEvent.click(await screen.findByTestId('gradebook-add-column'))
  expect(await screen.findByTestId('gradebook-column-date-label')).toHaveTextContent('Pacific/Honolulu')
  fireEvent.change(screen.getByTestId('gradebook-column-title'), { target: { value: 'Oral' } })
  fireEvent.change(screen.getByTestId('gradebook-column-date'), { target: { value: '2026-12-01' } })
  fireEvent.click(screen.getByTestId('gradebook-column-save'))
  expect(await screen.findByTestId('gradebook-col-x2-title')).toHaveTextContent('Oral')
  expect((sent('POST', /\/columns$/)[0]!.body as { closes_at: string }).closes_at).toBe('2026-12-01T10:00:00.000Z')
  fireEvent.click(screen.getByTestId('gradebook-col-x2-edit'))
  expect(await screen.findByTestId('gradebook-column-date')).toHaveValue('2026-12-01')
})

test('the KPIs, the views, the filter chips with their counts and the student search', async () => {
  backend({ students: 3, quiz: { m1: 8, m2: 14 }, toGrade: ['m3:x1'] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  expect(await screen.findByTestId('gradebook-kpi-validated-value')).toHaveTextContent('1 / 3')
  expect(screen.getByTestId('gradebook-kpi-average-value')).toHaveTextContent('11')
  expect(screen.getByTestId('gradebook-kpi-average-unit')).toHaveTextContent('/20')
  expect(screen.getByTestId('gradebook-kpi-average-note')).toHaveTextContent('Examens 100 %')
  expect(screen.getByTestId('gradebook-kpi-to-grade-value')).toHaveTextContent('1')
  expect(screen.getByTestId('gradebook-kpi-drafts-value')).toHaveTextContent('2 colonnes')
  expect(screen.getByTestId('gradebook-publish-count')).toHaveTextContent('2')
  expect(screen.getByTestId('gradebook-filter-all')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('gradebook-filter-unvalidated-count')).toHaveTextContent('2')
  expect(screen.getByTestId('gradebook-filter-toGrade-count')).toHaveTextContent('1')
  expect(screen.getByTestId('gradebook-filter-absences-count')).toHaveTextContent('0')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Non validés: the two whose final does not reach the pass mark (or has none).
  fireEvent.click(screen.getByTestId('gradebook-filter-unvalidated'))
  expect(screen.getByTestId('gradebook-filter-unvalidated')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('gradebook-row-m1')).toBeInTheDocument()
  expect(screen.getByTestId('gradebook-row-m3')).toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-row-m2')).not.toBeInTheDocument()
  expect(screen.getByTestId('gradebook-count')).toHaveTextContent('2 sur 3 étudiants')
  fireEvent.click(screen.getByTestId('gradebook-filter-all'))
  // The search ignores case and accents.
  fireEvent.change(screen.getByTestId('gradebook-search'), { target: { value: 'ETUDIANT 02' } })
  expect(screen.getByTestId('gradebook-row-m2')).toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-row-m1')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('gradebook-search'), { target: { value: 'zzz' } })
  expect(screen.getByTestId('gradebook-no-students-title')).toHaveTextContent('Aucun résultat')
  fireEvent.change(screen.getByTestId('gradebook-search'), { target: { value: '' } })
  // The second view holds the categories and the rules.
  fireEvent.click(screen.getByTestId('gradebook-views-tab-rules'))
  expect(await screen.findByTestId('grading-categories')).toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-scroller')).not.toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-tools')).not.toBeInTheDocument()
})

test('a closed quiz nobody sat is warned about and excluded from the averages, then counted again', async () => {
  const { sent } = backend({ students: 2, missing: ['m1', 'm2'] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  const banner = await screen.findByTestId('gradebook-check-q1')
  expect(banner).toHaveTextContent('Quiz 1 : aucune copie enregistrée, les 2 étudiants comptent « ABS 0 »')
  expect(screen.getByTestId('gradebook-check-q1-open-link')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/q1')
  expect(screen.getByTestId('gradebook-filter-absences-count')).toHaveTextContent('2')
  expectEveryElementHasTestId(container)
  fireEvent.click(screen.getByTestId('gradebook-check-q1-exclude'))
  const chip = await screen.findByTestId('gradebook-col-q1-excluded')
  expect(sent('PUT', /q1.excluded$/)[0]!.body).toEqual({ excluded: true })
  expect(screen.queryByTestId('gradebook-check-q1')).not.toBeInTheDocument()
  expect(screen.getByTestId('gradebook-col-q1')).toHaveAttribute('data-excluded', 'true')
  expect(chip).toHaveAccessibleName(/la compter de nouveau/)
  fireEvent.click(chip)
  await waitFor(() => expect(screen.queryByTestId('gradebook-col-q1-excluded')).not.toBeInTheDocument())
  expect(sent('PUT', /q1.excluded$/)[1]!.body).toEqual({ excluded: false })
  expect(await screen.findByTestId('gradebook-check-q1')).toBeInTheDocument()
})

test('a handed-in work waits for its grade: the pill in the grid and the "Corriger" link on the active cell', async () => {
  backend({ students: 2, quiz: { m1: 12 }, toGrade: ['m2:x1'] })
  renderApp('/workspace/org-a/classes/k?tab=grades')
  const cell = await screen.findByTestId(cellId('m2', 'x1'))
  expect(screen.getByTestId(`${cellId('m2', 'x1')}-to-grade`)).toHaveTextContent('À noter')
  expect(screen.queryByTestId('gradebook-active-card')).not.toBeInTheDocument()
  cell.focus()
  expect(await screen.findByTestId('gradebook-active-to-grade')).toBeInTheDocument()
  expect(screen.getByTestId('gradebook-active-fix')).toHaveAttribute('href', '/workspace/org-a/classes/k/assignments/x1/grade?student=m2')
})

test('the weights of the categories are on their bands, and a category with no grade yet says so', async () => {
  backend({ students: 2 })
  renderApp('/workspace/org-a/classes/k?tab=grades')
  expect(await screen.findByTestId('gradebook-band-cat-share')).toHaveTextContent('aucune note · ne compte pas encore')
  expect(screen.getByTestId('gradebook-kpi-average-value')).toHaveTextContent('–')
  expect(screen.getByTestId('gradebook-kpi-average-note')).toHaveTextContent('Examens pas encore noté')
})

test('on a phone: one evaluation at a time, a field per student, the menu and the sheet to pick', async () => {
  backend({ students: 3, quiz: { m1: 8, m2: 14 }, toGrade: ['m3:x1'] })
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
  const { container } = renderApp('/workspace/org-a/classes/k?tab=grades')
  expect(await screen.findByTestId('gradebook-phone')).toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-scroller')).not.toBeInTheDocument()
  expect(screen.getByTestId('gradebook-phone-rows').children).toHaveLength(3)
  expect(screen.getByTestId('gradebook-phone-more')).toBeInTheDocument()
  expect(screen.queryByTestId('gradebook-tools')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('gradebook-phone-picker'))
  const options = await screen.findAllByTestId(/^gradebook-phone-pick-[^-]+$/)
  expect(options.length).toBeGreaterThan(1)
  fireEvent.click(options[1]!)
  await waitFor(() => expect(screen.getByTestId('gradebook-phone-picker-title')).toHaveTextContent(options[1]!.textContent!.split(' · ')[0]!.slice(0, 3)))
})
