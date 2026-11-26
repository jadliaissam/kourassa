import { act, cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import type { ChatMessage } from '../app/chat-api'
import { PROFESSOR, apiError, fakeApi, json, wallToInstant } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type {
  MeetingCreateInput,
  MeetingPatchInput,
  MilestoneCreateInput,
  MilestonePatchInput,
  ProfessorAttention,
  Project,
  ProjectCreateInput,
  ProjectMeeting,
  ProjectMilestone,
  ProjectPatchInput,
  ProjectReport,
  StudentOption,
} from '../workspace/projects-api'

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

const NO_ATTENTION: ProfessorAttention = {
  overdue_milestones: 0,
  report_awaiting_feedback: false,
  past_scheduled_meetings: 0,
  needs_action: false,
  next_due_at: null,
  next_meeting_at: null,
  unread: 0,
}

function projectsBackend(
  initial: Project[],
  opts?: {
    pageSize?: number
    milestones?: ProjectMilestone[]
    meetings?: ProjectMeeting[]
    reports?: ProjectReport[]
    chatMessages?: ChatMessage[]
    chatCanSend?: boolean
    chatReadOnly?: string
    chatUnread?: number
    account?: Account
    failReports?: boolean
    attention?: Record<string, Partial<ProfessorAttention>>
  },
) {
  const projects = structuredClone(initial)
  const milestones = structuredClone(opts?.milestones ?? [])
  const meetings = structuredClone(opts?.meetings ?? [])
  const reports = structuredClone(opts?.reports ?? [])
  const chatMessages = opts?.chatMessages ?? []
  const pageSize = opts?.pageSize ?? 50
  let seq = 0
  let mSeq = 0
  let mtSeq = 0
  let msgSeq = 0
  let chatUnread = opts?.chatUnread ?? 0

  const { calls } = fakeApi({
    account: opts?.account ?? PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/years': () => json(200, { years: [{ id: 'y1', label: '2026-2027', starts_on: '2026-09-01', ends_on: '2027-07-01', semesters: [{ id: 'sem-1', label: 'S1', starts_on: '2026-09-01', ends_on: '2027-01-31' }] }] }),
      'GET /app/projects': (_init, url) => {
        const state = url.searchParams.get('state')
        const kind = url.searchParams.get('kind')
        const cursor = url.searchParams.get('cursor')
        const q = (url.searchParams.get('q') ?? '').toLowerCase()
        const filtered = projects.filter(
          (p) =>
            (!state || p.state === state) &&
            (!kind || p.kind === kind) &&
            (!q || [p.title, ...p.students.map((x) => x.display_name)].some((x) => x.toLowerCase().includes(q))),
        )
        const start = cursor ? Number(cursor) : 0
        const slice = filtered.slice(start, start + pageSize)
        const next = start + pageSize < filtered.length ? String(start + pageSize) : ''
        return json(200, { projects: slice.map((p) => ({ ...p, attention: { ...NO_ATTENTION, ...opts?.attention?.[p.id] } })), next })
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
        p.students = (b.student_ids ?? []).map((sid) => {
          const st = STUDENTS_POOL.find((s) => s.id === sid)!
          return { account_id: st.id, display_name: st.display_name, linked_at: '2026-11-12T10:00:00Z' }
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
      'GET /app/projects/*/milestones': (_init, url) => {
        const id = url.pathname.split('/')[3]
        return json(200, {
          milestones: milestones.filter((m) => m.project_id === id).sort((a, b) => a.position - b.position),
        })
      },
      'POST /app/projects/*/milestones': (init, url) => {
        const id = url.pathname.split('/')[3]!
        const p = projects.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        if (p.read_only) return apiError(409, 'project_archived')
        const b = JSON.parse(String(init!.body)) as MilestoneCreateInput
        const existing = milestones.filter((m) => m.project_id === id)
        const item: ProjectMilestone = {
          id: `m-${++mSeq}`,
          org_id: 'org-a',
          project_id: id,
          title: b.title,
          description_md: b.description_md ?? '',
          due_at: b.due_at ? wallToInstant(b.due_at, 'Africa/Casablanca') : null,
          position: existing.length,
          status: 'todo',
          completed_at: null,
          created_by: PROF.id,
          created_at: '2026-11-20T10:00:00Z',
          updated_at: '2026-11-20T10:00:00Z',
        }
        milestones.push(item)
        return json(201, { milestone: item })
      },
      'PUT /app/projects/*/milestones/reorder': (init, url) => {
        const id = url.pathname.split('/')[3]!
        const { ids } = JSON.parse(String(init!.body)) as { ids: string[] }
        ids.forEach((mid, idx) => {
          const item = milestones.find((m) => m.id === mid && m.project_id === id)
          if (item) item.position = idx
        })
        return json(200, {
          milestones: milestones.filter((m) => m.project_id === id).sort((a, b) => a.position - b.position),
        })
      },
      'PATCH /app/projects/*/milestones/*': (init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3]
        const mid = parts[5]
        const item = milestones.find((m) => m.id === mid && m.project_id === id)
        if (!item) return apiError(404, 'not_found')
        const b = JSON.parse(String(init!.body)) as MilestonePatchInput
        if (b.title !== undefined) item.title = b.title
        if (b.description_md !== undefined) item.description_md = b.description_md
        if (b.due_at !== undefined) item.due_at = b.due_at ? wallToInstant(b.due_at, 'Africa/Casablanca') : null
        if (b.status !== undefined) {
          item.status = b.status
          item.completed_at = b.status === 'done' ? '2026-11-21T10:00:00Z' : null
        }
        return json(200, { milestone: item })
      },
      'DELETE /app/projects/*/milestones/*': (_init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3]
        const mid = parts[5]
        const idx = milestones.findIndex((m) => m.id === mid && m.project_id === id)
        if (idx === -1) return apiError(404, 'not_found')
        milestones.splice(idx, 1)
        milestones
          .filter((m) => m.project_id === id)
          .sort((a, b) => a.position - b.position)
          .forEach((m, i) => {
            m.position = i
          })
        return new Response(null, { status: 204 })
      },
      'GET /app/projects/*/meetings': (_init, url) => {
        const id = url.pathname.split('/')[3]
        return json(200, {
          meetings: meetings
            .filter((m) => m.project_id === id)
            .sort((a, b) => b.scheduled_at.localeCompare(a.scheduled_at) || b.id.localeCompare(a.id)),
        })
      },
      'POST /app/projects/*/meetings': (init, url) => {
        const id = url.pathname.split('/')[3]!
        const p = projects.find((x) => x.id === id)
        if (!p) return apiError(404, 'not_found')
        if (p.read_only) return apiError(409, 'project_archived')
        const b = JSON.parse(String(init!.body)) as MeetingCreateInput
        const item: ProjectMeeting = {
          id: `mt-${++mtSeq}`,
          org_id: 'org-a',
          project_id: id,
          title: b.title,
          scheduled_at: wallToInstant(b.scheduled_at, 'Africa/Casablanca'),
          location: b.location ?? '',
          agenda_md: b.agenda_md ?? '',
          minutes_md: '',
          state: 'scheduled',
          created_by: PROF.id,
          created_at: '2026-11-20T10:00:00Z',
          updated_at: '2026-11-20T10:00:00Z',
        }
        meetings.push(item)
        return json(201, { meeting: item })
      },
      'PATCH /app/projects/*/meetings/*': (init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3]
        const mid = parts[5]
        const item = meetings.find((m) => m.id === mid && m.project_id === id)
        if (!item) return apiError(404, 'not_found')
        const b = JSON.parse(String(init!.body)) as MeetingPatchInput
        if (b.title !== undefined) item.title = b.title
        if (b.scheduled_at !== undefined) item.scheduled_at = wallToInstant(b.scheduled_at, 'Africa/Casablanca')
        if (b.location !== undefined) item.location = b.location
        if (b.agenda_md !== undefined) item.agenda_md = b.agenda_md
        if (b.minutes_md !== undefined) item.minutes_md = b.minutes_md
        if (b.state !== undefined) item.state = b.state
        return json(200, { meeting: item })
      },
      'DELETE /app/projects/*/meetings/*': (_init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3]
        const mid = parts[5]
        const idx = meetings.findIndex((m) => m.id === mid && m.project_id === id)
        if (idx === -1) return apiError(404, 'not_found')
        meetings.splice(idx, 1)
        return new Response(null, { status: 204 })
      },
      'GET /app/projects/*/reports': (_init, url) => {
        if (opts?.failReports) return apiError(500, 'internal')
        const id = url.pathname.split('/')[3]
        return json(200, {
          reports: reports.filter((r) => r.project_id === id).sort((a, b) => b.rev - a.rev),
        })
      },
      'GET /app/projects/*/chat': (_init, url) => {
        const id = url.pathname.split('/')[3]!
        const p = projects.find((x) => x.id === id)
        const ro = opts?.chatReadOnly ?? (p?.read_only ? 'project_archived' : '')
        const canSend = opts?.chatCanSend ?? (ro === '')
        return json(200, {
          channel: {
            id: `ch-${id}`,
            kind: 'project',
            project_id: id,
            enabled: true,
            can_send: canSend,
            read_only: ro,
            unread: chatUnread,
            last_read_id: null,
          },
          messages: chatMessages.filter((m) => m.channel_id === `ch-${id}`),
          more: false,
        })
      },
      'POST /app/projects/*/chat/messages': (init, url) => {
        const id = url.pathname.split('/')[3]!
        const b = JSON.parse(String(init!.body)) as { client_id: string; body: string; file_id?: string }
        const msg: ChatMessage = {
          id: `msg-${++msgSeq}`,
          channel_id: `ch-${id}`,
          sender: { id: PROF.id, name: PROF.display_name, role: 'professor' },
          mine: true,
          body: b.body,
          file: null,
          created_at: '2026-11-22T10:05:00Z',
          deleted: null,
        }
        chatMessages.push(msg)
        return json(201, { message: msg })
      },
      'DELETE /app/chat/messages/*': (_init, url) => {
        const mid = url.pathname.split('/')[4]!
        const m = chatMessages.find((x) => x.id === mid)
        if (!m) return apiError(404, 'not_found')
        m.body = ''
        m.file = null
        m.deleted = { at: '2026-11-22T10:10:00Z', by: m.mine ? 'author' : 'professor' }
        return new Response(null, { status: 204 })
      },
      'PUT /app/chat/channels/*/read': () => {
        chatUnread = 0
        return new Response(null, { status: 204 })
      },
      'POST /app/projects/*/reports/*/feedback': (init, url) => {
        const parts = url.pathname.split('/')
        const id = parts[3]
        const rid = parts[5]
        const rep = reports.find((r) => r.id === rid && r.project_id === id)
        if (!rep) return apiError(404, 'not_found')
        const body = JSON.parse(String(init?.body ?? '{}')) as {
          status: 'approved' | 'needs_revision' | 'commented'
          comment_md?: string
        }
        const comment = (body.comment_md ?? '').trim()
        if (body.status === 'commented' && !comment) return apiError(400, 'invalid_comment')
        const fb = {
          id: `fb-${rep.feedback.length + 1}`,
          status: body.status,
          comment_md: comment,
          author_name: 'Prof. Nadia',
          created_at: '2026-11-23T09:00:00Z',
        }
        rep.feedback.unshift(fb)
        return json(201, { feedback: fb })
      },
    },
  })
  return { projects, milestones, meetings, reports, calls }
}

