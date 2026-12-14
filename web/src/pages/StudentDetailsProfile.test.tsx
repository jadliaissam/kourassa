import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { SchoolClass } from '../workspace/classes-api'
import type { MemberDetails, MemberGrades } from '../workspace/member-details-api'
import type { StudentProfile } from '../workspace/student-profile-api'
import { rememberStudentsOrder } from '../workspace/students-order'

// The professor's student profile (UX4-T06): the member page and the profile read together.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
const D: MemberDetails = {
  member: {
    member_id: 'm1', name: 'Achraf Naciri', email: 'a@etu.test', status: 'active', joined_at: '2026-10-11T10:00:00Z',
    institutional_id: 'R13001026', institutional_id_confirmed: true, institutional_email: null, roster_matched: false,
    groups: [{ id: 'td2', kind: 'td', name: 'TD2' }],
  },
  attendance: {
    rate: 0.44,
    groups: [],
    records: [
      { session_id: 's2', opened_at: '2026-11-18T14:38:00Z', session_status: 'closed', group_name: '', group_kind: '', status: 'absent', source: 'manual', checked_in_at: null, correction_reason: null },
      { session_id: 's1', opened_at: '2026-11-11T13:38:00Z', session_status: 'closed', group_name: 'TD2', group_kind: 'td', status: 'late', source: 'qr', checked_in_at: null, correction_reason: null },
    ],
  },
  participation: { plus: 0, minus: 0, net: 0 },
  note: null,
}
const G: MemberGrades = { listed: true, rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final: null, final_rounded: null, passed: null, quizzes: [] }
const P: StudentProfile = {
  member: { id: 'm1', display_name: 'Achraf Naciri', email: 'a@etu.test', joined_at: '2026-10-11T10:00:00Z', groups: [{ id: 'td2', kind: 'td', name: 'TD2' }], matched: false, muted: false, account_active: true },
  alert: {
    risk_enabled: true,
    flags: [{ rule: 'absences', reasons: ['count'], numbers: { absent: 6, count: 2 }, records: [] }],
    snoozed: [],
    consecutive_absences: { count: 6, since: '2026-11-11T13:38:00Z' },
    rate_threshold: 70,
    rate: 44,
    average: 6.8,
    pass_mark: 10,
  },
  attendance: {
    rate: 44.4, attended: 8, counted: 18, sessions: 18, present: 6, late: 2, absent: 10, excused: 0,
    groups: [{ group_id: 'td2', kind: 'td', name: 'TD2', rate: 44.4 }, { group_id: 'tp2', kind: 'tp', name: 'TP2', rate: null }],
  },
  grades: {
    final: 6.8, final_rounded: 6.8, passed: false,
    categories: [{ id: 'ex', name: 'Examen', weight: 60, average: 4 }],
    columns: [{ id: 'c1', kind: 'manual', title: 'TP 3', category_id: 'ex', state: 'draft', published_at: null, cell: { status: 'graded', value: 8 } }],
  },
  progress: { materials: { done: 9, total: 14 }, assignments: { done: 2, total: 4 }, labs: { done: 2, total: 5 }, quizzes: { done: 0, total: 4 }, percent: 46 },
  activity: [
    { kind: 'attendance', title: '', at: '2026-11-18T14:38:00Z', detail: 'absent', ref_id: 'r1' },
    { kind: 'material', title: 'Tri fusion', at: '2026-11-13T10:00:00Z', detail: '', ref_id: 'r2' },
    { kind: 'message', title: '', at: '2026-11-03T10:00:00Z', detail: '', ref_id: 'r3' },
  ],
  last_activity_at: '2026-11-16T10:00:00Z',
  discussion: { semester: 'S1', messages: 3, reports: 0, last_message_at: '2026-11-03T10:00:00Z', muted: false },
  reminder: { last_sent_at: null, next_at: null, can_send: true },
  server_time: '2026-11-22T10:00:00Z',
}

