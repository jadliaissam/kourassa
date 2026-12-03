import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { SectionDraft } from '../workspace/ai-prompts-api'

// The three prompt layers and the section generation (M9-T09).

stubDesktopViewport()

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }
const KEY = { provider: 'anthropic', label: '', model: 'm', base_url: null, last4: 'abcd', updated_at: '', price_in_per_mtok: null, price_out_per_mtok: null }
const COURSE = { id: 'c1', title: 'Algo', description: '', language: 'fr', created_at: '', updated_at: '', syllabus_md: '' }
const SECTIONS = [{ id: 's1', parent_id: null, title: 'Tris', items: 1, position: 0, updated_at: '', chapters: [] }]
const CLASSES = [
  { id: 'k1', title: 'L3 Info', course_id: 'c1', archived_at: null },
  { id: 'k2', title: 'Ancienne', course_id: 'c1', archived_at: '2026-01-01T00:00:00Z' },
  { id: 'k3', title: 'Autre cours', course_id: 'c2', archived_at: null },
]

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

const draft = (over: Partial<SectionDraft> = {}): SectionDraft => ({
  id: 'd1',
  class_id: 'k1',
  language: 'fr',
  provider: 'anthropic',
  status: 'done',
  error_code: null,
  provider_code: null,
  tokens_in: 1200,
  tokens_out: 300,
  markdown: '# Tri rapide\n\nTexte du brouillon.',
  created_at: '2026-12-02T10:00:00Z',
  finished_at: '2026-12-02T10:00:05Z',
  expires_at: '2026-12-09T10:00:00Z',
  ...over,
})

function accountRoutes(extra: Record<string, (init?: RequestInit) => Response>) {
  return {
    'GET /app/auth/devices': () => json(200, { devices: [] }),
    'GET /app/me/calendar/feed': () => json(200, { feed: null }),
    ...extra,
  }
}

function sectionBackend({ access = 'owner', aiOff = false } = {}) {
  const state = { text: '' }
  const list: { drafts: SectionDraft[] } = { drafts: [] }
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, ORGS),
      'GET /app/courses/c1': () => json(200, { course: { ...COURSE, access } }),
      'GET /app/courses/c1/sections': () => json(200, { sections: SECTIONS }),
      'GET /app/courses/c1/sections/*/items': () => json(200, { items: [] }),
      'GET /app/ai/keys': () => (aiOff ? apiError(503, 'ai_unavailable') : json(200, { keys: [KEY] })),
      'GET /app/classes': () => json(200, { classes: CLASSES }),
      'GET /app/courses/c1/sections/s1/ai/drafts': () => json(200, { drafts: list.drafts }),
      'POST /app/courses/c1/sections/s1/ai/generate': () => {
        list.drafts = [draft({ status: 'queued', markdown: null, tokens_in: 0, tokens_out: 0 })]
        return json(202, { id: 'r1', status: 'queued' })
      },
      ...promptRoutes('/app/courses/c1/sections/s1/ai/prompt', state),
    },
  })
  return { api, list }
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

test('section: prompt saved by the owner; class required; draft shown and not saved; usage shown', async () => {
  const { api, list } = sectionBackend()
  const { container, app } = renderApp('/workspace/org-a/courses/c1/sections/s1')
  const prompt = await screen.findByTestId('section-ai-prompt', {}, { timeout: 15000 })
  fireEvent.change(prompt, { target: { value: 'Des exemples en Python.' } })
  fireEvent.click(screen.getByTestId('section-ai-prompt-save'))
  await waitFor(() => expect(api.calls('PUT /app/courses/c1/sections/s1/ai/prompt')).toHaveLength(1))

  // The course's active classes only, class required.
  await waitFor(() => expect(screen.getByTestId('section-ai-class-option-k1')).toBeInTheDocument())
  expect(screen.queryByTestId('section-ai-class-option-k2')).toBeNull()
  expect(screen.queryByTestId('section-ai-class-option-k3')).toBeNull()
  fireEvent.click(screen.getByTestId('section-ai-generate'))
  expect(await screen.findByTestId('section-ai-class-error')).toHaveTextContent('Choisissez une classe')
  expect(api.calls('POST /app/courses/c1/sections/s1/ai/generate')).toHaveLength(0)

  fireEvent.change(screen.getByTestId('section-ai-class'), { target: { value: 'k1' } })
  fireEvent.click(screen.getByTestId('section-ai-generate'))
  await waitFor(() => expect(api.calls('POST /app/courses/c1/sections/s1/ai/generate')).toHaveLength(1))
  expect(JSON.parse(String(api.calls('POST /app/courses/c1/sections/s1/ai/generate')[0]![1]!.body))).toEqual({ provider: 'anthropic', class_id: 'k1' })
  expect(await screen.findByTestId('section-ai-working')).toBeInTheDocument()

  // The request settles: the event refetches the drafts and the draft appears.
  list.drafts = [draft()]
  act(() => events.apply({ type: 'ai.request_done', topic: 'user:p1', seq: 1, ts: '', data: { id: 'r1' } }, app.queryClient))
  expect(await screen.findByTestId('section-ai-draft-text')).toHaveValue('# Tri rapide\n\nTexte du brouillon.')
  expect(screen.getByTestId('section-ai-draft-usage')).toHaveTextContent('1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Nothing is saved by the generation: no section or item write.
  expect(api.calls('PUT /app/courses/c1/sections/s1')).toHaveLength(0)
  expect(api.calls('POST /app/courses/c1/sections/s1/items')).toHaveLength(0)
}, 30000)

test('section prompt and generation are hidden for a collaborator and when AI is off', async () => {
  const collab = sectionBackend({ access: 'edit' })
  const first = renderApp('/workspace/org-a/courses/c1/sections/s1')
  expect(await screen.findByTestId('chapter')).toBeInTheDocument()
  expect(screen.queryByTestId('section-ai')).toBeNull()
  expect(collab.api.calls('GET /app/courses/c1/sections/s1/ai/prompt')).toHaveLength(0)
  expect(collab.api.calls('GET /app/ai/keys')).toHaveLength(0)
  first.unmount()

  sectionBackend({ aiOff: true })
  renderApp('/workspace/org-a/courses/c1/sections/s1')
  expect(await screen.findByTestId('chapter')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('section-ai')).toBeNull())
})
