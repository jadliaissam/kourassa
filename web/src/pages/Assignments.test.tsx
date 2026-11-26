import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import type { Account } from '../auth/session'
import type { MyAssignment } from '../auth/student-assignments-api'
import { PROFESSOR, fakeApi, inZone, json, wallToInstant } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { stubDesktopViewport } from '../test/viewport'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Assignment } from '../workspace/assignments-api'

// File-submission assignments (M5-T02a): the professor's tab, editor and
// the submissions; the student's card and submission form.

// The quick-create box is the desktop's: a phone opens it from a floating button.
stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const DUE = new Date(Date.now() + 3 * 86_400_000).toISOString()
const LATER = '2099-12-01T17:00:00Z'
const PAST = '2020-01-01T08:00:00Z'
const A: Assignment = {
  id: 'a1', title: 'Rapport de TP', state: 'draft', category_id: null, max_points: 20, opens_at: null, closes_at: DUE, published_at: null, submissions: 0,
  updated_at: '2026-04-06T08:00:00Z', body_md: '# Consignes', created_at: '', rubric: null, graded: false, show_rubric: false,
}

function profBackend(init: Partial<Assignment> = {}, archived = false, ext0: string | null = null, zone = '') {
  let a = { ...A, ...init }
  // m2's extension (M5-T02c).
  let ext: string | null = ext0
  const grades = new Map<string, number>()
  const cell = (m: string) => (grades.has(m) ? { status: 'graded', value: grades.get(m)!, points: grades.get(m)! } : { status: m === 'm1' ? 'pending' : 'missing', value: m === 'm1' ? null : 0 })
  const row = (m: string, name: string) => ({ member_id: m, name, group_ids: [], cells: [cell(m)], averages: [], final: null, final_rounded: null, passed: null })
  const column = () => ({ id: 'a1', kind: 'manual', title: a.title, category_id: null, replaces_id: null, max_points: 20, state: 'closed', closes_at: DUE, published_at: null, lab_id: null, graded: grades.size, mean: null })
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-04-06T08:00:00Z' : null } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [{ id: 'cat', name: 'Devoirs maison', weight: 1, position: 0 }] }),
      'GET /app/classes/k/assignments': () => json(200, { assignments: a.id ? [a] : [], counts: { all: 1, to_grade: 0, open: 0, past_due: 0, published: 0, drafts: 1 }, late_penalty: null }),
      'POST /app/classes/k/assignments': (init) => {
        // With a zone (M7-T09): the due date read in it.
        if (zone) a = { ...a, closes_at: wallToInstant((JSON.parse(String(init!.body)) as { closes_at: string }).closes_at, zone) }
        return json(201, { assignment: a })
      },
      'GET /app/classes/k/assignments/a1': () => json(200, { assignment: a }),
      'PUT /app/classes/k/assignments/a1': (init) => {
        const b = JSON.parse(String(init!.body)) as { title: string; opens_at: string; closes_at: string }
        a = { ...a, title: b.title, updated_at: '2026-04-06T09:00:00Z' }
        // With a zone (M7-T09): the server's reading of the wall clock in it.
        if (zone) a = { ...a, opens_at: b.opens_at ? wallToInstant(b.opens_at, zone) : null, closes_at: wallToInstant(b.closes_at, zone) }
        return json(200, { assignment: a })
      },
      'POST /app/classes/k/assignments/a1/open': () => {
        a = { ...a, state: 'open', updated_at: '2026-04-06T09:30:00Z' }
        return json(200, { assignment: a })
      },
      'GET /app/classes/k/gradebook': () =>
        json(200, { rules: {}, categories: [], columns: [column()], students: [row('m1', 'Amina Benali'), row('m2', 'Badr')], server_time: '' }),
      'PUT /app/classes/k/gradebook/columns/a1/grades/*': (init, url) => {
        const m = url.pathname.split('/').pop()!
        const { value } = JSON.parse(String(init!.body)) as { value: number | null }
        if (value === null) grades.delete(m)
        else grades.set(m, value)
        return json(200, { student: row(m, m === 'm1' ? 'Amina Benali' : 'Badr'), column: column(), column_ids: ['a1'] })
      },
      'GET /app/classes/k/assignments/a1/submissions': () =>
        json(200, { students: [{ member_id: 'm1', name: 'Amina Benali', submission_id: 'x1', rev: 2, submitted_at: '2026-04-06T10:00:00Z', extension_until: archived ? PAST : null }, { member_id: 'm2', name: 'Badr', submission_id: null, rev: null, submitted_at: null, extension_until: ext }] }),
      'PUT /app/classes/k/assignments/a1/extensions/m2': (init) => {
        if ((JSON.parse(String(init!.body)) as { until: string }).until === '') return json(400, { error: { code: 'invalid_until', message: 'until' } })
        ext = LATER
        return json(200, { extension: { member_id: 'm2', until: LATER } })
      },
      'DELETE /app/classes/k/assignments/a1/extensions/m2': () => {
        ext = null
        return json(200, { extension: null })
      },
      'GET /app/classes/k/assignments/a1/submissions/x1': () =>
        json(200, {
          submission: {
            id: 'x1', member_id: 'm1', name: 'Amina Benali', rev: 2, updated_at: '',
            revisions: [
              { rev: 2, text_md: 'Version finale.', files: [], created_at: '2026-04-06T10:00:00Z' },
              { rev: 1, text_md: 'Premier jet.', files: [{ id: 'f1', name: 'rapport.pdf', mime: 'application/pdf', size: 2048, url: '/app/files/f1' }], created_at: '2026-04-06T09:40:00Z' },
            ],
          },
        }),
    },
  })
}

