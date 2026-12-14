import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { api } from '../api/client'
import { meQuery } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

function signIn(email: string, password: string) {
  fireEvent.change(screen.getByTestId('login-email'), { target: { value: email } })
  fireEvent.change(screen.getByTestId('login-password'), { target: { value: password } })
  fireEvent.click(screen.getByTestId('login-submit'))
}

const loginAs = (account: typeof ADMIN) => () => json(200, { account })

afterEach(() => {
  document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
})

test('an anonymous visitor opens the login screen (/ is the landing page, M1-T25)', async () => {
  fakeApi()
  const { app, container } = renderApp('/login')

  expect(await screen.findByTestId('login-form')).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/login')
  // Google off: no button.
  expect(screen.queryByTestId('login-google')).not.toBeInTheDocument()
  expect(await screen.findByText('abc123')).toHaveAttribute('data-testid', 'login-revision-api')
  // The shas sit tiny in a corner; the release number is beside the wordmark.
  expect(screen.getByTestId('login-revision')).toHaveClass('fixed', 'text-[8px]')
  expect(screen.getByTestId('login-version')).toHaveTextContent(/^v\d+\.\d+\.\d+$/)
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('the admin logs in, lands on the admin console and logs out', async () => {
  const { calls, state } = fakeApi({
    routes: {
      'POST /app/auth/login': (init) => {
        state.account = ADMIN
        expect(JSON.parse(String(init!.body))).toEqual({ email: 'admin@example.com', password: 'secret-password' })
        return json(200, { account: ADMIN })
      },
    },
  })
  const { app, container } = renderApp('/login')

  await screen.findByTestId('login-form')
  signIn('  admin@example.com ', 'secret-password')

  expect(await screen.findByTestId('admin-home-header-title')).toHaveTextContent("Console d'administration")
  expect(app.router.state.location.pathname).toBe('/admin')
  // The account is the header's avatar: initials, then name and address in its menu.
  expect(screen.getByTestId('admin-shell-topbar-user-initials')).toHaveTextContent('A')
  fireEvent.click(screen.getByTestId('admin-shell-topbar-user'))
  expect(await screen.findByTestId('admin-shell-topbar-user-email')).toHaveTextContent('admin@example.com')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('admin-shell-topbar-user-logout'))
  expect(await screen.findByTestId('login-form')).toBeInTheDocument()
  expect(calls('POST /app/auth/logout')).toHaveLength(1)
  expect(app.queryClient.getQueryData(meQuery.queryKey)).toBeNull()

  // Back is not a way in: the guard asks the (now anonymous) session again.
  await act(() => app.router.navigate({ to: '/admin' }))
  expect(app.router.state.location.pathname).toBe('/login')
})

test('a guarded page sends an anonymous visitor to login and back there after signing in', async () => {
  fakeApi({ routes: { 'POST /app/auth/login': loginAs(ADMIN) } })
  const { app } = renderApp('/admin?tab=x')

  await screen.findByTestId('login-form')
  expect(app.router.state.location.search).toEqual({ returnTo: '/admin?tab=x' })
  expect(screen.queryByTestId('login-expired')).not.toBeInTheDocument()

  signIn('admin@example.com', 'secret-password')
  await screen.findByTestId('admin-home-header')
  expect(app.router.state.location.href).toBe('/admin?tab=x')
})

test('an unsafe returnTo is dropped', async () => {
  fakeApi({ routes: { 'POST /app/auth/login': loginAs(ADMIN) } })
  const { app } = renderApp('/login?returnTo=%2F%2Fevil.example%2F')

  await screen.findByTestId('login-form')
  signIn('admin@example.com', 'secret-password')
  await screen.findByTestId('admin-home-header')
  expect(app.router.state.location.pathname).toBe('/admin')
})

test('wrong credentials and rate limiting show a message and keep the visitor on login', async () => {
  let answer = apiError(401, 'invalid_credentials')
  fakeApi({ routes: { 'POST /app/auth/login': () => answer } })
  renderApp('/login')

  await screen.findByTestId('login-form')
  signIn('admin@example.com', 'wrong-password')
  expect(await screen.findByTestId('login-error')).toHaveTextContent('Adresse e-mail ou mot de passe incorrect.')

  answer = apiError(429, 'rate_limited', { 'Retry-After': '30' })
  fireEvent.click(screen.getByTestId('login-submit'))
  expect(await screen.findByText('Trop de demandes. Réessayez dans 30 s.')).toHaveAttribute('data-testid', 'login-error')

  // The edge's or the gate's refusal (503) reads the same; without a wait, the generic message.
  answer = apiError(503, 'rate_limited', { 'Retry-After': '5' })
  fireEvent.click(screen.getByTestId('login-submit'))
  expect(await screen.findByText('Trop de demandes. Réessayez dans 5 s.')).toHaveAttribute('data-testid', 'login-error')
  answer = apiError(429, 'rate_limited')
  fireEvent.click(screen.getByTestId('login-submit'))
  expect(await screen.findByText('Trop de tentatives. Réessayez dans une minute.')).toHaveAttribute('data-testid', 'login-error')
})

test('a signed-in visitor opening /login goes to their home', async () => {
  fakeApi({ account: ADMIN })
  const { app } = renderApp('/login')

  await screen.findByTestId('admin-home-header')
  expect(app.router.state.location.pathname).toBe('/admin')
})

test('a signed-in visitor with an unsafe returnTo still goes home', async () => {
  fakeApi({ account: ADMIN })
  const { app } = renderApp('/login?returnTo=%2F%2Fevil.example%2F')

  await screen.findByTestId('admin-home-header')
  expect(app.router.state.location.pathname).toBe('/admin')
})

test('each role is kept to its own pages', async () => {
  fakeApi({ account: PROFESSOR })
  const { app } = renderApp('/admin')

  await screen.findByTestId('workspace-no-org')
  expect(app.router.state.location.pathname).toBe('/workspace')
  expect(screen.queryByTestId('admin-shell')).not.toBeInTheDocument()
})

test('the admin is sent from /home to /admin', async () => {
  fakeApi({ account: ADMIN })
  const { app } = renderApp('/home')

  await screen.findByTestId('admin-home-header')
  expect(app.router.state.location.pathname).toBe('/admin')
})

test('a 401 from any call ends the session and returns to login with returnTo and a notice', async () => {
  const { state } = fakeApi({ account: ADMIN, routes: { 'GET /app/thing': () => apiError(401, 'unauthenticated') } })
  const { app } = renderApp('/admin?tab=x')
  await screen.findByTestId('admin-home-header')

  state.account = null
  await act(() => app.queryClient.fetchQuery({ queryKey: ['thing'], queryFn: () => api.get('/app/thing') }).catch(() => {}))

  expect(await screen.findByTestId('login-expired')).toHaveTextContent('Votre session a expiré')
  expect(app.router.state.location.search).toEqual({ returnTo: '/admin?tab=x', expired: true })
  expect(app.queryClient.getQueryData(meQuery.queryKey)).toBeNull()
})

test('an unknown address shows the not-found page', async () => {
  fakeApi()
  const { container } = renderApp('/nope')

  expect(await screen.findByTestId('not-found-title')).toHaveTextContent('Page introuvable')
  expectEveryElementHasTestId(container)
})

test('the error page offers a retry when the session cannot be checked', async () => {
  let up = false
  fakeApi({ account: ADMIN, routes: { 'GET /app/me': () => (up ? json(200, { account: ADMIN }) : apiError(503, 'timeout')) } })
  renderApp('/admin')

  expect(await screen.findByTestId('error-page-detail')).toHaveTextContent('Une erreur est survenue. Réessayez.')
  up = true
  fireEvent.click(screen.getByTestId('error-page-retry'))
  expect(await screen.findByTestId('admin-home-header')).toBeInTheDocument()
})

describe('revisions and switches on the login screen', () => {
  test('shows the web and API revisions, with dev and unavailable fallbacks', async () => {
    vi.stubEnv('VITE_REVISION', 'web456')
    const { fetchMock } = fakeApi()
    renderApp('/login')

    expect(await screen.findByText('abc123')).toHaveAttribute('data-testid', 'login-revision-api')
    expect(screen.getByTestId('login-revision-web')).toHaveTextContent('web456')
    expect(fetchMock).toHaveBeenCalledWith('/revision.txt', expect.objectContaining({ cache: 'no-store' }))
  })

  test('falls back to dev and unavailable', async () => {
    vi.stubEnv('VITE_REVISION', '')
    fakeApi({ routes: { 'GET /revision.txt': () => new Response('nope', { status: 502 }) } })
    renderApp('/login')

    expect(await screen.findByText('indisponible')).toHaveAttribute('data-testid', 'login-revision-api')
    expect(screen.getByTestId('login-revision-web')).toHaveTextContent(/^dev$/)
  })

  test('the theme toggle switches light and dark', async () => {
    fakeApi()
    renderApp('/login')

    fireEvent.click(await screen.findByTestId('login-prefs-theme-dark'))
    expect(document.documentElement).toHaveClass('dark')
    fireEvent.click(screen.getByTestId('login-prefs-theme-light'))
    expect(document.documentElement).not.toHaveClass('dark')
  })

  test('the language toggle switches the login screen to Arabic (rtl) and back', async () => {
    fakeApi()
    const { container } = renderApp('/login')

    expect(await screen.findByTestId('login-title')).toHaveTextContent('Connexion')
    expect(document.documentElement).toHaveAttribute('dir', 'ltr')

    fireEvent.click(screen.getByTestId('login-prefs-language-ar'))
    expect(screen.getByTestId('login-title')).toHaveTextContent('تسجيل الدخول')
    expect(screen.getByTestId('login-prefs-theme-dark')).toHaveAccessibleName('داكن')
    expect(document.documentElement).toHaveAttribute('lang', 'ar')
    expect(document.documentElement).toHaveAttribute('dir', 'rtl')
    await waitFor(() => expect(screen.getByTestId('login-revision-api')).toHaveTextContent('abc123'))
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)

    fireEvent.click(screen.getByTestId('login-prefs-language-fr'))
    expect(screen.getByTestId('login-title')).toHaveTextContent('Connexion')
    expect(document.documentElement).toHaveAttribute('dir', 'ltr')
  })
})
