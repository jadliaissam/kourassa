import { act, fireEvent, renderHook, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import type { MyLab } from '../auth/student-labs-api'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { MAX_WAIT_MS, nextExpiry, useNow } from '../ui/useNow'
import { wallClock } from '../workspace/attendance-api'
import { patchExtension, type Lab, type LabGrid } from '../workspace/labs-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// Per-student reopen (M4-T06): the professor reopens a closed lab for one
// student until a date from the grid's row (a dialog), changes or removes
// it; a pushed lab.extension_set patches the row. The student sees the
// answer form and a notice on the closed lab until their date, and a
// stored lab.extension event reads the lab again.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const NOW = '2026-12-01T09:30:00Z'
// Dates far ahead (running on any clock) and long past (over).
const LATER = '2099-12-01T17:00:00Z'
const PAST = '2020-01-01T08:00:00Z'
const LAB: Lab = {
  id: 'l1', kind: 'normal', title: 'TP Jointures', state: 'closed', session_id: null, session_status: null, session_at: null, opens_at: null, closes_at: null,
  exercises: 1, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [{ id: 'e1', position: 0, title: 'Ex', body_md: '', file: null, released_at: null, updated_at: '' }],
}

function profBackend(opts: { archived?: boolean } = {}) {
  const grid: LabGrid = {
    students: [
      { member_id: 'm1', name: 'Amina Benali', extension_until: PAST },
      { member_id: 'm2', name: 'Badr Alaoui', extension_until: null },
    ],
    submissions: [],
  }
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: opts.archived ? NOW : null } }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/labs': () => json(200, { labs: [LAB] }),
      'GET /app/classes/k/labs/l1': () => json(200, { lab: LAB }),
      'GET /app/classes/k/labs/l1/submissions': () => json(200, grid),
      'PUT /app/classes/k/labs/l1/extensions/m2': (init) => {
        const { until } = JSON.parse(String(init?.body)) as { until: string }
        if (until < '2026') return apiError(400, 'invalid_until')
        return json(200, { extension: { member_id: 'm2', until: LATER } })
      },
      'DELETE /app/classes/k/labs/l1/extensions/m2': () => json(200, { extension: null }),
    },
  })
}

test('the professor reopens a closed lab for one student from the grid, then removes it', async () => {
  const b = profBackend()
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  // Amina's reopen is over; Badr has none.
  expect(await screen.findByTestId('lab-grid-row-m1-extension')).toHaveTextContent('Rouvert jusqu’au')
  expect(screen.getByTestId('lab-grid-row-m1-extension')).toHaveTextContent('(échu)')
  expect(screen.getByTestId('lab-grid-row-m2-extension')).toHaveTextContent('Rouvrir')
  expect(screen.getByTestId('lab-grid-row-m2-extension')).toHaveAccessibleName('Rouvrir le TP pour Badr Alaoui')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // The dialog: a date in the org's wall clock; a past one is refused.
  fireEvent.click(screen.getByTestId('lab-grid-row-m2-extension'))
  const dialog = await screen.findByTestId('lab-extension')
  expect(within(dialog).getByTestId('lab-extension-title')).toHaveTextContent('Rouvrir le TP pour Badr Alaoui')
  expect(within(dialog).getByTestId('lab-extension-hint')).toHaveTextContent('Seul cet étudiant pourra répondre')
  expect(within(dialog).queryByTestId('lab-extension-remove')).not.toBeInTheDocument()
  expect((within(dialog).getByTestId('lab-extension-until') as HTMLInputElement).value).toMatch(/^\d{4}-\d\d-\d\dT\d\d:\d\d$/)
  expectEveryElementHasTestId(dialog)
  expectNoDuplicateTestIds(document.body)
  fireEvent.change(within(dialog).getByTestId('lab-extension-until'), { target: { value: '2020-01-01T08:00' } })
  fireEvent.click(within(dialog).getByTestId('lab-extension-submit'))
  expect(await within(dialog).findByTestId('lab-extension-error')).toHaveTextContent('Choisissez une date à venir')

  fireEvent.change(within(dialog).getByTestId('lab-extension-until'), { target: { value: '2099-12-01T18:00' } })
  fireEvent.click(within(dialog).getByTestId('lab-extension-submit'))
  await waitFor(() => expect(b.calls('PUT /app/classes/k/labs/l1/extensions/m2')).toHaveLength(2))
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/labs/l1/extensions/m2')[1]![1]!.body))).toEqual({ until: '2099-12-01T18:00' })
  await waitFor(() => expect(screen.queryByTestId('lab-extension')).not.toBeInTheDocument())
  // The row is patched without a read of the grid.
  const reads = b.calls('GET /app/classes/k/labs/l1/submissions').length
  expect(screen.getByTestId('lab-grid-row-m2-extension')).toHaveTextContent('Rouvert jusqu’au')
  expect(screen.getByTestId('lab-grid-row-m2-extension')).not.toHaveTextContent('échu')
  expect(b.calls('GET /app/classes/k/labs/l1/submissions')).toHaveLength(reads)

  // Opened again: the stored date (in the org's wall clock), and removal.
  fireEvent.click(screen.getByTestId('lab-grid-row-m2-extension'))
  const again = await screen.findByTestId('lab-extension')
  expect((within(again).getByTestId('lab-extension-until') as HTMLInputElement).value).toMatch(/^2099-12-01T\d\d:00$/)
  fireEvent.click(within(again).getByTestId('lab-extension-remove'))
  await waitFor(() => expect(b.calls('DELETE /app/classes/k/labs/l1/extensions/m2')).toHaveLength(1))
  await waitFor(() => expect(screen.getByTestId('lab-grid-row-m2-extension')).toHaveTextContent(/^Rouvrir$/))

  // Pushed from another screen of the owner: Amina reopened.
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p1']))
  await waitFor(() => expect(r.sockets.last.lastSent('lab.grid_watch')).toBeDefined())
  act(() => r.sockets.last.receive({ type: 'ack', id: r.sockets.last.lastSent('lab.grid_watch')!.id, ok: true, data: { lab_id: 'l1' } }))
  await waitFor(() => expect(r.app.queryClient.isFetching()).toBe(0))
  act(() => r.sockets.last.receive({ type: 'lab.extension_set', topic: 'lab:l1', ts: NOW, data: { lab_id: 'l1', member_id: 'm1', until: LATER } }))
  await waitFor(() => expect(screen.getByTestId('lab-grid-row-m1-extension')).not.toHaveTextContent('échu'))
})

