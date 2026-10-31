import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import type { MockSocket } from '../test/mockSocket'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { ProjectorState } from '../workspace/attendance-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const PATH = '/workspace/org-a/classes/k/sessions/s1/projector'
const TOPIC = 'session:s1:projector'

const STATE: ProjectorState = {
  session_id: 's1', class_id: 'k', class_title: 'L3 Info', group_name: 'TD1', status: 'open',
  opened_at: '2026-10-31T09:00:00Z', ends_at: '2026-10-31T11:00:00Z', late_after_minutes: 10, show_names: true,
  present: 3, late: 0, ticker: [{ status: 'present', at: '2026-10-31T09:01:00Z', name: 'Salma K.' }],
  code: { token: 'tok_tok_tok_tok_', code: 'K7P2QX', valid_until: '2026-10-31T09:02:20Z', step_seconds: 20 },
  url: 'https://kourassa.test/c/s1#t=tok_tok_tok_tok_', now: '2026-10-31T09:02:05Z', fetched_at: 0,
}

function backend() {
  fakeApi({ account: PROF, routes: { 'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }) } })
}

/** Answers the page's projector request with state (or an error code). */
async function answer(socket: MockSocket, reply: Omit<ProjectorState, 'fetched_at'> | { error: string }) {
  await waitFor(() => expect(socket.lastSent('attendance.projector')).toBeDefined())
  const msg = socket.lastSent('attendance.projector')!
  expect(msg.data).toEqual({ session_id: 's1' })
  act(() =>
    socket.receive(
      'error' in reply
        ? { type: 'ack', id: msg.id, ok: false, error: { code: reply.error } }
        : { type: 'ack', id: msg.id, ok: true, data: reply },
    ),
  )
}

async function open(state: ProjectorState | { error: string } = STATE) {
  vi.useFakeTimers({ shouldAdvanceTime: true, now: Date.parse('2026-10-31T09:02:05Z') })
  backend()
  const r = renderApp(PATH)
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p']))
  await answer(r.sockets.last, state)
  return r
}

afterEach(() => vi.useRealTimers())

test('the projector shows the QR code of the deep link, the typed code, the counts, the countdown and the ticker', async () => {
  const { container } = await open()
  expect(await screen.findByTestId('projector-qr')).toHaveAttribute('data-value', STATE.url)
  expect(screen.getByTestId('projector-code')).toHaveTextContent('K7P2QX')
  expect(screen.getByTestId('projector-title')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('projector-group')).toHaveTextContent('TD1')
  expect(screen.getByTestId('projector-present-count')).toHaveTextContent('3')
  // Late after 09:10:00, server time 09:02:05.
  expect(screen.getByTestId('projector-countdown')).toHaveTextContent(/^Retard dans 7:5[56]$/)
  expect(screen.getByTestId('projector-tick-0')).toHaveTextContent('Salma K.')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a check-in pushed on the projector channel shows in the same render: count and ticker', async () => {
  const { sockets } = await open()
  await screen.findByTestId('projector-qr')
  act(() =>
    sockets.last.receive({ type: 'attendance.checked_in', topic: TOPIC, data: { session_id: 's1', tick: { status: 'late', at: '2026-10-31T09:12:00Z', name: 'Amina B.' } } }),
  )
  // One frame (16 ms): the cache patch has re-rendered the ticker by then.
  await act(() => vi.advanceTimersByTimeAsync(16))
  expect(screen.getByTestId('projector-tick-0')).toHaveTextContent('Amina B.')
  expect(screen.getByTestId('projector-tick-1')).toHaveTextContent('Salma K.')
  expect(screen.getByTestId('projector-late-count')).toHaveTextContent('1')
  expect(screen.getByTestId('projector-present-count')).toHaveTextContent('3')
})

test('the code refreshes when its step ends, even with check-ins pushed meanwhile; the countdown holds', async () => {
  const { sockets } = await open()
  await screen.findByTestId('projector-qr')
  const first = sockets.last.lastSent('attendance.projector')!.id
  // Pushes every 4 s (a busy room) neither delay the refresh nor move the countdown.
  for (let i = 0; i < 3; i++) {
    await act(() => vi.advanceTimersByTimeAsync(4_000))
    act(() => sockets.last.receive({ type: 'attendance.checked_in', topic: TOPIC, data: { session_id: 's1', tick: { status: 'present', at: STATE.now, name: `S${i}` } } }))
  }
  await act(() => vi.advanceTimersByTimeAsync(16))
  expect(screen.getByTestId('projector-countdown')).toHaveTextContent(/^Retard dans 7:4[2-4]$/)
  expect(sockets.last.lastSent('attendance.projector')!.id).toBe(first)
  // The step ends at 09:02:20 (15 s after the answer): asked again by then.
  await act(() => vi.advanceTimersByTimeAsync(4_000))
  await waitFor(() => expect(sockets.last.lastSent('attendance.projector')!.id).not.toBe(first))
  await answer(sockets.last, { ...STATE, code: { ...STATE.code!, code: 'M9R3TW', valid_until: '2026-10-31T09:02:40Z' }, now: '2026-10-31T09:02:20Z' })
  expect(await screen.findByText('M9R3TW')).toBeInTheDocument()
})

test('after a reconnect the projector asks again (its channel went with the old connection)', async () => {
  const { sockets } = await open()
  await screen.findByTestId('projector-qr')
  act(() => sockets.last.drop())
  await act(() => vi.advanceTimersByTimeAsync(50))
  await waitFor(() => expect(sockets.sockets).toHaveLength(2))
  act(() => sockets.last.accept(['user:p']))
  await answer(sockets.last, { ...STATE, present: 9 })
  await waitFor(() => expect(screen.getByTestId('projector-present-count')).toHaveTextContent('9'))
})

test('leaving the page detaches the projector channel', async () => {
  const { sockets, app } = await open()
  await screen.findByTestId('projector-qr')
  await act(() => app.router.navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-a', classId: 'k' } }))
  await waitFor(() => expect(sockets.last.lastSent('attendance.projector_leave')).toBeDefined())
})

test('a failed refresh keeps the last state on screen', async () => {
  const { sockets } = await open()
  await screen.findByTestId('projector-qr')
  await act(() => vi.advanceTimersByTimeAsync(15_300))
  await answer(sockets.last, { error: 'internal' })
  await act(() => vi.advanceTimersByTimeAsync(1_100))
  expect(screen.getByTestId('projector-code')).toHaveTextContent('K7P2QX')
  expect(screen.queryByTestId('projector-error')).not.toBeInTheDocument()
})

test('a planned session has not started', async () => {
  await open({ ...STATE, status: 'planned', opened_at: null, code: undefined, url: undefined })
  expect(await screen.findByTestId('projector-closed')).toHaveTextContent('Cette séance n’a pas encore commencé.')
})

test('a read-only class shows why there is no code', async () => {
  await open({ ...STATE, read_only: 'class_archived', code: undefined, url: undefined })
  expect(await screen.findByTestId('projector-closed')).toHaveTextContent('Cette classe est en lecture seule')
})

test('hidden names, a closed session and the remote QR code', async () => {
  await open({ ...STATE, show_names: false, status: 'closed', code: undefined, url: undefined, ticker: [{ status: 'present', at: STATE.now }] })
  expect(await screen.findByTestId('projector-closed')).toHaveTextContent('Cette séance est close.')
  expect(screen.queryByTestId('projector-qr')).not.toBeInTheDocument()
  expect(screen.queryByTestId('projector-countdown')).not.toBeInTheDocument()
  expect(screen.getByTestId('projector-names-hidden')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('projector-remote'))
  const modal = await screen.findByTestId('projector-remote-modal')
  expect(await within(modal).findByTestId('projector-remote-qr')).toHaveAttribute('data-value', 'http://localhost:3000/workspace/org-a/classes/k/sessions/s1/live')
})

test('another professor’s session is not found', async () => {
  await open({ error: 'not_found' })
  expect(await screen.findByTestId('projector-error')).toHaveTextContent('Séance introuvable.')
})
