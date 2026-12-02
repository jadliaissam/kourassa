import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { student } from '../test/studentsBackend'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Member } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'
import { ENGAGEMENT_PRESET, type EngagementRules, type EngagementSettings, type MemberPoints } from '../workspace/engagement-api'
import type { MemberDetails } from '../workspace/member-details-api'

// M11-T01b: the class's points: the settings card on the Overview, the
// Points column of the Students tab and the student's page, and the
// student's "Mes points" strip.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }

const cls = (over: Partial<SchoolClass> = {}): SchoolClass => ({
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null, ai_language: 'fr', ...over,
})

const settings = (over: Partial<EngagementSettings> = {}): EngagementSettings => ({ enabled: false, leaderboard: false, rules: { ...ENGAGEMENT_PRESET }, updated_at: null, ...over })
const orgs = () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] })
const PUT = 'PUT /app/classes/k/engagement'
const bodies = (api: ReturnType<typeof fakeApi>) => api.calls(PUT).map(([, i]) => JSON.parse(String(i?.body)) as Record<string, unknown>)
const rule = (kind: string) => screen.getByTestId(`class-engagement-rule-${kind}`)

/** The class's engagement settings, kept in memory like the server (a refusal: `refuse`, its error code). */
function backend(c: SchoolClass, { account = PROF, refuse = '' } = {}) {
  const state = { ...settings() }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': orgs,
      'GET /app/classes/k': () => json(200, { class: c }),
      'GET /app/classes/k/engagement': () => json(200, { engagement: state, preset: ENGAGEMENT_PRESET, kinds: Object.keys(ENGAGEMENT_PRESET) }),
      [PUT]: (init) => {
        if (refuse) return apiError(refuse === 'class_read_only' ? 409 : 400, refuse)
        const b = JSON.parse(String(init!.body)) as { enabled?: boolean; leaderboard?: boolean; rules?: EngagementRules }
        if (b.enabled !== undefined) state.enabled = b.enabled
        if (b.leaderboard !== undefined) state.leaderboard = b.leaderboard
        if (b.rules) state.rules = b.rules
        state.updated_at = '2026-11-20T10:00:00Z'
        return json(200, { engagement: state, preset: ENGAGEMENT_PRESET, kinds: Object.keys(ENGAGEMENT_PRESET) })
      },
    },
  })
  return { ...api, data: state }
}

