import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { zonedDayStart } from '../i18n/format'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { WrittenExam } from '../workspace/written-exams-api'

// The class's "Examens écrits" tab (WE-T01): the list, the create dialog,
// the detail with each student's mark (the gradebook's cell) and the scans
// of their copy, and the publication.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = {
  id: 'k', title: 'GI2', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const exam = (id: string, patch: Partial<WrittenExam> = {}): WrittenExam => ({
  id, class_id: 'k', title: id, category_id: null, max_points: 20, date: null, published_at: null, excluded: false, copies_count: 0,
  students_with_copies: 0, marked: 0, created_at: '2026-12-01T10:00:00Z', ...patch,
})
const FINAL = exam('e1', {
  title: 'Examen final', date: '2026-12-16T00:00:00Z', marked: 1, copies_count: 1, students_with_copies: 1,
  copies: [{ id: 'cp1', member_id: 'm1', name: 'copie.webp', mime: 'image/webp', size: 2048, created_at: '2026-12-16T10:00:00Z', url: '/app/classes/k/written-exams/e1/copies/cp1' }],
})
const cell = (points?: number) => (points === undefined ? { status: 'pending', value: null } : { status: 'graded', value: points, points })
const book = (published: string | null, final: string | null = null) => ({
  rules: { scale: 20, pass_mark: 10, rattrapage_rule: 'max', final_rounding: 0.01 },
  categories: [{ id: 'cat1', name: 'Examens', weight: 60, position: 0, drop_lowest: 0 }],
  columns: [{ id: 'e1', kind: 'manual', title: 'Examen final', category_id: null, replaces_id: null, max_points: 20, state: 'open', closes_at: null, published_at: published, final_at: final, written_exam: true, graded: 1, mean: 14, excluded: false, missing: 0, pending: 1, readiness: 'pending' }],
  students: [
    { member_id: 'm1', name: 'Ada Lovelace', group_ids: [], cells: [cell(14)], averages: [14], final: 14, final_rounded: 14, passed: true },
    { member_id: 'm2', name: 'Alan Turing', group_ids: [], cells: [cell()], averages: [null], final: null, final_rounded: null, passed: null },
  ],
  summary: { students: 2, class_average: 14, with_final: 1, validated: 1, with_to_grade: 0, with_missing: 0, to_grade: 0, drafts: 1, ready: 0, provisional: final ? 0 : 1, provisional_ready: 0, counted_categories: [] },
  server_time: '2026-12-16T12:00:00Z',
})

function backend(initial: WrittenExam[]) {
  let items = initial
  let published: string | null = null
  let final: string | null = null
  const bodies: { key: string; body: unknown }[] = []
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/classes/k/gradebook': () => json(200, book(published, final)),
      'GET /app/classes/k/written-exams': () => json(200, { exams: items.map((e) => ({ ...e, copies: undefined, published_at: published })) }),
      'GET /app/classes/k/written-exams/*': (_i, url) => json(200, { exam: { ...items.find((e) => e.id === url.pathname.split('/')[5]), published_at: published } }),
      'POST /app/classes/k/written-exams': (init) => {
        const b = JSON.parse(String(init?.body)) as { title: string }
        bodies.push({ key: 'create', body: b })
        items = [...items, exam('new1', { title: b.title, copies: [] })]
        return json(201, { exam: items.at(-1) })
      },
      'PUT /app/classes/k/gradebook/columns/*/grades/*': (init, url) => {
        bodies.push({ key: 'grade', body: { member: url.pathname.split('/')[8], ...JSON.parse(String(init?.body)) } })
        const g = book(published, final)
        return json(200, { student: g.students[1], column: g.columns[0], column_ids: ['e1'], summary: g.summary })
      },
      'POST /app/classes/k/gradebook/finalize': (init) => {
        bodies.push({ key: 'finalize', body: JSON.parse(String(init?.body)) })
        final = '2026-12-16T12:30:00Z'
        return json(200, { ...book(published, final), changed: 1 })
      },
      'POST /app/classes/k/gradebook/publish': (init) => {
        bodies.push({ key: 'publish', body: JSON.parse(String(init?.body)) })
        published = '2026-12-16T13:00:00Z'
        return json(200, { ...book(published, final), published: 1, notified: 2 })
      },
    },
  })
  return { bodies }
}

