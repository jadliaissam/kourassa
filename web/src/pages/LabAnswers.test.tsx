import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { gridRows, gridStats, patchCell, patchDrafting } from '../workspace/lab-grid-api'
import type { Lab, LabGrid, LabSubmissionSummary } from '../workspace/labs-api'
import { stubDesktopViewport } from '../test/viewport'

// The lab page's Réponses tab (UX10-T03): the KPIs from the grid (who started,
// each exercise's answers and versions, the hardest), the filters, the
// typing signal, the tabs and the draft's empty state.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const NOW = '2026-12-01T09:30:00Z'
const ex = (id: string, position: number) => ({ id, position, title: `Ex ${id}`, body_md: '', file: null, released_at: null, updated_at: '' })
const LAB: Lab = {
  id: 'l1', kind: 'normal', title: 'TP Jointures', state: 'open', session_id: null, session_status: null, session_at: null, opens_at: null, closes_at: null,
  exercises: 3, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [ex('e1', 0), ex('e2', 1), ex('e3', 2)],
}
const cell = (member: string, exercise: string, rev = 1): LabSubmissionSummary => ({
  id: `s-${member}-${exercise}`, exercise_id: exercise, member_id: member, name: member, rev, files: 0, updated_at: '2026-12-01T09:10:00Z',
})
const STUDENTS = [
  { member_id: 'm1', name: 'Amina Benali' },
  { member_id: 'm2', name: 'Badr Alaoui' },
  { member_id: 'm3', name: 'Chaima Idrissi' },
  { member_id: 'm4', name: 'Driss Naciri' },
]
// m1 answered all three (one with 2 versions), m2 the first two, m3 the first, m4 nothing.
const GRID: LabGrid = {
  students: STUDENTS,
  submissions: [cell('m1', 'e1', 2), cell('m1', 'e2'), cell('m1', 'e3'), cell('m2', 'e1'), cell('m2', 'e2'), cell('m3', 'e1')],
}

function backend(lab: Lab, grid: LabGrid) {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/labs': () => json(200, { labs: [lab] }),
      'GET /app/classes/k/labs/l1': () => json(200, { lab }),
      'GET /app/classes/k/labs/l1/submissions': () => json(200, grid),
    },
  })
}

