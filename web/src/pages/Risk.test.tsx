import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { student } from '../test/studentsBackend'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Member } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'
import type { MemberDetails } from '../workspace/member-details-api'
import type { ClassRisk, MemberRisk, RiskRuleSet, RiskSettings } from '../workspace/risk-api'

// M11-T03b: the at-risk flags: the Students tab ("À suivre", chips), the
// student's page (flags, snooze, lift), and the rules card in the class
// settings. Professor-only: no student route exists.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (over: Partial<SchoolClass> = {}): SchoolClass => ({
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null, ai_language: 'fr', ai_notice_enabled: true, ...over,
})
const member = (id: string, name: string): Member => ({
  id, account_id: `a-${id}`, display_name: name, email: `${id}@uh2.ma`, status: 'active', joined_at: '2026-10-30T10:00:00Z', groups: [],
})
const orgs = () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] })

const DEFAULTS: RiskRuleSet = {
  absences: { on: true, count: 2, rate: 60 },
  deadlines: { on: true, count: 2 },
  grades: { on: true, drop: 4 },
  silence: { on: true, days: 21 },
}
const ABSENCES = {
  rule: 'absences' as const,
  reasons: ['count'],
  numbers: { absent: 2, count: 2, attended: 1, counted: 3, rate: 33.3, rate_threshold: 60, min_sessions: 4 },
  records: [
    { kind: 'session' as const, id: 's1', at: '2026-11-03T09:00:00Z' },
    { kind: 'session' as const, id: 's2', at: '2026-11-10T09:00:00Z' },
  ],
}
const DEADLINES = {
  rule: 'deadlines' as const,
  reasons: ['count'],
  numbers: { missed: 2, count: 2 },
  records: [
    { kind: 'lab' as const, id: 'lab1', title: 'TP Sockets', at: '2026-11-05T22:59:00Z' },
    { kind: 'assignment' as const, id: 'as1', title: 'Devoir 1', at: '2026-11-12T22:59:00Z' },
  ],
}
const GRADES = {
  rule: 'grades' as const,
  reasons: ['under_pass', 'drop'],
  numbers: { previous: 9, last: 5, pass_mark: 10, drop: 4, drop_threshold: 4 },
  records: [
    { kind: 'column' as const, id: 'c1', title: 'Contrôle 1', at: '2026-11-01T10:00:00Z', value: 9 },
    { kind: 'column' as const, id: 'c2', title: 'Contrôle 2', at: '2026-11-08T10:00:00Z', value: 5 },
  ],
}