function setup(profile: StudentProfile | 'missing', extra: Record<string, (init?: RequestInit) => Response> = {}, account: Account = PROF, cls: SchoolClass = CLASS) {
  return fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/classes/k/members/m1': () => json(200, D),
      'GET /app/classes/k/students/m1/profile': () => (profile === 'missing' ? json(404, { error: { code: 'not_found', message: 'x' } }) : json(200, profile)),
      'GET /app/classes/k/members/m1/grades': () => json(200, G),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
      ...extra,
    },
  })
}

beforeEach(() => sessionStorage.clear())

test('the alert, KPIs, attendance strip, grades, progress, activity and discussion read from the profile', async () => {
  setup(P)
  const { container } = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-alert')).toBeInTheDocument()
  expect(screen.getByTestId('student-details-alert-title')).toHaveTextContent('6 absences consécutives')
  const facts = screen.getByTestId('student-details-alert-facts')
  expect(facts).toHaveTextContent(/depuis le/)
  expect(facts).toHaveTextContent(/présence 44\s?%, sous le seuil de 70\s?%/)
  expect(facts).toHaveTextContent('moyenne provisoire 6,8 / 20')
  expect(screen.getByTestId('student-details-kpi-attendance-value')).toHaveTextContent(/44,4\s?%/)
  expect(screen.getByTestId('student-details-kpi-attendance-note')).toHaveTextContent('8 / 18 séances (dont 2 retards)')
  expect(screen.getByTestId('student-details-kpi-average-value')).toHaveTextContent('6,8')
  expect(screen.getByTestId('student-details-kpi-progress-value')).toHaveTextContent(/46\s?%/)
  expect(screen.getByTestId('student-details-kpi-participation-value')).toHaveTextContent('0')
  expect(screen.getByTestId('student-details-legend-absent')).toHaveTextContent('Absent 10')
  expect(screen.getByTestId('student-details-rate-0')).toHaveTextContent('TD TD2 · 44,4')
  expect(screen.getByTestId('student-details-rate-1')).toHaveTextContent('aucune séance')
  expect(screen.getByTestId('student-details-strip').children).toHaveLength(2)
  expect(await screen.findByTestId('student-details-grade-c1-published')).toHaveTextContent('Brouillon')
  expect(screen.getByTestId('student-details-course-materials-value')).toHaveTextContent('9 sur 14')
  expect(screen.getByTestId('student-details-event-0-text')).toHaveTextContent('Absent · séance')
  expect(screen.getByTestId('student-details-event-1-text')).toHaveTextContent('A terminé « Tri fusion »')
  expect(screen.getByTestId('student-details-discussion-counts')).toHaveTextContent('3 messages · 0 signalement')
  expect(screen.getByTestId('student-details-chips')).toHaveTextContent('TD TD2')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('no flag: no banner; a member who is not active reads from the member page alone', async () => {
  setup({ ...P, alert: { ...P.alert, flags: [] } })
  const first = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-kpis')).toBeInTheDocument()
  expect(screen.queryByTestId('student-details-alert')).not.toBeInTheDocument()
  first.unmount()
  setup('missing')
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-header-title')).toHaveTextContent('Achraf Naciri')
  expect(screen.queryByTestId('student-details-kpis')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-details-profile-error')).not.toBeInTheDocument()
})

test('the reminder: sent, then the once-a-day refusal says when', async () => {
  const sent: string[] = []
  let refuse = false
  setup(P, {
    'POST /app/classes/k/students/m1/reminder': () => {
      sent.push('x')
      return refuse ? apiError(429, 'reminder_too_soon', { 'Retry-After': '3600' }) : json(201, { sent_at: '2026-11-22T10:00:00Z', next_at: '2026-11-23T10:00:00Z' })
    },
  })
  renderApp('/workspace/org-a/classes/k/students/m1')
  await waitFor(() => expect(screen.getByTestId('student-details-remind')).toBeEnabled())
  fireEvent.click(screen.getByTestId('student-details-remind'))
  expect(await screen.findByText('Rappel envoyé à Achraf Naciri.')).toBeInTheDocument()
  refuse = true
  // One reminder button on the page: the banner no longer repeats it.
  expect(screen.queryByTestId('student-details-alert-remind')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('student-details-remind'))
  expect(await screen.findByText(/Un rappel a déjà été envoyé/)).toBeInTheDocument()
  expect(sent).toHaveLength(2)
})

test('a student who cannot be reminded has the button disabled with the next time', async () => {
  setup({ ...P, reminder: { last_sent_at: '2026-11-22T08:00:00Z', next_at: '2026-11-23T08:00:00Z', can_send: false } })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-remind')).toBeDisabled()
  expect(screen.getByTestId('student-details-remind-hint')).toHaveTextContent('Prochain rappel possible')
})

test('previous and next follow the list order kept by the web', async () => {
  rememberStudentsOrder('k', { params: {}, cursors: [''], page: 1, ids: ['m0', 'm1', 'm2'], from: 5, total: 36, next: '' })
  setup(P)
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-position')).toHaveTextContent('6 sur 36')
  expect(screen.getByTestId('student-details-prev')).toBeEnabled()
  expect(screen.getByTestId('student-details-next')).toBeEnabled()
})

test('no kept order: no arrows', async () => {
  setup(P)
  renderApp('/workspace/org-a/classes/k/students/m1')
  await screen.findByTestId('student-details-kpis')
  expect(screen.queryByTestId('student-details-nav')).not.toBeInTheDocument()
})

test('mute is confirmed, then sent for this student alone', async () => {
  const bodies: unknown[] = []
  setup(P, {
    'GET /app/classes/k/chat': () => json(200, { chat: { dm_enabled: true, read_only: '', upload: null } }),
    'POST /app/classes/k/students/bulk/mute': (init) => {
      bodies.push(JSON.parse(String(init?.body)))
      return json(200, { changed: 1, unchanged: 0 })
    },
  })
  renderApp('/workspace/org-a/classes/k/students/m1')
  await waitFor(() => expect(screen.getByTestId('student-details-mute')).toBeEnabled())
  fireEvent.click(screen.getByTestId('student-details-mute'))
  fireEvent.click(await screen.findByTestId('student-details-mute-confirm-submit'))
  await waitFor(() => expect(bodies).toEqual([{ member_ids: ['m1'], muted: true }]))
})

const CHAT = { chat: { dm_enabled: true, read_only: '', upload: null } }
const other = (id: string, name: string) => ({
  ['GET /app/classes/k/members/' + id]: () => json(200, { ...D, member: { ...D.member, member_id: id, name } }),
  ['GET /app/classes/k/students/' + id + '/profile']: () => json(200, { ...P, member: { ...P.member, id, display_name: name } }),
  ['GET /app/classes/k/members/' + id + '/grades']: () => json(200, G),
  ['GET /app/classes/k/members/' + id + '/progress']: () => json(200, { released: 0, done: 0, items: [] }),
})

test('next then previous: the open DM and an unsaved note draft stay with their own student', async () => {
  rememberStudentsOrder('k', { params: {}, cursors: [''], page: 1, ids: ['m1', 'm2'], from: 1, total: 2, next: '' })
  setup(P, {
    'GET /app/classes/k/chat': () => json(200, CHAT),
    'POST /app/classes/k/chat/dms': () => json(201, { channel: { id: 'ch1', kind: 'dm', enabled: true, can_send: true } }),
    ...other('m2', 'Salma Tazi'),
  })
  renderApp('/workspace/org-a/classes/k/students/m1')
  await waitFor(() => expect(screen.getByTestId('student-details-write')).toBeEnabled())
  fireEvent.click(screen.getByTestId('student-details-write'))
  expect(await screen.findByTestId('student-details-dm')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('student-details-note-body'), { target: { value: 'brouillon' } })
  fireEvent.click(screen.getByTestId('student-details-next'))
  await waitFor(() => expect(screen.getByTestId('student-details-header-title')).toHaveTextContent('Salma Tazi'))
  expect(screen.queryByTestId('student-details-dm')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-details-note-body')).toHaveValue('')
  fireEvent.click(screen.getByTestId('student-details-prev'))
  await waitFor(() => expect(screen.getByTestId('student-details-header-title')).toHaveTextContent('Achraf Naciri'))
  expect(screen.queryByTestId('student-details-dm')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-details-note-body')).toHaveValue('')
})

test.each([
  ['rate_limited', 429, /limite de rappels/],
  ['account_disabled', 409, /désactivé/],
  ['class_read_only', 409, /lecture seule/],
])('the reminder refused with %s says why', async (code, status, text) => {
  setup(P, { 'POST /app/classes/k/students/m1/reminder': () => apiError(status, code) })
  renderApp('/workspace/org-a/classes/k/students/m1')
  await waitFor(() => expect(screen.getByTestId('student-details-remind')).toBeEnabled())
  fireEvent.click(screen.getByTestId('student-details-remind'))
  expect(await screen.findByText(text)).toBeInTheDocument()
})

test('the 429 wait comes from Retry-After first', async () => {
  setup(P, { 'POST /app/classes/k/students/m1/reminder': () => apiError(429, 'reminder_too_soon', { 'Retry-After': '7200' }) })
  renderApp('/workspace/org-a/classes/k/students/m1')
  await waitFor(() => expect(screen.getByTestId('student-details-remind')).toBeEnabled())
  fireEvent.click(screen.getByTestId('student-details-remind'))
  expect(await screen.findByText(/prochain est possible dans 2 h|dans 2 heures/)).toBeInTheDocument()
})

test('read-only class: reminder, points and removal are off, with the real cause', async () => {
  setup(P, {}, PROF, { ...CLASS, archived_at: '2026-11-01T00:00:00Z' })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-remind-hint')).toHaveTextContent('lecture seule')
  for (const id of ['student-details-remind', 'student-details-point-plus', 'student-details-point-minus', 'student-details-quick-present', 'student-details-quick-absent', 'student-details-points-open', 'student-details-remove']) expect(screen.getByTestId(id)).toBeDisabled()
})

test('impersonation: the same writes are off and the hint names impersonation', async () => {
  setup(P, {}, { ...PROF, impersonator_id: 'admin-1' } as Account)
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-remind-hint')).toHaveTextContent('administrateur')
  for (const id of ['student-details-remind', 'student-details-point-plus', 'student-details-remove']) expect(screen.getByTestId(id)).toBeDisabled()
})

test('cannot send with no known cause and no next time: a generic hint', async () => {
  setup({ ...P, reminder: { last_sent_at: null, next_at: null, can_send: false } })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-remind-hint')).toHaveTextContent('Aucun rappel ne peut être envoyé')
})

test('a flag other than absences: the title counts the signals and the icons show; no run of absences claimed', async () => {
  setup({ ...P, alert: { ...P.alert, flags: [{ rule: 'silence', reasons: ['days'], numbers: { since_days: 20, days: 14 }, records: [] }], consecutive_absences: { count: 2, since: '2026-11-11T13:38:00Z' } } })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-alert-title')).toHaveTextContent('1 signal à suivre')
  expect(screen.getByTestId('student-details-alert-facts')).not.toHaveTextContent('depuis le')
  expect(screen.getByTestId('student-details-alert-flags').children.length).toBeGreaterThan(0)
  // The alert's text has no block content inside its paragraph.
  expect(screen.getByTestId('student-details-alert-text').querySelector('div, button')).toBeNull()
})

test('no progress yet, an empty category and no late: neutral, not red; the open session is out of the strip', async () => {
  setup({ ...P, progress: { ...P.progress, percent: null, quizzes: { done: 0, total: 0 } }, attendance: { ...P.attendance, late: 0 } })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-kpi-progress-value')).toHaveTextContent('–')
  expect(screen.getByTestId('student-details-kpi-attendance-note')).toHaveTextContent(/^8 \/ 18 séances$/)
  expect(screen.getByTestId('student-details-course-quizzes-bar-fill')).not.toHaveClass('bg-danger')
})

test('the profile read fails: a message with a retry that reads it again', async () => {
  let calls = 0
  setup(P, { 'GET /app/classes/k/students/m1/profile': () => (++calls < 4 ? apiError(500, 'internal') : json(200, P)) })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-profile-error', {}, { timeout: 8000 })).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('student-details-profile-retry'))
  expect(await screen.findByTestId('student-details-kpis')).toBeInTheDocument()
  expect(screen.queryByTestId('student-details-profile-error')).not.toBeInTheDocument()
}, 15_000)

test('Arabic: the page renders in RTL with the signs kept left to right', async () => {
  setup(P, {}, { ...PROF, locale: 'ar', prefs_saved: true } as Account)
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-alert-title')).toHaveTextContent('عدد الغيابات المتتالية: 6')
  expect(screen.getByTestId('student-details-kpi-participation-split')).toHaveAttribute('dir', 'ltr')
  expect(screen.getByTestId('student-details-remind')).toHaveTextContent('إرسال تذكير')
  expect(within(screen.getByTestId('student-details-kpis')).getByTestId('student-details-kpi-attendance')).toBeInTheDocument()
})

test('the phone section nav: a chip per section, each scrolls to its anchor and takes the current state', async () => {
  setup(P)
  renderApp('/workspace/org-a/classes/k/students/m1')
  const nav = await screen.findByTestId('student-details-sections')
  const scroll = vi.fn()
  const original = Element.prototype.scrollIntoView
  Element.prototype.scrollIntoView = scroll
  onTestFinished(() => {
    Element.prototype.scrollIntoView = original
  })
  for (const s of ['summary', 'attendance', 'grades', 'progress', 'identity', 'note']) {
    expect(within(nav).getByTestId(`student-details-sections-${s}`)).toBeInTheDocument()
    expect(document.getElementById(`student-details-sec-${s}`)).not.toBeNull()
  }
  expect(screen.getByTestId('student-details-sections-summary')).toHaveAttribute('aria-current', 'location')
  fireEvent.click(screen.getByTestId('student-details-sections-grades'))
  expect(scroll).toHaveBeenCalledTimes(1)
  expect(scroll.mock.instances[0]).toBe(document.getElementById('student-details-sec-grades'))
  expect(screen.getByTestId('student-details-sections-grades')).toHaveAttribute('aria-current', 'location')
  expect(screen.getByTestId('student-details-sections-summary')).not.toHaveAttribute('aria-current')
  expect(screen.getByTestId('student-details-sections-grades')).not.toHaveAttribute('aria-pressed')
  // Each section stays on the page in the artboard's phone order (the order classes), whatever the column it sits in.
  expect(screen.getByTestId('student-details-slot-attendance')).toHaveClass('max-md:order-2')
  expect(screen.getByTestId('student-details-slot-note')).toHaveClass('max-md:order-11')
})

test('the quick toolbar: absent on the latest session in one tap, with the fixed reason', async () => {
  const bodies: { path: string; body: unknown }[] = []
  setup(P, {
    'PUT /app/classes/k/attendance/sessions/s2/records/m1': (init) => {
      bodies.push({ path: 's2', body: JSON.parse(String(init?.body)) })
      return json(200, { record: { member_id: 'm1', name: 'Achraf Naciri', status: 'present', checked_in_at: null, source: 'manual' } })
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k/students/m1')
  const present = await screen.findByTestId('student-details-quick-present')
  // The latest session (s2, closed) has the student absent: "Absent" is pressed.
  expect(screen.getByTestId('student-details-quick-absent')).toHaveAttribute('aria-pressed', 'true')
  expect(present).toHaveAttribute('aria-pressed', 'false')
  expect(screen.getByTestId('student-details-quick-session')).toHaveTextContent(/Séance du .* · Toute la classe/)
  fireEvent.click(screen.getByTestId('student-details-quick-absent'))
  await waitFor(() => expect(present).toBeEnabled())
  fireEvent.click(present)
  await waitFor(() => expect(bodies).toEqual([{ path: 's2', body: { status: 'present', reason: 'Saisie rapide depuis la fiche de l’étudiant' } }]))
  expect(await screen.findByText('Achraf Naciri : Présent.')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the quick toolbar: an open session the student is expected in comes first', async () => {
  const hits: string[] = []
  setup(P, {
    'GET /app/classes/k/attendance/sessions': () =>
      json(200, { sessions: [
        { id: 'other', group_id: 'tp9', group_name: 'TP9', group_kind: 'tp', status: 'open', planned_for: null, opened_at: '2026-11-22T09:00:00Z', ends_at: '2026-11-22T11:00:00Z', late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0 },
        { id: 'live', group_id: 'td2', group_name: 'TD2', group_kind: 'td', status: 'open', planned_for: null, opened_at: '2026-11-22T09:00:00Z', ends_at: '2026-11-22T11:00:00Z', late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0 },
      ] }),
    'PUT /app/classes/k/attendance/sessions/live/records/m1': (init) => {
      hits.push(JSON.parse(String(init?.body)).status)
      return json(200, { record: { member_id: 'm1', name: 'Achraf Naciri', status: 'absent', checked_in_at: null, source: 'manual' } })
    },
  })
  renderApp('/workspace/org-a/classes/k/students/m1')
  await waitFor(() => expect(screen.getByTestId('student-details-quick-session')).toHaveTextContent('Séance en cours · TD2'))
  // No record yet in the live session: neither side is pressed.
  expect(screen.getByTestId('student-details-quick-present')).toHaveAttribute('aria-pressed', 'false')
  expect(screen.getByTestId('student-details-quick-absent')).toHaveAttribute('aria-pressed', 'false')
  fireEvent.click(screen.getByTestId('student-details-quick-absent'))
  await waitFor(() => expect(hits).toEqual(['absent']))
})

test('the quick toolbar: +1 and −1 go with no note; no session to mark leaves the toggle off', async () => {
  const bodies: unknown[] = []
  setup(P, {
    'GET /app/classes/k/members/m1': () => json(200, { ...D, attendance: { ...D.attendance, records: [] } }),
    'POST /app/classes/k/students/bulk/points': (init) => {
      bodies.push(JSON.parse(String(init?.body)))
      return json(200, { awarded: 1, already: 0 })
    },
  })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-quick-session')).toHaveTextContent('Aucune séance à pointer')
  expect(screen.getByTestId('student-details-quick-present')).toBeDisabled()
  expect(screen.getByTestId('student-details-quick-absent')).toBeDisabled()
  await waitFor(() => expect(screen.getByTestId('student-details-point-plus')).toBeEnabled())
  fireEvent.click(screen.getByTestId('student-details-point-plus'))
  expect(await screen.findByText('Point ajouté à Achraf Naciri.')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('student-details-point-minus')).toBeEnabled())
  fireEvent.click(screen.getByTestId('student-details-point-minus'))
  await waitFor(() => expect(bodies).toHaveLength(2))
  expect(bodies).toEqual([
    { member_ids: ['m1'], value: 1, client_id: expect.any(String) },
    { member_ids: ['m1'], value: -1, client_id: expect.any(String) },
  ])
  // The participation card no longer carries its own buttons.
  expect(screen.queryByTestId('student-details-kpi-points')).not.toBeInTheDocument()
})