// M7-T09: the reopen date in a Pacific/Honolulu org (UTC−10): prefilled and
// read back in that zone, which its label names.
test('the reopen dialog in a Pacific/Honolulu org: prefilled, labelled and read back in that zone', async () => {
  const b = inZone(profBackend(), 'Pacific/Honolulu')
  renderApp('/workspace/org-a/classes/k/labs/l1')
  const before = wallClock(new Date(Date.now() + 24 * 3600_000), 'Pacific/Honolulu')
  fireEvent.click(await screen.findByTestId('lab-grid-row-m2-extension'))
  const dialog = await screen.findByTestId('lab-extension')
  const after = wallClock(new Date(Date.now() + 24 * 3600_000), 'Pacific/Honolulu')
  // Tomorrow at this time, Honolulu's wall clock (the minute may turn meanwhile).
  expect([before, after]).toContain((within(dialog).getByTestId('lab-extension-until') as HTMLInputElement).value)
  expect(within(dialog).getByTestId('lab-extension-until-label')).toHaveTextContent('Rouvert jusqu’au (Pacific/Honolulu)')
  fireEvent.change(within(dialog).getByTestId('lab-extension-until'), { target: { value: '2099-12-01T07:00' } })
  fireEvent.click(within(dialog).getByTestId('lab-extension-submit'))
  await waitFor(() => expect(b.calls('PUT /app/classes/k/labs/l1/extensions/m2')).toHaveLength(1))
  expect(JSON.parse(String(b.calls('PUT /app/classes/k/labs/l1/extensions/m2')[0]![1]!.body))).toEqual({ until: '2099-12-01T07:00' })
  await waitFor(() => expect(screen.queryByTestId('lab-extension')).not.toBeInTheDocument())
  // Stored as 17:00 UTC: 07:00 in Honolulu again.
  fireEvent.click(screen.getByTestId('lab-grid-row-m2-extension'))
  const again = await screen.findByTestId('lab-extension')
  expect(within(again).getByTestId('lab-extension-until')).toHaveValue('2099-12-01T07:00')
})

