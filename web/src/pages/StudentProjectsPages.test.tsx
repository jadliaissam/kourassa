import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { FakeXhr, installFakeXhr } from '../test/fakeXhr'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { ChatMessage } from '../app/chat-api'
import type { MilestoneStatus, Project, ProjectMeeting, ProjectMilestone, ProjectReport } from '../workspace/projects-api'

const STUDENT: Account = {
  ...PROFESSOR,
  id: 'stu-1',
  kind: 'student',
  email: 'amina@etu.test',
  display_name: 'Amina Bennani',
  active_org_id: 'org-a',
  email_verified: true,
}

const P1: Project = {
  id: 'p1',
  org_id: 'org-a',
  supervisor_id: 'prof-1',
  supervisor_name: 'Nadia Prof',
  semester_id: 'sem-1',
  semester_label: 'S1',
  title: 'PFE Vision',
  kind: 'pfe',
  state: 'active',
  description_md: 'Détection d’objets par caméra.',
  company_name: 'TechLab',
  external_supervisor: 'Karim Ext',
  starts_on: '2026-02-01',
  ends_on: '2026-06-30',
  read_only: false,
  archived_at: null,
  created_at: '2026-11-10T10:00:00Z',
  updated_at: '2026-11-10T10:00:00Z',
  students: [
    { account_id: 'stu-1', display_name: 'Amina Bennani', linked_at: '2026-11-10T10:00:00Z' },
    { account_id: 'stu-2', display_name: 'Youssef Alami', linked_at: '2026-11-10T10:00:00Z' },
  ],
}

const P2: Project = {
  ...P1,
  id: 'p2',
  title: 'Stage Ancien',
  kind: 'internship',
  state: 'archived',
  read_only: true,
  company_name: 'Maroc Telecom',
  students: [{ account_id: 'stu-1', display_name: 'Amina Bennani', linked_at: '2026-11-01T10:00:00Z' }],
}

