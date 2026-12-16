import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const ORG_A = { id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }
const ORG_B = { id: 'org-b', name: 'UM5', slug: 'um5', timezone: 'Africa/Casablanca' }

const link = (over: object = {}) => ({
  org_name: 'UH2', email: 'new@univ.test', locale: 'fr', expires_at: '2026-11-06T10:00:00Z', has_account: false, ...over,
})

/** A fake invite API: `lookup` answers the lookup; accepting signs `signsIn` in (new accounts). */
function inviteBackend(lookup: () => Response, opts: { signsIn?: Account; result?: 'signed_in' | 'sign_in'; account?: Account | null } = {}) {
  const bodies: unknown[] = []
  const api = fakeApi({
    account: opts.account ?? null,
    routes: {
      'POST /public/invites/lookup': lookup,
      'POST /public/invites/accept': (init) => {
        const b = JSON.parse(String(init!.body))
        bodies.push(b)
        if (b.password === 'short') return apiError(400, 'invalid_password')
        if (opts.signsIn) api.state.account = opts.signsIn
        return json(200, { result: opts.result ?? 'signed_in', org_id: 'org-a' })
      },
      'GET /app/me/orgs': () => json(200, { orgs: [ORG_A] }),
    },
  })
  return { ...api, bodies }
}

afterEach(() => {
  document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
})

test('a new professor sets a name and password and lands in the org, signed in', async () => {
  const prof: Account = { ...PROFESSOR, email: 'new@univ.test', active_org_id: 'org-a' }
  const { bodies } = inviteBackend(() => json(200, { invite: link() }), { signsIn: prof })
  const { app, container } = renderApp('/invite#tok-123')

  expect(await screen.findByTestId('invite-intro')).toHaveTextContent('UH2')
  expect(screen.getByTestId('invite-email-value')).toHaveTextContent('new@univ.test')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  // One password field with a show/hide button, no confirmation (M8-T08, forms/autofill-sign-up-form).
  expect(screen.queryByTestId('invite-confirm')).not.toBeInTheDocument()
  expect(screen.getByTestId('invite-username')).toHaveAttribute('autocomplete', 'username')
  expect(screen.getByTestId('invite-username')).toHaveValue('new@univ.test')
  expect(screen.getByTestId('invite-username')).not.toBeVisible()
  expect(screen.getByTestId('invite-name-first')).toHaveAttribute('autocomplete', 'given-name')
  expect(screen.getByTestId('invite-name-last')).toHaveAttribute('autocomplete', 'family-name')
  expect(screen.getByTestId('invite-password')).toHaveAttribute('autocomplete', 'new-password')

  fireEvent.change(screen.getByTestId('invite-name-first'), { target: { value: ' Nouvelle ' } })
  fireEvent.change(screen.getByTestId('invite-name-last'), { target: { value: ' Prof ' } })
  fireEvent.change(screen.getByTestId('invite-password'), { target: { value: 'short' } })
  fireEvent.click(screen.getByTestId('invite-submit'))
  expect(await screen.findByTestId('invite-password-error')).toHaveTextContent('au moins 10')

  fireEvent.change(screen.getByTestId('invite-password'), { target: { value: 'long-enough-pw' } })
  fireEvent.click(screen.getByTestId('invite-submit'))

  expect(await screen.findByTestId('classes-empty')).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/workspace/org-a')
  expect(bodies.at(-1)).toEqual({ token: 'tok-123', first_name: 'Nouvelle', last_name: 'Prof', password: 'long-enough-pw' })
})

test('an existing professor joins, then signs in and comes back to the org', async () => {
  inviteBackend(() => json(200, { invite: link({ has_account: true }) }), { result: 'sign_in' })
  const { app } = renderApp('/invite#tok-9')

  expect(await screen.findByTestId('invite-existing')).toBeInTheDocument()
  expect(screen.queryByTestId('invite-password')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('invite-submit'))

  expect(await screen.findByTestId('login-form')).toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({ returnTo: '/workspace/org-a' })
})

test('a professor already signed in as the invited address joins on opening the link, with no click', async () => {
  const prof: Account = { ...PROFESSOR, email: 'New@Univ.test', active_org_id: 'org-a' }
  const { bodies } = inviteBackend(() => json(200, { invite: link({ has_account: true }) }), { result: 'sign_in', account: prof })
  const { app } = renderApp('/invite#tok-9')

  expect(await screen.findByTestId('classes-header')).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/workspace/org-a')
  expect(bodies).toEqual([{ token: 'tok-9', password: '' }])
})

test('the automatic join shows its error and keeps the button for a retry', async () => {
  const prof: Account = { ...PROFESSOR, email: 'new@univ.test', active_org_id: 'org-a' }
  let calls = 0
  fakeApi({
    account: prof,
    routes: {
      'POST /public/invites/lookup': () => json(200, { invite: link({ has_account: true }) }),
      'POST /public/invites/accept': () => (++calls === 1 ? apiError(409, 'account_disabled') : json(200, { result: 'sign_in', org_id: 'org-a' })),
      'GET /app/me/orgs': () => json(200, { orgs: [ORG_A] }),
    },
  })
  const { app } = renderApp('/invite#tok-9')

  expect(await screen.findByTestId('invite-accept-error')).toHaveTextContent('désactivé')
  expect(calls).toBe(1)
  fireEvent.click(screen.getByTestId('invite-submit'))
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-a'))
  expect(calls).toBe(2)
})

