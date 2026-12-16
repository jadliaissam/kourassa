import { fireEvent, screen, waitFor } from '@testing-library/react'
import { browser } from '../auth/google-api'
import type { ConsentRequest } from '../app/mcp-api'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The AI connector's consent page (MCP-T04): the authorization endpoint's
// errors, sign-in first, the request's facts, the answer and its failures.

const ID = '0b4f6c1e-6a3e-4c4f-9d6e-2f2a1b0c9d8e'
const PROF = { ...PROFESSOR, display_name: 'Aissam Jadli', display_name_ar: 'عصام جدلي', active_org_id: 'org-b', has_password: true }

const REQUEST: ConsentRequest = {
  id: ID,
  client: { name: 'Claude Desktop', kind: 'dcr', domain: 'claude.ai', verified: false },
  provider: { id: 'p1', name: 'Claude', logo_url: null },
  redirect_host: 'claude.ai',
  scopes: ['kourassa.read', 'kourassa.write'],
  expires_at: '2026-12-13T12:00:00Z',
  orgs: [
    { id: 'org-a', name: 'ENSAM Casablanca' },
    { id: 'org-b', name: 'FST Settat' },
  ],
  active_org_id: 'org-b',
}

const body = (init?: RequestInit) => JSON.parse(String(init?.body)) as unknown

afterEach(() => vi.restoreAllMocks())

test.each([
  ['unauthorized_client', "Ce fournisseur d'IA n'est pas autorisé"],
  ['invalid_client', "n'est pas reconnue"],
  ['invalid_redirect_uri', "L'adresse de retour"],
  ['invalid_request', 'incomplète'],
  ['access_denied', 'désactivée'],
  ['something_else', "n'a pas pu aboutir"],
])('?error=%s explains it, signed out, with no redirect', async (code, text) => {
  const api = fakeApi()
  const { container, app } = renderApp(`/oauth/consent?error=${code}`)
  expect(await screen.findByTestId('consent-error')).toHaveTextContent(text)
  expect(screen.getByTestId('consent-title')).toHaveTextContent('Connexion impossible')
  expect(screen.getByTestId('consent-card')).toHaveAttribute('data-width', 'narrow')
  expect(app.router.state.location.pathname).toBe('/oauth/consent')
  expect(api.fetchMock.mock.calls.some(([u]) => String(u).includes('/app/oauth/'))).toBe(false)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the error page reads in Arabic', async () => {
  fakeApi({ account: { ...PROF, locale: 'ar', prefs_saved: true } })
  renderApp('/oauth/consent?error=unauthorized_client')
  await waitFor(() => expect(screen.getByTestId('consent-error')).toHaveTextContent('غير مسموح به'))
})

test('a visitor signs in first and comes back to the request', async () => {
  fakeApi()
  const { app } = renderApp(`/oauth/consent?request=${ID}`)
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/login'))
  expect(app.router.state.location.search).toMatchObject({ returnTo: `/oauth/consent?request=${ID}` })
})

