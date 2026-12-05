import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, inZone, json, wallToInstant } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Lab, LabSettings } from '../workspace/labs-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The labs (M4-T01a): a lab created from the TP tab (a normal one, or a
// live one on a session), its text and dates, its exercises, its states; a
// live lab's exercises released one by one (M4-T03).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null as string | null, purge_at: null, created_at: '', updated_at: '',
}
const SESSION = {
  id: 's9', group_id: null, group_name: '', group_kind: '', status: 'planned', planned_for: '2026-12-01T09:00:00Z', opened_at: null, ends_at: '2026-12-01T11:00:00Z',
  late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0,
}

function backend({ archived = false, releaseError = '', zone = '' } = {}) {
  let lab: Lab | null = null
  const sent: { method: string; path: string; body: unknown }[] = []
  const summary = (l: Lab) => ({ ...l, exercises: l.exercises_list.length })
  const store = (l: Lab) => {
    lab = { ...l, exercises: l.exercises_list.length }
    return json(200, { lab })
  }
  const body = (init?: RequestInit) => (init?.body ? JSON.parse(String(init.body)) : null)
  return {
    sent,
    ...fakeApi({
      account: PROF,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
        'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T10:00:00Z' : null } }),
        'GET /app/classes/k/groups': () => json(200, { groups: [] }),
        'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [SESSION, { ...SESSION, id: 's0', status: 'closed' }, { ...SESSION, id: 'sx', status: 'cancelled' }] }),
        'GET /app/classes/k/labs': () => json(200, { labs: lab ? [summary(lab)] : [] }),
        'POST /app/classes/k/labs': (init) => {
          const b = body(init) as { title: string; kind: 'live' | 'normal'; session_id: string | null }
          sent.push({ method: 'POST', path: 'labs', body: b })
          lab = { id: 'l1', kind: b.kind, title: b.title, state: 'draft', session_id: b.session_id, session_status: b.session_id ? 'planned' : null,
            session_at: b.session_id ? SESSION.planned_for : null, opens_at: null, closes_at: null, exercises: 0, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [] }
          return json(201, { lab })
        },
        'GET /app/classes/k/labs/l1': () => (lab ? json(200, { lab }) : apiError(404, 'not_found')),
        'PUT /app/classes/k/labs/l1': (init) => {
          const s = body(init) as LabSettings
          sent.push({ method: 'PUT', path: 'lab', body: s })
          // With a zone, the server's reading of the wall clock in it (M7-T09).
          const at = (wall: string, fixed: string) => (wall ? (zone ? wallToInstant(wall, zone) : fixed) : null)
          return store({ ...lab!, title: s.title, body_md: s.body_md, opens_at: at(s.opens_at, '2026-12-01T07:00:00Z'), closes_at: at(s.closes_at, '2026-12-08T17:00:00Z') })
        },
        'POST /app/classes/k/labs/l1/exercises': (init) => {
          const e = body(init) as { title: string; body_md: string }
          sent.push({ method: 'POST', path: 'exercises', body: e })
          const n = lab!.exercises_list.length
          store({ ...lab!, exercises_list: [...lab!.exercises_list, { id: `e${n + 1}`, position: n, title: e.title, body_md: e.body_md, file: null, released_at: null, updated_at: '' }] })
          return json(201, { lab })
        },
        'PUT /app/classes/k/labs/l1/exercises/order': (init) => {
          const { ids } = body(init) as { ids: string[] }
          sent.push({ method: 'PUT', path: 'order', body: ids })
          return store({ ...lab!, exercises_list: ids.map((id, i) => ({ ...lab!.exercises_list.find((e) => e.id === id)!, position: i })) })
        },
        'POST /app/files': (init) => {
          const f = body(init) as { purpose: string; name: string; size: number }
          sent.push({ method: 'POST', path: 'files', body: f.purpose })
          const id = `f${lab!.files.length + 1}`
          return json(201, { file: { id, purpose: f.purpose, name: f.name, mime: 'application/pdf', size: f.size, url: `/app/files/${id}`, created_at: '' },
            upload: { method: 'PUT', url: `https://bucket.example/kourassa-files/orgs/o/${id}`, headers: {}, expires_at: '' } })
        },
        'PUT /kourassa-files/orgs/o/*': () => new Response(null, { status: 200 }),
        'POST /app/classes/k/labs/l1/files': (init) => {
          const { file_id } = body(init) as { file_id: string }
          sent.push({ method: 'POST', path: 'lab-files', body: file_id })
          return store({ ...lab!, files: [...lab!.files, { id: file_id, name: 'sujet.pdf', mime: 'application/pdf', size: 2048, url: `/app/files/${file_id}` }] })
        },
        'DELETE /app/classes/k/labs/l1/files/*': (_init, url) => {
          const id = url.pathname.split('/').pop()!
          return store({ ...lab!, files: lab!.files.filter((f) => f.id !== id) })
        },
        'PUT /app/classes/k/labs/l1/exercises/*/file': (init, url) => {
          const { file_id } = body(init) as { file_id: string | null }
          const eid = url.pathname.split('/')[7]!
          sent.push({ method: 'PUT', path: 'exercise-file', body: file_id })
          return store({ ...lab!, exercises_list: lab!.exercises_list.map((e) => (e.id === eid ? { ...e, file: file_id ? { id: file_id, name: 'enonce.pdf', mime: 'application/pdf', size: 1024, url: `/app/files/${file_id}` } : null } : e)) })
        },
        'GET /app/classes/k/labs/l1/submissions': () =>
          json(200, { students: [{ member_id: 'm1', name: 'Amina Benali' }, { member_id: 'm2', name: 'Badr Alaoui' }],
            submissions: [{ id: 's1', exercise_id: 'e1', member_id: 'm1', name: 'Amina Benali', rev: 2, files: 1, updated_at: '2026-12-01T10:00:00Z' }] }),
        'GET /app/classes/k/labs/l1/submissions/s1': () =>
          json(200, {
            submission: { id: 's1', exercise_id: 'e1', member_id: 'm1', name: 'Amina Benali', rev: 2, updated_at: '2026-12-01T10:00:00Z', revisions: [
              { rev: 2, text_md: 'SELECT id FROM t;', files: [{ id: 'a1', name: 'capture.png', mime: 'image/png', size: 2048, url: '/app/files/a1' }], created_at: '2026-12-01T10:00:00Z' },
              { rev: 1, text_md: 'SELECT * FROM t;', files: [], created_at: '2026-12-01T09:50:00Z' },
            ] },
          }),
        'POST /app/classes/k/labs/l1/exercises/*/release': (_init, url) => {
          const eid = url.pathname.split('/')[7]!
          if (releaseError) return apiError(409, releaseError)
          sent.push({ method: 'POST', path: 'release', body: eid })
          return store({ ...lab!, exercises_list: lab!.exercises_list.map((e) => (e.id === eid ? { ...e, released_at: e.released_at ?? '2026-12-01T09:10:00Z' } : e)) })
        },
        'POST /app/classes/k/labs/l1/open': () => store({ ...lab!, state: 'open' }),
        'POST /app/classes/k/labs/l1/close': () => store({ ...lab!, state: 'closed' }),
        'DELETE /app/classes/k/labs/l1': () => {
          lab = null
          return new Response(null, { status: 204 })
        },
      },
    }),
    current: () => lab,
    set: (l: Lab) => (lab = l),
  }
}