describe('on a desktop', () => {
  stubDesktopViewport()

  test('the list: summary, date, points, marks and copies', async () => {
    backend([FINAL])
    const r = renderApp('/workspace/org-a/classes/k?tab=exams')
    expect(await screen.findByTestId('written-exams-summary')).toHaveTextContent('1 examen')
    expect(screen.getByTestId('written-exams-e-e1-open')).toHaveTextContent('Examen final')
    expect(screen.getByTestId('written-exams-e-e1-points')).toHaveTextContent('Sur 20')
    expect(screen.getByTestId('written-exams-e-e1-marked')).toHaveTextContent('1 note')
    expect(screen.getByTestId('written-exams-e-e1-copies')).toHaveTextContent('1 copie scannée')
    expect(screen.getByTestId('written-exams-e-e1-marks')).toHaveTextContent('Brouillon')
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('create: the day goes out as its start in the institution zone, 20 points by default', async () => {
    const { bodies } = backend([])
    renderApp('/workspace/org-a/classes/k?tab=exams')
    fireEvent.click(await screen.findByTestId('written-exams-empty-new'))
    fireEvent.change(await screen.findByTestId('written-exams-form-name'), { target: { value: 'Examen final' } })
    fireEvent.change(await screen.findByTestId('written-exams-form-date'), { target: { value: '2026-12-16' } })
    fireEvent.click(screen.getByTestId('written-exams-form-submit'))
    expect(await screen.findByTestId('written-exam-title')).toHaveTextContent('Examen final')
    expect(bodies[0]).toEqual({ key: 'create', body: { title: 'Examen final', category_id: null, max_points: 20, date: zonedDayStart('2026-12-16', 'Africa/Casablanca')!.toISOString() } })
  })

  test('the detail: a mark is saved as it is left, the copy is listed, then the marks are published', async () => {
    const { bodies } = backend([FINAL])
    const r = renderApp('/workspace/org-a/classes/k?tab=exams')
    fireEvent.click(await screen.findByTestId('written-exams-e-e1-open'))
    expect(await screen.findByTestId('written-exam-student-m1-mark')).toHaveValue('14')
    expect(screen.getByTestId('written-exam-student-m1-copy-cp1-open')).toHaveTextContent('Page 1')
    expect(screen.getByTestId('written-exam-student-m1-copy-cp1-open')).toHaveAttribute('href', '/app/classes/k/written-exams/e1/copies/cp1')
    expect(screen.getByTestId('written-exam-student-m2-photo-input')).toHaveAttribute('capture', 'environment')
    const mark = screen.getByTestId('written-exam-student-m2-mark')
    fireEvent.change(mark, { target: { value: '25' } })
    expect(screen.getByTestId('written-exam-student-m2-mark-error')).toBeInTheDocument()
    fireEvent.change(mark, { target: { value: '12,5' } })
    fireEvent.blur(mark)
    await waitFor(() => expect(bodies[0]).toEqual({ key: 'grade', body: { member: 'm2', value: 12.5 } }))
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
    fireEvent.click(screen.getByTestId('written-exam-publish'))
    await waitFor(() => expect(bodies[1]).toEqual({ key: 'publish', body: { assessment_ids: ['e1'] } }))
    await waitFor(() => expect(screen.getByTestId('written-exam-state')).toHaveTextContent('Notes publiées'))
    // Published, still provisional: counting in the gradebook is its own switch.
    expect(screen.getByTestId('written-exam-final')).not.toBeChecked()
  })

  test('the marks are added to the gradebook without being published (GF-T01)', async () => {
    const { bodies } = backend([FINAL])
    const r = renderApp('/workspace/org-a/classes/k?tab=exams')
    fireEvent.click(await screen.findByTestId('written-exams-e-e1-open'))
    const sw = await screen.findByTestId('written-exam-final')
    expect(sw).not.toBeChecked()
    expect(screen.getByTestId('written-exam-final-hint')).toHaveTextContent('ne comptent dans aucune moyenne')
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
    fireEvent.click(sw)
    await waitFor(() => expect(bodies).toEqual([{ key: 'finalize', body: { assessment_ids: ['e1'] } }]))
    await waitFor(() => expect(screen.getByTestId('written-exam-final')).toBeChecked())
    expect(screen.getByTestId('written-exam-state')).toHaveTextContent('Brouillon')
    expect(screen.getByTestId('written-exam-hint')).toHaveTextContent('ne voient ni leur note ni leur copie')
  })
})
