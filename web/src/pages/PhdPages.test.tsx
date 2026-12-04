import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type {
  PhdComment,
  PhdCommentInput,
  PhdCreateInput,
  PhdPatchInput,
  PhdProfessorOption,
  PhdRecord,
  PhdStage,
  PhdStageCreateInput,
  PhdStagePatchInput,
  PhdStudentOption,
} from '../workspace/phd-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }]

const STUDENTS_POOL: PhdStudentOption[] = [
  { id: 'stu-1', display_name: 'Amina Bennani', email: 'amina@etu.test', institutional_id: 'CNE-101' },
  { id: 'stu-2', display_name: 'Youssef Alami', email: 'youssef@etu.test', institutional_id: 'CNE-102' },
]

const PROFESSORS_POOL: PhdProfessorOption[] = [
  { id: PROF.id, display_name: PROF.display_name, email: PROF.email },
  { id: 'prof-2', display_name: 'Karim Co', email: 'karim@uh2.test' },
  { id: 'prof-3', display_name: 'Salma Co', email: 'salma@uh2.test' },
]

function makePhd(over: Partial<PhdRecord> & Pick<PhdRecord, 'id' | 'title'>): PhdRecord {
  return {
    org_id: 'org-a',
    supervisor_id: PROF.id,
    supervisor_name: PROF.display_name,
    role: 'supervisor',
    student: { id: 'stu-1', display_name: 'Amina Bennani', email: 'amina@etu.test', institutional_id: 'CNE-101' },
    abstract_md: '',
    laboratory: 'LRI',
    specialty: 'IA',
    enrollment_year: 2026,
    state: 'active',
    started_on: null,
    defended_on: null,
    read_only: false,
    created_at: '2026-11-10T10:00:00Z',
    updated_at: '2026-11-10T10:00:00Z',
    cosupervisors: [],
    ...over,
  }
}