async function openTab(id: string) {
  fireEvent.click(screen.getByTestId(`project-tabs-tab-${id}`))
  await waitFor(() => expect(screen.getByTestId(`project-tabs-tab-${id}`)).toHaveAttribute('aria-selected', 'true'))
}

/** Archives from the details tab, then comes back to `back`. */
async function archiveProject(back = 'details') {
  await openTab('details')
  fireEvent.click(await screen.findByTestId('project-archive'))
  fireEvent.click(await screen.findByTestId('project-archive-modal-submit'))
  expect(await screen.findByTestId('project-readonly-banner')).toBeInTheDocument()
  if (back !== 'details') await openTab(back)
}

/** Opens a row's menu and chooses one of its actions. */
function rowAction(menu: string, item: string) {
  fireEvent.click(screen.getByTestId(menu))
  fireEvent.click(screen.getByTestId(item))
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
  const { container } = renderApp('/workspace/org-a/projects?state=all')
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

test('professor list: active by default, other states kept in the URL, old links still work', async () => {
  const { calls } = projectsBackend([
    makeProject({ id: 'p1', title: 'PFE IA' }),
    makeProject({ id: 'p2', title: 'Stage Réseau', state: 'completed' }),
  ])
  const { app } = renderApp('/workspace/org-a/projects')
  expect(await screen.findByTestId('projects-link-p1')).toBeInTheDocument()
  expect(screen.queryByTestId('projects-link-p2')).not.toBeInTheDocument()
  expect(screen.getByTestId('projects-state-active')).toHaveAttribute('aria-pressed', 'true')
  expect(calls('GET /app/projects')[0]![0]).toContain('state=active')

  fireEvent.click(screen.getByTestId('projects-state-completed'))
  expect(await screen.findByTestId('projects-link-p2')).toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({ state: 'completed' })

  fireEvent.click(screen.getByTestId('projects-state-all'))
  expect(await screen.findByTestId('projects-link-p1')).toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({ state: 'all' })

  fireEvent.click(screen.getByTestId('projects-state-active'))
  await waitFor(() => expect(app.router.state.location.search).toEqual({}))

  await act(() => app.router.navigate({ to: '/workspace/$orgId/projects', params: { orgId: 'org-a' }, search: { state: 'active' } }))
  expect(screen.getByTestId('projects-state-active')).toHaveAttribute('aria-pressed', 'true')
})

test('professor list: search is debounced, kept in the URL with the filters, and has its own empty state', async () => {
  const { calls } = projectsBackend([
    makeProject({ id: 'p1', title: 'PFE IA', students: [{ account_id: 'stu-1', display_name: 'Amina Bennani', linked_at: '2026-11-12T10:00:00Z' }] }),
    makeProject({ id: 'p2', title: 'Stage Réseau', kind: 'internship' }),
  ])
  const { app, container } = renderApp('/workspace/org-a/projects?kind=pfe')
  expect(await screen.findByTestId('projects-link-p1')).toBeInTheDocument()
  const searched = () => calls('GET /app/projects').filter((c) => String(c[0]).includes('q='))
  const field = screen.getByTestId('projects-search')

  fireEvent.change(field, { target: { value: 'a' } })
  await act(() => new Promise((resolve) => setTimeout(resolve, 300)))
  expect(searched()).toHaveLength(0)

  fireEvent.change(field, { target: { value: 'am' } })
  fireEvent.change(field, { target: { value: 'amina' } })
  await waitFor(() => expect(app.router.state.location.search).toEqual({ kind: 'pfe', q: 'amina' }))
  await waitFor(() => expect(searched()).toHaveLength(1))
  expect(String(searched()[0]![0])).toContain('state=active&kind=pfe&q=amina')

  fireEvent.change(field, { target: { value: 'zzz' } })
  expect(await screen.findByTestId('projects-no-result')).toHaveTextContent('Aucun projet trouvé')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('projects-search-clear'))
  expect(await screen.findByTestId('projects-link-p1')).toBeInTheDocument()
  await waitFor(() => expect(app.router.state.location.search).toEqual({ kind: 'pfe' }))

  // A navigation from outside resets the field.
  await act(() => app.router.navigate({ to: '/workspace/$orgId/projects', params: { orgId: 'org-a' }, search: { q: 'réseau' } }))
  await waitFor(() => expect(field).toHaveValue('réseau'))
  expect(await screen.findByTestId('projects-link-p2')).toBeInTheDocument()
})