test('student projects list: shows linked projects, pagination, and navigates to detail', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects': (_init, url) => {
        const cursor = url.searchParams.get('cursor')
        if (!cursor) return json(200, { projects: [P1], next: 'c2' })
        return json(200, { projects: [P2], next: '' })
      },
      'GET /app/me/projects/p1': () => json(200, { project: P1 }),
      'GET /app/me/projects/p1/milestones': () => json(200, { milestones: [] }),
      'GET /app/me/projects/p1/meetings': () => json(200, { meetings: [] }),
      'GET /app/me/projects/p1/reports': () => json(200, { reports: [] }),
      'GET /app/me/projects/p1/chat': () =>
        json(200, {
          channel: { id: 'ch-p1', kind: 'project', project_id: 'p1', enabled: true, can_send: true, read_only: '', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
    },
  })

  const { container } = renderApp('/home/projects')
  expect(await screen.findByTestId('student-projects-title-p1')).toHaveTextContent('PFE Vision')
  expect(screen.getByTestId('student-projects-supervisor-p1')).toHaveTextContent('Nadia Prof')
  expect(screen.getByTestId('student-projects-company-p1')).toHaveTextContent('TechLab')
  expect(screen.getByTestId('student-projects-dates-p1')).toBeInTheDocument()
  expect(screen.getByTestId('student-projects-shell-tabbar-item-projects')).toHaveAttribute('aria-current', 'page')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-projects-load-more'))
  expect(await screen.findByTestId('student-projects-title-p2')).toHaveTextContent('Stage Ancien')
  expect(screen.getByTestId('student-projects-readonly-p2')).toHaveTextContent('Lecture seule')

  fireEvent.click(screen.getByTestId('student-projects-link-p1'))
  expect(await screen.findByTestId('student-project-header-title')).toHaveTextContent('PFE Vision')
  expect(screen.getByTestId('student-project-supervisor-value')).toHaveTextContent('Nadia Prof')
  expect(screen.getByTestId('student-project-description')).toHaveTextContent('Détection d’objets par caméra.')
  expect(screen.getByTestId('student-project-teammate-stu-2')).toHaveTextContent('Youssef Alami')
  expect(screen.queryByTestId('student-project-readonly-banner')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student meetings: upcoming soonest first, then past, with a lapsed one marked', async () => {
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
    created_by: 'prof-1',
    created_at: '2026-11-01T10:00:00Z',
    updated_at: '2026-11-01T10:00:00Z',
  })
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p1': () => json(200, { project: P1 }),
      'GET /app/me/projects/p1/milestones': () => json(200, { milestones: [] }),
      'GET /app/me/projects/p1/meetings': () =>
        json(200, {
          meetings: [
            meeting('far', '2099-06-01T10:00:00Z'),
            meeting('soon', '2099-01-01T10:00:00Z'),
            meeting('lapsed', '2020-05-01T10:00:00Z'),
          ],
        }),
      'GET /app/me/projects/p1/reports': () => json(200, { reports: [] }),
      'GET /app/me/projects/p1/chat': () =>
        json(200, {
          channel: { id: 'ch-p1', kind: 'project', project_id: 'p1', enabled: true, can_send: true, read_only: '', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
    },
  })
  const { container } = renderApp('/home/projects/p1')
  const ids = (list: string) => Array.from(screen.getByTestId(list).children, (li) => li.getAttribute('data-testid'))

  expect(await screen.findByTestId('student-project-meetings-list-upcoming-title')).toHaveTextContent('À venir')
  expect(ids('student-project-meetings-list-upcoming-list')).toEqual(['student-project-meeting-soon', 'student-project-meeting-far'])
  expect(ids('student-project-meetings-list-past-list')).toEqual(['student-project-meeting-lapsed'])
  expect(screen.getByTestId('student-project-meeting-lapsed-lapsed')).toHaveTextContent('Date passée')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student project detail: shows read-only notice when read_only is true', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p2': () => json(200, { project: P2 }),
      'GET /app/me/projects/p2/meetings': () => json(200, { meetings: [] }),
      'GET /app/me/projects/p2/reports': () => json(200, { reports: [] }),
      'GET /app/me/projects/p2/chat': () =>
        json(200, {
          channel: { id: 'ch-p2', kind: 'project', project_id: 'p2', enabled: true, can_send: false, read_only: 'project_archived', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
      'GET /app/me/projects/p2/milestones': () =>
        json(200, {
          milestones: [
            {
              id: 'm1',
              org_id: 'org-a',
              project_id: 'p2',
              title: 'Rapport final',
              description_md: '',
              due_at: '2026-06-01T12:00:00Z',
              position: 0,
              status: 'todo',
              completed_at: null,
              created_by: 'prof-1',
              created_at: '2026-11-01T10:00:00Z',
              updated_at: '2026-11-01T10:00:00Z',
            },
          ],
        }),
    },
  })

  const { container } = renderApp('/home/projects/p2')
  expect(await screen.findByTestId('student-project-readonly-banner')).toHaveTextContent('Ce projet est en lecture seule.')
  expect(await screen.findByTestId('student-project-milestone-title-m1')).toHaveTextContent('Rapport final')
  expect(screen.queryByTestId('student-project-milestone-status-select-m1')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student project detail: lists milestones in order, formats due date, and toggles status', async () => {
  const milestones: ProjectMilestone[] = [
    {
      id: 'm1',
      org_id: 'org-a',
      project_id: 'p1',
      title: 'État de l’art',
      description_md: 'Synthèse biblio',
      due_at: '2020-02-01T15:00:00Z',
      position: 0,
      status: 'todo',
      completed_at: null,
      created_by: 'prof-1',
      created_at: '2026-11-10T10:00:00Z',
      updated_at: '2026-11-10T10:00:00Z',
    },
  ]

  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p1': () => json(200, { project: P1 }),
      'GET /app/me/projects/p1/milestones': () => json(200, { milestones }),
      'GET /app/me/projects/p1/meetings': () => json(200, { meetings: [] }),
      'GET /app/me/projects/p1/reports': () => json(200, { reports: [] }),
      'GET /app/me/projects/p1/chat': () =>
        json(200, {
          channel: { id: 'ch-p1', kind: 'project', project_id: 'p1', enabled: true, can_send: true, read_only: '', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
      'PATCH /app/me/projects/p1/milestones/m1': (init) => {
        const { status } = JSON.parse(String(init!.body)) as { status: MilestoneStatus }
        milestones[0] = {
          ...milestones[0]!,
          status,
          completed_at: status === 'done' ? '2026-11-21T10:00:00Z' : null,
        }
        return json(200, { milestone: milestones[0] })
      },
    },
  })

  const { container } = renderApp('/home/projects/p1')
  expect(await screen.findByTestId('student-project-milestone-title-m1')).toHaveTextContent('État de l’art')
  expect(screen.getByTestId('student-project-milestone-description-m1')).toHaveTextContent('Synthèse biblio')
  expect(screen.getByTestId('student-project-milestone-due-m1')).toBeInTheDocument()
  expect(screen.getByTestId('student-project-milestone-overdue-m1')).toHaveTextContent('En retard')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('student-project-milestone-status-select-m1'), { target: { value: 'done' } })
  expect(await screen.findByTestId('student-project-milestone-status-m1')).toHaveTextContent('Terminé')
  expect(screen.queryByTestId('student-project-milestone-overdue-m1')).not.toBeInTheDocument()
})