function phdBackend(
  initial: PhdRecord[],
  opts?: {
    pageSize?: number
    comments?: PhdComment[]
    stages?: PhdStage[]
  },
) {
  const records = structuredClone(initial)
  const comments = structuredClone(opts?.comments ?? [])
  const stages = structuredClone(opts?.stages ?? [])
  const pageSize = opts?.pageSize ?? 50
  let seq = 0
  let cSeq = 0
  let sSeq = 0

  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/phd': (_init, url) => {
        const state = url.searchParams.get('state')
        const cursor = url.searchParams.get('cursor')
        const filtered = records.filter((p) => !state || p.state === state)
        const start = cursor ? Number(cursor) : 0
        const slice = filtered.slice(start, start + pageSize)
        const next = start + pageSize < filtered.length ? String(start + pageSize) : ''
        return json(200, { phds: slice, next })
      },
      'POST /app/phd': (init) => {
        const b = JSON.parse(String(init!.body)) as PhdCreateInput
        if (!b.title.trim()) return apiError(400, 'invalid_title')
        const stu = STUDENTS_POOL.find((s) => s.id === b.student_id)
        if (!stu) return apiError(400, 'invalid_account')
        const p = makePhd({
          id: `phd-${++seq}`,
          title: b.title.trim(),
          student: { id: stu.id, display_name: stu.display_name, email: stu.email, institutional_id: stu.institutional_id },
          abstract_md: b.abstract_md ?? '',
          laboratory: b.laboratory ?? '',
          specialty: b.specialty ?? '',
          enrollment_year: b.enrollment_year,
          started_on: b.started_on ?? null,
        })
        records.unshift(p)
        return json(201, { phd: p })
      },
      'GET /app/phd/students': (_init, url) => {
        const q = (url.searchParams.get('q') ?? '').trim().toLowerCase()
        const matched = q
          ? STUDENTS_POOL.filter(
              (s) =>
                s.display_name.toLowerCase().includes(q) ||
                s.email.toLowerCase().includes(q) ||
                (s.institutional_id ?? '').toLowerCase().includes(q),
            )
          : STUDENTS_POOL
        return json(200, { students: matched })
      },
      'GET /app/phd/professors': (_init, url) => {
        const q = (url.searchParams.get('q') ?? '').trim().toLowerCase()
        const matched = q
          ? PROFESSORS_POOL.filter(
              (p) => p.display_name.toLowerCase().includes(q) || p.email.toLowerCase().includes(q),
            )
          : PROFESSORS_POOL
        return json(200, { professors: matched })
      },
      'GET /app/phd/*/stages': (_init, url) => {
        const id = url.pathname.split('/')[3] ?? ''
        const filtered = stages.filter((s) => s.phd_id === id).sort((a, b) => a.position - b.position)
        return json(200, { stages: filtered })
      },
      'POST /app/phd/*/stages': (init, url) => {
        const id = url.pathname.split('/')[3] ?? ''
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        if (p.role === 'cosupervisor') return apiError(403, 'forbidden')
        if (p.read_only || p.state === 'archived') return apiError(409, 'phd_archived')
        const b = JSON.parse(String(init!.body)) as PhdStageCreateInput
        if (!b.title.trim()) return apiError(400, 'invalid_title')
        const existing = stages.filter((s) => s.phd_id === id)
        const st: PhdStage = {
          id: `st-${++sSeq}`,
          phd_id: id,
          title: b.title.trim(),
          description_md: b.description_md ?? '',
          status: 'todo',
          due_on: b.due_on ?? null,
          position: existing.length,
          completed_at: null,
          created_by: PROF.id,
          created_at: '2026-11-11T10:00:00Z',
          updated_at: '2026-11-11T10:00:00Z',
        }
        stages.push(st)
        return json(201, { stage: st })
      },
      'PUT /app/phd/*/stages/reorder': (init, url) => {
        const id = url.pathname.split('/')[3] ?? ''
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        if (p.role === 'cosupervisor') return apiError(403, 'forbidden')
        if (p.read_only || p.state === 'archived') return apiError(409, 'phd_archived')
        const { ids } = JSON.parse(String(init!.body)) as { ids: string[] }
        ids.forEach((stageId, idx) => {
          const st = stages.find((s) => s.id === stageId && s.phd_id === id)
          if (st) st.position = idx
        })
        const ordered = stages.filter((s) => s.phd_id === id).sort((a, b) => a.position - b.position)
        return json(200, { stages: ordered })
      },
      'PATCH /app/phd/*/stages/*': (init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3] ?? ''
        const stageId = parts[5] ?? ''
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        if (p.role === 'cosupervisor') return apiError(403, 'forbidden')
        if (p.read_only || p.state === 'archived') return apiError(409, 'phd_archived')
        const st = stages.find((s) => s.id === stageId && s.phd_id === id)
        if (!st) return apiError(404, 'not_found')
        const b = JSON.parse(String(init!.body)) as PhdStagePatchInput
        if (b.title !== undefined) {
          if (!b.title.trim()) return apiError(400, 'invalid_title')
          st.title = b.title.trim()
        }
        if (b.description_md !== undefined) st.description_md = b.description_md
        if (b.due_on !== undefined) st.due_on = b.due_on
        if (b.status !== undefined) {
          st.status = b.status
          st.completed_at = b.status === 'done' ? '2026-11-12T10:00:00Z' : null
        }
        st.updated_at = '2026-11-12T10:00:00Z'
        return json(200, { stage: st })
      },
      'DELETE /app/phd/*/stages/*': (_init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3] ?? ''
        const stageId = parts[5] ?? ''
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        if (p.role === 'cosupervisor') return apiError(403, 'forbidden')
        if (p.read_only || p.state === 'archived') return apiError(409, 'phd_archived')
        const idx = stages.findIndex((s) => s.id === stageId && s.phd_id === id)
        if (idx >= 0) stages.splice(idx, 1)
        return new Response(null, { status: 204 })
      },
      'GET /app/phd/*/comments': (_init, url) => {
        const id = url.pathname.split('/')[3] ?? ''
        const filtered = comments.filter((c) => c.phd_id === id)
        return json(200, { comments: filtered, next: '' })
      },
      'POST /app/phd/*/comments': (init, url) => {
        const id = url.pathname.split('/')[3] ?? ''
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        // A co-supervisor's read_only is the role's (no edits), not the record's: comments stay open.
        if (p.state === 'archived' || (p.read_only && p.role !== 'cosupervisor')) return apiError(409, 'phd_archived')
        const b = JSON.parse(String(init!.body)) as PhdCommentInput
        if (!b.body_md.trim()) return apiError(400, 'invalid_body')
        const c: PhdComment = {
          id: `c-${++cSeq}`,
          phd_id: id,
          author_id: PROF.id,
          author_name: PROF.display_name,
          author_kind: 'professor',
          target_kind: b.target_kind ?? 'record',
          target_id: b.target_id ?? null,
          body_md: b.body_md.trim(),
          created_at: '2026-11-11T12:00:00Z',
        }
        comments.unshift(c)
        return json(201, { comment: c })
      },
      'GET /app/phd/*': (_init, url) => {
        const id = url.pathname.split('/').pop() ?? ''
        const p = records.find((x) => x.id === id)
        return p ? json(200, { phd: p }) : apiError(404, 'not_found')
      },
      'PATCH /app/phd/*': (init, url) => {
        const id = url.pathname.split('/').pop() ?? ''
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        if (p.role === 'cosupervisor') return apiError(403, 'forbidden')
        const b = JSON.parse(String(init!.body)) as PhdPatchInput
        if (b.title !== undefined) {
          if (!b.title.trim()) return apiError(400, 'invalid_title')
          p.title = b.title.trim()
        }
        if (b.laboratory !== undefined) p.laboratory = b.laboratory
        if (b.specialty !== undefined) p.specialty = b.specialty
        if (b.enrollment_year !== undefined) p.enrollment_year = b.enrollment_year
        if (b.abstract_md !== undefined) p.abstract_md = b.abstract_md
        if (b.started_on !== undefined) p.started_on = b.started_on
        if (b.defended_on !== undefined) p.defended_on = b.defended_on
        if (b.state !== undefined) {
          p.state = b.state
          p.read_only = b.state === 'archived'
        }
        p.updated_at = `2026-11-10T10:0${++seq}:00Z`
        return json(200, { phd: p })
      },
      'DELETE /app/phd/*/cosupervisors/*': (_init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3]!
        const profId = parts[5]!
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        p.cosupervisors = p.cosupervisors.filter((c) => c.professor_id !== profId)
        return new Response(null, { status: 204 })
      },
      'DELETE /app/phd/*': (_init, url) => {
        const id = url.pathname.split('/')[3]!
        const idx = records.findIndex((x) => x.id === id)
        if (idx >= 0) records.splice(idx, 1)
        return new Response(null, { status: 204 })
      },
      'POST /app/phd/*/cosupervisors': (init, url) => {
        const id = url.pathname.split('/')[3] ?? ''
        const p = records.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        const b = JSON.parse(String(init!.body)) as { professor_id: string }
        const prof = PROFESSORS_POOL.find((o) => o.id === b.professor_id)
        if (!prof) return apiError(400, 'invalid_account')
        p.cosupervisors = [
          ...p.cosupervisors,
          { professor_id: prof.id, display_name: prof.display_name, email: prof.email, added_at: '2026-11-10T12:00:00Z' },
        ]
        return json(201, { phd: p })
      },
    },
  })

  return { records, comments, calls }
}

