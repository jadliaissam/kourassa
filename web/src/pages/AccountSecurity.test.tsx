import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { THEME_STORAGE_KEY } from '../theme'

// Account and security (M1-T07b): the language and theme follow the account
// (applied at sign-in, saved on change), and the password change.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }

afterEach(() => {
  document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
  localStorage.removeItem(THEME_STORAGE_KEY)
  document.documentElement.classList.remove('dark')
})

test("the sign-in applies the account's language and theme, and saves nothing back", async () => {
  const saved = { locale: 'ar', theme: 'dark' } as const
  const api = fakeApi({
    routes: {
      'POST /app/auth/login': () => {
        api.state.account = { ...PROFESSOR, active_org_id: 'org-a', ...saved }
        return json(200, { account: api.state.account })
      },
    },
  })
  renderApp('/login')
  fireEvent.change(await screen.findByTestId('login-email'), { target: { value: 'prof@example.com' } })
  fireEvent.change(screen.getByTestId('login-password'), { target: { value: 'secret-password' } })
  fireEvent.click(screen.getByTestId('login-submit'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  expect(document.documentElement).toHaveClass('dark')
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
  await new Promise((r) => setTimeout(r, 20))
  expect(api.calls('PUT /app/me/preferences')).toHaveLength(0)
})

test('a language or theme picked while signed in is saved on the account', async () => {
  const bodies: unknown[] = []
  const api = fakeApi({
    account: { ...PROFESSOR, active_org_id: 'org-a' },
    routes: {
      'PUT /app/me/preferences': (init) => {
        const b = JSON.parse(String(init?.body)) as Partial<Account>
        bodies.push(b)
        api.state.account = { ...api.state.account!, ...b }
        return json(200, { account: api.state.account })
      },
    },
  })
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-shell-topbar-language'))
  await waitFor(() => expect(bodies).toEqual([{ locale: 'ar', theme: 'system' }]))
  fireEvent.click(screen.getByTestId('account-shell-topbar-theme'))
  fireEvent.click(screen.getByTestId('account-shell-topbar-theme-dark'))
  await waitFor(() => expect(bodies).toEqual([{ locale: 'ar', theme: 'system' }, { locale: 'ar', theme: 'dark' }]))
})

test('an impersonation neither applies nor saves the account preferences', async () => {
  const api = fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a', locale: 'ar', impersonator_id: 'admin-1' } })
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-shell-topbar-language'))
  await new Promise((r) => setTimeout(r, 20))
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(api.calls('PUT /app/me/preferences')).toHaveLength(0)
})

test('the password change: rules, a wrong current password, then success signs the other devices out', async () => {
  const answers = [() => apiError(403, 'wrong_password'), () => json(200, { sessions_ended: 2 })]
  let n = 0
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/profile': () => json(200, { profile: { display_name: 'Amina', phone: '', photo_url: null, institutional_id: '', institutional_id_confirmed: false, institutional_email: null, pending_email: null, pending_review: null } }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'POST /app/me/password': () => answers[n++]!(),
    },
  })
  const { container } = renderApp('/account')
  const submit = await screen.findByTestId('account-password-submit')
  expect(submit).toBeDisabled()
  fireEvent.change(screen.getByTestId('account-password-current'), { target: { value: 'old-password-1' } })
  fireEvent.change(screen.getByTestId('account-password-new'), { target: { value: 'short' } })
  expect(screen.getByTestId('account-password-new-error')).toHaveTextContent('trop court')
  fireEvent.change(screen.getByTestId('account-password-new'), { target: { value: 'new-password-1' } })
  fireEvent.change(screen.getByTestId('account-password-confirm'), { target: { value: 'new-password-2' } })
  expect(screen.getByTestId('account-password-confirm-error')).toHaveTextContent('ne correspondent pas')
  expect(submit).toBeDisabled()
  fireEvent.change(screen.getByTestId('account-password-confirm'), { target: { value: 'new-password-1' } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(submit)
  expect(await screen.findByTestId('account-password-error')).toHaveTextContent('actuel est incorrect')
  const sessionsBefore = api.calls('GET /app/me/sessions').length
  fireEvent.click(submit)
  expect(await screen.findByText('Mot de passe changé ; 2 autres appareils ont été déconnectés.')).toBeInTheDocument()
  expect(screen.getByTestId('account-password-current')).toHaveValue('')
  await waitFor(() => expect(api.calls('GET /app/me/sessions').length).toBeGreaterThan(sessionsBefore))
  expect(JSON.parse(String(api.calls('POST /app/me/password')[1]![1]!.body))).toEqual({ current_password: 'old-password-1', new_password: 'new-password-1' })
})
