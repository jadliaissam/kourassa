import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { classKeys, classesQuery, type ClassesSummary, type SchoolClass } from '../workspace/classes-api'
import { overviewFixture } from '../test/overview'
import type { ClassOverview, ClassOverviewCounts } from '../workspace/overview-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }]
const COURSES = [{ id: 'algo', title: 'Algorithmique', description: '', language: 'fr', created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z' }]
const YEARS = [
  { id: 'y1', label: '2025-2026', starts_on: '2025-09-01', ends_on: '2026-08-31', semesters: [{ id: 's1', year_id: 'y1', label: 'S1', starts_on: '2025-09-01', ends_on: '2026-01-31' }] },
]

const cls = (over: Partial<SchoolClass> & Pick<SchoolClass, 'id' | 'title'>): SchoolClass => ({
  course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120,
  default_late_after_minutes: 10, qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null,
  created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false }, absence_limit: null, ...over,
})

/** The overview read the header, the tab counts and the dashboard use (UX2-T01s); `null`: the read fails. */
const overviewOf = (counts: Partial<ClassOverviewCounts> = {}, over: Partial<Omit<ClassOverview, 'counts'>> = {}): ClassOverview => overviewFixture({ counts, ...over })

function classesBackend(initial: SchoolClass[], { courses = COURSES, account = PROF, emailStatus = 200, overview = overviewOf() as ClassOverview | null, summary = null as ClassesSummary | null, reuseStatus = 201 } = {}) {
  const classes = structuredClone(initial)
  const bodies: unknown[] = []
  const reuses: { id: string; body: unknown }[] = []
  let n = 0
  const id = (url: URL) => url.pathname.split('/')[3]!
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/courses': () => json(200, { courses, next: '' }),
      'GET /app/years': () => json(200, { years: YEARS }),
      'GET /app/classes': () => json(200, { classes, next: '' }),
      'POST /app/classes': (init) => {
        const b = JSON.parse(String(init!.body)) as SchoolClass
        bodies.push(b)
        const c = cls({ ...b, id: `c${++n}`, course_title: 'Algorithmique', semester_label: 'S1' })
        classes.unshift(c)
        return json(201, { class: c })
      },
      'GET /app/classes/summary': () => (summary ? json(200, summary) : apiError(500, 'internal')),
      'POST /app/classes/*/reuse': (init, url) => {
        reuses.push({ id: id(url), body: JSON.parse(String(init!.body)) })
        if (reuseStatus !== 201) return apiError(reuseStatus, 'class_not_archived')
        const c = cls({ ...JSON.parse(String(init!.body)), id: 'new1' })
        classes.unshift(c)
        return json(201, { class: c })
      },
      'GET /app/classes/*/overview': () => (overview ? json(200, overview) : apiError(500, 'internal')),
      'GET /app/classes/*': (_init, url) => {
        const c = classes.find((x) => x.id === id(url))
        return c ? json(200, { class: c }) : apiError(404, 'not_found')
      },
      'PUT /app/classes/*': (init, url) => {
        const c = classes.find((x) => x.id === id(url))!
        if (c.archived_at) return apiError(409, 'class_read_only')
        Object.assign(c, JSON.parse(String(init!.body)))
        return json(200, { class: c })
      },
      'PUT /app/classes/*/email-settings': (init, url) => {
        const c = classes.find((x) => x.id === id(url))!
        if (c.archived_at) return apiError(409, 'class_read_only')
        if (emailStatus !== 200) return apiError(emailStatus, 'internal')
        const { absence_limit: limit, ...switches } = JSON.parse(String(init!.body)) as Partial<SchoolClass['email']> & { absence_limit?: unknown }
        if (limit !== undefined) {
          if (limit !== null && (typeof limit !== 'number' || !Number.isInteger(limit) || limit < 1 || limit > 50)) return apiError(400, 'invalid_absence_limit')
          c.absence_limit = limit
        }
        c.email = { ...c.email, ...switches }
        return json(200, { class: c })
      },
      'POST /app/classes/*/archive': (_init, url) => {
        const c = classes.find((x) => x.id === id(url))!
        Object.assign(c, { archived_at: '2026-11-05T10:00:00Z', purge_at: '2027-11-05T10:00:00Z' })
        return json(200, { class: c })
      },
      'POST /app/classes/*/unarchive': (_init, url) => {
        const c = classes.find((x) => x.id === id(url))!
        Object.assign(c, { archived_at: null, purge_at: null })
        return json(200, { class: c })
      },
      'POST /app/classes/*/join-code': (_init, url) => {
        const c = classes.find((x) => x.id === id(url))!
        c.join_code = 'NEWC0DE9'.replace('0', 'Q')
        return json(200, { class: c })
      },
    },
  })
  return { ...api, classes, bodies, reuses }
}

