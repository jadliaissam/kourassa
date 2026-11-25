import { fireEvent, screen } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { PhdComment, PhdCommentInput, PhdRecord, PhdStage } from '../workspace/phd-api'

const STUDENT: Account = {
  ...PROFESSOR,
  id: 'stu-1',
  kind: 'student',
  email: 'amina@etu.test',
  display_name: 'Amina Bennani',
  active_org_id: 'org-a',
  email_verified: true,
}

const P1: PhdRecord = {
  id: 'phd-1',
  org_id: 'org-a',
  supervisor_id: 'prof-1',
  supervisor_name: 'Nadia Prof',
  student: { id: 'stu-1', display_name: 'Amina Bennani' },
  title: 'Apprentissage profond appliqué',
  abstract_md: 'Étude des modèles de vision.',
  laboratory: 'LRI',
  specialty: 'IA',
  enrollment_year: 2025,
  state: 'active',
  started_on: '2025-10-01',
  defended_on: null,
  read_only: false,
  created_at: '2026-11-10T10:00:00Z',
  updated_at: '2026-11-10T10:00:00Z',
  cosupervisors: [{ professor_id: 'prof-2', display_name: 'Karim Co', added_at: '2026-11-10T10:00:00Z' }],
}

const P2: PhdRecord = {
  ...P1,
  id: 'phd-2',
  title: 'Thèse archivée',
  state: 'archived',
  read_only: true,
  cosupervisors: [],
}

test('student phd list: shows linked PhD records, pagination, and navigates to detail', async () => {
  const comments: PhdComment[] = [
    {
      id: 'c-1',
      phd_id: 'phd-1',
      author_id: 'prof-1',
      author_name: 'Nadia Prof',
      author_kind: 'professor',
      target_kind: 'record',
      target_id: null,
      body_md: 'Bienvenue dans votre espace doctorat.',
      created_at: '2026-11-10T12:00:00Z',
    },
  ]

  const stages: PhdStage[] = [
    {
      id: 'st-1',
      phd_id: 'phd-1',
      title: 'État de l’art',
      description_md: 'Synthèse des travaux récents.',
      status: 'in_progress',
      due_on: '2020-01-10',
      position: 0,
      completed_at: null,
      created_by: 'prof-1',
      created_at: '2026-11-10T10:00:00Z',
      updated_at: '2026-11-10T10:00:00Z',
    },
    {
      id: 'st-2',
      phd_id: 'phd-1',
      title: 'Validation du protocole',
      description_md: '',
      status: 'done',
      due_on: '2026-01-15',
      position: 1,
      completed_at: '2026-01-12T10:00:00Z',
      created_by: 'prof-1',
      created_at: '2026-11-10T10:00:00Z',
      updated_at: '2026-11-10T10:00:00Z',
    },
  ]

  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/phd': (_init, url) => {
        const cursor = url.searchParams.get('cursor')
        if (!cursor) return json(200, { phds: [P1], next: 'c2' })
        return json(200, { phds: [P2], next: '' })
      },
      'GET /app/me/phd/phd-1': () => json(200, { phd: P1 }),
      'GET /app/me/phd/phd-1/stages': () => json(200, { stages }),
      'GET /app/me/phd/phd-1/comments': () => json(200, { comments, next: '' }),
      'POST /app/me/phd/phd-1/comments': (init) => {
        const b = JSON.parse(String(init!.body)) as PhdCommentInput
        if (!b.body_md.trim()) return apiError(400, 'invalid_body')
        const created: PhdComment = {
          id: 'c-2',
          phd_id: 'phd-1',
          author_id: STUDENT.id,
          author_name: STUDENT.display_name,
          author_kind: 'student',
          target_kind: 'record',
          target_id: null,
          body_md: b.body_md.trim(),
          created_at: '2026-11-11T09:00:00Z',
        }
        comments.unshift(created)
        return json(201, { comment: created })
      },
    },
  })

  const { container } = renderApp('/home/phd')
  expect(await screen.findByTestId('student-phd-title-phd-1')).toHaveTextContent('Apprentissage profond appliqué')
  expect(screen.getByTestId('student-phd-supervisor-phd-1')).toHaveTextContent('Nadia Prof')
  expect(screen.getByTestId('student-phd-shell-tabbar-item-phd')).toHaveAttribute('aria-current', 'page')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-phd-load-more'))
  expect(await screen.findByTestId('student-phd-title-phd-2')).toHaveTextContent('Thèse archivée')
  expect(screen.getByTestId('student-phd-readonly-phd-2')).toHaveTextContent('Lecture seule')

  fireEvent.click(screen.getByTestId('student-phd-link-phd-1'))
  expect(await screen.findByTestId('student-phd-detail-header-title')).toHaveTextContent('Apprentissage profond appliqué')
  expect(screen.getByTestId('student-phd-supervisor-value')).toHaveTextContent('Nadia Prof')
  expect(screen.getByTestId('student-phd-abstract')).toHaveTextContent('Étude des modèles de vision.')
  expect(screen.getByTestId('student-phd-cosupervisor-prof-2')).toHaveTextContent('Karim Co')
  expect(screen.queryByTestId('student-phd-readonly-banner')).not.toBeInTheDocument()
  expect(await screen.findByTestId('student-phd-stage-title-st-1')).toHaveTextContent('État de l’art')
  expect(screen.getByTestId('student-phd-stage-status-st-1')).toHaveTextContent('En cours')
  expect(screen.getByTestId('student-phd-stage-overdue-st-1')).toHaveTextContent('En retard')
  expect(screen.getByTestId('student-phd-stage-due-st-1')).toBeInTheDocument()
  expect(screen.getByTestId('student-phd-stage-description-st-1')).toHaveTextContent('Synthèse des travaux récents.')
  expect(screen.getByTestId('student-phd-stage-status-st-2')).toHaveTextContent('Terminée')
  expect(screen.queryByTestId('student-phd-stage-overdue-st-2')).not.toBeInTheDocument()
  expect(await screen.findByTestId('student-phd-comment-c-1')).toHaveTextContent('Bienvenue dans votre espace doctorat.')

  fireEvent.change(screen.getByTestId('student-phd-comments-input'), { target: { value: 'Merci professeure !' } })
  fireEvent.click(screen.getByTestId('student-phd-comments-submit'))
  expect(await screen.findByTestId('student-phd-comment-c-2')).toHaveTextContent('Merci professeure !')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('student phd detail: shows read-only banner and hides comment form when read_only is true', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/phd/phd-2': () => json(200, { phd: P2 }),
      'GET /app/me/phd/phd-2/stages': () => json(200, { stages: [] }),
      'GET /app/me/phd/phd-2/comments': () => json(200, { comments: [], next: '' }),
    },
  })

  const { container } = renderApp('/home/phd/phd-2')
  expect(await screen.findByTestId('student-phd-readonly-banner')).toBeInTheDocument()
  expect(screen.queryByTestId('student-phd-comments-form')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})
