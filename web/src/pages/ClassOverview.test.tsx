import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { expect, onTestFinished, test, vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { overviewFixture } from '../test/overview'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Member } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'
import type { ClassOverview, OverviewTodo } from '../workspace/overview-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The class Overview dashboard (UX2-T03): the next-session hero, the KPIs, the
// attendance chart, "À traiter" and the join card, over the one overview read.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'MPE8NWM6',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false }, absence_limit: null,
}
const H = 3_600_000
const at = (ms: number) => new Date(Date.now() + ms).toISOString()

/** A busy class: the artboard's shapes with invented figures. */
const busy = (): ClassOverview =>
  overviewFixture({
    room: 'Amphi B',
    counts: { students: 48, pending_requests: 3, to_grade: 12, unread: 4 },
    next_session: { id: 's9', status: 'planned', number: 9, starts_at: at(3 * H + 60_000), ends_at: at(5 * H + 60_000), minutes: 120, room: 'Amphi B', group: null, qr_step_seconds: 20, materials: 3 },
    kpis: {
      attendance: { rate: 87.3, sessions: 8 },
      to_grade: { count: 12, assessment: { id: 'a3', title: 'Devoir 3 · Tri par tas', kind: 'assignment', count: 12 } },
      last_quiz: { id: 'q4', title: 'Quiz 4', mean: 13.4, submitted: 41, enrolled: 48, closes_at: '2026-11-10T10:00:00Z' },
    },
    attendance: {
      sessions: [92, 88, 90, 85, 79, 89, 84, 87].map((rate, i) => ({ id: `h${i + 1}`, number: i + 1, at: '2026-11-01T08:30:00Z', rate, present: 40, late: 2, absent: 4, excused: 1 })),
      late_last: 5,
      under_rate: 2,
      threshold: 70,
    },
    todo: [
      { type: 'join_requests', count: 3, requesters: [{ member_id: 'm1', name: 'Yassine Alaoui' }, { member_id: 'm2', name: 'Salma El Idrissi' }, { member_id: 'm3', name: 'Hamza Mouline' }], code: 'MPE8NWM6' },
      { type: 'assignment_closing', id: 'a3', title: 'Devoir 3', closes_at: at(20 * H), submitted: 36, enrolled: 48 },
      { type: 'discussion', count: 4 },
      { type: 'draft_lab', id: 'l5', title: 'TP 5', updated_at: at(-2 * H) },
    ],
    join: { code: 'MPE8NWM6', enabled: true, auto_approve: false, created_at: '2026-09-02T09:00:00Z', uses: 51 },
  })

const pending = (id: string, name: string): Member => ({ id, account_id: `a-${id}`, display_name: name, email: `${id}@etu.test`, status: 'pending', joined_at: '2026-10-30T10:00:00Z', groups: [] })

function backend(initial: ClassOverview | null, { cls = CLASS, pendingRows = [] as Member[] } = {}) {
  let overview = initial
  let rows = [...pendingRows]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/classes/k/overview': () => (overview ? json(200, overview) : apiError(500, 'internal')),
      'GET /app/classes/k/members': (_init, url) => json(200, { members: url.searchParams.get('status') === 'pending' ? rows : [], next: '' }),
      'POST /app/classes/k/members/*': (init) => {
        const ids = (JSON.parse(String(init!.body)) as { member_ids: string[] }).member_ids
        rows = rows.filter((m) => !ids.includes(m.id))
        overview = overviewFixture({ ...overview!, counts: { ...overview!.counts, pending_requests: rows.length }, todo: overview!.todo.filter((i) => i.type !== 'join_requests') })
        return json(200, { decided: ids.length })
      },
      'POST /app/classes/k/attendance/sessions/s9/open': () => {
        overview = { ...overview!, next_session: { ...overview!.next_session!, status: 'open' } }
        return json(200, {})
      },
      'POST /app/classes/k/join-code': () => {
        overview = { ...overview!, join: { ...overview!.join, created_at: '2026-11-21T09:00:00Z', uses: 0 } }
        return json(200, { class: { ...cls, join_code: 'NEWCODE9' } })
      },
    },
  })
  return { ...api, set: (o: ClassOverview) => (overview = o) }
}

const text = (id: string) => screen.getByTestId(id).textContent!.replace(/[\u202f\u00a0]/g, ' ')

