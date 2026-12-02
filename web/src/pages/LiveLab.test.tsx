import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import { behindExercise, liveFilterRows, sendDrafting, type Room } from '../workspace/lab-live-api'
import type { Lab, LabGrid, LabSubmissionSummary } from '../workspace/labs-api'
import { gridRows } from '../workspace/lab-grid-api'

stubDesktopViewport()

// A live lab's room (UX10-T04, LiveLab): the KPIs with the median time, the
// help queue ("Je viens"), the students asking or idle, the next release and
// the automatic threshold, the message to the room; the room read failing; a
// closed live lab drawing the grid as a normal lab; the drafting signal.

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
  exercises: 3, updated_at: '', body_md: '', created_at: '', files: [], auto_release_percent: null,
  exercises_list: [ex('e1', 0, '2026-12-01T09:00:00Z'), ex('e2', 1, '2026-12-01T09:10:00Z'), ex('e3', 2, null)],
}
const cell = (id: string, member: string, exercise: string, name: string): LabSubmissionSummary => ({ id, exercise_id: exercise, member_id: member, name, rev: 1, files: 0, updated_at: '2026-12-01T09:10:00Z' })
const GRID: LabGrid = {
  students: [
    { member_id: 'm1', name: 'Amina Benali' },
    { member_id: 'm2', name: 'Badr Alaoui' },
    { member_id: 'm3', name: 'Chaïmae Idrissi' },
  ],
  submissions: [cell('s1', 'm1', 'e1', 'Amina Benali'), cell('s2', 'm2', 'e1', 'Badr Alaoui'), cell('s3', 'm1', 'e2', 'Amina Benali')],
  stats: { per_exercise: [{ exercise_id: 'e1', median_seconds: 1080 }, { exercise_id: 'e2', median_seconds: null }, { exercise_id: 'e3', median_seconds: null }] },
}
const ROOM: Room = {
  room: 3,
  help: [{ id: 'h1', member_id: 'm3', name: 'Chaïmae Idrissi', exercise_id: 'e2', note: 'l’index n’est pas utilisé', state: 'open', taken_by: null, taken_at: null, created_at: '2026-12-01T09:27:00Z' }],
  inactive: [{ member_id: 'm2', since: '2026-12-01T09:12:00Z' }],
  inactive_after_seconds: 600,
  auto_release: null,
  message: null,
  server_time: NOW,
}

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true, now: new Date(NOW) }))
afterEach(() => vi.useRealTimers())

function backend(lab: Lab = LAB, room: Room | 'fail' = ROOM) {
  const sent: { path: string; body: unknown }[] = []
  let current = { lab, room }
  const body = (init: RequestInit | undefined) => (init?.body ? JSON.parse(String(init.body)) : {})
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/labs': () => json(200, { labs: [current.lab] }),
      'GET /app/classes/k/labs/l1': () => json(200, { lab: current.lab }),
      'GET /app/classes/k/labs/l1/submissions': () => json(200, GRID),
      'GET /app/classes/k/labs/l1/room': () => (current.room === 'fail' ? apiError(500, 'internal') : json(200, current.room)),
      'POST /app/classes/k/labs/l1/help/h1/take': () => {
        sent.push({ path: 'take', body: null })
        if (current.room !== 'fail') current = { ...current, room: { ...current.room, help: current.room.help.map((h) => ({ ...h, state: 'taken' as const, taken_by: 'p1' })) } }
        return json(200, { help: {} })
      },
      'POST /app/classes/k/labs/l1/exercises/e3/release': () => {
        sent.push({ path: 'release', body: null })
        current = { ...current, lab: { ...current.lab, exercises_list: current.lab.exercises_list.map((e) => (e.id === 'e3' ? { ...e, released_at: NOW } : e)) } }
        return json(200, { lab: current.lab })
      },
      'PUT /app/classes/k/labs/l1/auto-release': (init) => {
        const b = body(init) as { percent: number | null }
        sent.push({ path: 'auto-release', body: b })
        current = { ...current, lab: { ...current.lab, auto_release_percent: b.percent } }
        return json(200, { lab: current.lab })
      },
      'POST /app/classes/k/labs/l1/message': (init) => {
        sent.push({ path: 'message', body: body(init) })
        return json(200, { message: { text: 'x', at: NOW, until: NOW } })
      },
    },
  })
  return { ...api, sent }
}

