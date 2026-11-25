import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Project, ProjectCreateInput, ProjectPatchInput, StudentOption } from '../workspace/projects-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }]

const STUDENTS_POOL: StudentOption[] = [
  { id: 'stu-1', display_name: 'Amina Bennani', email: 'amina@etu.test', institutional_id: 'CNE-101' },
  { id: 'stu-2', display_name: 'Youssef Alami', email: 'youssef@etu.test', institutional_id: 'CNE-102' },
]

function makeProject(over: Partial<Project> & Pick<Project, 'id' | 'title'>): Project {
  return {
    org_id: 'org-a',
    supervisor_id: PROF.id,
    supervisor_name: PROF.display_name,
    semester_id: null,
    semester_label: null,
    kind: 'pfe',
    state: 'active',
    description_md: '',
    company_name: '',
    external_supervisor: '',
    starts_on: null,
    ends_on: null,
    read_only: false,
    archived_at: null,
    created_at: '2026-11-10T10:00:00Z',
    updated_at: '2026-11-10T10:00:00Z',
    students: [],
    ...over,
  }
}

function projectsBackend(initial: Project[], opts?: { pageSize?: number }) {
  const projects = structuredClone(initial)
  const pageSize = opts?.pageSize ?? 50
  let seq = 0

  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/years': () => json(200, { years: [{ id: 'y1', label: '2026-2027', starts_on: '2026-09-01', ends_on: '2027-07-01', semesters: [{ id: 'sem-1', label: 'S1', starts_on: '2026-09-01', ends_on: '2027-01-31' }] }] }),
      'GET /app/projects': (_init, url) => {
        const state = url.searchParams.get('state')
        const kind = url.searchParams.get('kind')
        const cursor = url.searchParams.get('cursor')
        const filtered = projects.filter((p) => (!state || p.state === state) && (!kind || p.kind === kind))
        const start = cursor ? Number(cursor) : 0
        const slice = filtered.slice(start, start + pageSize)
        const next = start + pageSize < filtered.length ? String(start + pageSize) : ''
        return json(200, { projects: slice, next })
      },
      'POST /app/projects': (init) => {
        const b = JSON.parse(String(init!.body)) as ProjectCreateInput
        if (!b.title.trim()) return apiError(400, 'invalid_title')
        const p = makeProject({
          id: `p-${++seq}`,
          title: b.title.trim(),
          kind: b.kind,
          description_md: b.description_md ?? '',
          company_name: b.company_name ?? '',
          external_supervisor: b.external_supervisor ?? '',
          semester_id: b.semester_id ?? null,
          semester_label: b.semester_id === 'sem-1' ? 'S1' : null,
          starts_on: b.starts_on ?? null,
          ends_on: b.ends_on ?? null,
        })
        projects.unshift(p)
        return json(201, { project: p })
      },
      'GET /app/projects/students': (_init, url) => {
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
      'GET /app/projects/*': (_init, url) => {
        const id = url.pathname.split('/')[3]
        const p = projects.find((x) => x.id === id)
        return p ? json(200, { project: p }) : apiError(404, 'not_found')
      },
      'PATCH /app/projects/*': (init, url) => {
        const id = url.pathname.split('/')[3]
        const p = projects.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        const b = JSON.parse(String(init!.body)) as ProjectPatchInput
        if (p.state === 'archived' && !(b.state && b.state !== 'archived' && Object.keys(b).length === 1)) {
          return apiError(409, 'project_archived')
        }
        if (b.title !== undefined) {
          if (!b.title.trim()) return apiError(400, 'invalid_title')
          p.title = b.title.trim()
        }
        if (b.kind !== undefined) p.kind = b.kind
        if (b.description_md !== undefined) p.description_md = b.description_md
        if (b.company_name !== undefined) p.company_name = b.company_name
        if (b.external_supervisor !== undefined) p.external_supervisor = b.external_supervisor
        if (b.semester_id !== undefined) {
          p.semester_id = b.semester_id
          p.semester_label = b.semester_id === 'sem-1' ? 'S1' : null
        }
        if (b.starts_on !== undefined) p.starts_on = b.starts_on
        if (b.ends_on !== undefined) p.ends_on = b.ends_on
        if (b.state !== undefined) {
          p.state = b.state
          p.archived_at = b.state === 'archived' ? '2026-11-15T10:00:00Z' : null
          p.read_only = b.state === 'archived'
        }
        return json(200, { project: p })
      },
      'DELETE /app/projects/*/students/*': (_init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3]
        const sid = parts[5]
        const p = projects.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        p.students = p.students.filter((s) => s.account_id !== sid)
        return new Response(null, { status: 204 })
      },
      'DELETE /app/projects/*': (_init, url) => {
        const id = url.pathname.split('/')[3]
        const idx = projects.findIndex((x) => x.id === id)
        if (idx === -1) return apiError(404, 'not_found')
        if (projects[idx]!.state === 'archived') return apiError(409, 'project_archived')
        projects.splice(idx, 1)
        return new Response(null, { status: 204 })
      },
      'POST /app/projects/*/students': (init, url) => {
        const id = url.pathname.split('/')[3]
        const p = projects.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        const { account_id } = JSON.parse(String(init!.body)) as { account_id: string }
        const st = STUDENTS_POOL.find((s) => s.id === account_id)
        if (!st) return apiError(404, 'not_found')
        p.students.push({
          account_id: st.id,
          display_name: st.display_name,
          email: st.email,
          institutional_id: st.institutional_id,
          status: 'active',
          linked_at: '2026-11-12T10:00:00Z',
        })
        return json(201, { project: p })
      },
    },
  })
  return { projects, calls }
}

