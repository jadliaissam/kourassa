import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { Member } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
const pending = (id: string, name: string): Member => ({
  id, account_id: `a-${id}`, display_name: name, email: `${id}@etu.test`, status: 'pending', joined_at: '2026-10-30T10:00:00Z', groups: [],
})

/** The class's pending requests, decided like the server does. */
function queueBackend(initial: Member[]) {
  let rows = [...initial]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/members': (_init, url) => json(200, { members: url.searchParams.get('status') === 'pending' ? rows : [], next: '' }),
      'POST /app/classes/k/members/*': (init) => {
        const ids = (JSON.parse(String(init!.body)) as { member_ids: string[] }).member_ids
        const n = rows.filter((m) => ids.includes(m.id)).length
        rows = rows.filter((m) => !ids.includes(m.id))
        return json(200, { decided: n })
      },
    },
  })
  return { ...api, add: (m: Member) => (rows = [...rows, m]) }
}

test('the queue is hidden while nothing waits, and appears live on join.requested', async () => {
  const api = queueBackend([])
  const { sockets } = renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('class-join')
  await waitFor(() => expect(api.calls('GET /app/classes/k/members')).toHaveLength(1))
  expect(screen.queryByTestId('join-queue')).not.toBeInTheDocument()
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:p1']))

  api.add(pending('m1', 'Amina'))
  act(() => sockets.last.receive({ type: 'join.requested', topic: 'user:p1', seq: 1, data: { class: 'k' } }))
  expect(await screen.findByTestId('join-queue-name-m1')).toHaveTextContent('Amina')
  expect(screen.getByTestId('join-queue-title')).toHaveTextContent('1 demande')
})

test('bulk approve of the selection, then reject one; the toasts count them', async () => {
  const api = queueBackend([pending('m1', 'Amina'), pending('m2', 'Salma'), pending('m3', 'Youssef')])
  const { container } = renderApp('/workspace/org-a/classes/k')
  expect(await screen.findByTestId('join-queue-title')).toHaveTextContent('3 demandes')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Nothing selected: approve takes everyone, reject nobody.
  expect(screen.getByTestId('join-queue-approve')).toHaveTextContent('Tout accepter')
  expect(screen.getByTestId('join-queue-reject')).toBeDisabled()

  fireEvent.click(screen.getByTestId('join-queue-select-m1'))
  fireEvent.click(screen.getByTestId('join-queue-select-m2'))
  expect(screen.getByTestId('join-queue-approve')).toHaveTextContent('Accepter (2)')
  fireEvent.click(screen.getByTestId('join-queue-approve'))
  expect(await screen.findByText('2 étudiants acceptés.')).toBeInTheDocument()
  expect(JSON.parse(String(api.calls('POST /app/classes/k/members/approve')[0]![1]!.body))).toEqual({ member_ids: ['m1', 'm2'] })
  await waitFor(() => expect(screen.queryByTestId('join-queue-row-m1')).not.toBeInTheDocument())

  fireEvent.click(screen.getByTestId('join-queue-reject-m3'))
  expect(await screen.findByText('1 demande refusée.')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('join-queue')).not.toBeInTheDocument())
})