test('the card: off by default; turning it on fills the preset and saves nothing until "Enregistrer"; the body is the change only', async () => {
  const api = backend(cls())
  const { container } = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-engagement-title')).toHaveTextContent('Points d’engagement')
  const sw = await screen.findByTestId('class-engagement-enabled')
  expect(sw).not.toBeChecked()
  expect(screen.getByRole('switch', { name: /Activer les points/ })).toBe(sw)
  expect(screen.queryByTestId('class-engagement-rules')).toBeNull()
  expect(screen.getByTestId('class-engagement-save')).toBeDisabled()
  // The two statements of decisions 2 and 3, always there.
  expect(screen.getByTestId('class-engagement-never-grades')).toHaveTextContent('Les points ne comptent jamais dans les notes')
  expect(screen.getByTestId('class-engagement-history')).toHaveTextContent('Les règles s’appliquent à tout l’historique de la classe, même si vous les changez plus tard')
  // The leaderboard switch only shows with the rules (M11-T02b).
  expect(screen.queryByTestId('class-engagement-leaderboard')).toBeNull()

  fireEvent.click(sw)
  expect(rule('attendance-present')).toHaveValue('2')
  expect(rule('attendance-late')).toHaveValue('1')
  expect(rule('quiz-submitted')).toHaveValue('3')
  expect(rule('quiz-pass')).toHaveValue('2')
  expect(rule('lab-on-time')).toHaveValue('3')
  expect(rule('assignment-on-time')).toHaveValue('3')
  expect(rule('material-done')).toHaveValue('1')
  expect(rule('participation-plus')).toHaveValue('1')
  expect(rule('participation-minus')).toHaveValue('0')
  // Plain labels, and the visibility note about participation.
  expect(screen.getByTestId('class-engagement-rule-lab-on-time-label')).toHaveTextContent('TP rendu à temps')
  expect(screen.getByTestId('class-engagement-students-see')).toHaveTextContent('visibles pour les étudiants dès que la règle vaut plus de 0')
  expect(screen.getByTestId('class-engagement-students-see')).toHaveTextContent('−1 vaut 0 par défaut')
  expect(api.calls(PUT)).toHaveLength(0)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Validation: not a whole number 0-100, per field; nothing is sent.
  fireEvent.change(rule('attendance-present'), { target: { value: '2,5' } })
  fireEvent.change(rule('quiz-pass'), { target: { value: '101' } })
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  expect(await screen.findByTestId('class-engagement-rule-attendance-present-error')).toHaveTextContent('nombre entier de 0 à 100')
  expect(screen.getByTestId('class-engagement-rule-quiz-pass-error')).toBeInTheDocument()
  expect(screen.queryByTestId('class-engagement-rule-lab-on-time-error')).toBeNull()
  expect(api.calls(PUT)).toHaveLength(0)

  // Arabic-Indic digits are read; the whole rules go with the switch.
  fireEvent.change(rule('attendance-present'), { target: { value: '٥' } })
  fireEvent.change(rule('quiz-pass'), { target: { value: '0' } })
  expect(screen.queryByTestId('class-engagement-rule-attendance-present-error')).toBeNull()
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  await waitFor(() => expect(bodies(api)).toHaveLength(1))
  expect(bodies(api)[0]).toEqual({ enabled: true, rules: { ...ENGAGEMENT_PRESET, attendance_present: 5, quiz_pass: 0 } })
  expect(await screen.findByText('Points enregistrés.')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('class-engagement-save')).toBeDisabled())
  expect(rule('attendance-present')).toHaveValue('5')

  // Only a changed rule set is sent (the switch is unchanged); then off sends the switch alone.
  fireEvent.change(rule('lab-on-time'), { target: { value: '4' } })
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  await waitFor(() => expect(bodies(api)).toHaveLength(2))
  expect(bodies(api)[1]).toEqual({ rules: { ...ENGAGEMENT_PRESET, attendance_present: 5, quiz_pass: 0, lab_on_time: 4 } })
  await waitFor(() => expect(screen.getByTestId('class-engagement-save')).toBeDisabled())
  fireEvent.click(screen.getByTestId('class-engagement-enabled'))
  expect(screen.queryByTestId('class-engagement-rules')).toBeNull()
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  await waitFor(() => expect(bodies(api)).toHaveLength(3))
  expect(bodies(api)[2]).toEqual({ enabled: false })
  expect(await screen.findByText('Points désactivés.')).toBeInTheDocument()
  // Turning it on again offers the saved rules (the professor's), and the preset button restores the proposal.
  fireEvent.click(screen.getByTestId('class-engagement-enabled'))
  expect(rule('lab-on-time')).toHaveValue('4')
  fireEvent.click(screen.getByTestId('class-engagement-preset'))
  expect(rule('lab-on-time')).toHaveValue('3')
  expect(rule('attendance-present')).toHaveValue('2')
})

test('the card: the leaderboard switch (off by default) is saved alone, and with the switch when turned on together', async () => {
  const api = backend(cls())
  renderApp('/workspace/org-a/classes/k?tab=settings')
  fireEvent.click(await screen.findByTestId('class-engagement-enabled'))
  const lb = screen.getByTestId('class-engagement-leaderboard')
  expect(lb).not.toBeChecked()
  expect(screen.getByRole('switch', { name: /Activer le classement/ })).toBe(lb)
  fireEvent.click(lb)
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  await waitFor(() => expect(bodies(api)).toHaveLength(1))
  expect(bodies(api)[0]).toEqual({ enabled: true, leaderboard: true })
  await waitFor(() => expect(screen.getByTestId('class-engagement-save')).toBeDisabled())
  expect(screen.getByTestId('class-engagement-leaderboard')).toBeChecked()
  // Alone: nothing else is sent.
  fireEvent.click(screen.getByTestId('class-engagement-leaderboard'))
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  await waitFor(() => expect(bodies(api)).toHaveLength(2))
  expect(bodies(api)[1]).toEqual({ leaderboard: false })
})

