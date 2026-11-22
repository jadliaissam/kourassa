import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { AttendanceSession, Grid } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'
import { GRID_VARS, ROW_HEIGHT } from './AttendanceGrid'

// The Attendance tab's history (M1-T18): past sessions a page at a time, the
// group filter, and the virtualized grid whose cell edit updates the counts.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}

const past = (i: number): AttendanceSession => ({
  id: `p${i}`, group_id: null, group_name: '', group_kind: '', status: 'closed', planned_for: null,
  opened_at: new Date(Date.UTC(2026, 0, 30 - i, 9)).toISOString(), ends_at: new Date(Date.UTC(2026, 0, 30 - i, 11)).toISOString(),
  late_after_minutes: 10, closed_at: null, present: 20, late: 2, absent: 3, excused: 1,
})

/** 300 students × 30 sessions: student i was absent at session i % 30, else present. */
function bigGrid(): Grid {
  const sessions = Array.from({ length: 30 }, (_, j) => ({
    id: `g${j}`, group_id: null, group_name: '', group_kind: '', status: 'closed' as const, opened_at: new Date(Date.UTC(2026, 0, 1 + j, 9)).toISOString(),
  }))
  const students = Array.from({ length: 300 }, (_, i) => ({
    member_id: `m${i}`, name: `Étudiant ${String(i).padStart(3, '0')}`, cells: sessions.map((_, j) => (j === i % 30 ? 'A' : 'P')).join(''),
  }))
  return { sessions, students, truncated: { sessions: false, students: false } }
}

function backend() {
  const calls: string[] = []
  const puts: unknown[] = []
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [{ id: 'td1', kind: 'td', name: 'TD1', members: 2 }] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/attendance/past': (_i, url) => {
        calls.push(url.search)
        const before = url.searchParams.get('before')
        return before ? json(200, { sessions: [past(50)], next: '' }) : json(200, { sessions: Array.from({ length: 50 }, (_, i) => past(i)), next: 'cursor1' })
      },
      'GET /app/classes/k/attendance/grid': (_i, url) => {
        calls.push(`grid${url.search}`)
        return json(200, bigGrid())
      },
      'PUT /app/classes/k/attendance/sessions/*/records/*': (init, url) => {
        puts.push({ path: url.pathname, body: JSON.parse(String(init?.body)) })
        return json(200, { record: { member_id: 'm0', name: 'Étudiant 000', status: 'excused', checked_in_at: null, source: 'auto_close' } })
      },
    },
  })
  return { api, calls, puts }
}

test('past sessions: a page, then "Voir plus"; the group filter asks again', async () => {
  const { calls } = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  expect(await screen.findByTestId('attendance-past-p0-counts')).toHaveTextContent('20 présents · 2 en retard · 3 absents · 1 excusés')
  expect(screen.getByTestId('attendance-past-p0-open')).toHaveAttribute('href', '/workspace/org-a/classes/k/sessions/p0/live')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('attendance-past-more'))
  expect(await screen.findByTestId('attendance-past-p50')).toBeInTheDocument()
  expect(screen.queryByTestId('attendance-past-more')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('attendance-group'), { target: { value: 'td1' } })
  await waitFor(() => expect(calls).toContain('?group_id=td1'))
})

test('the grid: 300 × 30 renders only the visible rows, scrolls, and a cell edit updates the cell and the counts', async () => {
  const { puts } = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('attendance-view-grid'))
  const scroller = await screen.findByTestId('attendance-grid-scroller')
  // Virtualized: a window of rows (600 px fallback / 36 px + overscan), not 300.
  const rendered = () => within(scroller).getAllByRole('row').length - 1 // minus the header
  expect(rendered()).toBeLessThan(40)
  expect(screen.getByTestId('attendance-grid-body')).toHaveStyle({ height: `${300 * ROW_HEIGHT}px` })
  expect(screen.queryByTestId('attendance-grid-row-m200')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Scroll to row 200.
  scroller.scrollTop = 200 * ROW_HEIGHT
  fireEvent.scroll(scroller)
  expect(await screen.findByTestId('attendance-grid-row-m200')).toBeInTheDocument()
  expect(rendered()).toBeLessThan(40)
  // The focused row stays rendered when it scrolls away.
  screen.getByTestId('attendance-grid-cell-m200-g1').focus()
  scroller.scrollTop = 0
  fireEvent.scroll(scroller)
  expect(screen.getByTestId('attendance-grid-cell-m200-g1')).toHaveFocus()
  screen.getByTestId('attendance-grid-cell-m200-g1').blur()
  scroller.scrollTop = 0
  fireEvent.scroll(scroller)

  // Session g0: 290 came (10 absent: students 0, 30, 60…), out of 300.
  expect(await screen.findByTestId('attendance-grid-col-g0-count')).toHaveTextContent('290/300')
  const cell = screen.getByTestId('attendance-grid-cell-m0-g0')
  expect(cell).toHaveAttribute('data-cell', 'A')
  fireEvent.click(cell)
  fireEvent.change(await screen.findByTestId('correction-status'), { target: { value: 'present' } })
  fireEvent.change(screen.getByTestId('correction-reason'), { target: { value: 'Oubli de pointage' } })
  fireEvent.click(screen.getByTestId('correction-submit'))
  await waitFor(() => expect(puts).toEqual([{ path: '/app/classes/k/attendance/sessions/g0/records/m0', body: { status: 'present', reason: 'Oubli de pointage' } }]))
  await waitFor(() => expect(screen.getByTestId('attendance-grid-cell-m0-g0')).toHaveAttribute('data-cell', 'P'))
  expect(screen.getByTestId('attendance-grid-col-g0-count')).toHaveTextContent('291/300')
  // Day and month in the header (not a cut short date).
  expect(screen.getByTestId('attendance-grid-col-g0-date')).toHaveTextContent('01/01')
})

test('the grid: the name column is a variable, narrow on a phone and wide from md, shared by the header, the rows and the width', async () => {
  backend()
  renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('attendance-view-grid'))
  const scroller = await screen.findByTestId('attendance-grid-scroller')
  // The widths are declared once, as variables with a phone value and an md one.
  expect(GRID_VARS).toContain('[--grid-name:7rem]')
  expect(GRID_VARS).toContain('md:[--grid-name:16rem]')
  for (const c of GRID_VARS.split(' ')) expect(scroller).toHaveClass(c)
  // No fixed 16rem left in the inline widths: every one reads the variables.
  const head = screen.getByTestId('attendance-grid-head')
  expect(head.getAttribute('style')).toContain('var(--grid-name)')
  expect(head.getAttribute('style')).not.toContain('16rem')
  expect(screen.getByTestId('attendance-grid-body').getAttribute('style')).toContain('var(--grid-name)')
  expect(await screen.findByTestId('attendance-grid-row-m0')).toHaveAttribute('style', expect.stringContaining('var(--grid-name)'))
  // The truncated name keeps its full text as the title; the column sticks to the start edge (RTL-safe).
  const name = screen.getByTestId('attendance-grid-row-m0-name')
  expect(name).toHaveAttribute('title', 'Étudiant 000')
  expect(name).toHaveClass('sticky', 'start-0', 'truncate')
})