test('the professor creates an assignment, edits and opens it, and reads a submission with its revisions', async () => {
  const { calls } = profBackend()
  const r = renderApp('/workspace/org-a/classes/k?tab=assignments')
  expect(await screen.findByTestId('assignments-a-a1-state')).toHaveTextContent('Brouillon')
  expect(screen.getByTestId('assignments-new-submit')).toBeDisabled()
  fireEvent.change(screen.getByTestId('assignments-new-title'), { target: { value: 'Rapport de TP' } })
  fireEvent.change(screen.getByTestId('assignments-new-due'), { target: { value: '2026-04-10T18:00' } })
  fireEvent.click(screen.getByTestId('assignments-new-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/assignments')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/assignments')[0]![1]!.body))).toEqual({
    title: 'Rapport de TP', max_points: 20, category_id: null, opens_at: '', closes_at: '2026-04-10T18:00', body_md: '',
  })
  // The editor.
  expect(await screen.findByTestId('assignment-header-title')).toHaveTextContent('Rapport de TP')
  // The class's categories arrive with their own read.
  await waitFor(() => expect(screen.getByTestId('assignment-category')).toHaveTextContent('Devoirs maison'))
  fireEvent.change(screen.getByTestId('assignment-title'), { target: { value: 'Rapport de TP 2' } })
  fireEvent.click(screen.getByTestId('assignment-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k/assignments/a1')).toHaveLength(1))
  fireEvent.click(await screen.findByTestId('assignment-open'))
  await waitFor(() => expect(screen.getByTestId('assignment-state')).toHaveTextContent('Ouvert'))
  // The submissions: one rendered, one not; the revisions newest first with their files.
  expect(screen.getByTestId('assignment-sub-m2-none')).toHaveTextContent('Pas encore rendu')
  // The speed grader (M5-T04b): the whole queue, or one student's work.
  expect(screen.getByTestId('assignment-grader')).toHaveAttribute('href', expect.stringMatching(/\/assignments\/[^/]+\/grade$/))
  expect(screen.getByTestId('assignment-sub-m1-grade-open')).toHaveAttribute('href', expect.stringMatching(/\/grade\?student=m1$/))
  expect(screen.getByTestId('assignment-sub-m1-grade-open')).toHaveAccessibleName(/^Noter le rendu de /)
  expect(screen.queryByTestId('assignment-sub-m2-grade-open')).toBeNull()
  fireEvent.click(screen.getByTestId('assignment-sub-m1-open'))
  const revs = await screen.findByTestId('assignment-revs-x1')
  expect(within(revs).getAllByTestId(/-meta$/).map((e) => e.textContent?.startsWith('Version'))).toEqual([true, true])
  expect(screen.getByTestId('assignment-revs-x1-1-file-f1')).toHaveAttribute('href', '/app/files/f1')
  // Graded from the list (M5-T02b): the gradebook's cell; a submitted one waits ("À noter"); over the points is not sent.
  const grade = await screen.findByTestId('assignment-sub-m1-grade-input')
  expect(grade).toHaveAttribute('placeholder', 'À noter')
  expect(grade).toHaveAccessibleName('Note de Amina Benali sur 20')
  fireEvent.change(grade, { target: { value: '25' } })
  fireEvent.keyDown(grade, { key: 'Enter' })
  expect(grade).toHaveAttribute('aria-invalid', 'true')
  expect(calls('PUT /app/classes/k/gradebook/columns/a1/grades/m1')).toHaveLength(0)
  fireEvent.change(grade, { target: { value: '15,5' } })
  fireEvent.keyDown(grade, { key: 'Enter' })
  await waitFor(() => expect(calls('PUT /app/classes/k/gradebook/columns/a1/grades/m1')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/gradebook/columns/a1/grades/m1')[0]![1]!.body))).toEqual({ value: 15.5 })
  await waitFor(() => expect(screen.getByTestId('assignment-sub-m1-grade-input')).toHaveValue('15,5'))
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

const STUDENT_CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const MINE: MyAssignment = { id: 'a1', title: 'Rapport de TP', max_points: 20, opens_at: null, closes_at: DUE, body_md: 'Rendez un PDF.', submission: null }

function studentBackend(mine: MyAssignment[], save: (body: unknown) => Response) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [STUDENT_CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: STUDENT_CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'BD', syllabus_md: '', updated_at: '' } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [], server_time: '' }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => json(200, { labs: [] }),
      'GET /app/me/classes/k1/assignments': () => json(200, { assignments: mine, server_time: '' }),
      'PUT /app/me/classes/k1/assignments/a1/submission': (init) => save(JSON.parse(String(init!.body))),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
}

