import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { RosterState } from '../workspace/attendance-api'

// Participation marks (M1-T16) from the live roster: tap a name, + or −
// (bare or with a tag, with the note), "Annuler" in the toast, the history
// with delete, the totals on the row.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STATE: RosterState = {
  session_id: 's1', class_id: 'k', class_title: 'L3 Info', group_name: 'TD1', status: 'open',
  opened_at: '2026-01-15T09:00:00Z', ends_at: '2026-01-15T11:00:00Z', late_after_minutes: 10, now: '2026-01-15T09:05:00Z',
  members: [{ member_id: 'm1', name: 'Amina Benali', status: 'present', checked_in_at: '2026-01-15T09:02:00Z', source: 'qr' }],
}
const OLD = { id: 'p0', member_id: 'm1', session_id: null, value: -1, tag: 'phone', note: 'Encore', created_at: '2026-01-14T10:00:00Z' }

async function open() {
  const posted: unknown[] = []
  const deleted: string[] = []
  let marks: Record<string, unknown>[] = [OLD]
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/participation/totals': () =>
        json(200, { totals: [{ member_id: 'm1', plus: marks.filter((m) => m.value === 1).length, minus: marks.filter((m) => m.value === -1).length }] }),
      'GET /app/classes/k/participation': () => json(200, { marks, next: '' }),
      'POST /app/classes/k/participation': (init) => {
        const body = JSON.parse(String(init?.body)) as Record<string, unknown>
        posted.push(body)
        const m = { id: `p${posted.length}`, member_id: 'm1', session_id: 's1', value: body.value, tag: body.tag ?? null, note: body.note ?? null, created_at: '2026-01-15T09:06:00Z' }
        marks = [m, ...marks]
        return json(201, { mark: m })
      },
      'DELETE /app/classes/k/participation/*': (_init, url) => {
        const id = url.pathname.split('/').pop()!
        deleted.push(id)
        marks = marks.filter((m) => m.id !== id)
        return new Response(null, { status: 204 })
      },
    },
  })
  const r = renderApp('/workspace/org-a/classes/k/sessions/s1/live')
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:p', 'class:k']))
  await waitFor(() => expect(r.sockets.last.lastSent('attendance.roster')).toBeDefined())
  const msg = r.sockets.last.lastSent('attendance.roster')!
  act(() => r.sockets.last.receive({ type: 'ack', id: msg.id, ok: true, data: STATE }))
  return { ...r, api, posted, deleted }
}

test('a tagged +1 from the roster, with the note and the session; undo in the toast deletes it', async () => {
  const { posted, deleted, container } = await open()
  expect(await screen.findByTestId('live-row-m1-participation')).toHaveTextContent('−1')
  fireEvent.click(screen.getByTestId('live-row-m1-name'))
  const dialog = await screen.findByTestId('participation')
  expect(within(dialog).getByTestId('participation-title')).toHaveTextContent('Participation — Amina Benali')
  expect(await within(dialog).findByTestId('participation-mark-p0-note')).toHaveTextContent('Encore')
  // Marks stay left to right in Arabic ("+1", not "1+").
  expect(within(dialog).getByTestId('participation-plus-bare-text')).toHaveAttribute('dir', 'ltr')
  expect(within(dialog).getByTestId('participation-mark-p0-value-text')).toHaveAttribute('dir', 'ltr')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.change(screen.getByTestId('participation-note'), { target: { value: '  Très bonne démo ' } })
  fireEvent.click(screen.getByTestId('participation-plus-tag-answer'))
  await waitFor(() => expect(posted).toEqual([{ member_id: 'm1', value: 1, tag: 'answer', note: 'Très bonne démo', session_id: 's1' }]))
  expect(await screen.findByText('\u2066+1\u2069 pour Amina Benali · Bonne réponse')).toBeInTheDocument()
  // The dialog closes and gives the focus back to the student's name.
  await waitFor(() => expect(screen.getByTestId('participation')).not.toHaveAttribute('open'))
  expect(screen.getByTestId('live-row-m1-participation')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('live-row-m1-participation')).toHaveTextContent('+1 −1'))

  fireEvent.click(screen.getByText('Annuler'))
  await waitFor(() => expect(deleted).toEqual(['p1']))
  expect(await screen.findByText('Point annulé.')).toBeInTheDocument()
  await waitFor(() => expect(screen.getByTestId('live-row-m1-participation')).toHaveTextContent(/^−1$/))
})

test('a bare −1, then a delete from the history', async () => {
  const { posted, deleted } = await open()
  fireEvent.click(await screen.findByTestId('live-row-m1-name'))
  fireEvent.click(await screen.findByTestId('participation-minus-bare'))
  await waitFor(() => expect(posted).toEqual([{ member_id: 'm1', value: -1, session_id: 's1' }]))
  fireEvent.click(screen.getByTestId('live-row-m1-name'))
  fireEvent.click(await screen.findByTestId('participation-mark-p0-delete'))
  await waitFor(() => expect(deleted).toEqual(['p0']))
  expect(await screen.findByText('Point supprimé.')).toBeInTheDocument()
  await waitFor(() => expect(screen.queryByTestId('participation-mark-p0')).not.toBeInTheDocument())
})

test('undo after the mark was already deleted elsewhere still says undone', async () => {
  const api = await open()
  fireEvent.click(await screen.findByTestId('live-row-m1-name'))
  fireEvent.click(await screen.findByTestId('participation-plus-bare'))
  await waitFor(() => expect(api.posted).toHaveLength(1))
  // Deleted from another screen first.
  await api.app.queryClient.cancelQueries()
  api.deleted.push('elsewhere')
  const route = api.api.fetchMock
  route.mockImplementationOnce(async () => new Response(JSON.stringify({ error: { code: 'not_found', message: 'not_found' } }), { status: 404, headers: { 'Content-Type': 'application/json' } }))
  fireEvent.click(screen.getByText('Annuler'))
  expect(await screen.findByText('Point annulé.')).toBeInTheDocument()
})