test('the card: a refused save says why (invalid_rules, class_read_only)', async () => {
  backend(cls(), { refuse: 'invalid_rules' })
  const first = renderApp('/workspace/org-a/classes/k?tab=settings')
  fireEvent.click(await screen.findByTestId('class-engagement-enabled'))
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  expect(await screen.findByTestId('class-engagement-error')).toHaveTextContent('Règles refusées')
  // Editing clears it.
  fireEvent.change(rule('quiz-pass'), { target: { value: '7' } })
  expect(screen.queryByTestId('class-engagement-error')).toBeNull()
  first.unmount()

  backend(cls(), { refuse: 'class_read_only' })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  fireEvent.click(await screen.findByTestId('class-engagement-enabled'))
  fireEvent.click(screen.getByTestId('class-engagement-save'))
  expect(await screen.findByTestId('class-engagement-error')).toHaveTextContent('Cette classe est en lecture seule')
})

test('the card: read-only on an archived class and under impersonation (no save, nothing sent)', async () => {
  const archived = backend(cls({ archived_at: '2026-10-30T12:00:00Z' }))
  const first = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-engagement-enabled')).toBeDisabled()
  expect(screen.getByTestId('class-engagement-hint')).toHaveTextContent('lecture seule')
  expect(screen.queryByTestId('class-engagement-save')).toBeNull()
  fireEvent.click(screen.getByTestId('class-engagement-enabled'))
  expect(screen.getByTestId('class-engagement-enabled')).not.toBeChecked()
  expect(archived.calls(PUT)).toHaveLength(0)
  first.unmount()

  const imp = backend(cls(), { account: { ...PROF, impersonator_id: 'admin-1' } })
  imp.data.enabled = true
  const second = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-engagement-enabled')).toBeDisabled()
  expect(screen.getByTestId('class-engagement-enabled')).toBeChecked()
  expect(rule('attendance-present')).toBeDisabled()
  expect(screen.queryByTestId('class-engagement-save')).toBeNull()
  expect(screen.queryByTestId('class-engagement-preset')).toBeNull()
  second.unmount()
})

const member = (id: string, name: string): Member => ({
  id, account_id: `a-${id}`, display_name: name, email: `${id}@uh2.ma`, status: 'active', joined_at: '2026-10-30T10:00:00Z', groups: [],
})
const POINTS: MemberPoints[] = [
  {
    member_id: 'm1',
    total: 7,
    breakdown: [
      { kind: 'attendance_present', count: 2, each: 2, points: 4 },
      { kind: 'quiz_submitted', count: 1, each: 3, points: 3 },
      { kind: 'participation_minus', count: 0, each: 0, points: 0 },
    ],
  },
  { member_id: 'm2', total: 0, breakdown: [] },
]

/** The Students tab with points (`on`), the totals read from `totals` (changed between reads by a test). */
function studentsBackend(on: boolean) {
  const state = { on, totals: POINTS }
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': orgs,
      'GET /app/classes/k': () => json(200, { class: cls() }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: false, read_only: '', channels: [] } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: [member('m1', 'Amine'), member('m2', 'Salma'), member('m3', 'Youssef')], next: '' }),
      'GET /app/classes/k/students': () => {
        const rows = [student('m1', 'Amine'), student('m2', 'Salma'), student('m3', 'Youssef')]
        return json(200, {
          students: rows, next: '', total: 3, from: 1, groups: [], has_roster: false, risk_enabled: false, capped: false, low_attendance_threshold: 70, low_average_threshold: 10, server_time: '2026-11-20T10:00:00Z',
          counts: { all: 3, pending: 0, no_group: { cours: 3, td: 3, tp: 3 }, low_attendance: 0, low_average: 0, muted: 0, unmatched: 0, flagged: 0 },
        })
      },
      'GET /app/classes/k/engagement': () => json(200, { engagement: settings({ enabled: state.on }), preset: ENGAGEMENT_PRESET, kinds: [] }),
      'GET /app/classes/k/engagement/points': () => json(200, { enabled: state.on, rules: ENGAGEMENT_PRESET, members: state.totals }),
    },
  })
  return { ...api, data: state }
}