test('phd list: filters by state, paginates, and creates a new record', async () => {
  phdBackend(
    [
      makePhd({ id: 'phd-1', title: 'Vision par ordinateur', state: 'active', role: 'supervisor' }),
      makePhd({ id: 'phd-2', title: 'Réseaux de capteurs', state: 'defended', role: 'cosupervisor' }),
      makePhd({ id: 'phd-3', title: 'Calcul distribué', state: 'suspended', role: 'supervisor' }),
    ],
    { pageSize: 2 },
  )

  const { container } = renderApp('/workspace/org-a/phd')
  expect(await screen.findByTestId('phd-link-phd-1')).toHaveTextContent('Vision par ordinateur')
  expect(screen.getByTestId('phd-item-role-phd-1')).toHaveTextContent('Directeur')
  expect(screen.getByTestId('phd-item-role-phd-2')).toHaveTextContent('Co-encadrant')
  expect(screen.queryByTestId('phd-link-phd-3')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('phd-load-more'))
  expect(await screen.findByTestId('phd-link-phd-3')).toHaveTextContent('Calcul distribué')

  fireEvent.click(screen.getByTestId('phd-state-defended'))
  expect(await screen.findByTestId('phd-link-phd-2')).toHaveTextContent('Réseaux de capteurs')
  expect(screen.queryByTestId('phd-link-phd-1')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('phd-new'))
  expect(await screen.findByTestId('phd-create-modal')).toBeInTheDocument()
  fireEvent.click(await screen.findByTestId('phd-create-student-pick-stu-1'))
  fireEvent.change(screen.getByTestId('phd-create-title'), { target: { value: 'Apprentissage fédéré' } })
  fireEvent.change(screen.getByTestId('phd-create-laboratory'), { target: { value: 'LRI' } })
  fireEvent.click(screen.getByTestId('phd-create-submit'))

  expect(await screen.findByTestId('phd-detail-header-title')).toHaveTextContent('Apprentissage fédéré')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('phd detail: supervisor edits, links/unlinks co-supervisor, transitions state, and deletes', async () => {
  const { calls } = phdBackend([makePhd({ id: 'phd-1', title: 'Thèse IA', state: 'active' })])

  const { container } = renderApp('/workspace/org-a/phd/phd-1')
  expect(await screen.findByTestId('phd-detail-header-title')).toHaveTextContent('Thèse IA')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('phd-edit-title'), { target: { value: 'Thèse IA v2' } })
  fireEvent.click(screen.getByTestId('phd-save'))
  expect(await screen.findByTestId('phd-detail-header-title')).toHaveTextContent('Thèse IA v2')

  // Link and unlink co-supervisor
  expect(await screen.findByTestId('phd-cosupervisor-option-prof-2')).toBeInTheDocument()
  expect(screen.queryByTestId(`phd-cosupervisor-option-${PROF.id}`)).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('phd-cosupervisor-link-prof-2'))
  expect(await screen.findByTestId('phd-cosupervisor-prof-2')).toHaveTextContent('Karim Co')
  fireEvent.click(screen.getByTestId('phd-cosupervisor-unlink-prof-2'))
  await waitFor(() => expect(screen.queryByTestId('phd-cosupervisor-prof-2')).not.toBeInTheDocument())

  // Archive and unarchive
  fireEvent.click(screen.getByTestId('phd-archive'))
  expect(await screen.findByTestId('phd-readonly-banner')).toBeInTheDocument()
  expect(screen.getByTestId('phd-save')).toBeDisabled()
  expect(screen.queryByTestId('phd-comments-form')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('phd-unarchive'))
  await waitFor(() => expect(screen.queryByTestId('phd-readonly-banner')).not.toBeInTheDocument())

  // Delete with confirmation
  fireEvent.click(screen.getByTestId('phd-delete'))
  expect(await screen.findByTestId('phd-delete-modal')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('phd-delete-modal-submit'))
  expect(await screen.findByTestId('phd-empty')).toBeInTheDocument()
  expect(calls('DELETE /app/phd/phd-1')).toHaveLength(1)
})

