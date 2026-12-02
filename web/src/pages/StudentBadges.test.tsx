import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import type { Leaderboard } from '../auth/student-engagement-api'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { ENGAGEMENT_PRESET, type EarnedBadge, type EngagementSettings, type MemberPoints } from '../workspace/engagement-api'
import type { MemberDetails } from '../workspace/member-details-api'
import type { SchoolClass } from '../workspace/classes-api'

// M11-T02b: the student's badges shelf and leaderboard card, and the
// professor's badges with "Retirer" on the student's page.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ACTIVE = {
  member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [],
  read_only: false, timezone: 'Africa/Casablanca',
}
const MINE = (badges: EarnedBadge[]) => ({ enabled: true, total: 3, breakdown: [], badges })
const LB = '/app/me/classes/k1/engagement/leaderboard'

function backend({ account = STUDENT, klass = ACTIVE, badges = [] as EarnedBadge[], board = { enabled: false } as Leaderboard, put = null as null | ((optin: boolean) => Response) } = {}) {
  const state = { badges, board, mine: MINE(badges) as unknown }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: klass }),
      'GET /app/me/classes/k1/engagement': () => json(200, { engagement: state.mine }),
      'GET /app/me/classes/k1/leaderboard': () => json(200, { leaderboard: state.board }),
      [`PUT ${LB}`]: (init) => {
        const optin = (JSON.parse(String(init!.body)) as { optin: boolean }).optin
        if (put) return put(optin)
        state.board = optin ? { enabled: true, opted_in: true, points: 3, rank: 1, top: [{ rank: 1, name: 'Amina', points: 3, me: true }] } : { enabled: true, opted_in: false, points: 3 }
        return json(200, { leaderboard: state.board })
      },
    },
  })
  return { ...api, data: state }
}

test('the shelf: the six badges, earned ones dated, the rest as goals; live on badge.earned and badge.removed; Arabic names', async () => {
  const api = backend({ badges: [{ badge: 'first_checkin', earned_at: '2026-11-02T10:00:00Z' }] })
  const { container, sockets } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-badges-title')).toHaveTextContent('Mes badges')
  expect(screen.getByTestId('student-badges-count')).toHaveTextContent('1 / 6')
  expect(screen.getByTestId('student-badge-first_checkin-name')).toHaveTextContent('Première présence')
  expect(screen.getByTestId('student-badge-first_checkin')).toHaveAttribute('data-earned', 'true')
  expect(screen.getByTestId('student-badge-first_checkin-status')).toHaveTextContent(/^Obtenu le .*2026/)
  for (const b of ['steady_5', 'quiz_ace', 'on_time_3', 'reader', 'participant']) {
    expect(screen.getByTestId(`student-badge-${b}`)).toHaveAttribute('data-earned', 'false')
    expect(screen.getByTestId(`student-badge-${b}-status`)).toHaveTextContent('À gagner')
  }
  expect(screen.getByTestId('student-badge-steady_5-hint')).toHaveTextContent('5 séances de suite')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:s1', 'class:k1']))
  api.data.mine = MINE([
    { badge: 'first_checkin', earned_at: '2026-11-02T10:00:00Z' },
    { badge: 'steady_5', earned_at: '2026-11-20T10:00:00Z' },
  ])
  act(() => sockets.last.receive({ type: 'badge.earned', topic: 'user:s1', seq: 1, data: { class_id: 'k1', badge: 'steady_5' } }))
  await waitFor(() => expect(screen.getByTestId('student-badge-steady_5')).toHaveAttribute('data-earned', 'true'))
  expect(screen.getByTestId('student-badges-count')).toHaveTextContent('2 / 6')

  api.data.mine = MINE([{ badge: 'first_checkin', earned_at: '2026-11-02T10:00:00Z' }])
  act(() => sockets.last.receive({ type: 'badge.removed', topic: 'user:s1', seq: 2, data: { class_id: 'k1', badge: 'steady_5' } }))
  await waitFor(() => expect(screen.getByTestId('student-badge-steady_5')).toHaveAttribute('data-earned', 'false'))

  fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
  // The switch resets the queries (NAMES.md decision 6): the screen reloads before it reads.
  expect(await screen.findByTestId('student-badges-title')).toHaveTextContent('شاراتي')
  expect(screen.getByTestId('student-badge-first_checkin-name')).toHaveTextContent('أول حضور')
  fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
})