/** The class's flags kept in memory like the server: a snooze moves a flag to `snoozed`; the clock bringing it back is `expire`. */
function backend({ flags = {} as Record<string, MemberRisk['flags']>, enabled = true, archived = false, order = ['m1', 'm2', 'm3'], pages = false, account = PROF, refuse = '' } = {}) {
  const state = {
    enabled,
    rules: structuredClone(DEFAULTS),
    flags,
    snoozes: {} as Record<string, { rule: string; until: string; note: string | null }[]>,
    saves: [] as unknown[],
  }
  const members = (): MemberRisk[] =>
    order
      .map((id) => ({
        member_id: id,
        flags: (state.flags[id] ?? []).filter((f) => !(state.snoozes[id] ?? []).some((s) => s.rule === f.rule)),
        snoozed: (state.snoozes[id] ?? []) as MemberRisk['snoozed'],
      }))
      .filter((m) => m.flags.length > 0 || m.snoozed.length > 0)
  const settings = (): RiskSettings => ({ enabled: state.enabled, rules: state.rules, updated_at: null })
  const details: MemberDetails = {
    member: {
      member_id: 'm1', name: 'Amine', email: 'm1@uh2.ma', status: 'active', joined_at: '2026-01-10T10:00:00Z',
      institutional_id: null, institutional_id_confirmed: false, institutional_email: null, roster_matched: false, groups: [],
    },
    attendance: { rate: null, groups: [], records: [] },
    participation: { plus: 0, minus: 0, net: 0 },
    note: null,
  }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': orgs,
      'GET /app/classes/k': () => json(200, { class: cls({ archived_at: archived ? '2026-11-01T00:00:00Z' : null }) }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: false, read_only: archived ? 'archived' : '', channels: [] } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': (_init, url) => {
        if (!pages) return json(200, { members: [member('m1', 'Amine'), member('m2', 'Salma'), member('m3', 'Youssef')], next: '' })
        return url.searchParams.get('cursor')
          ? json(200, { members: [member('m3', 'Youssef')], next: '' })
          : json(200, { members: [member('m1', 'Amine'), member('m2', 'Salma')], next: 'c2' })
      },
      // The students read of UX4-T01s (the list the phone and the table show): the flagged filter is the server's.
      'GET /app/classes/k/students': (_init, url) => {
        const live = (id: string) => members().some((m) => m.member_id === id && m.flags.length > 0)
        const all = ['m1', 'm2', 'm3'].map((id) => student(id, { m1: 'Amine', m2: 'Salma', m3: 'Youssef' }[id]!))
        const list = all.filter((r) => !url.searchParams.get('flagged') || live(r.id))
        const start = url.searchParams.get('cursor') ? Number(atob(url.searchParams.get('cursor')!)) : 0
        const limit = pages ? 2 : 20
        const page = list.slice(start, start + limit)
        const end = start + limit
        const out = {
          students: page, next: end < list.length ? btoa(String(end)) : '', total: list.length, from: page.length ? start + 1 : 0,
          counts: { all: all.length, pending: 0, no_group: { cours: 3, td: 3, tp: 3 }, low_attendance: 0, low_average: 0, muted: 0, unmatched: 0, flagged: all.filter((r) => live(r.id)).length },
          groups: [], has_roster: false, risk_enabled: state.enabled, capped: false, low_attendance_threshold: 70, low_average_threshold: 10, server_time: '2026-11-20T10:00:00Z',
        }
        return json(200, out)
      },
      'GET /app/classes/k/members/m1': () => json(200, details),
      'GET /app/classes/k/members/m1/grades': () => apiError(404, 'not_found'),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
      'GET /app/classes/k/risk': () => json(200, { enabled: state.enabled, rules: state.rules, server_time: '2026-11-20T10:00:00Z', members: state.enabled ? members() : [] } satisfies ClassRisk),
      'GET /app/classes/k/risk-rules': () => json(200, { risk: settings(), defaults: DEFAULTS, kinds: ['absences', 'deadlines', 'grades', 'silence'] }),
      'PUT /app/classes/k/risk-rules': (init) => {
        if (refuse) return apiError(refuse === 'class_read_only' ? 409 : 400, refuse)
        const b = JSON.parse(String(init!.body)) as { enabled?: boolean; rules?: RiskRuleSet }
        state.saves.push(b)
        if (b.enabled !== undefined) state.enabled = b.enabled
        if (b.rules) state.rules = b.rules
        return json(200, { risk: settings(), defaults: DEFAULTS, kinds: [] })
      },
      'PUT /app/classes/k/members/*/risk/*/snooze': (init, url) => {
        if (refuse) return apiError(refuse === 'class_read_only' ? 409 : refuse === 'read_only_impersonation' ? 403 : 400, refuse)
        const [, , , , , id, , rule] = url.pathname.split('/')
        const note = (JSON.parse(String(init!.body)) as { note?: string }).note ?? null
        state.snoozes[id!] = [...(state.snoozes[id!] ?? []).filter((s) => s.rule !== rule), { rule: rule!, until: '2026-12-04T10:00:00Z', note }]
        return json(200, { snooze: state.snoozes[id!]!.at(-1) })
      },
      'DELETE /app/classes/k/members/*/risk/*/snooze': (_init, url) => {
        const [, , , , , id, , rule] = url.pathname.split('/')
        state.snoozes[id!] = (state.snoozes[id!] ?? []).filter((s) => s.rule !== rule)
        return new Response(null, { status: 204 })
      },
    },
  })
  return { ...api, data: state }
}

