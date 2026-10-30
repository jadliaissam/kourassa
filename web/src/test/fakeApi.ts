import { vi } from 'vitest'
import type { Account } from '../auth/session'

export const ADMIN: Account = {
  id: '00000000-0000-0000-0000-000000000001',
  kind: 'platform_admin',
  email: 'admin@example.com',
  display_name: 'Admin',
  locale: 'fr',
  theme: 'system',
  active_org_id: null,
}

export const PROFESSOR: Account = { ...ADMIN, id: '00000000-0000-0000-0000-000000000002', kind: 'professor', email: 'prof@example.com' }

export const json = (status: number, body: unknown, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json', ...headers } })

export const apiError = (status: number, code: string, headers?: Record<string, string>) =>
  json(status, { error: { code, message: code } }, headers)

type Handler = (init: RequestInit | undefined, url: URL) => Response | Promise<Response>

/**
 * Stubs fetch with a tiny in-memory API: `account` is the signed-in account
 * (null = anonymous); login, logout and /me act on it. `routes` override or
 * add `"METHOD /path"` handlers; a key may end in `/*` to match any last
 * segment (`"GET /app/admin/orgs/*"`).
 */
export function fakeApi({ account = null, routes = {} }: { account?: Account | null; routes?: Record<string, Handler> } = {}) {
  const state = { account }
  const defaults: Record<string, Handler> = {
    'GET /revision.txt': () => new Response('abc123\n', { status: 200 }),
    'GET /app/me': () => (state.account ? json(200, { account: state.account }) : apiError(401, 'unauthenticated')),
    'POST /app/auth/logout': () => {
      state.account = null
      return new Response(null, { status: 204 })
    },
  }
  const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
    const url = new URL(String(input), 'http://localhost')
    const key = `${init?.method ?? 'GET'} ${url.pathname}`
    const wildcard = key.replace(/\/[^/]+$/, '/*')
    const wildcardParent = key.replace(/\/[^/]+\/[^/]+$/, '/*/') + key.split('/').pop()
    const handler = routes[key] ?? defaults[key] ?? routes[wildcard] ?? routes[wildcardParent]
    if (!handler) return apiError(404, 'not_found')
    return handler(init, url)
  })
  vi.stubGlobal('fetch', fetchMock)
  return { state, fetchMock, calls: (key: string) => fetchMock.mock.calls.filter(([i, init]) => `${init?.method ?? 'GET'} ${new URL(String(i), 'http://localhost').pathname}` === key) }
}