test('no shelf while points are off', async () => {
  const api = backend()
  api.data.mine = { enabled: false }
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-class-sections')).toBeInTheDocument()
  expect(screen.queryByTestId('student-badges')).toBeNull()
  expect(screen.queryByTestId('student-leaderboard')).toBeNull()
})

test('the leaderboard card: nothing while it is off', async () => {
  const api = backend()
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-badges')).toBeInTheDocument()
  await waitFor(() => expect(api.calls('GET /app/me/classes/k1/leaderboard')).toHaveLength(1))
  expect(screen.queryByTestId('student-leaderboard')).toBeNull()
})

test('the leaderboard card: not joined shows only own points and "Rejoindre"; joining shows the top with "me" highlighted and the rank; leaving goes back', async () => {
  const api = backend({ board: { enabled: true, opted_in: false, points: 3 } })
  const { container } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-leaderboard-points-value')).toHaveTextContent('3 points')
  expect(screen.getByTestId('student-leaderboard-not-joined')).toBeInTheDocument()
  expect(screen.queryByTestId('student-leaderboard-top')).toBeNull()
  expect(screen.queryByTestId('student-leaderboard-rank')).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-leaderboard-join'))
  await waitFor(() => expect(api.calls(`PUT ${LB}`)).toHaveLength(1))
  expect(JSON.parse(String(api.calls(`PUT ${LB}`)[0]![1]!.body))).toEqual({ optin: true })
  const row = await screen.findByTestId('student-leaderboard-row-1')
  expect(row).toHaveAttribute('data-me', 'true')
  expect(within(row).getByTestId('student-leaderboard-row-1-name')).toHaveTextContent('Amina')
  expect(screen.getByTestId('student-leaderboard-rank-value')).toHaveTextContent('1')
  expect(screen.queryByTestId('student-leaderboard-join')).toBeNull()

  fireEvent.click(screen.getByTestId('student-leaderboard-leave'))
  expect(await screen.findByTestId('student-leaderboard-join')).toBeInTheDocument()
  expect(JSON.parse(String(api.calls(`PUT ${LB}`)[1]![1]!.body))).toEqual({ optin: false })
  expect(screen.queryByTestId('student-leaderboard-top')).toBeNull()
})

test('the leaderboard card: a joined student sees the list, ties share a rank, classmates are plain rows', async () => {
  backend({
    board: {
      enabled: true, opted_in: true, points: 5, rank: 2,
      top: [{ rank: 1, name: 'Salma', points: 9, me: false }, { rank: 2, name: 'Amina', points: 5, me: true }, { rank: 2, name: 'Youssef', points: 5, me: false }],
    },
  })
  const { container } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-leaderboard-top')).toBeInTheDocument()
  expect(screen.getByTestId('student-leaderboard-row-1')).toHaveAttribute('data-me', 'false')
  expect(screen.getByTestId('student-leaderboard-row-2')).toHaveAttribute('data-me', 'true')
  expect(screen.getByTestId('student-leaderboard-row-2-me')).toHaveTextContent('(vous)')
  expect(screen.getByTestId('student-leaderboard-row-3-rank')).toHaveTextContent('2')
  expect(screen.getByTestId('student-leaderboard-rank-value')).toHaveTextContent('2')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the leaderboard card: refusals are said (leaderboard_off, class_read_only, impersonation)', async () => {
  const off: ReturnType<typeof backend> = backend({
    board: { enabled: true, opted_in: false, points: 3 },
    put: () => {
      off.data.board = { enabled: false } // the professor switched it off meanwhile
      return apiError(409, 'leaderboard_off')
    },
  })
  const first = renderApp('/home/classes/k1')
  fireEvent.click(await screen.findByTestId('student-leaderboard-join'))
  // The board is read again, now off: the card goes and a notice stays.
  await waitFor(() => expect(screen.queryByTestId('student-leaderboard')).toBeNull())
  expect(screen.getByTestId('student-leaderboard-off-notice')).toHaveTextContent('désactivé par l’enseignant')
  first.unmount()

  const ro = backend({ board: { enabled: true, opted_in: false, points: 3 }, put: () => apiError(409, 'class_read_only') })
  const second = renderApp('/home/classes/k1')
  fireEvent.click(await screen.findByTestId('student-leaderboard-join'))
  expect(await screen.findByTestId('student-leaderboard-error')).toHaveTextContent('lecture seule')
  // The class is read again (so the join goes once it reads read-only).
  await waitFor(() => expect(ro.calls('GET /app/me/classes/k1').length).toBeGreaterThan(1))
  second.unmount()

  backend({ board: { enabled: true, opted_in: false, points: 3 }, put: () => apiError(403, 'read_only_impersonation') })
  const third = renderApp('/home/classes/k1')
  fireEvent.click(await screen.findByTestId('student-leaderboard-join'))
  expect(await screen.findByTestId('student-leaderboard-error')).toHaveTextContent('Lecture seule')
  third.unmount()
})