test('professor list: none active is not the same as no project', async () => {
  projectsBackend([makeProject({ id: 'p2', title: 'Stage Réseau', state: 'completed' })])
  const { container } = renderApp('/workspace/org-a/projects')
  expect(await screen.findByTestId('projects-none-active')).toHaveTextContent('Aucun projet actif')
  expect(screen.queryByTestId('projects-empty')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('projects-show-all'))
  expect(await screen.findByTestId('projects-link-p2')).toBeInTheDocument()
})

test('professor list: attention flags in words, the next date, needing action first then unread', async () => {
  projectsBackend(
    [makeProject({ id: 'p1', title: 'Calme' }), makeProject({ id: 'p2', title: 'Messages' }), makeProject({ id: 'p3', title: 'Urgent' })],
    {
      attention: {
        p1: { next_due_at: '2099-02-01T10:00:00Z' },
        p2: { unread: 100 },
        p3: {
          needs_action: true,
          report_awaiting_feedback: true,
          overdue_milestones: 2,
          past_scheduled_meetings: 1,
          unread: 1,
          next_due_at: '2099-02-01T10:00:00Z',
          next_meeting_at: '2099-01-01T10:00:00Z',
        },
      },
    },
  )
  const { container } = renderApp('/workspace/org-a/projects')
  expect(await screen.findByTestId('projects-flag-report-p3')).toHaveTextContent('Rapport à relire')
  expect(screen.getByTestId('projects-flag-overdue-p3')).toHaveTextContent('2 jalons en retard')
  expect(screen.getByTestId('projects-flag-meetings-p3')).toHaveTextContent('1 réunion à clore')
  expect(screen.getByTestId('projects-flag-unread-p3')).toHaveTextContent('1 message non lu')
  expect(screen.getByTestId('projects-flag-unread-p2')).toHaveTextContent('Plus de 99 messages non lus')
  expect(screen.getByTestId('projects-next-p3')).toHaveTextContent('Prochaine réunion')
  expect(screen.getByTestId('projects-next-p1')).toHaveTextContent('Prochaine échéance')
  expect(screen.queryByTestId('projects-flags-p1')).not.toBeInTheDocument()
  expect(Array.from(screen.getByTestId('projects-list').children, (li) => li.getAttribute('data-testid'))).toEqual([
    'projects-item-p3',
    'projects-item-p2',
    'projects-item-p1',
  ])
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('professor list: the flags are read again after feedback on a project', async () => {
  const attention: Record<string, Partial<ProfessorAttention>> = { p1: { needs_action: true, report_awaiting_feedback: true } }
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], {
    attention,
    reports: [
      {
        id: 'r1',
        project_id: 'p1',
        rev: 1,
        note_md: '',
        submitted_by: 'stu-1',
        submitted_by_name: 'Amina Bennani',
        files: [],
        feedback: [],
        created_at: '2026-11-15T10:00:00Z',
      },
    ],
  })
  renderApp('/workspace/org-a/projects')
  expect(await screen.findByTestId('projects-flag-report-p1')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('projects-link-p1'))
  await screen.findByTestId('project-header-title')
  attention.p1 = {}
  fireEvent.click(screen.getByTestId('project-back'))
  await waitFor(() => expect(screen.queryByTestId('projects-flag-report-p1')).not.toBeInTheDocument())
  expect(screen.getByTestId('projects-link-p1')).toBeInTheDocument()
})

test('professor creates a project with students from the modal and lands on it', async () => {
  const { calls } = projectsBackend([])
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

  // Enter in the student search does not submit the form.
  expect(fireEvent.keyDown(screen.getByTestId('project-create-student-search'), { key: 'Enter' })).toBe(false)

  fireEvent.click(await screen.findByTestId('project-create-student-link-stu-1'))
  fireEvent.click(await screen.findByTestId('project-create-student-link-stu-2'))
  expect(screen.getByTestId('project-create-student-name-stu-1')).toHaveTextContent('Amina Bennani')
  // A picked student leaves the results, and can be removed.
  expect(screen.queryByTestId('project-create-student-link-stu-1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-create-student-remove-stu-2'))
  expect(screen.queryByTestId('project-create-student-stu-2')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('project-create-submit'))

  expect(await screen.findByTestId('project-header-title')).toHaveTextContent('Stage DevOps')
  expect(screen.getByTestId('project-header-student-stu-1')).toHaveTextContent('Amina Bennani')
  const body = JSON.parse(String(calls('POST /app/projects')[0]![1]!.body)) as ProjectCreateInput
  expect(body.student_ids).toEqual(['stu-1'])
  expect(body.company_name).toBe('Inwi')
})

test('create dialog stops at 6 students', async () => {
  const pool = Array.from({ length: 7 }, (_, i) => ({ id: `s${i}`, display_name: `Student ${i}`, email: `s${i}@etu.test`, institutional_id: null }))
  const original = STUDENTS_POOL.splice(0, STUDENTS_POOL.length, ...pool)
  try {
    projectsBackend([])
    renderApp('/workspace/org-a/projects')
    fireEvent.click(await screen.findByTestId('projects-new'))
    for (let i = 0; i < 6; i++) fireEvent.click(await screen.findByTestId(`project-create-student-link-s${i}`))
    expect(screen.getByTestId('project-create-students-limit')).toBeInTheDocument()
    expect(screen.queryByTestId('project-create-student-search')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('project-create-student-remove-s0'))
    expect(screen.getByTestId('project-create-student-search')).toBeInTheDocument()
  } finally {
    STUDENTS_POOL.splice(0, STUDENTS_POOL.length, ...original)
  }
})

