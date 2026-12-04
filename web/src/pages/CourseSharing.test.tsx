// Course sharing screens (M10-T04c1): the "Partager" dialog, the "Partagés avec
// moi" list, and a shared course's page for each role.
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Collaborator, Colleague, Course, ShareRole } from '../workspace/courses-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }]
const LEILA: Colleague = { id: 'p-leila', display_name: 'Leïla Bennani', email: 'leila@uh2.example' }
const YASSINE: Colleague = { id: 'p-yassine', display_name: 'Yassine Alaoui', email: 'yassine@uh2.example' }

const course = (over: Partial<Course> & Pick<Course, 'id' | 'title'>): Course => ({
  description: '', language: 'fr', created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z', access: 'owner', ...over,
})
const share = (professor: Colleague, role: ShareRole, active = true): Collaborator => ({
  professor, role, active, created_at: '2026-11-01T10:00:00Z', updated_at: '2026-11-01T10:00:00Z',
})

function backend({ own = [] as Course[], shared = [] as Course[], shares = [] as Collaborator[], colleagues = [LEILA, YASSINE] }) {
  const state = { shares: structuredClone(shares) }
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/courses': (_i, url) => json(200, { courses: url.searchParams.get('shared') === '1' ? shared : own, next: '' }),
      'GET /app/courses/*': (_i, url) => {
        const id = url.pathname.split('/')[3]
        const c = [...own, ...shared].find((x) => x.id === id)
        return c ? json(200, { course: c }) : apiError(404, 'not_found')
      },
      'GET /app/courses/*/collaborators': () => json(200, { collaborators: state.shares }),
      'POST /app/courses/*/collaborators/lookup': (init) => {
        const { email } = JSON.parse(String(init!.body)) as { email: string }
        return json(200, { professor: colleagues.find((c) => c.email === email.trim().toLowerCase()) ?? null })
      },
      'PUT /app/courses/*/collaborators/*': (init, url) => {
        const id = url.pathname.split('/')[5]!
        const { role } = JSON.parse(String(init!.body)) as { role: ShareRole }
        const existing = state.shares.find((s) => s.professor.id === id)
        if (existing) {
          existing.role = role
          return json(200, { collaborator: existing })
        }
        const added = share(colleagues.find((c) => c.id === id)!, role)
        state.shares.push(added)
        return json(201, { collaborator: added })
      },
      'DELETE /app/courses/*/collaborators/*': (_i, url) => {
        state.shares = state.shares.filter((s) => s.professor.id !== url.pathname.split('/')[5])
        return new Response(null, { status: 204 })
      },
    },
  })
  return { state, calls }
}

