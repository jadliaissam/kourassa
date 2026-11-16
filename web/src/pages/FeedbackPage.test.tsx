import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { FeedbackItem } from '../workspace/feedback-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }

async function openDialog() {
  fireEvent.click(await screen.findByTestId('prof-shell-topbar-user'))
  fireEvent.click(await screen.findByTestId('prof-shell-topbar-user-feedback'))
  return screen.findByTestId('feedback-modal')
}

test('a professor sends feedback from the account menu, with the page, the build and a screenshot', async () => {
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'POST /app/files': () =>
        json(201, {
          file: { id: 'f1', purpose: 'feedback_screenshot', name: 'ecran.png', mime: 'image/png', size: 4, url: '/app/files/f1', created_at: '' },
          upload: { method: 'PUT', url: 'http://bucket.test/orgs/f1', headers: { 'Content-Type': 'image/png' }, expires_at: '' },
        }),
      'PUT /orgs/f1': () => new Response(null, { status: 200 }),
      'POST /app/feedback': () => json(201, { feedback: { id: 'fb1', created_at: '' } }),
    },
  })
  const { container } = renderApp('/workspace/org-a')
  const dialog = await openDialog()
  expect(within(dialog).getByTestId('feedback-page-url')).toHaveTextContent('/workspace/org-a')
  expect(within(dialog).getByTestId('feedback-submit')).toBeDisabled()
  fireEvent.change(within(dialog).getByTestId('feedback-body'), { target: { value: '  Le bouton ne répond pas.  ' } })
  // A PDF is refused in the browser; a PNG is taken.
  const input = within(dialog).getByTestId('feedback-screenshot-input')
  fireEvent.change(input, { target: { files: [new File(['%PDF'], 'a.pdf', { type: 'application/pdf' })] } })
  expect(within(dialog).getByTestId('feedback-screenshot-error')).toHaveTextContent('PNG, JPEG ou WebP')
  fireEvent.change(input, { target: { files: [new File(['png!'], 'ecran.png', { type: 'image/png' })] } })
  expect(within(dialog).getByTestId('feedback-screenshot-name')).toHaveTextContent('ecran.png')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(within(dialog).getByTestId('feedback-submit'))
  expect(await screen.findByText('Merci, votre retour a été envoyé.')).toBeInTheDocument()
  expect(JSON.parse(String(calls('POST /app/files')[0]![1]!.body))).toEqual({ purpose: 'feedback_screenshot', name: 'ecran.png', size: 4 })
  expect(JSON.parse(String(calls('POST /app/feedback')[0]![1]!.body))).toEqual({ page: '/workspace/org-a', body: 'Le bouton ne répond pas.', app_sha: 'dev', file_id: 'f1' })
})

test('the rate limit is explained', async () => {
  fakeApi({ account: PROF, routes: { 'POST /app/feedback': () => apiError(429, 'rate_limited') } })
  renderApp('/workspace/org-a')
  const dialog = await openDialog()
  fireEvent.change(within(dialog).getByTestId('feedback-body'), { target: { value: 'x' } })
  fireEvent.click(within(dialog).getByTestId('feedback-submit'))
  expect(await within(dialog).findByTestId('feedback-error')).toHaveTextContent('réessayez dans une heure')
})

test.each([
  ['a student', { ...PROFESSOR, kind: 'student' as const, active_org_id: 'org-a' }, '/home', 'home-shell'],
  ['an impersonated professor', { ...PROF, impersonator_id: 'admin-1' }, '/workspace/org-a', 'prof-shell'],
])('%s has no feedback item', async (_who, account, path, shell) => {
  fakeApi({ account: account as Account })
  renderApp(path)
  fireEvent.click(await screen.findByTestId(`${shell}-topbar-user`))
  await screen.findByTestId(`${shell}-topbar-user-logout`)
  expect(screen.queryByTestId(`${shell}-topbar-user-feedback`)).not.toBeInTheDocument()
})

