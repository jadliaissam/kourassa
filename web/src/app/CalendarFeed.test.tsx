import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The iCal subscription card on /account (M7-T05b): off until created; the
// URL shown once after create or regenerate; regenerate and turn off are
// confirmed in a modal; read-only under impersonation; none for the admin.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const URL1 = 'https://kourassa.test/cal/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA.ics'
const URL2 = 'https://kourassa.test/cal/BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB.ics'
const CREATED = '2026-11-16T09:30:00Z'

function setup(account: Account, initial: { created_at: string } | null = null) {
  let feed = initial
  const urls = [URL1, URL2]
  const api = fakeApi({
    account,
    routes: {
      'GET /app/auth/devices': () => json(200, { devices: [] }),
      'GET /app/notifications/prefs': () => json(200, { prefs: [] }),
      'GET /app/me/calendar/feed': () => json(200, { feed }),
      'POST /app/me/calendar/feed': () => {
        const replaced = feed !== null
        feed = { created_at: CREATED }
        return json(200, { feed, url: urls.shift(), replaced })
      },
      'DELETE /app/me/calendar/feed': () => {
        feed = null
        return json(200, { feed: null })
      },
    },
  })
  return { api }
}

test('off until created; the URL is shown once with a copy button and a how-to', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  const { api } = setup(STUDENT)
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-create')).toBeEnabled()
  expect(screen.getByTestId('account-calendar-feed-state')).toHaveTextContent('Désactivé')
  expect(screen.queryByTestId('account-calendar-feed-url')).toBeNull()

  fireEvent.click(screen.getByTestId('account-calendar-feed-create'))
  const input = await screen.findByTestId('account-calendar-feed-url')
  expect(input).toHaveValue(URL1)
  expect(api.calls('POST /app/me/calendar/feed')).toHaveLength(1)
  expect(screen.getByTestId('account-calendar-feed-state')).toHaveTextContent('Activé')
  expect(screen.getByTestId('account-calendar-feed-once')).toHaveTextContent('il ne sera plus affiché')
  expect(screen.getByTestId('account-calendar-feed-howto')).toHaveTextContent('Google Agenda')
  expect(screen.getByTestId('account-calendar-feed-since')).toHaveTextContent('2026')
  fireEvent.click(screen.getByTestId('account-calendar-feed-copy'))
  await waitFor(() => expect(writeText).toHaveBeenCalledWith(URL1))
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('an existing feed shows since when, never a URL; regenerate asks first, then shows the new URL', async () => {
  const { api } = setup({ ...PROFESSOR, active_org_id: 'org-a' }, { created_at: CREATED })
  renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-since')).toBeInTheDocument()
  expect(screen.getByTestId('account-calendar-feed-hidden')).toBeInTheDocument()
  expect(screen.queryByTestId('account-calendar-feed-url')).toBeNull()

  fireEvent.click(screen.getByTestId('account-calendar-feed-regenerate'))
  expect(await screen.findByTestId('account-calendar-feed-confirm-message')).toHaveTextContent('L’ancien lien cessera de fonctionner')
  // The safe choice has the focus (M8-T07): Enter on open does not regenerate.
  await waitFor(() => expect(screen.getByTestId('account-calendar-feed-confirm-cancel')).toHaveFocus())
  expect(api.calls('POST /app/me/calendar/feed')).toHaveLength(0)
  // Cancel: nothing sent.
  fireEvent.click(screen.getByTestId('account-calendar-feed-confirm-cancel'))
  await waitFor(() => expect(screen.queryByTestId('account-calendar-feed-confirm-message')).toBeNull())
  expect(api.calls('POST /app/me/calendar/feed')).toHaveLength(0)

  fireEvent.click(screen.getByTestId('account-calendar-feed-regenerate'))
  fireEvent.click(await screen.findByTestId('account-calendar-feed-confirm-submit'))
  expect(await screen.findByTestId('account-calendar-feed-url')).toHaveValue(URL1)
  expect(api.calls('POST /app/me/calendar/feed')).toHaveLength(1)
  expect(await screen.findByText('Nouveau lien créé : l’ancien ne fonctionne plus.')).toBeInTheDocument()
})

test('turning off asks first, then hides the URL and offers to create again', async () => {
  const { api } = setup(STUDENT, { created_at: CREATED })
  renderApp('/account')
  fireEvent.click(await screen.findByTestId('account-calendar-feed-turn-off'))
  expect(await screen.findByTestId('account-calendar-feed-confirm-message')).toHaveTextContent('Le lien cessera de fonctionner')
  fireEvent.click(screen.getByTestId('account-calendar-feed-confirm-submit'))
  expect(await screen.findByTestId('account-calendar-feed-create')).toBeInTheDocument()
  expect(api.calls('DELETE /app/me/calendar/feed')).toHaveLength(1)
  expect(screen.queryByTestId('account-calendar-feed-since')).toBeNull()
})

test('under impersonation the state shows, every button is disabled and nothing is sent', async () => {
  const { api } = setup({ ...STUDENT, impersonator_id: 'admin-1' }, { created_at: CREATED })
  renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-since')).toBeInTheDocument()
  expect(screen.getByTestId('account-calendar-feed-hint')).toHaveTextContent('Lecture seule')
  expect(screen.getByTestId('account-calendar-feed-regenerate')).toBeDisabled()
  expect(screen.getByTestId('account-calendar-feed-turn-off')).toBeDisabled()
  fireEvent.click(screen.getByTestId('account-calendar-feed-regenerate'))
  await new Promise((r) => setTimeout(r, 20))
  expect(screen.queryByTestId('account-calendar-feed-confirm-message')).toBeNull()
  expect(api.calls('POST /app/me/calendar/feed')).toHaveLength(0)
  expect(api.calls('DELETE /app/me/calendar/feed')).toHaveLength(0)
})

test('impersonating an account with no feed: create is disabled', async () => {
  const { api } = setup({ ...PROFESSOR, active_org_id: 'org-a', impersonator_id: 'admin-1' })
  renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-create')).toBeDisabled()
  fireEvent.click(screen.getByTestId('account-calendar-feed-create'))
  await new Promise((r) => setTimeout(r, 20))
  expect(api.calls('POST /app/me/calendar/feed')).toHaveLength(0)
})

test('a failed read says so', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/auth/devices': () => json(200, { devices: [] }),
      'GET /app/notifications/prefs': () => json(200, { prefs: [] }),
      'GET /app/me/calendar/feed': () => apiError(500, 'internal'),
    },
  })
  renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-error')).toBeInTheDocument()
})

test('Arabic copy', async () => {
  setup({ ...STUDENT, locale: 'ar', prefs_saved: true })
  renderApp('/account')
  expect(await screen.findByTestId('account-calendar-feed-title')).toHaveTextContent('التقويم (اشتراك iCal)')
  expect(screen.getByTestId('account-calendar-feed-create')).toHaveTextContent('إنشاء رابط الاشتراك')
})

test('the platform admin has no subscription card', async () => {
  const { api } = setup(ADMIN)
  renderApp('/account')
  await screen.findByTestId('account-devices')
  expect(screen.queryByTestId('account-calendar-feed')).toBeNull()
  expect(api.calls('GET /app/me/calendar/feed')).toHaveLength(0)
})