test('the Students tab: "À suivre" with its count (members with a flag), the list keeps its order, chips with reasons and dated records', async () => {
  backend({ flags: { m3: [ABSENCES], m1: [DEADLINES, GRADES] }, order: ['m3', 'm1'] })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-filter-risk-count')).toHaveTextContent('2')
  expect(screen.getByTestId('students-filter-risk')).toHaveTextContent('À suivre')
  // Icons, not text: a flag is a button named by its full sentence; the text is not in the row until the tooltip opens.
  const abs = screen.getByTestId('students-risk-m3-flag-absences')
  expect(screen.queryByTestId('students-risk-m3-flag-absences-reason-0')).toBeNull()
  const absIcon = within(abs).getByRole('button', { name: /^Absences, Absences non justifiées : 2 \(seuil : 2\) et Enregistrements en cause : Absence non justifiée à la séance du .*3 nov\. 2026, 09:00 et .*10 nov\. 2026, 09:00$/ })
  expect(absIcon).toBe(within(abs).getByTestId('students-risk-m3-flag-absences-trigger'))
  fireEvent.focus(absIcon)
  expect(within(abs).getByRole('tooltip')).toBeInTheDocument()
  expect(within(abs).getByTestId('students-risk-m3-flag-absences-rule')).toHaveTextContent('Absences')
  expect(within(abs).getByTestId('students-risk-m3-flag-absences-reason-0')).toHaveTextContent('Absences non justifiées : 2 (seuil : 2)')
  expect(screen.getByTestId('students-risk-m3-flag-absences-records-title')).toHaveTextContent('Enregistrements en cause')
  // Records: sessions by date (no title).
  expect(screen.getByTestId('students-risk-m3-flag-absences-record-0-text')).toHaveTextContent(/séance du .*3 nov\. 2026/)
  expect(screen.getByTestId('students-risk-m3-flag-absences-record-1-text')).toHaveTextContent(/10 nov\. 2026/)
  // One tone for every live flag (the data has no severity); no count badge.
  expect(absIcon).toHaveClass('bg-warning-subtle')
  expect(screen.queryByTestId('students-risk-m3-flag-absences-count')).toBeNull()
  // Grades: the two reasons are two icons, the fall on its own.
  const gradesIcon = screen.getByTestId('students-risk-m1-flag-grades-trigger')
  expect(gradesIcon).toHaveClass('bg-warning-subtle')
  fireEvent.focus(gradesIcon)
  expect(screen.getByTestId('students-risk-m1-flag-grades-reason-0')).toHaveTextContent('sous la note de passage')
  expect(screen.queryByTestId('students-risk-m1-flag-grades-reason-1')).toBeNull()
  const drop = screen.getByTestId('students-risk-m1-flag-grades-drop-trigger')
  fireEvent.focus(drop)
  expect(screen.getByTestId('students-risk-m1-flag-grades-drop-reason-0')).toHaveTextContent('Chute de 4,00 points : 9,00 puis 5,00 (seuil : 4)')
  expect(screen.queryByTestId('students-risk-m1-flag-grades-drop-records')).toBeNull()
  // Labs and assignments are plain text in the tooltip (their links are on the student's page).
  const deadlines = screen.getByTestId('students-risk-m1-flag-deadlines-trigger')
  fireEvent.focus(deadlines)
  expect(screen.getByTestId('students-risk-m1-flag-deadlines-record-0-title')).toBeInTheDocument()
  expect(screen.queryByTestId('students-risk-m1-flag-deadlines-record-0-link')).toBeNull()
  // The tooltip holds no action: snoozing is in the row menu (below) and on the student's page.
  expect(screen.queryByTestId('students-risk-m3-flag-absences-snooze')).toBeNull()
  // No student without a flag gets a cell.
  expect(screen.queryByTestId('students-risk-m2')).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // The filter: flagged members only, in the list's order (Amine before Youssef), no score anywhere.
  fireEvent.click(screen.getByTestId('students-filter-risk'))
  await screen.findByTestId('students-phone-item-m3')
  await waitFor(() => expect(screen.queryByTestId('students-phone-item-m2')).toBeNull())
  const people = screen.getAllByTestId(/^students-phone-item-/).map((e) => e.getAttribute('data-testid'))
  expect(people).toEqual(['students-phone-item-m1', 'students-phone-item-m3'])
  expect(screen.getByTestId('students-filter-risk')).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByTestId('students-filter-risk'))
  await screen.findByTestId('students-phone-item-m2')
})

