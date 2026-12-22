import { fireEvent, screen, waitFor } from '@testing-library/react'
import { Capacitor } from '@capacitor/core'
import { browser } from '../auth/google-api'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The Android shell's Google plugin (registered by name; see google-api.ts).
const plugin = vi.hoisted(() => ({ initialize: vi.fn(), login: vi.fn() }))
vi.mock('@capacitor/core', async (original) => ({ ...(await original<typeof import('@capacitor/core')>()), registerPlugin: () => plugin }))

// Google sign-in screens (G-T03).

const on = { 'GET /public/auth/providers': () => json(200, { google: true }) }
const GOOGLE_ONLY: Account = { ...PROFESSOR, active_org_id: 'org-a', prefs_saved: true, has_password: false, google_linked: true }
const body = (init?: RequestInit) => JSON.parse(String(init?.body)) as unknown

afterEach(() => {
  vi.restoreAllMocks()
  sessionStorage.clear()
})

test('the sign-in page starts Google with the return path and the join code', async () => {
  const go = vi.spyOn(browser, 'go').mockImplementation(() => {})
  const bodies: unknown[] = []
  fakeApi({ routes: { ...on, 'POST /app/auth/google/start': (init) => (bodies.push(body(init)), json(200, { url: 'https://accounts.example/auth' })) } })
  const { container } = renderApp(`/login?returnTo=${encodeURIComponent('/join?code=ABCD2345')}`)
  fireEvent.click(await screen.findByTestId('login-google'))
  await waitFor(() => expect(go).toHaveBeenCalledWith('https://accounts.example/auth'))
  expect(bodies).toEqual([{ return_to: '/join?code=ABCD2345', join_code: 'ABCD2345', locale: 'fr' }])
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('the Android app signs in with the native plugin and posts the ID token', async () => {
  vi.spyOn(Capacitor, 'isNativePlatform').mockReturnValue(true)
  const go = vi.spyOn(browser, 'go').mockImplementation(() => {})
  const calls: string[] = []
  plugin.initialize.mockResolvedValue(undefined)
  plugin.login.mockResolvedValue({ result: { idToken: 'id-token-1' } })
  fakeApi({
    routes: {
      'GET /public/auth/providers': () => json(200, { google: true, google_native: true }),
      'POST /app/auth/google/native/start': (init) => (calls.push(`start ${JSON.stringify(body(init))}`), json(200, { nonce: 'n-1', client_id: 'web-client' })),
      'POST /app/auth/google/native': (init) => (calls.push(`native ${JSON.stringify(body(init))}`), json(200, { redirect: '/workspace' })),
    },
  })
  renderApp('/login')
  fireEvent.click(await screen.findByTestId('login-google'))
  await waitFor(() => expect(go).toHaveBeenCalledWith('/workspace'))
  expect(calls).toEqual(['start {"locale":"fr"}', 'native {"id_token":"id-token-1"}'])
  expect(plugin.initialize).toHaveBeenCalledWith({ google: { webClientId: 'web-client' } })
  expect(plugin.login).toHaveBeenCalledWith({ provider: 'google', options: { nonce: 'n-1' } })
})

test('a refused Google sign-in says why', async () => {
  fakeApi({ routes: on })
  renderApp('/login?google_error=google_need_class_link')
  expect(await screen.findByTestId('login-google-notice')).toHaveTextContent('lien ou le code de votre classe')
})

test('a refused invitation keeps the invite token', async () => {
  sessionStorage.setItem('kourassa.invite', 'tok-1')
  const bodies: unknown[] = []
  fakeApi({
    routes: {
      ...on,
      'POST /public/invites/lookup': (init) => (bodies.push(body(init)), json(200, { invite: { email: 'p@example.com', org_name: 'Org', locale: 'fr', has_account: false } })),
    },
  })
  renderApp('/invite?google_error=google_email_mismatch')
  expect(await screen.findByTestId('invite-form')).toBeInTheDocument()
  expect(screen.getByTestId('invite-google-notice')).toHaveTextContent('Google')
  expect(await screen.findByTestId('invite-google')).toBeInTheDocument()
  expect(JSON.stringify(bodies)).toContain('tok-1')
})

test('an account without a password sets one after confirming with Google; Google cannot be unlinked before', async () => {
  const go = vi.spyOn(browser, 'go').mockImplementation(() => {})
  const bodies: unknown[] = []
  fakeApi({
    account: GOOGLE_ONLY,
    routes: {
      ...on,
      'POST /app/me/password': () => apiError(403, 'reauth_required'),
      'POST /app/me/google/reauth': (init) => (bodies.push(body(init)), json(200, { url: 'https://accounts.example/re' })),
    },
  })
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('account-google-unlink')).toBeDisabled()
  expect(screen.queryByTestId('account-password-current')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('account-password-new'), { target: { value: 'a-long-new-password' } })
  fireEvent.click(screen.getByTestId('account-password-submit'))
  fireEvent.click(await screen.findByTestId('account-password-reauth'))
  await waitFor(() => expect(go).toHaveBeenCalledWith('https://accounts.example/re'))
  expect(bodies).toEqual([{ return_to: '/account' }])
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('back from linking, the account page says so and an account with a password can unlink', async () => {
  const api = fakeApi({
    account: { ...GOOGLE_ONLY, has_password: true },
    routes: { ...on, 'DELETE /app/me/google': () => apiError(409, 'no_password') },
  })
  const { app } = renderApp('/account?google=linked')
  expect(await screen.findByTestId('account-google-notice')).toHaveTextContent('lié')
  await waitFor(() => expect(app.router.state.location.href).toBe('/account'))
  fireEvent.click(await screen.findByTestId('account-google-unlink'))
  expect(await screen.findByTestId('account-google-error')).toHaveTextContent('mot de passe')
  expect(api.calls('DELETE /app/me/google')).toHaveLength(1)
})