test('a normal lab: created from the TP tab, its text and dates saved, exercises added and reordered, opened then closed', async () => {
  const b = backend()
  const r = renderApp('/workspace/org-a/classes/k?tab=labs')
  expect(await screen.findByTestId('labs-empty')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('labs-new-title'), { target: { value: 'TP Index' } })
  fireEvent.click(screen.getByTestId('labs-new-submit'))
  // The new lab opens in its editor.
  expect(await screen.findByTestId('lab-header')).toHaveTextContent('TP Index')
  expect(b.sent[0]).toEqual({ method: 'POST', path: 'labs', body: { title: 'TP Index', kind: 'normal', session_id: null } })
  expect(screen.getByTestId('lab-state')).toHaveTextContent('Brouillon')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // The dates, in the org's wall clock.
  fireEvent.change(screen.getByTestId('lab-opens'), { target: { value: '2026-12-01T08:00' } })
  fireEvent.change(screen.getByTestId('lab-closes'), { target: { value: '2026-12-08T18:00' } })
  fireEvent.click(screen.getByTestId('lab-save'))
  await waitFor(() => expect(b.sent.find((s) => s.path === 'lab')?.body).toEqual({ title: 'TP Index', body_md: '', session_id: null, opens_at: '2026-12-01T08:00', closes_at: '2026-12-08T18:00' }))

  // Two exercises, then the second one first.
  for (const title of ['Créer la table', 'Créer l’index']) {
    fireEvent.click(await screen.findByTestId('lab-exercise-add'))
    fireEvent.change(screen.getByTestId('lab-exercise-new-title'), { target: { value: title } })
    fireEvent.click(screen.getByTestId('lab-exercise-new-submit'))
    await waitFor(() => expect(screen.queryByTestId('lab-exercise-new')).not.toBeInTheDocument())
  }
  expect(screen.getByTestId('lab-exercise-e2-title')).toHaveTextContent('Exercice 2 · Créer l’index')
  fireEvent.click(screen.getByTestId('lab-exercise-e2-up'))
  await waitFor(() => expect(b.sent.find((s) => s.path === 'order')?.body).toEqual(['e2', 'e1']))
  expect(await screen.findByTestId('lab-exercise-e2-title')).toHaveTextContent('Exercice 1 · Créer l’index')

  // A document, then an exercise given as a file, then that file removed.
  fireEvent.change(screen.getByTestId('lab-files-add'), { target: { files: [new File(['%PDF'], 'sujet.pdf', { type: 'application/pdf' })] } })
  expect(await screen.findByTestId('lab-file-f1-link')).toHaveAttribute('href', '/app/files/f1')
  expect(b.sent.filter((s) => s.path === 'files').map((s) => s.body)).toEqual(['lab_file'])
  fireEvent.change(screen.getByTestId('lab-exercise-e2-file-input'), { target: { files: [new File(['%PDF'], 'enonce.pdf', { type: 'application/pdf' })] } })
  expect(await screen.findByTestId('lab-exercise-e2-file-link')).toHaveTextContent('enonce.pdf')
  fireEvent.click(screen.getByTestId('lab-exercise-e2-file-remove'))
  await waitFor(() => expect(screen.queryByTestId('lab-exercise-e2-file-link')).not.toBeInTheDocument())
  expect(b.sent.filter((s) => s.path === 'exercise-file').map((s) => s.body)).toEqual(['f2', null])
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // Open: no delete any more; close: read only.
  fireEvent.click(screen.getByTestId('lab-open'))
  await waitFor(() => expect(screen.getByTestId('lab-state')).toHaveTextContent('Ouvert'))
  expect(screen.queryByTestId('lab-delete')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-exercise-e1-delete')).not.toBeInTheDocument()
  // Closing asks to confirm (for good): cancelled, nothing is sent.
  fireEvent.click(screen.getByTestId('lab-close'))
  expect(await screen.findByTestId('lab-close-confirm-message')).toHaveTextContent('ne se rouvre pas')
  fireEvent.click(screen.getByTestId('lab-close-confirm-cancel'))
  await waitFor(() => expect(screen.queryByTestId('lab-close-confirm-message')).not.toBeInTheDocument())
  expect(screen.getByTestId('lab-state')).toHaveTextContent('Ouvert')
  fireEvent.click(screen.getByTestId('lab-close'))
  fireEvent.click(await screen.findByTestId('lab-close-confirm-submit'))
  await waitFor(() => expect(screen.getByTestId('lab-state')).toHaveTextContent('Clos'))
  expect(await screen.findByText('TP clos : les réponses sont en lecture seule.')).toBeInTheDocument()
  expect(screen.getByTestId('lab-locked')).toBeInTheDocument()
  expect(screen.getByTestId('lab-title')).toBeDisabled()
  expect(screen.queryByTestId('lab-exercise-add')).not.toBeInTheDocument()
})

test('a live lab names a planned session of the class; a closed one is not offered', async () => {
  const b = backend()
  renderApp('/workspace/org-a/classes/k?tab=labs')
  fireEvent.change(await screen.findByTestId('labs-new-title'), { target: { value: 'TP Jointures' } })
  fireEvent.click(screen.getByTestId('labs-new-kind-live'))
  expect(screen.getByTestId('labs-new-live-hint')).toBeInTheDocument()
  expect(screen.getByTestId('labs-new-submit')).toBeDisabled()
  const options = await waitFor(() => {
    const o = Array.from((screen.getByTestId('labs-new-session') as HTMLSelectElement).options).map((x) => x.value)
    expect(o).toContain('s9')
    return o
  })
  expect(options).not.toContain('s0')
  expect(options).not.toContain('sx')
  fireEvent.change(screen.getByTestId('labs-new-session'), { target: { value: 's9' } })
  fireEvent.click(screen.getByTestId('labs-new-submit'))
  expect(await screen.findByTestId('lab-kind')).toHaveTextContent('En direct')
  expect(b.sent[0]!.body).toEqual({ title: 'TP Jointures', kind: 'live', session_id: 's9' })
  // A live lab has no dates.
  expect(screen.queryByTestId('lab-opens')).not.toBeInTheDocument()
})

test('a draft is deleted after a confirmation', async () => {
  const b = backend()
  renderApp('/workspace/org-a/classes/k?tab=labs')
  fireEvent.change(await screen.findByTestId('labs-new-title'), { target: { value: 'TP' } })
  fireEvent.click(screen.getByTestId('labs-new-submit'))
  fireEvent.click(await screen.findByTestId('lab-delete'))
  fireEvent.click(await screen.findByTestId('lab-delete-confirm-submit'))
  expect(await screen.findByTestId('labs-empty')).toBeInTheDocument()
  expect(b.current()).toBeNull()
})

test('an archived class: no new lab, the editor read only', async () => {
  const b = backend({ archived: true })
  b.set({ id: 'l1', kind: 'normal', title: 'TP ancien', state: 'open', session_id: null, session_status: null, session_at: null, opens_at: null, closes_at: null,
    exercises: 1, updated_at: '', body_md: 'Les consignes', created_at: '', files: [{ id: 'f9', name: 'sujet.pdf', mime: 'application/pdf', size: 4096, url: '/app/files/f9' }],
    exercises_list: [{ id: 'e1', position: 0, title: 'Ex', body_md: 'Écrire la requête', file: { id: 'f8', name: 'enonce.pdf', mime: 'application/pdf', size: 2048, url: '/app/files/f8' }, released_at: null, updated_at: '' }] })
  renderApp('/workspace/org-a/classes/k?tab=labs')
  expect(await screen.findByTestId('labs-l-l1')).toBeInTheDocument()
  expect(screen.queryByTestId('labs-new')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('labs-l-l1-open'))
  expect(await screen.findByTestId('lab-header')).toHaveTextContent('TP ancien')
  // Read only, the content shows: the instructions and each exercise's text.
  expect(await screen.findByTestId('lab-body-view')).toHaveTextContent('Les consignes')
  expect(await screen.findByTestId('lab-exercise-e1-body-view')).toHaveTextContent('Écrire la requête')
  // The students' answers: a grid, a row per student; a cell opens the answer, its revisions newest first.
  expect(await screen.findByTestId('lab-grid-row-m1-name')).toHaveTextContent('Amina Benali')
  expect(screen.getByTestId('lab-grid-cell-m1-e1-rev')).toHaveTextContent('v2')
  expect(screen.getByTestId('lab-grid-cell-m2-e1-none')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('lab-grid-cell-m1-e1-open'))
  expect(await screen.findByTestId('lab-grid-detail-title')).toHaveTextContent('Amina Benali · Exercice 1')
  expect(await screen.findByTestId('lab-answer-s1-rev-2-text')).toHaveTextContent('SELECT id FROM t;')
  expect(screen.getByTestId('lab-answer-s1-rev-2-file-a1-link')).toHaveAttribute('href', '/app/files/a1')
  expect(screen.getByTestId('lab-answer-s1-rev-1-text')).toHaveTextContent('SELECT * FROM t;')
  // The files are links, not editable.
  expect(screen.getByTestId('lab-file-f9-link')).toHaveAttribute('href', '/app/files/f9')
  expect(screen.getByTestId('lab-exercise-e1-file-link')).toHaveTextContent('enonce.pdf')
  expect(screen.queryByTestId('lab-files-add')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-file-f9-remove')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-close')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-save')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-exercise-e1-edit')).not.toBeInTheDocument()
})

