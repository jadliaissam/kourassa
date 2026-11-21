import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Professor } from '../admin/professors-api'
import type { Account } from '../auth/session'
import { ADMIN, apiError, fakeApi, json, PROFESSOR } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const P1: Professor = { id: PROFESSOR.id, email: PROFESSOR.email, display_name: 'Ali Prof', status: 'active', last_seen_at: null, created_at: '2026-10-01T10:00:00Z' }
const IMPERSONATED: Account = { ...PROFESSOR, display_name: 'Ali Prof', active_org_id: 'org-a', impersonator_id: ADMIN.id }

const detail = () =>
  json(200, {
    professor: P1,
    orgs: [
      { org_id: 'org-a', org_name: 'UH2', org_archived: false, status: 'active', since: '2026-10-01T10:00:00Z' },
      { org_id: 'org-b', org_name: 'UM5', org_archived: true, status: 'active', since: '2026-10-01T10:00:00Z' },
    ],
    invites: [],
  })

test('the admin starts a read-only impersonation with a reason and their password; the banner shows', async () => {
  const bodies: Record<string, unknown>[] = []
  let password = 'wrong'
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/professors/*': detail,
      'POST /app/auth/reauth': (init) => {
        const body = JSON.parse(String(init?.body)) as { password: string }
        return body.password === password ? new Response(null, { status: 204 }) : apiError(403, 'wrong_password')
      },
      'POST /app/admin/impersonations': (init) => {
        bodies.push(JSON.parse(String(init?.body)) as Record<string, unknown>)
        api.state.account = IMPERSONATED
        return json(200, { account: IMPERSONATED })
      },
    },
  })
  const { app, container } = renderApp(`/admin/professors/${P1.id}`)
  // Only a live membership in an org that is not archived offers it.
  fireEvent.click(await screen.findByTestId('professor-impersonate-org-a'))
  expect(screen.queryByTestId('professor-impersonate-org-b')).not.toBeInTheDocument()
  expect(screen.queryByTestId('impersonation-banner')).not.toBeInTheDocument()

  const dialog = screen.getByTestId('impersonate')
  expect(within(dialog).getByTestId('impersonate-org')).toHaveTextContent('UH2')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  const submit = within(dialog).getByTestId('impersonate-submit')
  expect(submit).toBeDisabled()
  fireEvent.change(within(dialog).getByTestId('impersonate-reason'), { target: { value: '  Ticket 42  ' } })
  expect(submit).toBeDisabled()
  fireEvent.change(within(dialog).getByTestId('impersonate-password'), { target: { value: 'secret' } })
  fireEvent.click(submit)
  expect(await within(dialog).findByTestId('impersonate-error')).toHaveTextContent('Mot de passe incorrect.')
  expect(bodies).toEqual([])

  password = 'secret'
  fireEvent.click(submit)
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a'))
  expect(bodies).toEqual([{ account_id: P1.id, org_id: 'org-a', reason: 'Ticket 42' }])
  expect(await screen.findByTestId('impersonation-banner')).toHaveTextContent('Lecture seule.')
  expect(screen.getByTestId('impersonation-banner-name')).toHaveTextContent('Ali Prof')
})

test('stopping returns to the professor page as the admin', async () => {
  const api = fakeApi({
    account: IMPERSONATED,
    routes: {
      'GET /app/admin/professors/*': detail,
      'POST /app/auth/impersonation/stop': () => {
        api.state.account = ADMIN
        return json(200, { account: ADMIN })
      },
    },
  })
  const { app, container } = renderApp('/workspace/org-a')
  const banner = await screen.findByTestId('impersonation-banner')
  expectNoDuplicateTestIds(container)
  expect(banner).toHaveAttribute('role', 'status')
  fireEvent.click(screen.getByTestId('impersonation-banner-stop'))
  await waitFor(() => expect(app.router.state.location.pathname).toBe(`/admin/professors/${P1.id}`))
  expect(await screen.findByTestId('professor-header-title')).toHaveTextContent('Ali Prof')
  expect(screen.queryByTestId('impersonation-banner')).not.toBeInTheDocument()
})

test('stopping when the admin session is gone goes to login', async () => {
  fakeApi({ account: IMPERSONATED, routes: { 'POST /app/auth/impersonation/stop': () => new Response(null, { status: 204 }) } })
  const { app } = renderApp('/workspace/org-a')
  fireEvent.click(await screen.findByTestId('impersonation-banner-stop'))
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/login'))
  expect(screen.queryByTestId('impersonation-banner')).not.toBeInTheDocument()
})

test('signing out during an impersonation clears the banner', async () => {
  fakeApi({ account: IMPERSONATED })
  const { app } = renderApp('/workspace/org-a')
  expect(await screen.findByTestId('impersonation-banner')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('prof-shell-topbar-user'))
  fireEvent.click(await screen.findByTestId('prof-shell-topbar-user-logout'))
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/login'))
  expect(screen.queryByTestId('impersonation-banner')).not.toBeInTheDocument()
})

test('a public page asks nothing for the banner', async () => {
  const api = fakeApi()
  renderApp('/forgot')
  expect(await screen.findByTestId('forgot-form')).toBeInTheDocument()
  expect(api.calls('GET /app/me')).toHaveLength(0)
  expect(screen.queryByTestId('impersonation-banner')).not.toBeInTheDocument()
})

test('no banner on a professor session of their own', async () => {
  fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a' } })
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('prof-shell')).toBeInTheDocument()
  expect(screen.queryByTestId('impersonation-banner')).not.toBeInTheDocument()
})

// The header sticks below the banner (--banner-h), and a read-only
// impersonation is offered no org switcher (the server refuses a switch): the org's name stays, as a label.
test('during an impersonation the header sits below the banner and the org is a plain label', async () => {
  const orgs = [
    { id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' },
    { id: 'org-b', name: 'UM5', slug: 'um5', timezone: 'Africa/Casablanca' },
  ]
  fakeApi({ account: IMPERSONATED, routes: { 'GET /app/me/orgs': () => json(200, { orgs }) } })
  renderApp('/workspace/org-a')
  expect(await screen.findByTestId('impersonation-banner')).toBeInTheDocument()
  await waitFor(() => expect(document.documentElement.style.getPropertyValue('--banner-h')).toMatch(/px$/))
  expect(screen.getByTestId('prof-shell-topbar')).toHaveClass('md:top-[var(--banner-h,0px)]')
  expect(screen.getByTestId('prof-shell-rail')).toHaveClass('top-[calc(var(--banner-h,0px)+3.8125rem)]')
  expect(await screen.findByTestId('prof-shell-topbar-org-label')).toHaveTextContent('UH2')
  expect(screen.queryByTestId('prof-shell-topbar-org')).not.toBeInTheDocument()
})
