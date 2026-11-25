import { fireEvent, screen } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Project } from '../workspace/projects-api'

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
    },
  })

  const { container } = renderApp('/home/projects/p2')
  expect(await screen.findByTestId('student-project-readonly-banner')).toHaveTextContent('Ce projet est en lecture seule.')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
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