test('the request: provider, unverified client, redirect host, org preselected, access in plain words; approve goes to redirect_to', async () => {
  const go = vi.spyOn(browser, 'go').mockImplementation(() => {})
  const bodies: unknown[] = []
  fakeApi({
    account: PROF,
    routes: {
      [`GET /app/oauth/requests/${ID}`]: () => json(200, { request: REQUEST }),
      [`POST /app/oauth/requests/${ID}/approve`]: (init) => (bodies.push(body(init)), json(200, { redirect_to: 'https://claude.ai/cb?code=x' })),
    },
  })
  const { container } = renderApp(`/oauth/consent?request=${ID}`)
  expect(await screen.findByTestId('consent-provider-name')).toHaveTextContent('Claude')
  expect(screen.getByTestId('consent-client-name')).toHaveTextContent('Claude Desktop')
  expect(screen.getByTestId('consent-unverified')).toHaveTextContent('Non vérifié')
  expect(screen.getByTestId('consent-unverified-hint')).toHaveTextContent('claude.ai')
  expect(screen.getByTestId('consent-redirect-host')).toHaveTextContent('claude.ai')
  expect(screen.getByTestId('consent-account-label')).toHaveTextContent('Connecté en tant que')
  expect(screen.getByTestId('consent-account-name')).toHaveTextContent('Aissam Jadli')
  expect(screen.getByTestId('consent-account-email')).toHaveTextContent('prof@example.com')
  // The request uses the wide card: the facts on one side, the choices and the answer on the other.
  expect(screen.getByTestId('consent-card')).toHaveAttribute('data-width', 'wide')
  expect(screen.getByTestId('consent-side')).toContainElement(screen.getByTestId('consent-redirect'))
  expect(screen.getByTestId('consent-main')).toContainElement(screen.getByTestId('consent-approve'))
  expect(screen.getByTestId('consent-org-select')).toHaveValue('org-b')
  expect(screen.getByTestId('consent-access-write')).toBeChecked()
  expect(screen.getByTestId('consent-access')).toHaveTextContent("aucune action d'écriture")
  expect(screen.getByTestId('consent-acts-as')).toHaveTextContent("dans l'établissement FST Settat uniquement")
  // Never the client's own logo: the provider's initial (no logo set).
  expect(screen.getByTestId('consent-provider-logo')).toHaveTextContent('C')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('consent-org-select'), { target: { value: 'org-a' } })
  fireEvent.click(screen.getByTestId('consent-access-read'))
  fireEvent.click(screen.getByTestId('consent-approve'))
  await waitFor(() => expect(go).toHaveBeenCalledWith('https://claude.ai/cb?code=x'))
  expect(bodies).toEqual([{ org_id: 'org-a', scopes: ['kourassa.read'] }])
  expect(screen.getByTestId('consent-leaving')).toHaveTextContent('claude.ai')
})

test('a verified read-only request with one org; deny goes to redirect_to', async () => {
  const go = vi.spyOn(browser, 'go').mockImplementation(() => {})
  fakeApi({
    account: PROF,
    routes: {
      [`GET /app/oauth/requests/${ID}`]: () =>
        json(200, { request: { ...REQUEST, client: { ...REQUEST.client, verified: true, kind: 'cimd' }, scopes: ['kourassa.read'], orgs: [REQUEST.orgs[0]] } }),
      [`POST /app/oauth/requests/${ID}/deny`]: () => json(200, { redirect_to: 'https://claude.ai/cb?error=access_denied' }),
    },
  })
  renderApp(`/oauth/consent?request=${ID}`)
  expect(await screen.findByTestId('consent-verified')).toHaveTextContent('Vérifié')
  expect(screen.queryByTestId('consent-unverified-hint')).toBeNull()
  expect(screen.getByTestId('consent-org')).toHaveTextContent('ENSAM Casablanca')
  expect(screen.getByTestId('consent-scope-title')).toHaveTextContent('Lecture seule')
  fireEvent.click(screen.getByTestId('consent-deny'))
  await waitFor(() => expect(go).toHaveBeenCalledWith('https://claude.ai/cb?error=access_denied'))
})

test('the Arabic interface shows the Arabic-script name and the same email', async () => {
  fakeApi({ account: { ...PROF, locale: 'ar', prefs_saved: true }, routes: { [`GET /app/oauth/requests/${ID}`]: () => json(200, { request: REQUEST }) } })
  renderApp(`/oauth/consent?request=${ID}`)
  await waitFor(() => expect(screen.getByTestId('consent-account-name')).toHaveTextContent('عصام جدلي'))
  expect(screen.getByTestId('consent-account-email')).toHaveTextContent('prof@example.com')
})