describe('on a desktop', () => {
  stubDesktopViewport()
  beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date(NOW) }))
  afterEach(() => vi.useRealTimers())

  test('the KPIs, the hardest exercise, the filters and the side list', async () => {
    backend(LAB, GRID)
    const r = renderApp('/workspace/org-a/classes/k/labs/l1')
    expect(await screen.findByTestId('lab-kpi-started-value')).toHaveTextContent('3 / 4')
    expect(screen.getByTestId('lab-kpi-started-note')).toHaveTextContent('1 n’a encore rien rendu')
    expect(screen.getByTestId('lab-kpi-ex-e1-value')).toHaveTextContent('3')
    expect(screen.getByTestId('lab-kpi-ex-e1-note')).toHaveTextContent('1 avec plusieurs versions')
    expect(screen.getByTestId('lab-kpi-ex-e2-value')).toHaveTextContent('2')
    // The exercise with the fewest answers.
    expect(screen.getByTestId('lab-kpi-ex-e3-value')).toHaveTextContent('1')
    expect(screen.getByTestId('lab-kpi-ex-e3-note')).toHaveTextContent('le plus difficile ?')
    expect(screen.getByTestId('lab-aside-exercise-e3-count')).toHaveTextContent('1 / 4')
    expect(screen.getByTestId('lab-aside-exercise-e3-meta')).toHaveTextContent('le plus difficile ?')
    // Per student: n / m rendus; the filters count them.
    expect(screen.getByTestId('lab-grid-row-m2-progress')).toHaveTextContent('2 / 3 rendus')
    expect(screen.getByTestId('lab-answers-filter-all-count')).toHaveTextContent('4')
    expect(screen.getByTestId('lab-answers-filter-none-count')).toHaveTextContent('1')
    expect(screen.getByTestId('lab-answers-filter-done-count')).toHaveTextContent('1')
    fireEvent.click(screen.getByTestId('lab-answers-filter-none'))
    expect(screen.getByTestId('lab-grid-row-m4')).toBeInTheDocument()
    expect(screen.queryByTestId('lab-grid-row-m1')).not.toBeInTheDocument()
    expect(screen.getByTestId('lab-grid-hint')).toHaveTextContent('1 sur 4')
    fireEvent.click(screen.getByTestId('lab-answers-filter-done'))
    expect(screen.getByTestId('lab-grid-row-m1')).toBeInTheDocument()
    expect(screen.queryByTestId('lab-grid-row-m2')).not.toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('a typing signal shows on the cell until it lapses, a save ends it; the three tabs', async () => {
    backend(LAB, GRID)
    const r = renderApp('/workspace/org-a/classes/k/labs/l1')
    await screen.findByTestId('lab-grid-table')
    await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
    act(() => r.sockets.last.accept(['user:p1']))
    await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
    act(() => r.sockets.last.receive({ type: 'ack', id: r.sockets.last.lastSent('lab.grid_watch')!.id, ok: true, data: { lab_id: 'l1' } }))
    await waitFor(() => expect(r.app.queryClient.isFetching()).toBe(0))
    const until = '2026-12-01T09:30:45Z'
    act(() => r.sockets.last.receive({ type: 'lab.drafting', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', exercise_id: 'e3', member_id: 'm2', until } }))
    expect(await screen.findByTestId('lab-grid-cell-m2-e3-typing')).toHaveTextContent('en cours d’écriture')
    // Another lab's channel: nothing.
    act(() => r.sockets.last.receive({ type: 'lab.drafting', topic: 'lab:l9', ts: NOW, data: { lab_id: 'l9', exercise_id: 'e3', member_id: 'm4', until } }))
    expect(screen.queryByTestId('lab-grid-cell-m4-e3-typing')).not.toBeInTheDocument()
    // The signal lapses by itself.
    act(() => {
      vi.advanceTimersByTime(60_000)
    })
    await waitFor(() => expect(screen.queryByTestId('lab-grid-cell-m2-e3-typing')).not.toBeInTheDocument())
    // A save of that answer ends a signal on it at once.
    act(() => r.sockets.last.receive({ type: 'lab.drafting', topic: 'lab:l1', ts: '2026-12-01T09:31:00Z', data: { lab_id: 'l1', exercise_id: 'e3', member_id: 'm3', until: '2026-12-01T10:30:00Z' } }))
    expect(await screen.findByTestId('lab-grid-cell-m3-e3-typing')).toBeInTheDocument()
    act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l1', ts: '2026-12-01T09:31:30Z', data: { lab_id: 'l1', exercise_id: 'e3', member_id: 'm3', submission_id: 's-m3-e3', rev: 1 } }))
    await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m3-e3-rev')).toHaveTextContent('v1'))
    expect(screen.queryByTestId('lab-grid-cell-m3-e3-typing')).not.toBeInTheDocument()
    // The kit's tabs: subject and exercises, then the grade and settings.
    fireEvent.click(screen.getByTestId('lab-tabs-tab-subject'))
    expect(screen.getByTestId('lab-tabs-panel-subject')).toBeVisible()
    expect(within(screen.getByTestId('lab-tabs-panel-subject')).getByTestId('lab-title')).toHaveValue('TP Jointures')
    fireEvent.click(screen.getByTestId('lab-tabs-tab-settings'))
    expect(within(screen.getByTestId('lab-tabs-panel-settings')).getByTestId('lab-grade-on')).toBeVisible()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('a draft has no answers: its tab says so and opens on the subject', async () => {
    backend({ ...LAB, state: 'draft' }, { students: [], submissions: [] })
    renderApp('/workspace/org-a/classes/k/labs/l1')
    expect(await screen.findByTestId('lab-title')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('lab-tabs-tab-answers'))
    expect(screen.getByTestId('lab-answers-draft-title')).toHaveTextContent('Ce TP n’est pas encore ouvert')
    expect(screen.queryByTestId('lab-grid-table')).not.toBeInTheDocument()
  })
})

describe('on a phone', () => {
  test('a row per student with a chip per exercise; a row opens the sheet with their answers', async () => {
    backend(LAB, GRID)
    const r = renderApp('/workspace/org-a/classes/k/labs/l1')
    expect(await screen.findByTestId('lab-grid-row-m2-open')).toHaveAccessibleName(/Badr Alaoui/)
    // Two KPI cards: who started and the hardest exercise.
    expect(screen.getByTestId('lab-kpi-ex-e3-value')).toHaveTextContent('1')
    expect(screen.queryByTestId('lab-kpi-ex-e1')).not.toBeInTheDocument()
    expect(screen.getByTestId('lab-grid-chip-m2-e1')).toHaveAccessibleName('Exercice 1 : rendu')
    expect(screen.getByTestId('lab-grid-chip-m2-e3')).toHaveAccessibleName('Exercice 3 : Pas de réponse')
    expect(screen.getByTestId('lab-grid-legend')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('lab-grid-row-m2-open'))
    const sheet = await screen.findByTestId('lab-student-sheet')
    expect(within(sheet).getByTestId('lab-grid-cell-m2-e1-open')).toBeInTheDocument()
    expect(within(sheet).getByTestId('lab-grid-cell-m2-e3-none')).toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })
})

test('gridStats counts the students listed only, the open exercises, and flags no hardest without a signal', () => {
  const rows = gridRows(GRID, LAB.exercises_list)
  const s = gridStats(rows, LAB)
  expect(s).toMatchObject({ students: 4, started: 3, finished: 1, notStarted: 1, hardest: 'e3' })
  expect(s.perExercise.map((x) => [x.answers, x.revised])).toEqual([[3, 1], [2, 0], [1, 0]])
  // Everyone has the same count: no signal.
  const even: LabGrid = { students: [STUDENTS[0]!], submissions: [cell('m1', 'e1'), cell('m1', 'e2'), cell('m1', 'e3')] }
  expect(gridStats(gridRows(even, LAB.exercises_list), LAB).hardest).toBeNull()
  // A live lab counts its released exercises only; a former student's answers are not counted.
  const live: Lab = { ...LAB, kind: 'live', exercises_list: LAB.exercises_list.map((e, i) => ({ ...e, released_at: i === 0 ? NOW : null })) }
  const withFormer: LabGrid = { students: [STUDENTS[0]!], submissions: [cell('m1', 'e1'), cell('m9', 'e1')] }
  const ls = gridStats(gridRows(withFormer, live.exercises_list), live)
  expect(ls).toMatchObject({ students: 1, started: 1, finished: 1, hardest: null })
  expect(ls.perExercise.map((x) => [x.open, x.answers])).toEqual([[true, 1], [false, 0], [false, 0]])
})

test('patchDrafting renews a signal, ignores an older one, and a save clears it', () => {
  const signal = (until: string) => ({ lab_id: 'l1', exercise_id: 'e3', member_id: 'm2', until })
  const a = patchDrafting(GRID, signal('2026-12-01T09:31:00Z'))
  expect(a.drafting).toHaveLength(1)
  expect(patchDrafting(a, signal('2026-12-01T09:30:00Z'))).toBe(a)
  expect(patchDrafting(a, signal('2026-12-01T09:32:00Z')).drafting).toEqual([signal('2026-12-01T09:32:00Z')])
  const cleared = patchCell(a, { lab_id: 'l1', exercise_id: 'e3', member_id: 'm2', submission_id: 's-m2-e3', rev: 1 }, NOW)!
  expect(cleared.drafting).toEqual([])
  expect(gridRows(a, LAB.exercises_list).find((r) => r.member_id === 'm2')!.drafting).toEqual([null, null, '2026-12-01T09:31:00Z'])
})