test('the live room: KPIs with the median time and the queue, cards with their cells, the queue taken with "Je viens"', async () => {
  const b = backend()
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-kpi-ex-e1-figure')).toHaveTextContent('2 / 3')
  expect(screen.getByTestId('lab-kpi-ex-e1-note')).toHaveTextContent('médiane 18 min')
  // The second exercise has no median yet: since its release.
  expect(screen.getByTestId('lab-kpi-ex-e2-note')).toHaveTextContent('débloqué depuis')
  expect(screen.queryByTestId('lab-kpi-ex-e3')).not.toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('lab-kpi-help-value')).toHaveTextContent('1'))
  expect(screen.getByTestId('lab-kpi-idle-value')).toHaveTextContent('1')
  expect(screen.getByTestId('lab-state')).toHaveTextContent('En direct')
  expect(screen.getByTestId('lab-close')).toHaveTextContent('Terminer le TP')
  expect(screen.getByTestId('lab-project')).toHaveAttribute('target', '_blank')
  // The room: the unreleased exercise is locked, a handed-in cell opens the answer.
  expect(screen.getByTestId('lab-grid-cell-m1-e3-locked')).toBeInTheDocument()
  expect(screen.getByTestId('lab-grid-cell-m3-e1-none')).toBeInTheDocument()
  expect(await screen.findByTestId('lab-grid-row-m3-asking')).toBeInTheDocument()
  expect(screen.getByTestId('lab-grid-row-m2-idle')).toBeInTheDocument()
  // The queue.
  expect(screen.getByTestId('lab-live-help-h1-name')).toHaveTextContent('Chaïmae Idrissi')
  expect(screen.getByTestId('lab-live-help-h1-about')).toHaveTextContent('Ex. 2 · l’index n’est pas utilisé')
  fireEvent.click(screen.getByTestId('lab-live-help-h1-take'))
  expect(await screen.findByTestId('lab-live-help-h1-taken')).toHaveTextContent('Vous y allez')
  expect(b.sent.map((s) => s.path)).toEqual(['take'])
  // Filters.
  fireEvent.click(screen.getByTestId('lab-answers-filter-help'))
  expect(screen.getByTestId('lab-answers-filter-help-count')).toHaveTextContent('1')
  expect(screen.queryByTestId('lab-grid-row-m1')).not.toBeInTheDocument()
  expect(screen.getByTestId('lab-grid-row-m3')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('lab-answers-filter-behind'))
  expect(screen.getByTestId('lab-grid-row-m3')).toBeInTheDocument()
  expect(screen.queryByTestId('lab-grid-row-m1')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('the next exercise is unlocked from the course, and the automatic threshold is set then removed', async () => {
  const b = backend()
  renderApp('/workspace/org-a/classes/k/labs/l1')
  fireEvent.click(await screen.findByTestId('lab-live-auto-on'))
  await waitFor(() => expect(b.sent).toContainEqual({ path: 'auto-release', body: { percent: 80 } }))
  await waitFor(() => expect(screen.getByTestId('lab-live-auto-on-label')).toHaveTextContent('Débloquer l’ex. 3 quand 80 % ont fini l’ex. 2'))
  fireEvent.change(screen.getByTestId('lab-live-auto-percent'), { target: { value: '90' } })
  await waitFor(() => expect(b.sent).toContainEqual({ path: 'auto-release', body: { percent: 90 } }))
  fireEvent.click(screen.getByTestId('lab-live-auto-on'))
  await waitFor(() => expect(b.sent).toContainEqual({ path: 'auto-release', body: { percent: null } }))
  expect(screen.getByTestId('lab-live-release-next')).toHaveTextContent('Débloquer l’exercice 3')
  fireEvent.click(screen.getByTestId('lab-live-release-next'))
  await waitFor(() => expect(b.sent.map((s) => s.path)).toContain('release'))
  await waitFor(() => expect(screen.queryByTestId('lab-live-release-next')).not.toBeInTheDocument())
  expect(screen.getByTestId('lab-live-step-e3-badge')).toHaveTextContent('Débloqué à')
})

test('a message to the room is sent from the header', async () => {
  const b = backend()
  renderApp('/workspace/org-a/classes/k/labs/l1')
  fireEvent.click(await screen.findByTestId('lab-message-open-dialog'))
  const send = await screen.findByTestId('lab-message-send')
  expect(send).toBeDisabled()
  fireEvent.change(screen.getByTestId('lab-message-text'), { target: { value: 'Pause de 5 minutes' } })
  fireEvent.click(send)
  await waitFor(() => expect(b.sent).toContainEqual({ path: 'message', body: { text: 'Pause de 5 minutes' } }))
  await waitFor(() => expect(screen.queryByTestId('lab-message-dialog')).not.toBeInTheDocument())
})

test('a room read that fails says so in the queue and can be tried again; the grid still shows', async () => {
  backend(LAB, 'fail')
  renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-live-help-failed', {}, { timeout: 8_000 })).toBeInTheDocument()
  expect(screen.getByTestId('lab-live-help-retry')).toBeInTheDocument()
  expect(screen.getByTestId('lab-grid-row-m1')).toBeInTheDocument()
  expect(screen.getByTestId('lab-kpi-help-value')).toHaveTextContent('—')
})

test('a closed live lab shows the grid as a normal lab, with no live tools', async () => {
  backend({ ...LAB, state: 'closed' })
  renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grid-table')).toBeInTheDocument()
  expect(screen.queryByTestId('lab-live-help')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-project')).not.toBeInTheDocument()
  expect(screen.getByTestId('lab-state')).toHaveTextContent('Clos')
})

test('the filters and the typing signal', () => {
  const rows = gridRows(GRID, LAB.exercises_list)
  const ctx = { help: new Set(['m3']), idle: new Set(['m2']), openEx: [true, true, false], behind: behindExercise(LAB) }
  expect(ctx.behind).toBe(0)
  expect(liveFilterRows(rows, 'help', ctx).map((r) => r.member_id)).toEqual(['m3'])
  expect(liveFilterRows(rows, 'idle', ctx).map((r) => r.member_id)).toEqual(['m2'])
  expect(liveFilterRows(rows, 'behind', ctx).map((r) => r.member_id)).toEqual(['m3'])
  expect(liveFilterRows(rows, 'none', ctx).map((r) => r.member_id)).toEqual(['m3'])
  expect(liveFilterRows(rows, 'done', ctx).map((r) => r.member_id)).toEqual(['m1'])
  expect(behindExercise({ ...LAB, exercises_list: [ex('e1', 0, NOW), ex('e2', 1, null)] })).toBeNull()
  // The signal: once per 15 s per exercise, only online, ids only.
  const send = vi.fn().mockResolvedValue({})
  const socket = { getState: () => ({ status: 'online' }), send } as never
  sendDrafting(socket, 'k', 'l1', 'e1', 1_000)
  sendDrafting(socket, 'k', 'l1', 'e1', 10_000)
  sendDrafting(socket, 'k', 'l1', 'e2', 10_000)
  sendDrafting(socket, 'k', 'l1', 'e1', 17_000)
  expect(send.mock.calls.map((c) => c[1])).toEqual([
    { class_id: 'k', lab_id: 'l1', exercise_id: 'e1' },
    { class_id: 'k', lab_id: 'l1', exercise_id: 'e2' },
    { class_id: 'k', lab_id: 'l1', exercise_id: 'e1' },
  ])
  const offline = vi.fn()
  sendDrafting({ getState: () => ({ status: 'offline' }), send: offline } as never, 'k', 'l1', 'e1', 99_000)
  expect(offline).not.toHaveBeenCalled()
})