test('in an archived class the reopen shows as text, without a button', async () => {
  profBackend({ archived: true })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grid-row-m1-extension-text')).toHaveTextContent('(échu)')
  expect(screen.queryByTestId('lab-grid-row-m1-extension')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-grid-row-m2-extension')).not.toBeInTheDocument()
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('patchExtension sets one row and keeps the others', () => {
  const g: LabGrid = { students: [{ member_id: 'm1', name: 'A' }, { member_id: 'm2', name: 'B', extension_until: null }], submissions: [] }
  const next = patchExtension(g, 'm1', LATER)
  expect(next.students[0]!.extension_until).toBe(LATER)
  expect(next.students[1]).toBe(g.students[1])
  expect(patchExtension(next, 'm1', '2099-12-01T17:00:00.000Z')).toBe(next)
  expect(patchExtension(next, 'm9', null)).toBe(next)
  expect(patchExtension(next, 'm1', null).students[0]!.extension_until).toBeNull()
})

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const MEMBER = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const closedLab = (extension: string | null, kind: 'live' | 'normal' = 'normal'): MyLab => ({
  id: 'l1', kind, present: kind === 'live' ? false : null, title: 'TP Index', body_md: '', state: 'closed', opens_at: null, closes_at: kind === 'live' ? null : PAST, files: [],
  exercises: [{ id: 'e1', position: 0, title: 'Créer la table', body_md: '', file: null, answer: null }], extension_until: extension, server_time: NOW,
})

function studentBackend(get: () => MyLab) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [MEMBER] }),
      'GET /app/me/classes/k1': () => json(200, { class: MEMBER }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus_md: '' }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
      'GET /app/me/classes/k1/grades': () => json(200, { rules: {}, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '' }),
      'GET /app/me/classes/k1/labs': () => {
        const l = get()
        return json(200, { labs: [{ id: l.id, kind: l.kind, title: l.title, state: l.state, opens_at: null, closes_at: l.closes_at, exercises: 1, extension_until: l.extension_until }] })
      },
      'GET /app/me/classes/k1/labs/l1': () => json(200, { lab: get() }),
      'PUT /app/me/classes/k1/labs/l1/exercises/e1/submission': () => json(200, { answer: { id: 'sub1', rev: 1, text_md: 'réponse', files: [], updated_at: NOW, feedback: null } }),
    },
  })
}

test('the student sees a closed lab reopened for them: the notice, the form, and the card open for them', async () => {
  const b = studentBackend(() => closedLab(LATER))
  const r = renderApp('/home/classes/k1?tab=labs')
  expect(await screen.findByTestId('student-lab-l1-state')).toHaveTextContent('Ouvert pour vous')
  expect(screen.getByTestId('student-lab-l1-meta')).toHaveTextContent('Rouvert jusqu’au')
  fireEvent.click(screen.getByTestId('student-lab-l1-open'))
  expect(await screen.findByTestId('student-lab-extension')).toHaveTextContent('Rouvert pour vous jusqu’au')
  expect(screen.getByTestId('student-lab-state')).toHaveTextContent('Ouvert pour vous')
  expect(screen.queryByTestId('student-lab-closed')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('student-lab-exercise-e1-answer-text'), { target: { value: 'réponse' } })
  fireEvent.click(screen.getByTestId('student-lab-exercise-e1-answer-save'))
  await waitFor(() => expect(b.calls('PUT /app/me/classes/k1/labs/l1/exercises/e1/submission')).toHaveLength(1))
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('a live lab reopened for an absent student: the form, no "not present" note', async () => {
  studentBackend(() => closedLab(LATER, 'live'))
  renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-extension')).toBeInTheDocument()
  expect(screen.getByTestId('student-lab-exercise-e1-answer-save')).toBeInTheDocument()
  expect(screen.queryByTestId('student-lab-not-present')).not.toBeInTheDocument()
})

test('a reopen arrives live: the lab is read again and the form shows; an expired one does not', async () => {
  let ext: string | null = null
  const b = studentBackend(() => closedLab(ext))
  const r = renderApp('/home/classes/k1/labs/l1')
  expect(await screen.findByTestId('student-lab-closed')).toBeInTheDocument()
  expect(screen.queryByTestId('student-lab-extension')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-lab-exercise-e1-answer-none')).toBeInTheDocument()
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1']))
  const reads = b.calls('GET /app/me/classes/k1/labs/l1').length
  ext = LATER
  act(() => r.sockets.last.receive({ type: 'lab.extension', topic: 'user:s1', seq: 1, id: 'ev1', data: { class_id: 'k1', lab_id: 'l1', until: LATER } }))
  expect(await screen.findByTestId('student-lab-extension')).toBeInTheDocument()
  expect(screen.getByTestId('student-lab-exercise-e1-answer-save')).toBeInTheDocument()
  expect(b.calls('GET /app/me/classes/k1/labs/l1').length).toBe(reads + 1)
  // Past its date on this device's clock: closed again.
  ext = PAST
  act(() => r.sockets.last.receive({ type: 'lab.extension', topic: 'user:s1', seq: 2, id: 'ev2', data: { class_id: 'k1', lab_id: 'l1', until: PAST } }))
  expect(await screen.findByTestId('student-lab-closed')).toBeInTheDocument()
  expect(screen.queryByTestId('student-lab-exercise-e1-answer-save')).not.toBeInTheDocument()
})

test('a reopen held by a student no longer listed shows, to be removed only', async () => {
  const b = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/labs': () => json(200, { labs: [LAB] }),
      'GET /app/classes/k/labs/l1': () => json(200, { lab: LAB }),
      'GET /app/classes/k/labs/l1/submissions': () =>
        json(200, { students: [{ member_id: 'm2', name: 'Badr Alaoui', extension_until: null }], submissions: [], extensions: [{ member_id: 'm9', name: 'Chaïma Idrissi', until: LATER }] }),
      'DELETE /app/classes/k/labs/l1/extensions/m9': () => json(200, { extension: null }),
    },
  })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-grid-row-m9-former-badge')).toHaveTextContent('Hors liste')
  const button = screen.getByTestId('lab-grid-row-m9-extension')
  expect(button).toHaveTextContent('Rouvert jusqu’au')
  expect(button).toHaveAccessibleName(/^Retirer la réouverture de Chaïma Idrissi/)
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  fireEvent.click(button)
  const dialog = await screen.findByTestId('lab-extension')
  expect(within(dialog).getByTestId('lab-extension-hint')).toHaveTextContent('peut seulement être retirée')
  expect(within(dialog).queryByTestId('lab-extension-until')).not.toBeInTheDocument()
  expect(within(dialog).queryByTestId('lab-extension-submit')).not.toBeInTheDocument()
  fireEvent.click(within(dialog).getByTestId('lab-extension-remove'))
  await waitFor(() => expect(b.calls('DELETE /app/classes/k/labs/l1/extensions/m9')).toHaveLength(1))
  // Nothing else holds the row: it goes.
  await waitFor(() => expect(screen.queryByTestId('lab-grid-row-m9')).not.toBeInTheDocument())
})