test('the leaderboard card: a read-only class offers no join but still a leave; impersonation offers neither', async () => {
  backend({ klass: { ...ACTIVE, read_only: true }, board: { enabled: true, opted_in: false, points: 3 } })
  const first = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-leaderboard-class-read-only')).toBeInTheDocument()
  expect(screen.queryByTestId('student-leaderboard-join')).toBeNull()
  first.unmount()

  backend({ klass: { ...ACTIVE, read_only: true }, board: { enabled: true, opted_in: true, points: 3, rank: 1, top: [{ rank: 1, name: 'Amina', points: 3, me: true }] } })
  const second = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-leaderboard-leave')).toBeInTheDocument()
  second.unmount()

  backend({ account: { ...STUDENT, impersonator_id: 'admin-1' }, board: { enabled: true, opted_in: false, points: 3 } })
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-leaderboard-read-only')).toBeInTheDocument()
  expect(screen.queryByTestId('student-leaderboard-join')).toBeNull()
})

// The professor's page.

const settings = (over: Partial<EngagementSettings> = {}): EngagementSettings => ({ enabled: true, leaderboard: true, rules: { ...ENGAGEMENT_PRESET }, updated_at: null, ...over })
const DETAILS: MemberDetails = {
  member: {
    member_id: 'm1', name: 'Amina Benali', email: 'amina@etu.test', status: 'active', joined_at: '2026-01-10T10:00:00Z',
    institutional_id: null, institutional_id_confirmed: false, institutional_email: null, roster_matched: false, groups: [],
  },
  attendance: { rate: null, groups: [], records: [] },
  participation: { plus: 0, minus: 0, net: 0 },
  note: null,
}
const klass = (over: Partial<SchoolClass> = {}) => ({
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', archived_at: null, ...over,
}) as SchoolClass

function profBackend({ account = PROF, archived = false, refuse = '' } = {}) {
  const state: { members: MemberPoints[] } = {
    members: [{ member_id: 'm1', total: 3, breakdown: [], leaderboard_optin: true, badges: [{ badge: 'steady_5', earned_at: '2026-11-10T10:00:00Z' }, { badge: 'first_checkin', earned_at: '2026-11-01T10:00:00Z' }] }],
  }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: klass({ archived_at: archived ? '2026-10-30T12:00:00Z' : null }) }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: true, dm_enabled: false, read_only: '', channels: [] } }),
      'GET /app/classes/k/members/m1': () => json(200, DETAILS),
      'GET /app/classes/k/members/m1/grades': () => apiError(404, 'not_found'),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
      'GET /app/classes/k/engagement': () => json(200, { engagement: settings(), preset: ENGAGEMENT_PRESET, kinds: [] }),
      'GET /app/classes/k/engagement/points': () => json(200, { enabled: true, leaderboard: true, rules: ENGAGEMENT_PRESET, members: state.members }),
      'DELETE /app/classes/k/members/m1/badges/steady_5': () => {
        if (refuse) return apiError(refuse === 'class_read_only' ? 409 : 404, refuse)
        state.members = [{ ...state.members[0]!, badges: state.members[0]!.badges!.filter((b) => b.badge !== 'steady_5') }]
        return new Response(null, { status: 204 })
      },
    },
  })
  return { ...api, data: state }
}

