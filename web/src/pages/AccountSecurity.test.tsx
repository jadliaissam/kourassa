import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { THEME_STORAGE_KEY } from '../theme'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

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
        api.state.account = { ...PROFESSOR, active_org_id: 'org-a', ...saved, prefs_saved: true }
        return json(200, { account: api.state.account })
      },
    },
  })
  renderApp('/login', { strict: true })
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
    account: { ...PROFESSOR, active_org_id: 'org-a', prefs_saved: true },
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
  await waitFor(() => expect(bodies).toEqual([{ locale: 'ar' }]))
  fireEvent.click(screen.getByTestId('account-shell-topbar-theme'))
  fireEvent.click(screen.getByTestId('account-shell-topbar-theme-dark'))
  await waitFor(() => expect(bodies).toEqual([{ locale: 'ar' }, { theme: 'dark' }]))
})

test('an account that never saved takes this device\'s choice and saves it', async () => {
  localStorage.setItem(THEME_STORAGE_KEY, 'dark')
  document.cookie = 'kourassa-locale=ar; Path=/'
  const bodies: unknown[] = []
  fakeApi({
    account: { ...PROFESSOR, active_org_id: 'org-a', prefs_saved: false },
    routes: { 'PUT /app/me/preferences': (init) => (bodies.push(JSON.parse(String(init?.body))), json(200, { account: { ...PROFESSOR, locale: 'ar', theme: 'dark', prefs_saved: true } })) },
  })
  renderApp('/account')
  await waitFor(() => expect(bodies).toEqual([{ locale: 'ar', theme: 'dark' }]))
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
})

test('a newer choice from another device applies here and is not overwritten', async () => {
  const api = fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a', prefs_saved: true } })
  const { app } = renderApp('/account')
  await screen.findByTestId('account-shell-topbar-language')
  // The phone saved Arabic; this tab refetches the account.
  api.state.account = { ...api.state.account!, locale: 'ar' }
  await app.queryClient.invalidateQueries({ queryKey: ['me'] })
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  await new Promise((r) => setTimeout(r, 20))
  expect(api.calls('PUT /app/me/preferences')).toHaveLength(0)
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
  const answers = [() => apiError(403, 'wrong_password'), () => json(200, { sessions_ended: 2 }), () => json(200, { sessions_ended: 0 })]
  let n = 0
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/profile': () => json(200, { profile: { display_name: 'Amina', email: 'amina@etu.test', phone: '', photo_url: null, institutional_id: '', institutional_id_confirmed: false, institutional_email: null, pending_email: null, pending_review: null } }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'POST /app/me/password': () => answers[n++]!(),
    },
  })
  const { container } = renderApp('/account')
  const submit = await screen.findByTestId('account-password-submit')
  // The button stays enabled (M8-T07, forms/forms §4): a submit with nothing typed
  // shows the errors and focuses the first invalid field, whose error is then read.
  expect(submit).toBeEnabled()
  fireEvent.click(submit)
  expect(screen.getByTestId('account-password-current')).toHaveFocus()
  expect(screen.getByTestId('account-password-current')).toHaveAttribute('aria-invalid', 'true')
  expect(screen.getByTestId('account-password-current-error')).toHaveTextContent('mot de passe actuel')
  expect(screen.getByTestId('account-password-new-error')).toHaveTextContent('trop court')
  expect(screen.getByTestId('account-password-current-error')).not.toHaveAttribute('role')
  expect(api.calls('POST /app/me/password')).toHaveLength(0)
  // Typing fixes an error at once.
  fireEvent.change(screen.getByTestId('account-password-current'), { target: { value: 'old-password-1' } })
  expect(screen.queryByTestId('account-password-current-error')).not.toBeInTheDocument()
  // Still flagged by the submit, the new password keeps its error until fixed.
  fireEvent.change(screen.getByTestId('account-password-new'), { target: { value: 'short' } })
  expect(screen.getByTestId('account-password-new-error')).toHaveTextContent('trop court')
  fireEvent.change(screen.getByTestId('account-password-new'), { target: { value: 'new-password-1' } })
  expect(screen.queryByTestId('account-password-new-error')).not.toBeInTheDocument()
  // One new-password field, no confirmation (M8-T08).
  expect(screen.queryByTestId('account-password-confirm')).not.toBeInTheDocument()
  expect(screen.getByTestId('account-password-new')).toHaveAttribute('autocomplete', 'new-password')
  expect(screen.getByTestId('account-password-current')).toHaveAttribute('autocomplete', 'current-password')
  // A new error waits for the field to be left, not each keystroke.
  fireEvent.change(screen.getByTestId('account-password-current'), { target: { value: '' } })
  expect(screen.queryByTestId('account-password-current-error')).not.toBeInTheDocument()
  fireEvent.blur(screen.getByTestId('account-password-current'))
  expect(screen.queryByTestId('account-password-current-error')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('account-password-new'), { target: { value: 'short' } })
  expect(screen.queryByTestId('account-password-new-error')).not.toBeInTheDocument()
  fireEvent.blur(screen.getByTestId('account-password-new'))
  expect(screen.getByTestId('account-password-new-error')).toHaveTextContent('trop court')
  // Submitted with wrong fields: focus goes to the first, nothing is sent.
  fireEvent.change(screen.getByTestId('account-password-current'), { target: { value: 'old-password-1' } })
  screen.getByTestId('account-password-current').focus()
  fireEvent.click(submit)
  expect(screen.getByTestId('account-password-new')).toHaveFocus()
  expect(api.calls('POST /app/me/password')).toHaveLength(0)
  fireEvent.change(screen.getByTestId('account-password-new'), { target: { value: 'new-password-1' } })
  expect(screen.queryByTestId('account-password-new-error')).not.toBeInTheDocument()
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
  // Alone on this device: no count.
  for (const [id, v] of [['current', 'new-password-1'], ['new', 'new-password-2']]) {
    fireEvent.change(screen.getByTestId(`account-password-${id}`), { target: { value: v } })
  }
  fireEvent.click(screen.getByTestId('account-password-submit'))
  expect(await screen.findByText('Mot de passe changé.')).toBeInTheDocument()
})

