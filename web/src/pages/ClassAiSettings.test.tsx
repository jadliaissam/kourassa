import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { SchoolClass } from '../workspace/classes-api'

// The class's AI settings (M9-T07): the comment language on the class's
// Overview. The students' AI notice and its switch are gone (AI-T01s).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }

const cls = (over: Partial<SchoolClass> = {}): SchoolClass => ({
  id: 'k',
  title: 'L3 Info',
  course_id: 'algo',
  semester_id: 's1',
  course_title: 'Algorithmique',
  semester_label: 'S1',
  join_code: 'ABCD2345',
  join_enabled: true,
  join_auto_approve: false,
  projector_show_names: true,
  default_session_minutes: 120,
  default_late_after_minutes: 10,
  qr_step_seconds: 20,
  grade_release: 'manual',
  archived_at: null,
  purge_at: null,
  created_at: '2026-10-30T10:00:00Z',
  updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
  ai_language: 'fr',
  ...over,
})

function backend(c: SchoolClass, { account = PROF, aiOff = false, fail = false } = {}) {
  const state = structuredClone(c)
  return fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: state }),
      'GET /app/ai/keys': () => (aiOff ? apiError(503, 'ai_unavailable') : json(200, { keys: [] })),
      'PUT /app/classes/k/ai-settings': (init) => {
        if (state.archived_at) return apiError(409, 'class_read_only')
        if (fail) return apiError(500, 'internal')
        Object.assign(state, JSON.parse(String(init!.body)))
        return json(200, { class: state })
      },
    },
  })
}

const bodies = (api: ReturnType<typeof fakeApi>) => api.calls('PUT /app/classes/k/ai-settings').map(([, i]) => JSON.parse(String(i?.body)))

test('the class AI card: French by default; a change saved on its own; no notice switch', async () => {
  const api = backend(cls())
  const { container } = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-ai-title')).toHaveTextContent('Assistant IA')
  expect(screen.getByTestId('class-ai-hint')).toHaveTextContent('La langue des commentaires que l’assistant IA propose pour cette classe.')
  expect(screen.getByTestId('class-ai-language')).toHaveValue('fr')
  expect(screen.getByTestId('class-ai-language-option-ar')).toHaveTextContent('العربية')
  expect(screen.queryByTestId('class-ai-notice')).toBeNull()
  expect(screen.queryByRole('switch', { name: /Informer les étudiants/ })).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('class-ai-language'), { target: { value: 'ar' } })
  await waitFor(() => expect(bodies(api)).toEqual([{ ai_language: 'ar' }]))
  await waitFor(() => expect(screen.getByTestId('class-ai-language')).toHaveValue('ar'))
  // The settings form never sends it.
  expect(api.calls('PUT /app/classes/k')).toHaveLength(0)
})

test('read-only on an archived class and under impersonation; hidden when AI is off; a refused change goes back', async () => {
  const archived = backend(cls({ archived_at: '2026-10-30T12:00:00Z' }))
  const first = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-ai-hint')).toHaveTextContent('lecture seule')
  expect(screen.getByTestId('class-ai-language')).toBeDisabled()
  expect(archived.calls('PUT /app/classes/k/ai-settings')).toHaveLength(0)
  first.unmount()

  const imp = backend(cls(), { account: { ...PROF, impersonator_id: 'admin-1' } })
  const second = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-ai-language')).toBeDisabled()
  expect(imp.calls('GET /app/ai/keys')).toHaveLength(0)
  second.unmount()

  backend(cls(), { aiOff: true })
  const third = renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-email')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('class-ai')).toBeNull())
  third.unmount()

  backend(cls(), { fail: true })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  fireEvent.change(await screen.findByTestId('class-ai-language'), { target: { value: 'ar' } })
  await waitFor(() => expect(screen.getByTestId('class-ai-language')).toHaveValue('fr'))
  expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0)
})

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const MINE = {
  member_id: 'm1',
  class_id: 'k1',
  title: 'L3 Info',
  professor_name: 'Nadia Prof',
  status: 'active',
  joined_at: '2026-10-31T10:00:00Z',
  groups: [],
  read_only: false,
  timezone: 'Africa/Casablanca',
}


test("the student's class page shows no AI notice, even from a server that still sends one", async () => {
  fakeApi({ account: STUDENT, routes: { 'GET /app/me/classes/k1': () => json(200, { class: { ...MINE, ai_notice: true } }) } })
  const { container } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-class-header-title')).toHaveTextContent('L3 Info')
  expect(screen.queryByTestId('student-class-ai-notice')).toBeNull()
  expect(container).not.toHaveTextContent('assistant IA')
})