test('unlink and archive ask for confirmation, and delete sits in the menu', async () => {
  const { calls } = projectsBackend([
    makeProject({ id: 'p1', title: 'PFE Cloud', students: [{ account_id: 'stu-1', display_name: 'Amina Bennani', linked_at: '2026-11-12T10:00:00Z' }] }),
  ])
  const { container } = renderApp('/workspace/org-a/projects/p1?tab=details')

  fireEvent.click(await screen.findByTestId('project-student-unlink-stu-1'))
  expect(screen.getByTestId('project-unlink-modal-message')).toHaveTextContent('Amina Bennani')
  fireEvent.click(screen.getByTestId('project-unlink-modal-cancel'))
  expect(screen.queryByTestId('project-unlink-modal-message')).not.toBeInTheDocument()
  expect(calls('DELETE /app/projects/p1/students/stu-1')).toHaveLength(0)

  fireEvent.click(screen.getByTestId('project-archive'))
  expect(screen.getByTestId('project-archive-modal-message')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-archive-modal-cancel'))
  expect(screen.queryByTestId('project-archive-modal-message')).not.toBeInTheDocument()
  expect(calls('PATCH /app/projects/p1')).toHaveLength(0)

  // Delete is not in the header's action row: only the menu offers it.
  expect(screen.queryByTestId('project-delete')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-more'))
  expect(screen.getByTestId('project-delete')).toHaveAttribute('role', 'menuitem')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('professor project detail: edit, link/unlink students, state transitions, read-only when archived, and delete', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE Cloud', kind: 'pfe', state: 'active' })])
  const { container } = renderApp('/workspace/org-a/projects/p1?tab=details')

  expect(await screen.findByTestId('project-header-title')).toHaveTextContent('PFE Cloud')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // The information is read until "Edit".
  expect(screen.queryByTestId('project-edit-title')).not.toBeInTheDocument()
  expect(screen.getByTestId('project-details-kind-value')).toHaveTextContent('PFE')

  // Link student via search
  fireEvent.change(screen.getByTestId('project-student-search'), { target: { value: 'am' } })
  expect(await screen.findByTestId('project-student-link-stu-1')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-student-link-stu-1'))
  expect(await screen.findByTestId('project-student-name-stu-1')).toHaveTextContent('Amina Bennani')

  // Unlink student
  fireEvent.click(screen.getByTestId('project-student-unlink-stu-1'))
  fireEvent.click(screen.getByTestId('project-unlink-modal-submit'))
  await waitFor(() => expect(screen.queryByTestId('project-student-stu-1')).not.toBeInTheDocument())

  // Edit then cancel changes nothing.
  fireEvent.click(screen.getByTestId('project-edit-open'))
  fireEvent.change(screen.getByTestId('project-edit-title'), { target: { value: 'Abandon' } })
  fireEvent.click(screen.getByTestId('project-edit-cancel'))
  expect(screen.queryByTestId('project-edit-title')).not.toBeInTheDocument()

  // Edit title and save
  fireEvent.click(screen.getByTestId('project-edit-open'))
  expect(screen.getByTestId('project-edit-title')).toHaveValue('PFE Cloud')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.change(screen.getByTestId('project-edit-title'), { target: { value: 'PFE Cloud v2' } })
  fireEvent.click(screen.getByTestId('project-save'))
  await waitFor(() => expect(screen.getByTestId('project-header-title')).toHaveTextContent('PFE Cloud v2'))

  // Archive -> read-only, only unarchive allowed
  await waitFor(() => expect(screen.queryByTestId('project-edit-form')).not.toBeInTheDocument())
  await archiveProject()
  expect(screen.queryByTestId('project-edit-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-student-add')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-header-add-student')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-more')).not.toBeInTheDocument()
  expect(screen.getByTestId('project-unarchive')).toBeEnabled()

  // Unarchive -> editable and deletable again
  fireEvent.click(screen.getByTestId('project-unarchive'))
  await waitFor(() => expect(screen.queryByTestId('project-readonly-banner')).not.toBeInTheDocument())
  expect(screen.getByTestId('project-edit-open')).toBeEnabled()

  // Delete with confirmation
  fireEvent.click(screen.getByTestId('project-more'))
  fireEvent.click(screen.getByTestId('project-delete'))
  expect(await screen.findByTestId('project-delete-modal')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-delete-modal-submit'))
  expect(await screen.findByTestId('projects-empty')).toBeInTheDocument()
})

test('professor project detail: create, edit, reorder, delete milestones and respect read-only', async () => {
  const { calls } = projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', kind: 'pfe', state: 'active' })])
  const { container } = renderApp('/workspace/org-a/projects/p1?tab=plan')

  expect(await screen.findByTestId('project-milestones-empty')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Create overdue milestone
  fireEvent.click(screen.getByTestId('project-milestone-add-toggle'))
  fireEvent.change(screen.getByTestId('project-milestone-create-title'), { target: { value: 'Cahier des charges' } })
  fireEvent.change(screen.getByTestId('project-milestone-create-due'), { target: { value: '2020-01-10T14:00' } })
  fireEvent.change(screen.getByTestId('project-milestone-create-description'), { target: { value: 'Valider le périmètre' } })
  fireEvent.click(screen.getByTestId('project-milestone-create-submit'))

  expect(await screen.findByTestId('project-milestone-title-m-1')).toHaveTextContent('Cahier des charges')
  expect(screen.getByTestId('project-milestone-overdue-m-1')).toHaveTextContent('En retard')
  expect(screen.getByTestId('project-milestone-due-m-1')).toBeInTheDocument()
  // The description opens on demand.
  expect(screen.queryByTestId('project-milestone-description-m-1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-milestone-toggle-m-1'))
  expect(screen.getByTestId('project-milestone-toggle-m-1')).toHaveAttribute('aria-expanded', 'true')
  expect(await screen.findByTestId('project-milestone-description-m-1')).toHaveTextContent('Valider le périmètre')

  // Create second milestone
  fireEvent.click(screen.getByTestId('project-milestone-add-toggle'))
  fireEvent.change(screen.getByTestId('project-milestone-create-title'), { target: { value: 'Soutenance' } })
  fireEvent.click(screen.getByTestId('project-milestone-create-submit'))
  expect(await screen.findByTestId('project-milestone-title-m-2')).toHaveTextContent('Soutenance')

  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Reorder: move m-2 up
  fireEvent.click(screen.getByTestId('project-milestone-more-m-1'))
  expect(screen.queryByTestId('project-milestone-up-m-1')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('project-milestone-more-m-1'))
  fireEvent.click(screen.getByTestId('project-milestone-more-m-2'))
  expect(screen.queryByTestId('project-milestone-down-m-2')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-milestone-up-m-2'))
  await waitFor(() => {
    const items = screen.getByTestId('project-milestones-list').querySelectorAll('li')
    expect(items[0]).toHaveAttribute('data-testid', 'project-milestone-m-2')
    expect(items[1]).toHaveAttribute('data-testid', 'project-milestone-m-1')
  })

  // Edit m-1: mark done (clears overdue badge) and update title
  rowAction('project-milestone-more-m-1', 'project-milestone-edit-m-1')
  fireEvent.change(screen.getByTestId('project-milestone-edit-title-m-1'), { target: { value: 'Cahier validé' } })
  fireEvent.change(screen.getByTestId('project-milestone-edit-status-m-1'), { target: { value: 'done' } })
  fireEvent.click(screen.getByTestId('project-milestone-edit-save-m-1'))

  expect(await screen.findByTestId('project-milestone-title-m-1')).toHaveTextContent('Cahier validé')
  expect(screen.getByTestId('project-milestone-status-select-m-1')).toHaveValue('done')
  expect(screen.queryByTestId('project-milestone-overdue-m-1')).not.toBeInTheDocument()

  // The status changes in place.
  fireEvent.change(screen.getByTestId('project-milestone-status-select-m-2'), { target: { value: 'in_progress' } })
  await waitFor(() => expect(screen.getByTestId('project-milestone-status-select-m-2')).toHaveValue('in_progress'))
  expect(JSON.parse(String(calls('PATCH /app/projects/p1/milestones/m-2')[0]![1]!.body))).toEqual({ status: 'in_progress' })

  // Delete m-2 with confirm
  rowAction('project-milestone-more-m-2', 'project-milestone-delete-m-2')
  expect(await screen.findByTestId('project-milestone-delete-modal')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-milestone-delete-modal-submit'))
  await waitFor(() => expect(screen.queryByTestId('project-milestone-m-2')).not.toBeInTheDocument())

  // Archive -> milestone mutations hidden
  await archiveProject('plan')
  expect(screen.getByTestId('project-milestone-status-m-1')).toHaveTextContent('Terminé')
  expect(screen.queryByTestId('project-milestone-status-select-m-1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-milestone-more-m-1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-milestone-add-toggle')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-milestone-edit-m-1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-milestone-delete-m-1')).not.toBeInTheDocument()
})

test('professor project detail: create, edit (agenda/minutes/state), delete meetings and respect read-only', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', kind: 'pfe', state: 'active' })])
  const { container } = renderApp('/workspace/org-a/projects/p1?tab=meetings')

  expect(await screen.findByTestId('project-meetings-empty')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Create meeting 1
  fireEvent.click(screen.getByTestId('project-meeting-add-toggle'))
  fireEvent.change(screen.getByTestId('project-meeting-create-title'), { target: { value: 'Lancement PFE' } })
  fireEvent.change(screen.getByTestId('project-meeting-create-scheduled'), { target: { value: '2099-11-26T10:00' } })
  fireEvent.change(screen.getByTestId('project-meeting-create-location'), { target: { value: 'Salle B12' } })
  fireEvent.change(screen.getByTestId('project-meeting-create-agenda'), { target: { value: 'Revue du sujet' } })
  fireEvent.click(screen.getByTestId('project-meeting-create-submit'))

  expect(await screen.findByTestId('project-meeting-title-mt-1')).toHaveTextContent('Lancement PFE')
  expect(screen.getByTestId('project-meeting-state-mt-1')).toHaveTextContent('Planifiée')
  expect(screen.getByTestId('project-meeting-scheduled-mt-1')).toBeInTheDocument()
  expect(screen.getByTestId('project-meeting-location-mt-1')).toHaveTextContent('Salle B12')
  expect(screen.getByTestId('project-meeting-agenda-mt-1')).toHaveTextContent('Revue du sujet')

  // Create meeting 2 (later date -> upcoming lists the soonest first)
  fireEvent.click(screen.getByTestId('project-meeting-add-toggle'))
  fireEvent.change(screen.getByTestId('project-meeting-create-title'), { target: { value: 'Point hebdo' } })
  fireEvent.change(screen.getByTestId('project-meeting-create-scheduled'), { target: { value: '2099-12-03T14:30' } })
  fireEvent.click(screen.getByTestId('project-meeting-create-submit'))

  expect(await screen.findByTestId('project-meeting-title-mt-2')).toHaveTextContent('Point hebdo')
  await waitFor(() => {
    const items = screen.getByTestId('project-meetings-list-upcoming-list').querySelectorAll('li')
    expect(items[0]).toHaveAttribute('data-testid', 'project-meeting-mt-1')
    expect(items[1]).toHaveAttribute('data-testid', 'project-meeting-mt-2')
  })

  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Edit mt-1: mark held, add minutes, update agenda
  rowAction('project-meeting-more-mt-1', 'project-meeting-edit-mt-1')
  fireEvent.change(screen.getByTestId('project-meeting-edit-state-mt-1'), { target: { value: 'held' } })
  fireEvent.change(screen.getByTestId('project-meeting-edit-agenda-mt-1'), { target: { value: 'Revue validée' } })
  fireEvent.change(screen.getByTestId('project-meeting-edit-minutes-mt-1'), { target: { value: 'Périmètre approuvé.' } })
  fireEvent.click(screen.getByTestId('project-meeting-edit-save-mt-1'))

  expect(await screen.findByTestId('project-meeting-state-mt-1')).toHaveTextContent('Tenue')
  expect(screen.getByTestId('project-meeting-agenda-mt-1')).toHaveTextContent('Revue validée')
  expect(screen.getByTestId('project-meeting-minutes-mt-1')).toHaveTextContent('Périmètre approuvé.')

  // A held meeting is past, even with a date ahead.
  expect(screen.getByTestId('project-meetings-list-past-list')).toContainElement(screen.getByTestId('project-meeting-mt-1'))

  // Delete mt-2 with confirm
  rowAction('project-meeting-more-mt-2', 'project-meeting-delete-mt-2')
  expect(await screen.findByTestId('project-meeting-delete-modal')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-meeting-delete-modal-submit'))
  await waitFor(() => expect(screen.queryByTestId('project-meeting-mt-2')).not.toBeInTheDocument())

  // Archive -> meeting mutations hidden
  await archiveProject('meetings')
  expect(screen.queryByTestId('project-meeting-more-mt-1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-close-mt-1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-add-toggle')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-edit-mt-1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-delete-mt-1')).not.toBeInTheDocument()
})

test('professor project detail: lists versioned reports newest first with download links', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', kind: 'pfe', state: 'active' })], {
    reports: [
      {
        id: 'rep-1',
        project_id: 'p1',
        rev: 1,
        note_md: 'Brouillon initial',
        submitted_by: 'stu-1',
        submitted_by_name: 'Amina Bennani',
        files: [{ id: 'rf-1', name: 'draft.pdf', mime: 'application/pdf', size: 1024 }],
        feedback: [],
        created_at: '2026-11-20T10:00:00Z',
      },
      {
        id: 'rep-2',
        project_id: 'p1',
        rev: 2,
        note_md: 'Corrections appliquées',
        submitted_by: 'stu-2',
        submitted_by_name: 'Youssef Alami',
        files: [
          { id: 'rf-2', name: 'rapport-v2.pdf', mime: 'application/pdf', size: 3072 },
          { id: 'rf-3', name: 'annexes.zip', mime: 'application/zip', size: 5120 },
        ],
        feedback: [],
        created_at: '2026-11-22T15:30:00Z',
      },
    ],
  })

  const { container } = renderApp('/workspace/org-a/projects/p1?tab=reports')
  expect(await screen.findByTestId('project-report-rev-rep-2')).toHaveTextContent('v2')
  const items = screen.getByTestId('project-reports-list').querySelectorAll(':scope > li')
  expect(items[0]).toHaveAttribute('data-testid', 'project-report-rep-2')
  expect(items[1]).toHaveAttribute('data-testid', 'project-report-rep-1')
  expect(screen.getByTestId('project-report-meta-rep-2')).toHaveTextContent('Youssef Alami')
  expect(screen.getByTestId('project-report-note-rep-2')).toHaveTextContent('Corrections appliquées')
  expect(screen.getByTestId('project-report-file-link-rep-2-rf-2')).toHaveAttribute(
    'href',
    '/app/projects/p1/reports/files/rf-2/download',
  )
  expect(screen.getByTestId('project-report-file-link-rep-2-rf-3')).toHaveAttribute(
    'href',
    '/app/projects/p1/reports/files/rf-3/download',
  )
  // The latest version is open, the older one collapsed.
  expect(screen.getByTestId('project-report-toggle-rep-2')).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByTestId('project-report-toggle-rep-1')).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByTestId('project-report-note-rep-1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-report-toggle-rep-1'))
  expect(await screen.findByTestId('project-report-note-rep-1')).toHaveTextContent('Brouillon initial')
  fireEvent.click(screen.getByTestId('project-report-toggle-rep-2'))
  expect(screen.queryByTestId('project-report-body-rep-2')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('professor project detail: posts report feedback, validates commented requires comment, and renders thread', async () => {
  const { calls } = projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', kind: 'pfe', state: 'active' })], {
    reports: [
      {
        id: 'rep-1',
        project_id: 'p1',
        rev: 1,
        note_md: 'Version 1',
        submitted_by: 'stu-1',
        submitted_by_name: 'Amina Bennani',
        files: [{ id: 'rf-1', name: 'draft.pdf', mime: 'application/pdf', size: 1024 }],
        feedback: [
          {
            id: 'fb-0',
            status: 'needs_revision',
            comment_md: 'Merci de détailler la section 2.',
            author_name: 'Prof. Nadia',
            created_at: '2026-11-21T10:00:00Z',
          },
        ],
        created_at: '2026-11-20T10:00:00Z',
      },
    ],
  })

  const { container } = renderApp('/workspace/org-a/projects/p1?tab=reports')
  expect(await screen.findByTestId('project-report-feedback-status-rep-1-fb-0')).toHaveTextContent('Révision demandée')
  expect(screen.getByTestId('project-report-feedback-comment-rep-1-fb-0')).toHaveTextContent('Merci de détailler la section 2.')
  expect(screen.getByTestId('project-report-feedback-meta-rep-1-fb-0')).toHaveTextContent('Prof. Nadia')

  // The form is closed until asked for, and no verdict is preselected.
  expect(screen.queryByTestId('project-report-feedback-form-rep-1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('project-report-feedback-open-rep-1'))
  expect(screen.getByTestId('project-report-feedback-status-select-rep-1')).toHaveValue('')
  expect(screen.getByTestId('project-report-feedback-status-select-rep-1')).toHaveFocus()
  fireEvent.click(screen.getByTestId('project-report-feedback-submit-rep-1'))
  expect(screen.getByTestId('project-report-feedback-status-select-rep-1-error')).toHaveTextContent('Choisissez une décision.')
  expect(calls('POST /app/projects/p1/reports/rep-1/feedback')).toHaveLength(0)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Choosing "commented" without a comment fails client-side validation and does not POST.
  fireEvent.change(screen.getByTestId('project-report-feedback-status-select-rep-1'), { target: { value: 'commented' } })
  fireEvent.click(screen.getByTestId('project-report-feedback-submit-rep-1'))
  expect(await screen.findByTestId('project-report-feedback-comment-input-rep-1-error')).toHaveTextContent(
    'Un commentaire est requis pour ce statut.',
  )
  expect(calls('POST /app/projects/p1/reports/rep-1/feedback')).toHaveLength(0)

  // Posting approved with a comment succeeds and prepends newest feedback first.
  fireEvent.change(screen.getByTestId('project-report-feedback-status-select-rep-1'), { target: { value: 'approved' } })
  fireEvent.change(screen.getByTestId('project-report-feedback-comment-input-rep-1'), { target: { value: 'Validé pour soutenance.' } })
  fireEvent.click(screen.getByTestId('project-report-feedback-submit-rep-1'))

  expect(await screen.findByTestId('project-report-feedback-status-rep-1-fb-2')).toHaveTextContent('Approuvé')
  expect(screen.getByTestId('project-report-feedback-comment-rep-1-fb-2')).toHaveTextContent('Validé pour soutenance.')
  const items = screen.getByTestId('project-report-feedback-list-rep-1').querySelectorAll(':scope > li')
  expect(items[0]).toHaveAttribute('data-testid', 'project-report-feedback-rep-1-fb-2')
  expect(items[1]).toHaveAttribute('data-testid', 'project-report-feedback-rep-1-fb-0')
  // The form closes after saving, and its button takes the focus back.
  await waitFor(() => expect(screen.queryByTestId('project-report-feedback-form-rep-1')).not.toBeInTheDocument())
  expect(screen.getByTestId('project-report-feedback-open-rep-1')).toHaveFocus()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('professor report feedback: one form open at a time, drafts kept until cancelled', async () => {
  const report = (id: string, rev: number): ProjectReport => ({
    id,
    project_id: 'p1',
    rev,
    note_md: '',
    submitted_by: 'stu-1',
    submitted_by_name: 'Amina Bennani',
    files: [],
    feedback: [],
    created_at: '2026-11-20T10:00:00Z',
  })
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], { reports: [report('rep-1', 1), report('rep-2', 2)] })
  renderApp('/workspace/org-a/projects/p1?tab=reports')

  fireEvent.click(await screen.findByTestId('project-report-toggle-rep-1'))
  fireEvent.click(screen.getByTestId('project-report-feedback-open-rep-1'))
  fireEvent.change(screen.getByTestId('project-report-feedback-comment-input-rep-1'), { target: { value: 'Brouillon' } })
  fireEvent.click(screen.getByTestId('project-report-feedback-open-rep-2'))
  expect(screen.getByTestId('project-report-feedback-form-rep-2')).toBeInTheDocument()
  expect(screen.queryByTestId('project-report-feedback-form-rep-1')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('project-report-feedback-open-rep-1'))
  expect(screen.getByTestId('project-report-feedback-comment-input-rep-1')).toHaveValue('Brouillon')
  fireEvent.click(screen.getByTestId('project-report-feedback-cancel-rep-1'))
  fireEvent.click(screen.getByTestId('project-report-feedback-open-rep-1'))
  expect(screen.getByTestId('project-report-feedback-comment-input-rep-1')).toHaveValue('')
})

test('professor meetings: upcoming soonest first, then past latest first, with a lapsed one marked', async () => {
  const meeting = (id: string, scheduled_at: string, state: ProjectMeeting['state'] = 'scheduled'): ProjectMeeting => ({
    id,
    org_id: 'org-a',
    project_id: 'p1',
    title: id,
    scheduled_at,
    location: '',
    agenda_md: '',
    minutes_md: '',
    state,
    created_by: PROF.id,
    created_at: '2026-11-01T10:00:00Z',
    updated_at: '2026-11-01T10:00:00Z',
  })
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], {
    meetings: [
      meeting('far', '2099-06-01T10:00:00Z'),
      meeting('soon', '2099-01-01T10:00:00Z'),
      meeting('cancelled', '2099-03-01T10:00:00Z', 'cancelled'),
      meeting('lapsed', '2020-05-01T10:00:00Z'),
      meeting('held', '2020-02-01T10:00:00Z', 'held'),
    ],
  })
  const { container } = renderApp('/workspace/org-a/projects/p1?tab=meetings')
  const ids = (list: string) => Array.from(screen.getByTestId(list).children, (li) => li.getAttribute('data-testid'))

  expect(await screen.findByTestId('project-meetings-list-upcoming-title')).toHaveTextContent('À venir')
  expect(screen.getByTestId('project-meetings-list-past-title')).toHaveTextContent('Passées et annulées')
  expect(ids('project-meetings-list-upcoming-list')).toEqual(['project-meeting-soon', 'project-meeting-far'])
  expect(ids('project-meetings-list-past-list')).toEqual(['project-meeting-cancelled', 'project-meeting-lapsed', 'project-meeting-held'])
  expect(screen.getByTestId('project-meeting-lapsed-lapsed')).toHaveTextContent('Date passée')
  expect(screen.queryByTestId('project-meeting-lapsed-held')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-lapsed-soon')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('professor project detail: read-only project hides feedback form and limit banner shows at 50 entries', async () => {
  const fifty = Array.from({ length: 50 }, (_, i) => ({
    id: `fb-${i}`,
    status: 'commented' as const,
    comment_md: `Note ${i}`,
    author_name: 'Prof. Nadia',
    created_at: '2026-11-21T10:00:00Z',
  }))
  projectsBackend([makeProject({ id: 'p2', title: 'PFE Archivé', kind: 'pfe', state: 'archived', read_only: true })], {
    reports: [
      {
        id: 'rep-2',
        project_id: 'p2',
        rev: 1,
        note_md: '',
        submitted_by: 'stu-1',
        submitted_by_name: 'Amina Bennani',
        files: [{ id: 'rf-2', name: 'final.pdf', mime: 'application/pdf', size: 1024 }],
        feedback: fifty.slice(0, 1),
        created_at: '2026-11-20T10:00:00Z',
      },
    ],
  })

  const { container } = renderApp('/workspace/org-a/projects/p2?tab=reports')
  expect(await screen.findByTestId('project-report-feedback-status-rep-2-fb-0')).toBeInTheDocument()
  expect(screen.queryByTestId('project-report-feedback-form-rep-2')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Writable project at 50 entries shows limit banner instead of form.
  cleanup()
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', kind: 'pfe', state: 'active' })], {
    reports: [
      {
        id: 'rep-1',
        project_id: 'p1',
        rev: 1,
        note_md: '',
        submitted_by: 'stu-1',
        submitted_by_name: 'Amina Bennani',
        files: [{ id: 'rf-1', name: 'draft.pdf', mime: 'application/pdf', size: 1024 }],
        feedback: fifty,
        created_at: '2026-11-20T10:00:00Z',
      },
    ],
  })
  renderApp('/workspace/org-a/projects/p1?tab=reports')
  expect(await screen.findByTestId('project-report-feedback-limit-rep-1')).toHaveTextContent(
    'La limite de 50 retours pour cette version est atteinte.',
  )
  expect(screen.queryByTestId('project-report-feedback-form-rep-1')).not.toBeInTheDocument()
})

test('professor project detail: renders chat messages, sends with client_id, deletes message, and updates on WS event', async () => {
  const initialMessages: ChatMessage[] = [
    {
      id: 'msg-0',
      channel_id: 'ch-p1',
      sender: { id: 'stu-1', name: 'Amina Bennani', role: 'student' },
      mine: false,
      body: 'Bonjour professeure, voici le plan.',
      file: { id: 'cf-1', name: 'plan.pdf', mime: 'application/pdf', size: 1024 },
      created_at: '2026-11-22T09:00:00Z',
      deleted: null,
    },
  ]
  const { calls } = projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', kind: 'pfe', state: 'active' })], {
    chatMessages: initialMessages,
  })

  const { container, sockets } = renderApp('/workspace/org-a/projects/p1?tab=discussion')
  expect(await screen.findByTestId('project-chat-msg-body-msg-0')).toHaveTextContent('Bonjour professeure, voici le plan.')
  expect(screen.getByTestId('project-chat-msg-sender-msg-0')).toHaveTextContent('Amina Bennani')
  expect(screen.getByTestId('project-chat-msg-file-msg-0')).toHaveAttribute('href', '/app/files/cf-1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Send a message.
  fireEvent.change(screen.getByTestId('project-chat-input'), { target: { value: 'Bien reçu, merci.' } })
  fireEvent.click(screen.getByTestId('project-chat-send'))
  expect(await screen.findByTestId('project-chat-msg-body-msg-1')).toHaveTextContent('Bien reçu, merci.')
  const postBody = JSON.parse(String(calls('POST /app/projects/p1/chat/messages')[0]![1]!.body)) as { client_id: string; body: string }
  expect(postBody.body).toBe('Bien reçu, merci.')
  expect(postBody.client_id).toBeTruthy()

  // Realtime WS chat.message triggers refetch and shows new message.
  initialMessages.push({
    id: 'msg-rt',
    channel_id: 'ch-p1',
    sender: { id: 'stu-1', name: 'Amina Bennani', role: 'student' },
    mine: false,
    body: 'Nouveau message temps réel.',
    file: null,
    created_at: '2026-11-22T10:06:00Z',
    deleted: null,
  })
  await waitFor(() => expect(sockets.sockets.length).toBeGreaterThan(0))
  act(() => {
    sockets.sockets[0]!.accept([`user:${PROF.id}`])
    sockets.sockets[0]!.receive({
      type: 'chat.message',
      topic: `user:${PROF.id}`,
      seq: 1,
      data: { channel: 'ch-p1', id: 'msg-rt' },
    })
  })
  expect(await screen.findByTestId('project-chat-msg-body-msg-rt')).toHaveTextContent('Nouveau message temps réel.')

  // Delete student message shows tombstone.
  fireEvent.click(screen.getByTestId('project-chat-msg-delete-msg-0'))
  fireEvent.click(await screen.findByTestId('project-chat-delete-modal-submit'))
  expect(await screen.findByTestId('project-chat-msg-deleted-msg-0')).toHaveTextContent('Message supprimé par l’enseignant')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('professor project detail: read-only chat disables composer with archived notice', async () => {
  projectsBackend([makeProject({ id: 'p2', title: 'PFE Archivé', kind: 'pfe', state: 'archived', read_only: true })])
  const { container } = renderApp('/workspace/org-a/projects/p2?tab=discussion')
  expect(await screen.findByTestId('project-chat-readonly')).toHaveTextContent('Le projet est archivé : la discussion est en lecture seule.')
  expect(screen.queryByTestId('project-chat-form')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

const meetingAt = (id: string, scheduled_at: string, state: ProjectMeeting['state'] = 'scheduled'): ProjectMeeting => ({
  id,
  org_id: 'org-a',
  project_id: 'p1',
  title: `Réunion ${id}`,
  scheduled_at,
  location: '',
  agenda_md: '',
  minutes_md: '',
  state,
  created_by: PROF.id,
  created_at: '2026-11-01T10:00:00Z',
  updated_at: '2026-11-01T10:00:00Z',
})

const milestoneAt = (id: string, position: number, status: ProjectMilestone['status'], due_at: string | null): ProjectMilestone => ({
  id,
  org_id: 'org-a',
  project_id: 'p1',
  title: `Jalon ${id}`,
  description_md: '',
  due_at,
  position,
  status,
  completed_at: null,
  created_by: PROF.id,
  created_at: '2026-11-01T10:00:00Z',
  updated_at: '2026-11-01T10:00:00Z',
})

const reportOf = (id: string, rev: number): ProjectReport => ({
  id,
  project_id: 'p1',
  rev,
  note_md: '',
  submitted_by: 'stu-1',
  submitted_by_name: 'Amina Bennani',
  files: [],
  feedback: [],
  created_at: '2026-11-20T10:00:00Z',
})

const search = (app: ReturnType<typeof renderApp>['app']) => app.router.state.location.search as { tab?: string }

test('project tabs: the overview by default, the tab kept in the URL, an unknown one ignored', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })])
  const { app, container } = renderApp('/workspace/org-a/projects/p1?tab=nope')
  expect(await screen.findByTestId('project-tabs-tab-overview')).toHaveAttribute('aria-selected', 'true')
  expect(search(app).tab).toBeUndefined()
  expect(await screen.findByTestId('project-overview-todo-empty')).toBeInTheDocument()
  expect(screen.getByTestId('project-overview-next-empty')).toBeInTheDocument()
  expect(screen.getByTestId('project-overview-progress-empty')).toBeInTheDocument()
  // A tab not visited is not mounted.
  expect(screen.queryByTestId('project-chat')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-milestones-card')).not.toBeInTheDocument()

  await openTab('plan')
  expect(search(app).tab).toBe('plan')
  await openTab('overview')
  expect(search(app).tab).toBeUndefined()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // The header leads to the details tab to add students.
  fireEvent.click(screen.getByTestId('project-header-add-student'))
  expect(await screen.findByTestId('project-student-search')).toBeInTheDocument()
  expect(search(app).tab).toBe('details')
  expect(screen.getByTestId('project-tabs-tab-details')).toHaveFocus()
})

test('project overview: lists what to do, the next meeting and the progress, each leading to its tab', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], {
    reports: [reportOf('rep-1', 1), reportOf('rep-2', 2)],
    milestones: [milestoneAt('late', 0, 'todo', '2020-01-01T10:00:00Z'), milestoneAt('done', 1, 'done', '2020-01-01T10:00:00Z')],
    meetings: [meetingAt('next', '2099-01-01T10:00:00Z'), meetingAt('lapsed', '2020-05-01T10:00:00Z'), meetingAt('held', '2020-02-01T10:00:00Z', 'held')],
  })
  const { app, container } = renderApp('/workspace/org-a/projects/p1')

  expect(await screen.findByTestId('project-overview-todo-report-rep-2')).toHaveTextContent('v2')
  // Only the latest report counts.
  expect(screen.queryByTestId('project-overview-todo-report-rep-1')).not.toBeInTheDocument()
  expect(screen.getByTestId('project-overview-todo-milestone-late')).toHaveTextContent('Jalon late')
  expect(screen.queryByTestId('project-overview-todo-milestone-done')).not.toBeInTheDocument()
  expect(screen.getByTestId('project-overview-todo-meeting-lapsed')).toHaveTextContent('Réunion lapsed')
  expect(screen.queryByTestId('project-overview-todo-meeting-held')).not.toBeInTheDocument()
  expect(screen.getByTestId('project-overview-next-title')).toHaveTextContent('Réunion next')
  expect(screen.getByTestId('project-overview-progress-value')).toHaveTextContent('1 sur 2')
  expect(screen.getByTestId('project-overview-progress-bar')).toHaveAttribute('aria-valuenow', '50')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('project-overview-todo-report-rep-2'))
  expect(await screen.findByTestId('project-reports-list')).toBeInTheDocument()
  expect(search(app).tab).toBe('reports')
})

test('project overview: an unreadable source is said, never "nothing to do"; an archived project lists nothing to do', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], { failReports: true })
  renderApp('/workspace/org-a/projects/p1')
  expect(await screen.findByTestId('project-overview-reports-error')).toBeInTheDocument()
  expect(screen.queryByTestId('project-overview-todo')).not.toBeInTheDocument()
  cleanup()

  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', state: 'archived', read_only: true })], { reports: [reportOf('rep-1', 1)] })
  renderApp('/workspace/org-a/projects/p1')
  expect(await screen.findByTestId('project-overview-progress')).toBeInTheDocument()
  expect(screen.queryByTestId('project-overview-todo')).not.toBeInTheDocument()
})

