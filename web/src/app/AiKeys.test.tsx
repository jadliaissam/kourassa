import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { events } from '../realtime/registry'
import type { AiClass, AiKey, AiRequest } from './ai-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The AI keys (M9-T01b): a professor's own on /account, an org's and the
// per-class org-key switch on the admin's org page. The key is typed once and
// never shown again; editing without it keeps the stored one; AI off on the
// server hides the professor's card and leaves a note for the admin.

const SAVED = '2026-11-19T09:00:00Z'
const OPENAI: AiKey = { provider: 'openai', label: 'Perso', model: 'gpt-4.1-mini', base_url: null, last4: 'wxyz', updated_at: SAVED, price_in_per_mtok: null, price_out_per_mtok: null }

type AiKeyInputBody = { key?: string; label: string; model: string; base_url?: string | null; price_in_per_mtok?: number | null; price_out_per_mtok?: number | null }

function bodiesOf(api: ReturnType<typeof fakeApi>, key: string) {
  return api.calls(key).map(([, init]) => JSON.parse(String(init?.body)))
}

/** An in-memory key store under `base`; `off` answers 503 ai_unavailable. */
function keysBackend(base: string, initial: AiKey[], { account = PROFESSOR, off = false, extra = {} } = {}) {
  let keys = [...initial]
  const api = fakeApi({
    account,
    routes: {
      'GET /app/auth/devices': () => json(200, { devices: [] }),
      'GET /app/me/calendar/feed': () => json(200, { feed: null }),
      [`GET ${base}`]: () => (off ? apiError(503, 'ai_unavailable') : json(200, { keys })),
      [`PUT ${base}/*`]: (init, url) => {
        const provider = url.pathname.split('/').pop() as AiKey['provider']
        const body = JSON.parse(String(init?.body)) as AiKeyInputBody
        if (body.model === 'bad model') return apiError(400, 'invalid_model')
        if (body.model === 'needs-key') return apiError(400, 'key_required')
        if (body.price_out_per_mtok === 99999) return apiError(400, 'invalid_price_out_per_mtok')
        const old = keys.find((k) => k.provider === provider)
        const k: AiKey = { provider, label: body.label, model: body.model, base_url: body.base_url ?? null, last4: body.key ? body.key.slice(-4) : old!.last4, updated_at: SAVED, price_in_per_mtok: body.price_in_per_mtok ?? null, price_out_per_mtok: body.price_out_per_mtok ?? null }
        keys = [...keys.filter((x) => x.provider !== provider), k]
        return json(200, k)
      },
      [`DELETE ${base}/*`]: (_init, url) => {
        keys = keys.filter((k) => k.provider !== url.pathname.split('/').pop())
        return new Response(null, { status: 204 })
      },
      ...extra,
    },
  })
  return api
}

