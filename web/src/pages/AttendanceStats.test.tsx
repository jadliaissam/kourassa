import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Grid, Stats } from '../workspace/attendance-api'
import type { SchoolClass } from '../workspace/classes-api'

// Stats, exports and the sign-in sheet (M1-T19).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
const STATS: Stats = {
  students: [
    { member_id: 'm1', name: 'Amina Benali', present: 1, late: 1, absent: 0, excused: 0, rate: 1 },
    { member_id: 'm2', name: 'Badr Alaoui', present: 0, late: 0, absent: 1, excused: 1, rate: 0 },
  ],
  groups: [{ group_id: 'td1', kind: 'td', name: 'TD1', rate: 0.667 }],
  class: { rate: 0.667 },
  trend: [
    { session_id: 's1', opened_at: '2026-01-15T09:00:00Z', group_name: 'TD1', absent: 1, counted: 2 },
    { session_id: 's2', opened_at: '2026-01-16T09:00:00Z', group_name: 'TD1', absent: 0, counted: 1 },
  ],
}
const GRID: Grid = {
  sessions: [],
  students: [
    { member_id: 'm1', name: 'Amina Benali', cells: '' },
    { member_id: 'm2', name: 'Badr Alaoui', cells: '' },
  ],
  truncated: { sessions: false, students: false },
}

function backend() {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [{ id: 'td1', kind: 'td', name: 'TD1', members: 2 }] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/attendance/past': () => json(200, { sessions: [], next: '' }),
      'GET /app/classes/k/attendance/stats': () => json(200, STATS),
      'GET /app/classes/k/attendance/grid': () => json(200, GRID),
    },
  })
}

afterEach(() => {
  document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
})

test('the stats view: rates, the trend with its table, the students sorted, the export links', async () => {
  backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
  fireEvent.click(await screen.findByTestId('attendance-view-stats'))
  expect(await screen.findByTestId('attendance-stats-class-value')).toHaveTextContent(/67\s?%/)
  expect(screen.getByTestId('attendance-stats-group-td1-label')).toHaveTextContent('TD TD1')
  expect(within(screen.getByTestId('attendance-trend-chart')).getAllByTestId(/^attendance-trend-bar-s\d$/)).toHaveLength(2)
  expect(screen.getByTestId('attendance-trend-bar-s1-title')).toHaveTextContent('1 absents sur 2')
  // No mark for a session without absences.
  expect(screen.queryByTestId('attendance-trend-bar-s2-mark')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('attendance-trend-toggle'))
  expect(screen.getByTestId('attendance-trend-row-s1-absent')).toHaveTextContent('1 absents sur 2')

  const names = () => screen.getAllByTestId(/^attendance-stats-row-m\d-name$/).map((e) => e.textContent)
  expect(names()).toEqual(['Amina Benali', 'Badr Alaoui'])
  fireEvent.click(screen.getByTestId('attendance-stats-sort'))
  expect(names()).toEqual(['Badr Alaoui', 'Amina Benali'])
  expect(screen.getByTestId('attendance-stats-row-m2-rate')).toHaveTextContent(/0\s?%/)

  expect(screen.getByTestId('attendance-export-csv')).toHaveAttribute('href', '/app/classes/k/attendance/export?format=csv&lang=fr')
  fireEvent.change(screen.getByTestId('attendance-group'), { target: { value: 'td1' } })
  await waitFor(() => expect(screen.getByTestId('attendance-export-xlsx')).toHaveAttribute('href', '/app/classes/k/attendance/export?format=xlsx&lang=fr&group_id=td1'))
  expect(screen.getByTestId('attendance-sheet')).toHaveAttribute('href', '/workspace/org-a/classes/k/sheet?group=td1')
})

test('the class overview shows the attendance rate', async () => {
  backend()
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-overview-rate-value')).toHaveTextContent(/67\s?%/)
})

test('the sign-in sheet: a line per student with a signature box, in French then Arabic (right to left)', async () => {
  backend()
  const print = vi.spyOn(window, 'print').mockImplementation(() => {})
  const { container, unmount } = renderApp('/workspace/org-a/classes/k/sheet?group=td1')
  expect(await screen.findByTestId('sheet-row-m1-name')).toHaveTextContent('Amina Benali')
  expect(screen.getByTestId('sheet-title')).toHaveTextContent('Feuille d’émargement — L3 Info')
  expect(screen.getByTestId('sheet-group')).toHaveTextContent('TD TD1')
  expect(screen.getByTestId('sheet-th-signature')).toHaveTextContent('Signature')
  expect(screen.getByTestId('sheet-count')).toHaveTextContent('2 étudiants')
  // The buttons are not printed.
  expect(screen.getByTestId('sheet-actions')).toHaveClass('print:hidden')
  expectEveryElementHasTestId(container)
  fireEvent.click(screen.getByTestId('sheet-print'))
  expect(print).toHaveBeenCalled()
  unmount()

  document.cookie = 'kourassa-locale=ar; Path=/'
  renderApp('/workspace/org-a/classes/k/sheet')
  expect(await screen.findByTestId('sheet-th-signature')).toHaveTextContent('التوقيع')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(screen.getByTestId('sheet-group')).toHaveTextContent('القسم كله')
  print.mockRestore()
})
