import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { vi } from 'vitest'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Annotation, AssignmentGradeInput, GradingRow } from '../workspace/assignments-api'
import type { PdfPaneProps } from '../workspace/PdfPane'
import type { AttachedRubric } from '../workspace/rubrics-api'

// The speed grader of an assignment (M5-T04b): the queue, the keyboard, the
// rubric or points, the comment, saved as it goes, "to grade only".

// pdf.js needs a canvas and a worker: the viewer's page is a stand-in that reports 3 pages and lets a test click, drag or open a marker.
vi.mock('../workspace/PdfPane', async () => {
  const { useEffect } = await import('react')
  return {
    default: function PdfPaneStub(p: PdfPaneProps) {
      // eslint-disable-next-line react-hooks/exhaustive-deps -- once per document, as the real page does
      useEffect(() => p.onPages(3), [p.url])
      return (
        <div data-testid={p.testId} data-page={p.page} data-zoom={p.zoom} data-draft={p.draft ? JSON.stringify(p.draft) : ''}>
          <button type="button" data-testid={`${p.testId}-click`} onClick={() => p.onAnchor({ x: 0.25, y: 0.5, w: 0, h: 0 })} />
          <button type="button" data-testid={`${p.testId}-drag`} onClick={() => p.onAnchor({ x: 0.1, y: 0.2, w: 0.3, h: 0.1 })} />
          {p.markers.map((m) => (
            <button key={m.id} type="button" data-testid={`${p.testId}-marker-${m.id}`} aria-label={m.label} onClick={() => p.onMarker(m.id)} />
          ))}
        </div>
      )
    },
  }
})

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const RUBRIC: AttachedRubric = {
  source_id: 'r1', source_rev: 1, title: 'Rapport', description: '', total_points: 20, attached_at: '2026-04-06T09:00:00.123Z', source: 'same',
  criteria: [
    { id: 'c1', title: 'Fond', description: '', levels: [{ id: 'l1', title: 'Faible', description: '', points: 0 }, { id: 'l2', title: 'Bien', description: 'Clair.', points: 4 }, { id: 'l3', title: 'Très bien', description: '', points: 8 }] },
    { id: 'c2', title: 'Forme', description: '', levels: [{ id: 'l4', title: 'Faible', description: '', points: 0 }, { id: 'l5', title: 'Bien', description: '', points: 6 }, { id: 'l6', title: 'Excellent', description: '', points: 12 }] },
  ],
}
const row = (id: string, name: string, over: Partial<GradingRow> = {}): GradingRow => ({
  member_id: id, name, submission: { id: `sub-${id}`, rev: 2, text_md: `Rendu de **${name}**`, files: [], updated_at: '2026-04-05T10:00:00Z' }, extension_until: null,
  value: null, graded_at: null, override: null, comment: '', rubric_scores: null, feedback_at: null, ungraded: true, ...over,
})
const THREE = () => [row('m1', 'Amal'), row('m2', 'Bilal'), row('m3', 'Chama')]
const PUT = (m: string) => `PUT /app/classes/k/assignments/a1/grades/${m}`
const GRADE = '/workspace/org-a/classes/k/assignments/a1/grade'

interface Opts {
  rubric?: AttachedRubric | null
  max?: number
  archived?: boolean
  closesAt?: string | null
  /** A refusal, or a wait, before the fake server stores the grade. */
  onPut?: (memberId: string, body: AssignmentGradeInput) => Response | Promise<void> | undefined
  /** More routes (a submission's versions and annotations). */
  routes?: NonNullable<Parameters<typeof fakeApi>[0]>['routes']
}

function backend(rows: GradingRow[], opts: Opts = {}) {
  const max = opts.max ?? 20
  let rubric = opts.rubric ?? null
  const api = fakeApi({
    account: PROF,
    routes: {
      ...opts.routes,
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: opts.archived ? '2026-04-06T08:00:00Z' : null } }),
      'GET /app/classes/k/assignments/a1/grading': () =>
        json(200, { assignment: { id: 'a1', title: 'Rapport de TP', state: 'open', max_points: max, closes_at: opts.closesAt ?? null }, rubric, students: rows, ungraded: rows.filter((r) => r.ungraded).length }),
      'PUT /app/classes/k/assignments/a1/grades/*': async (init, url) => {
        const id = url.pathname.split('/').pop()!
        const body = JSON.parse(String(init!.body)) as AssignmentGradeInput
        const hook = await opts.onPut?.(id, body)
        if (hook) return hook
        const r = rows.find((x) => x.member_id === id)
        if (!r) return apiError(404, 'not_found')
        let value: number | null = null
        if (body.rubric_scores) value = Math.min(max, body.rubric_scores.criteria.reduce((t, c) => t + (c.points ?? rubric!.criteria.flatMap((x) => x.levels).find((l) => l.id === c.level_id)!.points), 0))
        else if (body.points !== undefined && body.points !== null) value = body.points
        Object.assign(r, { value, rubric_scores: body.rubric_scores ?? null, comment: body.comment.trim(), ungraded: r.submission !== null && value === null })
        return json(200, { student: { ...r }, ungraded: rows.filter((x) => x.ungraded).length })
      },
    },
  })
  const bodies = (m: string) => api.calls(PUT(m)).map((c) => JSON.parse(String(c[1]!.body)) as AssignmentGradeInput)
  return { ...api, bodies, setRubric: (r: AttachedRubric | null) => (rubric = r) }
}

const key = (k: string) => fireEvent.keyDown(document.body, { key: k })

