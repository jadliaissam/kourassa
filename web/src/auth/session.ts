// The signed-in account: the `/app/me` query is the single source, read by the
// route guards (beforeLoad) and the screens. `null` means anonymous.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isApiError, isUnauthenticated } from '../api/client'
import { clearTyping } from '../app/chat-live'
import { keepingDeviceStorage } from '../device-storage'

export type AccountKind = 'platform_admin' | 'professor' | 'student'

export interface Account {
  id: string
  kind: AccountKind
  email: string
  display_name: string
  locale: 'fr' | 'ar'
  theme: 'system' | 'light' | 'dark'
  active_org_id: string | null
  /** Set during a read-only impersonation: the platform admin behind it (the banner shows). */
  impersonator_id?: string | null
  /** The address is confirmed (a student verifies it before joining a class). */
  email_verified?: boolean
  /** The account has saved its language and theme (M1-T07b); until then the device's choice wins at sign-in. */
  prefs_saved?: boolean
  /** The four class sections the professor pinned on the phone (UX2-T04); null until chosen. */
  pinned_sections?: string[] | null
  /** The active org's IANA zone (M7-T09), whatever the org's state; null without an active org. */
  active_org_timezone?: string | null
  /** The active org's logo and banner, presigned (MD-T01s); null: none. */
  active_org_logo_url?: string | null
  active_org_banner_url?: string | null
}

interface AccountResponse {
  account: Account
}

/** The current account, or null without a valid session (a 401 is an answer, not an error). */
export const meQuery = queryOptions({
  queryKey: ['me'],
  queryFn: async ({ signal }): Promise<Account | null> => {
    try {
      return (await api.get<AccountResponse>('/app/me', { signal })).account
    } catch (err) {
      if (isUnauthenticated(err)) return null
      throw err
    }
  },
  // Changed only by login, logout and a 401 elsewhere, which all update it.
  staleTime: Infinity,
})

/** One of a student's institutions, offered when a password matched accounts in several (`choose_org`). */
export interface OrgChoice {
  id: string
  name: string
}

/** The institutions of a `choose_org` answer, or null for any other error. */
export function orgChoices(err: unknown): OrgChoice[] | null {
  if (!isApiError(err) || err.code !== 'choose_org') return null
  const orgs = (err.body as { orgs?: unknown } | undefined)?.orgs
  return Array.isArray(orgs) ? (orgs as OrgChoice[]) : null
}

export async function login(queryClient: QueryClient, email: string, password: string, orgId?: string): Promise<Account> {
  const { account } = await api.post<AccountResponse>('/app/auth/login', { email, password, org_id: orgId })
  switchIdentity(queryClient, account)
  return account
}

export async function logout(queryClient: QueryClient): Promise<void> {
  try {
    // The answer clears the site's cache and storage (M8-T09); the device's own keys come back.
    await keepingDeviceStorage(() => api.post<undefined>('/app/auth/logout'))
  } finally {
    // Signed out locally even if the request failed (offline): the server session then lasts until its TTL.
    forgetSession(queryClient)
  }
}

/** Drops every cached query and marks the visitor anonymous. */
export function forgetSession(queryClient: QueryClient) {
  switchIdentity(queryClient, null)
}

/**
 * Nothing cached under the previous identity may leak into the new one
 * (login, logout, impersonation start and stop). The /me query is updated in
 * place rather than dropped: components that stay mounted across the switch
 * (the impersonation banner above every page) keep observing it.
 */
export function switchIdentity(queryClient: QueryClient, account: Account | null) {
  queryClient.getMutationCache().clear()
  // A /me fetch still in flight belongs to the old identity: it must not
  // land on top of the new value (and bring a signed-out account back).
  void queryClient.cancelQueries({ queryKey: meQuery.queryKey, exact: true })
  // Exactly ['me']: ['me', 'orgs'], ['me', 'sessions']… belong to the old identity.
  queryClient.removeQueries({ predicate: (q) => !(q.queryKey.length === 1 && q.queryKey[0] === meQuery.queryKey[0]) })
  queryClient.setQueryData(meQuery.queryKey, account)
  // Who was typing, as the previous identity saw it (the chat's read marks follow the account: app/chat-api.ts readMarker).
  clearTyping()
}

/** Landing page per role. Students get their workspace in M1. */
export function homePath(kind: AccountKind): '/admin' | '/workspace' | '/home' {
  if (kind === 'platform_admin') return '/admin'
  return kind === 'professor' ? '/workspace' : '/home'
}

/**
 * A `returnTo` value we are willing to navigate to: a same-origin path
 * (`/x…`), not protocol-relative (`//host`, `/\host`) and not the login page.
 */
export function safeReturnTo(value: unknown): string | undefined {
  if (typeof value !== 'string' || !value.startsWith('/')) return undefined
  if (value.startsWith('//') || value.startsWith('/\\')) return undefined
  if ([...value].some((c) => c.charCodeAt(0) < 0x20 || c === '\u007f')) return undefined
  if (value === '/login' || value.startsWith('/login?') || value.startsWith('/login#')) return undefined
  return value
}