test('with no course yet, the classes page points to the courses', async () => {
  classesBackend([], { courses: [] })
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-empty-description')).toHaveTextContent("créez d'abord un cours")
  expect(screen.getByTestId('classes-to-courses')).toHaveAttribute('href', '/workspace/org-a/courses')
  await waitFor(() => expect(screen.getByTestId('classes-new')).toBeDisabled())
})

test('a new class (course, semester) returns to the list', async () => {
  const { bodies } = classesBackend([cls({ id: 'old', title: 'M1 Info' })])
  const { container } = renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-link-old')).toHaveTextContent('M1 Info')
  expect(screen.getByTestId('classes-header-description')).toHaveTextContent('UH2')
  expect(screen.getByTestId('classes-code-old')).toHaveTextContent('ABCD2345')
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('classes-new'))
  fireEvent.change(await screen.findByTestId('class-new-title'), { target: { value: 'L3 Info' } })
  await waitFor(() => expect(screen.getByTestId('class-new-course-option-algo')).toBeInTheDocument())
  fireEvent.change(screen.getByTestId('class-new-course'), { target: { value: 'algo' } })
  await waitFor(() => expect(screen.getByTestId('class-new-semester-option-s1')).toHaveTextContent('2025-2026 · S1'))
  fireEvent.change(screen.getByTestId('class-new-semester'), { target: { value: 's1' } })
  expectNoDuplicateTestIds(document.body)
  fireEvent.click(screen.getByTestId('class-create-submit'))
  expect(await screen.findByText('Classe créée.')).toBeInTheDocument()
  expect(await screen.findByTestId('classes-link-c1')).toHaveTextContent('L3 Info')
  expect(bodies[0]).toMatchObject({ title: 'L3 Info', course_id: 'algo', semester_id: 's1', join_enabled: true, default_session_minutes: 120 })
})

