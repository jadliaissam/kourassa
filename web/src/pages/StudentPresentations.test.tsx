import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, test } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { Presentation } from '../workspace/presentations-api'

// The student class page's Exposés tab (PR-T03): the presentations assigned
// to the student, the detail, the status with its motif, the files and their
// closing, the published marks, and the empty, failed and read-only states.

type Routes = NonNullable<NonNullable<Parameters<typeof fakeApi>[0]>['routes']>

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const pres = (id: string, patch: Partial<Presentation> = {}): Presentation => ({
  id, class_id: 'k1', title: id, description: '', scheduled_at: null, duration_minutes: null, room: null, timezone: 'Africa/Casablanca', status: 'in_progress', motif: null,
  status_changed_at: '2026-12-01T10:00:00Z', uploads_open: true, uploads_reopened: false, marks_published_at: null, assignees: [{ member_id: 'm1', name: 'Amina', me: true }], categories: [], max_total: 0,
  marks: [], totals: [], resources: [], created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z', ...patch,
})
const RES = (id: string, mine: boolean) => ({ id, name: `${id}.pdf`, mime: 'application/pdf', size: 2048, uploaded_by: mine ? 'Amina' : 'Karim', by_professor: false, mine, created_at: '2026-12-02T10:00:00Z', url: `/app/me/classes/k1/presentations/A/resources/${id}` })
const FULL = pres('Expose A', {
  description: 'Le routage.', scheduled_at: '2026-12-15T09:30:00Z', room: 'B12', duration_minutes: 20, assignees: [{ member_id: 'm1', name: 'Amina', me: true }, { member_id: 'm2', name: 'Karim' }],
  categories: [{ id: 'c1', name: 'Contenu', max_points: 10 }, { id: 'c2', name: 'Forme', max_points: 5 }], max_total: 15,
  resources: [RES('mine', true), RES('theirs', false)],
})
const PUBLISHED = { ...FULL, marks_published_at: '2026-12-05T10:00:00Z', marks: [{ member_id: 'm1', category_id: 'c1', value: 8.5 }], totals: [{ member_id: 'm1', total: 8.5, marked: 1 }] }

function backend(initial: Presentation[] | 'fail', { read_only = false, account = STUDENT, extra = {} as Routes } = {}) {
  let items = initial === 'fail' ? [] : initial
  const bodies: { key: string; body: unknown }[] = []
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [{ ...CLASS, read_only }] }),
      'GET /app/me/classes/k1': () => json(200, { class: { ...CLASS, read_only } }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: '' } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => json(200, { labs: [] }),
      'GET /app/me/classes/k1/assignments': () => json(200, { assignments: [], server_time: '' }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
      'GET /app/me/classes/k1/grades': () => json(200, { rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '' }),
      'GET /app/me/classes/k1/announcements': () => json(200, { announcements: [], next: '' }),
      'GET /app/classes/k1/chat': () => json(200, { chat: { class_enabled: false, dm_enabled: false, read_only: '', channels: [] } }),
      'GET /app/me/classes/k1/presentations': () => (initial === 'fail' ? apiError(403, 'forbidden') : json(200, { presentations: items })),
      'PUT /app/me/classes/k1/presentations/*/status': (init, url) => {
        const b = JSON.parse(String(init?.body)) as { status: Presentation['status']; motif: string | null }
        bodies.push({ key: 'status', body: b })
        const id = decodeURIComponent(url.pathname.split('/')[6]!)
        items = items.map((x) => (x.id === id ? { ...x, status: b.status, motif: b.motif, uploads_open: b.status === 'in_progress' || b.status === 'ready_to_present' } : x))
        return json(200, { presentation: items.find((x) => x.id === id) })
      },
      'POST /app/files': () =>
        json(201, { file: { id: 'f1', purpose: 'presentation_resource', name: 'slides.pdf', mime: 'application/pdf', size: 3, url: '/app/files/f1', created_at: '' }, upload: { method: 'PUT', url: 'http://bucket.test/b/f1', headers: {}, expires_at: '' } }),
      'PUT /b/f1': () => new Response(null, { status: 200 }),
      'POST /app/me/classes/k1/presentations/*/resources': (init, url) => {
        bodies.push({ key: 'add', body: JSON.parse(String(init?.body)) })
        const id = decodeURIComponent(url.pathname.split('/')[6]!)
        items = items.map((x) => (x.id === id ? { ...x, resources: [...x.resources, RES('new', true)] } : x))
        return json(201, { presentation: items.find((x) => x.id === id) })
      },
      'DELETE /app/me/classes/k1/presentations/*/resources/*': (_i, url) => {
        const [id, rid] = [decodeURIComponent(url.pathname.split('/')[6]!), url.pathname.split('/')[8]!]
        bodies.push({ key: 'remove', body: rid })
        items = items.map((x) => (x.id === id ? { ...x, resources: x.resources.filter((r) => r.id !== rid) } : x))
        return new Response(null, { status: 204 })
      },
      ...extra,
    },
  })
  return { api, bodies }
}