test('a refused send is retried with the same screenshot upload', async () => {
  let sends = 0
  const { calls } = fakeApi({
    account: PROF,
    routes: {
      'POST /app/files': () =>
        json(201, {
          file: { id: 'f1', purpose: 'feedback_screenshot', name: 'e.png', mime: 'image/png', size: 4, url: '', created_at: '' },
          upload: { method: 'PUT', url: 'http://bucket.test/orgs/f1', headers: {}, expires_at: '' },
        }),
      'PUT /orgs/f1': () => new Response(null, { status: 200 }),
      'POST /app/feedback': () => (++sends === 1 ? apiError(500, 'internal') : json(201, { feedback: { id: 'fb1', created_at: '' } })),
    },
  })
  renderApp('/workspace/org-a')
  const dialog = await openDialog()
  fireEvent.change(within(dialog).getByTestId('feedback-body'), { target: { value: 'x' } })
  fireEvent.change(within(dialog).getByTestId('feedback-screenshot-input'), { target: { files: [new File(['png!'], 'e.png', { type: 'image/png' })] } })
  fireEvent.click(within(dialog).getByTestId('feedback-submit'))
  await within(dialog).findByTestId('feedback-error')
  fireEvent.click(within(dialog).getByTestId('feedback-submit'))
  expect(await screen.findByText('Merci, votre retour a été envoyé.')).toBeInTheDocument()
  expect(calls('POST /app/files')).toHaveLength(1)
  expect(calls('POST /app/feedback')).toHaveLength(2)
})

test('the admin has no feedback item', async () => {
  fakeApi({ account: ADMIN, routes: { 'GET /app/admin/feedback': () => json(200, { feedback: [], next_cursor: '' }) } })
  renderApp('/admin/feedback')
  fireEvent.click(await screen.findByTestId('admin-shell-topbar-user'))
  await screen.findByTestId('admin-shell-topbar-user-logout')
  expect(screen.queryByTestId('admin-shell-topbar-user-feedback')).not.toBeInTheDocument()
})

const ITEM: FeedbackItem = {
  id: 'fb1', org_id: 'org-a', org_name: 'UH2', author_id: 'p1', author_name: 'Nadia Prof', author_email: 'nadia@uh2.ma',
  page: '/workspace/org-a/classes', app_sha: 'abc1234', body: 'Ligne 1\nLigne 2', screenshot_url: '/app/files/f1',
  created_at: '2026-10-31T09:00:00Z', handled_at: null, org_timezone: 'Africa/Casablanca',
}

test('the admin lists open feedback, opens the screenshot and marks one handled', async () => {
  const items = [ITEM]
  const { calls } = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/feedback': (_init, url) =>
        json(200, { feedback: url.searchParams.get('status') === 'all' ? items : items.filter((i) => !i.handled_at), next_cursor: '' }),
      'PUT /app/admin/feedback/fb1/handled': (init) => {
        items[0] = { ...items[0]!, handled_at: JSON.parse(String(init!.body)).handled ? '2026-10-31T10:00:00Z' : null }
        return new Response(null, { status: 204 })
      },
    },
  })
  const { container } = renderApp('/admin/feedback')
  const card = await screen.findByTestId('feedback-fb1')
  expect(within(card).getByTestId('feedback-fb1-author')).toHaveTextContent('Nadia Prof')
  expect(within(card).getByTestId('feedback-fb1-body')).toHaveTextContent('Ligne 1 Ligne 2')
  expect(within(card).getByTestId('feedback-fb1-context')).toHaveTextContent('/workspace/org-a/classes · abc1234')
  expect(within(card).getByTestId('feedback-fb1-screenshot')).toHaveAttribute('href', '/app/files/f1')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(within(card).getByTestId('feedback-fb1-toggle'))
  expect(await screen.findByTestId('feedback-empty')).toHaveTextContent('Aucun retour à traiter.')
  expect(JSON.parse(String(calls('PUT /app/admin/feedback/fb1/handled')[0]![1]!.body))).toEqual({ handled: true })
  fireEvent.click(screen.getByRole('tab', { name: 'Tous' }))
  await waitFor(() => expect(screen.getByTestId('feedback-fb1-handled')).toHaveTextContent('Traité'))
  expect(screen.getByTestId('feedback-fb1-toggle')).toHaveTextContent('Rouvrir')
})

// M7-T09: each row in its org's zone; the console's (the default) is not used for it.
test("each feedback shows its date in its org's zone (Honolulu next to Casablanca)", async () => {
  const hnl: FeedbackItem = { ...ITEM, id: 'fb2', org_id: 'org-h', org_name: 'UH Manoa', org_timezone: 'Pacific/Honolulu' }
  fakeApi({ account: ADMIN, routes: { 'GET /app/admin/feedback': () => json(200, { feedback: [ITEM, hnl], next_cursor: '' }) } })
  renderApp('/admin/feedback')
  // 09:00 UTC: 09:00 in Casablanca, 23:00 the day before in Honolulu.
  expect(await screen.findByTestId('feedback-fb2-meta')).toHaveTextContent('UH Manoa · 30 oct. 2026, 23:00')
  expect(screen.getByTestId('feedback-fb1-meta')).toHaveTextContent('UH2 · 31 oct. 2026, 09:00')
})
