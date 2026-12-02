import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { gridRows, patchCell, releaseColumn, sameGridRow } from '../workspace/lab-grid-api'
import type { Lab, LabGrid, LabSubmissionSummary } from '../workspace/labs-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The progress grid (M4-T04): the students × exercises of a lab, filled live
// by the lab's staff channel (one cell per push, no full read), a live lab's
// release marking its column, a cell opening the answer; read again after a
// reconnect; 60 × 6 cells.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const NOW = '2026-12-01T09:30:00Z'
const ex = (id: string, position: number, released_at: string | null) => ({ id, position, title: `Ex ${id}`, body_md: '', file: null, released_at, updated_at: '' })
const LAB: Lab = {
  id: 'l1', kind: 'live', title: 'TP Jointures', state: 'open', session_id: 's9', session_status: 'open', session_at: '2026-12-01T09:00:00Z', opens_at: null, closes_at: null,
  exercises: 2, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [ex('e1', 0, '2026-12-01T09:05:00Z'), ex('e2', 1, null)],
}
const cell = (id: string, member: string, exercise: string, rev: number, name = 'Amina Benali'): LabSubmissionSummary => ({
  id, exercise_id: exercise, member_id: member, name, rev, files: 0, updated_at: '2026-12-01T09:10:00Z',
})

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date(NOW) }))
afterEach(() => vi.useRealTimers())

function backend(lab: Lab, grid: LabGrid) {
  let current = { lab, grid }
  // While held, a grid read answers what the database held when it was asked, once released.
  let gate: Promise<void> | null = null
  let release = () => {}
  return {
    set: (next: Partial<typeof current>) => (current = { ...current, ...next }),
    hold: () => (gate = new Promise((resolve) => (release = () => {
      gate = null
      resolve()
    }))),
    release: () => release(),
    ...fakeApi({
      account: PROF,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
        'GET /app/classes/k': () => json(200, { class: CLASS }),
        'GET /app/classes/k/groups': () => json(200, { groups: [] }),
        'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
        'GET /app/classes/k/labs': () => json(200, { labs: [current.lab] }),
        'GET /app/classes/k/labs/l1': () => json(200, { lab: current.lab }),
        'GET /app/classes/k/labs/l1/submissions': async () => {
          const snapshot = current.grid
          if (gate) await gate
          return json(200, snapshot)
        },
        'GET /app/classes/k/labs/l1/submissions/s2': () =>
          json(200, { submission: { ...cell('s2', 'm2', 'e1', 1, 'Badr Alaoui'), revisions: [{ rev: 1, text_md: 'SELECT 1;', files: [], created_at: NOW }] } }),
      },
    }),
  }
}

const GRID = '/app/classes/k/labs/l1/submissions'

