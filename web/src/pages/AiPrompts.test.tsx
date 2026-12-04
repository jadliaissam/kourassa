import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

// The three prompt layers and the section generation (M9-T09).

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }

// A prompt route pair backed by one string; `tooLong` answers every save with prompt_too_long.
function promptRoutes(path: string, state: { text: string }, tooLong = false) {
  return {
    [`GET ${path}`]: () => json(200, { prompt: state.text }),
    [`PUT ${path}`]: (init: RequestInit | undefined) => {
      if (tooLong) return apiError(400, 'prompt_too_long')
      state.text = (JSON.parse(String(init!.body)) as { prompt: string }).prompt
      return json(200, { prompt: state.text })
    },
  }
}

function accountRoutes(extra: Record<string, (init?: RequestInit) => Response>) {
  return {
    'GET /app/auth/devices': () => json(200, { devices: [] }),
    'GET /app/me/calendar/feed': () => json(200, { feed: null }),
    ...extra,
  }
}

test('professor prompt on Mon compte: counter, save, privacy line; hidden when AI is off', async () => {
  const state = { text: 'Soyez bref.' }
  const api = fakeApi({
    account: PROF,
    routes: accountRoutes({ 'GET /app/ai/keys': () => json(200, { keys: [] }), ...promptRoutes('/app/ai/prompt', state) }),
  })
  const { container, unmount } = renderApp('/account')
  const field = await screen.findByTestId('account-ai-prompt-prompt', {}, { timeout: 15000 })
  expect(field).toHaveValue('Soyez bref.')
  expect(screen.getByTestId('account-ai-prompt-prompt-hint')).toHaveTextContent('envoyé avec chacune de vos demandes')
  expect(screen.getByTestId('account-ai-prompt-prompt-privacy')).toHaveTextContent('N’y mettez pas de données d’étudiants')
  expect(screen.getByTestId('account-ai-prompt-prompt-counter')).toHaveTextContent('11')
  expect(field).toHaveAttribute('maxlength', '4000')
  expect(screen.getByTestId('account-ai-prompt-prompt-save')).toBeDisabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(field, { target: { value: 'Soyez très bref.' } })
  fireEvent.click(screen.getByTestId('account-ai-prompt-prompt-save'))
  await waitFor(() => expect(api.calls('PUT /app/ai/prompt')).toHaveLength(1))
  expect(JSON.parse(String(api.calls('PUT /app/ai/prompt')[0]![1]!.body))).toEqual({ prompt: 'Soyez très bref.' })
  expect(await screen.findByTestId('account-ai-prompt-prompt-saved')).toBeInTheDocument()
  unmount()

  fakeApi({
    account: PROF,
    routes: accountRoutes({ 'GET /app/ai/keys': () => apiError(503, 'ai_unavailable'), 'GET /app/ai/prompt': () => apiError(503, 'ai_unavailable') }),
  })
  renderApp('/account')
  expect(await screen.findByTestId('account-devices')).toBeInTheDocument()
  expect(screen.queryByTestId('account-ai-prompt')).toBeNull()
})

test('a too-long prompt is refused with its message and keeps the text', async () => {
  const state = { text: '' }
  fakeApi({
    account: PROF,
    routes: accountRoutes({ 'GET /app/ai/keys': () => json(200, { keys: [] }), ...promptRoutes('/app/ai/prompt', state, true) }),
  })
  renderApp('/account')
  const field = await screen.findByTestId('account-ai-prompt-prompt', {}, { timeout: 15000 })
  fireEvent.change(field, { target: { value: 'abc' } })
  fireEvent.click(screen.getByTestId('account-ai-prompt-prompt-save'))
  expect(await screen.findByTestId('account-ai-prompt-prompt-error')).toHaveTextContent('dépassent 4 000 caractères')
  expect(field).toHaveValue('abc')
})

test('class prompt next to the class AI language: own text saved', async () => {
  const state = { text: '' }
  const cls = {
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
    created_at: '',
    updated_at: '',
    email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
    absence_limit: null,
    ai_language: 'fr',
  }
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/classes/k': () => json(200, { class: cls }),
      'GET /app/ai/keys': () => json(200, { keys: [] }),
      ...promptRoutes('/app/classes/k/ai/prompt', state),
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k?tab=settings')
  const field = await screen.findByTestId('class-ai-prompt', {}, { timeout: 15000 })
  expect(screen.getByTestId('class-ai-prompt-hint')).toHaveTextContent('les autres professeurs de la classe ne les voient pas')
  expect(screen.getByTestId('class-ai-prompt-privacy')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  fireEvent.change(field, { target: { value: 'Tutoyez.' } })
  fireEvent.click(screen.getByTestId('class-ai-prompt-save'))
  await waitFor(() => expect(api.calls('PUT /app/classes/k/ai/prompt')).toHaveLength(1))
  expect(state.text).toBe('Tutoyez.')
})
