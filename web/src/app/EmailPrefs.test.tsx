import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { EmailPref, PrefCategory } from './notifications-api'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The email preferences on /account (M7-T01d2): one switch per category the
// server gives, saved on change, read-only under impersonation, none for the
// platform admin.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }

// Every category is off until turned on (M7-T01d3).
const STUDENT_CATS: PrefCategory[] = ['announcements', 'grades', 'absence', 'activity', 'join_decisions']
const DEFAULTS: Record<PrefCategory, boolean> = { announcements: false, grades: false, absence: false, activity: false, join_decisions: false, join_requests: false, weekly_summary: false }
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

test("a student sees the five categories, all off, with their switches, and a change is saved", async () => {
  const { bodies, stored } = setup(STUDENT, STUDENT_CATS)
  const { container } = renderApp('/account')
  const list = await screen.findByTestId('account-email-prefs-list')
  const switches = within(list).getAllByRole('switch')
  expect(switches).toHaveLength(5)
  for (const sw of switches) expect(sw).not.toBeChecked()
  expect(screen.getByTestId('account-email-pref-join_decisions-label')).toHaveTextContent('Inscriptions')
  expect(screen.getByTestId('account-email-pref-activity-label')).toHaveTextContent('Activité des classes')
  // The class's teacher must allow it too (M7-T01d4).
  expect(screen.getByTestId('account-email-prefs-hint')).toHaveTextContent("l’enseignant de la classe doit aussi l’autoriser")
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('account-email-pref-activity'))
  await waitFor(() => expect(screen.getByTestId('account-email-pref-activity')).toBeChecked())
  await waitFor(() => expect(bodies).toEqual([{ category: 'activity', email: true }]))
  expect(stored.activity).toBe(true)
  fireEvent.click(screen.getByTestId('account-email-pref-activity'))
  await waitFor(() => expect(bodies).toHaveLength(2))
  expect(bodies[1]).toEqual({ category: 'activity', email: false })
  await waitFor(() => expect(screen.getByTestId('account-email-pref-activity')).not.toBeChecked())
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
  // A professor's own switches: no word about a class's teacher.
  expect(screen.getByTestId('account-email-prefs-hint')).not.toHaveTextContent('enseignant')
})

test('the platform admin has no email preferences section', async () => {
  const { api } = setup(ADMIN, [])
  renderApp('/account')
  await screen.findByTestId('account-devices')
  expect(screen.queryByTestId('account-email-prefs')).toBeNull()
  expect(api.calls('GET /app/notifications/prefs')).toHaveLength(0)
})

test('under impersonation the switches are shown but cannot change', async () => {
  const { bodies } = setup({ ...STUDENT, impersonator_id: 'admin-1' }, STUDENT_CATS)
  renderApp('/account')
  await screen.findByTestId('account-email-prefs-list')
  expect(screen.getByTestId('account-email-prefs-hint')).toHaveTextContent('Lecture seule')
  for (const sw of screen.getAllByRole('switch')) expect(sw).toBeDisabled()
  fireEvent.click(screen.getByTestId('account-email-pref-activity'))
  await new Promise((r) => setTimeout(r, 20))
  expect(bodies).toHaveLength(0)
})

test('a refused save puts the switch back and says why', async () => {
  setup(STUDENT, STUDENT_CATS, () => apiError(500, 'internal'))
  renderApp('/account')
  await screen.findByTestId('account-email-prefs-list')
  fireEvent.click(screen.getByTestId('account-email-pref-announcements'))
  await waitFor(() => expect(screen.getByTestId('account-email-pref-announcements')).not.toBeChecked())
  expect((await screen.findAllByRole('alert')).length).toBeGreaterThan(0)
})

test("an older save's slower answer does not bring back an older switch", async () => {
  let release!: () => void
  let first = true
  const cats = STUDENT_CATS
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
  fireEvent.click(screen.getByTestId('account-email-pref-grades')) // on, fast
  await waitFor(() => expect(screen.getByTestId('account-email-pref-grades')).toBeChecked())
  release()
  await new Promise((r) => setTimeout(r, 30))
  expect(screen.getByTestId('account-email-pref-grades')).toBeChecked()
  expect(screen.getByTestId('account-email-pref-activity')).toBeChecked()
})