test('the list has "Partagés avec moi": the owner and the access, and its own empty state', async () => {
  backend({ own: [course({ id: 'a', title: 'Algo' })], shared: [course({ id: 's', title: 'Réseaux', access: 'copy', owner: { id: 'p-leila', display_name: 'Leïla Bennani' } })] })
  const { container } = renderApp('/workspace/org-a/courses')
  expect(await screen.findByTestId('courses-link-a')).toHaveTextContent('Algo')
  fireEvent.click(screen.getByTestId('courses-lists-tab-shared'))
  expect(await screen.findByTestId('courses-shared-link-s')).toHaveTextContent('Réseaux')
  expect(screen.getByTestId('courses-shared-owner-s')).toHaveTextContent('Leïla Bennani')
  expect(screen.getByTestId('courses-shared-access-s')).toHaveTextContent('Copie')
  expect(screen.queryByTestId('courses-link-a')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('nothing shared with me: an empty state', async () => {
  backend({ own: [course({ id: 'a', title: 'Algo' })] })
  renderApp('/workspace/org-a/courses')
  fireEvent.click(await screen.findByTestId('courses-lists-tab-shared'))
  expect(await screen.findByTestId('courses-shared-empty')).toHaveTextContent("Aucun cours n'est partagé")
})

test('a read collaborator sees the course, the owner and the role, and cannot change the fields or share', async () => {
  const shared = course({ id: 's', title: 'Réseaux', description: 'IP', access: 'read', owner: { id: 'p-leila', display_name: 'Leïla Bennani' }, syllabus_md: '# Programme' })
  backend({ shared: [shared] })
  const { container } = renderApp('/workspace/org-a/courses/s')
  expect(await screen.findByTestId('course-shared-by')).toHaveTextContent('Leïla Bennani')
  expect(screen.getByTestId('course-shared-by')).toHaveTextContent('Lecture')
  fireEvent.click(screen.getByTestId('course-info-open'))
  expect(await screen.findByTestId('course-title')).toHaveAttribute('readonly')
  expect(screen.getByTestId('course-description')).toHaveAttribute('readonly')
  expect(screen.getByTestId('course-language')).toBeDisabled()
  expect(screen.getByTestId('course-owner-only')).toBeInTheDocument()
  expect(screen.queryByTestId('course-save')).not.toBeInTheDocument()
  expect(screen.queryByTestId('course-share')).not.toBeInTheDocument()
  // The syllabus card leads to its page, which shows it rendered, without an editor.
  expect(screen.getByTestId('syllabus-open')).toHaveAttribute('href', '/workspace/org-a/courses/s/syllabus')
  expect(screen.queryByTestId('syllabus')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a read collaborator reads the syllabus page rendered, without an editor', async () => {
  const shared = course({ id: 's', title: 'Réseaux', access: 'read', owner: { id: 'p-leila', display_name: 'Leïla Bennani' }, syllabus_md: '# Programme' })
  backend({ shared: [shared] })
  const { container } = renderApp('/workspace/org-a/courses/s/syllabus')
  expect(await screen.findByTestId('syllabus-rendered')).toHaveTextContent('Programme')
  expect(screen.queryByTestId('syllabus')).not.toBeInTheDocument()
  expect(screen.queryByTestId('syllabus-save')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('an edit collaborator edits the syllabus, with no image upload', async () => {
  const shared = course({ id: 's', title: 'Réseaux', access: 'edit', owner: { id: 'p-leila', display_name: 'Leïla Bennani' }, syllabus_md: '' })
  backend({ shared: [shared] })
  renderApp('/workspace/org-a/courses/s/syllabus')
  expect(await screen.findByTestId('syllabus')).toBeInTheDocument()
  expect(screen.queryByTestId('syllabus-image')).not.toBeInTheDocument()
})

test('the owner shares: a look-up that finds nobody, then a colleague at a role', async () => {
  const { state, calls } = backend({ own: [course({ id: 'a', title: 'Algo' })] })
  const { container } = renderApp('/workspace/org-a/courses/a')
  fireEvent.click(await screen.findByTestId('course-share'))
  expect(await screen.findByTestId('share-empty')).toHaveTextContent("n'est partagé avec personne")

  fireEvent.change(screen.getByTestId('share-email'), { target: { value: 'nobody@elsewhere.example' } })
  fireEvent.click(screen.getByTestId('share-find'))
  expect(await screen.findByTestId('share-not-found')).toHaveTextContent('Aucun professeur trouvé')
  expect(screen.queryByTestId('share-found')).not.toBeInTheDocument()

  fireEvent.change(screen.getByTestId('share-email'), { target: { value: ' Leila@UH2.example ' } })
  // Editing the address clears the previous answer.
  expect(screen.queryByTestId('share-not-found')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('share-find'))
  expect(await screen.findByTestId('share-found')).toHaveTextContent('Leïla Bennani')
  expect(screen.getByTestId('share-role')).toHaveValue('read')
  fireEvent.change(screen.getByTestId('share-role'), { target: { value: 'copy' } })
  expect(screen.getByTestId('share-role-field')).toHaveTextContent('copie des sections')
  fireEvent.click(screen.getByTestId('share-add'))
  expect(await screen.findByText('Cours partagé avec Leïla Bennani.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('PUT /app/courses/a/collaborators/p-leila')[0]![1]!.body))).toEqual({ role: 'copy' })
  expect(state.shares).toHaveLength(1)

  // The form is ready for the next colleague; the list shows the share.
  expect(screen.queryByTestId('share-found')).not.toBeInTheDocument()
  expect(await screen.findByTestId('share-row-p-leila-name')).toHaveTextContent('Leïla Bennani')
  expect(screen.getByTestId('share-row-p-leila-role')).toHaveValue('copy')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the owner changes a role and removes a share; a suspended share is marked', async () => {
  const { state, calls } = backend({
    own: [course({ id: 'a', title: 'Algo' })],
    shares: [share(LEILA, 'read'), share(YASSINE, 'edit', false)],
  })
  renderApp('/workspace/org-a/courses/a')
  fireEvent.click(await screen.findByTestId('course-share'))
  const row = await screen.findByTestId('share-row-p-yassine')
  expect(within(row).getByTestId('share-row-p-yassine-inactive-badge')).toHaveTextContent('Accès suspendu')
  expect(screen.queryByTestId('share-row-p-leila-inactive')).not.toBeInTheDocument()

  fireEvent.change(screen.getByTestId('share-row-p-leila-role'), { target: { value: 'edit' } })
  expect(await screen.findByText('Accès de Leïla Bennani modifié.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('PUT /app/courses/a/collaborators/p-leila')[0]![1]!.body))).toEqual({ role: 'edit' })
  await waitFor(() => expect(screen.getByTestId('share-row-p-leila-role')).toHaveValue('edit'))

  fireEvent.click(screen.getByTestId('share-row-p-yassine-remove'))
  expect(await screen.findByText('Accès de Yassine Alaoui retiré.')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('share-row-p-yassine')).not.toBeInTheDocument())
  expect(calls('DELETE /app/courses/a/collaborators/p-yassine')).toHaveLength(1)
  expect(state.shares.map((s) => s.professor.id)).toEqual(['p-leila'])
})

test('sharing a colleague already shared with edits that role', async () => {
  const { calls } = backend({ own: [course({ id: 'a', title: 'Algo' })], shares: [share(LEILA, 'copy')] })
  renderApp('/workspace/org-a/courses/a')
  fireEvent.click(await screen.findByTestId('course-share'))
  await screen.findByTestId('share-row-p-leila')
  fireEvent.change(screen.getByTestId('share-email'), { target: { value: 'leila@uh2.example' } })
  fireEvent.click(screen.getByTestId('share-find'))
  await screen.findByTestId('share-found')
  // The form starts at the role they already have.
  expect(screen.getByTestId('share-role')).toHaveValue('copy')
  fireEvent.change(screen.getByTestId('share-role'), { target: { value: 'edit' } })
  fireEvent.click(screen.getByTestId('share-add'))
  expect(await screen.findByText('Accès de Leïla Bennani modifié.')).toBeInTheDocument()
  expect(calls('PUT /app/courses/a/collaborators/p-leila')).toHaveLength(1)
})

test('a refused share says why, and the dialog stays open', async () => {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/courses/*': () => json(200, { course: course({ id: 'a', title: 'Algo' }) }),
      'GET /app/courses/*/collaborators': () => json(200, { collaborators: [] }),
      'POST /app/courses/*/collaborators/lookup': () => json(200, { professor: LEILA }),
      'PUT /app/courses/*/collaborators/*': () => apiError(409, 'too_many'),
    },
  })
  renderApp('/workspace/org-a/courses/a')
  fireEvent.click(await screen.findByTestId('course-share'))
  fireEvent.change(await screen.findByTestId('share-email'), { target: { value: 'leila@uh2.example' } })
  fireEvent.click(screen.getByTestId('share-find'))
  fireEvent.click(await screen.findByTestId('share-add'))
  expect(await screen.findByTestId('share-add-error')).toHaveTextContent('plus de 50 collègues')
  expect(screen.getByTestId('share-found')).toBeInTheDocument()
})