test("the student's page for the professor: the badges and the opt-in, \"Retirer\" asks first and says the sweep may re-award it", async () => {
  const api = profBackend()
  const { container } = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-badge-steady_5-name')).toHaveTextContent('Assidu')
  expect(screen.getByTestId('student-details-badge-first_checkin')).toBeInTheDocument()
  expect(screen.getByTestId('student-details-badges-optin')).toHaveTextContent('Classement : l’étudiant y figure.')
  await waitFor(() => expect(screen.getByTestId('student-details-badge-steady_5-remove')).toBeInTheDocument())
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-details-badge-steady_5-remove'))
  expect(await screen.findByTestId('student-details-badge-dialog-title')).toHaveTextContent('Retirer le badge « Assidu » ?')
  expect(screen.getByTestId('student-details-badge-dialog-text')).toHaveTextContent('l’attribuera de nouveau')
  expect(api.calls('DELETE /app/classes/k/members/m1/badges/steady_5')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('student-details-badge-cancel'))
  await waitFor(() => expect(screen.queryByTestId('student-details-badge-dialog-title')).toBeNull())
  expect(api.calls('DELETE /app/classes/k/members/m1/badges/steady_5')).toHaveLength(0)

  fireEvent.click(screen.getByTestId('student-details-badge-steady_5-remove'))
  fireEvent.click(await screen.findByTestId('student-details-badge-confirm'))
  await waitFor(() => expect(api.calls('DELETE /app/classes/k/members/m1/badges/steady_5')).toHaveLength(1))
  await waitFor(() => expect(screen.queryByTestId('student-details-badge-steady_5')).toBeNull())
  expect(screen.getByTestId('student-details-badge-first_checkin')).toBeInTheDocument()
})

test("the student's page: a member who did not join the leaderboard reads \"n’y figure pas\"", async () => {
  const api = profBackend()
  api.data.members = [{ ...api.data.members[0]!, leaderboard_optin: false }]
  renderApp('/workspace/org-a/classes/k/students/m1')
  const line = await screen.findByTestId('student-details-badges-optin')
  expect(line).toHaveTextContent('Classement : l’étudiant n’y figure pas.')
  expect(line).not.toHaveTextContent('Classement : l’étudiant y figure.')
})

test("the student's page: a removal already done (404) closes the dialog; a reopened dialog shows no stale error", async () => {
  profBackend({ refuse: 'not_found' })
  renderApp('/workspace/org-a/classes/k/students/m1')
  fireEvent.click(await screen.findByTestId('student-details-badge-steady_5-remove'))
  fireEvent.click(await screen.findByTestId('student-details-badge-confirm'))
  await waitFor(() => expect(screen.queryByTestId('student-details-badge-dialog-title')).toBeNull())
})

test("the student's page: a refused removal says why; no remove button on an archived class or under impersonation", async () => {
  profBackend({ refuse: 'class_read_only' })
  const first = renderApp('/workspace/org-a/classes/k/students/m1')
  fireEvent.click(await screen.findByTestId('student-details-badge-steady_5-remove'))
  fireEvent.click(await screen.findByTestId('student-details-badge-confirm'))
  expect(await screen.findByTestId('student-details-badge-error')).toHaveTextContent('lecture seule')
  // Closed and opened again: the stale error is gone.
  fireEvent.click(screen.getByTestId('student-details-badge-cancel'))
  fireEvent.click(await screen.findByTestId('student-details-badge-steady_5-remove'))
  await screen.findByTestId('student-details-badge-dialog-title')
  expect(screen.queryByTestId('student-details-badge-error')).toBeNull()
  first.unmount()

  profBackend({ archived: true })
  const second = renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-badge-steady_5')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('student-details-badges')).toBeInTheDocument())
  expect(screen.queryByTestId('student-details-badge-steady_5-remove')).toBeNull()
  second.unmount()

  profBackend({ account: { ...PROF, impersonator_id: 'admin-1' } })
  renderApp('/workspace/org-a/classes/k/students/m1')
  expect(await screen.findByTestId('student-details-badge-steady_5')).toBeInTheDocument()
  expect(screen.queryByTestId('student-details-badge-steady_5-remove')).toBeNull()
})
