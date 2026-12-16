import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { AccountLogins, LoginEmail, MyLogins } from '../admin/login-emails-api'
import type { Org } from '../admin/orgs-api'
import type { StudentHit } from '../admin/student-merge-api'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// Login emails (docs/specs/auth.md): the admin changes a student's primary
// address, sends reset links and manages login emails; the owner changes a
// login email's password or removes it, never the primary address.

const ORG: Org = {
  id: 'org-a',
  name: 'Université Hassan II',
  slug: 'uh2',
  timezone: 'Africa/Casablanca',
  locale_default: 'fr',
  upload_max_bytes: null,
  upload_types: null,
  grade_email_enabled: true,
  public_surveys_enabled: true,
  logo_file_id: null,
  archived_at: null,
  created_at: '2026-10-30T08:00:00Z',
}

const AMINA: StudentHit = {
  id: 's1',
  display_name: 'Amina',
  email: 'amina@etu.test',
  status: 'active',
  institutional_id: null,
  created_at: '2026-09-01T08:00:00Z',
  last_seen_at: null,
  classes: 1,
}

const email = (over: Partial<LoginEmail> & Pick<LoginEmail, 'id' | 'email'>): LoginEmail => ({
  verified: false,
  has_password: false,
  created_at: '2026-12-01T08:00:00Z',
  verified_at: null,
  pending: false,
  ...over,
})

function adminBackend({ google = false } = {}) {
  const state: AccountLogins = {
    account: { id: 's1', kind: 'student', org_id: 'org-a', email: AMINA.email, email_verified: true, status: 'active', google_linked: google, has_password: true },
    emails: [email({ id: 'e1', email: 'amina.perso@mail.test', verified: true, has_password: true })],
  }
  const bodies: unknown[] = []
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/orgs/*': () => json(200, { org: ORG }),
      'GET /app/admin/orgs/*/students': () => json(200, { students: [AMINA] }),
      'GET /app/admin/accounts/*/logins': () => json(200, state),
      'PUT /app/admin/accounts/*/email': (init) => {
        const b = JSON.parse(String(init?.body)) as { email: string }
        bodies.push(b)
        if (b.email === 'taken@etu.test') return apiError(409, 'email_taken')
        state.account = { ...state.account, email: b.email }
        return json(200, state)
      },
      'POST /app/admin/accounts/*/password-reset': () => new Response(null, { status: 202 }),
      'POST /app/admin/accounts/*/emails': (init) => {
        const b = JSON.parse(String(init?.body)) as { email: string }
        bodies.push(b)
        state.emails = [...state.emails, email({ id: 'e2', email: b.email })]
        return json(201, state)
      },
      'DELETE /app/admin/accounts/*/emails/*': (_i, url) => {
        state.emails = state.emails.filter((e) => e.id !== url.pathname.split('/').pop())
        return json(200, state)
      },
      'POST /app/admin/accounts/*/emails/*/password-reset': () => new Response(null, { status: 202 }),
    },
  })
  return { api, bodies, state }
}

async function openAmina() {
  const r = renderApp('/admin/orgs/org-a/student-logins')
  fireEvent.change(await screen.findByTestId('student-logins-query'), { target: { value: 'amina' } })
  fireEvent.click(screen.getByTestId('student-logins-submit'))
  fireEvent.click(await screen.findByTestId('student-logins-pick-s1'))
  await screen.findByTestId('student-logins-card-primary-email')
  return r
}

test("the admin changes a student's primary address, sends links, adds and removes a login email", async () => {
  const { api, bodies } = adminBackend()
  const { container } = await openAmina()
  expect(screen.getByTestId('student-logins-card-primary-email')).toHaveTextContent('amina@etu.test')
  expect(screen.getByTestId('student-logins-card-email-e1-status')).toHaveTextContent('Active')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  // A taken address is refused with its message; then the change goes through with a reset link.
  fireEvent.click(screen.getByTestId('student-logins-card-change'))
  const modal = await screen.findByTestId('student-logins-card-change-modal')
  fireEvent.change(within(modal).getByTestId('student-logins-card-change-modal-email'), { target: { value: 'taken@etu.test' } })
  fireEvent.click(screen.getByTestId('student-logins-card-change-modal-submit'))
  expect(await screen.findByTestId('student-logins-card-change-modal-error')).toHaveTextContent('déjà utilisée')
  fireEvent.change(within(modal).getByTestId('student-logins-card-change-modal-email'), { target: { value: 'amina.new@etu.test' } })
  fireEvent.click(screen.getByTestId('student-logins-card-change-modal-submit'))
  await waitFor(() => expect(screen.getByTestId('student-logins-card-primary-email')).toHaveTextContent('amina.new@etu.test'))
  expect(bodies.at(-1)).toEqual({ email: 'amina.new@etu.test', send_reset: true })

  fireEvent.click(screen.getByTestId('student-logins-card-reset'))
  await waitFor(() => expect(api.calls('POST /app/admin/accounts/s1/password-reset')).toHaveLength(1))

  fireEvent.change(screen.getByTestId('student-logins-card-add-email'), { target: { value: ' second@mail.test ' } })
  fireEvent.click(screen.getByTestId('student-logins-card-add-submit'))
  expect(await screen.findByTestId('student-logins-card-email-e2-status')).toHaveTextContent('Mot de passe à définir')
  expect(bodies.at(-1)).toEqual({ email: 'second@mail.test' })
  fireEvent.click(screen.getByTestId('student-logins-card-email-e2-link'))
  await waitFor(() => expect(api.calls('POST /app/admin/accounts/s1/emails/e2/password-reset')).toHaveLength(1))

  fireEvent.click(screen.getByTestId('student-logins-card-email-e1-remove'))
  fireEvent.click(await screen.findByTestId('student-logins-card-remove-confirm-submit'))
  await waitFor(() => expect(screen.queryByTestId('student-logins-card-email-e1')).not.toBeInTheDocument())
})