test('a live lab: each exercise released one by one; a normal lab has no release', async () => {
  const b = backend()
  const ex = (id: string, released: string | null) => ({ id, position: id === 'e1' ? 0 : 1, title: `Ex ${id}`, body_md: '', file: null, released_at: released, updated_at: '' })
  b.set({ id: 'l1', kind: 'live', title: 'TP Jointures', state: 'open', session_id: 's9', session_status: 'open', session_at: SESSION.planned_for, opens_at: null, closes_at: null,
    exercises: 2, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [ex('e1', '2026-12-01T09:05:00Z'), ex('e2', null)] })
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-exercises-release-hint')).toBeInTheDocument()
  expect(screen.getByTestId('lab-exercise-e1-released')).toHaveTextContent('Diffusé le')
  expect(screen.queryByTestId('lab-exercise-e1-release')).not.toBeInTheDocument()
  expect(screen.getByTestId('lab-exercise-e2-released')).toHaveTextContent('Non diffusé')
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
  fireEvent.click(screen.getByTestId('lab-exercise-e2-release'))
  await waitFor(() => expect(screen.getByTestId('lab-exercise-e2-released')).toHaveTextContent('Diffusé le'))
  expect(b.sent.filter((s) => s.path === 'release').map((s) => s.body)).toEqual(['e2'])
  expect(screen.queryByTestId('lab-exercise-e2-release')).not.toBeInTheDocument()
})

