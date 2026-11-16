import { act, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// Open-quiz badges (M3-T10): the class list shows "Quiz ouvert · jusqu'à …",
// sorts those classes first, and follows quiz.opened / quiz.closed live.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const base = { professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
// Fixed instants, shown in the org's zone (Africa/Casablanca, UTC+1 on this
// date) whatever the machine's zone: 2026-04-06, 09:00 there.
const NOW = new Date('2026-04-06T08:00:00Z')
const today = (h: number, m: number) => new Date(Date.UTC(2026, 3, 6, h - 1, m)).toISOString()

beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true, now: NOW }))
afterEach(() => vi.useRealTimers())

test('a class with an open quiz shows the badge, comes first, and follows the openings live', async () => {
  let open = false
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () =>
        json(200, {
          classes: [
            { ...base, member_id: 'm1', class_id: 'k1', title: 'L3 Info', open_quizzes: [] },
            { ...base, member_id: 'm2', class_id: 'k2', title: 'L2 Réseaux', open_quizzes: open ? [{ id: 'z1', closes_at: today(23, 59) }] : [] },
          ],
        }),
    },
  })
  const r = renderApp('/home')
  await screen.findByTestId('home-class-title-k1')
  const titles = () => within(screen.getByTestId('home-class-list')).getAllByTestId(/^home-class-title-/).map((e) => e.textContent)
  expect(titles()).toEqual(['L3 Info', 'L2 Réseaux'])
  expect(screen.queryByTestId('home-class-quiz-k2')).not.toBeInTheDocument()
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1', 'class:k2']))

  // The window opens: the badge appears, the class comes first.
  open = true
  act(() => r.sockets.last.receive({ type: 'quiz.opened', topic: 'class:k2', seq: 1, id: 'e1', data: { quiz: 'z1' } }))
  expect(await screen.findByTestId('home-class-quiz-k2')).toHaveTextContent('Quiz ouvert · jusqu’à 23:59')
  expect(titles()).toEqual(['L2 Réseaux', 'L3 Info'])
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)

  // It closes: the badge goes.
  open = false
  act(() => r.sockets.last.receive({ type: 'quiz.closed', topic: 'class:k2', seq: 2, id: 'e2', data: { quiz: 'z1' } }))
  await waitFor(() => expect(screen.queryByTestId('home-class-quiz-k2')).not.toBeInTheDocument())
  expect(titles()).toEqual(['L3 Info', 'L2 Réseaux'])
})

test('two open quizzes: the count and the first close', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () =>
        json(200, {
          classes: [
            { ...base, member_id: 'm1', class_id: 'k1', title: 'L3 Info', open_quizzes: [{ id: 'z1', closes_at: today(18, 0) }, { id: 'z2', closes_at: today(23, 0) }] },
          ],
        }),
    },
  })
  renderApp('/home')
  expect(await screen.findByTestId('home-class-quiz-k1')).toHaveTextContent('2 quiz ouverts · le premier jusqu’à 18:00')
})
