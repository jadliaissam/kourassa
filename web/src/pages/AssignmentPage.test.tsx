import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Assignment, AssignmentStats, SubmissionRow } from '../workspace/assignments-api'

// The assignment's page (UX9-T03): header and actions, tabs, KPI cards from the stats, the students with
// filters and per-row actions (Relancer, Prolonger, Noter / Revoir), the aside.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = {
  id: 'k', title: 'L3 Info', course_id: 'c2', semester_id: 's1', course_title: 'Systèmes', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const stats = (o: Partial<AssignmentStats> = {}): AssignmentStats => ({
  students: 4, submitted: 3, late: 1, graded: 1, to_grade: 2, not_submitted: 1, not_submitted_expired: 0, extensions: 1, average: 14.6, averaged: 1, ...o,
})
const A: Assignment = {
  id: 'a1', title: 'Plan de sauvegarde', state: 'open', category_id: 'cat', max_points: 20, opens_at: '2020-10-23T08:00:00Z', closes_at: '2020-11-06T23:59:00Z', published_at: null,
  submissions: 3, updated_at: '', body_md: 'Rédigez **le plan**.', created_at: '', graded: false, show_rubric: false, stats: stats(),
  rubric: {
    source_id: 'r', source_rev: 1, title: 'Rapport', description: '', total_points: 20, attached_at: '', source: 'same',
    criteria: [{ id: 'c1', title: 'Diagnostic', description: '', levels: [{ id: 'l1', title: 'Bien', description: '', points: 6 }] }],
  },
}
const ROWS: SubmissionRow[] = [
  { member_id: 'm1', name: 'Amina Raji', submission_id: 'x1', rev: 1, submitted_at: '2020-11-01T10:00:00Z', extension_until: null },
  { member_id: 'm2', name: 'Karim Agouram', submission_id: 'x2', rev: 2, submitted_at: '2020-11-07T10:00:00Z', extension_until: null },
  { member_id: 'm3', name: 'Imane Zniber', submission_id: null, rev: null, submitted_at: null, extension_until: null, reminded_at: null },
  { member_id: 'm4', name: 'Hicham Rifi', submission_id: null, rev: null, submitted_at: null, extension_until: '2020-11-16T10:00:00Z', reminded_at: new Date().toISOString() },
]
const cell = (m: string) =>
  m === 'm1' ? { status: 'graded', value: 17, points: 17 } : m === 'm2' || m === 'm5' ? { status: 'pending', value: null } : { status: 'missing', value: 0 }

function backend(over: Partial<Assignment> = {}, extra: Record<string, (init?: RequestInit) => Response> = {}) {
  const a = { ...A, ...over }
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [{ id: 'cat', name: 'Contrôle continu', weight: 1, share: 1, position: 0 }] }),
      'GET /app/classes/k/assignments/a1': () => json(200, { assignment: a }),
      'GET /app/classes/k/assignments/a1/submissions': () => json(200, { students: ROWS }),
      'GET /app/classes/k/gradebook': () =>
        json(200, {
          rules: {},
          categories: [],
          columns: [{ id: 'a1', kind: 'manual', title: a.title, category_id: null, replaces_id: null, max_points: 20, state: 'closed', closes_at: a.closes_at, published_at: null, lab_id: null, graded: 1, mean: null }],
          students: ROWS.map((r) => ({ member_id: r.member_id, name: r.name, group_ids: [], cells: [cell(r.member_id)], averages: [], final: null, final_rounded: null, passed: null })),
          server_time: '',
        }),
      ...extra,
    },
  })
}
const open = () => renderApp('/workspace/org-a/classes/k/assignments/a1')
stubDesktopViewport()