test('unsaved text survives a change of tab', async () => {
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], { reports: [reportOf('rep-1', 1)] })
  renderApp('/workspace/org-a/projects/p1?tab=plan')
  fireEvent.click(await screen.findByTestId('project-milestone-add-toggle'))
  fireEvent.change(screen.getByTestId('project-milestone-create-title'), { target: { value: 'Brouillon de jalon' } })
  await openTab('reports')
  fireEvent.click(await screen.findByTestId('project-report-feedback-open-rep-1'))
  fireEvent.change(screen.getByTestId('project-report-feedback-comment-input-rep-1'), { target: { value: 'Retour en cours' } })
  await openTab('discussion')
  fireEvent.change(await screen.findByTestId('project-chat-input'), { target: { value: 'Message en cours' } })
  await openTab('details')
  fireEvent.click(screen.getByTestId('project-edit-open'))
  fireEvent.change(screen.getByTestId('project-edit-title'), { target: { value: 'Titre en cours' } })

  await openTab('plan')
  expect(screen.getByTestId('project-milestone-create-title')).toHaveValue('Brouillon de jalon')
  await openTab('reports')
  expect(screen.getByTestId('project-report-feedback-comment-input-rep-1')).toHaveValue('Retour en cours')
  await openTab('discussion')
  expect(screen.getByTestId('project-chat-input')).toHaveValue('Message en cours')
  await openTab('details')
  expect(screen.getByTestId('project-edit-title')).toHaveValue('Titre en cours')
})