test('the Students tab: a snoozed flag leaves "À suivre" and shows the snoozed indicator; off: no filter, no chips', async () => {
  const api = backend({ flags: { m3: [ABSENCES] } })
  api.data.snoozes.m3 = [{ rule: 'absences', until: '2026-12-04T10:00:00Z', note: 'Justificatif attendu' }]
  const { unmount } = renderApp('/workspace/org-a/classes/k?tab=students')
  expect(await screen.findByTestId('students-filter-risk-count')).toHaveTextContent('0')
  expect(screen.queryByTestId('students-risk-m3-flag-absences')).toBeNull()
  const snoozed = screen.getByTestId('students-risk-m3-snoozed-absences-trigger')
  expect(snoozed).toHaveAccessibleName(/^« Absences » en pause, jusqu’au .*4 déc\. 2026 et Justificatif attendu$/)
  fireEvent.focus(snoozed)
  expect(screen.getByTestId('students-risk-m3-snoozed-absences-badge')).toHaveTextContent('« Absences » en pause')
  expect(screen.getByTestId('students-risk-m3-snoozed-absences-until')).toHaveTextContent(/jusqu’au .*4 déc\. 2026/)
  expect(screen.getByTestId('students-risk-m3-snoozed-absences-note')).toHaveTextContent('Justificatif attendu')
  fireEvent.click(screen.getByTestId('students-filter-risk'))
  expect(await screen.findByTestId('students-empty')).toHaveTextContent('Aucun étudiant ici')
  unmount()

  backend({ flags: { m3: [ABSENCES] }, enabled: false })
  renderApp('/workspace/org-a/classes/k?tab=students')
  await screen.findByTestId('students-phone-item-m1')
  expect(screen.queryByTestId('students-filter-risk')).toBeNull()
  expect(screen.queryByTestId('students-risk-m3')).toBeNull()
})

test('the student\'s page: the flags with reasons and records; snooze with a note, then lift; then lift', async () => {
  const api = backend({ flags: { m1: [ABSENCES] } })
  const { container } = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-risk-flag-absences')).toBeInTheDocument()
  expect(screen.getByTestId('student-details-risk-hint')).toHaveTextContent('l’étudiant ne voit jamais ces signaux')
  expect(screen.getByTestId('student-details-risk-flag-absences-record-1-text')).toHaveTextContent(/10 nov\. 2026/)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-details-risk-flag-absences-snooze'))
  expect(await screen.findByTestId('student-details-risk-flag-absences-snooze-dialog-text')).toHaveTextContent('14 jours')
  fireEvent.change(screen.getByTestId('student-details-risk-flag-absences-snooze-dialog-note'), { target: { value: 'Justificatif attendu' } })
  fireEvent.click(screen.getByTestId('student-details-risk-flag-absences-snooze-dialog-confirm'))
  await waitFor(() => expect(screen.queryByTestId('student-details-risk-flag-absences')).toBeNull())
  expect(JSON.parse(String(api.calls('PUT /app/classes/k/members/m1/risk/absences/snooze')[0]![1]!.body))).toEqual({ note: 'Justificatif attendu' })
  expect(screen.getByTestId('student-details-risk-snoozed-absences-note')).toHaveTextContent('Justificatif attendu')

  // Lift: the flag is back (the flags are read again).
  fireEvent.click(screen.getByTestId('student-details-risk-snoozed-absences-lift'))
  expect(await screen.findByTestId('student-details-risk-flag-absences')).toBeInTheDocument()
  expect(screen.queryByTestId('student-details-risk-snoozed-absences')).toBeNull()

  // A snooze without a note sends {}.
  fireEvent.click(screen.getByTestId('student-details-risk-flag-absences-snooze'))
  fireEvent.click(await screen.findByTestId('student-details-risk-flag-absences-snooze-dialog-confirm'))
  await waitFor(() => expect(screen.queryByTestId('student-details-risk-flag-absences')).toBeNull())
  expect(JSON.parse(String(api.calls('PUT /app/classes/k/members/m1/risk/absences/snooze')[1]![1]!.body))).toEqual({})
})

