import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { events } from '../realtime/registry'
import { monthsUpTo, parsePrice, type AiUsage, type OrgAiUsage } from './ai-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// AI usage (M9-T06b): the professor's card on /account (the month's requests
// against the limit, tokens, a row per provider and key, the estimate), and
// the admin's budget and org-key usage on the org's page.

const USAGE: AiUsage = {
  month: '2026-11',
  rows: [
    { provider: 'openai', key_source: 'professor', requests: 2, tokens_in: 2_000_000, tokens_out: 200_000, estimate_usd: 7 },
    { provider: 'openai', key_source: 'org', requests: 1, tokens_in: 70, tokens_out: 30, estimate_usd: null },
  ],
  requests: 3,
  tokens_in: 2_000_070,
  tokens_out: 200_030,
  monthly_requests_limit: 300,
  per_minute_limit: 10,
}

function ownBackend(byMonth: Record<string, AiUsage | (() => Response)>, account: Account = PROFESSOR) {
  return fakeApi({
    account,
    routes: {
      'GET /app/auth/devices': () => json(200, { devices: [] }),
      'GET /app/me/calendar/feed': () => json(200, { feed: null }),
      'GET /app/ai/keys': () => json(200, { keys: [] }),
      'GET /app/ai/usage': (_init, url) => {
        const v = byMonth[url.searchParams.get('month') ?? 'current']
        if (!v) return apiError(400, 'invalid_month')
        return typeof v === 'function' ? v() : json(200, v)
      },
    },
  })
}

test('the month helpers: months back to 2026-01, newest first; prices with a dot or a comma', () => {
  expect(monthsUpTo('2026-03')).toEqual(['2026-03', '2026-02', '2026-01'])
  expect(monthsUpTo('2027-01').slice(0, 2)).toEqual(['2027-01', '2026-12'])
  expect(monthsUpTo('bad')).toEqual([])
  expect(parsePrice('')).toBeNull()
  expect(parsePrice(' 0,075 ')).toBe(0.075)
  expect(parsePrice('100000')).toBe(100000)
  expect(parsePrice('100001')).toBeUndefined()
  expect(parsePrice('1.23456')).toBeUndefined()
  expect(parsePrice('-1')).toBeUndefined()
  expect(parsePrice('٢٫٥')).toBe(2.5) // Arabic-Indic digits and decimal sign
})

test("the professor's card: requests of the limit, tokens, rows with the estimate; another month on demand", async () => {
  const api = ownBackend({ current: USAGE, '2026-10': { ...USAGE, month: '2026-10', rows: [], requests: 0, tokens_in: 0, tokens_out: 0 } })
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('account-ai-usage-requests-value')).toHaveTextContent('3 / 300')
  expect(screen.getByTestId('account-ai-usage-tokens-in-value')).toHaveTextContent(/2\s000\s070/)
  expect(screen.getByTestId('account-ai-usage-estimate-openai-professor')).toHaveTextContent(/7,00\s\$US/)
  expect(screen.getByTestId('account-ai-usage-estimate-openai-org-none')).toHaveTextContent('—')
  expect(screen.getByTestId('account-ai-usage-source-openai-org')).toHaveTextContent('Établissement')
  expect(screen.getByTestId('account-ai-usage-limits')).toHaveTextContent('300 demandes par mois, 10 par minute')
  expect(screen.queryByTestId('account-ai-usage-cap')).toBeNull()
  expect(screen.getByTestId('account-ai-usage-month')).toHaveValue('2026-11')
  expect(screen.getByTestId('account-ai-usage-month-option-2026-01')).toHaveTextContent('janvier 2026')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('account-ai-usage-month'), { target: { value: '2026-10' } })
  expect(await screen.findByTestId('account-ai-usage-empty-text')).toHaveTextContent('Aucune demande')
  // A past month is not measured against this month's limit.
  expect(screen.getByTestId('account-ai-usage-requests-value')).toHaveTextContent(/^0$/)
  expect(api.calls('GET /app/ai/usage').map(([u]) => new URL(String(u), 'http://localhost').search)).toContain('?month=2026-10')
})

