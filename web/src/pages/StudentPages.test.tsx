import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const CLASS = { class_title: 'L3 Info', org_name: 'UH2', professor_name: 'Nadia Prof' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: false }

test('an anonymous visitor on a join link sees the class and can create an account, then verify with the code', async () => {
  let me: Account | null = null
  const { calls, state } = fakeApi({
    account: null,
    routes: {
      'POST /public/classes/lookup': () => json(200, { class: CLASS }),
      'POST /public/students/signup': () => {
        me = { ...STUDENT }
        state.account = me
        return json(201, { account: me })
      },
      'POST /app/me/email/verify': (init) =>
        JSON.parse(String(init!.body)).code === '123456' ? json(200, { account: { ...me!, email_verified: true } }) : apiError(400, 'wrong_code'),
    },
  })
  const { container } = renderApp('/join?code=ABCD2345')
  expect(await screen.findByTestId('join-class-title')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('join-class-meta')).toHaveTextContent('Nadia Prof · UH2')
  expect(screen.getByTestId('join-login')).toHaveAttribute('href', '/login?returnTo=%2Fjoin%3Fcode%3DABCD2345')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('join-signup'))
  await screen.findByTestId('signup-form')
  // Autofill (forms/autofill-sign-up-form, M8-T08): the email is the password manager's username.
  expect(screen.getByTestId('signup-name-first')).toHaveAttribute('autocomplete', 'given-name')
  expect(screen.getByTestId('signup-name-last')).toHaveAttribute('autocomplete', 'family-name')
  expect(screen.getByTestId('signup-email')).toHaveAttribute('autocomplete', 'username')
  expect(screen.getByTestId('signup-email')).toHaveAttribute('type', 'email')
  expect(screen.getByTestId('signup-email')).toHaveAttribute('spellcheck', 'false')
  expect(screen.getByTestId('signup-password')).toHaveAttribute('autocomplete', 'new-password')
  expect(screen.getByTestId('signup-password-toggle')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('signup-name-first'), { target: { value: ' Amina ' } })
  fireEvent.change(screen.getByTestId('signup-name-last'), { target: { value: ' Benali ' } })
  fireEvent.change(screen.getByTestId('signup-email'), { target: { value: 'amina@etu.test' } })
  fireEvent.change(screen.getByTestId('signup-password'), { target: { value: 'a long password' } })
  fireEvent.click(screen.getByTestId('signup-submit'))
  expect(await screen.findByTestId('verify-form')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /public/students/signup')[0]![1]!.body))).toEqual({
    code: 'ABCD2345', first_name: 'Amina', last_name: 'Benali', email: 'amina@etu.test', password: 'a long password', locale: 'fr',
  })
  expect(screen.getByTestId('verify-subtitle')).toHaveTextContent('amina@etu.test')

  fireEvent.change(screen.getByTestId('verify-code'), { target: { value: '000000' } })
  fireEvent.click(screen.getByTestId('verify-submit'))
  expect(await screen.findByTestId('verify-error')).toHaveTextContent('Ce n’est pas le code envoyé.')
  fireEvent.change(screen.getByTestId('verify-code'), { target: { value: '123456' } })
  fireEvent.click(screen.getByTestId('verify-submit'))
  // Back on the join page, verified: the join itself.
  expect(await screen.findByTestId('join-submit')).toBeInTheDocument()
})

test('signup errors: a taken address, an invalid code', async () => {
  fakeApi({
    account: null,
    routes: {
      'POST /public/classes/lookup': (init) => (JSON.parse(String(init!.body)).code === 'ABCD2345' ? json(200, { class: CLASS }) : apiError(404, 'invalid_code')),
      'POST /public/students/signup': () => apiError(409, 'email_taken'),
    },
  })
  const { unmount } = renderApp('/signup?code=ABCD2345')
  fireEvent.change(await screen.findByTestId('signup-name-first'), { target: { value: 'A' } })
  fireEvent.change(screen.getByTestId('signup-name-last'), { target: { value: 'B' } })
  fireEvent.change(screen.getByTestId('signup-email'), { target: { value: 'a@etu.test' } })
  fireEvent.change(screen.getByTestId('signup-password'), { target: { value: 'a long password' } })
  fireEvent.click(screen.getByTestId('signup-submit'))
  expect(await screen.findByTestId('signup-error')).toHaveTextContent('connectez-vous')
  unmount()
  renderApp('/signup?code=WXYZ6789')
  expect(await screen.findByTestId('signup-invalid')).toHaveTextContent('ne correspond à aucune classe')
})