test('signed in as another account: sign out first, then join as the invited address', async () => {
  const other: Account = { ...PROFESSOR, email: 'someone.else@univ.test', active_org_id: 'org-a' }
  const { bodies } = inviteBackend(() => json(200, { invite: link({ has_account: true }) }), { result: 'sign_in', account: other })
  renderApp('/invite#tok-9')

  expect(await screen.findByTestId('invite-other-message')).toHaveTextContent('someone.else@univ.test')
  expect(screen.queryByTestId('invite-submit')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('invite-other-logout'))
  expect(await screen.findByTestId('invite-existing')).toBeInTheDocument()
  expect(bodies).toEqual([])
})

test.each([
  ['invite_expired', 410, 'a expiré'],
  ['invite_revoked', 410, 'annulée ou remplacée'],
  ['invite_used', 410, 'déjà été acceptée'],
  ['invite_not_found', 404, "n'est pas valide"],
])('an unusable link (%s) says why', async (code, status, text) => {
  inviteBackend(() => apiError(status, code))
  renderApp('/invite#tok')
  expect(await screen.findByTestId('invite-error')).toHaveTextContent(text)
})

test('a link without a token says it is not valid', async () => {
  inviteBackend(() => json(200, { invite: link() }))
  renderApp('/invite')
  expect(await screen.findByTestId('invite-error')).toHaveTextContent("n'est pas valide")
})

test('the page takes the invite language when the visitor has not chosen one', async () => {
  inviteBackend(() => json(200, { invite: link({ locale: 'ar' }) }))
  renderApp('/invite#tok')
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  expect(screen.getByTestId('invite-title')).toHaveTextContent('دعوة')
})

describe('workspace and org switcher', () => {
  function workspaceBackend(orgs: (typeof ORG_A)[], active: string | null) {
    const prof: Account = { ...PROFESSOR, active_org_id: active }
    const switches: string[] = []
    const api = fakeApi({
      account: prof,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs }),
        'POST /app/me/active-org': (init) => {
          const { org_id } = JSON.parse(String(init!.body)) as { org_id: string }
          if (!orgs.some((o) => o.id === org_id)) return apiError(404, 'not_found')
          switches.push(org_id)
          api.state.account = { ...prof, active_org_id: org_id }
          return json(200, { account: api.state.account })
        },
      },
    })
    return switches
  }

  test('one org: no switcher; the workspace opens on its classes', async () => {
    workspaceBackend([ORG_A], 'org-a')
    const { app, container } = renderApp('/workspace')
    expect(await screen.findByTestId('classes-header-description')).toHaveTextContent('UH2')
    expect(app.router.state.location.pathname).toBe('/workspace/org-a')
    // The org's name stays in the header, as a plain label (nothing to switch to).
    expect(screen.queryByTestId('prof-shell-topbar-org')).not.toBeInTheDocument()
    expect(await screen.findByTestId('prof-shell-topbar-org-label')).toHaveTextContent('UH2')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('two orgs: the switcher changes the active org through the URL', async () => {
    const switches = workspaceBackend([ORG_A, ORG_B], 'org-a')
    const { app } = renderApp('/workspace/org-a/courses')

    // Main's org button: the current org's name and a menu of the orgs, at the header's start.
    const button = await screen.findByTestId('prof-shell-topbar-org')
    expect(button).toHaveTextContent('UH2')
    expect(button).toHaveAccessibleName('Établissement : UH2')
    expect(screen.getByTestId('prof-shell-topbar-start')).toContainElement(button)
    expect(screen.getByTestId('prof-shell-topbar-actions')).not.toContainElement(button)
    fireEvent.click(button)
    expect(screen.getByTestId('prof-shell-topbar-org-option-org-a')).toHaveAttribute('aria-checked', 'true')
    expect(screen.getByTestId('prof-shell-topbar-org-option-org-b')).toHaveAttribute('aria-checked', 'false')
    fireEvent.click(screen.getByTestId('prof-shell-topbar-org-option-org-b'))
    await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-b'))
    expect(await screen.findByTestId('classes-header-description')).toHaveTextContent('UM5')
    expect(switches).toEqual(['org-b'])
  })

  test('a deep link into another of my orgs switches; a foreign org is not found', async () => {
    const switches = workspaceBackend([ORG_A, ORG_B], 'org-a')
    renderApp('/workspace/org-b')
    expect(await screen.findByTestId('classes-header-description')).toHaveTextContent('UM5')
    expect(switches).toEqual(['org-b'])

    workspaceBackend([ORG_A], 'org-a')
    renderApp('/workspace/org-x')
    expect(await screen.findByTestId('not-found-title')).toBeInTheDocument()
  })

  test('hovering a link to another org does not switch it', async () => {
    const switches = workspaceBackend([ORG_A, ORG_B], null)
    renderApp('/workspace')
    fireEvent.mouseEnter(await screen.findByTestId('workspace-pick-um5'))
    fireEvent.focus(screen.getByTestId('workspace-pick-um5'))
    await new Promise((r) => setTimeout(r, 100))
    expect(switches).toEqual([])
  })

  test('two orgs and none chosen: the professor picks one', async () => {
    const switches = workspaceBackend([ORG_A, ORG_B], null)
    renderApp('/workspace')
    fireEvent.click(await screen.findByTestId('workspace-pick-um5'))
    expect(await screen.findByTestId('classes-header-description')).toHaveTextContent('UM5')
    expect(switches).toEqual(['org-b'])
  })
})