test('a draft live lab whose session was cancelled says so and offers only planned or open ones (H-T03)', async () => {
  const b = backend()
  b.set({ id: 'l1', kind: 'live', title: 'TP', state: 'draft', session_id: 'sx', session_status: 'cancelled', session_at: SESSION.planned_for, opens_at: null, closes_at: null,
    exercises: 0, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [] })
  renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-session-cancelled')).toHaveTextContent('choisissez une autre séance')
  await waitFor(() => expect(Array.from((screen.getByTestId('lab-session') as HTMLSelectElement).options).map((o) => o.value)).toEqual(['sx', 's9']))
})

test('a closed live lab shows the released state without a release button', async () => {
  const b = backend()
  b.set({ id: 'l1', kind: 'live', title: 'TP Jointures', state: 'closed', session_id: 's9', session_status: 'closed', session_at: SESSION.planned_for, opens_at: null, closes_at: null,
    exercises: 1, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [{ id: 'e1', position: 0, title: 'Ex', body_md: '', file: null, released_at: null, updated_at: '' }] })
  renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-exercise-e1-released')).toHaveTextContent('Non diffusé')
  expect(screen.queryByTestId('lab-exercise-e1-release')).not.toBeInTheDocument()
  expect(screen.queryByTestId('lab-exercises-release-hint')).not.toBeInTheDocument()
})