test('a professor adds a key: it is sent once, then only its last four characters show', async () => {
  const api = keysBackend('/app/ai/keys', [])
  const { container } = renderApp('/account')
  const row = await screen.findByTestId('account-ai-keys-anthropic')
  expect(within(row).getByTestId('account-ai-keys-anthropic-none')).toHaveTextContent('Aucune clé')
  expect(screen.getByTestId('account-ai-keys-openai-add')).toBeInTheDocument()
  expect(screen.getByTestId('account-ai-keys-gemini-add')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('account-ai-keys-anthropic-add'))
  const dialog = await screen.findByTestId('account-ai-keys-dialog')
  expect(screen.getByTestId('account-ai-keys-dialog-model')).toHaveValue('claude-sonnet-5-5')
  // Only the OpenAI-compatible key takes a base URL.
  expect(within(dialog).queryByTestId('account-ai-keys-dialog-base-url')).toBeNull()
  // Masked text, not a password field: no browser offers to save it as this site's password.
  expect(screen.getByTestId('account-ai-keys-dialog-key')).toHaveAttribute('type', 'text')
  expect(screen.getByTestId('account-ai-keys-dialog-key')).toHaveAttribute('autocomplete', 'off')
  expect(screen.getByTestId('account-ai-keys-dialog-key')).toHaveClass('[-webkit-text-security:disc]')
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-key-toggle'))
  expect(screen.getByTestId('account-ai-keys-dialog-key')).not.toHaveClass('[-webkit-text-security:disc]')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Without a key: said at once, nothing sent.
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByText('Collez la clé.')).toBeInTheDocument()
  expect(api.calls('PUT /app/ai/keys/anthropic')).toHaveLength(0)

  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-key'), { target: { value: '  sk-ant-secret-1234  ' } })
  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-label'), { target: { value: 'Cours ' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByText('Clé enregistrée.')).toBeInTheDocument()
  expect(bodiesOf(api, 'PUT /app/ai/keys/anthropic')).toEqual([{ key: 'sk-ant-secret-1234', label: 'Cours', model: 'claude-sonnet-5-5', price_in_per_mtok: null, price_out_per_mtok: null }])
  await waitFor(() => expect(screen.queryByTestId('account-ai-keys-dialog')).toBeNull())
  expect(screen.getByTestId('account-ai-keys-anthropic-last4')).toHaveTextContent('•••• 1234')
  expect(screen.getByTestId('account-ai-keys-anthropic-label')).toHaveTextContent('Cours')
  expect(container.textContent).not.toContain('sk-ant-secret')
})

test('editing without the key keeps it; a new base URL needs the key again', async () => {
  const api = keysBackend('/app/ai/keys', [OPENAI])
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-edit'))
  expect(screen.getByTestId('account-ai-keys-dialog-key')).toHaveValue('')
  expect(screen.getByTestId('account-ai-keys-dialog-key-hint')).toHaveTextContent('•••• wxyz')
  expect(screen.getByTestId('account-ai-keys-dialog-label')).toHaveValue('Perso')

  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-base-url'), { target: { value: 'https://llm.example.org/v1' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByText('Collez de nouveau la clé pour changer l’adresse de l’API.')).toBeInTheDocument()
  expect(api.calls('PUT /app/ai/keys/openai')).toHaveLength(0)

  // Back to the stored address: label and model only, no key in the body.
  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-base-url'), { target: { value: '' } })
  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-model'), { target: { value: 'gpt-4.1' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByText('Clé enregistrée.')).toBeInTheDocument()
  expect(bodiesOf(api, 'PUT /app/ai/keys/openai')).toEqual([{ label: 'Perso', model: 'gpt-4.1', base_url: null, price_in_per_mtok: null, price_out_per_mtok: null }])
  expect(await screen.findByTestId('account-ai-keys-openai-model')).toHaveTextContent('gpt-4.1')
  expect(screen.getByTestId('account-ai-keys-openai-last4')).toHaveTextContent('•••• wxyz')
})

test("the server's field error shows under the field, and the dialog stays open", async () => {
  keysBackend('/app/ai/keys', [OPENAI])
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-edit'))
  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-model'), { target: { value: 'bad model' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByTestId('account-ai-keys-dialog-model-error')).toHaveTextContent('Le modèle compte de 1 à 100')
  expect(screen.getByTestId('account-ai-keys-dialog')).toBeInTheDocument()
})

test('a saved base URL is sent back as is without the key; a server key_required shows on the key field', async () => {
  const api = keysBackend('/app/ai/keys', [{ ...OPENAI, base_url: 'https://llm.example.org/v1', price_in_per_mtok: null, price_out_per_mtok: null }])
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-edit'))
  expect(screen.getByTestId('account-ai-keys-dialog-base-url')).toHaveValue('https://llm.example.org/v1')
  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-label'), { target: { value: 'Labo' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByText('Clé enregistrée.')).toBeInTheDocument()
  expect(bodiesOf(api, 'PUT /app/ai/keys/openai')).toEqual([{ label: 'Labo', model: 'gpt-4.1-mini', base_url: 'https://llm.example.org/v1', price_in_per_mtok: null, price_out_per_mtok: null }])

  await waitFor(() => expect(screen.queryByTestId('account-ai-keys-dialog')).toBeNull())
  fireEvent.click(screen.getByTestId('account-ai-keys-openai-edit'))
  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-model'), { target: { value: 'needs-key' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByTestId('account-ai-keys-dialog-key-error')).toHaveTextContent('Collez de nouveau la clé')
})

