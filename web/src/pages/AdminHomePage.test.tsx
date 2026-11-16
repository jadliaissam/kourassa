import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { AdminHome } from '../admin/home-api'
import { ADMIN, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const TOPIC = `user:${ADMIN.id}`
const NOW = '2026-10-30T12:00:00Z'

function home(over: Partial<AdminHome['activity']> = {}, pending = 1): AdminHome {
  return {
    generated_at: NOW,
    system: {
      revision: 'abc123',
      ws_connections: 4,
      backup: null,
      storage: {
        measured_at: NOW,
        db_bytes: 12.5 * 1024 * 1024,
        files: 3,
        file_bytes: 2048,
        top_orgs: [{ org_id: 'org-a', org_name: 'UH2', files: 2, bytes: 1536 }],
        top_professors: [{ account_id: 'prof-a', display_name: 'Prof A', files: 1, bytes: 512 }],
      },
    },
    onboarding: {
      pending,
      expired: 1,
      invites: [
        { id: 'inv-old', org_id: 'org-a', org_name: 'UH2', email: 'late@univ.test', status: 'expired', expires_at: '2026-10-29T10:00:00Z', created_at: '2026-10-22T10:00:00Z', org_timezone: 'Africa/Casablanca' },
        { id: 'inv-new', org_id: 'org-a', org_name: 'UH2', email: 'new@univ.test', status: 'pending', expires_at: '2026-11-05T10:00:00Z', created_at: '2026-10-29T10:00:00Z', org_timezone: 'Africa/Casablanca' },
      ],
    },
    activity: { orgs: 2, professors: 5, professors_seen_this_week: 3, invites_accepted_this_week: 1, classes: 4, students: 120, sessions_this_week: 9, professors_without_class: 2, quizzes_open: 3, attempts_this_week: 412, grade_publications_this_week: 6, ...over },
    audit: [
      {
        id: 'e1', at: '2026-10-30T11:58:00Z', action: 'invite.created', org_id: 'org-a', org_name: 'UH2', actor_id: ADMIN.id, actor_email: ADMIN.email,
        actor_name: 'Admin', impersonator_id: null, target_type: 'invite', target_id: 'inv-new', meta: {}, org_timezone: 'Africa/Casablanca',
      },
    ],
  }
}

test('the admin home shows health, storage, onboarding, activity and recent audit', async () => {
  fakeApi({ account: ADMIN, routes: { 'GET /app/admin/home': () => json(200, home()) } })
  renderApp('/admin')
  const body = await screen.findByTestId('admin-home-body')

  expect(screen.getByTestId('admin-home-stat-orgs-value')).toHaveTextContent('2')
  expect(screen.getByTestId('admin-home-stat-professors-value')).toHaveTextContent('5')
  expect(screen.getByTestId('admin-home-stat-seen-value')).toHaveTextContent('3')
  expect(screen.getByTestId('admin-home-stat-accepted-value')).toHaveTextContent('1')
  expect(screen.getByTestId('admin-home-stat-classes-value')).toHaveTextContent('4')
  expect(screen.getByTestId('admin-home-stat-quizzes-value')).toHaveTextContent('3')
  expect(screen.getByTestId('admin-home-stat-attempts-value')).toHaveTextContent('412')
  expect(screen.getByTestId('admin-home-stat-publications-value')).toHaveTextContent('6')
  expect(screen.getByTestId('admin-home-stat-students-value')).toHaveTextContent('120')
  expect(screen.getByTestId('admin-home-stat-sessions-value')).toHaveTextContent('9')
  expect(screen.getByTestId('admin-home-stat-no-class-value')).toHaveTextContent('2')

  expect(screen.getByTestId('admin-home-backup-none')).toHaveTextContent('Pas encore configurées')
  expect(screen.getByTestId('admin-home-db-value')).toHaveTextContent(/12,5\s?Mo/)
  expect(screen.getByTestId('admin-home-ws-value')).toHaveTextContent('4')
  expect(screen.getByTestId('admin-home-files-value')).toHaveTextContent(/3 · 2\s?ko/)
  expect(screen.getByTestId('admin-home-storage-org-org-a')).toHaveTextContent(/UH2.*1,5\s?ko/)
  expect(screen.getByTestId('admin-home-storage-prof-prof-a')).toHaveTextContent('Prof A')

  expect(screen.getByTestId('admin-home-onboarding-pending')).toHaveTextContent('En attente : 1')
  expect(screen.getByTestId('admin-home-onboarding-expired')).toHaveTextContent('Expirées : 1')
  const rows = within(screen.getByTestId('admin-home-invites')).getAllByRole('listitem')
  expect(rows.map((r) => r.dataset.testid)).toEqual(['admin-home-invite-inv-old', 'admin-home-invite-inv-new'])
  expect(screen.getByTestId('admin-home-invite-inv-old-status')).toHaveTextContent('Expirée')
  expect(screen.getByTestId('admin-home-invite-inv-old-org')).toHaveAttribute('href', '/admin/orgs/org-a/invites')

  expect(screen.getByTestId('admin-home-audit-e1-action')).toHaveTextContent('invite.created')
  expect(screen.getByTestId('admin-home-audit-all')).toHaveAttribute('href', '/admin/audit')

  expectEveryElementHasTestId(body)
  expectNoDuplicateTestIds(document.body)
})

test('resend from the home sends a new invite and refetches the page', async () => {
  let resent = false
  const { calls } = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/home': () => json(200, resent ? home({}, 2) : home()),
      'POST /app/admin/orgs/org-a/invites/inv-old/resend': () => {
        resent = true
        return json(200, { invite: { id: 'inv-3', email: 'late@univ.test', locale: 'fr', status: 'pending', expires_at: NOW, created_at: NOW, accepted_at: null, revoked_at: null } })
      },
      'POST /app/admin/orgs/org-a/invites/inv-new/resend': () => apiError(409, 'already_member'),
    },
  })
  renderApp('/admin')
  fireEvent.click(await screen.findByTestId('admin-home-invite-inv-old-resend'))
  expect(await screen.findByText("Nouvelle invitation envoyée ; l'ancien lien ne fonctionne plus.")).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('admin-home-onboarding-pending')).toHaveTextContent('En attente : 2'))
  expect(calls('POST /app/admin/orgs/org-a/invites/inv-old/resend')).toHaveLength(1)

  fireEvent.click(screen.getByTestId('admin-home-invite-inv-new-resend'))
  expect(await screen.findByText("Ce professeur fait déjà partie de l'établissement.")).toBeInTheDocument()
})