test('a Google account cannot have its primary address changed or reset', async () => {
  adminBackend({ google: true })
  await openAmina()
  expect(screen.getByTestId('student-logins-card-google')).toBeInTheDocument()
  expect(screen.getByTestId('student-logins-card-change')).toBeDisabled()
  expect(screen.getByTestId('student-logins-card-reset')).toBeDisabled()
  // A login email can still be added.
  expect(screen.getByTestId('student-logins-card-add-email')).toBeEnabled()
})

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }

test('the account page lists the login emails: the password changes, one is removed, the primary stays', async () => {
  const mine: MyLogins = {
    primary: 'amina@etu.test',
    google_linked: false,
    emails: [email({ id: 'e1', email: 'amina.perso@mail.test', verified: true, has_password: true }), email({ id: 'e2', email: 'other@mail.test' })],
  }
  const bodies: unknown[] = []
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/emails': () => json(200, mine),
      'POST /app/me/emails/*/password': (init) => {
        const b = JSON.parse(String(init?.body)) as { current_password: string }
        bodies.push(b)
        return b.current_password === 'wrong-one' ? apiError(403, 'wrong_password') : json(200, { sessions_ended: 0 })
      },
      'DELETE /app/me/emails/*': (_i, url) => {
        mine.emails = mine.emails.filter((e) => e.id !== url.pathname.split('/').pop())
        return new Response(null, { status: 204 })
      },
    },
  })
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('account-logins-primary-email')).toHaveTextContent('amina@etu.test')
  expect(screen.queryByTestId('account-logins-primary-remove')).toBeNull()
  expect(screen.getByTestId('account-logins-e2-pending')).toBeInTheDocument()
  expect(screen.queryByTestId('account-logins-e2-password')).toBeNull()
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('account-logins-e1-password'))
  fireEvent.change(await screen.findByTestId('account-logins-password-current'), { target: { value: 'wrong-one' } })
  fireEvent.change(screen.getByTestId('account-logins-password-new'), { target: { value: 'a-new-password-1' } })
  fireEvent.click(screen.getByTestId('account-logins-password-submit'))
  expect(await screen.findByTestId('account-logins-password-error')).toHaveTextContent('incorrect')
  fireEvent.change(screen.getByTestId('account-logins-password-current'), { target: { value: 'right-one-1' } })
  fireEvent.click(screen.getByTestId('account-logins-password-submit'))
  await waitFor(() => expect(screen.queryByTestId('account-logins-password-form')).not.toBeInTheDocument())
  expect(bodies.at(-1)).toEqual({ current_password: 'right-one-1', new_password: 'a-new-password-1' })

  fireEvent.click(screen.getByTestId('account-logins-e2-remove'))
  fireEvent.click(await screen.findByTestId('account-logins-remove-confirm-submit'))
  await waitFor(() => expect(screen.queryByTestId('account-logins-e2')).not.toBeInTheDocument())
  expect(api.calls('DELETE /app/me/emails/e2')).toHaveLength(1)
})

test('an address from an official list waits for the student: accept, or refuse', async () => {
  const mine: MyLogins = {
    primary: 'amina@etu.test',
    google_linked: false,
    emails: [email({ id: 'e3', email: 'amina@uh2.ac.ma', pending: true }), email({ id: 'e4', email: 'amina2@uh2.ac.ma', pending: true })],
  }
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/emails': () => json(200, mine),
      'POST /app/me/emails/*/accept': (_i, url) => {
        const id = url.pathname.split('/').at(-2)
        mine.emails = mine.emails.map((e) => (e.id === id ? { ...e, pending: false } : e))
        return new Response(null, { status: 204 })
      },
      'DELETE /app/me/emails/*': (_i, url) => {
        mine.emails = mine.emails.filter((e) => e.id !== url.pathname.split('/').pop())
        return new Response(null, { status: 204 })
      },
    },
  })
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('account-logins-e3-proposed')).toBeInTheDocument()
  expect(screen.queryByTestId('account-logins-e3-pending')).toBeNull()
  expect(screen.getByTestId('account-logins-e4-remove')).toHaveTextContent('Refuser')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('account-logins-e3-accept'))
  await waitFor(() => expect(screen.queryByTestId('account-logins-e3-proposed')).not.toBeInTheDocument())
  expect(api.calls('POST /app/me/emails/e3/accept')).toHaveLength(1)
  expect(screen.getByTestId('account-logins-e3-pending')).toBeInTheDocument()
  expect(screen.queryByTestId('account-logins-e3-accept')).toBeNull()

  fireEvent.click(screen.getByTestId('account-logins-e4-remove'))
  fireEvent.click(await screen.findByTestId('account-logins-remove-confirm-submit'))
  await waitFor(() => expect(screen.queryByTestId('account-logins-e4')).not.toBeInTheDocument())
  expect(api.calls('DELETE /app/me/emails/e4')).toHaveLength(1)
})

test('without login emails the account page shows no section', async () => {
  fakeApi({ account: STUDENT, routes: { 'GET /app/me/emails': () => json(200, { primary: STUDENT.email, google_linked: false, emails: [] }) } })
  renderApp('/account')
  await screen.findByTestId('account-security')
  await new Promise((r) => setTimeout(r, 20))
  expect(screen.queryByTestId('account-logins')).toBeNull()
})
