import { act, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import ar from '../i18n/ar.json'
import fr from '../i18n/fr.json'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// "TP en cours" (M4-T09b): the class list shows the labs in progress for
// the student, sorts those classes first, follows lab.opened / lab.closed
// and attendance.session live, and reads again when a due date passes.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const base = { professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, open_quizzes: [], timezone: 'Africa/Casablanca' }
// 2026-04-06, 09:00 in Africa/Casablanca (UTC+1 on this date).
const NOW = new Date('2026-04-06T08:00:00Z')
const today = (h: number, m: number) => new Date(Date.UTC(2026, 3, 6, h - 1, m)).toISOString()

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true, now: NOW }))
afterEach(() => vi.useRealTimers())

test('a class with a lab in progress shows the badge, comes first, and follows the openings live', async () => {
  let labs: { id: string; closes_at: string | null }[] = []
  const { calls } = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () =>
        json(200, {
          classes: [
            { ...base, member_id: 'm1', class_id: 'k1', title: 'L3 Info', open_labs: [] },
            { ...base, member_id: 'm2', class_id: 'k2', title: 'L2 Réseaux', open_labs: labs },
          ],
        }),
    },
  })
  const r = renderApp('/home')
  await screen.findByTestId('home-class-title-k1')
  const titles = () => within(screen.getByTestId('home-class-list')).getAllByTestId(/^home-class-title-/).map((e) => e.textContent)
  expect(titles()).toEqual(['L3 Info', 'L2 Réseaux'])
  expect(screen.queryByTestId('home-class-lab-k2')).not.toBeInTheDocument()
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1', 'class:k2']))

  // Opened, no due date: "TP en cours", first.
  labs = [{ id: 'l1', closes_at: null }]
  act(() => r.sockets.last.receive({ type: 'lab.opened', topic: 'class:k2', seq: 1, id: 'e1', data: { lab: 'l1' } }))
  expect(await screen.findByTestId('home-class-lab-k2')).toHaveTextContent(/^TP en cours$/)
  expect(titles()).toEqual(['L2 Réseaux', 'L3 Info'])
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // A live lab's session opened (attendance.session): read again, two labs, the dated one's end.
  labs = [{ id: 'l2', closes_at: today(18, 0) }, { id: 'l1', closes_at: null }]
  const reads = calls('GET /app/me/classes').length
  act(() => r.sockets.last.receive({ type: 'attendance.session', topic: 'class:k2', seq: 2, id: 'e2', data: { session: 's1', status: 'open' } }))
  await waitFor(() => expect(screen.getByTestId('home-class-lab-k2')).toHaveTextContent('2 TP en cours · le premier jusqu’à 18:00'))
  expect(calls('GET /app/me/classes').length).toBeGreaterThan(reads)

  // Reopened for her (lab.extension on her user: topic): read again.
  const before = calls('GET /app/me/classes').length
  act(() => r.sockets.last.receive({ type: 'lab.extension', topic: 'user:s1', seq: 1, id: 'e4', data: { class_id: 'k2', lab_id: 'l1', until: today(20, 0) } }))
  await waitFor(() => expect(calls('GET /app/me/classes').length).toBeGreaterThan(before))

  // Closed: gone.
  labs = []
  act(() => r.sockets.last.receive({ type: 'lab.closed', topic: 'class:k2', seq: 3, id: 'e3', data: { lab: 'l1' } }))
  await waitFor(() => expect(screen.queryByTestId('home-class-lab-k2')).not.toBeInTheDocument())
  expect(titles()).toEqual(['L3 Info', 'L2 Réseaux'])
})

test('the due date passing reads the classes again; a quiz and a lab share the row', async () => {
  let labs = [{ id: 'l1', closes_at: today(9, 30) }]
  const { calls } = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () =>
        json(200, { classes: [{ ...base, member_id: 'm1', class_id: 'k1', title: 'L3 Info', open_quizzes: [{ id: 'z1', closes_at: today(23, 0) }], open_labs: labs }] }),
    },
  })
  renderApp('/home')
  expect(await screen.findByTestId('home-class-lab-k1')).toHaveTextContent('TP en cours · jusqu’à 09:30')
  expect(screen.getByTestId('home-class-quiz-k1')).toBeInTheDocument()
  const reads = calls('GET /app/me/classes').length
  labs = []
  await act(() => vi.advanceTimersByTimeAsync(31 * 60_000))
  await waitFor(() => expect(screen.queryByTestId('home-class-lab-k1')).not.toBeInTheDocument())
  expect(calls('GET /app/me/classes').length).toBeGreaterThan(reads)
  expect(screen.getByTestId('home-class-quiz-k1')).toBeInTheDocument()
})

test('the badge keys exist in both languages', () => {
  const keys = (d: Record<string, unknown>) => Object.keys(d).filter((k) => k.startsWith('home.lab'))
  expect(keys(ar)).toEqual(keys(fr))
  expect(keys(fr)).toHaveLength(4)
})