test('the student lab header gives the reopen date, not the past due date', async () => {
  studentBackend(() => closedLab(LATER))
  renderApp('/home/classes/k1/labs/l1')
  const header = await screen.findByTestId('student-lab-header')
  await waitFor(() => expect(header).toHaveTextContent('Rouvert jusqu’au'))
  expect(header).not.toHaveTextContent('à rendre le')
})

describe('a reopen ends on time, without any other render', () => {
  beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }))
  afterEach(() => vi.useRealTimers())

  test('useNow moves at the next expiry, and waits for a far one in capped steps', () => {
    const soon = new Date(Date.now() + 5_000).toISOString()
    const far = new Date(Date.now() + 60 * 24 * 3600_000).toISOString()
    const spy = vi.spyOn(globalThis, 'setTimeout')
    const { result, unmount } = renderHook(() => useNow([null, far, soon]))
    const start = result.current
    act(() => vi.advanceTimersByTime(4_000))
    expect(result.current).toBe(start)
    act(() => vi.advanceTimersByTime(1_100))
    expect(result.current).toBeGreaterThan(Date.parse(soon) - 1)
    // The far one: never a wait past the cap.
    const waits = spy.mock.calls.map((c) => c[1] ?? 0)
    expect(Math.max(...waits)).toBeLessThanOrEqual(MAX_WAIT_MS)
    expect(waits).toContain(MAX_WAIT_MS)
    expect(nextExpiry([soon, far], Date.parse(soon))).toBe(Date.parse(far))
    unmount()
    expect(vi.getTimerCount()).toBe(0)
    spy.mockRestore()
  })

  test('the grid row turns "(échu)" and the student form closes at the date', async () => {
    const until = new Date(Date.now() + 60_000).toISOString()
    studentBackend(() => closedLab(until))
    renderApp('/home/classes/k1/labs/l1')
    expect(await screen.findByTestId('student-lab-extension')).toBeInTheDocument()
    expect(screen.getByTestId('student-lab-exercise-e1-answer-save')).toBeInTheDocument()
    act(() => vi.advanceTimersByTime(61_000))
    await waitFor(() => expect(screen.queryByTestId('student-lab-exercise-e1-answer-save')).not.toBeInTheDocument())
    expect(screen.getByTestId('student-lab-closed')).toBeInTheDocument()
    expect(screen.queryByTestId('student-lab-extension')).not.toBeInTheDocument()
  })

  test('the professor grid row turns "(échu)" at the date', async () => {
    const until = new Date(Date.now() + 60_000).toISOString()
    fakeApi({
      account: PROF,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
        'GET /app/classes/k': () => json(200, { class: CLASS }),
        'GET /app/classes/k/groups': () => json(200, { groups: [] }),
        'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
        'GET /app/classes/k/labs': () => json(200, { labs: [LAB] }),
        'GET /app/classes/k/labs/l1': () => json(200, { lab: LAB }),
        'GET /app/classes/k/labs/l1/submissions': () =>
          json(200, { students: [{ member_id: 'm2', name: 'Badr Alaoui', extension_until: until }], submissions: [], extensions: [{ member_id: 'm2', name: 'Badr Alaoui', until }] }),
      },
    })
    renderApp('/workspace/org-a/classes/k/labs/l1')
    const row = await screen.findByTestId('lab-grid-row-m2-extension')
    expect(row).not.toHaveTextContent('échu')
    act(() => vi.advanceTimersByTime(61_000))
    await waitFor(() => expect(screen.getByTestId('lab-grid-row-m2-extension')).toHaveTextContent('(échu)'))
  })
})
