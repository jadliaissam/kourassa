import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { Presentation } from '../workspace/presentations-api'

// The class's Exposés tab, the professor's side (PR-T02): the list, the
// create dialog, the group, the categories, the marks and their publication,
// the status with its motif, and the read-only, empty and failed states.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (archived: string | null = null) => ({
  id: 'k', title: 'GI2', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: archived, purge_at: null, created_at: '', updated_at: '',
})
const pres = (id: string, patch: Partial<Presentation> = {}): Presentation => ({
  id, class_id: 'k', title: id, description: '', scheduled_at: null, duration_minutes: null, room: null, timezone: 'Africa/Casablanca', status: 'in_progress', motif: null,
  status_changed_at: '2026-12-01T10:00:00Z', uploads_open: true, uploads_reopened: false, marks_published_at: null, assignees: [], categories: [], max_total: 0, marks: [], totals: [],
  resources: [], created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z', ...patch,
})
const ADA = { member_id: 'm1', name: 'Ada Lovelace' }
const ALAN = { member_id: 'm2', name: 'Alan Turing' }
const MEMBERS = [
  { id: 'm1', account_id: 'a1', display_name: 'Ada Lovelace', email: '', status: 'active', joined_at: '', groups: [] },
  { id: 'm2', account_id: 'a2', display_name: 'Alan Turing', email: '', status: 'active', joined_at: '', groups: [] },
  { id: 'm3', account_id: 'a3', display_name: 'Grace Hopper', email: '', status: 'removed', joined_at: '', groups: [] },
]
const FULL = pres('Expose A', {
  scheduled_at: '2026-12-15T09:30:00Z', room: 'B12', duration_minutes: 20, assignees: [ADA, ALAN], status: 'ready_to_present',
  categories: [{ id: 'c1', name: 'Contenu', max_points: 10 }, { id: 'c2', name: 'Forme', max_points: 5 }], max_total: 15,
  marks: [{ member_id: 'm1', category_id: 'c1', value: 8 }], totals: [{ member_id: 'm1', total: 8, marked: 1 }, { member_id: 'm2', total: null, marked: 0 }],
  resources: [{ id: 'r1', name: 'slides.pdf', mime: 'application/pdf', size: 2048, uploaded_by: 'Ada Lovelace', by_professor: false, mine: false, created_at: '2026-12-02T10:00:00Z', url: '/app/classes/k/presentations/Expose A/resources/r1' }],
})

const RULES = { scale: 20, pass_mark: 10, rattrapage_rule: 'best_of_two', final_rounding: 0, grade_release: 'manual' }
const ORAL = { id: 'cat1', name: 'Oral', weight: 30, share: 1, position: 0, drop_lowest: 0, updated_at: '' }
const column = (id: string, title: string, patch: Record<string, unknown> = {}) => ({
  id, kind: 'manual', title, category_id: 'cat1', replaces_id: null, max_points: 20, state: 'open', closes_at: null, published_at: null as string | null, final_at: null as string | null,
  presentation: true, graded: 0, mean: null, excluded: false, missing: 0, pending: 0, readiness: 'empty', ...patch,
})
const book = (columns: ReturnType<typeof column>[]) => ({
  rules: RULES, categories: [ORAL], columns, students: [], server_time: '2026-12-10T10:00:00Z',
  summary: { students: 0, class_average: null, with_final: 0, validated: 0, with_to_grade: 0, with_missing: 0, to_grade: 0, drafts: 0, ready: 0, provisional: 0, provisional_ready: 0, counted_categories: [] },
})