test('a release refused shows the error', async () => {
  const b = backend({ releaseError: 'lab_closed' })
  b.set({ id: 'l1', kind: 'live', title: 'TP', state: 'open', session_id: 's9', session_status: 'open', session_at: SESSION.planned_for, opens_at: null, closes_at: null,
    exercises: 1, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [{ id: 'e1', position: 0, title: 'Ex', body_md: '', file: null, released_at: null, updated_at: '' }] })
  renderApp('/workspace/org-a/classes/k/labs/l1')
  const button = await screen.findByTestId('lab-exercise-e1-release')
  // Closed meanwhile by the session's close: the refusal reads the lab again.
  b.set({ id: 'l1', kind: 'live', title: 'TP', state: 'closed', session_id: 's9', session_status: 'closed', session_at: SESSION.planned_for, opens_at: null, closes_at: null,
    exercises: 1, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [{ id: 'e1', position: 0, title: 'Ex', body_md: '', file: null, released_at: null, updated_at: '' }] })
  fireEvent.click(button)
  expect(await screen.findByTestId('lab-exercises-error')).toHaveTextContent('Ce TP est clos')
  await waitFor(() => expect(screen.queryByTestId('lab-exercise-e1-release')).not.toBeInTheDocument())
})

// M7-T09: an org far from UTC. 09:00 in Honolulu (UTC−10) is 19:00 UTC: the
// default zone (Casablanca, UTC+0) would show and send 19:00.
test('a normal lab in a Pacific/Honolulu org: its dates read, round-trip and stay 09:00 Honolulu', async () => {
  const b = inZone(backend({ zone: 'Pacific/Honolulu' }), 'Pacific/Honolulu')
  b.set({ id: 'l1', kind: 'normal', title: 'TP Index', state: 'draft', session_id: null, session_status: null, session_at: null,
    opens_at: '2026-12-01T19:00:00Z', closes_at: '2026-12-08T19:00:00Z', exercises: 0, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [] })
  renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-opens')).toHaveValue('2026-12-01T09:00')
  expect(screen.getByTestId('lab-closes')).toHaveValue('2026-12-08T09:00')
  expect(screen.getByTestId('lab-opens-label')).toHaveTextContent('Pacific/Honolulu')
  expect(screen.getByTestId('lab-closes-label')).toHaveTextContent('Pacific/Honolulu')
  // Unchanged dates go back as the same wall clock (the server keeps them).
  fireEvent.change(screen.getByTestId('lab-title'), { target: { value: 'TP Index 2' } })
  fireEvent.click(screen.getByTestId('lab-save'))
  await waitFor(() => expect(b.sent.filter((s) => s.path === 'lab')).toHaveLength(1))
  expect(b.sent.find((s) => s.path === 'lab')!.body).toMatchObject({ opens_at: '2026-12-01T09:00', closes_at: '2026-12-08T09:00' })
  expect(b.current()!.opens_at).toBe('2026-12-01T19:00:00Z')
  // A new date at 10:00 is stored as 10:00 Honolulu, and the form is clean again.
  fireEvent.change(screen.getByTestId('lab-opens'), { target: { value: '2026-12-02T10:00' } })
  fireEvent.click(screen.getByTestId('lab-save'))
  await waitFor(() => expect(b.current()!.opens_at).toBe('2026-12-02T20:00:00Z'))
  await waitFor(() => expect(screen.getByTestId('lab-save')).toBeDisabled())
  expect(screen.getByTestId('lab-opens')).toHaveValue('2026-12-02T10:00')
})

