import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Device } from '../auth/password-api'
import { describeAgent } from '../auth/password-api'
import { ADMIN, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const CHROME_MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36'
const FIREFOX_WIN = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:131.0) Gecko/20100101 Firefox/131.0'

test('forgot: the same confirmation whatever the address', async () => {
  const bodies: unknown[] = []
  fakeApi({
    routes: {
      'POST /public/password/forgot': (init) => {
        bodies.push(JSON.parse(String(init!.body)))
        return new Response(null, { status: 202 })
      },
    },
  })
  const { container } = renderApp('/forgot')
  fireEvent.change(await screen.findByTestId('forgot-email'), { target: { value: ' who@univ.test ' } })
  expectEveryElementHasTestId(container)
  fireEvent.click(screen.getByTestId('forgot-submit'))
  expect(await screen.findByTestId('forgot-sent')).toHaveTextContent('Si un compte existe')
  expect(bodies).toEqual([{ email: 'who@univ.test' }])
})

test('the login page links to the forgot page', async () => {
  fakeApi()
  renderApp('/login')
  fireEvent.click(await screen.findByTestId('login-forgot'))
  expect(await screen.findByTestId('forgot-form')).toBeInTheDocument()
})

test('reset: a new password, then back to login with a notice', async () => {
  const bodies: unknown[] = []
  fakeApi({
    routes: {
      'POST /public/password/reset': (init) => {
        bodies.push(JSON.parse(String(init!.body)))
        return new Response(null, { status: 204 })
      },
    },
  })
  window.history.replaceState(null, '', '/reset#tok-1')
  const { app } = renderApp('/reset#tok-1')
  fireEvent.change(await screen.findByTestId('reset-password'), { target: { value: 'brand-new-password' } })
  expect(window.location.hash).toBe('')
  fireEvent.change(screen.getByTestId('reset-confirm'), { target: { value: 'something-else' } })
  fireEvent.click(screen.getByTestId('reset-submit'))
  expect(await screen.findByTestId('reset-confirm-error')).toHaveTextContent('pas identiques')
  expect(bodies).toEqual([])

  fireEvent.change(screen.getByTestId('reset-confirm'), { target: { value: 'brand-new-password' } })
  fireEvent.click(screen.getByTestId('reset-submit'))
  expect(await screen.findByTestId('login-reset-done')).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/login')
  expect(bodies).toEqual([{ token: 'tok-1', password: 'brand-new-password' }])
})

test.each([
  ['reset_expired', 410, 'a expiré'],
  ['reset_used', 410, 'a déjà servi'],
  ['reset_not_found', 404, "n'est pas valide"],
])('reset: a spent link (%s) says why and offers a new one', async (code, status, text) => {
  fakeApi({ routes: { 'POST /public/password/reset': () => apiError(status, code) } })
  renderApp('/reset#tok')
  fireEvent.change(await screen.findByTestId('reset-password'), { target: { value: 'brand-new-password' } })
  fireEvent.change(screen.getByTestId('reset-confirm'), { target: { value: 'brand-new-password' } })
  fireEvent.click(screen.getByTestId('reset-submit'))
  expect(await screen.findByTestId('reset-error')).toHaveTextContent(text)
  expect(screen.getByTestId('reset-again')).toHaveAttribute('href', '/forgot')
})

test('describeAgent names the browser and system', () => {
  expect(describeAgent(CHROME_MAC)).toEqual({ browser: 'Chrome', os: 'macOS' })
  expect(describeAgent(FIREFOX_WIN)).toEqual({ browser: 'Firefox', os: 'Windows' })
  expect(describeAgent('')).toEqual({ browser: '', os: '' })
})

describe('account devices', () => {
  const now = new Date().toISOString()
  const DEVICES: Device[] = [
    { id: 'd1', current: true, user_agent: CHROME_MAC, ip: '192.0.2.1', created_at: now, last_used_at: now },
    { id: 'd2', current: false, user_agent: FIREFOX_WIN, ip: '2001:db8::1', created_at: now, last_used_at: now },
    { id: 'd3', current: false, user_agent: '', ip: '', created_at: now, last_used_at: now },
  ]

  function devicesBackend() {
    let devices = [...DEVICES]
    const calls: string[] = []
    fakeApi({
      account: ADMIN,
      routes: {
        'GET /app/me/sessions': () => json(200, { sessions: devices }),
        'DELETE /app/me/sessions/*': (_init, url) => {
          const id = url.pathname.split('/').pop()!
          calls.push(`delete ${id}`)
          devices = devices.filter((d) => d.id !== id)
          return new Response(null, { status: 204 })
        },
        'POST /app/me/sessions/revoke-others': () => {
          calls.push('others')
          const n = devices.filter((d) => !d.current).length
          devices = devices.filter((d) => d.current)
          return json(200, { revoked: n })
        },
      },
    })
    return calls
  }

  test('lists devices, marks this one, signs out one and then the others', async () => {
    const calls = devicesBackend()
    const { container } = renderApp('/account')

    expect(await screen.findByTestId('account-device-d1-name')).toHaveTextContent('Chrome · macOS')
    expect(screen.getByTestId('account-device-d1-current')).toHaveTextContent('Cet appareil')
    expect(screen.queryByTestId('account-device-d1-revoke')).not.toBeInTheDocument()
    expect(screen.getByTestId('account-device-d3-name')).toHaveTextContent('Appareil inconnu')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)

    fireEvent.click(screen.getByTestId('account-device-d2-revoke'))
    await waitFor(() => expect(screen.queryByTestId('account-device-d2')).not.toBeInTheDocument())

    fireEvent.click(screen.getByTestId('account-revoke-others'))
    const dialog = screen.getByTestId('account-revoke-confirm')
    expect(within(dialog).getByTestId('account-revoke-confirm-message')).toHaveTextContent('1 autre appareil sera déconnecté.')
    fireEvent.click(within(dialog).getByTestId('account-revoke-confirm-submit'))
    await waitFor(() => expect(screen.queryByTestId('account-device-d3')).not.toBeInTheDocument())
    expect(screen.getByTestId('account-revoke-others')).toBeDisabled()
    expect(calls).toEqual(['delete d2', 'others'])
  })

  test('the account entry of the header user menu opens the account page', async () => {
    devicesBackend()
    renderApp('/admin')
    fireEvent.click(await screen.findByTestId('admin-shell-topbar-user'))
    fireEvent.click(await screen.findByTestId('admin-shell-topbar-user-account'))
    expect(await screen.findByTestId('account-header-title')).toHaveTextContent('Mon compte')
  })
})