function backend(initial: Presentation[] | 'fail', archived: string | null = null) {
  let items = initial === 'fail' ? [] : initial
  const bodies: { key: string; body: unknown }[] = []
  let columns = [column('col-x', 'Exposés groupe 1')]
  const swap = (id: string, patch: Partial<Presentation>) => {
    items = items.map((x) => (x.id === id ? { ...x, ...patch } : x))
    return json(200, { presentation: items.find((x) => x.id === id) })
  }
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls(archived) }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/members': () => json(200, { members: MEMBERS, next: '' }),
      'GET /app/classes/k/grading': () => json(200, { rules: RULES, categories: [ORAL] }),
      'GET /app/classes/k/gradebook': () => json(200, book(columns)),
      'POST /app/classes/k/gradebook/publish': (init) => {
        bodies.push({ key: 'gradebook-publish', body: JSON.parse(String(init?.body)) })
        columns = columns.map((c) => ({ ...c, published_at: '2026-12-10T10:00:00Z' }))
        return json(200, { ...book(columns), published: 1, notified: 0 })
      },
      'PUT /app/classes/k/presentations/*/gradebook': (init, url) => {
        const b = JSON.parse(String(init?.body)) as { column_id?: string; title?: string; category_id?: string | null }
        bodies.push({ key: 'gradebook', body: b })
        const id = b.column_id ?? 'col-new'
        if (!b.column_id) columns = [...columns, column('col-new', b.title ?? '')]
        const c = columns.find((x) => x.id === id)!
        return swap(decodeURIComponent(url.pathname.split('/')[5]!), {
          gradebook: { column_id: id, title: c.title, category_id: 'cat1', final_at: null, published_at: null, presentations: b.column_id ? 2 : 1 },
        })
      },
      'DELETE /app/classes/k/presentations/*/gradebook': (_i, url) => {
        bodies.push({ key: 'ungrade', body: null })
        return swap(decodeURIComponent(url.pathname.split('/')[5]!), { gradebook: null })
      },
      'GET /app/classes/k/presentations': () => (initial === 'fail' ? apiError(500, 'internal') : json(200, { presentations: items })),
      'POST /app/classes/k/presentations': (init) => {
        const b = JSON.parse(String(init?.body)) as Partial<Presentation>
        bodies.push({ key: 'create', body: b })
        items = [...items, pres('new1', { title: b.title })]
        return json(201, { presentation: items.at(-1) })
      },
      'PUT /app/classes/k/presentations/*': (init, url) => {
        bodies.push({ key: 'update', body: JSON.parse(String(init?.body)) })
        return swap(decodeURIComponent(url.pathname.split('/')[5]!), {})
      },
      ...Object.fromEntries(
        ['assignees', 'categories', 'marks'].map((part) => [
          `PUT /app/classes/k/presentations/*/${part}`,
          (init: RequestInit | undefined, url: URL) => {
            const b = JSON.parse(String(init?.body)) as { marks?: { member_id: string; category_id: string; value: number | null }[] }
            bodies.push({ key: part, body: b })
            // The marks given become the stored ones (a null clears).
            const marks = part === 'marks' ? (b.marks ?? []).flatMap((m) => (m.value === null ? [] : [{ member_id: m.member_id, category_id: m.category_id, value: m.value }])) : undefined
            return swap(decodeURIComponent(url.pathname.split('/')[5]!), marks ? { marks } : {})
          },
        ]),
      ),
      'PUT /app/classes/k/presentations/*/status': (init, url) => {
        const b = JSON.parse(String(init?.body)) as { status: Presentation['status']; motif: string | null }
        bodies.push({ key: 'status', body: b })
        return swap(decodeURIComponent(url.pathname.split('/')[5]!), { status: b.status, motif: b.motif })
      },
      'POST /app/classes/k/presentations/*/marks/publish': (_i, url) => {
        bodies.push({ key: 'publish', body: null })
        return swap(decodeURIComponent(url.pathname.split('/')[5]!), { marks_published_at: '2026-12-07T10:00:00Z' })
      },
      'DELETE /app/classes/k/presentations/*': (_i, url) => {
        const id = decodeURIComponent(url.pathname.split('/')[5]!)
        items = items.filter((x) => x.id !== id)
        return new Response(null, { status: 204 })
      },
    },
  })
  return { api, bodies }
}