test('student projects list: empty state when no linked projects', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects': () => json(200, { projects: [], next: '' }),
    },
  })

  renderApp('/home/projects')
  expect(await screen.findByTestId('student-projects-empty')).toHaveTextContent('Aucun projet')
})

test('student project detail: lists meetings with date/time, location, state, agenda, and minutes (read-only)', async () => {
  const meetings: ProjectMeeting[] = [
    {
      id: 'mt2',
      org_id: 'org-a',
      project_id: 'p1',
      title: 'Point avancement',
      scheduled_at: '2026-12-03T14:30:00Z',
      location: '',
      agenda_md: 'Démo prototype',
      minutes_md: '',
      state: 'cancelled',
      created_by: 'prof-1',
      created_at: '2026-11-20T10:00:00Z',
      updated_at: '2026-11-20T10:00:00Z',
    },
    {
      id: 'mt1',
      org_id: 'org-a',
      project_id: 'p1',
      title: 'Lancement PFE',
      scheduled_at: '2026-11-26T10:00:00Z',
      location: 'Salle B12',
      agenda_md: 'Revue du sujet',
      minutes_md: 'Périmètre approuvé.',
      state: 'held',
      created_by: 'prof-1',
      created_at: '2026-11-18T10:00:00Z',
      updated_at: '2026-11-26T12:00:00Z',
    },
  ]

  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p1': () => json(200, { project: P1 }),
      'GET /app/me/projects/p1/milestones': () => json(200, { milestones: [] }),
      'GET /app/me/projects/p1/meetings': () => json(200, { meetings }),
      'GET /app/me/projects/p1/reports': () => json(200, { reports: [] }),
      'GET /app/me/projects/p1/chat': () =>
        json(200, {
          channel: { id: 'ch-p1', kind: 'project', project_id: 'p1', enabled: true, can_send: true, read_only: '', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
    },
  })

  const { container } = renderApp('/home/projects/p1')
  expect(await screen.findByTestId('student-project-meeting-title-mt1')).toHaveTextContent('Lancement PFE')
  expect(screen.getByTestId('student-project-meeting-state-mt1')).toHaveTextContent('Tenue')
  expect(screen.getByTestId('student-project-meeting-scheduled-mt1')).toBeInTheDocument()
  expect(screen.getByTestId('student-project-meeting-location-mt1')).toHaveTextContent('Salle B12')
  expect(screen.getByTestId('student-project-meeting-agenda-mt1')).toHaveTextContent('Revue du sujet')
  expect(screen.getByTestId('student-project-meeting-minutes-mt1')).toHaveTextContent('Périmètre approuvé.')
  expect(screen.getByTestId('student-project-meeting-state-mt2')).toHaveTextContent('Annulée')
  expect(screen.queryByTestId('student-project-meeting-location-mt2')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-project-meeting-minutes-mt2')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student project detail: upload project_report files, submit version, and view history', async () => {
  installFakeXhr()
  const reports: ProjectReport[] = []
  let fileSeq = 0

  const { calls } = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p1': () => json(200, { project: P1 }),
      'GET /app/me/projects/p1/milestones': () => json(200, { milestones: [] }),
      'GET /app/me/projects/p1/meetings': () => json(200, { meetings: [] }),
      'GET /app/me/projects/p1/reports': () => json(200, { reports }),
      'GET /app/me/projects/p1/chat': () =>
        json(200, {
          channel: { id: 'ch-p1', kind: 'project', project_id: 'p1', enabled: true, can_send: true, read_only: '', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
      'POST /app/files': (init) => {
        const b = JSON.parse(String(init!.body)) as { purpose: string; name: string; size: number }
        const id = `rf-${++fileSeq}`
        return json(201, {
          file: { id, purpose: b.purpose, name: b.name, mime: 'application/pdf', size: b.size, url: `/app/files/${id}`, created_at: '' },
          upload: { method: 'PUT', url: `https://bucket.example/kourassa-files/orgs/org-a/${id}`, headers: {}, expires_at: '' },
        })
      },
      'POST /app/me/projects/p1/reports': (init) => {
        const b = JSON.parse(String(init!.body)) as { note_md?: string; file_ids: string[] }
        const rep: ProjectReport = {
          id: `rep-${reports.length + 1}`,
          project_id: 'p1',
          rev: reports.length + 1,
          note_md: b.note_md ?? '',
          submitted_by: STUDENT.id,
          submitted_by_name: STUDENT.display_name,
          files: b.file_ids.map((id) => ({ id, name: 'rapport-v1.pdf', mime: 'application/pdf', size: 2048 })),
          feedback: [],
          created_at: '2026-11-22T14:00:00Z',
        }
        reports.unshift(rep)
        return json(201, { report: rep })
      },
    },
  })

  const { container } = renderApp('/home/projects/p1')
  expect(await screen.findByTestId('student-project-reports-empty')).toBeInTheDocument()
  expect(screen.getByTestId('student-project-report-submit')).toBeDisabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  const file = new File([new Uint8Array(2048)], 'rapport-v1.pdf', { type: 'application/pdf' })
  fireEvent.change(screen.getByTestId('student-project-report-file-input'), { target: { files: [file] } })

  await waitFor(() => expect(FakeXhr.instances).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/files')[0]![1]!.body))).toEqual({
    purpose: 'project_report',
    name: 'rapport-v1.pdf',
    size: 2048,
  })

  act(() => FakeXhr.instances[0]!.progress(1024, 2048))
  expect(await screen.findByTestId('student-project-report-upload-progress')).toHaveTextContent('50 %')

  act(() => FakeXhr.instances[0]!.respond(200))
  expect(await screen.findByTestId('student-project-report-staged-file-rf-1')).toHaveTextContent('rapport-v1.pdf')
  expect(screen.getByTestId('student-project-report-submit')).not.toBeDisabled()

  fireEvent.change(screen.getByTestId('student-project-report-note'), { target: { value: 'Première version complète' } })
  fireEvent.click(screen.getByTestId('student-project-report-submit'))

  expect(await screen.findByTestId('student-project-report-rev-rep-1')).toHaveTextContent('v1')
  expect(screen.getByTestId('student-project-report-meta-rep-1')).toHaveTextContent('Amina Bennani')
  expect(screen.getByTestId('student-project-report-note-rep-1')).toHaveTextContent('Première version complète')
  const link = screen.getByTestId('student-project-report-file-link-rep-1-rf-1')
  expect(link).toHaveAttribute('href', '/app/me/projects/p1/reports/files/rf-1/download')
  expect(link).toHaveTextContent('rapport-v1.pdf')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student project detail: read-only project hides report submission form while keeping history', async () => {
  const reports: ProjectReport[] = [
    {
      id: 'rep-1',
      project_id: 'p2',
      rev: 1,
      note_md: 'Version finale',
      submitted_by: STUDENT.id,
      submitted_by_name: STUDENT.display_name,
      files: [{ id: 'rf-1', name: 'final.pdf', mime: 'application/pdf', size: 4096 }],
      feedback: [
        {
          id: 'fb-1',
          status: 'approved',
          comment_md: 'Très bon travail.',
          author_name: 'Prof. Nadia',
          created_at: '2026-11-16T09:30:00Z',
        },
      ],
      created_at: '2026-11-15T10:00:00Z',
    },
  ]

  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p2': () => json(200, { project: P2 }),
      'GET /app/me/projects/p2/milestones': () => json(200, { milestones: [] }),
      'GET /app/me/projects/p2/meetings': () => json(200, { meetings: [] }),
      'GET /app/me/projects/p2/reports': () => json(200, { reports }),
      'GET /app/me/projects/p2/chat': () =>
        json(200, {
          channel: { id: 'ch-p2', kind: 'project', project_id: 'p2', enabled: true, can_send: false, read_only: 'project_archived', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
    },
  })

  const { container } = renderApp('/home/projects/p2')
  expect(await screen.findByTestId('student-project-report-rev-rep-1')).toHaveTextContent('v1')
  expect(screen.queryByTestId('student-project-report-form')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-project-report-file-link-rep-1-rf-1')).toHaveAttribute(
    'href',
    '/app/me/projects/p2/reports/files/rf-1/download',
  )
  expect(screen.getByTestId('student-project-report-feedback-status-rep-1-fb-1')).toHaveTextContent('Approuvé')
  expect(screen.getByTestId('student-project-report-feedback-meta-rep-1-fb-1')).toHaveTextContent('Prof. Nadia')
  expect(screen.getByTestId('student-project-report-feedback-comment-rep-1-fb-1')).toHaveTextContent('Très bon travail.')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student project detail: renders chat messages, sends message, and updates via WS', async () => {
  const messages: ChatMessage[] = [
    {
      id: 'msg-1',
      channel_id: 'ch-p1',
      sender: { id: 'prof-1', name: 'Nadia Prof', role: 'professor' },
      mine: false,
      body: 'Pensez à déposer le rapport vendredi.',
      file: null,
      created_at: '2026-11-22T09:00:00Z',
      deleted: null,
    },
  ]

  const { calls } = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p1': () => json(200, { project: P1 }),
      'GET /app/me/projects/p1/milestones': () => json(200, { milestones: [] }),
      'GET /app/me/projects/p1/meetings': () => json(200, { meetings: [] }),
      'GET /app/me/projects/p1/reports': () => json(200, { reports: [] }),
      'GET /app/me/projects/p1/chat': () =>
        json(200, {
          channel: { id: 'ch-p1', kind: 'project', project_id: 'p1', enabled: true, can_send: true, read_only: '', unread: 0, last_read_id: null },
          messages,
          more: false,
        }),
      'POST /app/me/projects/p1/chat/messages': (init) => {
        const b = JSON.parse(String(init!.body)) as { client_id: string; body: string }
        const msg: ChatMessage = {
          id: 'msg-2',
          channel_id: 'ch-p1',
          sender: { id: STUDENT.id, name: STUDENT.display_name, role: 'student' },
          mine: true,
          body: b.body,
          file: null,
          created_at: '2026-11-22T09:05:00Z',
          deleted: null,
        }
        messages.push(msg)
        return json(201, { message: msg })
      },
      'PUT /app/chat/channels/ch-p1/read': () => new Response(null, { status: 204 }),
    },
  })

  const { container, sockets } = renderApp('/home/projects/p1')
  expect(await screen.findByTestId('student-project-chat-msg-body-msg-1')).toHaveTextContent('Pensez à déposer le rapport vendredi.')
  expect(screen.queryByTestId('student-project-chat-msg-delete-msg-1')).not.toBeInTheDocument()

  fireEvent.change(screen.getByTestId('student-project-chat-input'), { target: { value: 'C’est noté, merci !' } })
  fireEvent.click(screen.getByTestId('student-project-chat-send'))
  expect(await screen.findByTestId('student-project-chat-msg-body-msg-2')).toHaveTextContent('C’est noté, merci !')
  expect(calls('POST /app/me/projects/p1/chat/messages')).toHaveLength(1)

  // WS chat.message event triggers refetch.
  messages.push({
    id: 'msg-3',
    channel_id: 'ch-p1',
    sender: { id: 'prof-1', name: 'Nadia Prof', role: 'professor' },
    mine: false,
    body: 'Parfait.',
    file: null,
    created_at: '2026-11-22T09:06:00Z',
    deleted: null,
  })
  await waitFor(() => expect(sockets.sockets.length).toBeGreaterThan(0))
  act(() => {
    sockets.sockets[0]!.accept([`user:${STUDENT.id}`])
    sockets.sockets[0]!.receive({
      type: 'chat.message',
      topic: `user:${STUDENT.id}`,
      seq: 1,
      data: { channel: 'ch-p1', id: 'msg-3' },
    })
  })
  expect(await screen.findByTestId('student-project-chat-msg-body-msg-3')).toHaveTextContent('Parfait.')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student project detail: read-only chat disables composer with notice', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p2': () => json(200, { project: P2 }),
      'GET /app/me/projects/p2/milestones': () => json(200, { milestones: [] }),
      'GET /app/me/projects/p2/meetings': () => json(200, { meetings: [] }),
      'GET /app/me/projects/p2/reports': () => json(200, { reports: [] }),
      'GET /app/me/projects/p2/chat': () =>
        json(200, {
          channel: { id: 'ch-p2', kind: 'project', project_id: 'p2', enabled: true, can_send: false, read_only: 'project_archived', unread: 0, last_read_id: null },
          messages: [],
          more: false,
        }),
    },
  })

  const { container } = renderApp('/home/projects/p2')
  expect(await screen.findByTestId('student-project-chat-readonly')).toHaveTextContent(
    'Le projet est archivé : la discussion est en lecture seule.',
  )
  expect(screen.queryByTestId('student-project-chat-form')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})
