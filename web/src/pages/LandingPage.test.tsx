import { fireEvent, screen, waitFor } from '@testing-library/react'
import { PROFESSOR, apiError, fakeApi } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The landing page (M1-T25): professors' and students' sections with their
// own calls to action, and the contact form with its honeypot.

test('a visitor at / sees the landing page, each audience with its calls to action', async () => {
  fakeApi()
  const { app, container } = renderApp('/')
  expect(await screen.findByTestId('landing-title')).toHaveTextContent('L’espace de travail des professeurs universitaires')
  expect(app.router.state.location.pathname).toBe('/')
  expect(screen.getByTestId('landing-professors-ask')).toBeInTheDocument()
  expect(screen.getByTestId('landing-students-join')).toHaveAttribute('href', '/join')
  // Students are not offered their data export or deletion.
  expect(screen.getByTestId('landing-students-feature-history')).toBeInTheDocument()
  expect(screen.queryByTestId('landing-students-feature-data')).not.toBeInTheDocument()
  expect(screen.getByTestId('landing-login')).toHaveAttribute('href', '/login')
  expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a signed-in account at / goes home', async () => {
  fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a' }, routes: { 'GET /app/me/orgs': () => new Response(JSON.stringify({ orgs: [] }), { status: 200, headers: { 'Content-Type': 'application/json' } }) } })
  const { app } = renderApp('/')
  await waitFor(() => expect(app.router.state.location.pathname).not.toBe('/'))
  expect(screen.queryByTestId('landing')).not.toBeInTheDocument()
})

test('the contact form: a refusal says why, then the message is sent (the honeypot empty)', async () => {
  let attempts = 0
  const { calls } = fakeApi({
    routes: {
      'POST /public/contact': () => (++attempts === 1 ? apiError(400, 'invalid_email') : new Response(null, { status: 202 })),
    },
  })
  renderApp('/')
  fireEvent.click(await screen.findByTestId('landing-professors-ask'))
  expect(screen.getByTestId('landing-contact-role')).toHaveValue('professor')
  fireEvent.change(screen.getByTestId('landing-contact-name'), { target: { value: 'Nadia Prof' } })
  fireEvent.change(screen.getByTestId('landing-contact-email'), { target: { value: 'nadia@univ.test' } })
  fireEvent.change(screen.getByTestId('landing-contact-message'), { target: { value: 'Bonjour' } })
  fireEvent.click(screen.getByTestId('landing-contact-submit'))
  expect(await screen.findByTestId('landing-contact-error')).toHaveTextContent('Adresse e-mail invalide')
  fireEvent.click(screen.getByTestId('landing-contact-submit'))
  expect(await screen.findByTestId('landing-contact-sent')).toHaveTextContent('Merci')
  expect(JSON.parse(String(calls('POST /public/contact')[1]![1]!.body))).toEqual({
    name: 'Nadia Prof', email: 'nadia@univ.test', role: 'professor', message: 'Bonjour', website: '',
  })
})