test('the emailed link verifies without a session', async () => {
  const { calls } = fakeApi({ account: null, routes: { 'POST /public/email/verify': () => new Response(null, { status: 204 }) } })
  renderApp('/verify-email#tok123')
  expect(await screen.findByTestId('verify-link-done')).toHaveTextContent('Votre adresse est confirmée.')
  expect(JSON.parse(String(calls('POST /public/email/verify')[0]![1]!.body))).toEqual({ token: 'tok123' })
  expect(screen.getByTestId('verify-continue')).toHaveAttribute('href', '/login')
})

test('a resend too soon is explained', async () => {
  fakeApi({ account: STUDENT, routes: { 'POST /app/me/email/resend': () => apiError(429, 'rate_limited') } })
  renderApp('/verify-email')
  fireEvent.click(await screen.findByTestId('verify-resend'))
  expect(await screen.findByTestId('verify-resend-error')).toHaveTextContent('attendez une minute')
})

test('an unverified student is reminded on the home page', async () => {
  fakeApi({ account: STUDENT })
  renderApp('/home')
  expect(await screen.findByTestId('home-verify')).toBeInTheDocument()
  expect(screen.getByTestId('home-verify-link')).toHaveAttribute('href', '/verify-email')
})

const VERIFIED: Account = { ...STUDENT, email_verified: true }