test('the cap reached shows a note; a settled request refreshes the card', async () => {
  let current: AiUsage = { ...USAGE, requests: 300 }
  const api = ownBackend({ current: () => json(200, current) })
  const { app } = renderApp('/account')
  expect(await screen.findByTestId('account-ai-usage-cap')).toHaveTextContent('La limite mensuelle')
  expect(screen.getByTestId('account-ai-usage-requests')).toHaveAttribute('data-state', 'warn')

  current = { ...USAGE, requests: 4 }
  const before = api.calls('GET /app/ai/usage').length
  act(() => events.apply({ type: 'ai.request_done', topic: 'user:p1', seq: 1, ts: '', data: { id: 'r9' } }, app.queryClient))
  await waitFor(() => expect(api.calls('GET /app/ai/usage').length).toBeGreaterThan(before))
  await waitFor(() => expect(screen.getByTestId('account-ai-usage-requests-value')).toHaveTextContent('4 / 300'))
  expect(screen.queryByTestId('account-ai-usage-cap')).toBeNull()
})

test('AI off, or an impersonating admin: no usage card', async () => {
  ownBackend({ current: () => apiError(503, 'ai_unavailable') })
  const { unmount } = renderApp('/account')
  expect(await screen.findByTestId('account-devices')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('account-ai-usage')).toBeNull())
  unmount()

  const api = ownBackend({ current: USAGE }, { ...PROFESSOR, impersonator_id: ADMIN.id })
  renderApp('/account')
  expect(await screen.findByTestId('account-devices')).toBeInTheDocument()
  expect(screen.queryByTestId('account-ai-usage')).toBeNull()
  expect(api.calls('GET /app/ai/usage')).toHaveLength(0)
})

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

const ORG_USAGE: OrgAiUsage = {
  month: '2026-11',
  rows: [
    { professor_id: 'p1', professor_name: 'Amina Idrissi', provider: 'openai', requests: 3, tokens_in: 600, tokens_out: 400, estimate_usd: 0.001 },
    { professor_id: 'p2', professor_name: 'Youssef Alami', provider: 'gemini', requests: 1, tokens_in: 50, tokens_out: 50, estimate_usd: null },
  ],
  requests: 4,
  tokens_in: 650,
  tokens_out: 450,
  monthly_tokens: 0,
}

function orgBackend(start: OrgAiUsage, over: Record<string, (init: RequestInit | undefined, url: URL) => Response> = {}) {
  let usage = start
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/orgs/org-a': () => json(200, { org: ORG }),
      'GET /app/admin/files/usage': () => json(200, { orgs: [], professors: [] }),
      'GET /app/admin/orgs/org-a/ai/keys': () => json(200, { keys: [] }),
      'GET /app/admin/orgs/org-a/ai/classes': () => json(200, { classes: [], next: null }),
      'GET /app/admin/orgs/org-a/ai/usage': () => json(200, usage),
      'PUT /app/admin/orgs/org-a/ai/budget': (init) => {
        const n = JSON.parse(String(init?.body)).monthly_tokens as number
        usage = { ...usage, monthly_tokens: n }
        if (n === 999) return apiError(400, 'invalid_monthly_tokens')
        return json(200, { monthly_tokens: n })
      },
      ...over,
    },
  })
  return api
}