test('no password section during an impersonation', async () => {
  fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a', impersonator_id: 'admin-1' } })
  renderApp('/account')
  await screen.findByTestId('account-devices')
  expect(screen.queryByTestId('account-password')).not.toBeInTheDocument()
})

test('quick changes with slow answers: an older answer never brings back older values', async () => {
  // Answers held until released, as on a slow network.
  const held: { body: Partial<Account>; release: () => void }[] = []
  let saved: Account = { ...PROFESSOR, active_org_id: 'org-a', prefs_saved: true }
  fakeApi({
    account: saved,
    routes: {
      'PUT /app/me/preferences': (init) =>
        new Promise<Response>((resolve) => {
          const body = JSON.parse(String(init?.body)) as Partial<Account>
          saved = { ...saved, ...body }
          const answer = { ...saved }
          held.push({ body, release: () => resolve(json(200, { account: answer })) })
        }),
    },
  })
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-shell-topbar-theme'))
  fireEvent.click(screen.getByTestId('account-shell-topbar-theme-dark'))
  await waitFor(() => expect(held).toHaveLength(1))
  fireEvent.click(screen.getByTestId('account-shell-topbar-theme'))
  fireEvent.click(screen.getByTestId('account-shell-topbar-theme-system'))
  await waitFor(() => expect(held).toHaveLength(2))
  fireEvent.click(screen.getByTestId('account-shell-topbar-language'))
  await waitFor(() => expect(held).toHaveLength(3))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  // The first (oldest) answer lands: nothing goes back.
  held[0]!.release()
  await new Promise((r) => setTimeout(r, 20))
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('system')
  held[1]!.release()
  held[2]!.release()
  await new Promise((r) => setTimeout(r, 20))
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('system')
  expect(held.map((h) => h.body)).toEqual([{ theme: 'dark' }, { theme: 'system' }, { locale: 'ar' }])
})

test('a professor renames themselves in the profile section; the strength shows the length', async () => {
  const bodies: unknown[] = []
  const api = fakeApi({
    account: { ...PROFESSOR, active_org_id: 'org-a', display_name: 'H. Alaoui' },
    routes: {
      'PUT /app/me/name': (init) => {
        const b = JSON.parse(String(init?.body)) as Partial<Account>
        bodies.push(b)
        api.state.account = { ...api.state.account!, ...b }
        return json(200, { account: api.state.account })
      },
    },
  })
  renderApp('/account')
  const first = await screen.findByTestId('account-profile-name-first')
  const last = screen.getByTestId('account-profile-name-last')
  expect(screen.getByTestId('account-nav-profil')).toHaveAttribute('href', '#profil')
  // The stored full name has no parts yet: it is split for the holder to check.
  expect(first).toHaveValue('H.')
  expect(last).toHaveValue('Alaoui')
  expect(screen.getByTestId('account-profile-name-guessed')).toBeInTheDocument()
  fireEvent.change(first, { target: { value: '  ' } })
  fireEvent.submit(screen.getByTestId('account-profile-name-form'))
  expect(await screen.findByTestId('account-profile-name-required')).toBeInTheDocument()
  fireEvent.change(first, { target: { value: 'Hind' } })
  fireEvent.click(screen.getByTestId('account-profile-name-save'))
  await waitFor(() => expect(bodies).toEqual([{ first_name: 'Hind', last_name: 'Alaoui', first_name_ar: '', last_name_ar: '' }]))
  fireEvent.change(await screen.findByTestId('account-password-new'), { target: { value: 'abcdef' } })
  expect(screen.getByTestId('account-password-strength-text')).toHaveTextContent('6 / 10')
})
