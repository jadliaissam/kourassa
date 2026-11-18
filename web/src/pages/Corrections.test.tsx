import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { RosterState } from '../workspace/attendance-api'

// Corrections and flags (M1-T17) on the live roster: any status with a
// required reason, open or closed; the advisory flags.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STATE: RosterState = {
  session_id: 's1', class_id: 'k', class_title: 'L3 Info', group_name: 'TD1', status: 'closed',
  opened_at: '2026-01-15T09:00:00Z', ends_at: '2026-01-15T11:00:00Z', late_after_minutes: 10, now: '2026-01-15T11:05:00Z',
  members: [
    { member_id: 'm1', name: 'Amina Benali', status: 'present', checked_in_at: '2026-01-15T09:02:00Z', source: 'qr' },
    { member_id: 'm2', name: 'Omar Idrissi', status: 'absent', checked_in_at: null, source: 'auto_close' },
  ],
}

async function open(state: RosterState = STATE, routes: Record<string, (init: RequestInit | undefined, url: URL) => Response | Promise<Response>> = {}) {
  fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/participation/totals': () => json(200, { totals: [] }),
      'GET /app/classes/k/attendance/sessions/s1/flags': () => json(200, { flags: [] }),
      ...routes,
    },
  })
  const r = renderApp('/workspace/org-a/classes/k/sessions/s1/live')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await waitFor(() => expect(r.sockets.last.lastSent('attendance.roster')).toBeDefined())
  const msg = r.sockets.last.lastSent('attendance.roster')!
  act(() => r.sockets.last.receive({ type: 'ack', id: msg.id, ok: true, data: state }))
  return r
}

test('after the close, an absent student is excused with a reason; the row follows', async () => {
  const bodies: unknown[] = []
  const { container } = await open(STATE, {
    'PUT /app/classes/k/attendance/sessions/s1/records/m2': (init) => {
      const b = JSON.parse(String(init?.body)) as { status: string; reason: string }
      bodies.push(b)
      return b.reason === '' ? apiError(400, 'invalid_reason') : json(200, { record: { member_id: 'm2', name: 'Omar Idrissi', status: b.status, checked_in_at: null, source: 'auto_close' } })
    },
  })
  fireEvent.click(await screen.findByTestId('live-row-m2-correct'))
  const dialog = await screen.findByTestId('correction')
  expect(within(dialog).getByTestId('correction-title')).toHaveTextContent('Corriger — Omar Idrissi')
  expect(within(dialog).getByTestId('correction-current')).toHaveTextContent('Absent')
  expect(screen.getByTestId('correction-submit')).toBeEnabled()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.change(screen.getByTestId('correction-status'), { target: { value: 'excused' } })
  fireEvent.change(screen.getByTestId('correction-reason'), { target: { value: '  Certificat médical ' } })
  fireEvent.click(screen.getByTestId('correction-submit'))
  await waitFor(() => expect(bodies).toEqual([{ status: 'excused', reason: 'Certificat médical' }]))
  expect(await screen.findByTestId('live-row-m2-status')).toHaveTextContent('Excusé')
  await waitFor(() => expect(screen.getByTestId('correction')).not.toHaveAttribute('open'))
  // The closed session has no mark buttons, but corrections stay.
  expect(screen.queryByTestId('live-row-m2-mark')).not.toBeInTheDocument()
  expect(screen.getByTestId('live-row-m1-correct')).toBeInTheDocument()
})

test('the flags are shown as advisory', async () => {
  await open({ ...STATE, status: 'open' }, {
    'GET /app/classes/k/attendance/sessions/s1/flags': () =>
      json(200, { flags: [{ kind: 'same_device', members: [{ member_id: 'm1', name: 'Amina Benali' }, { member_id: 'm2', name: 'Omar Idrissi' }] }] }),
  })
  expect(await screen.findByTestId('live-flag-0')).toHaveTextContent('Même appareil : Amina Benali et Omar Idrissi')
  expect(screen.getByTestId('live-flags-hint')).toHaveTextContent('ne bloquent aucun pointage')
})

test('a read-only class offers no correction', async () => {
  await open({ ...STATE, read_only: 'class_archived' })
  await screen.findByTestId('live-row-m1')
  expect(screen.queryByTestId('live-row-m1-correct')).not.toBeInTheDocument()
})

test('a status already set is not "corrected" again with only a new reason', async () => {
  await open()
  fireEvent.click(await screen.findByTestId('live-row-m2-correct'))
  fireEvent.change(await screen.findByTestId('correction-reason'), { target: { value: 'Motif' } })
  // Submitted unchanged: the status says why and takes the focus; nothing is sent.
  fireEvent.click(screen.getByTestId('correction-submit'))
  expect(screen.getByTestId('correction-status')).toHaveFocus()
  expect(screen.getByTestId('correction-status-error')).toHaveTextContent('statut différent')
  expect(screen.queryByTestId('correction-reason-error')).not.toBeInTheDocument()
  fireEvent.change(screen.getByTestId('correction-status'), { target: { value: 'excused' } })
  expect(screen.queryByTestId('correction-status-error')).not.toBeInTheDocument()
})

// Review fix (M8-T07): the reason's native `required` does not block the submit
// (noValidate): the app's own error shows and the field takes the focus.
test('an empty reason: the app says why and focuses it; nothing is sent', async () => {
  const bodies: unknown[] = []
  await open(STATE, {
    'PUT /app/classes/k/attendance/sessions/s1/records/m2': (init) => {
      bodies.push(JSON.parse(String(init?.body)))
      return json(200, {})
    },
  })
  fireEvent.click(await screen.findByTestId('live-row-m2-correct'))
  expect(await screen.findByTestId('correction-form')).toHaveAttribute('novalidate')
  fireEvent.change(screen.getByTestId('correction-status'), { target: { value: 'excused' } })
  fireEvent.click(screen.getByTestId('correction-submit'))
  expect(screen.getByTestId('correction-reason')).toHaveFocus()
  expect(screen.getByTestId('correction-reason-error')).toHaveTextContent('Indiquez un motif')
  await new Promise((r) => setTimeout(r, 20))
  expect(bodies).toHaveLength(0)
})