test('the student submits text; a save from another device keeps the draft and shows the stored one', async () => {
  let n = 0
  const { calls } = studentBackend([MINE], (b) => {
    n++
    if (n === 2) return json(409, { error: { code: 'submission_changed', message: 'changed' }, submission: { id: 'x1', rev: 2, text_md: 'Depuis le téléphone.', files: [], updated_at: '' } })
    return json(200, { submission: { id: 'x1', rev: n === 1 ? 1 : 3, text_md: (b as { text_md: string }).text_md, files: [], updated_at: '' } })
  })
  const r = renderApp('/home/classes/k1?tab=assignments')
  fireEvent.click(await screen.findByTestId('student-assignment-a1-toggle'))
  expect(screen.getByTestId('student-assignment-a1-todo')).toHaveTextContent('À rendre')
  expect(await screen.findByTestId('student-assignment-a1-body')).toHaveTextContent('Rendez un PDF.')
  const text = screen.getByTestId('student-assignment-a1-form-text')
  fireEvent.change(text, { target: { value: 'Mon rapport.' } })
  fireEvent.click(screen.getByTestId('student-assignment-a1-form-save'))
  await waitFor(() => expect(calls('PUT /app/me/classes/k1/assignments/a1/submission')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/me/classes/k1/assignments/a1/submission')[0]![1]!.body))).toEqual({ rev: 0, text_md: 'Mon rapport.', file_ids: [] })
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('the conflict: the draft stays, the stored submission shows, the next save goes over it', async () => {
  let n = 0
  const { calls } = studentBackend([{ ...MINE, submission: { id: 'x1', rev: 1, text_md: 'Premier.', files: [], updated_at: '2026-04-06T09:00:00Z' } }], () => {
    n++
    if (n === 1) return json(409, { error: { code: 'submission_changed', message: 'changed' }, submission: { id: 'x1', rev: 2, text_md: 'Depuis le téléphone.', files: [], updated_at: '' } })
    return json(200, { submission: { id: 'x1', rev: 3, text_md: 'Mon brouillon.', files: [], updated_at: '' } })
  })
  renderApp('/home/classes/k1?tab=assignments')
  fireEvent.click(await screen.findByTestId('student-assignment-a1-toggle'))
  const text = await screen.findByTestId('student-assignment-a1-form-text')
  expect(text).toHaveValue('Premier.')
  fireEvent.change(text, { target: { value: 'Mon brouillon.' } })
  fireEvent.click(screen.getByTestId('student-assignment-a1-form-save'))
  expect(await screen.findByTestId('student-assignment-a1-form-stored-text')).toHaveTextContent('Depuis le téléphone.')
  expect(screen.getByTestId('student-assignment-a1-form-text')).toHaveValue('Mon brouillon.')
  fireEvent.click(screen.getByTestId('student-assignment-a1-form-save'))
  await waitFor(() => expect(calls('PUT /app/me/classes/k1/assignments/a1/submission')).toHaveLength(2))
  expect((JSON.parse(String(calls('PUT /app/me/classes/k1/assignments/a1/submission')[1]![1]!.body)) as { rev: number }).rev).toBe(2)
})

test('past the due date the submission is read only', async () => {
  studentBackend([{ ...MINE, closes_at: '2026-01-01T00:00:00Z', submission: { id: 'x1', rev: 1, text_md: 'Rendu.', files: [], updated_at: '' } }], () => json(500, {}))
  renderApp('/home/classes/k1?tab=assignments')
  fireEvent.click(await screen.findByTestId('student-assignment-a1-toggle'))
  expect(await screen.findByTestId('student-assignment-a1-form-readonly-text')).toHaveTextContent('Rendu.')
  expect(screen.queryByTestId('student-assignment-a1-form-save')).not.toBeInTheDocument()
})

test('the professor extends an open assignment for one student, then removes it', async () => {
  const { calls } = profBackend({ state: 'open' })
  const r = renderApp('/workspace/org-a/classes/k/assignments/a1')
  const grant = await screen.findByTestId('assignment-sub-m2-extension')
  expect(grant).toHaveTextContent('Prolonger')
  expect(grant).toHaveAccessibleName('Prolonger le devoir pour Badr')
  fireEvent.click(grant)
  // The dialog: a day after the due date by default, in the org's wall clock.
  const until = await screen.findByTestId('assignment-extension-until')
  expect(until).not.toHaveValue('')
  expect(screen.queryByTestId('assignment-extension-remove')).not.toBeInTheDocument()
  expectEveryElementHasTestId(screen.getByTestId('assignment-extension'))
  expectEveryElementHasTestId(r.container)
  fireEvent.change(until, { target: { value: '2099-12-01T18:00' } })
  fireEvent.click(screen.getByTestId('assignment-extension-submit'))
  await waitFor(() => expect(calls('PUT /app/classes/k/assignments/a1/extensions/m2')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/assignments/a1/extensions/m2')[0]![1]!.body))).toEqual({ until: '2099-12-01T18:00' })
  // Closed; the row says until when; the gradebook is read again (the cell waits).
  await waitFor(() => expect(screen.queryByTestId('assignment-extension')).not.toBeInTheDocument())
  expect(screen.getByTestId('assignment-sub-m2-extension')).toHaveTextContent(/^Prolongé jusqu’au /)
  expect(screen.getByTestId('assignment-sub-m1-extension')).toHaveTextContent('Prolonger')
  await waitFor(() => expect(calls('GET /app/classes/k/gradebook').length).toBeGreaterThan(1))
  // Removed from the same dialog.
  fireEvent.click(screen.getByTestId('assignment-sub-m2-extension'))
  fireEvent.click(await screen.findByTestId('assignment-extension-remove'))
  await waitFor(() => expect(calls('DELETE /app/classes/k/assignments/a1/extensions/m2')).toHaveLength(1))
  await waitFor(() => expect(screen.getByTestId('assignment-sub-m2-extension')).toHaveTextContent('Prolonger'))
  expectNoDuplicateTestIds(document.body)
})

test('an extension ending before a moved due date shows it gives no time, and the dialog proposes a later date', async () => {
  // The due date (in 3 days) was moved past m2's extension (in 1 day).
  const before = new Date(Date.now() + 86_400_000).toISOString()
  profBackend({ state: 'open' }, false, before)
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  const ctl = await screen.findByTestId('assignment-sub-m2-extension')
  expect(ctl).toHaveTextContent(/sans effet/)
  expect(ctl).not.toHaveClass('text-success-fg')
  fireEvent.click(ctl)
  const until = await screen.findByTestId('assignment-extension-until')
  // Pre-filled after the due date (a day later), not with the inert date.
  expect(Date.parse(String((until as HTMLInputElement).value))).toBeGreaterThan(Date.parse(before) + 86_400_000)
  expect(screen.getByTestId('assignment-extension-remove')).toBeInTheDocument()
})

test('a draft has no extension control; an archived class shows an extension as text', async () => {
  profBackend()
  const draft = renderApp('/workspace/org-a/classes/k/assignments/a1')
  expect(await screen.findByTestId('assignment-sub-m2-none')).toBeInTheDocument()
  expect(screen.queryByTestId('assignment-sub-m2-extension')).not.toBeInTheDocument()
  draft.unmount()
  // Due before the (ended) extension: it gave time, and is over.
  profBackend({ state: 'open', closes_at: '2019-12-20T08:00:00Z' }, true)
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  expect(await screen.findByTestId('assignment-sub-m1-extension-text')).toHaveTextContent(/\(échu\)$/)
  expect(screen.queryByTestId('assignment-sub-m1-extension')).not.toBeInTheDocument()
  expect(screen.queryByTestId('assignment-sub-m2-extension-text')).not.toBeInTheDocument()
})

test('an extended student submits past the due date; an extension arrives live; an ended one closes the form', async () => {
  const done = { id: 'x1', rev: 1, text_md: 'Rendu.', files: [], updated_at: '' }
  let ext: string | null = LATER
  let mine: MyAssignment[] = []
  const list = () => (mine = [{ ...MINE, closes_at: PAST, submission: done, extension_until: ext }])
  const b = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [STUDENT_CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: STUDENT_CLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'BD', syllabus_md: '', updated_at: '' } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [], server_time: '' }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => json(200, { labs: [] }),
      'GET /app/me/classes/k1/assignments': () => json(200, { assignments: list(), server_time: '' }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
  const r = renderApp('/home/classes/k1?tab=assignments')
  // Past the due date and extended: the notice, the form open.
  expect(await screen.findByTestId('student-assignment-a1-extension')).toHaveTextContent(/^Prolongé pour vous jusqu’au /)
  fireEvent.click(screen.getByTestId('student-assignment-a1-toggle'))
  expect(await screen.findByTestId('student-assignment-a1-form-save')).toBeInTheDocument()
  expect(mine).toHaveLength(1)
  // Removed, live: read again, read only.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  const reads = b.calls('GET /app/me/classes/k1/assignments').length
  ext = null
  act(() => r.sockets.last.receive({ type: 'assignment.extension', topic: 'user:s1', seq: 1, id: 'ev1', data: { class_id: 'k1', assignment_id: 'a1', until: null } }))
  expect(await screen.findByTestId('student-assignment-a1-form-readonly-text')).toHaveTextContent('Rendu.')
  expect(screen.queryByTestId('student-assignment-a1-extension')).not.toBeInTheDocument()
  expect(b.calls('GET /app/me/classes/k1/assignments').length).toBe(reads + 1)
  // Granted again, live: the form is back.
  ext = LATER
  act(() => r.sockets.last.receive({ type: 'assignment.extension', topic: 'user:s1', seq: 2, id: 'ev2', data: { class_id: 'k1', assignment_id: 'a1', until: LATER } }))
  expect(await screen.findByTestId('student-assignment-a1-form-save')).toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  // An extension already over on this device's clock gives nothing.
  ext = PAST
  act(() => r.sockets.last.receive({ type: 'assignment.extension', topic: 'user:s1', seq: 3, id: 'ev3', data: { class_id: 'k1', assignment_id: 'a1', until: PAST } }))
  expect(await screen.findByTestId('student-assignment-a1-form-readonly-text')).toBeInTheDocument()
  expect(screen.queryByTestId('student-assignment-a1-extension')).not.toBeInTheDocument()
})

test('the assignment keys exist in both languages', () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('assignments.') || k === 'class.tab.assignments')
  expect(keys(ar)).toEqual(keys(fr))
  expect(keys(fr).length).toBeGreaterThan(40)
})

// M7-T09: an org far from UTC. 09:00 in Honolulu (UTC−10) is 19:00 UTC: the
// default zone (Casablanca) would show and send 19:00.
test('an assignment in a Pacific/Honolulu org: its dates read 09:00 Honolulu, go back unchanged, and the extension starts in that zone', async () => {
  const { calls } = inZone(
    profBackend({ state: 'open', opens_at: '2099-12-01T19:00:00Z', closes_at: '2099-12-08T19:00:00Z' }, false, null, 'Pacific/Honolulu'),
    'Pacific/Honolulu',
  )
  renderApp('/workspace/org-a/classes/k/assignments/a1')
  expect(await screen.findByTestId('assignment-opens')).toHaveValue('2099-12-01T09:00')
  expect(screen.getByTestId('assignment-closes')).toHaveValue('2099-12-08T09:00')
  expect(screen.getByTestId('assignment-opens-label')).toHaveTextContent('Pacific/Honolulu')
  expect(screen.getByTestId('assignment-closes-label')).toHaveTextContent('Pacific/Honolulu')
  fireEvent.change(screen.getByTestId('assignment-title'), { target: { value: 'Rapport final' } })
  fireEvent.click(screen.getByTestId('assignment-save'))
  await waitFor(() => expect(calls('PUT /app/classes/k/assignments/a1')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k/assignments/a1')[0]![1]!.body))).toMatchObject({ opens_at: '2099-12-01T09:00', closes_at: '2099-12-08T09:00' })
  expect(screen.getByTestId('assignment-closes')).toHaveValue('2099-12-08T09:00')
  // The extension: a day after the due date, 09:00 Honolulu, named in its label.
  fireEvent.click(await screen.findByTestId('assignment-sub-m2-extension'))
  expect(await screen.findByTestId('assignment-extension-until')).toHaveValue('2099-12-09T09:00')
  expect(screen.getByTestId('assignment-extension-until-label')).toHaveTextContent('Pacific/Honolulu')
})

test('a new assignment in a Pacific/Honolulu org: its due date is sent as 09:00 there, named in the label, and the editor reads 09:00', async () => {
  const { calls } = inZone(profBackend({}, false, null, 'Pacific/Honolulu'), 'Pacific/Honolulu')
  renderApp('/workspace/org-a/classes/k?tab=assignments')
  expect(await screen.findByTestId('assignments-new-due-label')).toHaveTextContent('À rendre le (Pacific/Honolulu)')
  fireEvent.change(screen.getByTestId('assignments-new-title'), { target: { value: 'Rapport' } })
  fireEvent.change(screen.getByTestId('assignments-new-due'), { target: { value: '2099-12-08T09:00' } })
  fireEvent.click(screen.getByTestId('assignments-new-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/assignments')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k/assignments')[0]![1]!.body))).toMatchObject({ closes_at: '2099-12-08T09:00' })
  expect(await screen.findByTestId('assignment-closes')).toHaveValue('2099-12-08T09:00')
})
