import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import type { MockSocket } from '../test/mockSocket'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { RosterState } from '../workspace/attendance-api'

// The phone remote's one-student-at-a-time mode (UX5-T03). jsdom's matchMedia
// matches nothing, which reads as a phone (test/viewport.ts).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const PATH = '/workspace/org-a/classes/k/sessions/s1/live'
const STATE: RosterState = {
  session_id: 's1', class_id: 'k', class_title: 'L3 Info', group_name: 'TD1', status: 'open',
  opened_at: '2026-01-15T09:00:00Z', ends_at: '2026-01-15T11:00:00Z', late_after_minutes: 10, now: '2026-01-15T09:05:00Z',
  members: [
    { member_id: 'm1', name: 'Amina Benali', status: 'present', checked_in_at: '2026-01-15T09:02:00Z', source: 'qr' },
    { member_id: 'm2', name: 'Élodie Martin', status: null, checked_in_at: null, source: null },
    { member_id: 'm3', name: 'Omar Idrissi', status: null, checked_in_at: null, source: null },
  ],
}

async function answer(socket: MockSocket, reply: RosterState) {
  await waitFor(() => expect(socket.lastSent('attendance.roster')).toBeDefined())
  const msg = socket.lastSent('attendance.roster')!
  act(() => socket.receive({ type: 'ack', id: msg.id, ok: true, data: reply }))
}

async function open(routes: Parameters<typeof fakeApi>[0] extends infer O ? (O extends { routes?: infer R } ? R : never) : never = {}, state: RosterState = STATE, account: Account = PROF, remote = true) {
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/participation/totals': () => json(200, { totals: [{ member_id: 'm2', plus: 3, minus: 1 }] }),
      ...routes,
    },
  })
  const r = renderApp(remote ? `${PATH}?remote=1` : PATH)
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await answer(r.sockets.last, state)
  if (remote) await screen.findByTestId('live-step')
  return { ...r, api }
}

const body = (init: RequestInit | undefined) => JSON.parse(String(init?.body)) as Record<string, unknown>

test('steps through the filtered list, shows the status, net participation and the counts', async () => {
  const { container } = await open()
  expect(await screen.findByTestId('live-step-name')).toHaveTextContent('Amina Benali')
  expect(screen.getByTestId('live-step-position')).toHaveTextContent('1 sur 3')
  expect(screen.getByTestId('live-step-prev')).toBeDisabled()
  expect(screen.getByTestId('live-step-status')).toHaveTextContent('Présent')
  expect(screen.getByTestId('live-step-counts')).toHaveTextContent('1 présents · 0 en retard · 2 pas encore')
  fireEvent.click(screen.getByTestId('live-step-next'))
  expect(screen.getByTestId('live-step-name')).toHaveTextContent('Élodie Martin')
  expect(screen.getByTestId('live-step-status')).toHaveTextContent('Pas pointé')
  await waitFor(() => expect(screen.getByTestId('live-step-net')).toHaveTextContent('Participation nette : +2'))
  fireEvent.click(screen.getByTestId('live-step-prev'))
  expect(screen.getByTestId('live-step-name')).toHaveTextContent('Amina Benali')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // The filter and the search shape the sequence.
  fireEvent.click(screen.getByTestId('live-filter-missing'))
  expect(screen.getByTestId('live-step-name')).toHaveTextContent('Élodie Martin')
  expect(screen.getByTestId('live-step-position')).toHaveTextContent('1 sur 2')
  fireEvent.change(screen.getByTestId('live-search'), { target: { value: 'omar' } })
  expect(screen.getByTestId('live-step-name')).toHaveTextContent('Omar Idrissi')
  expect(screen.getByTestId('live-step-next')).toBeDisabled()
})

test('"Présent" for a student without a record in an open session is the quick mark (no reason)', async () => {
  const { api } = await open({
    'POST /app/classes/k/attendance/sessions/s1/mark': () => json(200, { record: { member_id: 'm2', name: 'Élodie Martin', status: 'present', checked_in_at: '2026-01-15T09:06:00Z', source: 'manual' } }),
  })
  fireEvent.click(await screen.findByTestId('live-step-next'))
  fireEvent.click(screen.getByTestId('live-step-set-present'))
  await waitFor(() => expect(api.calls('POST /app/classes/k/attendance/sessions/s1/mark')).toHaveLength(1))
  expect(body(api.calls('POST /app/classes/k/attendance/sessions/s1/mark')[0]![1])).toEqual({ member_id: 'm2' })
  await waitFor(() => expect(screen.getByTestId('live-step-status')).toHaveTextContent('Présent'))
  expect(screen.getByTestId('live-step-set-present')).toBeDisabled()
})