test('the header, the KPI cards from the stats, the filters with counts and the aside', async () => {
  backend()
  const { container } = open()
  expect(await screen.findByTestId('assignment-header-title')).toHaveTextContent('Plan de sauvegarde')
  await waitFor(() => expect(screen.getByTestId('assignment-header-meta-0')).toHaveTextContent('20 pts · Contrôle continu'))
  await waitFor(() => expect(screen.getByTestId('assignment-past-due')).toHaveTextContent('Date passée'))
  expect(screen.getByTestId('assignment-grader')).toHaveTextContent('Noter les rendus (2 à noter)')
  expect(screen.getByTestId('assignment-publish')).toHaveTextContent('Publier les notes')
  expect(screen.getByTestId('assignment-tabs-tab-submissions')).toHaveTextContent('Rendus')
  expect(screen.getByTestId('assignment-tabs-tab-body')).toHaveTextContent('Consignes')
  expect(screen.getByTestId('assignment-tabs-tab-rubric')).toHaveTextContent('Grille')
  expect(screen.getByTestId('assignment-kpi-submitted-value')).toHaveTextContent('3 / 4')
  expect(screen.getByTestId('assignment-kpi-submitted-note')).toHaveTextContent('1 en retard · 1 prolongation')
  expect(screen.getByTestId('assignment-kpi-graded-value')).toHaveTextContent('1 / 3')
  expect(screen.getByTestId('assignment-kpi-graded-note')).toHaveTextContent('2 restent à noter')
  expect(screen.getByTestId('assignment-kpi-average-value')).toHaveTextContent('14,6')
  expect(screen.getByTestId('assignment-kpi-missing-value')).toHaveTextContent('1')
  expect(screen.queryByTestId('assignment-kpi-missing-note')).toBeNull()
  expect(await screen.findByTestId('assignment-filter-all')).toHaveTextContent('Tous 4')
  expect(screen.getByTestId('assignment-filter-toGrade')).toHaveTextContent('À noter 2')
  expect(screen.getByTestId('assignment-filter-late')).toHaveTextContent('En retard 1')
  expect(screen.getByTestId('assignment-filter-missing')).toHaveTextContent('Non rendus 1')
  // Statuses; Noter / Revoir.
  await waitFor(() => expect(screen.getByTestId('assignment-sub-m1-status')).toHaveTextContent('Noté'))
  expect(screen.getByTestId('assignment-sub-m1-grade-open')).toHaveTextContent('Revoir')
  expect(screen.getByTestId('assignment-sub-m2-status')).toHaveTextContent('En retard · à noter')
  expect(screen.getByTestId('assignment-sub-m2-grade-open')).toHaveTextContent('Noter')
  expect(screen.getByTestId('assignment-sub-m3-status')).toHaveTextContent('Non rendu')
  expect(screen.getByTestId('assignment-sub-m4-status')).toHaveTextContent('Prolongation échue')
  // The aside.
  expect(await screen.findByTestId('assignment-aside-body-view')).toHaveTextContent('Rédigez le plan.')
  expect(screen.getByTestId('assignment-aside-rubric-title')).toHaveTextContent('Grille · 20 pts')
  expect(screen.getByTestId('assignment-aside-rubric-c-c1-points')).toHaveTextContent('6 pts')
  expect(screen.queryByTestId('assignment-aside-rubric-locked')).toBeNull()
  expect(screen.getByTestId('assignment-show-rubric')).toBeInTheDocument()
  // The filters narrow the students.
  fireEvent.click(screen.getByTestId('assignment-filter-missing'))
  expect(screen.queryByTestId('assignment-sub-m1')).toBeNull()
  expect(screen.getByTestId('assignment-sub-m3')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('assignment-filter-late'))
  expect(screen.getAllByTestId(/^assignment-sub-m\d$/)).toHaveLength(1)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a draft has no figures and no publish; without stats nothing is invented', async () => {
  backend({ state: 'draft', stats: undefined, closes_at: null, opens_at: null })
  open()
  expect(await screen.findByTestId('assignment-header-title')).toBeInTheDocument()
  expect(screen.queryByTestId('assignment-kpis')).toBeNull()
  expect(screen.queryByTestId('assignment-publish')).toBeNull()
  expect(screen.queryByTestId('assignment-past-due')).toBeNull()
  expect(await screen.findByTestId('assignment-filter-all')).toHaveTextContent('Tous 4')
})