test('discussion: the tab counts unread messages and only its opening marks them read', async () => {
  const { calls } = projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], {
    attention: { p1: { unread: 2 } },
    chatUnread: 2,
    chatMessages: [
      {
        id: 'msg-0',
        channel_id: 'ch-p1',
        sender: { id: 'stu-1', name: 'Amina Bennani', role: 'student' },
        mine: false,
        body: 'Bonjour',
        file: null,
        created_at: '2026-11-22T09:00:00Z',
        deleted: null,
      },
    ],
  })
  const { app } = renderApp('/workspace/org-a/projects')
  expect(await screen.findByTestId('projects-flag-unread-p1')).toHaveTextContent('2 messages non lus')
  const listKey = ['projects', 'list', 'active', '', '']
  fireEvent.click(screen.getByTestId('projects-link-p1'))
  expect(await screen.findByTestId('project-tabs-tab-discussion-badge')).toHaveTextContent('2')
  expect(app.queryClient.getQueryState(listKey)?.isInvalidated).toBe(false)
  // Longer than the read mark's delay.
  await act(() => new Promise((resolve) => setTimeout(resolve, 1200)))
  expect(calls('PUT /app/chat/channels/ch-p1/read')).toHaveLength(0)

  await openTab('discussion')
  await waitFor(() => expect(calls('PUT /app/chat/channels/ch-p1/read')).toHaveLength(1), { timeout: 3000 })
  await waitFor(() => expect(screen.queryByTestId('project-tabs-tab-discussion-badge')).not.toBeInTheDocument())
  expect(app.queryClient.getQueryState(listKey)?.isInvalidated).toBe(true)
})

