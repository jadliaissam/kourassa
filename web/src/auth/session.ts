// The signed-in account: the `/app/me` query is the single source, read by the
// route guards (beforeLoad) and the screens. `null` means anonymous.
import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api, isUnauthenticated } from '../api/client'
import { clearTyping } from '../app/chat-live'
import { keepingDeviceStorage } from '../device-storage'

export type AccountKind = 'platform_admin' | 'professor' | 'student'

export interface Account {
  id: string
  kind: AccountKind
  email: string
  /** The Latin-script name (always set). */
  display_name: string
  /** The Arabic-script name; null or absent: none (NAMES.md decision 1). */
  display_name_ar?: string | null
  /** The name parts (NM-T01s); null or absent: none stored (an account from before them). */
  first_name?: string | null
  last_name?: string | null
  first_name_ar?: string | null
  last_name_ar?: string | null
  locale: 'fr' | 'ar'
  theme: 'system' | 'light' | 'dark'
  active_org_id: string | null
  /** Set during a read-only impersonation: the platform admin behind it (the banner shows). */
  impersonator_id?: string | null
  /** The address is confirmed (a student verifies it before joining a class). */
  email_verified?: boolean
  /** The ways in (G-T02s). */
  has_password?: boolean
  google_linked?: boolean
  /** The account has saved its language and theme (M1-T07b); until then the device's choice wins at sign-in. */
  prefs_saved?: boolean
  /** The four class sections the professor pinned on the phone (UX2-T04); null until chosen. */
  pinned_sections?: string[] | null
  /** The active org's IANA zone (M7-T09), whatever the org's state; null without an active org. */
  active_org_timezone?: string | null
  /** The active org's logo and banner, presigned (MD-T01s); null: none. */
  active_org_logo_url?: string | null
  active_org_banner_url?: string | null
  /** The account said it has the Android app: the web hides its download card (docs/specs/mobile.md). */
  app_installed?: boolean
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

export async function login(queryClient: QueryClient, email: string, password: string): Promise<Account> {
  await afterSignOut()
  const { account } = await api.post<AccountResponse>('/app/auth/login', { email, password })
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

let pendingSignOut: Promise<void> | undefined

/**
 * The account menu's sign-out: the visitor is signed out locally at once and
 * the caller moves on (to the login page) without waiting for the server.
 * The answer's Clear-Site-Data can take Chrome seconds to honour (it empties
 * the HTTP cache first), and the old page stayed on screen meanwhile. The
 * request still ends the session and clears the site; a login waits for it.
 */
export function signOutNow(queryClient: QueryClient): Promise<void> {
  forgetSession(queryClient)
  const done = keepingDeviceStorage(() => api.post<undefined>('/app/auth/logout')).then(
    () => undefined,
    () => undefined, // offline: the server session lasts until its TTL, as with logout()
  )
  pendingSignOut = done
  void done.then(() => {
    if (pendingSignOut === done) pendingSignOut = undefined
  })
  return done
}

/**
 * Waits for a sign-out still in flight (at most 30 s): its answer clears the
 * session cookie, which would take the new session's cookie with it if it
 * came after a login or a signup (seen in production, 2026-12-04: a professor
 * signed out and an admin signed in, then the admin was signed out about ten
 * seconds later, because Chrome applied the held answer after the 5 s this
 * wait used to allow). A sign-out that fails (offline) ends at once, so the
 * cap only matters for a browser that holds the answer.
 */
export function afterSignOut(): Promise<void> {
  if (!pendingSignOut) return Promise.resolve()
  return Promise.race([pendingSignOut, new Promise<void>((r) => setTimeout(r, 30_000))])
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