test('prices are optional, take a comma, are always sent (empty clears), and are checked before sending', async () => {
  const api = keysBackend('/app/ai/keys', [{ ...OPENAI, price_in_per_mtok: 2.5, price_out_per_mtok: 10 }])
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-edit'))
  expect(screen.getByTestId('account-ai-keys-dialog-price-in')).toHaveValue('2.5')
  expect(screen.getByTestId('account-ai-keys-dialog-price-out')).toHaveValue('10')

  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-price-in'), { target: { value: '-1' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByTestId('account-ai-keys-dialog-price-in-error')).toHaveTextContent('Un nombre de 0 à 100 000')
  expect(api.calls('PUT /app/ai/keys/openai')).toHaveLength(0)

  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-price-in'), { target: { value: '0,075' } })
  fireEvent.change(screen.getByTestId('account-ai-keys-dialog-price-out'), { target: { value: '' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByText('Clé enregistrée.')).toBeInTheDocument()
  expect(bodiesOf(api, 'PUT /app/ai/keys/openai')).toEqual([{ label: 'Perso', model: 'gpt-4.1-mini', base_url: null, price_in_per_mtok: 0.075, price_out_per_mtok: null }])

  // The server's refusal of a price shows under that field.
  await waitFor(() => expect(screen.queryByTestId('account-ai-keys-dialog')).toBeNull())
  fireEvent.click(screen.getByTestId('account-ai-keys-openai-edit'))
  fireEvent.change(await screen.findByTestId('account-ai-keys-dialog-price-out'), { target: { value: '99999' } })
  fireEvent.click(screen.getByTestId('account-ai-keys-dialog-submit'))
  expect(await screen.findByTestId('account-ai-keys-dialog-price-out-error')).toHaveTextContent('Un nombre de 0 à 100 000')
})

test('deleting a key is confirmed', async () => {
  const api = keysBackend('/app/ai/keys', [OPENAI])
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-delete'))
  expect(screen.getByTestId('account-ai-keys-confirm')).toHaveTextContent('Supprimer la clé OpenAI (ChatGPT) ?')
  fireEvent.click(screen.getByTestId('account-ai-keys-confirm-submit'))
  expect(await screen.findByText('Clé supprimée.')).toBeInTheDocument()
  expect(api.calls('DELETE /app/ai/keys/openai')).toHaveLength(1)
  expect(await screen.findByTestId('account-ai-keys-openai-add')).toBeInTheDocument()
})

// The key test (M9-T02c): 202 with an id, the result read again when
// ai.request_done arrives. Nothing polls in between.
function request(over: Partial<AiRequest> = {}): AiRequest {
  return {
    id: 'r1',
    kind: 'key_test',
    provider: 'openai',
    model: 'gpt-4.1-mini',
    status: 'queued',
    error_code: null,
    provider_code: null,
    tokens_in: 0,
    tokens_out: 0,
    created_at: SAVED,
    finished_at: null,
    ...over,
  }
}

function testBackend(state: { req: AiRequest }, start: () => Response = () => json(202, { id: 'r1', status: 'queued' })) {
  return keysBackend('/app/ai/keys', [OPENAI], {
    extra: {
      'POST /app/ai/keys/*/test': () => start(),
      'GET /app/ai/requests/r1': () => json(200, state.req),
    },
  })
}

test('"Tester la clé" shows the test running, then the result when ai.request_done arrives', async () => {
  const state = { req: request() }
  const api = testBackend(state)
  const { app, container } = renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-test'))
  const result = await screen.findByTestId('account-ai-keys-openai-test-result')
  await waitFor(() => expect(api.calls('GET /app/ai/requests/r1')).toHaveLength(1))
  expect(result).toHaveAttribute('data-state', 'running')
  expect(result).toHaveTextContent('Test en cours…')
  expect(api.calls('POST /app/ai/keys/openai/test')).toHaveLength(1)
  // No test button on a provider without a key.
  expect(screen.queryByTestId('account-ai-keys-anthropic-test')).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  state.req = request({ status: 'done', tokens_in: 20, tokens_out: 5, finished_at: SAVED })
  // Another request's event changes nothing.
  act(() => events.apply({ type: 'ai.request_done', topic: 'user:p1', seq: 1, ts: '', data: { id: 'other' } }, app.queryClient))
  act(() => events.apply({ type: 'ai.request_done', topic: 'user:p1', seq: 2, ts: '', data: { id: 'r1' } }, app.queryClient))
  await waitFor(() => expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveAttribute('data-state', 'ok'))
  expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveTextContent('La clé fonctionne')
  expect(api.calls('GET /app/ai/requests/r1')).toHaveLength(2)
})

test("a failed test names the reason and the provider's code", async () => {
  const state = { req: request({ status: 'failed', error_code: 'ai_key_rejected', provider_code: 'invalid_api_key', finished_at: SAVED }) }
  testBackend(state)
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-test'))
  const result = await screen.findByTestId('account-ai-keys-openai-test-result')
  await waitFor(() => expect(result).toHaveAttribute('data-state', 'failed'))
  expect(result).toHaveTextContent('Échec du test : le fournisseur refuse la clé')
  expect(screen.getByTestId('account-ai-keys-openai-test-result-code-value')).toHaveTextContent('invalid_api_key')
  expect(screen.getByTestId('account-ai-keys-openai-test-result-code-value')).toHaveAttribute('dir', 'ltr')
})

test('the result stays through a change of language, and reads in the new one', async () => {
  const state = { req: request({ status: 'failed', error_code: 'ai_key_rejected', provider_code: 'invalid_api_key', finished_at: SAVED }) }
  testBackend(state)
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-test'))
  await waitFor(() => expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveAttribute('data-state', 'failed'))
  fireEvent.click(screen.getByTestId(/-shell-topbar-language$/))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  await waitFor(() => expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveTextContent('فشل الاختبار'))
  expect(screen.getByTestId('account-ai-keys-openai-test-result-code-value')).toHaveAttribute('dir', 'ltr')
})

test('a test refused at the start says why; a replaced key drops the old result', async () => {
  let answer = apiError(429, 'ai_busy')
  const state = { req: request({ status: 'done', finished_at: SAVED }) }
  testBackend(state, () => answer)
  const { app } = renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-ai-keys-openai-test'))
  expect(await screen.findByTestId('account-ai-keys-openai-test-result')).toHaveTextContent('Trois demandes à l’assistant IA sont déjà en cours')

  answer = apiError(409, 'ai_unsupported')
  fireEvent.click(screen.getByTestId('account-ai-keys-openai-test'))
  await waitFor(() => expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveTextContent('pas encore disponible'))

  // The caps (M9-T06a): the minute's limit and the month's.
  answer = apiError(429, 'ai_rate_limited')
  fireEvent.click(screen.getByTestId('account-ai-keys-openai-test'))
  await waitFor(() => expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveTextContent('Trop de demandes à l’assistant IA en une minute'))
  answer = apiError(429, 'ai_cap_reached')
  fireEvent.click(screen.getByTestId('account-ai-keys-openai-test'))
  await waitFor(() => expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveTextContent('La limite mensuelle de demandes'))

  answer = json(202, { id: 'r1', status: 'queued' })
  fireEvent.click(screen.getByTestId('account-ai-keys-openai-test'))
  await waitFor(() => expect(screen.getByTestId('account-ai-keys-openai-test-result')).toHaveAttribute('data-state', 'ok'))

  // The key replaced (another updated_at): the result belonged to the old one.
  act(() => app.queryClient.setQueryData<AiKey[]>(['ai', 'keys', 'own'], [{ ...OPENAI, last4: 'abcd', updated_at: '2026-11-19T10:00:00Z' }]))
  await waitFor(() => expect(screen.queryByTestId('account-ai-keys-openai-test-result')).toBeNull())
})

// The admin's org key test (AI-T01): the same row, the admin's own routes.
function orgTestBackend(state: { req: AiRequest }, start: () => Response = () => json(202, { id: 'r1', status: 'queued' })) {
  return keysBackend('/app/admin/orgs/org-a/ai/keys', [OPENAI], {
    account: ADMIN,
    extra: {
      'GET /app/admin/orgs/org-a': () => json(200, { org: ORG }),
      'GET /app/admin/files/usage': () => json(200, { orgs: [], professors: [] }),
      'GET /app/admin/orgs/org-a/ai/classes': () => json(200, { classes: [], next: null }),
      'POST /app/admin/orgs/org-a/ai/keys/*/test': () => start(),
      'GET /app/admin/ai/requests/r1': () => json(200, state.req),
    },
  })
}

test('the admin tests an org key: running, then ok when ai.request_done arrives on the admin topic', async () => {
  const state = { req: request() }
  const api = orgTestBackend(state)
  const { app, container } = renderApp('/admin/orgs/org-a')
  fireEvent.click(await screen.findByTestId('org-ai-keys-openai-test'))
  const result = await screen.findByTestId('org-ai-keys-openai-test-result')
  await waitFor(() => expect(api.calls('GET /app/admin/ai/requests/r1')).toHaveLength(1))
  expect(result).toHaveAttribute('data-state', 'running')
  expect(result).toHaveAttribute('role', 'status')
  expect(api.calls('POST /app/admin/orgs/org-a/ai/keys/openai/test')).toHaveLength(1)
  expect(api.calls('GET /app/ai/requests/r1')).toHaveLength(0)
  expect(screen.queryByTestId('org-ai-keys-anthropic-test')).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  state.req = request({ status: 'done', tokens_in: 20, tokens_out: 5, finished_at: SAVED })
  act(() => events.apply({ type: 'ai.request_done', topic: 'user:admin', seq: 1, ts: '', data: { id: 'other' } }, app.queryClient))
  act(() => events.apply({ type: 'ai.request_done', topic: 'user:admin', seq: 2, ts: '', data: { id: 'r1' } }, app.queryClient))
  await waitFor(() => expect(screen.getByTestId('org-ai-keys-openai-test-result')).toHaveAttribute('data-state', 'ok'))
  expect(screen.getByTestId('org-ai-keys-openai-test-result')).toHaveTextContent('La clé fonctionne')
  expect(api.calls('GET /app/admin/ai/requests/r1')).toHaveLength(2)
})

test("an org key test that failed names the reason and the provider's code", async () => {
  orgTestBackend({ req: request({ status: 'failed', error_code: 'ai_key_rejected', provider_code: 'invalid_api_key', finished_at: SAVED }) })
  renderApp('/admin/orgs/org-a')
  fireEvent.click(await screen.findByTestId('org-ai-keys-openai-test'))
  const result = await screen.findByTestId('org-ai-keys-openai-test-result')
  await waitFor(() => expect(result).toHaveAttribute('data-state', 'failed'))
  expect(result).toHaveTextContent('Échec du test : le fournisseur refuse la clé')
  expect(screen.getByTestId('org-ai-keys-openai-test-result-code-value')).toHaveTextContent('invalid_api_key')
})

test('an org key test refused at the start says why; a replaced org key drops the result', async () => {
  let answer = apiError(429, 'ai_rate_limited')
  const state = { req: request({ status: 'done', finished_at: SAVED }) }
  orgTestBackend(state, () => answer)
  const { app } = renderApp('/admin/orgs/org-a')
  fireEvent.click(await screen.findByTestId('org-ai-keys-openai-test'))
  expect(await screen.findByTestId('org-ai-keys-openai-test-result')).toHaveTextContent('Trop de demandes à l’assistant IA en une minute')
  answer = apiError(429, 'ai_cap_reached')
  fireEvent.click(screen.getByTestId('org-ai-keys-openai-test'))
  await waitFor(() => expect(screen.getByTestId('org-ai-keys-openai-test-result')).toHaveTextContent('La limite mensuelle de demandes'))

  answer = json(202, { id: 'r1', status: 'queued' })
  fireEvent.click(screen.getByTestId('org-ai-keys-openai-test'))
  await waitFor(() => expect(screen.getByTestId('org-ai-keys-openai-test-result')).toHaveAttribute('data-state', 'ok'))
  act(() => app.queryClient.setQueryData<AiKey[]>(['admin', 'ai', 'org-a', 'keys'], [{ ...OPENAI, last4: 'abcd', updated_at: '2026-11-19T10:00:00Z' }]))
  await waitFor(() => expect(screen.queryByTestId('org-ai-keys-openai-test-result')).toBeNull())
})

test('AI off on the server, or an impersonating admin, or a student: no card', async () => {
  const offApi = keysBackend('/app/ai/keys', [], { off: true })
  const { unmount } = renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-title')).toBeInTheDocument()
  await waitFor(() => expect(offApi.calls('GET /app/ai/keys')).toHaveLength(1))
  // The loading card goes away once the 503 is in.
  await waitFor(() => expect(screen.queryByTestId('account-ai-keys')).toBeNull())
  expect(offApi.calls('GET /app/ai/keys')).toHaveLength(1)
  unmount()

  const impersonated: Account = { ...PROFESSOR, impersonator_id: ADMIN.id }
  const api = keysBackend('/app/ai/keys', [OPENAI], { account: impersonated })
  const second = renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-title')).toBeInTheDocument()
  expect(screen.queryByTestId('account-ai-keys')).toBeNull()
  expect(api.calls('GET /app/ai/keys')).toHaveLength(0)
  second.unmount()

  const student: Account = { ...PROFESSOR, kind: 'student', active_org_id: 'org-a', email_verified: true }
  const st = keysBackend('/app/ai/keys', [], { account: student })
  renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-title')).toBeInTheDocument()
  expect(st.calls('GET /app/ai/keys')).toHaveLength(0)
})

// ---- The admin's org page ----

const ORG = {
  id: 'org-a',
  name: 'UH2',
  slug: 'uh2',
  timezone: 'Africa/Casablanca',
  locale_default: 'fr',
  upload_max_bytes: null,
  upload_types: null,
  grade_email_enabled: true,
  logo_file_id: null,
  archived_at: null,
  created_at: '2026-10-30T08:00:00Z',
}

function cls(n: number, over: Partial<AiClass> = {}): AiClass {
  return { id: `c${n}`, title: `Classe ${n}`, owner_name: `Prof ${n}`, archived: false, org_key_enabled: false, ...over }
}

function orgBackend({ off = false, pages = [[cls(1), cls(2, { archived: true, org_key_enabled: true })]] as AiClass[][] } = {}) {
  const base = '/app/admin/orgs/org-a/ai/keys'
  return keysBackend(base, [], {
    account: ADMIN,
    off,
    extra: {
      'GET /app/admin/orgs/org-a': () => json(200, { org: ORG }),
      'GET /app/admin/files/usage': () => json(200, { orgs: [], professors: [] }),
      'GET /app/admin/orgs/org-a/ai/classes': (_init: RequestInit | undefined, url: URL) => {
        const i = url.searchParams.get('after_id') ? 1 : 0
        const last = pages[i]![pages[i]!.length - 1]!
        return json(200, { classes: pages[i], next: i + 1 < pages.length ? { after_title: last.title, after_id: last.id } : null })
      },
      'PUT /app/admin/orgs/org-a/ai/classes/*': (init: RequestInit | undefined, url: URL) =>
        json(200, { id: url.pathname.split('/').pop(), org_key_enabled: JSON.parse(String(init?.body)).org_key_enabled }),
    },
  })
}

test("the admin sets an org key and turns it on for one class; more classes load on demand", async () => {
  const api = orgBackend({ pages: [[cls(1), cls(2, { archived: true, org_key_enabled: true })], [cls(3)]] })
  const { container } = renderApp('/admin/orgs/org-a')
  expect(await screen.findByTestId('org-ai-keys-title')).toHaveTextContent('clés de l’établissement')
  expect(await screen.findByTestId('org-ai-class-c1')).toBeInTheDocument()
  expect(screen.getByTestId('org-ai-class-c1-toggle')).not.toBeChecked()
  expect(screen.getByTestId('org-ai-class-c2-toggle')).toBeChecked()
  expect(screen.getByTestId('org-ai-class-c2-archived')).toHaveTextContent('Archivée')
  expect(screen.getByTestId('org-ai-class-c1-owner')).toHaveTextContent('Prof 1')
  expect(screen.getByRole('checkbox', { name: 'Clé de l’établissement pour « Classe 1 »' })).toBe(screen.getByTestId('org-ai-class-c1-toggle'))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('org-ai-keys-gemini-add'))
  fireEvent.change(await screen.findByTestId('org-ai-keys-dialog-key'), { target: { value: 'AIza-org-key-9876' } })
  fireEvent.click(screen.getByTestId('org-ai-keys-dialog-submit'))
  expect(await screen.findByTestId('org-ai-keys-gemini-last4')).toHaveTextContent('•••• 9876')
  expect(bodiesOf(api, 'PUT /app/admin/orgs/org-a/ai/keys/gemini')).toEqual([{ key: 'AIza-org-key-9876', label: '', model: 'gemini-2.5-flash', price_in_per_mtok: null, price_out_per_mtok: null }])

  fireEvent.click(screen.getByTestId('org-ai-class-c1-toggle'))
  expect(await screen.findByText('Clé de l’établissement activée pour « Classe 1 ».')).toBeInTheDocument()
  expect(bodiesOf(api, 'PUT /app/admin/orgs/org-a/ai/classes/c1')).toEqual([{ org_key_enabled: true }])
  await waitFor(() => expect(screen.getByTestId('org-ai-class-c1-toggle')).toBeChecked())

  expect(screen.queryByTestId('org-ai-class-c3')).toBeNull()
  fireEvent.click(screen.getByTestId('org-ai-classes-more'))
  expect(await screen.findByTestId('org-ai-class-c3')).toBeInTheDocument()
  const next = api.calls('GET /app/admin/orgs/org-a/ai/classes').map(([u]) => new URL(String(u), 'http://localhost').search)
  expect(next).toContain('?after_title=Classe%202&after_id=c2')
  await waitFor(() => expect(screen.queryByTestId('org-ai-classes-more')).toBeNull())
})

test('AI off on the server: the admin sees a note and no class list', async () => {
  const api = orgBackend({ off: true })
  renderApp('/admin/orgs/org-a')
  expect(await screen.findByTestId('org-ai-keys-off')).toHaveTextContent('AI_KEYRING')
  expect(screen.queryByTestId('org-ai-classes')).toBeNull()
  expect(api.calls('GET /app/admin/orgs/org-a/ai/classes')).toHaveLength(0)
})