test('the dashboard draws every part from the overview read, with no sample data and no duplicate test id', async () => {
  backend(busy())
  const { container } = renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('overview-hero-title')
  // Hero: Séance 9, the date tile, the overline in capitals, the meta line, the actions.
  expect(text('overview-hero-title')).toBe('Séance 9')
  expect(screen.getByTestId('overview-hero-day')).toHaveAttribute('role', 'img')
  expect(text('overview-hero-overline')).toMatch(/^PROCHAINE SÉANCE · DANS 3 H$/i)
  expect(text('overview-hero-meta')).toMatch(/^\d{2}:\d{2} – \d{2}:\d{2} · Amphi B · 120 min · appel par QR toutes les 20 s$/)
  expect(text('overview-hero-materials')).toBe('Supports (3)')
  expect(text('overview-hero-launch')).toBe('Lancer l’appel')
  // KPIs.
  expect(text('overview-kpi-students-value')).toBe('48')
  expect(text('overview-kpi-pending')).toBe('3 demandes en attente')
  expect(text('overview-kpi-attendance-value')).toBe('87 %')
  expect(text('overview-kpi-attendance-note')).toBe('8 dernières séances')
  expect(screen.getByTestId('overview-kpi-attendance-trend')).toHaveAttribute('aria-label', 'Tendance de présence sur 8 séances')
  expect(text('overview-kpi-to-grade-value')).toBe('12')
  expect(text('overview-kpi-to-grade-note')).toBe('Devoir 3 · Tri par tas')
  expect(text('overview-kpi-quiz-value')).toBe('13,4/20')
  expect(text('overview-kpi-quiz-note')).toBe('Quiz 4 · 41 / 48 rendus')
  // Chart: S{number} labels, value labels, the last bar is the current one, a text alternative, the footer counts.
  expect(within(screen.getByTestId('overview-attendance-chart-labels')).getAllByText(/^S\d$/).map((e) => e.textContent)).toEqual(['S1', 'S2', 'S3', 'S4', 'S5', 'S6', 'S7', 'S8'])
  expect(text('overview-attendance-chart-value-s1')).toBe('92')
  expect(screen.getByTestId('overview-attendance-chart-bar-s8')).toHaveClass('bg-accent')
  expect(text('overview-attendance-chart-data-s8')).toBe('S8 — 87 %')
  expect(text('overview-attendance-late')).toBe('5 retards à la dernière séance')
  expect(text('overview-attendance-under')).toBe('2 étudiants sous 70 %')
  expect(screen.getByTestId('overview-attendance-details')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=attendance')
  // À traiter: four items, in the server's order, with their own targets.
  expect(text('overview-todo-count')).toBe('4 éléments')
  const rows = within(screen.getByTestId('overview-todo-list')).getAllByRole('listitem').map((li) => li.getAttribute('data-testid'))
  expect(rows).toEqual(['overview-todo-item-join-requests', 'overview-todo-item-assignment-closing-a3', 'overview-todo-item-discussion', 'overview-todo-item-draft-lab-l5'])
  expect(text('overview-todo-item-join-requests-title')).toBe('3 demandes d\'inscription')
  expect(text('overview-todo-item-join-requests-code')).toBe('via le code MPE8NWM6')
  expect(within(screen.getByTestId('overview-todo-requesters')).getAllByText(/^[A-Z]{2}$/).map((e) => e.textContent)).toEqual(['YA', 'SI', 'HM'])
  expect(text('overview-todo-item-assignment-closing-a3-title')).toMatch(/^Devoir 3 se ferme (aujourd’hui|demain), \d{2}:\d{2}$/)
  expect(text('overview-todo-item-assignment-closing-a3-count')).toBe('36/48')
  expect(screen.getByTestId('overview-todo-item-assignment-closing-a3-bar')).toHaveAttribute('aria-valuenow', '75')
  expect(text('overview-todo-item-discussion-title')).toBe('4 messages non lus')
  expect(screen.getByTestId('overview-todo-item-discussion-action')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=discussion')
  expect(text('overview-todo-item-draft-lab-l5-title')).toBe('TP 5 en brouillon')
  expect(screen.getByTestId('overview-todo-item-draft-lab-l5-action')).toHaveAttribute('href', '/workspace/org-a/classes/k/labs/l5')
  // Join card.
  expect(screen.getByTestId('overview-join-title')).toHaveTextContent('Rejoindre la classe')
  expect(screen.getByTestId('overview-join-state')).toHaveTextContent('Ouvert · avec validation')
  expect(screen.getByTestId('class-join-code')).toHaveAttribute('data-code', 'MPE8NWM6')
  expect(await screen.findByTestId('class-join-qr')).toHaveAttribute('data-value', `${location.origin}/join?code=MPE8NWM6`)
  expect(text('class-join-created')).toBe('Code créé le 2 sept. 2026 · utilisé 51 fois')
  // The old Overview cards are gone.
  expect(screen.queryByTestId('class-overview-rate')).not.toBeInTheDocument()
  expect(screen.queryByTestId('join-queue')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a final-layout skeleton while the read is on its way; an error with a retry that reads again', async () => {
  const api = backend(null)
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-loading')).toBeInTheDocument()
  // The join card does not wait for the read: the code comes from the class.
  expect(screen.getByTestId('class-join-code')).toHaveAttribute('data-code', 'MPE8NWM6')
  expect(await screen.findByTestId('overview-error')).toHaveTextContent('Une erreur est survenue')
  expect(screen.queryByTestId('overview-loading')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-join-created')).not.toBeInTheDocument()
  api.set(busy())
  fireEvent.click(screen.getByTestId('overview-retry'))
  expect(await screen.findByTestId('overview-hero-title')).toBeInTheDocument()
  expect(await screen.findByTestId('class-join-created')).toBeInTheDocument()
})

test('an empty class shows placeholders, never NaN: no session, no rate, no quiz, nothing to do', async () => {
  backend(overviewFixture())
  const { container } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-hero-empty')).toBeInTheDocument()
  expect(screen.getByTestId('overview-hero-plan')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=attendance')
  expect(text('overview-kpi-students-value')).toBe('0')
  expect(screen.queryByTestId('overview-kpi-pending')).not.toBeInTheDocument()
  expect(text('overview-kpi-attendance-value')).toBe('–')
  expect(text('overview-kpi-attendance-note')).toBe('Aucune séance terminée')
  expect(screen.queryByTestId('overview-kpi-attendance-trend')).not.toBeInTheDocument()
  expect(text('overview-kpi-to-grade-value')).toBe('0')
  expect(text('overview-kpi-to-grade-note')).toBe('Rien à corriger')
  expect(text('overview-kpi-quiz-value')).toBe('–')
  expect(screen.queryByTestId('overview-kpi-quiz-unit')).not.toBeInTheDocument()
  expect(text('overview-kpi-quiz-note')).toBe('Aucun quiz clos')
  expect(screen.getByTestId('overview-attendance-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('overview-attendance-notes')).not.toBeInTheDocument()
  expect(screen.getByTestId('overview-todo-empty-title')).toHaveTextContent('Rien à traiter')
  expect(screen.queryByTestId('overview-todo-count')).not.toBeInTheDocument()
  expect(container.textContent).not.toMatch(/NaN|undefined/)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a quiz with no grade yet keeps the placeholder; "Supports" is hidden at 0; a session with no rate draws a dash', async () => {
  const o = busy()
  o.next_session!.materials = 0
  o.kpis.last_quiz!.mean = null
  o.attendance.sessions[2]!.rate = null
  o.attendance.late_last = 0
  o.attendance.under_rate = 0
  backend(o)
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-hero-launch')).toBeInTheDocument()
  expect(screen.queryByTestId('overview-hero-materials')).not.toBeInTheDocument()
  expect(text('overview-kpi-quiz-value')).toBe('–')
  expect(text('overview-kpi-quiz-note')).toBe('Quiz 4 · 41 / 48 rendus')
  expect(text('overview-attendance-chart-value-s3')).toBe('–')
  expect(text('overview-attendance-chart-data-s3')).toBe('S3 — aucune présence comptée')
  // Nothing to say about lates and students under the line: no line.
  expect(screen.queryByTestId('overview-attendance-notes')).not.toBeInTheDocument()
})

test('pluralisation: one pending request, one late, one student under the line, one session', async () => {
  const o = busy()
  o.counts.pending_requests = 1
  o.kpis.attendance.sessions = 1
  o.attendance.late_last = 1
  o.attendance.under_rate = 1
  o.todo = [{ type: 'join_requests', count: 1, requesters: [{ member_id: 'm1', name: 'Yassine Alaoui' }], code: 'MPE8NWM6' }, { type: 'discussion', count: 120 }]
  backend(o)
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-kpi-pending')).toHaveTextContent('1 demande en attente')
  expect(text('overview-kpi-attendance-note')).toBe('Dernière séance')
  expect(text('overview-attendance-late')).toBe('1 retard à la dernière séance')
  expect(text('overview-attendance-under')).toBe('1 étudiant sous 70 %')
  expect(text('overview-todo-item-join-requests-title')).toBe('1 demande d\'inscription')
  expect(text('overview-todo-count')).toBe('2 éléments')
  // The server caps the unread count at 100: "plus de 99".
  expect(text('overview-todo-item-discussion-title')).toBe('plus de 99 messages non lus')
})

test('an assignment closing later shows its date, and a room-less group session says its group', async () => {
  const o = busy()
  const far = at(5 * 24 * H)
  o.todo = [{ type: 'assignment_closing', id: 'a3', title: 'Devoir 3', closes_at: far, submitted: 0, enrolled: 0 } as OverviewTodo]
  o.next_session!.room = null
  o.next_session!.group = { id: 'g1', name: 'TD1', kind: 'td' }
  backend(o)
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-todo-item-assignment-closing-a3-title')).toHaveTextContent(/^Devoir 3 se ferme le .+, \d{2}:\d{2}$/)
  // No enrolled student: an empty bar, not NaN.
  expect(screen.getByTestId('overview-todo-item-assignment-closing-a3-bar')).toHaveAttribute('aria-valuenow', '0')
  expect(text('overview-hero-meta')).not.toMatch(/Amphi/)
  expect(text('overview-hero-meta')).toContain('groupe TD1')
})

test('"Lancer l’appel" opens the planned session and the hero turns to "Reprendre l’appel"; disabled when read-only', async () => {
  const api = backend(busy())
  const { unmount } = renderApp('/workspace/org-a/classes/k')
  fireEvent.click(await screen.findByTestId('overview-hero-launch'))
  expect(await screen.findByText('Séance ouverte.')).toBeInTheDocument()
  expect(api.calls('POST /app/classes/k/attendance/sessions/s9/open')).toHaveLength(1)
  expect(await screen.findByTestId('overview-hero-resume')).toHaveAttribute('href', '/workspace/org-a/classes/k/sessions/s9/live')
  expect(screen.getByTestId('overview-hero-project')).toHaveAttribute('href', '/workspace/org-a/classes/k/sessions/s9/projector')
  expect(screen.queryByTestId('overview-hero-launch')).not.toBeInTheDocument()
  expect(text('overview-hero-overline')).toMatch(/^Séance en cours/)
  expect(screen.getByTestId('overview-hero-day')).toBeInTheDocument()
  unmount()

  const archived = overviewFixture({ ...busy(), read_only: 'class_archived' })
  backend(archived, { cls: { ...CLASS, archived_at: '2026-11-01T09:00:00Z', purge_at: '2027-11-01T09:00:00Z' } })
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-hero-launch')).toBeDisabled()
  expect(screen.getByTestId('overview-todo-item-join-requests-action')).toBeDisabled()
  expect(screen.getByTestId('class-join-regenerate')).toBeDisabled()
  // The dashboard still reads.
  expect(text('overview-kpi-students-value')).toBe('48')
})

test('a read-only organisation disables the same actions through the overview', async () => {
  backend({ ...busy(), read_only: 'org_archived' })
  renderApp('/workspace/org-a/classes/k')
  await waitFor(() => expect(screen.getByTestId('overview-hero-launch')).toBeDisabled())
  expect(screen.getByTestId('class-join-regenerate')).toBeDisabled()
})

test('"Valider" opens the join queue in a dialog, with every action it had on the Overview', async () => {
  const o = busy()
  const api = backend(o, { pendingRows: [pending('m1', 'Yassine Alaoui'), pending('m2', 'Salma El Idrissi'), pending('m3', 'Hamza Mouline')] })
  renderApp('/workspace/org-a/classes/k')
  fireEvent.click(await screen.findByTestId('overview-todo-item-join-requests-action'))
  const dialog = await screen.findByTestId('overview-join-queue-dialog')
  expect(await within(dialog).findByTestId('join-queue-title')).toHaveTextContent('3 demandes')
  fireEvent.click(within(dialog).getByTestId('join-queue-select-all'))
  expect(within(dialog).getByTestId('join-queue-approve')).toHaveTextContent('Accepter (3)')
  expect(within(dialog).getByTestId('join-queue-reject')).not.toBeDisabled()
  fireEvent.click(within(dialog).getByTestId('join-queue-reject-m3'))
  expect(await screen.findByText('1 demande refusée.')).toBeInTheDocument()
  expect(api.calls('POST /app/classes/k/members/reject')).toHaveLength(1)
})

test('the join card copies the code and the link, and shows the closed and automatic states', async () => {
  const writeText = vi.fn<(s: string) => Promise<void>>(async () => {})
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  backend(busy(), { cls: { ...CLASS, join_auto_approve: true } })
  const { unmount } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-join-state')).toHaveTextContent('Ouvert · acceptation automatique')
  fireEvent.click(screen.getByTestId('class-join-copy'))
  expect(await screen.findByText('Code copié.')).toBeInTheDocument()
  expect(writeText).toHaveBeenCalledWith('MPE8NWM6')
  fireEvent.click(screen.getByTestId('overview-join-link-copy'))
  expect(await screen.findByText('Lien copié.')).toBeInTheDocument()
  expect(writeText).toHaveBeenLastCalledWith(`${location.origin}/join?code=MPE8NWM6`)
  expect(screen.getByTestId('overview-join-link-text')).toHaveTextContent(/\/join\?code=MPE8NWM6$/)
  // "Projeter" shows the code and the QR code large.
  fireEvent.click(screen.getByTestId('class-join-project'))
  expect(await screen.findByTestId('class-join-qr-large')).toHaveAttribute('data-value', `${location.origin}/join?code=MPE8NWM6`)
  expect(screen.getByTestId('class-join-qr-modal-code')).toHaveTextContent('MPE8NWM6')
  unmount()

  backend(busy(), { cls: { ...CLASS, join_enabled: false } })
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-join-state')).toHaveTextContent('Fermé')
})

test('a clipboard that refuses is explained', async () => {
  Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn(async () => Promise.reject(new Error('denied'))) }, configurable: true })
  backend(busy())
  renderApp('/workspace/org-a/classes/k')
  fireEvent.click(await screen.findByTestId('class-join-copy'))
  expect(await screen.findByText('Copie impossible : sélectionnez le code.')).toBeInTheDocument()
})

test('a new code, after a confirmation, shows the new code and reads the overview again (date and uses)', async () => {
  const api = backend(busy())
  renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('class-join-created')
  const before = api.calls('GET /app/classes/k/overview').length
  fireEvent.click(screen.getByTestId('class-join-regenerate'))
  fireEvent.click(await screen.findByTestId('class-join-confirm-submit'))
  expect(await screen.findByText("Nouveau code créé ; l'ancien ne fonctionne plus.")).toBeInTheDocument()
  await waitFor(() => expect(api.calls('GET /app/classes/k/overview').length).toBeGreaterThan(before))
  await waitFor(() => expect(text('class-join-created')).toBe('Code créé le 21 nov. 2026 · utilisé 0 fois'))
  expect(screen.getByTestId('class-join-code')).toHaveAttribute('data-code', 'NEWCODE9')
})

test('in Arabic the dashboard is right to left and draws the same parts', async () => {
  // A returning user: the locale cookie already matches the account, so the
  // first read is in Arabic (a mismatch is reset and read again, NAMES.md 5).
  document.cookie = 'kourassa-locale=ar; Path=/'
  onTestFinished(() => {
    document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
  })
  const api = fakeApi({
    account: { ...PROF, locale: 'ar', prefs_saved: true },
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/overview': () => json(200, busy()),
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('overview-hero-title')).toHaveTextContent('الحصة 9')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(screen.getByTestId('overview-join-title')).toHaveTextContent('الانضمام إلى القسم')
  expect(screen.getByTestId('class-join-code')).toHaveAttribute('dir', 'ltr')
  expect(container.textContent).not.toMatch(/NaN|undefined/)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  expect(api.calls('GET /app/classes/k/overview')).toHaveLength(1)
  await act(async () => {})
})