test('an open live lab whose session has not started says students do not see it yet; its close keeps the session (owner 2026-12-05)', async () => {
  const b = backend()
  const live = (status: 'planned' | 'open'): Lab => ({ id: 'l1', kind: 'live', title: 'TP Jointures', state: 'open', session_id: 's9', session_status: status, session_at: SESSION.planned_for,
    opens_at: null, closes_at: null, exercises: 0, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [] })
  b.set(live('planned'))
  const r = renderApp('/workspace/org-a/classes/k/labs/l1')
  expect(await screen.findByTestId('lab-waiting-session')).toHaveTextContent('Les étudiants ne voient pas encore ce TP')
  expect(screen.getByTestId('lab-waiting-session-link')).toHaveAttribute('href', '/workspace/org-a/classes/k/sessions/s9/live')
  expectEveryElementHasTestId(r.container)
  // The live lab's close says the session goes on.
  fireEvent.click(screen.getByTestId('lab-close'))
  expect(await screen.findByTestId('lab-close-confirm-message')).toHaveTextContent('La séance continue.')
  fireEvent.click(screen.getByTestId('lab-close-confirm-submit'))
  await waitFor(() => expect(screen.getByTestId('lab-state')).toHaveTextContent('Clos'))
  expect(screen.queryByTestId('lab-waiting-session')).not.toBeInTheDocument()
})

test('the labs list closes an open lab from its row, after a confirmation; a draft has no close (owner 2026-12-05)', async () => {
  const b = backend()
  b.set({ id: 'l1', kind: 'live', title: 'TP Jointures', state: 'open', session_id: 's9', session_status: 'planned', session_at: SESSION.planned_for, opens_at: null, closes_at: null,
    exercises: 0, updated_at: '', body_md: '', created_at: '', files: [], exercises_list: [] })
  renderApp('/workspace/org-a/classes/k?tab=labs')
  expect(await screen.findByTestId('labs-l-l1-meta')).toHaveTextContent('visible par les étudiants au début de la séance')
  fireEvent.click(screen.getByTestId('labs-l-l1-close'))
  fireEvent.click(await screen.findByTestId('labs-l-l1-close-confirm-submit'))
  await waitFor(() => expect(b.current()?.state).toBe('closed'))
  await waitFor(() => expect(screen.queryByTestId('labs-l-l1-close')).not.toBeInTheDocument())
  expect(screen.getByTestId('labs-l-l1-state')).toHaveTextContent('Clos')
})