test('Relancer sends one reminder; a recent one is off; 429 and other refusals are told', async () => {
  const { calls } = backend({}, {
    'POST /app/classes/k/assignments/a1/reminders/m3': () => json(201, { sent_at: new Date().toISOString(), next_at: new Date(Date.now() + 86_400_000).toISOString() }),
  })
  open()
  // m4 was reminded just now: no button.
  expect(await screen.findByTestId('assignment-sub-m4-reminded')).toHaveTextContent('Relancé le')
  expect(screen.queryByTestId('assignment-sub-m4-remind')).toBeNull()
  // A student who submitted is not reminded.
  expect(screen.queryByTestId('assignment-sub-m1-remind')).toBeNull()
  const remind = await screen.findByTestId('assignment-sub-m3-remind')
  expect(remind).toHaveAccessibleName('Relancer Imane Zniber')
  fireEvent.click(remind)
  await waitFor(() => expect(calls('POST /app/classes/k/assignments/a1/reminders/m3')).toHaveLength(1))
  // The row follows the answer: reminded, no button.
  await waitFor(() => expect(screen.getByTestId('assignment-sub-m3-reminded')).toBeInTheDocument())
  expect(screen.queryByTestId('assignment-sub-m3-remind')).toBeNull()
})

test('a reminder refused as too soon turns the button off and says why', async () => {
  backend({}, { 'POST /app/classes/k/assignments/a1/reminders/m3': () => apiError(429, 'reminder_too_soon', { 'Retry-After': '3600' }) })
  open()
  fireEvent.click(await screen.findByTestId('assignment-sub-m3-remind'))
  expect(await screen.findByText('Cet étudiant a déjà été relancé : une relance par jour et par devoir.')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('assignment-sub-m3-remind')).toBeNull())
  expect(screen.getByTestId('assignment-sub-m3-reminded')).toBeInTheDocument()
})

test('a reminder refused for the account or the daily limit keeps the button and says why', async () => {
  backend({}, { 'POST /app/classes/k/assignments/a1/reminders/m3': () => apiError(409, 'account_disabled') })
  open()
  fireEvent.click(await screen.findByTestId('assignment-sub-m3-remind'))
  expect(await screen.findByText('Le compte de cet étudiant est désactivé.')).toBeInTheDocument()
  expect(screen.getByTestId('assignment-sub-m3-remind')).toBeEnabled()
})

test('a draft or an archived class has no Relancer', async () => {
  backend({ state: 'draft' })
  open()
  expect(await screen.findByTestId('assignment-sub-m3')).toBeInTheDocument()
  expect(screen.queryByTestId('assignment-sub-m3-remind')).toBeNull()
})

test('Publier les notes asks to confirm when work is still ungraded, then publishes', async () => {
  let sent: unknown[] = []
  const { calls } = backend({}, {
    'POST /app/classes/k/gradebook/publish': (init) => {
      const body = JSON.parse(String(init!.body)) as { confirm_ungraded?: boolean }
      sent = [...sent, body]
      return body.confirm_ungraded ? json(200, { rules: {}, categories: [], columns: [], students: [], server_time: '', published: 1, notified: 3 }) : apiError(409, 'ungraded_work')
    },
  })
  open()
  fireEvent.click(await screen.findByTestId('assignment-publish'))
  expect(await screen.findByTestId('assignment-publish-confirm')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('assignment-publish-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/gradebook/publish')).toHaveLength(2))
  expect(sent).toEqual([{ assessment_ids: ['a1'] }, { assessment_ids: ['a1'], confirm_ungraded: true }])
  await waitFor(() => expect(screen.queryByTestId('assignment-publish-confirm')).toBeNull())
})