test('the Students tab: the points figure only where the class has points on; refreshed on engagement.changed', async () => {
  const off = studentsBackend(false)
  const first = renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-name-m1')).toHaveTextContent('Amine')
  await waitFor(() => expect(off.calls('GET /app/classes/k/engagement')).toHaveLength(1))
  expect(screen.queryByTestId('students-points-m1')).toBeNull()
  // Nobody reads the points while the class has them off (the professor's preview is the card's).
  expect(off.calls('GET /app/classes/k/engagement/points')).toHaveLength(0)
  first.unmount()

  const on = studentsBackend(true)
  const { container, sockets } = renderApp('/workspace/org-a/classes/k?tab=students')
  await waitFor(() => expect(screen.getByTestId('students-points-m1')).toHaveTextContent('7'))
  expect(screen.getByTestId('students-points-m2')).toHaveTextContent('0')
  // A member the points do not list (pending, removed) shows a dash.
  expect(screen.getByTestId('students-points-m3')).toHaveTextContent('–')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:p1', 'class:k']))
  on.data.totals = [{ member_id: 'm1', total: 9, breakdown: [] }, { member_id: 'm2', total: 1, breakdown: [] }]
  act(() => sockets.last.receive({ type: 'engagement.changed', topic: 'class:k', seq: 1 }))
  await waitFor(() => expect(screen.getByTestId('students-points-m1')).toHaveTextContent('9'))
  expect(screen.getByTestId('students-points-m2')).toHaveTextContent('1')

  // The class turns points off: the figures go.
  on.data.on = false
  act(() => sockets.last.receive({ type: 'engagement.changed', topic: 'class:k', seq: 2 }))
  await waitFor(() => expect(screen.queryByTestId('students-points-m1')).toBeNull())
})

const DETAILS: MemberDetails = {
  member: {
    member_id: 'm1', name: 'Amina Benali', email: 'amina@etu.test', status: 'active', joined_at: '2026-01-10T10:00:00Z',
    institutional_id: null, institutional_id_confirmed: false, institutional_email: null, roster_matched: false, groups: [],
  },
  attendance: { rate: null, groups: [], records: [] },
  participation: { plus: 0, minus: 0, net: 0 },
  note: null,
}

test("the student's page for the professor: the Points section with the breakdown, only where points are on", async () => {
  const routes = (on: boolean) => ({
    'GET /app/me/orgs': orgs,
    'GET /app/classes/k/members/m1': () => json(200, DETAILS),
    'GET /app/classes/k/members/m1/grades': () => apiError(404, 'not_found'),
    'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
    'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
    'GET /app/classes/k/engagement': () => json(200, { engagement: settings({ enabled: on }), preset: ENGAGEMENT_PRESET, kinds: [] }),
    'GET /app/classes/k/engagement/points': () => json(200, { enabled: on, rules: ENGAGEMENT_PRESET, members: POINTS }),
  })
  fakeApi({ account: PROF, routes: routes(true) })
  const { container, unmount } = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-points-total-value')).toHaveTextContent('7')
  expect(screen.getByTestId('student-details-points-title')).toHaveTextContent('Points')
  const lines = screen.getByTestId('student-details-points-lines')
  expect(within(lines).getByTestId('student-details-points-lines-attendance-present-label')).toHaveTextContent('Présences')
  expect(within(lines).getByTestId('student-details-points-lines-attendance-present-count')).toHaveTextContent('2 × 2')
  expect(within(lines).getByTestId('student-details-points-lines-attendance-present-points')).toHaveTextContent('+4')
  expect(within(lines).getByTestId('student-details-points-lines-quiz-submitted-points')).toHaveTextContent('+3')
  // An event that did not happen has no line.
  expect(within(lines).queryByTestId('student-details-points-lines-participation-minus')).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  unmount()

  fakeApi({ account: PROF, routes: routes(false) })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-participation')).toBeInTheDocument()
  expect(screen.queryByTestId('student-details-points')).toBeNull()
})

const ACTIVE = {
  member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [],
  read_only: false, timezone: 'Africa/Casablanca',
}

function studentBackend(initial: unknown) {
  const state = { engagement: initial }
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: ACTIVE }),
      'GET /app/me/classes/k1/engagement': () => json(200, { engagement: state.engagement }),
    },
  })
  return { ...api, data: state }
}