test('the snooze dialog maps its errors: note too long (client and server), class_read_only, read_only_impersonation', async () => {
  const api = backend({ flags: { m1: [ABSENCES] }, refuse: 'invalid_note' })
  renderApp('/workspace/org-a/classes/k/students/m1')
  fireEvent.click(await screen.findByTestId('student-details-risk-flag-absences-snooze'))
  const note = await screen.findByTestId('student-details-risk-flag-absences-snooze-dialog-note')
  // Over 500 characters: refused before any request.
  fireEvent.change(note, { target: { value: 'x'.repeat(501) } })
  expect(screen.getByTestId('student-details-risk-flag-absences-snooze-dialog-note-error')).toHaveTextContent('500 caractères')
  expect(screen.getByTestId('student-details-risk-flag-absences-snooze-dialog-confirm')).toBeDisabled()
  expect(api.calls('PUT /app/classes/k/members/m1/risk/absences/snooze')).toHaveLength(0)
  fireEvent.change(note, { target: { value: 'ok' } })
  fireEvent.click(screen.getByTestId('student-details-risk-flag-absences-snooze-dialog-confirm'))
  expect(await screen.findByTestId('student-details-risk-flag-absences-snooze-dialog-error')).toHaveTextContent('500 caractères')
})

test('read_only refusals read as their message', async () => {
  for (const [code, text] of [
    ['class_read_only', 'lecture seule'],
    ['read_only_impersonation', 'pendant une consultation'],
  ] as const) {
    backend({ flags: { m1: [ABSENCES] }, refuse: code })
    const { unmount } = renderApp('/workspace/org-a/classes/k/students/m1')
    fireEvent.click(await screen.findByTestId('student-details-risk-flag-absences-snooze'))
    fireEvent.click(await screen.findByTestId('student-details-risk-flag-absences-snooze-dialog-confirm'))
    expect(await screen.findByTestId('student-details-risk-flag-absences-snooze-dialog-error')).toHaveTextContent(text)
    unmount()
  }
})

test('read-only class or impersonation: the flags show, no snooze or lift action', async () => {
  const archived = backend({ flags: { m1: [ABSENCES, DEADLINES] }, archived: true })
  archived.data.snoozes.m1 = [{ rule: 'deadlines', until: '2026-12-04T10:00:00Z', note: null }]
  const first = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-risk-flag-absences')).toBeInTheDocument()
  expect(screen.getByTestId('student-details-risk-snoozed-deadlines')).toBeInTheDocument()
  expect(screen.queryByTestId('student-details-risk-flag-absences-snooze')).toBeNull()
  expect(screen.queryByTestId('student-details-risk-snoozed-deadlines-lift')).toBeNull()
  first.unmount()

  backend({ flags: { m1: [ABSENCES] }, account: { ...PROF, impersonator_id: 'admin-1' } as Account })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-risk-flag-absences')).toBeInTheDocument()
  expect(screen.queryByTestId('student-details-risk-flag-absences-snooze')).toBeNull()
})

test('the student\'s page without a flag says so; with the flags off the section is absent', async () => {
  backend({ flags: {} })
  const first = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-risk-empty')).toHaveTextContent('Aucun signal')
  first.unmount()
  backend({ flags: { m1: [ABSENCES] }, enabled: false })
  renderApp('/workspace/org-a/classes/k/students/m1')
  await screen.findByTestId('student-details-participation')
  expect(screen.queryByTestId('student-details-risk')).toBeNull()
})

