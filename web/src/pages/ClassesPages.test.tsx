import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { SchoolClass } from '../workspace/classes-api'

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
  created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z', ...over,
})

function classesBackend(initial: SchoolClass[], { courses = COURSES } = {}) {
  const classes = structuredClone(initial)
  const bodies: unknown[] = []
  let n = 0
  const id = (url: URL) => url.pathname.split('/')[3]!
  const api = fakeApi({
    account: PROF,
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
  return { ...api, classes, bodies }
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

test('the class page: tabs in the URL, settings saved in place, a new join code', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  const { app, container } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('class-header')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('class-header-description')).toHaveTextContent('Algorithmique · S1')
  const tabs = within(screen.getByTestId('class-tabs')).getAllByRole('tab')
  expect(tabs.map((t) => t.textContent)).toEqual(['Aperçu', 'Étudiants', 'Présence', 'Supports', 'Quiz', 'Devoirs', 'TP', 'Notes'])
  expect(screen.getByTestId('class-join-code')).toHaveTextContent('ABCD2345')
  expect(screen.getByTestId('class-join-state')).toHaveTextContent('avec validation')
  // The join QR code: the join link with the code built in (lazy chunk).
  expect(await screen.findByTestId('class-join-qr')).toHaveAttribute('data-value', `${location.origin}/join?code=ABCD2345`)
  await screen.findByTestId('class-course-option-algo')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Settings: saved on this page (owner rule).
  expect(screen.getByTestId('class-save')).toBeDisabled()
  fireEvent.click(screen.getByTestId('class-join-auto-approve'))
  fireEvent.change(screen.getByTestId('class-qr-step-seconds'), { target: { value: '30' } })
  fireEvent.click(screen.getByTestId('class-save'))
  expect(await screen.findByText('Classe enregistrée.')).toBeInTheDocument()
  expect(screen.getByTestId('class-join-state')).toHaveTextContent('sans validation')
  expect(JSON.parse(String(calls('PUT /app/classes/k')[0]![1]!.body))).toMatchObject({ join_auto_approve: true, qr_step_seconds: 30 })
  expect(app.router.state.location.pathname).toBe('/workspace/org-a/classes/k')

  // A new join code, after a confirmation.
  fireEvent.click(screen.getByTestId('class-join-regenerate'))
  fireEvent.click(await screen.findByTestId('class-join-confirm-submit'))
  expect(await screen.findByText("Nouveau code créé ; l'ancien ne fonctionne plus.")).toBeInTheDocument()
  expect(screen.getByTestId('class-join-code')).toHaveTextContent('NEWCQDE9')

  // Tabs: the URL keeps the tab (the Quizzes tab is M3-T05's: QuizBuilder.test.tsx).
  fireEvent.click(screen.getByTestId('class-tabs-tab-quizzes'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({ tab: 'quizzes' }))
  expect(screen.getByTestId('class-tabs-panel-quizzes')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-tabs-tab-overview'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({}))
})

test('archiving (after a confirmation) shows the read-only banner and the purge date; unarchiving restores', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3 Info' })])
  const { container } = renderApp('/workspace/org-a/classes/k')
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

test('the classes list marks an archived class', async () => {
  classesBackend([cls({ id: 'k', title: 'L3 Info', archived_at: '2026-11-05T10:00:00Z' }), cls({ id: 'j', title: 'L2' })])
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('classes-archived-k')).toHaveTextContent('Archivée')
  expect(screen.queryByTestId('classes-archived-j')).not.toBeInTheDocument()
})

test('an archived class takes no save nor new code; an unknown class is not found', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3', archived_at: '2026-10-30T12:00:00Z' })])
  const { unmount } = renderApp('/workspace/org-a/classes/k?tab=overview')
  fireEvent.change(await screen.findByTestId('class-title'), { target: { value: 'L3 bis' } })
  expect(screen.getByTestId('class-save')).toBeDisabled()
  fireEvent.submit(screen.getByTestId('class-form'))
  expect(screen.getByTestId('class-join-regenerate')).toBeDisabled()
  expect(calls('PUT /app/classes/k')).toHaveLength(0)
  unmount()

  renderApp('/workspace/org-a/classes/nope')
  expect(await screen.findByTestId('class-missing')).toBeInTheDocument()
})

test('an emptied number field is an error, not a silent 0', async () => {
  const { calls } = classesBackend([cls({ id: 'k', title: 'L3' })])
  renderApp('/workspace/org-a/classes/k')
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
  fireEvent.click(screen.getByTestId('class-join-copy-link'))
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
