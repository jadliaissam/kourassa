import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Invite } from '../admin/invites-api'
import { ADMIN, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const ORG = {
  id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca', locale_default: 'ar', upload_max_bytes: null,
  upload_types: null, grade_email_enabled: true, archived_at: null, created_at: '2026-10-30T08:00:00Z',
}

const inv = (over: Partial<Invite> & Pick<Invite, 'id' | 'email' | 'status'>): Invite => ({
  locale: 'fr', expires_at: '2026-11-06T10:00:00Z', created_at: '2026-10-30T10:00:00Z', accepted_at: null, revoked_at: null, ...over,
})

function invitesBackend(initial: Invite[]) {
  const invites = structuredClone(initial)
  const bodies: Record<string, unknown[]> = {}
  const seg = (url: URL, i: number) => url.pathname.split('/')[i]!
  let n = 0
  fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/orgs/*': () => json(200, { org: ORG }),
      'GET /app/admin/orgs/*/invites': (_init, url) => {
        const open = url.searchParams.get('status') !== 'all'
        return json(200, { invites: invites.filter((i) => !open || i.status === 'pending' || i.status === 'expired') })
      },
      'POST /app/admin/orgs/*/invites': (init) => {
        const b = JSON.parse(String(init!.body)) as { email: string; locale: 'fr' | 'ar' }
        ;(bodies.create ??= []).push(b)
        if (b.email === 'member@univ.test') return apiError(409, 'already_member')
        const i = inv({ id: `i${++n}`, email: b.email, status: 'pending', locale: b.locale })
        invites.unshift(i)
        return json(201, { invite: i })
      },
      'POST /app/admin/orgs/*/invites/*/resend': (_init, url) => {
        const old = invites.find((i) => i.id === seg(url, 6))!
        old.status = 'revoked'
        const i = inv({ id: `i${++n}`, email: old.email, status: 'pending' })
        invites.unshift(i)
        ;(bodies.resend ??= []).push(old.id)
        return json(200, { invite: i })
      },
      'POST /app/admin/orgs/*/invites/*/revoke': (_init, url) => {
        const i = invites.find((i) => i.id === seg(url, 6))!
        i.status = 'revoked'
        ;(bodies.revoke ??= []).push(i.id)
        return json(200, { invite: i })
      },
    },
  })
  return { invites, bodies }
}

const PENDING = inv({ id: 'p1', email: 'pending@univ.test', status: 'pending' })
const EXPIRED = inv({ id: 'e1', email: 'late@univ.test', status: 'expired' })
const ACCEPTED = inv({ id: 'a1', email: 'done@univ.test', status: 'accepted', accepted_at: '2026-10-31T10:00:00Z' })

test('lists open invites with their status; "all" shows the closed ones without actions', async () => {
  invitesBackend([PENDING, EXPIRED, ACCEPTED])
  const { container, app } = renderApp('/admin/orgs/org-a/invites')

  expect(await screen.findByTestId('invites-badge-p1')).toHaveTextContent('En attente')
  expect(screen.getByTestId('invites-badge-e1')).toHaveTextContent('Expirée')
  expect(screen.getByTestId('invites-resend-e1')).toBeInTheDocument()
  expect(screen.queryByTestId('invites-email-a1')).not.toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.change(screen.getByTestId('invites-status'), { target: { value: 'all' } })
  expect(await screen.findByTestId('invites-badge-a1')).toHaveTextContent('Acceptée')
  expect(screen.queryByTestId('invites-resend-a1')).not.toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({ status: 'all' })
})

test('inviting sends the address and language, then shows the unfiltered list', async () => {
  const { bodies } = invitesBackend([ACCEPTED])
  const { app, container } = renderApp('/admin/orgs/org-a/invites?status=all')

  fireEvent.click(await screen.findByTestId('invites-new'))
  expectNoDuplicateTestIds(container)
  // The org's default language is preselected.
  expect(screen.getByTestId('invite-create-locale')).toHaveValue('ar')
  fireEvent.change(screen.getByTestId('invite-create-email'), { target: { value: 'member@univ.test' } })
  fireEvent.click(screen.getByTestId('invite-create-submit'))
  expect(await screen.findByTestId('invite-create-email-error')).toHaveTextContent('fait déjà partie')

  fireEvent.change(screen.getByTestId('invite-create-email'), { target: { value: ' new@univ.test ' } })
  fireEvent.change(screen.getByTestId('invite-create-locale'), { target: { value: 'fr' } })
  fireEvent.click(screen.getByTestId('invite-create-submit'))

  expect(await screen.findByTestId('invites-email-i1')).toHaveTextContent('new@univ.test')
  expect(app.router.state.location.search).toEqual({})
  expect(screen.getByTestId('invites-status')).toHaveValue('open')
  expect(bodies.create![1]).toEqual({ email: 'new@univ.test', locale: 'fr' })
  expect(screen.getByText('Invitation envoyée.')).toBeInTheDocument()
})

test('resending replaces the row; revoking asks first and returns to the unfiltered list', async () => {
  const { bodies } = invitesBackend([PENDING, EXPIRED])
  const { app } = renderApp('/admin/orgs/org-a/invites')

  fireEvent.click(await screen.findByTestId('invites-resend-e1'))
  expect(await screen.findByTestId('invites-email-i1')).toHaveTextContent('late@univ.test')
  await waitFor(() => expect(screen.queryByTestId('invites-email-e1')).not.toBeInTheDocument())
  expect(bodies.resend).toEqual(['e1'])

  fireEvent.click(screen.getByTestId('invites-revoke-p1'))
  const dialog = screen.getByTestId('invite-revoke-confirm')
  expect(within(dialog).getByTestId('invite-revoke-confirm-message')).toHaveTextContent('pending@univ.test')
  expect(bodies.revoke).toBeUndefined()
  fireEvent.click(within(dialog).getByTestId('invite-revoke-confirm-submit'))
  await waitFor(() => expect(screen.queryByTestId('invites-email-p1')).not.toBeInTheDocument())
  expect(bodies.revoke).toEqual(['p1'])
  expect(app.router.state.location.pathname).toBe('/admin/orgs/org-a/invites')
  expect(app.router.state.location.search).toEqual({})
})

test('the org page links to its invites', async () => {
  invitesBackend([PENDING])
  renderApp('/admin/orgs/org-a')
  fireEvent.click(await screen.findByTestId('org-invites'))
  expect(await screen.findByTestId('invites-header-title')).toHaveTextContent('Professeurs invités')
})

test("expiry dates are shown in the org's time zone", async () => {
  const zone = ORG.timezone
  ORG.timezone = 'Asia/Kolkata' // UTC+5:30, no DST
  try {
    invitesBackend([PENDING]) // expires 2026-11-06T10:00:00Z
    renderApp('/admin/orgs/org-a/invites')
    expect(await screen.findByTestId('invites-expires-p1')).toHaveTextContent('15:30')
  } finally {
    ORG.timezone = zone
  }
})