test('admin.home_changed on the admin topic refetches the counters live', async () => {
  let accepted = 0
  fakeApi({ account: ADMIN, routes: { 'GET /app/admin/home': () => json(200, home({ invites_accepted_this_week: accepted })) } })
  const { sockets } = renderApp('/admin')
  await screen.findByTestId('admin-home-body')
  expect(screen.getByTestId('admin-home-stat-accepted-value')).toHaveTextContent('0')
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept([TOPIC]))

  accepted = 1
  act(() => sockets.last.receive({ type: 'admin.home_changed', topic: TOPIC, seq: 1, data: { kind: 'invite' } }))
  await waitFor(() => expect(screen.getByTestId('admin-home-stat-accepted-value')).toHaveTextContent('1'))
})

test('empty lists and a failed load', async () => {
  const empty = home()
  empty.onboarding = { pending: 0, expired: 0, invites: [] }
  empty.system.storage.top_orgs = []
  empty.system.storage.top_professors = []
  empty.audit = []
  empty.system.backup = { at: '2026-10-30T03:00:00Z', bytes: 5 * 1024 * 1024 }
  fakeApi({ account: ADMIN, routes: { 'GET /app/admin/home': () => json(200, empty) } })
  const { unmount } = renderApp('/admin')
  expect(await screen.findByTestId('admin-home-onboarding-empty')).toHaveTextContent('Aucune invitation en attente')
  expect(screen.getByTestId('admin-home-storage-empty')).toBeInTheDocument()
  expect(screen.getByTestId('admin-home-audit-empty')).toBeInTheDocument()
  expect(screen.getByTestId('admin-home-backup-value')).toHaveTextContent(/5\s?Mo/)
  unmount()

  fakeApi({ account: ADMIN, routes: { 'GET /app/admin/home': () => apiError(500, 'internal') } })
  renderApp('/admin')
  expect(await screen.findByTestId('admin-home-error')).toBeInTheDocument()
})