test('the class page: tabs in the URL (the settings last), the join card on the overview, settings saved in the Réglages tab, a new join code', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  const { app, container } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-header')).toHaveTextContent('L3 Info')
  const tabs = within(screen.getByTestId('class-tabs')).getAllByRole('tab')
  expect(tabs.map((t) => t.textContent)).toEqual(['Aperçu', 'Annonces', 'Discussion', 'Étudiants', 'Présence', 'Supports', 'Quiz', 'Devoirs', 'TP', 'Exposés', 'Examens écrits', 'Polls', 'Notes', 'Réglages'])
  // Every tab has an icon (alone when the row is too narrow for the names), each its own, and the row may drop to icons.
  const icons = tabs.map((t) => within(t).getByTestId(`${t.dataset.testid}-icon`).innerHTML)
  expect(new Set(icons).size).toBe(tabs.length)
  expect(screen.getByTestId('class-tabs-root')).toHaveAttribute('data-narrow', 'false')
  expect(screen.getByTestId('class-join-code')).toHaveAttribute('data-code', 'ABCD2345')
  expect(screen.getByTestId('overview-join-state')).toHaveTextContent('Ouvert · avec validation')
  // The settings are not on the overview any more.
  expect(screen.queryByTestId('class-form')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-archive-card')).not.toBeInTheDocument()
  // The join QR code: the join link with the code built in (lazy chunk).
  expect(await screen.findByTestId('class-join-qr')).toHaveAttribute('data-value', `${location.origin}/join?code=ABCD2345`)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Réglages: the URL keeps the tab; settings are saved on this page (owner rule).
  fireEvent.click(screen.getByTestId('class-tabs-tab-settings'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'settings' }))
  await screen.findByTestId('class-course-option-algo')
  expect(screen.queryByTestId('class-join-code')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  expect(screen.getByTestId('class-save')).toBeDisabled()
  fireEvent.click(screen.getByTestId('class-join-auto-approve'))
  fireEvent.change(screen.getByTestId('class-qr-step-seconds'), { target: { value: '30' } })
  fireEvent.click(screen.getByTestId('class-save'))
  expect(await screen.findByText('Classe enregistrée.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('PUT /app/classes/k')[0]![1]!.body))).toMatchObject({ join_auto_approve: true, qr_step_seconds: 30 })
  expect(app.router.state.location.pathname).toBe('/workspace/org-a/classes/k')

  // Back on the overview, the join card says it; a new join code, after a confirmation.
  fireEvent.click(screen.getByTestId('class-tabs-tab-overview'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({}))
  expect(await screen.findByTestId('overview-join-state')).toHaveTextContent('Ouvert · acceptation automatique')
  fireEvent.click(screen.getByTestId('class-join-regenerate'))
  fireEvent.click(await screen.findByTestId('class-join-confirm-submit'))
  expect(await screen.findByText("Nouveau code créé ; l'ancien ne fonctionne plus.")).toBeInTheDocument()
  expect(screen.getByTestId('class-join-code')).toHaveAttribute('data-code', 'NEWCQDE9')

  // Tabs: the URL keeps the tab (the Quizzes tab is M3-T05's: QuizBuilder.test.tsx).
  fireEvent.click(screen.getByTestId('class-tabs-tab-quizzes'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'quizzes' }))
  expect(screen.getByTestId('class-tabs-panel-quizzes')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-tabs-tab-overview'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({}))
})

// The header (UX2-T02): breadcrumb, title, the meta line and the hero action.
test('the class header: breadcrumb, semester pill with its year, course, students and room; no room line without a room', async () => {
  classesBackend([cls({ id: 'k', title: 'L3 Informatique — Algorithmique' })], { overview: overviewOf({ students: 48 }, { room: 'Amphi B' }) })
  const first = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-header-room')).toHaveTextContent('Amphi B')
  expect(screen.getByTestId('class-header-title')).toHaveTextContent('L3 Informatique — Algorithmique')
  expect(screen.getByTestId('class-crumbs-item-classes')).toHaveAttribute('href', '/workspace/org-a')
  expect(screen.getByTestId('class-crumbs-item-class')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('class-header-semester')).toHaveTextContent('S1 · 2025–2026')
  expect(screen.getByTestId('class-header-course')).toHaveTextContent('Algorithmique')
  expect(screen.getByTestId('class-header-students')).toHaveTextContent('48 étudiants')
  expect(screen.getByTestId('attendance-start')).toHaveTextContent('Démarrer une séance')
  expect(screen.getByTestId('attendance-start')).toBeEnabled()
  first.unmount()

  // One student reads in the singular; without a room there is no room line.
  classesBackend([cls({ id: 'k', title: 'L3' })], { overview: overviewOf({ students: 1 }) })
  renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-header-students')).toHaveTextContent('1 étudiant')
  expect(screen.getByTestId('class-header-students')).not.toHaveTextContent('1 étudiants')
  expect(screen.queryByTestId('class-header-room')).not.toBeInTheDocument()
})

test('the tab counts: unread on Discussion, students, copies to grade on Devoirs (the alert tone); none at 0', async () => {
  classesBackend([cls({ id: 'k', title: 'L3 Info' })], { overview: overviewOf({ unread: 4, students: 48, to_grade: 12, quizzes: 3, pending_requests: 2 }) })
  const { container } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-tabs-tab-discussion-badge')).toHaveTextContent('4')
  expect(screen.getByTestId('class-tabs-tab-discussion')).toHaveAccessibleName('Discussion 4 messages non lus')
  expect(screen.getByTestId('class-tabs-tab-students-badge')).toHaveTextContent('48')
  expect(screen.getByTestId('class-tabs-tab-students')).toHaveAccessibleName('Étudiants 48 inscrits')
  expect(screen.getByTestId('class-tabs-tab-assignments-badge')).toHaveTextContent('12')
  expect(screen.getByTestId('class-tabs-tab-assignments-badge').className).toContain('bg-warning-subtle')
  expect(screen.getByTestId('class-tabs-tab-assignments')).toHaveAccessibleName('Devoirs 12 à noter')
  // The other tabs show no count, even with something behind them.
  for (const id of ['overview', 'announcements', 'attendance', 'materials', 'quizzes', 'labs', 'grades', 'settings']) {
    expect(screen.queryByTestId(`class-tabs-tab-${id}-badge`)).not.toBeInTheDocument()
  }
  // The settings tab is the last, with its icon.
  const tabs = within(screen.getByTestId('class-tabs')).getAllByRole('tab')
  expect(tabs[tabs.length - 1]).toBe(screen.getByTestId('class-tabs-tab-settings'))
  expect(screen.getByTestId('class-tabs-tab-settings-icon')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('no count at 0, none while the overview is read, and none (the tabs still work) when the read fails', async () => {
  classesBackend([cls({ id: 'k', title: 'L3 Info' })], { overview: overviewOf() })
  const zero = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-header-students')).toHaveTextContent('0 étudiant')
  expect(zero.container.querySelector('[data-testid$="-badge"][data-testid^="class-tabs-tab-"]')).toBeNull()
  zero.unmount()

  classesBackend([cls({ id: 'k', title: 'L3 Info' })], { overview: null })
  const { app } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-header-title')).toHaveTextContent('L3 Info')
  await new Promise((r) => setTimeout(r, 50))
  expect(screen.queryByTestId('class-header-students')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-tabs-tab-students-badge')).not.toBeInTheDocument()
  expect(screen.getByTestId('attendance-start')).toBeEnabled()
  fireEvent.click(screen.getByTestId('class-tabs-tab-settings'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'settings' }))
  expect(await screen.findByTestId('class-form')).toBeInTheDocument()
})

test('the Réglages tab holds every settings card, and the overview keeps the join code', async () => {
  classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  renderApp('/workspace/org-a/classes/k?tab=settings')
  const panel = await screen.findByTestId('class-settings')
  for (const id of ['class-form', 'class-email', 'class-absence-limit', 'class-engagement', 'class-risk', 'class-archive-card']) {
    expect(await within(panel).findByTestId(id), id).toBeInTheDocument()
  }
  expect(screen.queryByTestId('overview-join')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-tabs-tab-overview'))
  expect(await screen.findByTestId('class-overview')).toBeInTheDocument()
  expect(screen.getByTestId('overview-join')).toBeInTheDocument()
  expect(screen.queryByTestId('class-settings')).not.toBeInTheDocument()
})

test('read-only: an archived class or an archived org disables the hero action; the banner stays above the tabs', async () => {
  classesBackend([cls({ id: 'k', title: 'L3', archived_at: '2026-10-30T12:00:00Z', purge_at: '2027-10-30T12:00:00Z' })])
  const first = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-archived')).toBeInTheDocument()
  expect(screen.getByTestId('attendance-start')).toBeDisabled()
  first.unmount()

  classesBackend([cls({ id: 'k', title: 'L3' })], { overview: overviewOf({}, { read_only: 'org_archived' }) })
  renderApp('/workspace/org-a/classes/k')
  await waitFor(() => expect(screen.getByTestId('attendance-start')).toBeDisabled())
})

test('the counts are read again when another query of the class is invalidated (a burst is one read)', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3 Info' })], { overview: overviewOf({ students: 3 }) })
  const { app } = renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('class-tabs-tab-students-badge')
  expect(calls('GET /app/classes/k/overview')).toHaveLength(1)
  const qc = app.queryClient
  for (const key of [['classes', 'members', 'k'], ['classes', 'grading', 'k'], ['classes', 'members', 'other'], ['chat', 'unread', 'org-a']]) qc.setQueryData(key, {})
  void qc.invalidateQueries({ queryKey: ['classes', 'members', 'k'] })
  void qc.invalidateQueries({ queryKey: ['classes', 'grading', 'k'] })
  await waitFor(() => expect(calls('GET /app/classes/k/overview')).toHaveLength(2))
  await new Promise((r) => setTimeout(r, 400))
  expect(calls('GET /app/classes/k/overview')).toHaveLength(2)
  // Another class's lists and the chat's totals of another page do not matter; the chat's totals do.
  void qc.invalidateQueries({ queryKey: ['classes', 'members', 'other'] })
  await new Promise((r) => setTimeout(r, 400))
  expect(calls('GET /app/classes/k/overview')).toHaveLength(2)
  void qc.invalidateQueries({ queryKey: ['chat', 'unread', 'org-a'] })
  await waitFor(() => expect(calls('GET /app/classes/k/overview')).toHaveLength(3))
})

test('archiving (after a confirmation) shows the read-only banner and the purge date; unarchiving restores', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  const { container } = renderApp('/workspace/org-a/classes/k?tab=settings')
  fireEvent.click(await screen.findByTestId('class-archive'))
  fireEvent.click(await screen.findByTestId('class-archive-confirm-submit'))
  expect(await screen.findByTestId('class-archived-message')).toHaveTextContent('supprimée le 5 novembre 2027')
  expect(calls('POST /app/classes/k/archive')).toHaveLength(1)
  expect(screen.queryByTestId('class-archive-card')).not.toBeInTheDocument()
  expect(screen.getByTestId('attendance-start')).toBeDisabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('class-unarchive'))
  expect(await screen.findByText('Classe désarchivée.')).toBeInTheDocument()
  expect(screen.queryByTestId('class-archived')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-archive-card')).toBeInTheDocument()
})

// The professor's switches for the emails to the class's students (M7-T01d4).
test('the class email switches: all off, each saved on its own', async () => {
  const { calls, classes } = classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  const { container } = renderApp('/workspace/org-a/classes/k?tab=settings')
  const list = await screen.findByTestId('class-email-list')
  expect(screen.getByTestId('class-email-title')).toHaveTextContent('E-mails aux étudiants')
  expect(screen.getByTestId('class-email-hint')).toHaveTextContent('Chaque étudiant doit aussi l’activer')
  expect(within(list).getAllByRole('switch').map((el) => el.getAttribute('data-testid'))).toEqual([
    'class-email-announcements',
    'class-email-grades',
    'class-email-absence',
    'class-email-activity',
    'class-email-join_decisions',
  ])
  for (const sw of within(list).getAllByRole('switch')) {
    expect(sw).not.toBeChecked()
    expect(sw).toBeEnabled()
  }
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('class-email-grades'))
  await waitFor(() => expect(screen.getByTestId('class-email-grades')).toBeChecked())
  await waitFor(() => expect(calls('PUT /app/classes/k/email-settings')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/email-settings')[0]![1]!.body))).toEqual({ grades: true })
  fireEvent.click(screen.getByTestId('class-email-join_decisions'))
  await waitFor(() => expect(calls('PUT /app/classes/k/email-settings')).toHaveLength(2))
  await waitFor(() => expect(classes[0]!.email).toEqual({ announcements: false, grades: true, absence: false, activity: false, join_decisions: true }))
  expect(screen.getByTestId('class-email-join_decisions')).toBeChecked()
  // The settings form never sends the switches.
  expect(calls('PUT /app/classes/k')).toHaveLength(0)
})

test('the class email switches are read-only on an archived class and under impersonation', async () => {
  const { calls } = classesBackend([
    cls({ id: 'k', title: 'L3', archived_at: '2026-10-30T12:00:00Z', email: { announcements: false, grades: true, absence: false, activity: false, join_decisions: false } }),
  ])
  const { unmount } = renderApp('/workspace/org-a/classes/k?tab=settings')
  await screen.findByTestId('class-email-list')
  for (const sw of screen.getAllByRole('switch')) expect(sw).toBeDisabled()
  expect(screen.getByTestId('class-email-hint')).toHaveTextContent('Lecture seule')
  expect(screen.getByTestId('class-email-grades')).toBeChecked()
  fireEvent.click(screen.getByTestId('class-email-activity'))
  unmount()

  const imp = classesBackend([cls({ id: 'k', title: 'L3' })], { account: { ...PROF, impersonator_id: 'admin-1' } })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  await screen.findByTestId('class-email-list')
  expect(screen.getByTestId('class-email-hint')).toHaveTextContent('Lecture seule')
  for (const sw of screen.getAllByRole('switch')) expect(sw).toBeDisabled()
  fireEvent.click(screen.getByTestId('class-email-grades'))
  await new Promise((r) => setTimeout(r, 20))
  expect(calls('PUT /app/classes/k/email-settings')).toHaveLength(0)
  expect(imp.calls('PUT /app/classes/k/email-settings')).toHaveLength(0)
})

test('a refused class email switch goes back and says why', async () => {
  classesBackend([cls({ id: 'k', title: 'L3' })], { emailStatus: 500 })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  await screen.findByTestId('class-email-list')
  fireEvent.click(screen.getByTestId('class-email-activity'))
  await waitFor(() => expect(screen.getByTestId('class-email-activity')).not.toBeChecked())
  expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0)
})

// The class's absence limit (M7-T07): off by default, 1–50, saved on the
// email-settings route, read-only like the switches.
test('the absence limit: off by default, set, explained, turned off', async () => {
  const { calls, classes } = classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  const { container, app } = renderApp('/workspace/org-a/classes/k?tab=settings')
  const input = await screen.findByTestId('class-absence-limit-input')
  await app.queryClient.prefetchInfiniteQuery(classesQuery)
  expect(screen.getByTestId('class-absence-limit-title')).toHaveTextContent('Alerte d’absences')
  expect(screen.getByTestId('class-absence-limit-state')).toHaveTextContent('Désactivée')
  expect(input).toHaveValue('')
  expect(input).toHaveAttribute('inputmode', 'numeric')
  expect(screen.getByTestId('class-absence-limit-save')).toBeDisabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  expect(app.queryClient.getQueryState(classKeys.list)?.isInvalidated).toBe(false)
  fireEvent.change(input, { target: { value: '4' } })
  fireEvent.click(screen.getByTestId('class-absence-limit-save'))
  expect(await screen.findByText('Limite d’absences enregistrée.')).toBeInTheDocument()
  // The classes list is marked stale (the shared saved()).
  expect(app.queryClient.getQueryState(classKeys.list)?.isInvalidated).toBe(true)
  expect(JSON.parse(String(calls('PUT /app/classes/k/email-settings')[0]![1]!.body))).toEqual({ absence_limit: 4 })
  expect(classes[0]!.absence_limit).toBe(4)
  // The warning comes one absence before the limit.
  expect(screen.getByTestId('class-absence-limit-state')).toHaveTextContent('averti une absence avant la limite (3), puis prévenu à la limite (4)')
  expect(screen.getByTestId('class-absence-limit-input')).toHaveValue('4')
  expect(screen.getByTestId('class-absence-limit-save')).toBeDisabled()

  // A switch saved after keeps the limit.
  fireEvent.click(screen.getByTestId('class-email-absence'))
  await waitFor(() => expect(calls('PUT /app/classes/k/email-settings')).toHaveLength(2))
  expect(JSON.parse(String(calls('PUT /app/classes/k/email-settings')[1]![1]!.body))).toEqual({ absence: true })
  await waitFor(() => expect(screen.getByTestId('class-email-absence')).toBeChecked())
  expect(screen.getByTestId('class-absence-limit-input')).toHaveValue('4')

  // Limit 1: no warning before.
  fireEvent.change(screen.getByTestId('class-absence-limit-input'), { target: { value: '1' } })
  fireEvent.click(screen.getByTestId('class-absence-limit-save'))
  await waitFor(() => expect(screen.getByTestId('class-absence-limit-state')).toHaveTextContent('sans avertissement avant'))

  // Empty turns it off (null).
  fireEvent.change(screen.getByTestId('class-absence-limit-input'), { target: { value: '' } })
  fireEvent.click(screen.getByTestId('class-absence-limit-save'))
  expect(await screen.findByText('Alerte d’absences désactivée.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('PUT /app/classes/k/email-settings').at(-1)![1]!.body))).toEqual({ absence_limit: null })
  expect(classes[0]!.absence_limit).toBeNull()
  expect(screen.getByTestId('class-absence-limit-state')).toHaveTextContent('Désactivée')
  // The settings form never sends it.
  expect(calls('PUT /app/classes/k')).toHaveLength(0)
})

test('the absence limit is checked in the browser, and the server’s refusal shows under the field', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3 Info', absence_limit: 5 })])
  renderApp('/workspace/org-a/classes/k?tab=settings')
  const input = await screen.findByTestId('class-absence-limit-input')
  expect(input).toHaveValue('5')
  expect(screen.getByTestId('class-absence-limit-state')).toHaveTextContent('(4)')
  // Text the browser could not read as a number (Firefox keeps "4a" in a
  // number field and reports ""): an error, never "off".
  for (const bad of ['0', '51', '3.5', '-2', '4a', 'abc', '٤٫٥']) {
    fireEvent.change(screen.getByTestId('class-absence-limit-input'), { target: { value: bad } })
    fireEvent.click(screen.getByTestId('class-absence-limit-save'))
    expect(await screen.findByTestId('class-absence-limit-input-error')).toHaveTextContent('Un nombre entier de 1 à 50')
    expect(screen.getByTestId('class-absence-limit-input')).toHaveAttribute('aria-invalid', 'true')
  }
  expect(calls('PUT /app/classes/k/email-settings')).toHaveLength(0)
  // Typing clears the message.
  fireEvent.change(screen.getByTestId('class-absence-limit-input'), { target: { value: '6' } })
  expect(screen.queryByTestId('class-absence-limit-input-error')).not.toBeInTheDocument()
  // Arabic-Indic digits are read as numbers.
  fireEvent.change(screen.getByTestId('class-absence-limit-input'), { target: { value: '١٢' } })
  fireEvent.click(screen.getByTestId('class-absence-limit-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k/email-settings')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/email-settings')[0]![1]!.body))).toEqual({ absence_limit: 12 })
  await waitFor(() => expect(screen.getByTestId('class-absence-limit-input')).toHaveValue('12'))
})

test('a refused absence limit (read-only class) says why, and the field shows the saved value once read-only', async () => {
  const { fetchMock, classes } = classesBackend([cls({ id: 'k', title: 'L3 Info', absence_limit: 5 })])
  renderApp('/workspace/org-a/classes/k?tab=settings')
  const before = fetchMock.getMockImplementation()!
  // Archived elsewhere meanwhile: the save is refused, the class reads archived.
  fetchMock.mockImplementation(async (input, init) => {
    if (init?.method === 'PUT' && String(input).endsWith('/email-settings')) {
      classes[0]!.archived_at = '2026-11-16T10:00:00Z'
      return apiError(409, 'class_read_only')
    }
    return before(input, init)
  })
  fireEvent.change(await screen.findByTestId('class-absence-limit-input'), { target: { value: '3' } })
  fireEvent.click(screen.getByTestId('class-absence-limit-save'))
  expect(await screen.findByTestId('class-absence-limit-input-error')).toHaveTextContent('lecture seule')
  await waitFor(() => expect(screen.getByTestId('class-absence-limit-input')).toBeDisabled())
  expect(screen.getByTestId('class-absence-limit-input')).toHaveValue('5')
  expect(screen.queryByTestId('class-absence-limit-save')).not.toBeInTheDocument()
})

test('the absence limit is read-only on an archived class and under impersonation', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3', archived_at: '2026-10-30T12:00:00Z', absence_limit: 4 })])
  const { unmount } = renderApp('/workspace/org-a/classes/k?tab=settings')
  const input = await screen.findByTestId('class-absence-limit-input')
  expect(input).toBeDisabled()
  expect(input).toHaveValue('4')
  expect(screen.getByTestId('class-absence-limit-intro')).toHaveTextContent('Lecture seule')
  expect(screen.queryByTestId('class-absence-limit-save')).not.toBeInTheDocument()
  fireEvent.submit(screen.getByTestId('class-absence-limit-form'))
  unmount()

  const imp = classesBackend([cls({ id: 'k', title: 'L3' })], { account: { ...PROF, impersonator_id: 'admin-1' } })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-absence-limit-input')).toBeDisabled()
  expect(screen.queryByTestId('class-absence-limit-save')).not.toBeInTheDocument()
  fireEvent.submit(screen.getByTestId('class-absence-limit-form'))
  await new Promise((r) => setTimeout(r, 20))
  expect(calls('PUT /app/classes/k/email-settings')).toHaveLength(0)
  expect(imp.calls('PUT /app/classes/k/email-settings')).toHaveLength(0)
})

test('the classes list marks an archived class', async () => {
  classesBackend([cls({ id: 'k', title: 'L3 Info', archived_at: '2026-11-05T10:00:00Z' }), cls({ id: 'j', title: 'L2' })])
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-archived-k')).toHaveTextContent('Archivée')
  expect(screen.queryByTestId('classes-archived-j')).not.toBeInTheDocument()
})

test('an archived class takes no save nor new code; an unknown class is not found', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3', archived_at: '2026-10-30T12:00:00Z' })])
  const { unmount } = renderApp('/workspace/org-a/classes/k?tab=settings')
  fireEvent.change(await screen.findByTestId('class-title'), { target: { value: 'L3 bis' } })
  expect(screen.getByTestId('class-save')).toBeDisabled()
  fireEvent.submit(screen.getByTestId('class-form'))
  fireEvent.click(screen.getByTestId('class-tabs-tab-overview'))
  expect(await screen.findByTestId('class-join-regenerate')).toBeDisabled()
  expect(calls('PUT /app/classes/k')).toHaveLength(0)
  unmount()

  renderApp('/workspace/org-a/classes/nope')
  expect(await screen.findByTestId('class-missing')).toBeInTheDocument()
})

test('an emptied number field is an error, not a silent 0', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3' })])
  renderApp('/workspace/org-a/classes/k?tab=settings')
  const late = await screen.findByTestId('class-default-late-after-minutes')
  fireEvent.change(late, { target: { value: '' } })
  fireEvent.change(screen.getByTestId('class-title'), { target: { value: 'L3 bis' } })
  // The field stays empty (not 0) and the form is not sent (the browser's
  // required check, then ours for values it lets through).
  expect(late).toHaveValue(null)
  fireEvent.click(screen.getByTestId('class-save'))
  await new Promise((r) => setTimeout(r, 50))
  expect(calls('PUT /app/classes/k')).toHaveLength(0)
  fireEvent.change(late, { target: { value: '0' } })
  fireEvent.click(screen.getByTestId('class-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k')[0]![1]!.body))).toMatchObject({ title: 'L3 bis', default_late_after_minutes: 0 })
})

test('the join QR code enlarges, and the join link copies', async () => {
  classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  const writeText = vi.fn<(s: string) => Promise<void>>(async () => {})
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  renderApp('/workspace/org-a/classes/k')
  fireEvent.click(await screen.findByTestId('class-join-qr-open'))
  expect(await screen.findByTestId('class-join-qr-large')).toHaveAttribute('data-value', `${location.origin}/join?code=ABCD2345`)
  expect(screen.getByTestId('class-join-link')).toHaveTextContent('/join?code=ABCD2345')
  fireEvent.click(screen.getByTestId('class-join-qr-modal-close'))
  fireEvent.click(screen.getByTestId('overview-join-link-copy'))
  expect(await screen.findByText('Lien copié.')).toBeInTheDocument()
  expect(writeText).toHaveBeenCalledWith(`${location.origin}/join?code=ABCD2345`)
})

test('the join link: the code from the query, normalized; a bad one is explained', async () => {
  fakeApi()
  const { unmount } = renderApp('/join?code=abcd2345')
  expect(await screen.findByTestId('join-code')).toHaveTextContent('ABCD2345')
  unmount()
  renderApp('/join?code=O0O0')
  expect(await screen.findByTestId('join-subtitle')).toHaveTextContent('Saisissez le code')
  expect(screen.queryByTestId('join-code')).not.toBeInTheDocument()
})

const SUMMARY: ClassesSummary = {
  server_time: '2026-11-19T09:00:00Z',
  week: { starts_at: '2026-11-15T23:00:00Z', ends_at: '2026-11-22T23:00:00Z' },
  kpis: { active_classes: 2, archived_classes: 1, students: 60, to_grade: 11, sessions_week: 5, sessions_remaining: 2 },
  semesters: [{ id: 's1', label: 'S1', year_label: '2025-2026', starts_on: '2025-09-01', active: 2, archived: 1 }],
  classes: [
    {
      id: 'a', students: 38, pending_requests: 3, to_grade: 11,
      today_session: { id: 'x1', status: 'closed', starts_at: '2026-11-19T07:30:00Z', ends_at: '2026-11-19T09:30:00Z', room: 'RC3' },
      next_session: { id: 'x2', status: 'planned', starts_at: '2026-11-20T07:30:00Z', ends_at: '2026-11-20T09:30:00Z', room: null },
    },
    { id: 'b', students: 22, pending_requests: 0, to_grade: 0, today_session: null, next_session: null },
  ],
  truncated: false,
}

test('the classes list shows the KPIs, each class card with its figures and the archived section', async () => {
  classesBackend([cls({ id: 'a', title: 'GI2' }), cls({ id: 'b', title: 'GI1' }), cls({ id: 'z', title: 'Old', archived_at: '2026-11-05T10:00:00Z' })], { summary: SUMMARY })
  const { container } = renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-kpi-students-value')).toHaveTextContent('60')
  expect(screen.getByTestId('classes-kpi-to-grade-value')).toHaveTextContent('11')
  expect(screen.getByTestId('classes-kpi-sessions-note')).toHaveTextContent('dont 2 restantes')
  expect(screen.getByTestId('classes-students-a')).toHaveTextContent('38 étudiants')
  expect(screen.getByTestId('classes-to-grade-a')).toHaveTextContent('11 copies à noter')
  expect(screen.getByTestId('classes-pending-a')).toHaveTextContent('3 demandes')
  expect(screen.getByTestId('classes-today-a')).toHaveTextContent('RC3')
  expect(screen.getByTestId('classes-today-a')).toHaveTextContent('terminée')
  expect(screen.getByTestId('classes-next-a')).toHaveTextContent('Prochaine')
  expect(screen.getByTestId('classes-up-to-date-b')).toBeInTheDocument()
  expect(screen.queryByTestId('classes-today-b')).not.toBeInTheDocument()
  expect(screen.queryByTestId('classes-truncated')).not.toBeInTheDocument()
  expect(within(screen.getByTestId('classes-archived-section')).getByTestId('classes-link-z')).toHaveTextContent('Old')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(document.body)
  fireEvent.click(screen.getByTestId('classes-filter-archived'))
  expect(screen.queryByTestId('classes-link-a')).not.toBeInTheDocument()
  expect(screen.getByTestId('classes-link-z')).toBeInTheDocument()
})

test('without a summary the list still shows the classes', async () => {
  classesBackend([cls({ id: 'a', title: 'GI2' })], { summary: null })
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-link-a')).toHaveTextContent('GI2')
  expect(screen.queryByTestId('classes-kpis')).not.toBeInTheDocument()
  expect(screen.queryByTestId('classes-students-a')).not.toBeInTheDocument()
})

test('a truncated summary says so', async () => {
  classesBackend([cls({ id: 'a', title: 'GI2' })], { summary: { ...SUMMARY, truncated: true } })
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-truncated')).toBeInTheDocument()
})

test('the semester filter narrows the cards', async () => {
  classesBackend([cls({ id: 'a', title: 'GI2' }), cls({ id: 'b', title: 'GI1', semester_id: 's9' })], { summary: { ...SUMMARY, semesters: [...SUMMARY.semesters, { id: 's9', label: 'S2', year_label: '2025-2026', starts_on: '2026-02-01', active: 1, archived: 0 }] } })
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-link-b')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('classes-filter-semester'), { target: { value: 's1' } })
  expect(screen.queryByTestId('classes-link-b')).not.toBeInTheDocument()
  expect(screen.getByTestId('classes-link-a')).toBeInTheDocument()
})

test('reusing an archived class sends a title and a semester, then opens the new class', async () => {
  const { reuses } = classesBackend([cls({ id: 'z', title: 'Old', archived_at: '2026-11-05T10:00:00Z' })], { summary: SUMMARY })
  renderApp('/workspace/org-a')
  fireEvent.click(await screen.findByTestId('classes-reuse-z'))
  expect(await screen.findByTestId('class-reuse-name')).toHaveValue('Old')
  expect(screen.getByTestId('class-reuse-submit')).toBeDisabled()
  fireEvent.change(screen.getByTestId('class-reuse-name'), { target: { value: 'Old 2027' } })
  await waitFor(() => expect(screen.getByTestId('class-reuse-semester-option-s1')).toBeInTheDocument())
  fireEvent.change(screen.getByTestId('class-reuse-semester'), { target: { value: 's1' } })
  fireEvent.click(screen.getByTestId('class-reuse-submit'))
  await waitFor(() => expect(reuses).toEqual([{ id: 'z', body: { title: 'Old 2027', semester_id: 's1' } }]))
  expect(await screen.findByTestId('class-header-course')).toBeInTheDocument()
})

test('a refused reuse shows its error and keeps the dialog', async () => {
  classesBackend([cls({ id: 'z', title: 'Old', archived_at: '2026-11-05T10:00:00Z' })], { summary: SUMMARY, reuseStatus: 409 })
  renderApp('/workspace/org-a')
  fireEvent.click(await screen.findByTestId('classes-reuse-z'))
  await waitFor(() => expect(screen.getByTestId('class-reuse-semester-option-s1')).toBeInTheDocument())
  fireEvent.change(screen.getByTestId('class-reuse-semester'), { target: { value: 's1' } })
  fireEvent.click(screen.getByTestId('class-reuse-submit'))
  expect(await screen.findByTestId('class-reuse-error')).toBeInTheDocument()
  expect(screen.getByTestId('class-reuse-form')).toBeInTheDocument()
})