test('"Mes points": absent while the class has points off; the total and the lines when on; live on engagement.changed and membership.changed', async () => {
  const off = studentBackend({ enabled: false })
  const first = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-class-sections')).toBeInTheDocument()
  expect(screen.queryByTestId('student-points')).toBeNull()
  first.unmount()
  expect(off.calls('GET /app/me/classes/k1/engagement')).toHaveLength(1)

  const on = studentBackend({
    enabled: true,
    total: 7,
    breakdown: [
      { kind: 'attendance_present', count: 2, each: 2, points: 4 },
      { kind: 'quiz_submitted', count: 1, each: 3, points: 3 },
      { kind: 'quiz_pass', count: 0, each: 2, points: 0 },
    ],
  })
  const { container, sockets } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-points-total-value')).toHaveTextContent('7 points')
  expect(screen.getByTestId('student-points-title')).toHaveTextContent('Mes points')
  expect(screen.getByTestId('student-points-lines-attendance-present-label')).toHaveTextContent('Présences')
  expect(screen.getByTestId('student-points-lines-attendance-present-count')).toHaveTextContent('2 × 2')
  expect(screen.getByTestId('student-points-lines-attendance-present-points')).toHaveTextContent('+4')
  expect(screen.getByTestId('student-points-lines-quiz-submitted-points')).toHaveTextContent('+3')
  expect(screen.queryByTestId('student-points-lines-quiz-pass')).toBeNull()
  expect(screen.getByTestId('student-points-hint')).toHaveTextContent('ne comptent jamais dans vos notes')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:s1', 'class:k1']))
  // A rule changed by the professor.
  on.data.engagement = { enabled: true, total: 1, breakdown: [{ kind: 'attendance_present', count: 1, each: 1, points: 1 }] }
  act(() => sockets.last.receive({ type: 'engagement.changed', topic: 'class:k1', seq: 1 }))
  await waitFor(() => expect(screen.getByTestId('student-points-total-value')).toHaveTextContent('1 point'))
  expect(screen.getByTestId('student-points-total-value')).not.toHaveTextContent('1 points')
  // A session's close (attendance.session) reads it again.
  on.data.engagement = { enabled: true, total: 3, breakdown: [{ kind: 'attendance_present', count: 3, each: 1, points: 3 }] }
  act(() => sockets.last.receive({ type: 'attendance.session', topic: 'class:k1', seq: 2, data: { session: 's1' } }))
  await waitFor(() => expect(screen.getByTestId('student-points-total-value')).toHaveTextContent('3 points'))
  // The membership's change reads it again too; the professor turns points off.
  on.data.engagement = { enabled: false }
  act(() => sockets.last.receive({ type: 'membership.changed', topic: 'user:s1', seq: 1, data: { class: 'k1', status: 'active' } }))
  await waitFor(() => expect(screen.queryByTestId('student-points')).toBeNull())
})

test('"Mes points": no points yet says so; a −1 line is negative; Arabic is right-to-left with the numbers kept left to right', async () => {
  studentBackend({ enabled: true, total: 0, breakdown: [{ kind: 'attendance_present', count: 0, each: 2, points: 0 }] })
  const first = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-points-empty')).toHaveTextContent('Pas encore de points')
  expect(screen.getByTestId('student-points-total-value')).toHaveTextContent('0 point')
  first.unmount()

  studentBackend({
    enabled: true,
    total: 4,
    breakdown: [
      { kind: 'attendance_present', count: 3, each: 2, points: 6 },
      { kind: 'participation_minus', count: 2, each: 1, points: -2 },
    ],
  })
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-points-lines-participation-minus-points')).toHaveTextContent('−2')
  fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  // The switch resets the queries (NAMES.md decision 6): the screen reloads before it reads.
  expect(await screen.findByTestId('student-points-title')).toHaveTextContent('نقاطي')
  expect(screen.getByTestId('student-points-total-value')).toHaveTextContent('4 نقاط')
  expect(screen.getByTestId('student-points-lines-attendance-present-points')).toHaveAttribute('dir', 'ltr')
  expect(screen.getByTestId('student-points-lines-attendance-present-label')).toHaveTextContent('الحضور')
  fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
})