test('phd detail: co-supervisor sees view+comment access only and cannot mutate record or co-supervisors', async () => {
  phdBackend([
    makePhd({
      id: 'phd-co',
      title: 'Thèse Co-encadrée',
      supervisor_id: 'prof-owner',
      supervisor_name: 'Nadia Owner',
      role: 'cosupervisor',
      // As the server sends it to every co-supervisor (no edits): not a locked record.
      read_only: true,
      cosupervisors: [{ professor_id: PROF.id, display_name: PROF.display_name, email: PROF.email, added_at: '2026-11-10T10:00:00Z' }],
    }),
  ])

  const { container } = renderApp('/workspace/org-a/phd/phd-co')
  expect(await screen.findByTestId('phd-cosupervisor-banner')).toBeInTheDocument()
  expect(screen.queryByTestId('phd-readonly-banner')).not.toBeInTheDocument()
  expect(screen.getByTestId('phd-role-badge')).toHaveTextContent('Co-encadrant')
  expect(screen.getByTestId('phd-edit-title')).toBeDisabled()
  expect(screen.getByTestId('phd-save')).toBeDisabled()
  expect(screen.queryByTestId('phd-delete')).not.toBeInTheDocument()
  expect(screen.queryByTestId('phd-cosupervisor-add')).not.toBeInTheDocument()
  expect(screen.queryByTestId(`phd-cosupervisor-unlink-${PROF.id}`)).not.toBeInTheDocument()

  // Co-supervisor CAN post a comment
  fireEvent.change(screen.getByTestId('phd-comments-input'), { target: { value: 'Bon avancement sur le chapitre 2.' } })
  fireEvent.click(screen.getByTestId('phd-comments-submit'))
  expect(await screen.findByTestId('phd-comment-c-1')).toHaveTextContent('Bon avancement sur le chapitre 2.')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('phd detail: supervisor creates, edits, reorders, and deletes thesis stages; co-supervisor is read-only', async () => {
  const { calls } = phdBackend([
    makePhd({ id: 'phd-1', title: 'Thèse IA', state: 'active' }),
    makePhd({
      id: 'phd-co',
      title: 'Thèse Co-encadrée',
      supervisor_id: 'prof-owner',
      supervisor_name: 'Nadia Owner',
      role: 'cosupervisor',
      cosupervisors: [{ professor_id: PROF.id, display_name: PROF.display_name, email: PROF.email, added_at: '2026-11-10T10:00:00Z' }],
    }),
  ], {
    stages: [
      {
        id: 'st-0',
        phd_id: 'phd-co',
        title: 'État de l’art',
        description_md: 'Synthèse initiale',
        status: 'in_progress',
        due_on: '2026-12-15',
        position: 0,
        completed_at: null,
        created_by: 'prof-owner',
        created_at: '2026-11-10T10:00:00Z',
        updated_at: '2026-11-10T10:00:00Z',
      },
    ],
  })

  const { container, unmount } = renderApp('/workspace/org-a/phd/phd-1')
  expect(await screen.findByTestId('phd-stages-empty')).toBeInTheDocument()

  // Create overdue stage
  fireEvent.click(screen.getByTestId('phd-stage-add-toggle'))
  fireEvent.change(screen.getByTestId('phd-stage-create-title'), { target: { value: 'Chapitre 1' } })
  fireEvent.change(screen.getByTestId('phd-stage-create-due'), { target: { value: '2020-01-10' } })
  fireEvent.change(screen.getByTestId('phd-stage-create-description'), { target: { value: 'Revue bibliographique' } })
  fireEvent.click(screen.getByTestId('phd-stage-create-submit'))

  expect(await screen.findByTestId('phd-stage-title-st-1')).toHaveTextContent('Chapitre 1')
  expect(screen.getByTestId('phd-stage-overdue-st-1')).toHaveTextContent('En retard')
  expect(screen.getByTestId('phd-stage-due-st-1')).toBeInTheDocument()
  expect(screen.getByTestId('phd-stage-description-st-1')).toHaveTextContent('Revue bibliographique')
  expect(screen.getByTestId('phd-stages-count')).toHaveTextContent('1 / 100')

  // Create second stage
  fireEvent.click(screen.getByTestId('phd-stage-add-toggle'))
  fireEvent.change(screen.getByTestId('phd-stage-create-title'), { target: { value: 'Expérimentations' } })
  fireEvent.click(screen.getByTestId('phd-stage-create-submit'))
  expect(await screen.findByTestId('phd-stage-title-st-2')).toHaveTextContent('Expérimentations')

  // Reorder: move st-2 up
  fireEvent.click(screen.getByTestId('phd-stage-up-st-2'))
  await waitFor(() => expect(calls('PUT /app/phd/phd-1/stages/reorder')).toHaveLength(1))
  const items = Array.from(screen.getByTestId('phd-stages-list').children).map((el) => el.getAttribute('data-testid'))
  expect(items).toEqual(['phd-stage-st-2', 'phd-stage-st-1'])

  // Edit st-1: mark done (clears overdue badge)
  fireEvent.click(screen.getByTestId('phd-stage-edit-st-1'))
  fireEvent.change(screen.getByTestId('phd-stage-edit-title-st-1'), { target: { value: 'Chapitre 1 validé' } })
  fireEvent.change(screen.getByTestId('phd-stage-edit-status-st-1'), { target: { value: 'done' } })
  fireEvent.click(screen.getByTestId('phd-stage-edit-save-st-1'))
  expect(await screen.findByTestId('phd-stage-title-st-1')).toHaveTextContent('Chapitre 1 validé')
  expect(screen.getByTestId('phd-stage-status-st-1')).toHaveTextContent('Terminée')
  expect(screen.queryByTestId('phd-stage-overdue-st-1')).not.toBeInTheDocument()

  // Delete st-2 with confirmation
  fireEvent.click(screen.getByTestId('phd-stage-delete-st-2'))
  expect(await screen.findByTestId('phd-stage-delete-modal')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('phd-stage-delete-modal-submit'))
  await waitFor(() => expect(screen.queryByTestId('phd-stage-st-2')).not.toBeInTheDocument())
  expect(calls('DELETE /app/phd/phd-1/stages/st-2')).toHaveLength(1)

  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  unmount()

  // Co-supervisor view is read-only for stages
  const co = renderApp('/workspace/org-a/phd/phd-co')
  expect(await screen.findByTestId('phd-stage-title-st-0')).toHaveTextContent('État de l’art')
  expect(screen.queryByTestId('phd-stage-add-toggle')).not.toBeInTheDocument()
  expect(screen.queryByTestId('phd-stage-edit-st-0')).not.toBeInTheDocument()
  expect(screen.queryByTestId('phd-stage-delete-st-0')).not.toBeInTheDocument()
  expect(screen.queryByTestId('phd-stage-up-st-0')).not.toBeInTheDocument()
  expectEveryElementHasTestId(co.container)
  expectNoDuplicateTestIds(co.container)
})