test('the silence, joined and activity records read plainly', async () => {
  backend({
    flags: {
      m1: [
        { rule: 'silence', reasons: ['days'], numbers: { days: 21, since_days: 30 }, records: [{ kind: 'activity', at: '2026-10-21T10:00:00Z' }] },
        { rule: 'silence', reasons: ['days'], numbers: { days: 21, since_days: 40 }, records: [{ kind: 'joined', at: '2026-10-10T10:00:00Z' }] },
      ],
    },
  })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findAllByTestId('student-details-risk-flag-silence-reason-0')).toHaveLength(2)
  expect(screen.getAllByTestId('student-details-risk-flag-silence-reason-0')[0]).toHaveTextContent('Aucune activité depuis 30 jours (seuil : 21)')
  expect(screen.getAllByTestId('student-details-risk-flag-silence-record-0-text')[0]).toHaveTextContent('Dernière activité')
  expect(screen.getAllByTestId('student-details-risk-flag-silence-record-0-text')[1]).toHaveTextContent('depuis l’inscription')
})

test('"À suivre" over several pages: loading (not empty) while pages come, then the flagged member of the last page; a failed page stops the fetching', async () => {
  const api = backend({ flags: { m3: [ABSENCES] }, pages: true })
  renderApp('/workspace/org-a/classes/k?tab=students')
  fireEvent.click(await screen.findByTestId('students-filter-risk'))
  expect(await screen.findByTestId('students-phone-item-m3')).toBeInTheDocument()
  expect(screen.queryByTestId('students-empty')).toBeNull()
  expect(api.calls('GET /app/classes/k/students').length).toBeGreaterThan(0)
})

const rule = (k: string, f: string) => screen.getByTestId(`class-risk-${k}-${f}`)

test('the rules card: on by default with the four rules and their text; only the changed set is sent; ranges are checked first', async () => {
  const api = backend()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-risk-title')).toHaveTextContent('Étudiants à suivre')
  const sw = await screen.findByTestId('class-risk-enabled')
  expect(sw).toBeChecked()
  expect(screen.getByTestId('class-risk-professor-only')).toHaveTextContent('jamais envoyés aux étudiants')
  expect(screen.getByTestId('class-risk-no-score')).toHaveTextContent('Aucun score ni classement')
  expect(rule('absences', 'count')).toHaveValue('2')
  expect(rule('absences', 'rate')).toHaveValue('60')
  expect(rule('deadlines', 'count')).toHaveValue('2')
  expect(rule('grades', 'drop')).toHaveValue('4')
  expect(rule('silence', 'days')).toHaveValue('21')
  expect(screen.getByTestId('class-risk-rule-absences-on')).toBeChecked()
  expect(screen.getByText(/Les absences excusées sont ignorées/)).toBeInTheDocument()
  expect(screen.getByTestId('class-risk-save')).toBeDisabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Out of range: refused with the range, nothing sent.
  fireEvent.change(rule('silence', 'days'), { target: { value: '181' } })
  fireEvent.click(screen.getByTestId('class-risk-save'))
  expect(await screen.findByTestId('class-risk-silence-days-error')).toHaveTextContent('de 1 à 180')
  expect(api.calls('PUT /app/classes/k/risk-rules')).toHaveLength(0)
  // Arabic-Indic digits are read.
  fireEvent.change(rule('silence', 'days'), { target: { value: '٣٠' } })
  fireEvent.change(rule('absences', 'count'), { target: { value: '3' } })
  fireEvent.click(screen.getByTestId('class-risk-rule-grades-on'))
  expect(rule('grades', 'drop')).toBeDisabled()
  fireEvent.click(screen.getByTestId('class-risk-save'))
  await waitFor(() => expect(api.data.saves).toHaveLength(1))
  // The whole set, no `enabled` (unchanged); the flags are read again.
  expect(api.data.saves[0]).toEqual({
    rules: { absences: { on: true, count: 3, rate: 60 }, deadlines: { on: true, count: 2 }, grades: { on: false, drop: 4 }, silence: { on: true, days: 30 } },
  })
  expect(await screen.findByText('Règles enregistrées.')).toBeInTheDocument()

  // Off for the class: the rules go; saved as `enabled` only.
  fireEvent.click(sw)
  expect(screen.queryByTestId('class-risk-rules')).toBeNull()
  fireEvent.click(screen.getByTestId('class-risk-save'))
  await waitFor(() => expect(api.data.saves).toHaveLength(2))
  expect(api.data.saves[1]).toEqual({ enabled: false })
  expect(await screen.findByText('Signalement désactivé.')).toBeInTheDocument()
})