test('a stale sign-in confirms the password, then the request reads again', async () => {
  let fresh = false
  const reauth: unknown[] = []
  fakeApi({
    account: PROF,
    routes: {
      [`GET /app/oauth/requests/${ID}`]: () => (fresh ? json(200, { request: REQUEST }) : apiError(403, 'reauth_required')),
      'POST /app/auth/reauth': (init) => {
        reauth.push(body(init))
        fresh = true
        return new Response(null, { status: 204 })
      },
    },
  })
  const { container } = renderApp(`/oauth/consent?request=${ID}`)
  expect(await screen.findByTestId('consent-reauth-text')).toHaveTextContent('confirmez votre identité')
  expectEveryElementHasTestId(container)
  fireEvent.change(screen.getByTestId('consent-reauth-password'), { target: { value: 'secret-pass' } })
  fireEvent.click(screen.getByTestId('consent-reauth-submit'))
  expect(await screen.findByTestId('consent-provider-name')).toHaveTextContent('Claude')
  expect(reauth).toEqual([{ password: 'secret-pass' }])
})

test('students and admins are told it is for professors; an expired request says so', async () => {
  fakeApi({ account: ADMIN, routes: { [`GET /app/oauth/requests/${ID}`]: () => apiError(403, 'mcp_professor_only') } })
  renderApp(`/oauth/consent?request=${ID}`)
  expect(await screen.findByTestId('consent-failed-text')).toHaveTextContent('Seuls les comptes professeurs')
})

test('an expired request says so', async () => {
  fakeApi({ account: PROF, routes: { [`GET /app/oauth/requests/${ID}`]: () => apiError(404, 'not_found') } })
  renderApp(`/oauth/consent?request=${ID}`)
  expect(await screen.findByTestId('consent-failed-text')).toHaveTextContent('a expiré')
  expect(screen.getByTestId('consent-home')).toBeInTheDocument()
})

test('a grant conflict offers to retry; the retry goes through', async () => {
  const go = vi.spyOn(browser, 'go').mockImplementation(() => {})
  let tries = 0
  fakeApi({
    account: PROF,
    routes: {
      [`GET /app/oauth/requests/${ID}`]: () => json(200, { request: REQUEST }),
      [`POST /app/oauth/requests/${ID}/approve`]: () => (++tries === 1 ? apiError(409, 'grant_conflict') : json(200, { redirect_to: 'https://claude.ai/cb' })),
    },
  })
  renderApp(`/oauth/consent?request=${ID}`)
  fireEvent.click(await screen.findByTestId('consent-approve'))
  expect(await screen.findByTestId('consent-answer-error')).toHaveTextContent('au même moment')
  expect(screen.getByTestId('consent-approve')).toHaveTextContent('Réessayer')
  fireEvent.click(screen.getByTestId('consent-approve'))
  await waitFor(() => expect(go).toHaveBeenCalledWith('https://claude.ai/cb'))
})

test('a stale sign-in found on approve asks to confirm first', async () => {
  fakeApi({
    account: PROF,
    routes: {
      [`GET /app/oauth/requests/${ID}`]: () => json(200, { request: REQUEST }),
      [`POST /app/oauth/requests/${ID}/approve`]: () => apiError(403, 'reauth_required'),
    },
  })
  renderApp(`/oauth/consent?request=${ID}`)
  fireEvent.click(await screen.findByTestId('consent-approve'))
  expect(await screen.findByTestId('consent-reauth')).toBeInTheDocument()
  expect(screen.getByTestId('consent-approve')).toBeDisabled()
})

test('the consent page leaves only for https or a loopback http address', async () => {
  const { safeClientRedirect } = await import('./oauth-redirect')
  expect(safeClientRedirect('https://claude.ai/api/mcp/auth_callback?code=x')).toBe(true)
  expect(safeClientRedirect('http://127.0.0.1:3334/callback')).toBe(true)
  expect(safeClientRedirect('http://evil.example/cb')).toBe(false)
  expect(safeClientRedirect('javascript:alert(1)')).toBe(false)
})
