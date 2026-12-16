import { vi } from 'vitest'
import type { Account } from '../auth/session'
import { zonedDayStart } from '../i18n/format'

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

// Whether a route pattern (a `*` segment matches any one segment) matches a
// concrete "METHOD /path" key, segment by segment.
function matches(pattern: string, key: string): boolean {
  const p = pattern.split('/')
  const k = key.split('/')
  return p.length === k.length && p.every((seg, i) => seg === '*' || seg === k[i])
}

type Handler = (init: RequestInit | undefined, url: URL) => Response | Promise<Response>

/**
 * Stubs fetch with a tiny in-memory API: `account` is the signed-in account
 * (null = anonymous); login, logout and /me act on it. `routes` override or
 * add `"METHOD /path"` handlers. A path segment that is just an asterisk
 * matches any one segment (orgs, then the asterisk, then years); an exact key
 * wins over a pattern.
 */
export function fakeApi({ account = null, routes = {} }: { account?: Account | null; routes?: Record<string, Handler> } = {}) {
  const state = { account }
  const defaults: Record<string, Handler> = {
    'GET /revision.txt': () => new Response('abc123\n', { status: 200 }),
    'GET /app/me': () => (state.account ? json(200, { account: state.account }) : apiError(401, 'unauthenticated')),
    'GET /app/me/orgs': () => json(200, { orgs: [] }),
    'GET /app/me/invites': () => json(200, { invites: [] }),
    // A student's profile: its org's zone (M7-T09) for the student's own dates.
    'GET /app/me/profile': () =>
      json(200, {
        profile: {
          display_name: state.account?.display_name ?? '',
          email: state.account?.email ?? '',
          phone: null,
          photo_file_id: null,
          institutional_id: null,
          institutional_id_confirmed: false,
          institutional_email: null,
          pending_email: null,
          review: null,
          timezone: 'Africa/Casablanca',
        },
      }),
    // The professor workspace's lists, empty unless a test overrides them.
    'GET /app/classes': () => json(200, { classes: [], next: '' }),
    'GET /app/courses': () => json(200, { courses: [], next: '' }),
    'GET /app/years': () => json(200, { years: [] }),
    // The bell (M7-T01b), in every signed-in header but the admin's: nothing unread.
    'GET /app/notifications/unread-count': () => json(200, { unread: 0 }),
    // The chat's navigation totals (M8-T05b): nothing unread.
    'GET /app/chat/unread': () => json(200, { classes: [], total: 0 }),
    'GET /app/notifications': () => json(200, { notifications: [], next: '' }),
    // The email preferences on /account (M7-T01d2): none unless a test says so.
    'GET /app/notifications/prefs': () => json(200, { prefs: [] }),
    // The AI connector (MCP-T04): no connected assistant, no unread admin alert.
    'GET /app/mcp/grants': () => json(200, { grants: [] }),
    'GET /app/admin/mcp/alerts/count': () => json(200, { unread: 0 }),
    'POST /app/auth/logout': () => {
      state.account = null
      return new Response(null, { status: 204 })
    },
  }
  const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
    const url = new URL(String(input), 'http://localhost')
    const key = `${init?.method ?? 'GET'} ${url.pathname}`
    const handler = routes[key] ?? defaults[key] ?? routes[Object.keys(routes).find((k) => matches(k, key)) ?? '']
    if (!handler) return apiError(404, 'not_found')
    return handler(init, url)
  })
  vi.stubGlobal('fetch', fetchMock)
  return { state, fetchMock, calls: (key: string) => fetchMock.mock.calls.filter(([i, init]) => `${init?.method ?? 'GET'} ${new URL(String(i), 'http://localhost').pathname}` === key) }
}

/**
 * Puts the faked API's orgs in `zone` (M7-T09): the professor's orgs
 * (`/app/me/orgs`, every org listed, else org-a) and a student's profile
 * carry it. `orgs` lists the professor's orgs with their own zones instead.
 */
export function inZone<T extends Pick<ReturnType<typeof fakeApi>, 'fetchMock'>>(api: T, zone: string, orgs?: { id: string; name: string; timezone: string }[]): T {
  const before = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation(async (input, init) => {
    const url = new URL(String(input), 'http://localhost')
    const key = `${init?.method ?? 'GET'} ${url.pathname}`
    if (key === 'GET /app/me/orgs') {
      return json(200, { orgs: (orgs ?? [{ id: 'org-a', name: 'UH2', timezone: zone }]).map((o) => ({ slug: o.name.toLowerCase(), ...o })) })
    }
    if (key === 'GET /app/me/profile') {
      const res = await before(input, init)
      const b = (await res.json()) as { profile: Record<string, unknown> }
      return json(res.status, { profile: { ...b.profile, timezone: zone } })
    }
    return before(input, init)
  })
  return api
}

/** The instant a `YYYY-MM-DDTHH:MM` wall clock is in zone, as the server reads it (no DST change that day). */
export function wallToInstant(wall: string, zone: string): string {
  const [day, hm] = wall.split('T') as [string, string]
  const [h, m] = hm.split(':').map(Number) as [number, number]
  const start = zonedDayStart(day, zone)!
  return new Date(start.getTime() + (h * 60 + m) * 60_000).toISOString().replace('.000Z', 'Z')
}