test('close a meeting: the minutes are recorded and it is held; a draft stays until cancelled', async () => {
  const { calls } = projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], {
    meetings: [meetingAt('m1', '2020-05-01T10:00:00Z'), meetingAt('m2', '2020-04-01T10:00:00Z', 'held')],
  })
  const { container } = renderApp('/workspace/org-a/projects/p1?tab=meetings')
  expect(await screen.findByTestId('project-meeting-close-m1')).toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-close-m2')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('project-meeting-close-m1'))
  expect(screen.getByTestId('project-meeting-close-minutes-m1')).toHaveFocus()
  fireEvent.change(screen.getByTestId('project-meeting-close-minutes-m1'), { target: { value: 'Abandonné' } })
  fireEvent.click(screen.getByTestId('project-meeting-close-cancel-m1'))
  fireEvent.click(screen.getByTestId('project-meeting-close-m1'))
  expect(screen.getByTestId('project-meeting-close-minutes-m1')).toHaveValue('')
  fireEvent.change(screen.getByTestId('project-meeting-close-minutes-m1'), { target: { value: 'Périmètre validé.' } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('project-meeting-close-submit-m1'))

  expect(await screen.findByTestId('project-meeting-minutes-m1')).toHaveTextContent('Périmètre validé.')
  expect(screen.getByTestId('project-meeting-state-m1')).toHaveTextContent('Tenue')
  expect(screen.queryByTestId('project-meeting-close-m1')).not.toBeInTheDocument()
  expect(JSON.parse(String(calls('PATCH /app/projects/p1/meetings/m1')[0]![1]!.body))).toEqual({
    minutes_md: 'Périmètre validé.',
    state: 'held',
  })
})