test('invite: the Arabic name is optional and sent when given', async () => {
  const { bodies } = inviteBackend(() => json(200, { invite: link() }), { signsIn: { ...PROFESSOR, email: 'new@univ.test', active_org_id: 'org-a' } })
  renderApp('/invite#tok-123')
  fireEvent.change(await screen.findByTestId('invite-name-first'), { target: { value: 'Nouvelle' } })
  fireEvent.change(screen.getByTestId('invite-name-last'), { target: { value: 'Prof' } })
  expect(screen.getByTestId('invite-name-ar-first')).not.toBeRequired()
  fireEvent.change(screen.getByTestId('invite-name-ar-first'), { target: { value: 'أستاذة' } })
  fireEvent.change(screen.getByTestId('invite-name-ar-last'), { target: { value: 'جديدة' } })
  fireEvent.change(screen.getByTestId('invite-password'), { target: { value: 'long-enough-pw' } })
  fireEvent.click(screen.getByTestId('invite-submit'))
  await waitFor(() => expect(bodies).toHaveLength(1))
  expect(bodies[0]).toMatchObject({ first_name: 'Nouvelle', last_name: 'Prof', first_name_ar: 'أستاذة', last_name_ar: 'جديدة' })
})

test('invite: a Latin name with the wrong script is refused under its field', async () => {
  fakeApi({
    routes: {
      'POST /public/invites/lookup': () => json(200, { invite: link() }),
      'POST /public/invites/accept': () => apiError(400, 'first_name_not_latin'),
    },
  })
  renderApp('/invite#tok-123')
  fireEvent.change(await screen.findByTestId('invite-name-first'), { target: { value: 'أستاذة' } })
  fireEvent.change(screen.getByTestId('invite-name-last'), { target: { value: 'Prof' } })
  fireEvent.change(screen.getByTestId('invite-password'), { target: { value: 'long-enough-pw' } })
  fireEvent.click(screen.getByTestId('invite-submit'))
  expect(await screen.findByTestId('invite-name-first-error')).toHaveTextContent('lettres latines')
  expect(screen.queryByTestId('invite-accept-error')).not.toBeInTheDocument()
})

describe('open invitations in the workspace', () => {
  function backend() {
    const prof: Account = { ...PROFESSOR, active_org_id: 'org-a' }
    const accepted: string[] = []
    const switches: string[] = []
    let orgs = [ORG_A]
    let invites = [{ id: 'inv-1', org_id: 'org-b', org_name: 'UM5', expires_at: '2026-12-20T10:00:00Z' }]
    const api = fakeApi({
      account: prof,
      routes: {
        'GET /app/me/orgs': () => json(200, { orgs }),
        'GET /app/me/invites': () => json(200, { invites }),
        'POST /app/me/invites/inv-1/accept': () => {
          accepted.push('inv-1')
          orgs = [ORG_A, ORG_B]
          invites = []
          return json(200, { org_id: 'org-b' })
        },
        'POST /app/me/active-org': (init) => {
          const { org_id } = JSON.parse(String(init!.body)) as { org_id: string }
          switches.push(org_id)
          api.state.account = { ...prof, active_org_id: org_id }
          return json(200, { account: api.state.account })
        },
      },
    })
    return { accepted, switches }
  }

  test('an existing professor who did not join from the link joins from the banner and lands in the new org', async () => {
    const { accepted, switches } = backend()
    const { app, container } = renderApp('/workspace/org-a')

    expect(await screen.findByTestId('prof-shell-invites-inv-1-text')).toHaveTextContent('UM5')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
    fireEvent.click(screen.getByTestId('prof-shell-invites-inv-1-join'))

    await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-b'))
    expect(await screen.findByTestId('classes-header-description')).toHaveTextContent('UM5')
    expect(accepted).toEqual(['inv-1'])
    expect(switches).toEqual(['org-b'])
    await waitFor(() => expect(screen.queryByTestId('prof-shell-invites')).not.toBeInTheDocument())
  })

  test('no open invitation: no banner', async () => {
    fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a' }, routes: { 'GET /app/me/orgs': () => json(200, { orgs: [ORG_A] }) } })
    renderApp('/workspace/org-a')
    expect(await screen.findByTestId('classes-header-description')).toBeInTheDocument()
    expect(screen.queryByTestId('prof-shell-invites')).not.toBeInTheDocument()
  })
})