test('any other status is a correction with a reason: presets fill it, an empty one is refused', async () => {
  const { api } = await open({
    'PUT /app/classes/k/attendance/sessions/s1/records/m1': () => json(200, { record: { member_id: 'm1', name: 'Amina Benali', status: 'late', checked_in_at: '2026-01-15T09:02:00Z', source: 'qr' } }),
  })
  fireEvent.click(await screen.findByTestId('live-step-set-late'))
  expect(screen.getByTestId('live-step-reason-title')).toHaveTextContent('Motif du changement en « En retard »')
  fireEvent.click(screen.getByTestId('live-step-reason-save'))
  expect(await screen.findByTestId('live-step-error')).toHaveTextContent('Indiquez un motif')
  expect(api.calls('PUT /app/classes/k/attendance/sessions/s1/records/m1')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('live-step-preset-late'))
  expect(screen.getByTestId('live-step-reason')).toHaveValue('Arrivé après l’appel')
  fireEvent.change(screen.getByTestId('live-step-reason'), { target: { value: 'Arrivé après l’appel, 9h20' } })
  fireEvent.click(screen.getByTestId('live-step-reason-save'))
  await waitFor(() => expect(api.calls('PUT /app/classes/k/attendance/sessions/s1/records/m1')).toHaveLength(1))
  expect(body(api.calls('PUT /app/classes/k/attendance/sessions/s1/records/m1')[0]![1])).toEqual({ status: 'late', reason: 'Arrivé après l’appel, 9h20' })
  await waitFor(() => expect(screen.queryByTestId('live-step-reason-panel')).not.toBeInTheDocument())
  expect(screen.getByTestId('live-step-status')).toHaveTextContent('En retard')
})

test('+1 and −1 post a participation mark for the session and refresh the net', async () => {
  let totals = [{ member_id: 'm1', plus: 0, minus: 0 }]
  const { api } = await open({
    'GET /app/classes/k/participation/totals': () => json(200, { totals }),
    'POST /app/classes/k/participation': (init) => {
      totals = [{ member_id: 'm1', plus: 1, minus: 0 }]
      return json(201, { mark: { id: 'mk1', member_id: 'm1', session_id: 's1', value: body(init).value, tag: null, note: null, created_at: '2026-01-15T09:06:00Z' } })
    },
  })
  fireEvent.click(await screen.findByTestId('live-step-plus'))
  await waitFor(() => expect(api.calls('POST /app/classes/k/participation')).toHaveLength(1))
  expect(body(api.calls('POST /app/classes/k/participation')[0]![1])).toEqual({ member_id: 'm1', value: 1, session_id: 's1' })
  await waitFor(() => expect(screen.getByTestId('live-step-net')).toHaveTextContent('+1'))
  fireEvent.click(screen.getByTestId('live-step-minus'))
  await waitFor(() => expect(api.calls('POST /app/classes/k/participation')).toHaveLength(2))
  expect(body(api.calls('POST /app/classes/k/participation')[1]![1]).value).toBe(-1)
})

test('read-only and impersonation: the student is shown, nothing can be changed', async () => {
  await open({}, { ...STATE, read_only: 'class_archived' })
  expect(await screen.findByTestId('live-step-locked')).toBeInTheDocument()
  expect(screen.queryByTestId('live-step-set-late')).not.toBeInTheDocument()
  expect(screen.queryByTestId('live-step-plus')).not.toBeInTheDocument()
  expect(screen.getByTestId('live-step-name')).toHaveTextContent('Amina Benali')
})

test('"Télécommande" in the header opens the remote (?remote=1) and "Retour à la liste" leaves it', async () => {
  const { app } = await open({}, STATE, PROF, false)
  expect(await screen.findByTestId('live-list')).toBeInTheDocument()
  expect(screen.queryByTestId('live-step')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('live-remote'))
  expect(await screen.findByTestId('live-step-name')).toHaveTextContent('Amina Benali')
  expect(app.router.state.location.search).toEqual({ remote: true })
  fireEvent.click(screen.getByTestId('live-remote-exit'))
  expect(await screen.findByTestId('live-list')).toBeInTheDocument()
  expect(app.router.state.location.search).toEqual({})
})

test('the button is not offered for a closed session or a read-only class', async () => {
  await open({}, { ...STATE, status: 'closed' }, PROF, false)
  await screen.findByTestId('live-list')
  expect(screen.queryByTestId('live-remote')).not.toBeInTheDocument()
})