test('limits show only when reached', async () => {
  const students = Array.from({ length: 6 }, (_, i) => ({ account_id: `s${i}`, display_name: `Student ${i}`, linked_at: '2026-11-12T10:00:00Z' }))
  projectsBackend([makeProject({ id: 'p1', title: 'PFE IA', students })], {
    milestones: Array.from({ length: 100 }, (_, i) => milestoneAt(`x${i}`, i, 'todo', null)),
  })
  renderApp('/workspace/org-a/projects/p1?tab=details')
  expect(await screen.findByTestId('project-students-limit')).toBeInTheDocument()
  expect(screen.queryByTestId('project-header-add-student')).not.toBeInTheDocument()
  await openTab('plan')
  expect(await screen.findByTestId('project-milestones-limit')).toBeInTheDocument()
  expect(screen.queryByTestId('project-milestone-add-toggle')).not.toBeInTheDocument()
  await openTab('meetings')
  expect(await screen.findByTestId('project-meetings-empty')).toBeInTheDocument()
  expect(screen.queryByTestId('project-meetings-limit')).not.toBeInTheDocument()
})

test('project page under impersonation: every tab reads, none writes', async () => {
  const { calls } = projectsBackend([makeProject({ id: 'p1', title: 'PFE IA' })], {
    account: { ...PROF, impersonator_id: 'adm-1' },
    chatCanSend: false,
    chatReadOnly: '',
    chatUnread: 1,
    reports: [reportOf('rep-1', 1)],
    milestones: [milestoneAt('a', 0, 'todo', null)],
    meetings: [meetingAt('m1', '2020-05-01T10:00:00Z')],
  })
  const { container } = renderApp('/workspace/org-a/projects/p1')
  expect(await screen.findByTestId('project-readonly-banner')).toBeInTheDocument()
  expect(screen.queryByTestId('project-header-add-student')).not.toBeInTheDocument()
  await openTab('plan')
  expect(await screen.findByTestId('project-milestone-status-a')).toBeInTheDocument()
  expect(screen.queryByTestId('project-milestone-more-a')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-milestone-add-toggle')).not.toBeInTheDocument()
  await openTab('meetings')
  expect(await screen.findByTestId('project-meeting-state-m1')).toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-close-m1')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-meeting-more-m1')).not.toBeInTheDocument()
  await openTab('reports')
  expect(await screen.findByTestId('project-report-rev-rep-1')).toBeInTheDocument()
  expect(screen.queryByTestId('project-report-feedback-open-rep-1')).not.toBeInTheDocument()
  await openTab('discussion')
  expect(await screen.findByTestId('project-chat-readonly')).toBeInTheDocument()
  await openTab('details')
  expect(screen.queryByTestId('project-edit-open')).not.toBeInTheDocument()
  expect(screen.queryByTestId('project-student-add')).not.toBeInTheDocument()
  expect(screen.getByTestId('project-complete')).toBeDisabled()
  expect(screen.getByTestId('project-archive')).toBeDisabled()
  expect(screen.queryByTestId('project-more')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  await act(() => new Promise((resolve) => setTimeout(resolve, 1200)))
  expect(calls('PUT /app/chat/channels/ch-p1/read')).toHaveLength(0)
})

test('project page: a project that cannot be read shows its error', async () => {
  projectsBackend([])
  renderApp('/workspace/org-a/projects/missing?tab=plan')
  expect(await screen.findByTestId('project-error')).toBeInTheDocument()
  expect(screen.queryByTestId('project-tabs')).not.toBeInTheDocument()
})
