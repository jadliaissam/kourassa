import { fireEvent, screen } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { MilestoneStatus, Project, ProjectMeeting, ProjectMilestone } from '../workspace/projects-api'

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

test('student project detail: shows read-only notice when read_only is true', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/projects/p2': () => json(200, { project: P2 }),
      'GET /app/me/projects/p2/meetings': () => json(200, { meetings: [] }),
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