test('a verified student joins: pending, then approved live on the home page', async () => {
  let status: 'pending' | 'active' = 'pending'
  const mine = () => ({ member_id: 'm1', class_id: 'k', title: 'L3 Info', professor_name: 'Nadia Prof', status, joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' })
  const { calls } = fakeApi({
    account: VERIFIED,
    routes: {
      'POST /public/classes/lookup': () => json(200, { class: CLASS }),
      'POST /app/join': () => json(200, { class: mine() }),
      'GET /app/me/classes': () => json(200, { classes: [mine()] }),
    },
  })
  const { container, sockets } = renderApp('/join?code=ABCD2345')
  fireEvent.click(await screen.findByTestId('join-submit'))
  expect(await screen.findByTestId('join-status')).toHaveTextContent('Nadia Prof doit la valider')
  expect(JSON.parse(String(calls('POST /app/join')[0]![1]!.body))).toEqual({ code: 'ABCD2345' })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('join-home'))
  expect(await screen.findByTestId('home-class-status-k')).toHaveTextContent('En attente')
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:s1']))
  status = 'active'
  act(() => sockets.last.receive({ type: 'membership.changed', topic: 'user:s1', seq: 1, data: { class: 'k', status: 'active' } }))
  await waitFor(() => expect(screen.getByTestId('home-class-status-k')).toHaveTextContent('Inscrit'))
})

test('join refusals are explained: another institution, a read-only class, a removed member', async () => {
  let code = 'other_org'
  fakeApi({
    account: VERIFIED,
    routes: {
      'POST /public/classes/lookup': () => json(200, { class: CLASS }),
      'POST /app/join': () => apiError(409, code),
    },
  })
  for (const [c, text] of [['other_org', 'autre établissement'], ['class_read_only', 'n’accepte plus'], ['member_removed', 'vous a retiré']] as const) {
    code = c
    const { unmount } = renderApp('/join?code=ABCD2345')
    fireEvent.click(await screen.findByTestId('join-submit'))
    expect(await screen.findByTestId('join-error')).toHaveTextContent(text.replace('’', "'"))
    unmount()
  }
})

test('without a code: the student types one; a professor cannot join', async () => {
  fakeApi({ account: VERIFIED, routes: { 'POST /public/classes/lookup': () => json(200, { class: CLASS }), 'GET /app/me/classes': () => json(200, { classes: [] }) } })
  const { unmount } = renderApp('/home')
  expect(await screen.findByTestId('home-classes-empty-title')).toHaveTextContent('Aucune classe')
  fireEvent.click(screen.getByTestId('home-join'))
  // Too short, once left: the error shows; a submit focuses the field (M8-T07).
  fireEvent.change(await screen.findByTestId('join-code-input'), { target: { value: 'abcd' } })
  expect(screen.queryByTestId('join-code-input-error')).not.toBeInTheDocument()
  fireEvent.blur(screen.getByTestId('join-code-input'))
  expect(screen.getByTestId('join-code-input-error')).toHaveTextContent('8 lettres ou chiffres')
  fireEvent.click(screen.getByTestId('join-code-submit'))
  expect(screen.getByTestId('join-code-input')).toHaveFocus()
  expect(screen.getByTestId('join-code-form')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('join-code-input'), { target: { value: 'abcd-2345' } })
  expect(screen.queryByTestId('join-code-input-error')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('join-code-submit'))
  expect(await screen.findByTestId('join-submit')).toBeInTheDocument()
  expect(screen.getByTestId('join-code')).toHaveTextContent('ABCD2345')
  unmount()
  fakeApi({ account: PROFESSOR, routes: { 'POST /public/classes/lookup': () => json(200, { class: CLASS }) } })
  renderApp('/join?code=ABCD2345')
  expect(await screen.findByTestId('join-not-student')).toBeInTheDocument()
})

test('signup: the Arabic name is optional (left out when empty)', async () => {
  const bodies: Record<string, unknown>[] = []
  const { state } = fakeApi({
    account: null,
    routes: {
      'POST /public/classes/lookup': () => json(200, { class: CLASS }),
      'POST /public/students/signup': (init) => {
        bodies.push(JSON.parse(String(init!.body)))
        state.account = { ...STUDENT }
        return json(201, { account: STUDENT })
      },
    },
  })
  renderApp('/signup?code=ABCD2345')
  fireEvent.change(await screen.findByTestId('signup-name-first'), { target: { value: 'Amina' } })
  fireEvent.change(screen.getByTestId('signup-name-last'), { target: { value: 'Benali' } })
  expect(screen.getByTestId('signup-name-first')).toBeRequired()
  expect(screen.getByTestId('signup-name-ar-first')).not.toBeRequired()
  expect(screen.getByTestId('signup-name-ar-last')).not.toBeRequired()
  fireEvent.change(screen.getByTestId('signup-email'), { target: { value: 'a@etu.test' } })
  fireEvent.change(screen.getByTestId('signup-password'), { target: { value: 'a long password' } })
  fireEvent.click(screen.getByTestId('signup-submit'))
  await waitFor(() => expect(bodies).toHaveLength(1))
  expect(bodies[0]).not.toHaveProperty('first_name_ar')
  expect(bodies[0]).not.toHaveProperty('last_name_ar')
})

test('signup: per-script name errors show under their field', async () => {
  const { calls } = fakeApi({
    account: null,
    routes: {
      'POST /public/classes/lookup': () => json(200, { class: CLASS }),
      'POST /public/students/signup': (init) => (JSON.parse(String(init!.body)).first_name_ar ? apiError(400, 'first_name_ar_not_arabic') : apiError(400, 'last_name_not_latin')),
    },
  })
  renderApp('/signup?code=ABCD2345')
  fireEvent.change(await screen.findByTestId('signup-name-first'), { target: { value: 'Amina' } })
  fireEvent.change(screen.getByTestId('signup-name-last'), { target: { value: 'بنعلي' } })
  fireEvent.change(screen.getByTestId('signup-email'), { target: { value: 'a@etu.test' } })
  fireEvent.change(screen.getByTestId('signup-password'), { target: { value: 'a long password' } })
  fireEvent.click(screen.getByTestId('signup-submit'))
  expect(await screen.findByTestId('signup-name-last-error')).toHaveTextContent('lettres latines')
  expect(screen.queryByTestId('signup-error')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('signup-name-last'), { target: { value: 'Benali' } })
  fireEvent.change(screen.getByTestId('signup-name-ar-first'), { target: { value: 'Amina' } })
  fireEvent.change(screen.getByTestId('signup-name-ar-last'), { target: { value: 'Benali' } })
  fireEvent.click(screen.getByTestId('signup-submit'))
  expect(await screen.findByTestId('signup-name-ar-first-error')).toHaveTextContent('lettres arabes')
  expect(JSON.parse(String(calls('POST /public/students/signup').at(-1)![1]!.body))).toMatchObject({ first_name_ar: 'Amina', last_name_ar: 'Benali' })
})