test('professor projects list: filters by state and kind, paginates with Afficher plus, and has unique testids', async () => {
  projectsBackend(
    [
      makeProject({ id: 'p1', title: 'PFE IA', kind: 'pfe', state: 'active', company_name: 'OCP' }),
      makeProject({ id: 'p2', title: 'Stage Réseau', kind: 'internship', state: 'completed' }),
      makeProject({ id: 'p3', title: 'Projet Web', kind: 'project', state: 'archived', read_only: true }),
    ],
    { pageSize: 2 },
  )
  const { container } = renderApp('/workspace/org-a/projects')
  expect(await screen.findByTestId('projects-link-p1')).toHaveTextContent('PFE IA')
  expect(screen.getByTestId('projects-link-p2')).toHaveTextContent('Stage Réseau')
  expect(screen.queryByTestId('projects-link-p3')).not.toBeInTheDocument()
  expect(screen.getAllByRole('link', { name: 'Projets' }).length).toBeGreaterThan(0)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('projects-load-more'))
  expect(await screen.findByTestId('projects-link-p3')).toHaveTextContent('Projet Web')

  fireEvent.click(screen.getByTestId('projects-state-completed'))
  await waitFor(() => {
    expect(screen.getByTestId('projects-link-p2')).toBeInTheDocument()
    expect(screen.queryByTestId('projects-link-p1')).not.toBeInTheDocument()
  })

  fireEvent.click(screen.getByTestId('projects-state-all'))
  expect(await screen.findByTestId('projects-link-p1')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('projects-kind-pfe'))
  await waitFor(() => {
    expect(screen.getByTestId('projects-link-p1')).toBeInTheDocument()
    expect(screen.queryByTestId('projects-link-p2')).not.toBeInTheDocument()
  })
})

test('professor creates a project from modal and sees it in the unfiltered list', async () => {
  projectsBackend([])
  const { container } = renderApp('/workspace/org-a/projects')
  expect(await screen.findByTestId('projects-empty')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('projects-new'))
  expect(await screen.findByTestId('project-create-modal')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('project-create-title'), { target: { value: 'Stage DevOps' } })
  fireEvent.change(screen.getByTestId('project-create-kind'), { target: { value: 'internship' } })
  fireEvent.change(screen.getByTestId('project-create-company'), { target: { value: 'Inwi' } })
  fireEvent.change(screen.getByTestId('project-create-starts'), { target: { value: '2026-02-01' } })
  fireEvent.change(screen.getByTestId('project-create-ends'), { target: { value: '2026-06-30' } })
  fireEvent.click(screen.getByTestId('project-create-submit'))

  expect(await screen.findByTestId('projects-link-p-1')).toHaveTextContent('Stage DevOps')
  expect(screen.getByTestId('projects-item-company-p-1')).toHaveTextContent('Inwi')
})

test('professor project detail: edit, link/unlink students, state transitions, read-only when archived, and delete', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE Cloud', kind: 'pfe', state: 'active' })])
  const { container } = renderApp('/workspace/org-a/projects/p1')

  expect(await screen.findByTestId('project-header-title')).toHaveTextContent('PFE Cloud')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Link student via search
  fireEvent.change(screen.getByTestId('project-student-search'), { target: { value: 'am' } })
  expect(await screen.findByTestId('project-student-link-stu-1')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-student-link-stu-1'))
  expect(await screen.findByTestId('project-student-name-stu-1')).toHaveTextContent('Amina Bennani')

  // Unlink student
  fireEvent.click(screen.getByTestId('project-student-unlink-stu-1'))
  await waitFor(() => expect(screen.queryByTestId('project-student-stu-1')).not.toBeInTheDocument())

  // Edit title and save
  fireEvent.change(screen.getByTestId('project-edit-title'), { target: { value: 'PFE Cloud v2' } })
  fireEvent.click(screen.getByTestId('project-save'))
  expect(await screen.findByTestId('project-header-title')).toHaveTextContent('PFE Cloud v2')

  // Archive -> read-only, only unarchive allowed
  fireEvent.click(screen.getByTestId('project-archive'))
  expect(await screen.findByTestId('project-readonly-banner')).toBeInTheDocument()
  expect(screen.getByTestId('project-save')).toBeDisabled()
  expect(screen.getByTestId('project-edit-title')).toBeDisabled()
  expect(screen.queryByTestId('project-delete')).not.toBeInTheDocument()
  expect(screen.getByTestId('project-unarchive')).toBeEnabled()

  // Unarchive -> editable and deletable again
  fireEvent.click(screen.getByTestId('project-unarchive'))
  await waitFor(() => expect(screen.queryByTestId('project-readonly-banner')).not.toBeInTheDocument())
  expect(screen.getByTestId('project-save')).toBeEnabled()

  // Delete with confirmation
  fireEvent.click(screen.getByTestId('project-delete'))
  expect(await screen.findByTestId('project-delete-modal')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-delete-modal-submit'))
  expect(await screen.findByTestId('projects-empty')).toBeInTheDocument()
})