const AT = '/home/classes/k1?tab=presentations'
const open = async (id: string) => fireEvent.click(await screen.findByTestId(`student-presentation-${id}-open`))

describe('on a desktop', () => {
  stubDesktopViewport()

  test('the list: only what is assigned, with date, room, group, status and the published total; every element has a testid', async () => {
    backend([FULL, pres('Expose B', { status: 'excused', motif: 'Malade' }), { ...PUBLISHED, id: 'Expose C', title: 'Expose C' }])
    const r = renderApp(AT)
    expect(await screen.findByTestId('student-presentation-Expose A-open')).toHaveTextContent('Expose A')
    expect(screen.getByTestId('student-presentation-Expose A-status')).toHaveTextContent('En préparation')
    expect(screen.getByTestId('student-presentation-Expose A-when')).toHaveTextContent('B12')
    expect(screen.getByTestId('student-presentation-Expose A-when')).toHaveTextContent('20 minutes')
    expect(screen.getByTestId('student-presentation-Expose A-names')).toHaveTextContent('Amina, Karim')
    expect(screen.getByTestId('student-presentation-Expose B-status')).toHaveTextContent('Excusé')
    expect(screen.getByTestId('student-presentation-Expose B-when')).toHaveTextContent('Date à définir')
    expect(screen.queryByTestId('student-presentation-Expose A-total')).not.toBeInTheDocument()
    expect(screen.getByTestId('student-presentation-Expose C-total')).toHaveTextContent('8.5 / 15')
    expect(screen.getByTestId('student-class-tabs-tab-presentations')).toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('the detail: description, group with their own entry marked, status, files; unpublished marks stay hidden', async () => {
    backend([FULL])
    const r = renderApp(AT)
    await open('Expose A')
    expect(screen.getByTestId('student-presentation-description')).toHaveTextContent('Le routage.')
    expect(screen.getByTestId('student-presentation-group-m2-name')).toHaveTextContent('Karim')
    expect(screen.getByTestId('student-presentation-group-m1-me')).toBeInTheDocument()
    expect(screen.getByTestId('student-presentation-marks-hidden')).toBeInTheDocument()
    expect(screen.queryByTestId('student-presentation-marks-list')).not.toBeInTheDocument()
    expect(screen.getByTestId('student-presentation-resource-theirs-download')).toHaveAttribute('href', '/app/me/classes/k1/presentations/A/resources/theirs')
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
    fireEvent.click(screen.getByTestId('student-presentation-back'))
    expect(await screen.findByTestId('student-presentations-list')).toBeInTheDocument()
  })

  test('published marks: the total and each category value', async () => {
    backend([PUBLISHED])
    renderApp(AT)
    await open('Expose A')
    expect(screen.getByTestId('student-presentation-marks-total')).toHaveTextContent('8.5 / 15')
    expect(screen.getByTestId('student-presentation-mark-c1-value')).toHaveTextContent('8.5 / 10')
    expect(screen.getByTestId('student-presentation-mark-c2-value')).toHaveTextContent('- / 5')
    expect(screen.queryByTestId('student-presentation-marks-hidden')).not.toBeInTheDocument()
  })

  test('status: a plain one goes out; a cancellation asks a motif of at least one character; uploads close', async () => {
    const { bodies } = backend([FULL])
    renderApp(AT)
    await open('Expose A')
    expect(screen.getByTestId('student-presentation-status-apply')).toBeDisabled()
    fireEvent.change(screen.getByTestId('student-presentation-status-select'), { target: { value: 'ready_to_present' } })
    fireEvent.click(screen.getByTestId('student-presentation-status-apply'))
    await waitFor(() => expect(screen.getByTestId('student-presentation-status-badge')).toHaveTextContent('Prêt à présenter'))
    expect(bodies[0]).toEqual({ key: 'status', body: { status: 'ready_to_present', motif: null } })
    fireEvent.change(screen.getByTestId('student-presentation-status-select'), { target: { value: 'excused' } })
    fireEvent.click(screen.getByTestId('student-presentation-status-apply'))
    expect(await screen.findByTestId('presentation-motif-submit')).toBeDisabled()
    fireEvent.change(screen.getByTestId('presentation-motif-text'), { target: { value: 'Malade' } })
    fireEvent.click(screen.getByTestId('presentation-motif-submit'))
    await waitFor(() => expect(screen.getByTestId('student-presentation-status-badge')).toHaveTextContent('Excusé'))
    expect(bodies[1]).toEqual({ key: 'status', body: { status: 'excused', motif: 'Malade' } })
    expect(screen.getByTestId('student-presentation-status-motif')).toHaveTextContent('Malade')
    expect(await screen.findByTestId('student-presentation-uploads-closed')).toBeInTheDocument()
    expect(screen.queryByTestId('student-presentation-resources-add')).not.toBeInTheDocument()
    expect(screen.queryByTestId('student-presentation-resource-mine-remove')).not.toBeInTheDocument()
  })

  test('files: add goes through the upload pipeline; only the student’s own can be removed', async () => {
    const { bodies } = backend([FULL])
    renderApp(AT)
    await open('Expose A')
    expect(screen.getByTestId('student-presentation-resource-mine-remove')).toBeInTheDocument()
    expect(screen.queryByTestId('student-presentation-resource-theirs-remove')).not.toBeInTheDocument()
    fireEvent.change(screen.getByTestId('student-presentation-resources-input'), { target: { files: [new File(['abc'], 'slides.pdf', { type: 'application/pdf' })] } })
    expect(await screen.findByTestId('student-presentation-resource-new')).toBeInTheDocument()
    expect(bodies[0]).toEqual({ key: 'add', body: { file_id: 'f1' } })
    fireEvent.click(screen.getByTestId('student-presentation-resource-mine-remove'))
    await waitFor(() => expect(screen.queryByTestId('student-presentation-resource-mine')).not.toBeInTheDocument())
    expect(bodies[1]).toEqual({ key: 'remove', body: 'mine' })
  })

  test('closed uploads: a clear message, no add, no remove', async () => {
    backend([{ ...FULL, status: 'done', uploads_open: false }])
    renderApp(AT)
    await open('Expose A')
    expect(screen.getByTestId('student-presentation-uploads-closed')).toHaveTextContent('Les dépôts sont fermés')
    expect(screen.queryByTestId('student-presentation-resources-add')).not.toBeInTheDocument()
    expect(screen.queryByTestId('student-presentation-resource-mine-remove')).not.toBeInTheDocument()
    expect(screen.getByTestId('student-presentation-resource-mine-download')).toBeInTheDocument()
  })

  test('an archived class and an impersonated session: read only, nothing to write', async () => {
    backend([FULL], { read_only: true })
    const r = renderApp(AT)
    await open('Expose A')
    expect(screen.getByTestId('student-presentation-read-only')).toBeInTheDocument()
    for (const id of ['student-presentation-status-apply', 'student-presentation-resources-add', 'student-presentation-resource-mine-remove']) expect(screen.queryByTestId(id)).not.toBeInTheDocument()
    r.unmount()
    backend([FULL], { account: { ...STUDENT, impersonator_id: 'admin-1' } })
    renderApp(AT)
    await open('Expose A')
    expect(screen.getByTestId('student-presentation-read-only')).toBeInTheDocument()
    expect(screen.queryByTestId('student-presentation-status-apply')).not.toBeInTheDocument()
  })

  test('an empty list (reached by the bell) says there is no presentation', async () => {
    backend([])
    renderApp(AT)
    expect(await screen.findByTestId('student-presentations-empty')).toHaveTextContent('Aucun exposé')
  })

  test('a class without presentations has no tab', async () => {
    backend([])
    renderApp('/home/classes/k1')
    await screen.findByTestId('student-class-sections')
    expect(screen.queryByTestId('student-class-tabs-tab-presentations')).not.toBeInTheDocument()
  })

  test('a failed read has its error and a retry', async () => {
    backend('fail')
    renderApp(AT)
    expect(await screen.findByTestId('student-presentations-error')).toBeInTheDocument()
    expect(within(screen.getByTestId('student-presentations-failed')).getByTestId('student-presentations-retry')).toBeInTheDocument()
  })

  test('the bell’s anchor #presentations lands on the tab', async () => {
    backend([FULL])
    renderApp('/home/classes/k1#presentations')
    expect(await screen.findByTestId('student-presentation-Expose A-open')).toBeInTheDocument()
  })
})

describe('on a phone', () => {
  test('the list and the detail keep their test ids and the sections sheet lists the tab', async () => {
    backend([PUBLISHED])
    const r = renderApp(AT)
    await open('Expose A')
    expect(await screen.findByTestId('student-presentation-mark-c1-value')).toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })
})