test('the admin sees the org key used by professor and sets the budget', async () => {
  const api = orgBackend(ORG_USAGE)
  const { container } = renderApp('/admin/orgs/org-a')
  expect(await screen.findByTestId('org-ai-usage-budget-reached')).toHaveTextContent('Aucun budget')
  expect(screen.getByTestId('org-ai-usage-tokens-value')).toHaveTextContent(/1\s100 \/ 0/)
  expect(screen.getByTestId('org-ai-usage-professors-value')).toHaveTextContent('2')
  expect(screen.getByTestId('org-ai-usage-name-p1-openai')).toHaveTextContent('Amina Idrissi')
  expect(screen.getByTestId('org-ai-usage-estimate-p1-openai')).toHaveTextContent(/0,001\s\$US/)
  expect(screen.getByTestId('org-ai-budget-input')).toHaveValue('0')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('org-ai-budget-input'), { target: { value: '1,5' } })
  fireEvent.click(screen.getByTestId('org-ai-budget-save'))
  expect(await screen.findByTestId('org-ai-budget-input-error')).toHaveTextContent('Un nombre entier')
  expect(api.calls('PUT /app/admin/orgs/org-a/ai/budget')).toHaveLength(0)

  fireEvent.change(screen.getByTestId('org-ai-budget-input'), { target: { value: '2 000 000' } })
  fireEvent.click(screen.getByTestId('org-ai-budget-save'))
  expect(await screen.findByText('Budget enregistré.')).toBeInTheDocument()
  expect(api.calls('PUT /app/admin/orgs/org-a/ai/budget').map(([, i]) => JSON.parse(String(i?.body)))).toEqual([{ monthly_tokens: 2_000_000 }])
  await waitFor(() => expect(screen.queryByTestId('org-ai-usage-budget-reached')).toBeNull())
  expect(screen.getByTestId('org-ai-usage-tokens-value')).toHaveTextContent(/1\s100 \/ 2\s000\s000/)
})

test("a server refusal of the budget shows on the field; a key's new prices refresh the estimates", async () => {
  let estimate: number | null = null
  const api = orgBackend(ORG_USAGE, {
    'GET /app/admin/orgs/org-a/ai/usage': () => json(200, { ...ORG_USAGE, rows: [{ ...ORG_USAGE.rows[0]!, estimate_usd: estimate }] }),
    'GET /app/admin/orgs/org-a/ai/keys': () =>
      json(200, { keys: [{ provider: 'openai', label: '', model: 'gpt-x', base_url: null, last4: 'abcd', updated_at: '2026-11-19T09:00:00Z', price_in_per_mtok: null, price_out_per_mtok: null }] }),
    'PUT /app/admin/orgs/org-a/ai/keys/openai': () => {
      estimate = 0.5
      return json(200, { provider: 'openai', label: '', model: 'gpt-x', base_url: null, last4: 'abcd', updated_at: '2026-11-19T10:00:00Z', price_in_per_mtok: 1, price_out_per_mtok: 1 })
    },
  })
  renderApp('/admin/orgs/org-a')
  fireEvent.change(await screen.findByTestId('org-ai-budget-input'), { target: { value: '999' } })
  fireEvent.click(screen.getByTestId('org-ai-budget-save'))
  expect(await screen.findByTestId('org-ai-budget-input-error')).toHaveTextContent('Un nombre entier')

  expect(screen.getByTestId('org-ai-usage-estimate-p1-openai-none')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('org-ai-keys-openai-edit'))
  fireEvent.change(await screen.findByTestId('org-ai-keys-dialog-price-in'), { target: { value: '1' } })
  fireEvent.change(screen.getByTestId('org-ai-keys-dialog-price-out'), { target: { value: '1' } })
  fireEvent.click(screen.getByTestId('org-ai-keys-dialog-submit'))
  expect(await screen.findByTestId('org-ai-usage-estimate-p1-openai')).toHaveTextContent(/0,50\s\$US/)
  expect(api.calls('PUT /app/admin/orgs/org-a/ai/keys/openai')).toHaveLength(1)
})

test('admin: AI off hides the usage section; a failing usage read says so and hides the budget', async () => {
  orgBackend(ORG_USAGE, { 'GET /app/admin/orgs/org-a/ai/keys': () => apiError(503, 'ai_unavailable') })
  const { unmount } = renderApp('/admin/orgs/org-a')
  expect(await screen.findByTestId('org-ai-keys-off')).toBeInTheDocument()
  expect(screen.queryByTestId('org-ai-usage')).toBeNull()
  unmount()

  orgBackend(ORG_USAGE, { 'GET /app/admin/orgs/org-a/ai/usage': () => apiError(500, 'internal') })
  renderApp('/admin/orgs/org-a')
  expect(await screen.findByTestId('org-ai-usage-error')).toBeInTheDocument()
  expect(screen.queryByTestId('org-ai-budget')).toBeNull()
})