test('the queue: the students in order, the work rendered, next and previous by j and k, the student kept in the URL', async () => {
  const rows = THREE()
  rows[0]!.submission!.files = [{ id: 'f1', name: 'rapport.pdf', size: 2048, mime: 'application/pdf', url: '/files/f1' }, { id: 'f2', name: 'schema.png', size: 1024, mime: 'image/png', url: '/files/f2' }]
  rows[1] = row('m2', 'Bilal', { submission: null, ungraded: false, extension_until: '2026-05-01T10:00:00Z' })
  rows[0]!.submission!.updated_at = '2026-04-07T10:00:00Z'
  backend(rows, { closesAt: '2026-04-06T10:00:00Z' })
  const r = renderApp(GRADE)
  expect(await screen.findByTestId('grader-name')).toHaveTextContent('Amal')
  expect(screen.getByTestId('grader-header')).toHaveTextContent('Noter : Rapport de TP')
  expect(screen.getByTestId('grader-header')).toHaveTextContent('2 rendus à noter')
  expect(screen.getByTestId('grader-position')).toHaveTextContent('1 / 3')
  expect(screen.getByTestId('grader-student-m1')).toHaveAttribute('aria-current', 'true')
  expect(screen.getByTestId('grader-student-m1-state')).toHaveTextContent('À noter')
  expect(screen.getByTestId('grader-student-m2-state')).toHaveTextContent('Non rendu')
  expect(screen.getByTestId('grader-student-m2-extension')).toHaveTextContent('Prolongé')
  // The work: when (late), the text as Markdown, the files (an image shown in place).
  expect(screen.getByTestId('grader-late')).toBeInTheDocument()
  expect(screen.getByTestId('grader-submitted')).toHaveTextContent('version 2')
  await waitFor(() => expect(screen.getByTestId('grader-text').querySelector('strong')).toHaveTextContent('Amal'))
  expect(screen.getByTestId('grader-file-f1')).toHaveAttribute('href', '/files/f1')
  expect(screen.queryByTestId('grader-file-f1-preview')).toBeNull()
  expect(screen.getByTestId('grader-file-f2-preview')).toHaveAttribute('src', '/files/f2')
  // Its box is reserved before it loads (M8-T08).
  expect(screen.getByTestId('grader-file-f2-preview')).toHaveAttribute('width', '480')
  expect(screen.getByTestId('grader-file-f2-preview')).toHaveAttribute('height', '320')
  expect(screen.getByTestId('grader-file-f2-preview')).toHaveAttribute('decoding', 'async')
  expect(screen.getByTestId('grader-prev')).toBeDisabled()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  // j: the next student (no work); k back; the buttons too.
  key('j')
  expect(await screen.findByTestId('grader-none')).toHaveTextContent('Aucun rendu')
  expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal')
  expect(r.app.router.state.location.search).toEqual({ student: 'm2' })
  expect(screen.getByTestId('grader-announce')).toHaveTextContent('Bilal, 2 sur 3')
  expectEveryElementHasTestId(r.container)
  key('k')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal'))
  fireEvent.click(screen.getByTestId('grader-student-m3'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Chama'))
  expect(screen.getByTestId('grader-next')).toBeDisabled()
  // The help.
  key('?')
  expect(await screen.findByTestId('grader-shortcuts')).toHaveTextContent('Étudiant suivant')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('a reload keeps the place: the student and the filter come from the URL', async () => {
  backend(THREE())
  renderApp(`${GRADE}?student=m2&ungraded=true`)
  expect(await screen.findByTestId('grader-name')).toHaveTextContent('Bilal')
  expect(screen.getByTestId('grader-filter')).toBeChecked()
})

test('the rubric from the keyboard: digits score each criterion in turn; saved once complete; the total and the count follow', async () => {
  const { calls, bodies } = backend(THREE(), { rubric: RUBRIC })
  const r = renderApp(GRADE)
  expect(await screen.findByTestId('grader-c0-title')).toHaveTextContent('Fond')
  expect(screen.getByTestId('grader-c0')).toHaveAttribute('aria-current', 'step')
  expect(screen.getByTestId('grader-total')).toHaveTextContent('Total : — / 20')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  key('3')
  // One criterion of two: shown, not sent.
  expect(await screen.findByTestId('grader-incomplete')).toBeInTheDocument()
  expect(screen.getByTestId('grader-c0-l2')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId('grader-c1')).toHaveAttribute('aria-current', 'step')
  expect(screen.getByTestId('grader-total')).toHaveTextContent('Total : 8 / 20')
  expect(screen.getByTestId('grader-status')).toHaveTextContent('Grille incomplète')
  expect(calls(PUT('m1'))).toHaveLength(0)
  // A digit past the criterion's levels does nothing.
  key('7')
  expect(screen.getByTestId('grader-progress')).toHaveTextContent('1 / 2 critères')
  key('2')
  await waitFor(() => expect(screen.getByTestId('grader-status')).toHaveTextContent('Enregistré'))
  expect(bodies('m1')).toEqual([
    { comment: '', rubric_scores: { source_id: 'r1', attached_at: '2026-04-06T09:00:00.123Z', criteria: [{ criterion_id: 'c1', level_id: 'l3', points: null, comment: '' }, { criterion_id: 'c2', level_id: 'l5', points: null, comment: '' }] } },
  ])
  expect(screen.getByTestId('grader-total')).toHaveTextContent('Total : 14 / 20')
  expect(screen.getByTestId('grader-stored')).toHaveTextContent('Note enregistrée : 14 / 20')
  expect(screen.getByTestId('grader-student-m1-state')).toHaveTextContent('Noté')
  expect(screen.getByTestId('grader-header')).toHaveTextContent('2 rendus à noter')
  expectEveryElementHasTestId(r.container)
  // An override and a criterion's comment: sent when the field is left.
  fireEvent.change(screen.getByTestId('grader-c0-override'), { target: { value: '7,5' } })
  fireEvent.change(screen.getByTestId('grader-c0-note'), { target: { value: 'Presque' } })
  fireEvent.blur(screen.getByTestId('grader-c0-note'))
  await waitFor(() => expect(bodies('m1')).toHaveLength(2))
  expect(bodies('m1')[1]!.rubric_scores!.criteria[0]).toEqual({ criterion_id: 'c1', level_id: 'l3', points: 7.5, comment: 'Presque' })
  await waitFor(() => expect(screen.getByTestId('grader-stored')).toHaveTextContent('Note enregistrée : 13,5 / 20'))
  // An override over the criterion's most: said, not sent, and moving on is refused.
  fireEvent.change(screen.getByTestId('grader-c0-override'), { target: { value: '9' } })
  fireEvent.blur(screen.getByTestId('grader-c0-override'))
  expect(await screen.findByTestId('grader-c0-override-error')).toBeInTheDocument()
  key('j')
  expect(await screen.findByTestId('grader-blocked')).toBeInTheDocument()
  expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal')
  expect(bodies('m1')).toHaveLength(2)
  expectEveryElementHasTestId(r.container)
})

test('a rubric above the points says the total is capped', async () => {
  const { bodies } = backend(THREE(), { rubric: RUBRIC, max: 10 })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  key('3')
  key('3')
  expect(await screen.findByTestId('grader-capped')).toHaveTextContent('Plafonnée à 10 (la grille donne 20).')
  expect(screen.getByTestId('grader-total')).toHaveTextContent('Total : 10 / 10')
  await waitFor(() => expect(bodies('m1')).toHaveLength(1))
  await waitFor(() => expect(screen.getByTestId('grader-stored')).toHaveTextContent('10 / 10'))
})

test('points without a rubric: g goes to the field, Enter saves, an entry that is no grade is said and holds the page', async () => {
  const { bodies } = backend(THREE())
  const r = renderApp(GRADE)
  const input = await screen.findByTestId('grader-points')
  expect(screen.queryByTestId('grader-mode')).toBeNull()
  key('g')
  expect(input).toHaveFocus()
  // Typing in a field never triggers a shortcut.
  fireEvent.keyDown(input, { key: 'j' })
  expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal')
  fireEvent.change(input, { target: { value: '25' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(await screen.findByTestId('grader-points-error')).toBeInTheDocument()
  expect(input).toHaveAttribute('aria-invalid', 'true')
  fireEvent.click(screen.getByTestId('grader-next'))
  expect(await screen.findByTestId('grader-blocked')).toBeInTheDocument()
  expect(bodies('m1')).toHaveLength(0)
  expectEveryElementHasTestId(r.container)
  fireEvent.change(input, { target: { value: '12,5' } })
  fireEvent.keyDown(input, { key: 'Enter' })
  await waitFor(() => expect(bodies('m1')).toEqual([{ points: 12.5, comment: '' }]))
  await waitFor(() => expect(screen.getByTestId('grader-status')).toHaveTextContent('Enregistré'))
  // Escape leaves the field: the shortcuts work again.
  input.focus()
  fireEvent.keyDown(input, { key: 'Escape' })
  expect(input).not.toHaveFocus()
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(screen.queryByTestId('grader-blocked')).toBeNull()
  // Emptied: the cell is cleared.
  key('k')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal'))
  fireEvent.change(screen.getByTestId('grader-points'), { target: { value: '' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  await waitFor(() => expect(bodies('m1')).toEqual([{ points: 12.5, comment: '' }, { comment: '' }]))
})

test('a rubric attached: plain points are taken too, and a plain grade opens in points mode', async () => {
  const rows = THREE()
  rows[1] = row('m2', 'Bilal', { value: 11, ungraded: false })
  const { bodies } = backend(rows, { rubric: RUBRIC })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  fireEvent.click(screen.getByTestId('grader-mode-points'))
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '15' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  await waitFor(() => expect(bodies('m1')).toEqual([{ points: 15, comment: '' }]))
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(screen.getByTestId('grader-points')).toHaveValue('11')
  expect(screen.getByTestId('grader-mode-points')).toHaveAttribute('aria-pressed', 'true')
})

test('once saved, switching the mode alone sends nothing: the scores stay; points mode shows the stored grade, not an older entry', async () => {
  const { bodies } = backend(THREE(), { rubric: RUBRIC })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  // An older plain grade, then the rubric over it.
  fireEvent.click(screen.getByTestId('grader-mode-points'))
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '15' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  await waitFor(() => expect(screen.getByTestId('grader-stored')).toHaveTextContent('15 / 20'))
  fireEvent.click(screen.getByTestId('grader-mode-rubric'))
  await screen.findByTestId('grader-c0')
  expect(screen.queryByTestId('grader-incomplete')).toBeNull()
  key('3')
  key('2')
  await waitFor(() => expect(screen.getByTestId('grader-stored')).toHaveTextContent('14 / 20'))
  expect(bodies('m1')).toHaveLength(2)
  // "Des points" alone: the stored 14 (not the 15 typed before), nothing pending, nothing sent on moving on.
  fireEvent.click(screen.getByTestId('grader-mode-points'))
  expect(await screen.findByTestId('grader-points')).toHaveValue('14')
  expect(screen.getByTestId('grader-status')).not.toHaveTextContent('Modifications en attente')
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(screen.queryByTestId('grader-student-m1-mark')).toBeNull()
  key('k')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal'))
  // A comment alone keeps the scores.
  fireEvent.change(screen.getByTestId('grader-comment'), { target: { value: 'Vu' } })
  fireEvent.blur(screen.getByTestId('grader-comment'))
  await waitFor(() => expect(bodies('m1')).toHaveLength(3))
  expect(bodies('m1')[2]).toMatchObject({ comment: 'Vu', rubric_scores: { criteria: [{ level_id: 'l3' }, { level_id: 'l5' }] } })
  expect(bodies('m1')[2]).not.toHaveProperty('points')
})

test('a grade typed elsewhere after a save here: the queue read again shows it, and the older choice is not sent again', async () => {
  const rows = THREE()
  const { bodies } = backend(rows, { rubric: RUBRIC })
  const r = renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  key('3')
  key('2')
  await waitFor(() => expect(screen.getByTestId('grader-stored')).toHaveTextContent('14 / 20'))
  // The gradebook: 16 typed over the cell (the scores dropped).
  Object.assign(rows[0]!, { value: 16, rubric_scores: null })
  await r.app.queryClient.invalidateQueries()
  await waitFor(() => expect(screen.getByTestId('grader-stored')).toHaveTextContent('16 / 20'))
  expect(screen.getByTestId('grader-c0-l2')).toHaveAttribute('aria-pressed', 'false')
  expect(screen.queryByTestId('grader-student-m1-mark')).toBeNull()
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(bodies('m1')).toHaveLength(1)
  expect(rows[0]!.value).toBe(16)
})

test('the shortcuts follow the keyboard: AZERTY digits unshifted, an Arabic layout’s letters', async () => {
  const { bodies } = backend(THREE(), { rubric: RUBRIC })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  fireEvent.keyDown(document.body, { key: '"', code: 'Digit3' })
  fireEvent.keyDown(document.body, { key: 'é', code: 'Digit2' })
  await waitFor(() => expect(bodies('m1')).toHaveLength(1))
  expect(bodies('m1')[0]!.rubric_scores!.criteria.map((c) => c.level_id)).toEqual(['l3', 'l5'])
  fireEvent.keyDown(document.body, { key: 'ت', code: 'KeyJ' })
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  fireEvent.keyDown(document.body, { key: 'ن', code: 'KeyK' })
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal'))
})

test('work handed in within the student’s extension is not late; after it, it is', async () => {
  const sub = (at: string) => ({ id: 's', rev: 1, text_md: 'x', files: [], updated_at: at })
  backend([row('m1', 'Amal', { extension_until: '2026-04-10T10:00:00Z', submission: sub('2026-04-08T10:00:00Z') }), row('m2', 'Bilal', { extension_until: '2026-04-10T10:00:00Z', submission: sub('2026-04-11T10:00:00Z') })], { closesAt: '2026-04-06T10:00:00Z' })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-extension')).toBeInTheDocument()
  expect(screen.queryByTestId('grader-late')).toBeNull()
  key('j')
  expect(await screen.findByTestId('grader-late')).toBeInTheDocument()
})

test('leaving while a save is on its way does not ask: the save is sent and finishes', async () => {
  let release: (() => void) | undefined
  const { bodies } = backend(THREE(), { onPut: () => new Promise<void>((ok) => (release = ok)) })
  const r = renderApp(GRADE)
  fireEvent.change(await screen.findByTestId('grader-comment'), { target: { value: 'Bon' } })
  // The comment's delay is not over: leaving sends it.
  fireEvent.click(screen.getByTestId('grader-back'))
  await waitFor(() => expect(r.app.router.state.location.pathname).toBe('/workspace/org-a/classes/k/assignments/a1'))
  expect(screen.queryByTestId('grader-leave-message')).toBeNull()
  await waitFor(() => expect(bodies('m1')).toEqual([{ comment: 'Bon' }]))
  release!()
})

test('a failed save still asks before leaving', async () => {
  backend(THREE(), { onPut: () => apiError(500, 'internal') })
  renderApp(GRADE)
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '9' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  await screen.findByTestId('grader-error')
  fireEvent.click(screen.getByTestId('grader-back'))
  expect(await screen.findByTestId('grader-leave-message')).toBeInTheDocument()
})

test('the class still loading: nothing is typed, and the page does not say archived; a class that fails to load says so', async () => {
  let answer: ((r: Response) => void) | undefined
  const api = backend(THREE())
  const real = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation((input, init) => (String(input).endsWith('/app/classes/k') ? new Promise<Response>((ok) => (answer = ok)) : real(input, init)))
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-points')).toBeDisabled()
  expect(screen.queryByTestId('grader-readonly')).toBeNull()
  answer!(apiError(500, 'internal'))
  expect(await screen.findByTestId('grader-class-error')).toBeInTheDocument()
})

test('moving on never waits for a save nor drops one: the comment typed is sent, a slow save finishes, what was typed meanwhile follows', async () => {
  let release: (() => void) | undefined
  const { bodies } = backend(THREE(), {
    onPut: (m, body) => (m === 'm1' && body.comment === 'Bon' ? new Promise<void>((ok) => (release = ok)) : undefined),
  })
  renderApp(GRADE)
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '14' } })
  fireEvent.change(screen.getByTestId('grader-comment'), { target: { value: 'Bon' } })
  // Next at once (no blur, the comment's delay not over): the save leaves, the page moves.
  fireEvent.click(screen.getByTestId('grader-next'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  await waitFor(() => expect(bodies('m1')).toEqual([{ points: 14, comment: 'Bon' }]))
  expect(screen.getByTestId('grader-student-m1-mark')).toHaveTextContent('Enregistrement…')
  // Back while it is in flight; more is typed: sent after the first, in order.
  fireEvent.click(screen.getByTestId('grader-prev'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Amal'))
  expect(screen.getByTestId('grader-points')).toHaveValue('14')
  expect(screen.getByTestId('grader-comment')).toHaveValue('Bon')
  fireEvent.change(screen.getByTestId('grader-comment'), { target: { value: 'Bon travail' } })
  fireEvent.blur(screen.getByTestId('grader-comment'))
  expect(bodies('m1')).toHaveLength(1)
  release!()
  await waitFor(() => expect(bodies('m1')).toEqual([{ points: 14, comment: 'Bon' }, { points: 14, comment: 'Bon travail' }]))
  await waitFor(() => expect(screen.getByTestId('grader-status')).toHaveTextContent('Enregistré'))
  expect(screen.getByTestId('grader-stored')).toHaveTextContent('14 / 20')
})

test('a comment is saved a moment after the last keystroke, without leaving the field', async () => {
  const { bodies } = backend(THREE())
  renderApp(GRADE)
  fireEvent.change(await screen.findByTestId('grader-comment'), { target: { value: 'À revoir' } })
  expect(screen.getByTestId('grader-status')).toHaveTextContent('Modifications en attente')
  await waitFor(() => expect(bodies('m1')).toEqual([{ comment: 'À revoir' }]), { timeout: 3000 })
})

test('a save that failed for a student left behind is said, with a way back and a retry', async () => {
  let fail = true
  const { bodies } = backend(THREE(), { onPut: (m) => (m === 'm1' && fail ? apiError(500, 'internal') : undefined) })
  const r = renderApp(GRADE)
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '9' } })
  fireEvent.click(screen.getByTestId('grader-next'))
  expect(await screen.findByTestId('grader-failed-message')).toHaveTextContent('La note de Amal n’a pas été enregistrée')
  expect(screen.getByTestId('grader-student-m1-mark')).toHaveTextContent('Échec de l’enregistrement')
  expectEveryElementHasTestId(r.container)
  fail = false
  fireEvent.click(screen.getByTestId('grader-failed-retry'))
  await waitFor(() => expect(bodies('m1')).toHaveLength(2))
  await waitFor(() => expect(screen.queryByTestId('grader-failed')).toBeNull())
  expect(screen.getByTestId('grader-student-m1-state')).toHaveTextContent('Noté')
  // On the student's own page the error and its retry are in the panel.
  fail = true
  fireEvent.click(screen.getByTestId('grader-prev'))
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '10' } })
  fireEvent.blur(screen.getByTestId('grader-points'))
  expect(await screen.findByTestId('grader-error')).toBeInTheDocument()
  expect(screen.queryByTestId('grader-failed')).toBeNull()
  fail = false
  fireEvent.click(screen.getByTestId('grader-retry'))
  await waitFor(() => expect(screen.getByTestId('grader-stored')).toHaveTextContent('10 / 20'))
})

test('the rubric replaced meanwhile: the refusal is said and the queue read again', async () => {
  const api = backend(THREE(), { rubric: RUBRIC, onPut: () => apiError(409, 'rubric_changed') })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  api.setRubric({ ...RUBRIC, attached_at: '2026-04-07T09:00:00.000Z', criteria: [{ id: 'c9', title: 'Tout', description: '', levels: [{ id: 'l9', title: 'Bien', description: '', points: 20 }] }] })
  key('1')
  key('1')
  expect(await screen.findByTestId('grader-rubric-changed')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('grader-c0-title')).toHaveTextContent('Tout'))
  expect(screen.queryByTestId('grader-c1')).toBeNull()
  expect(screen.getByTestId('grader-error')).toHaveTextContent('La grille de ce devoir a changé')
})

test('"to grade only": the students waiting, the one just graded staying reachable; all graded says so', async () => {
  const rows = [row('m1', 'Amal', { value: 12, ungraded: false }), row('m2', 'Bilal'), row('m3', 'Chama', { submission: null, ungraded: false }), row('m4', 'Driss')]
  backend(rows)
  const r = renderApp(GRADE)
  await screen.findByTestId('grader-name')
  fireEvent.click(screen.getByTestId('grader-filter'))
  await waitFor(() => expect(screen.queryByTestId('grader-student-m3')).toBeNull())
  expect(r.app.router.state.location.search).toMatchObject({ ungraded: true })
  // The student shown stays listed; then only those to grade.
  expect(screen.getByTestId('grader-student-m1')).toBeInTheDocument()
  expect(screen.getByTestId('grader-position')).toHaveTextContent('1 / 3')
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  fireEvent.change(screen.getByTestId('grader-points'), { target: { value: '16' } })
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Driss'))
  await waitFor(() => expect(screen.getByTestId('grader-student-m2-state')).toHaveTextContent('Noté'))
  // Previous reaches the one just graded.
  key('k')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  expect(screen.getByTestId('grader-points')).toHaveValue('16')
  expectEveryElementHasTestId(r.container)
})

test('"to grade only" with nothing left to grade', async () => {
  backend([row('m1', 'Amal', { value: 12, ungraded: false })])
  const r = renderApp(`${GRADE}?ungraded=true`)
  expect(await screen.findByTestId('grader-filter-empty')).toHaveTextContent('Tout est noté.')
  expectEveryElementHasTestId(r.container)
})

test('an overridden or excused cell is shown and locked, with the way to the gradebook; an archived class is read only', async () => {
  const rows = [row('m1', 'Amal', { value: 12, override: { value: 15, excused: false }, ungraded: false }), row('m2', 'Bilal', { override: { value: null, excused: true }, ungraded: false })]
  const { calls } = backend(rows, { rubric: RUBRIC })
  const r = renderApp(GRADE)
  expect(await screen.findByTestId('grader-overridden-text')).toHaveTextContent('Note modifiée dans le carnet de notes : 15 / 20')
  expect(screen.getByTestId('grader-overridden-link')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=grades')
  expect(screen.getByTestId('grader-student-m1-state')).toHaveTextContent('Note modifiée')
  // A plain grade under the override: points mode, locked.
  expect(screen.getByTestId('grader-points')).toBeDisabled()
  expect(screen.getByTestId('grader-mode-rubric')).toBeDisabled()
  expect(screen.getByTestId('grader-comment')).toBeDisabled()
  expect(screen.queryByTestId('grader-status')).toBeNull()
  expectEveryElementHasTestId(r.container)
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-overridden-text')).toHaveTextContent('Dispensé'))
  // No grade under the dispensation: the rubric, locked; a digit scores nothing.
  expect(screen.getByTestId('grader-c0-l0')).toBeDisabled()
  key('2')
  expect(screen.getByTestId('grader-c0-l1')).toHaveAttribute('aria-pressed', 'false')
  expect(calls(PUT('m1'))).toHaveLength(0)
  expect(calls(PUT('m2'))).toHaveLength(0)
})

test('an archived class: everything is read, nothing is typed', async () => {
  backend(THREE(), { archived: true })
  const r = renderApp(GRADE)
  expect(await screen.findByTestId('grader-readonly')).toBeInTheDocument()
  expect(screen.getByTestId('grader-points')).toBeDisabled()
  expect(screen.getByTestId('grader-comment')).toBeDisabled()
  expectEveryElementHasTestId(r.container)
})

test('another professor’s assignment is not found; a class without students says so', async () => {
  fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': () => json(200, ORGS), 'GET /app/classes/k': () => apiError(404, 'not_found') } })
  const r = renderApp(GRADE)
  expect(await screen.findByTestId('grader-missing')).toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  r.unmount()
  backend([])
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-empty')).toBeInTheDocument()
})

test('leaving the page with a grade not saved asks first', async () => {
  backend(THREE(), { rubric: RUBRIC })
  const r = renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  key('2')
  await screen.findByTestId('grader-incomplete')
  fireEvent.click(screen.getByTestId('grader-back'))
  expect(await screen.findByTestId('grader-leave-message')).toHaveTextContent('Des notes ne sont pas enregistrées')
  expect(r.app.router.state.location.pathname).toBe(GRADE)
  fireEvent.click(screen.getByTestId('grader-leave-submit'))
  await waitFor(() => expect(r.app.router.state.location.pathname).toBe('/workspace/org-a/classes/k/assignments/a1'))
})

test('sixty submissions graded from the keyboard alone, each one saved', async () => {
  const rows = Array.from({ length: 60 }, (_, i) => row(`m${String(i).padStart(2, '0')}`, `Étudiant ${String(i).padStart(2, '0')}`))
  const { calls } = backend(rows, { rubric: RUBRIC })
  renderApp(GRADE)
  await screen.findByTestId('grader-c0')
  for (let i = 0; i < 60; i++) {
    await waitFor(() => expect(screen.getByTestId('grader-position')).toHaveTextContent(`${i + 1} / 60`))
    key(String((i % 3) + 1))
    key('2')
    key('j')
  }
  await waitFor(() => expect(screen.getByTestId('grader-header')).toHaveTextContent('0 rendu à noter'))
  expect(calls('GET /app/classes/k/assignments/a1/grading')).toHaveLength(1)
  for (const r of rows) {
    expect(calls(PUT(r.member_id)), r.member_id).toHaveLength(1)
    expect(r.value).not.toBeNull()
  }
  expect(rows[0]!.value).toBe(6)
  expect(rows[2]!.value).toBe(14)
  expect(screen.queryByTestId('grader-failed')).toBeNull()
}, 30_000)

test('the grader keys exist in both languages', () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('grader.'))
  expect(keys(ar)).toEqual(keys(fr))
  expect(keys(fr).length).toBeGreaterThan(80)
})

const PDF = { id: 'f1', name: 'rapport.pdf', size: 2048, mime: 'application/pdf', url: '/files/f1' }
const NOTES = '/app/classes/k/assignments/a1/submissions/sub-m1/annotations'
const note = (id: string, page: number, body: string, over: Partial<Annotation> = {}): Annotation => ({ id, rev: 2, file_id: 'f1', page, x: 0.2, y: 0.3, w: 0, h: 0, body, created_at: '', updated_at: '', ...over })

test('the header counts the copies, the late badge says how late, the penalty of the class rule is on the grade', async () => {
  const rows = THREE()
  rows[0]!.late_minutes = 112
  rows[0]!.rule_penalty = 1
  rows[1]!.late_minutes = 30
  rows[1]!.rule_penalty = 2
  rows[1]!.late_penalty = 2
  rows[1]!.points_before = 15
  backend(rows)
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-copy')).toHaveTextContent('Copie 1 sur 3')
  expect(screen.getByTestId('grader-late')).toHaveTextContent('+1 h 52')
  // Not yet graded: what the rule will take.
  expect(screen.getByTestId('grader-penalty-preview')).toHaveTextContent('− 1 pt (règle de la classe)')
  key('j')
  expect(await screen.findByTestId('grader-penalty-applied')).toHaveTextContent('− 2 pt (règle de la classe)')
  expect(screen.getByTestId('grader-penalty-before')).toHaveTextContent('15')
  expect(screen.getByTestId('grader-late')).toHaveTextContent('+30 min')
  key('j')
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Chama'))
  expect(screen.queryByTestId('grader-penalty')).toBeNull()
})

test('"Enregistrer" stores the grade and "Enregistrer et copie suivante" moves on; the phone has its three segments', async () => {
  const api = backend(THREE())
  renderApp(GRADE)
  fireEvent.change(await screen.findByTestId('grader-points'), { target: { value: '12' } })
  fireEvent.click(screen.getByTestId('grader-save'))
  await waitFor(() => expect(api.bodies('m1')).toHaveLength(1))
  expect(api.bodies('m1')[0]).toMatchObject({ points: 12 })
  fireEvent.change(screen.getByTestId('grader-points'), { target: { value: '14' } })
  fireEvent.click(screen.getByTestId('grader-save-next'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Bilal'))
  await waitFor(() => expect(api.bodies('m1')).toHaveLength(2))
  // Segments: the copy shows first; Grille and Commentaire show the grade's parts (all stay in the page for the desktop).
  expect(screen.getByTestId('grader-copy-panel').className).not.toContain('max-md:hidden')
  expect(screen.getByTestId('grader-aside').className).toContain('max-md:hidden')
  fireEvent.click(screen.getByTestId('grader-tabs-grid'))
  expect(screen.getByTestId('grader-copy-panel').className).toContain('max-md:hidden')
  expect(screen.getByTestId('grader-comment-panel').className).toContain('max-md:hidden')
  fireEvent.click(screen.getByTestId('grader-tabs-comment'))
  expect(screen.getByTestId('grader-grid-panel').className).toContain('max-md:hidden')
  expect(screen.getByTestId('grader-comment-panel').className).not.toContain('max-md:hidden')
  fireEvent.click(screen.getByTestId('grader-save-next'))
  await waitFor(() => expect(screen.getByTestId('grader-name')).toHaveTextContent('Chama'))
  expect(screen.getByTestId('grader-save-next')).toBeDisabled()
})

test('a PDF is read in the viewer with its pages and zoom; annotations are created, edited and deleted; those past the last page are hidden', async () => {
  const rows = THREE()
  rows[0]!.submission!.files = [PDF, { id: 'f2', name: 'schema.png', size: 1024, mime: 'image/png', url: '/files/f2' }]
  let notes = [note('n1', 2, 'Bon choix.'), note('n2', 9, 'Hors du document.', { x: 0.1 })]
  const calls: string[] = []
  const api = backend(rows, {
    routes: {
      [`GET ${NOTES}`]: () => json(200, { rev: 2, latest_rev: 2, annotations: notes }),
      [`POST ${NOTES}`]: (init) => {
        const b = JSON.parse(String(init!.body)) as Omit<Annotation, 'id'>
        calls.push(`POST ${JSON.stringify(b)}`)
        const a = note('n3', b.page, b.body, { x: b.x, y: b.y, w: b.w, h: b.h })
        notes = [...notes, a]
        return json(201, { annotation: a })
      },
      [`PUT ${NOTES}/*`]: (init, url) => {
        const id = url.pathname.split('/').pop()!
        const b = JSON.parse(String(init!.body)) as Annotation
        calls.push(`PUT ${id} ${b.body}`)
        notes = notes.map((n) => (n.id === id ? { ...n, body: b.body } : n))
        return json(200, { annotation: notes.find((n) => n.id === id) })
      },
      [`DELETE ${NOTES}/*`]: (_i, url) => {
        const id = url.pathname.split('/').pop()!
        calls.push(`DELETE ${id}`)
        notes = notes.filter((n) => n.id !== id)
        return json(200, { annotation: null })
      },
    },
  })
  renderApp(GRADE)
  expect(await screen.findByTestId('grader-pane')).toHaveAttribute('data-page', '1')
  expect(screen.getByTestId('grader-pdf-page')).toHaveTextContent('Page 1 / 3')
  // Past the document's last page (3): hidden. The other one is listed, with its marker on page 2.
  expect(await screen.findByTestId('grader-annotation-n1')).toHaveTextContent('Bon choix.')
  expect(screen.queryByTestId('grader-annotation-n2')).toBeNull()
  expect(screen.getByTestId('grader-annotations-count')).toHaveTextContent('(1)')
  expect(screen.queryByTestId('grader-pane-marker-n1')).toBeNull()
  // Pages and zoom.
  fireEvent.click(screen.getByTestId('grader-pdf-next'))
  expect(screen.getByTestId('grader-pane')).toHaveAttribute('data-page', '2')
  fireEvent.click(screen.getByTestId('grader-pdf-zoom-in'))
  expect(screen.getByTestId('grader-pane')).toHaveAttribute('data-zoom', '1.25')
  expect(screen.getByTestId('grader-pdf-zoom')).toHaveTextContent('125 %')
  expect(screen.getByTestId('grader-pane-marker-n1')).toHaveAccessibleName('Annotation 1 : Bon choix.')
  // A click on the page: a point, a text, stored on the version read.
  fireEvent.click(screen.getByTestId('grader-pane-click'))
  expect(screen.getByTestId('grader-pane')).toHaveAttribute('data-draft', JSON.stringify({ x: 0.25, y: 0.5, w: 0, h: 0, page: 2 }))
  expect(screen.getByTestId('grader-annotation-save')).toBeDisabled()
  fireEvent.change(screen.getByTestId('grader-annotation-text'), { target: { value: '  Justifiez le coût.  ' } })
  fireEvent.click(screen.getByTestId('grader-annotation-save'))
  expect(await screen.findByTestId('grader-annotation-n3')).toHaveTextContent('Justifiez le coût.')
  expect(calls[0]).toBe(`POST ${JSON.stringify({ rev: 2, file_id: 'f1', page: 2, x: 0.25, y: 0.5, w: 0, h: 0, body: 'Justifiez le coût.' })}`)
  expect(screen.queryByTestId('grader-annotation-editor')).toBeNull()
  // A drag: a rectangle; the keyboard's button: a point at the page's corner.
  fireEvent.click(screen.getByTestId('grader-pane-drag'))
  expect(screen.getByTestId('grader-pane')).toHaveAttribute('data-draft', expect.stringContaining('"w":0.3'))
  fireEvent.click(screen.getByTestId('grader-annotation-cancel'))
  fireEvent.click(screen.getByTestId('grader-annotation-add'))
  expect(screen.getByTestId('grader-annotation-editor')).toHaveAccessibleName('Nouvelle annotation (page 2)')
  fireEvent.click(screen.getByTestId('grader-annotation-cancel'))
  // Edit one from the list, then delete it.
  fireEvent.click(screen.getByTestId('grader-annotation-n1-open'))
  expect(screen.getByTestId('grader-annotation-text')).toHaveValue('Bon choix.')
  fireEvent.change(screen.getByTestId('grader-annotation-text'), { target: { value: 'Très bon choix.' } })
  fireEvent.click(screen.getByTestId('grader-annotation-save'))
  await waitFor(() => expect(screen.getByTestId('grader-annotation-n1-body')).toHaveTextContent('Très bon choix.'))
  fireEvent.click(screen.getByTestId('grader-pane-marker-n1'))
  fireEvent.click(screen.getByTestId('grader-annotation-delete'))
  await waitFor(() => expect(screen.queryByTestId('grader-annotation-n1')).toBeNull())
  expect(calls.slice(1)).toEqual(['PUT n1 Très bon choix.', 'DELETE n1'])
  // The image tab: not a PDF, nothing to annotate; the downloads' list is unchanged.
  fireEvent.click(screen.getByTestId('grader-tab-f2'))
  expect(screen.queryByTestId('grader-pdf')).toBeNull()
  expect(screen.queryByTestId('grader-annotations')).toBeNull()
  expect(screen.getByTestId('grader-file-f2-preview')).toBeInTheDocument()
  expect(api.calls(`POST ${NOTES}`)).toHaveLength(1)
})

test('another version of the copy: its files and its annotations; an archived class reads them without writing', async () => {
  const rows = THREE()
  rows[0]!.submission!.files = [PDF]
  const v1 = { ...PDF, id: 'f0', name: 'brouillon.pdf', url: '/files/f0' }
  const asked: string[] = []
  backend(rows, {
    archived: true,
    routes: {
      'GET /app/classes/k/assignments/a1/submissions/sub-m1': () =>
        json(200, { submission: { id: 'sub-m1', member_id: 'm1', name: 'Amal', rev: 2, updated_at: '', revisions: [{ rev: 1, text_md: 'Premier jet', files: [v1], created_at: '2026-04-04T10:00:00Z' }, { rev: 2, text_md: 'Rendu de **Amal**', files: [PDF], created_at: '2026-04-05T10:00:00Z' }] } }),
      [`GET ${NOTES}`]: (_i, url) => {
        asked.push(url.search)
        return json(200, { rev: url.search.includes('rev=1') ? 1 : 2, latest_rev: 2, annotations: url.search.includes('rev=1') ? [note('o1', 1, 'Ancienne remarque.', { rev: 1, file_id: 'f0' })] : [] })
      },
    },
  })
  renderApp(GRADE)
  const switcher = await screen.findByTestId('grader-version')
  await waitFor(() => expect(within(switcher).getAllByRole('option')).toHaveLength(2))
  expect(screen.queryByTestId('grader-version-note')).toBeNull()
  fireEvent.change(switcher, { target: { value: '1' } })
  expect(await screen.findByTestId('grader-version-note')).toHaveTextContent('Version 1 sur 2')
  expect(await screen.findByTestId('grader-annotation-o1')).toHaveTextContent('Ancienne remarque.')
  expect(screen.getByTestId('grader-file-f0')).toHaveAttribute('href', '/files/f0')
  expect(screen.queryByTestId('grader-file-f1')).toBeNull()
  expect(asked).toEqual(['?rev=2', '?rev=1'])
  // Archived: read only.
  expect(screen.queryByTestId('grader-annotation-add')).toBeNull()
  fireEvent.click(screen.getByTestId('grader-pane-click'))
  expect(screen.queryByTestId('grader-annotation-editor')).toBeNull()
})