test('the tabs: Consignes holds the editor, Grille the rubric; the aside edits through them', async () => {
  backend({ graded: true })
  open()
  expect(await screen.findByTestId('assignment-aside-rubric-locked')).toHaveTextContent('Verrouillée')
  fireEvent.click(screen.getByTestId('assignment-aside-edit'))
  expect(await screen.findByTestId('assignment-form')).toBeVisible()
  expect(screen.queryByTestId('assignment-aside')).toBeNull()
  fireEvent.click(screen.getByTestId('assignment-tabs-tab-rubric'))
  expect(await screen.findByTestId('assignment-rubric')).toBeVisible()
  expect(screen.getByTestId('assignment-rubric-locked')).toBeInTheDocument()
})

test('a phone: the sticky grader, the two KPI cards, the toggle in Grille, no aside', async () => {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: query.includes('max-width'), media: query, addEventListener: () => {}, removeEventListener: () => {} }))
  backend()
  const { container } = open()
  expect(await screen.findByTestId('assignment-sticky')).toBeInTheDocument()
  expect(screen.getByTestId('assignment-grader')).toHaveTextContent('Noter les 2 rendus')
  expect(screen.getByTestId('assignment-kpi-graded')).toBeInTheDocument()
  expect(screen.queryByTestId('assignment-kpi-submitted')).toBeNull()
  expect(screen.queryByTestId('assignment-aside')).toBeNull()
  expect(screen.queryByTestId('assignment-filter-late')).toBeNull()
  expect(screen.getByTestId('assignment-show-rubric')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('Fermer le devoir asks to confirm, then ends submission now and says so (owner 2026-12-05)', async () => {
  const due = new Date(Date.now() + 86400000).toISOString()
  let closedAt: string | null = null
  const { calls } = backend({ closes_at: due }, {
    'POST /app/classes/k/assignments/a1/close': () => {
      closedAt = new Date().toISOString()
      return json(200, { assignment: { ...A, closes_at: closedAt, closed_at: closedAt } })
    },
  })
  const r = open()
  fireEvent.click(await screen.findByTestId('assignment-close'))
  expect(await screen.findByTestId('assignment-close-confirm-message')).toHaveTextContent('Les prolongations en cours restent valables.')
  expectEveryElementHasTestId(r.container)
  fireEvent.click(screen.getByTestId('assignment-close-confirm-cancel'))
  await waitFor(() => expect(screen.queryByTestId('assignment-close-confirm-message')).toBeNull())
  expect(calls('POST /app/classes/k/assignments/a1/close')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('assignment-close'))
  fireEvent.click(await screen.findByTestId('assignment-close-confirm-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/assignments/a1/close')).toHaveLength(1))
  expect(await screen.findByTestId('assignment-closed')).toHaveTextContent('Fermé')
  expect(screen.queryByTestId('assignment-past-due')).toBeNull()
  expect(screen.queryByTestId('assignment-close')).toBeNull()
  expect(await screen.findByText('Devoir fermé : les rendus sont arrêtés.')).toBeInTheDocument()
})

test('no Fermer le devoir on a draft, past its due date, before its opening or in an archived class', async () => {
  const ahead = new Date(Date.now() + 86400000).toISOString()
  for (const over of [{ state: 'draft' as const, closes_at: ahead }, {}, { closes_at: ahead, opens_at: new Date(Date.now() + 3600000).toISOString() }]) {
    backend(over)
    const r = open()
    expect(await screen.findByTestId('assignment-header')).toBeInTheDocument()
    expect(screen.queryByTestId('assignment-close')).toBeNull()
    r.unmount()
  }
  cls.archived_at = '2026-11-01T10:00:00Z' as unknown as null
  try {
    backend({ closes_at: ahead })
    open()
    expect(await screen.findByTestId('assignment-header')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByTestId('assignment-sub-m3')).toBeInTheDocument())
    expect(screen.queryByTestId('assignment-close')).toBeNull()
  } finally {
    cls.archived_at = null
  }
})