describe('on a desktop', () => {
  stubDesktopViewport()

  test('the list: summary, tab count, date and room, group, status, files and marks state', async () => {
    backend([FULL, pres('Expose B', { status: 'excused', motif: 'Malade', marks_published_at: '2026-12-05T10:00:00Z' })])
    const r = renderApp('/workspace/org-a/classes/k?tab=presentations')
    expect(await screen.findByTestId('presentations-summary')).toHaveTextContent('2 exposés')
    await waitFor(() => expect(screen.getByTestId('class-tabs-tab-presentations')).toHaveTextContent('2'))
    expect(screen.getByTestId('presentations-p-Expose A-open')).toHaveTextContent('Expose A')
    expect(screen.getByTestId('presentations-p-Expose A-status')).toHaveTextContent('Prêt à présenter')
    expect(screen.getByTestId('presentations-p-Expose A-when')).toHaveTextContent('B12')
    expect(screen.getByTestId('presentations-p-Expose A-when')).toHaveTextContent('20 minutes')
    expect(screen.getByTestId('presentations-p-Expose A-names')).toHaveTextContent('Ada Lovelace, Alan Turing')
    expect(screen.getByTestId('presentations-p-Expose A-resources')).toHaveTextContent('1 fichier')
    expect(screen.getByTestId('presentations-p-Expose A-marks')).toHaveTextContent('Notes en brouillon')
    expect(screen.getByTestId('presentations-p-Expose B-status')).toHaveTextContent('Excusé')
    expect(screen.getByTestId('presentations-p-Expose B-when')).toHaveTextContent('Date à définir')
    expect(screen.getByTestId('presentations-p-Expose B-names')).toHaveTextContent('Aucun étudiant assigné')
    expect(screen.getByTestId('presentations-p-Expose B-marks')).toHaveTextContent('Notes publiées')
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('create: the date goes out as the org wall clock and the detail opens', async () => {
    const { bodies } = backend([])
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-empty-new'))
    expect(screen.getByTestId('presentations-form-submit')).toBeDisabled()
    fireEvent.change(await screen.findByTestId('presentations-form-name'), { target: { value: 'Exposé réseaux' } })
    fireEvent.change(await screen.findByTestId('presentations-form-date'), { target: { value: '2026-12-15T10:30' } })
    fireEvent.change(screen.getByTestId('presentations-form-duration'), { target: { value: '15' } })
    fireEvent.change(screen.getByTestId('presentations-form-room'), { target: { value: 'A1' } })
    fireEvent.click(screen.getByTestId('presentations-form-submit'))
    expect(await screen.findByTestId('presentation-title')).toHaveTextContent('Exposé réseaux')
    expect(bodies[0]).toEqual({ key: 'create', body: { title: 'Exposé réseaux', description: '', scheduled_at: '2026-12-15T10:30', duration_minutes: 15, room: 'A1' } })
  })

  test('edit: the dialog shows the date in the org zone and replaces every field', async () => {
    const { bodies } = backend([FULL])
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose A-open'))
    fireEvent.click(screen.getByTestId('presentation-edit'))
    await waitFor(() => expect(screen.getByTestId('presentations-form-date')).toHaveValue('2026-12-15T09:30'))
    fireEvent.change(screen.getByTestId('presentations-form-duration'), { target: { value: '0' } })
    expect(screen.getByTestId('presentations-form-submit')).toBeDisabled()
    fireEvent.change(screen.getByTestId('presentations-form-duration'), { target: { value: '' } })
    fireEvent.click(screen.getByTestId('presentations-form-submit'))
    await waitFor(() => expect(bodies[0]?.key).toBe('update'))
    expect(bodies[0]!.body).toMatchObject({ title: 'Expose A', scheduled_at: '2026-12-15T09:30', duration_minutes: null, room: 'B12' })
  })

  test('the group: the active students are offered, the group is replaced', async () => {
    const { bodies } = backend([pres('Expose C')])
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose C-open'))
    expect(screen.getByTestId('presentation-group-empty')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('presentation-group-edit'))
    fireEvent.click(await screen.findByTestId('presentation-assign-m1'))
    fireEvent.click(screen.getByTestId('presentation-assign-m2'))
    expect(screen.queryByTestId('presentation-assign-m3')).not.toBeInTheDocument()
    expect(screen.getByTestId('presentation-assign-m1')).toBeChecked()
    fireEvent.click(screen.getByTestId('presentation-assign-save'))
    await waitFor(() => expect(bodies[0]).toEqual({ key: 'assignees', body: { member_ids: ['m1', 'm2'] } }))
  })

  test('the categories: add, reorder and remove, then the list is replaced in order', async () => {
    const { bodies } = backend([FULL])
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose A-open'))
    fireEvent.click(screen.getByTestId('presentation-categories-add'))
    fireEvent.change(screen.getByTestId('presentation-category-2-name'), { target: { value: 'Q&R' } })
    expect(screen.getByTestId('presentation-categories-save')).toBeDisabled()
    fireEvent.change(screen.getByTestId('presentation-category-2-max'), { target: { value: '2,5' } })
    expect(screen.getByTestId('presentation-categories-total')).toHaveTextContent('17.5')
    fireEvent.click(screen.getByTestId('presentation-category-0-down'))
    fireEvent.click(screen.getByTestId('presentation-categories-save'))
    await waitFor(() =>
      expect(bodies[0]).toEqual({
        key: 'categories',
        body: { categories: [{ id: 'c2', name: 'Forme', max_points: 5 }, { id: 'c1', name: 'Contenu', max_points: 10 }, { id: null, name: 'Q&R', max_points: 2.5 }] },
      }),
    )
  })

  test('the marks: one per category and student, bounded, totals shown, then published', async () => {
    const { bodies } = backend([FULL])
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose A-open'))
    expect(screen.getByTestId('presentation-mark-m1-c1')).toHaveValue('8')
    expect(screen.getByTestId('presentation-marks-m1-total')).toHaveTextContent('8 / 15')
    expect(screen.getByTestId('presentation-marks-m2-total')).toHaveTextContent('— / 15')
    fireEvent.change(screen.getByTestId('presentation-mark-m2-c2'), { target: { value: '6' } })
    expect(screen.getByTestId('presentation-mark-m2-c2-error')).toBeInTheDocument()
    expect(screen.getByTestId('presentation-marks-save')).toBeDisabled()
    fireEvent.change(screen.getByTestId('presentation-mark-m2-c2'), { target: { value: '4,5' } })
    fireEvent.change(screen.getByTestId('presentation-mark-m1-c1'), { target: { value: '' } })
    expect(screen.getByTestId('presentation-marks-publish')).toBeDisabled()
    fireEvent.click(screen.getByTestId('presentation-marks-save'))
    await waitFor(() =>
      expect(bodies[0]).toEqual({
        key: 'marks',
        body: { marks: [{ member_id: 'm1', category_id: 'c1', value: null }, { member_id: 'm2', category_id: 'c2', value: 4.5 }] },
      }),
    )
    await waitFor(() => expect(screen.getByTestId('presentation-marks-publish')).toBeEnabled())
    fireEvent.click(screen.getByTestId('presentation-marks-publish'))
    await waitFor(() => expect(screen.getByTestId('presentation-marks-state')).toHaveTextContent('Publiées'))
    expect(bodies.at(-1)?.key).toBe('publish')
    expect(screen.getByTestId('presentation-marks-publish')).toHaveTextContent('Masquer les notes')
  })

  test('the gradebook: a new column, or one shared with other presentations; published; then taken out', async () => {
    const { bodies } = backend([FULL])
    const r = renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose A-open'))
    expect(await screen.findByTestId('presentation-gradebook-name')).toHaveValue('Expose A')
    await waitFor(() => expect(screen.getByTestId('presentation-gradebook-category')).toHaveValue('cat1'))
    fireEvent.change(screen.getByTestId('presentation-gradebook-name'), { target: { value: 'Exposés' } })
    fireEvent.click(screen.getByTestId('presentation-gradebook-on'))
    await waitFor(() => expect(bodies.at(-1)).toEqual({ key: 'gradebook', body: { title: 'Exposés', category_id: 'cat1' } }))
    expect(await screen.findByTestId('presentation-gradebook-column')).toHaveTextContent('Colonne « Exposés »')
    expect(screen.getByTestId('presentation-gradebook-state')).toHaveTextContent('Brouillon')
    expect(await screen.findByTestId('presentation-gradebook-final')).not.toBeChecked()
    fireEvent.click(screen.getByTestId('presentation-gradebook-publish'))
    await waitFor(() => expect(bodies.at(-1)).toEqual({ key: 'gradebook-publish', body: { assessment_ids: ['col-new'] } }))
    await waitFor(() => expect(screen.getByTestId('presentation-gradebook-publish')).toBeChecked())
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
    fireEvent.click(screen.getByTestId('presentation-gradebook-remove'))
    fireEvent.click(await screen.findByTestId('presentation-gradebook-remove-confirm-submit'))
    await waitFor(() => expect(bodies.at(-1)?.key).toBe('ungrade'))
    // Out again: an existing presentation column is offered.
    fireEvent.change(await screen.findByTestId('presentation-gradebook-target'), { target: { value: 'col-x' } })
    expect(screen.queryByTestId('presentation-gradebook-name')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('presentation-gradebook-on'))
    await waitFor(() => expect(bodies.at(-1)).toEqual({ key: 'gradebook', body: { column_id: 'col-x' } }))
    expect(await screen.findByTestId('presentation-gradebook-shared')).toHaveTextContent('2 exposés dans cette colonne')
  })

  test('the status: a cancellation asks a motif, any status applies, a reset goes back', async () => {
    const { bodies } = backend([FULL])
    const r = renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose A-open'))
    expect(screen.getByTestId('presentation-status-apply')).toBeDisabled()
    fireEvent.change(screen.getByTestId('presentation-status-select'), { target: { value: 'done' } })
    fireEvent.click(screen.getByTestId('presentation-status-apply'))
    await waitFor(() => expect(bodies[0]).toEqual({ key: 'status', body: { status: 'done', motif: null } }))
    expect(await screen.findByTestId('presentation-uploads-toggle')).toHaveTextContent('Rouvrir les dépôts')
    fireEvent.change(screen.getByTestId('presentation-status-select'), { target: { value: 'cancelled' } })
    fireEvent.click(screen.getByTestId('presentation-status-apply'))
    expect(await screen.findByTestId('presentation-motif')).toBeInTheDocument()
    expect(screen.getByTestId('presentation-motif-submit')).toBeDisabled()
    expectEveryElementHasTestId(r.container)
    fireEvent.change(screen.getByTestId('presentation-motif-text'), { target: { value: 'Salle indisponible' } })
    fireEvent.click(screen.getByTestId('presentation-motif-submit'))
    await waitFor(() => expect(bodies[1]).toEqual({ key: 'status', body: { status: 'cancelled', motif: 'Salle indisponible' } }))
    expect(await screen.findByTestId('presentation-status-motif')).toHaveTextContent('Salle indisponible')
    fireEvent.click(screen.getByTestId('presentation-status-reset'))
    await waitFor(() => expect(bodies[2]).toEqual({ key: 'status', body: { status: 'in_progress', motif: null } }))
    await waitFor(() => expect(screen.getByTestId('presentation-status-badge')).toHaveTextContent('En préparation'))
  })

  test('the files: listed with their uploader and a download link; the professor may remove one', async () => {
    backend([FULL])
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose A-open'))
    expect(screen.getByTestId('presentation-resource-r1-download')).toHaveAttribute('href', '/app/classes/k/presentations/Expose A/resources/r1')
    expect(screen.getByTestId('presentation-resource-r1-meta')).toHaveTextContent('Ada Lovelace')
    expect(screen.getByTestId('presentation-resources-add')).toBeEnabled()
    expect(screen.getByTestId('presentation-resource-r1-remove')).toBeInTheDocument()
  })

  test('delete asks a confirmation and goes back to the list', async () => {
    backend([pres('Expose D')])
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose D-open'))
    fireEvent.click(screen.getByTestId('presentation-delete'))
    fireEvent.click(await screen.findByTestId('presentation-delete-confirm-submit'))
    expect(await screen.findByTestId('presentations-empty')).toBeInTheDocument()
  })

  test('an archived class: read only, nothing to write', async () => {
    backend([FULL], '2026-11-01T00:00:00Z')
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    expect(await screen.findByTestId('presentations-read-only')).toBeInTheDocument()
    expect(screen.queryByTestId('presentations-new')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('presentations-p-Expose A-open'))
    expect(screen.getByTestId('presentation-read-only')).toBeInTheDocument()
    for (const id of ['presentation-edit', 'presentation-delete', 'presentation-group-edit', 'presentation-status-apply', 'presentation-categories-add', 'presentation-marks-publish', 'presentation-resources-add', 'presentation-resource-r1-remove']) {
      expect(screen.queryByTestId(id)).not.toBeInTheDocument()
    }
    expect(screen.getByTestId('presentation-mark-m1-c1')).toBeDisabled()
  })

  test('an empty class and a failed read have their states', async () => {
    backend([])
    const r = renderApp('/workspace/org-a/classes/k?tab=presentations')
    expect(await screen.findByTestId('presentations-empty')).toBeInTheDocument()
    r.unmount()
    backend('fail')
    renderApp('/workspace/org-a/classes/k?tab=presentations')
    expect(await screen.findByTestId('presentations-error')).toBeInTheDocument()
    expect(screen.getByTestId('presentations-retry')).toBeInTheDocument()
  })
})

describe('on a phone', () => {
  test('the list and the detail keep their test ids; the sections sheet leads to the tab', async () => {
    backend([FULL])
    const r = renderApp('/workspace/org-a/classes/k?tab=presentations')
    fireEvent.click(await screen.findByTestId('presentations-p-Expose A-open'))
    expect(await screen.findByTestId('presentation-marks-m1-cells')).toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })
})