test('the grid fills live, one cell per push, opens an answer, and reads again after a reconnect', async () => {
  const b = backend(LAB, { students: [{ member_id: 'm1', name: 'Amina Benali' }, { member_id: 'm2', name: 'Badr Alaoui' }], submissions: [cell('s1', 'm1', 'e1', 1)] })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grid-cell-m1-e1-rev')).toHaveTextContent('v1')
  expect(screen.getByTestId('lab-grid-cell-m2-e1-none')).toBeInTheDocument()
  // The live room draws a locked cell for an exercise not released yet, and none for a released one.
  expect(screen.getByTestId('lab-grid-cell-m1-e2-locked')).toHaveAttribute('aria-label', 'Exercice 2 : Non diffusé')
  expect(screen.queryByTestId('lab-grid-cell-m1-e1-locked')).not.toBeInTheDocument()

  // Online: the grid attaches to the lab's channel, then reads again.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
  const watch = r.sockets.last.lastSent('lab.grid_watch')!
  expect(watch.data).toEqual({ lab_id: 'l1' })
  act(() => r.sockets.last.receive({ type: 'ack', id: watch.id, ok: true, data: { lab_id: 'l1' } }))
  await waitFor(() => expect(b.calls(`GET ${GRID}`).length).toBeGreaterThanOrEqual(2))
  await waitFor(() => expect(r.app.queryClient.isFetching()).toBe(0))
  const labReads = b.calls('GET /app/classes/k/labs/l1').length
  const gridReads = b.calls(`GET ${GRID}`).length

  // Pushed saves: a first answer and a new version, each its cell, no read.
  act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l1', ts: '2026-12-01T09:31:00Z', data: { lab_id: 'l1', exercise_id: 'e1', member_id: 'm2', submission_id: 's2', rev: 1 } }))
  await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m2-e1-rev')).toHaveTextContent('v1'))
  act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l1', ts: '2026-12-01T09:32:00Z', data: { lab_id: 'l1', exercise_id: 'e1', member_id: 'm1', submission_id: 's1', rev: 2 } }))
  await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m1-e1-rev')).toHaveTextContent('v2'))
  expect(screen.getByTestId('lab-grid-cell-m1-e1-at')).toHaveTextContent('09:32')
  // Another lab's channel: not this grid.
  act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l9', ts: NOW, data: { lab_id: 'l9', exercise_id: 'e2', member_id: 'm1', submission_id: 's9', rev: 1 } }))
  // The release: its column, no read.
  act(() => r.sockets.last.receive({ type: 'lab.exercise_released', topic: 'lab:l1', ts: '2026-12-01T09:33:00Z', data: { lab_id: 'l1', exercise_id: 'e2' } }))
  await waitFor(() => expect(screen.queryByTestId('lab-grid-cell-m1-e2-locked')).not.toBeInTheDocument())
  expect(screen.getByTestId('lab-exercise-e2-released')).toHaveTextContent('Diffusé le')
  await act(() => vi.advanceTimersByTimeAsync(50))
  expect(screen.queryByTestId('lab-grid-cell-m1-e2-open')).not.toBeInTheDocument()
  expect(b.calls(`GET ${GRID}`)).toHaveLength(gridReads)
  expect(b.calls('GET /app/classes/k/labs/l1')).toHaveLength(labReads)
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // A cell opens the answer with its revisions.
  fireEvent.click(screen.getByTestId('lab-grid-cell-m2-e1-open'))
  expect(await screen.findByTestId('lab-grid-detail-title')).toHaveTextContent('Badr Alaoui · Exercice 1')
  expect(await screen.findByTestId('lab-answer-s2-rev-1-text')).toHaveTextContent('SELECT 1;')
  expect(screen.getByTestId('lab-grid-cell-m2-e1-open')).toHaveAttribute('aria-pressed', 'true')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  fireEvent.click(screen.getByTestId('lab-grid-detail-close'))
  expect(screen.queryByTestId('lab-grid-detail')).not.toBeInTheDocument()

  // A student the grid does not list (joined since): the grid is read again.
  b.set({ grid: { students: [{ member_id: 'm1', name: 'Amina Benali' }, { member_id: 'm2', name: 'Badr Alaoui' }, { member_id: 'm3', name: 'Chaïmae' }],
    submissions: [cell('s1', 'm1', 'e1', 2), cell('s2', 'm2', 'e1', 1, 'Badr Alaoui'), cell('s3', 'm3', 'e1', 1, 'Chaïmae')] } })
  act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', exercise_id: 'e1', member_id: 'm3', submission_id: 's3', rev: 1 } }))
  await waitFor(() => expect(screen.getByTestId('lab-grid-row-m3-name')).toHaveTextContent('Chaïmae'))
  expect(b.calls(`GET ${GRID}`)).toHaveLength(gridReads + 1)

  // The lab closed elsewhere (another screen): read again.
  b.set({ lab: { ...LAB, state: 'closed', exercises_list: [ex('e1', 0, NOW), ex('e2', 1, NOW)] } })
  act(() => r.sockets.last.receive({ type: 'lab.state_changed', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', state: 'closed' } }))
  await waitFor(() => expect(screen.getByTestId('lab-state')).toHaveTextContent('Clos'))

  // A drop: a new connection attaches again and the grid is read again.
  b.set({ grid: { students: [{ member_id: 'm1', name: 'Amina Benali' }], submissions: [cell('s1', 'm1', 'e1', 3)] } })
  const reads = b.calls(`GET ${GRID}`).length
  act(() => r.sockets.last.drop())
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(2), { timeout: 3_000 })
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
  act(() => r.sockets.last.receive({ type: 'ack', id: r.sockets.last.lastSent('lab.grid_watch')!.id, ok: true, data: {} }))
  await waitFor(() => expect(b.calls(`GET ${GRID}`).length).toBeGreaterThan(reads))
  await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m1-e1-rev')).toHaveTextContent('v3'))

  // Leaving the page leaves the channel.
  fireEvent.click(screen.getByTestId('lab-back'))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_leave')).toBeDefined())
})

test('a push while the first read is in flight, before any data: the grid is read again', async () => {
  const students = [{ member_id: 'm1', name: 'Amina Benali' }, { member_id: 'm2', name: 'Badr Alaoui' }]
  const b = backend(LAB, { students, submissions: [] })
  b.hold()
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  await waitFor(() => expect(b.calls(`GET ${GRID}`).length).toBeGreaterThanOrEqual(1))
  expect(screen.queryByTestId('lab-grid')).not.toBeInTheDocument()
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
  act(() => r.sockets.last.receive({ type: 'ack', id: r.sockets.last.lastSent('lab.grid_watch')!.id, ok: true, data: {} }))
  await waitFor(() => expect(r.app.queryClient.isFetching({ queryKey: ['classes', 'lab-submissions'] })).toBe(1))
  const reads = b.calls(`GET ${GRID}`).length
  // The save commits after the read was asked: its answer lacks it.
  b.set({ grid: { students, submissions: [cell('s2', 'm2', 'e1', 1, 'Badr Alaoui')] } })
  act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', exercise_id: 'e1', member_id: 'm2', submission_id: 's2', rev: 1 } }))
  await waitFor(() => expect(b.calls(`GET ${GRID}`).length).toBeGreaterThan(reads))
  b.release()
  await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m2-e1-rev')).toHaveTextContent('v1'))
})

test('a normal lab: a student who answered and is no longer listed keeps a marked row; no class yet shows the empty note', async () => {
  backend({ ...LAB, kind: 'normal', session_id: null, session_status: null, session_at: null, exercises_list: [ex('e1', 0, null)] },
    { students: [{ member_id: 'm1', name: 'Amina Benali' }], submissions: [cell('s5', 'm5', 'e1', 1, 'Ancien Étudiant')] })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grid-row-m5-former')).toHaveTextContent('Hors liste')
  // A normal lab marks no column.
  expect(screen.queryByTestId('lab-grid-col-e1-not-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-grid-cell-m1-e1-locked')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-grid-row-m1-former')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('60 students × 6 exercises: every cell renders, a push changes one row only', async () => {
  const exercises = Array.from({ length: 6 }, (_, i) => ex(`e${i + 1}`, i, '2026-12-01T09:05:00Z'))
  const students = Array.from({ length: 60 }, (_, i) => ({ member_id: `m${i + 1}`, name: `Étudiant ${String(i + 1).padStart(2, '0')}` }))
  const submissions = students.flatMap((s, i) => exercises.filter((_, j) => (i + j) % 2 === 0).map((e) => cell(`s-${s.member_id}-${e.id}`, s.member_id, e.id, 1, s.name)))
  const grid: LabGrid = { students, submissions }
  const b = backend({ ...LAB, exercises: 6, exercises_list: exercises }, grid)
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grid-row-m60')).toBeInTheDocument()
  // The live room: a card per student, one cell per exercise (handed in: a button; else an image-role cell).
  expect(screen.getByTestId('lab-grid').querySelectorAll('li > div')).toHaveLength(60)
  expect(screen.getByTestId('lab-grid').querySelectorAll('button')).toHaveLength(240)
  expect(screen.getByTestId('lab-grid').querySelectorAll('[role="img"]')).toHaveLength(120 + 60) // the cells, and the 60 avatars
  expectNoDuplicateTestIds(r.container)
  expectEveryElementHasTestId(r.container)

  // A push: one cell, no read; the other 59 rows compare equal (not re-rendered).
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
  act(() => r.sockets.last.receive({ type: 'ack', id: r.sockets.last.lastSent('lab.grid_watch')!.id, ok: true, data: {} }))
  await waitFor(() => expect(b.calls(`GET ${GRID}`).length).toBeGreaterThanOrEqual(2))
  await waitFor(() => expect(r.app.queryClient.isFetching()).toBe(0))
  const reads = b.calls(`GET ${GRID}`).length
  const started = performance.now()
  act(() => r.sockets.last.receive({ type: 'lab.submission_updated', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', exercise_id: 'e2', member_id: 'm1', submission_id: 'new', rev: 1 } }))
  await waitFor(() => expect(screen.getByTestId('lab-grid-cell-m1-e2-rev')).toHaveTextContent('v1'))
  expect(performance.now() - started).toBeLessThan(1_000)
  expect(b.calls(`GET ${GRID}`)).toHaveLength(reads)

  const before = gridRows(grid, exercises)
  const after = gridRows(patchCell(grid, { lab_id: 'l1', exercise_id: 'e2', member_id: 'm1', submission_id: 'new', rev: 1 }, NOW)!, exercises)
  expect(before.filter((row, i) => !sameGridRow(row, after[i]!)).map((row) => row.member_id)).toEqual(['m1'])
})

test('patchCell and releaseColumn: an older revision ignored, an unknown student read again, a release once', () => {
  const grid: LabGrid = { students: [{ member_id: 'm1', name: 'Amina' }], submissions: [cell('s1', 'm1', 'e1', 3)] }
  const push = { lab_id: 'l1', exercise_id: 'e1', member_id: 'm1', submission_id: 's1' }
  expect(patchCell(grid, { ...push, rev: 2 }, NOW)).toBe(grid)
  expect(patchCell(grid, { ...push, rev: 3 }, NOW)).toBe(grid)
  const next = patchCell(grid, { ...push, rev: 4 }, NOW)!
  expect(next.submissions[0]).toMatchObject({ rev: 4, updated_at: NOW })
  expect(patchCell(grid, { ...push, member_id: 'm9', submission_id: 's9', rev: 1 }, NOW)).toBeNull()
  const released = releaseColumn(LAB, 'e2', NOW)
  expect(released.exercises_list[1]!.released_at).toBe(NOW)
  expect(releaseColumn(released, 'e2', '2026-12-02T00:00:00Z')).toBe(released)
})
