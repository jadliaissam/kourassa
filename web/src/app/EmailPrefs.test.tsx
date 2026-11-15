import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { EmailPref, PrefCategory } from './notifications-api'

// The email preferences on /account (M7-T01d2): one switch per category the
// server gives, saved on change, read-only under impersonation, none for the
// platform admin.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }

const DEFAULTS: Record<PrefCategory, boolean> = { announcements: true, grades: true, absence: true, activity: false, join_requests: false }
const prefs = (cats: PrefCategory[], set: Partial<Record<PrefCategory, boolean>> = {}): EmailPref[] =>
  cats.map((c) => ({ category: c, email: set[c] ?? DEFAULTS[c], default: DEFAULTS[c] }))

function setup(account: Account, cats: PrefCategory[], put?: (body: { category: PrefCategory; email: boolean }, stored: Partial<Record<PrefCategory, boolean>>) => Response | Promise<Response>) {
  const stored: Partial<Record<PrefCategory, boolean>> = {}
  const bodies: unknown[] = []
  const api = fakeApi({
    account,
    routes: {
      'GET /app/auth/devices': () => json(200, { devices: [] }),
      'GET /app/notifications/prefs': () => json(200, { prefs: prefs(cats, stored) }),
      'PUT /app/notifications/prefs': (init) => {
        const b = JSON.parse(String(init?.body)) as { category: PrefCategory; email: boolean }
        bodies.push(b)
        if (put) return put(b, stored)
        stored[b.category] = b.email
        return json(200, { prefs: prefs(cats, stored) })
      },
    },
  })
  return { api, bodies, stored }
}

test("a student sees the four categories with their switches, and a change is saved", async () => {
  const { bodies, stored } = setup(STUDENT, ['announcements', 'grades', 'absence', 'activity'])
  const { container } = renderApp('/account')
  const list = await screen.findByTestId('account-email-prefs-list')
  expect(within(list).getAllByRole('switch')).toHaveLength(4)
  expect(screen.getByTestId('account-email-pref-grades')).toBeChecked()
  expect(screen.getByTestId('account-email-pref-activity')).not.toBeChecked()
  expect(screen.getByTestId('account-email-pref-activity-label')).toHaveTextContent('Activité des classes')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('account-email-pref-activity'))
  await waitFor(() => expect(screen.getByTestId('account-email-pref-activity')).toBeChecked())
  await waitFor(() => expect(bodies).toEqual([{ category: 'activity', email: true }]))
  expect(stored.activity).toBe(true)
  fireEvent.click(screen.getByTestId('account-email-pref-grades'))
  await waitFor(() => expect(bodies).toHaveLength(2))
  expect(bodies[1]).toEqual({ category: 'grades', email: false })
  await waitFor(() => expect(screen.getByTestId('account-email-pref-grades')).not.toBeChecked())
})

test('a professor sees their two categories', async () => {
  setup({ ...PROFESSOR, active_org_id: 'org-a' }, ['join_requests', 'absence'])
  renderApp('/account')
  const list = await screen.findByTestId('account-email-prefs-list')
  expect(within(list).getAllByRole('switch').map((el) => el.getAttribute('data-testid'))).toEqual([
    'account-email-pref-join_requests',
    'account-email-pref-absence',
  ])
  expect(screen.getByTestId('account-email-pref-join_requests')).not.toBeChecked()
})

test('the platform admin has no email preferences section', async () => {
  const { api } = setup(ADMIN, [])
  renderApp('/account')
  await screen.findByTestId('account-devices')
  expect(screen.queryByTestId('account-email-prefs')).toBeNull()
  expect(api.calls('GET /app/notifications/prefs')).toHaveLength(0)
})

test('under impersonation the switches are shown but cannot change', async () => {
  const { bodies } = setup({ ...STUDENT, impersonator_id: 'admin-1' }, ['announcements', 'grades', 'absence', 'activity'])
  renderApp('/account')
  await screen.findByTestId('account-email-prefs-list')
  expect(screen.getByTestId('account-email-prefs-hint')).toHaveTextContent('Lecture seule')
  for (const sw of screen.getAllByRole('switch')) expect(sw).toBeDisabled()
  fireEvent.click(screen.getByTestId('account-email-pref-activity'))
  await new Promise((r) => setTimeout(r, 20))
  expect(bodies).toHaveLength(0)
})

test('a refused save puts the switch back and says why', async () => {
  setup(STUDENT, ['announcements', 'grades', 'absence', 'activity'], () => apiError(500, 'internal'))
  renderApp('/account')
  await screen.findByTestId('account-email-prefs-list')
  fireEvent.click(screen.getByTestId('account-email-pref-announcements'))
  await waitFor(() => expect(screen.getByTestId('account-email-pref-announcements')).toBeChecked())
  expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0)
})

test("an older save's slower answer does not bring back an older switch", async () => {
  let release!: () => void
  let first = true
  const cats: PrefCategory[] = ['announcements', 'grades', 'absence', 'activity']
  setup(STUDENT, cats, async (b, server) => {
    server[b.category] = b.email
    const snapshot = prefs(cats, { ...server })
    if (first) {
      first = false
      await new Promise<void>((r) => (release = r))
    }
    return json(200, { prefs: snapshot })
  })
  renderApp('/account')
  await screen.findByTestId('account-email-prefs-list')
  fireEvent.click(screen.getByTestId('account-email-pref-activity')) // on, slow
  fireEvent.click(screen.getByTestId('account-email-pref-grades')) // off, fast
  await waitFor(() => expect(screen.getByTestId('account-email-pref-grades')).not.toBeChecked())
  release()
  await new Promise((r) => setTimeout(r, 30))
  expect(screen.getByTestId('account-email-pref-grades')).not.toBeChecked()
  expect(screen.getByTestId('account-email-pref-activity')).toBeChecked()
})