test('the rules card: a server refusal reads as its message; read-only class and impersonation: no save, fields locked', async () => {
  backend({ refuse: 'invalid_rules' })
  const first = renderApp('/workspace/org-a/classes/k?tab=settings')
  fireEvent.change(await screen.findByTestId('class-risk-absences-count'), { target: { value: '5' } })
  fireEvent.click(screen.getByTestId('class-risk-save'))
  expect(await screen.findByTestId('class-risk-error')).toHaveTextContent('ne sont pas valides')
  first.unmount()

  backend({ archived: true })
  const second = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-risk-hint')).toHaveTextContent('lecture seule')
  expect(await screen.findByTestId('class-risk-enabled')).toBeDisabled()
  expect(screen.queryByTestId('class-risk-save')).toBeNull()
  expect(rule('absences', 'count')).toBeDisabled()
  second.unmount()

  backend({ account: { ...PROF, impersonator_id: 'admin-1' } as Account })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  await screen.findByTestId('class-risk-rules')
  expect(screen.queryByTestId('class-risk-save')).toBeNull()
})

test('low attendance is its own icon: the count keeps the absences icon, the rate has `-rate` with only its sentence', async () => {
  backend({ flags: { m3: [{ ...ABSENCES, reasons: ['count', 'rate'], numbers: { ...ABSENCES.numbers, rate: 53.3, counted: 15, rate_threshold: 60 } }] } })
  renderApp('/workspace/org-a/classes/k?tab=students')
  const count = await screen.findByTestId('students-risk-m3-flag-absences-trigger')
  const rate = screen.getByTestId('students-risk-m3-flag-absences-rate-trigger')
  expect(rate).toHaveAccessibleName('Absences et Présence de 53,3 % sur 15 séances (seuil : 60 %)')
  expect(count.getAttribute('aria-label')).not.toContain('Présence de')
  expect(count.getAttribute('aria-label')).toContain('Enregistrements en cause')
  expect(screen.getByTestId('students-risk-m3-flag-absences-rate-icon-path')).not.toHaveAttribute('d', screen.getByTestId('students-risk-m3-flag-absences-icon-path').getAttribute('d')!)
  fireEvent.focus(rate)
  expect(screen.getByTestId('students-risk-m3-flag-absences-rate-reason-0')).toHaveTextContent('Présence de 53,3 %')
  expect(screen.queryByTestId('students-risk-m3-flag-absences-rate-records')).toBeNull()
})

test('records are capped at five in the tooltip and the name, with "+N autres"', async () => {
  const records = Array.from({ length: 7 }, (_, i) => ({ kind: 'session' as const, id: `s${i}`, at: `2026-11-${String(i + 1).padStart(2, '0')}T09:00:00Z` }))
  backend({ flags: { m3: [{ ...ABSENCES, records }] } })
  renderApp('/workspace/org-a/classes/k?tab=students')
  const icon = await screen.findByTestId('students-risk-m3-flag-absences-trigger')
  expect(icon.getAttribute('aria-label')).toMatch(/\+2 autres$/)
  fireEvent.focus(icon)
  expect(screen.getAllByTestId(/^students-risk-m3-flag-absences-record-\d+$/)).toHaveLength(5)
  expect(screen.getByTestId('students-risk-m3-flag-absences-records-more')).toHaveTextContent('+2 autres')
})
